package gridmachine

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompileNodeBuildsDetachedCompleteGoRole(t *testing.T) {
	ctx := context.Background()
	fixture := prepareGeneratedWorkflowFixture(t, ctx, false)
	sources, err := BootstrapLibgridSourcesV2(ctx, fixture.source)
	if err != nil {
		t.Fatal(err)
	}
	protocols, err := BootstrapNodeV2Protocols(ctx, fixture.source)
	if err != nil {
		t.Fatal(err)
	}
	toolchain, err := BootstrapGoNodeToolchain(ctx, fixture.source)
	if err != nil {
		t.Fatal(err)
	}
	request := NodeBuildRequest{
		Program: fixture.workflow.Image.Descriptor, ISA: fixture.workflow.Builtins.ISA,
		Subject:        fixture.workflow.Roles["accounting"].CID,
		Implementation: fixture.artifacts["accounting"], Libgrid: sources.Node.CID,
		Mode: NodeBuildRole, Backend: protocols.GoBackend, Target: protocols.LinuxAMD64,
		Toolchain: toolchain,
	}
	first, err := CompileNode(ctx, fixture.source, request)
	if err != nil {
		t.Fatal(err)
	}
	second, err := CompileNode(ctx, fixture.source, request)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("same complete-node build changed identities\nfirst: %#v\nsecond: %#v", first, second)
	}
	if _, err := LoadNodeArtifactV2(ctx, fixture.source, first.Artifact); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadNodeBuildReceiptV2(ctx, fixture.source, first.Receipt); err != nil {
		t.Fatal(err)
	}
	source, err := LoadNodeFileBundle(ctx, fixture.source, first.SourceBundle)
	if err != nil {
		t.Fatal(err)
	}
	mainSource := nodeBundleFileData(t, ctx, fixture.source, source, generatedNodeMainPath)
	if bytes.Contains(mainSource, []byte("BuildTargetReducer")) ||
		bytes.Contains(mainSource, []byte("RepositoryRoot")) ||
		bytes.Contains(mainSource, []byte("LauncherDir")) {
		t.Fatal("complete node still compiles or launches a reducer from an ambient repository")
	}
	sourceInputs, err := ExtractBuildInputs(mainSource)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := LoadNodeCompilationPlan(ctx, fixture.source, first.Plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(sourceInputs.Steps) != 1 || !sourceInputs.Steps[0].Compiler.Equals(plan.Compiler) ||
		len(sourceInputs.Steps[0].Sources) != 1 || !sourceInputs.Steps[0].Sources[0].Equals(first.Plan) {
		t.Fatalf("complete-node source build inputs = %#v", sourceInputs)
	}
	adapter := nodeBundleFileData(t, ctx, fixture.source, source, generatedRoleAdapterPath)
	if !bytes.Contains(adapter, []byte("compiledRoleReducer")) {
		t.Fatal("complete role node omits its statically linked role adapter")
	}

	// Executing the detached artifact far enough to parse its command line
	// proves that the executable bundle contains a runnable node rather than a
	// source-only receipt.
	executable, err := LoadNodeFileBundle(ctx, fixture.source, first.ExecutableBundle)
	if err != nil {
		t.Fatal(err)
	}
	executableBytes := nodeBundleFileData(t, ctx, fixture.source, executable, executable.Entry)
	executableInputs, err := ExtractBuildInputs(executableBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(executableInputs.Steps) != 2 ||
		!executableInputs.Steps[1].Compiler.Equals(toolchain) ||
		len(executableInputs.Steps[1].Sources) != 1 ||
		!executableInputs.Steps[1].Sources[0].Equals(first.SourceBundle) {
		t.Fatalf("complete-node executable build inputs = %#v", executableInputs)
	}
	directory := t.TempDir()
	if err := executable.Materialize(ctx, fixture.source, directory); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(ctx, filepath.Join(directory, executable.Entry))
	output, runErr := command.CombinedOutput()
	if runErr == nil || !bytes.Contains(output, []byte("-config is required")) {
		t.Fatalf("detached node startup = %v, output %q", runErr, output)
	}
}

func TestCompileNodeBuildsWASIP1CompleteRole(t *testing.T) {
	runtimePath, err := exec.LookPath("wasmtime")
	if err != nil {
		t.Skip("wasmtime is required for the WASI complete-node test")
	}
	ctx := context.Background()
	fixture := prepareGeneratedWorkflowFixture(t, ctx, false)
	sources, err := BootstrapLibgridSourcesV2(ctx, fixture.source)
	if err != nil {
		t.Fatal(err)
	}
	protocols, err := BootstrapNodeV2Protocols(ctx, fixture.source)
	if err != nil {
		t.Fatal(err)
	}
	toolchain, err := BootstrapWASINodeToolchain(ctx, fixture.source, runtimePath)
	if err != nil {
		t.Fatal(err)
	}
	result, err := CompileNode(ctx, fixture.source, NodeBuildRequest{
		Program: fixture.workflow.Image.Descriptor, ISA: fixture.workflow.Builtins.ISA,
		Subject:        fixture.workflow.Roles["accounting"].CID,
		Implementation: fixture.artifacts["accounting"], Libgrid: sources.Node.CID,
		Mode: NodeBuildRole, Backend: protocols.GoBackend, Target: protocols.WASIP1,
		Toolchain: toolchain,
	})
	if err != nil {
		t.Fatal(err)
	}
	source, err := LoadNodeFileBundle(ctx, fixture.source, result.SourceBundle)
	if err != nil {
		t.Fatal(err)
	}
	mainSource := nodeBundleFileData(t, ctx, fixture.source, source, generatedNodeMainPath)
	if bytes.Contains(mainSource, []byte(`"net"`)) ||
		!nodeBundleHasPath(source, generatedWASITransport) || !nodeBundleHasPath(source, generatedStreamHost) {
		t.Fatal("WASI source bundle does not isolate stream primitives from the semantic module")
	}
	executable, err := LoadNodeFileBundle(ctx, fixture.source, result.ExecutableBundle)
	if err != nil {
		t.Fatal(err)
	}
	module := nodeBundleFileData(t, ctx, fixture.source, executable, generatedNodeWASMPath)
	if len(module) < 4 || !bytes.Equal(module[:4], []byte{0x00, 0x61, 0x73, 0x6d}) {
		t.Fatal("WASI executable bundle omits a WebAssembly module")
	}
	moduleInputs, err := ExtractBuildInputs(module)
	if err != nil {
		t.Fatal(err)
	}
	hostInputs, err := ExtractBuildInputs(nodeBundleFileData(t, ctx, fixture.source, executable, executable.Entry))
	if err != nil {
		t.Fatal(err)
	}
	for name, inputs := range map[string]BuildInputs{"WASI module": moduleInputs, "native host": hostInputs} {
		if len(inputs.Steps) != 2 || !inputs.Steps[1].Compiler.Equals(toolchain) ||
			len(inputs.Steps[1].Sources) != 1 || !inputs.Steps[1].Sources[0].Equals(result.SourceBundle) {
			t.Fatalf("%s build inputs = %#v", name, inputs)
		}
	}
	directory := t.TempDir()
	if err := executable.Materialize(ctx, fixture.source, directory); err != nil {
		t.Fatal(err)
	}
	// The primitive host reads only enough deployment data to preopen the
	// directories required by WASI Preview 1. A valid configuration with a
	// deliberately missing launch CAR therefore proves that execution crossed
	// the host boundary and reached the generated semantic module.
	storeDirectory := filepath.Join(directory, "store")
	if err := os.MkdirAll(storeDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	missingBootstrap := filepath.Join(directory, "missing.car")
	configPath := filepath.Join(directory, "node.json")
	config, err := json.Marshal(autonomousConfig{
		Store: storeDirectory, Listen: "127.0.0.1:0", Run: "unreached",
		Key: filepath.Join(directory, "node.key"), BootstrapCAR: missingBootstrap,
		Ready: filepath.Join(directory, "ready"), RetryMillis: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, config, 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(
		ctx, filepath.Join(directory, executable.Entry),
		"-wasmtime", runtimePath, "-config", configPath,
	)
	command.Env = append(os.Environ(), "GOWORK=off")
	output, runErr := command.CombinedOutput()
	if runErr == nil || !bytes.Contains(output, []byte("import checked launch CAR")) {
		t.Fatalf("WASI complete-node startup = %v, output %q", runErr, output)
	}
}

func TestCompileNodeBuildsCompleteGoService(t *testing.T) {
	ctx := context.Background()
	fixture := prepareGeneratedWorkflowFixture(t, ctx, false)
	sources, err := BootstrapLibgridSourcesV2(ctx, fixture.source)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := BootstrapTargets(ctx, fixture.source)
	if err != nil {
		t.Fatal(err)
	}
	protocols, err := BootstrapNodeV2Protocols(ctx, fixture.source)
	if err != nil {
		t.Fatal(err)
	}
	service := sources.Services["service.carrier-b"]
	implementation, err := CompileServiceTarget(ctx, fixture.source, ServiceTargetBuildRequest{
		Module: service.CID, Backend: targets.GoSource, Target: targets.GoPortable,
	})
	if err != nil {
		t.Fatal(err)
	}
	toolchain, err := BootstrapGoNodeToolchain(ctx, fixture.source)
	if err != nil {
		t.Fatal(err)
	}
	result, err := CompileNode(ctx, fixture.source, NodeBuildRequest{
		Program: fixture.workflow.Image.Descriptor, ISA: fixture.workflow.Builtins.ISA,
		Subject: fixture.agentKeys["carrier-b"], Implementation: implementation.Artifact,
		ServiceModule: service.CID, Libgrid: sources.Node.CID, Mode: NodeBuildService,
		Backend: protocols.GoBackend, Target: protocols.LinuxAMD64, Toolchain: toolchain,
	})
	if err != nil {
		t.Fatal(err)
	}
	source, err := LoadNodeFileBundle(ctx, fixture.source, result.SourceBundle)
	if err != nil {
		t.Fatal(err)
	}
	serviceSource := nodeBundleFileData(t, ctx, fixture.source, source, generatedServicePath)
	if !bytes.Contains(serviceSource, []byte(`case "carrier-b-deliver"`)) ||
		bytes.Contains(serviceSource, []byte("BuildServiceTarget")) {
		t.Fatal("complete service node does not contain its compiled service behavior")
	}
	// CID values can appear at any depth in a service reply. They must reuse
	// the generated node's checked parser instead of introducing an import that
	// is unused for the common scalar-only service module.
	linked := fixture.workflow.Roles["carrier-b"].CID
	rendered, err := renderGoServiceValue(List(Text("carrier"), Link(linked)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendered, `parseCID("`+linked.String()+`", "compiled service payload")`) ||
		strings.Contains(rendered, "cid.MustParse") {
		t.Fatalf("CID-valued service payload = %q", rendered)
	}
}

// nodeBundleFileData keeps the assertions above focused on compiler behavior
// while still loading every byte through its checked content address.
func nodeBundleFileData(t *testing.T, ctx context.Context, store Store, bundle NodeFileBundle, path string) []byte {
	t.Helper()
	for _, file := range bundle.Files {
		if file.Path == path {
			data, err := readExact(ctx, store, file.Content)
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
	}
	t.Fatalf("node bundle omits %s", path)
	return nil
}

func nodeBundleHasPath(bundle NodeFileBundle, path string) bool {
	for _, file := range bundle.Files {
		if file.Path == path {
			return true
		}
	}
	return false
}
