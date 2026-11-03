package gridmachine

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/gridwire"
)

func TestPeerFrameCanonicalRoundTrip(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	rootData := []byte("peer root")
	root, err := gridwire.RawCID(rootData)
	if err != nil {
		t.Fatal(err)
	}
	extraData := []byte("peer dependency")
	extra, err := gridwire.RawCID(extraData)
	if err != nil {
		t.Fatal(err)
	}
	for blockCID, data := range map[string][]byte{root.String(): rootData, extra.String(): extraData} {
		parsed := gridwire.ParseProtocolCID(blockCID)
		if err := store.Put(ctx, parsed, data); err != nil {
			t.Fatal(err)
		}
	}
	bundle, err := BuildTransferBundle(ctx, store, root, []cid.Cid{extra})
	if err != nil {
		t.Fatal(err)
	}
	senderData, destinationData := []byte("sender"), []byte("destination")
	sender, _ := gridwire.RawCID(senderData)
	destination, _ := gridwire.RawCID(destinationData)
	frame := PeerFrame{Kind: PeerDelivery, Sender: sender, Destination: destination, Bundle: bundle}
	encoded, err := EncodePeerFrame(frame)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := ReadPeerFrame(bytes.NewReader(encoded), 0)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Kind != frame.Kind || !decoded.Sender.Equals(sender) || !decoded.Destination.Equals(destination) ||
		!decoded.Bundle.Root.Equals(root) || len(decoded.Bundle.Blocks) != 2 {
		t.Fatalf("decoded frame = %#v", decoded)
	}
	reencoded, err := EncodePeerFrame(decoded)
	if err != nil || !bytes.Equal(reencoded, encoded) {
		t.Fatalf("peer frame changed on round trip: %v", err)
	}
}

func TestPeerFrameRejectsBoundsAndTampering(t *testing.T) {
	data := []byte("root")
	root, _ := gridwire.RawCID(data)
	sender, _ := gridwire.RawCID([]byte("sender"))
	destination, _ := gridwire.RawCID([]byte("destination"))
	frame := PeerFrame{Kind: PeerAck, Sender: sender, Destination: destination, Bundle: TransferBundle{
		Root: root, Blocks: []AssemblyBlock{{CID: root, Data: data}},
	}}
	encoded, err := EncodePeerFrame(frame)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPeerFrame(bytes.NewReader(encoded), uint32(len(encoded)-5)); err == nil {
		t.Fatal("oversized peer frame was accepted")
	}
	tampered := append([]byte(nil), encoded...)
	tampered[len(tampered)-1] ^= 1
	if _, err := ReadPeerFrame(bytes.NewReader(tampered), 0); err == nil {
		t.Fatal("tampered peer frame was accepted")
	}
	zero := append([]byte(nil), encoded...)
	binary.BigEndian.PutUint32(zero[:4], 0)
	if _, err := ReadPeerFrame(bytes.NewReader(zero), 0); err == nil {
		t.Fatal("zero-length peer frame was accepted")
	}
}
