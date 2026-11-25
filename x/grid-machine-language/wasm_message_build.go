package gridmachine

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/fxamacker/cbor/v2"
	"github.com/ipfs/go-cid"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/promisegrid/gridspec/gridwire"
)

const (
	targetStepV1MemoryPages     = uint32(4)
	targetStepV1RequestPointer  = uint32(0)
	targetStepV1ResponsePointer = uint32(65536)
	targetStepV1WireCapacity    = uint32(65536)
	targetStepV1TablePointer    = uint32(131072)
	// The optional Component adapter returns a result<list<u8>, list<u8>>
	// through this final twelve-byte Canonical ABI record. Reserving it keeps
	// the executable core ABI and WIT view byte-for-byte equivalent.
	targetStepV1ComponentReturnPointer = uint32(targetStepV1MemoryPages*65536 - 12)
)

type targetStepV1CompiledMapping struct {
	entry          TargetStepV1SourceMapEntry
	request        []byte
	response       []byte
	requestOffset  uint32
	responseOffset uint32
}

// BuildTargetStepV1Module validates a finite canonical-message program,
// renders deterministic WAT, assembles it with the pinned tool, validates the
// no-import module, and publishes the complete derivation through CAS.
func BuildTargetStepV1Module(
	ctx context.Context,
	store Store,
	request TargetStepV1BuildRequest,
	assembler WATAssembler,
) (TargetStepV1BuildResult, error) {
	if store == nil || assembler == nil || !request.Source.Defined() {
		return TargetStepV1BuildResult{}, fmt.Errorf("store, source, and WAT assembler are required")
	}
	if request.Kind != TargetStepV1Application && request.Kind != TargetStepV1Kernel {
		return TargetStepV1BuildResult{}, fmt.Errorf("module kind must be application or kernel")
	}
	if _, err := readExact(ctx, store, request.Source); err != nil {
		return TargetStepV1BuildResult{}, fmt.Errorf("load module source: %w", err)
	}
	protocols, err := BootstrapTargetStepV1Protocols(ctx, store)
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	targets, err := BootstrapTargets(ctx, store)
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	wasmProtocols, err := BootstrapWASMModules(ctx, store)
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	version, err := assembler.Version(ctx)
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	if version != wabtVersion {
		return TargetStepV1BuildResult{}, fmt.Errorf("wat2wasm version %q does not equal pinned version %q", version, wabtVersion)
	}
	mappings, err := prepareTargetStepV1Mappings(ctx, store, request.Mappings)
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	wat, instructionCost, err := renderTargetStepV1WAT(mappings)
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	// The generated WAT records every stored source and canonical message that
	// contributed bytes to its lookup table. The compiler identity is the
	// target-step compiler document, not the later WAT assembler.
	watSources := []cid.Cid{request.Source}
	for _, mapping := range mappings {
		watSources = append(watSources, mapping.entry.Source, mapping.entry.Request, mapping.entry.Response)
	}
	inputs, err := appendCompileStep(BuildInputs{}, uniqueSortedCIDs(watSources), protocols.Compiler)
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	wat, err = embedBuildInputsText(wat, ";;", inputs)
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	watCID, err := gridwire.RawCID(wat)
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	module, err := assembler.Assemble(ctx, wat)
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	inputs, err = appendCompileStep(inputs, []cid.Cid{watCID}, wasmProtocols.Assembler)
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	module, err = embedBuildInputsWASM(module, inputs)
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	if err := validateTargetStepV1Module(ctx, module, instructionCost); err != nil {
		return TargetStepV1BuildResult{}, err
	}
	sourceMap, err := putTargetStepV1SourceMap(ctx, store, protocols, mappings)
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	storedWATCID, err := putTargetStepV1Raw(ctx, store, wat)
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	if !storedWATCID.Equals(watCID) {
		return TargetStepV1BuildResult{}, fmt.Errorf("stored WAT differs from compiled WAT")
	}
	moduleCID, err := putTargetStepV1Raw(ctx, store, module)
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	artifact, err := putTargetStepV1ModuleArtifact(ctx, store, protocols, TargetStepV1ModuleArtifact{
		Kind: request.Kind, Source: request.Source, SourceMap: sourceMap,
		Compiler: protocols.Compiler, Target: targets.WASM32, ABI: protocols.ABI,
		Module: moduleCID, Conformance: protocols.Conformance,
	})
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	receipt, err := putTargetStepV1BuildReceipt(ctx, store, protocols, TargetStepV1BuildReceipt{
		Artifact: artifact.CID, Kind: request.Kind, Source: request.Source,
		SourceMap: sourceMap, Compiler: protocols.Compiler, WAT: watCID,
		Assembler: wasmProtocols.Assembler, Target: targets.WASM32,
		ABI: protocols.ABI, Module: moduleCID, WIT: protocols.WIT,
		Conformance: protocols.Conformance,
	})
	if err != nil {
		return TargetStepV1BuildResult{}, err
	}
	return TargetStepV1BuildResult{
		Artifact: artifact.CID, Receipt: receipt.CID, SourceMap: sourceMap,
		WAT: watCID, Module: moduleCID,
	}, nil
}

