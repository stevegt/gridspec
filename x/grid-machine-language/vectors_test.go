package gridmachine

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/cas"
	"github.com/promisegrid/gridspec/internal/gridwire"
)

const vectorPath = "testdata/conformance-v0.json"

type vectorManifest struct {
	Version   string            `json:"version"`
	Protocols map[string]string `json:"protocols"`
	Builtins  map[string]string `json:"builtins"`
	Blocks    []vectorBlock     `json:"blocks"`
	Checks    []vectorCheck     `json:"checks"`
}

type vectorBlock struct {
	CID    string `json:"cid"`
	Base64 string `json:"base64"`
}

type vectorCheck struct {
	Name              string        `json:"name"`
	Operation         string        `json:"operation"`
	Descriptor        string        `json:"descriptor"`
	RunContext        string        `json:"run_context"`
	TransitionContext string        `json:"transition_context,omitempty"`
	PC                string        `json:"pc,omitempty"`
	State             string        `json:"state,omitempty"`
	Budget            string        `json:"budget"`
	Continuation      string        `json:"continuation,omitempty"`
	Observation       string        `json:"observation,omitempty"`
	Want              vectorOutcome `json:"want"`
}

type vectorOutcome struct {
	Kind          OutcomeKind `json:"kind"`
	NextPC        string      `json:"next_pc,omitempty"`
	State         string      `json:"state"`
	Output        string      `json:"output,omitempty"`
	Budget        string      `json:"budget"`
	EffectRequest string      `json:"effect_request,omitempty"`
	Continuation  string      `json:"continuation,omitempty"`
	Diagnostic    string      `json:"diagnostic,omitempty"`
	Receipt       string      `json:"receipt,omitempty"`
}

