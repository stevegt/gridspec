package gridir

import (
	"context"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/cas"
	gridmachine "github.com/promisegrid/gridspec/x/grid-machine-language"
)

type loweredModule struct {
	module Module
	mapOps []OperationMapEntry
}

// Lower verifies an exact input closure, runs the selected bounded portable
// rewrite program, requires full target legality, and returns a detached v1
// candidate. EngineNative may select a registered implementation of the same
// exact pass for differential testing or acceleration.
func Lower(ctx context.Context, store Store, request LowerRequest) (LoweringResult, error) {
	if store == nil || !request.Input.Defined() || !request.Pipeline.Defined() ||
		!request.Target.Defined() || !request.Compiler.Defined() {
		return LoweringResult{}, irError(ErrorInvalidResult, cid.Undef, "request", "store and all request CIDs are required")
	}
	if _, err := readExact(ctx, store, request.Compiler); err != nil {
		return LoweringResult{}, err
	}
	engine := request.Engine
	if engine == "" {
		engine = EnginePortable
	}
	if engine != EnginePortable && engine != EngineNative {
		return LoweringResult{}, irError(ErrorInvalidResult, cid.Undef, "request.engine", "unknown lowering engine %q", request.Engine)
	}
	pipeline, err := LoadPipeline(ctx, store, request.Pipeline)
	if err != nil {
		return LoweringResult{}, err
	}
	if !pipeline.Target.Equals(request.Target) {
		return LoweringResult{}, irError(ErrorInvalidDescriptor, request.Pipeline, "pipeline.target", "request target does not match pipeline")
	}
	if len(pipeline.Passes) != 1 {
		return LoweringResult{}, irError(ErrorUnsupportedPass, request.Pipeline, "pipeline", "Grid IR v0 lowering supports exactly one pass")
	}
	target, err := LoadConversionTarget(ctx, store, request.Target)
	if err != nil {
		return LoweringResult{}, err
	}
	input, err := verifyModule(ctx, store, request.Input)
	if err != nil {
		return LoweringResult{}, err
	}
	overlay := cas.NewOverlay(store)
	current := input
	var mapping []OperationMapEntry
	steps := uint64(0)
	passRequired := make(map[string]cid.Cid)
	for passIndex, passCID := range pipeline.Passes {
		pass, err := LoadPass(ctx, overlay, passCID)
		if err != nil {
			return LoweringResult{}, err
		}
		program, err := loadRewriteProgram(ctx, overlay, passCID, pass)
		if err != nil {
			return LoweringResult{}, err
		}
		for _, required := range program.required {
			passRequired[required.KeyString()] = required
		}
		var lowered loweredModule
		var used uint64
		switch engine {
		case EnginePortable:
			lowered, used, err = applyRewriteProgram(current, program, pipeline.MaxSteps-steps)
		case EngineNative:
			specValue, registered := nativeOrderPasses.Load(passCID.KeyString())
			if !registered {
				return LoweringResult{}, irError(ErrorUnsupportedPass, passCID, fmt.Sprintf("pipeline.pass[%d]", passIndex), "pass CID has no registered native implementation")
			}
			spec := specValue.(orderPassSpec)
			if len(pass.InputDialects) != 1 || !pass.InputDialects[0].Equals(spec.Order.Dialect) ||
				!pass.OutputDialect.Equals(spec.Terminal.Dialect) {
				return LoweringResult{}, irError(ErrorUnsupportedPass, passCID, fmt.Sprintf("pipeline.pass[%d]", passIndex), "registered native pass contract does not match descriptor")
			}
			lowered, used, err = lowerOrderNative(current, spec, pipeline.MaxSteps-steps)
		}
		if err != nil {
			return LoweringResult{}, err
		}
		steps += used
		if steps > pipeline.MaxSteps {
			return LoweringResult{}, irError(ErrorRewriteLimit, passCID, "pipeline", "rewrite steps exceed %d", pipeline.MaxSteps)
		}
		outputCID, err := PutModule(ctx, overlay, lowered.module)
		if err != nil {
			return LoweringResult{}, err
		}
		current, err = verifyModule(ctx, overlay, outputCID)
		if err != nil {
			return LoweringResult{}, err
		}
		mapping = lowered.mapOps
	}
	if len(pipeline.Passes) == 0 || len(mapping) == 0 {
		return LoweringResult{}, irError(ErrorUnsupportedPass, request.Pipeline, "pipeline", "pipeline produced no output")
	}
	outputCID, err := PutModule(ctx, overlay, current.module)
	if err != nil {
		return LoweringResult{}, err
	}
	if !containsCID(current.module.Dialects, target.TerminalDialect) {
		return LoweringResult{}, irError(ErrorInvalidResult, outputCID, "module.dialects", "terminal dialect is absent")
	}
	for _, operation := range current.operations {
		switch classifyDefinition(target, current.environment, operation.op.Definition) {
		case Legal:
		case Illegal:
			return LoweringResult{}, irError(ErrorIllegalOperation, outputCID, fmt.Sprintf("operation[%d]", operation.ordinal), "operation remains illegal")
		default:
			return LoweringResult{}, irError(ErrorUnknownOperation, outputCID, fmt.Sprintf("operation[%d]", operation.ordinal), "operation is unknown to target")
		}
	}
	assembly, eventOwners, err := emitV1(ctx, overlay, current, target)
	if err != nil {
		return LoweringResult{}, err
	}
	assemblyResult, err := gridmachine.AssembleDetached(ctx, overlay, assembly)
	if err != nil {
		return LoweringResult{}, err
	}
	events := make([]EventMapEntry, len(assemblyResult.Image.Events))
	for index, eventCID := range assemblyResult.Image.Events {
		events[index] = EventMapEntry{Index: uint64(index), Event: eventCID, Operation: eventOwners[index]}
	}
	sourceMapCID, err := PutSourceMap(ctx, overlay, SourceMap{
		Input: request.Input, Output: outputCID, Operations: mapping, Events: events,
	})
	if err != nil {
		return LoweringResult{}, err
	}
	receiptCID, err := PutReceipt(ctx, overlay, Receipt{
		Input: request.Input, Output: outputCID, Pipeline: request.Pipeline, Target: request.Target,
		Compiler: request.Compiler, SourceMap: sourceMapCID, Descriptor: assemblyResult.Image.Descriptor,
	})
	if err != nil {
		return LoweringResult{}, err
	}
	generatedCIDs := []cid.Cid{outputCID, sourceMapCID, receiptCID}
	blocks := make([]gridmachine.AssemblyBlock, len(generatedCIDs))
	for index, blockCID := range generatedCIDs {
		data, err := readExact(ctx, overlay, blockCID)
		if err != nil {
			return LoweringResult{}, err
		}
		blocks[index] = gridmachine.AssemblyBlock{CID: blockCID, Data: data}
	}
	blocks = canonicalBlocks(blocks)
	requiredSet := make(map[string]cid.Cid)
	for _, blockCID := range append(append([]cid.Cid(nil), input.required...), current.required...) {
		requiredSet[blockCID.KeyString()] = blockCID
	}
	for _, blockCID := range passRequired {
		requiredSet[blockCID.KeyString()] = blockCID
	}
	protocols, err := ProtocolCIDs()
	if err != nil {
		return LoweringResult{}, err
	}
	for _, blockCID := range protocolCIDSlice(protocols) {
		requiredSet[blockCID.KeyString()] = blockCID
	}
	requiredSet[request.Input.KeyString()] = request.Input
	requiredSet[request.Pipeline.KeyString()] = request.Pipeline
	requiredSet[request.Target.KeyString()] = request.Target
	requiredSet[request.Compiler.KeyString()] = request.Compiler
	for _, passCID := range pipeline.Passes {
		requiredSet[passCID.KeyString()] = passCID
	}
	for _, binding := range target.Bindings {
		if binding.Opcode.Defined() {
			requiredSet[binding.Opcode.KeyString()] = binding.Opcode
		}
	}
	for _, block := range blocks {
		delete(requiredSet, block.CID.KeyString())
	}
	result := LoweringResult{
		Input: request.Input, Output: outputCID, Pipeline: request.Pipeline, Target: request.Target,
		SourceMap: sourceMapCID, Receipt: receiptCID, Blocks: blocks, Required: mapCIDs(requiredSet), Assembly: assemblyResult,
	}
	if err := validateLoweringResult(ctx, store, result); err != nil {
		return LoweringResult{}, err
	}
	return result, nil
}