func prepareTargetStepV1Mappings(ctx context.Context, store Store, values []TargetStepV1Mapping) ([]targetStepV1CompiledMapping, error) {
	if len(values) == 0 {
		return nil, fmt.Errorf("at least one target-step-v1 mapping is required")
	}
	result := make([]targetStepV1CompiledMapping, len(values))
	for index, value := range values {
		if !value.Source.Defined() || value.Line == 0 || strings.TrimSpace(value.Symbol) == "" ||
			value.Symbol != strings.TrimSpace(value.Symbol) || strings.ContainsAny(value.Symbol, "\r\n") ||
			!utf8.ValidString(value.Symbol) || len(value.Symbol) > 120 {
			return nil, fmt.Errorf("mapping %d has invalid source location", index)
		}
		if _, err := readExact(ctx, store, value.Source); err != nil {
			return nil, fmt.Errorf("load mapping %d source: %w", index, err)
		}
		if _, err := gridwire.ParseEnvelope(value.Request); err != nil {
			return nil, fmt.Errorf("mapping %d request is not canonical Grid-CBOR: %w", index, err)
		}
		if _, err := gridwire.ParseEnvelope(value.Response); err != nil {
			return nil, fmt.Errorf("mapping %d response is not canonical Grid-CBOR: %w", index, err)
		}
		if len(value.Request) == 0 || len(value.Request) > int(targetStepV1WireCapacity) ||
			len(value.Response) == 0 || len(value.Response) > int(targetStepV1WireCapacity) {
			return nil, fmt.Errorf("mapping %d exceeds target-step-v1 wire capacity", index)
		}
		requestCID, err := gridwire.GridCID(value.Request)
		if err != nil {
			return nil, err
		}
		responseCID, err := gridwire.GridCID(value.Response)
		if err != nil {
			return nil, err
		}
		if err := store.Put(ctx, requestCID, bytes.Clone(value.Request)); err != nil {
			return nil, err
		}
		if err := store.Put(ctx, responseCID, bytes.Clone(value.Response)); err != nil {
			return nil, err
		}
		result[index] = targetStepV1CompiledMapping{
			entry: TargetStepV1SourceMapEntry{
				Request: requestCID, Response: responseCID, Source: value.Source,
				Symbol: value.Symbol, Line: value.Line,
			},
			request: bytes.Clone(value.Request), response: bytes.Clone(value.Response),
		}
	}
	sort.Slice(result, func(left, right int) bool {
		return bytes.Compare(result[left].entry.Request.Bytes(), result[right].entry.Request.Bytes()) < 0
	})
	for index := 1; index < len(result); index++ {
		if result[index-1].entry.Request.Equals(result[index].entry.Request) {
			return nil, fmt.Errorf("duplicate target-step-v1 request %s", result[index].entry.Request)
		}
	}
	return result, nil
}

