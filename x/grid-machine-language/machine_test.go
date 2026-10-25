package gridmachine

import (
	"bytes"
	"context"
	"errors"
	"math"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/cas"
	"github.com/promisegrid/gridspec/internal/gridwire"
)

func TestArithmeticStateAndEffectReplay(t *testing.T) {
	ctx, store, builtins, runContext := testMachineStore(t)
	image, err := Assemble(ctx, store, Assembly{
		Environment: builtins.Protocols.Environment,
		StaticData:  builtins.StaticData,
		Instructions: []Instruction{
			{Opcode: builtins.Constant, Operands: []Value{Int(2)}},
			{Opcode: builtins.Constant, Operands: []Value{Int(3)}},
			{Opcode: builtins.Add},
			{Opcode: builtins.StatePut, Operands: []Value{Text("sum")}},
			{Opcode: builtins.Constant, Operands: []Value{Text("parcel-7")}},
			{Opcode: builtins.EffectRequest, Operands: []Value{Text("shipping.label")}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	machine, err := Load(ctx, store, image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	stateCID, err := PutState(ctx, store, State{Data: map[string]Value{}})
	if err != nil {
		t.Fatal(err)
	}
	budgetCID, err := PutBudget(ctx, store, 6)
	if err != nil {
		t.Fatal(err)
	}

	var awaited Outcome
	var effectInput StepRequest
	for index, pc := range image.Events {
		input := StepRequest{RunContext: runContext, TransitionContext: runContext, PC: pc, State: stateCID, Budget: budgetCID}
		outcome, err := machine.Step(ctx, input)
		if err != nil {
			t.Fatalf("step %d: %v", index, err)
		}
		if index < len(image.Events)-1 && outcome.Kind != OutcomeContinue {
			t.Fatalf("step %d kind = %s, want continue", index, outcome.Kind)
		}
		if index == len(image.Events)-1 {
			if outcome.Kind != OutcomeAwait {
				t.Fatalf("effect kind = %s, want await", outcome.Kind)
			}
			replayed, err := machine.Step(ctx, input)
			if err != nil {
				t.Fatal(err)
			}
			assertOutcomeEqual(t, replayed, outcome)
			awaited = outcome
			effectInput = input
		}
		stateCID, budgetCID = outcome.State, outcome.Budget
	}

	request, err := getEffectRequest(ctx, store, builtins.Protocols, awaited.EffectRequest)
	if err != nil {
		t.Fatal(err)
	}
	if request.Kind != "shipping.label" || !request.RunContext.Equals(runContext) || !request.TransitionContext.Equals(runContext) || !request.Descriptor.Equals(image.Descriptor) {
		t.Fatalf("unexpected effect request: %#v", request)
	}
	payload, err := getValue(ctx, store, request.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if payload.Kind != ValueText || payload.Text != "parcel-7" {
		t.Fatalf("payload = %#v", payload)
	}
	otherTransitionBytes := []byte("another-transition-in-the-same-run")
	otherTransition, _ := gridwire.RawCID(otherTransitionBytes)
	if err := store.Put(ctx, otherTransition, otherTransitionBytes); err != nil {
		t.Fatal(err)
	}
	effectInput.TransitionContext = otherTransition
	otherAwait, err := machine.Step(ctx, effectInput)
	if err != nil {
		t.Fatal(err)
	}
	if otherAwait.EffectRequest.Equals(awaited.EffectRequest) {
		t.Fatal("distinct dynamic visits in one run produced the same effect request")
	}
	otherObservation, err := PutObservation(ctx, store, otherAwait.EffectRequest, Text("wrong-run-label"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = machine.Resume(ctx, ResumeRequest{
		RunContext: runContext, Continuation: awaited.Continuation,
		Observation: otherObservation, Budget: awaited.Budget,
	})
	assertMachineError(t, err, ErrorInvalidObservation)

	observation, err := PutObservation(ctx, store, awaited.EffectRequest, Text("label-123"))
	if err != nil {
		t.Fatal(err)
	}
	resumed, err := machine.Resume(ctx, ResumeRequest{
		RunContext: runContext, Continuation: awaited.Continuation,
		Observation: observation, Budget: awaited.Budget,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Kind != OutcomeHalt {
		t.Fatalf("resume kind = %s, want halt", resumed.Kind)
	}
	final, err := getState(ctx, store, builtins.Protocols, resumed.State)
	if err != nil {
		t.Fatal(err)
	}
	if got := final.Data["sum"]; got.Kind != ValueInt || got.Int != 5 {
		t.Fatalf("sum = %#v", got)
	}
	if len(final.Stack) != 1 || final.Stack[0].Kind != ValueText || final.Stack[0].Text != "label-123" {
		t.Fatalf("final stack = %#v", final.Stack)
	}
	remaining, err := getBudget(ctx, store, builtins.Protocols, resumed.Budget)
	if err != nil || remaining != 0 {
		t.Fatalf("remaining fuel = %d, err = %v", remaining, err)
	}
}

func TestFrozenExperimentalProtocolCIDs(t *testing.T) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{
		"control": protocols.Control.String(), "descriptor": protocols.Descriptor.String(),
		"effect": protocols.Effect.String(), "environment": protocols.Environment.String(),
		"execution": protocols.Execution.String(), "instruction": protocols.Instruction.String(),
		"opcode": protocols.Opcode.String(), "profile": protocols.Profile.String(),
		"state": protocols.State.String(),
	}
	want := map[string]string{
		"control":     "bafkreia5nlnimutadn6gatxddbrxgrsxzz4nvnz7aux2euxdbkfmth3hpa",
		"descriptor":  "bafkreihzneyx2lmg2ey74qhdbov5dxg2nlfmca7oncpq22x64xhp5s7opi",
		"effect":      "bafkreic7rmmd2jnap2mz2gpeoc3f24csf4pdymejq3xut2q7msfjezi5k4",
		"environment": "bafkreie4p7jrsnvplp6n7zgy5q2eaac4auimu2uigvvmequqkyro5fvgia",
		"execution":   "bafkreiejji6gwkcsbwlfhdw6gskt2rfe7gvojaom7uxly3ocqe5zwlvqna",
		"instruction": "bafkreiaa6rf4vm2unx5zye6gd55orhbc2hqbhf6lhijhq5c576ywtm3rqe",
		"opcode":      "bafkreih5ixc6kvhdy2di5biogvneul6lptuxeb3c5aiqtgpfg3af5b3ihe",
		"profile":     "bafkreifioob44o2u6gv5vrfgpfxmg6kkgmpejop7xpaqig2rna7tjmklmu",
		"state":       "bafkreihybide7eiho4n7ks4vhiycwrrdkl37vfwld4svswhaynx26arl3i",
	}
	for name, wantCID := range want {
		if got[name] != wantCID {
			t.Fatalf("%s pCID = %s, want %s", name, got[name], wantCID)
		}
	}
}

func TestProfileValuesRoundTrip(t *testing.T) {
	link, _ := gridwire.RawCID([]byte("linked-value"))
	values := []Value{
		Null(), Bool(false), Bool(true), Int(math.MinInt64), Int(0), Int(math.MaxInt64),
		Text(""), Text("snowman ☃"), Bytes(nil), Bytes([]byte{0, 1, 255}), Link(link),
	}
	for _, value := range values {
		encoded, err := encodeValue(value)
		if err != nil {
			t.Fatalf("encode %#v: %v", value, err)
		}
		decoded, err := decodeValue(encoded)
		if err != nil {
			t.Fatalf("decode %#v: %v", value, err)
		}
		if decoded.Kind != value.Kind || decoded.Bool != value.Bool || decoded.Int != value.Int ||
			decoded.Text != value.Text || !bytes.Equal(decoded.Bytes, value.Bytes) || !sameCID(decoded.CID, value.CID) {
			t.Fatalf("round trip\n got %#v\nwant %#v", decoded, value)
		}
	}
	ctx := context.Background()
	if _, err := PutState(ctx, nil, State{}); err == nil {
		t.Fatal("PutState accepted a nil store")
	}
	if _, err := PutBudget(ctx, nil, 1); err == nil {
		t.Fatal("PutBudget accepted a nil store")
	}
	if _, err := PutObservation(ctx, nil, link, Null()); err == nil {
		t.Fatal("PutObservation accepted a nil store")
	}
}

func TestCIDBranchesAndDistinctDuplicateInstructions(t *testing.T) {
	ctx, store, builtins, runContext := testMachineStore(t)
	image, err := Assemble(ctx, store, Assembly{
		Environment: builtins.Protocols.Environment,
		StaticData:  builtins.StaticData,
		Instructions: []Instruction{
			{Opcode: builtins.Constant, Operands: []Value{Int(1)}},
			{Opcode: builtins.Constant, Operands: []Value{Int(1)}},
			{Opcode: builtins.BranchIf, Operands: []Value{Text("taken")}},
			{Opcode: builtins.Constant, Operands: []Value{Text("false")}},
			{Opcode: builtins.Constant, Operands: []Value{Text("true")}},
		},
		Labels: []Label{{Name: "taken", Index: 4}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if image.Events[0].Equals(image.Events[1]) {
		t.Fatal("identical opcode and operands at different predecessors share a CID")
	}
	machine, err := Load(ctx, store, image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	budget, _ := PutBudget(ctx, store, 1)
	for _, test := range []struct {
		name string
		flag bool
		want cid.Cid
	}{
		{name: "false", flag: false, want: image.Events[3]},
		{name: "true", flag: true, want: image.Events[4]},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, err := PutState(ctx, store, State{Stack: []Value{Bool(test.flag)}})
			if err != nil {
				t.Fatal(err)
			}
			outcome, err := machine.Step(ctx, StepRequest{RunContext: runContext, TransitionContext: runContext, PC: image.Events[2], State: state, Budget: budget})
			if err != nil {
				t.Fatal(err)
			}
			if outcome.Kind != OutcomeContinue || !outcome.NextPC.Equals(test.want) {
				t.Fatalf("outcome = %#v, want next %s", outcome, test.want)
			}
		})
	}
}

func TestExhaustionAndTransactionalTraps(t *testing.T) {
	ctx, store, builtins, runContext := testMachineStore(t)
	image, err := Assemble(ctx, store, Assembly{
		Environment: builtins.Protocols.Environment,
		StaticData:  builtins.StaticData,
		Instructions: []Instruction{
			{Opcode: builtins.Add},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	machine, err := Load(ctx, store, image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	emptyState, _ := PutState(ctx, store, State{})
	emptyBudget, _ := PutBudget(ctx, store, 0)
	exhausted, err := machine.Step(ctx, StepRequest{RunContext: runContext, TransitionContext: runContext, PC: image.Entry, State: emptyState, Budget: emptyBudget})
	if err != nil {
		t.Fatal(err)
	}
	if exhausted.Kind != OutcomeExhausted || !exhausted.State.Equals(emptyState) || !exhausted.Budget.Equals(emptyBudget) {
		t.Fatalf("unexpected exhaustion: %#v", exhausted)
	}
	oneBudget, _ := PutBudget(ctx, store, 1)
	resumed, err := machine.Resume(ctx, ResumeRequest{RunContext: runContext, Continuation: exhausted.Continuation, Budget: oneBudget})
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Kind != OutcomeTrap || !resumed.State.Equals(emptyState) {
		t.Fatalf("resumed exhaustion = %#v", resumed)
	}
	remaining, _ := getBudget(ctx, store, builtins.Protocols, resumed.Budget)
	if remaining != 0 {
		t.Fatalf("trap left %d fuel", remaining)
	}

	for _, test := range []struct {
		name  string
		stack []Value
	}{
		{name: "wrong type", stack: []Value{Text("1"), Int(2)}},
		{name: "positive overflow", stack: []Value{Int(math.MaxInt64), Int(1)}},
		{name: "negative overflow", stack: []Value{Int(math.MinInt64), Int(-1)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, _ := PutState(ctx, store, State{Stack: test.stack})
			budget, _ := PutBudget(ctx, store, 1)
			outcome, err := machine.Step(ctx, StepRequest{RunContext: runContext, TransitionContext: runContext, PC: image.Entry, State: state, Budget: budget})
			if err != nil {
				t.Fatal(err)
			}
			if outcome.Kind != OutcomeTrap || !outcome.State.Equals(state) || !outcome.Diagnostic.Defined() {
				t.Fatalf("trap = %#v", outcome)
			}
		})
	}
}

func TestInvalidClosuresAndObservationsAreDistinct(t *testing.T) {
	ctx, store, builtins, _ := testMachineStore(t)
	missing, _ := gridwire.GridCID([]byte("absent descriptor"))
	assertMachineError(t, loadError(ctx, store, missing), ErrorMissingBlock)

	image, err := Assemble(ctx, store, Assembly{
		Environment: builtins.Protocols.Environment,
		StaticData:  builtins.StaticData,
		Instructions: []Instruction{
			{Opcode: builtins.Constant, Operands: []Value{Int(1)}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	corrupt := &corruptStore{Store: store, target: image.Descriptor}
	assertMachineError(t, loadError(ctx, corrupt, image.Descriptor), ErrorCorruptBlock)

	_, err = Assemble(ctx, store, Assembly{
		Environment: builtins.Protocols.Environment,
		StaticData:  builtins.StaticData,
		Instructions: []Instruction{
			{Opcode: builtins.BranchIf, Operands: []Value{Text("absent")}},
		},
	})
	assertMachineError(t, err, ErrorInvalidProgram)

	unknown := putUnsupportedModule(t, ctx, store, builtins.Protocols)
	_, err = Assemble(ctx, store, Assembly{
		Environment: builtins.Protocols.Environment,
		StaticData:  builtins.StaticData,
		Instructions: []Instruction{
			{Opcode: unknown},
		},
	})
	assertMachineError(t, err, ErrorUnsupportedOpcode)

	missingModule, _ := gridwire.GridCID([]byte("missing opcode module"))
	_, err = Assemble(ctx, store, Assembly{
		Environment: builtins.Protocols.Environment,
		StaticData:  builtins.StaticData,
		Instructions: []Instruction{
			{Opcode: missingModule},
		},
	})
	assertMachineError(t, err, ErrorMissingBlock)

	wrongProfile := putWrongProfileModule(t, ctx, store, builtins.Protocols)
	_, err = Assemble(ctx, store, Assembly{
		Environment: builtins.Protocols.Environment,
		StaticData:  builtins.StaticData,
		Instructions: []Instruction{
			{Opcode: wrongProfile},
		},
	})
	assertMachineError(t, err, ErrorUnsupportedProfile)
}

func testMachineStore(t *testing.T) (context.Context, *cas.Memory, Builtins, cid.Cid) {
	t.Helper()
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := Bootstrap(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	runBytes := []byte("experimental-run-context-v0")
	runContext, err := gridwire.RawCID(runBytes)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, runContext, runBytes); err != nil {
		t.Fatal(err)
	}
	return ctx, store, builtins, runContext
}

func assertOutcomeEqual(t *testing.T, got, want Outcome) {
	t.Helper()
	if got.Kind != want.Kind || !sameCID(got.NextPC, want.NextPC) || !sameCID(got.State, want.State) ||
		!sameCID(got.Output, want.Output) || !sameCID(got.Budget, want.Budget) ||
		!sameCID(got.EffectRequest, want.EffectRequest) || !sameCID(got.Continuation, want.Continuation) ||
		!sameCID(got.Diagnostic, want.Diagnostic) || !sameCID(got.Receipt, want.Receipt) {
		t.Fatalf("outcomes differ\n got %#v\nwant %#v", got, want)
	}
}

func sameCID(left, right cid.Cid) bool {
	if !left.Defined() || !right.Defined() {
		return !left.Defined() && !right.Defined()
	}
	return left.Equals(right)
}

func assertMachineError(t *testing.T, err error, want ErrorCode) {
	t.Helper()
	var machineErr *MachineError
	if !errors.As(err, &machineErr) || machineErr.Code != want {
		t.Fatalf("error = %v, want machine error %s", err, want)
	}
}

func loadError(ctx context.Context, store Store, descriptor cid.Cid) error {
	_, err := Load(ctx, store, descriptor)
	return err
}

type corruptStore struct {
	Store
	target cid.Cid
}

func (store *corruptStore) Get(ctx context.Context, blockCID cid.Cid) ([]byte, error) {
	data, err := store.Store.Get(ctx, blockCID)
	if err != nil || !blockCID.Equals(store.target) {
		return data, err
	}
	result := bytes.Clone(data)
	result[len(result)-1] ^= 0x01
	return result, nil
}

func putUnsupportedModule(t *testing.T, ctx context.Context, store Store, protocols Protocols) cid.Cid {
	t.Helper()
	profile, _ := gridwire.EncodeCID(protocols.Profile)
	name, _ := gridwire.Encode("unknown")
	operands, _ := gridwire.Encode([]string(nil))
	effect, _ := gridwire.Encode("pure")
	fuel, _ := gridwire.Encode(uint64(1))
	body, _ := gridwire.Encode(moduleBody{Operation: "unknown", Operand: 0})
	blockCID, err := putGrid(ctx, store, protocols.Opcode, profile, name, operands, effect, fuel, body)
	if err != nil {
		t.Fatal(err)
	}
	return blockCID
}

func putWrongProfileModule(t *testing.T, ctx context.Context, store Store, protocols Protocols) cid.Cid {
	t.Helper()
	profileBytes := []byte("unsupported-machine-profile")
	profileCID, _ := gridwire.RawCID(profileBytes)
	if err := store.Put(ctx, profileCID, profileBytes); err != nil {
		t.Fatal(err)
	}
	profile, _ := gridwire.EncodeCID(profileCID)
	name, _ := gridwire.Encode("wrong-profile")
	operands, _ := gridwire.Encode([]string(nil))
	effect, _ := gridwire.Encode("pure")
	fuel, _ := gridwire.Encode(uint64(1))
	body, _ := gridwire.Encode(moduleBody{Operation: "add-i64", Operand: 0})
	blockCID, err := putGrid(ctx, store, protocols.Opcode, profile, name, operands, effect, fuel, body)
	if err != nil {
		t.Fatal(err)
	}
	return blockCID
}