func lowerOrderNative(input *verifiedModule, spec orderPassSpec, remaining uint64) (loweredModule, uint64, error) {
	if len(input.module.Dialects) != 1 || !input.module.Dialects[0].Equals(spec.Order.Dialect) {
		return loweredModule{}, 0, irError(ErrorUnknownDialect, cid.Undef, "module.dialects", "order pass requires exactly the order-v0 dialect")
	}
	if len(input.blocks) != 1 || len(input.module.Root.Blocks) != 1 {
		return loweredModule{}, 0, irError(ErrorUnsupportedControl, cid.Undef, "module", "order lowering requires one root block")
	}
	block := input.module.Root.Blocks[0]
	if len(block.Arguments) != 0 {
		return loweredModule{}, 0, irError(ErrorUnsupportedControl, cid.Undef, "block[0]", "order lowering does not admit block arguments")
	}
	output := Block{}
	valueMap := make(map[string]ValueRef)
	mapping := make([]OperationMapEntry, 0)
	steps := uint64(0)
	appendOperation := func(operation Operation, inputOrdinal uint64) (uint64, error) {
		if steps >= remaining {
			return 0, irError(ErrorRewriteLimit, cid.Undef, "pipeline", "rewrite bound exhausted")
		}
		ordinal := uint64(len(output.Operations))
		output.Operations = append(output.Operations, operation)
		mapping = append(mapping, OperationMapEntry{Output: ordinal, Input: inputOrdinal})
		steps++
		return ordinal, nil
	}
	for inputOrdinal, operation := range block.Operations {
		if err := consumeRewriteStep(&steps, remaining, cid.Undef, "rewrite-pattern.match"); err != nil {
			return loweredModule{}, 0, err
		}
		location := cloneLocation(operation.Location)
		switch {
		case operation.Definition.Equals(spec.Order.LineTotal):
			quantity, ok := intAttribute(operation.Attributes, "quantity")
			if !ok {
				return loweredModule{}, 0, irError(ErrorInvalidModule, cid.Undef, fmt.Sprintf("operation[%d]", inputOrdinal), "quantity attribute is absent")
			}
			unitPrice, ok := intAttribute(operation.Attributes, "unit-price")
			if !ok {
				return loweredModule{}, 0, irError(ErrorInvalidModule, cid.Undef, fmt.Sprintf("operation[%d]", inputOrdinal), "unit-price attribute is absent")
			}
			quantityOrdinal, err := appendOperation(Operation{
				Definition: spec.Terminal.Constant, Results: []cid.Cid{spec.Terminal.I64},
				Attributes: []Attribute{{Name: "value", Value: gridmachine.Int(quantity)}}, Location: cloneLocation(location),
			}, uint64(inputOrdinal))
			if err != nil {
				return loweredModule{}, 0, err
			}
			priceOrdinal, err := appendOperation(Operation{
				Definition: spec.Terminal.Constant, Results: []cid.Cid{spec.Terminal.I64},
				Attributes: []Attribute{{Name: "value", Value: gridmachine.Int(unitPrice)}}, Location: cloneLocation(location),
			}, uint64(inputOrdinal))
			if err != nil {
				return loweredModule{}, 0, err
			}
			multiplyOrdinal, err := appendOperation(Operation{
				Definition: spec.Terminal.Multiply,
				Operands:   []ValueRef{{Kind: ReferenceResult, Owner: quantityOrdinal}, {Kind: ReferenceResult, Owner: priceOrdinal}},
				Results:    []cid.Cid{spec.Terminal.I64}, Location: cloneLocation(location),
			}, uint64(inputOrdinal))
			if err != nil {
				return loweredModule{}, 0, err
			}
			valueMap[resultKey(uint64(inputOrdinal), 0)] = ValueRef{Kind: ReferenceResult, Owner: multiplyOrdinal}
		case operation.Definition.Equals(spec.Order.Total):
			left, err := remapReference(operation.Operands[0], valueMap)
			if err != nil {
				return loweredModule{}, 0, err
			}
			right, err := remapReference(operation.Operands[1], valueMap)
			if err != nil {
				return loweredModule{}, 0, err
			}
			ordinal, err := appendOperation(Operation{
				Definition: spec.Terminal.Add, Operands: []ValueRef{left, right},
				Results: []cid.Cid{spec.Terminal.I64}, Location: cloneLocation(location),
			}, uint64(inputOrdinal))
			if err != nil {
				return loweredModule{}, 0, err
			}
			valueMap[resultKey(uint64(inputOrdinal), 0)] = ValueRef{Kind: ReferenceResult, Owner: ordinal}
		case operation.Definition.Equals(spec.Order.Yield):
			value, err := remapReference(operation.Operands[0], valueMap)
			if err != nil {
				return loweredModule{}, 0, err
			}
			if _, err := appendOperation(Operation{
				Definition: spec.Terminal.Yield, Operands: []ValueRef{value}, Location: cloneLocation(location),
			}, uint64(inputOrdinal)); err != nil {
				return loweredModule{}, 0, err
			}
		default:
			return loweredModule{}, 0, irError(ErrorIllegalOperation, operation.Definition, fmt.Sprintf("operation[%d]", inputOrdinal), "order pass has no rewrite")
		}
	}
	return loweredModule{module: Module{Dialects: []cid.Cid{spec.Terminal.Dialect}, Root: Region{Blocks: []Block{output}}}, mapOps: mapping}, steps, nil
}

