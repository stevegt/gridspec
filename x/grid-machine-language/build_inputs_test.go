package gridmachine

import (
	"bytes"
	"errors"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

func TestBuildInputsEncodeAndExtractFromSupportedBytes(t *testing.T) {
	sourceA, err := gridwire.RawCID([]byte("source-a"))
	if err != nil {
		t.Fatal(err)
	}
	sourceB, err := gridwire.RawCID([]byte("source-b"))
	if err != nil {
		t.Fatal(err)
	}
	compilerA, err := gridwire.RawCID([]byte("compiler-a"))
	if err != nil {
		t.Fatal(err)
	}
	compilerB, err := gridwire.RawCID([]byte("compiler-b"))
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := appendCompileStep(BuildInputs{}, []cid.Cid{sourceB, sourceA}, compilerA)
	if err != nil {
		t.Fatal(err)
	}
	inputs, err = appendCompileStep(inputs, []cid.Cid{sourceB}, compilerB)
	if err != nil {
		t.Fatal(err)
	}

	encoded, err := EncodeBuildInputs(inputs)
	if err != nil {
		t.Fatal(err)
	}
	text, err := embedBuildInputsText([]byte("package main\n"), "//", inputs)
	if err != nil {
		t.Fatal(err)
	}
	native, err := embedBuildInputsTrailer([]byte{0x7f, 'E', 'L', 'F'}, inputs)
	if err != nil {
		t.Fatal(err)
	}
	wasm, err := embedBuildInputsWASM([]byte{0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00}, inputs)
	if err != nil {
		t.Fatal(err)
	}

	for name, artifact := range map[string][]byte{
		"record": encoded,
		"text":   text,
		"native": native,
		"wasm":   wasm,
	} {
		t.Run(name, func(t *testing.T) {
			got, extractErr := ExtractBuildInputs(artifact)
			if extractErr != nil {
				t.Fatal(extractErr)
			}
			gotBytes, encodeErr := EncodeBuildInputs(got)
			if encodeErr != nil {
				t.Fatal(encodeErr)
			}
			if !bytes.Equal(gotBytes, encoded) {
				t.Fatalf("extracted record differs\n got: %x\nwant: %x", gotBytes, encoded)
			}
		})
	}
	if !inputs.Steps[0].Sources[0].Equals(sourceA) || !inputs.Steps[0].Sources[1].Equals(sourceB) {
		t.Fatalf("sources were not CID-sorted: %#v", inputs.Steps[0].Sources)
	}
}

func TestBuildInputsRejectMissingMalformedAndDuplicateRecords(t *testing.T) {
	source, err := gridwire.RawCID([]byte("source"))
	if err != nil {
		t.Fatal(err)
	}
	compiler, err := gridwire.RawCID([]byte("compiler"))
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := appendCompileStep(BuildInputs{}, []cid.Cid{source}, compiler)
	if err != nil {
		t.Fatal(err)
	}
	text, err := embedBuildInputsText([]byte("const value = 1;\n"), "//", inputs)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := ExtractBuildInputs([]byte("const value = 1;\n")); !errors.Is(err, errBuildInputsMissing) {
		t.Fatalf("missing record error = %v", err)
	}
	if _, err := ExtractBuildInputs(append(bytes.Clone(text), text...)); err == nil {
		t.Fatal("duplicate text records were accepted")
	}
	malformedText := append(bytes.Clone(text[:len(text)-1]), []byte("!\n")...)
	if _, err := ExtractBuildInputs(malformedText); err == nil {
		t.Fatal("text following an embedded record was accepted")
	}
	truncated := append(bytes.Clone(text), []byte(buildInputsMarker)...)
	if _, err := ExtractBuildInputs(truncated); err == nil {
		t.Fatal("truncated text record was accepted")
	}
	duplicates := BuildInputs{Steps: []CompileStep{{Sources: []cid.Cid{source, source}, Compiler: compiler}}}
	if _, err := EncodeBuildInputs(duplicates); err == nil {
		t.Fatal("duplicate source CIDs were accepted")
	}
	native, err := embedBuildInputsTrailer([]byte{0x7f, 'E', 'L', 'F'}, inputs)
	if err != nil {
		t.Fatal(err)
	}
	native[len(native)-len(buildInputsTrailerMagic)-1] = 0xff
	if _, err := ExtractBuildInputs(native); err == nil {
		t.Fatal("corrupt native trailer was accepted")
	}
	wasm, err := embedBuildInputsWASM([]byte{0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00}, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := embedBuildInputsWASM(wasm, inputs); err == nil {
		t.Fatal("duplicate WebAssembly section was accepted")
	}
}
