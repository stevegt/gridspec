package gridmachine

import (
	"context"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

// ISAProgramClosureCIDs returns the exact immutable program, ISA, opcode, and
// declared protocol closure in complete-CID order.
func ISAProgramClosureCIDs(ctx context.Context, store Store, descriptorCID cid.Cid) ([]cid.Cid, error) {
	machine, err := LoadISAProgram(ctx, store, descriptorCID)
	if err != nil {
		return nil, err
	}
	result := []cid.Cid{descriptorCID, machine.descriptor.Control}
	for index := range isaProtocolPaths {
		result = append(result, isaProtocolCIDAt(machine.protocols, index))
	}
	for current := machine.descriptor.Head; current.Defined(); {
		result = append(result, current)
		current = machine.instructions[current.KeyString()].Previous
	}
	result = append(result, machine.descriptor.Opcodes...)
	result = append(result, machine.descriptor.Roles...)
	result = append(result, machine.descriptor.SideEffects...)
	result = append(result, machine.descriptor.Capabilities...)
	isaClosure, err := v1ProgramClosureCIDs(ctx, store, machine.descriptor.ISA)
	if err != nil {
		return nil, err
	}
	result = append(result, isaClosure...)
	for _, opcode := range machine.opcodes {
		executableClosure, err := v1ProgramClosureCIDs(ctx, store, opcode.Executable)
		if err != nil {
			return nil, err
		}
		result = append(result, executableClosure...)
	}
	for _, effectCID := range machine.descriptor.SideEffects {
		effect, err := LoadSideEffectProtocol(ctx, store, effectCID)
		if err != nil {
			return nil, err
		}
		result = append(result, effect.RequestProtocol, effect.ReplyProtocol, effect.CapabilityClass)
	}
	return uniqueSortedCIDs(result), nil
}

func v1ProgramClosureCIDs(ctx context.Context, store Store, descriptorCID cid.Cid) ([]cid.Cid, error) {
	machine, err := Load(ctx, store, descriptorCID)
	if err != nil {
		return nil, err
	}
	image := Image{
		Descriptor: descriptorCID, Head: machine.descriptor.Head, Entry: machine.descriptor.Entry,
		Control: machine.descriptor.Control, Events: orderedMachineEvents(machine),
	}
	result, err := machineClosureCIDs(machine, image)
	if err != nil {
		return nil, err
	}
	// A CID-valued constant is an immutable program dependency, not merely an
	// opaque scalar. Include every such block so a transported opcode remains
	// runnable without access to the store in which it was assembled.
	linked := make(map[string]cid.Cid)
	var walkValue func(Value)
	walkValue = func(value Value) {
		if value.Kind == ValueCID && value.CID.Defined() {
			linked[value.CID.KeyString()] = value.CID
		}
		for _, item := range value.List {
			walkValue(item)
		}
	}
	for _, event := range machine.events {
		for _, operand := range event.Operands {
			walkValue(operand)
		}
	}
	for _, blockCID := range linked {
		if _, err := readExact(ctx, store, blockCID); err != nil {
			return nil, machineError(ErrorMissingBlock, blockCID, "opcode dependency is unavailable: %v", err)
		}
		result = append(result, blockCID)
	}
	return uniqueSortedCIDs(result), nil
}

// WorkflowClosureCIDs walks a run-time root and every referenced Grid object.
// Program descriptors expand through ISAProgramClosureCIDs.
func WorkflowClosureCIDs(ctx context.Context, store Store, root cid.Cid) ([]cid.Cid, error) {
	if store == nil || !root.Defined() {
		return nil, fmt.Errorf("store and root are required")
	}
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return nil, err
	}
	kernel, err := ProtocolCIDsV1()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]cid.Cid)
	queue := []cid.Cid{root}
	enqueue := func(values ...cid.Cid) {
		for _, value := range values {
			if value.Defined() {
				queue = append(queue, value)
			}
		}
	}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if _, found := seen[current.KeyString()]; found {
			continue
		}
		data, err := readExact(ctx, store, current)
		if err != nil {
			return nil, err
		}
		seen[current.KeyString()] = current
		envelope, envelopeErr := gridwire.ParseEnvelope(data)
		if envelopeErr != nil {
			continue
		}
		switch {
		case envelope.Protocol.Equals(protocols.Program):
			closure, err := ISAProgramClosureCIDs(ctx, store, current)
			if err != nil {
				return nil, err
			}
			enqueue(closure...)
		case envelope.Protocol.Equals(protocols.Run):
			run, err := loadISARunContext(ctx, store, current)
			if err != nil {
				return nil, err
			}
			enqueue(run.Nonce, run.Program, run.InitialState)
			for _, binding := range run.Roles {
				enqueue(binding.Role, binding.Agent)
			}
		case envelope.Protocol.Equals(protocols.Continuation):
			continuation, err := loadISAContinuation(ctx, store, protocols, current)
			if err != nil {
				return nil, err
			}
			enqueue(continuation.Program, continuation.Run, continuation.Transition, continuation.ResumePC, continuation.State, continuation.Pending)
		case envelope.Protocol.Equals(protocols.Handoff):
			handoff, err := loadRoleHandoff(ctx, store, protocols, current)
			if err != nil {
				return nil, err
			}
			enqueue(handoff.Program, handoff.Run, handoff.Acceptance, handoff.Continuation, handoff.Role)
		case envelope.Protocol.Equals(protocols.Signature):
			signature, err := VerifyCASSignature(ctx, store, current)
			if err != nil {
				return nil, err
			}
			enqueue(signature.Signer, signature.Object)
		case envelope.Protocol.Equals(protocols.Transition):
			transition, err := LoadAgentTransition(ctx, store, current)
			if err != nil {
				return nil, err
			}
			enqueue(
				transition.Agent, transition.Role, transition.Previous, transition.Program,
				transition.Run, transition.Incoming, transition.PC, transition.StateBefore,
				transition.StateAfter, transition.Message, transition.Continuation, transition.Limits,
			)
		case envelope.Protocol.Equals(protocols.Capability):
			token, err := loadCapabilityToken(ctx, store, current)
			if err != nil {
				return nil, err
			}
			enqueue(token.Issuer, token.Subject, token.Class, token.Run, token.Protocol)
		case envelope.Protocol.Equals(protocols.SideEffect) && len(envelope.Slots) == 4:
			effect, err := LoadSideEffectProtocol(ctx, store, current)
			if err != nil {
				return nil, err
			}
			enqueue(effect.RequestProtocol, effect.ReplyProtocol, effect.CapabilityClass)
		case envelope.Protocol.Equals(kernel.State):
			state, err := getState(ctx, store, kernel, current)
			if err != nil {
				return nil, err
			}
			walkStateLinks(state, enqueue)
		default:
			if request, effect, ok := identifySideEffectRequest(ctx, store, current, envelope); ok {
				enqueue(request.Protocol, request.Program, request.Run, request.Transition, request.Instruction, request.Payload, request.Continuation)
				enqueue(effect.RequestProtocol, effect.ReplyProtocol, effect.CapabilityClass)
				continue
			}
			if reply, source, ok := identifySideEffectReply(ctx, store, current, envelope); ok {
				enqueue(reply.Request, reply.Payload, source.Protocol)
			}
		}
	}
	result := make([]cid.Cid, 0, len(seen))
	for _, value := range seen {
		result = append(result, value)
	}
	return uniqueSortedCIDs(result), nil
}

