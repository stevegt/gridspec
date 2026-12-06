package gridmachine

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
)

// TestStackAndRegisterISAReferenceExecutor uses only the existing portable
// v1 instructions for computation. Go constructs fixtures and checks results.
func TestStackAndRegisterISAReferenceExecutor(t *testing.T) {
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
	op := func(name string, operands ...Value) Instruction {
		t.Helper()
		module, ok := builtins.Kernel.Module(name)
		if !ok {
			t.Fatalf("missing frozen module %q", name)
		}
		return Instruction{Opcode: module, Operands: operands}
	}
	makeCoordinator := func(mode string) cid.Cid {
		t.Helper()
		image, err := Assemble(ctx, store, Assembly{
			Profile:     builtins.Kernel.Protocols.Profile,
			Environment: builtins.Kernel.Protocols.Environment,
			StaticData:  standard.descriptor.StaticData,
			Instructions: []Instruction{
				op("global-get", Text("demo.mode")),
				op("constant", Text(mode)),
				op("equal"),
				op("branch-if", Text("check-action")),
				op("global-get", Text("grid.invalid-action")),
				op("global-get", Text(isaActionKey)),
				op("constant", Text("continue")),
				op("equal"),
				op("branch-if", Text("valid")),
				op("global-get", Text(isaActionKey)),
				op("constant", Text("halt")),
				op("equal"),
				op("branch-if", Text("valid")),
				op("global-get", Text("grid.invalid-action")),
				op("constant", Bool(true)),
			},
			Labels: []Label{{Name: "check-action", Index: 5}, {Name: "valid", Index: 14}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return image.Descriptor
	}
	stackISA := makeCoordinator("stack")
	registerISA := makeCoordinator("register")
	if stackISA.Equals(registerISA) || stackISA.Equals(builtins.ISA) || registerISA.Equals(builtins.ISA) {
		t.Fatal("three coordinator identities must differ")
	}
	role, err := PutRoleDefinition(ctx, store, "arithmetic-worker")
	if err != nil {
		t.Fatal(err)
	}
	build := func(isa cid.Cid, name string, types []string, action string, body ...Instruction) cid.Cid {
		t.Helper()
		body = append(body, op("constant", Text(action)), op("global-put", Text(isaActionKey)))
		opcode, err := BuildISAOpcode(ctx, store, isa, name, role.CID, types, body, nil)
		if err != nil {
			t.Fatal(err)
		}
		return opcode.CID
	}
	operand := func() []Instruction {
		return []Instruction{
			op("global-get", Text(isaOperandsKey)),
			op("constant", Int(0)),
			op("list-get"),
		}
	}
	push := build(stackISA, "push", []string{"int64"}, "continue", operand()...)
	add := build(stackISA, "add", nil, "continue", op("int-add"))
	stackHalt := build(stackISA, "halt", nil, "halt")
	movR1 := build(registerISA, "mov-r1", []string{"int64"}, "continue",
		append(operand(), op("global-put", Text("r1")))...)
	movR2 := build(registerISA, "mov-r2", []string{"int64"}, "continue",
		append(operand(), op("global-put", Text("r2")))...)
	addR3 := build(registerISA, "add-r3", nil, "continue",
		op("global-get", Text("r1")), op("global-get", Text("r2")),
		op("int-add"), op("global-put", Text("r3")))
	registerHalt := build(registerISA, "halt", nil, "halt")

	assemble := func(isa cid.Cid, imports, instructions string) ISAImage {
		t.Helper()
		source := fmt.Sprintf("#!gridasm/v2\n\n.isa cid(%q)\n.entry @0\n.import worker = cid(%q)\n%s.role worker\n.text\n%s",
			isa.String(), role.CID.String(), imports, instructions)
		image, err := AssembleISAText(ctx, store, []byte(source))
		if err != nil {
			t.Fatal(err)
		}
		rendered, err := DisassembleISAProgram(ctx, store, image.Descriptor)
		if err != nil {
			t.Fatal(err)
		}
		roundTrip, err := AssembleISAText(ctx, store, rendered)
		if err != nil || !roundTrip.Descriptor.Equals(image.Descriptor) {
			t.Fatalf("identity changed on round trip: %v", err)
		}
		return image
	}
	importLine := func(name string, block cid.Cid) string {
		return fmt.Sprintf(".import %s = cid(%q)\n", name, block.String())
	}
	stackImports := importLine("push", push) + importLine("add", add) + importLine("halt", stackHalt)
	registerImports := importLine("mov-r1", movR1) + importLine("mov-r2", movR2) +
		importLine("add-r3", addR3) + importLine("halt", registerHalt)

	private := conformancePrivateKey("arithmetic-worker")
	agent, err := PutAgentPublicKey(ctx, store, private.Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	execute := func(image ISAImage, mode string) ([]State, error) {
		t.Helper()
		machine, err := LoadISAProgram(ctx, store, image.Descriptor)
		if err != nil {
			t.Fatal(err)
		}
		initial, err := PutStateForProfile(ctx, store, builtins.Kernel.Protocols.Profile,
			State{Data: map[string]Value{"demo.mode": Text(mode)}})
		if err != nil {
			t.Fatal(err)
		}
		nonce := putRawBlock(t, ctx, store, []byte("arithmetic-"+mode))
		run, err := PutISARunContext(ctx, store, ISARunContext{
			Nonce: nonce, Program: image.Descriptor, InitialState: initial,
			Roles: []RoleBinding{{Role: role.CID, Agent: agent}},
		})
		if err != nil {
			t.Fatal(err)
		}
		pc, state := image.Entry, initial
		var trace []State
		for i := 0; i < len(image.Instructions); i++ {
			outcome, err := machine.StepISAProgram(ctx, ISAStepRequest{
				Run: run.CID, PC: pc, State: state, Role: role.CID,
			})
			if err != nil {
				return nil, err
			}
			decoded, err := getState(ctx, store, builtins.Kernel.Protocols, outcome.State)
			if err != nil {
				t.Fatal(err)
			}
			trace = append(trace, decoded)
			if i == len(image.Instructions)-1 {
				if outcome.Kind != ISAActionHalt || !outcome.Result.Equals(outcome.State) {
					t.Fatalf("expected halt with state result: %#v", outcome)
				}
			} else if outcome.Kind != ISAActionContinue {
				t.Fatalf("expected continue at %d: %#v", i, outcome)
			}
			pc, state = outcome.NextPC, outcome.State
		}
		return trace, nil
	}
	checkInts := func(stack []Value, want ...int64) {
		t.Helper()
		if len(stack) != len(want) {
			t.Fatalf("stack length %d, want %d", len(stack), len(want))
		}
		for i, n := range want {
			if stack[i].Kind != ValueInt || stack[i].Int != n {
				t.Fatalf("value %d = %#v, want %d", i, stack[i], n)
			}
		}
	}
	for _, pair := range [][3]int64{{10, 20, 30}, {-7, 12, 5}} {
		stackImage := assemble(stackISA, stackImports,
			fmt.Sprintf("    push i64(%d)\n    push i64(%d)\n    add\n    halt\n", pair[0], pair[1]))
		registerImage := assemble(registerISA, registerImports,
			fmt.Sprintf("    mov-r1 i64(%d)\n    mov-r2 i64(%d)\n    add-r3\n    halt\n", pair[0], pair[1]))
		if stackImage.Descriptor.Equals(registerImage.Descriptor) {
			t.Fatal("distinct machines produced the same program identity")
		}
		stackTrace, err := execute(stackImage, "stack")
		if err != nil {
			t.Fatal(err)
		}
		checkInts(stackTrace[0].Stack, pair[0])
		checkInts(stackTrace[1].Stack, pair[0], pair[1])
		checkInts(stackTrace[2].Stack, pair[2])
		checkInts(stackTrace[3].Stack, pair[2])
		registerTrace, err := execute(registerImage, "register")
		if err != nil {
			t.Fatal(err)
		}
		for _, state := range registerTrace {
			checkInts(state.Stack)
		}
		checkInts([]Value{registerTrace[0].Data["r1"]}, pair[0])
		checkInts([]Value{registerTrace[1].Data["r1"], registerTrace[1].Data["r2"]}, pair[0], pair[1])
		checkInts([]Value{registerTrace[2].Data["r3"], registerTrace[3].Data["r3"]}, pair[2], pair[2])
		_, err = execute(stackImage, "register")
		assertMachineCode(t, err, ErrorUnsupportedOpcode)
		_, err = execute(registerImage, "stack")
		assertMachineCode(t, err, ErrorUnsupportedOpcode)
		t.Logf("stack and register ISA results: %d + %d = %d", pair[0], pair[1], pair[2])
	}
	t.Logf("stack ISA: %s; register ISA: %s", stackISA, registerISA)
}
