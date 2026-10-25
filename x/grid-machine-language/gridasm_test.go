package gridmachine

import (
	"bytes"
	"errors"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/cas"
	"github.com/promisegrid/gridspec/internal/gridwire"
)

func TestGridAssemblyGoldenRoundTrip(t *testing.T) {
	ctx, store, _, _ := testMachineStore(t)
	source, err := os.ReadFile("testdata/program-v0.gridasm")
	if err != nil {
		t.Fatal(err)
	}
	image, err := AssembleText(ctx, store, source)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := Disassemble(ctx, store, image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(canonical, source) {
		t.Fatalf("canonical disassembly differs from golden\n--- got ---\n%s--- want ---\n%s", canonical, source)
	}
	reassembled, err := AssembleText(ctx, store, canonical)
	if err != nil {
		t.Fatal(err)
	}
	if !reassembled.Descriptor.Equals(image.Descriptor) {
		t.Fatalf("descriptor = %s, want %s", reassembled.Descriptor, image.Descriptor)
	}
}

func TestGridAssemblyPreservesProgramIdentityAndValues(t *testing.T) {
	ctx, store, builtins, linked := testMachineStore(t)
	capabilityBytes := []byte("gridasm-test-capability")
	capability, err := gridwire.RawCID(capabilityBytes)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, capability, capabilityBytes); err != nil {
		t.Fatal(err)
	}
	values := []Value{
		Null(), Bool(false), Bool(true), Int(math.MinInt64), Int(math.MaxInt64),
		Text("line one\nline two; snowman ☃ and \"quotes\""),
		Bytes(nil), Bytes([]byte{0x00, 0xde, 0xad, 0xff}), Link(linked),
	}
	instructions := make([]Instruction, 0, len(values)+3)
	for _, value := range values {
		instructions = append(instructions, Instruction{Opcode: builtins.Constant, Operands: []Value{value}})
	}
	instructions = append(instructions,
		Instruction{Opcode: builtins.Constant, Operands: []Value{Int(7)}},
		Instruction{Opcode: builtins.Constant, Operands: []Value{Int(7)}},
		Instruction{Opcode: builtins.BranchIf, Operands: []Value{Text("taken")}},
		Instruction{Opcode: builtins.Constant, Operands: []Value{Text("done")}},
	)
	image, err := Assemble(ctx, store, Assembly{
		Environment:  builtins.Protocols.Environment,
		StaticData:   builtins.StaticData,
		Entry:        2,
		Instructions: instructions,
		Labels: []Label{
			{Name: "taken", Index: len(instructions) - 1},
			{Name: "also here", Index: len(instructions) - 1},
			{Name: "雪", Index: len(instructions) - 1},
		},
		Capabilities: []cid.Cid{capability},
	})
	if err != nil {
		t.Fatal(err)
	}

	source, err := Disassemble(ctx, store, image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)
	if strings.Contains(text, ".import op0") || !strings.Contains(text, ".import constant = cid\"") ||
		!strings.Contains(text, ".import branch-if = cid\"") {
		t.Fatalf("unexpected import syntax:\n%s", text)
	}
	if !strings.HasSuffix(text, "\n") || strings.HasSuffix(text, "\n\n") {
		t.Fatalf("canonical source must have exactly one final newline:\n%q", text)
	}
	wantLabels := ".label text(\"also here\")\n.label text(\"taken\")\n.label text(\"雪\")\n"
	if !strings.Contains(text, wantLabels) {
		t.Fatalf("labels are not canonical:\n%s", text)
	}
	parsed, err := ParseAssembly(source)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Entry != 2 || len(parsed.Instructions) != len(instructions) || len(parsed.Labels) != 3 {
		t.Fatalf("unexpected parsed assembly: entry=%d instructions=%d labels=%d", parsed.Entry, len(parsed.Instructions), len(parsed.Labels))
	}
	for index, want := range values {
		got := parsed.Instructions[index].Operands[0]
		assertAssemblyValue(t, got, want)
	}
	reassembled, err := AssembleText(ctx, store, source)
	if err != nil {
		t.Fatal(err)
	}
	if !reassembled.Descriptor.Equals(image.Descriptor) {
		t.Fatalf("descriptor = %s, want %s", reassembled.Descriptor, image.Descriptor)
	}
	again, err := Disassemble(ctx, store, reassembled.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again, source) {
		t.Fatalf("disassembly is not idempotent\n--- first ---\n%s--- second ---\n%s", source, again)
	}

	missingBytes := []byte("missing-descriptor")
	missing, _ := gridwire.RawCID(missingBytes)
	_, err = Disassemble(ctx, store, missing)
	assertMachineError(t, err, ErrorMissingBlock)
	_, err = Disassemble(ctx, &corruptStore{Store: store, target: image.Descriptor}, image.Descriptor)
	assertMachineError(t, err, ErrorCorruptBlock)
	_, err = AssembleText(ctx, cas.NewMemory(), source)
	assertMachineError(t, err, ErrorMissingBlock)
}

