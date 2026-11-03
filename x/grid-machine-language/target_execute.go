package gridmachine

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"

	"github.com/ipfs/go-cid"
)

type targetSegmentExecutor interface {
	targetArtifact() TargetArtifact
	runSegment(context.Context, *ISAMachine, ISAStepRequest) (ISAOutcome, error)
	resume(context.Context, *ISAMachine, ISAResumeRequest) (ISAOutcome, error)
}

// targetExecutor is the in-process host adapter used by the durability tests.
// It executes the same deterministic lowered role plan that is rendered into
// target source; deployed targets execute the generated source instead.
type targetExecutor struct {
	artifact     TargetArtifact
	instructions map[string]targetRoleInstruction
}

func (executor *targetExecutor) targetArtifact() TargetArtifact { return executor.artifact }

func loadTargetExecutor(ctx context.Context, store Store, machine *ISAMachine, artifactCID cid.Cid) (*targetExecutor, error) {
	artifact, err := LoadTargetArtifact(ctx, store, artifactCID)
	if err != nil {
		return nil, err
	}
	if !artifact.Program.Equals(machine.descriptorCID) || !artifact.ISA.Equals(machine.descriptor.ISA) {
		return nil, machineError(ErrorInvalidProgram, artifactCID, "target artifact belongs to another program or ISA")
	}
	plan, _, err := buildTargetRoleProgram(ctx, store, machine, TargetBuildRequest{
		Program: artifact.Program, Role: artifact.Role, Backend: artifact.Backend, Target: artifact.Target,
	})
	if err != nil {
		return nil, err
	}
	instructions := make(map[string]targetRoleInstruction, len(plan.Instructions))
	for _, instruction := range plan.Instructions {
		if _, duplicate := instructions[instruction.PC]; duplicate {
			return nil, machineError(ErrorUnsupportedObject, artifactCID, "target projection contains duplicate program counter")
		}
		instructions[instruction.PC] = instruction
	}
	return &targetExecutor{artifact: artifact, instructions: instructions}, nil
}

func (executor *targetExecutor) step(ctx context.Context, machine *ISAMachine, request ISAStepRequest) (ISAOutcome, error) {
	prepared, err := machine.prepareISAStep(ctx, request)
	if err != nil {
		return ISAOutcome{}, err
	}
	if !prepared.request.Role.Equals(executor.artifact.Role) {
		return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "target artifact belongs to another role")
	}
	instruction, ok := executor.instructions[request.PC.String()]
	if !ok {
		return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "program counter is outside the target role projection")
	}
	if instruction.Opcode != prepared.opcode.CID.String() || instruction.Executable != prepared.opcode.Executable.String() {
		return ISAOutcome{}, machineError(ErrorUnsupportedObject, executor.artifact.CID, "target instruction differs from the accepted program")
	}
	state, err := reduceTargetInstruction(prepared.state, instruction, prepared.limits)
	if err != nil {
		return ISAOutcome{}, machineError(ErrorUnsupportedOpcode, prepared.opcode.CID, "target opcode %q: %v", prepared.opcode.Name, err)
	}
	return machine.finishISAStep(ctx, prepared, state)
}

