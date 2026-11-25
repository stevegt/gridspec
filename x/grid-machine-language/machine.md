# Experimental Grid Machine Language

Status: experimental design; non-normative.

This document explores a future language and execution model. It does not
change GridSpec Version 1, any frozen protocol under `protocols/`, or the
authority model in [`docs/architecture.md`](../../docs/architecture.md).
Examples use illustrative shapes unless they explicitly refer to the
experimental v0 profile under this directory.

This document concentrates on source environments, portable program images,
and the deterministic machine transition boundary. In this document, the
**Grid virtual machine** is the entire decentralized computer: a changing
collection of CPUs, storage devices, networks, and side-effect controllers
owned by different people and organizations. A local interpreter, generated
binary, browser module, or firmware image is an **ISA executor**, not a Grid
virtual machine by itself. The companion
[`durable-runtime.md`](durable-runtime.md) extends that substrate into durable
programs that wait for human-scale events and cooperate across autonomous
people, organizations, and machines.

## Purpose

The experiment asks whether application specifications can be executable
programs in domain-specific languages while retaining content-addressed
identity, deterministic compilation, explicit authority, reproducible replay,
and replaceable implementations.

The intended development flow is:

1. Define or import a language environment for an application domain.
2. Write the application in that domain's language.
3. Compile the source deterministically into portable Grid machine code.
4. Execute portions of that code on eligible parts of the Grid virtual
   machine, using an interpreter or target-specific generated artifact.
5. Record state transitions and external-effect evidence in immutable,
   predecessor-linked messages.
6. Optionally compile portable machine code into Go, Rust, or native code as a
   derived optimization.

The design permits a language per application domain and, where useful, a
language per application. Language creation may use LLMs, but compilation of a
selected source closure is deterministic and does not require an LLM call.

## Relationship To Current GridSpec

Current GridSpec has a finite transaction language. A transaction event binds
an exact program, base state, result state, required closure, and previous
event. Replay terminates because the language has no loops or recursion. The
accepted materialized state is the compiler input, while generated code is a
derived artifact.

This experiment preserves those useful distinctions but explores a different
language profile:

| Current GridSpec | Experimental Grid machine |
| --- | --- |
| Finite state transaction | Potentially Turing-complete application program |
| Transaction event with previous-event link | Program and run events with previous-event links |
| Materialized specification state | Materialized program image and run state |
| LLM used during Go translation | Deterministic compiler after a language definition is selected |
| Go as the primary generated target | Portable Grid machine code as the primary executable target |
| Accepted scenarios qualify generated code | Machine conformance and application scenarios qualify implementations |

The existing transaction language remains useful for changing specifications,
language definitions, program selections, and other finite authoritative
state. The proposed machine does not silently turn that finite language into an
unrestricted one.

## Complete Synthesis

```text
fixed source prelude
    -> content-addressed language environment

domain-specific source
    -> deterministic compiler generated or written for that language
    -> typed source-oriented IR
    -> portable Grid program image

program image
    -> exact Grid ISA descriptor CID
    -> predecessor-linked program timeline
    -> initial static-data root
    -> entry program-event CID
    -> selected program-head CID
    -> label/control table root
    -> imported opcode-module CIDs
    -> declared capability requirements

program event
    -> machine-instruction pCID
    -> previous program-event CID
    -> portable opcode-module CID
    -> zero or more operands

opcode-module CID
    -> opcode artifact naming runnable portable microcode
    -> operand types, required role, code, and conformance vectors

Grid virtual machine
    -> the complete decentralized computer
    -> non-uniform CPU, storage, latency, ownership, and trust
    -> deterministic reduction distributed among eligible ISA executors
    -> capability-mediated external-effect handling by autonomous controllers

mobile execution
    -> continuation closure offered to an eligible node
    -> role-bound agent applies explicit local limits
    -> agent signs and accepts one transition in its own history

agent-local accepted histories
    -> predecessor-linked signed transition events
    -> successive state roots
    -> side-effect requests, replies, attempts, and reconciliation evidence
    -> explicit limits, resource receipts, and executor provenance

workflow view
    -> derived from the one program plus several agent-local histories
    -> no universally accepted mutable run head

JavaScript, WebAssembly, Go, Rust, native, firmware, or JIT artifacts
    -> disposable derived implementations of exact portable machine code
    -> no mandatory common daemon or local runtime object model
```

Coherence does not mean cache-coherent shared memory or a universally mutable
run head. It comes from exact content identities, canonical messages, explicit
program and ISA CIDs, predecessor-linked histories, and local rules for
accepting transitions. This extends the infrastructure view described in
Steve Traugott's 1998 *Bootstrapping an Infrastructure* and the deterministic
ordering argument in the 2002 *Why Order Matters*: the infrastructure is one
evolving virtual machine, but its changes and observations must retain their
causal order.

## Language Environments

Every source file begins with a small, fixed prelude that identifies the exact
language environment needed to interpret the remaining bytes:

```text
#!grid <language-environment-CID>
```

The fixed prelude solves the bootstrap problem: a loader needs only enough
built-in behavior to recognize the prelude and retrieve the named environment.
The environment closure may contain:

- grammar and lexical rules;
- type, effect, and capability rules;
- canonical AST and source-map encodings;
- standard definitions and pure libraries;
- import and alias rules;
- lowering rules into Grid machine code;
- compiler or interpreter descriptors;
- machine-profile requirements;
- canonicalization rules; and
- conformance tests and negative vectors.

Source-level imports bind local names to exact content identities:

```text
use ship = pcid"<shipping-protocol-CID>"
use store = pcid"<storage-protocol-CID>"
use ui = cid("<ui-language-module-CID>")
```

This syntax is illustrative. A local alias is not an identity and disappears
from canonical machine code except where retained in source maps. Changing an
imported object produces a different source closure; an old source file remains
bound to its old environment and imports.

