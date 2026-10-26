package gridir

import (
	"bytes"
	"context"
	"fmt"
	"sort"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/gridwire"
	gridmachine "github.com/promisegrid/gridspec/x/grid-machine-language"
)

type resolvedEnvironment struct {
	dialects       map[string]Dialect
	dialectCIDs    map[string]cid.Cid
	types          map[string]TypeDefinition
	operations     map[string]OperationDefinition
	typeOwners     map[string]cid.Cid
	operationOwner map[string]cid.Cid
	required       map[string]cid.Cid
}

type flatBlock struct {
	ordinal uint64
	region  uint64
	block   *Block
}

type flatOperation struct {
	ordinal uint64
	block   uint64
	index   int
	op      *Operation
}

type verifiedModule struct {
	module      Module
	environment *resolvedEnvironment
	blocks      []flatBlock
	operations  []flatOperation
	required    []cid.Cid
}

// VerifyModule validates canonical structure, exact descriptors, local
// references, types, attributes, terminators, successors, and source ranges.
func VerifyModule(ctx context.Context, store Store, moduleCID cid.Cid) error {
	_, err := verifyModule(ctx, store, moduleCID)
	return err
}

func verifyModule(ctx context.Context, store Store, moduleCID cid.Cid) (*verifiedModule, error) {
	module, err := LoadModule(ctx, store, moduleCID)
	if err != nil {
		return nil, err
	}
	environment, err := resolveDialects(ctx, store, module.Dialects)
	if err != nil {
		return nil, err
	}
	environment.required[moduleCID.KeyString()] = moduleCID
	blocks, operations, err := flattenModule(&module)
	if err != nil {
		return nil, irError(ErrorInvalidModule, moduleCID, "module", "%v", err)
	}
	blockByOrdinal := make(map[uint64]flatBlock, len(blocks))
	for _, block := range blocks {
		blockByOrdinal[block.ordinal] = block
		for index, argumentType := range block.block.Arguments {
			if _, ok := environment.types[argumentType.KeyString()]; !ok {
				return nil, irError(ErrorUnknownDefinition, moduleCID,
					fmt.Sprintf("block[%d].argument[%d]", block.ordinal, index), "unknown type %s", argumentType)
			}
		}
	}
	opByOrdinal := make(map[uint64]flatOperation, len(operations))
	for _, operation := range operations {
		opByOrdinal[operation.ordinal] = operation
	}
	for _, operation := range operations {
		definition, ok := environment.operations[operation.op.Definition.KeyString()]
		path := fmt.Sprintf("operation[%d]", operation.ordinal)
		if !ok {
			return nil, irError(ErrorUnknownDefinition, moduleCID, path, "unknown operation definition %s", operation.op.Definition)
		}
		if len(operation.op.Results) != len(definition.Results) {
			return nil, irError(ErrorInvalidModule, moduleCID, path, "result count is %d, want %d", len(operation.op.Results), len(definition.Results))
		}
		for index := range definition.Results {
			if !operation.op.Results[index].Equals(definition.Results[index]) {
				return nil, irError(ErrorInvalidModule, moduleCID, path, "result %d has type %s, want %s", index, operation.op.Results[index], definition.Results[index])
			}
			if _, ok := environment.types[operation.op.Results[index].KeyString()]; !ok {
				return nil, irError(ErrorUnknownDefinition, moduleCID, path, "result %d has unknown type %s", index, operation.op.Results[index])
			}
		}
		if len(operation.op.Operands) != len(definition.Operands) {
			return nil, irError(ErrorInvalidModule, moduleCID, path, "operand count is %d, want %d", len(operation.op.Operands), len(definition.Operands))
		}
		for index, reference := range operation.op.Operands {
			actual, err := referenceType(reference, operation, blockByOrdinal, opByOrdinal)
			if err != nil {
				return nil, irError(ErrorInvalidModule, moduleCID, fmt.Sprintf("%s.operand[%d]", path, index), "%v", err)
			}
			if !actual.Equals(definition.Operands[index]) {
				return nil, irError(ErrorInvalidModule, moduleCID, fmt.Sprintf("%s.operand[%d]", path, index),
					"type is %s, want %s", actual, definition.Operands[index])
			}
		}
		if len(operation.op.Regions) != int(definition.Regions) {
			return nil, irError(ErrorInvalidModule, moduleCID, path, "region count is %d, want %d", len(operation.op.Regions), definition.Regions)
		}
		if err := verifyAttributes(operation.op.Attributes, definition.Attributes); err != nil {
			return nil, irError(ErrorInvalidModule, moduleCID, path+".attributes", "%v", err)
		}
		for _, attribute := range operation.op.Attributes {
			if err := collectValueLinks(ctx, store, attribute.Value, environment.required); err != nil {
				return nil, irError(ErrorMissingBlock, moduleCID, path+".attributes", "%v", err)
			}
		}
		block := blockByOrdinal[operation.block]
		last := operation.index == len(block.block.Operations)-1
		if definition.Terminator != last {
			if definition.Terminator {
				return nil, irError(ErrorInvalidModule, moduleCID, path, "terminator is not the final operation in its block")
			}
			return nil, irError(ErrorInvalidModule, moduleCID, path, "final operation is not a terminator")
		}
		if !definition.Terminator && len(operation.op.Successors) != 0 {
			return nil, irError(ErrorInvalidModule, moduleCID, path, "non-terminator has successors")
		}
		for successorIndex, successor := range operation.op.Successors {
			target, ok := blockByOrdinal[successor.Block]
			if !ok || target.region != block.region {
				return nil, irError(ErrorInvalidModule, moduleCID, path, "successor %d is outside the current region", successorIndex)
			}
			if len(successor.Arguments) != len(target.block.Arguments) {
				return nil, irError(ErrorInvalidModule, moduleCID, path, "successor %d argument count differs from target", successorIndex)
			}
			for argumentIndex, reference := range successor.Arguments {
				actual, err := referenceType(reference, operation, blockByOrdinal, opByOrdinal)
				if err != nil || !actual.Equals(target.block.Arguments[argumentIndex]) {
					return nil, irError(ErrorInvalidModule, moduleCID, path, "successor %d argument %d has wrong type or scope", successorIndex, argumentIndex)
				}
			}
		}
		if operation.op.Location != nil {
			if operation.op.Location.Source.Prefix().Codec != gridwire.RawCodec {
				return nil, irError(ErrorInvalidModule, moduleCID, path+".location", "source must use the raw codec")
			}
			data, err := readExact(ctx, store, operation.op.Location.Source)
			if err != nil {
				return nil, irError(ErrorMissingBlock, moduleCID, path+".location", "%v", err)
			}
			if operation.op.Location.End > uint64(len(data)) {
				return nil, irError(ErrorInvalidModule, moduleCID, path+".location", "source range exceeds source bytes")
			}
			environment.required[operation.op.Location.Source.KeyString()] = operation.op.Location.Source
		}
	}
	required := mapCIDs(environment.required)
	return &verifiedModule{module: module, environment: environment, blocks: blocks, operations: operations, required: required}, nil
}

