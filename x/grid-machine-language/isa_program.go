package gridmachine

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
)

var expectedISAIdentity = sync.OnceValues(func() (cid.Cid, error) {
	builtins, err := BootstrapISA(context.Background(), cas.NewMemory())
	return builtins.ISA, err
})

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
	if !assembly.ISA.Equals(builtins.ISA) {
		return ISAImage{}, machineError(ErrorUnsupportedProfile, assembly.ISA, "unsupported ISA")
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
	expected, err := expectedISAIdentity()
	if err != nil {
		return nil, err
	}
	if !descriptor.ISA.Equals(expected) {
		return nil, machineError(ErrorUnsupportedProfile, descriptor.ISA, "program targets another Grid ISA")
	}
	coordinator, err := Load(ctx, store, descriptor.ISA)
	if err != nil {
		return nil, machineError(ErrorUnsupportedProfile, descriptor.ISA, "load ISA coordinator: %v", err)
	}
	if !coordinator.protocols.Profile.Equals(kernelProtocols.Profile) {
		return nil, machineError(ErrorUnsupportedProfile, descriptor.ISA, "ISA coordinator does not run on frozen v1")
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
