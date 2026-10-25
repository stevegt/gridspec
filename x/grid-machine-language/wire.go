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

	"github.com/promisegrid/gridspec/internal/gridwire"
)

type programDescriptor struct {
	Profile      cid.Cid
	Environment  cid.Cid
	Head         cid.Cid
	Entry        cid.Cid
	StaticData   cid.Cid
	Control      cid.Cid
	Modules      []cid.Cid
	Capabilities []cid.Cid
}

type programEvent struct {
	CID      cid.Cid
	Previous cid.Cid
	Opcode   cid.Cid
	Operands []Value
}

type controlEntry struct {
	Label  string
	Target cid.Cid
}

type continuation struct {
	Descriptor        cid.Cid
	RunContext        cid.Cid
	TransitionContext cid.Cid
	ResumePC          cid.Cid
	State             cid.Cid
	Pending           cid.Cid
}

type effectRequest struct {
	CID               cid.Cid
	RunContext        cid.Cid
	TransitionContext cid.Cid
	Descriptor        cid.Cid
	PC                cid.Cid
	Kind              string
	Payload           cid.Cid
}

type effectObservation struct {
	Request cid.Cid
	Result  cid.Cid
}

func readExact(ctx context.Context, store Store, blockCID cid.Cid) ([]byte, error) {
	if store == nil || !blockCID.Defined() {
		return nil, machineError(ErrorMissingBlock, blockCID, "defined block and store are required")
	}
	data, err := store.Get(ctx, blockCID)
	if err != nil {
		return nil, machineError(ErrorMissingBlock, blockCID, "%v", err)
	}
	if len(data) > maxMachineBlockBytes {
		return nil, machineError(ErrorCorruptBlock, blockCID, "block exceeds 64 MiB")
	}
	recomputed, err := blockCID.Prefix().Sum(data)
	if err != nil || !recomputed.Equals(blockCID) {
		return nil, machineError(ErrorCorruptBlock, blockCID, "bytes do not match CID")
	}
	return data, nil
}

func putGrid(ctx context.Context, store Store, protocol cid.Cid, slots ...[]byte) (cid.Cid, error) {
	encoded, err := gridwire.BuildEnvelope(protocol, slots...)
	if err != nil {
		return cid.Undef, err
	}
	if len(encoded) > maxMachineBlockBytes {
		return cid.Undef, fmt.Errorf("Grid block exceeds 64 MiB")
	}
	blockCID, err := gridwire.GridCID(encoded)
	if err != nil {
		return cid.Undef, err
	}
	if err := store.Put(ctx, blockCID, encoded); err != nil {
		return cid.Undef, err
	}
	return blockCID, nil
}

func expectEnvelope(data []byte, protocol cid.Cid, slots int) (gridwire.Envelope, error) {
	envelope, err := gridwire.ParseEnvelope(data)
	if err != nil {
		return gridwire.Envelope{}, err
	}
	if !envelope.Protocol.Equals(protocol) || len(envelope.Slots) != slots {
		return gridwire.Envelope{}, fmt.Errorf("unexpected protocol or slot count")
	}
	return envelope, nil
}

func encodeNullableCID(value cid.Cid) ([]byte, error) {
	if !value.Defined() {
		return gridwire.Encode(nil)
	}
	return gridwire.EncodeCID(value)
}

func decodeNullableCID(data []byte) (cid.Cid, error) {
	if bytes.Equal(data, []byte{0xf6}) {
		return cid.Undef, nil
	}
	return gridwire.DecodeCID(data)
}

func encodeCIDList(values []cid.Cid) ([]byte, error) {
	tags := make([]cbor.Tag, len(values))
	for index, value := range values {
		if !value.Defined() {
			return nil, fmt.Errorf("CID list contains undefined value")
		}
		tags[index] = gridwire.TagCID(value)
	}
	return gridwire.Encode(tags)
}

func decodeCIDList(data []byte) ([]cid.Cid, error) {
	var tags []cbor.Tag
	if err := gridwire.Canonical(data, &tags); err != nil {
		return nil, err
	}
	result := make([]cid.Cid, len(tags))
	for index, tag := range tags {
		value, err := gridwire.ParseCIDTag(tag)
		if err != nil {
			return nil, err
		}
		result[index] = value
	}
	return result, nil
}

