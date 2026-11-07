package gridmachine

import "github.com/ipfs/go-cid"

// NodeBuildRequest selects every immutable input needed to compile one
// complete autonomous node. Toolchain is a stored description of the exact
// ordinary language toolchain used after source generation.
type NodeBuildRequest struct {
	Program        cid.Cid
	ISA            cid.Cid
	Subject        cid.Cid
	Implementation cid.Cid
	ServiceModule  cid.Cid
	Libgrid        cid.Cid
	Mode           NodeBuildMode
	Backend        cid.Cid
	Target         cid.Cid
	Toolchain      cid.Cid
}

// NodeCompilationPlan is the stored, target-independent boundary between
// checked inputs and code generation. Compiler identifies the exact compiler
// component bundle rather than an ambient executable name.
type NodeCompilationPlan struct {
	CID            cid.Cid
	Program        cid.Cid
	ISA            cid.Cid
	Subject        cid.Cid
	Implementation cid.Cid
	Libgrid        cid.Cid
	Mode           NodeBuildMode
	Compiler       cid.Cid
	Backend        cid.Cid
	Target         cid.Cid
	PrimitiveABI   cid.Cid
	Toolchain      cid.Cid
}

type NodeBundleKind string

const (
	NodeBundleCompiler   NodeBundleKind = "compiler"
	NodeBundleSource     NodeBundleKind = "source"
	NodeBundleExecutable NodeBundleKind = "executable"
)

// NodeBundleFile identifies one immutable file and its ordinary permission
// bits. Data is populated by callers constructing a bundle and omitted by
// loaders, which return the content CID as the authoritative reference.
type NodeBundleFile struct {
	Path    string
	Mode    uint32
	Content cid.Cid
	Data    []byte
}

// NodeFileBundle is a deterministic collection of project-owned files. Entry
// names the file a launcher builds or executes for the selected bundle kind.
type NodeFileBundle struct {
	CID   cid.Cid
	Kind  NodeBundleKind
	Entry string
	Files []NodeBundleFile
}

type NodeV2SourceClass string

const (
	NodeV2SourceGridasm        NodeV2SourceClass = "gridasm"
	NodeV2SourceImplementation NodeV2SourceClass = "implementation"
	NodeV2SourceCompiler       NodeV2SourceClass = "compiler"
	NodeV2SourceBackend        NodeV2SourceClass = "backend"
	NodeV2SourcePlatform       NodeV2SourceClass = "platform"
)

// NodeV2SourceMapEntry accounts for one generated file or function. Unlike
// version 1, every class carries an exact source CID so compiler and platform
// machinery cannot appear as unexplained scaffolding.
type NodeV2SourceMapEntry struct {
	Generated string
	Class     NodeV2SourceClass
	Source    cid.Cid
	Symbol    string
	StartLine uint64
	EndLine   uint64
}

// NodeArtifactV2 binds the complete source and executable bundles for one
// autonomous target-native role or service node.
type NodeArtifactV2 struct {
	CID              cid.Cid
	Plan             cid.Cid
	Program          cid.Cid
	ISA              cid.Cid
	Subject          cid.Cid
	Implementation   cid.Cid
	Libgrid          cid.Cid
	Compiler         cid.Cid
	Backend          cid.Cid
	Target           cid.Cid
	PrimitiveABI     cid.Cid
	Toolchain        cid.Cid
	SourceBundle     cid.Cid
	SourceMap        cid.Cid
	ExecutableBundle cid.Cid
	Conformance      cid.Cid
}

// NodeBuildReceiptV2 repeats the artifact derivation for independent checking.
type NodeBuildReceiptV2 struct {
	CID              cid.Cid
	Artifact         cid.Cid
	Plan             cid.Cid
	Program          cid.Cid
	ISA              cid.Cid
	Subject          cid.Cid
	Implementation   cid.Cid
	Libgrid          cid.Cid
	Compiler         cid.Cid
	Backend          cid.Cid
	Target           cid.Cid
	PrimitiveABI     cid.Cid
	Toolchain        cid.Cid
	SourceBundle     cid.Cid
	SourceMap        cid.Cid
	ExecutableBundle cid.Cid
	Conformance      cid.Cid
}
