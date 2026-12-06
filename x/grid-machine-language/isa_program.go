package gridmachine

import (
	"bytes"
	"context"
	"fmt"
	"sort"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

// AssembleISAProgram materializes one predecessor-linked program targeting an
// exact executable ISA descriptor.
func AssembleISAProgram(ctx context.Context, store Store, assembly ISAAssembly) (ISAImage, error) {
	if store == nil {
		return ISAImage{}, fmt.Errorf("store is required")
	}
	builtins, err := BootstrapISA(ctx, store)
	if err != nil {
		return ISAImage{}, err
	}
	if !assembly.ISA.Defined() {
		assembly.ISA = builtins.ISA
	}
	if err := validateISACoordinator(ctx, store, assembly.ISA, builtins.Protocols, builtins.Kernel.Protocols); err != nil {
		return ISAImage{}, err
	}
	assembly, err = materializeISASource(ctx, store, assembly)
	if err != nil {
		return ISAImage{}, err
	}
	if len(assembly.Instructions) == 0 || assembly.Entry < 0 || assembly.Entry >= len(assembly.Instructions) {
		return ISAImage{}, machineError(ErrorInvalidProgram, cid.Undef, "nonempty instructions and valid entry are required")
	}
	roles, err := canonicalCIDs(assembly.Roles)
	if err != nil {
		return ISAImage{}, machineError(ErrorInvalidProgram, cid.Undef, "roles: %v", err)
	}
	sideEffects, err := canonicalCIDs(assembly.SideEffects)
	if err != nil {
		return ISAImage{}, machineError(ErrorInvalidProgram, cid.Undef, "side effects: %v", err)
	}
	capabilities, err := canonicalCIDs(assembly.Capabilities)
	if err != nil {
		return ISAImage{}, machineError(ErrorInvalidProgram, cid.Undef, "capability classes: %v", err)
	}
	roleNames := make(map[string]struct{}, len(roles))
	for _, roleCID := range roles {
		role, err := LoadRoleDefinition(ctx, store, roleCID)
		if err != nil {
			return ISAImage{}, err
		}
		if _, duplicate := roleNames[role.Name]; duplicate {
			return ISAImage{}, machineError(ErrorInvalidProgram, roleCID, "duplicate role name %q", role.Name)
		}
		roleNames[role.Name] = struct{}{}
	}
	effectNames := make(map[string]struct{}, len(sideEffects))
	for _, effectCID := range sideEffects {
		effect, err := LoadSideEffectProtocol(ctx, store, effectCID)
		if err != nil {
			return ISAImage{}, err
		}
		if _, duplicate := effectNames[effect.Name]; duplicate {
			return ISAImage{}, machineError(ErrorInvalidProgram, effectCID, "duplicate side-effect name %q", effect.Name)
		}
		effectNames[effect.Name] = struct{}{}
		if !containsCID(capabilities, effect.CapabilityClass) {
			return ISAImage{}, machineError(ErrorInvalidProgram, effectCID, "side effect capability class is undeclared")
		}
	}
	for _, classCID := range capabilities {
		if _, err := readExact(ctx, store, classCID); err != nil {
			return ISAImage{}, err
		}
	}

	instructionCIDs := make([]cid.Cid, len(assembly.Instructions))
	opcodeSet := make(map[string]cid.Cid)
	opcodeNames := make(map[string]struct{})
	previous := cid.Undef
	for index, instruction := range assembly.Instructions {
		opcode, err := LoadISAOpcode(ctx, store, instruction.Opcode)
		if err != nil {
			return ISAImage{}, fmt.Errorf("instruction %d: %w", index, err)
		}
		if !opcode.ISA.Equals(assembly.ISA) {
			return ISAImage{}, machineError(ErrorUnsupportedProfile, instruction.Opcode, "opcode selects another ISA")
		}
		if opcode.Role.Defined() && !containsCID(roles, opcode.Role) {
			return ISAImage{}, machineError(ErrorInvalidProgram, instruction.Opcode, "opcode role is undeclared")
		}
		if err := validateISAOperands(opcode, instruction.Operands); err != nil {
			return ISAImage{}, machineError(ErrorInvalidProgram, instruction.Opcode, "instruction %d: %v", index, err)
		}
		if prior, exists := opcodeSet[instruction.Opcode.KeyString()]; !exists {
			opcodeSet[instruction.Opcode.KeyString()] = instruction.Opcode
			if _, duplicate := opcodeNames[opcode.Name]; duplicate {
				return ISAImage{}, machineError(ErrorInvalidProgram, instruction.Opcode, "duplicate declared opcode name %q", opcode.Name)
			}
			opcodeNames[opcode.Name] = struct{}{}
		} else if !prior.Equals(instruction.Opcode) {
			panic("unreachable CID key collision")
		}
		slots, err := encodeISAInstruction(previous, instruction.Opcode, instruction.Operands, builtins.Protocols, builtins.Kernel.Protocols)
		if err != nil {
			return ISAImage{}, err
		}
		instructionCIDs[index], err = putGrid(ctx, store, builtins.Protocols.Instruction, slots...)
		if err != nil {
			return ISAImage{}, err
		}
		previous = instructionCIDs[index]
	}
	entries, err := canonicalControl(assembly.Labels, instructionCIDs)
	if err != nil {
		return ISAImage{}, machineError(ErrorInvalidProgram, cid.Undef, "%v", err)
	}
	controlSlots, err := encodeISAControl(assembly.ISA, entries)
	if err != nil {
		return ISAImage{}, err
	}
	controlCID, err := putGrid(ctx, store, builtins.Protocols.Control, controlSlots...)
	if err != nil {
		return ISAImage{}, err
	}
	opcodes := make([]cid.Cid, 0, len(opcodeSet))
	for _, opcodeCID := range opcodeSet {
		opcodes = append(opcodes, opcodeCID)
	}
	opcodes, _ = canonicalCIDs(opcodes)
	descriptor := isaProgramDescriptor{
		ISA: assembly.ISA, Head: instructionCIDs[len(instructionCIDs)-1],
		Entry: instructionCIDs[assembly.Entry], Control: controlCID,
		Opcodes: opcodes, Roles: roles, SideEffects: sideEffects, Capabilities: capabilities,
	}
	descriptorSlots, err := encodeISAProgram(descriptor)
	if err != nil {
		return ISAImage{}, err
	}
	descriptorCID, err := putGrid(ctx, store, builtins.Protocols.Program, descriptorSlots...)
	if err != nil {
		return ISAImage{}, err
	}
	if _, err := LoadISAProgram(ctx, store, descriptorCID); err != nil {
		return ISAImage{}, err
	}
	return ISAImage{
		Descriptor: descriptorCID, Head: descriptor.Head, Entry: descriptor.Entry,
		Control: descriptor.Control, Instructions: append([]cid.Cid(nil), instructionCIDs...),
	}, nil
}

func materializeISASource(ctx context.Context, store Store, assembly ISAAssembly) (ISAAssembly, error) {
	if assembly.Source == nil {
		return assembly, nil
	}
	source := assembly.Source
	resolved := assembly
	resolved.Source = nil
	symbols := make(map[string]cid.Cid)
	for _, declaration := range source.Data {
		data := []byte(declaration.Text)
		blockCID, err := gridwire.RawCID(data)
		if err != nil {
			return ISAAssembly{}, fmt.Errorf("data %s: %w", declaration.Name, err)
		}
		if err := store.Put(ctx, blockCID, data); err != nil {
			return ISAAssembly{}, fmt.Errorf("data %s: %w", declaration.Name, err)
		}
		symbols[declaration.Name] = blockCID
	}
	for _, declaration := range source.Roles {
		role, err := PutRoleDefinition(ctx, store, declaration.Name)
		if err != nil {
			return ISAAssembly{}, fmt.Errorf("role %s: %w", declaration.Symbol, err)
		}
		symbols[declaration.Symbol] = role.CID
		resolved.Roles = append(resolved.Roles, role.CID)
	}
	for _, declaration := range source.SideEffects {
		request, requestOK := symbols[declaration.Request]
		reply, replyOK := symbols[declaration.Reply]
		capability, capabilityOK := symbols[declaration.Capability]
		if !requestOK || !replyOK || !capabilityOK {
			return ISAAssembly{}, fmt.Errorf("side-effect %s has unresolved data dependencies", declaration.Symbol)
		}
		effect, err := PutSideEffectProtocol(ctx, store, SideEffectProtocol{
			Name: declaration.Name, RequestProtocol: request, ReplyProtocol: reply, CapabilityClass: capability,
		})
		if err != nil {
			return ISAAssembly{}, fmt.Errorf("side-effect %s: %w", declaration.Symbol, err)
		}
		symbols[declaration.Symbol] = effect.CID
		resolved.SideEffects = append(resolved.SideEffects, effect.CID)
	}
	for _, name := range source.Capabilities {
		value, found := symbols[name]
		if !found {
			return ISAAssembly{}, fmt.Errorf("required capability %s is unresolved", name)
		}
		resolved.Capabilities = append(resolved.Capabilities, value)
	}
	opcodes := make(map[string]cid.Cid, len(source.Opcodes))
	for _, declaration := range source.Opcodes {
		role, found := symbols[declaration.Role]
		if !found {
			return ISAAssembly{}, fmt.Errorf("opcode %s role %s is unresolved", declaration.Name, declaration.Role)
		}
		resolvedInstructions, err := resolveISASourceInstructions(declaration.Instructions, symbols, nil)
		if err != nil {
			return ISAAssembly{}, fmt.Errorf("opcode %s: %w", declaration.Name, err)
		}
		instructions := make([]Instruction, len(resolvedInstructions))
		for index, instruction := range resolvedInstructions {
			instructions[index] = Instruction{Opcode: instruction.Opcode, Operands: instruction.Operands}
		}
		opcode, err := BuildISAOpcode(
			ctx, store, assembly.ISA, declaration.Name, role, declaration.OperandTypes,
			instructions, declaration.Labels,
		)
		if err != nil {
			return ISAAssembly{}, fmt.Errorf("opcode %s: %w", declaration.Name, err)
		}
		opcodes[declaration.Name] = opcode.CID
	}
	program, err := resolveISASourceInstructions(source.Program, symbols, opcodes)
	if err != nil {
		return ISAAssembly{}, fmt.Errorf("program: %w", err)
	}
	resolved.Instructions = append(resolved.Instructions, program...)
	return resolved, nil
}

func resolveISASourceInstructions(source []ISASourceInstruction, symbols, opcodes map[string]cid.Cid) ([]ISAInstruction, error) {
	result := make([]ISAInstruction, len(source))
	for index, instruction := range source {
		opcode := instruction.Opcode
		if !opcode.Defined() {
			var found bool
			opcode, found = opcodes[instruction.OpcodeName]
			if !found {
				return nil, fmt.Errorf("instruction %d opcode %s is unresolved", index, instruction.OpcodeName)
			}
		}
		operands := make([]Value, len(instruction.Operands))
		for operandIndex, operand := range instruction.Operands {
			if operand.Reference == "" {
				operands[operandIndex] = operand.Value
				continue
			}
			value, found := symbols[operand.Reference]
			if !found {
				return nil, fmt.Errorf("instruction %d operand %d reference %s is unresolved", index, operandIndex, operand.Reference)
			}
			operands[operandIndex] = Link(value)
		}
		result[index] = ISAInstruction{Opcode: opcode, Operands: operands}
	}
	return result, nil
}

func validateISAOperands(opcode ISAOpcode, operands []Value) error {
	if len(opcode.OperandTypes) != len(operands) {
		return fmt.Errorf("opcode %q requires %d operands, got %d", opcode.Name, len(opcode.OperandTypes), len(operands))
	}
	for index, want := range opcode.OperandTypes {
		if want == "any" {
			continue
		}
		if string(operands[index].Kind) != want {
			return fmt.Errorf("operand %d has type %s, want %s", index, operands[index].Kind, want)
		}
	}
	return nil
}

// validateISACoordinator checks the shared v2 wire and action boundary, not
// the application-specific meaning of an ISA. Selection of a coordinator CID
// is explicit; loading it grants no authority or qualification of its policy.
func validateISACoordinator(ctx context.Context, store Store, isa cid.Cid, protocols ISAProtocols, kernel Protocols) error {
	coordinator, err := Load(ctx, store, isa)
	if err != nil {
		return machineError(ErrorUnsupportedProfile, isa, "load ISA coordinator: %v", err)
	}
	if !coordinator.protocols.Profile.Equals(kernel.Profile) {
		return machineError(ErrorUnsupportedProfile, isa, "ISA coordinator does not run on frozen v1")
	}
	family, err := getValueForProfile(ctx, store, kernel, coordinator.descriptor.StaticData)
	if err != nil || family.Kind != ValueList || len(family.List) != len(isaProtocolPaths) {
		return machineError(ErrorUnsupportedProfile, isa, "ISA coordinator does not commit to the v2 protocol family")
	}
	expected := make([]cid.Cid, len(isaProtocolPaths))
	for i := range expected {
		expected[i] = isaProtocolCIDAt(protocols, i)
	}
	sort.Slice(expected, func(i, j int) bool {
		return bytes.Compare(expected[i].Bytes(), expected[j].Bytes()) < 0
	})
	for i, value := range family.List {
		if value.Kind != ValueCID || !value.CID.Equals(expected[i]) {
			return machineError(ErrorUnsupportedProfile, isa, "ISA coordinator protocol family differs from v2")
		}
	}
	return nil
}

func loadISAProgram(ctx context.Context, store Store, descriptorCID cid.Cid) (*ISAMachine, error) {
	if store == nil || !descriptorCID.Defined() {
		return nil, machineError(ErrorInvalidProgram, descriptorCID, "store and descriptor are required")
	}
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return nil, err
	}
	for index := range isaProtocolPaths {
		if _, err := readExact(ctx, store, isaProtocolCIDAt(protocols, index)); err != nil {
			return nil, err
		}
	}
	kernelProtocols, err := ProtocolCIDsV1()
	if err != nil {
		return nil, err
	}
	data, err := readExact(ctx, store, descriptorCID)
	if err != nil {
		return nil, err
	}
	descriptor, err := decodeISAProgram(descriptorCID, data, protocols)
	if err != nil {
		return nil, err
	}
	if err := validateISACoordinator(ctx, store, descriptor.ISA, protocols, kernelProtocols); err != nil {
		return nil, err
	}

	instructions := make(map[string]isaProgramInstruction)
	backward := make([]cid.Cid, 0)
	seen := make(map[string]struct{})
	for current := descriptor.Head; current.Defined(); {
		if len(backward) >= maxProgramEvents {
			return nil, machineError(ErrorInvalidProgram, descriptorCID, "program exceeds instruction limit")
		}
		if _, duplicate := seen[current.KeyString()]; duplicate {
			return nil, machineError(ErrorInvalidProgram, current, "instruction ancestry contains a cycle")
		}
		seen[current.KeyString()] = struct{}{}
		instructionData, err := readExact(ctx, store, current)
		if err != nil {
			return nil, err
		}
		instruction, err := decodeISAInstruction(current, instructionData, protocols, kernelProtocols)
		if err != nil {
			return nil, err
		}
		instructions[current.KeyString()] = instruction
		backward = append(backward, current)
		current = instruction.Previous
	}
	if len(backward) == 0 {
		return nil, machineError(ErrorInvalidProgram, descriptorCID, "program has no instructions")
	}
	ordered := append([]cid.Cid(nil), backward...)
	for left, right := 0, len(ordered)-1; left < right; left, right = left+1, right-1 {
		ordered[left], ordered[right] = ordered[right], ordered[left]
	}
	successors := make(map[string]cid.Cid, len(ordered))
	for index := 0; index+1 < len(ordered); index++ {
		successors[ordered[index].KeyString()] = ordered[index+1]
	}
	if _, ok := instructions[descriptor.Entry.KeyString()]; !ok {
		return nil, machineError(ErrorInvalidProgram, descriptor.Entry, "entry is outside instruction ancestry")
	}
	controlData, err := readExact(ctx, store, descriptor.Control)
	if err != nil {
		return nil, err
	}
	entries, err := decodeISAControl(descriptor.Control, controlData, protocols, descriptor.ISA)
	if err != nil {
		return nil, err
	}
	control := make(map[string]cid.Cid, len(entries))
	for _, entry := range entries {
		if _, ok := instructions[entry.Target.KeyString()]; !ok {
			return nil, machineError(ErrorInvalidProgram, entry.Target, "control target is outside instruction ancestry")
		}
		control[entry.Label] = entry.Target
	}

	opcodes := make(map[string]ISAOpcode, len(descriptor.Opcodes))
	opcodeNames := make(map[string]struct{}, len(descriptor.Opcodes))
	for _, opcodeCID := range descriptor.Opcodes {
		opcode, err := LoadISAOpcode(ctx, store, opcodeCID)
		if err != nil {
			return nil, err
		}
		if !opcode.ISA.Equals(descriptor.ISA) {
			return nil, machineError(ErrorUnsupportedProfile, opcodeCID, "opcode selects another ISA")
		}
		if _, duplicate := opcodeNames[opcode.Name]; duplicate {
			return nil, machineError(ErrorInvalidProgram, opcodeCID, "duplicate declared opcode name %q", opcode.Name)
		}
		opcodeNames[opcode.Name] = struct{}{}
		opcodes[opcodeCID.KeyString()] = opcode
	}
	usedOpcodes := make([]cid.Cid, 0, len(opcodes))
	usedSet := make(map[string]struct{})
	for _, instructionCID := range ordered {
		instruction := instructions[instructionCID.KeyString()]
		opcode, ok := opcodes[instruction.Opcode.KeyString()]
		if !ok {
			return nil, machineError(ErrorInvalidProgram, instruction.Opcode, "instruction uses undeclared opcode")
		}
		if err := validateISAOperands(opcode, instruction.Operands); err != nil {
			return nil, machineError(ErrorInvalidProgram, instructionCID, "%v", err)
		}
		if _, found := usedSet[instruction.Opcode.KeyString()]; !found {
			usedSet[instruction.Opcode.KeyString()] = struct{}{}
			usedOpcodes = append(usedOpcodes, instruction.Opcode)
		}
	}
	sort.Slice(usedOpcodes, func(left, right int) bool {
		return bytes.Compare(usedOpcodes[left].Bytes(), usedOpcodes[right].Bytes()) < 0
	})
	if !equalCIDLists(usedOpcodes, descriptor.Opcodes) {
		return nil, machineError(ErrorInvalidProgram, descriptorCID, "opcode list is not the exact used set")
	}

	roleNames := make(map[string]struct{})
	for _, roleCID := range descriptor.Roles {
		role, err := LoadRoleDefinition(ctx, store, roleCID)
		if err != nil {
			return nil, err
		}
		if _, duplicate := roleNames[role.Name]; duplicate {
			return nil, machineError(ErrorInvalidProgram, roleCID, "duplicate role name")
		}
		roleNames[role.Name] = struct{}{}
	}
	for _, opcode := range opcodes {
		if opcode.Role.Defined() && !containsCID(descriptor.Roles, opcode.Role) {
			return nil, machineError(ErrorInvalidProgram, opcode.CID, "opcode role is undeclared")
		}
	}
	effectNames := make(map[string]struct{}, len(descriptor.SideEffects))
	for _, effectCID := range descriptor.SideEffects {
		effect, err := LoadSideEffectProtocol(ctx, store, effectCID)
		if err != nil {
			return nil, err
		}
		if _, duplicate := effectNames[effect.Name]; duplicate {
			return nil, machineError(ErrorInvalidProgram, effectCID, "duplicate side-effect name %q", effect.Name)
		}
		effectNames[effect.Name] = struct{}{}
		if !containsCID(descriptor.Capabilities, effect.CapabilityClass) {
			return nil, machineError(ErrorInvalidProgram, effectCID, "side-effect capability class is undeclared")
		}
	}
	for _, classCID := range descriptor.Capabilities {
		if _, err := readExact(ctx, store, classCID); err != nil {
			return nil, err
		}
	}
	return &ISAMachine{
		store: store, protocols: protocols, kernel: BuiltinsV1{Protocols: kernelProtocols},
		descriptorCID: descriptorCID, descriptor: descriptor, instructions: instructions,
		successors: successors, control: control, opcodes: opcodes,
	}, nil
}

func equalCIDLists(left, right []cid.Cid) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if !left[index].Equals(right[index]) {
			return false
		}
	}
	return true
}
