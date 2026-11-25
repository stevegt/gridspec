package gridmachine

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/ipfs/go-cid"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/promisegrid/gridspec/gridwire"
)

const (
	serviceTargetArtifactPath   = "protocols/service-target-artifact-v1.md"
	serviceTargetReceiptPath    = "protocols/service-target-build-receipt-v1.md"
	serviceTargetCompilerPath   = "protocols/service-aot-compiler-v1.md"
	serviceTargetCompilerV2Path = "protocols/service-aot-compiler-v2.md"
)

type ServiceTargetProtocols struct {
	Artifact   cid.Cid
	Receipt    cid.Cid
	Compiler   cid.Cid
	CompilerV2 cid.Cid
}

type ServiceTargetArtifact struct {
	CID         cid.Cid
	Module      cid.Cid
	Compiler    cid.Cid
	Backend     cid.Cid
	Target      cid.Cid
	Source      cid.Cid
	SourceMap   cid.Cid
	Conformance cid.Cid
}

type ServiceTargetBuildReceipt struct {
	CID         cid.Cid
	Artifact    cid.Cid
	Module      cid.Cid
	Compiler    cid.Cid
	Backend     cid.Cid
	Target      cid.Cid
	Source      cid.Cid
	SourceMap   cid.Cid
	Conformance cid.Cid
}

type ServiceTargetBuildRequest struct {
	Module  cid.Cid
	Backend cid.Cid
	Target  cid.Cid
}

type ServiceTargetBuildResult struct {
	Artifact  cid.Cid
	Receipt   cid.Cid
	Source    cid.Cid
	SourceMap cid.Cid
}

type ServiceTargetResult struct {
	Status  SideEffectStatus
	Payload Value
}

type ServiceTarget interface {
	Evaluate(context.Context, string, int) (ServiceTargetResult, error)
}

type ServiceTargetOptions struct {
	Directory string
	Go        string
	CC        string
	Clang     string
	WASMLD    string
	RustC     string
}

func ServiceTargetProtocolCIDs() (ServiceTargetProtocols, error) {
	paths := []string{serviceTargetArtifactPath, serviceTargetReceiptPath, serviceTargetCompilerPath, serviceTargetCompilerV2Path}
	values := make([]cid.Cid, len(paths))
	for index, path := range paths {
		data, err := protocolFS.ReadFile(path)
		if err != nil {
			return ServiceTargetProtocols{}, err
		}
		values[index], err = gridwire.RawCID(data)
		if err != nil {
			return ServiceTargetProtocols{}, err
		}
	}
	return ServiceTargetProtocols{Artifact: values[0], Receipt: values[1], Compiler: values[2], CompilerV2: values[3]}, nil
}

func BootstrapServiceTargets(ctx context.Context, store Store) (ServiceTargetProtocols, error) {
	if store == nil {
		return ServiceTargetProtocols{}, fmt.Errorf("store is required")
	}
	protocols, err := ServiceTargetProtocolCIDs()
	if err != nil {
		return ServiceTargetProtocols{}, err
	}
	for index, path := range []string{serviceTargetArtifactPath, serviceTargetReceiptPath, serviceTargetCompilerPath, serviceTargetCompilerV2Path} {
		data, err := protocolFS.ReadFile(path)
		if err != nil {
			return ServiceTargetProtocols{}, err
		}
		value := []cid.Cid{protocols.Artifact, protocols.Receipt, protocols.Compiler, protocols.CompilerV2}[index]
		if err := store.Put(ctx, value, data); err != nil {
			return ServiceTargetProtocols{}, err
		}
	}
	return protocols, nil
}

