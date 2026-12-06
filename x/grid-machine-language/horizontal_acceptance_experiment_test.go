//go:build !wasip1

package gridmachine

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ipfs/go-cid"
)

// This experimental local journal has an explicitly pinned owner, definition,
// and initial frontier. None is inferred from untrusted incoming evidence.
// It shares the native directory lock but NOT the v2 accepted-head pointer.
type horizontalJournal struct {
	h horizontalFixture
	store *DirectoryStore
	owner, definition, initial cid.Cid
}

func horizontalOptionalLink(id cid.Cid) Value {
	if !id.Defined() {
		return Null()
	}
	return Link(id)
}

func (j horizontalJournal) signed(private ed25519.PrivateKey, previous, before, observation, after cid.Cid) (cid.Cid, error) {
	object, err := j.h.put(List(Text("horizontal-acceptance/experiment-1"),
		Link(j.owner), Link(j.definition), horizontalOptionalLink(previous),
		Link(before), Link(observation), Link(after)))
	if err != nil {
		return cid.Undef, err
	}
	sig, err := SignCASObject(j.h.ctx, j.store, private, object)
	if err != nil {
		return cid.Undef, err
	}
	return sig.CID, nil
}

func (j horizontalJournal) record(id cid.Cid) (previous, before, observation, after cid.Cid, err error) {
	sig, err := VerifyCASSignature(j.h.ctx, j.store, id)
	if err != nil {
		return cid.Undef, cid.Undef, cid.Undef, cid.Undef, err
	}
	v, err := j.h.get(sig.Object)
	if err != nil || !sig.Signer.Equals(j.owner) ||
		!horizontalList(v, "horizontal-acceptance/experiment-1", 7) ||
		v.List[1].Kind != ValueCID || !v.List[1].CID.Equals(j.owner) ||
		v.List[2].Kind != ValueCID || !v.List[2].CID.Equals(j.definition) ||
		(v.List[3].Kind != ValueNull && v.List[3].Kind != ValueCID) ||
		v.List[4].Kind != ValueCID || v.List[5].Kind != ValueCID || v.List[6].Kind != ValueCID {
		return cid.Undef, cid.Undef, cid.Undef, cid.Undef, fmt.Errorf("invalid or unauthorized horizontal acceptance")
	}
	return v.List[3].CID, v.List[4].CID, v.List[5].CID, v.List[6].CID, nil
}

// replay validates every predecessor and recomputes every accepted reduction.
// This tiny two-slot fixture bounds the history; a production checkpoint and
// verification budget must be designed separately.
func (j horizontalJournal) replay(head cid.Cid) (cid.Cid, error) {
	if !head.Defined() {
		return j.initial, nil
	}
	type entry struct { before, observation, after cid.Cid }
	var chain []entry
	for current := head; current.Defined(); {
		if len(chain) == 2 {
			return cid.Undef, fmt.Errorf("experimental journal exceeds two transitions")
		}
		previous, before, observation, after, err := j.record(current)
		if err != nil {
			return cid.Undef, err
		}
		chain = append(chain, entry{before, observation, after})
		current = previous
	}
	frontier := j.initial
	for i := len(chain)-1; i >= 0; i-- {
		e := chain[i]
		if !e.before.Equals(frontier) {
			return cid.Undef, fmt.Errorf("acceptance does not extend its predecessor frontier")
		}
		next, _, err := j.h.reduce(j.definition, frontier, e.observation)
		if err != nil || next.Equals(frontier) || !next.Equals(e.after) {
			return cid.Undef, fmt.Errorf("acceptance is not the claimed reduction: %v", err)
		}
		frontier = next
	}
	return frontier, nil
}

func (j horizontalJournal) read() (cid.Cid, error) {
	data, err := os.ReadFile(filepath.Join(j.store.root, "horizontal-head"))
	if errors.Is(err, os.ErrNotExist) {
		return cid.Undef, nil
	}
	if err != nil {
		return cid.Undef, err
	}
	head, err := cid.Parse(strings.TrimSpace(string(data)))
	if err != nil || string(data) != head.String()+"\n" {
		return cid.Undef, fmt.Errorf("invalid horizontal head")
	}
	return head, nil
}

