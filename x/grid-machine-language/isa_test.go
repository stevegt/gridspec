package gridmachine

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"os"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/gridwire"
)

func TestExactISARequestHandoffAndResume(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := BootstrapISA(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	again, err := BootstrapISA(ctx, store)
	if err != nil || !again.ISA.Equals(builtins.ISA) {
		t.Fatalf("ISA identity is not deterministic: %s %s %v", builtins.ISA, again.ISA, err)
	}
	buyer, err := PutRoleDefinition(ctx, store, "buyer")
	if err != nil {
		t.Fatal(err)
	}
	accounting, err := PutRoleDefinition(ctx, store, "accounting")
	if err != nil {
		t.Fatal(err)
	}
	capabilityClass := putRawBlock(t, ctx, store, []byte("reserve-funds-capability-class"))
	requestProtocol := putRawBlock(t, ctx, store, []byte("reserve-funds-request-v1"))
	replyProtocol := putRawBlock(t, ctx, store, []byte("reserve-funds-reply-v1"))
	effect, err := PutSideEffectProtocol(ctx, store, SideEffectProtocol{
		Name: "reserve-funds", RequestProtocol: requestProtocol,
		ReplyProtocol: replyProtocol, CapabilityClass: capabilityClass,
	})
	if err != nil {
		t.Fatal(err)
	}
	payload := putRawBlock(t, ctx, store, []byte("order-17"))
	result := putRawBlock(t, ctx, store, []byte("complete"))

	handoffAccounting := buildActionOpcode(t, ctx, store, builtins, "handoff-accounting", buyer.CID, map[string]Value{
		isaActionKey: Text(string(ISAActionHandoff)), isaRoleKey: Link(accounting.CID),
	})
	requestFunds := buildActionOpcode(t, ctx, store, builtins, "request-funds", accounting.CID, map[string]Value{
		isaActionKey: Text(string(ISAActionRequest)), isaSideEffectKey: Link(effect.CID), isaPayloadKey: Link(payload),
	})
	handoffBuyer := buildActionOpcode(t, ctx, store, builtins, "handoff-buyer", accounting.CID, map[string]Value{
		isaActionKey: Text(string(ISAActionHandoff)), isaRoleKey: Link(buyer.CID),
	})
	halt := buildActionOpcode(t, ctx, store, builtins, "complete-order", buyer.CID, map[string]Value{
		isaActionKey: Text(string(ISAActionHalt)), isaResultKey: Link(result),
	})
	image, err := AssembleISAProgram(ctx, store, ISAAssembly{
		ISA: builtins.ISA, Instructions: []ISAInstruction{
			{Opcode: handoffAccounting.CID}, {Opcode: requestFunds.CID},
			{Opcode: handoffBuyer.CID}, {Opcode: halt.CID},
		},
		Roles: []cid.Cid{buyer.CID, accounting.CID}, SideEffects: []cid.Cid{effect.CID},
		Capabilities: []cid.Cid{capabilityClass},
	})
	if err != nil {
		t.Fatal(err)
	}
	initialState, err := PutStateForProfile(ctx, store, builtins.Kernel.Protocols.Profile, State{Data: map[string]Value{"order": Link(payload)}})
	if err != nil {
		t.Fatal(err)
	}
	_, buyerPrivate, _ := ed25519.GenerateKey(nil)
	_, accountingPrivate, _ := ed25519.GenerateKey(nil)
	buyerKey, _ := PutAgentPublicKey(ctx, store, buyerPrivate.Public().(ed25519.PublicKey))
	accountingKey, _ := PutAgentPublicKey(ctx, store, accountingPrivate.Public().(ed25519.PublicKey))
	nonce := putRawBlock(t, ctx, store, []byte("run-17"))
	run, err := PutISARunContext(ctx, store, ISARunContext{
		Nonce: nonce, Program: image.Descriptor, InitialState: initialState,
		Roles: []RoleBinding{{Role: buyer.CID, Agent: buyerKey}, {Role: accounting.CID, Agent: accountingKey}},
	})
	if err != nil {
		t.Fatal(err)
	}
	limits, err := PutExecutionLimits(ctx, store, DefaultISALimits())
	if err != nil {
		t.Fatal(err)
	}
	machine, err := LoadISAProgram(ctx, store, image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	first, err := machine.RunISASegment(ctx, ISAStepRequest{
		Run: run.CID, PC: image.Entry, State: initialState, Role: buyer.CID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.Kind != ISAActionHandoff || !first.Role.Equals(accounting.CID) {
		t.Fatalf("first outcome = %#v", first)
	}
	transition, err := PutAgentTransition(ctx, store, AgentTransition{
		Agent: buyerKey, Role: buyer.CID, Program: image.Descriptor, Run: run.CID,
		PC: first.PC, StateBefore: initialState, Outcome: first.Kind,
		StateAfter: first.State, Continuation: first.Continuation, Limits: limits.CID, Clock: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	acceptance, err := SignAgentTransition(ctx, store, buyerPrivate, transition)
	if err != nil {
		t.Fatal(err)
	}
	handoff, err := PutRoleHandoffMessage(ctx, store, image.Descriptor, run.CID, acceptance.CID, first.Continuation, accounting.CID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := machine.ResumeISAProgram(ctx, ISAResumeRequest{
		Run: run.CID, Continuation: first.Continuation, Message: handoff, Role: accounting.CID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Kind != ISAActionRequest || !second.Protocol.Equals(effect.CID) {
		t.Fatalf("second outcome = %#v", second)
	}
	replyPayload := putRawBlock(t, ctx, store, []byte("funds-reserved"))
	reply, err := PutSideEffectReply(ctx, store, second.Message, SideEffectSuccess, replyPayload)
	if err != nil {
		t.Fatal(err)
	}
	third, err := machine.ResumeISAProgram(ctx, ISAResumeRequest{
		Run: run.CID, Continuation: second.Continuation, Message: reply, Role: accounting.CID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if third.Kind != ISAActionHandoff || !third.Role.Equals(buyer.CID) {
		t.Fatalf("third outcome = %#v", third)
	}
	transition, err = PutAgentTransition(ctx, store, AgentTransition{
		Agent: accountingKey, Role: accounting.CID, Program: image.Descriptor, Run: run.CID,
		Incoming: reply, PC: third.PC, StateBefore: second.State, Outcome: third.Kind,
		StateAfter: third.State, Continuation: third.Continuation, Limits: limits.CID, Clock: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	acceptance, err = SignAgentTransition(ctx, store, accountingPrivate, transition)
	if err != nil {
		t.Fatal(err)
	}
	handoff, err = PutRoleHandoffMessage(ctx, store, image.Descriptor, run.CID, acceptance.CID, third.Continuation, buyer.CID)
	if err != nil {
		t.Fatal(err)
	}
	final, err := machine.ResumeISAProgram(ctx, ISAResumeRequest{
		Run: run.CID, Continuation: third.Continuation, Message: handoff, Role: buyer.CID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if final.Kind != ISAActionHalt || !final.Result.Equals(result) {
		t.Fatalf("final outcome = %#v", final)
	}
}

func TestOrderWorkflowAssemblyRoundTrip(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	wantSource, err := os.ReadFile("testdata/order-fulfillment-v2.gridasm")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseISAAssembly(wantSource)
	if err != nil {
		t.Fatalf("parse maintained source: %v", err)
	}
	if parsed.Source == nil || len(parsed.Source.Opcodes) != 28 || len(parsed.Source.Roles) != 6 || len(parsed.Source.SideEffects) != 11 {
		t.Fatalf("maintained source is not self-contained: %#v", parsed.Source)
	}
	cleanImage, err := AssembleISAText(ctx, store, wantSource)
	if err != nil {
		t.Fatalf("assemble maintained source in empty store: %v", err)
	}
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	linkedSource, err := DisassembleISAProgram(ctx, store, workflow.Image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	linked, err := ParseISAAssembly(linkedSource)
	if err != nil {
		t.Fatalf("parse linked disassembly: %v\n%s", err, linkedSource)
	}
	reassembled, err := AssembleISAProgram(ctx, store, linked)
	if err != nil {
		t.Fatalf("reassemble linked disassembly: %v\n%s", err, linkedSource)
	}
	if !reassembled.Descriptor.Equals(workflow.Image.Descriptor) {
		t.Fatalf("linked round trip descriptor = %s, want %s", reassembled.Descriptor, workflow.Image.Descriptor)
	}
	pins := map[string]struct {
		got  cid.Cid
		want string
	}{
		"ISA":     {workflow.Builtins.ISA, "bagtsaeraszqxlvxdknhnfxx7imftslmuw7asbkcc3ypniufhcz6hbm3pibyq"},
		"program": {workflow.Image.Descriptor, "bagtsaerafzulza3dk6cx2fbno6kifhqdxingohzws4sp5h5sgy6g2xmnmn6q"},
		"head":    {workflow.Image.Head, "bagtsaeraa3voj63cziy7oikgnkjk67tj62adv35l5dl3bjoawryf2iuwgqeq"},
		"entry":   {workflow.Image.Entry, "bagtsaeradyy3jn2z7b2okmcuja6o52y5urepxz4ac4xjn3lmdcy3u5qkfptq"},
		"control": {workflow.Image.Control, "bagtsaeraxv3wbfrcjlx5peu7jwim4l25qipginkxpf35al6462wi2hximyca"},
	}
	if !cleanImage.Descriptor.Equals(workflow.Image.Descriptor) {
		t.Fatalf("clean source assembly = %s, bootstrap = %s", cleanImage.Descriptor, workflow.Image.Descriptor)
	}
	for name, pin := range pins {
		if pin.got.String() != pin.want {
			t.Fatalf("%s CID = %s, want %s", name, pin.got, pin.want)
		}
	}
	if len(workflow.Roles) != 6 || len(workflow.SideEffects) != 11 {
		t.Fatalf("unexpected workflow boundaries: %d roles, %d side effects", len(workflow.Roles), len(workflow.SideEffects))
	}
}

func TestOrderWorkflowHasNoGeneratedFallback(t *testing.T) {
	_, err := bootstrapOrderWorkflow(context.Background(), cas.NewMemory(), nil)
	if err == nil {
		t.Fatal("nil gridasm source unexpectedly generated an order workflow")
	}
}

func TestOrderWorkflowOpcodeBodyControlsProgramIdentity(t *testing.T) {
	source, err := os.ReadFile("testdata/order-fulfillment-v2.gridasm")
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Replace(
		source,
		[]byte(`constant text("accounting-reserve-request")`),
		[]byte(`constant text("accounting-reserve-request-changed")`),
		1,
	)
	if bytes.Equal(source, changed) {
		t.Fatal("test did not change an opcode body")
	}
	original, err := AssembleISAText(context.Background(), cas.NewMemory(), source)
	if err != nil {
		t.Fatal(err)
	}
	modified, err := AssembleISAText(context.Background(), cas.NewMemory(), changed)
	if err != nil {
		t.Fatal(err)
	}
	if modified.Descriptor.Equals(original.Descriptor) {
		t.Fatal("changing gridasm opcode logic did not change the program CID")
	}
}

func buildActionOpcode(t *testing.T, ctx context.Context, store Store, builtins ISABuiltins, name string, role cid.Cid, bindings map[string]Value) ISAOpcode {
	t.Helper()
	module := func(name string) cid.Cid {
		value, ok := builtins.Kernel.Module(name)
		if !ok {
			t.Fatalf("missing module %s", name)
		}
		return value
	}
	keys := []string{isaRoleKey, isaSideEffectKey, isaPayloadKey, isaResultKey, isaNextKey, isaActionKey}
	instructions := make([]Instruction, 0, len(bindings)*2)
	for _, key := range keys {
		value, found := bindings[key]
		if !found {
			continue
		}
		instructions = append(instructions,
			Instruction{Opcode: module("constant"), Operands: []Value{value}},
			Instruction{Opcode: module("global-put"), Operands: []Value{Text(key)}},
		)
	}
	opcode, err := BuildISAOpcode(ctx, store, builtins.ISA, name, role, nil, instructions, nil)
	if err != nil {
		t.Fatal(err)
	}
	return opcode
}

func putRawBlock(t *testing.T, ctx context.Context, store Store, data []byte) cid.Cid {
	t.Helper()
	blockCID, err := gridwire.RawCID(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, blockCID, data); err != nil {
		t.Fatal(err)
	}
	return blockCID
}
