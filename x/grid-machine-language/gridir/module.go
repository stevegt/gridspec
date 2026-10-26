package gridir

import (
	"context"
	"fmt"

	"github.com/fxamacker/cbor/v2"
	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/gridwire"
)

type objectCounts struct {
	blocks     uint64
	operations uint64
}

func PutModule(ctx context.Context, store Store, value Module) (cid.Cid, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	value.Profile, err = profileOrDefault(value.Profile, protocols)
	if err != nil {
		return cid.Undef, err
	}
	value.Dialects, err = canonicalCIDs(value.Dialects)
	if err != nil || len(value.Dialects) == 0 {
		return cid.Undef, irError(ErrorInvalidModule, cid.Undef, "module.dialects", "at least one unique dialect is required")
	}
	counts := objectCounts{}
	root, err := regionToWire(value.Root, 0, &counts)
	if err != nil {
		return cid.Undef, irError(ErrorInvalidModule, cid.Undef, "module.root", "%v", err)
	}
	dialectTags, _ := cidTags(value.Dialects)
	profile, _ := gridwire.EncodeCID(value.Profile)
	dialects, _ := slot(dialectTags)
	rootSlot, _ := slot(root)
	return putEnvelope(ctx, store, protocols.Module, profile, dialects, rootSlot)
}

func LoadModule(ctx context.Context, store Store, blockCID cid.Cid) (Module, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return Module{}, err
	}
	slots, err := loadEnvelope(ctx, store, blockCID, protocols.Module, 3)
	if err != nil {
		return Module{}, err
	}
	value := Module{}
	value.Profile, err = gridwire.DecodeCID(slots[0])
	if err == nil {
		value.Dialects, err = decodeCIDTags(slots[1])
	}
	counts := objectCounts{}
	if err == nil {
		value.Root, err = decodeRegion(slots[2], 0, &counts)
	}
	if err != nil || !value.Profile.Equals(protocols.Profile) || len(value.Dialects) == 0 || !isCanonicalCIDs(value.Dialects) {
		return Module{}, irError(ErrorInvalidModule, blockCID, "module", "invalid canonical module: %v", err)
	}
	return value, nil
}

func regionToWire(region Region, depth int, counts *objectCounts) (any, error) {
	if depth >= maxNesting {
		return nil, fmt.Errorf("region nesting exceeds %d", maxNesting)
	}
	counts.blocks += uint64(len(region.Blocks))
	if counts.blocks > maxObjects {
		return nil, fmt.Errorf("block count exceeds %d", maxObjects)
	}
	blocks := make([]any, len(region.Blocks))
	for blockIndex, block := range region.Blocks {
		argumentTags, err := cidTags(block.Arguments)
		if err != nil {
			return nil, fmt.Errorf("block %d arguments: %w", blockIndex, err)
		}
		counts.operations += uint64(len(block.Operations))
		if counts.operations > maxObjects {
			return nil, fmt.Errorf("operation count exceeds %d", maxObjects)
		}
		operations := make([]any, len(block.Operations))
		for operationIndex, operation := range block.Operations {
			encoded, err := operationToWire(operation, depth, counts)
			if err != nil {
				return nil, fmt.Errorf("block %d operation %d: %w", blockIndex, operationIndex, err)
			}
			operations[operationIndex] = encoded
		}
		blocks[blockIndex] = []any{argumentTags, operations}
	}
	return blocks, nil
}

