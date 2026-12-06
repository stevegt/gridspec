package gridmachine

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"testing"

	"github.com/ipfs/go-cid"
)

// Experimental value-list layout, not a frozen protocol or an extension to
// the existing v2 continuation. The caller explicitly selects a root. It
// must supply its own atomic acceptance and retention policy.
type horizontalFixture struct {
	ctx    context.Context
	store  Store
	kernel Protocols
}

func (h horizontalFixture) put(v Value) (cid.Cid, error) {
	return putValueForProfile(h.ctx, h.store, h.kernel, v)
}

func (h horizontalFixture) get(id cid.Cid) (Value, error) {
	return getValueForProfile(h.ctx, h.store, h.kernel, id)
}

func horizontalList(v Value, tag string, size int) bool {
	return v.Kind == ValueList && len(v.List) == size &&
		v.List[0].Kind == ValueText && v.List[0].Text == tag
}

func (h horizontalFixture) request(definition cid.Cid, index int) (cid.Cid, error) {
	return h.put(List(Text("horizontal-request/experiment-1"), Link(definition), Int(int64(index))))
}

// reduce accepts a signed observation into an immutable frontier. The
// completion predicate is selected by the definition CID, never by a host
// switch over ALL/ANY. No network or side effect occurs inside reduction.
func (h horizontalFixture) reduce(definition, frontier, observation cid.Cid) (cid.Cid, bool, error) {
	fail := func(message string) (cid.Cid, bool, error) {
		return frontier, false, fmt.Errorf("%s", message)
	}
	d, err := h.get(definition)
	if err != nil || !horizontalList(d, "horizontal-definition/experiment-1", 4) ||
		d.List[1].Kind != ValueCID || d.List[2].Kind != ValueCID || d.List[3].Kind != ValueList ||
		len(d.List[3].List) != 2 {
		return fail("invalid horizontal definition")
	}
	for _, provider := range d.List[3].List {
		if provider.Kind != ValueCID {
			return fail("invalid provider identity")
		}
	}
	f, err := h.get(frontier)
	if err != nil || !horizontalList(f, "horizontal-frontier/experiment-1", 4) ||
		f.List[1].Kind != ValueCID || !f.List[1].CID.Equals(definition) ||
		f.List[2].Kind != ValueList || len(f.List[2].List) != 2 || f.List[3].Kind != ValueBool {
		return fail("invalid horizontal frontier")
	}
	verify := func(signed cid.Cid) (int, bool, error) {
		sig, err := VerifyCASSignature(h.ctx, h.store, signed)
		if err != nil {
			return 0, false, err
		}
		v, err := h.get(sig.Object)
		if err != nil || !horizontalList(v, "horizontal-observation/experiment-1", 3) ||
			v.List[1].Kind != ValueCID || v.List[2].Kind != ValueBool {
			return 0, false, fmt.Errorf("invalid observation")
		}
		for i, provider := range d.List[3].List {
			request, err := h.request(definition, i)
			if err != nil {
				return 0, false, err
			}
			if v.List[1].CID.Equals(request) {
				if !sig.Signer.Equals(provider.CID) {
					return 0, false, fmt.Errorf("wrong observation signer")
				}
				return i, v.List[2].Bool, nil
			}
		}
		return 0, false, fmt.Errorf("observation belongs to another request")
	}
	slots := append([]Value(nil), f.List[2].List...)
	bindings := map[string]Value{}
	for i, slot := range slots {
		seen, success := false, false
		switch slot.Kind {
		case ValueNull:
		case ValueCID:
			index, ok, err := verify(slot.CID)
			if err != nil || index != i {
				return fail("invalid retained observation")
			}
			seen, success = true, ok
		default:
			return fail("invalid frontier slot")
		}
		bindings[fmt.Sprintf("seen.%d", i)] = Bool(seen)
		bindings[fmt.Sprintf("ok.%d", i)] = Bool(success)
	}
	evaluate := func() (bool, error) {
		limits := DefaultISALimits()
		result, err := Run(h.ctx, h.store, RunRequest{
			Descriptor: d.List[1].CID, Initial: State{Data: bindings},
			Fuel: limits.MaxOpcodeFuel, MaxSteps: limits.MaxOpcodeSteps,
		})
		if err != nil || result.Outcome.Kind != OutcomeHalt ||
			len(result.State.Stack) != 1 || result.State.Stack[0].Kind != ValueBool {
			return false, fmt.Errorf("completion predicate did not return one boolean: %v", err)
		}
		return result.State.Stack[0].Bool, nil
	}
	retired, err := evaluate()
	if err != nil || retired != f.List[3].Bool {
		return fail("frontier completion does not match predicate")
	}
	i, success, err := verify(observation)
	if err != nil {
		return frontier, retired, err
	}
	if slots[i].Kind == ValueCID {
		if slots[i].CID.Equals(observation) {
			return frontier, retired, nil // exact replay is idempotent
		}
		return frontier, retired, fmt.Errorf("conflicting observation requires reconciliation")
	}
	if retired {
		return frontier, true, nil // late evidence cannot reopen retirement
	}
	slots[i] = Link(observation)
	bindings[fmt.Sprintf("seen.%d", i)] = Bool(true)
	bindings[fmt.Sprintf("ok.%d", i)] = Bool(success)
	retired, err = evaluate()
	if err != nil {
		return frontier, false, err
	}
	next, err := h.put(List(Text("horizontal-frontier/experiment-1"), Link(definition), List(slots...), Bool(retired)))
	if err != nil {
		return frontier, false, err
	}
	return next, retired, nil
}

