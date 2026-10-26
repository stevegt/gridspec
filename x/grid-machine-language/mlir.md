# MLIR-Inspired Grid Dialects

Status: design report; non-normative.

This report evaluates whether MLIR's multi-level intermediate-representation
model can help organize domain-specific languages, shared workflow semantics,
and Grid machine code. It responds to the proposal that LLMs can make custom
DSLs and compilers inexpensive enough for each application or application
domain to have its own language.

The short conclusion is:

> Borrow MLIR's stacked-dialect architecture, universal operation shape,
> per-operation verification, and legality-driven lowering. Do not adopt MLIR
> itself as the Grid runtime, do not make one reference interpreter the source
> of semantics, and do not turn storage, networking, signing, time, or
> capabilities into ordinary deterministic opcodes.

A promising Grid compilation model is not one common IR in the singular. It is
a family of content-addressed dialects that share one structural substrate and
are progressively legalized into a lean executable Grid machine profile.

~~~text
application-specific source language
    -> application dialect
    -> shared domain and workflow dialects
    -> shared promise, capability, effect, and evidence dialects
    -> portable Grid machine dialect
    -> predecessor-linked Grid program image
~~~

Each arrow is an explicit, checkable transformation. Each dialect,
transformation, conversion target, and conformance suite has an exact content
identity. The final executable remains the program descriptor and its exact
closure. Higher representations retain the meaning needed for diagnostics,
analysis, visualization, audit, and regeneration.

## Why This Matters

The current design already separates two representations:

1. A typed, source-oriented IR retains domain concepts, effects, promise
   roles, invariants, and source locations.
2. Portable Grid machine code supplies a small execution contract shared by
   compilers and runtimes.

That separation is sound, but the phrase "a typed IR" leaves an important
question open: must every DSL lower immediately into one universal schema?

MLIR suggests a better answer. Different domains can retain their own
operations and types while reusing shared lower-level dialects. A compiler
does not cross one large semantic cliff from source AST to machine code. It
performs a sequence of smaller transformations, and every intermediate result
remains structured and verifiable.

This is especially useful when LLMs generate languages and compilers. A new
DSL need not arrive with a monolithic compiler. Its accepted toolchain can be
factored into:

- operation and type definitions;
- local verification rules;
- rewrites into shared dialects;
- a declared conversion target;
- positive and negative conformance vectors; and
- source mappings and generated documentation.

Each artifact is smaller than a complete compiler and can be tested,
content-addressed, reviewed, replaced, or independently reimplemented.

## What MLIR Actually Provides

