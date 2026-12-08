# Agent-issued promise economy and meta-assembly direction

Status: owner-directed architecture constraints for the open promise
micro-ISA experiment, not a frozen wire protocol, executable specification,
or new protocol identity. Governing stack item 1796587742062172819.
Record of the owner's 2026-12-08 direction. Preserve all previously frozen
profiles, including their historical fuel semantics.

## Accepted architectural direction

1. Separate the provider-facing operation request from the local,
   persistent, content-addressed continuation that interprets observations.
   A provider does not need the caller's result-handler executable or
   subsequent control flow. One observation can satisfy dependencies of
   multiple independently authorized continuations.
2. Enumerate the candidate irreducible deterministic machine primitives
   before adding higher-level sequencing features. Define precise types,
   encodings, state changes, traps and reference resolution; test lowerings
   before claiming minimality. No LLM is part of machine execution.
3. Currency, if used, is issued by individual agents as capability tokens
   (promises). Exchangeable bearer tokens represent issuer-defined
   promised behavior, not a universal computational fuel. Locally observed
   relative exchange rates between agents' tokens can be used as a proxy
   for agent trustworthiness. Do not impose one currency, global exchange
   rate, ledger, trust score, or required economic transaction.

## Deterministic steps are not economic accounting

Replace the earlier proposed general reducer signature that included a
budget/limits parameter and a remaining-fuel result with the conceptual
boundary:

    step(definition CID, state CID, input CID)
        -> candidate next state CID, ordered candidate outputs
           or defined failure

This is a design direction, not a finalized ABI. The exact executable
definition and referenced immutable content determine a finite step. The
same selected definition, prior state, input and exact referenced bytes
must give the same logical result. A step must not read ambient time,
randomness, private keys, market prices or network state. External inputs
are recorded and supplied explicitly. Missing content and local inability
to execute are not equivalent to an accepted semantic failure.

A computation may be an unbounded sequence of finite steps. A local agent
may schedule, pause, refuse or delegate another step, and may enforce
implementation-specific resource limits or negotiate a promise to provide
resources. Local safeguards do not change the meaning of a completed
step or mint a universal unit of value. Individual execution profiles may
define finite data sizes and operations, or application-defined counters.
Do not infer a universal currency from those structural bounds. A v1
compatibility adapter may still require its existing fuel parameter; this
does not qualify that parameter as part of the new general interface.
Do not change frozen protocol bytes to retroactively remove it.

## Economic model

An agent may promise computation, storage/retention, transport,
manufacturing, inspection, or another service. The agent's chosen token
protocol specifies the promised behavior, issuer, scope, denomination or
quantity if applicable, validity, transfer and redemption rules, and
evidence requirements. A token is not merely a number in a universal
balance. A bearer token may grant rights to its possessor according to its
terms; possession alone cannot be assumed to establish authority beyond
those terms. Distinct token protocols and cryptographic algorithms may
coexist.

An agent's valuation of another issuer's token is local and contextual.
Quotes and exchanges should identify the two exact token types, direction,
quantities, terms and causal evidence. No requirement for reciprocal
prices, transitive valuations or a globally consistent order book.
Compare like terms where practical: a raw exchange-rate magnitude is not
a universal trust score because denominations, service utility, liquidity,
capacity, expiration, scarcity and redemption risk affect price. Promise
keeping and broken or disputed promises may affect the willingness to
accept an issuer's tokens. The local rate can serve as a useful economic
proxy for trust, not as proof that any claim is true.

Issuer-selected redemption and duplicate-redemption policies are needed
for consumable promises. Copying a content-addressed bearer token does
not itself prevent double redemption. Local issuer records, explicitly
selected escrow, exchange or settlement agents and other mechanisms may
implement those policies; do not assume a universal ledger or consensus
mechanism. The exact exchange, delegation, issuance, redemption and
dispute protocols remain to be designed and tested. Cryptographic
verification and authorization stay application-selectable.