func TestConformanceVectorGolden(t *testing.T) {
	manifest := buildConformanceVector(t)
	got, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if os.Getenv("GRID_MACHINE_WRITE_VECTOR") != "" {
		if err := os.WriteFile("/tmp/grid-machine-conformance-v0.json", got, 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(vectorPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s does not match the deterministic v0 vector; regenerate deliberately with GRID_MACHINE_WRITE_VECTOR=1", vectorPath)
	}
}

func TestConformanceVectorExecutesFromExactBlocks(t *testing.T) {
	data, err := os.ReadFile(vectorPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest vectorManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Version != "grid-machine-conformance/v0" {
		t.Fatalf("version = %q", manifest.Version)
	}
	ctx := context.Background()
	store := cas.NewMemory()
	for _, block := range manifest.Blocks {
		blockCID := mustCID(t, block.CID)
		encoded, err := base64.StdEncoding.DecodeString(block.Base64)
		if err != nil {
			t.Fatalf("block %s: %v", block.CID, err)
		}
		if err := store.Put(ctx, blockCID, encoded); err != nil {
			t.Fatalf("block %s: %v", block.CID, err)
		}
	}
	machines := make(map[string]*Machine)
	for _, check := range manifest.Checks {
		machine := machines[check.Descriptor]
		if machine == nil {
			machine, err = Load(ctx, store, mustCID(t, check.Descriptor))
			if err != nil {
				t.Fatalf("%s load: %v", check.Name, err)
			}
			machines[check.Descriptor] = machine
		}
		var outcome Outcome
		switch check.Operation {
		case "step":
			outcome, err = machine.Step(ctx, StepRequest{
				RunContext:        mustCID(t, check.RunContext),
				TransitionContext: mustCID(t, check.TransitionContext),
				PC:                mustCID(t, check.PC), State: mustCID(t, check.State),
				Budget: mustCID(t, check.Budget),
			})
		case "resume":
			outcome, err = machine.Resume(ctx, ResumeRequest{
				RunContext:   mustCID(t, check.RunContext),
				Continuation: mustCID(t, check.Continuation),
				Observation:  optionalCID(t, check.Observation),
				Budget:       mustCID(t, check.Budget),
			})
		default:
			t.Fatalf("%s operation = %q", check.Name, check.Operation)
		}
		if err != nil {
			t.Fatalf("%s: %v", check.Name, err)
		}
		assertOutcomeEqual(t, outcome, check.Want.outcome(t))
	}
}

func buildConformanceVector(t *testing.T) vectorManifest {
	t.Helper()
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := Bootstrap(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	runBytes := []byte("grid-machine-conformance-run-v0")
	runContext, _ := gridwire.RawCID(runBytes)
	if err := store.Put(ctx, runContext, runBytes); err != nil {
		t.Fatal(err)
	}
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
	state, _ := PutState(ctx, store, State{})
	budget, _ := PutBudget(ctx, store, 6)
	checks := make([]vectorCheck, 0, 11)
	var awaited Outcome
	for index, pc := range image.Events {
		transitionBytes := []byte(fmt.Sprintf("grid-machine-conformance-transition-v0-%d", index))
		transitionContext, _ := gridwire.RawCID(transitionBytes)
		if err := store.Put(ctx, transitionContext, transitionBytes); err != nil {
			t.Fatal(err)
		}
		inputState, inputBudget := state, budget
		outcome, err := machine.Step(ctx, StepRequest{RunContext: runContext, TransitionContext: transitionContext, PC: pc, State: inputState, Budget: inputBudget})
		if err != nil {
			t.Fatal(err)
		}
		checks = append(checks, vectorCheck{
			Name: fmt.Sprintf("step-%d", index), Operation: "step",
			Descriptor: image.Descriptor.String(), RunContext: runContext.String(),
			TransitionContext: transitionContext.String(),
			PC:                pc.String(), State: inputState.String(), Budget: inputBudget.String(),
			Want: vectorOutcomeFrom(outcome),
		})
		state, budget = outcome.State, outcome.Budget
		awaited = outcome
	}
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
	checks = append(checks, vectorCheck{
		Name: "resume-effect", Operation: "resume", Descriptor: image.Descriptor.String(),
		RunContext: runContext.String(), Continuation: awaited.Continuation.String(),
		Observation: observation.String(), Budget: awaited.Budget.String(),
		Want: vectorOutcomeFrom(resumed),
	})

	branchImage, err := Assemble(ctx, store, Assembly{
		Environment: builtins.Protocols.Environment,
		StaticData:  builtins.StaticData,
		Instructions: []Instruction{
			{Opcode: builtins.BranchIf, Operands: []Value{Text("taken")}},
			{Opcode: builtins.Constant, Operands: []Value{Text("false")}},
			{Opcode: builtins.Constant, Operands: []Value{Text("true")}},
		},
		Labels: []Label{{Name: "taken", Index: 2}},
	})
	if err != nil {
		t.Fatal(err)
	}
	branchMachine, err := Load(ctx, store, branchImage.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	for _, branch := range []struct {
		name string
		flag bool
	}{
		{name: "branch-false", flag: false},
		{name: "branch-true", flag: true},
	} {
		branchState, _ := PutState(ctx, store, State{Stack: []Value{Bool(branch.flag)}})
		branchBudget, _ := PutBudget(ctx, store, 1)
		transitionBytes := []byte("grid-machine-conformance-" + branch.name)
		transitionContext, _ := gridwire.RawCID(transitionBytes)
		if err := store.Put(ctx, transitionContext, transitionBytes); err != nil {
			t.Fatal(err)
		}
		outcome, err := branchMachine.Step(ctx, StepRequest{
			RunContext: runContext, TransitionContext: transitionContext,
			PC: branchImage.Entry, State: branchState, Budget: branchBudget,
		})
		if err != nil {
			t.Fatal(err)
		}
		checks = append(checks, vectorCheck{
			Name: branch.name, Operation: "step", Descriptor: branchImage.Descriptor.String(),
			RunContext: runContext.String(), TransitionContext: transitionContext.String(),
			PC: branchImage.Entry.String(), State: branchState.String(), Budget: branchBudget.String(),
			Want: vectorOutcomeFrom(outcome),
		})
	}

	trapImage, err := Assemble(ctx, store, Assembly{
		Environment: builtins.Protocols.Environment,
		StaticData:  builtins.StaticData,
		Instructions: []Instruction{
			{Opcode: builtins.Add},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	trapMachine, err := Load(ctx, store, trapImage.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	trapState, _ := PutState(ctx, store, State{})
	emptyBudget, _ := PutBudget(ctx, store, 0)
	trapTransitionBytes := []byte("grid-machine-conformance-exhaustion")
	trapTransition, _ := gridwire.RawCID(trapTransitionBytes)
	if err := store.Put(ctx, trapTransition, trapTransitionBytes); err != nil {
		t.Fatal(err)
	}
	exhausted, err := trapMachine.Step(ctx, StepRequest{
		RunContext: runContext, TransitionContext: trapTransition,
		PC: trapImage.Entry, State: trapState, Budget: emptyBudget,
	})
	if err != nil {
		t.Fatal(err)
	}
	checks = append(checks, vectorCheck{
		Name: "budget-exhausted", Operation: "step", Descriptor: trapImage.Descriptor.String(),
		RunContext: runContext.String(), TransitionContext: trapTransition.String(),
		PC: trapImage.Entry.String(), State: trapState.String(), Budget: emptyBudget.String(),
		Want: vectorOutcomeFrom(exhausted),
	})
	oneBudget, _ := PutBudget(ctx, store, 1)
	trapped, err := trapMachine.Resume(ctx, ResumeRequest{
		RunContext: runContext, Continuation: exhausted.Continuation, Budget: oneBudget,
	})
	if err != nil {
		t.Fatal(err)
	}
	checks = append(checks, vectorCheck{
		Name: "resume-to-trap", Operation: "resume", Descriptor: trapImage.Descriptor.String(),
		RunContext: runContext.String(), Continuation: exhausted.Continuation.String(),
		Budget: oneBudget.String(), Want: vectorOutcomeFrom(trapped),
	})

	blocks := make([]vectorBlock, 0, len(store.CIDs()))
	for _, blockCID := range store.CIDs() {
		data, err := store.Get(ctx, blockCID)
		if err != nil {
			t.Fatal(err)
		}
		blocks = append(blocks, vectorBlock{CID: blockCID.String(), Base64: base64.StdEncoding.EncodeToString(data)})
	}
	return vectorManifest{
		Version: "grid-machine-conformance/v0",
		Protocols: map[string]string{
			"profile": builtins.Protocols.Profile.String(), "descriptor": builtins.Protocols.Descriptor.String(),
			"instruction": builtins.Protocols.Instruction.String(), "control": builtins.Protocols.Control.String(),
			"opcode": builtins.Protocols.Opcode.String(), "state": builtins.Protocols.State.String(),
			"execution": builtins.Protocols.Execution.String(), "effect": builtins.Protocols.Effect.String(),
			"environment": builtins.Protocols.Environment.String(),
		},
		Builtins: map[string]string{
			"constant": builtins.Constant.String(), "add": builtins.Add.String(),
			"branch_if": builtins.BranchIf.String(), "state_put": builtins.StatePut.String(),
			"effect_request": builtins.EffectRequest.String(), "static_data": builtins.StaticData.String(),
		},
		Blocks: blocks,
		Checks: checks,
	}
}

func vectorOutcomeFrom(value Outcome) vectorOutcome {
	return vectorOutcome{
		Kind: value.Kind, NextPC: cidText(value.NextPC), State: cidText(value.State),
		Output: cidText(value.Output), Budget: cidText(value.Budget),
		EffectRequest: cidText(value.EffectRequest), Continuation: cidText(value.Continuation),
		Diagnostic: cidText(value.Diagnostic), Receipt: cidText(value.Receipt),
	}
}

func (value vectorOutcome) outcome(t *testing.T) Outcome {
	t.Helper()
	return Outcome{
		Kind: value.Kind, NextPC: optionalCID(t, value.NextPC), State: mustCID(t, value.State),
		Output: optionalCID(t, value.Output), Budget: mustCID(t, value.Budget),
		EffectRequest: optionalCID(t, value.EffectRequest), Continuation: optionalCID(t, value.Continuation),
		Diagnostic: optionalCID(t, value.Diagnostic), Receipt: optionalCID(t, value.Receipt),
	}
}

func cidText(value cid.Cid) string {
	if !value.Defined() {
		return ""
	}
	return value.String()
}

func mustCID(t *testing.T, text string) cid.Cid {
	t.Helper()
	value, err := cid.Parse(text)
	if err != nil {
		t.Fatalf("parse CID %q: %v", text, err)
	}
	return value
}

func optionalCID(t *testing.T, text string) cid.Cid {
	t.Helper()
	if text == "" {
		return cid.Undef
	}
	return mustCID(t, text)
}