func operationToWire(operation Operation, depth int, counts *objectCounts) (any, error) {
	if !operation.Definition.Defined() {
		return nil, fmt.Errorf("operation definition is undefined")
	}
	operands := make([]any, len(operation.Operands))
	for index, operand := range operation.Operands {
		if operand.Kind != ReferenceArgument && operand.Kind != ReferenceResult {
			return nil, fmt.Errorf("operand %d has unknown reference kind", index)
		}
		operands[index] = []any{uint64(operand.Kind), operand.Owner, operand.Index}
	}
	resultTags, err := cidTags(operation.Results)
	if err != nil {
		return nil, fmt.Errorf("results: %w", err)
	}
	attributes, err := sortAttributes(operation.Attributes)
	if err != nil {
		return nil, err
	}
	attributeWire := make([]any, len(attributes))
	for index, attribute := range attributes {
		encoded, err := valueToWire(attribute.Value, 0)
		if err != nil {
			return nil, fmt.Errorf("attribute %q: %w", attribute.Name, err)
		}
		attributeWire[index] = []any{attribute.Name, encoded}
	}
	regions := make([]any, len(operation.Regions))
	for index, region := range operation.Regions {
		encoded, err := regionToWire(region, depth+1, counts)
		if err != nil {
			return nil, fmt.Errorf("region %d: %w", index, err)
		}
		regions[index] = encoded
	}
	successors := make([]any, len(operation.Successors))
	for index, successor := range operation.Successors {
		arguments := make([]any, len(successor.Arguments))
		for argumentIndex, argument := range successor.Arguments {
			if argument.Kind != ReferenceArgument && argument.Kind != ReferenceResult {
				return nil, fmt.Errorf("successor %d argument %d has unknown reference kind", index, argumentIndex)
			}
			arguments[argumentIndex] = []any{uint64(argument.Kind), argument.Owner, argument.Index}
		}
		successors[index] = []any{successor.Block, arguments}
	}
	var location any
	if operation.Location != nil {
		if !operation.Location.Source.Defined() || operation.Location.Start > operation.Location.End {
			return nil, fmt.Errorf("invalid source location")
		}
		location = []any{gridwire.TagCID(operation.Location.Source), operation.Location.Start, operation.Location.End}
	}
	return []any{
		gridwire.TagCID(operation.Definition), operands, resultTags, attributeWire,
		regions, successors, location,
	}, nil
}

func decodeRegion(raw []byte, depth int, counts *objectCounts) (Region, error) {
	if depth >= maxNesting {
		return Region{}, fmt.Errorf("region nesting exceeds %d", maxNesting)
	}
	var blockMessages []cbor.RawMessage
	if err := gridwire.Canonical(raw, &blockMessages); err != nil {
		return Region{}, err
	}
	counts.blocks += uint64(len(blockMessages))
	if counts.blocks > maxObjects {
		return Region{}, fmt.Errorf("block count exceeds %d", maxObjects)
	}
	region := Region{Blocks: make([]Block, len(blockMessages))}
	for blockIndex, blockRaw := range blockMessages {
		var fields []cbor.RawMessage
		if err := gridwire.Canonical(blockRaw, &fields); err != nil || len(fields) != 2 {
			return Region{}, fmt.Errorf("block %d must contain arguments and operations", blockIndex)
		}
		arguments, err := decodeCIDTags(fields[0])
		if err != nil {
			return Region{}, fmt.Errorf("block %d arguments: %w", blockIndex, err)
		}
		region.Blocks[blockIndex].Arguments = arguments
		var operationMessages []cbor.RawMessage
		if err := gridwire.Canonical(fields[1], &operationMessages); err != nil {
			return Region{}, fmt.Errorf("block %d operations: %w", blockIndex, err)
		}
		counts.operations += uint64(len(operationMessages))
		if counts.operations > maxObjects {
			return Region{}, fmt.Errorf("operation count exceeds %d", maxObjects)
		}
		region.Blocks[blockIndex].Operations = make([]Operation, len(operationMessages))
		for operationIndex, operationRaw := range operationMessages {
			operation, err := decodeOperation(operationRaw, depth, counts)
			if err != nil {
				return Region{}, fmt.Errorf("block %d operation %d: %w", blockIndex, operationIndex, err)
			}
			region.Blocks[blockIndex].Operations[operationIndex] = operation
		}
	}
	return region, nil
}

