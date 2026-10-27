package gridmachine

import (
	"context"
	"fmt"
	"strings"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

func normalizeISALimits(limits ISALimits) ISALimits {
	defaults := DefaultISALimits()
	if limits.MaxOpcodeFuel == 0 {
		limits.MaxOpcodeFuel = defaults.MaxOpcodeFuel
	}
	if limits.MaxOpcodeSteps == 0 {
		limits.MaxOpcodeSteps = defaults.MaxOpcodeSteps
	}
	if limits.MaxSegmentSteps == 0 {
		limits.MaxSegmentSteps = defaults.MaxSegmentSteps
	}
	if limits.MaxInputBytes == 0 {
		limits.MaxInputBytes = defaults.MaxInputBytes
	}
	if limits.MaxStateBytes == 0 {
		limits.MaxStateBytes = defaults.MaxStateBytes
	}
	if limits.MaxOutputBytes == 0 {
		limits.MaxOutputBytes = defaults.MaxOutputBytes
	}
	return limits
}

// StepISAProgram executes one runnable opcode program and validates its
// standard action with the portable ISA coordinator.
func (machine *ISAMachine) StepISAProgram(ctx context.Context, request ISAStepRequest) (ISAOutcome, error) {
	if machine == nil || !request.Run.Defined() || !request.PC.Defined() || !request.State.Defined() || !request.Role.Defined() {
		return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "run, PC, state, and role are required")
	}
	limits := normalizeISALimits(request.Limits)
	if !request.Transition.Defined() {
		request.Transition = request.Run
	}
	runContext, err := loadISARunContext(ctx, machine.store, request.Run)
	if err != nil {
		return ISAOutcome{}, err
	}
	if !runContext.Program.Equals(machine.descriptorCID) {
		return ISAOutcome{}, machineError(ErrorInvalidProgram, request.Run, "run belongs to another program")
	}
	if _, ok := runContext.agentFor(request.Role); !ok || !containsCID(machine.descriptor.Roles, request.Role) {
		return ISAOutcome{}, machineError(ErrorInvalidProgram, request.Role, "role is not bound for this run")
	}
	instruction, ok := machine.instructions[request.PC.KeyString()]
	if !ok {
		return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "PC is outside the program")
	}
	opcode := machine.opcodes[instruction.Opcode.KeyString()]
	if opcode.Role.Defined() && !opcode.Role.Equals(request.Role) {
		return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "opcode requires another role")
	}
	stateBytes, err := readExact(ctx, machine.store, request.State)
	if err != nil {
		return ISAOutcome{}, err
	}
	if uint64(len(stateBytes)) > limits.MaxInputBytes {
		return ISAOutcome{}, machineError(ErrorInvalidState, request.State, "state exceeds local input bound")
	}
	state, err := getState(ctx, machine.store, machine.kernel.Protocols, request.State)
	if err != nil {
		return ISAOutcome{}, err
	}
	state = cloneState(state)
	clearISAOutputBindings(state.Data)
	if state.Data == nil {
		state.Data = make(map[string]Value)
	}
	state.Data[isaOperandsKey] = List(instruction.Operands...)
	opcodeRun, err := Run(ctx, machine.store, RunRequest{
		Descriptor: opcode.Executable, Initial: state,
		Fuel: limits.MaxOpcodeFuel, MaxSteps: limits.MaxOpcodeSteps,
	})
	if err != nil {
		return ISAOutcome{}, fmt.Errorf("run opcode %q: %w", opcode.Name, err)
	}
	if opcodeRun.Outcome.Kind != OutcomeHalt {
		return ISAOutcome{}, machineError(ErrorUnsupportedOpcode, opcode.CID, "opcode executable ended with %s", opcodeRun.Outcome.Kind)
	}
	actionValue, ok := opcodeRun.State.Data[isaActionKey]
	if !ok || actionValue.Kind != ValueText {
		return ISAOutcome{}, machineError(ErrorUnsupportedOpcode, opcode.CID, "opcode did not return grid.action")
	}
	coordinatorRun, err := Run(ctx, machine.store, RunRequest{
		Descriptor: machine.descriptor.ISA, Initial: opcodeRun.State,
		Fuel: limits.MaxOpcodeFuel, MaxSteps: limits.MaxOpcodeSteps,
	})
	if err != nil {
		return ISAOutcome{}, fmt.Errorf("validate ISA action: %w", err)
	}
	if coordinatorRun.Outcome.Kind != OutcomeHalt {
		return ISAOutcome{}, machineError(ErrorUnsupportedOpcode, opcode.CID, "ISA rejected action %q", actionValue.Text)
	}
	action := ISAActionKind(actionValue.Text)
	next, err := machine.nextPC(request.PC, opcodeRun.State.Data)
	if err != nil {
		return ISAOutcome{}, err
	}
	cleanState := cloneState(opcodeRun.State)
	clearISAControlBindings(cleanState.Data)
	encodedState, err := putStateCanonical(ctx, machine.store, machine.kernel.Protocols, cleanState)
	if err != nil {
		return ISAOutcome{}, err
	}
	encodedStateBytes, err := readExact(ctx, machine.store, encodedState)
	if err != nil {
		return ISAOutcome{}, err
	}
	if uint64(len(encodedStateBytes)) > limits.MaxStateBytes {
		return ISAOutcome{}, machineError(ErrorInvalidState, encodedState, "state exceeds local output bound")
	}
	outcome := ISAOutcome{Kind: action, PC: request.PC, NextPC: next, State: encodedState}
	switch action {
	case ISAActionContinue:
		if !next.Defined() {
			return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "continue has no successor")
		}
	case ISAActionRequest:
		protocolCID, err := cidBinding(opcodeRun.State.Data, isaSideEffectKey)
		if err != nil || !containsCID(machine.descriptor.SideEffects, protocolCID) {
			return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "request uses undeclared side-effect protocol")
		}
		payload, err := cidBinding(opcodeRun.State.Data, isaPayloadKey)
		if err != nil {
			return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "request has no payload")
		}
		if _, err := readExact(ctx, machine.store, payload); err != nil {
			return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "request payload is unavailable: %v", err)
		}
		if !next.Defined() {
			return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "request has no resume PC")
		}
		continuation, err := putISAContinuation(ctx, machine.store, machine.protocols, isaContinuation{
			Program: machine.descriptorCID, Run: request.Run, Transition: request.Transition,
			ResumePC: next, State: encodedState,
		})
		if err != nil {
			return ISAOutcome{}, err
		}
		effect, err := LoadSideEffectProtocol(ctx, machine.store, protocolCID)
		if err != nil {
			return ISAOutcome{}, err
		}
		message, err := putSideEffectRequest(ctx, machine.store, effect, sideEffectRequestMessage{
			Protocol: protocolCID, Program: machine.descriptorCID, Run: request.Run,
			Transition: request.Transition, Instruction: request.PC, Payload: payload,
			Continuation: continuation,
		})
		if err != nil {
			return ISAOutcome{}, err
		}
		outcome.Continuation, outcome.Message = continuation, message
		outcome.Protocol, outcome.Payload = protocolCID, payload
	case ISAActionHandoff:
		role, err := cidBinding(opcodeRun.State.Data, isaRoleKey)
		if err != nil || !containsCID(machine.descriptor.Roles, role) {
			return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "handoff uses undeclared role")
		}
		if _, ok := runContext.agentFor(role); !ok {
			return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "handoff role is unbound")
		}
		if !next.Defined() {
			return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "handoff has no resume PC")
		}
		continuation, err := putISAContinuation(ctx, machine.store, machine.protocols, isaContinuation{
			Program: machine.descriptorCID, Run: request.Run, Transition: request.Transition,
			ResumePC: next, State: encodedState,
		})
		if err != nil {
			return ISAOutcome{}, err
		}
		outcome.Continuation, outcome.Role = continuation, role
	case ISAActionHalt:
		if result, err := cidBinding(opcodeRun.State.Data, isaResultKey); err == nil {
			if _, err := readExact(ctx, machine.store, result); err != nil {
				return ISAOutcome{}, machineError(ErrorInvalidProgram, request.PC, "halt result is unavailable: %v", err)
			}
			outcome.Result = result
		} else {
			outcome.Result = encodedState
		}
	default:
		return ISAOutcome{}, machineError(ErrorUnsupportedOpcode, opcode.CID, "unsupported action %q", action)
	}
	outputBytes := uint64(len(encodedStateBytes))
	if outputBytes > limits.MaxOutputBytes {
		return ISAOutcome{}, machineError(ErrorInvalidBudget, request.PC, "state and returned messages exceed local output bound")
	}
	for _, blockCID := range []cid.Cid{outcome.Continuation, outcome.Message} {
		if !blockCID.Defined() {
			continue
		}
		data, err := readExact(ctx, machine.store, blockCID)
		if err != nil {
			return ISAOutcome{}, err
		}
		if uint64(len(data)) > limits.MaxOutputBytes-outputBytes {
			return ISAOutcome{}, machineError(ErrorInvalidBudget, request.PC, "state and returned messages exceed local output bound")
		}
		outputBytes += uint64(len(data))
	}
	return outcome, nil
}

