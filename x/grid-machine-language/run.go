package gridmachine

import (
	"bytes"
	"context"
	"fmt"
	"sort"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/gridwire"
)

// Run reduces a program locally until it halts, traps, awaits an observation,
// exhausts fuel, or reaches the caller's deterministic step limit. It grants
// no ambient effect authority.
func Run(ctx context.Context, store Store, request RunRequest) (RunResult, error) {
	if store == nil || !request.Descriptor.Defined() {
		return RunResult{}, machineError(ErrorInvalidProgram, request.Descriptor, "store and descriptor are required")
	}
	maximum := request.MaxSteps
	if maximum == 0 {
		maximum = maxProgramEvents
	}
	if maximum > maxProgramEvents {
		return RunResult{}, machineError(ErrorInvalidBudget, request.Descriptor, "max steps exceeds %d", maxProgramEvents)
	}
	executionStore := newRunOverlay(store)
	machine, err := Load(ctx, executionStore, request.Descriptor)
	if err != nil {
		return RunResult{}, err
	}
	executionStore.transientEnabled = isV1Profile(machine.protocols.Profile)
	stateCID, err := putState(ctx, executionStore, machine.protocols, request.Initial)
	if err != nil {
		return RunResult{}, machineError(ErrorInvalidState, cid.Undef, "%v", err)
	}
	budgetCID, err := putBudget(ctx, executionStore, machine.protocols, request.Fuel)
	if err != nil {
		return RunResult{}, err
	}
	pc := machine.descriptor.Entry
	for step := uint64(0); step < maximum; step++ {
		outcome, err := machine.Step(ctx, StepRequest{
			RunContext: request.Descriptor, TransitionContext: request.Descriptor,
			PC: pc, State: stateCID, Budget: budgetCID,
		})
		if err != nil {
			return RunResult{}, fmt.Errorf("run step %d at %s: %w", step, pc, err)
		}
		if outcome.Kind == OutcomeContinue {
			if !stateCID.Equals(outcome.State) {
				executionStore.discard(stateCID)
			}
			if !budgetCID.Equals(outcome.Budget) {
				executionStore.discard(budgetCID)
			}
			if outcome.Output.Defined() && !outcome.Output.Equals(outcome.State) && !outcome.Output.Equals(outcome.Budget) {
				executionStore.discard(outcome.Output)
			}
			pc, stateCID, budgetCID = outcome.NextPC, outcome.State, outcome.Budget
			continue
		}
		state, err := getState(ctx, executionStore, machine.protocols, outcome.State)
		if err != nil {
			return RunResult{}, err
		}
		if executionStore.transientEnabled {
			transientState := outcome.State
			outcome.State, err = putStateCanonical(ctx, executionStore, machine.protocols, state)
			if err != nil {
				return RunResult{}, err
			}
			executionStore.discard(transientState)
			if outcome.Kind == OutcomeExhausted {
				executionStore.discard(outcome.Continuation)
				executionStore.discard(outcome.Receipt)
				outcome.Continuation, err = putContinuation(ctx, executionStore, machine.protocols, continuation{
					Descriptor: machine.descriptorCID, RunContext: request.Descriptor,
					TransitionContext: request.Descriptor, ResumePC: pc, State: outcome.State,
				})
				if err != nil {
					return RunResult{}, err
				}
				remaining, budgetErr := getBudget(ctx, executionStore, machine.protocols, outcome.Budget)
				if budgetErr != nil {
					return RunResult{}, budgetErr
				}
				event := machine.events[pc.String()]
				required, fuelErr := instructionFuel(machine.modules[event.Opcode.String()], event, state)
				if fuelErr != nil {
					return RunResult{}, fuelErr
				}
				outcome.Receipt, err = putBudgetReceipt(ctx, executionStore, machine.protocols, machine.descriptorCID, pc, outcome.State, required, remaining)
				if err != nil {
					return RunResult{}, err
				}
			}
		}
		if err := executionStore.commit(ctx, store); err != nil {
			return RunResult{}, err
		}
		return RunResult{Outcome: outcome, State: state}, nil
	}
	state, err := getState(ctx, executionStore, machine.protocols, stateCID)
	if err != nil {
		return RunResult{}, err
	}
	if executionStore.transientEnabled {
		transientState := stateCID
		stateCID, err = putStateCanonical(ctx, executionStore, machine.protocols, state)
		if err != nil {
			return RunResult{}, err
		}
		executionStore.discard(transientState)
	}
	continuationCID, err := putContinuation(ctx, executionStore, machine.protocols, continuation{
		Descriptor: machine.descriptorCID, RunContext: request.Descriptor,
		TransitionContext: request.Descriptor, ResumePC: pc, State: stateCID,
	})
	if err != nil {
		return RunResult{}, err
	}
	result := RunResult{
		Outcome: Outcome{Kind: OutcomeExhausted, State: stateCID, Budget: budgetCID, Continuation: continuationCID},
		State:   state,
	}
	if err := executionStore.commit(ctx, store); err != nil {
		return RunResult{}, err
	}
	return result, nil
}

