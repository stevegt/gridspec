# Candidate Grid-native microprogram language

Status: experimental direction, not a normative machine definition.
Governing stack item 1796587742062172819 and the owner's 2026-12-08
agent-economy and meta-assembly direction. No new frozen identities.
The owner approved proceeding with the plan and asked what executable
language would implement an application-defined instruction.

## Existing implementation

ISA opcode v2 already has an exact executable CID: the executable is
a frozen-v1 program descriptor (isa-opcode-v2.md). BuildISAOpcode uses
the v1 assembler, and StepISAProgram runs that executable with typed
bindings, then runs the selected ISA coordinator. The v1 profile is
a stack machine, not an LLM or a native CPU instruction encoding.
Its values include null, bool, int64, UTF-8 text, bytes, CID and recursive
immutable lists. Opcode modules, instruction objects, state and program
descriptors use the frozen Grid/CBOR protocol family. The coordinator
still has host-level action rules; it is not yet the minimal proposed
machine. Historical v1 fuel remains mandatory in the compatibility
executor and is not an agent currency.

## Candidate bootstrap boundary

Prefer a small Grid-native instruction language over mandatory
WebAssembly or a particular CPU ISA. WASM, native code and interpreters
can be realizations of the same selected semantics. A WASM-backed
profile is also possible if its exact ABI and semantics are specified.
Do not assume a WASM module, arbitrary native executable or an opcode
name by itself determines deterministic Grid behavior.

A proposed microprogram object is an immutable, canonically encoded
typed instruction graph with an exact base-machine profile reference,
entry, operands and control references. This is an abstract object
shape, not an assigned CBOR tag or protocol schema. The CID identifies
bytes; the selected profile defines their meaning. A reusable application
ISA definition binds an instruction spelling and typed operand schema
to the exact microprogram executable, not to an ambient host function.
Use existing verified encodings where applicable, assign new identities
to incompatible semantics. No globally hard-coded application ISA.

The bootstrap question must have a finite answer: a selected base profile
defines a small set of terminal operations implemented by a conforming
executor on its target, not by infinitely recursive self-description.
Its primitive instruction transition operates on an immutable typed
state and explicitly supplied input. Different applications can select
different base profiles; two implementations of the same profile must
agree on canonical observable results. No universal instruction-cost
unit, budget argument or remaining-fuel result in the new general
interface. A sequence of finite steps may be arbitrarily long.
Local resource protection may suspend execution without changing the
semantics of a successful step. External signing, observations, CAS
availability and network delivery do not happen implicitly inside
pure computation.

## Initial inventory and lowering candidates

Review frozen-v1 aliases and the execute.go / execute_v1.go semantics
before proposing removal. These are families of operations, not a
proved irreducible basis. Frozen modules retain their exact behavior.
We will first qualify a small subset with typed inputs/outputs and
errors, then test removal or lowering one family at a time.

| Candidate mechanism | Inputs -> result | State and failure requirements |
| --- | --- | --- |
| Literal | typed operand -> typed value | push/bind a value; malformed encoding, size, type rejected |
| Read and write binding | explicit key, state [,value] -> value or new state | no ambient binding; missing key or invalid type explicit |
| Immutable list construction | empty or list and value -> new list | no mutation of old list; bounded size/depth |
| Projection | list and integer index -> value | bounds and type checked |
| Comparison | two supported values -> bool or ordering | exact profile-defined type and comparison rules; no semantic guess |
| Conditional control | Boolean and explicit successor references -> selected continuation/PC | invalid target or condition traps; no ambient scheduling |
| Primitive integer operations | int64 operands -> int64 or trap | exact overflow and division-by-zero behavior |
| Byte operations | explicit byte operands and bounds -> bytes/int | exact ordering, slicing, bounds; text encoding is explicit |
| Encode/decode | typed value or bytes, selected encoding -> bytes or value | canonical bytes; exact failure on malformed data |
| Identity derivation | bytes and selected codec/hash -> CID | exact content identity, not an authority claim |
| Resolve | CID and selected immutable store -> exact bytes | separate missing, corrupt, local I/O outcomes; external availability not pure computation |
| Select output | typed output -> candidate result | pure value construction, not dispatch |
| Trap | defined error -> terminal outcome | no selected-head change |

Existing stack rearrangement (dup/drop/swap), unconditional jump,
call/return, local frames, Boolean convenience, list lengths and
sorting/unique/concat, byte search and prefix, UTF-8 and text processing,
JSON/decimal/hex/source parsing, CBOR helpers and envelope construction
must be classified and lowered where possible. A jump can be expressed
as a true conditional branch; whether this is preferable is a testable
design question. CAS resolution, durable head CAS, signature operations
and networking belong to separately specified selected adapters or
effect boundaries. Do not conflate capability possession with authority.
A candidate machine must define each primitive's canonical operand and
result encoding, bounded single-step computation, exact old/new state,
trap behavior and test vectors. This inventory does not yet settle
stack versus register representation, exact canonical byte format or
the minimality of the basis.

## First composition check

TestIndependentOperationAndContinuation uses the existing exact v1
executables and two separate local CAS stores. A provider-facing
operation object refers to a protocol, unique invocation identity, and
provider input. The local handlers reference their own executable CIDs
and the operation dependency. Only the request closure is transferred
to the provider. The provider constructs a typed synthetic observation
using ordinary list operations, then the external signing authority
signs it. The existing application-selected crypto fixture verifies
the signature. Two local microprograms consume the same signed
observation, compare its request CID, and use ordinary conditional
branching to choose different complete continuation descriptions.
A different invocation cannot match; a substituted proof is rejected;
same input and executable reproduce the output CID. No new host
matching, workflow-selection or economic instruction is introduced.

The harness selects and invokes the programs, binds validated values,
and simulates measurements. This is not autonomous, durable selection
of the request and continuation together, actual physical inspection,
independent-backend conformance, a replacement primitive executor,
full crypto microcode, compiler provenance, retention or migration.
No production economic service or global accounting is introduced.
CI must pass before claiming qualification.

## First finite-step candidate

Run 48170777114 passed the independent operation/continuation check and
all regressions. The next experiment selects a distinct register-based
primitive profile identified by the exact bytes of
[microstep-experiment-profile.md](microstep-experiment-profile.md).
TestFiniteMicrostepBasis exercises its nine terminal operations, exact
typed objects, finite single-instruction transition, explicit traps and
replay in independent stores. Unlike the historical v1 executor, the
candidate has no budget/fuel field or Run-to-completion requirement.
Local stopping and resumption are outside the primitive transition.

The register representation is a deliberate experimental choice:
literal empty list replaces list-new, explicit registers avoid stack
rearrangement and branch with equal targets replaces jump. This is not
a proof that the nine operations are irreducible. The two independent
local result handlers consume recorded synthetic observations; earlier
signed-evidence tests remain in the suite. No crypto, network, exchange
rate or economic rule is built into the new machine. The old typed
value codec is reused without changing its identity, while executable
semantics select the new experimental profile by CID.

The experiment tests exact replay of each step in two stores using the
same Go reference implementation, malformed object rejection,
type/index/overflow/value-limit traps, and repeatable loops. It does
not yet demonstrate independent implementation conformance, full
lowering from v1, generalized graph sequencing, durable acceptance or
distributed execution using this profile. It does not produce a new
compiled backend or claim build provenance, retention or migration.
CI must pass before qualification.
