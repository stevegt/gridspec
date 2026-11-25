package gridmachine

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/gridwire"
)

func TestAssemblyCARv2RoundTripAndSemanticVerification(t *testing.T) {
	ctx := context.Background()
	source := cas.NewMemory()
	builtins, err := BootstrapV1(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	result, err := assembleDetached(ctx, source, Assembly{
		Profile: builtins.Protocols.Profile, Environment: builtins.Protocols.Environment,
		StaticData: builtins.StaticData,
		Instructions: []Instruction{
			{Opcode: mustV1Module(t, builtins, "constant"), Operands: []Value{List(Text("portable"), Int(2))}},
			{Opcode: mustV1Module(t, builtins, "list-len")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	sourceCID, err := gridwire.RawCID([]byte("test Gridasm source"))
	if err != nil {
		t.Fatal(err)
	}
	compilerCID, err := gridwire.RawCID([]byte("test Gridasm compiler"))
	if err != nil {
		t.Fatal(err)
	}
	result.BuildInputs, err = appendCompileStep(BuildInputs{}, []cid.Cid{sourceCID}, compilerCID)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "program.car")
	if err := WriteAssemblyCARv2(ctx, source, result, path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("CAR mode = %o, want 600", info.Mode().Perm())
	}
	carBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	extracted, err := ExtractBuildInputs(carBytes)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := EncodeBuildInputs(extracted)
	if err != nil {
		t.Fatal(err)
	}
	wantEncoded, err := EncodeBuildInputs(result.BuildInputs)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(encoded, wantEncoded) {
		t.Fatalf("CARv2 build inputs = %x, want %x", encoded, wantEncoded)
	}
	if err := VerifyAssemblyCARv2(ctx, source, result, path); err != nil {
		t.Fatal(err)
	}
	fresh := cas.NewMemory()
	image, err := ImportAssemblyCARv2(ctx, path, fresh)
	if err != nil {
		t.Fatal(err)
	}
	if !image.Descriptor.Equals(result.Image.Descriptor) {
		t.Fatalf("imported descriptor = %s, want %s", image.Descriptor, result.Image.Descriptor)
	}
	if _, err := Load(ctx, fresh, image.Descriptor); err != nil {
		t.Fatal(err)
	}
	if err := WriteAssemblyCARv2(ctx, source, result, path); err == nil {
		t.Fatal("second write unexpectedly replaced an existing path")
	}
}

func TestImportAssemblyCARv2AcceptsLegacyOneRoot(t *testing.T) {
	ctx := context.Background()
	source := cas.NewMemory()
	builtins, err := Bootstrap(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	result, err := assembleDetached(ctx, source, Assembly{
		Environment: builtins.Protocols.Environment, StaticData: builtins.StaticData,
		Instructions: []Instruction{{Opcode: builtins.Constant, Operands: []Value{Int(1)}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	closure, roots, err := assemblyClosure(ctx, source, result)
	if err != nil {
		t.Fatal(err)
	}
	if len(roots) != 1 {
		t.Fatalf("legacy assembly roots = %d, want 1", len(roots))
	}
	path := filepath.Join(t.TempDir(), "legacy.car")
	if err := WriteTransferCARv2(ctx, TransferBundle{Root: roots[0], Blocks: closure}, path); err != nil {
		t.Fatal(err)
	}
	image, err := ImportAssemblyCARv2(ctx, path, cas.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	if !image.Descriptor.Equals(result.Image.Descriptor) {
		t.Fatalf("legacy descriptor = %s, want %s", image.Descriptor, result.Image.Descriptor)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ExtractBuildInputs(data); !errors.Is(err, errBuildInputsMissing) {
		t.Fatalf("legacy build-input extraction error = %v", err)
	}
}

func TestAssemblyCARv2LeavesInterruptedPathAndRejectsCorruption(t *testing.T) {
	ctx := context.Background()
	source := cas.NewMemory()
	builtins, err := Bootstrap(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	result, err := assembleDetached(ctx, source, Assembly{
		Environment: builtins.Protocols.Environment, StaticData: builtins.StaticData,
		Instructions: []Instruction{{Opcode: builtins.Constant, Operands: []Value{Int(1)}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	sourceCID, err := gridwire.RawCID([]byte("corruption-test Gridasm source"))
	if err != nil {
		t.Fatal(err)
	}
	compilerCID, err := gridwire.RawCID([]byte("corruption-test Gridasm compiler"))
	if err != nil {
		t.Fatal(err)
	}
	result.BuildInputs, err = appendCompileStep(BuildInputs{}, []cid.Cid{sourceCID}, compilerCID)
	if err != nil {
		t.Fatal(err)
	}
	interrupted := filepath.Join(t.TempDir(), "interrupted.car")
	canceled := pathCancelContext{Context: ctx, path: interrupted}
	if err := WriteAssemblyCARv2(canceled, source, result, interrupted); err == nil {
		t.Fatal("canceled write unexpectedly succeeded")
	}
	if _, err := os.Stat(interrupted); err != nil {
		t.Fatalf("interrupted caller-owned path was not preserved: %v", err)
	}

	path := filepath.Join(t.TempDir(), "corrupt.car")
	if err := WriteAssemblyCARv2(ctx, source, result, path); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	position := info.Size() / 2
	byteAt := []byte{0}
	if _, err := file.ReadAt(byteAt, position); err != nil {
		t.Fatal(err)
	}
	byteAt[0] ^= 0xff
	if _, err := file.WriteAt(byteAt, position); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportAssemblyCARv2(ctx, path, cas.NewMemory()); err == nil {
		t.Fatal("corrupt CARv2 unexpectedly imported")
	}
}

type pathCancelContext struct {
	context.Context
	path string
}

func (ctx pathCancelContext) Err() error {
	if _, err := os.Stat(ctx.path); err == nil {
		return context.Canceled
	}
	return nil
}
