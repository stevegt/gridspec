package gridmachine

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

// AgentDaemon exposes one role-bound AgentRunner over a socket. Transport
// metadata is local runtime state; the program, messages, signatures,
// capabilities, continuations, and transitions retain their existing CIDs.
type AgentDaemon struct {
	Runner  AgentRunner
	Program cid.Cid
	Run     cid.Cid
	Role    cid.Cid

	// AfterAccept is an optional fault-injection hook. It runs after the local
	// accepted head advances but before the durable response is written.
	AfterAccept func(AgentRunResult) error

	mu sync.Mutex
}

// Serve accepts socket deliveries until ctx is cancelled or the listener
// fails. Individual connections may arrive concurrently; one role's accepted
// history is advanced serially.
func (daemon *AgentDaemon) Serve(ctx context.Context, listener net.Listener) error {
	if err := daemon.validate(); err != nil {
		return err
	}
	if listener == nil {
		return fmt.Errorf("listener is required")
	}
	go func() {
		<-ctx.Done()
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			// Cancellation intentionally closes the listener. Any other close
			// failure is diagnostic because Serve has already returned control to
			// its accept loop and cannot send this error to the caller directly.
			log.Printf("close cancelled agent listener: %v", err)
		}
	}()
	for {
		connection, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go daemon.serveConnection(ctx, connection)
	}
}

func (daemon *AgentDaemon) validate() error {
	if daemon == nil || daemon.Runner.Store == nil || len(daemon.Runner.PrivateKey) != ed25519.PrivateKeySize ||
		!daemon.Program.Defined() || !daemon.Run.Defined() || !daemon.Role.Defined() {
		return fmt.Errorf("complete agent daemon configuration is required")
	}
	return nil
}

func (daemon *AgentDaemon) serveConnection(ctx context.Context, connection net.Conn) {
	defer func() {
		if err := connection.Close(); err != nil {
			// The delivery response has already been written when cleanup runs, so
			// report a close failure without changing the durable acknowledgement.
			log.Printf("close agent connection: %v", err)
		}
	}()
	if err := connection.SetDeadline(time.Now().Add(2 * time.Minute)); err != nil {
		writeAgentConnection(connection, encodeAgentError("", fmt.Errorf("set agent connection deadline: %w", err)))
		return
	}
	data, err := io.ReadAll(io.LimitReader(connection, maxAgentNetworkMessageBytes+1))
	if err != nil {
		writeAgentConnection(connection, encodeAgentError("", err))
		return
	}
	if len(data) > maxAgentNetworkMessageBytes {
		writeAgentConnection(connection, encodeAgentError("", fmt.Errorf("delivery exceeds network message bound")))
		return
	}
	delivery, err := decodeAgentDelivery(data)
	if err != nil {
		writeAgentConnection(connection, encodeAgentError("", err))
		return
	}
	response, err := daemon.HandleDelivery(ctx, delivery)
	if err != nil {
		writeAgentConnection(connection, encodeAgentError(delivery.ID, err))
		return
	}
	encoded, err := encodeAgentResponse(response)
	if err != nil {
		writeAgentConnection(connection, encodeAgentError(delivery.ID, err))
		return
	}
	writeAgentConnection(connection, encoded)
}

func writeAgentConnection(connection net.Conn, data []byte) {
	if _, err := io.Copy(connection, bytes.NewReader(data)); err != nil {
		// The connection owns no further retry state; the durable sender will
		// retry when it does not receive a complete acknowledgement.
		log.Printf("write agent connection: %v", err)
	}
}

