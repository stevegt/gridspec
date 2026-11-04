package gridmachine

import (
	"context"

	"github.com/ipfs/go-cid"
)

// TargetProtocols identifies the derived-artifact object family. These
// objects describe implementations of an existing program; they are not part
// of the Grid ISA and do not change program meaning.
type TargetProtocols struct {
	Artifact  cid.Cid
	SourceMap cid.Cid
	Receipt   cid.Cid
}

// TargetBuiltins are the exact compiler, backend, target, and conformance
// documents supported by the first heterogeneous-target experiment.
type TargetBuiltins struct {
	Protocols     TargetProtocols
	Compiler      cid.Cid // v0 compiler retained for existing build identities
	CompilerV1    cid.Cid
	CompilerV2    cid.Cid
	BrowserJS     cid.Cid
	FreestandingC cid.Cid
	GoSource      cid.Cid
	RustSource    cid.Cid
	WAT           cid.Cid
	BrowserES2022 cid.Cid
	NativeC11     cid.Cid
	WASM32        cid.Cid
	AVR           cid.Cid
	GoPortable    cid.Cid
	NativeRust    cid.Cid
	Step          cid.Cid
	Conformance   cid.Cid
}

// TargetBuildRequest selects one role implementation of one complete Grid
// program. Backend and Target are exact document CIDs, not free-form names.
type TargetBuildRequest struct {
	Program cid.Cid
	Role    cid.Cid
	Backend cid.Cid
	Target  cid.Cid
}

// TargetSourceMapEntry connects one retained program counter to its
// application opcode and portable opcode executable.
type TargetSourceMapEntry struct {
	PC         cid.Cid
	Opcode     cid.Cid
	Executable cid.Cid
}

// TargetArtifact is one replaceable implementation of a role in a complete
// program. AcceptedPCs is the exact CID-sorted role projection.
type TargetArtifact struct {
	CID         cid.Cid
	Program     cid.Cid
	ISA         cid.Cid
	Role        cid.Cid
	Backend     cid.Cid
	Target      cid.Cid
	Source      cid.Cid
	SourceMap   cid.Cid
	AcceptedPCs []cid.Cid
}

// TargetBuildReceipt records derivation provenance. Conformance remains a
// separately tested claim rather than something implied by this object.
type TargetBuildReceipt struct {
	CID         cid.Cid
	Program     cid.Cid
	ISA         cid.Cid
	Role        cid.Cid
	Compiler    cid.Cid
	Backend     cid.Cid
	Target      cid.Cid
	Artifact    cid.Cid
	Source      cid.Cid
	SourceMap   cid.Cid
	Conformance cid.Cid
}

// TargetBuildResult is detached: Blocks are newly generated and Required are
// exact pre-existing dependencies. Call Materialize after review.
type TargetBuildResult struct {
	Artifact  cid.Cid
	Receipt   cid.Cid
	SourceMap cid.Cid
	Source    cid.Cid
	Blocks    []AssemblyBlock
	Required  []cid.Cid
}

// Materialize validates the exact result closure before publishing generated
// blocks into destination.
func (result TargetBuildResult) Materialize(ctx context.Context, destination Store) error {
	return materializeTargetBuildResult(ctx, destination, result)
}