var errHorizontalStale = errors.New("horizontal accepted head changed")

// commit independently verifies a signed candidate against the selected
// local history and advances only that local pointer. A losing concurrent
// candidate cannot overwrite the winner. Blocks already persisted are
// immutable even when a proposal loses.
func (j horizontalJournal) commit(expected, candidate cid.Cid) error {
	unlock, err := j.store.lockAcceptedHead()
	if err != nil {
		return err
	}
	defer func() { _ = unlock() }()
	current, err := j.read()
	if err != nil {
		return err
	}
	if !current.Equals(expected) {
		return errHorizontalStale
	}
	if _, err := j.replay(current); err != nil {
		return err
	}
	previous, _, _, _, err := j.record(candidate)
	if err != nil || !previous.Equals(expected) {
		return fmt.Errorf("candidate does not extend expected head: %v", err)
	}
	if _, err := j.replay(candidate); err != nil {
		return err
	}
	temp, err := os.CreateTemp(j.store.root, ".horizontal-head-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	if err := temp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := temp.WriteString(candidate.String()+"\n"); err != nil {
		return err
	}
	if err := temp.Sync(); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(temp.Name(), filepath.Join(j.store.root, "horizontal-head")); err != nil {
		return err
	}
	return syncDirectory(j.store.root)
}

