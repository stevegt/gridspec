package gridmachine

import (
	"bytes"
	"context"
	"fmt"
	"sort"

	"github.com/fxamacker/cbor/v2"
	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/gridwire"
)

func putTargetSourceMap(ctx context.Context, store Store, protocols TargetProtocols, program, role cid.Cid, entries []TargetSourceMapEntry) (cid.Cid, error) {
	items := make([]cbor.RawMessage, len(entries))
	for index, entry := range entries {
		if !entry.PC.Defined() || !entry.Opcode.Defined() || !entry.Executable.Defined() {
			return cid.Undef, fmt.Errorf("source-map entry %d is incomplete", index)
		}
		pc, _ := gridwire.EncodeCID(entry.PC)
		opcode, _ := gridwire.EncodeCID(entry.Opcode)
		executable, _ := gridwire.EncodeCID(entry.Executable)
		encoded, err := gridwire.Encode([]cbor.RawMessage{pc, opcode, executable})
		if err != nil {
			return cid.Undef, err
		}
		items[index] = encoded
	}
	programBytes, _ := gridwire.EncodeCID(program)
	roleBytes, _ := gridwire.EncodeCID(role)
	entryBytes, _ := gridwire.Encode(items)
	return putGrid(ctx, store, protocols.SourceMap, programBytes, roleBytes, entryBytes)
}

func loadTargetSourceMap(ctx context.Context, store Store, protocols TargetProtocols, blockCID cid.Cid) (cid.Cid, cid.Cid, []TargetSourceMapEntry, error) {
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return cid.Undef, cid.Undef, nil, err
	}
	envelope, err := expectEnvelope(data, protocols.SourceMap, 3)
	if err != nil {
		return cid.Undef, cid.Undef, nil, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	program, err := gridwire.DecodeCID(envelope.Slots[0])
	if err != nil {
		return cid.Undef, cid.Undef, nil, machineError(ErrorUnsupportedObject, blockCID, "invalid program CID")
	}
	role, err := gridwire.DecodeCID(envelope.Slots[1])
	if err != nil {
		return cid.Undef, cid.Undef, nil, machineError(ErrorUnsupportedObject, blockCID, "invalid role CID")
	}
	var items []cbor.RawMessage
	if err := gridwire.Canonical(envelope.Slots[2], &items); err != nil {
		return cid.Undef, cid.Undef, nil, machineError(ErrorUnsupportedObject, blockCID, "invalid source-map entries")
	}
	entries := make([]TargetSourceMapEntry, len(items))
	seen := make(map[string]struct{}, len(items))
	for index, item := range items {
		var fields []cbor.RawMessage
		if err := gridwire.Canonical(item, &fields); err != nil || len(fields) != 3 {
			return cid.Undef, cid.Undef, nil, machineError(ErrorUnsupportedObject, blockCID, "invalid source-map entry %d", index)
		}
		values := []*cid.Cid{&entries[index].PC, &entries[index].Opcode, &entries[index].Executable}
		for fieldIndex, destination := range values {
			*destination, err = gridwire.DecodeCID(fields[fieldIndex])
			if err != nil {
				return cid.Undef, cid.Undef, nil, machineError(ErrorUnsupportedObject, blockCID, "invalid source-map CID")
			}
		}
		if _, duplicate := seen[entries[index].PC.KeyString()]; duplicate {
			return cid.Undef, cid.Undef, nil, machineError(ErrorUnsupportedObject, blockCID, "duplicate source-map PC")
		}
		seen[entries[index].PC.KeyString()] = struct{}{}
	}
	return program, role, entries, nil
}

func putTargetArtifact(ctx context.Context, store Store, protocols TargetProtocols, value TargetArtifact) (TargetArtifact, error) {
	if store == nil || !value.Program.Defined() || !value.ISA.Defined() || !value.Role.Defined() ||
		!value.Backend.Defined() || !value.Target.Defined() || !value.Source.Defined() || !value.SourceMap.Defined() ||
		len(value.AcceptedPCs) == 0 || !isCanonicalCIDs(value.AcceptedPCs) {
		return TargetArtifact{}, fmt.Errorf("complete target artifact and CID-sorted program counters are required")
	}
	fields := []cid.Cid{value.Program, value.ISA, value.Role, value.Backend, value.Target, value.Source, value.SourceMap}
	slots := make([][]byte, 0, 8)
	for _, field := range fields {
		encoded, _ := gridwire.EncodeCID(field)
		slots = append(slots, encoded)
	}
	pcs, _ := encodeCIDList(value.AcceptedPCs)
	slots = append(slots, pcs)
	var err error
	value.CID, err = putGrid(ctx, store, protocols.Artifact, slots...)
	return value, err
}

