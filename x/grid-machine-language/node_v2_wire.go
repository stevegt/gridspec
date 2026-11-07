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

// PutNodeCompilationPlan stores the checked boundary between compiler inputs
// and generated output. All referenced blocks must already be present.
func PutNodeCompilationPlan(ctx context.Context, store Store, plan NodeCompilationPlan) (NodeCompilationPlan, error) {
	if store == nil || !completeNodeCompilationPlan(plan) {
		return NodeCompilationPlan{}, fmt.Errorf("complete node compilation plan is required")
	}
	protocols, err := BootstrapNodeV2Protocols(ctx, store)
	if err != nil {
		return NodeCompilationPlan{}, err
	}
	if !plan.PrimitiveABI.Equals(protocols.Primitive) {
		return NodeCompilationPlan{}, fmt.Errorf("node compilation plan selects another primitive ABI")
	}
	if err := validateNodeCompilationPlanDependencies(ctx, store, plan); err != nil {
		return NodeCompilationPlan{}, err
	}
	mode, err := gridwire.Encode(string(plan.Mode))
	if err != nil {
		return NodeCompilationPlan{}, err
	}
	slots := encodeDefinedCIDSlots([]cid.Cid{
		plan.Program, plan.ISA, plan.Subject, plan.Implementation, plan.Libgrid,
	})
	slots = append(slots, mode)
	slots = append(slots, encodeDefinedCIDSlots([]cid.Cid{
		plan.Compiler, plan.Backend, plan.Target, plan.PrimitiveABI, plan.Toolchain,
	})...)
	plan.CID, err = putGrid(ctx, store, protocols.Plan, slots...)
	return plan, err
}

