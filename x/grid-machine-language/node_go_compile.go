package gridmachine

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

//go:embed node_templates/go-node-v1.go.tmpl
var goNodeTemplate []byte

type NodeBuildMode string

const (
	NodeBuildRole    NodeBuildMode = "role"
	NodeBuildService NodeBuildMode = "service"
)

// NodeGoBuildRequest selects one autonomous Linux/amd64 Go node. For a role,
// Implementation is a verified TargetArtifact. For a service, it is a
// gridasm/module-v1 service module.
type NodeGoBuildRequest struct {
	Program        cid.Cid
	ISA            cid.Cid
	Subject        cid.Cid
	Implementation cid.Cid
	Libgrid        cid.Cid
	Mode           NodeBuildMode
	RepositoryRoot string
}

type NodeBuildResult struct {
	Artifact   cid.Cid
	Receipt    cid.Cid
	SourceMap  cid.Cid
	Source     cid.Cid
	Executable cid.Cid
}

type nodeCompiledRule struct {
	Effect      string   `json:"effect"`
	Statuses    []string `json:"statuses"`
	PayloadKind string   `json:"payload_kind"`
	PayloadInt  int64    `json:"payload_int"`
}

// CompileGoNode deterministically lowers maintained gridasm modules and one
// application implementation into generated Go source and a Linux/amd64
// executable. The compiler refuses unclassified generated functions.
func CompileGoNode(ctx context.Context, store Store, request NodeGoBuildRequest) (NodeBuildResult, error) {
	if store == nil || !request.Program.Defined() || !request.ISA.Defined() || !request.Subject.Defined() ||
		!request.Implementation.Defined() || !request.Libgrid.Defined() {
		return NodeBuildResult{}, fmt.Errorf("complete Go node build request is required")
	}
	protocols, err := BootstrapNodeProtocols(ctx, store)
	if err != nil {
		return NodeBuildResult{}, err
	}
	targets, err := BootstrapTargets(ctx, store)
	if err != nil {
		return NodeBuildResult{}, err
	}
	machine, err := LoadISAProgram(ctx, store, request.Program)
	if err != nil {
		return NodeBuildResult{}, err
	}
	if !machine.descriptor.ISA.Equals(request.ISA) {
		return NodeBuildResult{}, fmt.Errorf("node request selects another ISA")
	}
	libgrid, err := LoadGridModule(ctx, store, request.Libgrid)
	if err != nil {
		return NodeBuildResult{}, err
	}
	if err := validateLibgridNodeModule(libgrid); err != nil {
		return NodeBuildResult{}, err
	}

	var service GridModule
	var behavior ServiceBehavior
	switch request.Mode {
	case NodeBuildRole:
		implementation, err := LoadTargetArtifact(ctx, store, request.Implementation)
		if err != nil {
			return NodeBuildResult{}, err
		}
		if !implementation.Program.Equals(request.Program) || !implementation.ISA.Equals(request.ISA) ||
			!implementation.Role.Equals(request.Subject) {
			return NodeBuildResult{}, fmt.Errorf("role implementation selects another program, ISA, or role")
		}
	case NodeBuildService:
		service, err = LoadGridModule(ctx, store, request.Implementation)
		if err != nil {
			return NodeBuildResult{}, err
		}
		behavior, err = CompileServiceBehavior(service)
		if err != nil {
			return NodeBuildResult{}, err
		}
	default:
		return NodeBuildResult{}, fmt.Errorf("unsupported node mode %q", request.Mode)
	}
	if _, err := readExact(ctx, store, request.Subject); err != nil {
		return NodeBuildResult{}, err
	}

	source, err := renderGoNode(request, behavior)
	if err != nil {
		return NodeBuildResult{}, err
	}
	entries, err := mapGoNodeSource(source, libgrid, service, request.Mode)
	if err != nil {
		return NodeBuildResult{}, err
	}
	sourceCID, err := gridwire.RawCID(source)
	if err != nil {
		return NodeBuildResult{}, err
	}
	if err := store.Put(ctx, sourceCID, source); err != nil {
		return NodeBuildResult{}, err
	}
	sourceMap, err := PutNodeSourceMap(ctx, store, entries)
	if err != nil {
		return NodeBuildResult{}, err
	}
	executable, err := buildGeneratedGoNode(ctx, source, request.RepositoryRoot)
	if err != nil {
		return NodeBuildResult{}, err
	}
	executableCID, err := gridwire.RawCID(executable)
	if err != nil {
		return NodeBuildResult{}, err
	}
	if err := store.Put(ctx, executableCID, executable); err != nil {
		return NodeBuildResult{}, err
	}
	conformance, err := NodeConformanceCID()
	if err != nil {
		return NodeBuildResult{}, err
	}
	artifact, err := PutNodeArtifact(ctx, store, NodeArtifact{
		Program: request.Program, ISA: request.ISA, Subject: request.Subject,
		Implementation: request.Implementation, Libgrid: request.Libgrid,
		Compiler: protocols.Compiler, Backend: targets.GoSource, Target: targets.GoPortable,
		PrimitiveABI: protocols.Primitive, Source: sourceCID, SourceMap: sourceMap,
		Executable: executableCID, Conformance: conformance,
	})
	if err != nil {
		return NodeBuildResult{}, err
	}
	receipt, err := PutNodeBuildReceipt(ctx, store, NodeBuildReceipt{Artifact: artifact.CID})
	if err != nil {
		return NodeBuildResult{}, err
	}
	return NodeBuildResult{
		Artifact: artifact.CID, Receipt: receipt.CID, SourceMap: sourceMap,
		Source: sourceCID, Executable: executableCID,
	}, nil
}

