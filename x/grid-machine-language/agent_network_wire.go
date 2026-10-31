package gridmachine

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"

	"github.com/ipfs/go-cid"
)

const maxAgentNetworkMessageBytes = 128 << 20

// AgentDelivery is one socket-delivered activation. Bundle contains the exact
// existing Grid objects needed to validate Incoming; it does not replace them
// with transport-specific messages.
type AgentDelivery struct {
	ID      string
	Request AgentRunRequest
	Bundle  TransferBundle
}

// AgentDeliveryResponse acknowledges one durably received delivery and returns
// the exact accepted result closure. Duplicate means the delivery had already
// been accepted or acknowledged locally.
type AgentDeliveryResponse struct {
	ID        string
	Duplicate bool
	Result    AgentRunResult
	Bundle    TransferBundle
}

type agentNetworkBlock struct {
	CID  string `json:"cid"`
	Data []byte `json:"data"`
}

type agentNetworkBundle struct {
	Root   string              `json:"root"`
	Blocks []agentNetworkBlock `json:"blocks"`
}

type agentDeliveryWire struct {
	ID                string              `json:"id,omitempty"`
	Program           string              `json:"program"`
	Run               string              `json:"run"`
	Role              string              `json:"role"`
	Incoming          string              `json:"incoming,omitempty"`
	IncomingSignature string              `json:"incoming_signature,omitempty"`
	Capability        string              `json:"capability,omitempty"`
	Clock             int64               `json:"clock"`
	Bundle            *agentNetworkBundle `json:"bundle,omitempty"`
}

type agentResultWire struct {
	Kind         ISAActionKind `json:"kind"`
	PC           string        `json:"pc"`
	NextPC       string        `json:"next_pc,omitempty"`
	State        string        `json:"state"`
	Continuation string        `json:"continuation,omitempty"`
	Message      string        `json:"message,omitempty"`
	Role         string        `json:"role,omitempty"`
	Protocol     string        `json:"protocol,omitempty"`
	Payload      string        `json:"payload,omitempty"`
	Result       string        `json:"result,omitempty"`
	Transition   string        `json:"transition"`
	Acceptance   string        `json:"acceptance"`
}

type agentResponseWire struct {
	ID        string              `json:"id"`
	Duplicate bool                `json:"duplicate,omitempty"`
	Result    *agentResultWire    `json:"result,omitempty"`
	Bundle    *agentNetworkBundle `json:"bundle,omitempty"`
	Error     string              `json:"error,omitempty"`
}

func normalizeAgentDelivery(delivery AgentDelivery) (AgentDelivery, []byte, error) {
	request := delivery.Request
	if !request.Program.Defined() || !request.Run.Defined() || !request.Role.Defined() {
		return AgentDelivery{}, nil, fmt.Errorf("delivery program, run, and role are required")
	}
	if !request.Incoming.Defined() && (request.IncomingSignature.Defined() || request.Capability.Defined()) {
		return AgentDelivery{}, nil, fmt.Errorf("initial delivery cannot carry a signature or capability")
	}
	if request.Incoming.Defined() {
		if err := validateTransferBundle(delivery.Bundle); err != nil {
			return AgentDelivery{}, nil, fmt.Errorf("validate delivery bundle: %w", err)
		}
	} else if delivery.Bundle.Root.Defined() || len(delivery.Bundle.Blocks) != 0 {
		return AgentDelivery{}, nil, fmt.Errorf("initial delivery must not carry a bundle")
	}
	wire := deliveryToWire(delivery, false)
	identity, err := json.Marshal(wire)
	if err != nil {
		return AgentDelivery{}, nil, err
	}
	digest := sha256.Sum256(identity)
	id := hex.EncodeToString(digest[:])
	if delivery.ID != "" && delivery.ID != id {
		return AgentDelivery{}, nil, fmt.Errorf("delivery ID does not match content")
	}
	delivery.ID = id
	wire.ID = id
	data, err := json.Marshal(wire)
	if err != nil {
		return AgentDelivery{}, nil, err
	}
	if len(data) > maxAgentNetworkMessageBytes {
		return AgentDelivery{}, nil, fmt.Errorf("delivery exceeds network message bound")
	}
	return delivery, data, nil
}

