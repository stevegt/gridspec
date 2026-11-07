package gridmachine

import "github.com/ipfs/go-cid"

type GridModuleImportKind string

const (
	GridModuleImportModule    GridModuleImportKind = "module"
	GridModuleImportPrimitive GridModuleImportKind = "primitive"
)

type GridModuleImport struct {
	Alias  string
	Kind   GridModuleImportKind
	Target cid.Cid
	Line   int
}

type GridModuleOperand struct {
	Reference string
	Value     Value
	IsValue   bool
}

type GridModuleInstruction struct {
	Operation string
	Operands  []GridModuleOperand
	Line      int
}

type GridModuleFunction struct {
	Name         string
	Line         int
	EndLine      int
	Labels       map[string]int
	Instructions []GridModuleInstruction
}

// GridModule is parsed reusable Gridasm source. Version preserves whether the
// exact bytes select module-v1 or module-v2; CID identifies that version's
// descriptor while Source identifies the exact raw source bytes.
type GridModule struct {
	CID       cid.Cid
	Source    cid.Cid
	Version   uint64
	Name      string
	Imports   []GridModuleImport
	Exports   []string
	Functions []GridModuleFunction
}

type NodeSourceClass string

const (
	NodeSourceGridasm   NodeSourceClass = "gridasm"
	NodeSourceScaffold  NodeSourceClass = "scaffold"
	NodeSourcePrimitive NodeSourceClass = "primitive"
)

type NodeSourceMapEntry struct {
	Generated string
	Class     NodeSourceClass
	Source    cid.Cid
	Function  string
	StartLine uint64
	EndLine   uint64
}

// NodeArtifact is a complete autonomous executable derived from a role or
// service program plus linked gridasm libgrid modules.
type NodeArtifact struct {
	CID            cid.Cid
	Program        cid.Cid
	ISA            cid.Cid
	Subject        cid.Cid
	Implementation cid.Cid
	Libgrid        cid.Cid
	Compiler       cid.Cid
	Backend        cid.Cid
	Target         cid.Cid
	PrimitiveABI   cid.Cid
	Source         cid.Cid
	SourceMap      cid.Cid
	Executable     cid.Cid
	Conformance    cid.Cid
}

type NodeBuildReceipt struct {
	CID            cid.Cid
	Artifact       cid.Cid
	Program        cid.Cid
	ISA            cid.Cid
	Subject        cid.Cid
	Implementation cid.Cid
	Libgrid        cid.Cid
	Compiler       cid.Cid
	Backend        cid.Cid
	Target         cid.Cid
	PrimitiveABI   cid.Cid
	Source         cid.Cid
	SourceMap      cid.Cid
	Executable     cid.Cid
	Conformance    cid.Cid
}

// NodeMessage is the signed semantic root carried by one peer frame.
type NodeMessage struct {
	CID              cid.Cid
	Kind             PeerMessageKind
	Program          cid.Cid
	Run              cid.Cid
	Role             cid.Cid
	Protocol         cid.Cid
	Request          cid.Cid
	Message          cid.Cid
	Acceptance       cid.Cid
	Capability       cid.Cid
	MessageSignature cid.Cid
	Clock            int64
}