func renderTargetStepV1WAT(mappings []targetStepV1CompiledMapping) ([]byte, uint64, error) {
	table := make([]byte, 0)
	instructionCost := uint64(128)
	for index := range mappings {
		mappings[index].requestOffset = targetStepV1TablePointer + uint32(len(table))
		table = append(table, mappings[index].request...)
		mappings[index].responseOffset = targetStepV1TablePointer + uint32(len(table))
		table = append(table, mappings[index].response...)
		// These are compiler-defined local work units, not hardware cycles or
		// a shared currency. The conservative formula covers byte comparison,
		// response copying, and fixed branch overhead for every table entry.
		instructionCost += uint64(len(mappings[index].request))*32 +
			uint64(len(mappings[index].response))*4 + 128
	}
	if uint64(targetStepV1TablePointer)+uint64(len(table)) > uint64(targetStepV1ComponentReturnPointer) {
		return nil, 0, fmt.Errorf("compiled target-step-v1 table exceeds fixed memory")
	}
	var source strings.Builder
	source.WriteString("(module\n")
	source.WriteString("  (memory (export \"memory\") 4 4)\n")
	fmt.Fprintf(&source, "  (data (i32.const %d) \"%s\")\n", targetStepV1TablePointer, watByteString(table))
	fmt.Fprintf(&source, "  (func (export \"grid_request_pointer\") (result i32) (i32.const %d))\n", targetStepV1RequestPointer)
	fmt.Fprintf(&source, "  (func (export \"grid_response_pointer\") (result i32) (i32.const %d))\n", targetStepV1ResponsePointer)
	fmt.Fprintf(&source, "  (func (export \"grid_wire_capacity\") (result i32) (i32.const %d))\n", targetStepV1WireCapacity)
	fmt.Fprintf(&source, "  (func (export \"grid_instruction_cost\") (result i64) (i64.const %d))\n", instructionCost)
	source.WriteString("  (func $matches (param $length i32) (param $expected i32) (param $expected_length i32) (result i32)\n")
	source.WriteString("    (local $index i32)\n")
	source.WriteString("    (if (i32.ne (local.get $length) (local.get $expected_length)) (then (return (i32.const 0))))\n")
	source.WriteString("    (block $done\n")
	source.WriteString("      (loop $compare\n")
	source.WriteString("        (br_if $done (i32.ge_u (local.get $index) (local.get $length)))\n")
	source.WriteString("        (if (i32.ne (i32.load8_u (local.get $index)) (i32.load8_u (i32.add (local.get $expected) (local.get $index)))) (then (return (i32.const 0))))\n")
	source.WriteString("        (local.set $index (i32.add (local.get $index) (i32.const 1)))\n")
	source.WriteString("        (br $compare)))\n")
	source.WriteString("    (i32.const 1))\n")
	source.WriteString("  (func $grid_run_request (export \"grid_run_request\") (param $length i32) (result i32)\n")
	for _, mapping := range mappings {
		fmt.Fprintf(&source, "    (if (call $matches (local.get $length) (i32.const %d) (i32.const %d)) (then\n", mapping.requestOffset, len(mapping.request))
		fmt.Fprintf(&source, "      (memory.copy (i32.const %d) (i32.const %d) (i32.const %d))\n", targetStepV1ResponsePointer, mapping.responseOffset, len(mapping.response))
		fmt.Fprintf(&source, "      (return (i32.const %d))))\n", len(mapping.response))
	}
	source.WriteString("    unreachable)\n")
	// The standard32 Canonical ABI adapter allocates its incoming byte list in
	// the response region, copies it to the core request region, invokes the
	// same function used by native hosts, and returns the unchanged response.
	source.WriteString("  (func (export \"cabi_realloc\") (param $old_pointer i32) (param $old_size i32) (param $alignment i32) (param $new_size i32) (result i32)\n")
	source.WriteString("    (if (i32.eqz (local.get $new_size)) (then (return (i32.const 0))))\n")
	fmt.Fprintf(&source, "    (if (i32.gt_u (local.get $new_size) (i32.const %d)) (then unreachable))\n", targetStepV1WireCapacity)
	fmt.Fprintf(&source, "    (i32.const %d))\n", targetStepV1ResponsePointer)
	fmt.Fprintf(&source, "  (func (export \"promisegrid:grid-message/target-step-v1@1.0.0#run\") (param $request i32) (param $length i32) (result i32)\n")
	fmt.Fprintf(&source, "    (if (i32.gt_u (local.get $length) (i32.const %d)) (then unreachable))\n", targetStepV1WireCapacity)
	fmt.Fprintf(&source, "    (memory.copy (i32.const %d) (local.get $request) (local.get $length))\n", targetStepV1RequestPointer)
	fmt.Fprintf(&source, "    (i32.store (i32.const %d) (i32.const 0))\n", targetStepV1ComponentReturnPointer)
	fmt.Fprintf(&source, "    (i32.store (i32.const %d) (i32.const %d))\n", targetStepV1ComponentReturnPointer+4, targetStepV1ResponsePointer)
	fmt.Fprintf(&source, "    (i32.store (i32.const %d) (call $grid_run_request (local.get $length)))\n", targetStepV1ComponentReturnPointer+8)
	fmt.Fprintf(&source, "    (i32.const %d))\n", targetStepV1ComponentReturnPointer)
	source.WriteString("  (func (export \"cabi_post_promisegrid:grid-message/target-step-v1@1.0.0#run\") (param $return_area i32))\n")
	source.WriteString("  (func (export \"_initialize\"))\n")
	source.WriteString(")\n")
	return []byte(source.String()), instructionCost, nil
}

