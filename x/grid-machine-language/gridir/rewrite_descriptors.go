package gridir

import (
	"bytes"
	"context"
	"fmt"
	"sort"

	"github.com/fxamacker/cbor/v2"
	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/gridwire"
	gridmachine "github.com/promisegrid/gridspec/x/grid-machine-language"
)

func rewriteReferenceWire(value RewriteReference) (any, error) {
	switch value.Kind {
	case RewriteSourceOperand:
		if value.Index != 0 {
			return nil, fmt.Errorf("source operand reference index must be zero")
		}
	case RewriteReplacementResult:
	default:
		return nil, fmt.Errorf("unknown rewrite reference kind %d", value.Kind)
	}
	return []any{uint64(value.Kind), value.Owner, value.Index}, nil
}

func rewriteReferencesWire(values []RewriteReference) ([]any, error) {
	result := make([]any, len(values))
	for index, value := range values {
		encoded, err := rewriteReferenceWire(value)
		if err != nil {
			return nil, fmt.Errorf("reference %d: %w", index, err)
		}
		result[index] = encoded
	}
	return result, nil
}

func decodeRewriteReference(raw []byte) (RewriteReference, error) {
	var fields []cbor.RawMessage
	if err := gridwire.Canonical(raw, &fields); err != nil || len(fields) != 3 {
		return RewriteReference{}, fmt.Errorf("rewrite reference must contain three fields")
	}
	var kind uint64
	value := RewriteReference{}
	if err := gridwire.Canonical(fields[0], &kind); err != nil {
		return RewriteReference{}, err
	}
	value.Kind = RewriteReferenceKind(kind)
	if err := gridwire.Canonical(fields[1], &value.Owner); err != nil {
		return RewriteReference{}, err
	}
	if err := gridwire.Canonical(fields[2], &value.Index); err != nil {
		return RewriteReference{}, err
	}
	if _, err := rewriteReferenceWire(value); err != nil {
		return RewriteReference{}, err
	}
	return value, nil
}

func decodeRewriteReferences(raw []byte) ([]RewriteReference, error) {
	var messages []cbor.RawMessage
	if err := gridwire.Canonical(raw, &messages); err != nil {
		return nil, err
	}
	if len(messages) > maxObjects {
		return nil, fmt.Errorf("rewrite reference count exceeds %d", maxObjects)
	}
	result := make([]RewriteReference, len(messages))
	for index, message := range messages {
		value, err := decodeRewriteReference(message)
		if err != nil {
			return nil, fmt.Errorf("reference %d: %w", index, err)
		}
		result[index] = value
	}
	return result, nil
}

func rewriteGuardWire(value RewriteGuard) (any, []byte, error) {
	if !validName(value.Attribute) {
		return nil, nil, fmt.Errorf("guard attribute name is invalid")
	}
	switch value.Predicate {
	case GuardEqual, GuardNotEqual:
	default:
		return nil, nil, fmt.Errorf("unknown guard predicate %q", value.Predicate)
	}
	encodedValue, err := valueToWire(value.Value, 0)
	if err != nil {
		return nil, nil, err
	}
	wire := []any{value.Attribute, string(value.Predicate), encodedValue}
	key, err := gridwire.Encode(wire)
	return wire, key, err
}

func canonicalRewriteGuards(values []RewriteGuard) ([]RewriteGuard, error) {
	type keyedGuard struct {
		value RewriteGuard
		key   []byte
	}
	keyed := make([]keyedGuard, len(values))
	for index, value := range values {
		_, key, err := rewriteGuardWire(value)
		if err != nil {
			return nil, fmt.Errorf("guard %d: %w", index, err)
		}
		keyed[index] = keyedGuard{value: value, key: key}
	}
	sort.Slice(keyed, func(left, right int) bool { return bytes.Compare(keyed[left].key, keyed[right].key) < 0 })
	result := make([]RewriteGuard, len(keyed))
	for index, value := range keyed {
		if index > 0 && bytes.Equal(value.key, keyed[index-1].key) {
			return nil, fmt.Errorf("duplicate guard")
		}
		result[index] = value.value
	}
	return result, nil
}

