package gridmachine

import (
	"context"
	"crypto/ed25519"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

// AgentTransition is one candidate append to one agent's local accepted
// history. Previous is a detached-signature CID, not a global run head.
type AgentTransition struct {
	CID          cid.Cid
	Agent        cid.Cid
	Role         cid.Cid
	Previous     cid.Cid
	Program      cid.Cid
	Run          cid.Cid
	Incoming     cid.Cid
	PC           cid.Cid
	StateBefore  cid.Cid
	Outcome      ISAActionKind
	StateAfter   cid.Cid
	Message      cid.Cid
	Continuation cid.Cid
	Limits       cid.Cid
	Clock        int64
}

// PutAgentTransition stores one unsigned transition record.
func PutAgentTransition(ctx context.Context, store Store, value AgentTransition) (AgentTransition, error) {
	if store == nil || !value.Agent.Defined() || !value.Role.Defined() || !value.Program.Defined() ||
		!value.Run.Defined() || !value.PC.Defined() || !value.StateBefore.Defined() ||
		!value.StateAfter.Defined() || !value.Limits.Defined() || !validISAAction(value.Outcome) {
		return AgentTransition{}, fmt.Errorf("complete agent transition is required")
	}
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return AgentTransition{}, err
	}
	if err := materializeISAProtocols(ctx, store, protocols); err != nil {
		return AgentTransition{}, err
	}
	if _, err := LoadExecutionLimits(ctx, store, value.Limits); err != nil {
		return AgentTransition{}, err
	}
	agent, _ := gridwire.EncodeCID(value.Agent)
	role, _ := gridwire.EncodeCID(value.Role)
	previous, _ := encodeNullableCID(value.Previous)
	program, _ := gridwire.EncodeCID(value.Program)
	run, _ := gridwire.EncodeCID(value.Run)
	incoming, _ := encodeNullableCID(value.Incoming)
	pc, _ := gridwire.EncodeCID(value.PC)
	before, _ := gridwire.EncodeCID(value.StateBefore)
	outcome, _ := gridwire.Encode(string(value.Outcome))
	after, _ := gridwire.EncodeCID(value.StateAfter)
	message, _ := encodeNullableCID(value.Message)
	continuation, _ := encodeNullableCID(value.Continuation)
	limits, _ := gridwire.EncodeCID(value.Limits)
	clock, _ := gridwire.Encode(value.Clock)
	value.CID, err = putGrid(ctx, store, protocols.Transition,
		agent, role, previous, program, run, incoming, pc, before, outcome,
		after, message, continuation, limits, clock,
	)
	return value, err
}

// LoadAgentTransition verifies and loads one transition record.
func LoadAgentTransition(ctx context.Context, store Store, blockCID cid.Cid) (AgentTransition, error) {
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return AgentTransition{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return AgentTransition{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Transition, 14)
	if err != nil {
		return AgentTransition{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	value := AgentTransition{CID: blockCID}
	fields := []*cid.Cid{&value.Agent, &value.Role}
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return AgentTransition{}, err
		}
	}
	if value.Previous, err = decodeNullableCID(envelope.Slots[2]); err != nil {
		return AgentTransition{}, err
	}
	fields = []*cid.Cid{&value.Program, &value.Run}
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index+3])
		if err != nil {
			return AgentTransition{}, err
		}
	}
	if value.Incoming, err = decodeNullableCID(envelope.Slots[5]); err != nil {
		return AgentTransition{}, err
	}
	if value.PC, err = gridwire.DecodeCID(envelope.Slots[6]); err != nil {
		return AgentTransition{}, err
	}
	if value.StateBefore, err = gridwire.DecodeCID(envelope.Slots[7]); err != nil {
		return AgentTransition{}, err
	}
	var outcome string
	if err := gridwire.Decode(envelope.Slots[8], &outcome); err != nil || !validISAAction(ISAActionKind(outcome)) {
		return AgentTransition{}, machineError(ErrorUnsupportedObject, blockCID, "invalid transition outcome")
	}
	value.Outcome = ISAActionKind(outcome)
	if value.StateAfter, err = gridwire.DecodeCID(envelope.Slots[9]); err != nil {
		return AgentTransition{}, err
	}
	if value.Message, err = decodeNullableCID(envelope.Slots[10]); err != nil {
		return AgentTransition{}, err
	}
	if value.Continuation, err = decodeNullableCID(envelope.Slots[11]); err != nil {
		return AgentTransition{}, err
	}
	if value.Limits, err = gridwire.DecodeCID(envelope.Slots[12]); err != nil {
		return AgentTransition{}, err
	}
	if _, err := LoadExecutionLimits(ctx, store, value.Limits); err != nil {
		return AgentTransition{}, err
	}
	if err := gridwire.Decode(envelope.Slots[13], &value.Clock); err != nil {
		return AgentTransition{}, err
	}
	return value, nil
}

func validISAAction(action ISAActionKind) bool {
	switch action {
	case ISAActionContinue, ISAActionRequest, ISAActionHandoff, ISAActionHalt:
		return true
	default:
		return false
	}
}

// SignAgentTransition signs one transition and verifies that the key matches
// the transition's declared agent identity.
func SignAgentTransition(ctx context.Context, store Store, private ed25519.PrivateKey, transition AgentTransition) (DetachedSignature, error) {
	publicCID, err := PutAgentPublicKey(ctx, store, private.Public().(ed25519.PublicKey))
	if err != nil {
		return DetachedSignature{}, err
	}
	if !publicCID.Equals(transition.Agent) {
		return DetachedSignature{}, fmt.Errorf("transition agent does not match signing key")
	}
	return SignCASObject(ctx, store, private, transition.CID)
}
