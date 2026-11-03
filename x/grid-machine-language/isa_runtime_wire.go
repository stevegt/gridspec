package gridmachine

import (
	"bytes"
	"context"
	"fmt"
	"sort"

	"github.com/fxamacker/cbor/v2"
	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

// PutISARunContext stores one run identity and its role bindings.
func PutISARunContext(ctx context.Context, store Store, value ISARunContext) (ISARunContext, error) {
	if store == nil || !value.Nonce.Defined() || !value.Program.Defined() || !value.InitialState.Defined() {
		return ISARunContext{}, fmt.Errorf("complete run context is required")
	}
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return ISARunContext{}, err
	}
	if err := materializeISAProtocols(ctx, store, protocols); err != nil {
		return ISARunContext{}, err
	}
	bindings := append([]RoleBinding(nil), value.Roles...)
	sort.Slice(bindings, func(left, right int) bool {
		return bytes.Compare(bindings[left].Role.Bytes(), bindings[right].Role.Bytes()) < 0
	})
	for index, binding := range bindings {
		if !binding.Role.Defined() || !binding.Agent.Defined() || (index > 0 && binding.Role.Equals(bindings[index-1].Role)) {
			return ISARunContext{}, fmt.Errorf("role bindings must be defined, sorted, and unique")
		}
		if _, err := loadAgentPublicKey(ctx, store, binding.Agent); err != nil {
			return ISARunContext{}, err
		}
	}
	value.Roles = bindings
	if err := validateISARunDependencies(ctx, store, value); err != nil {
		return ISARunContext{}, err
	}
	nonce, _ := gridwire.EncodeCID(value.Nonce)
	program, _ := gridwire.EncodeCID(value.Program)
	state, _ := gridwire.EncodeCID(value.InitialState)
	items := make([]cbor.RawMessage, len(bindings))
	for index, binding := range bindings {
		role, _ := gridwire.EncodeCID(binding.Role)
		agent, _ := gridwire.EncodeCID(binding.Agent)
		items[index], err = gridwire.Encode([]cbor.RawMessage{role, agent})
		if err != nil {
			return ISARunContext{}, err
		}
	}
	encodedBindings, _ := gridwire.Encode(items)
	value.CID, err = putGrid(ctx, store, protocols.Run, nonce, program, state, encodedBindings)
	return value, err
}

