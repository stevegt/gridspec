//go:build !gridnode

package gridmachine

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/format"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ipfs/go-cid"

	sourceassets "github.com/promisegrid/gridspec"
	"github.com/promisegrid/gridspec/gridwire"
)

const (
	generatedNodeMainPath    = "cmd/generated-node/main.go"
	generatedRolePath        = "cmd/generated-node/role.go"
	generatedRoleAdapterPath = "cmd/generated-node/role_adapter.go"
	generatedServicePath     = "cmd/generated-node/service.go"
	generatedWASITransport   = "cmd/generated-node/transport_wasip1.go"
	generatedStreamHost      = "cmd/node-stream-host/main.go"
	generatedNodeBinaryPath  = "node"
	generatedNodeWASMPath    = "node.wasm"
)

//go:embed node_templates/go-role-adapter-v2.go.tmpl
var goRoleAdapterV2Template []byte

//go:embed node_templates/go-transport-wasip1-v2.go.tmpl
var goTransportWASIP1V2Template []byte

//go:embed node_templates/go-node-stream-host-v1.go.tmpl
var goNodeStreamHostV1Template []byte

type nodeToolchainDescription struct {
	Format         string `json:"format"`
	GoVersion      string `json:"go_version"`
	Runtime        string `json:"runtime,omitempty"`
	RuntimeVersion string `json:"runtime_version,omitempty"`
	RuntimeSHA256  string `json:"runtime_sha256,omitempty"`
}

// nodeCompiler owns one whole-node compilation. Keeping the checked inputs,
// intermediate plan, and generated bundles on one object makes it difficult
// for a later stage to substitute ambient repository state accidentally.
type nodeCompiler struct {
	ctx       context.Context
	store     Store
	request   NodeBuildRequest
	protocols NodeV2Protocols
	targets   TargetBuiltins
	libgrid   GridModule
	service   GridModule
	compiler  NodeFileBundle
	plan      NodeCompilationPlan
}

// BootstrapGoNodeToolchain stores the exact `go version` response used by the
// complete-node backend. A caller puts this CID into NodeBuildRequest so the
// compiler rejects a request that names some other ambient toolchain.
func BootstrapGoNodeToolchain(ctx context.Context, store Store) (cid.Cid, error) {
	if store == nil {
		return cid.Undef, fmt.Errorf("store is required")
	}
	command := exec.CommandContext(ctx, "go", "version")
	output, err := command.Output()
	if err != nil {
		return cid.Undef, fmt.Errorf("identify Go toolchain: %w", err)
	}
	description := nodeToolchainDescription{
		Format: "grid-node-toolchain/v1", GoVersion: strings.TrimSpace(string(output)),
	}
	return putNodeToolchainDescription(ctx, store, description)
}

// BootstrapWASINodeToolchain binds both the Go compiler and the exact WASI
// runtime used to launch a generated module. The runtime is a deployment
// dependency, so recording only the build compiler would leave the receipt
// unable to reproduce the tested execution boundary.
func BootstrapWASINodeToolchain(ctx context.Context, store Store, runtimePath string) (cid.Cid, error) {
	if store == nil || strings.TrimSpace(runtimePath) == "" {
		return cid.Undef, fmt.Errorf("store and WASI runtime path are required")
	}
	goCommand := exec.CommandContext(ctx, "go", "version")
	goOutput, err := goCommand.Output()
	if err != nil {
		return cid.Undef, fmt.Errorf("identify Go toolchain: %w", err)
	}
	runtimeBytes, err := os.ReadFile(runtimePath)
	if err != nil {
		return cid.Undef, fmt.Errorf("read WASI runtime: %w", err)
	}
	runtimeCommand := exec.CommandContext(ctx, runtimePath, "--version")
	runtimeOutput, err := runtimeCommand.Output()
	if err != nil {
		return cid.Undef, fmt.Errorf("identify WASI runtime: %w", err)
	}
	digest := sha256.Sum256(runtimeBytes)
	return putNodeToolchainDescription(ctx, store, nodeToolchainDescription{
		Format: "grid-node-toolchain/v1", GoVersion: strings.TrimSpace(string(goOutput)),
		Runtime: filepath.Base(runtimePath), RuntimeVersion: strings.TrimSpace(string(runtimeOutput)),
		RuntimeSHA256: hex.EncodeToString(digest[:]),
	})
}

func putNodeToolchainDescription(ctx context.Context, store Store, description nodeToolchainDescription) (cid.Cid, error) {
	encoded, err := json.Marshal(description)
	if err != nil {
		return cid.Undef, err
	}
	encoded = append(encoded, '\n')
	toolchain, err := gridwire.RawCID(encoded)
	if err != nil {
		return cid.Undef, err
	}
	if err := store.Put(ctx, toolchain, encoded); err != nil {
		return cid.Undef, fmt.Errorf("store node toolchain identity: %w", err)
	}
	return toolchain, nil
}

