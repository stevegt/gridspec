# Experimental Durable Grid Runtime

Status: experimental working model; non-normative.

This document synthesizes the language and runtime discussion of October 24
and 25, 2026. It describes a possible runtime for programs that execute at
machine, human, and organizational timescales across machines controlled by
autonomous people and organizations.

The companion [machine.md](machine.md) concentrates on content-addressed
language environments, portable program images, deterministic execution, and
the experimental v0 and v1 semantic kernels. This document begins with that
substrate and asks what it means for an application to remain alive for days,
months, or years while its executors, resource providers, and cooperating
organizations change.

No source language, distributed acceptance protocol, currency, trust policy,
or production machine representation is selected here. The document states a
working synthesis strongly enough to guide experiments while marking the
remaining protocol choices explicitly.

Here, the **Grid virtual machine** means the whole decentralized computer, not
a daemon installed on every participating host. Its CPU, storage, network,
side-effect controllers, owners, and trust relationships are non-uniform. A
particular host may run a reference ISA interpreter, generated JavaScript,
WebAssembly, native code, firmware, or a narrow adapter for services supplied
elsewhere. These are replaceable implementations of parts of the Grid ISA.

## Foundational Statement

> A Grid run is a durable, migratable cooperative process composed of
> causally connected, agent-local timelines. Each agent controls its own
> promises, decisions, state, accounts, and accepted timeline head.
> Replaceable executors may advance those timelines only through explicit
> delegation. Cross-agent progress occurs through signed promises, requests,
> observations, assessments, redemptions, and settlements.

A Grid run is not an operating-system process. It is not identified with one
server, address space, scheduler, database row, legal entity, or supposedly
omniscient observer. At human speed, a program spends nearly all its lifetime
waiting:

~~~text
execute briefly
    -> commit a durable local transition
    -> await a person, organization, timer, payment, or physical process
    -> consume no executor resources for days or months
    -> resume briefly on an eligible and authorized machine
~~~

The executor is temporary. The durable run instance is the retained program,
state, continuation, causal evidence, and locally accepted transition history.

In a decentralized setting there is no single universally accepted run
instance. A coordinator, buyer, manufacturer, carrier, and payment provider may
each maintain a local history. The apparent global run is a projection over
those histories from one observer's policy and available evidence.

## Complete Synthesis

~~~text
content-addressed language environment
        +
domain-specific source
        |
        v
deterministic compiler
        -> typed source-oriented IR
        -> portable Grid program image

portable Grid program image
        -> exact Grid ISA descriptor
        -> predecessor-linked instruction messages
        -> CID-valued program counters
        -> control table and static data
        -> imported opcode artifacts and side-effect message protocols

durable run
        -> exact program descriptor
        -> agent-local accepted transition head
        -> immutable state root
        -> serialized continuation
        -> pending requests and retained evidence
        -> explicit local execution limits

cross-agent cooperation
        -> voluntary promises and acceptance promises
        -> transferable bearer promises
        -> local redemption into narrow capabilities
        -> requests, attempts, claims, and observations
        -> subjective assessments and trust updates
        -> local accounting and settlement

execution
        -> role-bound agent or its chosen delegated executor
        -> caller-selected provider promise and role binding
        -> bounded deterministic reduction
        -> capability-mediated effect handling
        -> signed transition naming the applied limits
        -> agent-local validation and acceptance

durability
        -> retained CAS closure
        -> storage and retrieval promises
        -> explicit program and promise-bundle upgrades
        -> organizational identity and succession
~~~

This is closer to a durable, content-addressed, extensible processor for
cooperative processes than to a conventional compiler targeting one operating
system process.

The model follows the infrastructure-as-one-virtual-machine mindset of
*Bootstrapping an Infrastructure* (1998) and the ordered, repeatable change
model of *Why Order Matters* (2002), extended to autonomous owners that do not
share an administrator or a universal state head. Program builds, local
transitions, deployment changes, and amendments retain explicit causal links;
replacing an implementation never rewrites accepted history.

## October 25, 2026 Design Record

This section records the complete next-day refinement of the model. It is
deliberately more concrete than the surrounding synthesis: it distinguishes
what the experimental implementation now proves from what a distributed
application runtime still needs, and it preserves the reasoning behind the
assembly, storage, packaging, portability, and application boundaries.

### Implemented Assembler Baseline

The experimental v1 machine profile now has enough deterministic, portable
microcode to run a Grid assembler as an ordinary Grid program. The assembler
uses immutable lists, call frames, text and byte operations, canonical JSON
and CBOR operations, CID parsing and construction, Grid-envelope construction,
and bounded execution. It has no privileged `parse-gridasm`, `assemble`, host
call, or external-effect opcode.

The implemented path is:

~~~text
checked-in canonical Grid assembly
    -> seed parser and low-level assembler
    -> v1 assembler program image
    -> normal Grid machine execution
    -> detached AssemblyResult
    -> isolated closure validation
    -> optional CAS materialization
    -> optional CARv2 transport
~~~

The seed implementation remains necessary to establish the first executable
assembler image. After that seed step, the Grid assembler can assemble
canonical v0 source, canonical v1 source, and its own exact source. The
qualification fixed point is identity of the descriptor, member CIDs,
generated CID-to-bytes map, and required dependency set, not merely similar
observable behavior:

~~~text
GridAssembler(canonical-v0-source) == SeedAssembler(canonical-v0-source)
GridAssembler(canonical-v1-source) == SeedAssembler(canonical-v1-source)
GridAssembler(source(GridAssembler)) == GridAssembler
~~~

The result passed the ordinary test suite, race instrumentation, static
analysis, formatting checks, and the repository's specification validator.
The implementation also preserves the frozen v0 identities while adding the
parallel v1 family. The repository's Go toolchain minimum is currently 1.25.7.

### The Assembler's Maintained Source

An early implementation generated the assembler's Grid instructions from a Go
builder and then described the result as though the assembler were written in
Grid assembly. That was not an adequate source-of-truth claim. A generated
representation can be self-reproducing while its maintained authority remains
somewhere else.

The corrected arrangement makes
[`grid-assembler-v1.gridasm`](grid-assembler-v1.gridasm) the maintained source.
The bootstrap code embeds those exact checked-in bytes, verifies their pinned
source identity, assembles them once through the seed path, and verifies the
pinned descriptor identity. The former Go instruction builder is gone.

This makes the fixed point meaningful:

- the source humans and language tools inspect is the source the bootstrap
  consumes;
- canonical self-assembly starts from that file, not from a hidden Go program;
- a source change necessarily changes the pinned source identity and normally
  the program descriptor; and
- the bootstrap discrepancy is visible rather than disguised as
  self-hosting.

The first proof deliberately accepts canonical assembly rather than every
authored convenience. Comments, flexible whitespace, shorthand labels, and
arbitrary local aliases remain front-end concerns. They need not become
privileged machine operations merely to claim a larger bootstrap.

### Assembly Syntax And Names

The discussion settled several small syntax choices because low-level source
is read and generated often enough that small irregularities accumulate.

CID values use the same parenthesized typed-value form as the other scalar
values:

~~~asm
cid("baf...")
text("example")
i64(42)
bool(true)
~~~

The rejected `cid"baf..."` form was compact and made a CID look like a tagged
literal, but it was an isolated grammatical special case. `cid("...")` costs
two characters yet is more regular for readers, parsers, formatters, and LLM
generation. Mixing the two models was worse than either consistent choice.

Import declarations put the short local symbol before the long CID:

~~~asm
.import constant = cid("<opcode-module-CID>")
~~~

There is no useful `opcode` keyword in that declaration. The directive already
defines the relationship, and putting the alias first keeps readable names
aligned instead of hiding them after base-encoded content.

Canonical disassembly uses each imported module's declared opcode name, such
as `constant`, `global-get`, or `grid-envelope`, rather than opaque generated
names such as `op0`. The alias is presentation; the module CID remains the
executable identity.

The implementation briefly considered suffixing duplicate declared names with
`.2`, `.3`, and so on. The actual v0 and v1 opcode sets contained no such
duplicates, and silently inventing aliases would conceal a bad executable
interface. A loaded descriptor now rejects duplicate declared opcode names.
Authored local aliases must also be unique, but need not equal the canonical
declared names.

### Exact Assembler Output

The assembler does not produce Go, an operating-system executable, or a flat
native bytecode file. It produces a portable content-addressed program image:

~~~text
program descriptor CID                 executable root
    |
    +-- predecessor-linked instruction-event blocks
    +-- CID-valued entry point
    +-- control and label table
    +-- exact machine-profile CID
    +-- language-environment CID
    +-- static-data CID
    +-- imported opcode-module CIDs
    +-- declared capability CIDs
~~~

Each instruction event carries its predecessor CID, executable opcode-module
CID, and typed operands. Canonical bytes determine each event CID. The program
counter is an instruction CID, not an integer offset. The descriptor CID is
the program's executable identity.

There are two useful host interfaces:

- direct assembly writes generated blocks into a caller-supplied `Store` and
  returns an `Image` containing the important CIDs; and
- self-hosted assembly returns a detached `AssemblyResult` before publication.

`AssemblyResult` separates three concerns:

| Field | Meaning |
| --- | --- |
| `Image` | Descriptor, head, entry, control table, and ordered event CIDs |
| `Blocks` | Newly generated event, control-table, and descriptor bytes |
| `Required` | Pre-existing protocols, environment, static data, modules, and declared capability blocks |

Generated blocks and required CIDs are sorted, unique, and disjoint. Every
generated block is rehashed. Validation constructs a fresh store containing
exactly the reported generated and required sets, loads the descriptor there,
and rejects both omitted and unrelated closure members. `Materialize` publishes
generated blocks only after that isolated proof succeeds.

That exactness matters to compiler trust. Validation against the caller's
entire store could accidentally succeed because an undeclared dependency was
already present. An exact detached result can be compared, signed, packaged,
or rejected before it mutates the destination store.

### What A Store Contains

The in-memory reference store is only this abstraction:

~~~text
CID -> exact bytes
~~~

It has no built-in distinction between source, code, data, protocol, or
evidence. During bootstrap, assembly, and execution it may contain:

