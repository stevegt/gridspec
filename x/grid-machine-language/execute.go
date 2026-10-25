package gridmachine

import (
	"context"
	"fmt"
	"math"

	"github.com/ipfs/go-cid"
)

// Step executes exactly one portable opcode module.
func (machine *Machine) Step(ctx context.Context, request StepRequest) (Outcome, error) {
	if machine == nil || machine.store == nil {
		return Outcome{}, machineError(ErrorInvalidProgram, cid.Undef, "loaded machine is required")
	}
	if !request.RunContext.Defined() || !request.TransitionContext.Defined() || !request.PC.Defined() || !request.State.Defined() || !request.Budget.Defined() {
		return Outcome{}, machineError(ErrorInvalidProgram, request.PC, "run context, transition context, PC, state, and budget are required")
	}
	if _, err := readExact(ctx, machine.store, request.RunContext); err != nil {
		return Outcome{}, err
	}
	if _, err := readExact(ctx, machine.store, request.TransitionContext); err != nil {
		return Outcome{}, err
	}
	event, ok := machine.events[request.PC.String()]
	if !ok {
		return Outcome{}, machineError(ErrorInvalidProgram, request.PC, "PC is outside the selected program")
	}
	state, err := getState(ctx, machine.store, machine.protocols, request.State)
	if err != nil {
		return Outcome{}, err
	}
	remaining, err := getBudget(ctx, machine.store, machine.protocols, request.Budget)
	if err != nil {
		return Outcome{}, err
	}
	module := machine.modules[event.Opcode.String()]
	requiredFuel, err := instructionFuel(module, event, state)
	if err != nil {
		return Outcome{}, machineError(ErrorInvalidProgram, event.CID, "compute fuel: %v", err)
	}
	if remaining < requiredFuel {
		continuationCID, err := putContinuation(ctx, machine.store, machine.protocols, continuation{
			Descriptor: machine.descriptorCID, RunContext: request.RunContext,
			TransitionContext: request.TransitionContext,
			ResumePC:          request.PC, State: request.State,
		})
		if err != nil {
			return Outcome{}, err
		}
		receiptCID, err := putBudgetReceipt(ctx, machine.store, machine.protocols, machine.descriptorCID, request.PC, request.State, requiredFuel, remaining)
		if err != nil {
			return Outcome{}, err
		}
		return Outcome{
			Kind: OutcomeExhausted, State: request.State, Budget: request.Budget,
			Continuation: continuationCID, Receipt: receiptCID,
		}, nil
	}
	nextBudget, err := putBudget(ctx, machine.store, machine.protocols, remaining-requiredFuel)
	if err != nil {
		return Outcome{}, err
	}
	next := machine.successors[event.CID.String()]
	working := copyStateForStep(state)

	switch module.Body.Operation {
	case "push-operand":
		output := cloneValue(event.Operands[module.Body.Operand])
		working.Stack = append(working.Stack, output)
		return machine.finish(ctx, next, working, output, nextBudget)

	case "add-i64":
		if len(working.Stack) < 2 {
			return machine.trap(ctx, request.State, nextBudget, "stack-underflow", "add requires two stack values")
		}
		left := working.Stack[len(working.Stack)-2]
		right := working.Stack[len(working.Stack)-1]
		if left.Kind != ValueInt || right.Kind != ValueInt {
			return machine.trap(ctx, request.State, nextBudget, "type-error", "add requires two int64 values")
		}
		if (right.Int > 0 && left.Int > math.MaxInt64-right.Int) || (right.Int < 0 && left.Int < math.MinInt64-right.Int) {
			return machine.trap(ctx, request.State, nextBudget, "integer-overflow", "add exceeds int64 range")
		}
		output := Int(left.Int + right.Int)
		working.Stack = append(working.Stack[:len(working.Stack)-2], output)
		return machine.finish(ctx, next, working, output, nextBudget)

	case "branch-if-label":
		if len(working.Stack) < 1 {
			return machine.trap(ctx, request.State, nextBudget, "stack-underflow", "branch requires one stack value")
		}
		condition := working.Stack[len(working.Stack)-1]
		if condition.Kind != ValueBool {
			return machine.trap(ctx, request.State, nextBudget, "type-error", "branch requires a boolean")
		}
		working.Stack = working.Stack[:len(working.Stack)-1]
		if condition.Bool {
			next = machine.control[event.Operands[module.Body.Operand].Text]
		}
		return machine.finish(ctx, next, working, condition, nextBudget)

	case "state-put":
		if len(working.Stack) < 1 {
			return machine.trap(ctx, request.State, nextBudget, "stack-underflow", "state-put requires one stack value")
		}
		output := cloneValue(working.Stack[len(working.Stack)-1])
		working.Stack = working.Stack[:len(working.Stack)-1]
		if working.Data == nil {
			working.Data = make(map[string]Value)
		}
		working.Data[event.Operands[module.Body.Operand].Text] = cloneValue(output)
		return machine.finish(ctx, next, working, output, nextBudget)

	case "await-effect":
		if len(working.Stack) < 1 {
			return machine.trap(ctx, request.State, nextBudget, "stack-underflow", "effect request requires one payload value")
		}
		payload := cloneValue(working.Stack[len(working.Stack)-1])
		working.Stack = working.Stack[:len(working.Stack)-1]
		stateCID, err := putState(ctx, machine.store, machine.protocols, working)
		if err != nil {
			return Outcome{}, err
		}
		payloadCID, err := putValueForProfile(ctx, machine.store, machine.protocols, payload)
		if err != nil {
			return Outcome{}, err
		}
		requestCID, err := putEffectRequest(ctx, machine.store, machine.protocols, effectRequest{
			RunContext: request.RunContext, TransitionContext: request.TransitionContext,
			Descriptor: machine.descriptorCID, PC: event.CID,
			Kind:    event.Operands[module.Body.Operand].Text,
			Payload: payloadCID,
		})
		if err != nil {
			return Outcome{}, err
		}
		continuationCID, err := putContinuation(ctx, machine.store, machine.protocols, continuation{
			Descriptor: machine.descriptorCID, RunContext: request.RunContext,
			TransitionContext: request.TransitionContext,
			ResumePC:          next, State: stateCID, Pending: requestCID,
		})
		if err != nil {
			return Outcome{}, err
		}
		return Outcome{
			Kind: OutcomeAwait, State: stateCID, Budget: nextBudget,
			EffectRequest: requestCID, Continuation: continuationCID,
		}, nil

	default:
		if isV1Profile(machine.protocols.Profile) {
			return machine.executeV1(ctx, request.State, event, module, next, working, nextBudget)
		}
		return Outcome{}, machineError(ErrorUnsupportedOpcode, event.Opcode, "unsupported AST operation %q", module.Body.Operation)
	}
}

