package gridir

import (
	"fmt"

	"github.com/ipfs/go-cid"

	gridmachine "github.com/promisegrid/gridspec/x/grid-machine-language"
)

const (
	maxBlockBytes   = 64 << 20
	maxNesting      = 64
	maxObjects      = 1_000_000
	maxRewriteSteps = 1_000_000
)

// Protocols contains pCIDs derived from the exact embedded Grid IR protocol
// documents.
type Protocols struct {
	Profile             cid.Cid
	Module              cid.Cid
	TypeDefinition      cid.Cid
	OperationDefinition cid.Cid
	Dialect             cid.Cid
	Pass                cid.Cid
	Pipeline            cid.Cid
	Target              cid.Cid
	SourceMap           cid.Cid
	Receipt             cid.Cid
	RewritePattern      cid.Cid
	RewriteSet          cid.Cid
}

type SourceLocation struct {
	Source cid.Cid
	Start  uint64
	End    uint64
}

type ReferenceKind uint64

const (
	ReferenceArgument ReferenceKind = iota
	ReferenceResult
)

// ValueRef names a block argument or operation result by canonical preorder
// ordinal. For arguments Owner is a block ordinal; for results it is an
// operation ordinal.
type ValueRef struct {
	Kind  ReferenceKind
	Owner uint64
	Index uint64
}

type Attribute struct {
	Name  string
	Value gridmachine.Value
}

type Successor struct {
	Block     uint64
	Arguments []ValueRef
}

type Operation struct {
	Definition cid.Cid
	Operands   []ValueRef
	Results    []cid.Cid
	Attributes []Attribute
	Regions    []Region
	Successors []Successor
	Location   *SourceLocation
}

type Block struct {
	Arguments  []cid.Cid
	Operations []Operation
}

type Region struct {
	Blocks []Block
}

// Module is the one-block global identity boundary selected by Grid IR v0.
type Module struct {
	Profile  cid.Cid
	Dialects []cid.Cid
	Root     Region
}

type TypeDefinition struct {
	Profile cid.Cid
	Name    string
}

type AttributeDefinition struct {
	Name     string
	Kind     gridmachine.ValueKind
	Required bool
}

type EffectClass string

const (
	EffectPure     EffectClass = "pure"
	EffectControl  EffectClass = "control"
	EffectState    EffectClass = "state"
	EffectExternal EffectClass = "external"
)

type OperationDefinition struct {
	Profile    cid.Cid
	Name       string
	Operands   []cid.Cid
	Results    []cid.Cid
	Attributes []AttributeDefinition
	Regions    uint64
	Terminator bool
	Effect     EffectClass
}

type Dialect struct {
	Profile    cid.Cid
	Name       string
	Imports    []cid.Cid
	Types      []cid.Cid
	Operations []cid.Cid
}

type Pass struct {
	Profile       cid.Cid
	Name          string
	InputDialects []cid.Cid
	OutputDialect cid.Cid
	RewriteSet    cid.Cid
}

type RewriteReferenceKind uint64

const (
	RewriteSourceOperand RewriteReferenceKind = iota
	RewriteReplacementResult
)

// RewriteReference selects either one already-lowered source operand or one
// result of an earlier replacement operation. Source-operand references use
// Owner as the operand index and require Index to be zero.
type RewriteReference struct {
	Kind  RewriteReferenceKind
	Owner uint64
	Index uint64
}

type GuardPredicate string

const (
	GuardEqual    GuardPredicate = "equal"
	GuardNotEqual GuardPredicate = "not-equal"
)

type RewriteGuard struct {
	Attribute string
	Predicate GuardPredicate
	Value     gridmachine.Value
}

type RewriteAttributeKind uint64

const (
	RewriteAttributeSource RewriteAttributeKind = iota
	RewriteAttributeLiteral
)

// RewriteAttribute supplies one replacement attribute by copying a matched
// source attribute or by using an exact literal value.
type RewriteAttribute struct {
	Name   string
	Kind   RewriteAttributeKind
	Source string
	Value  gridmachine.Value
}

type RewriteOperation struct {
	Definition cid.Cid
	Operands   []RewriteReference
	Attributes []RewriteAttribute
}

// RewritePattern is one bounded local operation rewrite. Exports map every
// matched result, in result order, to a replacement value.
type RewritePattern struct {
	Profile      cid.Cid
	Match        cid.Cid
	Guards       []RewriteGuard
	Replacements []RewriteOperation
	Exports      []RewriteReference
}

type RewriteSet struct {
	Profile       cid.Cid
	InputDialects []cid.Cid
	OutputDialect cid.Cid
	Patterns      []cid.Cid
}

type Pipeline struct {
	Profile  cid.Cid
	Passes   []cid.Cid
	Target   cid.Cid
	MaxSteps uint64
}

type EmissionKind string

const (
	EmissionConstant EmissionKind = "constant"
	EmissionBinary   EmissionKind = "binary"
	EmissionYield    EmissionKind = "yield"
)