func TestGridAssemblyDisambiguatesDuplicateOpcodeNames(t *testing.T) {
	ctx, store, builtins, _ := testMachineStore(t)
	secondConstant, err := putOpcodeModule(ctx, store, builtins.Protocols, opcodeModule{
		Profile: builtins.Protocols.Profile, Name: "constant",
		OperandTypes: []string{"any"}, Effect: "pure", Fuel: 2,
		Body: moduleBody{Operation: "push-operand"},
	})
	if err != nil {
		t.Fatal(err)
	}
	image, err := Assemble(ctx, store, Assembly{
		Environment: builtins.Protocols.Environment, StaticData: builtins.StaticData,
		Instructions: []Instruction{
			{Opcode: builtins.Constant, Operands: []Value{Int(1)}},
			{Opcode: secondConstant, Operands: []Value{Int(2)}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	source, err := Disassemble(ctx, store, image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)
	if !strings.Contains(text, ".import constant = cid\"") ||
		!strings.Contains(text, ".import constant.2 = cid\"") {
		t.Fatalf("duplicate opcode names were not disambiguated:\n%s", text)
	}
	reassembled, err := AssembleText(ctx, store, source)
	if err != nil {
		t.Fatal(err)
	}
	if !reassembled.Descriptor.Equals(image.Descriptor) {
		t.Fatalf("descriptor = %s, want %s", reassembled.Descriptor, image.Descriptor)
	}
}

func TestGridAssemblyAuthoredConveniences(t *testing.T) {
	ctx, store, builtins, _ := testMachineStore(t)
	source := strings.Join([]string{
		assemblyHeader,
		"",
		".profile " + renderAssemblyCID(builtins.Protocols.Profile),
		".environment " + renderAssemblyCID(builtins.Protocols.Environment),
		".static " + renderAssemblyCID(builtins.StaticData),
		".entry start",
		".import push = " + renderAssemblyCID(builtins.Constant),
		"",
		".text",
		"",
		"start:",
		"    push text(\"semicolon; remains text\") ; this is a comment",
		"",
	}, "\n")
	image, err := AssembleText(ctx, store, []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := Disassemble(ctx, store, image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	text := string(canonical)
	if !strings.Contains(text, ".entry @0\n") || !strings.Contains(text, ".label text(\"start\")\n") || strings.Contains(text, "; this is a comment") {
		t.Fatalf("authored conveniences were not canonicalized:\n%s", text)
	}
}

func TestGridAssemblyDiagnostics(t *testing.T) {
	ctx, store, builtins, otherCID := testMachineStore(t)
	capabilityBytes := []byte("diagnostic-capability")
	capability, _ := gridwire.RawCID(capabilityBytes)
	if err := store.Put(ctx, capability, capabilityBytes); err != nil {
		t.Fatal(err)
	}
	image, err := Assemble(ctx, store, Assembly{
		Environment: builtins.Protocols.Environment,
		StaticData:  builtins.StaticData,
		Instructions: []Instruction{
			{Opcode: builtins.Constant, Operands: []Value{Int(-42)}},
			{Opcode: builtins.BranchIf, Operands: []Value{Text("also here")}},
			{Opcode: builtins.Constant, Operands: []Value{Text("done")}},
		},
		Labels:       []Label{{Name: "also here", Index: 2}},
		Capabilities: []cid.Cid{capability},
	})
	if err != nil {
		t.Fatal(err)
	}
	canonicalBytes, err := Disassemble(ctx, store, image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	canonical := string(canonicalBytes)
	profileLine := ".profile " + renderAssemblyCID(builtins.Protocols.Profile) + "\n"
	staticLine := ".static " + renderAssemblyCID(builtins.StaticData) + "\n"
	capabilityLine := ".capability " + renderAssemblyCID(capability) + "\n"
	constantImport := canonicalImportLine(t, canonical, builtins.Constant.String())
	labelLine := ".label text(\"also here\")\n"
	textAt := strings.Index(canonical, "\n.text\n")
	if textAt < 0 {
		t.Fatal("canonical source has no text section")
	}

	tests := []struct {
		name   string
		code   string
		source string
	}{
		{name: "header", code: "invalid-header", source: strings.Replace(canonical, assemblyHeader, "#!gridasm/v1", 1)},
		{name: "missing core directive", code: "unexpected-token", source: strings.Replace(canonical, staticLine, "", 1)},
		{name: "duplicate directive", code: "duplicate-directive", source: strings.Replace(canonical, profileLine, profileLine+profileLine, 1)},
		{name: "unsupported profile", code: "unsupported-profile", source: strings.Replace(canonical, renderAssemblyCID(builtins.Protocols.Profile), renderAssemblyCID(otherCID), 1)},
		{name: "invalid cid", code: "invalid-cid", source: strings.Replace(canonical, renderAssemblyCID(builtins.Protocols.Environment), "cid\"not-a-cid\"", 1)},
		{name: "old import syntax", code: "unexpected-token", source: strings.Replace(canonical, constantImport, ".import opcode "+renderAssemblyCID(builtins.Constant)+" as op0\n", 1)},
		{name: "duplicate alias", code: "duplicate-alias", source: strings.Replace(canonical, constantImport, constantImport+constantImport, 1)},
		{name: "duplicate import", code: "duplicate-import", source: strings.Replace(canonical, constantImport, constantImport+strings.Replace(constantImport, ".import "+strings.Fields(constantImport)[1], ".import duplicate", 1), 1)},
		{name: "unknown alias", code: "unknown-alias", source: strings.Replace(canonical, "    "+strings.Fields(constantImport)[1]+" i64(-42)", "    absent i64(-42)", 1)},
		{name: "unused import", code: "unused-import", source: canonical[:textAt] + "\n.import unused = " + renderAssemblyCID(builtins.StatePut) + canonical[textAt:]},
		{name: "duplicate label", code: "duplicate-label", source: strings.Replace(canonical, labelLine, labelLine+labelLine, 1)},
		{name: "unknown entry label", code: "unknown-entry-label", source: strings.Replace(canonical, ".entry @0", ".entry absent", 1)},
		{name: "entry out of range", code: "entry-out-of-range", source: strings.Replace(canonical, ".entry @0", ".entry @999", 1)},
		{name: "invalid value", code: "invalid-value", source: strings.Replace(canonical, "i64(-42)", "i64(nope)", 1)},
		{name: "unterminated string", code: "invalid-value", source: strings.Replace(canonical, "text(\"done\")", "text(\"unterminated; still text)", 1)},
		{name: "duplicate capability", code: "duplicate-capability", source: strings.Replace(canonical, capabilityLine, capabilityLine+capabilityLine, 1)},
		{name: "missing text", code: "missing-directive", source: canonical[:textAt] + "\n"},
		{name: "trailing label", code: "invalid-label", source: canonical + ".label text(\"trailing\")\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := ParseAssembly([]byte(test.source))
			var sourceErr *AssemblyError
			if !errors.As(err, &sourceErr) {
				t.Fatalf("error = %v, want AssemblyError %s", err, test.code)
			}
			if sourceErr.Code != test.code {
				t.Fatalf("code = %q, want %q: %v", sourceErr.Code, test.code, err)
			}
			if sourceErr.Line < 1 || sourceErr.Column < 1 || sourceErr.Message == "" {
				t.Fatalf("incomplete diagnostic: %#v", sourceErr)
			}
		})
	}
}

func canonicalImportLine(t *testing.T, source, module string) string {
	t.Helper()
	for _, line := range strings.SplitAfter(source, "\n") {
		if strings.HasPrefix(line, ".import ") && strings.Contains(line, module) {
			return line
		}
	}
	t.Fatalf("no import for %s in:\n%s", module, source)
	return ""
}

func assertAssemblyValue(t *testing.T, got, want Value) {
	t.Helper()
	if got.Kind != want.Kind || got.Bool != want.Bool || got.Int != want.Int || got.Text != want.Text ||
		!bytes.Equal(got.Bytes, want.Bytes) || !sameCID(got.CID, want.CID) {
		t.Fatalf("value = %#v, want %#v", got, want)
	}
}