func canonicalCIDs(values []cid.Cid) ([]cid.Cid, error) {
	result := append([]cid.Cid(nil), values...)
	for _, value := range result {
		if !value.Defined() {
			return nil, fmt.Errorf("undefined CID")
		}
	}
	sort.Slice(result, func(left, right int) bool {
		return bytes.Compare(result[left].Bytes(), result[right].Bytes()) < 0
	})
	for index := 1; index < len(result); index++ {
		if result[index].Equals(result[index-1]) {
			return nil, fmt.Errorf("duplicate CID %s", result[index])
		}
	}
	return result, nil
}

func isCanonicalCIDs(values []cid.Cid) bool {
	for index, value := range values {
		if !value.Defined() {
			return false
		}
		if index > 0 && bytes.Compare(values[index-1].Bytes(), value.Bytes()) >= 0 {
			return false
		}
	}
	return true
}

const maxValueNesting = 64

func encodeValue(value Value) ([]byte, error) {
	return encodeValueDepth(value, false, 0)
}

func encodeValueForProfile(value Value, protocols Protocols) ([]byte, error) {
	return encodeValueDepth(value, isV1Profile(protocols.Profile), 0)
}

func encodeValueDepth(value Value, allowList bool, depth int) ([]byte, error) {
	if err := validateValueDepth(value, allowList, depth); err != nil {
		return nil, err
	}
	var payload any
	switch value.Kind {
	case ValueNull:
		payload = nil
	case ValueBool:
		payload = value.Bool
	case ValueInt:
		payload = value.Int
	case ValueText:
		payload = value.Text
	case ValueBytes:
		payload = append([]byte(nil), value.Bytes...)
	case ValueCID:
		payload = gridwire.TagCID(value.CID)
	case ValueList:
		items := make([]cbor.RawMessage, len(value.List))
		for index, item := range value.List {
			encoded, err := encodeValueDepth(item, allowList, depth+1)
			if err != nil {
				return nil, err
			}
			items[index] = encoded
		}
		payload = items
	}
	return gridwire.Encode([]any{string(value.Kind), payload})
}

func decodeValue(data []byte) (Value, error) {
	return decodeValueDepth(data, false, 0)
}

func decodeValueForProfile(data []byte, protocols Protocols) (Value, error) {
	return decodeValueDepth(data, isV1Profile(protocols.Profile), 0)
}

func decodeValueDepth(data []byte, allowList bool, depth int) (Value, error) {
	var parts []cbor.RawMessage
	if err := gridwire.Canonical(data, &parts); err != nil || len(parts) != 2 {
		return Value{}, fmt.Errorf("value must contain kind and payload")
	}
	var kind string
	if err := gridwire.Decode(parts[0], &kind); err != nil {
		return Value{}, err
	}
	value := Value{Kind: ValueKind(kind)}
	switch value.Kind {
	case ValueNull:
		var payload any
		if err := gridwire.Decode(parts[1], &payload); err != nil || payload != nil {
			return Value{}, fmt.Errorf("null value has non-null payload")
		}
	case ValueBool:
		if err := gridwire.Decode(parts[1], &value.Bool); err != nil {
			return Value{}, err
		}
	case ValueInt:
		if err := gridwire.Decode(parts[1], &value.Int); err != nil {
			return Value{}, err
		}
	case ValueText:
		if err := gridwire.Decode(parts[1], &value.Text); err != nil {
			return Value{}, err
		}
	case ValueBytes:
		if err := gridwire.Decode(parts[1], &value.Bytes); err != nil {
			return Value{}, err
		}
	case ValueCID:
		parsed, err := gridwire.DecodeCID(parts[1])
		if err != nil {
			return Value{}, err
		}
		value.CID = parsed
	case ValueList:
		if !allowList || depth >= maxValueNesting {
			return Value{}, fmt.Errorf("list value is not admitted at this depth")
		}
		var items []cbor.RawMessage
		if err := gridwire.Canonical(parts[1], &items); err != nil {
			return Value{}, err
		}
		value.List = make([]Value, len(items))
		for index, item := range items {
			decoded, err := decodeValueDepth(item, allowList, depth+1)
			if err != nil {
				return Value{}, fmt.Errorf("list item %d: %w", index, err)
			}
			value.List[index] = decoded
		}
	default:
		return Value{}, fmt.Errorf("unknown value kind %q", kind)
	}
	if err := validateValueDepth(value, allowList, depth); err != nil {
		return Value{}, err
	}
	reencoded, _ := encodeValueDepth(value, allowList, depth)
	if !bytes.Equal(reencoded, data) {
		return Value{}, fmt.Errorf("value is not canonical")
	}
	return value, nil
}