// LoadTargetArtifact verifies one role-restricted derived artifact.
func LoadTargetArtifact(ctx context.Context, store Store, blockCID cid.Cid) (TargetArtifact, error) {
	builtins, err := TargetCIDs()
	if err != nil {
		return TargetArtifact{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return TargetArtifact{}, err
	}
	envelope, err := expectEnvelope(data, builtins.Protocols.Artifact, 8)
	if err != nil {
		return TargetArtifact{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	value := TargetArtifact{CID: blockCID}
	fields := []*cid.Cid{&value.Program, &value.ISA, &value.Role, &value.Backend, &value.Target, &value.Source, &value.SourceMap}
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return TargetArtifact{}, machineError(ErrorUnsupportedObject, blockCID, "invalid target-artifact CID")
		}
	}
	value.AcceptedPCs, err = decodeCIDList(envelope.Slots[7])
	if err != nil || len(value.AcceptedPCs) == 0 || !isCanonicalCIDs(value.AcceptedPCs) {
		return TargetArtifact{}, machineError(ErrorUnsupportedObject, blockCID, "program counters are not canonical")
	}
	source, err := readExact(ctx, store, value.Source)
	if err != nil {
		return TargetArtifact{}, err
	}
	program, role, entries, err := loadTargetSourceMap(ctx, store, builtins.Protocols, value.SourceMap)
	if err != nil {
		return TargetArtifact{}, err
	}
	if !program.Equals(value.Program) || !role.Equals(value.Role) || len(entries) != len(value.AcceptedPCs) {
		return TargetArtifact{}, machineError(ErrorUnsupportedObject, blockCID, "source map differs from artifact")
	}
	mapped := make([]cid.Cid, len(entries))
	for index, entry := range entries {
		mapped[index] = entry.PC
	}
	mapped, err = canonicalCIDs(mapped)
	if err != nil || !equalCIDs(mapped, value.AcceptedPCs) {
		return TargetArtifact{}, machineError(ErrorUnsupportedObject, blockCID, "source map does not cover accepted PCs")
	}
	if err := validateTargetSelection(builtins, value.Backend, value.Target); err != nil {
		return TargetArtifact{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	machine, err := LoadISAProgram(ctx, store, value.Program)
	if err != nil {
		return TargetArtifact{}, err
	}
	if !machine.descriptor.ISA.Equals(value.ISA) || !containsCID(machine.descriptor.Roles, value.Role) {
		return TargetArtifact{}, machineError(ErrorUnsupportedObject, blockCID, "artifact selects another ISA or undeclared role")
	}
	expected := make([]TargetSourceMapEntry, 0)
	for _, pc := range orderedISAInstructions(machine) {
		instruction := machine.instructions[pc.KeyString()]
		opcode := machine.opcodes[instruction.Opcode.KeyString()]
		if opcode.Role.Equals(value.Role) {
			expected = append(expected, TargetSourceMapEntry{PC: pc, Opcode: opcode.CID, Executable: opcode.Executable})
		}
	}
	if len(expected) != len(entries) {
		return TargetArtifact{}, machineError(ErrorUnsupportedObject, blockCID, "artifact is not the exact role projection")
	}
	for index := range expected {
		if !expected[index].PC.Equals(entries[index].PC) || !expected[index].Opcode.Equals(entries[index].Opcode) ||
			!expected[index].Executable.Equals(entries[index].Executable) {
			return TargetArtifact{}, machineError(ErrorUnsupportedObject, blockCID, "source map differs from exact role projection")
		}
	}
	plan, compiledEntries, err := buildTargetRoleProgram(ctx, store, machine, TargetBuildRequest{
		Program: value.Program, Role: value.Role, Backend: value.Backend, Target: value.Target,
	})
	if err != nil {
		return TargetArtifact{}, err
	}
	if len(compiledEntries) != len(entries) {
		return TargetArtifact{}, machineError(ErrorUnsupportedObject, blockCID, "compiler projection differs from source map")
	}
	wantSource, err := renderTargetSource(plan, builtins, value.Backend)
	if err != nil {
		return TargetArtifact{}, err
	}
	legacySource := bytes.Clone(wantSource)
	compiler, err := targetCompilerForBackend(builtins, value.Backend)
	if err != nil {
		return TargetArtifact{}, err
	}
	inputs, err := appendCompileStep(BuildInputs{}, []cid.Cid{
		value.Program, value.Role, value.Backend, value.Target, builtins.Step,
	}, compiler)
	if err != nil {
		return TargetArtifact{}, err
	}
	comment := "//"
	if value.Backend.Equals(builtins.WAT) {
		comment = ";;"
	}
	wantSource, err = embedBuildInputsText(wantSource, comment, inputs)
	if err != nil {
		return TargetArtifact{}, err
	}
	// Older artifacts predate the trailing build-input comment. Continue to
	// accept their otherwise exact compiler output; every newly compiled source
	// takes the annotated branch above.
	if !bytes.Equal(source, legacySource) && !bytes.Equal(source, wantSource) {
		return TargetArtifact{}, machineError(ErrorUnsupportedObject, blockCID, "generated source differs from exact compiler output")
	}
	return value, nil
}

func putTargetBuildReceipt(ctx context.Context, store Store, protocols TargetProtocols, value TargetBuildReceipt) (TargetBuildReceipt, error) {
	fields := []cid.Cid{
		value.Program, value.ISA, value.Role, value.Compiler, value.Backend, value.Target,
		value.Artifact, value.Source, value.SourceMap, value.Conformance,
	}
	slots := make([][]byte, len(fields))
	for index, field := range fields {
		if !field.Defined() {
			return TargetBuildReceipt{}, fmt.Errorf("complete target build receipt is required")
		}
		slots[index], _ = gridwire.EncodeCID(field)
	}
	var err error
	value.CID, err = putGrid(ctx, store, protocols.Receipt, slots...)
	return value, err
}

// LoadTargetBuildReceipt verifies one exact derivation record.
func LoadTargetBuildReceipt(ctx context.Context, store Store, blockCID cid.Cid) (TargetBuildReceipt, error) {
	builtins, err := TargetCIDs()
	if err != nil {
		return TargetBuildReceipt{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return TargetBuildReceipt{}, err
	}
	envelope, err := expectEnvelope(data, builtins.Protocols.Receipt, 10)
	if err != nil {
		return TargetBuildReceipt{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	value := TargetBuildReceipt{CID: blockCID}
	fields := []*cid.Cid{
		&value.Program, &value.ISA, &value.Role, &value.Compiler, &value.Backend, &value.Target,
		&value.Artifact, &value.Source, &value.SourceMap, &value.Conformance,
	}
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return TargetBuildReceipt{}, machineError(ErrorUnsupportedObject, blockCID, "invalid build-receipt CID")
		}
	}
	artifact, err := LoadTargetArtifact(ctx, store, value.Artifact)
	if err != nil {
		return TargetBuildReceipt{}, err
	}
	compiler, err := targetCompilerForBackend(builtins, value.Backend)
	if err != nil {
		return TargetBuildReceipt{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	if !value.Program.Equals(artifact.Program) || !value.ISA.Equals(artifact.ISA) || !value.Role.Equals(artifact.Role) ||
		!value.Backend.Equals(artifact.Backend) || !value.Target.Equals(artifact.Target) ||
		!value.Source.Equals(artifact.Source) || !value.SourceMap.Equals(artifact.SourceMap) ||
		!value.Compiler.Equals(compiler) || !value.Conformance.Equals(builtins.Conformance) {
		return TargetBuildReceipt{}, machineError(ErrorUnsupportedObject, blockCID, "receipt differs from artifact or selected compiler")
	}
	return value, nil
}

func validateTargetSelection(builtins TargetBuiltins, backend, target cid.Cid) error {
	switch {
	case backend.Equals(builtins.BrowserJS):
		if !target.Equals(builtins.BrowserES2022) {
			return fmt.Errorf("browser JavaScript backend requires the ES2022 browser target")
		}
	case backend.Equals(builtins.FreestandingC):
		if !target.Equals(builtins.NativeC11) && !target.Equals(builtins.WASM32) && !target.Equals(builtins.AVR) {
			return fmt.Errorf("freestanding C backend requires a C, WASM32, or AVR target")
		}
	case backend.Equals(builtins.GoSource):
		if !target.Equals(builtins.GoPortable) {
			return fmt.Errorf("Go source backend requires the portable Go target")
		}
	case backend.Equals(builtins.RustSource):
		if !target.Equals(builtins.NativeRust) {
			return fmt.Errorf("Rust source backend requires the native Rust target")
		}
	case backend.Equals(builtins.WAT):
		if !target.Equals(builtins.WASM32) {
			return fmt.Errorf("WebAssembly text backend requires the WASM32 target")
		}
	default:
		return fmt.Errorf("unsupported target backend")
	}
	return nil
}

func targetCompilerForBackend(builtins TargetBuiltins, backend cid.Cid) (cid.Cid, error) {
	switch {
	case backend.Equals(builtins.BrowserJS), backend.Equals(builtins.FreestandingC), backend.Equals(builtins.GoSource):
		return builtins.Compiler, nil
	case backend.Equals(builtins.RustSource):
		return builtins.CompilerV1, nil
	case backend.Equals(builtins.WAT):
		return builtins.CompilerV2, nil
	default:
		return cid.Undef, fmt.Errorf("unsupported target backend")
	}
}

func validateTargetBuildResult(result TargetBuildResult) error {
	if !result.Artifact.Defined() || !result.Receipt.Defined() || !result.SourceMap.Defined() || !result.Source.Defined() {
		return fmt.Errorf("target build roots are required")
	}
	generated := make(map[string]struct{}, len(result.Blocks))
	var previous []byte
	for index, block := range result.Blocks {
		if !block.CID.Defined() || (index > 0 && bytes.Compare(previous, block.CID.Bytes()) >= 0) {
			return fmt.Errorf("generated target blocks are not strictly CID-sorted")
		}
		recomputed, err := block.CID.Prefix().Sum(block.Data)
		if err != nil || !recomputed.Equals(block.CID) {
			return fmt.Errorf("generated block %s bytes do not match CID", block.CID)
		}
		generated[block.CID.KeyString()] = struct{}{}
		previous = block.CID.Bytes()
	}
	for _, root := range []cid.Cid{result.Artifact, result.Receipt, result.SourceMap, result.Source} {
		if _, found := generated[root.KeyString()]; !found {
			return fmt.Errorf("target build root %s is absent from generated blocks", root)
		}
	}
	previous = nil
	for index, required := range result.Required {
		if !required.Defined() || (index > 0 && bytes.Compare(previous, required.Bytes()) >= 0) {
			return fmt.Errorf("required target CIDs are not strictly sorted")
		}
		if _, overlap := generated[required.KeyString()]; overlap {
			return fmt.Errorf("CID %s is both generated and required", required)
		}
		previous = required.Bytes()
	}
	return nil
}

func materializeTargetBuildResult(ctx context.Context, destination Store, result TargetBuildResult) error {
	if destination == nil {
		return fmt.Errorf("destination store is required")
	}
	if err := validateTargetBuildResult(result); err != nil {
		return err
	}
	closure := cas.NewMemory()
	for _, required := range result.Required {
		data, err := readExact(ctx, destination, required)
		if err != nil {
			return err
		}
		if err := closure.Put(ctx, required, data); err != nil {
			return err
		}
	}
	for _, block := range result.Blocks {
		if err := closure.Put(ctx, block.CID, block.Data); err != nil {
			return err
		}
	}
	receipt, err := LoadTargetBuildReceipt(ctx, closure, result.Receipt)
	if err != nil {
		return err
	}
	if !receipt.Artifact.Equals(result.Artifact) || !receipt.Source.Equals(result.Source) || !receipt.SourceMap.Equals(result.SourceMap) {
		return fmt.Errorf("target result roots differ from receipt")
	}
	wantRequired, err := targetBuildRequiredCIDs(ctx, closure, receipt.Program, receipt.Backend, receipt.Target)
	if err != nil {
		return err
	}
	if !equalCIDs(wantRequired, result.Required) {
		return fmt.Errorf("required CIDs do not equal the target build dependency closure")
	}
	for _, block := range result.Blocks {
		if err := destination.Put(ctx, block.CID, block.Data); err != nil {
			return err
		}
	}
	return nil
}

func targetBuildRequiredCIDs(ctx context.Context, store Store, program, backend, target cid.Cid) ([]cid.Cid, error) {
	builtins, err := TargetCIDs()
	if err != nil {
		return nil, err
	}
	if err := validateTargetSelection(builtins, backend, target); err != nil {
		return nil, err
	}
	programClosure, err := ISAProgramClosureCIDs(ctx, store, program)
	if err != nil {
		return nil, err
	}
	values := append([]cid.Cid{}, programClosure...)
	values = append(values, targetProtocolCIDs(builtins.Protocols)...)
	compiler, err := targetCompilerForBackend(builtins, backend)
	if err != nil {
		return nil, err
	}
	values = append(values, compiler, backend, target, builtins.Step, builtins.Conformance)
	return uniqueSortedCIDs(values), nil
}

func targetBlocks(ctx context.Context, store Store, values ...cid.Cid) ([]AssemblyBlock, error) {
	values = uniqueSortedCIDs(values)
	blocks := make([]AssemblyBlock, len(values))
	for index, value := range values {
		data, err := store.Get(ctx, value)
		if err != nil {
			return nil, err
		}
		blocks[index] = AssemblyBlock{CID: value, Data: append([]byte(nil), data...)}
	}
	sort.Slice(blocks, func(left, right int) bool {
		return bytes.Compare(blocks[left].CID.Bytes(), blocks[right].CID.Bytes()) < 0
	})
	return blocks, nil
}