Content addressing converts forced ecosystem-wide upgrades into explicit
coexistence. It does not eliminate compatibility work: nodes must retain or
retrieve the old environment to reproduce an old build, and migration to a new
environment creates a new program identity.

### Extensibility Boundary

The safest extension mechanism adds types, functions, opcode modules, effect
interfaces, and compile-time transformations without changing the fixed
prelude. Arbitrary grammar extensions remain possible through the selected
language environment, but composing unrelated syntax extensions can create
ambiguity. A language workbench must therefore validate the complete selected
grammar rather than assuming independently valid fragments compose safely.

## Language Workbench And Plural Compilers

A language workbench consumes a content-addressed language definition and
produces a deterministic compiler plus associated tooling. A language
definition contains, at minimum:

```text
grammar
typed AST
static rules
effect and capability rules
imported definitions
lowering rules
canonical encodings
source-map rules
positive and negative test vectors
```

An LLM may help create any of these inputs, the workbench implementation, or a
domain compiler. Those results are candidate source code. Once selected, the
normal compile path is deterministic and operates only on exact input CIDs.

Compilers need not share one implementation. A shipping compiler and an
accounting compiler may have different parsers, type systems, diagnostics, and
source-oriented IRs. They interoperate by targeting the same specified Grid
machine semantics and passing the same machine conformance suite.

This is the semantic-kernel, plural-compilers model:

```text
domain DSL A -> typed IR A --\
domain DSL B -> typed IR B ----> Grid machine code for the decentralized Grid VM
Grid source  -> typed Grid IR --/              |
                                                +-> interpreter
                                                +-> browser JavaScript
                                                +-> WebAssembly
                                                +-> native or MCU artifact
```

The semantic kernel is the specified value model, instruction framing,
transition relation, failure behavior, effect boundary, and resource model. It
is a contract, not necessarily a shared compiler library.

## Two Intermediate Representations

The compilation path retains two distinct representations:

1. A typed, source-oriented IR preserves domain types, effects, source
   locations, and high-level invariants for diagnostics and optimization.
2. Grid machine code is the portable executable representation shared by
   languages and runtimes.

Using only machine messages as the first IR would simplify the toolchain but
discard domain information too early. Keeping a source-oriented IR lets an
error refer to `purchase label` rather than to a low-level suspension or
message-construction instruction.

## Program Image

A compiled program image is an immutable, CID-addressed closure. Its descriptor
identifies:

- the exact Grid machine profile;
- the selected language environment;
- the program-timeline head;
- the entry program event;
- the initial static-data root;
- the label and control-flow table root;
- imported opcode modules;
- required capability types and resource classes;
- source maps and optional human-readable metadata; and
- machine-level conformance evidence.

The descriptor is analogous to an executable image header, while the program
timeline is analogous to a text section and the initial data root is analogous
to an immutable initial data section. Mutable state belongs to a particular
run, not to the program image.

## Program Timeline And Machine Code

Grid machine code is deterministic CBOR composed of Grid messages. Every
program event uses a machine-instruction protocol that requires a link to its
predecessor:

```text
grid([
  42(machine-instruction-pCID),
  null | 42(previous program-event CID),
  42(portable opcode-module CID),
  operand-0,
  operand-1,
  ...
])
```

The genesis event has a null predecessor. Every other event contains the exact
CID of the previous event. The selected program-head CID therefore commits to
the complete causal instruction chain back to genesis.

The event CID is the program counter. No separate numeric offset or location
field is required. Two otherwise identical instructions at different places
have different event CIDs because their predecessor links differ.

### Finding The Next Instruction

Predecessor links point in the causal direction: from a newer event to the
event it extends. Given a selected program head, a loader walks to genesis,
validates the closure, reverses the chain, and may build a disposable mapping
from each event CID to its selected successor. That mapping accelerates forward
execution but is not durable program meaning and can always be rebuilt.

The program head is needed because a predecessor can have competing successors.
The selected head determines which linear ancestry is the program being run.
Receiving another valid successor does not silently change an existing program
image or run.

### Branches, Loops, And Calls

The predecessor chain defines program construction and ordinary sequential
order; it does not by itself encode every control-flow edge. Direct backward
targets can name existing event CIDs, but a content-addressed event cannot
directly contain the not-yet-known CID of a future event without creating a
cycle.

The program descriptor therefore names a canonical label/control table built
after the instruction events. Branch and call operands use stable local label
identifiers, and the table maps those identifiers to exact program-event CIDs.
This permits forward branches, loops, recursion, and multiple entry points
without weakening the predecessor-linked timeline.

The complete executable identity includes the program descriptor and its
control-table root, not merely the instruction-chain head.

## Portable Opcode Modules

The opcode-module CID directly addresses a portable executable container. The
machine-instruction pCID defines how to validate that container and supply its
operands. An opcode container describes or contains:

- the required Grid machine profile;
- operand and result signatures;
- pure, suspending, or external-effect classification;
- deterministic failure and trap behavior;
- resource-cost or fuel rules;
- capability requirements;
- portable executable code;
- canonical test vectors; and
- optional source and explanatory documentation links.

Candidate portable forms include:

- a typed deterministic CBOR AST;
- compact custom Grid bytecode; and
- restricted WebAssembly with only capability-mediated host imports.

The experimental v0 reference kernel chooses a deliberately narrow typed-CBOR
AST so the transition semantics can be exercised. That choice does not select
a production representation; a later bakeoff can run the same vectors against
compact bytecode and restricted WebAssembly. Regardless of representation, the
portable form is authoritative. An unrestricted host ABI would reintroduce
ambient filesystem, network, clock, randomness, and process authority and is
therefore outside this model.

### Heterogeneous Target Implementations

An agent may interpret portable code, compile it ahead of time, JIT it, or use
a role-specialized artifact produced elsewhere. No universal Grid daemon is a
precondition for participation. A browser can use JavaScript or WebAssembly,
an embedded controller can use statically linked firmware, and a server can
use native code or the reference interpreter.

