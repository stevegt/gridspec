package gridir

import (
	"context"
	"fmt"

	"github.com/fxamacker/cbor/v2"
	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/gridwire"
	gridmachine "github.com/promisegrid/gridspec/x/grid-machine-language"
)

func slot(value any) ([]byte, error) { return gridwire.Encode(value) }

func profileOrDefault(value cid.Cid, protocols Protocols) (cid.Cid, error) {
	if !value.Defined() {
		return protocols.Profile, nil
	}
	if !value.Equals(protocols.Profile) {
		return cid.Undef, fmt.Errorf("unsupported Grid IR profile %s", value)
	}
	return value, nil
}

func PutTypeDefinition(ctx context.Context, store Store, value TypeDefinition) (cid.Cid, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	value.Profile, err = profileOrDefault(value.Profile, protocols)
	if err != nil || !validName(value.Name) {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "type", "profile and valid name are required")
	}
	profile, _ := gridwire.EncodeCID(value.Profile)
	name, _ := slot(value.Name)
	return putEnvelope(ctx, store, protocols.TypeDefinition, profile, name)
}

func LoadTypeDefinition(ctx context.Context, store Store, blockCID cid.Cid) (TypeDefinition, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return TypeDefinition{}, err
	}
	slots, err := loadEnvelope(ctx, store, blockCID, protocols.TypeDefinition, 2)
	if err != nil {
		return TypeDefinition{}, err
	}
	value := TypeDefinition{}
	value.Profile, err = gridwire.DecodeCID(slots[0])
	if err == nil {
		err = gridwire.Canonical(slots[1], &value.Name)
	}
	if err != nil || !value.Profile.Equals(protocols.Profile) || !validName(value.Name) {
		return TypeDefinition{}, irError(ErrorInvalidDescriptor, blockCID, "type", "invalid type definition")
	}
	return value, nil
}

func PutOperationDefinition(ctx context.Context, store Store, value OperationDefinition) (cid.Cid, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	value.Profile, err = profileOrDefault(value.Profile, protocols)
	if err != nil || !validName(value.Name) {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "operation", "profile and valid name are required")
	}
	if value.Effect == "" {
		value.Effect = EffectPure
	}
	switch value.Effect {
	case EffectPure, EffectControl, EffectState, EffectExternal:
	default:
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "operation", "invalid effect %q", value.Effect)
	}
	if value.Regions > maxObjects {
		return cid.Undef, irError(ErrorLimit, cid.Undef, "operation", "region count exceeds %d", maxObjects)
	}
	attributes, err := sortAttributeDefinitions(value.Attributes)
	if err != nil {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "operation.attributes", "%v", err)
	}
	operandTags, err := cidTags(value.Operands)
	if err != nil {
		return cid.Undef, err
	}
	resultTags, err := cidTags(value.Results)
	if err != nil {
		return cid.Undef, err
	}
	attributeWire := make([]any, len(attributes))
	for index, attribute := range attributes {
		attributeWire[index] = []any{attribute.Name, string(attribute.Kind), attribute.Required}
	}
	profile, _ := gridwire.EncodeCID(value.Profile)
	name, _ := slot(value.Name)
	operands, _ := slot(operandTags)
	results, _ := slot(resultTags)
	attributeSlot, _ := slot(attributeWire)
	regions, _ := slot(value.Regions)
	terminator, _ := slot(value.Terminator)
	effect, _ := slot(string(value.Effect))
	return putEnvelope(ctx, store, protocols.OperationDefinition,
		profile, name, operands, results, attributeSlot, regions, terminator, effect)
}

