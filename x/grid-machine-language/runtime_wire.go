package gridmachine

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/gridwire"
)

func putContinuation(ctx context.Context, store Store, protocols Protocols, value continuation) (cid.Cid, error) {
	kind, _ := gridwire.Encode("continuation")
	profile, _ := gridwire.EncodeCID(protocols.Profile)
	descriptor, _ := gridwire.EncodeCID(value.Descriptor)
	runContext, _ := gridwire.EncodeCID(value.RunContext)
	transitionContext, _ := gridwire.EncodeCID(value.TransitionContext)
	resumePC, err := encodeNullableCID(value.ResumePC)
	if err != nil {
		return cid.Undef, err
	}
	state, _ := gridwire.EncodeCID(value.State)
	pending, err := encodeNullableCID(value.Pending)
	if err != nil {
		return cid.Undef, err
	}
	return putGrid(ctx, store, protocols.Execution, kind, profile, descriptor, runContext, transitionContext, resumePC, state, pending)
}

func decodeContinuation(blockCID cid.Cid, data []byte, protocols Protocols) (continuation, error) {
	envelope, err := expectEnvelope(data, protocols.Execution, 8)
	if err != nil {
		return continuation{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	var kind string
	if err := gridwire.Decode(envelope.Slots[0], &kind); err != nil || kind != "continuation" {
		return continuation{}, machineError(ErrorUnsupportedObject, blockCID, "not a continuation")
	}
	profile, err := gridwire.DecodeCID(envelope.Slots[1])
	if err != nil || !profile.Equals(protocols.Profile) {
		return continuation{}, machineError(ErrorUnsupportedProfile, blockCID, "invalid continuation profile")
	}
	value := continuation{}
	if value.Descriptor, err = gridwire.DecodeCID(envelope.Slots[2]); err != nil {
		return continuation{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	if value.RunContext, err = gridwire.DecodeCID(envelope.Slots[3]); err != nil {
		return continuation{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	if value.TransitionContext, err = gridwire.DecodeCID(envelope.Slots[4]); err != nil {
		return continuation{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	if value.ResumePC, err = decodeNullableCID(envelope.Slots[5]); err != nil {
		return continuation{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	if value.State, err = gridwire.DecodeCID(envelope.Slots[6]); err != nil {
		return continuation{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	if value.Pending, err = decodeNullableCID(envelope.Slots[7]); err != nil {
		return continuation{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	return value, nil
}

func getContinuation(ctx context.Context, store Store, protocols Protocols, blockCID cid.Cid) (continuation, error) {
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return continuation{}, err
	}
	return decodeContinuation(blockCID, data, protocols)
}

func putEffectRequest(ctx context.Context, store Store, protocols Protocols, value effectRequest) (cid.Cid, error) {
	if strings.TrimSpace(value.Kind) == "" || value.Kind != strings.TrimSpace(value.Kind) || !utf8.ValidString(value.Kind) {
		return cid.Undef, fmt.Errorf("effect kind must be trimmed nonempty UTF-8")
	}
	kind, _ := gridwire.Encode("request")
	profile, _ := gridwire.EncodeCID(protocols.Profile)
	runContext, _ := gridwire.EncodeCID(value.RunContext)
	transitionContext, _ := gridwire.EncodeCID(value.TransitionContext)
	descriptor, _ := gridwire.EncodeCID(value.Descriptor)
	pc, _ := gridwire.EncodeCID(value.PC)
	effectKind, _ := gridwire.Encode(value.Kind)
	payload, _ := gridwire.EncodeCID(value.Payload)
	return putGrid(ctx, store, protocols.Effect, kind, profile, runContext, transitionContext, descriptor, pc, effectKind, payload)
}

func decodeEffectRequest(blockCID cid.Cid, data []byte, protocols Protocols) (effectRequest, error) {
	envelope, err := expectEnvelope(data, protocols.Effect, 8)
	if err != nil {
		return effectRequest{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	var form string
	if err := gridwire.Decode(envelope.Slots[0], &form); err != nil || form != "request" {
		return effectRequest{}, machineError(ErrorUnsupportedObject, blockCID, "not an effect request")
	}
	profile, err := gridwire.DecodeCID(envelope.Slots[1])
	if err != nil || !profile.Equals(protocols.Profile) {
		return effectRequest{}, machineError(ErrorUnsupportedProfile, blockCID, "invalid effect profile")
	}
	value := effectRequest{CID: blockCID}
	fields := []*cid.Cid{&value.RunContext, &value.TransitionContext, &value.Descriptor, &value.PC}
	for index, destination := range fields {
		*destination, err = gridwire.DecodeCID(envelope.Slots[index+2])
		if err != nil {
			return effectRequest{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
		}
	}
	if err := gridwire.Decode(envelope.Slots[6], &value.Kind); err != nil || strings.TrimSpace(value.Kind) == "" || value.Kind != strings.TrimSpace(value.Kind) || !utf8.ValidString(value.Kind) {
		return effectRequest{}, machineError(ErrorUnsupportedObject, blockCID, "invalid effect kind")
	}
	if value.Payload, err = gridwire.DecodeCID(envelope.Slots[7]); err != nil {
		return effectRequest{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	return value, nil
}

func getEffectRequest(ctx context.Context, store Store, protocols Protocols, blockCID cid.Cid) (effectRequest, error) {
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return effectRequest{}, err
	}
	return decodeEffectRequest(blockCID, data, protocols)
}

// PutObservation records a caller-supplied result for an existing request. It
// does not perform, authorize, or claim independent knowledge of the effect.
func PutObservation(ctx context.Context, store Store, request cid.Cid, result Value) (cid.Cid, error) {
	if store == nil {
		return cid.Undef, fmt.Errorf("store is required")
	}
	protocols, err := ProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	if _, err := getEffectRequest(ctx, store, protocols, request); err != nil {
		return cid.Undef, err
	}
	resultCID, err := putValue(ctx, store, result)
	if err != nil {
		return cid.Undef, err
	}
	kind, _ := gridwire.Encode("observation")
	profile, _ := gridwire.EncodeCID(protocols.Profile)
	requestBytes, _ := gridwire.EncodeCID(request)
	resultBytes, _ := gridwire.EncodeCID(resultCID)
	return putGrid(ctx, store, protocols.Effect, kind, profile, requestBytes, resultBytes)
}

func decodeObservation(blockCID cid.Cid, data []byte, protocols Protocols) (effectObservation, error) {
	envelope, err := expectEnvelope(data, protocols.Effect, 4)
	if err != nil {
		return effectObservation{}, machineError(ErrorInvalidObservation, blockCID, "%v", err)
	}
	var form string
	if err := gridwire.Decode(envelope.Slots[0], &form); err != nil || form != "observation" {
		return effectObservation{}, machineError(ErrorInvalidObservation, blockCID, "not an observation")
	}
	profile, err := gridwire.DecodeCID(envelope.Slots[1])
	if err != nil || !profile.Equals(protocols.Profile) {
		return effectObservation{}, machineError(ErrorUnsupportedProfile, blockCID, "invalid observation profile")
	}
	value := effectObservation{}
	if value.Request, err = gridwire.DecodeCID(envelope.Slots[2]); err != nil {
		return effectObservation{}, machineError(ErrorInvalidObservation, blockCID, "%v", err)
	}
	if value.Result, err = gridwire.DecodeCID(envelope.Slots[3]); err != nil {
		return effectObservation{}, machineError(ErrorInvalidObservation, blockCID, "%v", err)
	}
	return value, nil
}

func getObservation(ctx context.Context, store Store, protocols Protocols, blockCID cid.Cid) (effectObservation, error) {
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return effectObservation{}, err
	}
	return decodeObservation(blockCID, data, protocols)
}

func putDiagnostic(ctx context.Context, store Store, protocols Protocols, code, message string) (cid.Cid, error) {
	kind, _ := gridwire.Encode("diagnostic")
	profile, _ := gridwire.EncodeCID(protocols.Profile)
	codeBytes, _ := gridwire.Encode(code)
	messageBytes, _ := gridwire.Encode(message)
	return putGrid(ctx, store, protocols.Execution, kind, profile, codeBytes, messageBytes)
}

func putBudgetReceipt(ctx context.Context, store Store, protocols Protocols, descriptor, pc, state cid.Cid, required, available uint64) (cid.Cid, error) {
	kind, _ := gridwire.Encode("budget-receipt")
	profile, _ := gridwire.EncodeCID(protocols.Profile)
	descriptorBytes, _ := gridwire.EncodeCID(descriptor)
	pcBytes, _ := gridwire.EncodeCID(pc)
	stateBytes, _ := gridwire.EncodeCID(state)
	requiredBytes, _ := gridwire.Encode(required)
	availableBytes, _ := gridwire.Encode(available)
	return putGrid(ctx, store, protocols.Execution, kind, profile, descriptorBytes, pcBytes, stateBytes, requiredBytes, availableBytes)
}
