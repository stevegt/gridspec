package gridmachine

import (
	"context"
	"crypto/ed25519"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

func validateNodeMessage(value NodeMessage) error {
	if !validPeerMessageKind(value.Kind) || !value.Program.Defined() || !value.Run.Defined() || value.Clock < 1 {
		return fmt.Errorf("node message kind, program, run, and positive clock are required")
	}
	switch value.Kind {
	case PeerDelivery:
		if !value.Role.Defined() || value.Protocol.Defined() || value.Request.Defined() || value.Acceptance.Defined() ||
			value.Capability.Defined() || value.MessageSignature.Defined() {
			return fmt.Errorf("delivery requires only role and optional message")
		}
	case PeerCapabilityRequest:
		if !value.Role.Defined() || !value.Protocol.Defined() || !value.Request.Defined() || !value.Acceptance.Defined() ||
			value.Message.Defined() || value.Capability.Defined() || value.MessageSignature.Defined() {
			return fmt.Errorf("capability request fields are incomplete")
		}
	case PeerCapabilityGrant, PeerServiceRequest:
		if !value.Role.Defined() || !value.Protocol.Defined() || !value.Request.Defined() || !value.Acceptance.Defined() ||
			!value.Capability.Defined() || value.Message.Defined() || value.MessageSignature.Defined() {
			return fmt.Errorf("%s fields are incomplete", value.Kind)
		}
	case PeerServiceReply:
		if !value.Role.Defined() || !value.Protocol.Defined() || !value.Request.Defined() || !value.Message.Defined() ||
			!value.Capability.Defined() || !value.MessageSignature.Defined() || value.Acceptance.Defined() {
			return fmt.Errorf("service reply fields are incomplete")
		}
	case PeerAck:
		if !value.Message.Defined() || value.Role.Defined() || value.Protocol.Defined() || value.Request.Defined() ||
			value.Acceptance.Defined() || value.Capability.Defined() || value.MessageSignature.Defined() {
			return fmt.Errorf("ack requires only the received message CID")
		}
	}
	return nil
}

// PutNodeMessage stores one unsigned semantic node message.
func PutNodeMessage(ctx context.Context, store Store, value NodeMessage) (NodeMessage, error) {
	if store == nil {
		return NodeMessage{}, fmt.Errorf("store is required")
	}
	if err := validateNodeMessage(value); err != nil {
		return NodeMessage{}, err
	}
	protocols, err := BootstrapNodeProtocols(ctx, store)
	if err != nil {
		return NodeMessage{}, err
	}
	kind, _ := gridwire.Encode(string(value.Kind))
	fields := []cid.Cid{
		value.Program, value.Run, value.Role, value.Protocol, value.Request,
		value.Message, value.Acceptance, value.Capability, value.MessageSignature,
	}
	slots := make([][]byte, 0, 11)
	slots = append(slots, kind)
	for _, field := range fields {
		encoded, err := encodeNullableCID(field)
		if err != nil {
			return NodeMessage{}, err
		}
		slots = append(slots, encoded)
	}
	clock, _ := gridwire.Encode(value.Clock)
	slots = append(slots, clock)
	value.CID, err = putGrid(ctx, store, protocols.Message, slots...)
	return value, err
}

func LoadNodeMessage(ctx context.Context, store Store, blockCID cid.Cid) (NodeMessage, error) {
	protocols, err := NodeProtocolCIDs()
	if err != nil {
		return NodeMessage{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return NodeMessage{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Message, 11)
	if err != nil {
		return NodeMessage{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	value := NodeMessage{CID: blockCID}
	var kind string
	if err := gridwire.Canonical(envelope.Slots[0], &kind); err != nil {
		return NodeMessage{}, machineError(ErrorUnsupportedObject, blockCID, "invalid node message kind")
	}
	value.Kind = PeerMessageKind(kind)
	fields := []*cid.Cid{
		&value.Program, &value.Run, &value.Role, &value.Protocol, &value.Request,
		&value.Message, &value.Acceptance, &value.Capability, &value.MessageSignature,
	}
	for index, field := range fields {
		*field, err = decodeNullableCID(envelope.Slots[index+1])
		if err != nil {
			return NodeMessage{}, machineError(ErrorUnsupportedObject, blockCID, "invalid node message CID field %d", index)
		}
	}
	if err := gridwire.Canonical(envelope.Slots[10], &value.Clock); err != nil {
		return NodeMessage{}, machineError(ErrorUnsupportedObject, blockCID, "invalid node message clock")
	}
	if err := validateNodeMessage(value); err != nil {
		return NodeMessage{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	return value, nil
}

// SignNodeMessage stores the message and its detached Ed25519 signature.
func SignNodeMessage(ctx context.Context, store Store, private ed25519.PrivateKey, value NodeMessage) (NodeMessage, DetachedSignature, error) {
	if len(private) != ed25519.PrivateKeySize {
		return NodeMessage{}, DetachedSignature{}, fmt.Errorf("Ed25519 private key is required")
	}
	message, err := PutNodeMessage(ctx, store, value)
	if err != nil {
		return NodeMessage{}, DetachedSignature{}, err
	}
	signature, err := SignCASObject(ctx, store, private, message.CID)
	return message, signature, err
}

// LoadSignedNodeMessage verifies the detached signature before decoding the
// node message it names.
func LoadSignedNodeMessage(ctx context.Context, store Store, signatureCID cid.Cid) (NodeMessage, DetachedSignature, error) {
	signature, err := VerifyCASSignature(ctx, store, signatureCID)
	if err != nil {
		return NodeMessage{}, DetachedSignature{}, err
	}
	message, err := LoadNodeMessage(ctx, store, signature.Object)
	return message, signature, err
}

// BuildNodeMessageBundle returns the signed node message and the complete
// known workflow closures referenced by its fields.
func BuildNodeMessageBundle(ctx context.Context, store Store, signatureCID cid.Cid) (TransferBundle, error) {
	message, signature, err := LoadSignedNodeMessage(ctx, store, signatureCID)
	if err != nil {
		return TransferBundle{}, err
	}
	values := []cid.Cid{signatureCID, signature.Object, signature.Signer}
	for _, field := range []cid.Cid{
		message.Program, message.Run, message.Role, message.Protocol, message.Request,
		message.Message, message.Acceptance, message.Capability, message.MessageSignature,
	} {
		if !field.Defined() {
			continue
		}
		closure, err := WorkflowClosureCIDs(ctx, store, field)
		if err != nil {
			return TransferBundle{}, err
		}
		values = append(values, closure...)
	}
	return BuildTransferBundle(ctx, store, signatureCID, values)
}