- raw protocol Markdown;
- canonical Grid-CBOR opcode modules;
- instruction events, control tables, and descriptors;
- DAG-CBOR static values;
- machine state, budgets, and continuations; and
- effect requests, observations, and receipts.

It normally does not contain Go source, a Go binary, architecture-specific
machine code, or the original assembly source. Assembly source arrives as an
input byte string. The checked-in assembler source is embedded and hash
checked, but the assembler does not automatically install that source as a CAS
object.

The imported CIDs in the assembly file are addresses, not inline blocks. The
current bootstrap deterministically reconstructs their protocol, static-data,
and opcode-module bytes in a caller-supplied store. Tests and examples usually
use a volatile in-memory store, so those blocks disappear with the process
unless they are exported. The checkout does not yet contain a persistent
directory of all such blocks or a checked-in bootstrap archive.

Calling the result bytecode is approximately right but incomplete. The current
machine code is a graph of canonical structured CBOR and Grid messages whose
opcode modules contain typed microcode ASTs. It is not one linear byte stream.
The choice among this representation, a compact custom bytecode, restricted
WebAssembly, or another portable form remains open.

### Portability And Multi-Node Execution

The assembly language does not assign instructions to machines. Instead, it
makes executable meaning and suspended state location-independent:

- program counters are CIDs;
- program images, modules, inputs, state, and continuations are CID-addressed;
- a continuation names the exact closure needed to resume;
- a compatible executor can fetch and verify missing blocks;
- execution occurs for a bounded quantum; and
- the executor publishes a candidate next state or continuation with retained
  evidence.

Moving execution therefore means making a continuation closure available to a
new eligible executor, not copying an operating-system process image, memory
address space, stack, or file descriptor table.

This is the intended distributed model, not a claim that transport is part of
the machine. The reference package now implements bounded execution, immutable
states and continuations, detached signatures, agent-local transition
acceptance, an immutable disk store, and verified CARv2 delivery between
restarted local processes. It does not yet implement socket transport,
discovery, durable network inboxes, scheduling, pricing, privacy negotiation,
or distributed accounting. Content-addressed mobility makes those protocols
possible; it does not replace them.

The assembler also does not target x86, ARM, an operating system, or a native
ABI. Version 2 targets an exact Grid ISA descriptor CID. The same program bytes
and CIDs should mean the same thing on any hardware with a conforming VM.

A node may interpret, JIT-compile, or ahead-of-time compile portable opcode
modules. A native cache should be keyed by at least:

~~~text
portable opcode-module CID
Grid ISA descriptor CID
compiler or JIT CID
target architecture and operating-system profile
~~~

Such a native artifact is a disposable implementation cache. It is not the
authoritative opcode identity. This preserves mobile execution while allowing
hardware-specific optimization.

### CARv2 As An Executable Container

CARv2 is a strong container for storing or transmitting a complete assembled
program, provided the semantic boundary remains clear. The descriptor and its
exact closure define the executable. CARv2 supplies containment, indexing,
integrity transport, and random access; it does not itself define entry points,
instructions, linking, permissions, or an ABI.

The useful ELF analogy is:

| ELF concept | Grid analogue |
| --- | --- |
| ELF file | Complete one-root program CARv2 |
| ELF header | Program descriptor |
| Machine or ABI field | Grid ISA descriptor CID |
| Entry address | Entry instruction CID |
| Loadable sections | Events, static data, and control table |
| Linked libraries | Exact opcode-module CIDs |
| Executable identity | Descriptor CID |
| File integrity | CID verification for every block |
| Code signature | Signed event or promise naming the descriptor |
| Process state | Separate run-state and continuation closure |

Operationally, a complete program CAR resembles a statically linked ELF.
Structurally, it is closer to an indexed executable archive or an image-layer
container. Two CAR files with different block order or incidental container
layout can represent the same executable when they have the same root and
exact CID-to-bytes set. The descriptor CID, not the container file hash, is the
program identity.

The implemented writer already derives a one-root CARv2 from a validated
`AssemblyResult`. Verification compares semantic meaning: the root and exact
complete block set must match. Import verifies the CAR version and index,
rehashes every block, proves the closure contains neither missing nor extra
blocks, loads the descriptor in a fresh store, and only then copies blocks to
the destination. The writer uses a caller-owned, exclusively created private
path and does not silently publish, replace, or delete it.

A formal executable-CAR profile should require:

- exactly one root;
- a root that decodes as a valid program descriptor;
- the exact complete descriptor closure and no unrelated blocks;
- a supported exact Grid ISA;
- valid whole CIDs, block hashes, and embedded CARv2 index;
- only static descriptions of required capability classes; and
- no live bearer capabilities, private keys, secrets, or run-private state.

Authorship and adoption remain separate. A signed event, promise, or commit may
name the descriptor CID and relevant source or compiler identities. It should
not be confused with bytes embedded in the transport container.

Different lifecycle artifacts should remain distinct:

~~~text
program CAR       = immutable executable closure
continuation CAR  = portable suspended-run checkpoint
source CAR        = source closure and build provenance
~~~

A full program CAR is useful for installation, cold start, archival, audit, or
air-gapped transfer. Routine migration between peers should usually exchange a
descriptor or continuation root and fetch only blocks the receiver lacks.
Repeatedly shipping the entire program container would discard most of the
benefit of content addressing.

### One Workflow, Not One Program Per Authority

The application rewrite thought experiment initially made an incorrect
inference: because outside organizations and resource controllers are
autonomous, each role should compile into a separate authoritative program.
That confuses authority separation with program separation.

The corrected rule is:

> One workflow compiles into one long-running program. Autonomous participants
> remain separate at promise, capability, signature, acceptance, and effect
> boundaries.

One run may cover the entire path from receiving an order through accounting,
manufacturing, inspection, human approval, carrier service, printing, and
completion. The descriptor remains unchanged. Each wait serializes a durable
continuation, and any eligible node may execute a later bounded segment.

The program cannot assert that another party acted. It can construct a
capability-mediated request and suspend. An autonomous controller may return
evidence of success, rejection, denial, unavailability, or uncertainty. The
same workflow resumes from that evidence and follows its declared retry,
reconciliation, compensation, or failure branch.

Likewise, a transition that needs a participant's signature does not carry the
participant's private key. It can be routed to a controller holding an
appropriate signing capability. That controller applies local policy and
either produces signed evidence or refuses.

One logical run still need not have a universally accepted head. A coordinator
may select its own accepted head while referencing evidence produced by other
participants; particular transitions may require named or multiple
acceptances; and independent observers may retain different accepted heads or
forks. Those are run-governance rules. They do not require the primary
workflow to fragment into unrelated source programs.

Compilers may derive role-specific validators, private keepers, deployment
fragments, or restricted views for confidentiality and local adoption. These
are projections of the authoritative workflow unless an adopter explicitly
promotes one to an independent program.

### Application And Native-Controller Boundary

The thought experiment considered replacing a substantial existing workflow
system with either raw Grid assembly or a domain language that lowers to Grid
assembly. A line-for-line rewrite in raw assembly would be the wrong goal.
Grid assembly is the portable machine boundary, not the preferred language for
business rules.

A higher-level DSL is a good home for logic whose meaning should be durable,
portable, testable, and authoritative:

- workflow states and transitions;
- message validation and classification;
- domain records, tagged results, and invariants;
- promise and acceptance protocols;
- retry, reconciliation, compensation, and timeout policy;
- capability requirements;
- participant and signature requirements; and
- rules for accepting evidence and selecting successor transitions.

Host integration remains in narrow native controllers:

- filesystems, atomic installation, and durable block storage;
- networking, TLS, WebSockets, and peer transport;
- private-key custody and signature devices;
- operating-system process supervision and signals;
- accounting-system adapters;
- carrier or other third-party HTTP APIs;
- printing and other physical-device protocols; and
- interactive terminal or graphical rendering.

Those controllers do not disappear. They become explicit implementations of
side-effect request and reply protocols. The portable program constructs
messages, suspends, and reasons over retained evidence. A controller holds the
local authority and performs or declines the side effect.

### Runtime Work Needed For Domain Programs

The exact-ISA and local-process milestones are not yet a complete application
platform. Remaining work includes:

1. Records, tagged unions, option and result types, and safe domain values for
   quantities such as money and time.
2. Defined durable-workflow conventions or operations for await, timers,
   cancellation, spawn, join, selection, compensation, and reconciliation.
3. A versioned native-controller ABI for storage, signing, networking, user
   decisions, remote services, and physical devices.
4. Durable network inboxes, acknowledgements, retry policy, delayed delivery,
   scheduling, and duplicate suppression around the existing messages.
5. Separate attempt and reconciliation records for side effects whose outside
   result can remain unknown after a crash.
6. Bearer-promise redemption, attenuation, withdrawal, and revocation.
7. Source maps, diagnostics, side-effect declaration checking, compiler
   conformance, and deterministic lowering from an application DSL.
8. Explicit program upgrades and state-migration rules for runs that outlive
   a particular program version.
9. Retention, privacy, pricing, accounting, and succession protocols suitable
   for execution across organizational boundaries.

### Migration Strategy

A practical migration should build evidence incrementally rather than attempt
a wholesale rewrite:

1. Treat complete executable CARv2 artifacts as the installable form of the
   current assembler output.
2. Define a small promise-oriented workflow DSL and compile it to the exact
   Grid ISA.
3. Port one pure function or state-reconstruction slice and compare it with the
   existing implementation on retained fixtures.
4. Port one complete workflow segment using fabricated controllers for every
   effect.
5. Run the old and new implementations in shadow mode on the same accepted
   inputs; compare requested transitions, output blocks and CIDs, evidence
   links, and failure classifications.
6. Move authoritative domain policy into the DSL a bounded area at a time
   while retaining proven native resource controllers.
7. Generate graphs, textual explanations, conformance vectors, and adapter
   skeletons from the typed source-oriented IR.
8. Attempt further compiler self-hosting only after the language, runtime, and
   controller contracts stabilize.

The resulting architectural target is:

~~~text
domain-specific workflow source
    -> deterministic compiler
    -> typed multi-role workflow IR
    -> canonical Grid assembly
    -> detached exact AssemblyResult
    -> content-addressed program image
    -> complete program CARv2 when transport is needed

