package gridmachine

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"

	"github.com/promisegrid/gridspec/internal/gridwire"
)

const (
	// GridAssemblerSourceCIDV1 pins the canonical v1 assembler source bytes.
	GridAssemblerSourceCIDV1 = "bafkreifi3loyaxvz3jyhjlhqp5mwfvjnme7f2ruv23tytrn3wcf57jqsf4"
	// GridAssemblerDescriptorCIDV1 pins the executable v1 assembler image.
	GridAssemblerDescriptorCIDV1 = "bagtsaera46tajj6t75rkbqkgskvobf4nikabmljomutnhk3yfpkuipeka2dq"
)

//go:embed grid-assembler-v1.gridasm
var gridAssemblerSourceV1 []byte

// BootstrapGridAssembler uses the Go bootstrap assembler to assemble the
// checked-in canonical Grid assembly source. The resulting v1 program uses
// only ordinary portable v1 microcode and can subsequently assemble itself.
func BootstrapGridAssembler(ctx context.Context, store Store) (Image, error) {
	if _, err := BootstrapV1(ctx, store); err != nil {
		return Image{}, err
	}
	sourceCID, err := gridwire.RawCID(gridAssemblerSourceV1)
	if err != nil {
		return Image{}, err
	}
	if sourceCID.String() != GridAssemblerSourceCIDV1 {
		return Image{}, fmt.Errorf("grid assembler source changed: got %s, pinned %s", sourceCID, GridAssemblerSourceCIDV1)
	}
	image, err := AssembleText(ctx, store, gridAssemblerSourceV1)
	if err != nil {
		return Image{}, fmt.Errorf("assemble checked-in Grid assembler source: %w", err)
	}
	if image.Descriptor.String() != GridAssemblerDescriptorCIDV1 {
		return Image{}, fmt.Errorf("grid assembler descriptor changed: got %s, pinned %s", image.Descriptor, GridAssemblerDescriptorCIDV1)
	}
	canonical, err := Disassemble(ctx, store, image.Descriptor)
	if err != nil {
		return Image{}, err
	}
	if !bytes.Equal(canonical, gridAssemblerSourceV1) {
		return Image{}, fmt.Errorf("checked-in Grid assembler source is not canonical")
	}
	return image, nil
}

// GridAssemblerSource returns an independent copy of the checked-in canonical
// assembler source and its bootstrapped image.
func GridAssemblerSource(ctx context.Context, store Store) ([]byte, Image, error) {
	image, err := BootstrapGridAssembler(ctx, store)
	if err != nil {
		return nil, Image{}, err
	}
	return append([]byte(nil), gridAssemblerSourceV1...), image, nil
}
