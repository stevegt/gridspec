package gridir

import (
	"bytes"
	"context"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/gridwire"
	gridmachine "github.com/promisegrid/gridspec/x/grid-machine-language"
)

type loadedRewritePattern struct {
	cid     cid.Cid
	pattern RewritePattern
}

type rewriteProgram struct {
	set      RewriteSet
	byMatch  map[string][]loadedRewritePattern
	output   *resolvedEnvironment
	required []cid.Cid
}

func loadRewriteProgram(ctx context.Context, store Store, passCID cid.Cid, pass Pass) (*rewriteProgram, error) {
	set, err := LoadRewriteSet(ctx, store, pass.RewriteSet)
	if err != nil {
		return nil, err
	}
	if !sameCIDs(pass.InputDialects, set.InputDialects) || !pass.OutputDialect.Equals(set.OutputDialect) {
		return nil, irError(ErrorInvalidDescriptor, passCID, "pass.rewrite-set", "pass and rewrite-set dialect contracts differ")
	}
	input, err := resolveDialects(ctx, store, set.InputDialects)
	if err != nil {
		return nil, err
	}
	output, err := resolveDialects(ctx, store, []cid.Cid{set.OutputDialect})
	if err != nil {
		return nil, err
	}
	required := make(map[string]cid.Cid)
	byMatch := make(map[string][]loadedRewritePattern)
	for _, patternCID := range set.Patterns {
		pattern, err := LoadRewritePattern(ctx, store, patternCID)
		if err != nil {
			return nil, err
		}
		if err := validateRewritePattern(patternCID, pattern, input, output); err != nil {
			return nil, err
		}
		if err := collectRewritePatternLinks(ctx, store, pattern, required); err != nil {
			return nil, irError(ErrorMissingBlock, patternCID, "rewrite-pattern.value", "%v", err)
		}
		loaded := loadedRewritePattern{cid: patternCID, pattern: pattern}
		key := pattern.Match.KeyString()
		byMatch[key] = append(byMatch[key], loaded)
	}
	for _, value := range input.required {
		required[value.KeyString()] = value
	}
	for _, value := range output.required {
		required[value.KeyString()] = value
	}
	required[passCID.KeyString()] = passCID
	required[pass.RewriteSet.KeyString()] = pass.RewriteSet
	for _, patternCID := range set.Patterns {
		required[patternCID.KeyString()] = patternCID
	}
	protocols, err := ProtocolCIDs()
	if err != nil {
		return nil, err
	}
	for _, value := range []cid.Cid{protocols.Pass, protocols.RewritePattern, protocols.RewriteSet} {
		required[value.KeyString()] = value
	}
	return &rewriteProgram{set: set, byMatch: byMatch, output: output, required: mapCIDs(required)}, nil
}