func watByteString(value []byte) string {
	var result strings.Builder
	result.Grow(len(value) * 3)
	for _, current := range value {
		fmt.Fprintf(&result, "\\%02x", current)
	}
	return result.String()
}

func putTargetStepV1Raw(ctx context.Context, store Store, data []byte) (cid.Cid, error) {
	blockCID, err := gridwire.RawCID(data)
	if err != nil {
		return cid.Undef, err
	}
	if err := store.Put(ctx, blockCID, bytes.Clone(data)); err != nil {
		return cid.Undef, err
	}
	return blockCID, nil
}

func putTargetStepV1SourceMap(
	ctx context.Context,
	store Store,
	protocols TargetStepV1Protocols,
	mappings []targetStepV1CompiledMapping,
) (cid.Cid, error) {
	entries := make([]cbor.RawMessage, len(mappings))
	for index, mapping := range mappings {
		fields := encodeDefinedCIDSlots([]cid.Cid{
			mapping.entry.Request, mapping.entry.Response, mapping.entry.Source,
		})
		symbol, err := gridwire.Encode(mapping.entry.Symbol)
		if err != nil {
			return cid.Undef, err
		}
		line, err := gridwire.Encode(mapping.entry.Line)
		if err != nil {
			return cid.Undef, err
		}
		encoded, err := gridwire.Encode([]cbor.RawMessage{
			fields[0], fields[1], fields[2], symbol, line,
		})
		if err != nil {
			return cid.Undef, err
		}
		entries[index] = encoded
	}
	slot, err := gridwire.Encode(entries)
	if err != nil {
		return cid.Undef, err
	}
	return putGrid(ctx, store, protocols.SourceMap, slot)
}