func CompileServiceTarget(ctx context.Context, store Store, request ServiceTargetBuildRequest) (ServiceTargetBuildResult, error) {
	if store == nil || !request.Module.Defined() || !request.Backend.Defined() || !request.Target.Defined() {
		return ServiceTargetBuildResult{}, fmt.Errorf("complete service target request is required")
	}
	protocols, err := BootstrapServiceTargets(ctx, store)
	if err != nil {
		return ServiceTargetBuildResult{}, err
	}
	targets, err := BootstrapTargets(ctx, store)
	if err != nil {
		return ServiceTargetBuildResult{}, err
	}
	if err := validateServiceTargetSelection(targets, request.Backend, request.Target); err != nil {
		return ServiceTargetBuildResult{}, err
	}
	module, err := LoadGridModule(ctx, store, request.Module)
	if err != nil {
		return ServiceTargetBuildResult{}, err
	}
	behavior, err := CompileServiceBehavior(module)
	if err != nil {
		return ServiceTargetBuildResult{}, err
	}
	compiler, err := serviceCompilerForBackend(protocols, targets, request.Backend)
	if err != nil {
		return ServiceTargetBuildResult{}, err
	}
	source, err := renderServiceTarget(behavior, targets, request.Backend)
	if err != nil {
		return ServiceTargetBuildResult{}, err
	}
	// A service target is derived from the stored module and its original
	// Gridasm source under the selected backend and target documents. Embed
	// those identities in the source itself before assigning its CID.
	inputs, err := appendCompileStep(BuildInputs{}, []cid.Cid{
		module.CID, module.Source, request.Backend, request.Target,
	}, compiler)
	if err != nil {
		return ServiceTargetBuildResult{}, err
	}
	comment := "//"
	if request.Backend.Equals(targets.WAT) {
		comment = ";;"
	}
	source, err = embedBuildInputsText(source, comment, inputs)
	if err != nil {
		return ServiceTargetBuildResult{}, err
	}
	sourceCID, err := gridwire.RawCID(source)
	if err != nil {
		return ServiceTargetBuildResult{}, err
	}
	if err := store.Put(ctx, sourceCID, source); err != nil {
		return ServiceTargetBuildResult{}, err
	}
	handle := module.Functions[0]
	sourceMap, err := PutNodeSourceMap(ctx, store, []NodeSourceMapEntry{{
		Generated: "service.handle", Class: NodeSourceGridasm, Source: module.Source,
		Function: handle.Name, StartLine: uint64(handle.Line), EndLine: uint64(handle.EndLine),
	}})
	if err != nil {
		return ServiceTargetBuildResult{}, err
	}
	conformance, err := NodeConformanceCID()
	if err != nil {
		return ServiceTargetBuildResult{}, err
	}
	artifact, err := putServiceTargetArtifact(ctx, store, ServiceTargetArtifact{
		Module: module.CID, Compiler: compiler, Backend: request.Backend,
		Target: request.Target, Source: sourceCID, SourceMap: sourceMap, Conformance: conformance,
	})
	if err != nil {
		return ServiceTargetBuildResult{}, err
	}
	receipt, err := putServiceTargetReceipt(ctx, store, ServiceTargetBuildReceipt{Artifact: artifact.CID})
	if err != nil {
		return ServiceTargetBuildResult{}, err
	}
	return ServiceTargetBuildResult{Artifact: artifact.CID, Receipt: receipt.CID, Source: sourceCID, SourceMap: sourceMap}, nil
}

func validateServiceTargetSelection(targets TargetBuiltins, backend, target cid.Cid) error {
	switch {
	case backend.Equals(targets.GoSource) && target.Equals(targets.GoPortable):
	case backend.Equals(targets.FreestandingC) && (target.Equals(targets.NativeC11) || target.Equals(targets.WASM32)):
	case backend.Equals(targets.RustSource) && target.Equals(targets.NativeRust):
	case backend.Equals(targets.WAT) && target.Equals(targets.WASM32):
	default:
		return fmt.Errorf("unsupported service backend and target pair")
	}
	return nil
}

func serviceCompilerForBackend(protocols ServiceTargetProtocols, targets TargetBuiltins, backend cid.Cid) (cid.Cid, error) {
	if backend.Equals(targets.WAT) {
		return protocols.CompilerV2, nil
	}
	if backend.Equals(targets.GoSource) || backend.Equals(targets.FreestandingC) || backend.Equals(targets.RustSource) {
		return protocols.Compiler, nil
	}
	return cid.Undef, fmt.Errorf("unsupported service backend")
}