func collectRewritePatternLinks(ctx context.Context, store Store, pattern RewritePattern, required map[string]cid.Cid) error {
	for _, guard := range pattern.Guards {
		if err := collectValueLinks(ctx, store, guard.Value, required); err != nil {
			return err
		}
	}
	for _, replacement := range pattern.Replacements {
		for _, attribute := range replacement.Attributes {
			if attribute.Kind == RewriteAttributeLiteral {
				if err := collectValueLinks(ctx, store, attribute.Value, required); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func validateRewritePattern(patternCID cid.Cid, pattern RewritePattern, input, output *resolvedEnvironment) error {
	matched, ok := input.operations[pattern.Match.KeyString()]
	if !ok {
		return irError(ErrorInvalidDescriptor, patternCID, "rewrite-pattern.match", "matched operation is outside the input dialect closure")
	}
	matchedAttributes := attributeDefinitionsByName(matched.Attributes)
	for index, guard := range pattern.Guards {
		definition, ok := matchedAttributes[guard.Attribute]
		if !ok || definition.Kind != guard.Value.Kind {
			return irError(ErrorInvalidDescriptor, patternCID, fmt.Sprintf("rewrite-pattern.guard[%d]", index), "guard attribute is absent or has a different value kind")
		}
	}
	for replacementIndex, replacement := range pattern.Replacements {
		definition, ok := output.operations[replacement.Definition.KeyString()]
		path := fmt.Sprintf("rewrite-pattern.replacement[%d]", replacementIndex)
		if !ok {
			return irError(ErrorInvalidDescriptor, patternCID, path, "replacement operation is outside the output dialect closure")
		}
		if definition.Regions != 0 {
			return irError(ErrorInvalidDescriptor, patternCID, path, "version-zero local rewrites cannot create regions")
		}
		if len(replacement.Operands) != len(definition.Operands) {
			return irError(ErrorInvalidDescriptor, patternCID, path, "operand count is %d, want %d", len(replacement.Operands), len(definition.Operands))
		}
		for operandIndex, reference := range replacement.Operands {
			if err := validateRewriteReference(reference, replacementIndex, matched, pattern.Replacements, output); err != nil {
				return irError(ErrorInvalidDescriptor, patternCID, fmt.Sprintf("%s.operand[%d]", path, operandIndex), "%v", err)
			}
		}
		if err := validateRewriteAttributes(replacement.Attributes, matchedAttributes, definition.Attributes); err != nil {
			return irError(ErrorInvalidDescriptor, patternCID, path+".attributes", "%v", err)
		}
		if definition.Terminator {
			if !matched.Terminator || replacementIndex != len(pattern.Replacements)-1 {
				return irError(ErrorInvalidDescriptor, patternCID, path, "replacement terminator does not correspond to the matched terminator")
			}
		} else if matched.Terminator && replacementIndex == len(pattern.Replacements)-1 {
			return irError(ErrorInvalidDescriptor, patternCID, path, "matched terminator must end in a replacement terminator")
		}
	}
	if matched.Terminator && len(pattern.Replacements) == 0 {
		return irError(ErrorInvalidDescriptor, patternCID, "rewrite-pattern.replacements", "a terminator cannot be erased")
	}
	if len(pattern.Exports) != len(matched.Results) {
		return irError(ErrorInvalidDescriptor, patternCID, "rewrite-pattern.exports", "export count is %d, want %d", len(pattern.Exports), len(matched.Results))
	}
	for index, reference := range pattern.Exports {
		if err := validateRewriteReference(reference, len(pattern.Replacements), matched, pattern.Replacements, output); err != nil {
			return irError(ErrorInvalidDescriptor, patternCID, fmt.Sprintf("rewrite-pattern.export[%d]", index), "%v", err)
		}
	}
	return nil
}

func validateRewriteReference(reference RewriteReference, replacementIndex int, matched OperationDefinition, replacements []RewriteOperation, output *resolvedEnvironment) error {
	switch reference.Kind {
	case RewriteSourceOperand:
		if reference.Index != 0 || reference.Owner >= uint64(len(matched.Operands)) {
			return fmt.Errorf("source operand reference is outside the matched signature")
		}
	case RewriteReplacementResult:
		if reference.Owner >= uint64(replacementIndex) || reference.Owner >= uint64(len(replacements)) {
			return fmt.Errorf("replacement result reference is forward or absent")
		}
		definition, ok := output.operations[replacements[reference.Owner].Definition.KeyString()]
		if !ok || reference.Index >= uint64(len(definition.Results)) {
			return fmt.Errorf("replacement result is absent")
		}
	default:
		return fmt.Errorf("unknown rewrite reference kind %d", reference.Kind)
	}
	return nil
}

func validateRewriteAttributes(values []RewriteAttribute, source map[string]AttributeDefinition, target []AttributeDefinition) error {
	targetByName := attributeDefinitionsByName(target)
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		definition, ok := targetByName[value.Name]
		if !ok {
			return fmt.Errorf("unknown target attribute %q", value.Name)
		}
		seen[value.Name] = struct{}{}
		switch value.Kind {
		case RewriteAttributeSource:
			sourceDefinition, ok := source[value.Source]
			if !ok || sourceDefinition.Kind != definition.Kind {
				return fmt.Errorf("source attribute %q is absent or has a different kind", value.Source)
			}
		case RewriteAttributeLiteral:
			if value.Value.Kind != definition.Kind {
				return fmt.Errorf("literal for %q has kind %q, want %q", value.Name, value.Value.Kind, definition.Kind)
			}
		default:
			return fmt.Errorf("unknown attribute expression kind %d", value.Kind)
		}
	}
	for _, definition := range target {
		if _, ok := seen[definition.Name]; definition.Required && !ok {
			return fmt.Errorf("required target attribute %q is absent", definition.Name)
		}
	}
	return nil
}

func attributeDefinitionsByName(values []AttributeDefinition) map[string]AttributeDefinition {
	result := make(map[string]AttributeDefinition, len(values))
	for _, value := range values {
		result[value.Name] = value
	}
	return result
}

func applyRewriteProgram(input *verifiedModule, program *rewriteProgram, remaining uint64) (loweredModule, uint64, error) {
	if !sameCIDs(input.module.Dialects, program.set.InputDialects) {
		return loweredModule{}, 0, irError(ErrorUnknownDialect, cid.Undef, "module.dialects", "module dialect roots differ from the rewrite-set inputs")
	}
	if len(input.blocks) != 1 || len(input.module.Root.Blocks) != 1 || len(input.module.Root.Blocks[0].Arguments) != 0 {
		return loweredModule{}, 0, irError(ErrorUnsupportedControl, cid.Undef, "module", "portable version-zero rewriting requires one argument-free root block")
	}
	block := input.module.Root.Blocks[0]
	output := Block{}
	valueMap := make(map[string]ValueRef)
	mapping := make([]OperationMapEntry, 0)
	steps := uint64(0)
	for sourceOrdinal, operation := range block.Operations {
		candidates := make([]loadedRewritePattern, 0, 1)
		for _, candidate := range program.byMatch[operation.Definition.KeyString()] {
			if err := consumeRewriteStep(&steps, remaining, candidate.cid, "rewrite-pattern.match"); err != nil {
				return loweredModule{}, 0, err
			}
			matched, err := rewriteGuardsMatch(candidate.pattern.Guards, operation.Attributes, &steps, remaining, candidate.cid)
			if err != nil {
				return loweredModule{}, 0, err
			}
			if matched {
				candidates = append(candidates, candidate)
			}
		}
		if len(candidates) == 0 {
			return loweredModule{}, 0, irError(ErrorMissingRewrite, operation.Definition, fmt.Sprintf("operation[%d]", sourceOrdinal), "no rewrite pattern matched")
		}
		if len(candidates) > 1 {
			return loweredModule{}, 0, irError(ErrorAmbiguousRewrite, operation.Definition, fmt.Sprintf("operation[%d]", sourceOrdinal), "%d rewrite patterns matched", len(candidates))
		}
		pattern := candidates[0].pattern
		sourceOperands := make([]ValueRef, len(operation.Operands))
		for index, operand := range operation.Operands {
			remapped, err := remapReference(operand, valueMap)
			if err != nil {
				return loweredModule{}, 0, irError(ErrorInvalidModule, operation.Definition, fmt.Sprintf("operation[%d].operand[%d]", sourceOrdinal, index), "%v", err)
			}
			sourceOperands[index] = remapped
		}
		base := uint64(len(output.Operations))
		for replacementIndex, replacement := range pattern.Replacements {
			if err := consumeRewriteStep(&steps, remaining, candidates[0].cid, "rewrite-pattern.replacements"); err != nil {
				return loweredModule{}, 0, err
			}
			definition := program.output.operations[replacement.Definition.KeyString()]
			operands := make([]ValueRef, len(replacement.Operands))
			for index, reference := range replacement.Operands {
				value, err := instantiateRewriteReference(reference, sourceOperands, base, pattern.Replacements, program.output)
				if err != nil {
					return loweredModule{}, 0, irError(ErrorInvalidDescriptor, candidates[0].cid, fmt.Sprintf("replacement[%d].operand[%d]", replacementIndex, index), "%v", err)
				}
				operands[index] = value
			}
			attributes, err := instantiateRewriteAttributes(replacement.Attributes, operation.Attributes)
			if err != nil {
				return loweredModule{}, 0, irError(ErrorInvalidDescriptor, candidates[0].cid, fmt.Sprintf("replacement[%d].attributes", replacementIndex), "%v", err)
			}
			ordinal := uint64(len(output.Operations))
			output.Operations = append(output.Operations, Operation{
				Definition: replacement.Definition,
				Operands:   operands,
				Results:    append([]cid.Cid(nil), definition.Results...),
				Attributes: attributes,
				Location:   cloneLocation(operation.Location),
			})
			mapping = append(mapping, OperationMapEntry{Output: ordinal, Input: uint64(sourceOrdinal)})
		}
		for resultIndex, export := range pattern.Exports {
			value, err := instantiateRewriteReference(export, sourceOperands, base, pattern.Replacements, program.output)
			if err != nil {
				return loweredModule{}, 0, irError(ErrorInvalidDescriptor, candidates[0].cid, fmt.Sprintf("export[%d]", resultIndex), "%v", err)
			}
			valueMap[resultKey(uint64(sourceOrdinal), uint64(resultIndex))] = value
		}
	}
	return loweredModule{
		module: Module{Dialects: []cid.Cid{program.set.OutputDialect}, Root: Region{Blocks: []Block{output}}},
		mapOps: mapping,
	}, steps, nil
}

func instantiateRewriteReference(reference RewriteReference, sourceOperands []ValueRef, base uint64, replacements []RewriteOperation, output *resolvedEnvironment) (ValueRef, error) {
	switch reference.Kind {
	case RewriteSourceOperand:
		if reference.Index != 0 || reference.Owner >= uint64(len(sourceOperands)) {
			return ValueRef{}, fmt.Errorf("source operand is outside the matched operation")
		}
		return sourceOperands[reference.Owner], nil
	case RewriteReplacementResult:
		if reference.Owner >= uint64(len(replacements)) {
			return ValueRef{}, fmt.Errorf("replacement operation is absent")
		}
		definition, ok := output.operations[replacements[reference.Owner].Definition.KeyString()]
		if !ok || reference.Index >= uint64(len(definition.Results)) {
			return ValueRef{}, fmt.Errorf("replacement result is absent")
		}
		return ValueRef{Kind: ReferenceResult, Owner: base + reference.Owner, Index: reference.Index}, nil
	default:
		return ValueRef{}, fmt.Errorf("unknown rewrite reference kind %d", reference.Kind)
	}
}

func instantiateRewriteAttributes(expressions []RewriteAttribute, source []Attribute) ([]Attribute, error) {
	result := make([]Attribute, len(expressions))
	for index, expression := range expressions {
		result[index].Name = expression.Name
		switch expression.Kind {
		case RewriteAttributeSource:
			value, ok := attribute(source, expression.Source)
			if !ok {
				return nil, fmt.Errorf("source attribute %q is absent", expression.Source)
			}
			result[index].Value = cloneMachineValue(value)
		case RewriteAttributeLiteral:
			result[index].Value = cloneMachineValue(expression.Value)
		default:
			return nil, fmt.Errorf("unknown attribute expression kind %d", expression.Kind)
		}
	}
	return result, nil
}

func rewriteGuardsMatch(guards []RewriteGuard, attributes []Attribute, steps *uint64, remaining uint64, patternCID cid.Cid) (bool, error) {
	for index, guard := range guards {
		if err := consumeRewriteStep(steps, remaining, patternCID, fmt.Sprintf("rewrite-pattern.guard[%d]", index)); err != nil {
			return false, err
		}
		actual, ok := attribute(attributes, guard.Attribute)
		if !ok {
			return false, nil
		}
		equal, err := machineValuesEqual(actual, guard.Value)
		if err != nil {
			return false, err
		}
		switch guard.Predicate {
		case GuardEqual:
			if !equal {
				return false, nil
			}
		case GuardNotEqual:
			if equal {
				return false, nil
			}
		default:
			return false, fmt.Errorf("unknown guard predicate %q", guard.Predicate)
		}
	}
	return true, nil
}

func consumeRewriteStep(steps *uint64, remaining uint64, blockCID cid.Cid, path string) error {
	if *steps >= remaining {
		return irError(ErrorRewriteLimit, blockCID, path, "rewrite bound exhausted")
	}
	*steps = *steps + 1
	return nil
}

func machineValuesEqual(left, right gridmachine.Value) (bool, error) {
	leftWire, err := valueToWire(left, 0)
	if err != nil {
		return false, err
	}
	rightWire, err := valueToWire(right, 0)
	if err != nil {
		return false, err
	}
	leftBytes, err := gridwire.Encode(leftWire)
	if err != nil {
		return false, err
	}
	rightBytes, err := gridwire.Encode(rightWire)
	if err != nil {
		return false, err
	}
	return bytes.Equal(leftBytes, rightBytes), nil
}

func cloneMachineValue(value gridmachine.Value) gridmachine.Value {
	result := value
	result.Bytes = append([]byte(nil), value.Bytes...)
	result.List = make([]gridmachine.Value, len(value.List))
	for index, item := range value.List {
		result.List[index] = cloneMachineValue(item)
	}
	return result
}