// CompileNode compiles one complete role or service node from immutable
// inputs. The Go backend emits either a native executable or a WASI semantic
// module plus its generated stream-only primitive host; neither path performs
// a runtime repository lookup or installs a separate Grid runtime.
func CompileNode(ctx context.Context, store Store, request NodeBuildRequest) (NodeBuildResult, error) {
	compiler := &nodeCompiler{ctx: ctx, store: store, request: request}
	return compiler.compile()
}

// compile executes the stored-plan pipeline in dependency order and returns
// only after both bundles, the artifact, and its independently loadable
// receipt have been published.
func (compiler *nodeCompiler) compile() (NodeBuildResult, error) {
	if err := compiler.checkRequest(); err != nil {
		return NodeBuildResult{}, err
	}
	if err := compiler.loadInputs(); err != nil {
		return NodeBuildResult{}, err
	}
	if err := compiler.storePlan(); err != nil {
		return NodeBuildResult{}, err
	}
	source, entries, err := compiler.generateSourceBundle()
	if err != nil {
		return NodeBuildResult{}, err
	}
	sourceMap, err := PutNodeSourceMapV2(compiler.ctx, compiler.store, entries)
	if err != nil {
		return NodeBuildResult{}, err
	}
	executable, err := compiler.buildSourceBundle(source)
	if err != nil {
		return NodeBuildResult{}, err
	}
	artifact, err := PutNodeArtifactV2(compiler.ctx, compiler.store, NodeArtifactV2{
		Plan: compiler.plan.CID, Program: compiler.plan.Program, ISA: compiler.plan.ISA,
		Subject: compiler.plan.Subject, Implementation: compiler.plan.Implementation,
		Libgrid: compiler.plan.Libgrid, Compiler: compiler.plan.Compiler,
		Backend: compiler.plan.Backend, Target: compiler.plan.Target,
		PrimitiveABI: compiler.plan.PrimitiveABI, Toolchain: compiler.plan.Toolchain,
		SourceBundle: source.CID, SourceMap: sourceMap,
		ExecutableBundle: executable.CID, Conformance: compiler.protocols.Conformance,
	})
	if err != nil {
		return NodeBuildResult{}, err
	}
	receipt, err := PutNodeBuildReceiptV2(compiler.ctx, compiler.store, artifact.CID)
	if err != nil {
		return NodeBuildResult{}, err
	}
	sourceEntry, err := nodeBundleEntryCID(source)
	if err != nil {
		return NodeBuildResult{}, err
	}
	executableEntry, err := nodeBundleEntryCID(executable)
	if err != nil {
		return NodeBuildResult{}, err
	}
	return NodeBuildResult{
		Artifact: artifact.CID, Receipt: receipt.CID, Plan: compiler.plan.CID,
		SourceMap: sourceMap, Source: sourceEntry, SourceBundle: source.CID,
		Executable: executableEntry, ExecutableBundle: executable.CID,
	}, nil
}

// checkRequest rejects an incomplete public request before bootstrapping any
// protocol blocks or deriving compiler output.
func (compiler *nodeCompiler) checkRequest() error {
	if compiler.store == nil || compiler.request.Mode != NodeBuildRole && compiler.request.Mode != NodeBuildService {
		return fmt.Errorf("store and complete node build mode are required")
	}
	for _, value := range []cid.Cid{
		compiler.request.Program, compiler.request.ISA, compiler.request.Subject,
		compiler.request.Implementation, compiler.request.Libgrid,
		compiler.request.Backend, compiler.request.Target, compiler.request.Toolchain,
	} {
		if !value.Defined() {
			return fmt.Errorf("complete node build request is required")
		}
	}
	if compiler.request.Mode == NodeBuildService && !compiler.request.ServiceModule.Defined() {
		return fmt.Errorf("service module is required")
	}
	return nil
}

// loadInputs verifies every semantic input, target identity, and toolchain,
// then freezes the exact compiler source closure used by later stages.
func (compiler *nodeCompiler) loadInputs() error {
	var err error
	compiler.protocols, err = BootstrapNodeV2Protocols(compiler.ctx, compiler.store)
	if err != nil {
		return err
	}
	compiler.targets, err = BootstrapTargets(compiler.ctx, compiler.store)
	if err != nil {
		return err
	}
	if !compiler.request.Backend.Equals(compiler.protocols.GoBackend) {
		return fmt.Errorf("complete-node compiler currently supports only the complete Go backend")
	}
	if !compiler.request.Target.Equals(compiler.protocols.LinuxAMD64) &&
		!compiler.request.Target.Equals(compiler.protocols.WASIP1) {
		return fmt.Errorf("complete Go backend does not support the selected target")
	}
	if err := compiler.checkToolchain(); err != nil {
		return err
	}
	machine, err := LoadISAProgram(compiler.ctx, compiler.store, compiler.request.Program)
	if err != nil {
		return err
	}
	if !machine.descriptor.ISA.Equals(compiler.request.ISA) {
		return fmt.Errorf("node request selects another ISA")
	}
	compiler.libgrid, err = LoadGridModule(compiler.ctx, compiler.store, compiler.request.Libgrid)
	if err != nil {
		return err
	}
	if compiler.libgrid.Version != 2 {
		return fmt.Errorf("complete-node compiler requires a module-v2 libgrid source")
	}
	if err := validateLibgridNodeModule(compiler.libgrid); err != nil {
		return err
	}
	if _, err := LoadGridModuleClosure(compiler.ctx, compiler.store, compiler.request.Libgrid); err != nil {
		return err
	}
	if _, err := readExact(compiler.ctx, compiler.store, compiler.request.Subject); err != nil {
		return err
	}
	if err := compiler.checkImplementation(); err != nil {
		return err
	}
	compiler.compiler, err = compiler.storeCompilerBundle()
	return err
}

