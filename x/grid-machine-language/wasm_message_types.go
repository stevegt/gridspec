package gridmachine

import (
	"context"
	"time"

	"github.com/ipfs/go-cid"
)

// TargetStepV1ModuleKind distinguishes application behavior from Grid-kernel
// behavior without changing their shared no-import WebAssembly byte ABI.
type TargetStepV1ModuleKind string

const (
	TargetStepV1Application TargetStepV1ModuleKind = "application"
	TargetStepV1Kernel      TargetStepV1ModuleKind = "kernel"
)

// TargetStepV1Protocols identifies every immutable document and vector needed
// to build, validate, and execute the Grid-native WebAssembly message path.
type TargetStepV1Protocols struct {
	ABI              cid.Cid
	Primitive        cid.Cid
	SourceMap        cid.Cid
	Artifact         cid.Cid
	BuildReceipt     cid.Cid
	ExecutionReceipt cid.Cid
	Compiler         cid.Cid
	Engine           cid.Cid
	WIT              cid.Cid
	Conformance      cid.Cid
}

// TargetStepV1Mapping is one finite, deterministic message reduction. Source,
// Symbol, and Line retain where the behavior came from; request and response
// bytes remain the exact behavior compiled into the module.
type TargetStepV1Mapping struct {
	Request  []byte
	Response []byte
	Source   cid.Cid
	Symbol   string
	Line     uint64
}

// TargetStepV1SourceMapEntry is the stored provenance for one compiled branch.
// Request and Response name raw canonical-message blocks in CAS.
type TargetStepV1SourceMapEntry struct {
	Request  cid.Cid
	Response cid.Cid
	Source   cid.Cid
	Symbol   string
	Line     uint64
}

// TargetStepV1BuildRequest selects one application or kernel source and the
// complete finite message behavior to lower through the pinned WAT assembler.
type TargetStepV1BuildRequest struct {
	Kind     TargetStepV1ModuleKind
	Source   cid.Cid
	Mappings []TargetStepV1Mapping
}

// TargetStepV1ModuleArtifact binds exact source, compiler, ABI, module, and
// conformance identities. Module is executable only after this object loads.
type TargetStepV1ModuleArtifact struct {
	CID         cid.Cid
	Kind        TargetStepV1ModuleKind
	Source      cid.Cid
	SourceMap   cid.Cid
	Compiler    cid.Cid
	Target      cid.Cid
	ABI         cid.Cid
	Module      cid.Cid
	Conformance cid.Cid
}

// TargetStepV1BuildReceipt repeats the artifact derivation and additionally
// records the generated WAT, pinned assembler, and byte-only WIT adapter.
type TargetStepV1BuildReceipt struct {
	CID         cid.Cid
	Artifact    cid.Cid
	Kind        TargetStepV1ModuleKind
	Source      cid.Cid
	SourceMap   cid.Cid
	Compiler    cid.Cid
	WAT         cid.Cid
	Assembler   cid.Cid
	Target      cid.Cid
	ABI         cid.Cid
	Module      cid.Cid
	WIT         cid.Cid
	Conformance cid.Cid
}

// TargetStepV1BuildResult exposes only immutable roots. All named blocks have
// already been verified and published through the caller's Store.
type TargetStepV1BuildResult struct {
	Artifact  cid.Cid
	Receipt   cid.Cid
	SourceMap cid.Cid
	WAT       cid.Cid
	Module    cid.Cid
}

// TargetStepV1Limits are local safeguards for one in-process module call.
// They are not a universal currency and do not replace capability promises.
type TargetStepV1Limits struct {
	MaxInputBytes   uint64
	MaxOutputBytes  uint64
	MaxInstructions uint64
	Timeout         time.Duration
}

// TargetStepV1ExecutionReceipt records exact module and message identities
// plus lifecycle counters. ApplicationModule is undefined when no application
// module was selected before the kernel returned.
type TargetStepV1ExecutionReceipt struct {
	CID                    cid.Cid
	KernelArtifact         cid.Cid
	ApplicationModule      cid.Cid
	ABI                    cid.Cid
	Primitive              cid.Cid
	Engine                 cid.Cid
	Request                cid.Cid
	Response               cid.Cid
	Status                 string
	KernelInvocations      uint64
	ApplicationInvocations uint64
	DisposedInstances      uint64
	CopiedBytes            uint64
}

