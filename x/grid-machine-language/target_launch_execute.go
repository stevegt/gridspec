package gridmachine

import (
	"context"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/x/grid-machine-language/targetwire"
)

// TargetReducer invokes one generated role implementation. Implementations
// may use a child process, browser, WebAssembly runtime, or device adapter,
// but receive and return only the deterministic target step message.
type TargetReducer interface {
	ReduceTarget(context.Context, targetwire.Request) (targetwire.Result, error)
}

type launchedTargetExecutor struct {
	artifact TargetArtifact
	reducer  TargetReducer
	step     string
}

func loadLaunchedTargetExecutor(ctx context.Context, store Store, machine *ISAMachine, artifactCID cid.Cid, reducer TargetReducer) (*launchedTargetExecutor, error) {
	if reducer == nil {
		return nil, fmt.Errorf("target reducer is required")
	}
	artifact, err := LoadTargetArtifact(ctx, store, artifactCID)
	if err != nil {
		return nil, err
	}
	if !artifact.Program.Equals(machine.descriptorCID) || !artifact.ISA.Equals(machine.descriptor.ISA) {
		return nil, machineError(ErrorInvalidProgram, artifactCID, "target artifact belongs to another program or ISA")
	}
	builtins, err := TargetCIDs()
	if err != nil {
		return nil, err
	}
	return &launchedTargetExecutor{artifact: artifact, reducer: reducer, step: builtins.Step.String()}, nil
}

func (executor *launchedTargetExecutor) targetArtifact() TargetArtifact { return executor.artifact }

func (executor *launchedTargetExecutor) stepOnce(ctx context.Context, machine *ISAMachine, request ISAStepRequest) (ISAOutcome, error) {
	prepared, err := machine.prepareISAStep(ctx, request)
	if err != nil {
		return ISAOutcome{}, err
	}
	if !prepared.request.Role.Equals(executor.artifact.Role) {
		return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "target artifact belongs to another role")
	}
	if !TargetArtifactAcceptsPC(executor.artifact, request.PC) {
		return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "program counter is outside the target role projection")
	}
	if len(prepared.state.Frames) != 0 {
		return ISAOutcome{}, machineError(ErrorUnsupportedOpcode, request.PC, "target step v0 does not admit call frames")
	}
	wireInput := cloneState(prepared.state)
	delete(wireInput.Data, isaOperandsKey)
	wireState, err := stateToTargetWire(wireInput)
	if err != nil {
		return ISAOutcome{}, machineError(ErrorInvalidState, request.State, "encode target state: %v", err)
	}
	result, err := executor.reducer.ReduceTarget(ctx, targetwire.Request{
		Protocol: executor.step, Program: executor.artifact.Program.String(), ISA: executor.artifact.ISA.String(),
		Role: executor.artifact.Role.String(), Target: executor.artifact.Target.String(), PC: request.PC.String(),
		Limits: limitsToTargetWire(prepared.limits), State: wireState,
	})
	if err != nil {
		return ISAOutcome{}, fmt.Errorf("launch generated target: %w", err)
	}
	if result.Protocol != executor.step || result.Program != executor.artifact.Program.String() ||
		result.ISA != executor.artifact.ISA.String() || result.Role != executor.artifact.Role.String() ||
		result.Target != executor.artifact.Target.String() {
		return ISAOutcome{}, machineError(ErrorUnsupportedObject, executor.artifact.CID, "launched target returned different protocol, program, ISA, role, or target identity")
	}
	switch result.Status {
	case targetwire.StatusWrongRole:
		return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "launched target rejected program counter for this role")
	case targetwire.StatusTrap:
		return ISAOutcome{}, machineError(ErrorUnsupportedOpcode, prepared.opcode.CID, "launched target trapped: %s", result.Code)
	case targetwire.StatusLimit:
		return ISAOutcome{}, machineError(ErrorInvalidBudget, request.PC, "launched target exceeded local limit: %s", result.Code)
	case targetwire.StatusLauncherError:
		return ISAOutcome{}, fmt.Errorf("generated target launcher failed: %s", result.Code)
	case targetwire.StatusOK:
	default:
		return ISAOutcome{}, fmt.Errorf("generated target returned unknown status %q", result.Status)
	}
	opcodeState, err := stateFromTargetWire(result.State)
	if err != nil {
		return ISAOutcome{}, machineError(ErrorInvalidState, request.State, "decode target state: %v", err)
	}
	for _, key := range []string{
		isaActionKey, isaNextKey, isaRoleKey, isaSideEffectKey, isaPayloadKey,
		isaResultKey, isaOperandsKey, isaReplyStatusKey, isaReplyPayloadKey, isaReplyValueKey,
	} {
		if _, exists := opcodeState.Data[key]; exists {
			return ISAOutcome{}, machineError(ErrorInvalidState, request.State, "launched target returned reserved state binding %q", key)
		}
	}
	opcodeState.Frames = cloneState(prepared.state).Frames
	for key, value := range map[string]targetwire.Value{
		isaActionKey: result.Action, isaNextKey: result.Next, isaRoleKey: result.RoleValue,
		isaSideEffectKey: result.SideEffect, isaPayloadKey: result.Payload, isaResultKey: result.Result,
	} {
		if value.Kind == "null" {
			continue
		}
		converted, err := valueFromTargetWire(value)
		if err != nil {
			return ISAOutcome{}, machineError(ErrorInvalidState, request.State, "decode target result %s: %v", key, err)
		}
		opcodeState.Data[key] = converted
	}
	return machine.finishISAStep(ctx, prepared, opcodeState)
}

