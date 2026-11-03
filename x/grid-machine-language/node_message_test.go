package gridmachine

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/gridwire"
)

func TestSignedNodeMessagePeerFrameRoundTrip(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	putRaw := func(data string) cid.Cid {
		t.Helper()
		value, err := gridwire.RawCID([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Put(ctx, value, []byte(data)); err != nil {
			t.Fatal(err)
		}
		return value
	}
	private := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	sender, err := PutAgentPublicKey(ctx, store, private.Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	message, signature, err := SignNodeMessage(ctx, store, private, NodeMessage{
		Kind: PeerDelivery, Program: putRaw("program"), Run: putRaw("run"),
		Role: putRaw("role"), Message: putRaw("handoff"), Clock: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := BuildNodeMessageBundle(ctx, store, signature.CID)
	if err != nil {
		t.Fatal(err)
	}
	frame := PeerFrame{Kind: PeerDelivery, Sender: sender, Destination: message.Role, Bundle: bundle}
	encoded, err := EncodePeerFrame(frame)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := ReadPeerFrame(bytes.NewReader(encoded), 0)
	if err != nil {
		t.Fatal(err)
	}
	fresh := cas.NewMemory()
	if err := ImportTransferBundle(ctx, decoded.Bundle, fresh); err != nil {
		t.Fatal(err)
	}
	loaded, verified, err := LoadSignedNodeMessage(ctx, fresh, decoded.Bundle.Root)
	if err != nil {
		t.Fatal(err)
	}
	if !verified.Signer.Equals(decoded.Sender) || !loaded.CID.Equals(message.CID) || loaded.Kind != PeerDelivery {
		t.Fatalf("loaded signed message = %#v, signature = %#v", loaded, verified)
	}
}

func TestNodeMessageRejectsIncompleteKinds(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	program, _ := gridwire.RawCID([]byte("program"))
	run, _ := gridwire.RawCID([]byte("run"))
	if _, err := PutNodeMessage(ctx, store, NodeMessage{
		Kind: PeerServiceReply, Program: program, Run: run, Clock: 1,
	}); err == nil {
		t.Fatal("incomplete service reply was accepted")
	}
}