// HandleDelivery durably records, imports, executes, and acknowledges one
// delivery. Retrying after a crash returns the already accepted transition.
func (daemon *AgentDaemon) HandleDelivery(ctx context.Context, delivery AgentDelivery) (AgentDeliveryResponse, error) {
	if err := daemon.validate(); err != nil {
		return AgentDeliveryResponse{}, err
	}
	delivery, encoded, err := normalizeAgentDelivery(delivery)
	if err != nil {
		return AgentDeliveryResponse{}, err
	}
	request := delivery.Request
	if !request.Program.Equals(daemon.Program) || !request.Run.Equals(daemon.Run) || !request.Role.Equals(daemon.Role) {
		return AgentDeliveryResponse{}, fmt.Errorf("delivery does not match daemon program, run, and role")
	}

	daemon.mu.Lock()
	defer daemon.mu.Unlock()
	root := filepath.Join(daemon.Runner.Store.Root(), "agent-daemon-v1")
	inbox := filepath.Join(root, "inbox")
	receipts := filepath.Join(root, "receipts")
	for _, directory := range []string{inbox, receipts} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return AgentDeliveryResponse{}, err
		}
	}
	requestPath := filepath.Join(inbox, delivery.ID+".json")
	receiptPath := filepath.Join(receipts, delivery.ID+".json")
	if _, err := writeAgentFileOnce(requestPath, encoded); err != nil {
		return AgentDeliveryResponse{}, err
	}
	if data, err := os.ReadFile(receiptPath); err == nil {
		response, err := decodeAgentResponse(data)
		if err != nil {
			return AgentDeliveryResponse{}, fmt.Errorf("decode durable daemon receipt: %w", err)
		}
		response.Duplicate = true
		return response, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return AgentDeliveryResponse{}, err
	}
	if delivery.Bundle.Root.Defined() {
		if err := ImportTransferBundle(ctx, delivery.Bundle, daemon.Runner.Store); err != nil {
			return AgentDeliveryResponse{}, fmt.Errorf("import delivery: %w", err)
		}
	}
	for name, blockCID := range map[string]cid.Cid{
		"program": request.Program, "run": request.Run, "role": request.Role,
		"incoming": request.Incoming, "incoming signature": request.IncomingSignature,
		"capability": request.Capability,
	} {
		if blockCID.Defined() {
			if _, err := readExact(ctx, daemon.Runner.Store, blockCID); err != nil {
				return AgentDeliveryResponse{}, fmt.Errorf("%s block is unavailable: %w", name, err)
			}
		}
	}

	result, recovered, err := recoverAcceptedAgentRun(ctx, daemon.Runner, request)
	if err != nil {
		return AgentDeliveryResponse{}, err
	}
	if !recovered {
		result, err = RunAgentOnce(ctx, daemon.Runner, request)
		if err != nil {
			return AgentDeliveryResponse{}, err
		}
		if daemon.AfterAccept != nil {
			if err := daemon.AfterAccept(result); err != nil {
				return AgentDeliveryResponse{}, err
			}
		}
	}
	bundle, err := buildAgentResultBundle(ctx, daemon.Runner.Store, result)
	if err != nil {
		return AgentDeliveryResponse{}, err
	}
	response := AgentDeliveryResponse{ID: delivery.ID, Duplicate: recovered, Result: result, Bundle: bundle}
	receiptBytes, err := encodeAgentResponse(response)
	if err != nil {
		return AgentDeliveryResponse{}, err
	}
	if _, err := writeAgentFileOnce(receiptPath, receiptBytes); err != nil {
		return AgentDeliveryResponse{}, err
	}
	return response, nil
}

func buildAgentResultBundle(ctx context.Context, store Store, result AgentRunResult) (TransferBundle, error) {
	root := result.Message
	if !root.Defined() {
		root = result.Acceptance
	}
	closure, err := WorkflowClosureCIDs(ctx, store, root)
	if err != nil {
		return TransferBundle{}, err
	}
	acceptanceClosure, err := WorkflowClosureCIDs(ctx, store, result.Acceptance)
	if err != nil {
		return TransferBundle{}, err
	}
	return BuildTransferBundle(ctx, store, root, append(closure, acceptanceClosure...))
}