func sameRewriteGuards(left, right []RewriteGuard) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		_, leftKey, leftErr := rewriteGuardWire(left[index])
		_, rightKey, rightErr := rewriteGuardWire(right[index])
		if leftErr != nil || rightErr != nil || !bytes.Equal(leftKey, rightKey) {
			return false
		}
	}
	return true
}

func zeroMachineValue(value gridmachine.Value) bool {
	return value.Kind == "" && !value.Bool && value.Int == 0 && value.Text == "" &&
		len(value.Bytes) == 0 && !value.CID.Defined() && len(value.List) == 0
}

func rewriteAttributeWire(value RewriteAttribute) (any, error) {
	if !validName(value.Name) {
		return nil, fmt.Errorf("target attribute name is invalid")
	}
	switch value.Kind {
	case RewriteAttributeSource:
		if !validName(value.Source) || !zeroMachineValue(value.Value) {
			return nil, fmt.Errorf("source attribute expression requires only a valid source name")
		}
		return []any{value.Name, uint64(value.Kind), value.Source}, nil
	case RewriteAttributeLiteral:
		if value.Source != "" {
			return nil, fmt.Errorf("literal attribute expression must not name a source")
		}
		encoded, err := valueToWire(value.Value, 0)
		if err != nil {
			return nil, err
		}
		return []any{value.Name, uint64(value.Kind), encoded}, nil
	default:
		return nil, fmt.Errorf("unknown attribute expression kind %d", value.Kind)
	}
}

func canonicalRewriteAttributes(values []RewriteAttribute) ([]RewriteAttribute, error) {
	result := append([]RewriteAttribute(nil), values...)
	sort.Slice(result, func(left, right int) bool { return result[left].Name < result[right].Name })
	for index, value := range result {
		if _, err := rewriteAttributeWire(value); err != nil {
			return nil, fmt.Errorf("attribute %d: %w", index, err)
		}
		if index > 0 && value.Name == result[index-1].Name {
			return nil, fmt.Errorf("duplicate replacement attribute %q", value.Name)
		}
	}
	return result, nil
}

func sameRewriteAttributes(left, right []RewriteAttribute) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		leftWire, leftErr := rewriteAttributeWire(left[index])
		rightWire, rightErr := rewriteAttributeWire(right[index])
		leftBytes, leftEncodeErr := gridwire.Encode(leftWire)
		rightBytes, rightEncodeErr := gridwire.Encode(rightWire)
		if leftErr != nil || rightErr != nil || leftEncodeErr != nil || rightEncodeErr != nil || !bytes.Equal(leftBytes, rightBytes) {
			return false
		}
	}
	return true
}

func PutRewritePattern(ctx context.Context, store Store, value RewritePattern) (cid.Cid, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	value.Profile, err = profileOrDefault(value.Profile, protocols)
	if err != nil || !value.Match.Defined() || len(value.Guards) > maxObjects ||
		len(value.Replacements) > maxObjects || len(value.Exports) > maxObjects {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "rewrite-pattern", "profile, match, and bounded collections are required")
	}
	value.Guards, err = canonicalRewriteGuards(value.Guards)
	if err != nil {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "rewrite-pattern.guards", "%v", err)
	}
	guardWire := make([]any, len(value.Guards))
	for index, guard := range value.Guards {
		guardWire[index], _, _ = rewriteGuardWire(guard)
	}
	replacementWire := make([]any, len(value.Replacements))
	for index, replacement := range value.Replacements {
		if !replacement.Definition.Defined() {
			return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "rewrite-pattern.replacements", "replacement %d has no definition", index)
		}
		operands, err := rewriteReferencesWire(replacement.Operands)
		if err != nil {
			return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "rewrite-pattern.replacements", "replacement %d: %v", index, err)
		}
		attributes, err := canonicalRewriteAttributes(replacement.Attributes)
		if err != nil {
			return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "rewrite-pattern.replacements", "replacement %d: %v", index, err)
		}
		attributeWire := make([]any, len(attributes))
		for attributeIndex, attribute := range attributes {
			attributeWire[attributeIndex], _ = rewriteAttributeWire(attribute)
		}
		replacementWire[index] = []any{gridwire.TagCID(replacement.Definition), operands, attributeWire}
	}
	exports, err := rewriteReferencesWire(value.Exports)
	if err != nil {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "rewrite-pattern.exports", "%v", err)
	}
	profile, _ := gridwire.EncodeCID(value.Profile)
	match, _ := gridwire.EncodeCID(value.Match)
	guards, _ := slot(guardWire)
	replacements, _ := slot(replacementWire)
	exportSlot, _ := slot(exports)
	return putEnvelope(ctx, store, protocols.RewritePattern, profile, match, guards, replacements, exportSlot)
}

