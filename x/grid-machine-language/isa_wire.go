package gridmachine

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/fxamacker/cbor/v2"
	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

type isaProgramDescriptor struct {
	ISA          cid.Cid
	Head         cid.Cid
	Entry        cid.Cid
	Control      cid.Cid
	Opcodes      []cid.Cid
	Roles        []cid.Cid
	SideEffects  []cid.Cid
	Capabilities []cid.Cid
}

type isaProgramInstruction struct {
	CID      cid.Cid
	Previous cid.Cid
	Opcode   cid.Cid
	Operands []Value
}

type isaContinuation struct {
	Program    cid.Cid
	Run        cid.Cid
	Transition cid.Cid
	ResumePC   cid.Cid
	State      cid.Cid
	Pending    cid.Cid
}

type roleHandoffMessage struct {
	Program      cid.Cid
	Run          cid.Cid
	Acceptance   cid.Cid
	Continuation cid.Cid
	Role         cid.Cid
}

type sideEffectRequestMessage struct {
	Protocol     cid.Cid
	Program      cid.Cid
	Run          cid.Cid
	Transition   cid.Cid
	Instruction  cid.Cid
	Payload      cid.Cid
	Continuation cid.Cid
}

type sideEffectReplyMessage struct {
	Request cid.Cid
	Status  SideEffectStatus
	Payload cid.Cid
}

func validText(value string) bool {
	return value != "" && value == strings.TrimSpace(value) && utf8.ValidString(value)
}

// PutRoleDefinition stores one unbound role definition.
func PutRoleDefinition(ctx context.Context, store Store, name string) (RoleDefinition, error) {
	if store == nil || !validText(name) {
		return RoleDefinition{}, fmt.Errorf("store and trimmed nonempty role name are required")
	}
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return RoleDefinition{}, err
	}
	if err := materializeISAProtocols(ctx, store, protocols); err != nil {
		return RoleDefinition{}, err
	}
	nameBytes, _ := gridwire.Encode(name)
	blockCID, err := putGrid(ctx, store, protocols.Role, nameBytes)
	if err != nil {
		return RoleDefinition{}, err
	}
	return RoleDefinition{CID: blockCID, Name: name}, nil
}

