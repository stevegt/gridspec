package gridir

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/fxamacker/cbor/v2"
	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/gridwire"
	gridmachine "github.com/promisegrid/gridspec/x/grid-machine-language"
)

func readExact(ctx context.Context, store Store, blockCID cid.Cid) ([]byte, error) {
	if store == nil || !blockCID.Defined() {
		return nil, irError(ErrorMissingBlock, blockCID, "", "store and defined CID are required")
	}
	data, err := store.Get(ctx, blockCID)
	if err != nil {
		return nil, irError(ErrorMissingBlock, blockCID, "", "%v", err)
	}
	if len(data) > maxBlockBytes {
		return nil, irError(ErrorLimit, blockCID, "", "block exceeds 64 MiB")
	}
	recomputed, err := blockCID.Prefix().Sum(data)
	if err != nil || !recomputed.Equals(blockCID) {
		return nil, irError(ErrorCorruptBlock, blockCID, "", "bytes do not match CID")
	}
	return data, nil
}

func putEnvelope(ctx context.Context, store Store, protocol cid.Cid, slots ...[]byte) (cid.Cid, error) {
	data, err := gridwire.BuildEnvelope(protocol, slots...)
	if err != nil {
		return cid.Undef, err
	}
	if len(data) > maxBlockBytes {
		return cid.Undef, irError(ErrorLimit, cid.Undef, "", "Grid IR block exceeds 64 MiB")
	}
	blockCID, err := gridwire.GridCID(data)
	if err != nil {
		return cid.Undef, err
	}
	if err := store.Put(ctx, blockCID, data); err != nil {
		return cid.Undef, err
	}
	return blockCID, nil
}

func loadEnvelope(ctx context.Context, store Store, blockCID, protocol cid.Cid, slots int) ([][]byte, error) {
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return nil, err
	}
	if blockCID.Prefix().Codec != gridwire.GridCBORCodec {
		return nil, irError(ErrorInvalidEncoding, blockCID, "", "object must use Grid-CBOR codec")
	}
	envelope, err := gridwire.ParseEnvelope(data)
	if err != nil {
		return nil, irError(ErrorInvalidEncoding, blockCID, "", "%v", err)
	}
	if !envelope.Protocol.Equals(protocol) || len(envelope.Slots) != slots {
		return nil, irError(ErrorInvalidEncoding, blockCID, "", "unexpected protocol or slot count")
	}
	return envelope.Slots, nil
}

func validName(value string) bool {
	return value != "" && value == strings.TrimSpace(value) && !strings.ContainsAny(value, "\r\n") && utf8.ValidString(value)
}

func canonicalCIDs(values []cid.Cid) ([]cid.Cid, error) {
	result := append([]cid.Cid(nil), values...)
	for _, value := range result {
		if !value.Defined() || value.Version() != 1 {
			return nil, fmt.Errorf("defined CIDv1 is required")
		}
	}
	sort.Slice(result, func(left, right int) bool {
		return bytes.Compare(result[left].Bytes(), result[right].Bytes()) < 0
	})
	for index := 1; index < len(result); index++ {
		if result[index].Equals(result[index-1]) {
			return nil, fmt.Errorf("duplicate CID %s", result[index])
		}
	}
	return result, nil
}

func isCanonicalCIDs(values []cid.Cid) bool {
	for index, value := range values {
		if !value.Defined() || value.Version() != 1 {
			return false
		}
		if index > 0 && bytes.Compare(values[index-1].Bytes(), value.Bytes()) >= 0 {
			return false
		}
	}
	return true
}

func cidTags(values []cid.Cid) ([]cbor.Tag, error) {
	result := make([]cbor.Tag, len(values))
	for index, value := range values {
		if !value.Defined() || value.Version() != 1 {
			return nil, fmt.Errorf("CID %d is not defined CIDv1", index)
		}
		result[index] = gridwire.TagCID(value)
	}
	return result, nil
}

