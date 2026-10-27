# 1793113049775302040 — Run workflow through agent daemons

## Actor
specdot

## Purpose
Prove that independent long-running services can execute the same durable workflow without changing its program or machine semantics.

## Requested result
Replace the controlled CARv2 file-delivery harness with independently restarted networked agent daemons while reusing the exact ISA, order-fulfillment program, messages, and conformance vectors.

## Acceptance
- Buyer, accounting, manufacturer, inspector, and both carrier roles run as independent daemons with separate persistent stores and signing keys.
- Daemons exchange the existing canonical handoff, side-effect, continuation, acceptance, signature, and capability objects over an actual socket transport without changing their CIDs.
- Durable inboxes, acknowledgements, retries, duplicate suppression, delayed delivery, reordering, and temporary unavailability are exercised.
- Killing and restarting any daemon preserves its accepted local head and resumes the same workflow run without repeating an accepted side effect.
- The checked-in order-fulfillment program and exact ISA descriptor are reused byte-for-byte; transport concerns do not enter ISA or program semantics.
- The complete validation suite and network race tests pass.

## Graph
- Name: run_workflow_agent_daemons
- Kind: task
- URL: ../x/grid-machine-language/durable-runtime.md#cross-process-migration

## Prerequisites
- default/1793070676095011425 | desired | exact ISA and local process proof | ../x/grid-machine-language/machine.md#complete-synthesis

## Source evidence
- Repository owner's 2026-10-27 decision to implement the isolated local-process proof now and queue networked daemons next

## Details
The transport may use loopback during automated tests, but it must cross real process and socket boundaries. It must not replace the canonical program or messages with transport-specific equivalents.