// LoadRoleDefinition verifies and loads one role definition.
func LoadRoleDefinition(ctx context.Context, store Store, blockCID cid.Cid) (RoleDefinition, error) {
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return RoleDefinition{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return RoleDefinition{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Role, 1)
	if err != nil {
		return RoleDefinition{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	var name string
	if err := gridwire.Decode(envelope.Slots[0], &name); err != nil || !validText(name) {
		return RoleDefinition{}, machineError(ErrorUnsupportedObject, blockCID, "invalid role name")
	}
	return RoleDefinition{CID: blockCID, Name: name}, nil
}

// PutSideEffectProtocol stores the application protocol and capability class
// required for one class of side-effect request messages.
func PutSideEffectProtocol(ctx context.Context, store Store, value SideEffectProtocol) (SideEffectProtocol, error) {
	if store == nil || !validText(value.Name) || !value.RequestProtocol.Defined() ||
		!value.ReplyProtocol.Defined() || !value.CapabilityClass.Defined() {
		return SideEffectProtocol{}, fmt.Errorf("complete side-effect protocol is required")
	}
	if value.RequestProtocol.Equals(value.ReplyProtocol) || value.RequestProtocol.Equals(value.CapabilityClass) ||
		value.ReplyProtocol.Equals(value.CapabilityClass) {
		return SideEffectProtocol{}, fmt.Errorf("request, reply, and capability-class CIDs must be distinct")
	}
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return SideEffectProtocol{}, err
	}
	if err := materializeISAProtocols(ctx, store, protocols); err != nil {
		return SideEffectProtocol{}, err
	}
	for _, dependency := range []cid.Cid{value.RequestProtocol, value.ReplyProtocol, value.CapabilityClass} {
		if _, err := readExact(ctx, store, dependency); err != nil {
			return SideEffectProtocol{}, err
		}
	}
	name, _ := gridwire.Encode(value.Name)
	request, _ := gridwire.EncodeCID(value.RequestProtocol)
	reply, _ := gridwire.EncodeCID(value.ReplyProtocol)
	class, _ := gridwire.EncodeCID(value.CapabilityClass)
	value.CID, err = putGrid(ctx, store, protocols.SideEffect, name, request, reply, class)
	return value, err
}

// LoadSideEffectProtocol verifies one application side-effect protocol.
func LoadSideEffectProtocol(ctx context.Context, store Store, blockCID cid.Cid) (SideEffectProtocol, error) {
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return SideEffectProtocol{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return SideEffectProtocol{}, err
	}
	envelope, err := expectEnvelope(data, protocols.SideEffect, 4)
	if err != nil {
		return SideEffectProtocol{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	value := SideEffectProtocol{CID: blockCID}
	if err := gridwire.Decode(envelope.Slots[0], &value.Name); err != nil || !validText(value.Name) {
		return SideEffectProtocol{}, machineError(ErrorUnsupportedObject, blockCID, "invalid side-effect name")
	}
	fields := []*cid.Cid{&value.RequestProtocol, &value.ReplyProtocol, &value.CapabilityClass}
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index+1])
		if err != nil {
			return SideEffectProtocol{}, machineError(ErrorUnsupportedObject, blockCID, "invalid CID: %v", err)
		}
		if _, err := readExact(ctx, store, *field); err != nil {
			return SideEffectProtocol{}, err
		}
	}
	if value.RequestProtocol.Equals(value.ReplyProtocol) || value.RequestProtocol.Equals(value.CapabilityClass) ||
		value.ReplyProtocol.Equals(value.CapabilityClass) {
		return SideEffectProtocol{}, machineError(ErrorUnsupportedObject, blockCID, "request, reply, and capability-class CIDs are not distinct")
	}
	return value, nil
}

// PutISAOpcode stores an opcode artifact after verifying its executable
// frozen-v1 program.
func PutISAOpcode(ctx context.Context, store Store, value ISAOpcode) (ISAOpcode, error) {
	if store == nil || !value.ISA.Defined() || !value.Executable.Defined() || !validText(value.Name) {
		return ISAOpcode{}, fmt.Errorf("complete opcode artifact is required")
	}
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return ISAOpcode{}, err
	}
	if err := materializeISAProtocols(ctx, store, protocols); err != nil {
		return ISAOpcode{}, err
	}
	if _, err := Load(ctx, store, value.Executable); err != nil {
		return ISAOpcode{}, fmt.Errorf("load opcode executable: %w", err)
	}
	for _, operandType := range value.OperandTypes {
		if !validISAOperandType(operandType) {
			return ISAOpcode{}, fmt.Errorf("invalid operand type %q", operandType)
		}
	}
	isaBytes, _ := gridwire.EncodeCID(value.ISA)
	nameBytes, _ := gridwire.Encode(value.Name)
	executableBytes, _ := gridwire.EncodeCID(value.Executable)
	roleBytes, err := encodeNullableCID(value.Role)
	if err != nil {
		return ISAOpcode{}, err
	}
	typesBytes, _ := gridwire.Encode(value.OperandTypes)
	value.CID, err = putGrid(ctx, store, protocols.Opcode, isaBytes, nameBytes, executableBytes, roleBytes, typesBytes)
	return value, err
}