// LoadTargetStepV1SourceMap reopens and validates every mapped message and
// source block rather than trusting provenance text in the stored object.
func LoadTargetStepV1SourceMap(ctx context.Context, store Store, blockCID cid.Cid) ([]TargetStepV1SourceMapEntry, error) {
	protocols, err := TargetStepV1ProtocolCIDs()
	if err != nil {
		return nil, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return nil, err
	}
	envelope, err := expectEnvelope(data, protocols.SourceMap, 1)
	if err != nil {
		return nil, err
	}
	var rawEntries []cbor.RawMessage
	if err := gridwire.Canonical(envelope.Slots[0], &rawEntries); err != nil || len(rawEntries) == 0 {
		return nil, fmt.Errorf("target-step-v1 source map is empty or malformed")
	}
	entries := make([]TargetStepV1SourceMapEntry, len(rawEntries))
	for index, raw := range rawEntries {
		var fields []cbor.RawMessage
		if err := gridwire.Canonical(raw, &fields); err != nil || len(fields) != 5 {
			return nil, fmt.Errorf("target-step-v1 source-map entry %d is malformed", index)
		}
		for fieldIndex, destination := range []*cid.Cid{
			&entries[index].Request, &entries[index].Response, &entries[index].Source,
		} {
			*destination, err = gridwire.DecodeCID(fields[fieldIndex])
			if err != nil {
				return nil, fmt.Errorf("decode source-map entry %d CID: %w", index, err)
			}
		}
		if err := gridwire.Canonical(fields[3], &entries[index].Symbol); err != nil {
			return nil, fmt.Errorf("decode source-map entry %d symbol: %w", index, err)
		}
		if err := gridwire.Canonical(fields[4], &entries[index].Line); err != nil || entries[index].Line == 0 {
			return nil, fmt.Errorf("decode source-map entry %d line", index)
		}
		for _, dependency := range []cid.Cid{entries[index].Request, entries[index].Response, entries[index].Source} {
			if _, err := readExact(ctx, store, dependency); err != nil {
				return nil, err
			}
		}
		if index > 0 && bytes.Compare(entries[index-1].Request.Bytes(), entries[index].Request.Bytes()) >= 0 {
			return nil, fmt.Errorf("target-step-v1 source map is not strictly CID-sorted")
		}
	}
	return entries, nil
}

func putTargetStepV1ModuleArtifact(
	ctx context.Context,
	store Store,
	protocols TargetStepV1Protocols,
	value TargetStepV1ModuleArtifact,
) (TargetStepV1ModuleArtifact, error) {
	kind, err := gridwire.Encode(string(value.Kind))
	if err != nil {
		return TargetStepV1ModuleArtifact{}, err
	}
	fields := []cid.Cid{
		value.Source, value.SourceMap, value.Compiler, value.Target,
		value.ABI, value.Module, value.Conformance,
	}
	for _, field := range fields {
		if !field.Defined() {
			return TargetStepV1ModuleArtifact{}, fmt.Errorf("complete target-step-v1 artifact is required")
		}
	}
	slots := append([][]byte{kind}, encodeDefinedCIDSlots(fields)...)
	value.CID, err = putGrid(ctx, store, protocols.Artifact, slots...)
	return value, err
}

