package gridmachine

import (
	"context"
	"fmt"

	"github.com/ipfs/go-cid"
)

// BuildISAOpcode assembles a frozen-v1 executable and wraps it as a runnable
// opcode artifact for the selected ISA.
func BuildISAOpcode(
	ctx context.Context,
	store Store,
	isa cid.Cid,
	name string,
	role cid.Cid,
	operandTypes []string,
	instructions []Instruction,
	labels []Label,
) (ISAOpcode, error) {
	if store == nil || !isa.Defined() || len(instructions) == 0 {
		return ISAOpcode{}, fmt.Errorf("store, ISA, and opcode instructions are required")
	}
	kernel, err := BootstrapV1(ctx, store)
	if err != nil {
		return ISAOpcode{}, err
	}
	image, err := Assemble(ctx, store, Assembly{
		Profile: kernel.Protocols.Profile, Environment: kernel.Protocols.Environment,
		StaticData: kernel.StaticData, Instructions: instructions, Labels: labels,
	})
	if err != nil {
		return ISAOpcode{}, err
	}
	return PutISAOpcode(ctx, store, ISAOpcode{
		ISA: isa, Name: name, Executable: image.Descriptor, Role: role,
		OperandTypes: append([]string(nil), operandTypes...),
	})
}
