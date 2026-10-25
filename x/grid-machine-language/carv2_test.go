package gridmachine

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/promisegrid/gridspec/internal/cas"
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
	info, _ := file.Stat()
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