func LoadRewritePattern(ctx context.Context, store Store, blockCID cid.Cid) (RewritePattern, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return RewritePattern{}, err
	}
	slots, err := loadEnvelope(ctx, store, blockCID, protocols.RewritePattern, 5)
	if err != nil {
		return RewritePattern{}, err
	}
	value := RewritePattern{}
	value.Profile, err = gridwire.DecodeCID(slots[0])
	if err == nil {
		value.Match, err = gridwire.DecodeCID(slots[1])
	}
	var guardMessages []cbor.RawMessage
	if err == nil {
		err = gridwire.Canonical(slots[2], &guardMessages)
	}
	if len(guardMessages) > maxObjects {
		err = fmt.Errorf("guard count exceeds %d", maxObjects)
	}
	value.Guards = make([]RewriteGuard, len(guardMessages))
	for index, raw := range guardMessages {
		var fields []cbor.RawMessage
		if err == nil {
			err = gridwire.Canonical(raw, &fields)
		}
		if err != nil || len(fields) != 3 {
			err = fmt.Errorf("guard %d is malformed", index)
			break
		}
		var predicate string
		err = gridwire.Canonical(fields[0], &value.Guards[index].Attribute)
		if err == nil {
			err = gridwire.Canonical(fields[1], &predicate)
		}
		value.Guards[index].Predicate = GuardPredicate(predicate)
		if err == nil {
			value.Guards[index].Value, err = decodeValue(fields[2], 0)
		}
	}
	canonicalGuards, guardErr := canonicalRewriteGuards(value.Guards)
	if err == nil && (guardErr != nil || !sameRewriteGuards(value.Guards, canonicalGuards)) {
		err = fmt.Errorf("guards are not canonical: %v", guardErr)
	}
	var replacementMessages []cbor.RawMessage
	if err == nil {
		err = gridwire.Canonical(slots[3], &replacementMessages)
	}
	if len(replacementMessages) > maxObjects {
		err = fmt.Errorf("replacement count exceeds %d", maxObjects)
	}
	value.Replacements = make([]RewriteOperation, len(replacementMessages))
	for index, raw := range replacementMessages {
		var fields []cbor.RawMessage
		if err == nil {
			err = gridwire.Canonical(raw, &fields)
		}
		if err != nil || len(fields) != 3 {
			err = fmt.Errorf("replacement %d is malformed", index)
			break
		}
		var definitionTag cbor.Tag
		err = gridwire.Canonical(fields[0], &definitionTag)
		if err == nil {
			value.Replacements[index].Definition, err = gridwire.ParseCIDTag(definitionTag)
		}
		if err == nil {
			value.Replacements[index].Operands, err = decodeRewriteReferences(fields[1])
		}
		var attributeMessages []cbor.RawMessage
		if err == nil {
			err = gridwire.Canonical(fields[2], &attributeMessages)
		}
		value.Replacements[index].Attributes = make([]RewriteAttribute, len(attributeMessages))
		for attributeIndex, attributeRaw := range attributeMessages {
			var attributeFields []cbor.RawMessage
			if err == nil {
				err = gridwire.Canonical(attributeRaw, &attributeFields)
			}
			if err != nil || len(attributeFields) != 3 {
				err = fmt.Errorf("replacement %d attribute %d is malformed", index, attributeIndex)
				break
			}
			attribute := &value.Replacements[index].Attributes[attributeIndex]
			var kind uint64
			err = gridwire.Canonical(attributeFields[0], &attribute.Name)
			if err == nil {
				err = gridwire.Canonical(attributeFields[1], &kind)
			}
			attribute.Kind = RewriteAttributeKind(kind)
			if err == nil {
				switch attribute.Kind {
				case RewriteAttributeSource:
					err = gridwire.Canonical(attributeFields[2], &attribute.Source)
				case RewriteAttributeLiteral:
					attribute.Value, err = decodeValue(attributeFields[2], 0)
				default:
					err = fmt.Errorf("unknown attribute expression kind %d", kind)
				}
			}
		}
		canonicalAttributes, attributeErr := canonicalRewriteAttributes(value.Replacements[index].Attributes)
		if err == nil && (attributeErr != nil || !sameRewriteAttributes(value.Replacements[index].Attributes, canonicalAttributes)) {
			err = fmt.Errorf("replacement %d attributes are not canonical: %v", index, attributeErr)
		}
	}
	if err == nil {
		value.Exports, err = decodeRewriteReferences(slots[4])
	}
	if err != nil || !value.Profile.Equals(protocols.Profile) || !value.Match.Defined() {
		return RewritePattern{}, irError(ErrorInvalidDescriptor, blockCID, "rewrite-pattern", "invalid rewrite pattern: %v", err)
	}
	return value, nil
}