// checkImplementation ties a role artifact to the requested program and role,
// or a service artifact to the requested module, before either is linked.
func (compiler *nodeCompiler) checkImplementation() error {
	switch compiler.request.Mode {
	case NodeBuildRole:
		implementation, err := ResolveRoleTargetArtifact(compiler.ctx, compiler.store, compiler.request.Implementation)
		if err != nil {
			return err
		}
		if !implementation.Program.Equals(compiler.request.Program) ||
			!implementation.ISA.Equals(compiler.request.ISA) ||
			!implementation.Role.Equals(compiler.request.Subject) {
			return fmt.Errorf("role implementation selects another program, ISA, or role")
		}
		if !implementation.Backend.Equals(compiler.targets.GoSource) ||
			!implementation.Target.Equals(compiler.targets.GoPortable) {
			return fmt.Errorf("complete Go backend requires a portable Go role implementation")
		}
	case NodeBuildService:
		implementation, err := ResolveServiceTargetArtifact(compiler.ctx, compiler.store, compiler.request.Implementation)
		if err != nil {
			return err
		}
		if !implementation.Module.Equals(compiler.request.ServiceModule) ||
			!implementation.Backend.Equals(compiler.targets.GoSource) ||
			!implementation.Target.Equals(compiler.targets.GoPortable) {
			return fmt.Errorf("complete Go backend requires the selected module as a portable Go service implementation")
		}
		compiler.service, err = LoadGridModule(compiler.ctx, compiler.store, compiler.request.ServiceModule)
		if err != nil {
			return err
		}
		if compiler.service.Version != 2 {
			return fmt.Errorf("complete service node requires a module-v2 service source")
		}
		if _, err := CompileServiceBehavior(compiler.service); err != nil {
			return err
		}
	}
	return nil
}

// checkToolchain prevents an artifact from claiming a toolchain other than the
// compiler and, for WASI, runtime actually available to this build.
func (compiler *nodeCompiler) checkToolchain() error {
	data, err := readExact(compiler.ctx, compiler.store, compiler.request.Toolchain)
	if err != nil {
		return err
	}
	var description nodeToolchainDescription
	if err := json.Unmarshal(data, &description); err != nil || description.Format != "grid-node-toolchain/v1" {
		return fmt.Errorf("node request toolchain description is malformed")
	}
	command := exec.CommandContext(compiler.ctx, "go", "version")
	output, err := command.Output()
	if err != nil {
		return fmt.Errorf("identify Go toolchain: %w", err)
	}
	if description.GoVersion != strings.TrimSpace(string(output)) {
		return fmt.Errorf("node request selects another Go toolchain")
	}
	if compiler.request.Target.Equals(compiler.protocols.WASIP1) &&
		(description.Runtime == "" || description.RuntimeVersion == "" || len(description.RuntimeSHA256) != sha256.Size*2) {
		return fmt.Errorf("WASI node request omits its exact runtime")
	}
	if compiler.request.Target.Equals(compiler.protocols.LinuxAMD64) &&
		(description.Runtime != "" || description.RuntimeVersion != "" || description.RuntimeSHA256 != "") {
		return fmt.Errorf("native node request carries an unrelated runtime")
	}
	return nil
}

// storeCompilerBundle captures every project-owned input that can affect
// generated node source while excluding tests from the deployable closure.
func (compiler *nodeCompiler) storeCompilerBundle() (NodeFileBundle, error) {
	files := make([]NodeBundleFile, 0)
	err := fs.WalkDir(sourceassets.NodeCompilerSources, ".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := sourceassets.NodeCompilerSources.ReadFile(path)
		if err != nil {
			return err
		}
		files = append(files, NodeBundleFile{Path: path, Mode: 0o644, Data: data})
		return nil
	})
	if err != nil {
		return NodeFileBundle{}, fmt.Errorf("collect compiler source closure: %w", err)
	}
	return PutNodeFileBundle(compiler.ctx, compiler.store, NodeFileBundle{
		Kind: NodeBundleCompiler, Entry: "x/grid-machine-language/node_compile_v2.go", Files: files,
	})
}

// storePlan publishes the target-independent derivation boundary before source
// generation, so later output cannot introduce an unrecorded input.
func (compiler *nodeCompiler) storePlan() error {
	var err error
	compiler.plan, err = PutNodeCompilationPlan(compiler.ctx, compiler.store, NodeCompilationPlan{
		Program: compiler.request.Program, ISA: compiler.request.ISA,
		Subject: compiler.request.Subject, Implementation: compiler.request.Implementation,
		Libgrid: compiler.request.Libgrid, Mode: compiler.request.Mode,
		Compiler: compiler.compiler.CID, Backend: compiler.request.Backend,
		Target: compiler.request.Target, PrimitiveABI: compiler.protocols.Primitive,
		Toolchain: compiler.request.Toolchain,
	})
	return err
}