Solicitation, offers, negotiation, exchange, invocation, observation,
assessment, settlement and changes in local valuations are ordinary
computations over selected events and continuations. Agents may transact
without tokens when their policies permit. A routing agent may use local
valuation information through its own selected routing policy; the
sequencer does not calculate prices, choose markets, enforce global
balances, or mandate compensation for an instruction. Bootstrapping,
availability of exchange information, liquidity, and protection from
unfulfilled promises are application/agent policy questions, not hidden
machine primitives. Do not execute a real external effect on replay.

## AMDASM as a possible model for Gridasm

The owner suggested the AMDASM meta-assembler as an architectural
precedent, not as a requirement to reproduce its language or binary
format. AMD's 1984 Multibus OEM Products and Microprogrammable
Development Tools data book, pp. 3-3--3-4 (PDF pp. 96--97),
describes a designer-supplied definition phase followed by symbolic
assembly using the resulting definitions:

https://bitsavers.org/pdf/amd/multibus/AMD_Multibus_OEM_Products_May84.pdf#page=97

A possible Grid adaptation is to separate (1) the stable meta-assembly
grammar and deterministic assembler, (2) an exact content-addressed
machine/ISA definition supplying names, typed operand layouts, canonical
encoding, primitive or microprogram implementation identities and
control semantics, and (3) a program written against the selected
definition. A definition may select a stack, register or other
architecture, including application-specific instructions. The assembler
must not silently select an ISA from global names or infer semantics from
an instruction spelling. Different applications can reuse the same
assembler with different definitions. Deterministic output depends on
exact selected definition, source and assembler identities.

Unlike AMDASM's fixed bit fields for a hardware control store, the
Grid representation can use structured canonical values, content-addressed
code and explicit continuation references. Descriptions must bind exact
semantics as well as syntax; an alias-to-encoding table alone is not
sufficient. Keep instruction definition separate from backend lowering:
the same selected semantics may be interpreted or compiled for multiple
targets. Retain the accepted ordered build-inputs chain in every compiled
artifact and verify it independently from the artifact bytes. The existing
gridasm/v2 .isa and .import mechanisms are useful antecedents; do not
change their existing identities or assume that they already implement
the complete meta-assembler design. No new syntax is selected here.

## Ordered work and evidence

- Run 48134209488 passed the corrected durable dynamic fork/join fixture
  and full prior regressions. The previous planned independent-operation
  experiment was interrupted before any new commit reached the branch.
- First inventory and refine the finite primitive contracts; exercise
  provider requests and independent local result handlers using existing
  pure machine operations. Distinguish reference fixtures with legacy
  execution limits from the new general single-step boundary.
- Then compose the independent request/continuation representation with
  durable acceptance, outbox and autonomous recovery, and only then
  generalize eligibility, promise lifecycle and local economic policies.
- Test an issuer-defined transferable promise exchange using explicitly
  distinct token types and local valuation policies, including successful,
  failed and disputed redemption, without a shared balance or fuel unit.
  No actual external redemption is claimed. Verify deterministic replay
  with recorded market evidence, not live prices.
- Evaluate a definition-driven Gridasm prototype with at least two
  distinct exact ISA definitions, same meta-assembler, deterministic
  artifacts, rejection of incorrect definitions, provenance extraction,
  and target-independent semantics. Do not claim implementation until
  focused and ordinary validation passes.
- Keep the governing acceptance item open. Retention, GC, migration,
  generated heterogeneous agents and full provenance remain to be
  qualified under the existing repository requirements.

## Microprogram executable direction

The existing v2 opcode artifacts already identify exact v1 executable
program descriptors. Evaluate a small Grid-native, canonical structured
microinstruction format as the base profile, without requiring a
particular hardware ISA or WebAssembly runtime. See
[microinstruction-basis-proposal.md](microinstruction-basis-proposal.md)
for the bootstrap boundary, candidate primitive inventory, and first
independent-operation/result-handler composition test. It preserves
the historical v1 executor, including its local fuel mechanism, only
as a compatibility fixture. No new general fuel or currency is imposed.