// TargetStepV1ExecutionResult returns the exact final message and its stored
// receipt. Suspended says only that the kernel returned the caller-designated
// suspension protocol; the durable message remains the authority.
type TargetStepV1ExecutionResult struct {
	Message   []byte
	Receipt   cid.Cid
	Suspended bool
}

// TargetStepV1Session drives one kernel artifact through generic primitive
// messages. SuspensionProtocol is an application-independent marker selected
// by the caller; MaxKernelInvocations bounds malformed or cycling kernels.
type TargetStepV1Session struct {
	Store                Store
	Host                 *GridPrimitiveV3Host
	KernelArtifact       cid.Cid
	SuspensionProtocol   cid.Cid
	Limits               TargetStepV1Limits
	MaxKernelInvocations uint64
}

// GridPrimitiveV3Operation is one Grid-blind native operation named by the
// version 3 primitive ABI.
type GridPrimitiveV3Operation string

const (
	GridPrimitiveV3ConfigRead      GridPrimitiveV3Operation = "config-read"
	GridPrimitiveV3BlockGet        GridPrimitiveV3Operation = "block-get"
	GridPrimitiveV3BlockPut        GridPrimitiveV3Operation = "block-put"
	GridPrimitiveV3HeadCAS         GridPrimitiveV3Operation = "head-cas"
	GridPrimitiveV3StreamListen    GridPrimitiveV3Operation = "stream-listen"
	GridPrimitiveV3StreamConnect   GridPrimitiveV3Operation = "stream-connect"
	GridPrimitiveV3StreamRead      GridPrimitiveV3Operation = "stream-read"
	GridPrimitiveV3StreamWrite     GridPrimitiveV3Operation = "stream-write"
	GridPrimitiveV3StreamClose     GridPrimitiveV3Operation = "stream-close"
	GridPrimitiveV3RetryWait       GridPrimitiveV3Operation = "retry-wait"
	GridPrimitiveV3SHA256          GridPrimitiveV3Operation = "sha256"
	GridPrimitiveV3Ed25519Sign     GridPrimitiveV3Operation = "ed25519-sign"
	GridPrimitiveV3Ed25519Verify   GridPrimitiveV3Operation = "ed25519-verify"
	GridPrimitiveV3WASMValidate    GridPrimitiveV3Operation = "wasm-validate"
	GridPrimitiveV3WASMInstantiate GridPrimitiveV3Operation = "wasm-instantiate"
	GridPrimitiveV3WASMInvoke      GridPrimitiveV3Operation = "wasm-invoke"
	GridPrimitiveV3WASMDispose     GridPrimitiveV3Operation = "wasm-dispose"
	GridPrimitiveV3WASMCall        GridPrimitiveV3Operation = "wasm-call"
)

// GridPrimitiveV3Request carries only byte arguments and local bounds. The
// operation-specific encodings are fixed by grid-primitive-v3 conformance.
type GridPrimitiveV3Request struct {
	Operation GridPrimitiveV3Operation
	Arguments [][]byte
	Limits    TargetStepV1Limits
}

// GridPrimitiveV3Response echoes the immutable request CID. Code is empty for
// success and a stable identifier for failure; Values remain opaque bytes.
type GridPrimitiveV3Response struct {
	Request cid.Cid
	OK      bool
	Code    string
	Values  [][]byte
}

// GridPrimitiveV3HeadStore is the optional opaque publication boundary for a
// host. Byte strings deliberately avoid granting the native layer Grid-state
// parsing authority.
type GridPrimitiveV3HeadStore interface {
	CompareAndSwapHead(context.Context, []byte, []byte) error
}

// GridPrimitiveV3Stats makes lifecycle and copy costs observable without
// turning transient handles into durable state.
type GridPrimitiveV3Stats struct {
	Validations        uint64
	Instantiations     uint64
	Invocations        uint64
	Disposals          uint64
	CopiedBytes        uint64
	ActiveInstances    uint64
	PeakInstances      uint64
	ValidationNanos    uint64
	InstantiationNanos uint64
	InvocationNanos    uint64
}