func TestHorizontalAtomicAcceptance(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	open := func(path string) *DirectoryStore {
		t.Helper()
		s, err := OpenDirectoryStore(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	store := open(root)
	builtins, err := BootstrapISA(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	h := horizontalFixture{ctx, store, builtins.Kernel.Protocols}
	key := func() (ed25519.PrivateKey, cid.Cid) {
		t.Helper()
		public, private, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		id, err := PutAgentPublicKey(ctx, store, public)
		if err != nil {
			t.Fatal(err)
		}
		return private, id
	}
	ownerKey, owner := key()
	aKey, aID := key()
	bKey, bID := key()
	op := func(name string, args ...Value) Instruction {
		t.Helper()
		module, ok := builtins.Kernel.Module(name)
		if !ok {
			t.Fatalf("missing primitive %s", name)
		}
		return Instruction{Opcode: module, Operands: args}
	}
	predicate, err := Assemble(ctx, store, Assembly{
		Profile: builtins.Kernel.Protocols.Profile, Environment: builtins.Kernel.Protocols.Environment,
		StaticData: builtins.Kernel.StaticData, Instructions: []Instruction{
			op("global-get", Text("ok.0")), op("global-get", Text("ok.1")), op("bool-and"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	put := func(v Value) cid.Cid {
		t.Helper()
		id, err := h.put(v)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	def := put(List(Text("horizontal-definition/experiment-1"), Link(predicate.Descriptor),
		Link(putRawBlock(t, ctx, store, []byte("atomic-acceptance-fixture"))), List(Link(aID), Link(bID))))
	initial := put(List(Text("horizontal-frontier/experiment-1"), Link(def), List(Null(), Null()), Bool(false)))
	observation := func(index int, private ed25519.PrivateKey, success bool) cid.Cid {
		t.Helper()
		req, err := h.request(def, index)
		if err != nil {
			t.Fatal(err)
		}
		obj := put(List(Text("horizontal-observation/experiment-1"), Link(req), Bool(success)))
		sig, err := SignCASObject(ctx, store, private, obj)
		if err != nil {
			t.Fatal(err)
		}
		return sig.CID
	}
	a, b := observation(0, aKey, true), observation(1, bKey, true)
	journal := func(s *DirectoryStore) horizontalJournal {
		return horizontalJournal{horizontalFixture{ctx, s, builtins.Kernel.Protocols}, s, owner, def, initial}
	}
	j := journal(store)
	candidate := func(previous, obs cid.Cid, private ed25519.PrivateKey) (cid.Cid, cid.Cid) {
		t.Helper()
		before, err := j.replay(previous)
		if err != nil {
			t.Fatal(err)
		}
		after, _, err := h.reduce(def, before, obs)
		if err != nil {
			t.Fatal(err)
		}
		signed, err := j.signed(private, previous, before, obs, after)
		if err != nil {
			t.Fatal(err)
		}
		return signed, after
	}
	ca, fa := candidate(cid.Undef, a, ownerKey)
	cb, fb := candidate(cid.Undef, b, ownerKey)
	cab, fab := candidate(ca, b, ownerKey)
	cba, fba := candidate(cb, a, ownerKey)
	if !fab.Equals(fba) || cab.Equals(cba) {
		t.Fatal("equal final frontier must coexist with different signed causal histories")
	}
	// An unauthorized provider cannot accept on behalf of the owner.
	unauthorized, _ := candidate(cid.Undef, a, aKey)
	if err := j.commit(cid.Undef, unauthorized); err == nil {
		t.Fatal("accepted unauthorized signer")
	}
	// A valid owner signature is insufficient if the reduction is false.
	forged, err := j.signed(ownerKey, cid.Undef, initial, a, fb)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.commit(cid.Undef, forged); err == nil {
		t.Fatal("accepted false state transition")
	}
	// Even an owner-signed candidate cannot claim a different predecessor.
	if err := j.commit(cid.Undef, cab); err == nil {
		t.Fatal("accepted candidate with missing predecessor")
	}
	if head, err := j.read(); err != nil || head.Defined() {
		t.Fatalf("rejected candidates changed head: %s %v", head, err)
	}
	// Distinct store handles use the same native advisory lock.
	type outcome struct { head cid.Cid; err error }
	results := make(chan outcome, 2)
	start := make(chan struct{})
	for _, next := range []cid.Cid{ca, cb} {
		other := journal(open(root))
		go func(next cid.Cid, other horizontalJournal) {
			<-start
			results <- outcome{next, other.commit(cid.Undef, next)}
		}(next, other)
	}
	close(start)
	var winner, loser cid.Cid
	for range 2 {
		r := <-results
		if r.err == nil {
			winner = r.head
		} else if errors.Is(r.err, errHorizontalStale) {
			loser = r.head
		} else {
			t.Fatal(r.err)
		}
	}
	if !winner.Defined() || !loser.Defined() || winner.Equals(loser) {
		t.Fatal("expected exactly one winner and one stale candidate")
	}
	recovered := journal(open(root))
	head, err := recovered.read()
	if err != nil || !head.Equals(winner) {
		t.Fatalf("wrong recovered head: %s %v", head, err)
	}
	frontier, err := recovered.replay(head)
	if err != nil {
		t.Fatal(err)
	}
	wantPartial, next := fa, cab
	if winner.Equals(cb) {
		wantPartial, next = fb, cba
	}
	if !frontier.Equals(wantPartial) {
		t.Fatal("wrong recovered partial frontier")
	}
	if err := recovered.commit(cid.Undef, loser); !errors.Is(err, errHorizontalStale) {
		t.Fatalf("stale writer was not rejected: %v", err)
	}
	if err := recovered.commit(winner, next); err != nil {
		t.Fatal(err)
	}
	recovered = journal(open(root))
	head, err = recovered.read()
	if err != nil || !head.Equals(next) {
		t.Fatalf("wrong recovered final head: %s %v", head, err)
	}
	frontier, err = recovered.replay(head)
	if err != nil || !frontier.Equals(fab) {
		t.Fatalf("wrong final frontier: %s %v", frontier, err)
	}
	// Exact replays and late observations do not append empty acceptances.
	replay, _ := candidate(head, a, ownerKey)
	if err := recovered.commit(head, replay); err == nil {
		t.Fatal("accepted no-op replay")
	}
	if v2Head, err := store.ReadAcceptedHead(ctx); err != nil || v2Head.Defined() {
		t.Fatalf("horizontal journal modified v2 accepted head: %s %v", v2Head, err)
	}
	t.Logf("distinct history CIDs %s and %s reduce to final frontier %s", cab, cba, fab)
}
