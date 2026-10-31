package gridmachine

import (
	"context"

	"github.com/ipfs/go-cid"
)

// ISAProtocols contains the immutable protocol-document CIDs used by the
// exact Grid ISA experiment. ISA semantics are selected by an executable
// descriptor CID, not by this collection.
type ISAProtocols struct {
	Document     cid.Cid
	Program      cid.Cid
	Instruction  cid.Cid
	Opcode       cid.Cid
	Control      cid.Cid
	Run          cid.Cid
	Continuation cid.Cid
	Handoff      cid.Cid
	SideEffect   cid.Cid
	Transition   cid.Cid
	Limits       cid.Cid
	Signature    cid.Cid
	Capability   cid.Cid
	Role         cid.Cid
}

// ISALimits are local executor safety limits. They are not prices or a
// universal resource currency.
type ISALimits struct {
	MaxOpcodeFuel   uint64
	MaxOpcodeSteps  uint64
	MaxSegmentSteps uint64
	MaxInputBytes   uint64
	MaxStateBytes   uint64
	MaxOutputBytes  uint64
}

// ExecutionLimits is the immutable set of local ceilings applied to one
// bounded activation. Signed transitions reference this object explicitly.
type ExecutionLimits struct {
	CID cid.Cid
	ISALimits
}

// DefaultISALimits returns conservative limits for the experimental runtime.
func DefaultISALimits() ISALimits {
	return ISALimits{
		MaxOpcodeFuel:   1_000_000,
		MaxOpcodeSteps:  10_000,
		MaxSegmentSteps: 10_000,
		MaxInputBytes:   16 << 20,
		MaxStateBytes:   16 << 20,
		MaxOutputBytes:  16 << 20,
	}
}

// ISABuiltins identifies the frozen-v1 kernel and the portable coordinator
// whose descriptor CID is the exact ISA identity.
type ISABuiltins struct {
	Protocols ISAProtocols
	Kernel    BuiltinsV1
	ISA       cid.Cid
}

// ISAInstruction names a runnable opcode artifact and supplies canonical
// operands. The instruction CID is created during assembly.
type ISAInstruction struct {
	Opcode   cid.Cid
	Operands []Value
}

// ISASourceOperand is either a literal Grid value or a reference to a
// source-declared data, role, or side-effect symbol. References are resolved
// to CID values while the source is assembled.
type ISASourceOperand struct {
	Value     Value
	Reference string
}

// ISASourceInstruction retains source names until locally declared opcodes and
// values have been materialized.
type ISASourceInstruction struct {
	Opcode     cid.Cid
	OpcodeName string
	Operands   []ISASourceOperand
}

// ISADataDeclaration creates one raw CAS block from source text.
type ISADataDeclaration struct {
	Name string
	Text string
}

// ISARoleDeclaration creates one role object and includes it in the program.
type ISARoleDeclaration struct {
	Symbol string
	Name   string
}

// ISASideEffectDeclaration creates one side-effect protocol and includes it in
// the program. Its three dependencies name source data declarations.
type ISASideEffectDeclaration struct {
	Symbol     string
	Name       string
	Request    string
	Reply      string
	Capability string
}

// ISAOpcodeDeclaration defines an application opcode executable in gridasm.
// Its instructions target imported frozen-kernel modules.
type ISAOpcodeDeclaration struct {
	Name         string
	Role         string
	OperandTypes []string
	Instructions []ISASourceInstruction
	Labels       []Label
}

// ISASourceDeclarations are the definitions that make a v2 source file
// independently assemblable from the standard ISA closure.
type ISASourceDeclarations struct {
	Data         []ISADataDeclaration
	Roles        []ISARoleDeclaration
	SideEffects  []ISASideEffectDeclaration
	Capabilities []string
	Opcodes      []ISAOpcodeDeclaration
	Program      []ISASourceInstruction
}

// ISAAssembly is the low-level input to the v2 ISA assembler.
type ISAAssembly struct {
	ISA          cid.Cid
	Entry        int
	Instructions []ISAInstruction
	Labels       []Label
	Roles        []cid.Cid
	SideEffects  []cid.Cid
	Capabilities []cid.Cid
	Source       *ISASourceDeclarations
}