func LoadOperationDefinition(ctx context.Context, store Store, blockCID cid.Cid) (OperationDefinition, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return OperationDefinition{}, err
	}
	slots, err := loadEnvelope(ctx, store, blockCID, protocols.OperationDefinition, 8)
	if err != nil {
		return OperationDefinition{}, err
	}
	value := OperationDefinition{}
	value.Profile, err = gridwire.DecodeCID(slots[0])
	if err == nil {
		err = gridwire.Canonical(slots[1], &value.Name)
	}
	if err == nil {
		value.Operands, err = decodeCIDTags(slots[2])
	}
	if err == nil {
		value.Results, err = decodeCIDTags(slots[3])
	}
	var attributes []cbor.RawMessage
	if err == nil {
		err = gridwire.Canonical(slots[4], &attributes)
	}
	value.Attributes = make([]AttributeDefinition, len(attributes))
	for index, raw := range attributes {
		var fields []cbor.RawMessage
		if err == nil {
			err = gridwire.Canonical(raw, &fields)
		}
		if err != nil || len(fields) != 3 {
			err = fmt.Errorf("attribute definition %d is malformed", index)
			break
		}
		var kind string
		err = gridwire.Canonical(fields[0], &value.Attributes[index].Name)
		if err == nil {
			err = gridwire.Canonical(fields[1], &kind)
		}
		if err == nil {
			err = gridwire.Canonical(fields[2], &value.Attributes[index].Required)
		}
		value.Attributes[index].Kind = gridmachineValueKind(kind)
	}
	if err == nil {
		err = gridwire.Canonical(slots[5], &value.Regions)
	}
	if err == nil {
		err = gridwire.Canonical(slots[6], &value.Terminator)
	}
	var effect string
	if err == nil {
		err = gridwire.Canonical(slots[7], &effect)
	}
	value.Effect = EffectClass(effect)
	canonicalAttributes, canonicalErr := sortAttributeDefinitions(value.Attributes)
	if err != nil || canonicalErr != nil || !sameAttributeDefinitions(value.Attributes, canonicalAttributes) ||
		!value.Profile.Equals(protocols.Profile) || !validName(value.Name) || value.Regions > maxObjects {
		return OperationDefinition{}, irError(ErrorInvalidDescriptor, blockCID, "operation", "invalid operation definition")
	}
	switch value.Effect {
	case EffectPure, EffectControl, EffectState, EffectExternal:
	default:
		return OperationDefinition{}, irError(ErrorInvalidDescriptor, blockCID, "operation.effect", "unknown effect %q", value.Effect)
	}
	return value, nil
}

func gridmachineValueKind(value string) gridmachine.ValueKind {
	return gridmachine.ValueKind(value)
}

func sameAttributeDefinitions(left, right []AttributeDefinition) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func PutDialect(ctx context.Context, store Store, value Dialect) (cid.Cid, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	value.Profile, err = profileOrDefault(value.Profile, protocols)
	if err != nil || !validName(value.Name) {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "dialect", "profile and valid name are required")
	}
	value.Imports, err = canonicalCIDs(value.Imports)
	if err != nil {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "dialect.imports", "%v", err)
	}
	value.Types, err = canonicalCIDs(value.Types)
	if err != nil {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "dialect.types", "%v", err)
	}
	value.Operations, err = canonicalCIDs(value.Operations)
	if err != nil {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "dialect.operations", "%v", err)
	}
	imports, _ := cidTags(value.Imports)
	types, _ := cidTags(value.Types)
	operations, _ := cidTags(value.Operations)
	profile, _ := gridwire.EncodeCID(value.Profile)
	name, _ := slot(value.Name)
	importSlot, _ := slot(imports)
	typeSlot, _ := slot(types)
	operationSlot, _ := slot(operations)
	return putEnvelope(ctx, store, protocols.Dialect, profile, name, importSlot, typeSlot, operationSlot)
}

func LoadDialect(ctx context.Context, store Store, blockCID cid.Cid) (Dialect, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return Dialect{}, err
	}
	slots, err := loadEnvelope(ctx, store, blockCID, protocols.Dialect, 5)
	if err != nil {
		return Dialect{}, err
	}
	value := Dialect{}
	value.Profile, err = gridwire.DecodeCID(slots[0])
	if err == nil {
		err = gridwire.Canonical(slots[1], &value.Name)
	}
	if err == nil {
		value.Imports, err = decodeCIDTags(slots[2])
	}
	if err == nil {
		value.Types, err = decodeCIDTags(slots[3])
	}
	if err == nil {
		value.Operations, err = decodeCIDTags(slots[4])
	}
	if err != nil || !value.Profile.Equals(protocols.Profile) || !validName(value.Name) ||
		!isCanonicalCIDs(value.Imports) || !isCanonicalCIDs(value.Types) || !isCanonicalCIDs(value.Operations) {
		return Dialect{}, irError(ErrorInvalidDescriptor, blockCID, "dialect", "invalid dialect descriptor")
	}
	return value, nil
}