func TestHorizontalMicroinstructionFrontier(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	reopen := func() *DirectoryStore {
		t.Helper()
		store, err := OpenDirectoryStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	store := reopen()
	builtins, err := BootstrapISA(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	h := horizontalFixture{ctx, store, builtins.Kernel.Protocols}
	op := func(name string, operands ...Value) Instruction {
		t.Helper()
		module, ok := builtins.Kernel.Module(name)
		if !ok {
			t.Fatalf("missing primitive %s", name)
		}
		return Instruction{Opcode: module, Operands: operands}
	}
	predicate := func(instructions ...Instruction) cid.Cid {
		t.Helper()
		image, err := Assemble(ctx, store, Assembly{
			Profile: builtins.Kernel.Protocols.Profile, Environment: builtins.Kernel.Protocols.Environment,
			StaticData: builtins.Kernel.StaticData, Instructions: instructions,
		})
		if err != nil {
			t.Fatal(err)
		}
		return image.Descriptor
	}
	all := predicate(op("global-get", Text("ok.0")), op("global-get", Text("ok.1")), op("bool-and"))
	any := predicate(op("global-get", Text("ok.0")), op("global-get", Text("ok.1")), op("bool-or"))
	custom := predicate(op("global-get", Text("ok.0")), op("global-get", Text("seen.1")), op("bool-and"))
	if all.Equals(any) || all.Equals(custom) || any.Equals(custom) {
		t.Fatal("different predicates must have different identities")
	}
	keys := make([]ed25519.PrivateKey, 2)
	providers := make([]Value, 2)
	for i := range keys {
		public, private, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		keys[i] = private
		id, err := PutAgentPublicKey(ctx, store, public)
		if err != nil {
			t.Fatal(err)
		}
		providers[i] = Link(id)
	}
	put := func(v Value) cid.Cid {
		t.Helper()
		id, err := h.put(v)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	define := func(policy cid.Cid, nonce string) (cid.Cid, cid.Cid) {
		t.Helper()
		d := put(List(Text("horizontal-definition/experiment-1"), Link(policy),
			Link(putRawBlock(t, ctx, store, []byte(nonce))), List(providers...)))
		return d, put(List(Text("horizontal-frontier/experiment-1"), Link(d),
			List(Null(), Null()), Bool(false)))
	}
	observation := func(d cid.Cid, i, signer int, success bool) cid.Cid {
		t.Helper()
		req, err := h.request(d, i)
		if err != nil {
			t.Fatal(err)
		}
		obj := put(List(Text("horizontal-observation/experiment-1"), Link(req), Bool(success)))
		sig, err := SignCASObject(ctx, store, keys[signer], obj)
		if err != nil {
			t.Fatal(err)
		}
		return sig.CID
	}
	step := func(d, f, obs cid.Cid, wantRetired, wantError bool) cid.Cid {
		t.Helper()
		// The frontier CID is supplied by the caller; no live reducer or
		// in-memory pending-request table survives between activations.
		reducer := horizontalFixture{ctx, reopen(), builtins.Kernel.Protocols}
		next, retired, err := reducer.reduce(d, f, obs)
		if (err != nil) != wantError || retired != wantRetired {
			t.Fatalf("retired=%t error=%v; want retired=%t error=%t", retired, err, wantRetired, wantError)
		}
		if wantError && !next.Equals(f) {
			t.Fatal("rejected evidence changed frontier")
		}
		return next
	}
	d, f := define(all, "all")
	a, b := observation(d, 0, 0, true), observation(d, 1, 1, true)
	first := step(d, f, a, false, false)
	if duplicate := step(d, first, a, false, false); !duplicate.Equals(first) {
		t.Fatal("duplicate changed frontier")
	}
	step(d, first, observation(d, 0, 0, false), false, true)
	step(d, first, observation(d, 1, 0, true), false, true)
	other, _ := define(all, "other-instance")
	step(d, first, observation(other, 1, 1, true), false, true)
	ab := step(d, first, b, true, false)
	ba := step(d, step(d, f, b, false, false), a, true, false)
	if !ab.Equals(ba) {
		t.Fatal("ALL final frontier depends on arrival order")
	}
	if replay := step(d, ab, b, true, false); !replay.Equals(ab) {
		t.Fatal("replay reopened retired instruction")
	}
	dAny, fAny := define(any, "any")
	early := step(dAny, fAny, observation(dAny, 1, 1, true), true, false)
	if late := step(dAny, early, observation(dAny, 0, 0, true), true, false); !late.Equals(early) {
		t.Fatal("late evidence changed retired frontier")
	}
	dCustom, fCustom := define(custom, "custom")
	negative := step(dCustom, fCustom, observation(dCustom, 1, 1, false), false, false)
	step(dCustom, negative, observation(dCustom, 0, 0, true), true, false)
	dFail, fFail := define(all, "negative")
	failed := step(dFail, fFail, observation(dFail, 1, 1, false), false, false)
	step(dFail, failed, observation(dFail, 0, 0, true), false, false)
	t.Logf("portable completion predicate CIDs: ALL=%s ANY=%s CUSTOM=%s", all, any, custom)
	t.Logf("ALL final frontier is order-independent: %s", ab)
}