// generateSourceBundle starts from the frozen compiler closure, replaces the
// selected entry-point and target files, and accounts for every result in the
// source map returned to the caller.
func (compiler *nodeCompiler) generateSourceBundle() (NodeFileBundle, []NodeV2SourceMapEntry, error) {
	files := make([]NodeBundleFile, 0, len(compiler.compiler.Files)+3)
	entries := make([]NodeV2SourceMapEntry, 0, len(compiler.compiler.Files)+32)
	for _, file := range compiler.compiler.Files {
		data, err := readExact(compiler.ctx, compiler.store, file.Content)
		if err != nil {
			return NodeFileBundle{}, nil, err
		}
		files = append(files, NodeBundleFile{Path: file.Path, Mode: file.Mode, Content: file.Content, Data: data})
		entries = append(entries, NodeV2SourceMapEntry{
			Generated: file.Path, Class: NodeV2SourceCompiler, Source: file.Content,
		})
	}
	mainSource, mainEntries, err := compiler.renderMain()
	if err != nil {
		return NodeFileBundle{}, nil, err
	}
	files = replaceNodeBundleFile(files, NodeBundleFile{Path: generatedNodeMainPath, Mode: 0o644, Data: mainSource})
	entries = append(entries, mainEntries...)
	implementationFiles, implementationEntries, err := compiler.renderImplementation()
	if err != nil {
		return NodeFileBundle{}, nil, err
	}
	for _, file := range implementationFiles {
		files = replaceNodeBundleFile(files, file)
	}
	entries = append(entries, implementationEntries...)
	targetFiles, targetEntries, err := compiler.renderTargetSupport()
	if err != nil {
		return NodeFileBundle{}, nil, err
	}
	for _, file := range targetFiles {
		files = replaceNodeBundleFile(files, file)
	}
	entries = append(entries, targetEntries...)
	entries = removeNodeSourceMapFileEntries(
		entries, generatedNodeMainPath, generatedRolePath, generatedRoleAdapterPath,
		generatedServicePath, generatedWASITransport, generatedStreamHost,
	)
	entries = append(entries, mainEntries...)
	entries = append(entries, implementationEntries...)
	entries = append(entries, targetEntries...)
	bundle, err := PutNodeFileBundle(compiler.ctx, compiler.store, NodeFileBundle{
		Kind: NodeBundleSource, Entry: generatedNodeMainPath, Files: files,
	})
	if err != nil {
		return NodeFileBundle{}, nil, err
	}
	return bundle, entries, nil
}

// replaceNodeBundleFile preserves the compiler closure's path set while
// substituting one generated file, or appends a target-specific new file.
func replaceNodeBundleFile(files []NodeBundleFile, replacement NodeBundleFile) []NodeBundleFile {
	for index := range files {
		if files[index].Path == replacement.Path {
			files[index] = replacement
			return files
		}
	}
	return append(files, replacement)
}

// removeNodeSourceMapFileEntries drops stale provenance for files that the
// complete-node compiler replaces before adding their exact new mappings.
func removeNodeSourceMapFileEntries(entries []NodeV2SourceMapEntry, paths ...string) []NodeV2SourceMapEntry {
	removed := make(map[string]bool, len(paths))
	for _, path := range paths {
		removed[path] = true
	}
	result := entries[:0]
	for _, entry := range entries {
		file := entry.Generated
		if index := strings.IndexByte(file, ':'); index >= 0 {
			file = file[:index]
		}
		if !removed[file] {
			result = append(result, entry)
		}
	}
	return result
}