func recoverAcceptedAgentRun(ctx context.Context, runner AgentRunner, request AgentRunRequest) (AgentRunResult, bool, error) {
	head, err := runner.Store.ReadAcceptedHead(ctx)
	if err != nil || !head.Defined() {
		return AgentRunResult{}, false, err
	}
	seen := make(map[string]struct{})
	agent, err := PutAgentPublicKey(ctx, runner.Store, runner.PrivateKey.Public().(ed25519.PublicKey))
	if err != nil {
		return AgentRunResult{}, false, err
	}
	for acceptanceCID := head; acceptanceCID.Defined(); {
		if _, found := seen[acceptanceCID.KeyString()]; found {
			return AgentRunResult{}, false, fmt.Errorf("local accepted history contains a cycle")
		}
		seen[acceptanceCID.KeyString()] = struct{}{}
		signature, err := VerifyCASSignature(ctx, runner.Store, acceptanceCID)
		if err != nil {
			return AgentRunResult{}, false, err
		}
		transition, err := LoadAgentTransition(ctx, runner.Store, signature.Object)
		if err != nil {
			return AgentRunResult{}, false, err
		}
		matchesIncoming := transition.Incoming.Defined() == request.Incoming.Defined()
		if matchesIncoming && transition.Incoming.Defined() {
			matchesIncoming = transition.Incoming.Equals(request.Incoming)
		}
		if matchesIncoming && transition.Program.Equals(request.Program) && transition.Run.Equals(request.Run) && transition.Role.Equals(request.Role) {
			if !signature.Signer.Equals(agent) || !transition.Agent.Equals(agent) {
				return AgentRunResult{}, false, fmt.Errorf("accepted activation belongs to another agent")
			}
			if err := validateRecoveredAgentInput(ctx, runner.Store, request, transition, agent); err != nil {
				return AgentRunResult{}, false, err
			}
			result, err := reconstructAgentRunResult(ctx, runner.Store, request, transition, acceptanceCID)
			return result, true, err
		}
		acceptanceCID = transition.Previous
	}
	return AgentRunResult{}, false, nil
}

// RunOrRecoverAgentOnce returns an already accepted deterministic activation
// after a restart, or executes it once when no matching local transition
// exists. Autonomous generated nodes use this execution boundary without the
// host-driven AgentDaemon transport.
func RunOrRecoverAgentOnce(ctx context.Context, runner AgentRunner, request AgentRunRequest) (AgentRunResult, bool, error) {
	result, recovered, err := recoverAcceptedAgentRun(ctx, runner, request)
	if err != nil || recovered {
		return result, recovered, err
	}
	result, err = RunAgentOnce(ctx, runner, request)
	return result, false, err
}

func validateRecoveredAgentInput(ctx context.Context, store Store, request AgentRunRequest, transition AgentTransition, agent cid.Cid) error {
	if transition.Clock != request.Clock {
		return fmt.Errorf("retry clock does not match accepted transition")
	}
	if !request.Incoming.Defined() {
		if transition.Previous.Defined() {
			return fmt.Errorf("recovered initial activation is not the first local transition")
		}
		return nil
	}
	data, err := readExact(ctx, store, request.Incoming)
	if err != nil {
		return err
	}
	envelope, err := gridwire.ParseEnvelope(data)
	if err != nil {
		return err
	}
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return err
	}
	runContext, err := loadISARunContext(ctx, store, request.Run)
	if err != nil {
		return err
	}
	if envelope.Protocol.Equals(protocols.Handoff) {
		handoff, err := loadRoleHandoff(ctx, store, protocols, request.Incoming)
		if err != nil {
			return err
		}
		acceptance, err := VerifyCASSignature(ctx, store, handoff.Acceptance)
		if err != nil {
			return err
		}
		origin, err := LoadAgentTransition(ctx, store, acceptance.Object)
		if err != nil {
			return err
		}
		originAgent, bound := runContext.agentFor(origin.Role)
		if !bound || !originAgent.Equals(origin.Agent) || !acceptance.Signer.Equals(origin.Agent) ||
			!origin.Program.Equals(request.Program) || !origin.Run.Equals(request.Run) ||
			origin.Outcome != ISAActionHandoff || !origin.Continuation.Equals(handoff.Continuation) ||
			!handoff.Role.Equals(request.Role) {
			return fmt.Errorf("retry handoff acceptance is invalid")
		}
		return nil
	}
	if !request.IncomingSignature.Defined() || !request.Capability.Defined() {
		return fmt.Errorf("retry requires the accepted reply signature and capability")
	}
	signedReply, err := VerifyCASSignature(ctx, store, request.IncomingSignature)
	if err != nil || !signedReply.Object.Equals(request.Incoming) {
		return fmt.Errorf("retry reply signature does not match message")
	}
	reply, source, err := loadSideEffectReply(ctx, store, request.Incoming)
	if err != nil {
		return err
	}
	if !transition.Previous.Defined() {
		return fmt.Errorf("retry reply has no pending local request")
	}
	previousSignature, err := VerifyCASSignature(ctx, store, transition.Previous)
	if err != nil {
		return err
	}
	pending, err := LoadAgentTransition(ctx, store, previousSignature.Object)
	if err != nil {
		return err
	}
	if pending.Outcome != ISAActionRequest || !pending.Message.Equals(reply.Request) ||
		!pending.Continuation.Equals(source.Continuation) {
		return fmt.Errorf("retry reply does not match the pending local request")
	}
	effect, err := LoadSideEffectProtocol(ctx, store, source.Protocol)
	if err != nil {
		return err
	}
	token, err := VerifyCapabilityToken(
		ctx, store, request.Capability, agent, effect.CapabilityClass,
		request.Run, source.Protocol, request.Clock,
	)
	if err != nil {
		return fmt.Errorf("verify retry capability token: %w", err)
	}
	if !token.Issuer.Equals(signedReply.Signer) {
		return fmt.Errorf("retry reply signer is not the capability issuer")
	}
	return nil
}

