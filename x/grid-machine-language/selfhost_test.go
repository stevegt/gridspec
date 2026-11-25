package gridmachine

import (
	"bytes"
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/gridwire"
)

func TestGridAssemblerBootstrapsV0V1AndItself(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	v0, err := Bootstrap(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("v0 bootstrapped")
	v1, err := BootstrapV1(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("v1 bootstrapped")
	assemblerSource, assemblerImage, err := GridAssemblerSource(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	sourceCID, err := gridwire.RawCID(assemblerSource)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("assembler bootstrapped: %d source bytes, source %s, descriptor %s", len(assemblerSource), sourceCID, assemblerImage.Descriptor)

	tests := []Assembly{
		{
			Environment: v0.Protocols.Environment, StaticData: v0.StaticData,
			Instructions: []Instruction{{Opcode: v0.Constant, Operands: []Value{Int(7)}}},
		},
		{
			Profile: v1.Protocols.Profile, Environment: v1.Protocols.Environment, StaticData: v1.StaticData,
			Instructions: []Instruction{
				{Opcode: mustV1Module(t, v1, "constant"), Operands: []Value{List(Int(1), Text("two"))}},
				{Opcode: mustV1Module(t, v1, "list-len")},
			},
		},
	}
	var v0Source []byte
	for index, assembly := range tests {
		t.Logf("case %d direct", index)
		direct, err := assembleDetached(ctx, store, assembly)
		if err != nil {
			t.Fatalf("direct %d: %v", index, err)
		}
		if err := direct.Materialize(ctx, store); err != nil {
			t.Fatalf("materialize %d: %v", index, err)
		}
		source, err := Disassemble(ctx, store, direct.Image.Descriptor)
		if err != nil {
			t.Fatalf("disassemble %d: %v", index, err)
		}
		if index == 0 {
			v0Source = append([]byte(nil), source...)
		}
		got, err := AssembleWithProgram(ctx, store, assemblerImage.Descriptor, source, 100_000_000)
		if err != nil {
			t.Fatalf("self-host %d: %v", index, err)
		}
		compiledSource, err := gridwire.RawCID(source)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.BuildInputs.Steps) != 1 ||
			!got.BuildInputs.Steps[0].Compiler.Equals(assemblerImage.Descriptor) ||
			len(got.BuildInputs.Steps[0].Sources) != 1 ||
			!got.BuildInputs.Steps[0].Sources[0].Equals(compiledSource) {
			t.Fatalf("self-host %d build inputs = %#v", index, got.BuildInputs)
		}
		assertAssemblyResultsEqual(t, got, direct)
	}
	noncanonical := []byte(strings.Replace(string(v0Source), "\n.text\n\n", "\n.text\n\n; authored comment\n", 1))
	if _, err := ParseAssembly(noncanonical); err != nil {
		t.Fatalf("Go authored-source parser rejected its documented comment: %v", err)
	}
	_, err = AssembleWithProgram(ctx, store, assemblerImage.Descriptor, noncanonical, 100_000_000)
	var sourceErr *AssemblyError
	if !errors.As(err, &sourceErr) {
		t.Fatalf("self-hosted canonical parser error = %v, want AssemblyError", err)
	}

	self, err := AssembleWithProgram(ctx, store, assemblerImage.Descriptor, assemblerSource, 1_000_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if !self.Image.Descriptor.Equals(assemblerImage.Descriptor) {
		t.Fatalf("self descriptor = %s, want %s", self.Image.Descriptor, assemblerImage.Descriptor)
	}
	assemblerAssembly, err := ParseAssembly(assemblerSource)
	if err != nil {
		t.Fatal(err)
	}
	directSelf, err := assembleDetached(ctx, store, assemblerAssembly)
	if err != nil {
		t.Fatal(err)
	}
	assertAssemblyResultsEqual(t, self, directSelf)
}

func TestAssemblyResultRequiresExactClosure(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := Bootstrap(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	result, err := assembleDetached(ctx, store, Assembly{
		Environment: builtins.Protocols.Environment, StaticData: builtins.StaticData,
		Instructions: []Instruction{{Opcode: builtins.Constant, Operands: []Value{Int(7)}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	missing := result
	missing.Required = append([]cid.Cid(nil), result.Required[1:]...)
	if err := validateAssemblyResultClosure(ctx, store, missing); err == nil {
		t.Fatal("result with an omitted dependency was accepted")
	}
	extraBytes := []byte("unreachable dependency")
	extraCID, err := gridwire.RawCID(extraBytes)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, extraCID, extraBytes); err != nil {
		t.Fatal(err)
	}
	extra := result
	extra.Required = uniqueSortedCIDs(append(append([]cid.Cid(nil), result.Required...), extraCID))
	if err := validateAssemblyResultClosure(ctx, store, extra); err == nil {
		t.Fatal("result with an unreachable dependency was accepted")
	}
	extraBlock := result
	extraBlock.Blocks = append([]AssemblyBlock(nil), result.Blocks...)
	extraBlock.Blocks = append(extraBlock.Blocks, AssemblyBlock{CID: extraCID, Data: extraBytes})
	sort.Slice(extraBlock.Blocks, func(left, right int) bool {
		return bytes.Compare(extraBlock.Blocks[left].CID.Bytes(), extraBlock.Blocks[right].CID.Bytes()) < 0
	})
	if err := validateAssemblyResultClosure(ctx, store, extraBlock); err == nil {
		t.Fatal("result with an unreachable generated block was accepted")
	}
}

func mustV1Module(t *testing.T, builtins BuiltinsV1, name string) cid.Cid {
	t.Helper()
	module, ok := builtins.Module(name)
	if !ok {
		t.Fatalf("missing v1 module %q", name)
	}
	return module
}

func assertAssemblyResultsEqual(t *testing.T, got, want AssemblyResult) {
	t.Helper()
	if !got.Image.Descriptor.Equals(want.Image.Descriptor) || len(got.Blocks) != len(want.Blocks) || len(got.Required) != len(want.Required) {
		t.Fatalf("assembly result shape differs\n got %#v\nwant %#v", got.Image, want.Image)
	}
	for index := range want.Blocks {
		if !got.Blocks[index].CID.Equals(want.Blocks[index].CID) || !bytes.Equal(got.Blocks[index].Data, want.Blocks[index].Data) {
			t.Fatalf("block %d differs", index)
		}
	}
	for index := range want.Required {
		if !got.Required[index].Equals(want.Required[index]) {
			t.Fatalf("required CID %d differs", index)
		}
	}
}