func renderGoNode(request NodeGoBuildRequest, behavior ServiceBehavior) ([]byte, error) {
	rules := make([]nodeCompiledRule, 0, len(behavior.Rules))
	for _, rule := range behavior.Rules {
		compiled := nodeCompiledRule{Effect: rule.Effect, Statuses: make([]string, len(rule.Statuses))}
		for index, status := range rule.Statuses {
			compiled.Statuses[index] = string(status)
		}
		switch rule.Payload.Kind {
		case ValueNull:
			compiled.PayloadKind = string(ValueNull)
		case ValueInt:
			compiled.PayloadKind, compiled.PayloadInt = string(ValueInt), rule.Payload.Int
		default:
			return nil, fmt.Errorf("service %q payload kind %q is not supported by Go node v1", rule.Effect, rule.Payload.Kind)
		}
		rules = append(rules, compiled)
	}
	rulesJSON, err := json.Marshal(rules)
	if err != nil {
		return nil, err
	}
	roleArtifact, serviceModule := "", ""
	if request.Mode == NodeBuildRole {
		roleArtifact = request.Implementation.String()
	} else {
		serviceModule = request.Implementation.String()
	}
	replacements := map[string]string{
		"__MODE__":           strconv.Quote(string(request.Mode)),
		"__PROGRAM__":        strconv.Quote(request.Program.String()),
		"__ISA__":            strconv.Quote(request.ISA.String()),
		"__SUBJECT__":        strconv.Quote(request.Subject.String()),
		"__ROLE_ARTIFACT__":  strconv.Quote(roleArtifact),
		"__LIBGRID__":        strconv.Quote(request.Libgrid.String()),
		"__SERVICE_MODULE__": strconv.Quote(serviceModule),
		"__SERVICE_RULES__":  strconv.Quote(string(rulesJSON)),
	}
	source := string(goNodeTemplate)
	for placeholder, value := range replacements {
		source = strings.ReplaceAll(source, placeholder, value)
	}
	if strings.Contains(source, "__") {
		return nil, fmt.Errorf("Go node template contains an unresolved placeholder")
	}
	formatted, err := format.Source([]byte(source))
	if err != nil {
		return nil, fmt.Errorf("format generated Go node: %w", err)
	}
	return formatted, nil
}