func decodeCIDTags(raw []byte) ([]cid.Cid, error) {
	var tags []cbor.Tag
	if err := gridwire.Canonical(raw, &tags); err != nil {
		return nil, err
	}
	result := make([]cid.Cid, len(tags))
	for index, tag := range tags {
		value, err := gridwire.ParseCIDTag(tag)
		if err != nil {
			return nil, fmt.Errorf("CID %d: %w", index, err)
		}
		result[index] = value
	}
	return result, nil
}

func encodeNullableCID(value cid.Cid) any {
	if !value.Defined() {
		return nil
	}
	return gridwire.TagCID(value)
}

func decodeNullableCID(raw []byte) (cid.Cid, error) {
	var value any
	if err := gridwire.Canonical(raw, &value); err != nil {
		return cid.Undef, err
	}
	if value == nil {
		return cid.Undef, nil
	}
	var tag cbor.Tag
	if err := gridwire.Canonical(raw, &tag); err != nil {
		return cid.Undef, err
	}
	return gridwire.ParseCIDTag(tag)
}

func valueToWire(value gridmachine.Value, depth int) (any, error) {
	if depth >= maxNesting {
		return nil, fmt.Errorf("value nesting exceeds %d", maxNesting)
	}
	if value.Kind != gridmachine.ValueBool && value.Bool {
		return nil, fmt.Errorf("unused boolean payload")
	}
	if value.Kind != gridmachine.ValueInt && value.Int != 0 {
		return nil, fmt.Errorf("unused integer payload")
	}
	if value.Kind != gridmachine.ValueText && value.Text != "" {
		return nil, fmt.Errorf("unused text payload")
	}
	if value.Kind != gridmachine.ValueBytes && len(value.Bytes) != 0 {
		return nil, fmt.Errorf("unused bytes payload")
	}
	if value.Kind != gridmachine.ValueCID && value.CID.Defined() {
		return nil, fmt.Errorf("unused CID payload")
	}
	if value.Kind != gridmachine.ValueList && len(value.List) != 0 {
		return nil, fmt.Errorf("unused list payload")
	}
	var payload any
	switch value.Kind {
	case gridmachine.ValueNull:
		payload = nil
	case gridmachine.ValueBool:
		payload = value.Bool
	case gridmachine.ValueInt:
		payload = value.Int
	case gridmachine.ValueText:
		if !utf8.ValidString(value.Text) {
			return nil, fmt.Errorf("text is not UTF-8")
		}
		payload = value.Text
	case gridmachine.ValueBytes:
		payload = append([]byte(nil), value.Bytes...)
	case gridmachine.ValueCID:
		if !value.CID.Defined() {
			return nil, fmt.Errorf("CID value is undefined")
		}
		payload = gridwire.TagCID(value.CID)
	case gridmachine.ValueList:
		items := make([]any, len(value.List))
		for index, item := range value.List {
			encoded, err := valueToWire(item, depth+1)
			if err != nil {
				return nil, fmt.Errorf("list item %d: %w", index, err)
			}
			items[index] = encoded
		}
		payload = items
	default:
		return nil, fmt.Errorf("unsupported value kind %q", value.Kind)
	}
	return []any{string(value.Kind), payload}, nil
}