// LoadTargetStepV1ModuleArtifact verifies the complete derivation boundary and
// module interface before returning an executable identity.
func LoadTargetStepV1ModuleArtifact(ctx context.Context, store Store, blockCID cid.Cid) (TargetStepV1ModuleArtifact, error) {
	protocols, err := TargetStepV1ProtocolCIDs()
	if err != nil {
		return TargetStepV1ModuleArtifact{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return TargetStepV1ModuleArtifact{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Artifact, 8)
	if err != nil {
		return TargetStepV1ModuleArtifact{}, err
	}
	value := TargetStepV1ModuleArtifact{CID: blockCID}
	var kind string
	if err := gridwire.Canonical(envelope.Slots[0], &kind); err != nil {
		return TargetStepV1ModuleArtifact{}, err
	}
	value.Kind = TargetStepV1ModuleKind(kind)
	if value.Kind != TargetStepV1Application && value.Kind != TargetStepV1Kernel {
		return TargetStepV1ModuleArtifact{}, fmt.Errorf("target-step-v1 artifact has invalid kind %q", kind)
	}
	fields := []*cid.Cid{
		&value.Source, &value.SourceMap, &value.Compiler, &value.Target,
		&value.ABI, &value.Module, &value.Conformance,
	}
	for index, destination := range fields {
		*destination, err = gridwire.DecodeCID(envelope.Slots[index+1])
		if err != nil {
			return TargetStepV1ModuleArtifact{}, err
		}
	}
	targets, err := TargetCIDs()
	if err != nil {
		return TargetStepV1ModuleArtifact{}, err
	}
	if !value.Compiler.Equals(protocols.Compiler) || !value.Target.Equals(targets.WASM32) ||
		!value.ABI.Equals(protocols.ABI) || !value.Conformance.Equals(protocols.Conformance) {
		return TargetStepV1ModuleArtifact{}, fmt.Errorf("target-step-v1 artifact selects another compiler, target, ABI, or conformance vector")
	}
	if _, err := readExact(ctx, store, value.Source); err != nil {
		return TargetStepV1ModuleArtifact{}, err
	}
	if _, err := LoadTargetStepV1SourceMap(ctx, store, value.SourceMap); err != nil {
		return TargetStepV1ModuleArtifact{}, err
	}
	module, err := readExact(ctx, store, value.Module)
	if err != nil {
		return TargetStepV1ModuleArtifact{}, err
	}
	if err := validateTargetStepV1Module(ctx, module, 0); err != nil {
		return TargetStepV1ModuleArtifact{}, err
	}
	return value, nil
}

func putTargetStepV1BuildReceipt(
	ctx context.Context,
	store Store,
	protocols TargetStepV1Protocols,
	value TargetStepV1BuildReceipt,
) (TargetStepV1BuildReceipt, error) {
	kind, err := gridwire.Encode(string(value.Kind))
	if err != nil {
		return TargetStepV1BuildReceipt{}, err
	}
	fields := []cid.Cid{
		value.Artifact, value.Source, value.SourceMap, value.Compiler, value.WAT,
		value.Assembler, value.Target, value.ABI, value.Module, value.WIT,
		value.Conformance,
	}
	for _, field := range fields {
		if !field.Defined() {
			return TargetStepV1BuildReceipt{}, fmt.Errorf("complete target-step-v1 build receipt is required")
		}
	}
	value.CID, err = putGrid(ctx, store, protocols.BuildReceipt, append([][]byte{kind}, encodeDefinedCIDSlots(fields)...)...)
	return value, err
}

// LoadTargetStepV1BuildReceipt independently checks every repeated artifact
// field and every additional build-tool identity.
func LoadTargetStepV1BuildReceipt(ctx context.Context, store Store, blockCID cid.Cid) (TargetStepV1BuildReceipt, error) {
	protocols, err := TargetStepV1ProtocolCIDs()
	if err != nil {
		return TargetStepV1BuildReceipt{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return TargetStepV1BuildReceipt{}, err
	}
	envelope, err := expectEnvelope(data, protocols.BuildReceipt, 12)
	if err != nil {
		return TargetStepV1BuildReceipt{}, err
	}
	value := TargetStepV1BuildReceipt{CID: blockCID}
	var kind string
	if err := gridwire.Canonical(envelope.Slots[0], &kind); err != nil {
		return TargetStepV1BuildReceipt{}, err
	}
	value.Kind = TargetStepV1ModuleKind(kind)
	fields := []*cid.Cid{
		&value.Artifact, &value.Source, &value.SourceMap, &value.Compiler, &value.WAT,
		&value.Assembler, &value.Target, &value.ABI, &value.Module, &value.WIT,
		&value.Conformance,
	}
	for index, destination := range fields {
		*destination, err = gridwire.DecodeCID(envelope.Slots[index+1])
		if err != nil {
			return TargetStepV1BuildReceipt{}, err
		}
	}
	artifact, err := LoadTargetStepV1ModuleArtifact(ctx, store, value.Artifact)
	if err != nil {
		return TargetStepV1BuildReceipt{}, err
	}
	wasmProtocols, err := WASMModuleCIDs()
	if err != nil {
		return TargetStepV1BuildReceipt{}, err
	}
	if value.Kind != artifact.Kind || !value.Source.Equals(artifact.Source) ||
		!value.SourceMap.Equals(artifact.SourceMap) || !value.Compiler.Equals(artifact.Compiler) ||
		!value.Target.Equals(artifact.Target) || !value.ABI.Equals(artifact.ABI) ||
		!value.Module.Equals(artifact.Module) || !value.Conformance.Equals(artifact.Conformance) ||
		!value.Assembler.Equals(wasmProtocols.Assembler) || !value.WIT.Equals(protocols.WIT) {
		return TargetStepV1BuildReceipt{}, fmt.Errorf("target-step-v1 build receipt differs from artifact or pinned build inputs")
	}
	if _, err := readExact(ctx, store, value.WAT); err != nil {
		return TargetStepV1BuildReceipt{}, err
	}
	if _, err := readExact(ctx, store, value.WIT); err != nil {
		return TargetStepV1BuildReceipt{}, err
	}
	return value, nil
}

func validateTargetStepV1Module(ctx context.Context, module []byte, wantCost uint64) error {
	config := wazero.NewRuntimeConfig().WithMemoryLimitPages(targetStepV1MemoryPages).WithCloseOnContextDone(true)
	runtime := wazero.NewRuntimeWithConfig(ctx, config)
	defer func() {
		if err := runtime.Close(ctx); err != nil {
			log.Printf("close target-step-v1 validation runtime: %v", err)
		}
	}()
	compiled, err := runtime.CompileModule(ctx, module)
	if err != nil {
		return fmt.Errorf("validate target-step-v1 WebAssembly module: %w", err)
	}
	defer func() {
		if err := compiled.Close(ctx); err != nil {
			log.Printf("close target-step-v1 compiled validation module: %v", err)
		}
	}()
	if len(compiled.ImportedFunctions()) != 0 || len(compiled.ImportedMemories()) != 0 {
		return fmt.Errorf("target-step-v1 WebAssembly module has ambient imports")
	}
	functions := compiled.ExportedFunctions()
	memories := compiled.ExportedMemories()
	want := map[string]struct {
		params  []api.ValueType
		results []api.ValueType
	}{
		"grid_request_pointer":  {results: []api.ValueType{api.ValueTypeI32}},
		"grid_response_pointer": {results: []api.ValueType{api.ValueTypeI32}},
		"grid_wire_capacity":    {results: []api.ValueType{api.ValueTypeI32}},
		"grid_instruction_cost": {results: []api.ValueType{api.ValueTypeI64}},
		"grid_run_request":      {params: []api.ValueType{api.ValueTypeI32}, results: []api.ValueType{api.ValueTypeI32}},
		"promisegrid:grid-message/target-step-v1@1.0.0#run": {
			params: []api.ValueType{api.ValueTypeI32, api.ValueTypeI32}, results: []api.ValueType{api.ValueTypeI32},
		},
		"cabi_post_promisegrid:grid-message/target-step-v1@1.0.0#run": {params: []api.ValueType{api.ValueTypeI32}},
		"cabi_realloc": {
			params:  []api.ValueType{api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32},
			results: []api.ValueType{api.ValueTypeI32},
		},
		"_initialize": {},
	}
	if len(functions) != len(want) || len(memories) != 1 || memories["memory"] == nil {
		return fmt.Errorf("WebAssembly exports do not match target-step-v1")
	}
	memory := memories["memory"]
	maximum, hasMaximum := memory.Max()
	if memory.Min() != targetStepV1MemoryPages || !hasMaximum || maximum != targetStepV1MemoryPages {
		return fmt.Errorf("target-step-v1 WebAssembly memory is not fixed at four pages")
	}
	for name, signature := range want {
		definition, found := functions[name]
		if !found || !equalValueTypes(definition.ParamTypes(), signature.params) ||
			!equalValueTypes(definition.ResultTypes(), signature.results) {
			return fmt.Errorf("target-step-v1 WebAssembly export %s has another signature", name)
		}
	}
	instance, err := runtime.InstantiateModule(ctx, compiled, wazero.NewModuleConfig())
	if err != nil {
		return fmt.Errorf("instantiate target-step-v1 module without host imports: %w", err)
	}
	defer func() {
		if err := instance.Close(ctx); err != nil {
			log.Printf("close target-step-v1 validation instance: %v", err)
		}
	}()
	costResult, err := instance.ExportedFunction("grid_instruction_cost").Call(ctx)
	if err != nil || len(costResult) != 1 || costResult[0] == 0 {
		return fmt.Errorf("target-step-v1 module has invalid instruction cost: %w", err)
	}
	if wantCost != 0 && costResult[0] != wantCost {
		return fmt.Errorf("target-step-v1 module instruction cost %d differs from compiler cost %d", costResult[0], wantCost)
	}
	return nil
}