func PutPass(ctx context.Context, store Store, value Pass) (cid.Cid, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	value.Profile, err = profileOrDefault(value.Profile, protocols)
	if err != nil || !validName(value.Name) || !value.OutputDialect.Defined() || !value.RewriteSet.Defined() {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "pass", "profile, name, output dialect, and rewrite set are required")
	}
	value.InputDialects, err = canonicalCIDs(value.InputDialects)
	if err != nil || len(value.InputDialects) == 0 {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "pass.inputs", "at least one unique input dialect is required")
	}
	inputs, _ := cidTags(value.InputDialects)
	profile, _ := gridwire.EncodeCID(value.Profile)
	name, _ := slot(value.Name)
	inputSlot, _ := slot(inputs)
	output, _ := gridwire.EncodeCID(value.OutputDialect)
	rewriteSet, _ := gridwire.EncodeCID(value.RewriteSet)
	return putEnvelope(ctx, store, protocols.Pass, profile, name, inputSlot, output, rewriteSet)
}

func LoadPass(ctx context.Context, store Store, blockCID cid.Cid) (Pass, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return Pass{}, err
	}
	slots, err := loadEnvelope(ctx, store, blockCID, protocols.Pass, 5)
	if err != nil {
		return Pass{}, err
	}
	value := Pass{}
	value.Profile, err = gridwire.DecodeCID(slots[0])
	if err == nil {
		err = gridwire.Canonical(slots[1], &value.Name)
	}
	if err == nil {
		value.InputDialects, err = decodeCIDTags(slots[2])
	}
	if err == nil {
		value.OutputDialect, err = gridwire.DecodeCID(slots[3])
	}
	if err == nil {
		value.RewriteSet, err = gridwire.DecodeCID(slots[4])
	}
	if err != nil || !value.Profile.Equals(protocols.Profile) || !validName(value.Name) ||
		len(value.InputDialects) == 0 || !isCanonicalCIDs(value.InputDialects) || !value.RewriteSet.Defined() {
		return Pass{}, irError(ErrorInvalidDescriptor, blockCID, "pass", "invalid pass descriptor")
	}
	return value, nil
}

func PutPipeline(ctx context.Context, store Store, value Pipeline) (cid.Cid, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	value.Profile, err = profileOrDefault(value.Profile, protocols)
	if err != nil || len(value.Passes) == 0 || !value.Target.Defined() || value.MaxSteps == 0 || value.MaxSteps > maxRewriteSteps {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "pipeline", "passes, target, and rewrite bound are required")
	}
	passTags, err := cidTags(value.Passes)
	if err != nil {
		return cid.Undef, err
	}
	profile, _ := gridwire.EncodeCID(value.Profile)
	passes, _ := slot(passTags)
	target, _ := gridwire.EncodeCID(value.Target)
	steps, _ := slot(value.MaxSteps)
	return putEnvelope(ctx, store, protocols.Pipeline, profile, passes, target, steps)
}

func LoadPipeline(ctx context.Context, store Store, blockCID cid.Cid) (Pipeline, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return Pipeline{}, err
	}
	slots, err := loadEnvelope(ctx, store, blockCID, protocols.Pipeline, 4)
	if err != nil {
		return Pipeline{}, err
	}
	value := Pipeline{}
	value.Profile, err = gridwire.DecodeCID(slots[0])
	if err == nil {
		value.Passes, err = decodeCIDTags(slots[1])
	}
	if err == nil {
		value.Target, err = gridwire.DecodeCID(slots[2])
	}
	if err == nil {
		err = gridwire.Canonical(slots[3], &value.MaxSteps)
	}
	if err != nil || !value.Profile.Equals(protocols.Profile) || len(value.Passes) == 0 ||
		value.MaxSteps == 0 || value.MaxSteps > maxRewriteSteps {
		return Pipeline{}, irError(ErrorInvalidDescriptor, blockCID, "pipeline", "invalid pipeline descriptor")
	}
	return value, nil
}

func PutConversionTarget(ctx context.Context, store Store, value ConversionTarget) (cid.Cid, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	value.Profile, err = profileOrDefault(value.Profile, protocols)
	if err != nil || !value.TerminalDialect.Defined() {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "target", "profile and terminal dialect are required")
	}
	value.IllegalDialects, err = canonicalCIDs(value.IllegalDialects)
	if err != nil {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "target.illegal", "%v", err)
	}
	value.Bindings, err = sortBindings(value.Bindings)
	if err != nil || len(value.Bindings) == 0 {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "target.bindings", "%v", err)
	}
	illegal, _ := cidTags(value.IllegalDialects)
	bindingWire := make([]any, len(value.Bindings))
	for index, binding := range value.Bindings {
		bindingWire[index] = []any{gridwire.TagCID(binding.Definition), string(binding.Kind), encodeNullableCID(binding.Opcode)}
	}
	profile, _ := gridwire.EncodeCID(value.Profile)
	terminal, _ := gridwire.EncodeCID(value.TerminalDialect)
	illegalSlot, _ := slot(illegal)
	bindings, _ := slot(bindingWire)
	return putEnvelope(ctx, store, protocols.Target, profile, terminal, illegalSlot, bindings)
}