func putServiceTargetArtifact(ctx context.Context, store Store, value ServiceTargetArtifact) (ServiceTargetArtifact, error) {
	protocols, err := BootstrapServiceTargets(ctx, store)
	if err != nil {
		return ServiceTargetArtifact{}, err
	}
	fields := []cid.Cid{value.Module, value.Compiler, value.Backend, value.Target, value.Source, value.SourceMap, value.Conformance}
	targets, err := TargetCIDs()
	if err != nil {
		return ServiceTargetArtifact{}, err
	}
	compiler, err := serviceCompilerForBackend(protocols, targets, value.Backend)
	if err != nil || !value.Compiler.Equals(compiler) {
		return ServiceTargetArtifact{}, fmt.Errorf("service target selects another compiler")
	}
	for _, field := range fields {
		if !field.Defined() {
			return ServiceTargetArtifact{}, fmt.Errorf("complete service target artifact is required")
		}
		if _, err := readExact(ctx, store, field); err != nil {
			return ServiceTargetArtifact{}, err
		}
	}
	value.CID, err = putGrid(ctx, store, protocols.Artifact, encodeDefinedCIDSlots(fields)...)
	return value, err
}

func LoadServiceTargetArtifact(ctx context.Context, store Store, blockCID cid.Cid) (ServiceTargetArtifact, error) {
	protocols, err := ServiceTargetProtocolCIDs()
	if err != nil {
		return ServiceTargetArtifact{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return ServiceTargetArtifact{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Artifact, 7)
	if err != nil {
		return ServiceTargetArtifact{}, err
	}
	value := ServiceTargetArtifact{CID: blockCID}
	fields := []*cid.Cid{&value.Module, &value.Compiler, &value.Backend, &value.Target, &value.Source, &value.SourceMap, &value.Conformance}
	for _, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[0])
		envelope.Slots = envelope.Slots[1:]
		if err != nil {
			return ServiceTargetArtifact{}, err
		}
	}
	module, err := LoadGridModule(ctx, store, value.Module)
	if err != nil {
		return ServiceTargetArtifact{}, err
	}
	behavior, err := CompileServiceBehavior(module)
	if err != nil {
		return ServiceTargetArtifact{}, err
	}
	targets, err := TargetCIDs()
	if err != nil || validateServiceTargetSelection(targets, value.Backend, value.Target) != nil {
		return ServiceTargetArtifact{}, fmt.Errorf("invalid service target selection")
	}
	compiler, compilerErr := serviceCompilerForBackend(protocols, targets, value.Backend)
	if compilerErr != nil || !value.Compiler.Equals(compiler) {
		return ServiceTargetArtifact{}, fmt.Errorf("service target selects another compiler")
	}
	want, err := renderServiceTarget(behavior, targets, value.Backend)
	if err != nil {
		return ServiceTargetArtifact{}, err
	}
	legacySource := bytes.Clone(want)
	inputs, err := appendCompileStep(BuildInputs{}, []cid.Cid{
		module.CID, module.Source, value.Backend, value.Target,
	}, compiler)
	if err != nil {
		return ServiceTargetArtifact{}, err
	}
	comment := "//"
	if value.Backend.Equals(targets.WAT) {
		comment = ";;"
	}
	want, err = embedBuildInputsText(want, comment, inputs)
	if err != nil {
		return ServiceTargetArtifact{}, err
	}
	// Service artifacts produced before embedded build inputs remain loadable;
	// new compilation always emits and verifies the annotated form.
	got, err := readExact(ctx, store, value.Source)
	if err != nil || !bytes.Equal(got, legacySource) && !bytes.Equal(got, want) {
		return ServiceTargetArtifact{}, fmt.Errorf("service target source differs from compiler output")
	}
	if _, err := LoadNodeSourceMap(ctx, store, value.SourceMap); err != nil {
		return ServiceTargetArtifact{}, err
	}
	return value, nil
}

func putServiceTargetReceipt(ctx context.Context, store Store, value ServiceTargetBuildReceipt) (ServiceTargetBuildReceipt, error) {
	protocols, err := BootstrapServiceTargets(ctx, store)
	if err != nil {
		return ServiceTargetBuildReceipt{}, err
	}
	artifact, err := LoadServiceTargetArtifact(ctx, store, value.Artifact)
	if err != nil {
		return ServiceTargetBuildReceipt{}, err
	}
	value = ServiceTargetBuildReceipt{
		Artifact: artifact.CID, Module: artifact.Module, Compiler: artifact.Compiler,
		Backend: artifact.Backend, Target: artifact.Target, Source: artifact.Source,
		SourceMap: artifact.SourceMap, Conformance: artifact.Conformance,
	}
	fields := []cid.Cid{value.Artifact, value.Module, value.Compiler, value.Backend, value.Target, value.Source, value.SourceMap, value.Conformance}
	value.CID, err = putGrid(ctx, store, protocols.Receipt, encodeDefinedCIDSlots(fields)...)
	return value, err
}