// renderMain links the selected implementation into the generated node and
// removes the version 1 repository and child-process launcher boundary.
func (compiler *nodeCompiler) renderMain() ([]byte, []NodeV2SourceMapEntry, error) {
	source, err := renderGoNode(NodeGoBuildRequest{
		Program: compiler.request.Program, ISA: compiler.request.ISA,
		Subject: compiler.request.Subject, Implementation: compiler.request.Implementation,
		ServiceModule: compiler.request.ServiceModule, Libgrid: compiler.request.Libgrid,
		Mode: compiler.request.Mode,
	})
	if err != nil {
		return nil, nil, err
	}
	start := strings.Index(string(source), "\tif compiledMode == \"role\" {")
	end := strings.Index(string(source), "\tfor _, directory := range []string{")
	if start < 0 || end <= start {
		return nil, nil, fmt.Errorf("Go node template lacks the replaceable implementation launcher")
	}
	linked := `	if compiledMode == "role" {
		if !result.artifact.Defined() {
			return nil, fmt.Errorf("role artifact is required")
		}
		sourceArtifact, err := gridmachine.ResolveRoleTargetArtifact(ctx, store, result.artifact)
		if err != nil {
			return nil, err
		}
		result.runner = gridmachine.AgentRunner{
			Store: store, PrivateKey: result.private, Artifact: sourceArtifact.CID,
			Reducer: compiledRoleReducer{},
		}
	} else if compiledMode == "service" {
		serviceModule, err := parseCID(compiledServiceModule, "compiled service module")
		if err != nil {
			return nil, err
		}
		artifact, err := gridmachine.ResolveServiceTargetArtifact(ctx, store, result.artifact)
		if err != nil {
			return nil, err
		}
		if !artifact.Module.Equals(serviceModule) {
			return nil, fmt.Errorf("compiled service target selects another module")
		}
		result.serviceTarget = linkedServiceTarget{}
	} else {
		return nil, fmt.Errorf("unknown compiled node mode %q", compiledMode)
	}
`
	source = append(append(append([]byte(nil), source[:start]...), []byte(linked)...), source[end:]...)
	// Version 1 needed these paths to compile and launch a child reducer after
	// node startup. Version 2 links the selected implementation into the node,
	// so retaining the fields would falsely advertise a repository dependency.
	source = []byte(strings.ReplaceAll(string(source), "\tLauncherDir                    string        `json:\"launcher_dir\"`\n", ""))
	source = []byte(strings.ReplaceAll(string(source), "\tRepositoryRoot                 string        `json:\"repository_root\"`\n", ""))
	// Both native and WASI nodes report cleanup and deadline errors. Version 1
	// intentionally ignored these best-effort paths, but generated deployment
	// code must make every platform failure visible.
	source = []byte(strings.ReplaceAll(
		string(source), "\tdefer connection.Close()\n",
		"\tdefer func() {\n\t\tif err := connection.Close(); err != nil {\n\t\t\tfmt.Fprintf(os.Stderr, \"close peer connection: %v\\n\", err)\n\t\t}\n\t}()\n",
	))
	deadline := "\t_ = connection.SetDeadline(time.Now().Add(30 * time.Second))\n"
	firstDeadline := strings.Index(string(source), deadline)
	if firstDeadline < 0 {
		return nil, nil, fmt.Errorf("Go node template lacks the inbound deadline operation")
	}
	inboundDeadline := "\tif err := connection.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {\n\t\tfmt.Fprintf(os.Stderr, \"set inbound deadline: %v\\n\", err)\n\t\treturn\n\t}\n"
	source = append(append(append([]byte(nil), source[:firstDeadline]...), []byte(inboundDeadline)...), source[firstDeadline+len(deadline):]...)
	secondDeadline := strings.Index(string(source), deadline)
	if secondDeadline < 0 {
		return nil, nil, fmt.Errorf("Go node template lacks the outbound deadline operation")
	}
	outboundDeadline := "\tif err := connection.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {\n\t\treturn err\n\t}\n"
	source = append(append(append([]byte(nil), source[:secondDeadline]...), []byte(outboundDeadline)...), source[secondDeadline+len(deadline):]...)
	if compiler.request.Target.Equals(compiler.protocols.WASIP1) {
		source = renderWASIP1NodeMain(source)
	}
	formatted, err := format.Source(source)
	if err != nil {
		return nil, nil, fmt.Errorf("format linked Go node: %w", err)
	}
	// The compilation plan is the direct, immutable source of the generated
	// entry point. Embedding this first step lets the later Go build carry the
	// same history into each complete-node executable without a receipt lookup.
	inputs, err := appendCompileStep(BuildInputs{}, []cid.Cid{compiler.plan.CID}, compiler.plan.Compiler)
	if err != nil {
		return nil, nil, err
	}
	formatted, err = embedBuildInputsText(formatted, "//", inputs)
	if err != nil {
		return nil, nil, err
	}
	entries := []NodeV2SourceMapEntry{{
		Generated: generatedNodeMainPath, Class: NodeV2SourceCompiler,
		Source: compiler.compiler.CID,
	}}
	semanticEntries, err := mapGoNodeSource(formatted, compiler.libgrid)
	if err != nil {
		return nil, nil, err
	}
	for _, entry := range semanticEntries {
		mapped := NodeV2SourceMapEntry{Generated: generatedNodeMainPath + ":" + entry.Generated}
		switch entry.Class {
		case NodeSourceGridasm:
			mapped.Class, mapped.Source, mapped.Symbol = NodeV2SourceGridasm, entry.Source, entry.Function
			mapped.StartLine, mapped.EndLine = entry.StartLine, entry.EndLine
		case NodeSourcePrimitive:
			mapped.Class, mapped.Source = NodeV2SourcePlatform, compiler.protocols.Primitive
		case NodeSourceScaffold:
			mapped.Class, mapped.Source = NodeV2SourceCompiler, compiler.compiler.CID
		default:
			return nil, nil, fmt.Errorf("unknown version 1 source class %q", entry.Class)
		}
		entries = append(entries, mapped)
	}
	return formatted, entries, nil
}

