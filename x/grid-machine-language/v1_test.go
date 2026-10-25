package gridmachine

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/promisegrid/gridspec/internal/cas"
)

func TestV1ListsCallsAndCanonicalRoundTrip(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := BootstrapV1(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	assembly := Assembly{
		Profile: builtins.Protocols.Profile, Environment: builtins.Protocols.Environment,
		StaticData: builtins.StaticData,
		Instructions: []Instruction{
			{Opcode: mustV1Module(t, builtins, "constant"), Operands: []Value{Int(5)}},
			{Opcode: mustV1Module(t, builtins, "call"), Operands: []Value{Text("double")}},
			{Opcode: mustV1Module(t, builtins, "global-put"), Operands: []Value{Text("answer")}},
			{Opcode: mustV1Module(t, builtins, "jump"), Operands: []Value{Text("end")}},
			{Opcode: mustV1Module(t, builtins, "dup")},
			{Opcode: mustV1Module(t, builtins, "int-add")},
			{Opcode: mustV1Module(t, builtins, "return")},
			{Opcode: mustV1Module(t, builtins, "global-get"), Operands: []Value{Text("answer")}},
			{Opcode: mustV1Module(t, builtins, "constant"), Operands: []Value{List(Int(1), List(Text("nested")))}},
		},
		Labels: []Label{{Name: "double", Index: 4}, {Name: "end", Index: 7}},
	}
	image, err := Assemble(ctx, store, assembly)
	if err != nil {
		t.Fatal(err)
	}
	run, err := Run(ctx, store, RunRequest{Descriptor: image.Descriptor, Fuel: 10_000})
	if err != nil {
		t.Fatal(err)
	}
	if run.Outcome.Kind != OutcomeHalt || len(run.State.Frames) != 0 || len(run.State.Stack) != 2 {
		t.Fatalf("unexpected run result: %#v %#v", run.Outcome, run.State)
	}
	if run.State.Stack[0].Kind != ValueInt || run.State.Stack[0].Int != 10 || run.State.Stack[1].Kind != ValueList {
		t.Fatalf("unexpected final stack: %#v", run.State.Stack)
	}
	source, err := Disassemble(ctx, store, image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(source, []byte(assemblyHeaderV1+"\n")) || !bytes.Contains(source, []byte("list(i64(1), list(text(\"nested\")))")) {
		t.Fatalf("unexpected canonical v1 source:\n%s", source)
	}
	reassembled, err := AssembleText(ctx, store, source)
	if err != nil {
		t.Fatal(err)
	}
	if !reassembled.Descriptor.Equals(image.Descriptor) {
		t.Fatalf("descriptor = %s, want %s", reassembled.Descriptor, image.Descriptor)
	}
}

func TestV1LimitsFuelAndNoAssemblerEscapeOpcode(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := BootstrapV1(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	for name := range builtins.Modules {
		if strings.Contains(name, "gridasm") || strings.Contains(name, "assembler") || strings.Contains(name, "host") || strings.Contains(name, "effect") {
			t.Fatalf("v1 bootstrap contains privileged module %q", name)
		}
	}
	tooManyFrames := State{Frames: make([]Frame, maxCallFrames+1)}
	if _, err := PutStateForProfile(ctx, store, builtins.Protocols.Profile, tooManyFrames); err == nil {
		t.Fatal("state with too many frames was accepted")
	}
	deep := Null()
	for index := 0; index < maxValueNesting+1; index++ {
		deep = List(deep)
	}
	if _, err := PutStateForProfile(ctx, store, builtins.Protocols.Profile, State{Stack: []Value{deep}}); err == nil {
		t.Fatal("over-nested value was accepted")
	}
	image, err := Assemble(ctx, store, Assembly{
		Profile: builtins.Protocols.Profile, Environment: builtins.Protocols.Environment,
		StaticData: builtins.StaticData,
		Instructions: []Instruction{
			{Opcode: mustV1Module(t, builtins, "constant"), Operands: []Value{Bytes([]byte("metered"))}},
			{Opcode: mustV1Module(t, builtins, "text-decode-utf8")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := Run(ctx, store, RunRequest{Descriptor: image.Descriptor, Fuel: 8})
	if err != nil {
		t.Fatal(err)
	}
	if run.Outcome.Kind != OutcomeExhausted || len(run.State.Stack) != 1 || run.State.Stack[0].Kind != ValueBytes {
		t.Fatalf("variable operation was not exhausted transactionally: %#v %#v", run.Outcome, run.State)
	}
	oversized := append([]byte(assemblyHeaderV1+"\n"), bytes.Repeat([]byte("x"), maxSourceBytes)...)
	_, err = ParseAssembly(oversized)
	var sourceErr *AssemblyError
	if !errors.As(err, &sourceErr) || sourceErr.Code != "source-too-large" {
		t.Fatalf("oversized source error = %v", err)
	}
}
