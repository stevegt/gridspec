# Horizontal microinstruction experiment

Status: experimental test-only design under open decision
1796587742062172819 (reconsider Grid promise micro-ISA). No frozen v2
protocol or accepted ISA is changed.

## Why this experiment

Run [47716884890](https://github.com/stevegt/gridspec/actions/runs/47716884890)
passed all focused tests, repository-wide Go tests and vet, the eleven-node
generated Go baseline (140.55 s), and three separate reference-executor
containers with stack, register and manufacturing ISAs exchanging signed
requests and observations (2.42 s). This does not yet prove horizontal
execution: v2 accepts one pending request per local timeline.

An AMD 2910 selects a microaddress from sequencing sources. A candidate Grid
counterpart selects a frontier of eligible continuations from accepted
causal evidence. It must not confuse an issued request with an instruction
that has retired. A wide control word names simultaneously eligible
operations and a predicate program, rather than hardcoding a global clock
or a host switch for ALL/ANY/QUORUM.

## First bounded experiment

The test-only representation uses existing canonical v1 Value lists in CAS:
definition = [experimental tag, predicate executable CID, nonce CID,
ordered provider public-key CIDs]; request = [tag, definition CID, slot
index]; observation = [tag, request CID, success boolean], detached-signed
by that slot's provider; frontier = [tag, definition CID, ordered
observation-signature CIDs or null, retired boolean]. Each definition has
two independent pending request identities. No ordering of their arrival is
required. The nonce prevents cross-instance evidence substitution.

The reducer takes an explicitly selected definition, frontier and signed
observation; verifies provider, instance and slot identity; validates the
retained frontier; evaluates a bounded portable predicate on the seen/ok
bindings; and returns a candidate new frontier CID. Both old and new
frontiers remain immutable. The host does not choose a completion policy
via an enum. The predicate is a normal frozen-v1 executable selected by CID.

TestHorizontalMicroinstructionFrontier exercises ALL, ANY and a custom
predicate (first succeeds and second is observed, even if unsuccessful),
both arrival orders, exact duplicate, conflict, wrong provider,
cross-instance reply, negative and late evidence, and reopening the disk
store between reductions. ALL must have identical final frontier CIDs for
identical evidence arriving in different orders. ANY can retire before
every observation arrives. The predicate's Boolean is the retirement
decision, not an instruction count. The test supplies signed simulated
observations, not real services.

## Boundaries and follow-up

This is an isolated host-driven reducer fixture, not a production wire
protocol, autonomous multi-request network, accepted-head mechanism,
full promise lifecycle or a general microsequencer. The caller explicitly
selects the frontier CID. It must independently authorize, durably accept
and retain it; the existing v2 accepted-head CAS requires an AgentTransition
and is not reused under a misleading type. This test does not prove
atomic acceptance, network dispatch, local timeline history, recovery of
a lost root, migration, retention promises or garbage collection.
Late evidence leaves the retired frontier unchanged; its future assessment
or settlement policy is unresolved. Conflicting evidence requires
reconciliation, not last-write-wins. Two fixed slots and a Boolean
observation are deliberately limited; actual promises, payloads, expiry,
cancellation, quorum, child continuations and dynamic dependency graphs
remain open. The test uses random ephemeral signing keys, no embedded
secrets. No new target compiler or generated node artifact is introduced.

Next: derive and review an additive promise-native definition/continuation
protocol and independently test its authority and acceptance boundary
before extending this experiment to simultaneous in-flight network
requests. Keep the accepted v2 protocol identities intact. Full ordinary
Go tests, vet, focused checks and both network baselines remain required
under the previously approved experiment scope. Do not claim qualification
until CI passes.

## Qualification of the bounded frontier

Run 47717953100 passed the horizontal fixture and all regression checks,
including both network baselines. This qualifies only the test-only
representation and portable predicates described above.

## Atomic local acceptance experiment