func (executor *targetExecutor) runSegment(ctx context.Context, machine *ISAMachine, request ISAStepRequest) (ISAOutcome, error) {
	limits := normalizeISALimits(request.Limits)
	for step := uint64(0); step < limits.MaxSegmentSteps; step++ {
		request.Limits = limits
		outcome, err := executor.step(ctx, machine, request)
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

func (executor *targetExecutor) resume(ctx context.Context, machine *ISAMachine, request ISAResumeRequest) (ISAOutcome, error) {
	return machine.resumeISAProgramWith(ctx, request, func(ctx context.Context, step ISAStepRequest) (ISAOutcome, error) {
		return executor.runSegment(ctx, machine, step)
	})
}

func reduceTargetInstruction(input State, instruction targetRoleInstruction, limits ISALimits) (State, error) {
	state := cloneState(input)
	remaining := limits.MaxOpcodeFuel
	cursor := 0
	for steps := uint64(0); ; steps++ {
		if cursor == len(instruction.Microcode) {
			return state, nil
		}
		if cursor < 0 || cursor > len(instruction.Microcode) {
			return State{}, fmt.Errorf("control target is outside opcode")
		}
		if steps >= limits.MaxOpcodeSteps {
			return State{}, fmt.Errorf("local opcode step bound exhausted")
		}
		operation := instruction.Microcode[cursor]
		operands, err := targetValuesToValues(operation.Operands)
		if err != nil {
			return State{}, err
		}
		required := operation.Fuel
		if isVariableOperation(operation.Operation) {
			for _, value := range operands {
				required = saturatingAdd(required, valueWeight(value))
			}
			for _, value := range state.Stack {
				required = saturatingAdd(required, valueWeight(value))
			}
		}
		if remaining < required {
			return State{}, fmt.Errorf("local opcode fuel bound exhausted")
		}
		remaining -= required
		next := cursor + 1
		switch operation.Operation {
		case "push-operand":
			if len(operands) != 1 {
				return State{}, fmt.Errorf("push-operand requires one operand")
			}
			state.Stack = append(state.Stack, cloneValue(operands[0]))
		case "stack-drop":
			if len(state.Stack) == 0 {
				return State{}, fmt.Errorf("stack-underflow")
			}
			state.Stack = state.Stack[:len(state.Stack)-1]
		case "state-get":
			if len(operands) != 1 || operands[0].Kind != ValueText {
				return State{}, fmt.Errorf("state-get requires one text operand")
			}
			value, found := state.Data[operands[0].Text]
			if !found {
				return State{}, fmt.Errorf("missing-binding")
			}
			state.Stack = append(state.Stack, cloneValue(value))
		case "state-put":
			if len(operands) != 1 || operands[0].Kind != ValueText || len(state.Stack) == 0 {
				return State{}, fmt.Errorf("state-put requires a text operand and one stack value")
			}
			value := state.Stack[len(state.Stack)-1]
			state.Stack = state.Stack[:len(state.Stack)-1]
			state.Data[operands[0].Text] = cloneValue(value)
		case "value-equal", "value-compare":
			if len(state.Stack) < 2 {
				return State{}, fmt.Errorf("stack-underflow")
			}
			right := state.Stack[len(state.Stack)-1]
			left := state.Stack[len(state.Stack)-2]
			state.Stack = state.Stack[:len(state.Stack)-2]
			comparison, valid := compareValues(left, right)
			if !valid {
				return State{}, fmt.Errorf("type-error")
			}
			if operation.Operation == "value-equal" {
				state.Stack = append(state.Stack, Bool(comparison == 0))
			} else {
				state.Stack = append(state.Stack, Int(int64(comparison)))
			}
		case "bool-and":
			if len(state.Stack) < 2 {
				return State{}, fmt.Errorf("stack-underflow")
			}
			right := state.Stack[len(state.Stack)-1]
			left := state.Stack[len(state.Stack)-2]
			state.Stack = state.Stack[:len(state.Stack)-2]
			if left.Kind != ValueBool || right.Kind != ValueBool {
				return State{}, fmt.Errorf("type-error")
			}
			state.Stack = append(state.Stack, Bool(left.Bool && right.Bool))
		case "branch-if-label":
			if len(state.Stack) == 0 {
				return State{}, fmt.Errorf("stack-underflow")
			}
			condition := state.Stack[len(state.Stack)-1]
			state.Stack = state.Stack[:len(state.Stack)-1]
			if condition.Kind != ValueBool {
				return State{}, fmt.Errorf("type-error")
			}
			if condition.Bool {
				next = operation.Target
			}
		case "jump-label":
			next = operation.Target
		default:
			return State{}, fmt.Errorf("unsupported operation %q", operation.Operation)
		}
		cursor = next
	}
}

func targetValuesToValues(values []targetValue) ([]Value, error) {
	result := make([]Value, len(values))
	for index, value := range values {
		converted, err := targetValueToValue(value)
		if err != nil {
			return nil, err
		}
		result[index] = converted
	}
	return result, nil
}

func targetValueToValue(value targetValue) (Value, error) {
	switch ValueKind(value.Kind) {
	case ValueNull:
		return Null(), nil
	case ValueBool:
		return Bool(value.Bool), nil
	case ValueInt:
		parsed, err := strconv.ParseInt(value.Int, 10, 64)
		if err != nil {
			return Value{}, fmt.Errorf("invalid int64 target literal: %w", err)
		}
		return Int(parsed), nil
	case ValueText:
		return Text(value.Text), nil
	case ValueBytes:
		decoded, err := base64.RawStdEncoding.DecodeString(value.Bytes)
		if err != nil {
			return Value{}, fmt.Errorf("invalid byte target literal: %w", err)
		}
		return Bytes(decoded), nil
	case ValueCID:
		parsed, err := cid.Parse(value.CID)
		if err != nil {
			return Value{}, fmt.Errorf("invalid CID target literal: %w", err)
		}
		return Link(parsed), nil
	case ValueList:
		values, err := targetValuesToValues(value.List)
		if err != nil {
			return Value{}, err
		}
		return List(values...), nil
	default:
		return Value{}, fmt.Errorf("invalid target literal kind %q", value.Kind)
	}
}