func reconstructAgentRunResult(ctx context.Context, store Store, request AgentRunRequest, transition AgentTransition, acceptance cid.Cid) (AgentRunResult, error) {
	machine, err := LoadISAProgram(ctx, store, request.Program)
	if err != nil {
		return AgentRunResult{}, err
	}
	limits, err := LoadExecutionLimits(ctx, store, transition.Limits)
	if err != nil {
		return AgentRunResult{}, err
	}
	var outcome ISAOutcome
	if request.Incoming.Defined() {
		continuation := continuationForIncoming(ctx, store, machine, request.Incoming)
		if !continuation.Defined() {
			return AgentRunResult{}, fmt.Errorf("accepted input has no recoverable continuation")
		}
		outcome, err = machine.ResumeISAProgram(ctx, ISAResumeRequest{
			Run: request.Run, Continuation: continuation, Message: request.Incoming,
			Role: request.Role, Limits: limits.ISALimits,
		})
	} else {
		outcome, err = machine.RunISASegment(ctx, ISAStepRequest{
			Run: request.Run, Transition: request.Run, PC: machine.descriptor.Entry,
			State: transition.StateBefore, Role: request.Role, Limits: limits.ISALimits,
		})
	}
	if err != nil {
		return AgentRunResult{}, fmt.Errorf("reconstruct accepted activation: %w", err)
	}
	if outcome.Kind != transition.Outcome || !outcome.PC.Equals(transition.PC) || !outcome.State.Equals(transition.StateAfter) ||
		outcome.Continuation.Defined() != transition.Continuation.Defined() ||
		(outcome.Continuation.Defined() && !outcome.Continuation.Equals(transition.Continuation)) ||
		outcome.Message.Defined() != transition.Message.Defined() ||
		(outcome.Message.Defined() && !outcome.Message.Equals(transition.Message)) {
		return AgentRunResult{}, fmt.Errorf("reconstructed activation differs from accepted transition")
	}
	message := outcome.Message
	if outcome.Kind == ISAActionHandoff {
		message, err = PutRoleHandoffMessage(ctx, store, request.Program, request.Run, acceptance, outcome.Continuation, outcome.Role)
		if err != nil {
			return AgentRunResult{}, err
		}
	}
	return AgentRunResult{Outcome: outcome, Transition: transition.CID, Acceptance: acceptance, Message: message}, nil
}

func writeAgentFileOnce(path string, data []byte) (bool, error) {
	if existing, err := os.ReadFile(path); err == nil {
		if !bytes.Equal(existing, data) {
			return false, fmt.Errorf("durable file %s already has different content", filepath.Base(path))
		}
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, ".agent-")
	if err != nil {
		return false, err
	}
	temporaryPath := temporary.Name()
	keep := false
	defer func() {
		if temporary != nil {
			if closeErr := temporary.Close(); closeErr != nil {
				log.Printf("close temporary agent file %s: %v", temporaryPath, closeErr)
			}
		}
		if !keep {
			if removeErr := os.Remove(temporaryPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				log.Printf("remove temporary agent file %s: %v", temporaryPath, removeErr)
			}
		}
	}()
	if err := temporary.Chmod(0o600); err != nil {
		return false, err
	}
	if _, err := temporary.Write(data); err != nil {
		return false, err
	}
	if err := temporary.Sync(); err != nil {
		return false, err
	}
	if err := temporary.Close(); err != nil {
		return false, err
	}
	temporary = nil
	if err := os.Rename(temporaryPath, path); err != nil {
		return false, err
	}
	keep = true
	return true, syncDirectory(directory)
}