func validateValue(value Value) error {
	return validateValueDepth(value, true, 0)
}

func validateValueDepth(value Value, allowList bool, depth int) error {
	if depth > maxValueNesting {
		return fmt.Errorf("value nesting exceeds %d", maxValueNesting)
	}
	if value.Kind != ValueBool && value.Bool {
		return fmt.Errorf("unused boolean payload")
	}
	if value.Kind != ValueInt && value.Int != 0 {
		return fmt.Errorf("unused integer payload")
	}
	if value.Kind != ValueText && value.Text != "" {
		return fmt.Errorf("unused text payload")
	}
	if value.Kind != ValueBytes && len(value.Bytes) != 0 {
		return fmt.Errorf("unused bytes payload")
	}
	if value.Kind != ValueCID && value.CID.Defined() {
		return fmt.Errorf("unused CID payload")
	}
	if value.Kind != ValueList && len(value.List) != 0 {
		return fmt.Errorf("unused list payload")
	}
	switch value.Kind {
	case ValueNull, ValueBool, ValueInt:
		return nil
	case ValueText:
		if !utf8.ValidString(value.Text) {
			return fmt.Errorf("text is not UTF-8")
		}
		return nil
	case ValueBytes:
		return nil
	case ValueCID:
		if !value.CID.Defined() {
			return fmt.Errorf("CID value is undefined")
		}
		return nil
	case ValueList:
		if !allowList {
			return fmt.Errorf("list values require machine profile v1")
		}
		if depth >= maxValueNesting && len(value.List) > 0 {
			return fmt.Errorf("value nesting exceeds %d", maxValueNesting)
		}
		for index, item := range value.List {
			if err := validateValueDepth(item, allowList, depth+1); err != nil {
				return fmt.Errorf("list item %d: %w", index, err)
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported value kind %q", value.Kind)
	}
}

func encodeValues(values []Value) ([]byte, error) {
	return encodeValuesFor(values, false)
}

func encodeValuesForProfile(values []Value, protocols Protocols) ([]byte, error) {
	return encodeValuesFor(values, isV1Profile(protocols.Profile))
}

func encodeValuesFor(values []Value, allowList bool) ([]byte, error) {
	items := make([]cbor.RawMessage, len(values))
	for index, value := range values {
		encoded, err := encodeValueDepth(value, allowList, 0)
		if err != nil {
			return nil, err
		}
		items[index] = encoded
	}
	return gridwire.Encode(items)
}

func decodeValues(data []byte) ([]Value, error) {
	return decodeValuesFor(data, false)
}

func decodeValuesForProfile(data []byte, protocols Protocols) ([]Value, error) {
	return decodeValuesFor(data, isV1Profile(protocols.Profile))
}

func decodeValuesFor(data []byte, allowList bool) ([]Value, error) {
	var items []cbor.RawMessage
	if err := gridwire.Canonical(data, &items); err != nil {
		return nil, err
	}
	result := make([]Value, len(items))
	for index, item := range items {
		value, err := decodeValueDepth(item, allowList, 0)
		if err != nil {
			return nil, fmt.Errorf("value %d: %w", index, err)
		}
		result[index] = value
	}
	return result, nil
}

func putValue(ctx context.Context, store Store, value Value) (cid.Cid, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	return putValueForProfile(ctx, store, protocols, value)
}

func putValueForProfile(ctx context.Context, store Store, protocols Protocols, value Value) (cid.Cid, error) {
	encoded, err := encodeValueForProfile(value, protocols)
	if err != nil {
		return cid.Undef, err
	}
	if len(encoded) > maxMachineBlockBytes {
		return cid.Undef, fmt.Errorf("value block exceeds 64 MiB")
	}
	blockCID, err := gridwire.DAGCBORCID(encoded)
	if err != nil {
		return cid.Undef, err
	}
	if err := store.Put(ctx, blockCID, encoded); err != nil {
		return cid.Undef, err
	}
	return blockCID, nil
}

func getValue(ctx context.Context, store Store, blockCID cid.Cid) (Value, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return Value{}, err
	}
	return getValueForProfile(ctx, store, protocols, blockCID)
}

func getValueForProfile(ctx context.Context, store Store, protocols Protocols, blockCID cid.Cid) (Value, error) {
	if blockCID.Prefix().Codec != gridwire.DAGCBORCodec {
		return Value{}, machineError(ErrorUnsupportedObject, blockCID, "value must use DAG-CBOR codec")
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return Value{}, err
	}
	value, err := decodeValueForProfile(data, protocols)
	if err != nil {
		return Value{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	return value, nil
}

func putOpcodeModule(ctx context.Context, store Store, protocols Protocols, value opcodeModule) (cid.Cid, error) {
	if err := validateOpcodeModule(value); err != nil {
		return cid.Undef, err
	}
	profile, _ := gridwire.EncodeCID(value.Profile)
	name, _ := gridwire.Encode(value.Name)
	operandTypes, _ := gridwire.Encode(value.OperandTypes)
	effect, _ := gridwire.Encode(value.Effect)
	fuel, _ := gridwire.Encode(value.Fuel)
	body, _ := gridwire.Encode(value.Body)
	return putGrid(ctx, store, protocols.Opcode, profile, name, operandTypes, effect, fuel, body)
}

func decodeOpcodeModule(blockCID cid.Cid, data []byte, protocols Protocols) (opcodeModule, error) {
	envelope, err := expectEnvelope(data, protocols.Opcode, 6)
	if err != nil {
		return opcodeModule{}, machineError(ErrorUnsupportedOpcode, blockCID, "%v", err)
	}
	value := opcodeModule{CID: blockCID}
	if value.Profile, err = gridwire.DecodeCID(envelope.Slots[0]); err != nil {
		return opcodeModule{}, machineError(ErrorUnsupportedOpcode, blockCID, "%v", err)
	}
	if !value.Profile.Equals(protocols.Profile) {
		return opcodeModule{}, machineError(ErrorUnsupportedProfile, blockCID, "opcode selects %s", value.Profile)
	}
	if err = gridwire.Decode(envelope.Slots[1], &value.Name); err != nil {
		return opcodeModule{}, machineError(ErrorUnsupportedOpcode, blockCID, "%v", err)
	}
	if err = gridwire.Canonical(envelope.Slots[2], &value.OperandTypes); err != nil {
		return opcodeModule{}, machineError(ErrorUnsupportedOpcode, blockCID, "%v", err)
	}
	if err = gridwire.Decode(envelope.Slots[3], &value.Effect); err != nil {
		return opcodeModule{}, machineError(ErrorUnsupportedOpcode, blockCID, "%v", err)
	}
	if err = gridwire.Decode(envelope.Slots[4], &value.Fuel); err != nil {
		return opcodeModule{}, machineError(ErrorUnsupportedOpcode, blockCID, "%v", err)
	}
	if err = gridwire.Canonical(envelope.Slots[5], &value.Body); err != nil {
		return opcodeModule{}, machineError(ErrorUnsupportedOpcode, blockCID, "%v", err)
	}
	if err = validateOpcodeModule(value); err != nil {
		return opcodeModule{}, machineError(ErrorUnsupportedOpcode, blockCID, "%v", err)
	}
	return value, nil
}

func validateOpcodeModule(value opcodeModule) error {
	if !value.Profile.Defined() || strings.TrimSpace(value.Name) == "" || value.Name != strings.TrimSpace(value.Name) || !utf8.ValidString(value.Name) {
		return fmt.Errorf("opcode profile and trimmed UTF-8 name are required")
	}
	if value.Fuel == 0 {
		return fmt.Errorf("opcode fuel must be positive")
	}
	spec, ok := opcodeSpecFor(value.Profile, value.Body.Operation)
	if !ok {
		return fmt.Errorf("unsupported AST operation %q", value.Body.Operation)
	}
	effect := spec.Effect
	if effect == "" {
		effect = "pure"
	}
	if value.Name != spec.Name || value.Body.Operand != 0 || !equalStrings(value.OperandTypes, spec.OperandTypes) || value.Effect != effect {
		return fmt.Errorf("opcode metadata does not match AST operation %q", value.Body.Operation)
	}
	return nil
}

func opcodeSpecFor(profile cid.Cid, operation string) (opcodeSpec, bool) {
	v0, err := ProtocolCIDs()
	if err == nil && profile.Equals(v0.Profile) {
		for _, spec := range []opcodeSpec{
			{Name: "constant", Operation: "push-operand", OperandTypes: []string{"any"}},
			{Name: "add", Operation: "add-i64"},
			{Name: "branch-if", Operation: "branch-if-label", OperandTypes: []string{"text"}},
			{Name: "state-put", Operation: "state-put", OperandTypes: []string{"text"}, Effect: "state"},
			{Name: "effect-request", Operation: "await-effect", OperandTypes: []string{"text"}, Effect: "external"},
		} {
			if spec.Operation == operation {
				return spec, true
			}
		}
		return opcodeSpec{}, false
	}
	if isV1Profile(profile) {
		for _, spec := range v1OpcodeSpecs() {
			if spec.Operation == operation {
				return spec, true
			}
		}
	}
	return opcodeSpec{}, false
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

// PutState stores a canonical v0 machine state.
func PutState(ctx context.Context, store Store, state State) (cid.Cid, error) {
	if store == nil {
		return cid.Undef, fmt.Errorf("store is required")
	}
	protocols, err := ProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	return putState(ctx, store, protocols, state)
}

// PutStateForProfile stores state using the selected profile's exact value and
// frame encoding.
func PutStateForProfile(ctx context.Context, store Store, profile cid.Cid, state State) (cid.Cid, error) {
	if store == nil {
		return cid.Undef, fmt.Errorf("store is required")
	}
	target, err := targetForProfile(profile)
	if err != nil {
		return cid.Undef, err
	}
	return putState(ctx, store, target.Protocols, state)
}

func putState(ctx context.Context, store Store, protocols Protocols, state State) (cid.Cid, error) {
	if transient, ok := store.(interface {
		putTransientState(context.Context, Protocols, State) (cid.Cid, error)
	}); ok {
		return transient.putTransientState(ctx, protocols, state)
	}
	return putStateCanonical(ctx, store, protocols, state)
}

func putStateCanonical(ctx context.Context, store Store, protocols Protocols, state State) (cid.Cid, error) {
	v1 := isV1Profile(protocols.Profile)
	if !v1 && len(state.Frames) != 0 {
		return cid.Undef, fmt.Errorf("call frames require machine profile v1")
	}
	stack, err := encodeValuesForProfile(state.Stack, protocols)
	if err != nil {
		return cid.Undef, err
	}
	bindingBytes, err := encodeBindings(state.Data, protocols)
	if err != nil {
		return cid.Undef, err
	}
	profile, _ := gridwire.EncodeCID(protocols.Profile)
	if !v1 {
		return putGrid(ctx, store, protocols.State, profile, stack, bindingBytes)
	}
	if len(state.Frames) > 1024 {
		return cid.Undef, fmt.Errorf("call frames exceed 1024")
	}
	frames := make([]cbor.RawMessage, len(state.Frames))
	for index, frame := range state.Frames {
		returnBytes, err := encodeNullableCID(frame.Return)
		if err != nil {
			return cid.Undef, err
		}
		locals, err := encodeBindings(frame.Locals, protocols)
		if err != nil {
			return cid.Undef, fmt.Errorf("frame %d: %w", index, err)
		}
		frames[index], err = gridwire.Encode([]cbor.RawMessage{returnBytes, locals})
		if err != nil {
			return cid.Undef, err
		}
	}
	frameBytes, _ := gridwire.Encode(frames)
	return putGrid(ctx, store, protocols.State, profile, stack, bindingBytes, frameBytes)
}

func decodeState(blockCID cid.Cid, data []byte, protocols Protocols) (State, error) {
	v1 := isV1Profile(protocols.Profile)
	slots := 3
	if v1 {
		slots = 4
	}
	envelope, err := expectEnvelope(data, protocols.State, slots)
	if err != nil {
		return State{}, machineError(ErrorInvalidState, blockCID, "%v", err)
	}
	profile, err := gridwire.DecodeCID(envelope.Slots[0])
	if err != nil || !profile.Equals(protocols.Profile) {
		return State{}, machineError(ErrorUnsupportedProfile, blockCID, "invalid state profile")
	}
	stack, err := decodeValuesForProfile(envelope.Slots[1], protocols)
	if err != nil {
		return State{}, machineError(ErrorInvalidState, blockCID, "%v", err)
	}
	bindings, err := decodeBindings(envelope.Slots[2], protocols)
	if err != nil {
		return State{}, machineError(ErrorInvalidState, blockCID, "%v", err)
	}
	result := State{Stack: stack, Data: bindings}
	if v1 {
		var rawFrames []cbor.RawMessage
		if err := gridwire.Canonical(envelope.Slots[3], &rawFrames); err != nil || len(rawFrames) > 1024 {
			return State{}, machineError(ErrorInvalidState, blockCID, "invalid call frames")
		}
		result.Frames = make([]Frame, len(rawFrames))
		for index, raw := range rawFrames {
			var pair []cbor.RawMessage
			if err := gridwire.Canonical(raw, &pair); err != nil || len(pair) != 2 {
				return State{}, machineError(ErrorInvalidState, blockCID, "frame %d is malformed", index)
			}
			returnCID, err := decodeNullableCID(pair[0])
			if err != nil {
				return State{}, machineError(ErrorInvalidState, blockCID, "frame %d return: %v", index, err)
			}
			locals, err := decodeBindings(pair[1], protocols)
			if err != nil {
				return State{}, machineError(ErrorInvalidState, blockCID, "frame %d: %v", index, err)
			}
			result.Frames[index] = Frame{Return: returnCID, Locals: locals}
		}
	}
	return result, nil
}

func encodeBindings(bindings map[string]Value, protocols Protocols) ([]byte, error) {
	keys := make([]string, 0, len(bindings))
	for key := range bindings {
		if key == "" || !utf8.ValidString(key) {
			return nil, fmt.Errorf("binding keys must be nonempty UTF-8")
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	items := make([]cbor.RawMessage, len(keys))
	for index, key := range keys {
		keyBytes, _ := gridwire.Encode(key)
		valueBytes, err := encodeValueForProfile(bindings[key], protocols)
		if err != nil {
			return nil, err
		}
		items[index], err = gridwire.Encode([]cbor.RawMessage{keyBytes, valueBytes})
		if err != nil {
			return nil, err
		}
	}
	return gridwire.Encode(items)
}

func decodeBindings(data []byte, protocols Protocols) (map[string]Value, error) {
	var rawBindings []cbor.RawMessage
	if err := gridwire.Canonical(data, &rawBindings); err != nil {
		return nil, err
	}
	result := make(map[string]Value, len(rawBindings))
	previous := ""
	for index, raw := range rawBindings {
		var pair []cbor.RawMessage
		if err := gridwire.Canonical(raw, &pair); err != nil || len(pair) != 2 {
			return nil, fmt.Errorf("binding %d is malformed", index)
		}
		var key string
		if err := gridwire.Decode(pair[0], &key); err != nil || key == "" || !utf8.ValidString(key) || (index > 0 && key <= previous) {
			return nil, fmt.Errorf("binding keys are not canonical")
		}
		value, err := decodeValueForProfile(pair[1], protocols)
		if err != nil {
			return nil, err
		}
		result[key], previous = value, key
	}
	return result, nil
}

func getState(ctx context.Context, store Store, protocols Protocols, blockCID cid.Cid) (State, error) {
	if transient, ok := store.(interface {
		getTransientState(cid.Cid) (State, bool)
	}); ok {
		if state, found := transient.getTransientState(blockCID); found {
			return state, nil
		}
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return State{}, err
	}
	return decodeState(blockCID, data, protocols)
}

// PutBudget stores a canonical fuel budget.
func PutBudget(ctx context.Context, store Store, remaining uint64) (cid.Cid, error) {
	if store == nil {
		return cid.Undef, fmt.Errorf("store is required")
	}
	protocols, err := ProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	return putBudget(ctx, store, protocols, remaining)
}

func putBudget(ctx context.Context, store Store, protocols Protocols, remaining uint64) (cid.Cid, error) {
	kind, _ := gridwire.Encode("budget")
	profile, _ := gridwire.EncodeCID(protocols.Profile)
	fuel, _ := gridwire.Encode(remaining)
	return putGrid(ctx, store, protocols.Execution, kind, profile, fuel)
}

func decodeBudget(blockCID cid.Cid, data []byte, protocols Protocols) (uint64, error) {
	envelope, err := expectEnvelope(data, protocols.Execution, 3)
	if err != nil {
		return 0, machineError(ErrorInvalidBudget, blockCID, "%v", err)
	}
	var kind string
	if err := gridwire.Decode(envelope.Slots[0], &kind); err != nil || kind != "budget" {
		return 0, machineError(ErrorInvalidBudget, blockCID, "not a budget")
	}
	profile, err := gridwire.DecodeCID(envelope.Slots[1])
	if err != nil || !profile.Equals(protocols.Profile) {
		return 0, machineError(ErrorUnsupportedProfile, blockCID, "invalid budget profile")
	}
	var fuel uint64
	if err := gridwire.Decode(envelope.Slots[2], &fuel); err != nil {
		return 0, machineError(ErrorInvalidBudget, blockCID, "%v", err)
	}
	return fuel, nil
}

func getBudget(ctx context.Context, store Store, protocols Protocols, blockCID cid.Cid) (uint64, error) {
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return 0, err
	}
	return decodeBudget(blockCID, data, protocols)
}

func encodeDescriptor(value programDescriptor, protocols Protocols) ([][]byte, error) {
	profile, _ := gridwire.EncodeCID(value.Profile)
	environment, _ := gridwire.EncodeCID(value.Environment)
	head, _ := gridwire.EncodeCID(value.Head)
	entry, _ := gridwire.EncodeCID(value.Entry)
	staticData, _ := gridwire.EncodeCID(value.StaticData)
	control, _ := gridwire.EncodeCID(value.Control)
	modules, err := encodeCIDList(value.Modules)
	if err != nil {
		return nil, err
	}
	capabilities, err := encodeCIDList(value.Capabilities)
	if err != nil {
		return nil, err
	}
	return [][]byte{profile, environment, head, entry, staticData, control, modules, capabilities}, nil
}

func decodeDescriptor(blockCID cid.Cid, data []byte, protocols Protocols) (programDescriptor, error) {
	envelope, err := expectEnvelope(data, protocols.Descriptor, 8)
	if err != nil {
		return programDescriptor{}, machineError(ErrorInvalidProgram, blockCID, "%v", err)
	}
	value := programDescriptor{}
	fields := []*cid.Cid{&value.Profile, &value.Environment, &value.Head, &value.Entry, &value.StaticData, &value.Control}
	for index, destination := range fields {
		*destination, err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return programDescriptor{}, machineError(ErrorInvalidProgram, blockCID, "CID slot %d: %v", index+1, err)
		}
	}
	if !value.Profile.Equals(protocols.Profile) {
		return programDescriptor{}, machineError(ErrorUnsupportedProfile, blockCID, "descriptor selects %s", value.Profile)
	}
	if value.Modules, err = decodeCIDList(envelope.Slots[6]); err != nil || !isCanonicalCIDs(value.Modules) {
		return programDescriptor{}, machineError(ErrorInvalidProgram, blockCID, "module list is not canonical")
	}
	if value.Capabilities, err = decodeCIDList(envelope.Slots[7]); err != nil || !isCanonicalCIDs(value.Capabilities) {
		return programDescriptor{}, machineError(ErrorInvalidProgram, blockCID, "capability list is not canonical")
	}
	return value, nil
}

func encodeEvent(previous, opcode cid.Cid, operands []Value, protocols Protocols) ([][]byte, error) {
	previousBytes, err := encodeNullableCID(previous)
	if err != nil {
		return nil, err
	}
	opcodeBytes, _ := gridwire.EncodeCID(opcode)
	operandBytes, err := encodeValuesForProfile(operands, protocols)
	if err != nil {
		return nil, err
	}
	return [][]byte{previousBytes, opcodeBytes, operandBytes}, nil
}

func decodeEvent(blockCID cid.Cid, data []byte, protocols Protocols) (programEvent, error) {
	envelope, err := expectEnvelope(data, protocols.Instruction, 3)
	if err != nil {
		return programEvent{}, machineError(ErrorInvalidProgram, blockCID, "%v", err)
	}
	value := programEvent{CID: blockCID}
	if value.Previous, err = decodeNullableCID(envelope.Slots[0]); err != nil {
		return programEvent{}, machineError(ErrorInvalidProgram, blockCID, "%v", err)
	}
	if value.Opcode, err = gridwire.DecodeCID(envelope.Slots[1]); err != nil {
		return programEvent{}, machineError(ErrorInvalidProgram, blockCID, "%v", err)
	}
	if value.Operands, err = decodeValuesForProfile(envelope.Slots[2], protocols); err != nil {
		return programEvent{}, machineError(ErrorInvalidProgram, blockCID, "%v", err)
	}
	return value, nil
}

func encodeControl(entries []controlEntry, protocols Protocols) ([][]byte, error) {
	profile, _ := gridwire.EncodeCID(protocols.Profile)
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
	return [][]byte{profile, values}, nil
}

func decodeControl(blockCID cid.Cid, data []byte, protocols Protocols) ([]controlEntry, error) {
	envelope, err := expectEnvelope(data, protocols.Control, 2)
	if err != nil {
		return nil, machineError(ErrorInvalidProgram, blockCID, "%v", err)
	}
	profile, err := gridwire.DecodeCID(envelope.Slots[0])
	if err != nil || !profile.Equals(protocols.Profile) {
		return nil, machineError(ErrorUnsupportedProfile, blockCID, "invalid control-table profile")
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
			return nil, machineError(ErrorInvalidProgram, blockCID, "control entry %d is malformed", index)
		}
		if err := gridwire.Decode(pair[0], &result[index].Label); err != nil || result[index].Label == "" || !utf8.ValidString(result[index].Label) || (index > 0 && result[index].Label <= previous) {
			return nil, machineError(ErrorInvalidProgram, blockCID, "control labels are not canonical")
		}
		if result[index].Target, err = gridwire.DecodeCID(pair[1]); err != nil {
			return nil, machineError(ErrorInvalidProgram, blockCID, "%v", err)
		}
		previous = result[index].Label
	}
	return result, nil
}

func cloneState(state State) State {
	result := State{
		Stack: make([]Value, len(state.Stack)), Data: make(map[string]Value, len(state.Data)),
		Frames: make([]Frame, len(state.Frames)),
	}
	for index, value := range state.Stack {
		result.Stack[index] = cloneValue(value)
	}
	for key, value := range state.Data {
		result.Data[key] = cloneValue(value)
	}
	for index, frame := range state.Frames {
		result.Frames[index] = Frame{Return: frame.Return, Locals: make(map[string]Value, len(frame.Locals))}
		for key, value := range frame.Locals {
			result.Frames[index].Locals[key] = cloneValue(value)
		}
	}
	return result
}

// copyStateForStep copies mutable containers while sharing immutable Value
// payloads. v1 operations allocate before changing bytes or list contents, so
// a local reduction need not recursively copy the complete compiler state at
// every instruction.
func copyStateForStep(state State) State {
	result := State{
		Stack:  append([]Value(nil), state.Stack...),
		Data:   make(map[string]Value, len(state.Data)),
		Frames: make([]Frame, len(state.Frames)),
	}
	for key, value := range state.Data {
		result.Data[key] = value
	}
	for index, frame := range state.Frames {
		result.Frames[index] = Frame{Return: frame.Return, Locals: make(map[string]Value, len(frame.Locals))}
		for key, value := range frame.Locals {
			result.Frames[index].Locals[key] = value
		}
	}
	return result
}

func cloneValue(value Value) Value {
	value.Bytes = append([]byte(nil), value.Bytes...)
	items := value.List
	value.List = make([]Value, len(items))
	for index, item := range items {
		value.List[index] = cloneValue(item)
	}
	return value
}