func LoadServiceTargetBuildReceipt(ctx context.Context, store Store, blockCID cid.Cid) (ServiceTargetBuildReceipt, error) {
	protocols, err := ServiceTargetProtocolCIDs()
	if err != nil {
		return ServiceTargetBuildReceipt{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return ServiceTargetBuildReceipt{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Receipt, 8)
	if err != nil {
		return ServiceTargetBuildReceipt{}, err
	}
	value := ServiceTargetBuildReceipt{CID: blockCID}
	fields := []*cid.Cid{&value.Artifact, &value.Module, &value.Compiler, &value.Backend, &value.Target, &value.Source, &value.SourceMap, &value.Conformance}
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return ServiceTargetBuildReceipt{}, err
		}
	}
	artifact, err := LoadServiceTargetArtifact(ctx, store, value.Artifact)
	if err != nil {
		return ServiceTargetBuildReceipt{}, err
	}
	if !value.Module.Equals(artifact.Module) || !value.Compiler.Equals(artifact.Compiler) || !value.Backend.Equals(artifact.Backend) ||
		!value.Target.Equals(artifact.Target) || !value.Source.Equals(artifact.Source) || !value.SourceMap.Equals(artifact.SourceMap) ||
		!value.Conformance.Equals(artifact.Conformance) {
		return ServiceTargetBuildReceipt{}, fmt.Errorf("service target receipt differs from artifact")
	}
	return value, nil
}

func renderServiceTarget(behavior ServiceBehavior, targets TargetBuiltins, backend cid.Cid) ([]byte, error) {
	if backend.Equals(targets.GoSource) {
		return renderGoServiceTarget(behavior), nil
	}
	if backend.Equals(targets.FreestandingC) {
		return renderCServiceTarget(behavior), nil
	}
	if backend.Equals(targets.RustSource) {
		return renderRustServiceTarget(behavior), nil
	}
	if backend.Equals(targets.WAT) {
		return renderWATServiceTarget(behavior)
	}
	return nil, fmt.Errorf("unsupported service backend")
}

func renderWATServiceTarget(behavior ServiceBehavior) ([]byte, error) {
	var source strings.Builder
	source.WriteString(";; Code generated by the content-addressed Grid service compiler; DO NOT EDIT.\n")
	source.WriteString("(module\n")
	source.WriteString("  (func $grid_service (export \"grid_service\") (param $effect i32) (param $invocation i32) (result i64)\n")
	source.WriteString("    (local $status i32)\n")
	for index, rule := range behavior.Rules {
		if rule.Payload.Kind != ValueNull && rule.Payload.Kind != ValueInt {
			return nil, fmt.Errorf("WAT service target does not support payload kind %q", rule.Payload.Kind)
		}
		if rule.Payload.Kind == ValueInt && (rule.Payload.Int < -(1<<47) || rule.Payload.Int > (1<<47)-1) {
			return nil, fmt.Errorf("WAT service payload is outside the signed 48-bit ABI range")
		}
		fmt.Fprintf(&source, "    local.get $effect\n    i32.const %d\n    i32.eq\n    if\n", index)
		source.WriteString("      local.get $invocation\n      i32.const 0\n      i32.lt_s\n      if\n        i64.const 0\n        return\n      end\n")
		for position, status := range rule.Statuses {
			if position < len(rule.Statuses)-1 {
				fmt.Fprintf(&source, "      local.get $invocation\n      i32.const %d\n      i32.eq\n      if\n", position)
			}
			fmt.Fprintf(&source, "        i32.const %d\n        local.set $status\n", serviceStatusCode(status))
			if position < len(rule.Statuses)-1 {
				source.WriteString("      else\n")
			}
		}
		for position := 0; position < len(rule.Statuses)-1; position++ {
			source.WriteString("      end\n")
		}
		payloadKind, payloadValue := int64(0), int64(0)
		if rule.Payload.Kind == ValueInt {
			payloadKind, payloadValue = 1, rule.Payload.Int
		}
		fmt.Fprintf(&source, "      i64.const %d\n      i64.const 16\n      i64.shl\n      i64.const %d\n      i64.const 8\n      i64.shl\n      i64.or\n      local.get $status\n      i64.extend_i32_u\n      i64.or\n      return\n    end\n", payloadValue, payloadKind)
	}
	source.WriteString("    i64.const 0\n  )\n)\n")
	return []byte(source.String()), nil
}