// Resume continues either an exhausted instruction or an effect suspension.
// Effect resumption consumes a recorded observation and never invokes an
// external handler.
func (machine *Machine) Resume(ctx context.Context, request ResumeRequest) (Outcome, error) {
	if machine == nil || machine.store == nil {
		return Outcome{}, machineError(ErrorInvalidProgram, cid.Undef, "loaded machine is required")
	}
	if !request.RunContext.Defined() || !request.Continuation.Defined() || !request.Budget.Defined() {
		return Outcome{}, machineError(ErrorInvalidObservation, request.Continuation, "run context, continuation, and budget are required")
	}
	if _, err := readExact(ctx, machine.store, request.RunContext); err != nil {
		return Outcome{}, err
	}
	value, err := getContinuation(ctx, machine.store, machine.protocols, request.Continuation)
	if err != nil {
		return Outcome{}, err
	}
	if !value.Descriptor.Equals(machine.descriptorCID) || !value.RunContext.Equals(request.RunContext) {
		return Outcome{}, machineError(ErrorInvalidObservation, request.Continuation, "continuation belongs to another program or run")
	}
	if _, err := getBudget(ctx, machine.store, machine.protocols, request.Budget); err != nil {
		return Outcome{}, err
	}
	if _, err := readExact(ctx, machine.store, value.TransitionContext); err != nil {
		return Outcome{}, err
	}
	if !value.Pending.Defined() {
		if request.Observation.Defined() || !value.ResumePC.Defined() {
			return Outcome{}, machineError(ErrorInvalidObservation, request.Continuation, "exhausted continuation cannot consume an observation")
		}
		return machine.Step(ctx, StepRequest{
			RunContext: request.RunContext, TransitionContext: value.TransitionContext,
			PC: value.ResumePC, State: value.State, Budget: request.Budget,
		})
	}
	if !request.Observation.Defined() {
		return Outcome{}, machineError(ErrorInvalidObservation, request.Continuation, "effect continuation requires an observation")
	}
	effect, err := getEffectRequest(ctx, machine.store, machine.protocols, value.Pending)
	if err != nil {
		return Outcome{}, err
	}
	if !effect.RunContext.Equals(request.RunContext) || !effect.TransitionContext.Equals(value.TransitionContext) || !effect.Descriptor.Equals(machine.descriptorCID) {
		return Outcome{}, machineError(ErrorInvalidObservation, request.Continuation, "pending request belongs to another program or run")
	}
	event, ok := machine.events[effect.PC.String()]
	if !ok || machine.modules[event.Opcode.String()].Body.Operation != "await-effect" {
		return Outcome{}, machineError(ErrorInvalidObservation, value.Pending, "pending request does not identify an effect instruction")
	}
	observation, err := getObservation(ctx, machine.store, machine.protocols, request.Observation)
	if err != nil {
		return Outcome{}, err
	}
	if !observation.Request.Equals(value.Pending) {
		return Outcome{}, machineError(ErrorInvalidObservation, request.Observation, "observation names another request")
	}
	result, err := getValueForProfile(ctx, machine.store, machine.protocols, observation.Result)
	if err != nil {
		return Outcome{}, err
	}
	state, err := getState(ctx, machine.store, machine.protocols, value.State)
	if err != nil {
		return Outcome{}, err
	}
	state.Stack = append(state.Stack, cloneValue(result))
	stateCID, err := putState(ctx, machine.store, machine.protocols, state)
	if err != nil {
		return Outcome{}, err
	}
	if value.ResumePC.Defined() {
		if _, ok := machine.events[value.ResumePC.String()]; !ok {
			return Outcome{}, machineError(ErrorInvalidObservation, request.Continuation, "resume PC is outside the selected program")
		}
		return Outcome{
			Kind: OutcomeContinue, NextPC: value.ResumePC, State: stateCID,
			Output: observation.Result, Budget: request.Budget,
		}, nil
	}
	return Outcome{
		Kind: OutcomeHalt, State: stateCID, Output: observation.Result,
		Budget: request.Budget,
	}, nil
}

func (machine *Machine) finish(ctx context.Context, next cid.Cid, state State, output Value, budget cid.Cid) (Outcome, error) {
	stateCID, err := putState(ctx, machine.store, machine.protocols, state)
	if err != nil {
		return Outcome{}, err
	}
	outputCID, err := putValueForProfile(ctx, machine.store, machine.protocols, output)
	if err != nil {
		return Outcome{}, err
	}
	if next.Defined() {
		return Outcome{Kind: OutcomeContinue, NextPC: next, State: stateCID, Output: outputCID, Budget: budget}, nil
	}
	return Outcome{Kind: OutcomeHalt, State: stateCID, Output: outputCID, Budget: budget}, nil
}

func (machine *Machine) trap(ctx context.Context, state, budget cid.Cid, code, message string) (Outcome, error) {
	diagnostic, err := putDiagnostic(ctx, machine.store, machine.protocols, code, message)
	if err != nil {
		return Outcome{}, fmt.Errorf("materialize trap: %w", err)
	}
	return Outcome{Kind: OutcomeTrap, State: state, Budget: budget, Diagnostic: diagnostic}, nil
}