// renderWASIP1NodeMain substitutes the stream-only WASI transport types for
// native networking without changing Grid message or workflow logic.
func renderWASIP1NodeMain(source []byte) []byte {
	replacements := map[string]string{
		"\t\"net\"\n": "",
		"net.Listen(\"tcp\", node.config.Listen)":                "nodeTransportListen(node.config.Listen)",
		"listener.Addr().String()":                               "listener.Address()",
		"listener net.Listener":                                  "listener nodeListener",
		"connection net.Conn":                                    "connection nodeConnection",
		"net.DialTimeout(\"tcp\", route.Address, 2*time.Second)": "nodeTransportDial(route.Address, 2*time.Second)",
	}
	result := string(source)
	for old, replacement := range replacements {
		result = strings.ReplaceAll(result, old, replacement)
	}
	return []byte(result)
}

// renderTargetSupport emits only the files required by the selected complete
// node target and records their backend or platform provenance.
func (compiler *nodeCompiler) renderTargetSupport() ([]NodeBundleFile, []NodeV2SourceMapEntry, error) {
	if compiler.request.Target.Equals(compiler.protocols.LinuxAMD64) {
		return nil, nil, nil
	}
	transport, err := format.Source(goTransportWASIP1V2Template)
	if err != nil {
		return nil, nil, fmt.Errorf("format WASI stream adapter: %w", err)
	}
	host, err := format.Source(goNodeStreamHostV1Template)
	if err != nil {
		return nil, nil, fmt.Errorf("format WASI stream host: %w", err)
	}
	return []NodeBundleFile{
			{Path: generatedWASITransport, Mode: 0o644, Data: transport},
			{Path: generatedStreamHost, Mode: 0o644, Data: host},
		}, []NodeV2SourceMapEntry{
			{Generated: generatedWASITransport, Class: NodeV2SourcePlatform, Source: compiler.protocols.StreamRPC},
			{Generated: generatedStreamHost, Class: NodeV2SourcePlatform, Source: compiler.protocols.StreamRPC},
		}, nil
}

// renderImplementation dispatches to role or service lowering after
// checkImplementation has established the selected artifact's identity.
func (compiler *nodeCompiler) renderImplementation() ([]NodeBundleFile, []NodeV2SourceMapEntry, error) {
	if compiler.request.Mode == NodeBuildRole {
		return compiler.renderRoleImplementation()
	}
	return compiler.renderServiceImplementation()
}

// renderRoleImplementation copies the verified portable role source and adds
// the static adapter that makes it the node's in-process reducer.
func (compiler *nodeCompiler) renderRoleImplementation() ([]NodeBundleFile, []NodeV2SourceMapEntry, error) {
	artifact, err := ResolveRoleTargetArtifact(compiler.ctx, compiler.store, compiler.request.Implementation)
	if err != nil {
		return nil, nil, err
	}
	source, err := readExact(compiler.ctx, compiler.store, artifact.Source)
	if err != nil {
		return nil, nil, err
	}
	roleSource := strings.Replace(string(source), "package gridrole", "package main", 1)
	if roleSource == string(source) {
		return nil, nil, fmt.Errorf("portable Go role source has no gridrole package declaration")
	}
	formattedRole, err := format.Source([]byte(roleSource))
	if err != nil {
		return nil, nil, fmt.Errorf("format linked Go role: %w", err)
	}
	formattedAdapter, err := format.Source(goRoleAdapterV2Template)
	if err != nil {
		return nil, nil, fmt.Errorf("format Go role adapter: %w", err)
	}
	adapterSource, err := gridwire.RawCID(goRoleAdapterV2Template)
	if err != nil {
		return nil, nil, err
	}
	if err := compiler.store.Put(compiler.ctx, adapterSource, goRoleAdapterV2Template); err != nil {
		return nil, nil, err
	}
	return []NodeBundleFile{
			{Path: generatedRolePath, Mode: 0o644, Data: formattedRole},
			{Path: generatedRoleAdapterPath, Mode: 0o644, Data: formattedAdapter},
		}, []NodeV2SourceMapEntry{
			{Generated: generatedRolePath, Class: NodeV2SourceImplementation, Source: compiler.request.Implementation},
			{Generated: generatedRoleAdapterPath, Class: NodeV2SourceBackend, Source: adapterSource},
		}, nil
}

