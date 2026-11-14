package gridmachine

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
	"github.com/promisegrid/gridspec/x/grid-machine-language/targetwire"
)

const (
	targetStepV1TargetRequest  = "target-request"
	targetStepV1TargetResponse = "target-response"
)

// targetStepV1Reducer adapts the existing deterministic target-step message
// to the canonical Grid message ABI. The adapter assigns no workflow meaning:
// the selected kernel artifact decides which application module handles each
// request, and the native primitive host sees only grid-primitive-v3 messages.
type targetStepV1Reducer struct {
	store                Store
	kernelArtifact       cid.Cid
	limits               TargetStepV1Limits
	maxKernelInvocations uint64
}

// NewTargetStepV1Reducer verifies the selected kernel before returning a role
// reducer. Limits are an explicit local execution promise; they are neither a
// universal price nor durable workflow state.
func NewTargetStepV1Reducer(
	ctx context.Context,
	store Store,
	kernelArtifact cid.Cid,
	limits TargetStepV1Limits,
	maxKernelInvocations uint64,
) (TargetReducer, error) {
	if store == nil || !kernelArtifact.Defined() || limits.MaxInputBytes == 0 ||
		limits.MaxOutputBytes == 0 || limits.MaxInstructions == 0 || limits.Timeout <= 0 ||
		maxKernelInvocations == 0 {
		return nil, fmt.Errorf("store, kernel artifact, local limits, and kernel invocation bound are required")
	}
	artifact, err := LoadTargetStepV1ModuleArtifact(ctx, store, kernelArtifact)
	if err != nil {
		return nil, err
	}
	if artifact.Kind != TargetStepV1Kernel {
		return nil, fmt.Errorf("target-step-v1 reducer requires a kernel artifact")
	}
	return &targetStepV1Reducer{
		store: store, kernelArtifact: kernelArtifact, limits: limits,
		maxKernelInvocations: maxKernelInvocations,
	}, nil
}

// ReduceTarget creates a fresh primitive host for one deterministic target
// request. Closing it after the call proves that no engine handle, module
// instance, or linear memory is required for the next role activation.
func (reducer *targetStepV1Reducer) ReduceTarget(ctx context.Context, request targetwire.Request) (targetwire.Result, error) {
	encodedRequest, err := targetwire.MarshalRequest(request)
	if err != nil {
		return targetwire.Result{}, err
	}
	message, err := encodeTargetStepV1TargetMessage(targetStepV1TargetRequest, encodedRequest)
	if err != nil {
		return targetwire.Result{}, err
	}
	host, err := NewGridPrimitiveV3Host(ctx, reducer.store, nil, nil)
	if err != nil {
		return targetwire.Result{}, err
	}
	session := TargetStepV1Session{
		Store: reducer.store, Host: host, KernelArtifact: reducer.kernelArtifact,
		Limits: reducer.limits, MaxKernelInvocations: reducer.maxKernelInvocations,
	}
	result, runErr := session.Run(ctx, message)
	closeErr := host.Close(context.WithoutCancel(ctx))
	if runErr != nil || closeErr != nil {
		return targetwire.Result{}, errors.Join(runErr, closeErr)
	}
	if result.Suspended {
		return targetwire.Result{}, fmt.Errorf("target-step-v1 role reducer unexpectedly suspended")
	}
	payload, err := decodeTargetStepV1TargetMessage(result.Message, targetStepV1TargetResponse)
	if err != nil {
		return targetwire.Result{}, err
	}
	return targetwire.UnmarshalResult(payload)
}

// encodeTargetStepV1TargetMessage keeps the pre-existing target-step wire
// bytes intact inside a canonical Grid envelope. The ABI document CID is the
// message protocol, so no unversioned bridge format is introduced.
func encodeTargetStepV1TargetMessage(messageType string, payload []byte) ([]byte, error) {
	if messageType != targetStepV1TargetRequest && messageType != targetStepV1TargetResponse {
		return nil, fmt.Errorf("unsupported target-step-v1 target message type %q", messageType)
	}
	protocols, err := TargetStepV1ProtocolCIDs()
	if err != nil {
		return nil, err
	}
	messageTypeSlot, err := gridwire.Encode(messageType)
	if err != nil {
		return nil, err
	}
	payloadSlot, err := gridwire.Encode(bytes.Clone(payload))
	if err != nil {
		return nil, err
	}
	return gridwire.BuildEnvelope(protocols.ABI, messageTypeSlot, payloadSlot)
}

// decodeTargetStepV1TargetMessage accepts only the exact canonical envelope
// and returns detached target-step bytes for the existing checked decoder.
func decodeTargetStepV1TargetMessage(message []byte, wantedMessageType string) ([]byte, error) {
	protocols, err := TargetStepV1ProtocolCIDs()
	if err != nil {
		return nil, err
	}
	envelope, err := expectEnvelope(message, protocols.ABI, 2)
	if err != nil {
		return nil, err
	}
	var messageType string
	if err := gridwire.Canonical(envelope.Slots[0], &messageType); err != nil || messageType != wantedMessageType {
		return nil, fmt.Errorf("target-step-v1 target message has type %q, want %q", messageType, wantedMessageType)
	}
	var payload []byte
	if err := gridwire.Canonical(envelope.Slots[1], &payload); err != nil {
		return nil, fmt.Errorf("target-step-v1 target message payload is malformed")
	}
	return bytes.Clone(payload), nil
}

// TargetStepV1ClosureCIDs returns the exact build and execution dependency
// set for one or more build receipts. Including mapped requests and responses
// makes the CAS part of deployment rather than a detached packaging record.
func TargetStepV1ClosureCIDs(ctx context.Context, store Store, receipts ...cid.Cid) ([]cid.Cid, error) {
	if store == nil || len(receipts) == 0 {
		return nil, fmt.Errorf("store and target-step-v1 build receipts are required")
	}
	protocols, err := BootstrapTargetStepV1Protocols(ctx, store)
	if err != nil {
		return nil, err
	}
	values := []cid.Cid{
		protocols.ABI, protocols.Primitive, protocols.SourceMap, protocols.Artifact,
		protocols.BuildReceipt, protocols.ExecutionReceipt, protocols.Compiler,
		protocols.Engine, protocols.WIT, protocols.Conformance,
	}
	for _, receiptCID := range receipts {
		receipt, err := LoadTargetStepV1BuildReceipt(ctx, store, receiptCID)
		if err != nil {
			return nil, err
		}
		values = append(values,
			receipt.CID, receipt.Artifact, receipt.Source, receipt.SourceMap,
			receipt.Compiler, receipt.WAT, receipt.Assembler, receipt.Target,
			receipt.ABI, receipt.Module, receipt.WIT, receipt.Conformance,
		)
		entries, err := LoadTargetStepV1SourceMap(ctx, store, receipt.SourceMap)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			values = append(values, entry.Request, entry.Response, entry.Source)
		}
	}
	values = uniqueSortedCIDs(values)
	for _, value := range values {
		if _, err := readExact(ctx, store, value); err != nil {
			return nil, err
		}
	}
	return values, nil
}
