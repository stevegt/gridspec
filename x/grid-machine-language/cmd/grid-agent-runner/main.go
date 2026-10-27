package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/ipfs/go-cid"

	gridmachine "github.com/promisegrid/gridspec/x/grid-machine-language"
)

type output struct {
	Outcome      string `json:"outcome"`
	PC           string `json:"pc"`
	NextPC       string `json:"next_pc,omitempty"`
	Transition   string `json:"transition"`
	Acceptance   string `json:"acceptance"`
	Message      string `json:"message,omitempty"`
	Continuation string `json:"continuation,omitempty"`
	State        string `json:"state"`
	Role         string `json:"role,omitempty"`
	Protocol     string `json:"side_effect_protocol,omitempty"`
	Payload      string `json:"payload,omitempty"`
	Result       string `json:"result,omitempty"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "grid-agent-runner:", err)
		os.Exit(1)
	}
}

func run() error {
	var storePath, keyPath, programText, runText, roleText string
	var incomingText, incomingSignatureText, capabilityText string
	var inputCAR, outputCAR string
	var clock int64
	var initial bool
	flag.StringVar(&storePath, "store", "", "agent store directory")
	flag.StringVar(&keyPath, "key", "", "raw Ed25519 private-key file")
	flag.StringVar(&programText, "program", "", "ISA program descriptor CID")
	flag.StringVar(&runText, "run", "", "run-context CID")
	flag.StringVar(&roleText, "role", "", "role CID")
	flag.StringVar(&incomingText, "incoming", "", "incoming message CID")
	flag.StringVar(&incomingSignatureText, "incoming-signature", "", "incoming reply signature CID")
	flag.StringVar(&capabilityText, "capability", "", "capability-token signature CID")
	flag.StringVar(&inputCAR, "input-car", "", "CARv2 bundle to import before running")
	flag.StringVar(&outputCAR, "output-car", "", "new CARv2 bundle to write after running")
	flag.Int64Var(&clock, "clock", 0, "explicit workflow clock value")
	flag.BoolVar(&initial, "initial", false, "start the run without an incoming message")
	flag.Parse()
	store, err := gridmachine.OpenDirectoryStore(storePath)
	if err != nil {
		return err
	}
	var imported gridmachine.TransferBundle
	if inputCAR != "" {
		imported, err = gridmachine.ImportTransferCARv2(context.Background(), inputCAR, store)
		if err != nil {
			return err
		}
	}
	private, err := os.ReadFile(keyPath)
	if err != nil {
		return err
	}
	if len(private) != ed25519.PrivateKeySize {
		return fmt.Errorf("key file must contain exactly %d bytes", ed25519.PrivateKeySize)
	}
	program, err := requiredCID(programText, "program")
	if err != nil {
		return err
	}
	runCID, err := requiredCID(runText, "run")
	if err != nil {
		return err
	}
	role, err := requiredCID(roleText, "role")
	if err != nil {
		return err
	}
	incoming, err := optionalCID(incomingText)
	if err != nil {
		return err
	}
	incomingSignature, err := optionalCID(incomingSignatureText)
	if err != nil {
		return err
	}
	capability, err := optionalCID(capabilityText)
	if err != nil {
		return err
	}
	if !initial && !incoming.Defined() && imported.Root.Defined() {
		if signature, verifyErr := gridmachine.VerifyCASSignature(context.Background(), store, imported.Root); verifyErr == nil {
			incoming, incomingSignature = signature.Object, imported.Root
		} else {
			incoming = imported.Root
		}
	}
	result, err := gridmachine.RunAgentOnce(context.Background(), gridmachine.AgentRunner{
		Store: store, PrivateKey: ed25519.PrivateKey(private),
	}, gridmachine.AgentRunRequest{
		Program: program, Run: runCID, Role: role, Incoming: incoming,
		IncomingSignature: incomingSignature, Capability: capability, Clock: clock,
	})
	if err != nil {
		return err
	}
	if outputCAR != "" {
		root := result.Message
		if !root.Defined() {
			root = result.Acceptance
		}
		closure, err := gridmachine.WorkflowClosureCIDs(context.Background(), store, root)
		if err != nil {
			return err
		}
		acceptanceClosure, err := gridmachine.WorkflowClosureCIDs(context.Background(), store, result.Acceptance)
		if err != nil {
			return err
		}
		closure = append(closure, acceptanceClosure...)
		bundle, err := gridmachine.BuildTransferBundle(context.Background(), store, root, closure)
		if err != nil {
			return err
		}
		if err := gridmachine.WriteTransferCARv2(context.Background(), bundle, outputCAR); err != nil {
			return err
		}
	}
	encoded := output{
		Outcome: string(result.Outcome.Kind), Transition: result.Transition.String(),
		Acceptance: result.Acceptance.String(), State: result.Outcome.State.String(),
		PC: result.Outcome.PC.String(),
	}
	if result.Outcome.NextPC.Defined() {
		encoded.NextPC = result.Outcome.NextPC.String()
	}
	if result.Message.Defined() {
		encoded.Message = result.Message.String()
	}
	if result.Outcome.Continuation.Defined() {
		encoded.Continuation = result.Outcome.Continuation.String()
	}
	if result.Outcome.Role.Defined() {
		encoded.Role = result.Outcome.Role.String()
	}
	if result.Outcome.Protocol.Defined() {
		encoded.Protocol = result.Outcome.Protocol.String()
	}
	if result.Outcome.Payload.Defined() {
		encoded.Payload = result.Outcome.Payload.String()
	}
	if result.Outcome.Result.Defined() {
		encoded.Result = result.Outcome.Result.String()
	}
	return json.NewEncoder(os.Stdout).Encode(encoded)
}

func requiredCID(text, name string) (cid.Cid, error) {
	value, err := cid.Parse(text)
	if err != nil {
		return cid.Undef, fmt.Errorf("%s CID is required: %w", name, err)
	}
	return value, nil
}

func optionalCID(text string) (cid.Cid, error) {
	if text == "" {
		return cid.Undef, nil
	}
	return cid.Parse(text)
}
