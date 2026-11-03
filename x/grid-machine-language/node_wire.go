package gridmachine

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/fxamacker/cbor/v2"
	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

func validNodeSourceClass(value NodeSourceClass) bool {
	switch value {
	case NodeSourceGridasm, NodeSourceScaffold, NodeSourcePrimitive:
		return true
	default:
		return false
	}
}

func PutNodeSourceMap(ctx context.Context, store Store, entries []NodeSourceMapEntry) (cid.Cid, error) {
	if store == nil || len(entries) == 0 {
		return cid.Undef, fmt.Errorf("store and source-map entries are required")
	}
	protocols, err := BootstrapNodeProtocols(ctx, store)
	if err != nil {
		return cid.Undef, err
	}
	values := append([]NodeSourceMapEntry(nil), entries...)
	sort.Slice(values, func(left, right int) bool { return values[left].Generated < values[right].Generated })
	items := make([]cbor.RawMessage, len(values))
	for index, entry := range values {
		if strings.TrimSpace(entry.Generated) == "" || entry.Generated != strings.TrimSpace(entry.Generated) ||
			!validNodeSourceClass(entry.Class) || index > 0 && values[index-1].Generated == entry.Generated {
			return cid.Undef, fmt.Errorf("source-map generated names must be unique and classes must be valid")
		}
		if entry.Class == NodeSourceGridasm {
			if !entry.Source.Defined() || !isAssemblyIdentifier(entry.Function) || entry.StartLine == 0 || entry.EndLine < entry.StartLine {
				return cid.Undef, fmt.Errorf("gridasm source-map entry %q is incomplete", entry.Generated)
			}
			if _, err := readExact(ctx, store, entry.Source); err != nil {
				return cid.Undef, err
			}
		} else if entry.Source.Defined() || entry.Function != "" || entry.StartLine != 0 || entry.EndLine != 0 {
			return cid.Undef, fmt.Errorf("%s source-map entry %q cannot claim gridasm source", entry.Class, entry.Generated)
		}
		source, err := encodeNullableCID(entry.Source)
		if err != nil {
			return cid.Undef, err
		}
		items[index], err = gridwire.Encode([]cbor.RawMessage{
			mustGridSlot(entry.Generated), mustGridSlot(string(entry.Class)), source,
			mustGridSlot(entry.Function), mustGridSlot(entry.StartLine), mustGridSlot(entry.EndLine),
		})
		if err != nil {
			return cid.Undef, err
		}
	}
	encoded, _ := gridwire.Encode(items)
	return putGrid(ctx, store, protocols.SourceMap, encoded)
}

