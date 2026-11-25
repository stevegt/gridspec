package gridmachine

import (
	"bytes"
	"context"
	"fmt"
	"sort"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
)

// AssembleDetached assembles into an isolated overlay and returns the exact
// generated and required block sets without publishing generated blocks into
// base. Call AssemblyResult.Materialize after reviewing the candidate result.
func AssembleDetached(ctx context.Context, base Store, assembly Assembly) (AssemblyResult, error) {
	return assembleDetached(ctx, base, assembly)
}

func assembleDetached(ctx context.Context, base Store, assembly Assembly) (AssemblyResult, error) {
	if base == nil {
		return AssemblyResult{}, fmt.Errorf("store is required")
	}
	target, err := targetForProfile(assembly.Profile)
	if err != nil {
		return AssemblyResult{}, err
	}
	overlay := cas.NewOverlay(base)
	image, err := Assemble(ctx, overlay, assembly)
	if err != nil {
		return AssemblyResult{}, err
	}
	generated := append([]cid.Cid(nil), image.Events...)
	generated = append(generated, image.Control, image.Descriptor)
	generated, err = canonicalCIDs(generated)
	if err != nil {
		return AssemblyResult{}, fmt.Errorf("generated block set: %w", err)
	}
	blocks := make([]AssemblyBlock, len(generated))
	for index, blockCID := range generated {
		data, err := readExact(ctx, overlay, blockCID)
		if err != nil {
			return AssemblyResult{}, err
		}
		blocks[index] = AssemblyBlock{CID: blockCID, Data: append([]byte(nil), data...)}
	}
	required := make([]cid.Cid, 0, len(target.Paths)+2+len(assembly.Capabilities)+len(assembly.Instructions))
	for index := range target.Paths {
		required = append(required, protocolCIDAt(target.Protocols, index))
	}
	required = append(required, assembly.Environment, assembly.StaticData)
	for _, instruction := range assembly.Instructions {
		required = append(required, instruction.Opcode)
	}
	required = append(required, assembly.Capabilities...)
	required = uniqueSortedCIDs(required)
	result := AssemblyResult{Image: image, Blocks: blocks, Required: required}
	if err := validateAssemblyResult(result); err != nil {
		return AssemblyResult{}, err
	}
	return result, nil
}

func uniqueSortedCIDs(values []cid.Cid) []cid.Cid {
	byKey := make(map[string]cid.Cid, len(values))
	for _, value := range values {
		if value.Defined() {
			byKey[string(value.Bytes())] = value
		}
	}
	result := make([]cid.Cid, 0, len(byKey))
	for _, value := range byKey {
		result = append(result, value)
	}
	sort.Slice(result, func(left, right int) bool {
		return bytes.Compare(result[left].Bytes(), result[right].Bytes()) < 0
	})
	return result
}

func validateAssemblyResult(result AssemblyResult) error {
	if !result.Image.Descriptor.Defined() {
		return fmt.Errorf("assembly result descriptor is required")
	}
	// An empty record preserves compatibility with stage-zero and older
	// in-memory assembly results. When present, the record must already be in
	// the canonical form that the CAR writer will embed as a typed root.
	if len(result.BuildInputs.Steps) > 0 {
		if err := validateBuildInputs(result.BuildInputs); err != nil {
			return err
		}
	}
	generated := make(map[string]struct{}, len(result.Blocks))
	var previous []byte
	for index, block := range result.Blocks {
		if !block.CID.Defined() {
			return fmt.Errorf("generated block %d has no CID", index)
		}
		if index > 0 && bytes.Compare(previous, block.CID.Bytes()) >= 0 {
			return fmt.Errorf("generated blocks are not strictly CID-sorted")
		}
		recomputed, err := block.CID.Prefix().Sum(block.Data)
		if err != nil || !recomputed.Equals(block.CID) {
			return fmt.Errorf("generated block %s bytes do not match CID", block.CID)
		}
		if len(block.Data) > maxMachineBlockBytes {
			return fmt.Errorf("generated block %s exceeds 64 MiB", block.CID)
		}
		generated[block.CID.KeyString()] = struct{}{}
		previous = block.CID.Bytes()
	}
	previous = nil
	for index, required := range result.Required {
		if !required.Defined() {
			return fmt.Errorf("required CID %d is undefined", index)
		}
		if index > 0 && bytes.Compare(previous, required.Bytes()) >= 0 {
			return fmt.Errorf("required CIDs are not strictly sorted")
		}
		if _, duplicate := generated[required.KeyString()]; duplicate {
			return fmt.Errorf("CID %s is both generated and required", required)
		}
		previous = required.Bytes()
	}
	if _, found := generated[result.Image.Descriptor.KeyString()]; !found {
		return fmt.Errorf("descriptor is absent from generated blocks")
	}
	return nil
}

