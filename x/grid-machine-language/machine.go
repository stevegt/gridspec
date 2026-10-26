package gridmachine

import (
	"context"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/gridwire"
)

const maxProgramEvents = 1_000_000

// Machine is a validated program image bound to a block store.
type Machine struct {
	store         Store
	protocols     Protocols
	descriptorCID cid.Cid
	descriptor    programDescriptor
	events        map[string]programEvent
	successors    map[string]cid.Cid
	control       map[string]cid.Cid
	modules       map[string]opcodeModule
}

// Load validates a complete selected program closure and constructs only a
// disposable forward-successor index. The durable program order remains the
// predecessor chain selected by the descriptor head.
func Load(ctx context.Context, store Store, descriptorCID cid.Cid) (*Machine, error) {
	if store == nil || !descriptorCID.Defined() {
		return nil, machineError(ErrorInvalidProgram, descriptorCID, "store and descriptor are required")
	}
	descriptorBytes, err := readExact(ctx, store, descriptorCID)
	if err != nil {
		return nil, err
	}
	descriptorEnvelope, err := gridwire.ParseEnvelope(descriptorBytes)
	if err != nil {
		return nil, machineError(ErrorInvalidProgram, descriptorCID, "%v", err)
	}
	target, err := targetForDescriptorProtocol(descriptorEnvelope.Protocol)
	if err != nil {
		return nil, err
	}
	protocols := target.Protocols
	if err := ensureProtocolDocumentsFor(ctx, store, protocols, target.Paths); err != nil {
		return nil, err
	}
	descriptor, err := decodeDescriptor(descriptorCID, descriptorBytes, protocols)
	if err != nil {
		return nil, err
	}
	if _, err := readExact(ctx, store, descriptor.Environment); err != nil {
		return nil, err
	}
	if _, err := readExact(ctx, store, descriptor.StaticData); err != nil {
		return nil, err
	}
	for _, capability := range descriptor.Capabilities {
		if _, err := readExact(ctx, store, capability); err != nil {
			return nil, err
		}
	}
	controlBytes, err := readExact(ctx, store, descriptor.Control)
	if err != nil {
		return nil, err
	}
	controlEntries, err := decodeControl(descriptor.Control, controlBytes, protocols)
	if err != nil {
		return nil, err
	}

	backward := make([]programEvent, 0)
	seen := make(map[string]bool)
	current := descriptor.Head
	for current.Defined() {
		if len(backward) >= maxProgramEvents {
			return nil, machineError(ErrorInvalidProgram, descriptorCID, "program exceeds %d events", maxProgramEvents)
		}
		key := current.String()
		if seen[key] {
			return nil, machineError(ErrorInvalidProgram, current, "instruction predecessor cycle")
		}
		seen[key] = true
		data, err := readExact(ctx, store, current)
		if err != nil {
			return nil, err
		}
		event, err := decodeEvent(current, data, protocols)
		if err != nil {
			return nil, err
		}
		backward = append(backward, event)
		current = event.Previous
	}
	if len(backward) == 0 {
		return nil, machineError(ErrorInvalidProgram, descriptorCID, "program has no instruction ancestry")
	}
	eventOrder := make([]programEvent, len(backward))
	for index := range backward {
		eventOrder[len(backward)-1-index] = backward[index]
	}
	events := make(map[string]programEvent, len(eventOrder))
	successors := make(map[string]cid.Cid, len(eventOrder)-1)
	for index, event := range eventOrder {
		events[event.CID.String()] = event
		if index+1 < len(eventOrder) {
			successors[event.CID.String()] = eventOrder[index+1].CID
		}
	}
	if _, ok := events[descriptor.Entry.String()]; !ok {
		return nil, machineError(ErrorInvalidProgram, descriptorCID, "entry is outside selected ancestry")
	}
	control := make(map[string]cid.Cid, len(controlEntries))
	for _, entry := range controlEntries {
		if _, ok := events[entry.Target.String()]; !ok {
			return nil, machineError(ErrorInvalidProgram, descriptor.Control, "label %q targets outside selected ancestry", entry.Label)
		}
		control[entry.Label] = entry.Target
	}

	modules := make(map[string]opcodeModule, len(descriptor.Modules))
	moduleNames := make(map[string]cid.Cid, len(descriptor.Modules))
	for _, moduleCID := range descriptor.Modules {
		data, err := readExact(ctx, store, moduleCID)
		if err != nil {
			return nil, err
		}
		module, err := decodeOpcodeModule(moduleCID, data, protocols)
		if err != nil {
			return nil, err
		}
		if previous, duplicate := moduleNames[module.Name]; duplicate {
			return nil, machineError(
				ErrorInvalidProgram, descriptorCID,
				"opcode modules %s and %s declare duplicate name %q",
				previous, moduleCID, module.Name,
			)
		}
		moduleNames[module.Name] = moduleCID
		modules[moduleCID.String()] = module
	}
	actualSet := make(map[string]cid.Cid)
	for _, event := range eventOrder {
		module, ok := modules[event.Opcode.String()]
		if !ok {
			return nil, machineError(ErrorUnsupportedOpcode, event.Opcode, "instruction module is not imported")
		}
		actualSet[event.Opcode.String()] = event.Opcode
		if err := validateInstruction(event, module, control); err != nil {
			return nil, machineError(ErrorInvalidProgram, event.CID, "%v", err)
		}
	}
	actual := make([]cid.Cid, 0, len(actualSet))
	for _, moduleCID := range actualSet {
		actual = append(actual, moduleCID)
	}
	actual, err = canonicalCIDs(actual)
	if err != nil || !equalCIDs(actual, descriptor.Modules) {
		return nil, machineError(ErrorInvalidProgram, descriptorCID, "imported modules do not equal referenced modules")
	}
	return &Machine{
		store: store, protocols: protocols, descriptorCID: descriptorCID,
		descriptor: descriptor, events: events, successors: successors,
		control: control, modules: modules,
	}, nil
}

func validateInstruction(event programEvent, module opcodeModule, control map[string]cid.Cid) error {
	if len(event.Operands) != len(module.OperandTypes) {
		return fmt.Errorf("opcode %q expects %d operands, got %d", module.Name, len(module.OperandTypes), len(event.Operands))
	}
	for index, want := range module.OperandTypes {
		switch want {
		case "any":
		case "text":
			if event.Operands[index].Kind != ValueText {
				return fmt.Errorf("operand %d must be text", index)
			}
		default:
			return fmt.Errorf("unsupported operand type %q", want)
		}
	}
	if module.Body.Operation == "branch-if-label" || module.Body.Operation == "jump-label" || module.Body.Operation == "call-label" {
		label := event.Operands[module.Body.Operand].Text
		if _, ok := control[label]; !ok {
			return fmt.Errorf("branch label %q is unresolved", label)
		}
	}
	return nil
}

func equalCIDs(left, right []cid.Cid) bool {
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
