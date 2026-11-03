package gridmachine

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/fxamacker/cbor/v2"
	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

const MaxPeerFrameBytes = 128 << 20

type PeerMessageKind string

const (
	PeerCapabilityRequest PeerMessageKind = "capability-request"
	PeerCapabilityGrant   PeerMessageKind = "capability-grant"
	PeerDelivery          PeerMessageKind = "delivery"
	PeerServiceRequest    PeerMessageKind = "service-request"
	PeerServiceReply      PeerMessageKind = "service-reply"
	PeerAck               PeerMessageKind = "ack"
)

type PeerFrame struct {
	Kind        PeerMessageKind
	Sender      cid.Cid
	Destination cid.Cid
	Bundle      TransferBundle
}

func validPeerMessageKind(value PeerMessageKind) bool {
	switch value {
	case PeerCapabilityRequest, PeerCapabilityGrant, PeerDelivery,
		PeerServiceRequest, PeerServiceReply, PeerAck:
		return true
	default:
		return false
	}
}

// EncodePeerFrame emits the length-delimited canonical grid-peer-v1 frame.
func EncodePeerFrame(frame PeerFrame) ([]byte, error) {
	if !validPeerMessageKind(frame.Kind) || !frame.Sender.Defined() || !frame.Destination.Defined() {
		return nil, fmt.Errorf("peer kind, sender, and destination are required")
	}
	if err := validateTransferBundle(frame.Bundle); err != nil {
		return nil, fmt.Errorf("peer bundle: %w", err)
	}
	protocols, err := NodeProtocolCIDs()
	if err != nil {
		return nil, err
	}
	blocks := make([]cbor.RawMessage, len(frame.Bundle.Blocks))
	for index, block := range frame.Bundle.Blocks {
		blockCID, _ := gridwire.EncodeCID(block.CID)
		data, _ := gridwire.Encode(block.Data)
		blocks[index], err = gridwire.Encode([]cbor.RawMessage{blockCID, data})
		if err != nil {
			return nil, err
		}
	}
	kind, _ := gridwire.Encode(string(frame.Kind))
	sender, _ := gridwire.EncodeCID(frame.Sender)
	destination, _ := gridwire.EncodeCID(frame.Destination)
	root, _ := gridwire.EncodeCID(frame.Bundle.Root)
	blockSlot, _ := gridwire.Encode(blocks)
	body, err := gridwire.BuildEnvelope(protocols.Peer, kind, sender, destination, root, blockSlot)
	if err != nil {
		return nil, err
	}
	if len(body) > MaxPeerFrameBytes || uint64(len(body)) > uint64(^uint32(0)) {
		return nil, fmt.Errorf("peer frame exceeds %d bytes", MaxPeerFrameBytes)
	}
	result := make([]byte, 4+len(body))
	binary.BigEndian.PutUint32(result[:4], uint32(len(body)))
	copy(result[4:], body)
	return result, nil
}

// ReadPeerFrame reads exactly one frame and leaves subsequent bytes unread.
func ReadPeerFrame(reader io.Reader, maxBytes uint32) (PeerFrame, error) {
	if reader == nil {
		return PeerFrame{}, fmt.Errorf("peer reader is required")
	}
	if maxBytes == 0 || maxBytes > MaxPeerFrameBytes {
		maxBytes = MaxPeerFrameBytes
	}
	var sizeBytes [4]byte
	if _, err := io.ReadFull(reader, sizeBytes[:]); err != nil {
		return PeerFrame{}, err
	}
	size := binary.BigEndian.Uint32(sizeBytes[:])
	if size == 0 || size > maxBytes {
		return PeerFrame{}, fmt.Errorf("peer frame length %d exceeds bound %d", size, maxBytes)
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(reader, body); err != nil {
		return PeerFrame{}, err
	}
	return decodePeerFrameBody(body)
}

func decodePeerFrameBody(body []byte) (PeerFrame, error) {
	protocols, err := NodeProtocolCIDs()
	if err != nil {
		return PeerFrame{}, err
	}
	envelope, err := gridwire.ParseEnvelope(body)
	if err != nil || !envelope.Protocol.Equals(protocols.Peer) || len(envelope.Slots) != 5 {
		return PeerFrame{}, fmt.Errorf("invalid grid-peer-v1 envelope")
	}
	var kind string
	if err := gridwire.Canonical(envelope.Slots[0], &kind); err != nil {
		return PeerFrame{}, fmt.Errorf("invalid peer kind")
	}
	frame := PeerFrame{Kind: PeerMessageKind(kind)}
	if !validPeerMessageKind(frame.Kind) {
		return PeerFrame{}, fmt.Errorf("unknown peer kind %q", kind)
	}
	if frame.Sender, err = gridwire.DecodeCID(envelope.Slots[1]); err != nil {
		return PeerFrame{}, fmt.Errorf("invalid peer sender")
	}
	if frame.Destination, err = gridwire.DecodeCID(envelope.Slots[2]); err != nil {
		return PeerFrame{}, fmt.Errorf("invalid peer destination")
	}
	if frame.Bundle.Root, err = gridwire.DecodeCID(envelope.Slots[3]); err != nil {
		return PeerFrame{}, fmt.Errorf("invalid peer root")
	}
	var rawBlocks []cbor.RawMessage
	if err := gridwire.Canonical(envelope.Slots[4], &rawBlocks); err != nil {
		return PeerFrame{}, fmt.Errorf("invalid peer blocks")
	}
	frame.Bundle.Blocks = make([]AssemblyBlock, len(rawBlocks))
	for index, raw := range rawBlocks {
		var fields []cbor.RawMessage
		if err := gridwire.Canonical(raw, &fields); err != nil || len(fields) != 2 {
			return PeerFrame{}, fmt.Errorf("invalid peer block %d", index)
		}
		if frame.Bundle.Blocks[index].CID, err = gridwire.DecodeCID(fields[0]); err != nil {
			return PeerFrame{}, fmt.Errorf("invalid peer block CID %d", index)
		}
		if err := gridwire.Canonical(fields[1], &frame.Bundle.Blocks[index].Data); err != nil {
			return PeerFrame{}, fmt.Errorf("invalid peer block bytes %d", index)
		}
	}
	if err := validateTransferBundle(frame.Bundle); err != nil {
		return PeerFrame{}, fmt.Errorf("invalid peer bundle: %w", err)
	}
	rebuilt, err := EncodePeerFrame(frame)
	if err != nil || !bytes.Equal(rebuilt[4:], body) {
		return PeerFrame{}, fmt.Errorf("peer frame is not canonical")
	}
	return frame, nil
}

func WritePeerFrame(writer io.Writer, frame PeerFrame) error {
	if writer == nil {
		return fmt.Errorf("peer writer is required")
	}
	encoded, err := EncodePeerFrame(frame)
	if err != nil {
		return err
	}
	for len(encoded) > 0 {
		count, err := writer.Write(encoded)
		if err != nil {
			return err
		}
		if count == 0 {
			return io.ErrShortWrite
		}
		encoded = encoded[count:]
	}
	return nil
}