func LoadConversionTarget(ctx context.Context, store Store, blockCID cid.Cid) (ConversionTarget, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return ConversionTarget{}, err
	}
	slots, err := loadEnvelope(ctx, store, blockCID, protocols.Target, 4)
	if err != nil {
		return ConversionTarget{}, err
	}
	value := ConversionTarget{}
	value.Profile, err = gridwire.DecodeCID(slots[0])
	if err == nil {
		value.TerminalDialect, err = gridwire.DecodeCID(slots[1])
	}
	if err == nil {
		value.IllegalDialects, err = decodeCIDTags(slots[2])
	}
	var bindings []cbor.RawMessage
	if err == nil {
		err = gridwire.Canonical(slots[3], &bindings)
	}
	value.Bindings = make([]Binding, len(bindings))
	for index, raw := range bindings {
		var fields []cbor.RawMessage
		if err == nil {
			err = gridwire.Canonical(raw, &fields)
		}
		if err != nil || len(fields) != 3 {
			err = fmt.Errorf("binding %d is malformed", index)
			break
		}
		var tag cbor.Tag
		var kind string
		err = gridwire.Canonical(fields[0], &tag)
		if err == nil {
			value.Bindings[index].Definition, err = gridwire.ParseCIDTag(tag)
		}
		if err == nil {
			err = gridwire.Canonical(fields[1], &kind)
		}
		value.Bindings[index].Kind = EmissionKind(kind)
		if err == nil {
			value.Bindings[index].Opcode, err = decodeNullableCID(fields[2])
		}
	}
	canonicalBindings, bindingErr := sortBindings(value.Bindings)
	if err != nil || bindingErr != nil || !sameBindings(value.Bindings, canonicalBindings) ||
		!value.Profile.Equals(protocols.Profile) || !isCanonicalCIDs(value.IllegalDialects) {
		return ConversionTarget{}, irError(ErrorInvalidDescriptor, blockCID, "target", "invalid conversion target")
	}
	return value, nil
}

func sameBindings(left, right []Binding) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if !left[index].Definition.Equals(right[index].Definition) || left[index].Kind != right[index].Kind ||
			!left[index].Opcode.Equals(right[index].Opcode) {
			return false
		}
	}
	return true
}

func PutSourceMap(ctx context.Context, store Store, value SourceMap) (cid.Cid, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	value.Profile, err = profileOrDefault(value.Profile, protocols)
	if err != nil || !value.Input.Defined() || !value.Output.Defined() {
		return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "source-map", "profile, input, and output are required")
	}
	operationWire := make([]any, len(value.Operations))
	for index, entry := range value.Operations {
		if entry.Output != uint64(index) {
			return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "source-map.operations", "entries must densely cover output operations")
		}
		operationWire[index] = []any{entry.Output, entry.Input}
	}
	eventWire := make([]any, len(value.Events))
	for index, entry := range value.Events {
		if !entry.Event.Defined() || entry.Index != uint64(index) {
			return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "source-map.events", "events must be dense and ordered")
		}
		var operation any
		if entry.Operation != nil {
			operation = *entry.Operation
		}
		eventWire[index] = []any{entry.Index, gridwire.TagCID(entry.Event), operation}
	}
	profile, _ := gridwire.EncodeCID(value.Profile)
	input, _ := gridwire.EncodeCID(value.Input)
	output, _ := gridwire.EncodeCID(value.Output)
	operations, _ := slot(operationWire)
	events, _ := slot(eventWire)
	return putEnvelope(ctx, store, protocols.SourceMap, profile, input, output, operations, events)
}

