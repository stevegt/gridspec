package gridmachine

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
)

// Both coordinators run on the same frozen v1 substrate, but the second
// coordinator rejects continue. It is not a new promise-native micro-ISA.
func TestPluralExactISAReferenceExecutor(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := BootstrapISA(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	standard, err := Load(ctx, store, builtins.ISA)
	if err != nil {
		t.Fatal(err)
	}
	module := func(name string) cid.Cid {
		t.Helper()
		value, ok := builtins.Kernel.Module(name)
		if !ok {
			t.Fatalf("missing module %s", name)
		}
		return value
	}
	coordinatorSource := Assembly{
		Profile:     builtins.Kernel.Protocols.Profile,
		Environment: builtins.Kernel.Protocols.Environment,
		StaticData:  standard.descriptor.StaticData,
		Instructions: []Instruction{
			{Opcode: module("global-get"), Operands: []Value{Text(isaActionKey)}},
			{Opcode: module("constant"), Operands: []Value{Text("halt")}},
			{Opcode: module("equal")},
			{Opcode: module("branch-if"), Operands: []Value{Text("valid")}},
			{Opcode: module("global-get"), Operands: []Value{Text("grid.invalid-action")}},
			{Opcode: module("constant"), Operands: []Value{Bool(true)}},
		},
		Labels: []Label{{Name: "valid", Index: 5}},
	}
	alternate, err := Assemble(ctx, store, coordinatorSource)
	if err != nil {
		t.Fatal(err)
	}
	if alternate.Descriptor.Equals(builtins.ISA) {
		t.Fatal("distinct coordinators have the same identity")
	}
	assemble := func(isa cid.Cid, firstAction string) (ISAImage, error) {
		source := fmt.Sprintf(
			"#!gridasm/v2\n\n.isa cid(%q)\n.entry @0\n"+
				".import constant = cid(%q)\n.import global-put = cid(%q)\n"+
				".role role-worker = text(\"worker\")\n"+
				".opcode first role-worker\n    constant text(%q)\n    global-put text(\"grid.action\")\n.end\n"+
				".opcode finish role-worker\n    constant text(\"halt\")\n    global-put text(\"grid.action\")\n.end\n"+
				".text\n    first\n    finish\n",
			isa.String(), module("constant").String(), module("global-put").String(), firstAction)
		return AssembleISAText(ctx, store, []byte(source))
	}
	standardImage, err := assemble(builtins.ISA, "continue")
	if err != nil {
		t.Fatal(err)
	}
	alternateImage, err := assemble(alternate.Descriptor, "halt")
	if err != nil {
		t.Fatal(err)
	}
	rejectedImage, err := assemble(alternate.Descriptor, "continue")
	if err != nil {
		t.Fatal(err)
	}
	if standardImage.Descriptor.Equals(alternateImage.Descriptor) {
		t.Fatal("program identities did not bind their selected ISA")
	}

	run := func(image ISAImage, wantISA cid.Cid) (ISAOutcome, error) {
		t.Helper()
		// Transport the exact program closure to a fresh store; do not
		// bootstrap the alternate coordinator in the recipient.
		closure, err := ISAProgramClosureCIDs(ctx, store, image.Descriptor)
		if err != nil {
			t.Fatal(err)
		}
		recipient := cas.NewMemory()
		for _, block := range closure {
			data, err := store.Get(ctx, block)
			if err != nil {
				t.Fatal(err)
			}
			if err := recipient.Put(ctx, block, data); err != nil {
				t.Fatal(err)
			}
		}
		machine, err := LoadISAProgram(ctx, recipient, image.Descriptor)
		if err != nil {
			t.Fatal(err)
		}
		if !machine.descriptor.ISA.Equals(wantISA) {
			t.Fatal("loaded a different ISA")
		}
		for _, opcode := range machine.opcodes {
			if !opcode.ISA.Equals(wantISA) {
				t.Fatal("source opcode selected a different ISA")
			}
		}
		role := machine.descriptor.Roles[0]
		private := conformancePrivateKey("plural-isa-worker")
		agent, err := PutAgentPublicKey(ctx, recipient, private.Public().(ed25519.PublicKey))
		if err != nil {
			t.Fatal(err)
		}
		initial, err := PutStateForProfile(ctx, recipient, builtins.Kernel.Protocols.Profile, State{})
		if err != nil {
			t.Fatal(err)
		}
		nonce := putRawBlock(t, ctx, recipient, []byte("plural-isa-run"))
		run, err := PutISARunContext(ctx, recipient, ISARunContext{
			Nonce: nonce, Program: image.Descriptor, InitialState: initial,
			Roles: []RoleBinding{{Role: role, Agent: agent}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return machine.RunISASegment(ctx, ISAStepRequest{
			Run: run.CID, PC: image.Entry, State: initial, Role: role,
		})
	}
	for _, fixture := range []struct {
		image ISAImage
		isa   cid.Cid
	}{
		{standardImage, builtins.ISA},
		{alternateImage, alternate.Descriptor},
	} {
		outcome, err := run(fixture.image, fixture.isa)
		if err != nil || outcome.Kind != ISAActionHalt {
			t.Fatalf("expected halt for %s: %#v, %v", fixture.isa, outcome, err)
		}
		linked, err := DisassembleISAProgram(ctx, store, fixture.image.Descriptor)
		if err != nil {
			t.Fatal(err)
		}
		roundTrip, err := AssembleISAText(ctx, store, linked)
		if err != nil || !roundTrip.Descriptor.Equals(fixture.image.Descriptor) {
			t.Fatalf("round trip changed identity: %v", err)
		}
	}
	_, err = run(rejectedImage, alternate.Descriptor)
	assertMachineCode(t, err, ErrorUnsupportedOpcode)

	// An opcode for the standard coordinator must not be accepted as an
	// opcode of the alternate one, even though the ABI is the same.
	standardMachine, err := LoadISAProgram(ctx, store, standardImage.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	_, err = AssembleISAProgram(ctx, store, ISAAssembly{
		ISA: alternate.Descriptor, Roles: standardMachine.descriptor.Roles,
		Instructions: []ISAInstruction{{Opcode: standardMachine.descriptor.Opcodes[0]}},
	})
	assertMachineCode(t, err, ErrorUnsupportedProfile)

	// A runnable v1 program without the exact v2 protocol commitment is
	// not an admissible v2 coordinator.
	coordinatorSource.StaticData = builtins.Kernel.StaticData
	incompatible, err := Assemble(ctx, store, coordinatorSource)
	if err != nil {
		t.Fatal(err)
	}
	_, err = assemble(incompatible.Descriptor, "halt")
	assertMachineCode(t, err, ErrorUnsupportedProfile)
}