program descriptor
    -> many durable run instances
    -> serialized continuations
    -> bounded execution on eligible nodes
    -> autonomous native controllers at effect boundaries
    -> signed evidence and local transition acceptance
~~~

This keeps the DSL specification as application source, the portable program
image as executable authority, CARv2 as derived transport, and native code as
the bootstrap, VM, controller layer, and optional optimization cache.

## October 27, 2026 Runtime Record

The next executable slice now exists. It resolves several questions left open
in the October 25 design record while deliberately stopping before network
services.

### Exact ISA And Assembly

The compiler target is called the Grid ISA. Its identity is the descriptor CID
of a portable coordinator program running on the frozen v1 kernel. The
coordinator's static-data root commits to the entire v2 protocol-document
family. A program descriptor names that ISA CID directly; there is no target
manifest or second machine-profile layer.

`gridasm/v2` adds `.isa`, data, role, side-effect message-protocol, required
capability-class, and application-opcode declarations. Opcode bodies use
standard frozen-kernel instructions; `ref(name)` resolves declared application
objects to CID operands. Linked disassembly and reassembly round-trip the exact
descriptor CID.

The checked-in order assembly is consumed during bootstrap and is the complete
maintained low-level program source. It declares all 28 application opcode
bodies and the top-level workflow. There is no independent Go workflow builder
or generated fallback. A clean-store test starts with no application blocks,
assembles the source using the standard ISA bootstrap, and reproduces the
unchanged pinned program CID.
The executable closure includes the ISA coordinator, its frozen-v1 closure,
every runnable opcode program, every instruction and control entry, every role
and side-effect protocol object, every capability-class block, and every
CID-valued opcode dependency, including terminal result blocks.

Each opcode artifact has a readable unique name but names a runnable portable
program. The runtime dispatches that program and interprets only its standard
`continue`, `request`, `handoff`, or `halt` result. Names and CIDs do not select
host-language behavior.

### One Long-Running Program

The checked implementation builds one order-fulfillment descriptor containing
all control logic for six roles:

~~~text
buyer
    -> accounting reservation
    -> manufacturing
    -> inspection and one possible rework
    -> quotes from carrier A and carrier B
    -> buyer-selected carrier
    -> delivery or delivery-status reconciliation
    -> accounting settlement or compensation
    -> buyer-visible final result
~~~

This is one logical program and one run context. It is not six separately
compiled services and not an omnipotent process with every participant's
credentials. A run maps each role CID to that participant's public-key CID.
The program crosses an organizational boundary by producing a canonical
handoff or side-effect request message and stopping the current activation.

Each participant remains autonomous. It chooses whether to accept an incoming
handoff, whether to run its role region, which competing service promise to
use, and whether to append the resulting signed transition to its own local
history. The program can describe the whole workflow without acquiring the
authority of every participant.

### Messages, Promises, And Limits

A side-effect protocol object binds one request-message pCID, one reply-message
pCID, and one required capability-class CID. A live capability token is a
controller's signed, subject-bound promise scoped to one run, one protocol,
and one clock interval. It is supplied at run time and is not embedded in the
program or continuation.

Execution limits are also explicit data. Each bounded activation applies a
content-addressed tuple of opcode, segment, state, input, and output ceilings;
the accepted signed transition names that exact object. An executor can
advertise those ceilings in a prior promise, and a caller can choose among
competing promises. The ceilings are local safety conditions, analogous to a
carrier's stated service terms. They do not imply a universally agreed price
per unit.

Requests, attempts, and results remain different facts. The current reply
status can be `success`, `refused`, `failed`, or `unknown`. The reference order
program responds to `unknown` delivery by asking the selected carrier for
status before deciding whether to settle. A later controller protocol still
needs separate attempt and reconciliation records for crash windows around a
physical side effect.

### Disk, CARv2, Processes, And Sockets

The local proof uses one immutable directory CAS and signing key per role.
Every activation starts in a new OS process, loads only retained blocks and its
local accepted-head pointer, executes one bounded role region, atomically
appends a signed transition, writes any outgoing message, and exits. The next
participant receives an exact one-root CARv2 closure and imports it only after
container and block verification.

The network proof runs the same role runner behind one generic
`grid-agent-daemon` executable. Each role gets a separate process or container,
directory store, signing key, durable inbox, and durable outbox. A socket
delivery contains routing metadata plus an exact bundle of the existing CAS
blocks. The delivery envelope and its SHA-256 queue ID are transport data; they
do not replace or alter the Grid program, run, message, continuation,
signature, capability, or transition objects inside it.

The durable delivery sequence is:

~~~text
sender writes pending outbox delivery
    -> receiver persists inbox delivery
    -> receiver verifies every block against its CID
    -> receiver executes and atomically advances its signed local head
    -> receiver persists the result closure and acknowledgement
    -> sender persists the acknowledgement and moves pending to sent
~~~

If a daemon dies after advancing its local head but before persisting its
acknowledgement, retrying the same delivery finds the already accepted input in
the signed predecessor chain. The daemon deterministically reconstructs the
result, including a post-acceptance handoff message when required, and returns
it without appending another transition. A crash after the remote
acknowledgement but before the sender records it similarly causes a harmless
duplicate retry.

The CAS is in the execution path, not an optional archive:

~~~text
v2 assembly source
    -> immutable program and ISA blocks
    -> exact descriptor CID
    -> run, state, continuation, and message blocks
    -> signed agent-local transition
    -> CARv2 projection when blocks cross a process boundary
~~~

This resembles a Dockerfile and immutable image layers in one precise sense:
later objects refer to earlier immutable content and reuse it by CID. CARv2 is
the transport container, analogous in part to an executable archive or image
export. It is not the program identity, ISA, or mutable run state.

### Proven And Not Yet Proven

The process scenario completes after a failed first inspection triggers
rework, carrier B wins a deterministic price comparison, delivery returns
`unknown`, carrier B's status reply confirms delivery, and accounting settles.
Tests also reject an unbound handoff signer, a runner using the wrong role, a
wrong or expired capability, an unsigned or mismatched side-effect request, a
replayed incoming message, a stale local-head update, a mixed ISA, undeclared
or duplicate application imports, resource exhaustion, and missing or extra
CAR members.

The proof now includes independent long-running daemons over TCP, durable
inboxes and outboxes, acknowledgements, retries, concurrent duplicates, late
reordered delivery, delayed delivery, temporary unavailability, and daemon
replacement. The complete scenario runs both as ordinary OS processes and as
six containers built from the same generic executable. It deliberately kills
the manufacturer after accepting a side-effect request but before replying;
the replacement reconstructs the accepted result and the outside action is
performed only once.

The proof does not yet include a production peer-discovery or encrypted
transport, separate request/attempt/observation records around a physical
side effect, cross-agent fork and join, or a second runtime implementation.
Those remain transport, semantics, and qualification milestones. They must
continue to reuse the same ISA CID, program descriptor, continuations,
messages, signatures, and capability objects without adding transport
semantics to the machine.

## Necessary Separations

Several superficially similar objects carry different authority and evidence.
Collapsing them would make replay, recovery, security, and accounting
ambiguous.

| Concept | Meaning |
| --- | --- |
| Program image | Immutable executable definition shared by many runs |
| Run | One logical application instance under one or more agents' local views |
| Transition candidate | A proposed machine advance that has not necessarily been accepted |
| Local accepted head | The transition an autonomous agent currently treats as its run frontier |
| Signature | Evidence of who authored bytes, not evidence that their assertion is true |
| Promise | One agent's declaration of intended behavior |
| Acceptance promise | One agent's willingness to use behavior offered by another |
| Request or imposition | A request that another autonomous agent act |
| Claim | An assertion that an attempt, result, or condition exists |
| Observation | Retained evidence concerning a request, claim, or outside event |
| Assessment | One agent's local judgment that evidence indicates kept, broken, denied, or uncertain behavior |
| Bearer token | A transferable signed promise redeemable under the issuer's stated terms |
| Capability | A resource controller's narrow promise to consider an operation for a subject under constraints |
| Budget | A bound on resource consumption; not necessarily money |
| Reservation | A local commitment to hold capacity, funds, or another resource |
| Receipt | A signed claim about computation, consumption, attempt, or observation |
| Settlement | An accounting transfer under a particular currency or exchange protocol |
| Trust | A local, typed expectation that an agent will keep a particular kind of promise |

A CID establishes the identity of exact bytes. It does not establish
availability, truth, authorization, safety, trustworthiness, payment, or
settlement.

## Language Pluralism

The runtime does not require every application to use one surface language.
Different domains may deserve different grammars, types, diagnostics, and
abstractions while sharing the same portable machine semantics.

The language environment named by a source prelude can define the grammar,
typed AST, import rules, static checks, effect vocabulary, capability rules,
canonical encodings, lowering rules, source maps, and conformance vectors.
Once that environment is selected, ordinary compilation is deterministic.
LLMs may help author languages, compilers, programs, tests, or migrations, but
their output remains candidate source until accepted and checked.

### Conventional Language Families

The discussion considered several useful surface models:

| Family | Primary advantage | Primary risk |
| --- | --- | --- |
| Imperative domain DSL | Familiar control and assignment syntax | Effects and durable suspension can appear deceptively ordinary |
| Transactional DSL | Makes state changes, requests, and yielded observations explicit | Can become verbose for pure local computation |
| Message-native language | Maps nearly one statement to one Grid message | Hides application intent behind low-level mechanics |
| Functional effect language | Exposes effects in types and supports pure reasoning | Requires a more sophisticated type system |
| Dataflow language | Makes dependencies and potential parallelism explicit | Complex graphs become difficult to read directly |
| S-expression language | Easy to parse, generate, transform, and canonicalize | Less approachable to many human readers |
| Structured AST source | Simple schema validation and LLM generation | Risks becoming verbose configuration rather than a language |

No one family needs to win globally. A language environment CID can select the
complete meaning of one source file without forcing all applications into that
syntax.

### Promise-Oriented Language Families

Promise Theory changes semantics, not merely punctuation. An autonomous agent
may promise only its own behavior. It cannot declare that another agent will
act, observe, pay, manufacture, ship, or accept.

The discussion explored:

- promise algebra with explicit offers, acceptances, conditions, and scope;
- role modules that separate a public promise bundle from private keeper logic;
- capability promises represented as signed, constrained protocol objects;
- event rules driven by observed kept, broken, denied, or uncertain outcomes;
- one workflow source with explicit role and authority boundaries;
- optional local validators or keepers derived from that workflow for privacy,
  deployment, or independent acceptance;
- promise protocols used as interface types;
- graph-rewrite rules over promises, requests, and observations;
- desired-state keepers that assess and converge local promises;
- resource valency and tenancy for capacity-limited services;
- superagents that expose boundary promises while hiding internal cooperation;
  and
- provider selection driven by an agent's own contextual trust assessments.

A promising working combination is:

~~~text
one authoritative workflow program
    + promise protocols as types
    + explicit capability-mediated effects
    + durable continuations and workflow state
    + signed evidence from autonomous participants
    + optional derived local projections
~~~

This remains a candidate, not a selected source language.

Arithmetic and local data transformation do not become clearer when described
as inter-agent promises. Promise concepts are most valuable at autonomy
boundaries: storage, execution, payment, physical work, human approval,
communication, confidentiality, and acceptance. A domain language can
therefore combine an ordinary deterministic expression language internally
with promise-aware protocols at its boundaries.

### One Workflow Program, Several Authorities

Authority separation does not require program separation. One long-running
program may describe an entire workflow, retain one program descriptor and one
logical run, and carry that run from initial request through human,
organizational, and physical activity to completion. Its continuations may
execute on different machines without changing the program's identity.

For example, one order-fulfillment run may advance through this complete
sequence:

~~~text
receive order
    -> request an accounting observation
    -> await continuation K1
    -> resume with signed accounting evidence
    -> request human approval
    -> await continuation K2
    -> resume with signed approval evidence
    -> request carrier service
    -> await continuation K3
    -> resume with carrier evidence or uncertainty
    -> request delivery or printing
    -> await continuation K4
    -> complete
~~~

The program descriptor remains the same throughout. The run retains its
workflow state, program counter, pending request, and continuation while no
machine is executing it. A replacement executor may resume the next bounded
transition after retrieving the exact closure and obtaining the required
delegation.

The program describes requests, accepted evidence, decisions, recovery, and
compensation. It does not thereby command an autonomous participant or claim
that an outside effect occurred. An effect request suspends the workflow. A
resource controller may answer with an observation of success, rejection,
denial, unavailability, or uncertainty. The same workflow program consumes
that retained evidence and follows the declared branch.

Likewise, reaching a transition that requires a particular signature does not
put the signer's private key in the program or grant the executor signing
authority. The continuation can be offered where an eligible signing
controller is available. That controller applies its own policy and decides
whether to use its capability. The program resumes only from the resulting
signed evidence or explicit refusal.

One logical run also need not imply one universally authoritative state. A
coordinator may control the accepted workflow head while other participants
control their own promises and evidence. A transition may instead require a
named participant's acceptance, several signatures, or another explicit
selection rule. Different observers may retain different accepted heads or
forks while still referring to the same program and run context. These are
run-acceptance rules, not reasons to divide the workflow source into one
program per participant.

A compiler may derive role-specific validators, private keepers, deployment
fragments, or views from the workflow when local policy or confidentiality
requires them. Such projections are derived artifacts of the one authoritative
workflow unless their adopters explicitly select them as independent programs.
They do not replace the complete source or silently create separate logical
runs.

The corresponding compilation and execution model is:

~~~text
one domain workflow source
    -> typed multi-role workflow IR
    -> one portable Grid program image
    -> many durable run instances
    -> continuations executed by eligible delegated nodes
    -> autonomous controllers at effect and acceptance boundaries
~~~

### Imports And Exact Identity

Source imports should bind local names to exact protocol, language, or module
identities:

~~~text
use storage = pcid"<storage-promise-protocol-CID>"
use label   = pcid"<shipping-label-protocol-CID>"
use money   = pcid"<currency-protocol-CID>"
~~~

The aliases are local conveniences. The exact imported identities enter the
source closure and resulting program image. An environment or import change
therefore produces a new program identity instead of silently changing old
source meaning.

## Two Compilation Representations

A language compiler should normally retain two distinct representations:

1. A typed, source-oriented IR retains domain types, promise roles, effects,
   source locations, invariants, and useful diagnostic names.
2. Portable Grid machine code contains the executable, content-addressed
   instructions shared by otherwise unrelated language compilers and runtimes.

Lowering directly into machine messages too early would discard information
needed to explain a failure as, for example, an unfulfilled manufacturing
condition rather than a generic suspended instruction.

The shared boundary is a semantic kernel: canonical values, program-image
framing, deterministic transition behavior, continuations, resource
accounting, effect requests, and accurately distinguished failures. It need not
be one shared compiler library.

## Grid Assembly v0

Before selecting higher-level DSLs, the machine needs a readable notation that
maps nearly one-to-one onto its immutable objects. The experimental package now
implements the versioned [`gridasm/v0`](gridasm.md) notation:

~~~asm
#!gridasm/v0

.profile     cid("<machine-profile-CID>")
.environment cid("<language-environment-CID>")
.static      cid("<static-data-CID>")
.entry       @0

.import push = cid("<constant-opcode-CID>")
.import add.i64 = cid("<add-opcode-CID>")
.import state.put = cid("<state-put-opcode-CID>")
.import effect.await = cid("<effect-opcode-CID>")

.text

.label text("main")
    push         i64(2)
    push         i64(3)
    add.i64
    state.put    text("sum")

    push         text("parcel-7")
    effect.await text("shipping.label")
~~~

Typed operands include null, booleans, signed 64-bit integers, text, bytes, and
CIDs. The local aliases do not become executable identities; their imported
module CIDs do. Canonical disassembly replaces authored aliases with each
opcode module's unique declared name and emits entry as an instruction ordinal.
The loader rejects a descriptor whose imported modules declare the same name.

### Exact Lowering

The assembler creates one predecessor-linked Grid message per instruction:

~~~text
I0 = grid([
    machine-instruction-pCID,
    null,
    push-opcode-CID,
    [["int64", 2]]
])

I1 = grid([
    machine-instruction-pCID,
    CID(I0),
    push-opcode-CID,
    [["int64", 3]]
])

I2 = grid([
    machine-instruction-pCID,
    CID(I1),
    add-i64-opcode-CID,
    []
])

...

I5 = grid([
    machine-instruction-pCID,
    CID(I4),
    effect-await-opcode-CID,
    [["text", "shipping.label"]]
])
~~~

I0 through I5 are assembler temporaries. Their canonical encodings determine
their CIDs. The executable program counter is an instruction CID:

~~~text
PC(main) = CID(I0)
head     = CID(I5)
~~~

There are no numeric addresses. Two instructions with the same opcode and
operands still have different identities when their predecessor ancestry
differs.

Forward branch labels are resolved after instruction construction through a
canonical control table:

~~~text
control = grid([
    control-table-pCID,
    machine-profile-pCID,
    [
        ["main", CID(I0)],
        ["taken", CID(I3)]
    ]
])
~~~

The final descriptor binds the profile, environment, selected instruction
ancestry, entry PC, static data, control table, imported modules, and declared
capability requirements:

~~~text
program = grid([
    program-descriptor-pCID,
    machine-profile-pCID,
    language-environment-CID,
    CID(I5),
    CID(I0),
    static-data-CID,
    control-table-CID,
    sorted(imported-opcode-module-CIDs),
    sorted(required-capability-CIDs)
])
~~~

CID(program) is the executable program identity.

### Program Image Versus Run Inputs

Assembly defines immutable program meaning:

~~~text
machine profile
language environment
instruction ancestry
entry and control table
static data
opcode modules
declared capability requirements
~~~

A particular run supplies dynamic context:

~~~text
agent-local accepted transition head
run context
transition context
current PC or continuation
state root
budget
capability promises
effect observations
~~~

These dynamic inputs do not belong in the assembly file. The same program image
may participate in many runs, and different agents may hold different local
views of one cooperation.

### Machine-Level Questions Exposed By Assembly

The assembly exercise exposes unresolved lower-level decisions:

- a target-manifest CID should bind the complete family of machine,
  instruction, state, execution, effect, and descriptor protocols;
- free-form effect names such as shipping.label should become imported
  effect/promise protocol CIDs;
- declared capability requirements need an exact connection to the
  instructions and effects that require them;
- halt, call, return, frames, locals, static loads, and indirect control remain
  undefined;
- source maps and debug names need a canonical but non-authoritative home; and
- production instructions might retain a uniform machine-instruction envelope
  or put the executable opcode pCID directly in slot zero.

The v0 reference kernel intentionally answers only enough of these questions
to exercise deterministic transitions, suspension, resumption, and conformance
vectors.

## Durable Programs At Human Speed

A traditional business application often implements a durable state machine
indirectly. Program position appears in status columns, queues, pending rows,
workflow tables, cron jobs, and operator procedures. Short-lived processes load
that distributed state, perform one tick, and write it back.

That approach is not false, but it leaves critical program semantics implicit.
Grid should make the program counter, continuation, state root, pending effects,
recovery evidence, and upgrade rules explicit machine objects.

Consider an order-fulfillment run:

~~~text
T0: launch fulfillment program P
    PC    = receive-order
    state = S0

T1: validate the order
    PC    = request-manufacturing
    state = S1

T2: construct manufacturing request R1
    result = Await(
        request      = R1,
        continuation = K1,
        state        = S2
    )

    ...all current executor machines stop...
    ...seventeen days pass...

A1: a manufacturer records an attempt
O1: completion evidence becomes available

T3: an eligible executor loads K1 and O1
    PC    = arrange-shipping
    state = S3

T4: construct shipping-label request R2
    result = Await(
        request      = R2,
        continuation = K2,
        state        = S4
    )

    ...three days pass...

O2: label evidence becomes available

T5: resume K2 with O2
    PC    = complete-order
    state = S5

T6: halt with the coordinator's completion result
~~~

The program is alive during the seventeen-day and three-day gaps even though
no instruction is executing. Every original host may be rebooted, retired, or
replaced during those gaps.

### Reachable Run Closure

From one agent's current accepted head, the retained closure must reach
everything that agent requires to validate and continue:

