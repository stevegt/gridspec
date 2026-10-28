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

# 1793135165344926944 — Rewrite the Grid languages workshop slides

## Actor
workshop-2026-10-29-grid-languages

## Purpose
Give the October 29 workshop a clear, technically accurate explanation of three stages of LLM-assisted software development and why deterministic domain-specific language compilation is the next step for Grid applications.

## Requested result
Replace `/home/stevegt/lab/workshop-2026-10-29-grid-languages/README.md` template content with a complete Remark.js slide deck covering vibe coding, specification-directed LLM coding, and domain-specific languages that compile deterministically through intermediate languages or representations to conventional object code or Grid assembly.

## Acceptance
- `README.md` is a coherent workshop slide deck rather than template instructions, with a useful title, outline, visual progression, conclusion, links, and speaker notes where detail would overload a slide.
- Stage 1 explains vibe coding as development in which the generated code is effectively the specification, including its speed and its review, maintenance, reproducibility, and correctness limits.
- Stage 2 explains Markdown or another specification language as the authority that generated code should reflect, and distinguishes specification conformance from merely obtaining plausible code.
- The Stage 2 discussion explains variability accurately: stochastic LLM decoding, changing model or prompt context, and parallel floating-point reductions can all affect results; IEEE 754 addition is non-associative under rounding, so regrouping a reduction can change its answer, but the deck does not incorrectly claim that ordinary `a+b` and `b+a` generally differ solely because they run on a GPU.
- The floating-point section explains finite precision, sign/significand/exponent, exponent alignment before addition, rounding, reproducibility limits, and why microcontrollers without dedicated floating-point hardware often use slower software operations or avoid floating point.
- The supplied IEEE 754 history, IEEE 754, Farewell to Floats, unum, intermediate-representation, LLVM, and MLIR links are retained where relevant; claims not established by those sources, including the Tesla FSD anecdote, are either sourced, clearly labeled as anecdotal speaker notes, or omitted.
- Stage 3 explains using an LLM to help design a domain-specific language and compiler, after which ordinary source programs compile deterministically and repeatably to Go, Rust, JavaScript, WebAssembly, Grid assembly, or another selected target.
- The deck compares `DSL -> IR -> object code`, `DSL -> lower-level DSL -> ... -> object code`, and `DSL -> ... -> assembly language`, defining intermediate representation and explaining the roles of LLVM and MLIR in ordinary language.
- The current Grid prototypes are linked and described: application DSLs can lower through Grid DSL layers to `gridasm`; `gridasm` targets a decentralized Grid virtual machine; and the self-hosted assembler experiment demonstrates describing assembler behavior in its own assembly language.
- The development-path section presents both `libgrid`, a conventional Go-facing rapid-prototyping path whose implementation may be generated from DSL/Grid assembly, and the custom-DSL stack that lowers through one or more language layers.
- Rebecca's purple-countertop real-estate analogy closes the choice discussion: one neutral development path does not fit every application, and letting teams self-select early can avoid later rework.
- The existing slide separator and incremental-reveal conventions remain compatible with Remark.js, all visible links are valid Markdown, and the repository's normal slide build succeeds.

## Graph
- Name: rewrite_grid_languages_workshop_slides
- Kind: task
- URL: https://github.com/ciwg/workshop-2026-10-29-grid-languages#readme

## Prerequisites
None.

## Source evidence
- Repository owner's 2026-10-27 request to rewrite the workshop README around three stages of LLM coding.
- `/home/stevegt/lab/workshop-2026-10-29-grid-languages/README.md` currently contains the uncustomized Remark.js workshop template.
- https://github.com/stevegt/gridspec/tree/main/x/grid-machine-language
- https://github.com/stevegt/gridspec/blob/main/x/grid-machine-language/self-hosted-assembler.md
- https://github.com/stevegt/gridspec/blob/main/x/grid-machine-language/grid-assembler-v1.gridasm

## Details
A useful slide order is: the three-stage map; Stage 1 and its tradeoffs; Stage 2 and the specification/code relationship; why two LLM runs differ; a compact IEEE 754 and parallel-reduction explanation; Stage 3 and its deterministic boundary; IR, language towers, LLVM, MLIR, and assembly; the Grid/gridasm prototype; the `libgrid` and DSL-stack entry paths; the purple-countertop analogy; and a concise conclusion. Keep dense research notes in speaker notes or references rather than shrinking them onto presentation slides.
