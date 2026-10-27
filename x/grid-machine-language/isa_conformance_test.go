package gridmachine

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
)

func TestCapabilityTokenScopeAndTime(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	issuer := conformancePrivateKey("issuer")
	subjectPrivate := conformancePrivateKey("subject")
	subject, err := PutAgentPublicKey(ctx, store, subjectPrivate.Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	otherSubject, err := PutAgentPublicKey(ctx, store, conformancePrivateKey("other-subject").Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	class := putRawBlock(t, ctx, store, []byte("capability/class"))
	run := putRawBlock(t, ctx, store, []byte("run"))
	protocol := putRawBlock(t, ctx, store, []byte("side-effect/protocol"))
	otherClass := putRawBlock(t, ctx, store, []byte("capability/other"))
	otherRun := putRawBlock(t, ctx, store, []byte("run/other"))
	otherProtocol := putRawBlock(t, ctx, store, []byte("side-effect/other"))

	grant, err := IssueCapabilityToken(ctx, store, issuer, subject, class, run, protocol, 10, 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, clock := range []int64{10, 19} {
		if _, err := VerifyCapabilityToken(ctx, store, grant.Signature, subject, class, run, protocol, clock); err != nil {
			t.Fatalf("valid capability at clock %d: %v", clock, err)
		}
	}
	cases := []struct {
		name                string
		subject, class, run cid.Cid
		protocol            cid.Cid
		clock               int64
	}{
		{"wrong subject", otherSubject, class, run, protocol, 10},
		{"wrong class", subject, otherClass, run, protocol, 10},
		{"wrong run", subject, class, otherRun, protocol, 10},
		{"wrong protocol", subject, class, run, otherProtocol, 10},
		{"before interval", subject, class, run, protocol, 9},
		{"at expiry", subject, class, run, protocol, 20},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, err := VerifyCapabilityToken(ctx, store, grant.Signature, test.subject, test.class, test.run, test.protocol, test.clock)
			assertMachineCode(t, err, ErrorInvalidObservation)
		})
	}
	tokenSignature, err := SignCASObject(ctx, store, conformancePrivateKey("wrong-issuer"), grant.Token.CID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = VerifyCapabilityToken(ctx, store, tokenSignature.CID, subject, class, run, protocol, 10)
	assertMachineCode(t, err, ErrorInvalidObservation)
}

func TestV2AssemblyRejectsMismatchedDeclarations(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := BootstrapISA(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	role, err := PutRoleDefinition(ctx, store, "worker")
	if err != nil {
		t.Fatal(err)
	}
	result := putRawBlock(t, ctx, store, []byte("result"))
	halt := buildActionOpcode(t, ctx, store, builtins, "halt", role.CID, map[string]Value{
		isaActionKey: Text(string(ISAActionHalt)), isaResultKey: Link(result),
	})
	valid := ISAAssembly{
		ISA: builtins.ISA, Instructions: []ISAInstruction{{Opcode: halt.CID}}, Roles: []cid.Cid{role.CID},
	}
	validImage, err := AssembleISAProgram(ctx, store, valid)
	if err != nil {
		t.Fatal(err)
	}

	wrongISA := valid
	wrongISA.ISA = putRawBlock(t, ctx, store, []byte("another ISA"))
	_, err = AssembleISAProgram(ctx, store, wrongISA)
	assertMachineCode(t, err, ErrorUnsupportedProfile)
	descriptorBytes, err := store.Get(ctx, validImage.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	descriptor, err := decodeISAProgram(validImage.Descriptor, descriptorBytes, builtins.Protocols)
	if err != nil {
		t.Fatal(err)
	}
	descriptor.ISA = wrongISA.ISA
	slots, err := encodeISAProgram(descriptor)
	if err != nil {
		t.Fatal(err)
	}
	forgedDescriptor, err := putGrid(ctx, store, builtins.Protocols.Program, slots...)
	if err != nil {
		t.Fatal(err)
	}
	_, err = LoadISAProgram(ctx, store, forgedDescriptor)
	assertMachineCode(t, err, ErrorUnsupportedProfile)

	class := putRawBlock(t, ctx, store, []byte("effect class"))
	request := putRawBlock(t, ctx, store, []byte("effect request"))
	reply := putRawBlock(t, ctx, store, []byte("effect reply"))
	effect, err := PutSideEffectProtocol(ctx, store, SideEffectProtocol{
		Name: "work", RequestProtocol: request, ReplyProtocol: reply, CapabilityClass: class,
	})
	if err != nil {
		t.Fatal(err)
	}
	missingClass := valid
	missingClass.SideEffects = []cid.Cid{effect.CID}
	_, err = AssembleISAProgram(ctx, store, missingClass)
	assertMachineCode(t, err, ErrorInvalidProgram)

	otherClass := putRawBlock(t, ctx, store, []byte("effect class 2"))
	otherRequest := putRawBlock(t, ctx, store, []byte("effect request 2"))
	otherReply := putRawBlock(t, ctx, store, []byte("effect reply 2"))
	duplicateName, err := PutSideEffectProtocol(ctx, store, SideEffectProtocol{
		Name: "work", RequestProtocol: otherRequest, ReplyProtocol: otherReply, CapabilityClass: otherClass,
	})
	if err != nil {
		t.Fatal(err)
	}
	duplicateEffects := valid
	duplicateEffects.SideEffects = []cid.Cid{effect.CID, duplicateName.CID}
	duplicateEffects.Capabilities = []cid.Cid{class, otherClass}
	_, err = AssembleISAProgram(ctx, store, duplicateEffects)
	assertMachineCode(t, err, ErrorInvalidProgram)

	duplicateOpcode := buildActionOpcode(t, ctx, store, builtins, "halt", role.CID, map[string]Value{
		isaActionKey: Text(string(ISAActionHalt)), isaResultKey: Link(otherClass),
	})
	duplicateOpcodes := valid
	duplicateOpcodes.Instructions = append(duplicateOpcodes.Instructions, ISAInstruction{Opcode: duplicateOpcode.CID})
	_, err = AssembleISAProgram(ctx, store, duplicateOpcodes)
	assertMachineCode(t, err, ErrorInvalidProgram)

	_, err = PutSideEffectProtocol(ctx, store, SideEffectProtocol{
		Name: "bad-contract", RequestProtocol: request, ReplyProtocol: request, CapabilityClass: class,
	})
	if err == nil {
		t.Fatal("accepted identical request and reply contracts")
	}
}

func TestISALocalBoundsAndRoleChecks(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := BootstrapISA(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	worker, err := PutRoleDefinition(ctx, store, "worker")
	if err != nil {
		t.Fatal(err)
	}
	other, err := PutRoleDefinition(ctx, store, "other")
	if err != nil {
		t.Fatal(err)
	}
	result := putRawBlock(t, ctx, store, []byte("complete"))
	continueOpcode := buildActionOpcode(t, ctx, store, builtins, "continue", worker.CID, map[string]Value{
		isaActionKey: Text(string(ISAActionContinue)),
	})
	haltOpcode := buildActionOpcode(t, ctx, store, builtins, "halt", worker.CID, map[string]Value{
		isaActionKey: Text(string(ISAActionHalt)), isaResultKey: Link(result),
	})
	image, err := AssembleISAProgram(ctx, store, ISAAssembly{
		ISA: builtins.ISA, Instructions: []ISAInstruction{{Opcode: continueOpcode.CID}, {Opcode: haltOpcode.CID}},
		Roles: []cid.Cid{worker.CID, other.CID},
	})
	if err != nil {
		t.Fatal(err)
	}
	state, err := PutStateForProfile(ctx, store, builtins.Kernel.Protocols.Profile, State{Data: map[string]Value{"value": Int(1)}})
	if err != nil {
		t.Fatal(err)
	}
	private := conformancePrivateKey("runner")
	agent, err := PutAgentPublicKey(ctx, store, private.Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	nonce := putRawBlock(t, ctx, store, []byte("bounded-run"))
	run, err := PutISARunContext(ctx, store, ISARunContext{
		Nonce: nonce, Program: image.Descriptor, InitialState: state,
		Roles: []RoleBinding{{Role: worker.CID, Agent: agent}, {Role: other.CID, Agent: agent}},
	})
	if err != nil {
		t.Fatal(err)
	}
	machine, err := LoadISAProgram(ctx, store, image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}

	_, err = machine.RunISASegment(ctx, ISAStepRequest{
		Run: run.CID, PC: image.Entry, State: state, Role: worker.CID,
		Limits: ISALimits{MaxSegmentSteps: 1},
	})
	assertMachineCode(t, err, ErrorInvalidBudget)
	_, err = machine.StepISAProgram(ctx, ISAStepRequest{
		Run: run.CID, PC: image.Entry, State: state, Role: worker.CID,
		Limits: ISALimits{MaxInputBytes: 1},
	})
	assertMachineCode(t, err, ErrorInvalidState)
	_, err = machine.StepISAProgram(ctx, ISAStepRequest{
		Run: run.CID, PC: image.Entry, State: state, Role: worker.CID,
		Limits: ISALimits{MaxOutputBytes: 1},
	})
	assertMachineCode(t, err, ErrorInvalidBudget)
	_, err = machine.StepISAProgram(ctx, ISAStepRequest{
		Run: run.CID, PC: image.Entry, State: state, Role: other.CID,
	})
	assertMachineCode(t, err, ErrorInvalidProgram)

	closure, err := WorkflowClosureCIDs(ctx, store, run.CID)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := BuildTransferBundle(ctx, store, run.CID, closure)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "bounded-run.car")
	if err := WriteTransferCARv2(ctx, bundle, path); err != nil {
		t.Fatal(err)
	}
	disk, err := OpenDirectoryStore(filepath.Join(t.TempDir(), "runner"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ImportTransferCARv2(ctx, path, disk); err != nil {
		t.Fatal(err)
	}
	_, err = RunAgentOnce(ctx, AgentRunner{
		Store: disk, PrivateKey: private, Limits: ISALimits{MaxSegmentSteps: 1},
	}, AgentRunRequest{Program: image.Descriptor, Run: run.CID, Role: worker.CID, Clock: 1})
	assertMachineCode(t, err, ErrorInvalidBudget)
	head, err := disk.ReadAcceptedHead(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if head.Defined() {
		t.Fatalf("failed bounded run advanced local head to %s", head)
	}
}

func TestDirectoryStoreAcceptedHeadRace(t *testing.T) {
	ctx := context.Background()
	store, err := OpenDirectoryStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	private := conformancePrivateKey("history")
	agent, err := PutAgentPublicKey(ctx, store, private.Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	role, err := PutRoleDefinition(ctx, store, "role")
	if err != nil {
		t.Fatal(err)
	}
	program := putDirectoryRaw(t, ctx, store, []byte("program"))
	run := putDirectoryRaw(t, ctx, store, []byte("run"))
	pc := putDirectoryRaw(t, ctx, store, []byte("pc"))
	state := putDirectoryRaw(t, ctx, store, []byte("state"))
	first := putSignedTransition(t, ctx, store, private, AgentTransition{
		Agent: agent, Role: role.CID, Program: program, Run: run, PC: pc,
		StateBefore: state, Outcome: ISAActionHalt, StateAfter: state, Clock: 1,
	})
	if err := store.CompareAndSwapAcceptedHead(ctx, cid.Undef, first); err != nil {
		t.Fatal(err)
	}
	candidates := []cid.Cid{
		putSignedTransition(t, ctx, store, private, AgentTransition{
			Agent: agent, Role: role.CID, Previous: first, Program: program, Run: run, PC: pc,
			StateBefore: state, Outcome: ISAActionHalt, StateAfter: state, Clock: 2,
		}),
		putSignedTransition(t, ctx, store, private, AgentTransition{
			Agent: agent, Role: role.CID, Previous: first, Program: program, Run: run, PC: pc,
			StateBefore: state, Outcome: ISAActionHalt, StateAfter: state, Clock: 3,
		}),
	}
	var wait sync.WaitGroup
	errorsByCandidate := make([]error, len(candidates))
	for index, candidate := range candidates {
		wait.Add(1)
		go func() {
			defer wait.Done()
			errorsByCandidate[index] = store.CompareAndSwapAcceptedHead(ctx, first, candidate)
		}()
	}
	wait.Wait()
	successes := 0
	for _, err := range errorsByCandidate {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("accepted-head race successes = %d, want 1 (%v)", successes, errorsByCandidate)
	}
	head, err := store.ReadAcceptedHead(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !head.Equals(candidates[0]) && !head.Equals(candidates[1]) {
		t.Fatalf("accepted head = %s, want one candidate", head)
	}
	if err := store.CompareAndSwapAcceptedHead(ctx, first, candidates[0]); err == nil {
		t.Fatal("stale accepted-head update succeeded")
	}
}

func TestISAProgramCARv2HasExactClosure(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	closure, err := ISAProgramClosureCIDs(ctx, store, workflow.Image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := BuildTransferBundle(ctx, store, workflow.Image.Descriptor, closure)
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	exactPath := filepath.Join(directory, "exact.car")
	if err := WriteTransferCARv2(ctx, expected, exactPath); err != nil {
		t.Fatal(err)
	}
	if err := VerifyTransferCARv2(ctx, exactPath, expected); err != nil {
		t.Fatal(err)
	}

	missing := expected
	missing.Blocks = append([]AssemblyBlock(nil), expected.Blocks[1:]...)
	if missing.Blocks[0].CID.Equals(missing.Root) {
		missing.Blocks = append([]AssemblyBlock(nil), expected.Blocks[:len(expected.Blocks)-1]...)
	}
	if err := VerifyTransferCARv2(ctx, exactPath, missing); err == nil {
		t.Fatal("exact CAR verified against a missing-member closure")
	}

	extraCID := putRawBlock(t, ctx, store, []byte("unlisted CAR member"))
	extra, err := BuildTransferBundle(ctx, store, workflow.Image.Descriptor, append(closure, extraCID))
	if err != nil {
		t.Fatal(err)
	}
	extraPath := filepath.Join(directory, "extra.car")
	if err := WriteTransferCARv2(ctx, extra, extraPath); err != nil {
		t.Fatal(err)
	}
	if err := VerifyTransferCARv2(ctx, extraPath, expected); err == nil {
		t.Fatal("CAR with an unlisted member verified as the exact program closure")
	}
}

func assertMachineCode(t *testing.T, err error, want ErrorCode) {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want %s", want)
	}
	var machineErr *MachineError
	if !errors.As(err, &machineErr) || machineErr.Code != want {
		t.Fatalf("error = %v, want machine code %s", err, want)
	}
}

func conformancePrivateKey(name string) ed25519.PrivateKey {
	seed := sha256.Sum256([]byte("specdot/isa-conformance/" + name))
	return ed25519.NewKeyFromSeed(seed[:])
}

func putDirectoryRaw(t *testing.T, ctx context.Context, store Store, data []byte) cid.Cid {
	t.Helper()
	return putRawBlock(t, ctx, store, data)
}

func putSignedTransition(t *testing.T, ctx context.Context, store Store, private ed25519.PrivateKey, value AgentTransition) cid.Cid {
	t.Helper()
	if !value.Limits.Defined() {
		limits, err := PutExecutionLimits(ctx, store, DefaultISALimits())
		if err != nil {
			t.Fatal(err)
		}
		value.Limits = limits.CID
	}
	transition, err := PutAgentTransition(ctx, store, value)
	if err != nil {
		t.Fatal(err)
	}
	signature, err := SignAgentTransition(ctx, store, private, transition)
	if err != nil {
		t.Fatal(err)
	}
	return signature.CID
}