func LoadNodeSourceMap(ctx context.Context, store Store, blockCID cid.Cid) ([]NodeSourceMapEntry, error) {
	protocols, err := NodeProtocolCIDs()
	if err != nil {
		return nil, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return nil, err
	}
	envelope, err := expectEnvelope(data, protocols.SourceMap, 1)
	if err != nil {
		return nil, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	var items []cbor.RawMessage
	if err := gridwire.Canonical(envelope.Slots[0], &items); err != nil || len(items) == 0 {
		return nil, machineError(ErrorUnsupportedObject, blockCID, "source map is empty or malformed")
	}
	entries := make([]NodeSourceMapEntry, len(items))
	for index, item := range items {
		var fields []cbor.RawMessage
		if err := gridwire.Canonical(item, &fields); err != nil || len(fields) != 6 {
			return nil, machineError(ErrorUnsupportedObject, blockCID, "source-map entry %d is malformed", index)
		}
		var class string
		if err := gridwire.Canonical(fields[0], &entries[index].Generated); err != nil {
			return nil, machineError(ErrorUnsupportedObject, blockCID, "source-map name is malformed")
		}
		if err := gridwire.Canonical(fields[1], &class); err != nil {
			return nil, machineError(ErrorUnsupportedObject, blockCID, "source-map class is malformed")
		}
		entries[index].Class = NodeSourceClass(class)
		entries[index].Source, err = decodeNullableCID(fields[2])
		if err == nil {
			err = gridwire.Canonical(fields[3], &entries[index].Function)
		}
		if err == nil {
			err = gridwire.Canonical(fields[4], &entries[index].StartLine)
		}
		if err == nil {
			err = gridwire.Canonical(fields[5], &entries[index].EndLine)
		}
		if err != nil || !validNodeSourceClass(entries[index].Class) || strings.TrimSpace(entries[index].Generated) == "" ||
			index > 0 && entries[index-1].Generated >= entries[index].Generated {
			return nil, machineError(ErrorUnsupportedObject, blockCID, "source-map entry %d is invalid", index)
		}
		if entries[index].Class == NodeSourceGridasm {
			if !entries[index].Source.Defined() || !isAssemblyIdentifier(entries[index].Function) ||
				entries[index].StartLine == 0 || entries[index].EndLine < entries[index].StartLine {
				return nil, machineError(ErrorUnsupportedObject, blockCID, "gridasm source-map entry %d is incomplete", index)
			}
			if _, err := readExact(ctx, store, entries[index].Source); err != nil {
				return nil, err
			}
		} else if entries[index].Source.Defined() || entries[index].Function != "" || entries[index].StartLine != 0 || entries[index].EndLine != 0 {
			return nil, machineError(ErrorUnsupportedObject, blockCID, "non-gridasm source-map entry %d claims source", index)
		}
	}
	return entries, nil
}

func PutNodeArtifact(ctx context.Context, store Store, value NodeArtifact) (NodeArtifact, error) {
	if store == nil || !nodeArtifactComplete(value) {
		return NodeArtifact{}, fmt.Errorf("complete node artifact is required")
	}
	protocols, err := BootstrapNodeProtocols(ctx, store)
	if err != nil {
		return NodeArtifact{}, err
	}
	if !value.Compiler.Equals(protocols.Compiler) || !value.PrimitiveABI.Equals(protocols.Primitive) {
		return NodeArtifact{}, fmt.Errorf("node artifact selects another compiler or primitive ABI")
	}
	for _, dependency := range nodeArtifactDependencies(value) {
		if _, err := readExact(ctx, store, dependency); err != nil {
			return NodeArtifact{}, err
		}
	}
	if _, err := LoadGridModuleClosure(ctx, store, value.Libgrid); err != nil {
		return NodeArtifact{}, err
	}
	if _, err := LoadNodeSourceMap(ctx, store, value.SourceMap); err != nil {
		return NodeArtifact{}, err
	}
	slots := encodeDefinedCIDSlots(nodeArtifactFields(value))
	value.CID, err = putGrid(ctx, store, protocols.Artifact, slots...)
	return value, err
}

func LoadNodeArtifact(ctx context.Context, store Store, blockCID cid.Cid) (NodeArtifact, error) {
	protocols, err := NodeProtocolCIDs()
	if err != nil {
		return NodeArtifact{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return NodeArtifact{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Artifact, 13)
	if err != nil {
		return NodeArtifact{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	value := NodeArtifact{CID: blockCID}
	fields := []*cid.Cid{
		&value.Program, &value.ISA, &value.Subject, &value.Implementation, &value.Libgrid, &value.Compiler, &value.Backend,
		&value.Target, &value.PrimitiveABI, &value.Source, &value.SourceMap, &value.Executable, &value.Conformance,
	}
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return NodeArtifact{}, machineError(ErrorUnsupportedObject, blockCID, "node artifact field %d is not a CID", index)
		}
	}
	if !nodeArtifactComplete(value) || !value.Compiler.Equals(protocols.Compiler) || !value.PrimitiveABI.Equals(protocols.Primitive) {
		return NodeArtifact{}, machineError(ErrorUnsupportedObject, blockCID, "node artifact is incomplete or selects another protocol")
	}
	for _, dependency := range nodeArtifactDependencies(value) {
		if _, err := readExact(ctx, store, dependency); err != nil {
			return NodeArtifact{}, err
		}
	}
	if _, err := LoadGridModuleClosure(ctx, store, value.Libgrid); err != nil {
		return NodeArtifact{}, err
	}
	if _, err := LoadNodeSourceMap(ctx, store, value.SourceMap); err != nil {
		return NodeArtifact{}, err
	}
	return value, nil
}

func PutNodeBuildReceipt(ctx context.Context, store Store, value NodeBuildReceipt) (NodeBuildReceipt, error) {
	if store == nil || !value.Artifact.Defined() {
		return NodeBuildReceipt{}, fmt.Errorf("store and node artifact are required")
	}
	protocols, err := BootstrapNodeProtocols(ctx, store)
	if err != nil {
		return NodeBuildReceipt{}, err
	}
	artifact, err := LoadNodeArtifact(ctx, store, value.Artifact)
	if err != nil {
		return NodeBuildReceipt{}, err
	}
	value = receiptFromNodeArtifact(artifact)
	slots := encodeDefinedCIDSlots([]cid.Cid{
		value.Artifact, value.Program, value.ISA, value.Subject, value.Implementation, value.Libgrid, value.Compiler,
		value.Backend, value.Target, value.PrimitiveABI, value.Source, value.SourceMap,
		value.Executable, value.Conformance,
	})
	value.CID, err = putGrid(ctx, store, protocols.Receipt, slots...)
	return value, err
}

func LoadNodeBuildReceipt(ctx context.Context, store Store, blockCID cid.Cid) (NodeBuildReceipt, error) {
	protocols, err := NodeProtocolCIDs()
	if err != nil {
		return NodeBuildReceipt{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return NodeBuildReceipt{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Receipt, 14)
	if err != nil {
		return NodeBuildReceipt{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	value := NodeBuildReceipt{CID: blockCID}
	fields := []*cid.Cid{
		&value.Artifact, &value.Program, &value.ISA, &value.Subject, &value.Implementation, &value.Libgrid, &value.Compiler,
		&value.Backend, &value.Target, &value.PrimitiveABI, &value.Source, &value.SourceMap,
		&value.Executable, &value.Conformance,
	}
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return NodeBuildReceipt{}, machineError(ErrorUnsupportedObject, blockCID, "node receipt field %d is not a CID", index)
		}
	}
	artifact, err := LoadNodeArtifact(ctx, store, value.Artifact)
	if err != nil {
		return NodeBuildReceipt{}, err
	}
	want := receiptFromNodeArtifact(artifact)
	if !sameNodeReceipt(value, want) {
		return NodeBuildReceipt{}, machineError(ErrorUnsupportedObject, blockCID, "node receipt differs from artifact")
	}
	return value, nil
}

func nodeArtifactComplete(value NodeArtifact) bool {
	for _, field := range nodeArtifactFields(value) {
		if !field.Defined() {
			return false
		}
	}
	return true
}

func nodeArtifactFields(value NodeArtifact) []cid.Cid {
	return []cid.Cid{
		value.Program, value.ISA, value.Subject, value.Implementation, value.Libgrid, value.Compiler, value.Backend,
		value.Target, value.PrimitiveABI, value.Source, value.SourceMap, value.Executable, value.Conformance,
	}
}

func nodeArtifactDependencies(value NodeArtifact) []cid.Cid {
	return []cid.Cid{
		value.Program, value.ISA, value.Subject, value.Implementation, value.Libgrid, value.Compiler, value.Backend,
		value.Target, value.PrimitiveABI, value.Source, value.SourceMap, value.Executable, value.Conformance,
	}
}

func encodeDefinedCIDSlots(values []cid.Cid) [][]byte {
	result := make([][]byte, len(values))
	for index, value := range values {
		result[index], _ = gridwire.EncodeCID(value)
	}
	return result
}

func receiptFromNodeArtifact(value NodeArtifact) NodeBuildReceipt {
	return NodeBuildReceipt{
		Artifact: value.CID, Program: value.Program, ISA: value.ISA, Subject: value.Subject, Implementation: value.Implementation,
		Libgrid: value.Libgrid, Compiler: value.Compiler, Backend: value.Backend, Target: value.Target,
		PrimitiveABI: value.PrimitiveABI, Source: value.Source, SourceMap: value.SourceMap,
		Executable: value.Executable, Conformance: value.Conformance,
	}
}

func sameNodeReceipt(left, right NodeBuildReceipt) bool {
	left.CID, right.CID = cid.Undef, cid.Undef
	return left.Artifact.Equals(right.Artifact) && left.Program.Equals(right.Program) && left.ISA.Equals(right.ISA) &&
		left.Subject.Equals(right.Subject) && left.Implementation.Equals(right.Implementation) && left.Libgrid.Equals(right.Libgrid) && left.Compiler.Equals(right.Compiler) &&
		left.Backend.Equals(right.Backend) && left.Target.Equals(right.Target) && left.PrimitiveABI.Equals(right.PrimitiveABI) &&
		left.Source.Equals(right.Source) && left.SourceMap.Equals(right.SourceMap) && left.Executable.Equals(right.Executable) &&
		left.Conformance.Equals(right.Conformance)
}