func serviceStatusCode(status SideEffectStatus) int {
	switch status {
	case SideEffectSuccess:
		return 1
	case SideEffectFailed:
		return 2
	case SideEffectUnknown:
		return 3
	default:
		return 0
	}
}

func serviceRuleExpression(rule ServiceRule, language string) string {
	statuses := make([]string, len(rule.Statuses))
	for index, status := range rule.Statuses {
		statuses[index] = strconv.Itoa(serviceStatusCode(status))
	}
	payloadKind, payloadInt := 0, int64(0)
	if rule.Payload.Kind == ValueInt {
		payloadKind, payloadInt = 1, rule.Payload.Int
	}
	last := len(statuses) - 1
	switch language {
	case "go":
		return fmt.Sprintf("{ statuses := []int{%s}; if count >= len(statuses) { count = %d }; return statuses[count], %d, %d }", strings.Join(statuses, ", "), last, payloadKind, payloadInt)
	case "c":
		return fmt.Sprintf("{ static const int statuses[] = {%s}; if (count > %d) count = %d; return pack(statuses[count], %d, %d); }", strings.Join(statuses, ", "), last, last, payloadKind, payloadInt)
	case "rust":
		return fmt.Sprintf("{ let statuses = [%s]; let position = if count >= statuses.len() { %d } else { count }; return (statuses[position], %d, %d); }", strings.Join(statuses, ", "), last, payloadKind, payloadInt)
	default:
		panic(language)
	}
}

func renderGoServiceTarget(behavior ServiceBehavior) []byte {
	var source strings.Builder
	source.WriteString("package main\n\nimport (\"fmt\"; \"os\"; \"strconv\")\n\n")
	source.WriteString("func evaluate(effect, count int) (int, int, int64) { switch effect {\n")
	for index, rule := range behavior.Rules {
		fmt.Fprintf(&source, "case %d: %s\n", index, serviceRuleExpression(rule, "go"))
	}
	source.WriteString("}; return 0, 0, 0 }\n")
	source.WriteString("func main() { if len(os.Args) != 3 { os.Exit(2) }; effect, e1 := strconv.Atoi(os.Args[1]); count, e2 := strconv.Atoi(os.Args[2]); if e1 != nil || e2 != nil || count < 0 { os.Exit(2) }; status, kind, value := evaluate(effect, count); fmt.Printf(\"%d %d %d\\n\", status, kind, value) }\n")
	return []byte(source.String())
}

func renderCServiceTarget(behavior ServiceBehavior) []byte {
	var source strings.Builder
	source.WriteString("#include <stdint.h>\n#ifndef GRID_SERVICE_WASM\n#include <stdio.h>\n#include <stdlib.h>\n#endif\n")
	source.WriteString("static uint64_t pack(int status, int kind, int64_t value) { return ((uint64_t)value << 16) | ((uint64_t)kind << 8) | (uint64_t)status; }\n")
	source.WriteString("uint64_t grid_service(int effect, int count) { switch (effect) {\n")
	for index, rule := range behavior.Rules {
		fmt.Fprintf(&source, "case %d: %s\n", index, serviceRuleExpression(rule, "c"))
	}
	source.WriteString("default: return 0; } }\n")
	source.WriteString("#ifndef GRID_SERVICE_WASM\nint main(int argc, char **argv) { if (argc != 3) return 2; int effect = atoi(argv[1]), count = atoi(argv[2]); uint64_t value = grid_service(effect, count); printf(\"%u %u %lld\\n\", (unsigned)(value & 255), (unsigned)((value >> 8) & 255), (long long)((int64_t)value >> 16)); return 0; }\n#endif\n")
	return []byte(source.String())
}