~~~text
local accepted run head
├── previous accepted transition
├── program descriptor
├── current PC or continuation
├── state root
├── pending request
├── attempts, observations, and assessments used locally
├── remaining budget
├── applicable capability and promise objects
└── protocol and opcode closure
~~~

A replacement executor can reconstruct work from an accepted head CID and the
blocks it is authorized and able to retrieve. No RAM image is authoritative.

Content addressing does not retain those blocks. Active run heads and pending
continuations must become roots for an applicable retention policy, and
storage providers must promise availability, replication, duration, and
retrieval behavior. A process whose closure has not been retained is
cryptographically identifiable but operationally unavailable.

### Logical Run States

Run states are conclusions derived from durable objects, not process states in
RAM. A useful vocabulary includes:

~~~text
Runnable
AwaitingProvider
AwaitingTrust
AwaitingPayment
AwaitingCapability
AwaitingObservation
AwaitingSettlement
AwaitingTimer
AwaitingBudget
UncertainEffect
Completed
Trapped
Cancelled
~~~

These names are not yet a wire protocol. They identify conditions a scheduler,
operator, or domain projection may derive.

A rebuildable scheduler index may answer which local runs are runnable, which
requests need attention, which timers have observations, and which
continuations have matching evidence. The index is disposable. It must be
reconstructible from retained timelines and objects.

### Bounded Activation

One executor activation can follow this protocol:

1. Identify a locally runnable or newly unblocked continuation.
2. Obtain a short-lived lease if the controlling agent uses one to reduce
   duplicate work.
3. Load the exact descriptor, PC, state, budget, and authorized input closure.
4. Execute one instruction or a bounded quantum of pure instructions.
5. Materialize the transition candidate and supporting receipt.
6. Submit the candidate to the agent controlling the relevant local timeline.
7. That agent validates and either accepts it, retains it as unselected
   evidence, or rejects it.
8. Release the lease or allow it to expire.

The lease improves efficiency but should not be necessary for deterministic
correctness. Two workers may compute valid candidates from the same local head.
Selection occurs through that agent's acceptance protocol, not through arrival
order or possession of the program bytes.

Immutable CAS is consequently insufficient by itself. Each agent that wants a
linear local frontier needs a signed or otherwise authorized, predecessor-linked
acceptance protocol with compare-and-append semantics or an explicitly defined
fork policy.

## No Universal Accepted Head

The phrase accepted run head always requires the question: accepted by whom?

Every autonomous agent controls only its own promises, private state,
assessments, accounts, and local timeline. A coordinator cannot advance a
manufacturer's history, a manufacturer cannot promise that an inspector will
approve its output, and an executor cannot grant itself authority over the
coordinator's run.

The histories may be causally linked:

~~~text
                    Fulfillment coordinator
                    C0 -> C1 -> C2 -> C3
                           |           ^
                           v           |
Manufacturer       M0 -> M1 -> M2 ----+
                       |
                       v
Inspector          I0 -> I1
                       |
                       v
Escrow             E0 -> E1 -> E2
                                   |
Carrier            L0 -> L1 -> L2-+
~~~

Each arrow within a row is a predecessor relationship accepted by that row's
controlling agent. Cross-row arrows are references to exact claims, promises,
requests, observations, or settlements produced elsewhere.

A coordinator may publish a convenient workflow view, but that is the
coordinator's projection. It is not a global mutable row. Another participant
may derive a different status without corrupting the coordinator's history.

### One Timeline, Several Projections

Within one agent's run, transition events should avoid duplicating equivalent
execution and state histories. One accepted transition can bind:

~~~text
previous transition CID
run-context CID
program descriptor CID
current PC
state-before CID
input or observation CIDs
budget-before CID
transition outcome
next PC or continuation CID
state-after CID
budget-after CID
effect evidence CIDs
executor receipt and provenance
~~~

Machine-state history, instruction history, effect history, budget accounting,
and executor provenance are projections over those transition events. They do
not require five competing authoritative timelines.

Across autonomous agents, however, there are necessarily several local
timelines because no participant may author another's acceptance. The global
cooperation is a causal graph over them, not one replicated mutable timeline.

## Continuations And Program Counters

The current instruction CID is the program counter. A durable continuation
captures only dynamic information not already supplied by its enclosing
accepted event:

~~~text
program descriptor CID
run-context CID
transition-context CID
resume PC or current PC
captured immutable state/environment CID
optional pending request CID
~~~

It needs no numeric sequence or host identifier. Its predecessor-linked
instruction ancestry and selected program descriptor supply program position.

A continuation identifies suspended work. It is not permission to execute,
proof that an effect happened, ownership of a run, or authority to append to an
agent's timeline.

### Run And Transition Context

The run-context CID identifies one dynamic run. Reusing an identical program
and initial state in a new run selects a new run context.

The transition-context CID identifies one attempted dynamic visit to an
instruction. It normally derives from the previous locally accepted transition
or the launch event for the first transition.

This distinction matters for effect identity:

- verification replay of one transition reuses its run and transition context;
- resuming its continuation preserves the intended pending request;
- a later loop iteration uses a new transition context even at the same
  instruction CID; and
- a fresh run uses a new run context even with identical ordinary inputs.

The effect-request CID can therefore serve as the reconciliation key for one
intended effect at one dynamic transition.

## Effects, Time, And Physical Reality

The deterministic machine never treats a request as proof that the outside
world changed. External activity follows an evidence sequence:

~~~text
request
    -> authorization or denial
    -> attempt
    -> observation | uncertainty
    -> local assessment
    -> reconciliation or compensation when required
~~~

The objects remain distinct:

- a request expresses desired outside behavior;
- authorization records a resource controller's local willingness to
  consider it;
- an attempt receipt claims that an agent crossed or tried to cross an effect
  boundary;
- an observation reports retained evidence;
- uncertainty honestly records that the result cannot yet be determined;
- an assessment applies one agent's policy to available evidence; and
- reconciliation decides how that agent proceeds.

### Two Semantic Planes

The reduction plane:

- evaluates portable code against explicit immutable inputs;
- consumes bounded machine fuel;
- produces values, state roots, continuations, traps, or effect requests;
- has no ambient filesystem, network, clock, randomness, process, device, or
  secret authority; and
- is reproducible from its complete input closure.

The effect plane:

- receives an immutable request;
- evaluates capabilities, payment, trust, and local policy;
- denies, delegates, attempts, or reconciles;
- records attempt evidence around the external boundary;
- records an observation or uncertainty afterward; and
- supplies retained evidence to a suspended continuation.

They may run in one process, but their semantic and authority boundary must
remain explicit.

### Timers

The deterministic plane does not read an ambient clock. A timer is an effect:

~~~text
request:
    observe time not before deadline

observation:
    named time authority reports deadline reached
~~~

Different agents may accept different time authorities or freshness policies.
The program can name which evidence satisfies its local continuation.

### Replay, Resume, And Fresh Execution

Verification replay recomputes deterministic transitions and compares their
outputs with retained transition evidence. Existing external observations are
inputs. Verification replay never buys another label, sends another payment,
or repeats manufacturing.

Resume continues an existing locally accepted run. Before attempting a pending
effect, it searches for retained attempts, observations, denials, and
uncertainty records tied to the same request CID. It reconciles that intended
effect rather than blindly issuing a new one.

Fresh execution creates a new run context. It may request new effects, but only
under current capabilities, payments, trust policy, and resource decisions.
Sharing program bytes does not share authority or effect identity.

Exactly-once interaction with a physical or third-party system cannot be
assumed when that system supplies neither idempotency nor readback. The runtime
must represent uncertainty honestly rather than converting missing evidence
into an assertion that nothing happened.

## Candidate Durable Machine Operations

Durable waiting need not create a separate long-running program format. It can
be an ordinary machine outcome produced by a suspension instruction.

Higher-level languages will likely need to compile into operations for:

- awaiting an effect, observation, promise state, or assessment;
- spawning a durable child run;
- joining one or more child runs;
- selecting among acceptable observations;
- creating and observing timers;
- cancelling or withdrawing a local run or child;
- checkpointing and migrating state between exact program versions; and
- halting with an explicit result.

Retries, deadlines, escalation, compensation, approval workflows, and sagas
can be domain constructs compiled from these mechanisms rather than dedicated
machine instructions for every business concept.

Only the narrow effect-suspension path exists in the current v0 reference
kernel. The remaining operations are requirements to test, not implemented
claims.

## Example: Fulfillment Across Autonomous Organizations

Consider a complex order involving:

~~~text
B  buyer
F  fulfillment coordinator
M  manufacturer
I  independent inspector
L  logistics carrier
E  escrow or payment agent
X  third-party Grid executor
S  storage provider
~~~

These are autonomous agents. They may be different companies, people, public
institutions, cooperatives, or delegated software agents. Their machines,
policies, legal obligations, books, keys, and trust assessments are not
controlled by one runtime administrator.

### Promise Bundle

The cooperation might begin with local promises such as:

~~~text
M -> F:
    offer manufacture(order, specification, deadline)
    conditional on funds-reserved

F -> M:
    accept manufacture(order, specification, deadline)

E -> M:
    offer pay(amount)
    conditional on accepted inspection evidence

M -> E:
    accept payment(amount)

I -> F and E:
    offer assessment of manufacturing completion

L -> F:
    offer ship(package, destination, service-level)
    conditional on payment reservation

F -> L:
    accept shipping service

F -> B:
    offer fulfillment behavior
    conditional on specifically named cooperating promises
~~~

F cannot promise that M will manufacture, I will approve, E will pay, or L will
ship. F can promise its own behavior conditional on evidence concerning those
agents.

### 1. Order And Local Acceptance

The buyer signs an order:

~~~text
O1 = order(
    buyer          = B,
    specification  = specification-CID,
    maximum-price  = amount,
    currency       = currency-protocol-CID,
    delivery-terms = delivery-terms-CID
)
~~~

That signature identifies B as the order's author. It does not compel F to
accept the order or prove that funds exist.

F separately appends a local event accepting or rejecting O1 under F's policy.
If accepted, F launches a local fulfillment run whose context references the
order, applicable promise protocols, initial delegations, and program
descriptor.

### 2. Manufacturing Offer

