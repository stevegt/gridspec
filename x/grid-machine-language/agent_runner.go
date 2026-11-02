package gridmachine

import (
	"context"
	"crypto/ed25519"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

// AgentRunner executes one bounded role region against one agent's isolated
// disk store and local accepted-head pointer.
type AgentRunner struct {
	Store      *DirectoryStore
	PrivateKey ed25519.PrivateKey
	Limits     ISALimits
	// Artifact optionally selects a reviewed role- and target-specific derived
	// implementation. An undefined artifact selects the reference executor.
	Artifact cid.Cid
	// Reducer executes the generated artifact itself. When nil, Artifact uses
	// the in-process lowered-plan executor retained for focused unit tests.
	Reducer TargetReducer
}

// AgentRunRequest supplies immutable run inputs. IncomingSignature and
// Capability are required for a side-effect reply and unused for a handoff.
type AgentRunRequest struct {
	Program           cid.Cid
	Run               cid.Cid
	Role              cid.Cid
	Incoming          cid.Cid
	IncomingSignature cid.Cid
	Capability        cid.Cid
	Clock             int64
}

// AgentRunResult reports the newly accepted local transition and any outgoing
// message. Acceptance is the new local signed-head CID.
type AgentRunResult struct {
	Outcome    ISAOutcome
	Transition cid.Cid
	Acceptance cid.Cid
	Message    cid.Cid
}

// RunAgentOnce starts from disk, executes one bounded role region, atomically
// appends its signed transition, and returns. It retains no process state.
func RunAgentOnce(ctx context.Context, runner AgentRunner, request AgentRunRequest) (AgentRunResult, error) {
	if runner.Store == nil || len(runner.PrivateKey) != ed25519.PrivateKeySize ||
		!request.Program.Defined() || !request.Run.Defined() || !request.Role.Defined() {
		return AgentRunResult{}, fmt.Errorf("complete agent runner request is required")
	}
	agent, err := PutAgentPublicKey(ctx, runner.Store, runner.PrivateKey.Public().(ed25519.PublicKey))
	if err != nil {
		return AgentRunResult{}, err
	}
	runContext, err := loadISARunContext(ctx, runner.Store, request.Run)
	if err != nil {
		return AgentRunResult{}, err
	}
	boundAgent, ok := runContext.agentFor(request.Role)
	if !ok || !boundAgent.Equals(agent) || !runContext.Program.Equals(request.Program) {
		return AgentRunResult{}, machineError(ErrorInvalidProgram, request.Run, "runner is not bound to the requested role")
	}
	machine, err := LoadISAProgram(ctx, runner.Store, request.Program)
	if err != nil {
		return AgentRunResult{}, err
	}
	var target targetSegmentExecutor
	if runner.Artifact.Defined() {
		if runner.Reducer != nil {
			target, err = loadLaunchedTargetExecutor(ctx, runner.Store, machine, runner.Artifact, runner.Reducer)
		} else {
			target, err = loadTargetExecutor(ctx, runner.Store, machine, runner.Artifact)
		}
		if err != nil {
			return AgentRunResult{}, err
		}
		artifact := target.targetArtifact()
		if !artifact.Program.Equals(request.Program) || !artifact.ISA.Equals(machine.descriptor.ISA) || !artifact.Role.Equals(request.Role) {
			return AgentRunResult{}, machineError(ErrorInvalidProgram, runner.Artifact, "target artifact belongs to another program, ISA, or role")
		}
	}
	limits := normalizeISALimits(runner.Limits)
	limitObject, err := PutExecutionLimits(ctx, runner.Store, limits)
	if err != nil {
		return AgentRunResult{}, err
	}
	previous, err := runner.Store.ReadAcceptedHead(ctx)
	if err != nil {
		return AgentRunResult{}, err
	}
	if previous.Defined() {
		if err := validateAgentHistory(ctx, runner.Store, previous, agent, request.Program, request.Run, request.Incoming); err != nil {
			return AgentRunResult{}, err
		}
	}

	var outcome ISAOutcome
	var stateBefore cid.Cid
	if !request.Incoming.Defined() {
		if previous.Defined() {
			return AgentRunResult{}, machineError(ErrorInvalidObservation, previous, "an existing local history requires an incoming handoff")
		}
		stateBefore = runContext.InitialState
		step := ISAStepRequest{
			Run: request.Run, Transition: request.Run, PC: machine.descriptor.Entry,
			State: stateBefore, Role: request.Role, Limits: limits,
		}
		if target != nil {
			outcome, err = target.runSegment(ctx, machine, step)
		} else {
			outcome, err = machine.RunISASegment(ctx, step)
		}
	} else {
		data, readErr := readExact(ctx, runner.Store, request.Incoming)
		if readErr != nil {
			return AgentRunResult{}, readErr
		}
		envelope, parseErr := gridwire.ParseEnvelope(data)
		if parseErr != nil {
			return AgentRunResult{}, parseErr
		}
		if envelope.Protocol.Equals(machine.protocols.Handoff) {
			handoff, loadErr := loadRoleHandoff(ctx, runner.Store, machine.protocols, request.Incoming)
			if loadErr != nil {
				return AgentRunResult{}, loadErr
			}
			acceptance, verifyErr := VerifyCASSignature(ctx, runner.Store, handoff.Acceptance)
			if verifyErr != nil {
				return AgentRunResult{}, verifyErr
			}
			origin, loadErr := LoadAgentTransition(ctx, runner.Store, acceptance.Object)
			if loadErr != nil {
				return AgentRunResult{}, loadErr
			}
			originAgent, bound := runContext.agentFor(origin.Role)
			if !bound || !originAgent.Equals(origin.Agent) || !acceptance.Signer.Equals(origin.Agent) ||
				!origin.Program.Equals(request.Program) || !origin.Run.Equals(request.Run) ||
				origin.Outcome != ISAActionHandoff || !origin.Continuation.Equals(handoff.Continuation) ||
				!handoff.Role.Equals(request.Role) {
				return AgentRunResult{}, machineError(ErrorInvalidObservation, request.Incoming, "handoff acceptance is invalid")
			}
			continuation, loadErr := loadISAContinuation(ctx, runner.Store, machine.protocols, handoff.Continuation)
			if loadErr != nil {
				return AgentRunResult{}, loadErr
			}
			stateBefore = continuation.State
		} else {
			if !previous.Defined() {
				return AgentRunResult{}, machineError(ErrorInvalidObservation, request.Incoming, "side-effect reply has no pending local request")
			}
			if !request.IncomingSignature.Defined() || !request.Capability.Defined() {
				return AgentRunResult{}, machineError(ErrorInvalidObservation, request.Incoming, "signed reply and capability token are required")
			}
			signedReply, verifyErr := VerifyCASSignature(ctx, runner.Store, request.IncomingSignature)
			if verifyErr != nil || !signedReply.Object.Equals(request.Incoming) {
				return AgentRunResult{}, machineError(ErrorInvalidObservation, request.IncomingSignature, "reply signature does not match message")
			}
			reply, source, loadErr := loadSideEffectReply(ctx, runner.Store, request.Incoming)
			if loadErr != nil {
				return AgentRunResult{}, loadErr
			}
			previousSignature, loadErr := VerifyCASSignature(ctx, runner.Store, previous)
			if loadErr != nil {
				return AgentRunResult{}, loadErr
			}
			pending, loadErr := LoadAgentTransition(ctx, runner.Store, previousSignature.Object)
			if loadErr != nil {
				return AgentRunResult{}, loadErr
			}
			if pending.Outcome != ISAActionRequest || !pending.Message.Equals(reply.Request) ||
				!pending.Continuation.Equals(source.Continuation) {
				return AgentRunResult{}, machineError(ErrorInvalidObservation, request.Incoming, "reply does not match the pending local request")
			}
			effect, loadErr := LoadSideEffectProtocol(ctx, runner.Store, source.Protocol)
			if loadErr != nil {
				return AgentRunResult{}, loadErr
			}
			token, verifyErr := VerifyCapabilityToken(
				ctx, runner.Store, request.Capability, agent, effect.CapabilityClass,
				request.Run, source.Protocol, request.Clock,
			)
			if verifyErr != nil {
				return AgentRunResult{}, fmt.Errorf("verify capability token: %w", verifyErr)
			}
			if !token.Issuer.Equals(signedReply.Signer) {
				return AgentRunResult{}, machineError(ErrorInvalidObservation, request.Incoming, "reply signer is not the capability issuer")
			}
			continuation, loadErr := loadISAContinuation(ctx, runner.Store, machine.protocols, source.Continuation)
			if loadErr != nil {
				return AgentRunResult{}, loadErr
			}
			stateBefore = continuation.State
			_ = reply
		}
		resume := ISAResumeRequest{
			Run: request.Run, Continuation: continuationForIncoming(ctx, runner.Store, machine, request.Incoming),
			Message: request.Incoming, Role: request.Role, Limits: limits,
		}
		if target != nil {
			outcome, err = target.resume(ctx, machine, resume)
		} else {
			outcome, err = machine.ResumeISAProgram(ctx, resume)
		}
	}
	if err != nil {
		return AgentRunResult{}, err
	}
	transition, err := PutAgentTransition(ctx, runner.Store, AgentTransition{
		Agent: agent, Role: request.Role, Previous: previous, Program: request.Program,
		Run: request.Run, Incoming: request.Incoming, PC: outcome.PC,
		StateBefore: stateBefore, Outcome: outcome.Kind, StateAfter: outcome.State,
		Message: outcome.Message, Continuation: outcome.Continuation,
		Limits: limitObject.CID, Clock: request.Clock,
	})
	if err != nil {
		return AgentRunResult{}, err
	}
	acceptance, err := SignAgentTransition(ctx, runner.Store, runner.PrivateKey, transition)
	if err != nil {
		return AgentRunResult{}, err
	}
	if err := runner.Store.CompareAndSwapAcceptedHead(ctx, previous, acceptance.CID); err != nil {
		return AgentRunResult{}, err
	}
	message := outcome.Message
	if outcome.Kind == ISAActionHandoff {
		message, err = PutRoleHandoffMessage(
			ctx, runner.Store, request.Program, request.Run, acceptance.CID,
			outcome.Continuation, outcome.Role,
		)
		if err != nil {
			return AgentRunResult{}, err
		}
	}
	return AgentRunResult{
		Outcome: outcome, Transition: transition.CID,
		Acceptance: acceptance.CID, Message: message,
	}, nil
}

func validateAgentHistory(ctx context.Context, store Store, head, agent, program, run, incoming cid.Cid) error {
	seen := make(map[string]struct{})
	for current := head; current.Defined(); {
		if _, found := seen[current.KeyString()]; found {
			return machineError(ErrorInvalidObservation, current, "local history contains a cycle")
		}
		seen[current.KeyString()] = struct{}{}
		signature, err := VerifyCASSignature(ctx, store, current)
		if err != nil {
			return fmt.Errorf("verify local history: %w", err)
		}
		transition, err := LoadAgentTransition(ctx, store, signature.Object)
		if err != nil {
			return err
		}
		if !signature.Signer.Equals(agent) || !transition.Agent.Equals(agent) ||
			!transition.Program.Equals(program) || !transition.Run.Equals(run) {
			return machineError(ErrorInvalidObservation, current, "local history belongs to another agent, program, or run")
		}
		if incoming.Defined() && transition.Incoming.Equals(incoming) {
			return machineError(ErrorInvalidObservation, incoming, "incoming message was already accepted")
		}
		current = transition.Previous
	}
	return nil
}

func continuationForIncoming(ctx context.Context, store Store, machine *ISAMachine, incoming cid.Cid) cid.Cid {
	data, err := readExact(ctx, store, incoming)
	if err != nil {
		return cid.Undef
	}
	envelope, err := gridwire.ParseEnvelope(data)
	if err != nil {
		return cid.Undef
	}
	if envelope.Protocol.Equals(machine.protocols.Handoff) {
		handoff, err := loadRoleHandoff(ctx, store, machine.protocols, incoming)
		if err == nil {
			return handoff.Continuation
		}
		return cid.Undef
	}
	_, source, err := loadSideEffectReply(ctx, store, incoming)
	if err == nil {
		return source.Continuation
	}
	return cid.Undef
}

// VerifySideEffectRequestAcceptance proves that a bound run participant signed
// the exact request transition supplied to a controller.
func VerifySideEffectRequestAcceptance(ctx context.Context, store Store, requestCID, acceptanceCID cid.Cid) (AgentTransition, error) {
	request, effect, err := loadSideEffectRequest(ctx, store, requestCID)
	if err != nil {
		return AgentTransition{}, err
	}
	acceptance, err := VerifyCASSignature(ctx, store, acceptanceCID)
	if err != nil {
		return AgentTransition{}, err
	}
	transition, err := LoadAgentTransition(ctx, store, acceptance.Object)
	if err != nil {
		return AgentTransition{}, err
	}
	if !acceptance.Signer.Equals(transition.Agent) || transition.Outcome != ISAActionRequest ||
		!transition.Message.Equals(requestCID) || !transition.Program.Equals(request.Program) ||
		!transition.Run.Equals(request.Run) || !transition.PC.Equals(request.Instruction) ||
		!transition.Continuation.Equals(request.Continuation) {
		return AgentTransition{}, machineError(ErrorInvalidObservation, acceptanceCID, "signed transition does not match side-effect request")
	}
	run, err := loadISARunContext(ctx, store, request.Run)
	if err != nil {
		return AgentTransition{}, err
	}
	bound, ok := run.agentFor(transition.Role)
	if !ok || !bound.Equals(transition.Agent) || !run.Program.Equals(request.Program) {
		return AgentTransition{}, machineError(ErrorInvalidObservation, acceptanceCID, "request signer is not bound to the originating role")
	}
	machine, err := LoadISAProgram(ctx, store, request.Program)
	if err != nil {
		return AgentTransition{}, err
	}
	if !containsCID(machine.descriptor.SideEffects, effect.CID) {
		return AgentTransition{}, machineError(ErrorInvalidObservation, requestCID, "request uses an undeclared side-effect protocol")
	}
	continuation, err := loadISAContinuation(ctx, store, machine.protocols, request.Continuation)
	if err != nil {
		return AgentTransition{}, err
	}
	if !continuation.State.Equals(transition.StateAfter) {
		return AgentTransition{}, machineError(ErrorInvalidObservation, acceptanceCID, "request continuation state does not match signed transition")
	}
	return transition, nil
}

// CreateSignedSideEffectReply validates the signed request and controller's
// capability promise, records a fabricated or real result, and signs the exact
// reply message.
func CreateSignedSideEffectReply(
	ctx context.Context,
	store Store,
	controllerPrivate ed25519.PrivateKey,
	capabilitySignature, requestAcceptance, requestCID cid.Cid,
	status SideEffectStatus,
	payload cid.Cid,
	clock int64,
) (cid.Cid, cid.Cid, error) {
	request, effect, err := loadSideEffectRequest(ctx, store, requestCID)
	if err != nil {
		return cid.Undef, cid.Undef, err
	}
	accepted, err := VerifySideEffectRequestAcceptance(ctx, store, requestCID, requestAcceptance)
	if err != nil {
		return cid.Undef, cid.Undef, err
	}
	capabilitySignatureObject, err := VerifyCASSignature(ctx, store, capabilitySignature)
	if err != nil {
		return cid.Undef, cid.Undef, err
	}
	token, err := loadCapabilityToken(ctx, store, capabilitySignatureObject.Object)
	if err != nil {
		return cid.Undef, cid.Undef, err
	}
	controller, err := PutAgentPublicKey(ctx, store, controllerPrivate.Public().(ed25519.PublicKey))
	if err != nil {
		return cid.Undef, cid.Undef, err
	}
	if !controller.Equals(token.Issuer) || !token.Subject.Equals(accepted.Agent) {
		return cid.Undef, cid.Undef, machineError(ErrorInvalidObservation, capabilitySignature, "controller does not issue capability token")
	}
	if _, err := VerifyCapabilityToken(
		ctx, store, capabilitySignature, token.Subject, effect.CapabilityClass,
		request.Run, request.Protocol, clock,
	); err != nil {
		return cid.Undef, cid.Undef, err
	}
	reply, err := PutSideEffectReply(ctx, store, requestCID, status, payload)
	if err != nil {
		return cid.Undef, cid.Undef, err
	}
	signature, err := SignCASObject(ctx, store, controllerPrivate, reply)
	if err != nil {
		return cid.Undef, cid.Undef, err
	}
	return reply, signature.CID, nil
}
