package gridir

import (
	"bytes"
	"context"
	"sort"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/cas"
	gridmachine "github.com/promisegrid/gridspec/x/grid-machine-language"
)

func canonicalBlocks(values []gridmachine.AssemblyBlock) []gridmachine.AssemblyBlock {
	result := make([]gridmachine.AssemblyBlock, len(values))
	for index, value := range values {
		result[index] = gridmachine.AssemblyBlock{CID: value.CID, Data: append([]byte(nil), value.Data...)}
	}
	sort.Slice(result, func(left, right int) bool {
		return bytes.Compare(result[left].CID.Bytes(), result[right].CID.Bytes()) < 0
	})
	return result
}

func validateLoweringResult(ctx context.Context, base Store, result LoweringResult) error {
	if base == nil {
		return irError(ErrorInvalidResult, cid.Undef, "result", "base store is required")
	}
	links := []cid.Cid{result.Input, result.Output, result.Pipeline, result.Target, result.SourceMap, result.Receipt, result.Assembly.Image.Descriptor}
	for index, link := range links {
		if !link.Defined() {
			return irError(ErrorInvalidResult, cid.Undef, "result", "link %d is undefined", index)
		}
	}
	generated := make(map[string]struct{}, len(result.Blocks))
	var previous []byte
	for index, block := range result.Blocks {
		if !block.CID.Defined() || (index > 0 && bytes.Compare(previous, block.CID.Bytes()) >= 0) {
			return irError(ErrorInvalidResult, block.CID, "result.blocks", "generated blocks are not strictly CID-sorted")
		}
		recomputed, err := block.CID.Prefix().Sum(block.Data)
		if err != nil || !recomputed.Equals(block.CID) || len(block.Data) > maxBlockBytes {
			return irError(ErrorInvalidResult, block.CID, "result.blocks", "generated block bytes do not match CID or limit")
		}
		generated[block.CID.KeyString()] = struct{}{}
		previous = block.CID.Bytes()
	}
	previous = nil
	for index, required := range result.Required {
		if !required.Defined() || (index > 0 && bytes.Compare(previous, required.Bytes()) >= 0) {
			return irError(ErrorInvalidResult, required, "result.required", "required CIDs are not strictly sorted")
		}
		if _, duplicate := generated[required.KeyString()]; duplicate {
			return irError(ErrorInvalidResult, required, "result.required", "CID is both generated and required")
		}
		previous = required.Bytes()
	}
	wantGenerated := []cid.Cid{result.Output, result.SourceMap, result.Receipt}
	wantGenerated, err := canonicalCIDs(wantGenerated)
	if err != nil || !sameBlockCIDs(result.Blocks, wantGenerated) {
		return irError(ErrorInvalidResult, result.Receipt, "result.blocks", "generated blocks do not equal output, source map, and receipt")
	}
	exact := cas.NewMemory()
	for _, required := range uniqueCIDUnion(result.Required, result.Assembly.Required) {
		data, err := readExact(ctx, base, required)
		if err != nil {
			return err
		}
		if err := exact.Put(ctx, required, data); err != nil {
			return err
		}
	}
	for _, block := range append(append([]gridmachine.AssemblyBlock(nil), result.Blocks...), result.Assembly.Blocks...) {
		if err := exact.Put(ctx, block.CID, block.Data); err != nil {
			return irError(ErrorInvalidResult, block.CID, "result.blocks", "%v", err)
		}
	}
	input, err := verifyModule(ctx, exact, result.Input)
	if err != nil {
		return err
	}
	output, err := verifyModule(ctx, exact, result.Output)
	if err != nil {
		return err
	}
	pipeline, err := LoadPipeline(ctx, exact, result.Pipeline)
	if err != nil {
		return err
	}
	if !pipeline.Target.Equals(result.Target) {
		return irError(ErrorInvalidResult, result.Pipeline, "pipeline.target", "target differs from result")
	}
	target, err := LoadConversionTarget(ctx, exact, result.Target)
	if err != nil {
		return err
	}
	sourceMap, err := LoadSourceMap(ctx, exact, result.SourceMap)
	if err != nil {
		return err
	}
	if !sourceMap.Input.Equals(result.Input) || !sourceMap.Output.Equals(result.Output) || len(sourceMap.Events) != len(result.Assembly.Image.Events) {
		return irError(ErrorInvalidResult, result.SourceMap, "source-map", "roots or event count differ from result")
	}
	if len(sourceMap.Operations) != len(output.operations) {
		return irError(ErrorInvalidResult, result.SourceMap, "source-map.operations", "operation map does not cover every output operation")
	}
	for index, entry := range sourceMap.Operations {
		if entry.Output != uint64(index) || entry.Input >= uint64(len(input.operations)) {
			return irError(ErrorInvalidResult, result.SourceMap, "source-map.operations", "operation map entry %d is outside its module", index)
		}
	}
	for index, event := range sourceMap.Events {
		if !event.Event.Equals(result.Assembly.Image.Events[index]) {
			return irError(ErrorInvalidResult, result.SourceMap, "source-map.events", "event %d differs from image", index)
		}
		if event.Operation != nil && *event.Operation >= uint64(len(output.operations)) {
			return irError(ErrorInvalidResult, result.SourceMap, "source-map.events", "event %d maps outside the output module", index)
		}
	}
	receipt, err := LoadReceipt(ctx, exact, result.Receipt)
	if err != nil {
		return err
	}
	if !receipt.Input.Equals(result.Input) || !receipt.Output.Equals(result.Output) ||
		!receipt.Pipeline.Equals(result.Pipeline) || !receipt.Target.Equals(result.Target) ||
		!receipt.SourceMap.Equals(result.SourceMap) || !receipt.Descriptor.Equals(result.Assembly.Image.Descriptor) {
		return irError(ErrorInvalidResult, result.Receipt, "receipt", "receipt differs from result")
	}
	if err := result.Assembly.Materialize(ctx, exact); err != nil {
		return irError(ErrorInvalidResult, result.Assembly.Image.Descriptor, "assembly", "%v", err)
	}
	requiredSet := make(map[string]cid.Cid)
	for _, blockCID := range append(append([]cid.Cid(nil), input.required...), output.required...) {
		requiredSet[blockCID.KeyString()] = blockCID
	}
	protocols, err := ProtocolCIDs()
	if err != nil {
		return err
	}
	for _, protocol := range protocolCIDSlice(protocols) {
		requiredSet[protocol.KeyString()] = protocol
	}
	requiredSet[result.Input.KeyString()] = result.Input
	requiredSet[result.Pipeline.KeyString()] = result.Pipeline
	requiredSet[result.Target.KeyString()] = result.Target
	requiredSet[receipt.Compiler.KeyString()] = receipt.Compiler
	for _, passCID := range pipeline.Passes {
		pass, err := LoadPass(ctx, exact, passCID)
		if err != nil {
			return err
		}
		program, err := loadRewriteProgram(ctx, exact, passCID, pass)
		if err != nil {
			return err
		}
		for _, required := range program.required {
			requiredSet[required.KeyString()] = required
		}
	}
	for _, binding := range target.Bindings {
		if binding.Opcode.Defined() {
			requiredSet[binding.Opcode.KeyString()] = binding.Opcode
		}
	}
	for _, block := range result.Blocks {
		delete(requiredSet, block.CID.KeyString())
	}
	wantRequired := mapCIDs(requiredSet)
	if !sameCIDs(result.Required, wantRequired) {
		return irError(ErrorInvalidResult, result.Receipt, "result.required", "required CIDs do not equal the exact IR closure")
	}
	return nil
}

// Materialize validates the candidate against exactly its reported closure,
// then publishes the immutable machine and Grid IR blocks.
func (result LoweringResult) Materialize(ctx context.Context, destination Store) error {
	if err := validateLoweringResult(ctx, destination, result); err != nil {
		return err
	}
	if err := result.Assembly.Materialize(ctx, destination); err != nil {
		return err
	}
	for _, block := range result.Blocks {
		if err := destination.Put(ctx, block.CID, block.Data); err != nil {
			return err
		}
	}
	return nil
}

func uniqueCIDUnion(groups ...[]cid.Cid) []cid.Cid {
	values := make(map[string]cid.Cid)
	for _, group := range groups {
		for _, value := range group {
			values[value.KeyString()] = value
		}
	}
	return mapCIDs(values)
}

func sameBlockCIDs(blocks []gridmachine.AssemblyBlock, values []cid.Cid) bool {
	if len(blocks) != len(values) {
		return false
	}
	for index := range blocks {
		if !blocks[index].CID.Equals(values[index]) {
			return false
		}
	}
	return true
}

func sameCIDs(left, right []cid.Cid) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if !left[index].Equals(right[index]) {
			return false
		}
	}
	return true
}