// renderServiceImplementation lowers the checked service rules into one
// statically linked evaluator with exact module and artifact provenance.
func (compiler *nodeCompiler) renderServiceImplementation() ([]NodeBundleFile, []NodeV2SourceMapEntry, error) {
	behavior, err := CompileServiceBehavior(compiler.service)
	if err != nil {
		return nil, nil, err
	}
	var source strings.Builder
	source.WriteString("// Code generated by the content-addressed Grid node compiler; DO NOT EDIT.\n")
	source.WriteString("package main\n\n")
	source.WriteString("import (\n\t\"context\"\n\t\"fmt\"\n\n")
	source.WriteString("\tgridmachine \"github.com/promisegrid/gridspec/x/grid-machine-language\"\n")
	source.WriteString("\t\"github.com/promisegrid/gridspec/x/grid-machine-language/targetwire\"\n)\n\n")
	source.WriteString("// compiledRoleReducer is unreachable in a service node.\n")
	source.WriteString("type compiledRoleReducer struct{}\n\n")
	source.WriteString("func (compiledRoleReducer) ReduceTarget(context.Context, targetwire.Request) (targetwire.Result, error) {\n")
	source.WriteString("\treturn targetwire.Result{}, fmt.Errorf(\"service node has no role implementation\")\n}\n\n")
	source.WriteString("// linkedServiceTarget evaluates the exact rules lowered from the selected service module.\n")
	source.WriteString("type linkedServiceTarget struct{}\n\n")
	source.WriteString("func (linkedServiceTarget) Evaluate(_ context.Context, effect string, count int) (gridmachine.ServiceTargetResult, error) {\n")
	source.WriteString("\tswitch effect {\n")
	for _, rule := range behavior.Rules {
		source.WriteString("\tcase " + strconv.Quote(rule.Effect) + ":\n")
		source.WriteString("\t\tstatuses := []gridmachine.SideEffectStatus{")
		for index, status := range rule.Statuses {
			if index > 0 {
				source.WriteString(", ")
			}
			source.WriteString("gridmachine.SideEffectStatus(" + strconv.Quote(string(status)) + ")")
		}
		source.WriteString("}\n")
		source.WriteString("\t\tif count < 0 { return gridmachine.ServiceTargetResult{}, fmt.Errorf(\"negative service count\") }\n")
		source.WriteString("\t\tstatus := statuses[count%len(statuses)]\n")
		payload, renderErr := renderGoServiceValue(rule.Payload)
		if renderErr != nil {
			return nil, nil, renderErr
		}
		source.WriteString("\t\treturn gridmachine.ServiceTargetResult{Status: status, Payload: " + payload + "}, nil\n")
	}
	source.WriteString("\tdefault:\n\t\treturn gridmachine.ServiceTargetResult{}, fmt.Errorf(\"unsupported service effect %q\", effect)\n\t}\n}\n")
	formatted, err := format.Source([]byte(source.String()))
	if err != nil {
		return nil, nil, fmt.Errorf("format linked Go service: %w", err)
	}
	function := compiler.service.Functions[0]
	return []NodeBundleFile{{Path: generatedServicePath, Mode: 0o644, Data: formatted}}, []NodeV2SourceMapEntry{
		{Generated: generatedServicePath, Class: NodeV2SourceImplementation, Source: compiler.request.Implementation},
		{Generated: generatedServicePath + ":linkedServiceTarget.Evaluate", Class: NodeV2SourceGridasm,
			Source: compiler.service.Source, Symbol: function.Name,
			StartLine: uint64(function.Line), EndLine: uint64(function.EndLine)},
	}, nil
}

// renderGoServiceValue converts a canonical Grid value into deterministic Go
// source, recursively preserving nested lists and checked CID parsing.
func renderGoServiceValue(value Value) (string, error) {
	switch value.Kind {
	case ValueNull:
		return "gridmachine.Null()", nil
	case ValueBool:
		return "gridmachine.Bool(" + strconv.FormatBool(value.Bool) + ")", nil
	case ValueInt:
		return "gridmachine.Int(" + strconv.FormatInt(value.Int, 10) + ")", nil
	case ValueText:
		return "gridmachine.Text(" + strconv.Quote(value.Text) + ")", nil
	case ValueBytes:
		values := make([]string, len(value.Bytes))
		for index, item := range value.Bytes {
			values[index] = strconv.Itoa(int(item))
		}
		return "gridmachine.Bytes([]byte{" + strings.Join(values, ",") + "})", nil
	case ValueCID:
		// The generated node main already owns checked CID parsing. Calling it
		// through an immediately evaluated expression keeps this generated file
		// free of an otherwise conditional cid import, including for nested lists.
		return "func() gridmachine.Value { value, err := parseCID(" + strconv.Quote(value.CID.String()) + ", \"compiled service payload\"); if err != nil { panic(err) }; return gridmachine.Link(value) }()", nil
	case ValueList:
		values := make([]string, len(value.List))
		for index, item := range value.List {
			converted, err := renderGoServiceValue(item)
			if err != nil {
				return "", err
			}
			values[index] = converted
		}
		return "gridmachine.List(" + strings.Join(values, ",") + ")", nil
	default:
		return "", fmt.Errorf("unsupported service payload kind %q", value.Kind)
	}
}