func (machine *ISAMachine) nextPC(current cid.Cid, data map[string]Value) (cid.Cid, error) {
	if next, ok := data[isaNextKey]; ok {
		if next.Kind != ValueText || !validText(next.Text) {
			return cid.Undef, machineError(ErrorInvalidProgram, current, "grid.next must be a label")
		}
		target, found := machine.control[next.Text]
		if !found {
			return cid.Undef, machineError(ErrorInvalidProgram, current, "unknown target label %q", next.Text)
		}
		return target, nil
	}
	return machine.successors[current.KeyString()], nil
}

func cidBinding(data map[string]Value, key string) (cid.Cid, error) {
	value, ok := data[key]
	if !ok || value.Kind != ValueCID || !value.CID.Defined() {
		return cid.Undef, fmt.Errorf("%s must be a CID", key)
	}
	return value.CID, nil
}

func clearISAControlBindings(data map[string]Value) {
	for _, key := range []string{
		isaActionKey, isaNextKey, isaRoleKey, isaSideEffectKey, isaPayloadKey,
		isaResultKey, isaOperandsKey, isaReplyStatusKey, isaReplyPayloadKey,
		isaReplyValueKey,
	} {
		delete(data, key)
	}
}

func clearISAOutputBindings(data map[string]Value) {
	for _, key := range []string{
		isaActionKey, isaNextKey, isaRoleKey, isaSideEffectKey, isaPayloadKey,
		isaResultKey, isaOperandsKey,
	} {
		delete(data, key)
	}
}