MLIR is an extensible compiler-IR framework rather than one fixed
intermediate language. Its central ideas are described in the official
[MLIR language reference](https://mlir.llvm.org/docs/LangRef/),
[dialect-definition documentation](https://mlir.llvm.org/docs/DefiningDialects/),
and [dialect-conversion documentation](https://mlir.llvm.org/docs/DialectConversion/).

The valuable parts for Grid are architectural patterns, not the particular
C++ APIs or the existing performance-computing dialects.

### Universal Operation Structure

MLIR makes an operation the universal unit of representation and
transformation. An operation can have:

- a dialect-qualified name;
- typed operands and typed results;
- attributes or properties;
- zero or more nested regions;
- block successors for control flow; and
- a source location.

Regions contain blocks, and blocks contain operations. The containing
operation defines the meaning of its regions. MLIR supports both control-flow
regions and graph-like regions; it does not impose one universal execution
meaning on all nested structure.

This means a loop, function, workflow step, role, promise scope, compensation
handler, or machine instruction can use the same outer structural model while
retaining different dialect-defined semantics.

### Dialects

A dialect is a namespace and definition bundle for operations, types, and
attributes. Dialects may model different domains or different abstraction
levels. Several dialects can coexist in one module, which permits progressive
lowering without demanding that every high-level operation disappear at once.

For example, an intermediate module can contain application-specific order
operations, shared workflow operations, and ordinary arithmetic operations at
the same time. Later transformations eliminate each operation when a lower
dialect can express its meaning.

MLIR normally defines dialects declaratively through its Operation Definition
Specification machinery. It also has an
[IRDL dialect](https://mlir.llvm.org/docs/Dialects/IRDL/) that represents
dialect definitions as IR operations. IRDL is particularly relevant here: it
demonstrates that operation, type, and attribute constraints can themselves be
data rather than compiled-in classes.

### Verification At Every Level

Operations can enforce local invariants such as operand counts, type
relations, required attributes, region structure, or terminators. Traits and
interfaces factor shared constraints and behavior across operation families.
The official [traits documentation](https://mlir.llvm.org/docs/Traits/) and
[interfaces documentation](https://mlir.llvm.org/docs/Interfaces/) describe
the corresponding MLIR mechanisms.

Local verification is necessary but not sufficient. A workflow module may
also need whole-module analyses for properties such as:

- every suspension has a serializable continuation;
- every effect request names a declared effect protocol;
- every effect protocol has a compatible capability requirement;
- every uncertain external outcome has a reconciliation path;
- every participant claim is supported by evidence from that participant;
- every state has defined handling for admitted inputs; and
- every value that crosses a confidentiality boundary is permitted there.

The important lesson is that validation happens throughout lowering, not only
after information has been flattened into final instructions.

### Legality-Driven Conversion

MLIR's conversion framework defines a conversion in terms of:

- a conversion target stating which operations are legal, illegal, or
  conditionally legal;
- rewrite patterns that replace illegal operations;
- optional type-conversion rules; and
- a selected conversion mode.

Full conversion succeeds only when everything required by the target is
legal. Partial conversion permits known intermediate operations to remain for
later passes. Analysis conversion asks what could be legalized without
committing the transformation.

Conditional legality is especially useful. An operation may be permitted only
for a bounded integer width, only with an imported protocol CID, only when its
body is effect-free, or only when a capability constraint is statically
satisfied.

This model gives a precise meaning to "compile this DSL to Grid assembly":

> Compilation is complete only when the final conversion target proves that
> every remaining operation belongs to the selected executable machine profile
> and satisfies that profile's static constraints.

Unknown operations should fail closed in a production Grid build. Partial
conversion is useful inside a compiler pipeline, but it is not an executable
artifact.

### Type Conversion And Temporary Bridges

Different levels often use different types. A domain `money<currency>` value
might lower to a checked record; a result union might lower to a tag and
payload; a schema-bound message might lower to canonical bytes.

MLIR permits type converters and temporary materializations between old and
new representations. Its conversion driver can insert temporary bridge
operations while adjacent operations are lowered at different times.

Grid needs the same concept but should impose a strict final rule:

- every bridge has explicit semantics and an exact definition;
- no unresolved bridge survives full conversion;
- lossy conversion requires an explicit policy, not an implicit cast; and
- a final executable contains only machine-profile types and values.

### Rewrite Passes And Pipelines

MLIR supplies generic pattern rewriting and operation-oriented pass
infrastructure. The relevant design lesson is that transformations can be
small, ordered, independently testable units rather than one opaque compiler
phase. The official [pattern-rewriting](https://mlir.llvm.org/docs/PatternRewriter/)
and [pass-infrastructure](https://mlir.llvm.org/docs/PassManagement/)
documentation provide the model.

For Grid, a pass pipeline should itself be an immutable descriptor naming:

- the ordered pass or rule-set CIDs;
- the accepted input dialect set;
- the required output legality target;
- canonicalization policy;
- resource bounds;
- diagnostics and source-map behavior; and
- conformance vectors.

The pipeline descriptor becomes part of build provenance. It need not become
part of the final executable identity unless the program's semantics require
it, because identical output closures have identical program identities
regardless of which correct compiler produced them.

### Stable Encoding Is Separate From Dialect Meaning

MLIR has a versioned
[bytecode format](https://mlir.llvm.org/docs/BytecodeFormat/) and allows
dialects to manage their own serialization versions. Grid should borrow the
separation but not the encoding:

- Grid's universal IR envelope and canonical CBOR rules define structural
  identity;
- each dialect descriptor defines the meaning and constraints of its
  operations and types; and
- CARv2 may package the resulting closure without defining its semantics.

An encoding version, a dialect version, a machine profile, and an application
program are distinct identities. Conflating them would make compatibility and
migration needlessly global.

## The Important Corrections

The MLIR proposal note contains useful instincts, but several recommendations
need correction before they fit the Grid model.

### The Reference Interpreter Is Not Semantic Authority

A reference interpreter is valuable, but making it the source of truth would
replace a specified machine with implementation-defined behavior. It would
also make independent implementations conform to accidental bugs in one code
base.

Authority should instead be divided as follows:

| Artifact | Role |
| --- | --- |
| Protocol and dialect definitions | State intended semantics and invariants |
| Canonical encodings and CIDs | Establish exact artifact identity |
| Conformance vectors | Provide executable positive and negative examples |
| Reference interpreter | Supply one implementation and differential oracle |
| Independent interpreters | Test whether the semantics are implementation-independent |
| Accepted program descriptor | Select exact executable meaning for one program |

No single artifact proves the others correct. Agreement among precise
definitions, vectors, independent runtimes, and accepted results provides
increasing evidence.

### Effects Are Not Ordinary Opcodes

Operations such as network send, receive, store mutation, signing, clock read,
randomness, capability use, or physical action must not execute inside the
deterministic reduction plane as though they were arithmetic.

The deterministic plane may:

- construct a request;
- validate its type and protocol;
- bind it to run and transition context;
- identify a required capability class;
- serialize a continuation; and
- suspend.

The effect plane may then authorize, attempt, deny, observe, reconcile, and
record the outside action. The deterministic program resumes from retained
evidence. Verification replay consumes that evidence and never repeats the
effect.

Therefore, a Grid dialect can contain high-level operations such as
`effect.request`, `workflow.await`, or `evidence.accept`, but their lowering
must preserve the two-plane boundary. A final effect instruction constructs an
immutable request and suspension; it does not perform the external action.

### Capabilities Are Authority, Not Dataflow Decorations

A compiler may prove that an operation declares a required capability class.
It cannot manufacture the actual authority to use an external resource.

Static IR should contain capability requirements and attenuation logic. A run
receives accepted grants or bearer promises as explicit inputs. A local
controller decides whether those inputs authorize an attempt under its own
policy. The continuation identifies work but supplies no ambient authority.

`cap.create` or `cap.revoke` cannot be universal pure instructions. At most,
the deterministic plane constructs a proposed grant, attenuation, or
revocation object. A relevant authority must sign or accept it, and local
controllers decide its effect.

### Promises Are Not Assertions About Other Agents

A generic `promise/assert` opcode would be too vague and could violate agent
autonomy. One agent can promise only its own behavior. It may request another
agent's behavior, retain that agent's signed promise, observe evidence, and
make its own assessment.

Promise-oriented dialects should distinguish at least:

- offer or promise;
- acceptance promise;
- request or imposition;
- attempt claim;
- observation;
- local assessment;
- reservation;
- receipt; and
- settlement.

Lowering must not rewrite a request into a claim that another participant
acted, or rewrite signed provenance into truth.

### One Workflow Can Span Many Authorities

Separate legal entities, machines, and controllers do not require separate
authoritative source programs. One workflow DSL source can describe one
long-running program from initial request through completion while marking
every authority boundary explicitly.

The program retains its descriptor, state, and continuation across waits. Its
next bounded segment may run on another eligible node. Outside participants
remain autonomous because requests, signatures, evidence, capability use, and
transition acceptance remain under their control.

Role-specific validators, private keepers, or deployment projections may be
derived from the complete workflow. Unless independently adopted, they are
derived artifacts rather than replacements for the authoritative program.

### Complete Specification Is Relative

A DSL may completely specify the application's decision logic, data model,
workflow, admitted effects, recovery branches, and invariants relative to its
defined semantics. It cannot force or fully predict:

- whether another organization cooperates;
- whether a physical assertion is true;
- whether storage remains available forever;
- whether a human approves;
- whether arbitrary programs terminate; or
- whether two unrestricted implementations are behaviorally equivalent.

External reality enters as explicit signed claims, observations, and locally
accepted evidence. "Complete application specification" should mean no hidden
application logic outside the selected source and declared controllers, not
omniscience about the environment.

## Recommended Grid Dialect Architecture

The recommended design has a shared structural format and several semantic
levels. It avoids both extremes:

- it does not force every DSL into one giant common schema immediately; and
- it does not make the final machine understand every domain dialect.

### Level 0: Source Language Environment

The source prelude selects an exact language-environment CID. That environment
may contain:

- grammar and lexical rules;
- a canonical source AST;
- imported dialect descriptors;
- type, effect, and capability rules;
- source-to-dialect lowering;
- source-map rules;
- diagnostic definitions; and
- conformance vectors.

Different applications can select entirely different surface syntaxes while
lowering into compatible shared dialects.

### Level 1: Application Dialect

An application-specific dialect preserves its native concepts. Example
operations might describe accepting an order, approving a design, scheduling
work, reconciling a charge, or completing delivery.

These operations should be meaningful enough that:

- diagnostics use domain language;
- text and graph visualizations remain comprehensible;
- application invariants can be checked directly;
- generated documentation reflects intent; and
- an LLM can repair source from structured errors without reasoning about raw
  jumps.

The application dialect is allowed to change more quickly than the shared
machine. Its descriptor and dependencies give every version an exact identity.

### Level 2: Shared Semantic Dialects

The first implementation should keep the shared set small. Candidate dialects
are:

| Dialect | Responsibility |
| --- | --- |
| `grid` | Module, region, block, value, import, source-location, and symbol structure |
| `data` | Records, tagged unions, options, results, schemas, quantities, and canonical values |
| `workflow` | Durable state, wait, selection, timeout intent, compensation, spawn, join, and completion |
| `promise` | Offers, acceptances, requests, claims, assessments, and protocol obligations |
| `cap` | Capability requirements, grants, attenuation, subjects, objects, scope, and expiry |
| `effect` | Typed request construction, suspension, attempt correlation, and reconciliation |
| `evidence` | Signed provenance, observations, receipts, and accepted evidence links |
| `account` | Reservation, priced resource use, invoices, settlement, and local ledger effects |

This table is a candidate decomposition, not a requirement that each row
become a separately implemented package. Early experiments may combine
closely related dialects. They should still preserve the conceptual
distinctions between promise, authority, evidence, and accounting.

### Level 3: Portable Control And Compute Dialects

Shared workflow semantics eventually lower into reusable computation and
control operations:

- checked integer and quantity operations;
- immutable records and lists;
- match and branch;
- functions, calls, locals, and returns;
- canonical encoding and decoding;
- state reads and writes;
- request construction; and
- explicit suspension and continuation construction.

These operations remain portable. They do not name x86, ARM, a host operating
system, or a particular Go implementation.

### Level 4: Grid Machine Dialect

The terminal dialect is the selected Grid machine profile. It contains only
operations the loader and VM can validate and execute under bounded,
deterministic semantics.

The current `gridasm/v0` and `gridasm/v1` notations are human-readable forms
of this level. Their actual executable identity is the descriptor and
predecessor-linked instruction closure, not the spelling of local aliases.

A production full-conversion target should admit only:

- the selected profile and protocol family;
- imported portable opcode modules with unique declared names;
- canonical machine values;
- resolved CID-valued control flow;
- declared capability requirements;
- bounded resource behavior; and
- no unresolved high-level or bridge operations.

### Level 5: Derived Native Artifacts

Interpretation, JIT compilation, or ahead-of-time compilation may produce
architecture-specific caches. These are derived from the portable program and
keyed by its exact semantics, compiler identity, target architecture, and
runtime profile.

Native artifacts are not another authoritative dialect. They are disposable
implementations of the terminal portable meaning.

## A Universal Grid IR Shape

MLIR's most reusable idea is a common operation skeleton. Grid should define a
minimal equivalent without assuming that the in-memory C++ MLIR object model
or textual syntax is appropriate.

A conceptual operation is:

~~~text
Operation {
    operation_definition_cid
    operand_value_refs[]
    result_types[]
    attributes{}
    regions[]
    successors[]
    source_location?
}
~~~

The operation-definition CID resolves to an exact descriptor containing:

- dialect identity;
- canonical operation name and documentation;
- operand, result, attribute, and region constraints;
- local verifier definitions;
- declared effects and capability requirements;
- interfaces or traits;
- canonicalization rules;
- lowering hooks or rewrite-set CIDs; and
- positive and negative vectors.

Names are for diagnostics. Exact descriptor CIDs are semantic identities.

### Local References Versus Global CIDs

Not every SSA value or block label should become its own global CID.
Content-addressing every internal value independently creates avoidable
problems:

- forward and cyclic control-flow references are awkward;
- a small edit churns a large transitive suffix;
- block arguments and result uses need a stable local namespace; and
- rich IR contains structure that is not itself an execution timeline.

The recommended encoding uses two identity scopes:

1. The complete canonical IR module or Merkle region has a global CID.
2. Blocks, operation results, arguments, and successors use canonical local
   ordinals or paths within that object.

Large modules can later be chunked into content-addressed regions, functions,
or role bodies. The chunking rule must itself be canonical and selected by the
IR profile. This preserves exact global identity without pretending every
temporary is a stand-alone Grid object.

The terminal machine representation can continue using instruction-event CIDs
as program counters. Rich compile-time IR and executable event timelines need
not share the same internal addressing scheme merely because both live in CAS.

### Regions And Durable Structure

Regions are useful for more than ordinary control flow. Candidate containing
operations include:

~~~text
workflow.program {
    workflow.role @coordinator { ... }
    workflow.role @provider { ... }
    workflow.compensation { ... }
}

effect.request protocol = cid("...") {
    effect.on_observed { ... }
    effect.on_denied { ... }
    effect.on_uncertain { ... }
}
~~~

The containing operation defines whether its regions are sequential,
alternative, concurrent, compensating, private, or projected. A generic parser
understands the nesting; the exact operation definition supplies the meaning.

### Interfaces Instead Of Machine Growth

Shared interfaces can capture cross-dialect behavior without adding a machine
opcode for every domain concept. Candidate interfaces include:

- `EffectRequestInterface`;
- `SerializableContinuationInterface`;
- `CapabilityRequirementInterface`;
- `EvidenceConsumerInterface`;
- `PromiseBoundaryInterface`;
- `CompensationInterface`;
- `SourceMapInterface`; and
- `ResourceCostInterface`.

An application operation that implements `EffectRequestInterface` can be
analyzed and lowered by generic passes even though its domain meaning remains
application-specific.

## Content-Addressed Dialect Definitions

MLIR normally registers dialect definitions in a compiler process. Grid should
make the corresponding definitions ordinary immutable artifacts.

A candidate dialect descriptor contains:

~~~text
dialect descriptor
    name and human documentation
    structural IR profile CID
    imported dialect descriptor CIDs
    operation descriptor CIDs
    type and attribute descriptor CIDs
    verifier module CIDs
    interface and trait descriptor CIDs
    canonicalization rule-set CIDs
    lowering rule-set CIDs
    source-map schema CID
    conformance and negative-vector roots
    compatibility and migration declarations
~~~

The descriptor CID identifies an exact dialect version. A protocol-oriented
pCID may identify the role or compatibility family, but cannot erase the need
to select exact bytes for compilation and verification.

### Definition Language

A small declarative definition language, inspired by MLIR ODS and IRDL, should
describe most operations without hand-written Go:

~~~text
dialect workflow

operation await {
    operands      request: effect.request
    results       observation: evidence.result
    regions       observed, denied, uncertain
    requires      serializable_continuation
    effects       suspend
}
~~~

The definition compiler could generate:

- parsers and canonical encoders;
- structural verifiers;
- Go and other host bindings;
- documentation;
- test-vector skeletons;
- text and graph renderers;
- pattern-matching helpers; and
- legality declarations.

LLMs are well suited to drafting these definitions and their tests. Acceptance
still depends on exact compilation, negative tests, review, and conformance.

### Verifier Trust

A dialect descriptor cannot safely grant arbitrary native execution merely by
naming a verifier. Verification should be tiered:

1. A small built-in structural checker validates canonical encoding, bounds,
   references, and descriptor closure.
2. Declarative constraints run in a bounded, portable verifier language.
3. More complex analyses run in a sandboxed portable module under explicit
   resource limits.
4. Final machine loading uses only the fixed validator for the selected
   terminal profile.

A node executing a program need not load or trust every high-level dialect
compiler. It needs only the final program closure and machine profile. An
auditor or builder that wants to validate source provenance retrieves the
higher-level IR, dialects, and transformation evidence separately.

## Lowering As A Content-Addressed Process

Each lowering stage should consume immutable inputs and return a detached
candidate result before publication.

~~~text
Lower(
    input_ir_cid,
    pass_pipeline_cid,
    conversion_target_cid,
    explicit_build_inputs
) -> {
    output_ir_cid,
    generated_blocks,
    required_blocks,
    diagnostics,
    source_map_cid,
    transformation_receipt
}
~~~

The result should be validated against exactly its reported closure, following
the same principle as `AssemblyResult`. An undeclared dependency must not be
accidentally satisfied by unrelated blocks already present in a caller's
store.

### Transformation Receipts

A transformation receipt can retain:

- input and output root CIDs;
- exact dialect and pipeline CIDs;
- compiler or executor identity;
- declared options and resource bounds;
- source-map root;
- diagnostic root;
- conformance-suite identities; and
- an optional signature by the proposing compiler or accepting builder.

This receipt establishes provenance. It does not mathematically prove that the
lowering preserved semantics. Independent lowering, differential execution,
proof-producing passes, or accepted tests provide stronger evidence.

### Determinism And LLMs

LLMs can participate throughout the language stack:

- designing dialects;
- generating definitions and rewrite rules;
- writing compiler implementations;
- translating existing code into DSL source;
- generating application source;
- proposing optimizations and migrations;
- explaining failed legalization; and
- producing tests and proof candidates.

Their role is not merely advisory. They can author consequential artifacts.
The trust boundary is that LLM output is a candidate until an agent accepts
exact content under the required checks.

The preferred routine compiler path is deterministic because reproducibility
is valuable. If an LLM remains in a compilation or repair loop, the resulting
source, IR, compiler changes, prompts or context commitments, outputs, and
acceptance evidence must be retained explicitly. Content addressing makes a
nondeterministically generated artifact stable after generation; it does not
make the generation process deterministic or correct.

## Example Progressive Lowering

The following syntax is illustrative. It demonstrates retained meaning, not a
selected language.

### Application Dialect

~~~text
order.fulfill %order {
    require order.valid
    obtain accounting_record
    obtain human_approval
    obtain carrier_commitment
    deliver
}
~~~

At this level, a verifier can check application-specific invariants and issue
domain-specific diagnostics.

### Shared Workflow And Effect Dialects

~~~text
workflow.program @fulfill_order(%order) {
    %accounting = effect.request
        protocol = cid("<accounting-observation-protocol>")
        capability = !cap.requirement<cid("<accounting-read-class>")>
        input = %order

    %a = workflow.await %accounting {
        observed(%evidence) { evidence.accept %evidence }
        denied(%reason)     { workflow.fail %reason }
        uncertain(%record)  { workflow.reconcile %record }
    }

    %approval = effect.request
        protocol = cid("<human-approval-protocol>")
        input = %a

    %b = workflow.await %approval { ... }
    ...
}
~~~

The complete workflow remains one program. Operations identify outside
authorities without claiming that those authorities will act.

### Portable Control Dialect

~~~text
%request = data.record {
    protocol = cid("...")
    run = %run_context
    transition = %transition_context
    payload = %encoded_order
}

%continuation = control.capture @after_accounting, %state
machine.suspend %request, %continuation
~~~

High-level alternatives have become explicit control, state, request, and
continuation construction.

### Terminal Grid Machine

The final stage lowers the portable operations into imported opcode modules,
predecessor-linked events, a control table, and a program descriptor. A
notional future assembly fragment might be:

~~~asm
.import constant = cid("<constant-module-CID>")
.import request-new = cid("<request-constructor-module-CID>")
.import effect-await = cid("<effect-suspension-module-CID>")

.label text("request accounting")
    constant     cid("<accounting-observation-protocol>")
    request-new
    effect-await
~~~

This is not current v1 syntax or a selected production profile. In particular,
the current v1 self-hosting profile does not yet combine all desired workflow
and effect behavior. The example shows the expected direction of lowering.

## Legality Model For Grid

Every compilation stage should publish a conversion target. Candidate target
classes include:

### Application Analysis Target

Allows application and shared dialects but rejects:

- unknown operation definitions;
- ill-typed regions or values;
- undeclared effects;
- missing uncertainty handling; and
- authority claims unsupported by admitted evidence forms.

### Shared Workflow Target

Rejects application-specific operations after their meaning has been lowered.
It permits only selected shared semantic dialects and explicitly admitted pure
computation operations.

### Portable Machine Preparation Target

Rejects unresolved roles, promises, abstract schema operations, high-level
workflow control, and implicit type conversions. It requires explicit state,
control, effect requests, continuations, and resource charges.

### Executable Machine Target

Admits only the exact selected Grid machine profile. Full conversion must fail
if any unknown, partial, bridge, or high-level operation remains.

### Conditional Legality Examples

An operation may be legal only if:

- its protocol reference is a defined CID;
- its operand schema equals the protocol's admitted schema;
- its required capability class is declared by the program;
- its continuation region is serializable;
- its resource bound is statically finite;
- its integer type is supported by the selected profile;
- its branch targets remain within the selected region; or
- its confidentiality label permits the selected deployment projection.

These conditions turn vague compiler expectations into executable build
contracts.

## Relationship To Grid Assembly

The dialect framework does not replace Grid assembly. It explains what should
exist above it.

`gridasm` remains useful for:

- exact human-readable inspection of final portable code;
- assembler and disassembler fixed points;
- machine-profile tests;
- conformance vectors;
- low-level debugging; and
- compiler-output comparison.

It should not become the normal authoring language for complex workflows.
Forcing domain logic into raw assembly would discard the very structure the
dialect stack is intended to preserve.

The relationship is:

~~~text
rich source and dialect IR
    -> retains intent, types, roles, invariants, and source maps

canonical Grid assembly
    -> readable final-machine notation

program descriptor and closure
    -> authoritative executable identity
~~~

Disassembly from machine code can reconstruct canonical assembly. It cannot
uniquely reconstruct the original high-level dialect operations, names,
comments, or abstraction choices. A source-map or provenance link can recover
the retained richer representation when it exists. An LLM can propose a
higher-level reconstruction when it does not, but that reconstruction is an
inference, not an inverse compiler guaranteed by theory.

## CAS And CARv2

Every source, dialect, IR, rewrite, and program artifact can live in CAS, but
they should not all be forced into one closure.

Useful package classes are:

| Package | Root and purpose |
| --- | --- |
| Source package | Source, language environment, imports, and authorship provenance |
| IR package | One rich IR root plus exact dialect and verifier dependencies |
| Build package | Input, pipeline, output, source maps, diagnostics, and receipts |
| Program package | One descriptor and its exact executable closure |
| Continuation package | One suspended run closure for migration or recovery |

CARv2 can transport each exact closure. It remains a container, not the
semantic authority. The relevant source, IR, build, program, or continuation
root identifies meaning.

Live bearer capabilities, private keys, secrets, and mutable private run state
must not be placed in a generally distributed program package. Static
capability requirements are safe to retain in the program image; actual grants
arrive as explicit run inputs under local policy.

## WebAssembly As An Optional Component

The proposal suggests using a deterministic WebAssembly subset for pure
computation rather than inventing arithmetic instructions. That is plausible,
but it is orthogonal to the dialect architecture.

Potential advantages include:

- mature validation and tooling;
- multiple implementations and hardware backends;
- a structured control model; and
- a compact portable representation.

Costs include:

- specifying a deterministic subset and resource model;
- excluding or canonicalizing floating-point edge cases;
- integrating content-addressed imports and Grid values;
- preserving source maps across another representation;
- sandbox and implementation complexity; and
- a semantic mismatch with durable effects, promises, capabilities, and
  continuations.

WebAssembly should therefore be evaluated as one portable compute dialect or
opcode-module payload, not assumed to be the entire Grid machine. The current
typed-CBOR microcode remains a valid reference point while independent
representations are compared through conformance vectors.

## Security And Authority Boundaries

Stacked dialects improve organization but also create new trust surfaces.

### Dialect Confusion

Human-readable names are not identities. A module must bind every operation,
type, interface, and rewrite to exact descriptors. Two dialects may both name
an operation `send` while defining incompatible authority and failure rules.

### Malicious Verifiers And Rewriters

Downloaded dialect tooling is code. Builders must execute it in bounded,
sandboxed environments and verify its declared dependencies. Final executors
should not need high-level compiler code merely to run an accepted program.

### Optimization Across Effects

An optimizer must not duplicate, eliminate, reorder, or speculate across
effect and acceptance boundaries unless the exact protocol proves that
transformation valid. Pure-operation rewrites and effectful-operation rewrites
need different interfaces and tests.

### Confidentiality

Rich workflow IR may contain more organizational structure or private policy
than a participant should receive. Role projections can be generated from the
authoritative workflow, with source commitments or selective-disclosure proofs
linking them to the whole. The final program closure for a particular executor
must contain only what that executor is authorized to retrieve.

### Resource Exhaustion

Parsing, verifying, rewriting, and canonicalizing untrusted IR all require
explicit bounds on bytes, nesting, regions, operations, rewrite steps, and
diagnostic output. A valid dialect must not imply an unbounded verifier.

## Testing And Qualification

A dialect framework needs more than happy-path compiler tests.

### Definition Tests

- canonical dialect-descriptor encoding;
- duplicate name and identity rejection;
- missing dependency rejection;
- positive operation examples;
- negative operand, type, attribute, and region vectors;
- bounded verifier behavior; and
- generated documentation and binding consistency.

### Rewrite Tests

- one rule at a time on minimal inputs;
- overlapping-rule determinism or explicit priority;
- termination bounds;
- preservation of source locations;
- correct type materialization;
- refusal of unsupported cases; and
- no unauthorized movement across effect boundaries.

### Pipeline Tests

- full conversion leaves only target-legal operations;
- partial conversion declares precisely what remains;
- undeclared dialects fail closed;
- exact input closure is sufficient;
- unrelated caller-store blocks cannot satisfy omitted dependencies;
- repeated deterministic compilation yields the same root; and
- independent implementations produce identical canonical outputs where
  exact identity is required.

### Semantic Tests

- differential execution across independent VMs;
- deterministic replay of pure transitions;
- suspension and matching-observation resumption;
- crashes before and after effect attempts;
- capability denial, expiry, wrong subject, and wrong object;
- uncertainty and reconciliation;
- competing transition candidates and local acceptance;
- continuation migration between processes and nodes; and
- program upgrade with explicit state migration.

### LLM Generation Tests

- English requirement to DSL source;
- existing implementation to proposed DSL source;
- compiler diagnostic to repaired source;
- dialect definition to generated negative tests;
- independent LLM reconstructions compared for disagreements; and
- adversarial prompts that attempt to omit capabilities, evidence, or failure
  branches.

The meaningful measurement is not whether generated text looks plausible. It
is the rate at which proposed artifacts compile, pass exact validation, match
accepted scenarios, and survive independent review.

## Risks

### Framework Scope Creep

Reimplementing all of MLIR would become a compiler-infrastructure project
larger than the runtime it is meant to support. The first Grid framework
should implement only the operation shape, declarative constraints, exact
imports, legality, and simple rewrites needed by one end-to-end DSL.

### Dialect Proliferation

Cheap DSL generation can produce many nearly identical dialects with subtle
incompatibilities. Content addressing prevents silent mutation but does not
create useful interoperability. Shared interfaces, explicit imports, reuse
metrics, and promotion rules are still required.

### Premature Common Semantics

A universal workflow or promise dialect designed before real applications may
freeze the wrong abstractions. Application dialects should first demonstrate
repeated patterns. Shared dialects should absorb only mechanisms proven common
across several domains.

### Identity Churn

If documentation, debug names, or incidental source layout enter executable
descriptors unnecessarily, harmless edits will change program identity.
Semantic, diagnostic, and presentation artifacts need explicit boundaries.

### Unsound Rewrites

A locally well-formed output does not prove semantic preservation. Rewrites
can lose failure cases, evidence links, authority constraints, or accounting
effects while still producing valid machine code.

### Debugging Across Levels

Without composed source maps, an execution failure will collapse back into a
machine event and lose its domain explanation. Every rewrite must either
preserve mappings or state explicitly why it cannot.

### LLM Plausibility

LLMs are effective at generating boilerplate, grammars, examples, and
compilers, but they can create mutually consistent-looking definitions and
tests that share the same mistaken assumption. Independent implementations,
negative tests, adversarial review, and retained provenance are essential.

## MLIR Dependency Versus A Small Go Framework

Using the actual MLIR implementation and borrowing its architecture are
different choices.

| Concern | Actual MLIR | Small Grid-native framework |
| --- | --- | --- |
| Implementation | Large C++ compiler infrastructure | Focused Go plus portable Grid modules |
| Existing dialect ecosystem | Extensive | Initially none |
| Performance optimization | Mature | Minimal at first |
| Dynamic domain semantics | Possible but compiler-centric | Designed around content-addressed definitions |
| CAS identity | External integration required | Native design premise |
| Durable effects and promises | Not standard semantics | Central shared dialects |
| Capability authority | Not a core concern | Explicit two-plane boundary |
| Mobile continuation model | Not a core concern | Terminal runtime requirement |
| Bootstrap size | Large | Can remain deliberately small |

The recommendation is to implement a small Grid-native framework and use MLIR
as a design reference. Interoperation with MLIR can still be added later for
compute-heavy domains or existing compiler pipelines.

## Proposed Implementation Sequence

### Phase 0: Freeze The Boundary

Document these invariants before code:

1. High-level dialect tooling is not required by a final executor.
2. Effects lower to request, suspension, and evidence consumption—not hidden
   host calls.
3. Capability requirements do not confer authority.
4. One workflow may span several autonomous participants.
5. Full machine conversion rejects every unknown operation.
6. Names are diagnostic; exact descriptors are identities.
7. Source, rich IR, executable image, and run state remain distinct roots.

### Phase 1: Generic Grid IR v0

Implement one canonical rich-IR module encoding with:

- operation-definition CIDs;
- typed operands and results;
- attributes;
- nested regions and blocks;
- canonical local value and block references;
- source locations; and
- strict structural limits.

Support parsing, canonical encoding, exact round trips, and graph/text
rendering. Do not add arbitrary rewrite execution yet.

### Phase 2: Declarative Dialect Definitions

Implement the smallest definition language needed for:

- operation signatures;
- type constraints;
- required attributes;
- region counts and terminators;
- declared effect class;
- required interfaces; and
- positive and negative vectors.

Define two tiny dialects using data alone: a pure example domain dialect and a
small portable compute dialect.

### Phase 3: Legality And Rewriting

Add:

- exact conversion-target descriptors;
- legal, illegal, unknown, and conditionally legal operations;
- bounded local rewrite patterns;
- explicit type conversions;
- analysis, partial, and full conversion modes; and
- transformation receipts.

Require full conversion into the existing v1 computation profile for one pure
program.

### Phase 4: First Domain DSL

Choose one narrow domain with nontrivial validation but no external effects.
Build the complete chain:

~~~text
source
    -> application dialect
    -> shared data/control dialects
    -> current gridasm/v1
    -> program descriptor
    -> execution and exact result
~~~

Compare the generated program against an existing implementation and retain
source maps through the final machine trace.

### Phase 5: Typed Effects And Capabilities

Define the production successor to the current experimental profiles with:

- effect-protocol CIDs rather than free-form effect names;
- static capability-class requirements;
- request and observation correlation;
- serializable continuations;
- denial and uncertainty branches; and
- reconciliation semantics.

Then add the shared `workflow`, `effect`, `cap`, and `evidence` dialect subset
needed for one durable workflow.

### Phase 6: Whole Long-Running Workflow

Compile one complete workflow into one program image. Demonstrate:

- process shutdown and recovery;
- continuation migration to another node;
- autonomous controllers at several effect boundaries;
- locally accepted signed evidence;
- uncertainty and reconciliation;
- optional role projections; and
- no continuously resident process while suspended.

### Phase 7: Independent Implementation

Implement either the generic IR verifier, legality engine, one lowering pass,
or the terminal runtime independently. Compare exact roots and classified
failures. Shared code alone cannot establish that the specifications are
implementation-independent.

### Phase 8: Self-Hosting Only Where Useful

After the definitions and rewrite semantics stabilize, consider expressing:

- the dialect-definition compiler;
- the legality engine;
- selected rewrite passes; or
- a source-language compiler

as portable Grid programs. Self-hosting should reduce the trusted bootstrap or
improve mobility; it should not be pursued merely for symmetry.

## Decisions Recommended Now

1. Adopt stacked dialects as the working model for plural application DSLs.
2. Keep a rich typed workflow representation above terminal Grid machine code.
3. Use one universal structural operation model across rich dialect levels,
   while allowing final machine events to retain their optimized timeline
   representation.
4. Define dialects, operation constraints, conversion targets, and pass
   pipelines as content-addressed artifacts.
5. Require full legality against an exact machine-profile CID before execution.
6. Keep external effects in the capability-mediated effect plane.
7. Treat one whole workflow as one program unless there is a separate reason
   to define independent programs.
8. Treat LLMs as artifact authors whose outputs can be accepted—not merely as
   advisors and not as semantic authorities.
9. Keep reference interpreters subordinate to specified semantics and
   conformance evidence.
10. Evaluate restricted WebAssembly only as an optional compute dialect or
    opcode representation.
11. Build a small Grid-native framework before considering an MLIR dependency.

## Grid IR v0 Experiment Decisions

The first implementation slice under `gridir/` makes several earlier choices
concrete without claiming that they are final for later profiles:

- one canonical module block is the v0 global identity boundary;
- depth-first preorder block and operation ordinals provide local references;
- type, operation, dialect, pass, pipeline, and legality descriptors are exact
  content-addressed Grid-CBOR objects;
- operation and type definitions do not backlink to dialect manifests, avoiding
  a content-address cycle;
- each pass links content-addressed local rewrite patterns executed by a
  deterministic portable interpreter under the pipeline's rewrite bound;
- native lowering code is optional and is tested against the same exact pass
  as a differential accelerator rather than serving as semantic authority;
- lowering produces a detached terminal module, v1 image, composed source map,
  and transformation receipt; and
- exact-closure validation occurs before materialization.

The pure order-calculation example deliberately stops at the rich-IR-to-machine
boundary. It now exercises the smallest portable rewrite language needed for
local operation replacement, but does not yet select a surface syntax or a
language for general rewrite-side computation. Those remain separate
experiments rather than hidden parts of v0.

## Open Questions

- At what size or collaboration boundary should a later profile replace the
  v0 single-module block with canonical Merkle regions?
- Do preorder local ordinals remain sufficient once independently edited
  regions and richer cyclic control flow are admitted?
- Which constraints beyond exact signatures, attributes, effects, regions,
  terminators, and local equality guards justify a portable verifier language?
- When should a rewrite remain a declarative local pattern, and when should it
  invoke a portable opcode module or ordinary Grid program?
- How is semantic-preservation evidence attached to a lowering receipt?
- Which high-level artifacts enter a source or audit package but remain outside
  the executable closure?
- How are confidential role projections linked to a complete workflow without
  revealing the complete workflow?
- When do repeated application operations justify promotion into a shared
  dialect?
- How do dialect compatibility families relate exact descriptor CIDs to pCID
  protocol roles?
- Which current v1 operations belong in a production compute dialect, and
  which are bootstrap conveniences?
- Should a terminal machine descriptor name the rich IR root or only retain an
  optional provenance link?
- How are program upgrades and state migrations expressed across dialect and
  machine-profile changes?

## Final Synthesis

MLIR validates the architectural intuition that many DSLs do not require many
unrelated compiler stacks. They can share a structural substrate, verification
model, conversion framework, and progressively lower-level dialects while
retaining domain meaning as long as it remains useful.

Grid adds requirements that ordinary MLIR does not solve:

- exact content identity for languages and semantics;
- deterministic portable execution across machines;
- durable continuations and human-speed runs;
- autonomous participants with no universal accepted head;
- promise-theoretic distinctions among requests, claims, observations, and
  assessments;
- capability-mediated authority;
- replay that never repeats external effects;
- retained provenance, accounting, trust, and acceptance evidence; and
- migration across organizational and hardware boundaries.

The resulting model is:

~~~text
many surface DSLs
    -> many application dialects
    -> a small family of shared semantic dialects
    -> one exact terminal machine profile
    -> one portable content-addressed program image
    -> many durable run instances
    -> bounded execution on eligible nodes
    -> autonomous controllers at effect boundaries
~~~

This is neither one language for everything nor an uncontrolled collection of
unrelated languages. It is a content-addressed language workbench whose common
contract becomes narrower and more executable at each lowering step.