A derived artifact is keyed by at least:

```text
complete program CID
exact Grid ISA CID
role CID
compiler or JIT CID
target CID
```

The complete workflow remains one program even when each participant receives
a different projection. A role artifact may omit unrelated instructions,
dependencies, credentials, and confidential material, but it retains the
complete program and ISA CIDs, dispatches by the original instruction CIDs,
and rejects instructions belonging to other roles.

JavaScript, WebAssembly, Go, Rust, native, and firmware artifacts are derived
implementations, not program identity. Rebuilding them must preserve
observable ISA semantics and the accepted local history. Generated artifacts
are retained as build evidence and are not removed or replaced without owner
approval. A content-addressed build receipt records the program, ISA, role,
compiler, target, source map, conformance vectors, and artifact root. The
receipt records provenance; conformance testing supplies the evidence that two
implementations agree.

The prototype exporter makes that retention rule mechanical:

```sh
go run ./x/grid-machine-language/cmd/grid-target \
  -out x/grid-machine-language/generated/order-fulfillment
```

Each source and its metadata are written below
`ROLE/TARGET/BUILD-RECEIPT-CID/`. Repeating an export verifies the files
byte-for-byte. It preserves additional files and refuses to overwrite a
missing or changed generated file. It never removes a published export.

The local boundary is deliberately small. Deterministic target code consumes
one decoded step input and produces a pure state/control result. A host adapter
performs canonical encoding and CID calculation and supplies CAS access,
message and continuation construction, signature operations, atomic local-head
updates, transport, and explicitly authorized side-effect controllers. Those
services may be linked into a binary, supplied by browser APIs, exposed as
restricted WebAssembly imports, implemented in firmware, or delegated to a
nearby controller. They need not share a process or object model.

Restricted WebAssembly can therefore appear at two different layers: as the
portable body of an individual opcode, or as the final target artifact for a
role projection. Those uses are independent and must retain separate CIDs.

## Run And Machine State

A program run has one accepted, predecessor-linked run/state timeline. There is
no second execution timeline containing the same information.

Here, "accepted" is always relative to the agent controlling that timeline,
and "run owner" below means that local controlling agent. It does not imply a
single global owner or a universally accepted run head. Several autonomous
agents may retain causally linked local timelines and derive different views of
one cooperation, as described in
[`durable-runtime.md`](durable-runtime.md).

Each transition event records enough evidence to explain one accepted machine
advance:

```text
previous transition-event CID
run-context CID
program-descriptor CID
current program-event CID
state-before CID
input or observation CIDs
budget before
transition outcome
next program-event CID or suspended continuation CID
state-after CID
budget after
effect request, attempt, or observation CIDs
executing agent and proof when required
```

State values remain separate immutable CAS objects. The run/state timeline
links those roots and explains why a run moved between them. Consequently:

- machine-state history is the projection of `state-before` and `state-after`;
- execution history is the projection of instructions and outcomes;
- effect history is the projection of requests, attempts, and observations;
- resource accounting is the projection of budgets and receipts; and
- executor provenance is the projection of signed transition evidence.

The projections are derived views, not separate authorities.

The genesis transition selects an exact run-context CID. Each attempted step
also has a transition-context CID, normally the previous accepted transition
event or the launch identity for the first step. Effect requests bind both.
Verification replay of one attempted step reuses both identities, while a later
visit to the same instruction after a loop has a different transition context
and therefore represents a new intended effect. A deliberately fresh execution
selects a new run context even when its program, initial state, and ordinary
inputs are otherwise identical. Whether run context is represented by an
authored launch message, an explicit nonce-bearing object, or another exact
event remains unresolved.

## Program Counter And Continuation

The current program-event CID is the program counter. Its predecessor chain
supplies its causal program position, while the selected program descriptor
supplies the complete program and control table.

A standalone serialized continuation needs only the information not already
carried by its enclosing run event:

```text
program-descriptor CID
run-context CID
transition-context CID
current or resume program-event CID
captured immutable environment/state CID
optional pending effect-request CID
```

It does not need a numeric sequence, a duplicate location field, or an encoded
ordinary successor. When a run event already binds the program, current event,
and state, that run-event CID may itself be sufficient to identify the
continuation closure.

A continuation identifies suspended work; it does not authorize execution or
prove that an external effect occurred.

## Transition Function

The abstract machine transition is:

```text
step(
    machine-profile-CID,
    program-descriptor-CID,
    run-context-CID,
    transition-context-CID,
    current-program-event-CID,
    state-CID,
    budget-CID
) ->
    Continue(
        next-program-event-CID,
        next-state-CID,
        output-CID,
        remaining-budget-CID
    )
  | Await(
        effect-request-CID,
        resume-continuation-CID,
        suspended-state-CID,
        remaining-budget-CID
    )
  | Halt(
        result-CID,
        final-state-CID,
        remaining-budget-CID
    )
  | Trap(
        diagnostic-CID,
        recoverable-state-CID,
        remaining-budget-CID
    )
  | Exhausted(
        resume-continuation-CID,
        suspended-state-CID,
        budget-receipt-CID
    )
```

Resuming a durable suspension is a distinct operation:

```text
resume(
    machine-profile-CID,
    program-descriptor-CID,
    run-context-CID,
    continuation-CID,
    observation-CID-or-null,
    budget-CID
) -> Continue | Await | Halt | Trap | Exhausted
```

An effect continuation requires an observation that names its pending request.
An exhausted continuation requires no observation and retries the unexecuted
instruction under the supplied budget and retained transition context.
Separating these operations prevents an effect observation from being mistaken
for ordinary step input and makes dynamic effect identity explicit.

For a pure instruction, the same exact inputs under the same machine profile
produce the same result. A practical runtime may execute several pure
instructions as one bounded quantum, but its receipt must bind the exact start
and end configurations and enough intermediate evidence to validate the
claimed result under the selected qualification policy.