type Binding struct {
	Definition cid.Cid
	Kind       EmissionKind
	Opcode     cid.Cid
}

type ConversionTarget struct {
	Profile         cid.Cid
	TerminalDialect cid.Cid
	IllegalDialects []cid.Cid
	Bindings        []Binding
}

type Legality string

const (
	Legal   Legality = "legal"
	Illegal Legality = "illegal"
	Unknown Legality = "unknown"
)

type OperationMapEntry struct {
	Output uint64
	Input  uint64
}

type EventMapEntry struct {
	Index     uint64
	Event     cid.Cid
	Operation *uint64
}

type SourceMap struct {
	Profile    cid.Cid
	Input      cid.Cid
	Output     cid.Cid
	Operations []OperationMapEntry
	Events     []EventMapEntry
}

type Receipt struct {
	Profile    cid.Cid
	Input      cid.Cid
	Output     cid.Cid
	Pipeline   cid.Cid
	Target     cid.Cid
	Compiler   cid.Cid
	SourceMap  cid.Cid
	Descriptor cid.Cid
}

type TerminalBuiltins struct {
	Dialect  cid.Cid
	I64      cid.Cid
	Constant cid.Cid
	Multiply cid.Cid
	Add      cid.Cid
	Yield    cid.Cid
}

type OrderBuiltins struct {
	Dialect    cid.Cid
	Amount     cid.Cid
	LineTotal  cid.Cid
	Total      cid.Cid
	Yield      cid.Cid
	Patterns   []cid.Cid
	RewriteSet cid.Cid
	Pass       cid.Cid
	Target     cid.Cid
	Pipeline   cid.Cid
}

// Builtins is the complete deterministic v0 demonstration environment.
type Builtins struct {
	Protocols Protocols
	Machine   gridmachine.BuiltinsV1
	Terminal  TerminalBuiltins
	Order     OrderBuiltins
}

type LowerRequest struct {
	Input    cid.Cid
	Pipeline cid.Cid
	Target   cid.Cid
	Compiler cid.Cid
	Engine   LowerEngine
}

type LowerEngine string

const (
	// EnginePortable executes the content-addressed rewrite objects and is the
	// default when LowerRequest.Engine is empty.
	EnginePortable LowerEngine = "portable"
	// EngineNative runs a registered implementation of the same exact pass as
	// an optional accelerator and differential-conformance reference.
	EngineNative LowerEngine = "native"
)

// LoweringResult is detached. Blocks contains generated Grid IR provenance
// objects while Assembly contains the detached v1 machine image.
type LoweringResult struct {
	Input     cid.Cid
	Output    cid.Cid
	Pipeline  cid.Cid
	Target    cid.Cid
	SourceMap cid.Cid
	Receipt   cid.Cid
	Blocks    []gridmachine.AssemblyBlock
	Required  []cid.Cid
	Assembly  gridmachine.AssemblyResult
}

type ErrorCode string

const (
	ErrorMissingBlock       ErrorCode = "missing-block"
	ErrorCorruptBlock       ErrorCode = "corrupt-block"
	ErrorInvalidEncoding    ErrorCode = "invalid-encoding"
	ErrorLimit              ErrorCode = "limit"
	ErrorInvalidDescriptor  ErrorCode = "invalid-descriptor"
	ErrorInvalidModule      ErrorCode = "invalid-module"
	ErrorUnknownDialect     ErrorCode = "unknown-dialect"
	ErrorUnknownDefinition  ErrorCode = "unknown-definition"
	ErrorIllegalOperation   ErrorCode = "illegal-operation"
	ErrorUnknownOperation   ErrorCode = "unknown-operation"
	ErrorUnsupportedPass    ErrorCode = "unsupported-pass"
	ErrorMissingRewrite     ErrorCode = "missing-rewrite"
	ErrorAmbiguousRewrite   ErrorCode = "ambiguous-rewrite"
	ErrorRewriteLimit       ErrorCode = "rewrite-limit"
	ErrorUnsupportedControl ErrorCode = "unsupported-control-flow"
	ErrorInvalidResult      ErrorCode = "invalid-result"
)

type Error struct {
	Code ErrorCode
	CID  cid.Cid
	Path string
	Err  error
}

func (err *Error) Error() string {
	if err == nil {
		return "<nil>"
	}
	where := ""
	if err.CID.Defined() {
		where = " at " + err.CID.String()
	}
	if err.Path != "" {
		where += " (" + err.Path + ")"
	}
	return fmt.Sprintf("gridir %s%s: %v", err.Code, where, err.Err)
}

func (err *Error) Unwrap() error {
	if err == nil {
		return nil
	}
	return err.Err
}

func irError(code ErrorCode, block cid.Cid, path, format string, args ...any) error {
	return &Error{Code: code, CID: block, Path: path, Err: fmt.Errorf(format, args...)}
}

// Store aliases the immutable block boundary used by the Grid machine.
type Store = gridmachine.Store