func deliveryToWire(delivery AgentDelivery, includeID bool) agentDeliveryWire {
	wire := agentDeliveryWire{
		Program:           optionalNetworkCID(delivery.Request.Program),
		Run:               optionalNetworkCID(delivery.Request.Run),
		Role:              optionalNetworkCID(delivery.Request.Role),
		Incoming:          optionalNetworkCID(delivery.Request.Incoming),
		IncomingSignature: optionalNetworkCID(delivery.Request.IncomingSignature),
		Capability:        optionalNetworkCID(delivery.Request.Capability),
		Clock:             delivery.Request.Clock,
	}
	if includeID {
		wire.ID = delivery.ID
	}
	if delivery.Bundle.Root.Defined() {
		bundle := bundleToWire(delivery.Bundle)
		wire.Bundle = &bundle
	}
	return wire
}

func decodeAgentDelivery(data []byte) (AgentDelivery, error) {
	var wire agentDeliveryWire
	if err := decodeAgentJSON(data, &wire); err != nil {
		return AgentDelivery{}, err
	}
	program, err := requiredNetworkCID(wire.Program, "program")
	if err != nil {
		return AgentDelivery{}, err
	}
	run, err := requiredNetworkCID(wire.Run, "run")
	if err != nil {
		return AgentDelivery{}, err
	}
	role, err := requiredNetworkCID(wire.Role, "role")
	if err != nil {
		return AgentDelivery{}, err
	}
	incoming, err := parseNetworkCID(wire.Incoming)
	if err != nil {
		return AgentDelivery{}, fmt.Errorf("incoming CID: %w", err)
	}
	signature, err := parseNetworkCID(wire.IncomingSignature)
	if err != nil {
		return AgentDelivery{}, fmt.Errorf("incoming signature CID: %w", err)
	}
	capability, err := parseNetworkCID(wire.Capability)
	if err != nil {
		return AgentDelivery{}, fmt.Errorf("capability CID: %w", err)
	}
	delivery := AgentDelivery{ID: wire.ID, Request: AgentRunRequest{
		Program: program, Run: run, Role: role, Incoming: incoming,
		IncomingSignature: signature, Capability: capability, Clock: wire.Clock,
	}}
	if wire.Bundle != nil {
		delivery.Bundle, err = bundleFromWire(*wire.Bundle)
		if err != nil {
			return AgentDelivery{}, err
		}
	}
	delivery, _, err = normalizeAgentDelivery(delivery)
	return delivery, err
}

func encodeAgentResponse(response AgentDeliveryResponse) ([]byte, error) {
	wire := agentResponseWire{ID: response.ID, Duplicate: response.Duplicate}
	result := resultToWire(response.Result)
	wire.Result = &result
	if response.Bundle.Root.Defined() {
		bundle := bundleToWire(response.Bundle)
		wire.Bundle = &bundle
	}
	data, err := json.Marshal(wire)
	if err != nil {
		return nil, err
	}
	if len(data) > maxAgentNetworkMessageBytes {
		return nil, fmt.Errorf("response exceeds network message bound")
	}
	return data, nil
}

func encodeAgentError(id string, err error) []byte {
	data, marshalErr := json.Marshal(agentResponseWire{ID: id, Error: err.Error()})
	if marshalErr != nil {
		return []byte(`{"error":"could not encode daemon error"}`)
	}
	return data
}

func decodeAgentResponse(data []byte) (AgentDeliveryResponse, error) {
	var wire agentResponseWire
	if err := decodeAgentJSON(data, &wire); err != nil {
		return AgentDeliveryResponse{}, err
	}
	if wire.Error != "" {
		return AgentDeliveryResponse{}, fmt.Errorf("agent daemon: %s", wire.Error)
	}
	if wire.ID == "" || wire.Result == nil || wire.Bundle == nil {
		return AgentDeliveryResponse{}, fmt.Errorf("incomplete agent response")
	}
	result, err := resultFromWire(*wire.Result)
	if err != nil {
		return AgentDeliveryResponse{}, err
	}
	bundle, err := bundleFromWire(*wire.Bundle)
	if err != nil {
		return AgentDeliveryResponse{}, err
	}
	return AgentDeliveryResponse{
		ID: wire.ID, Duplicate: wire.Duplicate, Result: result, Bundle: bundle,
	}, nil
}