func renderRustServiceTarget(behavior ServiceBehavior) []byte {
	var source strings.Builder
	source.WriteString("use std::env;\nfn evaluate(effect: usize, count: usize) -> (i32, i32, i64) { match effect {\n")
	for index, rule := range behavior.Rules {
		fmt.Fprintf(&source, "%d => %s,\n", index, serviceRuleExpression(rule, "rust"))
	}
	source.WriteString("_ => (0, 0, 0), } }\n")
	source.WriteString("fn main() { let args: Vec<String> = env::args().collect(); if args.len() != 3 { std::process::exit(2); }; let effect: usize = args[1].parse().unwrap(); let count: usize = args[2].parse().unwrap(); let (status, kind, value) = evaluate(effect, count); println!(\"{} {} {}\", status, kind, value); }\n")
	return []byte(source.String())
}

func BuildServiceTarget(ctx context.Context, store Store, artifactCID cid.Cid, options ServiceTargetOptions) (ServiceTarget, error) {
	if options.Directory == "" {
		return nil, fmt.Errorf("service target directory is required")
	}
	artifact, err := ResolveServiceTargetArtifact(ctx, store, artifactCID)
	if err != nil {
		return nil, err
	}
	module, err := LoadGridModule(ctx, store, artifact.Module)
	if err != nil {
		return nil, err
	}
	behavior, err := CompileServiceBehavior(module)
	if err != nil {
		return nil, err
	}
	source, err := readExact(ctx, store, artifact.Source)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(options.Directory, 0o700); err != nil {
		return nil, err
	}
	targets, _ := TargetCIDs()
	wasmProtocols, err := WASMModuleCIDs()
	if err != nil {
		return nil, err
	}
	moduleArtifact, err := resolveWASMModuleForABI(ctx, store, artifactCID, wasmProtocols.ServiceABI)
	if err != nil {
		return nil, err
	}
	if moduleArtifact != nil {
		moduleBytes, err := readExact(ctx, store, moduleArtifact.Module)
		if err != nil {
			return nil, err
		}
		return instantiateWASMServiceTarget(ctx, moduleBytes, behavior)
	}
	if artifact.Backend.Equals(targets.GoSource) {
		return buildCommandServiceTarget(ctx, source, "service.go", options.Directory, options.Go, []string{"build", "-trimpath", "-buildvcs=false", "-o", "service-target", "service.go"}, behavior)
	}
	if artifact.Backend.Equals(targets.RustSource) {
		return buildCommandServiceTarget(ctx, source, "service.rs", options.Directory, options.RustC, []string{"--edition=2021", "-C", "opt-level=2", "service.rs", "-o", "service-target"}, behavior)
	}
	if artifact.Target.Equals(targets.NativeC11) {
		return buildCommandServiceTarget(ctx, source, "service.c", options.Directory, options.CC, []string{"-std=c11", "-O2", "-Wall", "-Wextra", "-Werror", "service.c", "-o", "service-target"}, behavior)
	}
	if artifact.Target.Equals(targets.WASM32) {
		return buildWASMServiceTarget(ctx, source, options, behavior)
	}
	return nil, fmt.Errorf("unsupported service target")
}

type commandServiceTarget struct {
	executable string
	directory  string
	behavior   ServiceBehavior
}

func buildCommandServiceTarget(ctx context.Context, source []byte, name, directory, compiler string, arguments []string, behavior ServiceBehavior) (ServiceTarget, error) {
	if compiler == "" {
		return nil, fmt.Errorf("service target compiler is required")
	}
	if err := os.WriteFile(filepath.Join(directory, name), source, 0o600); err != nil {
		return nil, err
	}
	command := exec.CommandContext(ctx, compiler, arguments...)
	command.Dir = directory
	if output, err := command.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("compile generated service target: %w\n%s", err, output)
	}
	return &commandServiceTarget{executable: filepath.Join(directory, "service-target"), directory: directory, behavior: behavior}, nil
}

func (target *commandServiceTarget) Evaluate(ctx context.Context, effect string, count int) (ServiceTargetResult, error) {
	index := sort.Search(len(target.behavior.Rules), func(index int) bool { return target.behavior.Rules[index].Effect >= effect })
	if index >= len(target.behavior.Rules) || target.behavior.Rules[index].Effect != effect || count < 0 {
		return ServiceTargetResult{}, fmt.Errorf("service target does not implement %q", effect)
	}
	command := exec.CommandContext(ctx, target.executable, strconv.Itoa(index), strconv.Itoa(count))
	command.Dir = target.directory
	output, err := command.CombinedOutput()
	if err != nil {
		return ServiceTargetResult{}, fmt.Errorf("run generated service target: %w: %s", err, output)
	}
	return decodeServiceTargetResult(string(output))
}