`Await` is a successful suspension, not a claim that the requested effect has
happened. `Exhausted` is a resumable resource outcome rather than a successful
halt or program trap. Unsupported code and missing blocks are loader or
dispatch outcomes before `step` begins. Capability denial and uncertain
external results are effect-plane observations supplied to a continuation.
Concrete protocols must preserve all of those distinctions.

## Deterministic Reduction And External Effects

The machine has two semantic planes. They may be implemented in one process,
but the authority boundary remains visible.

### Deterministic Reduction

The reduction plane:

- evaluates portable opcode modules;
- reads only explicitly supplied immutable values and state;
- consumes a bounded amount of machine fuel;
- produces values, new state roots, continuations, traps, or effect requests;
- has no ambient filesystem, network, clock, randomness, process, device, or
  secret access; and
- is reproducible from its complete input closure.

### Capability-Mediated Effects

The effect plane:

- receives an immutable effect request;
- evaluates the request against capability promises and local policy;
- denies, delegates, attempts, or reconciles the operation;
- records the attempt before or as part of crossing the external boundary;
- records an observation or explicit uncertainty afterward; and
- supplies the resulting evidence CID to the suspended continuation.

For a shipping-label purchase:

```text
portable instruction
    -> validate and construct effect request R
    -> suspend at continuation K

effect handler
    -> authorize R
    -> record attempt A
    -> call or reconcile with the carrier
    -> record observation O or uncertainty U

reduction resumes
    -> consume O or U as explicit input to K
    -> derive the next application state
```

The pure transition never treats requested bytes as proof that the outside
world changed.

## Replay, Resume, And Re-Execution

The word `replay` is insufficiently precise for effectful programs. The machine
distinguishes three operations.

### Verification Replay

Recompute deterministic transitions and compare the produced CIDs with the
recorded transition evidence. Previously recorded external observations are
inputs. Verification replay never repeats the outside effect.

### Resume

Continue the existing run from its accepted run/state head. If it is suspended
on an effect request, first search for a retained attempt, observation, or
uncertainty record. Reconcile the existing request rather than blindly issuing
it again.

### Fresh Re-Execution

Create a new run context from the same program and initial state. The new run
may request new effects, but each requires current capability and policy
approval. Reusing program bytes does not imply reusing the earlier run context
or effect authorization.

The effect-request CID is the stable reconciliation key for one intended
effect at one transition context within one run. Exactly-once behavior cannot
be assumed across a crash and an external system that supplies neither
idempotency nor readback. The run must represent requested, attempted,
observed, uncertain, and reconciled outcomes honestly.

## Capability Promises, Budgets, And Receipts

Capabilities and budgets answer different questions:

| Concept | Question |
| --- | --- |
| Capability promise | What operation is a resource controller willing to consider for this holder and under what conditions? |
| Budget | How much of an authorized resource may this run or step still consume? |
| Receipt | What resource consumption or effect does an agent promise it attempted or observed? |

A capability promise may impose ceilings such as VM fuel, memory, CAS bytes,
effect count, monetary amount, duration, or permitted operand ranges. The
budget supplied to `step` is the current accounting state within those
ceilings.

An immutable capability object does not decrement when copied. Transferable or
concurrently usable grants therefore need a separate accounting protocol, such
as attenuated sub-budgets, reservations, or issuer-serialized spend receipts,
to prevent the same allowance from being spent independently on several nodes.

Possessing valid bytes is not universal authorization. The resource controller
makes the local decision, and denial leaves the continuation suspended,
redirected, or trapped according to its protocol.

## Mobile Execution

The unit of mobile work is a continuation closure:

```text
continuation or run-event CID
reachable program and opcode-module closure
required state and input CIDs
requested machine profile
requested capability types
requested budget
privacy and placement constraints
```

One possible execution exchange is:

1. A run owner publishes or sends a promise describing available work.
2. A candidate executor promises support for the required machine profile and
   resources.
3. The executor fetches and verifies the permitted closure.
4. It applies local policy and obtains only the capabilities needed for the
   bounded quantum.
5. It executes one step or several pure steps.
6. It publishes a signed transition candidate with output and accounting
   evidence.
7. The run owner validates and accepts one candidate by advancing its own
   run/state timeline.
8. The successor continuation may be offered to a different node.

Application source is location-transparent: it need not name the host for each
statement. Runtime selection is not location-blind. The scheduler must consider
code support, state availability, capability locality, privacy, cost, budget,
and local policy. If no eligible executor promises the work, the continuation
remains durable and unexecuted.

Executing every statement on a different node would usually be inefficient.
The semantics permit migration at each transition, while implementations may
retain a continuation on one node for a bounded quantum and migrate only at
explicit yield, effect, scheduling, or budget boundaries.

## Security And Privacy

Mobile code is untrusted until local policy accepts its complete identity and
runtime requirements. Separate mechanisms answer separate security questions:

- CID verification establishes exact bytes, not trust or safety.
- The portable VM sandbox isolates the host from machine code.
- Capability promises restrict available authority.
- Budgets bound resource consumption.
- Signatures identify the promiser of transition evidence.
- Encryption and selective disclosure protect stored or transported bytes.
- Placement policy decides which executor may receive which closure.
- Attestation or an equivalent trust decision may be needed before disclosing
  plaintext to a remote executor.

A capability can authorize access but cannot make a malicious executor forget
plaintext it was permitted to observe. Private keys and external credentials
need not enter ordinary program or state closures; narrow effect handlers can
retain custody and accept bounded requests instead.

## Authorship And Acceptance

An executor's signed transition is a candidate, not automatic run authority.
The executor promises what it computed, attempted, or observed. A run owner
validates the candidate under the selected machine profile and advances only
its own accepted run/state timeline.

Several nodes may compute the same pure step or competing results. Equal valid
outputs deduplicate by CID. Conflicting outputs remain evidence; arrival order
does not choose a winner. A selected successor records the run owner's local
acceptance without changing the authorship of executor receipts.