// LoadNodeCompilationPlan verifies the canonical plan and all of its input
// dependencies before returning it to a compiler or artifact verifier.
func LoadNodeCompilationPlan(ctx context.Context, store Store, blockCID cid.Cid) (NodeCompilationPlan, error) {
	protocols, err := NodeV2ProtocolCIDs()
	if err != nil {
		return NodeCompilationPlan{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return NodeCompilationPlan{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Plan, 11)
	if err != nil {
		return NodeCompilationPlan{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	plan := NodeCompilationPlan{CID: blockCID}
	fields := []*cid.Cid{
		&plan.Program, &plan.ISA, &plan.Subject, &plan.Implementation, &plan.Libgrid,
		&plan.Compiler, &plan.Backend, &plan.Target, &plan.PrimitiveABI, &plan.Toolchain,
	}
	for index := 0; index < 5; index++ {
		*fields[index], err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return NodeCompilationPlan{}, machineError(ErrorUnsupportedObject, blockCID, "plan field %d is not a CID", index)
		}
	}
	var mode string
	if err := gridwire.Canonical(envelope.Slots[5], &mode); err != nil {
		return NodeCompilationPlan{}, machineError(ErrorUnsupportedObject, blockCID, "plan mode is malformed")
	}
	plan.Mode = NodeBuildMode(mode)
	for index := 5; index < len(fields); index++ {
		*fields[index], err = gridwire.DecodeCID(envelope.Slots[index+1])
		if err != nil {
			return NodeCompilationPlan{}, machineError(ErrorUnsupportedObject, blockCID, "plan field %d is not a CID", index+1)
		}
	}
	if !completeNodeCompilationPlan(plan) || !plan.PrimitiveABI.Equals(protocols.Primitive) {
		return NodeCompilationPlan{}, machineError(ErrorUnsupportedObject, blockCID, "plan is incomplete or selects another primitive ABI")
	}
	if err := validateNodeCompilationPlanDependencies(ctx, store, plan); err != nil {
		return NodeCompilationPlan{}, err
	}
	return plan, nil
}

func completeNodeCompilationPlan(plan NodeCompilationPlan) bool {
	if plan.Mode != NodeBuildRole && plan.Mode != NodeBuildService {
		return false
	}
	for _, value := range []cid.Cid{
		plan.Program, plan.ISA, plan.Subject, plan.Implementation, plan.Libgrid,
		plan.Compiler, plan.Backend, plan.Target, plan.PrimitiveABI, plan.Toolchain,
	} {
		if !value.Defined() {
			return false
		}
	}
	return true
}

func validateNodeCompilationPlanDependencies(ctx context.Context, store Store, plan NodeCompilationPlan) error {
	for _, dependency := range []cid.Cid{
		plan.Program, plan.ISA, plan.Subject, plan.Implementation, plan.Backend,
		plan.Target, plan.PrimitiveABI, plan.Toolchain,
	} {
		if _, err := readExact(ctx, store, dependency); err != nil {
			return err
		}
	}
	modules, err := LoadGridModuleClosure(ctx, store, plan.Libgrid)
	if err != nil {
		return err
	}
	if len(modules) == 0 || modules[0].Version != 2 {
		return fmt.Errorf("node compilation plan requires a module-v2 libgrid closure")
	}
	compiler, err := LoadNodeFileBundle(ctx, store, plan.Compiler)
	if err != nil {
		return err
	}
	if compiler.Kind != NodeBundleCompiler {
		return fmt.Errorf("node compiler CID does not name a compiler bundle")
	}
	return nil
}

// PutNodeSourceMapV2 stores complete generated-code provenance. Entries are
// sorted by generated name so callers cannot influence the CID by ordering.
func PutNodeSourceMapV2(ctx context.Context, store Store, entries []NodeV2SourceMapEntry) (cid.Cid, error) {
	if store == nil || len(entries) == 0 {
		return cid.Undef, fmt.Errorf("store and source-map entries are required")
	}
	protocols, err := BootstrapNodeV2Protocols(ctx, store)
	if err != nil {
		return cid.Undef, err
	}
	values := append([]NodeV2SourceMapEntry(nil), entries...)
	sort.Slice(values, func(left, right int) bool { return values[left].Generated < values[right].Generated })
	items := make([]cbor.RawMessage, len(values))
	for index, entry := range values {
		if err := validateNodeV2SourceMapEntry(ctx, store, entry); err != nil {
			return cid.Undef, err
		}
		if index > 0 && values[index-1].Generated == entry.Generated {
			return cid.Undef, fmt.Errorf("source-map generated name %q is duplicated", entry.Generated)
		}
		source, encodeErr := gridwire.EncodeCID(entry.Source)
		if encodeErr != nil {
			return cid.Undef, encodeErr
		}
		items[index], encodeErr = gridwire.Encode([]cbor.RawMessage{
			mustGridSlot(entry.Generated), mustGridSlot(string(entry.Class)), source,
			mustGridSlot(entry.Symbol), mustGridSlot(entry.StartLine), mustGridSlot(entry.EndLine),
		})
		if encodeErr != nil {
			return cid.Undef, encodeErr
		}
	}
	encoded, err := gridwire.Encode(items)
	if err != nil {
		return cid.Undef, err
	}
	return putGrid(ctx, store, protocols.SourceMap, encoded)
}

// LoadNodeSourceMapV2 rechecks provenance sources rather than trusting that a
// syntactically valid map accounts for real immutable inputs.
func LoadNodeSourceMapV2(ctx context.Context, store Store, blockCID cid.Cid) ([]NodeV2SourceMapEntry, error) {
	protocols, err := NodeV2ProtocolCIDs()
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
	entries := make([]NodeV2SourceMapEntry, len(items))
	for index, item := range items {
		if err := decodeNodeV2SourceMapEntry(item, &entries[index]); err != nil {
			return nil, machineError(ErrorUnsupportedObject, blockCID, "source-map entry %d: %v", index, err)
		}
		if index > 0 && entries[index-1].Generated >= entries[index].Generated {
			return nil, machineError(ErrorUnsupportedObject, blockCID, "source-map entries are not unique and sorted")
		}
		if err := validateNodeV2SourceMapEntry(ctx, store, entries[index]); err != nil {
			return nil, machineError(ErrorUnsupportedObject, blockCID, "source-map entry %d: %v", index, err)
		}
	}
	return entries, nil
}

func validateNodeV2SourceMapEntry(ctx context.Context, store Store, entry NodeV2SourceMapEntry) error {
	if strings.TrimSpace(entry.Generated) == "" || entry.Generated != strings.TrimSpace(entry.Generated) ||
		!validNodeV2SourceClass(entry.Class) || !entry.Source.Defined() {
		return fmt.Errorf("source-map generated name, class, or source is invalid")
	}
	if entry.Class == NodeV2SourceGridasm {
		if !isAssemblyIdentifier(entry.Symbol) || entry.StartLine == 0 || entry.EndLine < entry.StartLine {
			return fmt.Errorf("Gridasm source-map entry %q is incomplete", entry.Generated)
		}
	} else if entry.StartLine > 0 && entry.EndLine < entry.StartLine {
		return fmt.Errorf("source-map entry %q has an invalid line range", entry.Generated)
	}
	if _, err := readExact(ctx, store, entry.Source); err != nil {
		return err
	}
	return nil
}

func decodeNodeV2SourceMapEntry(item cbor.RawMessage, entry *NodeV2SourceMapEntry) error {
	var fields []cbor.RawMessage
	if err := gridwire.Canonical(item, &fields); err != nil || len(fields) != 6 {
		return fmt.Errorf("entry tuple is malformed")
	}
	var class string
	if err := gridwire.Canonical(fields[0], &entry.Generated); err != nil {
		return fmt.Errorf("generated name is malformed")
	}
	if err := gridwire.Canonical(fields[1], &class); err != nil {
		return fmt.Errorf("class is malformed")
	}
	entry.Class = NodeV2SourceClass(class)
	var err error
	entry.Source, err = gridwire.DecodeCID(fields[2])
	if err == nil {
		err = gridwire.Canonical(fields[3], &entry.Symbol)
	}
	if err == nil {
		err = gridwire.Canonical(fields[4], &entry.StartLine)
	}
	if err == nil {
		err = gridwire.Canonical(fields[5], &entry.EndLine)
	}
	if err != nil {
		return fmt.Errorf("entry fields are malformed")
	}
	return nil
}

func validNodeV2SourceClass(value NodeV2SourceClass) bool {
	switch value {
	case NodeV2SourceGridasm, NodeV2SourceImplementation, NodeV2SourceCompiler,
		NodeV2SourceBackend, NodeV2SourcePlatform:
		return true
	default:
		return false
	}
}

// PutNodeArtifactV2 validates that the source map accounts for every source
// file before publishing the complete-node artifact.
func PutNodeArtifactV2(ctx context.Context, store Store, artifact NodeArtifactV2) (NodeArtifactV2, error) {
	if store == nil || !completeNodeArtifactV2(artifact) {
		return NodeArtifactV2{}, fmt.Errorf("complete version 2 node artifact is required")
	}
	protocols, err := BootstrapNodeV2Protocols(ctx, store)
	if err != nil {
		return NodeArtifactV2{}, err
	}
	if !artifact.PrimitiveABI.Equals(protocols.Primitive) || !artifact.Conformance.Equals(protocols.Conformance) {
		return NodeArtifactV2{}, fmt.Errorf("node artifact selects another primitive ABI or conformance vector")
	}
	plan, err := LoadNodeCompilationPlan(ctx, store, artifact.Plan)
	if err != nil {
		return NodeArtifactV2{}, err
	}
	if !artifactMatchesNodePlan(artifact, plan) {
		return NodeArtifactV2{}, fmt.Errorf("node artifact differs from its compilation plan")
	}
	source, err := LoadNodeFileBundle(ctx, store, artifact.SourceBundle)
	if err != nil {
		return NodeArtifactV2{}, fmt.Errorf("load source bundle: %w", err)
	}
	if source.Kind != NodeBundleSource {
		return NodeArtifactV2{}, fmt.Errorf("source bundle has kind %q, want %q", source.Kind, NodeBundleSource)
	}
	executable, err := LoadNodeFileBundle(ctx, store, artifact.ExecutableBundle)
	if err != nil {
		return NodeArtifactV2{}, fmt.Errorf("load executable bundle: %w", err)
	}
	if executable.Kind != NodeBundleExecutable {
		return NodeArtifactV2{}, fmt.Errorf("executable bundle has kind %q, want %q", executable.Kind, NodeBundleExecutable)
	}
	entries, err := LoadNodeSourceMapV2(ctx, store, artifact.SourceMap)
	if err != nil {
		return NodeArtifactV2{}, err
	}
	if err := sourceMapCoversNodeBundle(source, entries); err != nil {
		return NodeArtifactV2{}, err
	}
	for _, dependency := range nodeArtifactV2Fields(artifact) {
		if _, err := readExact(ctx, store, dependency); err != nil {
			return NodeArtifactV2{}, err
		}
	}
	artifact.CID, err = putGrid(ctx, store, protocols.Artifact, encodeDefinedCIDSlots(nodeArtifactV2Fields(artifact))...)
	return artifact, err
}

// LoadNodeArtifactV2 performs the same closure checks used at publication.
func LoadNodeArtifactV2(ctx context.Context, store Store, blockCID cid.Cid) (NodeArtifactV2, error) {
	protocols, err := NodeV2ProtocolCIDs()
	if err != nil {
		return NodeArtifactV2{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return NodeArtifactV2{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Artifact, 15)
	if err != nil {
		return NodeArtifactV2{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	artifact := NodeArtifactV2{CID: blockCID}
	fields := nodeArtifactV2FieldPointers(&artifact)
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return NodeArtifactV2{}, machineError(ErrorUnsupportedObject, blockCID, "artifact field %d is not a CID", index)
		}
	}
	if !completeNodeArtifactV2(artifact) || !artifact.PrimitiveABI.Equals(protocols.Primitive) ||
		!artifact.Conformance.Equals(protocols.Conformance) {
		return NodeArtifactV2{}, machineError(ErrorUnsupportedObject, blockCID, "artifact is incomplete or selects another protocol")
	}
	plan, err := LoadNodeCompilationPlan(ctx, store, artifact.Plan)
	if err != nil || !artifactMatchesNodePlan(artifact, plan) {
		return NodeArtifactV2{}, machineError(ErrorUnsupportedObject, blockCID, "artifact differs from compilation plan: %v", err)
	}
	source, err := LoadNodeFileBundle(ctx, store, artifact.SourceBundle)
	if err != nil {
		return NodeArtifactV2{}, machineError(ErrorUnsupportedObject, blockCID, "source bundle is invalid: %v", err)
	}
	if source.Kind != NodeBundleSource {
		return NodeArtifactV2{}, machineError(
			ErrorUnsupportedObject, blockCID, "source bundle has kind %q, want %q", source.Kind, NodeBundleSource,
		)
	}
	executable, err := LoadNodeFileBundle(ctx, store, artifact.ExecutableBundle)
	if err != nil {
		return NodeArtifactV2{}, machineError(ErrorUnsupportedObject, blockCID, "executable bundle is invalid: %v", err)
	}
	if executable.Kind != NodeBundleExecutable {
		return NodeArtifactV2{}, machineError(
			ErrorUnsupportedObject, blockCID, "executable bundle has kind %q, want %q", executable.Kind, NodeBundleExecutable,
		)
	}
	entries, err := LoadNodeSourceMapV2(ctx, store, artifact.SourceMap)
	if err != nil {
		return NodeArtifactV2{}, err
	}
	if err := sourceMapCoversNodeBundle(source, entries); err != nil {
		return NodeArtifactV2{}, err
	}
	return artifact, nil
}

// PutNodeBuildReceiptV2 derives the receipt only from a fully verified
// artifact, preventing callers from supplying a contradictory build record.
func PutNodeBuildReceiptV2(ctx context.Context, store Store, artifactCID cid.Cid) (NodeBuildReceiptV2, error) {
	if store == nil || !artifactCID.Defined() {
		return NodeBuildReceiptV2{}, fmt.Errorf("store and artifact are required")
	}
	protocols, err := BootstrapNodeV2Protocols(ctx, store)
	if err != nil {
		return NodeBuildReceiptV2{}, err
	}
	artifact, err := LoadNodeArtifactV2(ctx, store, artifactCID)
	if err != nil {
		return NodeBuildReceiptV2{}, err
	}
	receipt := nodeReceiptV2FromArtifact(artifact)
	receipt.CID, err = putGrid(ctx, store, protocols.Receipt, encodeDefinedCIDSlots(nodeReceiptV2Fields(receipt))...)
	return receipt, err
}

// LoadNodeBuildReceiptV2 checks every repeated field against its artifact.
func LoadNodeBuildReceiptV2(ctx context.Context, store Store, blockCID cid.Cid) (NodeBuildReceiptV2, error) {
	protocols, err := NodeV2ProtocolCIDs()
	if err != nil {
		return NodeBuildReceiptV2{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return NodeBuildReceiptV2{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Receipt, 16)
	if err != nil {
		return NodeBuildReceiptV2{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	receipt := NodeBuildReceiptV2{CID: blockCID}
	fields := nodeReceiptV2FieldPointers(&receipt)
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return NodeBuildReceiptV2{}, machineError(ErrorUnsupportedObject, blockCID, "receipt field %d is not a CID", index)
		}
	}
	artifact, err := LoadNodeArtifactV2(ctx, store, receipt.Artifact)
	if err != nil {
		return NodeBuildReceiptV2{}, err
	}
	want := nodeReceiptV2FromArtifact(artifact)
	if !sameNodeReceiptV2(receipt, want) {
		return NodeBuildReceiptV2{}, machineError(ErrorUnsupportedObject, blockCID, "receipt differs from artifact")
	}
	return receipt, nil
}

func sourceMapCoversNodeBundle(bundle NodeFileBundle, entries []NodeV2SourceMapEntry) error {
	for _, file := range bundle.Files {
		covered := false
		for _, entry := range entries {
			if entry.Generated == file.Path || strings.HasPrefix(entry.Generated, file.Path+":") {
				covered = true
				break
			}
		}
		if !covered {
			return fmt.Errorf("source map does not cover generated file %q", file.Path)
		}
	}
	return nil
}

func completeNodeArtifactV2(artifact NodeArtifactV2) bool {
	for _, value := range nodeArtifactV2Fields(artifact) {
		if !value.Defined() {
			return false
		}
	}
	return true
}

func nodeArtifactV2Fields(value NodeArtifactV2) []cid.Cid {
	return []cid.Cid{
		value.Plan, value.Program, value.ISA, value.Subject, value.Implementation,
		value.Libgrid, value.Compiler, value.Backend, value.Target,
		value.PrimitiveABI, value.Toolchain, value.SourceBundle, value.SourceMap,
		value.ExecutableBundle, value.Conformance,
	}
}

func nodeArtifactV2FieldPointers(value *NodeArtifactV2) []*cid.Cid {
	return []*cid.Cid{
		&value.Plan, &value.Program, &value.ISA, &value.Subject,
		&value.Implementation, &value.Libgrid, &value.Compiler, &value.Backend,
		&value.Target, &value.PrimitiveABI, &value.Toolchain,
		&value.SourceBundle, &value.SourceMap, &value.ExecutableBundle,
		&value.Conformance,
	}
}

func artifactMatchesNodePlan(artifact NodeArtifactV2, plan NodeCompilationPlan) bool {
	return artifact.Plan.Equals(plan.CID) && artifact.Program.Equals(plan.Program) &&
		artifact.ISA.Equals(plan.ISA) && artifact.Subject.Equals(plan.Subject) &&
		artifact.Implementation.Equals(plan.Implementation) && artifact.Libgrid.Equals(plan.Libgrid) &&
		artifact.Compiler.Equals(plan.Compiler) && artifact.Backend.Equals(plan.Backend) &&
		artifact.Target.Equals(plan.Target) && artifact.PrimitiveABI.Equals(plan.PrimitiveABI) &&
		artifact.Toolchain.Equals(plan.Toolchain)
}

func nodeReceiptV2FromArtifact(value NodeArtifactV2) NodeBuildReceiptV2 {
	return NodeBuildReceiptV2{
		Artifact: value.CID, Plan: value.Plan, Program: value.Program, ISA: value.ISA,
		Subject: value.Subject, Implementation: value.Implementation,
		Libgrid: value.Libgrid, Compiler: value.Compiler, Backend: value.Backend,
		Target: value.Target, PrimitiveABI: value.PrimitiveABI,
		Toolchain: value.Toolchain, SourceBundle: value.SourceBundle,
		SourceMap: value.SourceMap, ExecutableBundle: value.ExecutableBundle,
		Conformance: value.Conformance,
	}
}

func nodeReceiptV2Fields(value NodeBuildReceiptV2) []cid.Cid {
	return []cid.Cid{
		value.Artifact, value.Plan, value.Program, value.ISA, value.Subject,
		value.Implementation, value.Libgrid, value.Compiler, value.Backend,
		value.Target, value.PrimitiveABI, value.Toolchain, value.SourceBundle,
		value.SourceMap, value.ExecutableBundle, value.Conformance,
	}
}

func nodeReceiptV2FieldPointers(value *NodeBuildReceiptV2) []*cid.Cid {
	return []*cid.Cid{
		&value.Artifact, &value.Plan, &value.Program, &value.ISA, &value.Subject,
		&value.Implementation, &value.Libgrid, &value.Compiler, &value.Backend,
		&value.Target, &value.PrimitiveABI, &value.Toolchain,
		&value.SourceBundle, &value.SourceMap, &value.ExecutableBundle,
		&value.Conformance,
	}
}

func sameNodeReceiptV2(left, right NodeBuildReceiptV2) bool {
	leftFields := nodeReceiptV2Fields(left)
	rightFields := nodeReceiptV2Fields(right)
	for index := range leftFields {
		if !leftFields[index].Equals(rightFields[index]) {
			return false
		}
	}
	return true
}