type wasmServiceTarget struct {
	runtime  wazero.Runtime
	module   api.Module
	function api.Function
	behavior ServiceBehavior
	mutex    sync.Mutex
}

func buildWASMServiceTarget(ctx context.Context, source []byte, options ServiceTargetOptions, behavior ServiceBehavior) (ServiceTarget, error) {
	if options.Clang == "" || options.WASMLD == "" {
		return nil, fmt.Errorf("clang and wasm-ld are required")
	}
	directory := options.Directory
	if err := os.WriteFile(filepath.Join(directory, "service.c"), source, 0o600); err != nil {
		return nil, err
	}
	object, modulePath := filepath.Join(directory, "service.o"), filepath.Join(directory, "service.wasm")
	compile := exec.CommandContext(ctx, options.Clang, "--target=wasm32", "-std=c11", "-O2", "-nostdlib", "-ffreestanding", "-DGRID_SERVICE_WASM=1", "-c", "service.c", "-o", object)
	compile.Dir = directory
	if output, err := compile.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("compile generated service WebAssembly: %w\n%s", err, output)
	}
	link := exec.CommandContext(ctx, options.WASMLD, "--no-entry", "--export=grid_service", object, "-o", modulePath)
	link.Dir = directory
	if output, err := link.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("link generated service WebAssembly: %w\n%s", err, output)
	}
	moduleBytes, err := os.ReadFile(modulePath)
	if err != nil {
		return nil, err
	}
	return instantiateWASMServiceTarget(ctx, moduleBytes, behavior)
}

func instantiateWASMServiceTarget(ctx context.Context, moduleBytes []byte, behavior ServiceBehavior) (ServiceTarget, error) {
	runtime := wazero.NewRuntime(ctx)
	module, err := runtime.Instantiate(ctx, moduleBytes)
	if err != nil {
		_ = runtime.Close(ctx)
		return nil, err
	}
	function := module.ExportedFunction("grid_service")
	if function == nil {
		return nil, fmt.Errorf("generated service WebAssembly lacks grid_service")
	}
	return &wasmServiceTarget{runtime: runtime, module: module, function: function, behavior: behavior}, nil
}

func (target *wasmServiceTarget) Evaluate(ctx context.Context, effect string, count int) (ServiceTargetResult, error) {
	index := sort.Search(len(target.behavior.Rules), func(index int) bool { return target.behavior.Rules[index].Effect >= effect })
	if index >= len(target.behavior.Rules) || target.behavior.Rules[index].Effect != effect || count < 0 {
		return ServiceTargetResult{}, fmt.Errorf("service target does not implement %q", effect)
	}
	target.mutex.Lock()
	defer target.mutex.Unlock()
	result, err := target.function.Call(ctx, uint64(index), uint64(count))
	if err != nil || len(result) != 1 {
		return ServiceTargetResult{}, fmt.Errorf("run generated service WebAssembly: %w", err)
	}
	status := int(result[0] & 255)
	kind := int((result[0] >> 8) & 255)
	value := int64(result[0]) >> 16
	return serviceTargetResult(status, kind, value)
}

func decodeServiceTargetResult(output string) (ServiceTargetResult, error) {
	var status, kind int
	var value int64
	if _, err := fmt.Sscanf(strings.TrimSpace(output), "%d %d %d", &status, &kind, &value); err != nil {
		return ServiceTargetResult{}, fmt.Errorf("decode generated service result: %w", err)
	}
	return serviceTargetResult(status, kind, value)
}

func serviceTargetResult(status, kind int, value int64) (ServiceTargetResult, error) {
	result := ServiceTargetResult{}
	switch status {
	case 1:
		result.Status = SideEffectSuccess
	case 2:
		result.Status = SideEffectFailed
	case 3:
		result.Status = SideEffectUnknown
	default:
		return ServiceTargetResult{}, fmt.Errorf("generated service returned invalid status %d", status)
	}
	switch kind {
	case 0:
		result.Payload = Null()
	case 1:
		result.Payload = Int(value)
	default:
		return ServiceTargetResult{}, fmt.Errorf("generated service returned invalid payload kind %d", kind)
	}
	return result, nil
}