External-effect evidence may be authored by a different resource-controlling
agent. The run-state transition cross-references that evidence rather than
rewriting it as if the run owner performed or observed the effect directly.

## Failure And Recovery Scenarios

### Straight-Line Program

The loader verifies the selected program head, walks the predecessor chain to
genesis, builds a disposable successor index, and executes from the entry-event
CID. Verification replay reproduces every pure transition CID.

### Duplicate Instructions

Two instructions have the same opcode and operands but different predecessors.
Their complete event bytes and event CIDs differ, so each is an unambiguous
program-counter location without a numeric offset.

### Branch And Loop

A branch operand names a stable local label. The selected program descriptor's
control table resolves it to an exact event CID. A corrupt, missing, duplicate,
or unresolved label mapping invalidates the program image before execution.

### Missing Or Corrupt Closure

A node that lacks a required block reports incomplete availability. A block
whose bytes do not match its CID is corrupt. Neither condition is treated as an
unknown opcode, capability denial, or program trap.

### Unsupported Machine Or Opcode

A node may retain an unknown program or opcode module without executing it. It
must not guess the encoding or fall back to a similarly named local routine.

### Budget Exhaustion

A bounded quantum stops with a distinct exhaustion result and a resumable
continuation. It does not become a successful halt or an application failure
unless the application protocol explicitly maps it that way.

### Capability Denial

The deterministic plane can still validate and construct the effect request.
The effect plane records or returns denial without attempting the effect. The
run follows its declared denial or suspension path.

### Crash Before External Attempt

The durable effect request exists but no attempt evidence exists. Resume may
seek fresh authorization to attempt that same request.

### Crash After External Attempt

Attempt evidence exists but the outcome is absent or uncertain. Resume uses
provider idempotency, readback, or explicit reconciliation. It never assumes
that absence of a result means the effect did not happen.

### Cross-Node Continuation

One node produces a successor continuation and signed transition candidate.
After acceptance, another eligible node fetches the exact continuation closure
and resumes it. Node identity affects provenance and capability availability,
not deterministic pure semantics unless explicitly supplied as an input.

### Competing Transition Candidates

Several executors return candidates from the same accepted run head. The run
owner validates each and accepts at most the successor permitted by its run
protocol. Unselected candidates remain evidence and do not advance the run.

### Mixed Versions

Old and new language environments, machine profiles, opcode modules, and
program images can coexist by CID. A node either supports an exact selected
closure or reports the unsupported boundary; it does not reinterpret old
bytes under new semantics.

## Why Lower Layers Accumulate Upper Concerns

A language tower fails when every domain requirement becomes a special
machine instruction. Shipping may need idempotency and reconciliation; a UI may
need suspension and human input; accounting may need exact decimal rules; a
planner may need nondeterministic search. Copying each domain concept into the
machine would make the lower layer the union of all upper languages.

The proposed boundary keeps only reusable mechanisms in the machine:

- immutable typed values;
- program-event and state CIDs;
- deterministic reduction;
- explicit continuations;
- bounded resource accounting;
- effect requests and observations;
- capability-mediated authority; and
- traps and accurately distinguished failures.

Domain meanings remain in language definitions, libraries, and portable opcode
modules. The semantic kernel may grow only when several domains demonstrate a
shared mechanism that cannot remain an ordinary module.

## Correctness And Limits

Content addressing and deterministic encoding can prove byte identity and
replay exact finite transitions. They do not prove that arbitrary programs
halt, that two unrestricted programs are equivalent, or that a compiler is
correct for every input.

Qualification therefore combines:

- parser and type-checker negative tests;
- canonical encoding tests;
- opcode-module conformance vectors;
- differential execution across independent VM implementations;
- deterministic replay of pure transitions;
- resource-exhaustion tests;
- capability and effect failure scenarios;
- application-level accepted scenarios; and
- provenance binding source, compiler, program image, runtime, inputs, and
  results.

LLMs can accelerate language and compiler construction, but their generated
artifacts remain ordinary untrusted source until deterministic checks and the
applicable acceptance process select them.

## Experimental Status

### Existing Repository Behavior Retained

- GridSpec Version 1 remains a finite transaction language.
- Current state, transaction-event, authored-event, artifact, and acceptance
  protocols remain unchanged.
- CAS materialization remains part of compilation rather than an optional
  archive step.
- Proposals, authorship, acceptance, generated artifacts, and external-effect
  authorization remain separate outcomes.

### Proposed By This Experiment

- Content-addressed language environments and deterministic DSL compilers.
- Portable Grid machine code made from predecessor-linked Grid messages.
- A machine-instruction pCID plus a directly addressed portable opcode module.
- Program-event CIDs as program counters.
- One run/state timeline instead of redundant state and execution timelines.
- Deterministic reduction separated from capability-mediated effects.
- Portable continuation closures that may execute across several nodes.
- Native Go, Rust, or JIT output treated as derived cache material.

### Implemented Reference Kernels v0 and v1

The package in this directory implements the first isolated semantic-kernel
slice. It reuses only the repository's canonical Grid-CBOR and CAS primitives;
it is not connected to GridSpec commands, accepted state, or normative
protocols.

- Exact experimental protocol documents determine parallel v0 and v1 pCIDs;
  all frozen v0 bytes and identities remain unchanged.
- A low-level assembler creates predecessor-linked program events and a
  CID-valued control table.
- The versioned [`gridasm/v0`](gridasm.md) parser and canonical disassembler
  reproduce an exact program descriptor CID from readable assembly when the
  same referenced blocks are available.
- A loaded descriptor rejects imported opcode modules with duplicate declared
  names, so canonical disassembly never invents aliases.
- Portable opcode-module bytes contain typed-CBOR AST operations; the runtime
  does not select behavior by opcode-module CID or name.
- The reference runtime implements constant, checked int64 addition,
  conditional branch, state put, and effect request operations.