func (executor *launchedTargetExecutor) runSegment(ctx context.Context, machine *ISAMachine, request ISAStepRequest) (ISAOutcome, error) {
	limits := normalizeISALimits(request.Limits)
	for step := uint64(0); step < limits.MaxSegmentSteps; step++ {
		request.Limits = limits
		outcome, err := executor.stepOnce(ctx, machine, request)
		if err != nil {
			return ISAOutcome{}, err
		}
		if outcome.Kind != ISAActionContinue {
			return outcome, nil
		}
		request.PC, request.State = outcome.NextPC, outcome.State
	}
	return ISAOutcome{}, machineError(ErrorInvalidBudget, request.PC, "local ISA step bound exhausted")
}

func (executor *launchedTargetExecutor) resume(ctx context.Context, machine *ISAMachine, request ISAResumeRequest) (ISAOutcome, error) {
	return machine.resumeISAProgramWith(ctx, request, func(ctx context.Context, step ISAStepRequest) (ISAOutcome, error) {
		return executor.runSegment(ctx, machine, step)
	})
}

func limitsToTargetWire(limits ISALimits) targetwire.Limits {
	return targetwire.Limits{
		MaxOpcodeFuel: limits.MaxOpcodeFuel, MaxOpcodeSteps: limits.MaxOpcodeSteps,
		MaxSegmentSteps: limits.MaxSegmentSteps, MaxInputBytes: limits.MaxInputBytes,
		MaxStateBytes: limits.MaxStateBytes, MaxOutputBytes: limits.MaxOutputBytes,
	}
}

func stateToTargetWire(state State) (targetwire.State, error) {
	data := make(map[string]targetwire.Value, len(state.Data))
	for key, value := range state.Data {
		converted, err := valueToTargetWire(value)
		if err != nil {
			return targetwire.State{}, err
		}
		data[key] = converted
	}
	stack := make([]targetwire.Value, len(state.Stack))
	for index, value := range state.Stack {
		converted, err := valueToTargetWire(value)
		if err != nil {
			return targetwire.State{}, err
		}
		stack[index] = converted
	}
	return targetwire.State{Data: data, Stack: stack}, nil
}

func stateFromTargetWire(state targetwire.State) (State, error) {
	data := make(map[string]Value, len(state.Data))
	for key, value := range state.Data {
		converted, err := valueFromTargetWire(value)
		if err != nil {
			return State{}, err
		}
		data[key] = converted
	}
	stack := make([]Value, len(state.Stack))
	for index, value := range state.Stack {
		converted, err := valueFromTargetWire(value)
		if err != nil {
			return State{}, err
		}
		stack[index] = converted
	}
	return State{Data: data, Stack: stack}, nil
}

func valueToTargetWire(value Value) (targetwire.Value, error) {
	result := targetwire.Value{Kind: string(value.Kind), Bool: value.Bool, Int: value.Int, Text: value.Text, Bytes: append([]byte(nil), value.Bytes...)}
	if value.CID.Defined() {
		result.CID = value.CID.String()
	}
	result.List = make([]targetwire.Value, len(value.List))
	for index, item := range value.List {
		converted, err := valueToTargetWire(item)
		if err != nil {
			return targetwire.Value{}, err
		}
		result.List[index] = converted
	}
	switch value.Kind {
	case ValueNull, ValueBool, ValueInt, ValueText, ValueBytes, ValueList:
	case ValueCID:
		if !value.CID.Defined() {
			return targetwire.Value{}, fmt.Errorf("undefined CID value")
		}
	default:
		return targetwire.Value{}, fmt.Errorf("unsupported value kind %q", value.Kind)
	}
	return result, nil
}

func valueFromTargetWire(value targetwire.Value) (Value, error) {
	switch ValueKind(value.Kind) {
	case ValueNull:
		return Null(), nil
	case ValueBool:
		return Bool(value.Bool), nil
	case ValueInt:
		return Int(value.Int), nil
	case ValueText:
		return Text(value.Text), nil
	case ValueBytes:
		return Bytes(value.Bytes), nil
	case ValueCID:
		parsed, err := cid.Parse(value.CID)
		if err != nil {
			return Value{}, fmt.Errorf("invalid CID %q: %w", value.CID, err)
		}
		return Link(parsed), nil
	case ValueList:
		items := make([]Value, len(value.List))
		for index, item := range value.List {
			converted, err := valueFromTargetWire(item)
			if err != nil {
				return Value{}, err
			}
			items[index] = converted
		}
		return List(items...), nil
	default:
		return Value{}, fmt.Errorf("unsupported value kind %q", value.Kind)
	}
}