func resolveDialects(ctx context.Context, store Store, roots []cid.Cid) (*resolvedEnvironment, error) {
	result := &resolvedEnvironment{
		dialects: make(map[string]Dialect), dialectCIDs: make(map[string]cid.Cid),
		types: make(map[string]TypeDefinition), operations: make(map[string]OperationDefinition),
		typeOwners: make(map[string]cid.Cid), operationOwner: make(map[string]cid.Cid), required: make(map[string]cid.Cid),
	}
	protocols, err := ProtocolCIDs()
	if err != nil {
		return nil, err
	}
	for _, protocol := range []cid.Cid{protocols.Profile, protocols.Module, protocols.TypeDefinition, protocols.OperationDefinition, protocols.Dialect} {
		if _, err := readExact(ctx, store, protocol); err != nil {
			return nil, err
		}
		result.required[protocol.KeyString()] = protocol
	}
	var visit func(cid.Cid) error
	visit = func(dialectCID cid.Cid) error {
		if _, ok := result.dialects[dialectCID.KeyString()]; ok {
			return nil
		}
		if len(result.dialects) >= maxObjects {
			return irError(ErrorLimit, dialectCID, "dialect", "dialect closure exceeds %d", maxObjects)
		}
		dialect, err := LoadDialect(ctx, store, dialectCID)
		if err != nil {
			return err
		}
		if existing, ok := result.dialectCIDs[dialect.Name]; ok && !existing.Equals(dialectCID) {
			return irError(ErrorInvalidDescriptor, dialectCID, "dialect.name", "duplicate dialect name %q", dialect.Name)
		}
		result.dialects[dialectCID.KeyString()] = dialect
		result.dialectCIDs[dialect.Name] = dialectCID
		result.required[dialectCID.KeyString()] = dialectCID
		for _, imported := range dialect.Imports {
			if err := visit(imported); err != nil {
				return err
			}
		}
		typeNames := make(map[string]struct{}, len(dialect.Types))
		for _, typeCID := range dialect.Types {
			definition, err := LoadTypeDefinition(ctx, store, typeCID)
			if err != nil {
				return err
			}
			if _, duplicate := typeNames[definition.Name]; duplicate {
				return irError(ErrorInvalidDescriptor, dialectCID, "dialect.types", "duplicate type name %q", definition.Name)
			}
			typeNames[definition.Name] = struct{}{}
			if owner, duplicate := result.typeOwners[typeCID.KeyString()]; duplicate && !owner.Equals(dialectCID) {
				return irError(ErrorInvalidDescriptor, dialectCID, "dialect.types", "type %s has multiple owners", typeCID)
			}
			result.types[typeCID.KeyString()] = definition
			result.typeOwners[typeCID.KeyString()] = dialectCID
			result.required[typeCID.KeyString()] = typeCID
		}
		operationNames := make(map[string]struct{}, len(dialect.Operations))
		for _, operationCID := range dialect.Operations {
			definition, err := LoadOperationDefinition(ctx, store, operationCID)
			if err != nil {
				return err
			}
			if _, duplicate := operationNames[definition.Name]; duplicate {
				return irError(ErrorInvalidDescriptor, dialectCID, "dialect.operations", "duplicate operation name %q", definition.Name)
			}
			operationNames[definition.Name] = struct{}{}
			if owner, duplicate := result.operationOwner[operationCID.KeyString()]; duplicate && !owner.Equals(dialectCID) {
				return irError(ErrorInvalidDescriptor, dialectCID, "dialect.operations", "operation %s has multiple owners", operationCID)
			}
			result.operations[operationCID.KeyString()] = definition
			result.operationOwner[operationCID.KeyString()] = dialectCID
			result.required[operationCID.KeyString()] = operationCID
		}
		return nil
	}
	for _, root := range roots {
		if err := visit(root); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func flattenModule(module *Module) ([]flatBlock, []flatOperation, error) {
	var blocks []flatBlock
	var operations []flatOperation
	var regionOrdinal uint64
	var walk func(*Region, int) error
	walk = func(region *Region, depth int) error {
		if depth >= maxNesting {
			return fmt.Errorf("region nesting exceeds %d", maxNesting)
		}
		currentRegion := regionOrdinal
		regionOrdinal++
		for blockIndex := range region.Blocks {
			block := &region.Blocks[blockIndex]
			blockOrdinal := uint64(len(blocks))
			blocks = append(blocks, flatBlock{ordinal: blockOrdinal, region: currentRegion, block: block})
			for operationIndex := range block.Operations {
				operation := &block.Operations[operationIndex]
				operations = append(operations, flatOperation{
					ordinal: uint64(len(operations)), block: blockOrdinal, index: operationIndex, op: operation,
				})
				for regionIndex := range operation.Regions {
					if err := walk(&operation.Regions[regionIndex], depth+1); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	if err := walk(&module.Root, 0); err != nil {
		return nil, nil, err
	}
	if len(blocks) == 0 {
		return nil, nil, fmt.Errorf("root region has no blocks")
	}
	for _, block := range blocks {
		if len(block.block.Operations) == 0 {
			return nil, nil, fmt.Errorf("block %d has no terminator", block.ordinal)
		}
	}
	return blocks, operations, nil
}

func referenceType(reference ValueRef, use flatOperation, blocks map[uint64]flatBlock, operations map[uint64]flatOperation) (cid.Cid, error) {
	switch reference.Kind {
	case ReferenceArgument:
		block, ok := blocks[reference.Owner]
		if !ok || reference.Owner != use.block || reference.Index >= uint64(len(block.block.Arguments)) {
			return cid.Undef, fmt.Errorf("block argument reference is outside the current block")
		}
		return block.block.Arguments[reference.Index], nil
	case ReferenceResult:
		operation, ok := operations[reference.Owner]
		if !ok || operation.block != use.block || operation.ordinal >= use.ordinal || reference.Index >= uint64(len(operation.op.Results)) {
			return cid.Undef, fmt.Errorf("result reference is forward, missing, or outside the current block")
		}
		return operation.op.Results[reference.Index], nil
	default:
		return cid.Undef, fmt.Errorf("unknown reference kind %d", reference.Kind)
	}
}

func verifyAttributes(values []Attribute, definitions []AttributeDefinition) error {
	if len(values) > len(definitions) {
		return fmt.Errorf("too many attributes")
	}
	byName := make(map[string]Attribute, len(values))
	for _, value := range values {
		byName[value.Name] = value
	}
	for _, definition := range definitions {
		value, found := byName[definition.Name]
		if !found {
			if definition.Required {
				return fmt.Errorf("required attribute %q is absent", definition.Name)
			}
			continue
		}
		if value.Value.Kind != definition.Kind {
			return fmt.Errorf("attribute %q has kind %q, want %q", definition.Name, value.Value.Kind, definition.Kind)
		}
		delete(byName, definition.Name)
	}
	for name := range byName {
		return fmt.Errorf("unknown attribute %q", name)
	}
	return nil
}

func collectValueLinks(ctx context.Context, store Store, value gridmachine.Value, required map[string]cid.Cid) error {
	switch value.Kind {
	case gridmachine.ValueCID:
		if _, err := readExact(ctx, store, value.CID); err != nil {
			return err
		}
		required[value.CID.KeyString()] = value.CID
	case gridmachine.ValueList:
		for _, item := range value.List {
			if err := collectValueLinks(ctx, store, item, required); err != nil {
				return err
			}
		}
	}
	return nil
}

func mapCIDs(values map[string]cid.Cid) []cid.Cid {
	result := make([]cid.Cid, 0, len(values))
	for _, value := range values {
		result = append(result, value)
	}
	sort.Slice(result, func(left, right int) bool {
		return bytes.Compare(result[left].Bytes(), result[right].Bytes()) < 0
	})
	return result
}

func containsCID(values []cid.Cid, target cid.Cid) bool {
	for _, value := range values {
		if value.Equals(target) {
			return true
		}
	}
	return false
}

func classifyDefinition(target ConversionTarget, environment *resolvedEnvironment, definition cid.Cid) Legality {
	for _, binding := range target.Bindings {
		if binding.Definition.Equals(definition) {
			return Legal
		}
	}
	owner, ok := environment.operationOwner[definition.KeyString()]
	if ok && containsCID(target.IllegalDialects, owner) {
		return Illegal
	}
	return Unknown
}

// Classify reports legality for an operation within the supplied module's
// exact dialect closure.
func Classify(ctx context.Context, store Store, moduleCID, targetCID, definition cid.Cid) (Legality, error) {
	verified, err := verifyModule(ctx, store, moduleCID)
	if err != nil {
		return Unknown, err
	}
	target, err := LoadConversionTarget(ctx, store, targetCID)
	if err != nil {
		return Unknown, err
	}
	return classifyDefinition(target, verified.environment, definition), nil
}