// ISAImage reports the identities produced by ISA assembly.
type ISAImage struct {
	Descriptor   cid.Cid
	Head         cid.Cid
	Entry        cid.Cid
	Control      cid.Cid
	Instructions []cid.Cid
}

// ISAOpcode binds a source name to a runnable frozen-v1 program descriptor.
type ISAOpcode struct {
	CID          cid.Cid
	ISA          cid.Cid
	Name         string
	Executable   cid.Cid
	Role         cid.Cid
	OperandTypes []string
}

// RoleDefinition declares a workflow role without binding it to an agent.
type RoleDefinition struct {
	CID  cid.Cid
	Name string
}

// SideEffectProtocol binds request and reply message protocols to the
// capability class required by a controller.
type SideEffectProtocol struct {
	CID             cid.Cid
	Name            string
	RequestProtocol cid.Cid
	ReplyProtocol   cid.Cid
	CapabilityClass cid.Cid
}

// RoleBinding binds one program role to one agent public key for a run.
type RoleBinding struct {
	Role  cid.Cid
	Agent cid.Cid
}

// ISARunContext identifies one run and its role bindings.
type ISARunContext struct {
	CID          cid.Cid
	Nonce        cid.Cid
	Program      cid.Cid
	InitialState cid.Cid
	Roles        []RoleBinding
}

type ISAActionKind string

const (
	ISAActionContinue ISAActionKind = "continue"
	ISAActionRequest  ISAActionKind = "request"
	ISAActionHandoff  ISAActionKind = "handoff"
	ISAActionHalt     ISAActionKind = "halt"
)

type SideEffectStatus string

const (
	SideEffectSuccess SideEffectStatus = "success"
	SideEffectRefused SideEffectStatus = "refused"
	SideEffectFailed  SideEffectStatus = "failed"
	SideEffectUnknown SideEffectStatus = "unknown"
)

// ISAOutcome is one validated transition produced by the ISA coordinator.
type ISAOutcome struct {
	Kind         ISAActionKind
	PC           cid.Cid
	NextPC       cid.Cid
	State        cid.Cid
	Continuation cid.Cid
	Message      cid.Cid
	Role         cid.Cid
	Protocol     cid.Cid
	Payload      cid.Cid
	Result       cid.Cid
}

// ISAStepRequest executes one opcode artifact for the named role.
type ISAStepRequest struct {
	Run        cid.Cid
	Transition cid.Cid
	PC         cid.Cid
	State      cid.Cid
	Role       cid.Cid
	Limits     ISALimits
}

// ISAResumeRequest resumes a continuation with an optional signed message.
type ISAResumeRequest struct {
	Run          cid.Cid
	Continuation cid.Cid
	Message      cid.Cid
	Role         cid.Cid
	Limits       ISALimits
}

// ISAMachine is a loaded immutable ISA program.
type ISAMachine struct {
	store         Store
	protocols     ISAProtocols
	kernel        BuiltinsV1
	descriptorCID cid.Cid
	descriptor    isaProgramDescriptor
	instructions  map[string]isaProgramInstruction
	successors    map[string]cid.Cid
	control       map[string]cid.Cid
	opcodes       map[string]ISAOpcode
}

// LoadISAProgram verifies and loads one exact ISA program.
func LoadISAProgram(ctx context.Context, store Store, descriptor cid.Cid) (*ISAMachine, error) {
	return loadISAProgram(ctx, store, descriptor)
}

const (
	isaActionKey       = "grid.action"
	isaNextKey         = "grid.next"
	isaRoleKey         = "grid.role"
	isaSideEffectKey   = "grid.side-effect"
	isaPayloadKey      = "grid.payload"
	isaResultKey       = "grid.result"
	isaOperandsKey     = "grid.operands"
	isaReplyStatusKey  = "grid.reply-status"
	isaReplyPayloadKey = "grid.reply-payload"
	isaReplyValueKey   = "grid.reply-value"
)
