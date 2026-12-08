# Promise-native microarchitecture: lifecycle and authority proposal

Status: proposed, non-normative, not an accepted wire protocol or an ISA
definition. Governing open decision: stack item 1796587742062172819.
Preserve all frozen v0/v1/v2 identities. This proposal does not satisfy or
close the complete stack acceptance item. The owner directed on 2026-12-06
that cryptography be selectable per application, and that the manufacturing
example represent CD International buying upstream parts and materials and
making cable assemblies itself.

## Latest owner-directed constraints (2026-12-08)

See [Agent-issued promise economy and meta-assembly direction](agent-economy-and-meta-assembly.md).
The owner endorsed separating provider requests from result-handling
continuations, enumerating irreducible deterministic primitives, and
agent-issued exchangeable capability promises with local rates as a
proxy for trustworthiness. The older proposed reducer signature below
is historical: do not carry mandatory budget, remaining fuel, a
universal currency or built-in economic accounting into the new general
microsequencer. Local execution protection is distinct from economics.
AMDASM is a candidate precedent for a definition-driven Gridasm
meta-assembler, not a selected syntax or protocol.

## Evidence and scope

Run [47720131116](https://github.com/stevegt/gridspec/actions/runs/47720131116)
passed all prior checks, repository-wide Go tests and vet, the eleven-node
generated Go baseline (85.26 s), the three-ISA reference-node network
(1.35 s), and the concurrent horizontal network (0.61 s). The latter verified
both signed request receipts before release, B then A local acceptance, and
durable retirement. It uses simulated effects and a test-only barrier.

The experiments establish a useful substrate, not the production
micro-ISA. In particular, the current v2 reference implementation binds
roles to raw Ed25519 key CIDs and its frozen detached signature signs the
binary object CID. Those bytes and their interpretation must not change.
The horizontal fixture similarly uses that experimental signature
implementation, two fixed slots, a separate head and a portable Boolean
retirement predicate. It is not a complete promise lifecycle, durable
outbox, arbitrary graph, or crypto-agility demonstration.

## Distinguish objects, claims and local decisions

A promise is voluntary behavior described by an agent, not a remote
instruction that another agent is obligated to execute. A promise may
be standing, conditional, reusable, directed, or advertised. Offering,
selection and acceptance need not be distinct network messages; some
applications may omit a phase entirely or implement it in local policy.
A recipient's reliance is itself a local decision, not mutation of the
promisor's promise. Never infer a promise from a bare request or reply.

The following are logical shapes, not assigned CBOR tags, slot order,
schema, protocol CIDs, or opcode names:

| Object or event | Proposed information and meaning |
| --- | --- |
| Promise | Promisor principal, audience/scope, promised behavior protocol and terms, conditions, validity, optional evidence and economic terms. Immutable statement of intent. |
| Solicitation | Request for potential promises; desired behavior, constraints and correlation identity. No authority to compel an offer. |
| Offer | Communicated promise reference and applicable terms; may reference a solicitation. |
| Selection | Local decision referencing candidate offers and selected policy. It does not itself bind a provider. |
| Acceptance | Recipient's decision to rely on specific terms, or counter-promise where required; references selected offer and agreed terms. |
| Capability | Explicit authorization to a subject for a protocol, resource, scope, limits and validity, with delegation constraints. A promise alone need not grant authority. |
| Invocation | Request to exercise a specific promise, referencing exact promise/terms, authorization, parameters and unique invocation identity. |
| Attempt | Provider's own accepted decision and attempt identity, linked to invocation. A repeated attempt is not the same as a repeated delivery. |
| Observation | Signed claim about an invocation or attempt, with evidence references, observer and provenance. A provider or third party can observe; neither is automatically correct. |
| Assessment | An agent's conclusion about a promise or invocation, referencing evidence and policy. Kept/broken/unknown/disputed are potential conclusions, not a global status. |
| Reconciliation | Further investigation, evidence, or explicit remediation. An unknown effect must not cause an automatic new physical attempt. |
| Settlement | Separate payment, accounting, resource or compensation promises, where applicable. |
| Amendment/withdrawal | New signed statement referring to earlier terms; does not erase accepted history. Its effect on existing commitments depends on terms and local policy. |
| Retirement | Local application instruction's completion decision, potentially before or after settlement. |

Every event has a protocol identity, immutable body, issuer/observer where
applicable, and explicit causal references. Logical principal identity,
credential, signature, signed statement, observation and local acceptance
are different objects. A valid signature proves possession/control of
a credential under an accepted verification procedure, not the truth of
the signed claim or authority to perform an arbitrary operation.

Use content identity for exact bytes, not for deducing semantic equivalence.
A stable invocation ID must distinguish two intentional invocations of the
same terms/parameters, while duplicate delivery preserves the same ID.
A new attempt ID references the invocation and prior attempts/observations.
Provider-side durable deduplication and explicit reconciliation are needed;
an exactly-once physical effect cannot be promised by CAS alone.

The lifecycle is a graph, not an enum or universal linear state machine.
Examples: one promise can have many invocations; competing offers can
expire independently; an observer can dispute a provider's claim; two
agents can assess the same evidence differently. Local decisions append
rather than overwrite history. Expiry and timeout depend on explicitly
accepted time evidence and policy, not a global wall clock. Silence is
not proof of failure or absence of an attempt.

## Cryptographic agility is an architectural requirement

Do not add Ed25519, RSA, ECDSA, ML-DSA, or a particular signature size or
key encoding to the general microsequencer. Do not require a single
algorithm for every application or conflate an agent with one key.

Separate four layers:

1. Signature protocol identity: content identity of exact message/domain
   separation, canonical encoding, key format, signature format, algorithm
   and parameters, verification behavior and limits.
2. Implementation identity: an executable or authorized local adapter
   qualified against that exact protocol. Multiple implementations may
   realize one protocol; a CID establishes identity, not trust or correctness.
3. Principal and credential authority: local policy identifies a principal,
   its acceptable credentials, credential purpose, delegation, time/scope
   limits, rotation and revocation evidence. Stable principals need not
   change when they rotate credentials.
4. Application acceptance policy: local application selects allowed
   signature protocols, trusted verification implementations, credentials
   and any multiple-signature/threshold requirements for each purpose.

An illustrative detached signature descriptor identifies the signature
protocol, credential, signed statement, context/purpose and signature
bytes or their block. The protocol specifies a domain-separated canonical
transcript that commits to the protocol and credential identities, statement
identity and relevant application/purpose context. The signature bytes
are outside that transcript to avoid self-reference. A verification
request binds all of these inputs; the verifier produces a typed result
or a trap. Untrusted claims never expand the receiving policy's allowlist,
choose its trusted verifier, or silently fall back to a weaker algorithm.

The trusted local policy must be explicit input to an activation. A local
bootstrap root can be installed out of band (a trusted executable plus
pinned policy and credential roots). Policy changes are authorized local
events, retained with the historical decisions they affect. The historical
verifier evaluates the recorded policy/implementation and evidence; a
current revocation decision may constrain future use without rewriting
the fact that an earlier decision was made. How to handle newly discovered
compromise, trust changes and retroactive assessments is application policy.

Verification may run as a bounded pure module. A remotely supplied
verification claim is only evidence, and needs its own independent trust
basis; do not recurse indefinitely through self-authenticating verifiers.
Signing is authority-mediated: microcode submits an intent, and an authorized
signer holds the key in a local process, HSM or remote signing service.
Private key material and randomness are never serialized as computational
state or published in CAS. Replay consumes recorded signed output and does
not sign again; nondeterministic signature bytes may differ between new
attempts. A signing capability is restricted by purpose, message scope,
credential and limits. Trusted signing authority validates the request,
not merely the caller's choice of algorithm.

Treat authentication of inbound events, verification of a proposed local
acceptance, and authority to invoke an external service as distinct checks.
A verification success cannot grant permission. The local acceptance
mechanism must itself use the selected trusted verifier, not a hidden
Ed25519 check at the head pointer. A transport may authenticate or encrypt
messages under a different protocol than the application signature.
Neither is a substitute for the other.

Hash agility is related but separate. Changing hash/codec or canonical
bytes changes a CID; migration needs explicit alias or equivalence evidence,
never reinterpret an old CID. Existing wire/hash identities are immutable.
No new signature protocol is selected by this document.

### First crypto experiment

Use two independently defined signature protocols in a test-only adapter
(e.g. Ed25519 and ECDSA P-256/SHA-256 with exact transcript and signature
encoding rules). Use standard library implementations, ephemeral keys,
explicit protocol identity and a pinned local policy. Do not promote either
to the new ISA. Exercise app A accepting only the first and app B accepting
only the second, both on one generic acceptance path. Test wrong protocol,
credential, purpose, subject, signature, verifier selection, policy
substitution, downgrade, duplicate replay, unsupported protocol and
authorized key rotation. Test multi-signature requirements without
silently interpreting OR as AND. No generic wrapper may bypass the
configured allowlist by invoking the old v2 helper. Record exact policy
and implementation choices and bound verification work. The existing
v2 Ed25519 fixtures remain unchanged.

## Candidate low-level execution boundary

In the bit-slice analogy, the application ISA defines operations and
microcode; a horizontal control word selects independent datapath actions;
the microsequencer decides which control words become eligible. Here a
control word may describe several independent content-addressed actions,
not electrical control bits. A continuation names an executable, input
bindings, dependencies, eligibility policy and a local instance identity.
A dependency is a typed expected input with correlation, authority and
matching rules; it is not just a missing reply slot.

An illustrative frontier contains a selected microprogram/ISA identity,
an instance identity, immutable bindings, accepted evidence references,
pending/eligible continuations, issued intents and retirement/terminal
records. Canonical ordering is by explicitly defined complete CID bytes,
or declared operand order when semantic; never map iteration or network
arrival order. The exact format and how to express graphs with cycles
remain open. Repeated activations get distinct instance identities; do
not use cyclic hash references to represent loops.

Candidate sequencing boundary:

    reduce(definition, frontier, accepted-input, pinned-policy, limits)
        -> candidate frontier, eligible continuations, outgoing intents
           or explicit trap

The pure reducer has no network, secret key, wall clock, mutable global
head or physical effect interface. Accepted-input includes exact evidence
and local authorization/assessment references; ingress validation and
semantic acceptance are separate from mere receipt. Bound execution,
graph/edge counts, payload and CAS reads, signature verification work
and message output. Missing dependencies suspend or explicitly trap by
policy; malformed, unauthorized or over-budget inputs cannot advance
the accepted head. Uncertainty about an effect is an explicit outcome,
not a deterministic interpreter crash. The proposal has no selected
final trap encoding, metering or scheduling fairness policy.

The local authority reviews and accepts a candidate using compare-and-swap
against its preceding head. The accepted transition commits to its
definition, previous and next frontier, input/evidence, applied policy
and limits, and durable outgoing intents. A dispatcher acts only on
accepted intents; crash-safe outbox/retry must derive from that acceptance,
not from a transient return value. Deduplicate deliveries at the receiver.
Do not perform a network action inside deterministic replay.

The sequencer should be ignorant of offer-selection strategy, signature
algorithm, application instruction names, manufacturing, and currency.
Signing and verification, CAS retrieval, and effect invocation may be
ordinary selected modules/services, with separate authority mediation
where required. The sequencer supplies only the eligibility and local
acceptance machinery that cannot safely be implemented as a side effect
of an arbitrary untrusted module.

## Initial primitive disposition (proposal, not removal from v2)

Inventory is against protocols.go's frozen v1 operations and the v2 host
actions and runtime boundary. Grouped names below enumerate the current
v1 module families; retain exact identities for the existing baseline.
"Lower" means express in a selected module or microprogram, not delete
working implementations. "Decompose" means split a mixed semantic
operation at a deterministic/authority boundary. This classification
needs qualification before selecting a smaller production primitive set.

| Existing operations | Candidate disposition |
| --- | --- |
| constant, dup, drop, swap | Lower stack representation to immutable binding/value operations; keep constant/binding capability. |
| local-get, local-put, global-get, global-put | Decompose local candidate bindings from authority-controlled acceptance; no ambient mutable global state. |
| branch-if, jump, call, return | Lower to continuation creation, eligibility and explicit dependency/return bindings; retain bounded control expressiveness. |
| int-add, int-sub, int-mul, int-div, int-mod | Lower to selectable pure arithmetic modules; machine must support exact bounded computation, not require one numeric representation. |
| bool-not, bool-and, bool-or, equal, compare | Keep pure predicate/value comparison functionality; investigate smallest representation. |
| list-new, list-append, list-len, list-get, list-sort, list-concat, list-unique | Keep structured immutable value construction/access; lower composite operations where cost is explicit. |
| bytes-len, bytes-at, bytes-slice, bytes-concat, bytes-search, bytes-prefix, bytes-compare | Keep bounded byte access/construction; lower search/prefix/comparison where suitable. |
| text-encode-utf8, text-decode-utf8, text-lines, text-len, text-find, text-slice, text-prefix, text-strip-prefix, text-suffix, text-strip-suffix, text-split | Lower to encoding/text libraries with exact protocol semantics. |
| json-quote, json-unquote, value-source-parse, values-source-parse, decimal-format, decimal-parse, hex-encode, hex-decode | Lower assembler/source conveniences to portable libraries. |
| cid-format, cid-parse, cid-compare | Keep exact identity comparison; lower textual forms to selected codecs. |
| cbor-encode, cbor-decode, cbor-array, value-encode, value-decode, cid-raw, cid-dag-cbor, cid-grid, grid-envelope | Decompose canonical construction, codec/hash selection, and storage authority. Retain selected exact codecs; do not force every app to use an implicit signature/hash policy. |
| v0 effect-request; v2 request | Decompose promise selection, authorization, accepted intent, invocation, observation, and assessment. |
| v2 continue, handoff, halt | Lower to continuation eligibility, explicit delegation and a local retirement predicate; remove fixed four-action switch from candidate new core only. |
| v2 roles, capabilities, signing, verification, continuation/head and transfer | Decompose explicit principals, credential policy, authorization, immutable candidate frontier, local acceptance, and scoped transport/retention. Preserve frozen implementations. |

Do not conflate replacing an opcode with removing the corresponding
capability. A portable low-level substrate still needs exact data
representation, bounded computation and explicit authority boundaries.

## Manual lowering A: distributed arithmetic with competing offers

The following is pseudocode to expose necessary data/control edges, not
gridasm syntax. An instruction SUM(a,b) solicits two compute providers.
The recipient selects one promise using its own predicate; a provider
may use a stack or register ISA internally. An offer is not an invocation.

    word 0:
      bind invocation-context and desired sum protocol
      construct solicitation
      accept intents {send solicitation to P, send solicitation to Q}
      enable independent offer-observation continuations P, Q
    word 1 (each offer):
      resolve offer, verify under selected local policy
      assess scope, terms, provider evidence
      bind eligible offer
      enable selection when selection predicate permits
    word 2:
      evaluate selection policy on accepted offers
      accept reliance on selected promise/terms
      obtain/check scoped authorization if required
      construct unique invocation
      accept outgoing invocation intent
    word 3 (provider):
      verify request under provider policy; authorize invocation
      durably accept attempt identity and run local selected arithmetic ISA
      sign observation of result; accept outgoing evidence intent
    word 4 (caller):
      match evidence to invocation/attempt
      verify signature and authority under caller's selected policy
      evaluate result/terms evidence predicate
      accept local assessment
      retire SUM if satisfied; otherwise enable reconciliation or a new
        explicitly authorized invocation

Selection need not wait for both offers; the executable eligibility
predicate determines that. An unselected provider must not be invoked
merely because an offer arrives. The caller may use one crypto protocol
for procurement-like reliance and another for local arithmetic evidence
if its pinned policy permits. Use two concrete crypto protocols in the
first implementation proof, not two aliases for Ed25519.

## Manual lowering B: CD International procures materials and makes assemblies

CD International sells finished coaxial cable assemblies. It purchases
upstream connectors, bulk cable and other components/materials and
performs assembly itself. The proposed scenario is illustrative and not
a statement of existing ERP, production or purchasing policy.

    customer order -> quote/accept -> allocate inventory -> procure shortages
        -> receive/assess incoming material -> schedule -> assemble in-house
        -> inspect/test -> package -> ship -> invoice/settle

    word P0 (procure-materials):
      derive shortages from accepted bill-of-materials and inventory evidence
      issue independent solicitations for connectors and bulk cable
      enable offer observations for each material line
    word P1 (per line, independently):
      verify and assess offers under procurement policy
      select terms, accept reliance, obtain authorization
      accept purchase order invocation intent
      record supplier confirmation as evidence, not physical receipt
    word P2 (per shipment):
      match receiving report to line, lot and invocation
      assess quantity and incoming inspection evidence
      update locally accepted inventory evidence
      enable allocation/production when sufficient acceptable stock exists
    word M0 (assemble, CD International role):
      accept material allocation and production work order
      invoke authorized in-house assembly task/employee/equipment
      observe attempt and produced lot/serial identity
      if status unknown, reconcile physical inventory and work order before
        authorizing another attempt
    word M1:
      invoke inspection/test for the produced lot
      match independently signed inspection evidence
      evaluate application-selected acceptance criteria
      authorize rework as a separate attempt only under explicit policy
      retire assembly when evidence and local acceptance permit
    word F0:
      package and ship using selected carrier promises
      track delivery evidence and invoice/payment promises separately

Customer, purchasing, receiving, production and shipping may have
independent local histories or delegated authority within the business.
Supplier confirmation and payment do not establish material receipt;
assembly completion does not establish customer delivery. Quote,
procure, assemble, inspect and ship can each have distinct completion
predicates. Late material arrivals, partial deliveries, substitution,
rework, and payment settlement are modeled as causally related events,
not overwrites. Purchasing finished cable assemblies is not the scenario.

Compared with v2, both examples use the same underlying evidence-driven
continuation machinery, but do not overload one request/reply pair as
offer, selection, authorization, invocation, completion and settlement.
They require multiple independently pending operations, causal correlation,
explicit choice of promise and authorization, and executable assessment.
The existing v2 tests remain a regression baseline, not proof of these
new lifecycle semantics.

## Implementation sequence and evidence gates

1. Specify and test the crypto-policy boundary on test-only immutable
   statements and acceptance records. Prove two real signature algorithms
   work through the same path and wrong-policy evidence cannot advance it.
   No key material in source or CAS. Preserve old v2 tests.
2. Specify and test a minimal promise/offer/acceptance/invocation/attempt/
   observation/assessment object family and identity rules; run local
   adversarial lifecycle traces for duplicates, conflicts, wrong authority,
   unknown outcomes, expiry/time evidence, and divergent assessments.
   Select exact canonical encodings only after review.
3. Generalize the frontier from two slots to typed continuation dependencies.
   Prove dynamic fork/join, independent eligibility, repeated activations,
   stable invocation correlation and programmable retirement. Compose with
   selected verification/authority policies and immutable local acceptance.
4. Integrate accepted durable message intents, independently owned inboxes,
   deduplication, retry, provider attempt journals, process replacement and
   reconciliation. Run the distributed arithmetic lifecycle and the actual
   upstream-procurement/in-house-assembly workflow as synthetic autonomous
   scenarios, including forced process replacement and out-of-order evidence.
5. Express the full lifecycle as portable microcode, not a mandatory host
   switch over lifecycle names. Add economic services (offers/prices,
   currency exchange, escrow, settlement, trust) as selected modules.
6. Reconcile gridasm syntax and exact ISA identity, verifier, Grid IR, DSL,
   libgrid, WASM and other generated backends. Preserve v2 identities; any
   incompatible profile gets new protocol/ISA CIDs. Require compiled
   artifacts to embed the ordered build-inputs chain in their bytes,
   independent extraction and component/target composition qualification.
   Do not confuse reference Go adapters with generated heterogeneous nodes.
7. Define selected reference sets and actual retention promises, verify
   exact closure and GC behavior, qualify migration separately. Do not
   infer durability of an arbitrary CAS dependency from this proposal.

The next code experiment is step 1, not an expansion of the old Ed25519
journal and not a generalized RPC scheduler. The crypto-policy adapter
may initially be a Go test fixture, but its accepted semantics and
authority boundary must not depend on Go, one algorithm, or a global
registry. Keep every current regression check; distinguish experimental
evidence from locked acceptance. An unexpected or inconclusive result
blocks dependent qualification.

Unresolved: exact canonical wire encoding and trust-root enrollment,
algorithm/credential migration, capability and delegation semantics,
multiple attestations, predicate resource metering and determinism,
concurrent local outbox acceptance, deadlines and clocks, graph ordering
and liveness, policy for late/conflicting evidence, economic redemption,
retention and GC. No accepted decision, new protocol CID, generated
artifact, production promise or migration claim is made here.

## Bounded crypto-policy fixture

TestApplicationSelectedCryptoPolicy implements the first experiment using
the existing canonical v1 Value encoding for explicitly tagged experimental
objects, with no new frozen protocol or change to the v2 signature path.
The protocol descriptors select pure Ed25519 (raw key/signature) and
ECDSA P-256/SHA-256 (uncompressed SEC1 key, DER signature verified by
the standard library). The canonical transcript binds the signature
protocol, credential and statement. The statement binds application,
purpose, stable principal, selected policy, previous accepted statement
or null, and payload. Private keys are generated at runtime and never
stored in CAS. The local trusted adapter table uses descriptive fixture
identities, not purported compiled artifact CIDs; exact executable
provenance is a separate production qualification.

The generic authorization function receives the locally pinned policy
CID separately from the untrusted proof. It checks explicit rules naming
protocol, adapter, credential and principal, then evaluates a bounded
threshold (at most four proofs/rules, bounded key/signature lengths).
There is no algorithm switch or fallback in that function. The trusted
fixture registers the two standard library implementations independently.
The test covers per-app selection, wrong app/purpose/principal/credential,
changed statement/signature, unknown protocol/adapter, mismatched
implementation, threshold AND and OR, duplicate proofs, policy downgrade,
idempotent immediate replay and stale predecessor rejection. A rotation
statement accepted using the previous key names the next policy; the
test explicitly installs that selected root and then rejects the old key.
Historical verification still uses its original policy.

This is an in-memory acceptance-policy component test, not a replacement
for the native atomic journal, not a network/HSM or portable crypto
implementation, not a production credential enrollment or revocation
protocol. There is no automatic policy installation, durable proof
history, resource metering of arbitrary verifier code, rollback protection,
retention, GC or migration claim. Threshold policy counts distinct
credentials, not necessarily distinct human or organizational authorities.
The stable principal in this fixture is a locally trusted raw identity
block, not a new DID format. The algorithm/adapter trust roots are
explicit fixture configuration; the test does not prove their enrollment
or authenticity. CI must pass before any qualification claim.

## Crypto qualification and bounded procurement lifecycle

Run 47884144266 passed TestApplicationSelectedCryptoPolicy (0.01 s) and
all regression checks, including concurrent horizontal network dispatch
(1.47 s). Exact observed experimental protocol descriptor CIDs:
Ed25519 bafkreib3tuajocq5odvmvgp76hnwa4qgc47ublcmt4lhakw2zxxxuliscq;
ECDSA P-256 bafkreiayp2yrckpaf7od5qw6rak7yuatwmq6mhnvkbqpl3ae3t5wqo4m2q.

TestPromiseLifecycleTrace adds one bounded, host-driven procurement
policy oracle on top of the generic crypto-policy fixture. It uses the
same two protocol descriptors and adapter boundaries, independent ephemeral
keys, pinned principal policies, and immutable signed statement and event
payload CIDs. An explicitly selected observer view contains already
validated events and per-actor causal predecessors; applying an event
proposes a new view, never mutating the previous one. The validator
requires prior causal references and an appropriate actor. Exact
statement replay is idempotent; a different signed event cannot reuse
an invocation identity. Neither the view nor the per-actor chain is
a global consensus ledger.

The example is CD International procuring upstream connectors, not
purchasing finished cable assemblies. Two suppliers offer promises; the
buyer selects and relies on one, and only that provider grants authority
for the scoped invocation. A signed time observation constrains expiry.
The provider records an attempt, reports unknown, and cannot retry
until it has explicitly reconciled that attempt with no-effect evidence.
A subsequent claim is assessed differently by provider and buyer;
independent receiving inspection supports the buyer's local kept
assessment. Retirement and settlement are distinct accepted events.
A second intentional invocation of the same standing promise has a new
identity. Tests reject wrong authority, wrong causal references,
unrelated/expired/stale authorization, duplicate invocation, premature
retry and retirement, and substituted evidence signatures.

The event-kind switch is deliberately a small application-specific test
oracle, not a proposed host ISA or mandatory universal lifecycle.
The selected view is in memory, with immutable statement/proof blocks in
the fixture CAS; no persistent view root, atomic installation, portable
assessment program, autonomous network dispatch, actual purchase,
physical attempt, payment, or production capability protocol is claimed.
The synthetic no-effect claim is trusted only according to this fixture's
policy; in production it needs separately qualified evidence and
authority. This fixture does not yet cover general amendment,
withdrawal, revocation, delegated/transferable capabilities, partial
material receipts, actual in-house assembly, or economic settlement.
It is partial lifecycle evidence, not closure of the stack decision.
CI must pass before qualification.

## Bounded general dependency-graph experiment

Run 47889996170 passed TestPromiseLifecycleTrace (0.03 s, 26 accepted
claims) and every regression check. The next fixture, TestCausalDependencyGraph,
replaces the fixed two-slot layout with a bounded graph of up to 32
content-addressed continuation definitions in declared topological order.
Each definition names its executable eligibility predicate, action template,
locally selected crypto policy, and ordered dependency identities.
An instance nonce distinguishes repeated runs of the same graph.

The sequence function consumes a trusted selected graph/frontier and a
candidate completion statement plus its proofs. It authenticates that
statement under the exact policy selected by the issued continuation,
matches it to the intent identity, stores the statement CID as the result
identity, and evaluates portable v1 predicates on typed dependency values
and seen flags. A newly enabled node latches an immutable intent containing
the graph, node, action and exact dependency snapshot. Only new intents
are returned. Subsequent results cannot silently change an issued intent.
An ALL join produces identical intent and frontier CIDs for the same
accepted evidence in either order. ANY may enable earlier and latches the
first qualifying snapshot; convergence of different snapshots is not
claimed. Exact replay is idempotent; conflicting completion needs an
application-defined reconciliation path. A different graph instance cannot
consume the old instance's completion. Malformed graph ordering, duplicate
nodes and invalid predicate results fail closed. Predicate steps and graph
size are bounded.

The synthetic seven-node manufacturing graph procures upstream connectors
and bulk cable, enables in-house assembly only when typed quantity evidence
matches the requirements, then enables inspection. Only passing inspection
enables independent shipping and invoicing; both completions enable a final
retirement action. The graph selects two real signature algorithms through
the qualified crypto policy adapter. The reducer contains no procurement,
manufacturing, lifecycle or algorithm-name switch.

This is a test-only static DAG with dynamically enabled continuations,
not dynamic graph expansion, looping, recursive calls, general invocation
or a final wire format. The supplied frontier is a trusted already-selected
root, not an independently replay-validated journal. Prior result proof
references are not retained in the frontier; proof history and atomic
acceptance/outbox composition must be implemented separately. The return
value represents candidate intents, never authorization to dispatch.
Application lifecycle authority (offer/reliance/attempt/reconciliation)
is still the separate test oracle; portable lifecycle microcode, retries,
late evidence assessment, graph liveness, actual services, process recovery,
compiled artifact provenance, retention, GC and migration are unresolved.
No existing frozen identities change. CI must pass before qualification.

## Signed graph acceptance and recoverable outbox experiment

Run 47894147862 passed TestCausalDependencyGraph (0.04 s) and all
regression checks. The next test composes the bounded DAG reducer with
a separate disk-backed local acceptance journal and the application-selected
crypto-policy verifier, not the frozen Ed25519-only acceptance helper.

TestCausalAcceptedOutbox uses an owner acceptance policy pinned out of band
and an exact graph instance. An acceptance statement commits to its
previous accepted wrapper, before and after frontier, input statement
and proof references, and ordered newly enabled intent CIDs. The wrapper
retains owner proofs. Replay independently verifies the owner policy and
each input proof, recomputes every transition and compares the exact
ordered intent list. Signed but false or incomplete outbox claims fail
closed. History replay is bounded to 33 entries in this 32-node static DAG.
The proof wrapper identity can vary when the owner signs again; the
computational frontier and intent identities do not depend on owner
signature randomness.

The only mutable index is a separate causal-head pointer. Immutable
blocks are persisted by DirectoryStore before synchronized temporary-file
rename and directory sync under its native advisory lock. A stale
candidate cannot replace the chosen head. No additional outbox pointer
or queue write is required for this fixture: replay of the selected chain
derives pending intents, in original acceptance order, minus those
consumed by accepted matching results. Merely constructing or signing a
candidate makes no intent dispatchable. A lost transient sequence return
can be reconstructed by reopening the directory and replaying the head.
The existing v2 and horizontal head files remain unchanged.

The fixture uses ECDSA for the owner's acceptance and both qualified
algorithms for input claims. It tests two initial independent material
requests, unselected proposals, wrong owner, omitted intent, wrong input
proof, stale update, recovery after each acceptance, newly enabled join,
no-op replay rejection, and final empty pending set. It does not implement
transport delivery or acknowledgements, actual process termination,
concurrent network dispatch, physical effects, provider deduplication,
retry scheduling, key rotation within the journal, or rollback protection.
A recovered pending intent may have been delivered already; it must be
retried by stable identity, never assumed not attempted. Pending here
means awaiting an accepted matching result, not proof of nondelivery.
An fsync error after rename may leave an uncertain commit outcome and
requires rereading the selected head; fault injection is future work.

This is a test-only native bounded journal, not a production protocol,
complete authority system, generated artifact, or general promise
lifecycle implementation. Selected graph, owner policy and verifier
adapter configuration remain trusted local inputs; there is no closure
retention guarantee, GC, migration, or power-loss qualification.
Next integrate real node-owned dispatch, provider attempt deduplication,
and process replacement. CI must pass before qualification.

## Autonomous restart and result-replay experiment

Run 47896308053 passed TestCausalAcceptedOutbox (0.25 s) and all regression
checks. TestCausalRestartNetwork composes the signed graph acceptance
journal with a two-container TCP fixture. The owner and materials service
independently construct the same public graph and policy from pinned
public credentials. ECDSA owner acceptance and Ed25519 provider results
use the generic verifier. Private keys are generated for the run and
mounted separately, read-only, mode 0600.

The host launches nodes, observes a durable owner marker after initial
acceptance but before dispatch, SIGKILLs and restarts that container.
The owner reconstructs its two pending intents from its accepted chain.
The provider verifies the owner's signed acceptance chain and exact
pending intent before recording a result. It persists its signed result
and an exclusive per-intent pointer, then pauses before replying. The
host observes the provider marker, SIGKILLs and restarts the provider.
The owner retries the same intent identity; the provider reads and
returns the exact stored result instead of producing another result.
The second pending intent completes independently. The host verifies
exit 137 at both disruptions, final replay and empty outbox, the
unchanged first result, exact result/proof references in the accepted
history, and two distinct synthetic attempt files.

The host only launches, observes, disrupts and stops nodes; no host
messages, replies, state copying or transition choices occur after launch.
The signed acceptance proves the intent was authorized under the
selected owner policy, not that a remote filesystem's head is currently
selected. The test uses existing peer frames with experimental payloads.
It exchanges bounded snapshots of public-only fixture CAS blocks,
not a production disclosure or general closure-transfer policy.

The provider's synthetic operation IS recording the signed result.
There is no separate external physical effect. The exclusive attempt
pointer is synchronized before the chosen disruption; crash during
pointer creation, concurrent provider writers, power loss, effect
before durable result, and indefinite retry are not qualified.
The fixture is a handwritten Go reference process pair, not generated
libgrid agents or a complete heterogeneous application. It does not
claim exactly-once external effects, production recovery, retention,
GC or migration. Reconciliation for genuinely uncertain effects remains
necessary. CI must pass before qualification.

Run 47930202144 failed at package compilation: TestCausalRestartProcess
had an unused local context variable. No test executed in that run.
Remove only the unused declaration and rerun the full unchanged suite;
restart qualification remains pending.

## Runtime continuation creation experiment

Run 47945770522 passed the complete suite, including TestCausalRestartNetwork
(0.93 s). The logs confirm both SIGKILL disruptions and restart, exact
persisted provider result replay, two distinct synthetic attempts, and
an empty recovered outbox.

TestDynamicContinuationExpansion adds a separate bounded dynamic
continuation tree. A stable definition CID commits to an instance nonce,
an ordered table of templates, root template indices, and a total
activation budget (at most 32). Each template names an action, a portable
expansion program, and a locally selected verification policy. A
template does not contain the CID of another template or of the definition;
expansion code returns ordered template indices. This permits a template
to select itself or another template without cyclic hash references.

An activation intent commits to the definition, selected template,
action, parent activation CID or null, parent result statement CID or
null, and sibling ordinal. Identical template selections at different
positions or in different invocations produce distinct intent identities.
The reducer verifies completion evidence under the selected crypto
policy, executes the selected pure expansion program with the typed
result bound as value, and validates the bounded list of child indices
before proposing new immutable intents. It stores activation/result
pairs in complete CID-byte order, not arrival or map iteration order.
Exact replay emits no children; conflicting results fail closed. Wrong
authority, cross-instance completion, malformed expansion, and exhausted
activation budget cannot advance the selected frontier.

The example starts with inspection of in-house manufactured assemblies.
A failed inspection selects a new rework activation and then another
inspection, repeating the same templates with new identities. A pass
selects parallel shipping and invoicing. Unknown selects reconciliation
rather than automatic rework; the synthetic policy only enables rework
on an explicit no-effect claim. Ed25519 and ECDSA results exercise the
existing generic crypto adapter. The test also covers repeated root and
sibling templates, independent arrival-order convergence, self-expansion
and resource bounds. This demonstrates dynamic single-parent expansion,
not arbitrary runtime multi-parent joins, general recursion or a complete
manufacturing workflow.

The fixture reuses trusted public configuration from restartSetup but
not the static DAG journal. Its prior frontier is trusted and retained
shape/ancestry is checked; proof-bearing replay of dynamic expansion,
atomic acceptance, durable dispatch and recovery of dynamic intents are
not yet composed. A budget failure leaves the old selected frontier
unchanged; resource exhaustion policy, partial completion and escalation
remain open. The synthetic no-effect observation is not sufficient
production evidence for a physical retry. No new frozen identities,
compiled backend, provenance, retention or migration claim is made.
CI must pass before qualification.

## Complete continuation descriptions replace template-table indirection

Run 47968256755 qualified the bounded template-table expansion experiment
(0.25 s) and the full regression suite. The owner questioned the immutable
template table and endorsed complete continuation descriptions instead.
The table is retained only as a qualified historical fixture; do not use
it as a prerequisite for a new microarchitecture or build the next join
experiment on its template indices.

TestCompleteContinuationDescriptions introduces an additive experimental
pure boundary. A description contains an exact executable CID, canonical
ordered named input bindings, and ordered distinct dependency activation
CIDs. It does not reference a template table. An activation separately
commits to its run, description, parent activation, selected observation
and ordinal. Repeated descriptions can therefore have distinct identities.

Portable code receives the current executable CID as a self binding, the
current activation, explicit inputs, accepted observation value, and
resolved dependency values. It emits a bounded list of complete descriptions.
The fixture validates every proposed description and dependency before
materializing the candidate set. Self-reference uses the runtime self CID,
not a circular content hash. A new executable assembled after initial
activation is selected by exact CID through a selected observation, not
through a predeclared executable index. Multiple explicit dependencies can
include already selected but still pending activations; execution waits
for their matching selected observations. This illustrates the identity
and binding contract, not a complete dynamic scheduler.

The caller supplies a trusted selected activation/result map and already
accepted observations. Neither the candidate output nor a CID in CAS
grants authority to execute or dispatch. In this fixture execution is
bounded pure v1 reduction under explicit local selection; general
authorization of dynamically discovered executables, signature/proof
acceptance, atomic candidate-set selection, outbox, dynamic joins,
resource accounting and recovery must be composed separately. Candidate
replay returns the same IDs; it is not yet durable deduplicated dispatch.
No new protocol or compiled backend identity is selected. No retention,
GC, migration or external effect is claimed. All old tests remain
unchanged. CI must pass before qualification.

## Durable selection of complete continuation descriptions

Run 47991011647 passed TestCompleteContinuationDescriptions and all
regression checks. TestDurableContinuationDescriptions composes that
boundary with a separate native local acceptance journal. The owner's
pinned policy signs the exact selected predecessor, before and after
frontier, input statement/proofs and ordered new activation CIDs. Initial
run and roots are locally pinned; no executable table is introduced.
Provider evidence is verified under a separately pinned policy. The
fixture uses ephemeral test-only ECDSA and Ed25519 signing authorities;
the reducer receives no private keys.

Ready tickets derive from the selected unfinished activations whose
dependencies have selected observations. A ticket names the run,
activation, pinned provider policy and exact ordered dependency observation
CIDs. The signed result must name that exact ticket and its observation,
not merely the activation. The frontier commits to the selected slots and
ready tickets. Replay recomputes all of them, executes bounded portable
expansion and compares every claimed transition and child set. A signed
but false or incomplete acceptance cannot install a head. A ready ticket
does not prove the external provider actually used the referenced inputs;
it binds the signed claim to them.

The fixture starts with two independent activations; the first selects
a new executable by CID after initialization and supplies two dependency
identities. The child remains blocked until the other root completes.
The child subsequently creates a grandchild. Reopening the directory
and replaying the signed history recovers all selected and ready work.
The test rejects wrong owner, omitted children, premature completion,
wrong ready ticket even after dependencies complete, stale head, duplicate
completion and substituted input proof. The selected head is separate
from prior fixtures. Exact executable structure/profile is checked at
selection; owner approval, not CID existence, grants local selection.

This is a bounded proof-bearing local journal, not network dispatch or
a new frozen protocol. The owner explicitly approves the candidate set;
one pinned provider policy applies to all fixture completions. General
executable admission, per-activation authority, signed network dispatch,
provider deduplication and process replacement remain to be qualified
for this format. Dependencies refer to previously selected activations,
not newly emitted siblings in the same batch; arbitrary runtime joins
remain future work. The fixture combines selected observation and pure
expansion into one candidate transition. Separate raw observations,
uncertain effects and reconciliation need application policy. No actual
external operation, power-loss qualification, provenance, retention, GC
or migration is claimed. CI must pass before qualification.

## Durable runtime fork and join without an executable table

Run 47996236483 passed TestDurableContinuationDescriptions (0.32 s),
TestCausalRestartNetwork (1.48 s), and all regression checks.

TestDurableDynamicForkJoin extends the complete-description experiment
with an explicitly selected batch construction grammar. The portable
expansion returns an ordered list of named complete descriptions. A
dependency can be an already selected activation CID or a temporary
name of an earlier item in this same expansion. The resolver replaces
each such name with the exact newly derived activation CID before
materializing the ordinary complete description. Names have no global
meaning, do not identify executable code, and do not form a template
table. A run descriptor binds the experimental batch grammar; old
direct-description fixtures keep their original mode. The resolved
description and ready ticket formats are unchanged. Self, forward,
unknown and duplicate references fail closed; ordered construction
avoids cyclic content hashes. An invalid batch may leave unselected
immutable blocks, but cannot select any subset of the proposed work.

The owner signs the complete resulting activation set; replay reruns
portable expansion and name resolution, then reconstructs the ready
tickets from exact dependency observations. The fixture creates three
material receipt operations and their join, plus a separate one-member
batch using the same temporary names. The join's portable code compares
ordered quantities, not just completion count, and creates additional
work only on the selected exact values. Tests cover incomplete signed
batch rejection, blocked joins, wrong-batch evidence, independent
batches, reversed completion order with identical final frontier and
ready ticket, and invalid dependency references. No application-specific
fork or join opcode is added. The test uses one pinned provider
verification policy and separate owner signing authority.

This is a bounded local experiment, not arbitrary graph rewriting.
The batch must be in dependency order; dependencies are ALL-ready in
this description journal, and alternative eligibility policies remain
to be composed. The fixture's join result and expansion are synthetic;
it does not purchase or inspect actual materials. No generated backend,
network restart in the new format, delegated authority, provenance,
retention, GC or migration claim is made. No frozen identities change.
CI must pass before qualification.

Run 48131884886 passed every earlier focused test but the new fork/join
fixture failed during assembly: label done pointed one instruction beyond
the program. Add a real stack-neutral landing sequence at that label,
following the prior qualified expansion fixture. No test condition,
quantity comparison, or runtime semantics change. The new test and full
regression suite still require qualification.