M may publish:

~~~text
Q1 = promise(
    promiser  = M,
    promisee  = F,
    body      = manufacture(O1),
    price     = 50_000,
    currency  = currency-protocol-CID,
    deadline  = deadline,
    condition = funds-reserved
)
~~~

Q1 is evidence that M declared an intention under exact terms. It is not
evidence that manufacturing began or finished.

F assesses M's identity, terms, previous evidence, capacity, and relevant trust
before accepting Q1. Another buyer may assess the same promise differently.

### 3. Reservation

E may promise:

~~~text
E1 = reservation(
    payer       = B,
    beneficiary = M,
    amount      = 50_000,
    currency    = currency-protocol-CID,
    release-if  = accepted-inspection-of(manufacturing-request-CID)
)
~~~

The reservation is not payment and is not proof of manufacturing. It is E's
promise about E's own future settlement behavior.

F and M decide locally whether E1 is acceptable evidence that the financial
condition on Q1 is satisfied.

### 4. Durable Suspension And Retention

F advances its local timeline to an awaiting transition:

~~~text
F2 = Await(
    request      = manufacturing-request-CID,
    continuation = after-manufacturing-CID,
    state        = fulfillment-state-CID,
    dependencies = [Q1, E1]
)
~~~

Every current executor may now disappear.

The workflow remains operational only if storage providers promise to retain
and serve the necessary closure:

~~~text
S -> F:
    offer retain(
        closure,
        duration,
        replication,
        retrieval-service-level
    )

F -> S:
    accept retention service

F -> S:
    offer agreed compensation
~~~

S controls S's storage. F cannot guarantee availability merely by holding
content CIDs.

### 5. Execution On Another Organization's Machine

Weeks later, an executor X may offer:

~~~text
X -> F:
    offer execute(
        machine-profile,
        maximum-fuel,
        confidentiality-class,
        result-verification-policy
    )
    for execution-price
~~~

F may accept and delegate only the authority needed for one bounded
transition. X receives or retrieves:

~~~text
program descriptor CID
continuation CID
state CID
accepted observation CID
budget CID
capability CID
permitted input closure
~~~

X returns:

~~~text
signed execution receipt
candidate next-state CID
candidate next-PC or continuation CID
resource-consumption receipt
supporting output CIDs
~~~

Possessing the program and state does not authorize X to advance F's timeline.
F validates the candidate and decides locally whether to accept it. If the
transition is deterministic, F or another verifier can recompute it without
trusting X's implementation. They must still assess the authors of claims about
physical activity or external systems.

### 6. Manufacturing And Inspection

M later records a claim:

~~~text
M2 = claim(
    request = manufacturing-request-CID,
    result  = manufactured-item-CID
)
~~~

That is M's assertion, not universal truth.

I may independently record:

~~~text
I1 = observation(
    subject  = M2,
    evidence = inspection-evidence-CID
)

I2 = assessment(
    observation = I1,
    policy      = inspection-policy-CID,
    result      = accepted
)
~~~

F, B, E, M, and an insurer may assess I1 and I2 differently. Their original
promise bundle determines which assessment, if any, each promised to use.

### 7. Settlement And Shipping

I2 may satisfy E's release condition:

~~~text
E2 = settlement(
    reservation = E1,
    beneficiary = M,
    amount      = 50_000,
    evidence    = I2
)
~~~

E2 is E's accounting action under the named currency protocol. M and B maintain
their own corresponding books and reconcile them against shared exchange CIDs.

F can then accept L's shipping promise. L may record pickup and delivery claims,
while B records a separate receipt or dispute.

There is no necessary universal fact named delivered:

~~~text
carrier:      claims delivery occurred
buyer:        assesses the delivery accepted or disputed
insurer:      assesses coverage conditions
coordinator:  assesses fulfillment complete
seller:       assesses revenue earned
escrow agent: assesses settlement final
~~~

The fulfillment program's completion condition must name the evidence,
authors, and local assessment policy it accepts.

### Different Local Statuses

At one instant the local views might be:

~~~text
F: workflow complete
M: manufacturing promise assessed kept
I: inspection accepted under policy P
L: carrier claims delivered
B: delivery not yet accepted
E: final settlement pending
~~~

A user interface may summarize this as awaiting buyer acceptance. That is a
useful projection under a named policy, not a globally stored truth.

Disagreement need not corrupt either history. The parties may previously have
promised to accept an arbitrator's assessment, negotiate compensation, retain a
visible fork, or end cooperation without convergence.

## Bearer Promises And Local Capabilities

Mobile code needs a way to offer compensation and acquire narrowly scoped local
authority when it reaches a new resource controller. A two-stage token model
fits that requirement.

### Transferable Bearer Promise

A bearer token is a signed promise by its issuer that a holder may present or
redeem under stated terms. Possession makes presentation possible. It does not
directly grant authority over a storage provider, executor, factory, carrier,
or other third party.

A conceptual bearer object includes:

~~~text
issuer identity
scope or service class
optional object CID
value and unit
expiration
unique nonce
transferability rule
redeemable capability classes
issuer signature
~~~

The value and unit have meaning under the issuer's protocol and the accepting
agent's policy. They are not automatically a global currency or final
settlement.

### Subject-Bound Capability

A capability is a resource controller's local promise to consider a particular
operation for a particular subject under constraints. A conceptual capability
includes:

~~~text
resource-controller identity
subject identity
capability or effect protocol CID
scope and optional object CID
quota, value, or unit
expiration
nonce
parent bearer CID when obtained by redemption
non-transferability rule
controller signature
~~~

The subject may be a delegated executor, a run principal, or another exact
identity defined by the capability protocol. The important property is that a
new holder cannot silently become the authorized subject.

### Redemption

Redemption is a local resource-controller decision:

~~~text
portable program and state
    + transferable bearer B
        |
        v
resource controller verifies
    issuer signature
    exact token bytes and terms
    expiration
    requested scope and object
    value and unit
    acceptable capability class
    local trust and policy
    local redemption history
        |
        v
controller records redemption R
        |
        v
controller issues narrow capability C
        |
        v
transition executes under C
        |
        v
receipts and observations refer to B, R, and C
~~~

The controller, not the visiting program, grants the local capability. Refusal
is a valid local outcome; possession of B does not compel redemption.

For a manufacturing transition:

1. The coordinator selects a factory offering compatible behavior.
2. The coordinator or run presents bearer promise B.
3. The factory validates B and applies its own trust, pricing, and spent-token
   policy.
4. The factory records redemption R in its local timeline.
5. The factory issues C, bound to the subject, order, manufacturing operation,
   quantity, and expiration.
6. Work proceeds under C.
7. Attempt, consumption, result, and accounting evidence reference the exact
   chain from B through R and C.

### Migration And Authority

Bearer promises supply economic mobility. Capabilities remain local authority.

When a continuation moves to another provider, a capability issued by the old
provider does not automatically become authority over the new provider. The
new provider evaluates an acceptable bearer or other promise and issues a new
local capability.

The continuation should therefore retain no ambient host authority. Authority
is explicitly supplied, redeemed, or delegated for the transition being
attempted.

### Replay And Conflicting Redemption

A local spent-token history can prevent the same bearer CID from being accepted
twice by one controller. It cannot by itself prevent the same bytes from being
presented concurrently to two autonomous controllers.

If two controllers both redeem B, later combined evidence may show parallel
redemption branches. That is a visible economic conflict, not a cryptographic
impossibility.

Each bearer protocol must define its intended semantics. Possibilities include:

- online issuer authorization for globally serialized single redemption;
- single successful redemption within a named causal branch family;
- divisible value represented through attenuated child promises;
- compensable conflicting redemption;
- multi-use subscription or lease behavior; or
- acceptance at the redeemer's risk with later trust and accounting
  consequences.

The pCID of the token protocol, not the word bearer, must determine these
rules.

### Revocation

Short expiration, narrow scope, exact subject binding, and non-transferable
redeemed capabilities reduce exposure. They do not solve distributed
revocation propagation.

A resource controller can withdraw or narrow its own future promise and deny
new local uses. Propagating revocation knowledge through offline transfers and
already-issued downstream promises remains an open protocol problem. This
working model does not claim otherwise.

## Authority, Payment, And Resource Budget

Bearer value, capability authority, and machine budget are related but
different:

| Mechanism | Question answered |
| --- | --- |
| Bearer promise | What issuer promise can the holder offer or redeem? |
| Local capability | What operation is this controller willing to consider for this subject? |
| Execution budget | How much fuel, memory, storage, time, or effect allowance remains? |
| Reservation | What capacity or funds has an agent promised to hold? |
| Receipt | What consumption, attempt, or result does an agent claim? |
| Settlement | What accounting transfer occurred under a named protocol? |

A provider might redeem a storage-credit bearer for a capability permitting ten
GiB-months and then derive a consumable storage budget. That relationship does
not make the bearer, capability, and budget one object.

An immutable capability cannot decrement merely because its bytes are copied.
Concurrent or transferable allowances need a separate accounting mechanism:
attenuated sub-budgets, reservations, controller-serialized receipts, local
spent histories, or another exact protocol.

## Trust Is Typed And Local

Trust is not a universal score attached to an identity. It is one agent's
expectation that another agent will keep a particular kind of promise under
particular conditions.

Useful assessments might include:

~~~text
trust M to manufacture part A within tolerance
trust M to meet a quoted deadline
trust I to measure material composition
trust X to return deterministic computation
trust X to preserve a confidentiality class
trust S to retain blocks for twelve months
trust E to settle under currency protocol C
trust L to report delivery attempts accurately
~~~

An agent may trust an inspector's dimensional measurements while rejecting that
inspector's financial valuations. It may trust an executor's pure computation
without allowing the executor to see private inputs.

Trust affects control flow through local policy:

~~~text
if trust(manufacturer, quality, part-class) >= threshold
   and available-credit(manufacturer, currency) >= amount:
    accept unsecured manufacturing promise
else:
    require escrow and independent inspection
~~~

Repeated evidence of kept, broken, withdrawn, denied, and uncertain promises
updates local assessments. The update function, evidence window, and thresholds
belong to the assessing agent or an exact imported policy.

Reputation received from another party is itself a claim, observation, or
promise. It does not become objective truth merely because many agents repeat
it.