TestHorizontalAtomicAcceptance adds an independent experimental journal,
using the same canonical Value encoding, signatures, reducer and native
DirectoryStore advisory lock. The local owner public-key CID, definition
CID and initial frontier CID are explicit trusted configuration. They are
not selected by the remote provider or by whichever message arrives first.

An acceptance commits to the owner, definition, previous acceptance
signature CID (or null), prior frontier, signed observation and resulting
frontier. The owner signs the exact object. Before installing a candidate,
the journal verifies the signature and owner, checks predecessor identity
against the current head, and replays the complete bounded history from
the configured initial frontier using the portable predicate. A valid
signature alone cannot make a false reduction valid. No-op reductions
cannot append an acceptance. Both histories and frontier blocks are
immutable; the separate horizontal-head file is a local selection pointer.

Native advisory locking serializes compare-and-swap against the expected
head, with a synchronized temporary file, atomic rename and directory
sync. The existing v2 accepted-head file is untouched. Two competing
candidates can be proposed against the same frontier, but exactly one is
accepted. The stale candidate must be reconsidered against the winner.
Both legal arrival histories lead to the same final ALL frontier but
distinct signed acceptance CIDs.

The test checks unauthorized signer, forged owner-signed reduction,
incorrect predecessor, racing separate store handles, stale retry,
reopening and replay, duplicate rejection and v2 pointer isolation.
It does not prove process-kill or power-loss recovery, cross-process
testing, filesystem rollback resistance, general checkpointing, key
delegation, outbox atomicity, cancellation or retention promises. The
native lock is reused but the race is between goroutines with separate
handles. It is a two-slot test-only journal, not a new frozen protocol,
production persistence API or compiled artifact. Root configuration and
local filesystem remain trusted. Replaying the bounded chain also
revalidates the observations; a malicious owner who controls the root
configuration can select a different history. No global consensus is
implied. Concurrent network dispatch remains a separate experiment.

## Concurrent network dispatch experiment

Run 47718926820 passed atomic acceptance and every prior check. The next
fixture launches two provider containers and one owner container with private
stores and fresh random Ed25519 keys mounted separately read-only. The
host only launches, observes and verifies; it does not send messages,
release providers or copy state between nodes.

TestHorizontalConcurrentNetwork uses the existing peer frame encoding
with experimental signed Value payloads, not v2 NodeMessage semantics.
The owner sends both signed requests before reading either receipt.
Each provider signs a ready receipt naming its exact request and blocks.
The owner signs a release containing both receipts. Each provider verifies
the owner, both provider signatures and both request identities before
returning its synthetic Boolean observation. This deliberately introduced
barrier proves two requests are outstanding together; it is not proposed
as a requirement for ordinary promise invocation. The owner releases
both before accepting B and then A, reopens its store for each activation,
and independently checks the portable ALL predicate and signed local
acceptance journal. The host verifies the release, both receipts, both
observations, acceptance order and final retired frontier after completion.
The chosen acceptance order is not a claim about TCP arrival timestamps.

This is a bounded test harness, with static routes, pinned owner/provider
identities and simulated effects, not a production promise protocol,
general dynamic dispatcher, generated libgrid nodes, or networked
heterogeneous ISA execution. It transfers selected immutable blocks
rather than claiming general closure discovery or migration. No retries,
crash recovery, durable outbox, capability delegation, retention promise,
GC, or multi-agent consensus is claimed. The separately qualified
three-ISA network and eleven-node restart tests remain required.
No frozen v2 identities or production artifact formats change.

## Qualification and next design step

Run 47720131116 passed the concurrent network fixture (0.61 s),
three-ISA network (1.35 s), eleven-node generated baseline (85.26 s)
and all other checks. The verifier confirmed both signed request
receipts before release, B then A acceptance, and durable retirement.

Before generalizing the frontier, derive the promise lifecycle and
application-selectable cryptographic authority boundary as described in
[promise-microarchitecture-proposal.md](promise-microarchitecture-proposal.md).
The next bounded experiment should exercise two signature protocols through
a single policy-controlled acceptance path. Existing signature identities,
protocols and tests are unchanged.