// RunISASegment executes pure continue actions until the program reaches a
// request, handoff, halt, or the caller's local step bound.
func (machine *ISAMachine) RunISASegment(ctx context.Context, request ISAStepRequest) (ISAOutcome, error) {
	limits := normalizeISALimits(request.Limits)
	for step := uint64(0); step < limits.MaxSegmentSteps; step++ {
		request.Limits = limits
		outcome, err := machine.StepISAProgram(ctx, request)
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

// ResumeISAProgram validates a handoff or side-effect reply and executes the
// continuation's next role instruction.
func (machine *ISAMachine) ResumeISAProgram(ctx context.Context, request ISAResumeRequest) (ISAOutcome, error) {
	continuation, err := loadISAContinuation(ctx, machine.store, machine.protocols, request.Continuation)
	if err != nil {
		return ISAOutcome{}, err
	}
	if !continuation.Program.Equals(machine.descriptorCID) || !continuation.Run.Equals(request.Run) {
		return ISAOutcome{}, machineError(ErrorInvalidObservation, request.Continuation, "continuation belongs to another program or run")
	}
	state, err := getState(ctx, machine.store, machine.kernel.Protocols, continuation.State)
	if err != nil {
		return ISAOutcome{}, err
	}
	if request.Message.Defined() {
		data, err := readExact(ctx, machine.store, request.Message)
		if err != nil {
			return ISAOutcome{}, err
		}
		envelope, err := gridEnvelope(data)
		if err != nil {
			return ISAOutcome{}, err
		}
		if envelope.Protocol.Equals(machine.protocols.Handoff) {
			handoff, err := loadRoleHandoff(ctx, machine.store, machine.protocols, request.Message)
			if err != nil {
				return ISAOutcome{}, err
			}
			if !handoff.Program.Equals(machine.descriptorCID) || !handoff.Run.Equals(request.Run) ||
				!handoff.Continuation.Equals(request.Continuation) || !handoff.Role.Equals(request.Role) {
				return ISAOutcome{}, machineError(ErrorInvalidObservation, request.Message, "handoff does not match continuation")
			}
		} else {
			reply, source, err := loadSideEffectReply(ctx, machine.store, request.Message)
			if err != nil {
				return ISAOutcome{}, err
			}
			if !source.Program.Equals(machine.descriptorCID) || !source.Run.Equals(request.Run) || !source.Continuation.Equals(request.Continuation) {
				return ISAOutcome{}, machineError(ErrorInvalidObservation, request.Message, "reply does not match continuation")
			}
			if state.Data == nil {
				state.Data = make(map[string]Value)
			}
			state.Data[isaReplyStatusKey] = Text(string(reply.Status))
			state.Data[isaReplyPayloadKey] = Link(reply.Payload)
			if decoded, decodeErr := getValueForProfile(ctx, machine.store, machine.kernel.Protocols, reply.Payload); decodeErr == nil {
				state.Data[isaReplyValueKey] = decoded
			}
		}
	}
	stateCID, err := putStateCanonical(ctx, machine.store, machine.kernel.Protocols, state)
	if err != nil {
		return ISAOutcome{}, err
	}
	return machine.RunISASegment(ctx, ISAStepRequest{
		Run: request.Run, Transition: continuation.Transition, PC: continuation.ResumePC,
		State: stateCID, Role: request.Role, Limits: request.Limits,
	})
}

func gridEnvelope(data []byte) (gridwire.Envelope, error) {
	return gridwire.ParseEnvelope(data)
}

// PutRoleHandoffMessage creates the message after the originating transition
// has been accepted and signed, avoiding a content-addressing cycle.
func PutRoleHandoffMessage(ctx context.Context, store Store, program, run, acceptance, continuation, role cid.Cid) (cid.Cid, error) {
	if store == nil || !program.Defined() || !run.Defined() || !acceptance.Defined() || !continuation.Defined() || !role.Defined() {
		return cid.Undef, fmt.Errorf("complete role handoff is required")
	}
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	return putRoleHandoff(ctx, store, protocols, roleHandoffMessage{
		Program: program, Run: run, Acceptance: acceptance,
		Continuation: continuation, Role: role,
	})
}

// ReservedBinding reports whether a state key belongs to the ISA ABI.
func ReservedBinding(key string) bool { return strings.HasPrefix(key, "grid.") }