func decodeValue(raw []byte, depth int) (gridmachine.Value, error) {
	if depth >= maxNesting {
		return gridmachine.Value{}, fmt.Errorf("value nesting exceeds %d", maxNesting)
	}
	var fields []cbor.RawMessage
	if err := gridwire.Canonical(raw, &fields); err != nil || len(fields) != 2 {
		return gridmachine.Value{}, fmt.Errorf("value must be [kind, payload]")
	}
	var kind string
	if err := gridwire.Canonical(fields[0], &kind); err != nil {
		return gridmachine.Value{}, err
	}
	value := gridmachine.Value{Kind: gridmachine.ValueKind(kind)}
	switch value.Kind {
	case gridmachine.ValueNull:
		var item any
		if err := gridwire.Canonical(fields[1], &item); err != nil || item != nil {
			return gridmachine.Value{}, fmt.Errorf("null value has non-null payload")
		}
	case gridmachine.ValueBool:
		if err := gridwire.Canonical(fields[1], &value.Bool); err != nil {
			return gridmachine.Value{}, err
		}
	case gridmachine.ValueInt:
		if err := gridwire.Canonical(fields[1], &value.Int); err != nil {
			return gridmachine.Value{}, err
		}
	case gridmachine.ValueText:
		if err := gridwire.Canonical(fields[1], &value.Text); err != nil || !utf8.ValidString(value.Text) {
			return gridmachine.Value{}, fmt.Errorf("invalid text value")
		}
	case gridmachine.ValueBytes:
		if err := gridwire.Canonical(fields[1], &value.Bytes); err != nil {
			return gridmachine.Value{}, err
		}
	case gridmachine.ValueCID:
		var tag cbor.Tag
		if err := gridwire.Canonical(fields[1], &tag); err != nil {
			return gridmachine.Value{}, err
		}
		parsed, err := gridwire.ParseCIDTag(tag)
		if err != nil {
			return gridmachine.Value{}, err
		}
		value.CID = parsed
	case gridmachine.ValueList:
		var items []cbor.RawMessage
		if err := gridwire.Canonical(fields[1], &items); err != nil {
			return gridmachine.Value{}, err
		}
		value.List = make([]gridmachine.Value, len(items))
		for index, item := range items {
			decoded, err := decodeValue(item, depth+1)
			if err != nil {
				return gridmachine.Value{}, fmt.Errorf("list item %d: %w", index, err)
			}
			value.List[index] = decoded
		}
	default:
		return gridmachine.Value{}, fmt.Errorf("unsupported value kind %q", value.Kind)
	}
	return value, nil
}

func sortAttributes(values []Attribute) ([]Attribute, error) {
	result := append([]Attribute(nil), values...)
	sort.Slice(result, func(left, right int) bool { return result[left].Name < result[right].Name })
	for index, value := range result {
		if !validName(value.Name) {
			return nil, fmt.Errorf("attribute %d has invalid name", index)
		}
		if index > 0 && value.Name == result[index-1].Name {
			return nil, fmt.Errorf("duplicate attribute %q", value.Name)
		}
	}
	return result, nil
}

func sortAttributeDefinitions(values []AttributeDefinition) ([]AttributeDefinition, error) {
	result := append([]AttributeDefinition(nil), values...)
	sort.Slice(result, func(left, right int) bool { return result[left].Name < result[right].Name })
	for index, value := range result {
		if !validName(value.Name) {
			return nil, fmt.Errorf("attribute definition %d has invalid name", index)
		}
		if index > 0 && value.Name == result[index-1].Name {
			return nil, fmt.Errorf("duplicate attribute definition %q", value.Name)
		}
		switch value.Kind {
		case gridmachine.ValueNull, gridmachine.ValueBool, gridmachine.ValueInt,
			gridmachine.ValueText, gridmachine.ValueBytes, gridmachine.ValueCID, gridmachine.ValueList:
		default:
			return nil, fmt.Errorf("attribute %q has invalid kind %q", value.Name, value.Kind)
		}
	}
	return result, nil
}

func sortBindings(values []Binding) ([]Binding, error) {
	result := append([]Binding(nil), values...)
	sort.Slice(result, func(left, right int) bool {
		return bytes.Compare(result[left].Definition.Bytes(), result[right].Definition.Bytes()) < 0
	})
	for index, value := range result {
		if !value.Definition.Defined() {
			return nil, fmt.Errorf("binding %d has undefined definition", index)
		}
		if index > 0 && value.Definition.Equals(result[index-1].Definition) {
			return nil, fmt.Errorf("duplicate binding definition %s", value.Definition)
		}
		switch value.Kind {
		case EmissionConstant, EmissionBinary:
			if !value.Opcode.Defined() {
				return nil, fmt.Errorf("binding %s requires opcode", value.Definition)
			}
		case EmissionYield:
			if value.Opcode.Defined() {
				return nil, fmt.Errorf("yield binding must not name opcode")
			}
		default:
			return nil, fmt.Errorf("binding %s has unknown emission kind %q", value.Definition, value.Kind)
		}
	}
	return result, nil
}