func PutRewriteSet(ctx context.Context, store Store, value RewriteSet) (cid.Cid, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	value.Profile, err = profileOrDefault(value.Profile, protocols)
	if err != nil || !value.OutputDialect.Defined() {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "rewrite-set", "profile and output dialect are required")
	}
	value.InputDialects, err = canonicalCIDs(value.InputDialects)
	if err != nil || len(value.InputDialects) == 0 {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "rewrite-set.inputs", "at least one unique input dialect is required")
	}
	value.Patterns, err = canonicalCIDs(value.Patterns)
	if err != nil || len(value.Patterns) == 0 {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "rewrite-set.patterns", "at least one unique pattern is required")
	}
	inputs, _ := cidTags(value.InputDialects)
	patterns, _ := cidTags(value.Patterns)
	profile, _ := gridwire.EncodeCID(value.Profile)
	inputSlot, _ := slot(inputs)
	output, _ := gridwire.EncodeCID(value.OutputDialect)
	patternSlot, _ := slot(patterns)
	return putEnvelope(ctx, store, protocols.RewriteSet, profile, inputSlot, output, patternSlot)
}

func LoadRewriteSet(ctx context.Context, store Store, blockCID cid.Cid) (RewriteSet, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return RewriteSet{}, err
	}
	slots, err := loadEnvelope(ctx, store, blockCID, protocols.RewriteSet, 4)
	if err != nil {
		return RewriteSet{}, err
	}
	value := RewriteSet{}
	value.Profile, err = gridwire.DecodeCID(slots[0])
	if err == nil {
		value.InputDialects, err = decodeCIDTags(slots[1])
	}
	if err == nil {
		value.OutputDialect, err = gridwire.DecodeCID(slots[2])
	}
	if err == nil {
		value.Patterns, err = decodeCIDTags(slots[3])
	}
	if err != nil || !value.Profile.Equals(protocols.Profile) || len(value.InputDialects) == 0 ||
		len(value.Patterns) == 0 || !isCanonicalCIDs(value.InputDialects) || !isCanonicalCIDs(value.Patterns) {
		return RewriteSet{}, irError(ErrorInvalidDescriptor, blockCID, "rewrite-set", "invalid rewrite set: %v", err)
	}
	return value, nil
}
