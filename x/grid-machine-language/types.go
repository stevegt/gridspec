// Package gridmachine implements the non-normative v0 Grid machine experiment.
package gridmachine

import (
	"context"
	"fmt"

	"github.com/ipfs/go-cid"
)

// Store is the immutable-block boundary used by the experimental machine.
type Store interface {
	Get(context.Context, cid.Cid) ([]byte, error)
	Put(context.Context, cid.Cid, []byte) error
}

type ValueKind string

const (
	ValueNull  ValueKind = "null"
	ValueBool  ValueKind = "bool"
	ValueInt   ValueKind = "int64"
	ValueText  ValueKind = "text"
	ValueBytes ValueKind = "bytes"
	ValueCID   ValueKind = "cid"
)

// Value is the deliberately small value model admitted by profile v0.
type Value struct {
	Kind  ValueKind
	Bool  bool
	Int   int64
	Text  string
	Bytes []byte
	CID   cid.Cid
}

func Null() Value             { return Value{Kind: ValueNull} }
func Bool(value bool) Value   { return Value{Kind: ValueBool, Bool: value} }
func Int(value int64) Value   { return Value{Kind: ValueInt, Int: value} }
func Text(value string) Value { return Value{Kind: ValueText, Text: value} }
func Bytes(value []byte) Value {
	return Value{Kind: ValueBytes, Bytes: append([]byte(nil), value...)}
}
func Link(value cid.Cid) Value { return Value{Kind: ValueCID, CID: value} }

// State is an immutable machine stack plus text-keyed application data.
type State struct {
	Stack []Value
	Data  map[string]Value
}

// Instruction names a portable opcode module and supplies its operands.
type Instruction struct {
	Opcode   cid.Cid
	Operands []Value
}

// Label binds a source-level label to an instruction index during assembly.
// The durable control table contains the resulting instruction CID instead.
type Label struct {
	Name  string
	Index int
}

// Assembly is the low-level, non-authoritative input to the v0 assembler.
type Assembly struct {
	Environment  cid.Cid
	StaticData   cid.Cid
	Entry        int
	Instructions []Instruction
	Labels       []Label
	Capabilities []cid.Cid
}

// Image reports the identities produced by assembling one program.
type Image struct {
	Descriptor cid.Cid
	Head       cid.Cid
	Entry      cid.Cid
	Control    cid.Cid
	Events     []cid.Cid
}

// Protocols contains pCIDs derived from the exact embedded protocol texts.
type Protocols struct {
	Profile     cid.Cid
	Descriptor  cid.Cid
	Instruction cid.Cid
	Control     cid.Cid
	Opcode      cid.Cid
	State       cid.Cid
	Execution   cid.Cid
	Effect      cid.Cid
	Environment cid.Cid
}

// Builtins contains the canonical v0 portable opcode modules.
type Builtins struct {
	Protocols     Protocols
	Constant      cid.Cid
	Add           cid.Cid
	BranchIf      cid.Cid
	StatePut      cid.Cid
	EffectRequest cid.Cid
	StaticData    cid.Cid
}

type OutcomeKind string

const (
	OutcomeContinue  OutcomeKind = "continue"
	OutcomeAwait     OutcomeKind = "await"
	OutcomeHalt      OutcomeKind = "halt"
	OutcomeTrap      OutcomeKind = "trap"
	OutcomeExhausted OutcomeKind = "exhausted"
)

// Outcome is a tagged result. Fields not used by its Kind are undefined CIDs.
type Outcome struct {
	Kind          OutcomeKind
	NextPC        cid.Cid
	State         cid.Cid
	Output        cid.Cid
	Budget        cid.Cid
	EffectRequest cid.Cid
	Continuation  cid.Cid
	Diagnostic    cid.Cid
	Receipt       cid.Cid
}

type StepRequest struct {
	RunContext        cid.Cid
	TransitionContext cid.Cid
	PC                cid.Cid
	State             cid.Cid
	Budget            cid.Cid
}

type ResumeRequest struct {
	RunContext   cid.Cid
	Continuation cid.Cid
	Observation  cid.Cid
	Budget       cid.Cid
}

type ErrorCode string

const (
	ErrorMissingBlock       ErrorCode = "missing-block"
	ErrorCorruptBlock       ErrorCode = "corrupt-block"
	ErrorUnsupportedProfile ErrorCode = "unsupported-profile"
	ErrorUnsupportedObject  ErrorCode = "unsupported-object"
	ErrorUnsupportedOpcode  ErrorCode = "unsupported-opcode"
	ErrorInvalidProgram     ErrorCode = "invalid-program"
	ErrorInvalidState       ErrorCode = "invalid-state"
	ErrorInvalidBudget      ErrorCode = "invalid-budget"
	ErrorInvalidObservation ErrorCode = "invalid-observation"
)

// MachineError gives loader and dispatch failures stable classifications.
// Execution-language failures are represented by OutcomeTrap instead.
type MachineError struct {
	Code ErrorCode
	CID  cid.Cid
	Err  error
}

func (err *MachineError) Error() string {
	if err == nil {
		return "<nil>"
	}
	if err.CID.Defined() {
		return fmt.Sprintf("grid machine %s at %s: %v", err.Code, err.CID, err.Err)
	}
	return fmt.Sprintf("grid machine %s: %v", err.Code, err.Err)
}

func (err *MachineError) Unwrap() error {
	if err == nil {
		return nil
	}
	return err.Err
}

func machineError(code ErrorCode, block cid.Cid, format string, args ...any) error {
	return &MachineError{Code: code, CID: block, Err: fmt.Errorf(format, args...)}
}