func emitV1(ctx context.Context, store Store, module *verifiedModule, target ConversionTarget) (gridmachine.Assembly, []*uint64, error) {
	if len(module.blocks) != 1 || len(module.module.Root.Blocks) != 1 || len(module.module.Root.Blocks[0].Arguments) != 0 {
		return gridmachine.Assembly{}, nil, irError(ErrorUnsupportedControl, cid.Undef, "module", "v1 emitter requires one argument-free root block")
	}
	machine, err := gridmachine.BootstrapV1(ctx, store)
	if err != nil {
		return gridmachine.Assembly{}, nil, err
	}
	call, err := machineModule(machine, "call")
	if err != nil {
		return gridmachine.Assembly{}, nil, err
	}
	jump, err := machineModule(machine, "jump")
	if err != nil {
		return gridmachine.Assembly{}, nil, err
	}
	localGet, err := machineModule(machine, "local-get")
	if err != nil {
		return gridmachine.Assembly{}, nil, err
	}
	localPut, err := machineModule(machine, "local-put")
	if err != nil {
		return gridmachine.Assembly{}, nil, err
	}
	ret, err := machineModule(machine, "return")
	if err != nil {
		return gridmachine.Assembly{}, nil, err
	}
	dup, err := machineModule(machine, "dup")
	if err != nil {
		return gridmachine.Assembly{}, nil, err
	}
	drop, err := machineModule(machine, "drop")
	if err != nil {
		return gridmachine.Assembly{}, nil, err
	}
	bindingByDefinition := make(map[string]Binding, len(target.Bindings))
	for _, binding := range target.Bindings {
		bindingByDefinition[binding.Definition.KeyString()] = binding
	}
	instructions := []gridmachine.Instruction{
		{Opcode: call, Operands: []gridmachine.Value{gridmachine.Text("body")}},
		{Opcode: jump, Operands: []gridmachine.Value{gridmachine.Text("halt")}},
	}
	owners := []*uint64{nil, nil}
	appendInstruction := func(instruction gridmachine.Instruction, owner uint64) {
		ordinal := owner
		instructions = append(instructions, instruction)
		owners = append(owners, &ordinal)
	}
	block := module.module.Root.Blocks[0]
	for operationOrdinal, operation := range block.Operations {
		binding, ok := bindingByDefinition[operation.Definition.KeyString()]
		if !ok {
			return gridmachine.Assembly{}, nil, irError(ErrorUnknownOperation, operation.Definition, fmt.Sprintf("operation[%d]", operationOrdinal), "no terminal binding")
		}
		owner := uint64(operationOrdinal)
		switch binding.Kind {
		case EmissionConstant:
			value, ok := attribute(operation.Attributes, "value")
			if !ok || len(operation.Results) != 1 {
				return gridmachine.Assembly{}, nil, irError(ErrorInvalidResult, operation.Definition, fmt.Sprintf("operation[%d]", operationOrdinal), "constant shape is invalid")
			}
			appendInstruction(gridmachine.Instruction{Opcode: binding.Opcode, Operands: []gridmachine.Value{value}}, owner)
			appendInstruction(gridmachine.Instruction{Opcode: localPut, Operands: []gridmachine.Value{gridmachine.Text(localName(owner, 0))}}, owner)
		case EmissionBinary:
			if len(operation.Operands) != 2 || len(operation.Results) != 1 {
				return gridmachine.Assembly{}, nil, irError(ErrorInvalidResult, operation.Definition, fmt.Sprintf("operation[%d]", operationOrdinal), "binary shape is invalid")
			}
			for _, operand := range operation.Operands {
				if operand.Kind != ReferenceResult {
					return gridmachine.Assembly{}, nil, irError(ErrorUnsupportedControl, operation.Definition, fmt.Sprintf("operation[%d]", operationOrdinal), "emitter supports result operands only")
				}
				appendInstruction(gridmachine.Instruction{Opcode: localGet, Operands: []gridmachine.Value{gridmachine.Text(localName(operand.Owner, operand.Index))}}, owner)
			}
			appendInstruction(gridmachine.Instruction{Opcode: binding.Opcode}, owner)
			appendInstruction(gridmachine.Instruction{Opcode: localPut, Operands: []gridmachine.Value{gridmachine.Text(localName(owner, 0))}}, owner)
		case EmissionYield:
			if len(operation.Operands) != 1 || operation.Operands[0].Kind != ReferenceResult || operationOrdinal != len(block.Operations)-1 {
				return gridmachine.Assembly{}, nil, irError(ErrorInvalidResult, operation.Definition, fmt.Sprintf("operation[%d]", operationOrdinal), "yield shape is invalid")
			}
			operand := operation.Operands[0]
			appendInstruction(gridmachine.Instruction{Opcode: localGet, Operands: []gridmachine.Value{gridmachine.Text(localName(operand.Owner, operand.Index))}}, owner)
			appendInstruction(gridmachine.Instruction{Opcode: ret}, owner)
		default:
			return gridmachine.Assembly{}, nil, irError(ErrorInvalidDescriptor, operation.Definition, fmt.Sprintf("operation[%d]", operationOrdinal), "unknown emission kind %q", binding.Kind)
		}
	}
	haltIndex := len(instructions)
	instructions = append(instructions, gridmachine.Instruction{Opcode: dup}, gridmachine.Instruction{Opcode: drop})
	owners = append(owners, nil, nil)
	return gridmachine.Assembly{
		Profile: machine.Protocols.Profile, Environment: machine.Protocols.Environment, StaticData: machine.StaticData,
		Entry: 0, Instructions: instructions, Labels: []gridmachine.Label{{Name: "body", Index: 2}, {Name: "halt", Index: haltIndex}},
	}, owners, nil
}

func resultKey(owner, index uint64) string { return fmt.Sprintf("%d:%d", owner, index) }

func remapReference(reference ValueRef, values map[string]ValueRef) (ValueRef, error) {
	if reference.Kind != ReferenceResult {
		return ValueRef{}, irError(ErrorUnsupportedControl, cid.Undef, "operand", "order pass supports result references only")
	}
	value, ok := values[resultKey(reference.Owner, reference.Index)]
	if !ok {
		return ValueRef{}, irError(ErrorInvalidModule, cid.Undef, "operand", "source result has no lowered value")
	}
	return value, nil
}

func attribute(values []Attribute, name string) (gridmachine.Value, bool) {
	for _, value := range values {
		if value.Name == name {
			return value.Value, true
		}
	}
	return gridmachine.Value{}, false
}

func intAttribute(values []Attribute, name string) (int64, bool) {
	value, ok := attribute(values, name)
	return value.Int, ok && value.Kind == gridmachine.ValueInt
}

func cloneLocation(value *SourceLocation) *SourceLocation {
	if value == nil {
		return nil
	}
	clone := *value
	return &clone
}

func localName(owner, index uint64) string { return fmt.Sprintf("v%d.%d", owner, index) }