## Financial Accounting Is Part Of Execution

Cross-organizational transitions may consume priced resources:

~~~text
computation
CAS retention and retrieval
network transfer
manufacturing
inspection
human approval
shipping
insurance
arbitration
confidential execution
~~~

A transition may depend on a causal bundle:

~~~text
quote
    -> acceptance
    -> reservation
    -> bearer presentation or transfer
    -> capability redemption
    -> work attempt
    -> result observation
    -> assessment
    -> invoice
    -> settlement
~~~

The parties need not share one ledger. Each keeps its own books while referring
to compatible signed exchange objects:

~~~text
buyer ledger:         expense, asset, payable, or cash movement
manufacturer ledger:  work in progress, revenue, receivable, or cash movement
escrow ledger:        reserved funds and settlement liability
executor ledger:      compute service delivered and compensation earned
storage ledger:       retained byte-time and compensation earned
~~~

Reconciliation means that selected entries refer to the same order, promise,
reservation, redemption, receipt, and settlement CIDs under compatible
accounting and currency protocols. It does not require one party to surrender
authority over its books.

Trust and economic value influence each other but remain distinct. A bearer
promise may be valuable because agents trust its issuer to redeem it. A trusted
agent may still lack liquidity or the required resource. Neither fact is an
intrinsic global property encoded by a signature.

## Mobile Execution

The unit of mobile work is a continuation closure plus a request for resources,
not a live process image:

~~~text
continuation or local run-event CID
reachable program and opcode-module closure
required state and input CIDs
requested machine profile
requested capability protocols
requested resource budget
privacy and placement constraints
offered compensation and receipt requirements
~~~

One possible exchange is:

1. A controlling agent advertises or sends a promise describing available
   work.
2. Candidate executors offer compatible machine profiles, resources,
   confidentiality behavior, prices, and verification evidence.
3. The controlling agent selects an offer under its local policy.
4. The executor retrieves and validates the blocks it is permitted to access.
5. Bearer promises or direct relationships are redeemed into the exact local
   capabilities required for a bounded quantum.
6. The executor performs deterministic work and constructs a signed candidate
   with accounting evidence.
7. The controlling agent verifies the candidate and locally accepts or rejects
   it.
8. The successor continuation may be retained, offered elsewhere, or left
   durably waiting.

Application source can be location-transparent without making scheduling
location-blind. The runtime still considers code support, data availability,
capability locality, legal jurisdiction, confidentiality, cost, budget,
latency, trust, and local policy.

Executing every instruction on a different node would usually be wasteful.
The semantics can permit migration at every accepted transition while an
implementation keeps pure work on one node for a bounded quantum and migrates
at yield, effect, budget, privacy, or scheduling boundaries.

### Portable Meaning And Native Caches

The authoritative opcode artifact should be portable and sandboxed. A Go,
Rust, native, or JIT implementation is a cache of the exact portable semantics,
keyed by the portable module, machine profile, compiler, and target platform.

That separation allows the same logical instruction to execute on unrelated
architectures without making an architecture-specific binary the program's
identity. A node may decline an unsupported profile or module. It must not
guess, substitute a similarly named local function, or silently widen host
access.

An eligible node does not necessarily have a preinstalled Grid runtime. It
may fetch a generated artifact, compile an allowed role projection, invoke a
browser or WebAssembly engine already present on the host, use linked firmware,
or select the reference interpreter. The minimum interoperability boundary is
canonical Grid data and protocol behavior, not a common in-memory object model.

Executor selection remains voluntary and explicit. Providers can make
competing promises covering supported program and ISA CIDs, roles, local
step/data/storage limits, price, confidentiality, and service terms. The
caller chooses one and records the selected agent in the run's role binding;
the system does not silently dispatch to a random provider or the lowest
bidder. Capability tokens authorize the chosen service. Interpreter fuel is a
local safety guard, not a universal unit of economic value; portable limits
are the concrete ceilings promised and recorded for a bounded activation.

## Security And Confidentiality

Mobile code and content addressing do not remove security boundaries:

- CID verification establishes exact bytes.
- The portable machine sandbox protects the host from ordinary program code.
- Capability promises restrict authority exposed by a resource controller.
- Budgets limit consumption of already-authorized resources.
- Signatures establish authorship of claims and promises.
- Encryption and selective disclosure protect stored and transported content.
- Placement policy decides which executor may receive which closure.
- Attestation or another local trust decision may be required before releasing
  plaintext or secrets.
- Signed receipts support later assessment but do not make a malicious
  executor forget data it was allowed to see.

A shared CAS must not imply shared readability. A cooperative process may use:

~~~text
encrypted private state roots
per-recipient decryption capabilities
sealed executor inputs
public commitment CIDs
selectively disclosed receipts
redacted evidence
zero-knowledge or equivalent proofs where justified
~~~

The buyer need not see the manufacturer's internal process state. The
manufacturer need not see the buyer's complete financial position. A public
workflow view can link commitments while private local states remain
undisclosed.

Long-lived private keys and external credentials should remain behind narrow
local effect handlers or secret services. They should not enter portable
program images or ordinary migratable state closures.

## Organizational Identity And Succession

A durable process may outlive every machine originally authorized to execute
it. Its controlling identity must therefore belong to an agent or organization,
not to one server.

An organizational identity timeline may record:

~~~text
key creation and rotation
delegation and attenuation
revocation or withdrawal
threshold-signing policy
successor authority
merger or organizational transfer
dissolution
~~~

After a server failure, newly delegated machines can act for the same
organization under its identity policy.

If the organization itself ceases to exist, technical durability cannot invent
new legal or social authority. The original cooperation must define applicable
succession, escrow, arbitration, transfer, cancellation, or abandonment
promises.

## Program Upgrades Are Explicit Amendments

A six-month run remains bound to the exact program descriptor, machine profile,
language environment, promise bundle, and locally accepted history under which
it began. Deploying new source cannot silently alter its meaning.

A purely internal implementation may change without coordination when it
continues to keep exactly the same observable promises and machine semantics.
Changing observable terms can affect:

~~~text
price
deadlines
inspection policy
payment conditions
privacy scope
required evidence
capability requirements
dispute resolution
completion rules
~~~

Such a change is an amendment:

~~~text
old descriptor
old promise bundle
current agent-local states
    -> proposed amendment
    -> each affected agent accepts, rejects, or counteroffers locally
    -> authorized state transformations
    -> new descriptors and promise bundles
~~~

There may be no universal instant at which every participant upgrades. The
protocol must say which combinations remain compatible and how local histories
reference accepted amendments.

## Durable Runtime Invariants

The working model is guided by these invariants:

1. Program identity is an immutable CID-addressed closure, not a mutable
   deployment name.
2. A program counter is an instruction CID selected within one exact program
   image.
3. A run is durable state and causal evidence, not a host process.
4. Every accepted transition is accepted by a named autonomous agent under a
   local protocol.
5. No agent authors another agent's promises, private state, accounts,
   assessments, or accepted timeline.
6. A continuation identifies work but supplies no ambient authority.
7. Deterministic reduction reads only explicit inputs and has no hidden effect
   channels.
8. Requests, attempts, observations, assessments, and settlements remain
   distinct.
9. Verification replay never repeats an external effect.
10. Resumption reconciles an existing request before authorizing a new attempt.
11. A bearer token is a transferable issuer promise, not direct authority over
    an arbitrary controller.
12. A redeemed capability is local, narrow, subject-bound, and
    non-transferable unless an exact protocol states otherwise.
13. Budgets, bearer value, capability authority, and settlement remain
    separate.
14. Trust is typed, subjective, and policy-dependent.
15. Content identity does not imply retention, availability, confidentiality,
    truth, or acceptance.
16. Native binaries and JIT products are derived caches of portable meaning.
17. Program and promise-bundle upgrades are explicit transitions or
    amendments.
18. Missing, corrupt, unsupported, denied, exhausted, trapped, uncertain, and
    conflicting outcomes remain distinguishable.

## Correctness And Theoretical Limits

The model does not evade computability limits.

Content addressing can establish that two participants refer to identical
bytes. Canonical encoding and deterministic transition rules can make one
finite step reproducible. Independent interpreters and conformance vectors can
provide strong evidence that implementations agree.

They cannot decide whether every arbitrary program halts, prove arbitrary
program equivalence, or automatically establish compiler correctness for all
inputs. A more expressive DSL can fully describe an application only relative
to defined semantics, explicit environment assumptions, and accepted evidence.

The runtime also cannot cryptographically prove ordinary physical facts from a
participant's signature. A signature proves provenance. Whether an inspection,
delivery, manufacturing claim, or confidential computation is believed remains
an assessment under a trust and evidence policy.

Useful qualification therefore combines:

- grammar and type-checker positive and negative vectors;
- canonical source, IR, and machine encoding tests;
- assembler/disassembler round trips;
- opcode-module conformance vectors;
- differential execution across independent runtimes;
- deterministic replay of pure transitions;
- resource-exhaustion and failure-classification tests;
- crash-before-attempt and crash-after-attempt scenarios;
- capability denial, expiry, wrong-subject, and replay tests;
- token conflict and reconciliation scenarios;
- cross-process and cross-node continuation tests;
- application-level accepted scenarios; and
- provenance binding source, compiler, program image, runtime, inputs,
  receipts, and outputs.

LLMs can accelerate design and implementation across this entire stack. Their
outputs remain candidate language definitions, compilers, programs, tests,
migrations, or assessments until the appropriate agents accept them under
deterministic and social qualification processes.

## Open Design Questions

The synthesis leaves important choices unresolved.

### Machine And Program Image

- Which parts of the implemented v2 ISA should remain fixed when a later,
  incompatible ISA descriptor and protocol closure are introduced?
- Does a production instruction retain the uniform instruction envelope or use
  the opcode pCID directly in slot zero?
- Which portable opcode format wins after comparing typed CBOR AST, compact
  Grid bytecode, and restricted WebAssembly?
- How are calls, frames, local variables, indirect control, source maps, and
  debugging represented?
- How is the canonical assembly syntax related to the program descriptor
  without making local labels durable identity accidentally?

### Run Acceptance And Coordination

- What exact local compare-and-append or fork protocol selects an accepted
  successor?