func LoadSourceMap(ctx context.Context, store Store, blockCID cid.Cid) (SourceMap, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return SourceMap{}, err
	}
	slots, err := loadEnvelope(ctx, store, blockCID, protocols.SourceMap, 5)
	if err != nil {
		return SourceMap{}, err
	}
	value := SourceMap{}
	value.Profile, err = gridwire.DecodeCID(slots[0])
	if err == nil {
		value.Input, err = gridwire.DecodeCID(slots[1])
	}
	if err == nil {
		value.Output, err = gridwire.DecodeCID(slots[2])
	}
	var operations, events []cbor.RawMessage
	if err == nil {
		err = gridwire.Canonical(slots[3], &operations)
	}
	if err == nil {
		err = gridwire.Canonical(slots[4], &events)
	}
	value.Operations = make([]OperationMapEntry, len(operations))
	for index, raw := range operations {
		var fields []cbor.RawMessage
		if err == nil {
			err = gridwire.Canonical(raw, &fields)
		}
		if err != nil || len(fields) != 2 {
			err = fmt.Errorf("operation map entry %d is malformed", index)
			break
		}
		err = gridwire.Canonical(fields[0], &value.Operations[index].Output)
		if err == nil {
			err = gridwire.Canonical(fields[1], &value.Operations[index].Input)
		}
		if value.Operations[index].Output != uint64(index) {
			err = fmt.Errorf("operation map is not dense")
		}
	}
	value.Events = make([]EventMapEntry, len(events))
	for index, raw := range events {
		var fields []cbor.RawMessage
		if err == nil {
			err = gridwire.Canonical(raw, &fields)
		}
		if err != nil || len(fields) != 3 {
			err = fmt.Errorf("event map entry %d is malformed", index)
			break
		}
		err = gridwire.Canonical(fields[0], &value.Events[index].Index)
		var tag cbor.Tag
		if err == nil {
			err = gridwire.Canonical(fields[1], &tag)
		}
		if err == nil {
			value.Events[index].Event, err = gridwire.ParseCIDTag(tag)
		}
		var operation any
		if err == nil {
			err = gridwire.Canonical(fields[2], &operation)
		}
		if err == nil && operation != nil {
			var ordinal uint64
			if err = gridwire.Canonical(fields[2], &ordinal); err == nil {
				value.Events[index].Operation = &ordinal
			}
		}
		if value.Events[index].Index != uint64(index) {
			err = fmt.Errorf("event map is not dense")
		}
	}
	if err != nil || !value.Profile.Equals(protocols.Profile) {
		return SourceMap{}, irError(ErrorInvalidDescriptor, blockCID, "source-map", "invalid source map")
	}
	return value, nil
}

func PutReceipt(ctx context.Context, store Store, value Receipt) (cid.Cid, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return cid.Undef, err
	}
	value.Profile, err = profileOrDefault(value.Profile, protocols)
	if err != nil {
		return cid.Undef, err
	}
	links := []cid.Cid{value.Input, value.Output, value.Pipeline, value.Target, value.Compiler, value.SourceMap, value.Descriptor}
	for index, link := range links {
		if !link.Defined() {
			return cid.Undef, irError(ErrorInvalidDescriptor, cid.Undef, "receipt", "link %d is undefined", index)
		}
	}
	profile, _ := gridwire.EncodeCID(value.Profile)
	slots := make([][]byte, len(links)+1)
	slots[0] = profile
	for index, link := range links {
		slots[index+1], _ = gridwire.EncodeCID(link)
	}
	return putEnvelope(ctx, store, protocols.Receipt, slots...)
}

func LoadReceipt(ctx context.Context, store Store, blockCID cid.Cid) (Receipt, error) {
	protocols, err := ProtocolCIDs()
	if err != nil {
		return Receipt{}, err
	}
	slots, err := loadEnvelope(ctx, store, blockCID, protocols.Receipt, 8)
	if err != nil {
		return Receipt{}, err
	}
	links := make([]cid.Cid, len(slots))
	for index, raw := range slots {
		links[index], err = gridwire.DecodeCID(raw)
		if err != nil {
			return Receipt{}, irError(ErrorInvalidDescriptor, blockCID, "receipt", "link %d is invalid", index)
		}
	}
	if !links[0].Equals(protocols.Profile) {
		return Receipt{}, irError(ErrorInvalidDescriptor, blockCID, "receipt", "unsupported profile")
	}
	return Receipt{Profile: links[0], Input: links[1], Output: links[2], Pipeline: links[3], Target: links[4],
		Compiler: links[5], SourceMap: links[6], Descriptor: links[7]}, nil
}