func bundleToWire(bundle TransferBundle) agentNetworkBundle {
	wire := agentNetworkBundle{Root: bundle.Root.String(), Blocks: make([]agentNetworkBlock, len(bundle.Blocks))}
	for index, block := range bundle.Blocks {
		wire.Blocks[index] = agentNetworkBlock{CID: block.CID.String(), Data: block.Data}
	}
	return wire
}

func bundleFromWire(wire agentNetworkBundle) (TransferBundle, error) {
	root, err := requiredNetworkCID(wire.Root, "bundle root")
	if err != nil {
		return TransferBundle{}, err
	}
	bundle := TransferBundle{Root: root, Blocks: make([]AssemblyBlock, len(wire.Blocks))}
	for index, block := range wire.Blocks {
		blockCID, err := requiredNetworkCID(block.CID, "bundle block")
		if err != nil {
			return TransferBundle{}, err
		}
		bundle.Blocks[index] = AssemblyBlock{CID: blockCID, Data: block.Data}
	}
	if err := validateTransferBundle(bundle); err != nil {
		return TransferBundle{}, err
	}
	return bundle, nil
}

func resultToWire(result AgentRunResult) agentResultWire {
	return agentResultWire{
		Kind:         result.Outcome.Kind,
		PC:           optionalNetworkCID(result.Outcome.PC),
		NextPC:       optionalNetworkCID(result.Outcome.NextPC),
		State:        optionalNetworkCID(result.Outcome.State),
		Continuation: optionalNetworkCID(result.Outcome.Continuation),
		Message:      optionalNetworkCID(result.Message),
		Role:         optionalNetworkCID(result.Outcome.Role),
		Protocol:     optionalNetworkCID(result.Outcome.Protocol),
		Payload:      optionalNetworkCID(result.Outcome.Payload),
		Result:       optionalNetworkCID(result.Outcome.Result),
		Transition:   optionalNetworkCID(result.Transition),
		Acceptance:   optionalNetworkCID(result.Acceptance),
	}
}

func resultFromWire(wire agentResultWire) (AgentRunResult, error) {
	parseRequired := func(text, name string) (cid.Cid, error) { return requiredNetworkCID(text, name) }
	pc, err := parseRequired(wire.PC, "result PC")
	if err != nil {
		return AgentRunResult{}, err
	}
	state, err := parseRequired(wire.State, "result state")
	if err != nil {
		return AgentRunResult{}, err
	}
	transition, err := parseRequired(wire.Transition, "result transition")
	if err != nil {
		return AgentRunResult{}, err
	}
	acceptance, err := parseRequired(wire.Acceptance, "result acceptance")
	if err != nil {
		return AgentRunResult{}, err
	}
	if !validISAAction(wire.Kind) {
		return AgentRunResult{}, fmt.Errorf("invalid result action %q", wire.Kind)
	}
	result := AgentRunResult{Outcome: ISAOutcome{Kind: wire.Kind, PC: pc, State: state}, Transition: transition, Acceptance: acceptance}
	fields := []struct {
		text string
		dst  *cid.Cid
		name string
	}{
		{wire.NextPC, &result.Outcome.NextPC, "next PC"},
		{wire.Continuation, &result.Outcome.Continuation, "continuation"},
		{wire.Message, &result.Message, "message"},
		{wire.Role, &result.Outcome.Role, "role"},
		{wire.Protocol, &result.Outcome.Protocol, "protocol"},
		{wire.Payload, &result.Outcome.Payload, "payload"},
		{wire.Result, &result.Outcome.Result, "halt result"},
	}
	for _, field := range fields {
		*field.dst, err = parseNetworkCID(field.text)
		if err != nil {
			return AgentRunResult{}, fmt.Errorf("result %s CID: %w", field.name, err)
		}
	}
	if result.Outcome.Kind == ISAActionRequest {
		result.Outcome.Message = result.Message
	}
	return result, nil
}

func decodeAgentJSON(data []byte, destination any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("trailing JSON value")
		}
		return err
	}
	return nil
}

func optionalNetworkCID(value cid.Cid) string {
	if !value.Defined() {
		return ""
	}
	return value.String()
}

func parseNetworkCID(text string) (cid.Cid, error) {
	if text == "" {
		return cid.Undef, nil
	}
	return cid.Parse(text)
}

func requiredNetworkCID(text, name string) (cid.Cid, error) {
	value, err := cid.Parse(text)
	if err != nil {
		return cid.Undef, fmt.Errorf("%s CID is required: %w", name, err)
	}
	return value, nil
}