- Effects suspend as immutable requests and resume only from matching recorded
  observations; request identity includes run and transition context so a
  later loop iteration does not collide with replay of an earlier iteration.
  The kernel contains no external-effect handler.
- Fuel exhaustion, language traps, missing blocks, corrupt blocks, unsupported
  profiles, unsupported opcodes, and invalid observations remain distinct.
- `testdata/conformance-v0.json` carries exact blocks, CIDs, step inputs, and
  expected outcomes for another implementation to consume independently.
- v1 adds recursive immutable lists, bounded call frames, deterministic
  general-purpose parsing and encoding microcode, variable-size fuel charges,
  and a bounded `Run` interface.
- The pinned [self-hosted Grid assembler](self-hosted-assembler.md) is
  maintained as checked-in
  [`grid-assembler-v1.gridasm`](grid-assembler-v1.gridasm) source and assembles
  canonical v0, v1, and its own source to the same exact block maps as the Go
  bootstrap assembler.
- `AssemblyResult` separates generated blocks from required dependencies,
  validates through an isolated CAS overlay, and has verified CARv2 export and
  import as derived transport.

### Implemented Exact ISA v2

The additive v2 experiment now implements the exact machine boundary described
above without changing any v0 or v1 identity:

- The Grid ISA identity is the descriptor CID of a portable coordinator
  program that runs on the frozen v1 kernel. Its static-data root commits to
  the complete v2 protocol-document family.
- A v2 program descriptor targets that ISA CID directly. There is no target
  manifest or machine-profile object between the descriptor and the ISA.
- Each instruction names an opcode artifact whose runnable implementation is
  another frozen-v1 program descriptor. The host switches only on the four
  standard actions returned by the ISA, never on opcode names or CIDs.
- Roles, side-effect message protocols, and required capability classes are
  explicit program declarations. Application-specific request and reply
  meanings remain outside the ISA.