func validateAssemblyResultClosure(ctx context.Context, base Store, result AssemblyResult) error {
	if base == nil {
		return fmt.Errorf("base store is required")
	}
	if err := validateAssemblyResult(result); err != nil {
		return err
	}
	// Validate against exactly the reported closure. Using an overlay on base
	// here would let an omitted dependency remain visible accidentally.
	closure := cas.NewMemory()
	for _, required := range result.Required {
		data, err := readExact(ctx, base, required)
		if err != nil {
			return err
		}
		if err := closure.Put(ctx, required, data); err != nil {
			return err
		}
	}
	for _, block := range result.Blocks {
		if err := closure.Put(ctx, block.CID, block.Data); err != nil {
			return err
		}
	}
	machine, err := Load(ctx, closure, result.Image.Descriptor)
	if err != nil {
		return err
	}
	wantGenerated := imageGeneratedCIDs(result.Image)
	gotGenerated := make([]cid.Cid, len(result.Blocks))
	for index, block := range result.Blocks {
		gotGenerated[index] = block.CID
	}
	if !equalCIDs(gotGenerated, wantGenerated) {
		return fmt.Errorf("generated blocks do not equal the reported image closure")
	}
	wantRequired, err := machineRequiredCIDs(machine)
	if err != nil {
		return err
	}
	if !equalCIDs(result.Required, wantRequired) {
		return fmt.Errorf("required CIDs do not equal the descriptor dependency closure")
	}
	loaded := Image{
		Descriptor: result.Image.Descriptor,
		Head:       machine.descriptor.Head, Entry: machine.descriptor.Entry,
		Control: machine.descriptor.Control, Events: orderedMachineEvents(machine),
	}
	if !sameImage(loaded, result.Image) {
		return fmt.Errorf("reported image does not match generated descriptor closure")
	}
	return nil
}

func imageGeneratedCIDs(image Image) []cid.Cid {
	result := append([]cid.Cid(nil), image.Events...)
	result = append(result, image.Control, image.Descriptor)
	return uniqueSortedCIDs(result)
}

func machineRequiredCIDs(machine *Machine) ([]cid.Cid, error) {
	target, err := targetForProfile(machine.protocols.Profile)
	if err != nil {
		return nil, err
	}
	result := make([]cid.Cid, 0, len(target.Paths)+2+len(machine.descriptor.Modules)+len(machine.descriptor.Capabilities))
	for index := range target.Paths {
		result = append(result, protocolCIDAt(target.Protocols, index))
	}
	result = append(result, machine.descriptor.Environment, machine.descriptor.StaticData)
	result = append(result, machine.descriptor.Modules...)
	result = append(result, machine.descriptor.Capabilities...)
	return uniqueSortedCIDs(result), nil
}

func machineClosureCIDs(machine *Machine, image Image) ([]cid.Cid, error) {
	required, err := machineRequiredCIDs(machine)
	if err != nil {
		return nil, err
	}
	return uniqueSortedCIDs(append(imageGeneratedCIDs(image), required...)), nil
}

func sameImage(left, right Image) bool {
	return left.Descriptor.Equals(right.Descriptor) && left.Head.Equals(right.Head) &&
		left.Entry.Equals(right.Entry) && left.Control.Equals(right.Control) &&
		equalCIDs(left.Events, right.Events)
}

// Materialize validates a result in an isolated overlay before publishing any
// generated block into destination.
func (result AssemblyResult) Materialize(ctx context.Context, destination Store) error {
	if destination == nil {
		return fmt.Errorf("destination store is required")
	}
	if err := validateAssemblyResultClosure(ctx, destination, result); err != nil {
		return err
	}
	for _, block := range result.Blocks {
		if err := destination.Put(ctx, block.CID, block.Data); err != nil {
			return err
		}
	}
	return nil
}