// LoadISAOpcode verifies one opcode artifact.
func LoadISAOpcode(ctx context.Context, store Store, blockCID cid.Cid) (ISAOpcode, error) {
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return ISAOpcode{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return ISAOpcode{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Opcode, 5)
	if err != nil {
		return ISAOpcode{}, machineError(ErrorUnsupportedOpcode, blockCID, "%v", err)
	}
	value := ISAOpcode{CID: blockCID}
	if value.ISA, err = gridwire.DecodeCID(envelope.Slots[0]); err != nil {
		return ISAOpcode{}, machineError(ErrorUnsupportedOpcode, blockCID, "%v", err)
	}
	if err := gridwire.Decode(envelope.Slots[1], &value.Name); err != nil || !validText(value.Name) {
		return ISAOpcode{}, machineError(ErrorUnsupportedOpcode, blockCID, "invalid opcode name")
	}
	if value.Executable, err = gridwire.DecodeCID(envelope.Slots[2]); err != nil {
		return ISAOpcode{}, machineError(ErrorUnsupportedOpcode, blockCID, "%v", err)
	}
	if value.Role, err = decodeNullableCID(envelope.Slots[3]); err != nil {
		return ISAOpcode{}, machineError(ErrorUnsupportedOpcode, blockCID, "%v", err)
	}
	if err := gridwire.Canonical(envelope.Slots[4], &value.OperandTypes); err != nil {
		return ISAOpcode{}, machineError(ErrorUnsupportedOpcode, blockCID, "%v", err)
	}
	for _, operandType := range value.OperandTypes {
		if !validISAOperandType(operandType) {
			return ISAOpcode{}, machineError(ErrorUnsupportedOpcode, blockCID, "invalid operand type")
		}
	}
	if _, err := Load(ctx, store, value.Executable); err != nil {
		return ISAOpcode{}, err
	}
	return value, nil
}

func validISAOperandType(value string) bool {
	switch value {
	case "any", string(ValueNull), string(ValueBool), string(ValueInt), string(ValueText),
		string(ValueBytes), string(ValueCID), string(ValueList):
		return true
	default:
		return false
	}
}

func encodeISAInstruction(previous, opcode cid.Cid, operands []Value, protocols ISAProtocols, kernel Protocols) ([][]byte, error) {
	previousBytes, err := encodeNullableCID(previous)
	if err != nil {
		return nil, err
	}
	opcodeBytes, _ := gridwire.EncodeCID(opcode)
	operandBytes, err := encodeValuesForProfile(operands, kernel)
	if err != nil {
		return nil, err
	}
	return [][]byte{previousBytes, opcodeBytes, operandBytes}, nil
}

func decodeISAInstruction(blockCID cid.Cid, data []byte, protocols ISAProtocols, kernel Protocols) (isaProgramInstruction, error) {
	envelope, err := expectEnvelope(data, protocols.Instruction, 3)
	if err != nil {
		return isaProgramInstruction{}, machineError(ErrorInvalidProgram, blockCID, "%v", err)
	}
	value := isaProgramInstruction{CID: blockCID}
	if value.Previous, err = decodeNullableCID(envelope.Slots[0]); err != nil {
		return isaProgramInstruction{}, machineError(ErrorInvalidProgram, blockCID, "%v", err)
	}
	if value.Opcode, err = gridwire.DecodeCID(envelope.Slots[1]); err != nil {
		return isaProgramInstruction{}, machineError(ErrorInvalidProgram, blockCID, "%v", err)
	}
	if value.Operands, err = decodeValuesForProfile(envelope.Slots[2], kernel); err != nil {
		return isaProgramInstruction{}, machineError(ErrorInvalidProgram, blockCID, "%v", err)
	}
	return value, nil
}

func encodeISAControl(isa cid.Cid, entries []controlEntry) ([][]byte, error) {
	isaBytes, _ := gridwire.EncodeCID(isa)
	items := make([]cbor.RawMessage, len(entries))
	for index, entry := range entries {
		label, _ := gridwire.Encode(entry.Label)
		target, _ := gridwire.EncodeCID(entry.Target)
		encoded, err := gridwire.Encode([]cbor.RawMessage{label, target})
		if err != nil {
			return nil, err
		}
		items[index] = encoded
	}
	values, _ := gridwire.Encode(items)
	return [][]byte{isaBytes, values}, nil
}

func decodeISAControl(blockCID cid.Cid, data []byte, protocols ISAProtocols, isa cid.Cid) ([]controlEntry, error) {
	envelope, err := expectEnvelope(data, protocols.Control, 2)
	if err != nil {
		return nil, machineError(ErrorInvalidProgram, blockCID, "%v", err)
	}
	encodedISA, err := gridwire.DecodeCID(envelope.Slots[0])
	if err != nil || !encodedISA.Equals(isa) {
		return nil, machineError(ErrorUnsupportedProfile, blockCID, "control table selects another ISA")
	}
	var items []cbor.RawMessage
	if err := gridwire.Canonical(envelope.Slots[1], &items); err != nil {
		return nil, machineError(ErrorInvalidProgram, blockCID, "%v", err)
	}
	result := make([]controlEntry, len(items))
	previous := ""
	for index, item := range items {
		var pair []cbor.RawMessage
		if err := gridwire.Canonical(item, &pair); err != nil || len(pair) != 2 {
			return nil, machineError(ErrorInvalidProgram, blockCID, "malformed control entry")
		}
		if err := gridwire.Decode(pair[0], &result[index].Label); err != nil || !validText(result[index].Label) || (index > 0 && result[index].Label <= previous) {
			return nil, machineError(ErrorInvalidProgram, blockCID, "control labels are not canonical")
		}
		if result[index].Target, err = gridwire.DecodeCID(pair[1]); err != nil {
			return nil, machineError(ErrorInvalidProgram, blockCID, "%v", err)
		}
		previous = result[index].Label
	}
	return result, nil
}

func encodeISAProgram(value isaProgramDescriptor) ([][]byte, error) {
	fields := []cid.Cid{value.ISA, value.Head, value.Entry, value.Control}
	result := make([][]byte, 0, 8)
	for _, field := range fields {
		encoded, _ := gridwire.EncodeCID(field)
		result = append(result, encoded)
	}
	for _, values := range [][]cid.Cid{value.Opcodes, value.Roles, value.SideEffects, value.Capabilities} {
		encoded, err := encodeCIDList(values)
		if err != nil {
			return nil, err
		}
		result = append(result, encoded)
	}
	return result, nil
}

func decodeISAProgram(blockCID cid.Cid, data []byte, protocols ISAProtocols) (isaProgramDescriptor, error) {
	envelope, err := expectEnvelope(data, protocols.Program, 8)
	if err != nil {
		return isaProgramDescriptor{}, machineError(ErrorInvalidProgram, blockCID, "%v", err)
	}
	value := isaProgramDescriptor{}
	fields := []*cid.Cid{&value.ISA, &value.Head, &value.Entry, &value.Control}
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return isaProgramDescriptor{}, machineError(ErrorInvalidProgram, blockCID, "%v", err)
		}
	}
	lists := []*[]cid.Cid{&value.Opcodes, &value.Roles, &value.SideEffects, &value.Capabilities}
	for index, list := range lists {
		*list, err = decodeCIDList(envelope.Slots[index+4])
		if err != nil || !isCanonicalCIDs(*list) {
			return isaProgramDescriptor{}, machineError(ErrorInvalidProgram, blockCID, "CID list is not canonical")
		}
	}
	return value, nil
}

func canonicalControl(labels []Label, instructions []cid.Cid) ([]controlEntry, error) {
	entries := make([]controlEntry, len(labels))
	for index, label := range labels {
		if !validText(label.Name) || label.Index < 0 || label.Index >= len(instructions) {
			return nil, fmt.Errorf("invalid label %q", label.Name)
		}
		entries[index] = controlEntry{Label: label.Name, Target: instructions[label.Index]}
	}
	sort.Slice(entries, func(left, right int) bool { return entries[left].Label < entries[right].Label })
	for index := 1; index < len(entries); index++ {
		if entries[index-1].Label == entries[index].Label {
			return nil, fmt.Errorf("duplicate label %q", entries[index].Label)
		}
	}
	return entries, nil
}

func containsCID(values []cid.Cid, value cid.Cid) bool {
	index := sort.Search(len(values), func(index int) bool {
		return bytes.Compare(values[index].Bytes(), value.Bytes()) >= 0
	})
	return index < len(values) && values[index].Equals(value)
}