// buildSourceBundle materializes the checked source in an isolated directory,
// invokes only the selected target build, and retains the resulting files in
// a new immutable executable bundle.
func (compiler *nodeCompiler) buildSourceBundle(bundle NodeFileBundle) (NodeFileBundle, error) {
	directory, err := os.MkdirTemp("", "grid-node-v2-")
	if err != nil {
		return NodeFileBundle{}, err
	}
	defer func() {
		if removeErr := os.RemoveAll(directory); removeErr != nil {
			// The build result is already immutable in CAS. A temporary-directory
			// cleanup failure cannot change it, but it must remain observable.
			fmt.Fprintf(os.Stderr, "remove complete-node build directory: %v\n", removeErr)
		}
	}()
	if err := bundle.Materialize(compiler.ctx, compiler.store, directory); err != nil {
		return NodeFileBundle{}, err
	}
	// The source bundle entry carries the source-generation step. Extend that
	// chain with the whole source bundle and exact Go toolchain before attaching
	// it to each executable emitted by the selected complete-node target.
	var entrySource []byte
	for _, file := range bundle.Files {
		if file.Path == bundle.Entry {
			entrySource, err = readExact(compiler.ctx, compiler.store, file.Content)
			break
		}
	}
	if err != nil {
		return NodeFileBundle{}, err
	}
	if entrySource == nil {
		return NodeFileBundle{}, fmt.Errorf("source bundle entry %q is missing", bundle.Entry)
	}
	inputs, err := ExtractBuildInputs(entrySource)
	if err != nil {
		return NodeFileBundle{}, err
	}
	inputs, err = appendCompileStep(inputs, []cid.Cid{bundle.CID}, compiler.request.Toolchain)
	if err != nil {
		return NodeFileBundle{}, err
	}
	if compiler.request.Target.Equals(compiler.protocols.LinuxAMD64) {
		return compiler.buildNativeNode(directory, inputs)
	}
	return compiler.buildWASIP1Node(directory, inputs)
}

// buildNativeNode produces the single static executable promised by the Linux
// amd64 target specification.
func (compiler *nodeCompiler) buildNativeNode(directory string, inputs BuildInputs) (NodeFileBundle, error) {
	executablePath := filepath.Join(directory, generatedNodeBinaryPath)
	if err := compiler.runGoBuild(directory, executablePath, "linux", "amd64", "./cmd/generated-node"); err != nil {
		return NodeFileBundle{}, err
	}
	executable, err := os.ReadFile(executablePath)
	if err != nil {
		return NodeFileBundle{}, err
	}
	executable, err = embedBuildInputsTrailer(executable, inputs)
	if err != nil {
		return NodeFileBundle{}, err
	}
	return PutNodeFileBundle(compiler.ctx, compiler.store, NodeFileBundle{
		Kind: NodeBundleExecutable, Entry: generatedNodeBinaryPath,
		Files: []NodeBundleFile{{Path: generatedNodeBinaryPath, Mode: 0o755, Data: executable}},
	})
}

// buildWASIP1Node builds the complete semantic module and the generated native
// host that supplies only the declared stream primitive boundary.
func (compiler *nodeCompiler) buildWASIP1Node(directory string, inputs BuildInputs) (NodeFileBundle, error) {
	modulePath := filepath.Join(directory, generatedNodeWASMPath)
	if err := compiler.runGoBuild(directory, modulePath, "wasip1", "wasm", "./cmd/generated-node"); err != nil {
		return NodeFileBundle{}, err
	}
	hostPath := filepath.Join(directory, generatedNodeBinaryPath)
	if err := compiler.runGoBuild(directory, hostPath, "linux", "amd64", "./cmd/node-stream-host"); err != nil {
		return NodeFileBundle{}, err
	}
	module, err := os.ReadFile(modulePath)
	if err != nil {
		return NodeFileBundle{}, err
	}
	host, err := os.ReadFile(hostPath)
	if err != nil {
		return NodeFileBundle{}, err
	}
	module, err = embedBuildInputsWASM(module, inputs)
	if err != nil {
		return NodeFileBundle{}, err
	}
	host, err = embedBuildInputsTrailer(host, inputs)
	if err != nil {
		return NodeFileBundle{}, err
	}
	return PutNodeFileBundle(compiler.ctx, compiler.store, NodeFileBundle{
		Kind: NodeBundleExecutable, Entry: generatedNodeBinaryPath,
		Files: []NodeBundleFile{
			{Path: generatedNodeBinaryPath, Mode: 0o755, Data: host},
			{Path: generatedNodeWASMPath, Mode: 0o644, Data: module},
		},
	})
}

// runGoBuild pins the target environment and disables ambient workspace and
// VCS inputs before invoking the toolchain named by the build plan.
func (compiler *nodeCompiler) runGoBuild(directory, output, goos, goarch, packagePath string) error {
	command := exec.CommandContext(
		compiler.ctx, "go", "build", "-tags", "gridnode", "-trimpath", "-buildvcs=false",
		"-ldflags=-buildid=", "-o", output, packagePath,
	)
	command.Dir = directory
	command.Env = replaceBuildEnvironment(os.Environ(), map[string]string{
		"CGO_ENABLED": "0", "GOOS": goos, "GOARCH": goarch,
		"GOTOOLCHAIN": "local", "GOWORK": "off",
	})
	if commandOutput, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("build detached complete Go node for %s/%s: %w\n%s", goos, goarch, err, commandOutput)
	}
	return nil
}

// nodeBundleEntryCID returns the immutable content identity of the checked
// entry path rather than trusting a caller-supplied result field.
func nodeBundleEntryCID(bundle NodeFileBundle) (cid.Cid, error) {
	for _, file := range bundle.Files {
		if file.Path == bundle.Entry {
			return file.Content, nil
		}
	}
	return cid.Undef, fmt.Errorf("node bundle entry %q is missing", bundle.Entry)
}