- [`gridasm/v2`](gridasm.md#version-2) parses, assembles, disassembles, and
  round-trips exact v2 program descriptors. Its self-contained form declares
  application data and opcode bodies; its linked disassembly form imports
  already materialized objects. The checked-in order assembly is the program's
  maintained low-level source, not a generated description.
- The order source declares all 28 opcode bodies. Bootstrap has no
  application-specific Go builder or nil-source generation path, and clean
  assembly preserves the pinned program and ISA CIDs.
- One order-fulfillment descriptor contains the control logic for buyer,
  accounting, manufacturer, inspector, and two competing carriers. It is one
  long-running program, not a collection of separately compiled workflows.
- A run binds each program role to an Ed25519 public-key CID. Role handoffs,
  side-effect requests and replies, continuations, detached signatures, and
  subject-bound capability promises are canonical CAS objects.
- Every accepted transition names the exact execution-limits object applied
  to its bounded activation. Those ceilings are local safety policy, not a
  universal price or currency.
- Each agent owns a separate predecessor-linked signed history and an atomic
  local head pointer. No global accepted run head is introduced.
- Exact one-root transfer CARv2 files move verified closures between isolated
  stores. New Gridasm assembly CARv2 files add the typed `build-inputs` record
  as a second root. CARv2 packages blocks; it does not define program or ISA
  semantics.
- The process test terminates every activation, restarts the next role from
  disk, and completes the same run through a manufacturing rework, competing
  quotes, an unknown delivery result, a carrier status check, and settlement.
- Negative checks reject an unbound handoff signer, wrong role, wrong or
  expired capability scope, an unsigned or mismatched side-effect request,
  duplicate delivery, stale local-head update, mismatched ISA declarations,
  and inexact CAR membership.
- [`conformance-v2.json`](testdata/conformance-v2.json) pins all protocol CIDs,
  the ISA and order-program identities, the canonical source CID, a digest of
  the complete program closure, default limits, actions, statuses, and stable
  negative classifications.
- One generic `grid-agent-daemon` now runs each role with a separate store,
  signing key, durable inbox, and durable outbox. TCP deliveries carry verified
  bundles of the same exact blocks; the transport envelope is not machine
  semantics.
- The six-role network scenario exercises concurrent and late duplicates,
  acknowledgements, retry after temporary unavailability, every-role process
  replacement, and recovery after a side-effect request is accepted but before
  its acknowledgement is written.
- The identical scenario also runs in six containers built from one generic
  executable. Program, ISA, message, continuation, capability, signature, and
  transition CIDs remain unchanged across process and container deployments.
- A deterministic role compiler now emits exact source maps, JavaScript,
  portable Go, freestanding C, and Rust from the same accepted program. The C
  source builds as a native executable, a linked no-WASI WebAssembly module,
  and linked ATmega328P firmware. The Rust source builds as a native executable
  with `rustc` and no Cargo packages.
- A deterministic target-step message carries the exact program, ISA, role,
  target, and program-counter identities, decoded state, and local execution
  limits. Generated Go, native C, and native Rust run as separately built
  processes, JavaScript runs in a browser, no-WASI WebAssembly runs from a
  preassembled CAS module, and ATmega328P machine code runs under an AVR
  emulator. Malformed
  messages, wrong-role counters, reducer traps, local limits, and missing
  launcher tools fail explicitly.
- Target artifacts and their build receipts record the complete program, ISA,
  role, compiler, backend, target, source map, conformance-vector,
  generated-source, and artifact CIDs. Loading an artifact regenerates and
  verifies its exact compiler output.
- The active WebAssembly backend emits canonical WAT directly from the typed
  role or service plan. A pinned build-only WABT image assembles it, then a
  second artifact and receipt bind the source artifact, source receipt, WAT,
  assembler, ABI, raw module, and conformance CIDs. Runtime nodes instantiate
  that CAS module without WABT, Clang, or `wasm-ld`. The C-to-WebAssembly path
  remains an explicit compatibility backend rather than the assigned path.
- The append-only exporter retains those generated sources under their build
  receipt CIDs. Repeat runs verify existing files and stop on any difference;
  they neither overwrite nor remove published generated code.
- Every activation of the restarted six-role workflow invokes its assigned
  generated implementation: browser JavaScript for buyer, generated Go for
  accounting, no-WASI WebAssembly for manufacturing, ATmega328P firmware for
  inspection, native Rust for carrier A, and native C for carrier B. The test
  has no reference or in-process target fallback. A separate-store reference
  run produces the same ordered states, continuations, transitions,
  signatures, outgoing messages, accepted local heads, and final state.
- Target reducers have no filesystem, network, clock, randomness, signing, or
  outside-action interface. Their host adapter retains those responsibilities
  and records each activation's local limits; fuel is not a shared price.
- Autonomous nodes use a separate `gridasm/module-v1` source form and
  `grid-node-artifact/v1` object. Their peer frame, primitive boundary, source
  map, and build receipt have independent protocol CIDs, so a complete node
  runtime does not silently widen the reducer-only `target-step-v0` contract.
- A pinned container test builds the Go test driver separately, then runs only
  the compiled driver and `rustc` in a Rust image with networking disabled. It
  generates, compiles, and executes carrier A's Rust reducer, including resume
  and explicit failure cases, without relying on host Rust tools.
- The containerized generated-reducer conformance test starts six role
  containers. Each
  container runs the role-bound agent daemon and one assigned generated target:
  browser JavaScript, Go, WebAssembly, AVR under SimAVR, Rust, or native C. The
  host routes every message, issues capabilities, supplies simulated
  outside-service replies, and advances the activation clock during the
  generated run, but does not execute role logic. Per-container call evidence
  proves that all six generated reducers ran and matched the reference history;
  it does not prove autonomous node coordination or service execution.

The repeatable command, complete conformance checklist, and boundaries between
this test and other tests are in
[`generated-target-container-test.md`](generated-target-container-test.md).

- A second pinned container test is autonomous-node acceptance rather than
  reducer conformance. It starts six role nodes and five service nodes, each
  with a private store, Ed25519 key, checked configuration, and generated
  executable.
- The current complete-node emitter generates Go from the maintained libgrid
  Gridasm module. Six role targets are compiled separately from the application
  Gridasm, and five service targets are compiled separately from service
  Gridasm. The heterogeneous-reducer assignment executes JavaScript, Go,
  native C, direct-WAT no-WASI WebAssembly, AVR firmware, and native Rust
  without treating any of those generated files as an independent source of
  semantics.
- Once the buyer sends the initial peer frame, the host does not route
  workflow messages, issue capabilities, fabricate service replies, copy
  state, or choose transitions. Nodes exchange signed frames directly, persist
  inboxes and outboxes, grant and redeem capability promises, invoke services,
  and retry delivery.
- Every role is killed after durably queuing an outgoing message. Every service
  is killed after durably recording an outside-action result but before
  replying. The same executables restart against the same private stores and
  finish without repeating an outside action.
- After completion and durable queue quiescence, a separate verifier container
  reads the fixture through a read-only mount. It verifies artifact, receipt,
  executable, implementation, and source-map CIDs; target assignments; all
  eleven restart markers; all six accepted heads; empty queues; final state;
  and exact service-ledger counts.

The repeatable commands and complete boundary statement are in
[`autonomous-container-test.md`](autonomous-container-test.md). This test is
named autonomous Go nodes with heterogeneous reducers: the role and service
reducers vary, while the complete node control plane is generated Go.

### Autonomous heterogeneous-agent acceptance

An autonomous heterogeneous-agent workflow requires both properties in one
run. After launch, the host may observe and disrupt nodes but may not route
workflow messages, invoke services, choose transitions, or copy state. Each
complete node must compile its application or service logic and `libgrid`
runtime for the node's declared JavaScript, Go, C, WebAssembly, AVR, Rust, or
other target. A foreign-language reducer behind a Go node does not satisfy this
claim.

The version 2 complete-node compiler and one-run acceptance test now prove the
combined boundary for two targets: static Linux amd64 and WASI Preview 1. The
test alternates those targets across six roles and five services. Every node's
role or service logic and `libgrid` runtime are compiled for its declared
target; the host only builds, launches, observes, disrupts, and stops nodes.
All eleven nodes recover in the same run, finish the workflow, drain their
queues, and pass a separate read-only verifier.

This is not yet a claim about complete JavaScript, C, Rust, AVR, browser, or
device nodes. The exact target matrix, primitive-host boundary, procedure,
retained evidence, and WASI durability limitation are in
[`autonomous-heterogeneous-agent-test.md`](autonomous-heterogeneous-agent-test.md).

### Grid-native WASM message boundary

The `target-step-v1` and `grid-primitive-v3` prototype now separates
application WebAssembly, Grid-kernel WebAssembly, and the native host with
CID-versioned canonical Grid messages. Both module kinds have no imports. A
kernel module selects an application-module CID and emits only generic
primitive requests; the native wazero host loads checked module blocks from
disk CAS and knows no role, workflow, promise, or continuation semantics.

Build receipts and source maps bind source, WAT, pinned assembler, raw module,
ABI, compiler, target, conformance vectors, and mapped messages. Execution
receipts bind the selected kernel and application modules, request and
response, engine, lifecycle counts, and copied bytes. Every module instance is
destroyed between message turns. The focused restart test resumes from a
durable suspension message with no live instance and does not repeat its
accepted outside action.

The optional WIT view contains one byte-list function and no resources,
futures, streams, capabilities, state, or continuations. Pinned Component
tooling packages and executes the generated Canonical ABI shim and proves exact
request/response bytes. WIT and the resulting Component remain derived views;
Grid-CBOR messages and the core module CID remain authoritative.

The existing autonomous eleven-node order run also exercises this boundary.
All six role reducers use Grid-kernel and application modules under wazero;
the five service implementations remain unchanged. All eleven containers are
forcibly restarted, finish by direct node communication, and pass the same
read-only outside-action and durability checks plus execution-receipt checks.
This is a Linux/amd64 generated-Go-node and wazero result, not evidence for a
new set of complete heterogeneous hosts.

The current application compiler is deliberately trace-specialized: it turns
the exact target-step pairs exercised for that checked run into finite mapping
modules. It proves the ABI, CAS, selection, lifecycle, and restart boundaries,
but does not yet prove general Gridasm-to-WASM lowering. The complete procedure
and proof boundary are in
[`grid-native-wasm-test.md`](grid-native-wasm-test.md).

The direct WebAssembly path has a build boundary of its own. The role or
service compiler emits deterministic `.wat`; pinned `wat2wasm` 1.0.32
assembles it; the raw bytes become a CAS block; and a module artifact names the
source artifact, target, ABI, and module. Its build receipt additionally names
the source receipt, WAT, assembler, and conformance vectors. Autonomous nodes
name the module artifact and load its bytes directly. The acceptance runtime
image is checked not to contain `wat2wasm`, `clang`, or `wasm-ld`. The older
freestanding-C-to-WebAssembly path remains available for compatibility tests
and the explicit `wasm32-c` command selection, but it is not assigned to the
manufacturer or factory.

### Embedded build inputs

Compiler output now carries an ordered `build-inputs` chain in its own bytes.
Each step names the sorted unique CIDs of the direct sources for that step and
the CID of the compiler that produced the next output. Later compilers retain
the known earlier steps and append their own step.

The representation follows the output format:

- generated JavaScript, C, Go, Rust, and WAT use a trailing language comment;
- WebAssembly binaries use the `grid.build-inputs` custom section;
- native executables use a deterministic length-delimited trailer; and
- a packaged Gridasm image uses a typed second root in its CARv2 file while the
  program descriptor remains the first root.

`ExtractBuildInputs` receives artifact bytes and nothing else. It validates and
returns the embedded record without fetching the named blocks, resolving a
CAS, or rehashing external content. This mechanism neither creates nor consumes
a build receipt, and ordinary loading or execution of older artifacts remains
independent of it. Availability or independent verification of a named source
or compiler block is separate future work unless a caller explicitly performs
it.

### Unresolved Decisions

- Whether production opcode artifacts use typed CBOR AST, Grid bytecode,
  Grid-native core WebAssembly, or more than one representation. The
  target-step-v1 experiment establishes one viable restricted-WebAssembly
  boundary but does not yet supply general Gridasm lowering.
- Production schemas and pCIDs beyond the deliberately narrow v0 reference
  profile.
- Whether a language environment uses an existing identifier role or a new
  protocol-defined one.
- How grammar fragments compose and how conflicts are diagnosed.
- Production label/control-table representation beyond the implemented v2
  sorted label-to-instruction-CID table.
- Whether a later ISA retains v2 opcode artifacts that name runnable portable
  microcode or adopts another equally exact executable representation.
- Capability delegation, attenuation, revocation, confidentiality, and
  distributed budget accounting.
- Cross-agent fork, join, disagreement, and reconciliation protocols.
- The relationship between caller-selected run nonces, authored launch
  requests, and application-level idempotency.
- How much pure-step evidence a batched execution receipt must retain.
- Runtime discovery, scheduling, competing execution promises, pricing,
  privacy, and attestation protocols.
- Bootstrap requirements for the smallest trusted loader and VM.

## Executable Qualification Path

The reference implementation now covers the first machine and durability
slice:

1. Frozen v0 and v1 kernels provide deterministic CBOR objects, executable
   opcode modules, state, branches, calls, suspension, and bounded execution.
2. The v2 ISA gives the compiler and runtime one exact executable semantic
   target while leaving application message meanings and live authority
   outside it.
3. The order program exercises one long-running control graph across six
   autonomous roles, explicit handoffs, side-effect requests, failure and
   unknown statuses, compensation, and settlement.
4. Independent OS processes resume from isolated disk stores and verified
   CARv2 closures. Each accepted activation produces a signed local transition
   with explicit limits.
5. Deterministic target compilation derives role-restricted JavaScript,
   portable Go, freestanding C, Rust, and WebAssembly Text while retaining the
   same complete-program and ISA identities. Native C, native Rust, and
   generated Go run as child processes, JavaScript runs in a browser, no-WASI
   WebAssembly runs from preassembled CAS bytes, and ATmega328P firmware runs
   under an emulator. The complete host-driven heterogeneous-reducer workflow
   has the exact accepted history of the reference executor.
6. Tests pin the target-step wire format, canonical assembly, exact identities,
   failure classifications, capability scope, duplicate suppression, and exact
   closure behavior.
7. The eleven-node acceptance test runs the same shared workflow using only
   direct node-to-node messages after launch. Forced crashes prove durable role
   queues and idempotent service ledgers; read-only verification proves the
   checked artifacts, restarts, final state, and absence of pending delivery.
8. The Grid-native WASM variant routes all six role decisions through separate
   no-import application and kernel modules loaded from CAS by CID, destroys
   every instance between turns, survives the same eleven forced restarts, and
   retains exact core, optional Component, build, execution, and benchmark
   evidence.

The remaining qualification path is:

1. Generalize the experimental service ledger into a protocol for side-effect
   attempts, committed results, replies, and reconciliation of unknown results.
2. Execute every conformance vector in every applicable independently
   implemented target runtime; the complete application workflow now runs in
   all assigned targets, but the full vector-by-target matrix remains open.
3. Add bearer-promise redemption, attenuation, revocation, retention, privacy,
   and succession protocols without changing the ISA boundary.
4. Compare typed AST, compact bytecode, and restricted WebAssembly only after
   they can satisfy the same exact vectors.

This experiment does not select a production application language, scheduler,
price system, or deployment architecture. It establishes the machine contract
those replaceable layers must preserve.