func mapGoNodeSource(source []byte, libgrid, service GridModule, mode NodeBuildMode) ([]NodeSourceMapEntry, error) {
	file, err := parser.ParseFile(token.NewFileSet(), "node.go", source, 0)
	if err != nil {
		return nil, err
	}
	libgridFunctions := map[string]GridModuleFunction{}
	for _, function := range libgrid.Functions {
		libgridFunctions[function.Name] = function
	}
	var serviceHandle GridModuleFunction
	if mode == NodeBuildService {
		for _, function := range service.Functions {
			if function.Name == "handle" {
				serviceHandle = function
			}
		}
	}
	gridasm := map[string]string{
		"openRuntime": "recover", "runtime.run": "run", "runtime.serve": "receive",
		"runtime.handleConnection": "receive", "runtime.ensureInitialDelivery": "run",
		"runtime.processInbox": "dispatch", "runtime.processRoleMessage": "dispatch",
		"runtime.queueMessage": "queue-outgoing", "runtime.sendPending": "retry",
		"runtime.sendRecord": "send", "runtime.route": "dispatch",
	}
	primitive := map[string]bool{
		"parseCID": true, "parseOptionalCID": true, "runtime.inboxPending": true,
		"runtime.inboxProcessed": true, "runtime.outboxPending": true,
		"runtime.outboxSent": true, "writeOnce": true,
	}
	scaffold := map[string]bool{"main": true, "fatalf": true, "runtime.maybeFault": true}
	entries := make([]NodeSourceMapEntry, 0)
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok {
			continue
		}
		name := function.Name.Name
		if function.Recv != nil {
			name = receiverName(function.Recv.List[0].Type) + "." + name
		}
		entry := NodeSourceMapEntry{Generated: name}
		if sourceFunction, found := gridasm[name]; found {
			mapped, found := libgridFunctions[sourceFunction]
			if !found {
				return nil, fmt.Errorf("generated function %s maps to missing libgrid function %s", name, sourceFunction)
			}
			entry.Class, entry.Source, entry.Function = NodeSourceGridasm, libgrid.Source, mapped.Name
			entry.StartLine, entry.EndLine = uint64(mapped.Line), uint64(mapped.EndLine)
		} else if name == "runtime.processServiceMessage" || name == "runtime.serviceCount" {
			if mode == NodeBuildService {
				entry.Class, entry.Source, entry.Function = NodeSourceGridasm, service.Source, serviceHandle.Name
				entry.StartLine, entry.EndLine = uint64(serviceHandle.Line), uint64(serviceHandle.EndLine)
			} else {
				mapped := libgridFunctions["dispatch"]
				entry.Class, entry.Source, entry.Function = NodeSourceGridasm, libgrid.Source, mapped.Name
				entry.StartLine, entry.EndLine = uint64(mapped.Line), uint64(mapped.EndLine)
			}
		} else if primitive[name] {
			entry.Class = NodeSourcePrimitive
		} else if scaffold[name] {
			entry.Class = NodeSourceScaffold
		} else {
			return nil, fmt.Errorf("generated Go function %q has no gridasm, primitive, or scaffold mapping", name)
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(left, right int) bool { return entries[left].Generated < entries[right].Generated })
	return entries, nil
}

func receiverName(expression ast.Expr) string {
	switch value := expression.(type) {
	case *ast.Ident:
		return value.Name
	case *ast.StarExpr:
		return receiverName(value.X)
	default:
		return "unknown"
	}
}

func buildGeneratedGoNode(ctx context.Context, source []byte, repositoryRoot string) ([]byte, error) {
	var err error
	if repositoryRoot == "" {
		repositoryRoot, err = findGoModuleRoot()
		if err != nil {
			return nil, err
		}
	}
	temporary, err := os.MkdirTemp("", "grid-go-node-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(temporary)
	sourcePath := filepath.Join(temporary, "node.go")
	executablePath := filepath.Join(temporary, "node")
	if err := os.WriteFile(sourcePath, source, 0o600); err != nil {
		return nil, err
	}
	command := exec.CommandContext(ctx, "go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-buildid=", "-o", executablePath, sourcePath)
	command.Dir = repositoryRoot
	command.Env = replaceBuildEnvironment(os.Environ(), map[string]string{
		"CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": "amd64", "GOTOOLCHAIN": "local",
	})
	if output, err := command.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("build generated Go node: %w\n%s", err, output)
	}
	return os.ReadFile(executablePath)
}

func replaceBuildEnvironment(environment []string, values map[string]string) []string {
	result := make([]string, 0, len(environment)+len(values))
	for _, item := range environment {
		name := item
		if index := strings.IndexByte(item, '='); index >= 0 {
			name = item[:index]
		}
		if _, replaced := values[name]; !replaced {
			result = append(result, item)
		}
	}
	for name, value := range values {
		result = append(result, name+"="+value)
	}
	sort.Strings(result)
	return result
}