- Which agent controls which run projection, and when is a coordinator useful
  rather than authoritative?
- How are spawn, join, cancellation, compensation, and amendments represented?
- Which retained objects are garbage-collection roots and who promises their
  availability?

### Effects And Capabilities

- How do imported effect protocol CIDs connect statically to required
  capability classes?
- What attempt protocol covers systems without idempotency or readback?
- How are capability delegation, attenuation, expiry, withdrawal, and
  distributed revocation represented?
- How is execution authority bound to a run, transition, subject, object, and
  confidentiality class?

### Bearer And Accounting Protocols

- Which bearer protocols require issuer-online serialization, causal
  single-spend, divisibility, multi-use leases, or compensable conflicts?
- How are exchange rates and issuer-specific units assessed locally?
- How are reservation, redemption, invoice, settlement, and accounting
  reconciliation linked without creating a global ledger?
- What evidence updates trust after conflicting redemption or broken
  settlement promises?

### Privacy And Legal Boundaries

- Which blocks are public commitments, selectively disclosed evidence, or
  private state?
- How do executors prove useful work without receiving unnecessary plaintext?
- How do jurisdiction, organizational succession, dissolution, and
  arbitration promises affect a suspended run?
- Which amendments require which agents' acceptance?

### Language Workbench

- Which parts of a language definition can be generated mechanically from
  grammar, types, and lowering rules?
- How are independently authored syntax or semantic extensions composed and
  diagnosed?
- Which promise-oriented surface model is easiest for humans and LLMs to
  maintain while preserving autonomous local projection?
- How are source-level promise errors explained through machine-level traces?

## Experiment Status And Next Steps

The completed baseline and next experiments force unresolved boundaries into
executable form without claiming a production architecture.

### 1. Completed: Assembly And Self-Hosting

The canonical assembler/disassembler baseline is implemented for v0 and v1.
It provides typed values, checked imports and labels, exact descriptor
round-trips, a checked-in self-hosted assembler, detached closure validation,
and verified CARv2 export and import. It requires:

~~~text
assemble(disassemble(program-descriptor-CID))
    == program-descriptor-CID

GridAssembler(source(GridAssembler))
    == GridAssembler
~~~

The implementation rejects duplicate labels and opcode names, unresolved
targets, unknown types, invalid imports and ancestry, mismatched profiles,
inexact result closures, and corrupt or inexact CAR payloads. Authored-source
ergonomics beyond the documented front end and an independently implemented
second assembler remain future qualification work.

### 2. Completed: Exact ISA And Processes

The v2 program descriptor targets one exact executable Grid ISA CID. Runnable
opcode artifacts, application side-effect message protocols, capability-class
requirements, role bindings, continuations, detached signatures, explicit
execution limits, and agent-local transitions are canonical objects.

One six-role order program runs across restarted OS processes and separate
stores. CARv2 moves exact closures. Atomic local-head updates select one
successor, and duplicate input is rejected. The program exercises rework,
compensation paths, competing carrier quotes, unknown-result reconciliation,
and settlement.

### 3. Completed: Networked Agent Daemons

The same checked-in program runs through independently restarted role daemons
over TCP sockets. Sender outboxes and receiver inboxes are durable;
acknowledgements, retries, delayed and reordered delivery, concurrent duplicate
suppression, temporary unavailability, and the post-accept/pre-ack crash window
are exercised without changing program or message CIDs. The same test can run
the six roles in containers with [`scripts/test-agent-containers`](../../scripts/test-agent-containers).

### 4. Completed: Heterogeneous Target Implementations

One deterministic compiler projects each role of the same order-fulfillment
program into browser JavaScript, portable Go, freestanding C, or Rust while
retaining the exact complete-program and ISA identities. Content-addressed
source maps, target artifacts, and build receipts record the role, compiler,
generated language, execution form, conformance vectors, generated source, and
original program counters.

The C output builds and executes natively, retains a compatibility
C-to-WebAssembly path, and links as ATmega328P firmware. The active
manufacturer path emits WebAssembly Text directly, assembles it with pinned
WABT before deployment, and loads the resulting raw module from CAS. The
JavaScript executes in a headless browser;
the generated Go package and dependency-free Rust source build and execute as
native processes. A deterministic target-step message carries exact
identities, decoded state, and local limits without granting reducers ambient
authority. The restarted six-role workflow executes buyer in browser
JavaScript, accounting in generated Go, manufacturing in no-WASI WebAssembly,
inspection as emulated ATmega328P firmware, carrier A in native Rust, and
carrier B in native C. Every generated activation is required; there is no
in-process fallback. Its ordered states, messages, transition signatures,
accepted heads, and final state exactly match a reference run. CAS, signatures,
transport, atomic local heads, and outside actions remain host-adapter duties.

The checked-in exporter publishes each generated role source and its exact
metadata under the build receipt CID. Existing exports are verified rather
than overwritten; changed, missing, and conflicting files cause failure.
Published generated code is retained until the repository owner approves its
removal.

For direct WebAssembly the exporter retains the readable `.wat`, exact
`.wasm` bytes, source artifact and receipt, module artifact and receipt, ABI,
assembler, and conformance identities. The assembler runs only in the build
stage; the autonomous runtime image is checked to contain no `wat2wasm`,
`clang`, or `wasm-ld`.

The Rust target also has a pinned, network-disabled container test. Its final
image contains the compiled test driver and the Rust toolchain, but not Go or
the repository source tree. The driver generates carrier A's reducer inside
the container, compiles it with `rustc`, and exercises request, resume, local
limit, trap, wrong-role, malformed-message, and output-size-limit behavior.

The separate generated-reducer container test exercises all target launchers
inside role containers. It starts one container for each of the buyer,
accounting, manufacturer, inspector, carrier A, and carrier B roles. Every
container runs an agent daemon and its assigned generated target. Those targets
cover browser JavaScript, Go, the retained C-to-WebAssembly compatibility path,
C-to-AVR under SimAVR, Rust, and native C. During the generated run, the host
routes all messages, issues capabilities, creates simulated outside-service
replies, and advances the activation clock; it separately runs the reference
interpreter. The test records target calls in each container and requires the
resulting activation records, side-effect counts, accepted heads, and final
state to match that
reference execution exactly. It is reducer conformance, not evidence of an
autonomous distributed deployment.

### 5. Completed: Grid-native WASM Message Boundary

The `target-step-v1` core ABI and `grid-primitive-v3` host ABI now execute
application and Grid-kernel modules as separate, no-import WebAssembly
artifacts. Canonical Grid-CBOR messages cross both boundaries. Kernel semantics
select application module CIDs; the native wazero host supplies only generic
CAS, WebAssembly, network, cryptographic, and waiting mechanics.

The CAS is part of both build and execution. Exact source, source map, WAT,
assembler, module, protocol, conformance, artifact, and receipt blocks are
deployed before execution. Every invocation loads a selected module by CID,
and each execution receipt can reopen the kernel, application module, request,
and response. Instances are destroyed between message turns, so suspension and
restart cannot depend on live linear memory or engine handles.

A focused two-provider test proves explicit kernel selection, capability
denial, durable suspension, disk-store reopening, and no repeated accepted
outside action. The existing eleven-node order workflow then runs all six role
decisions through the same boundary, forcibly restarts all six role nodes and
five service nodes, completes by direct node communication, and passes a
read-only verifier. The exact claim is Linux/amd64 generated Go nodes with
wazero role execution; services are unchanged, and this is not a new
heterogeneous-host claim.

The optional WIT interface carries only `list<u8>` messages. Pinned
`wasm-tools` packages a generated Canonical ABI shim and pinned Wasmtime
executes it with exact input and output bytes. WIT resources and the Component
are not durable state or semantic authority.

The application lowering used here is trace-specialized finite mapping, built
from exact target-step pairs exercised for the checked run. It establishes the
message, CAS, selection, lifecycle, failure, and restart contracts. General
Gridasm-to-WASM compilation remains subsequent work. See
[`grid-native-wasm-test.md`](grid-native-wasm-test.md) for the procedure,
retained evidence, benchmarks, and limitations.

### 6. Side-Effect Reconciliation

Record request, authorization, attempt, observation, uncertainty, and
assessment separately. Test crashes before the attempt record, after the
attempt but before an observation, and after the observation but before local
acceptance. Verification replay must perform no outside action.

### 7. Bearer Redemption

Issue a transferable bearer promise, redeem it under one controller's policy,
and mint a subject-bound capability for one transition. Test wrong issuer,
scope, object, unit, subject, expiration, capability class, and local replay.

Then deliberately redeem the same bearer in two independent branches and
retain both results as visible conflict evidence under an explicitly selected
token protocol.

### 8. Retention, Privacy, And Succession

Express a paid retention promise for an active run closure. Demonstrate that an
authorized successor machine can resume after all original machines disappear,
while an unauthorized executor cannot retrieve private blocks or advance the
local timeline.

### 9. Explicit Program Amendment

Start a run under one descriptor and promise bundle. Propose a new descriptor,
collect the required local acceptances, transform state, and preserve evidence
linking the old and new meanings. Also demonstrate rejection by one affected
agent without rewriting that agent's history.

### 10. Independent Conformance

Run exact program, state, effect, continuation, budget, redemption, and
transition vectors through a second implementation. Agreement should be on
canonical CIDs and classified outcomes, not merely on human-readable values.

## Resulting Model

The combined working hypothesis is:

~~~text
durable cooperative run =
    portable program and immutable state
  + content-addressed language and machine semantics
  + agent-local causal timelines
  + serialized continuations
  + transferable bearer promises
  + local redemption into narrow capabilities
  + bounded deterministic execution
  + signed requests, effects, observations, and assessments
  + branch-visible trust and accounting consequences
  + explicit retention, privacy, succession, and amendment promises
  + replaceable executors
~~~

Bearer promises are the economic-mobility counterpart to mobile code. Program
and state can move between organizations, and economic promises can travel with
them, but authority over resources is re-established locally by each
controller.

The Grid supplies a common machine language and verifiable causal substrate.
It does not supply an omniscient owner. Cooperation, authority, availability,
trust, privacy, payment, and acceptance arise from promises made and assessed
by the autonomous agents participating in a run.