func identifySideEffectRequest(ctx context.Context, store Store, blockCID cid.Cid, envelope gridwire.Envelope) (sideEffectRequestMessage, SideEffectProtocol, bool) {
	if len(envelope.Slots) != 7 {
		return sideEffectRequestMessage{}, SideEffectProtocol{}, false
	}
	protocolCID, err := gridwire.DecodeCID(envelope.Slots[0])
	if err != nil {
		return sideEffectRequestMessage{}, SideEffectProtocol{}, false
	}
	effect, err := LoadSideEffectProtocol(ctx, store, protocolCID)
	if err != nil || !effect.RequestProtocol.Equals(envelope.Protocol) {
		return sideEffectRequestMessage{}, SideEffectProtocol{}, false
	}
	request, loadedEffect, err := loadSideEffectRequest(ctx, store, blockCID)
	return request, loadedEffect, err == nil
}

func identifySideEffectReply(ctx context.Context, store Store, blockCID cid.Cid, envelope gridwire.Envelope) (sideEffectReplyMessage, sideEffectRequestMessage, bool) {
	if len(envelope.Slots) != 3 {
		return sideEffectReplyMessage{}, sideEffectRequestMessage{}, false
	}
	reply, source, err := loadSideEffectReply(ctx, store, blockCID)
	return reply, source, err == nil
}

func walkStateLinks(state State, enqueue func(...cid.Cid)) {
	var walk func(Value)
	walk = func(value Value) {
		if value.Kind == ValueCID {
			enqueue(value.CID)
		}
		for _, item := range value.List {
			walk(item)
		}
	}
	for _, value := range state.Stack {
		walk(value)
	}
	for _, value := range state.Data {
		walk(value)
	}
	for _, frame := range state.Frames {
		enqueue(frame.Return)
		for _, value := range frame.Locals {
			walk(value)
		}
	}
}
