# Finite register microstep experiment 1

Experimental profile, not an accepted wire protocol or an ISA mandate.
The raw bytes of this file identify the selected primitive semantics.
The existing frozen v1 typed value encoding is used as a compatibility
codec, not its execution or accounting model. Its exact profile CID is
also named in the program. Use the existing canonical typed CBOR
[kind,payload] representation, including recursive lists and exact CID
links. Every program, state, input and outcome is a typed value block
with the existing canonical DAG-CBOR CID construction. All integer
indices are signed int64 and zero-based. Lists are ordered. All encoded
value blocks in this experiment have a maximum length of 65536 bytes.
The existing v1 value validity/depth rules also apply. These structural
bounds are specific to this experimental profile, not prices, time
quotas, universal fuel or a shared economic unit.

## Exact objects

Program value:
    ["microstep-program/experiment-1", profile-CID,
     v1-value-profile-CID, register-count, [instruction, ...]]

The register count is 1..16. There are 1..128 instructions. Each
instruction is a nonempty list beginning with its exact text operation
name below. A state value is:
    ["microstep-state/experiment-1", program-CID, PC, [register, ...]]

PC must identify an existing instruction, and the register list must
contain exactly the declared number of typed values. There is no
implicit initialization, default binding, call stack, or input queue.
Initial state is supplied explicitly.

Input is the CID of one arbitrary valid typed value block. Every step
names and resolves that exact input, even when its instruction ignores
it. A caller may supply the same recorded input to more than one step.
The executor does not choose an input from a live queue.

## Primitive transition

step(program CID, state CID, input CID) -> outcome CID, or no outcome
and an error resolving or validating the supplied objects. Read and
verify the selected profile, exact program, state and input. Reject
incorrect program/profile links, malformed objects, noncanonical bytes,
wrong content identities, unknown instructions, invalid arity, invalid
static register indices and branch targets, or falling through past
the end of the program. Validate all instructions before executing
one. Reject missing, corrupt or unavailable blocks with no outcome.
These errors are not semantic traps and do not advance the state.

Read all operands from the old state. A successful register write
copies the old register list and replaces exactly the specified
destination. Fallthrough sets PC to old PC + 1. Branch and halt do
not write registers. Instructions:

| Instruction list | Precisely defined action |
| --- | --- |
| ["literal",d,value] | copy the inline typed value into register d; fallthrough |
| ["input",d] | copy the resolved input value into register d; fallthrough |
| ["copy",d,a] | copy old register a into d; fallthrough |
| ["equal",d,a,b] | set d to Boolean equality of the two registers' canonical typed encodings, including type; fallthrough |
| ["get",d,a,b] | old a must be a list, old b an int64; set d to element at b; fallthrough |
| ["append",d,a,b] | old a must be a list; append old b to a new list, set d; fallthrough |
| ["add",d,a,b] | old a and b must be int64; set d to exact signed sum; trap on overflow; fallthrough |
| ["branch",a,t,f] | old a must be Boolean; select PC t if true, f if false |
| ["halt",a] | terminal output is old register a; no successor state |

All d/a/b operands are static register indices, including the condition
and halt register. Both branch targets are static instruction indices.
The last instruction must be branch or halt. For get, invalid operand
types yield type-error; an index outside the list yields index-error.
Append, add and branch yield type-error on wrong types. Add yields
integer-overflow on a result outside signed int64. A proposed state or
result beyond the profile's value validity or size bounds yields
value-limit. No other semantic traps are assigned in this experiment.
On a trap the original state is unchanged, no successor is produced,
and no output value is selected. Encoders and the store may fail; local
I/O failure produces no outcome, not a semantic trap. Candidate
immutable blocks written before failure are not selected state.

Outcome:
    ["microstep-outcome/experiment-1", program-CID, old-state-CID,
     input-CID, kind, next-state-CID-or-null, output-or-null,
     error-code-or-null]

kind is exactly continue, halt or trap. continue has a successor state
and null output/error; halt has null successor, the selected typed output
(which may itself be null), and null error; trap has null successor and
output and a text error code. No ambient time, randomness, scheduler,
signing, exchange rate, private key, service request dispatch, or
selected-head mutation. CIDs in typed data are not automatically fetched
and confer no authority. Store reads and writes are an explicit adapter;
successful outcome bytes are independent of storage location. A local
agent may stop after any step and resume using its returned state CID.
No mandatory budget or remaining-fuel field. A self-loop can produce
the same state and outcome CID repeatedly; a caller wanting unique
occurrences records them separately. Do not infer that identical states
mean identical physical attempts.

## Scope

This is a candidate finite register basis for an experiment, not a proof
of minimality or completeness. Literal empty list replaces a dedicated
list-new, explicit registers avoid dup/drop/swap and conditional branch
with equal destinations replaces jump. Copy may also be reducible.
More operations, encoding, hashing and verification boundaries require
separate tests. No promise policy, economic protocol or effect authority
is a primitive. Do not change any frozen v1/v2 identity.