func loadISARunContext(ctx context.Context, store Store, blockCID cid.Cid) (ISARunContext, error) {
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return ISARunContext{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return ISARunContext{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Run, 4)
	if err != nil {
		return ISARunContext{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	value := ISARunContext{CID: blockCID}
	fields := []*cid.Cid{&value.Nonce, &value.Program, &value.InitialState}
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return ISARunContext{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
		}
	}
	var items []cbor.RawMessage
	if err := gridwire.Canonical(envelope.Slots[3], &items); err != nil {
		return ISARunContext{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	value.Roles = make([]RoleBinding, len(items))
	for index, item := range items {
		var pair []cbor.RawMessage
		if err := gridwire.Canonical(item, &pair); err != nil || len(pair) != 2 {
			return ISARunContext{}, machineError(ErrorUnsupportedObject, blockCID, "malformed role binding")
		}
		if value.Roles[index].Role, err = gridwire.DecodeCID(pair[0]); err != nil {
			return ISARunContext{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
		}
		if value.Roles[index].Agent, err = gridwire.DecodeCID(pair[1]); err != nil {
			return ISARunContext{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
		}
		if index > 0 && bytes.Compare(value.Roles[index-1].Role.Bytes(), value.Roles[index].Role.Bytes()) >= 0 {
			return ISARunContext{}, machineError(ErrorUnsupportedObject, blockCID, "role bindings are not canonical")
		}
	}
	if err := validateISARunDependencies(ctx, store, value); err != nil {
		return ISARunContext{}, err
	}
	return value, nil
}

// LoadISARunContext verifies and decodes one durable run descriptor.
func LoadISARunContext(ctx context.Context, store Store, blockCID cid.Cid) (ISARunContext, error) {
	return loadISARunContext(ctx, store, blockCID)
}

func validateISARunDependencies(ctx context.Context, store Store, value ISARunContext) error {
	if _, err := readExact(ctx, store, value.Nonce); err != nil {
		return err
	}
	machine, err := LoadISAProgram(ctx, store, value.Program)
	if err != nil {
		return err
	}
	roles := make([]cid.Cid, len(value.Roles))
	for index, binding := range value.Roles {
		roles[index] = binding.Role
		if _, err := loadAgentPublicKey(ctx, store, binding.Agent); err != nil {
			return err
		}
	}
	if !equalCIDLists(roles, machine.descriptor.Roles) {
		return machineError(ErrorInvalidProgram, value.Program, "run role bindings are not the program's exact role set")
	}
	if _, err := getState(ctx, store, machine.kernel.Protocols, value.InitialState); err != nil {
		return err
	}
	return nil
}

func (value ISARunContext) agentFor(role cid.Cid) (cid.Cid, bool) {
	index := sort.Search(len(value.Roles), func(index int) bool {
		return bytes.Compare(value.Roles[index].Role.Bytes(), role.Bytes()) >= 0
	})
	if index >= len(value.Roles) || !value.Roles[index].Role.Equals(role) {
		return cid.Undef, false
	}
	return value.Roles[index].Agent, true
}

func putISAContinuation(ctx context.Context, store Store, protocols ISAProtocols, value isaContinuation) (cid.Cid, error) {
	program, _ := gridwire.EncodeCID(value.Program)
	run, _ := gridwire.EncodeCID(value.Run)
	transition, err := encodeNullableCID(value.Transition)
	if err != nil {
		return cid.Undef, err
	}
	resume, _ := gridwire.EncodeCID(value.ResumePC)
	state, _ := gridwire.EncodeCID(value.State)
	pending, err := encodeNullableCID(value.Pending)
	if err != nil {
		return cid.Undef, err
	}
	return putGrid(ctx, store, protocols.Continuation, program, run, transition, resume, state, pending)
}

func loadISAContinuation(ctx context.Context, store Store, protocols ISAProtocols, blockCID cid.Cid) (isaContinuation, error) {
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return isaContinuation{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Continuation, 6)
	if err != nil {
		return isaContinuation{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	value := isaContinuation{}
	if value.Program, err = gridwire.DecodeCID(envelope.Slots[0]); err != nil {
		return value, err
	}
	if value.Run, err = gridwire.DecodeCID(envelope.Slots[1]); err != nil {
		return value, err
	}
	if value.Transition, err = decodeNullableCID(envelope.Slots[2]); err != nil {
		return value, err
	}
	if value.ResumePC, err = gridwire.DecodeCID(envelope.Slots[3]); err != nil {
		return value, err
	}
	if value.State, err = gridwire.DecodeCID(envelope.Slots[4]); err != nil {
		return value, err
	}
	if value.Pending, err = decodeNullableCID(envelope.Slots[5]); err != nil {
		return value, err
	}
	return value, nil
}

func putRoleHandoff(ctx context.Context, store Store, protocols ISAProtocols, value roleHandoffMessage) (cid.Cid, error) {
	program, _ := gridwire.EncodeCID(value.Program)
	run, _ := gridwire.EncodeCID(value.Run)
	acceptance, err := encodeNullableCID(value.Acceptance)
	if err != nil {
		return cid.Undef, err
	}
	continuation, _ := gridwire.EncodeCID(value.Continuation)
	role, _ := gridwire.EncodeCID(value.Role)
	return putGrid(ctx, store, protocols.Handoff, program, run, acceptance, continuation, role)
}

func loadRoleHandoff(ctx context.Context, store Store, protocols ISAProtocols, blockCID cid.Cid) (roleHandoffMessage, error) {
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return roleHandoffMessage{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Handoff, 5)
	if err != nil {
		return roleHandoffMessage{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	value := roleHandoffMessage{}
	if value.Program, err = gridwire.DecodeCID(envelope.Slots[0]); err != nil {
		return value, err
	}
	if value.Run, err = gridwire.DecodeCID(envelope.Slots[1]); err != nil {
		return value, err
	}
	if value.Acceptance, err = decodeNullableCID(envelope.Slots[2]); err != nil {
		return value, err
	}
	if value.Continuation, err = gridwire.DecodeCID(envelope.Slots[3]); err != nil {
		return value, err
	}
	if value.Role, err = gridwire.DecodeCID(envelope.Slots[4]); err != nil {
		return value, err
	}
	return value, nil
}

func putSideEffectRequest(ctx context.Context, store Store, effect SideEffectProtocol, value sideEffectRequestMessage) (cid.Cid, error) {
	fields := []cid.Cid{value.Protocol, value.Program, value.Run, value.Transition, value.Instruction, value.Payload, value.Continuation}
	slots := make([][]byte, len(fields))
	for index, field := range fields {
		if !field.Defined() {
			return cid.Undef, fmt.Errorf("side-effect request contains undefined CID")
		}
		slots[index], _ = gridwire.EncodeCID(field)
	}
	return putGrid(ctx, store, effect.RequestProtocol, slots...)
}

func loadSideEffectRequest(ctx context.Context, store Store, blockCID cid.Cid) (sideEffectRequestMessage, SideEffectProtocol, error) {
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return sideEffectRequestMessage{}, SideEffectProtocol{}, err
	}
	envelope, err := gridwire.ParseEnvelope(data)
	if err != nil || len(envelope.Slots) != 7 {
		return sideEffectRequestMessage{}, SideEffectProtocol{}, machineError(ErrorUnsupportedObject, blockCID, "invalid side-effect request")
	}
	value := sideEffectRequestMessage{}
	fields := []*cid.Cid{&value.Protocol, &value.Program, &value.Run, &value.Transition, &value.Instruction, &value.Payload, &value.Continuation}
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return value, SideEffectProtocol{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
		}
	}
	effect, err := LoadSideEffectProtocol(ctx, store, value.Protocol)
	if err != nil {
		return value, SideEffectProtocol{}, err
	}
	if !envelope.Protocol.Equals(effect.RequestProtocol) {
		return value, effect, machineError(ErrorUnsupportedObject, blockCID, "request protocol mismatch")
	}
	return value, effect, nil
}

// PutSideEffectReply records a caller-supplied reply without performing the
// side effect or claiming authority for the caller.
func PutSideEffectReply(ctx context.Context, store Store, request cid.Cid, status SideEffectStatus, payload cid.Cid) (cid.Cid, error) {
	if !validSideEffectStatus(status) || !payload.Defined() {
		return cid.Undef, fmt.Errorf("valid status and payload are required")
	}
	if _, err := readExact(ctx, store, payload); err != nil {
		return cid.Undef, err
	}
	_, effect, err := loadSideEffectRequest(ctx, store, request)
	if err != nil {
		return cid.Undef, err
	}
	requestBytes, _ := gridwire.EncodeCID(request)
	statusBytes, _ := gridwire.Encode(string(status))
	payloadBytes, _ := gridwire.EncodeCID(payload)
	return putGrid(ctx, store, effect.ReplyProtocol, requestBytes, statusBytes, payloadBytes)
}

func loadSideEffectReply(ctx context.Context, store Store, blockCID cid.Cid) (sideEffectReplyMessage, sideEffectRequestMessage, error) {
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return sideEffectReplyMessage{}, sideEffectRequestMessage{}, err
	}
	envelope, err := gridwire.ParseEnvelope(data)
	if err != nil || len(envelope.Slots) != 3 {
		return sideEffectReplyMessage{}, sideEffectRequestMessage{}, machineError(ErrorInvalidObservation, blockCID, "invalid side-effect reply")
	}
	value := sideEffectReplyMessage{}
	if value.Request, err = gridwire.DecodeCID(envelope.Slots[0]); err != nil {
		return value, sideEffectRequestMessage{}, err
	}
	var status string
	if err := gridwire.Decode(envelope.Slots[1], &status); err != nil || !validSideEffectStatus(SideEffectStatus(status)) {
		return value, sideEffectRequestMessage{}, machineError(ErrorInvalidObservation, blockCID, "invalid side-effect status")
	}
	value.Status = SideEffectStatus(status)
	if value.Payload, err = gridwire.DecodeCID(envelope.Slots[2]); err != nil {
		return value, sideEffectRequestMessage{}, err
	}
	request, effect, err := loadSideEffectRequest(ctx, store, value.Request)
	if err != nil {
		return value, request, err
	}
	if !envelope.Protocol.Equals(effect.ReplyProtocol) {
		return value, request, machineError(ErrorInvalidObservation, blockCID, "reply protocol mismatch")
	}
	return value, request, nil
}

func validSideEffectStatus(status SideEffectStatus) bool {
	switch status {
	case SideEffectSuccess, SideEffectRefused, SideEffectFailed, SideEffectUnknown:
		return true
	default:
		return false
	}
}