// runOverlay keeps only the current reduction frontier. Run still commits the
// terminal blocks, but it does not retain one full immutable state for every
// internal step of a local bounded reduction.
type runOverlay struct {
	base             Store
	blocks           map[string]AssemblyBlock
	states           map[string]State
	transientSerial  uint64
	transientEnabled bool
}

func newRunOverlay(base Store) *runOverlay {
	return &runOverlay{base: base, blocks: make(map[string]AssemblyBlock), states: make(map[string]State)}
}

func (overlay *runOverlay) Get(ctx context.Context, blockCID cid.Cid) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if block, ok := overlay.blocks[blockCID.KeyString()]; ok {
		return append([]byte(nil), block.Data...), nil
	}
	return overlay.base.Get(ctx, blockCID)
}

func (overlay *runOverlay) Put(ctx context.Context, blockCID cid.Cid, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !blockCID.Defined() {
		return fmt.Errorf("defined CID is required")
	}
	recomputed, err := blockCID.Prefix().Sum(data)
	if err != nil || !recomputed.Equals(blockCID) {
		return fmt.Errorf("block bytes do not match CID %s", blockCID)
	}
	if existing, ok := overlay.blocks[blockCID.KeyString()]; ok && !bytes.Equal(existing.Data, data) {
		return fmt.Errorf("CID %s already names different bytes", blockCID)
	}
	overlay.blocks[blockCID.KeyString()] = AssemblyBlock{CID: blockCID, Data: append([]byte(nil), data...)}
	return nil
}

func (overlay *runOverlay) discard(blockCID cid.Cid) {
	if blockCID.Defined() {
		delete(overlay.blocks, blockCID.KeyString())
		delete(overlay.states, blockCID.KeyString())
	}
}

func (overlay *runOverlay) putTransientState(ctx context.Context, protocols Protocols, state State) (cid.Cid, error) {
	if !overlay.transientEnabled {
		return putStateCanonical(ctx, overlay, protocols, state)
	}
	if err := ctx.Err(); err != nil {
		return cid.Undef, err
	}
	overlay.transientSerial++
	marker := []byte(fmt.Sprintf("grid-machine/transient-state/%d", overlay.transientSerial))
	blockCID, err := gridwire.RawCID(marker)
	if err != nil {
		return cid.Undef, err
	}
	if err := overlay.Put(ctx, blockCID, marker); err != nil {
		return cid.Undef, err
	}
	overlay.states[blockCID.KeyString()] = state
	return blockCID, nil
}

func (overlay *runOverlay) getTransientState(blockCID cid.Cid) (State, bool) {
	state, found := overlay.states[blockCID.KeyString()]
	if !found {
		return State{}, false
	}
	return state, true
}

func (overlay *runOverlay) commit(ctx context.Context, destination Store) error {
	blocks := make([]AssemblyBlock, 0, len(overlay.blocks))
	for _, block := range overlay.blocks {
		blocks = append(blocks, block)
	}
	sort.Slice(blocks, func(left, right int) bool {
		return bytes.Compare(blocks[left].CID.Bytes(), blocks[right].CID.Bytes()) < 0
	})
	for _, block := range blocks {
		if err := destination.Put(ctx, block.CID, block.Data); err != nil {
			return err
		}
	}
	return nil
}