func decodeOperation(raw []byte, depth int, counts *objectCounts) (Operation, error) {
	var fields []cbor.RawMessage
	if err := gridwire.Canonical(raw, &fields); err != nil || len(fields) != 7 {
		return Operation{}, fmt.Errorf("operation must contain seven fields")
	}
	operation := Operation{}
	var definitionTag cbor.Tag
	if err := gridwire.Canonical(fields[0], &definitionTag); err != nil {
		return Operation{}, err
	}
	definition, err := gridwire.ParseCIDTag(definitionTag)
	if err != nil {
		return Operation{}, err
	}
	operation.Definition = definition
	operation.Operands, err = decodeReferences(fields[1])
	if err != nil {
		return Operation{}, fmt.Errorf("operands: %w", err)
	}
	operation.Results, err = decodeCIDTags(fields[2])
	if err != nil {
		return Operation{}, fmt.Errorf("results: %w", err)
	}
	var attributeMessages []cbor.RawMessage
	if err := gridwire.Canonical(fields[3], &attributeMessages); err != nil {
		return Operation{}, err
	}
	operation.Attributes = make([]Attribute, len(attributeMessages))
	for index, attributeRaw := range attributeMessages {
		var pair []cbor.RawMessage
		if err := gridwire.Canonical(attributeRaw, &pair); err != nil || len(pair) != 2 {
			return Operation{}, fmt.Errorf("attribute %d is malformed", index)
		}
		if err := gridwire.Canonical(pair[0], &operation.Attributes[index].Name); err != nil {
			return Operation{}, err
		}
		value, err := decodeValue(pair[1], 0)
		if err != nil {
			return Operation{}, fmt.Errorf("attribute %q: %w", operation.Attributes[index].Name, err)
		}
		operation.Attributes[index].Value = value
	}
	canonicalAttributes, err := sortAttributes(operation.Attributes)
	if err != nil || !sameAttributes(operation.Attributes, canonicalAttributes) {
		return Operation{}, fmt.Errorf("attributes are not canonical: %v", err)
	}
	var regionMessages []cbor.RawMessage
	if err := gridwire.Canonical(fields[4], &regionMessages); err != nil {
		return Operation{}, err
	}
	operation.Regions = make([]Region, len(regionMessages))
	for index, regionRaw := range regionMessages {
		region, err := decodeRegion(regionRaw, depth+1, counts)
		if err != nil {
			return Operation{}, fmt.Errorf("region %d: %w", index, err)
		}
		operation.Regions[index] = region
	}
	var successorMessages []cbor.RawMessage
	if err := gridwire.Canonical(fields[5], &successorMessages); err != nil {
		return Operation{}, err
	}
	operation.Successors = make([]Successor, len(successorMessages))
	for index, successorRaw := range successorMessages {
		var successorFields []cbor.RawMessage
		if err := gridwire.Canonical(successorRaw, &successorFields); err != nil || len(successorFields) != 2 {
			return Operation{}, fmt.Errorf("successor %d is malformed", index)
		}
		if err := gridwire.Canonical(successorFields[0], &operation.Successors[index].Block); err != nil {
			return Operation{}, err
		}
		arguments, err := decodeReferences(successorFields[1])
		if err != nil {
			return Operation{}, err
		}
		operation.Successors[index].Arguments = arguments
	}
	var locationValue any
	if err := gridwire.Canonical(fields[6], &locationValue); err != nil {
		return Operation{}, err
	}
	if locationValue != nil {
		var locationFields []cbor.RawMessage
		if err := gridwire.Canonical(fields[6], &locationFields); err != nil || len(locationFields) != 3 {
			return Operation{}, fmt.Errorf("source location is malformed")
		}
		var sourceTag cbor.Tag
		if err := gridwire.Canonical(locationFields[0], &sourceTag); err != nil {
			return Operation{}, err
		}
		source, err := gridwire.ParseCIDTag(sourceTag)
		if err != nil {
			return Operation{}, err
		}
		location := SourceLocation{Source: source}
		if err := gridwire.Canonical(locationFields[1], &location.Start); err != nil {
			return Operation{}, err
		}
		if err := gridwire.Canonical(locationFields[2], &location.End); err != nil || location.Start > location.End {
			return Operation{}, fmt.Errorf("invalid source range")
		}
		operation.Location = &location
	}
	return operation, nil
}

func decodeReferences(raw []byte) ([]ValueRef, error) {
	var messages []cbor.RawMessage
	if err := gridwire.Canonical(raw, &messages); err != nil {
		return nil, err
	}
	result := make([]ValueRef, len(messages))
	for index, message := range messages {
		var fields []cbor.RawMessage
		if err := gridwire.Canonical(message, &fields); err != nil || len(fields) != 3 {
			return nil, fmt.Errorf("reference %d is malformed", index)
		}
		var kind uint64
		if err := gridwire.Canonical(fields[0], &kind); err != nil {
			return nil, err
		}
		if kind != uint64(ReferenceArgument) && kind != uint64(ReferenceResult) {
			return nil, fmt.Errorf("reference %d has unknown kind %d", index, kind)
		}
		result[index].Kind = ReferenceKind(kind)
		if err := gridwire.Canonical(fields[1], &result[index].Owner); err != nil {
			return nil, err
		}
		if err := gridwire.Canonical(fields[2], &result[index].Index); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func sameAttributes(left, right []Attribute) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index].Name != right[index].Name {
			return false
		}
	}
	return true
}
