# 1793060644015380157 — Remove and prohibit internal packages

## Actor
specdot

## Purpose
Make every repository package importable without Go's internal-directory restriction and prevent that layout from returning.

## Requested result
Relocate every package below `internal/` to a same-named top-level package, update all imports and references, remove the directory, and add an automated repository gate that rejects future internal paths or imports.

## Acceptance
- All 30 current `internal/<name>` package trees move to collision-free top-level `<name>` directories with package names, tests, and behavior preserved.
- The tracked tree contains no path whose directory components include `internal`, and the `internal/` directory no longer exists.
- No Go source imports `github.com/promisegrid/gridspec/internal/...` or any other package path containing an `internal` component.
- A test or build check scans tracked paths and Go imports, fails on any future `internal` directory or import, and runs in the repository's normal validation path.
- Import and documentation references are updated without compatibility shims, forwarding packages, or duplicate old package trees.
- Frozen protocol, assembler, program-image, conformance-vector, and other canonical CIDs remain unchanged.
- `go test ./...`, `go vet ./...`, `go run ./cmd/gridspec vet --profile build`, the Grid-machine race suite, and `git diff --check` pass after the migration.

## Graph
- Name: remove_internal_packages
- Kind: task
- URL: ../README.md#build-and-initialize

## Prerequisites
None.

## Source evidence
- Repository owner's 2026-10-26 direction to remove and prohibit internal packages
- Current inventory: 30 direct package trees and 89 Go files importing the internal module path

## Details
Move each direct child of `internal/` to the repository root using history-preserving moves, then update module imports mechanically. There are currently no target-directory collisions. The permanent gate concerns path components and Go import paths, not incidental prose using the English word “internal.” Do not change package responsibilities or public symbols as part of this structural migration.

# 1793070676095011425 — Define the exact Grid ISA

## Actor
specdot

## Purpose
Give compilers, programs, verifiers, and executors one immutable CID that identifies the exact deterministic machine semantics they use.

## Requested result
Define and implement a content-addressed Grid instruction set architecture, then exercise its generic effect boundary with one synthetic typed effect whose application protocol and capability requirement remain outside the ISA.

## Acceptance
- One canonical Grid ISA object and CID directly identify the value model, instruction encoding, machine state, control flow, opcode-module interface, transition rules, traps, and resource-bound semantics.
- Program descriptors target the ISA CID directly, without a redundant target-manifest or machine-profile indirection.
- The ISA defines the generic construction and consumption rules for effect requests and observations but does not absorb application-specific effect semantics, capability grants, scheduling, CAR packaging, or run acceptance.
- Existing frozen v0 and v1 machine, assembler, and program identities remain unchanged; incompatible semantics receive a new ISA identity.
- Effect instructions identify an imported effect-protocol CID rather than a free-form effect-kind string.
- The imported effect protocol binds canonical request and observation contracts to one required capability-class CID without embedding a live grant or conferring authority.
- Assembly, loading, verification, execution, materialization, and CARv2 closure checks reject missing ISA members, mixed instruction families, unlisted effects, wrong contracts, and capability-class mismatches.
- One fabricated effect demonstrates request, suspension, recorded observation, and deterministic resumption without performing external I/O.
- Positive and negative conformance vectors freeze canonical encoding, exact CIDs, failure classifications, and exact-closure behavior.
- Architecture, machine, assembly, and protocol documentation consistently distinguish the ISA, opcode modules, application effect protocols, capability requirements, live authority, and transport packaging.
- `go test ./...`, `go vet ./...`, `go run ./cmd/gridspec vet --profile build`, the Grid-machine race suite, todo-stack validation, and `git diff --check` pass.

## Graph
- Name: define_exact_grid_isa
- Kind: task
- URL: ../x/grid-machine-language/machine.md#complete-synthesis

## Prerequisites
None.

## Source evidence
- Repository owner's 2026-10-26 decision to call the semantic target an ISA rather than a target manifest or machine profile
- x/grid-machine-language/durable-runtime.md experiment 2
- x/grid-machine-language/runtime_wire.go currently encodes an effect kind as free-form text
- x/grid-machine-language/gridir/README.md establishes exact compiler conversion targets but not an exact runtime ISA root

## Details
The ISA is the compiler target and deterministic execution contract. CARv2 already transports exact closures, so the design must not add a packaging manifest under another name. Application-specific effects and live authority remain explicit imports and run-time inputs outside the ISA.

# 1793141297703278616 — Research Tesla's MLIR toolchain

## Actor
workshop-2026-10-29-grid-languages

## Purpose
Determine what Tesla actually changed when it adopted or built on MLIR, what toolchain preceded it, and whether the documented benefit involved determinism, performance, developer iteration, model quality, hardware portability, or some combination.

## Requested result
Produce a source-cited research note for the Grid languages workshop that reconstructs Tesla's relevant compiler-toolchain transition and ends with a concise recommendation to include, qualify, or remove the claim that switching to MLIR produced a large FSD improvement.

## Acceptance
- The note identifies the exact Tesla system under discussion, such as Autopilot/FSD training, neural-network compilation, inference deployment, Dojo, or another subsystem, rather than treating all Tesla software as one toolchain.
- It establishes whether Tesla used upstream MLIR, an MLIR-based internal compiler, MLIR concepts, or a different similarly named system, and gives dates and versions when credible sources permit.
- It describes the preceding toolchain in comparable detail: source framework, graph or intermediate representation, compiler/lowering stages, generated target, supported hardware, and known operational limitations.
- It describes the replacement pipeline from model or source input through intermediate representations and lowering stages to executable code, naming the role MLIR actually played.
- Claims rely first on Tesla presentations, papers, engineering posts, released code, conference talks, upstream LLVM/MLIR material, or attributable statements by involved engineers; secondary summaries are used only to locate or contextualize primary evidence.
- Every claimed improvement is tied to what was measured: compiler time, generated-code performance, hardware utilization, reproducibility, portability, debugging, developer iteration, model accuracy, FSD behavior, or another named outcome.
- The note distinguishes deterministic compiler transformations from reproducible builds, deterministic GPU kernels, floating-point reduction order, stochastic model training, stochastic LLM decoding, and changes in deployed FSD quality.
- It specifically tests the hypothesis that MLIR improved determinism. If sources support only performance, portability, iteration speed, or maintainability, the note says so and does not infer determinism.
- It investigates whether any reported FSD improvement coincided with unrelated changes in models, data, training, hardware, quantization, runtime kernels, or deployment, so correlation is not presented as compiler causation.
- Direct quotations include speaker, venue, date, and stable source link. Unverified anecdotes, including “huge improvement when Tesla switched to MLIR,” are labeled as such and kept out of visible slides unless corroborated.
- The conclusion supplies a short slide-ready statement, a speaker-note version with nuance, and a clear recommendation: include, qualify, or omit.
- The research is completed before resuming stack item `1793135165344926944 — Rewrite the Grid languages workshop slides`.

## Graph
- Name: research_tesla_mlir_toolchain
- Kind: task
- URL: https://github.com/ciwg/workshop-2026-10-29-grid-languages#readme

## Prerequisites
None.

## Source evidence
- Repository owner's 2026-10-27 request to investigate Tesla's MLIR toolchain, its predecessor, and their relative determinism.
- Stack item `1793135165344926944 — Rewrite the Grid languages workshop slides` currently treats the Tesla claim as an anecdote that must be sourced, qualified, or omitted.
- https://mlir.llvm.org/

## Details
Prefer a durable note such as `notes/tesla-mlir.md` in the workshop repository. Start by resolving the identity question—what Tesla meant by the toolchain and where the claim originated—before comparing architectures. A useful comparison table should include time period, input framework, intermediate representations, lowering/compiler components, execution targets, determinism guarantees, reported measurements, and source strength. Absence of evidence is a valid result; the workshop is better served by a precisely bounded finding than by a dramatic but unsupported anecdote.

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

# 1793470831524524872 — Compile one Grid program for heterogeneous agents

## Actor
specdot

## Purpose
Exercise the Grid ISA as machine code for the whole decentralized Grid virtual machine without requiring one universal runtime on every participating host.

## Requested result
Deterministically derive role-restricted JavaScript, freestanding C, WebAssembly, and embedded artifacts from the single accepted order-fulfillment program while retaining its exact program and ISA identities and comparing every implementation with the Go reference executor.

## Acceptance
- Documentation defines the Grid virtual machine as the whole decentralized computer and calls local implementations ISA executors, target artifacts, or host adapters.
- The existing v2 ISA CID and order-workflow program CID remain unchanged.
- A deterministic compiler projects each workflow role, rejects other roles, and records the program, ISA, role, compiler, target, source map, conformance vectors, and artifact root by exact CID.
- Browser JavaScript and freestanding C artifacts are generated; the C artifact builds natively, as WebAssembly without WASI, and for AVR/ATmega328P.
- Target checks compare role dispatch and deterministic reduction with the Go reference executor, including wrong-role and unsupported-operation failures.
- One workflow uses derived artifacts for all six roles, survives restart after every suspension or handoff, and can replace a derived artifact with the reference executor without changing accepted history.
- Generated code has no ambient filesystem, network, clock, randomness, or side-effect authority; host adapters retain CAS, signing, transport, atomic-head, and outside-action responsibilities.
- Local step and data ceilings remain provider promises and recorded activation limits; interpreter fuel is not treated as a universal price or currency.
- Normal repository tests, target-toolchain checks, `go vet ./...`, and todo-stack validation pass.

## Graph
- Name: compile_heterogeneous_grid_agents
- Kind: task
- URL: ../x/grid-machine-language/machine.md#heterogeneous-target-implementations

## Prerequisites
- default/1793113049775302040 | desired | durable multi-agent baseline | ../x/grid-machine-language/durable-runtime.md#cross-process-migration

## Source evidence
- Repository owner's approved 2026-10-31 Revised Plan v2
- `x/grid-machine-language/machine.md` whole-Grid VM and heterogeneous-target model
- Existing exact ISA, order workflow, network daemon, restart, and conformance tests
- Supersedes `default/1793403543047852537`

## Details
Keep one authoritative workflow program. Role- and target-specific products are replaceable derived implementations, not separate sources of meaning. The Go executor remains the comparison oracle and optional fallback rather than a mandatory deployed daemon.

# 1793579042004157540 — Execute workflow through generated targets

## Actor
specdot

## Purpose
Prove that generated target code is executable program output rather than illustrative source that only resembles the in-process reference implementation.

## Requested result
Run the complete restarted six-role order workflow through the actual generated Go, browser JavaScript, native C, no-WASI WebAssembly, and AVR firmware implementations while retaining the same program, ISA, state, message, and accepted-history identities.

## Acceptance
- One documented deterministic step request/result format carries a program counter, decoded state, local limits, and either a reducer result or an explicit failure.
- Thin target launchers adapt that format to generated Go, browser JavaScript, native C, no-WASI WebAssembly, and AVR firmware without giving reducers ambient filesystem, network, clock, randomness, signing, transport, or outside-action access.
- The order workflow executes every role activation through its assigned generated implementation; the test fails if it falls back to `targetExecutor` or the reference interpreter.
- Go and C execute as independently built processes, JavaScript executes in a browser, WebAssembly executes as a linked module, and AVR machine code executes under an emulator.
- Restart after every accepted activation preserves the same state and does not repeat accepted outside actions.
- A reference run and generated-target run produce the same outcomes, messages, transition signatures, accepted local heads, final state, and complete ordered history.
- Wrong-role program counters, malformed requests, reducer traps, local step limits, and unavailable target launchers fail explicitly.
- Generated source and previously retained receipt-CID directories are never removed or replaced; any new generated version is retained alongside them.
- The normal repository validation suite and focused target-launcher, restart, browser, WebAssembly, AVR, and reference-equivalence tests pass.

## Graph
- Name: execute_workflow_through_generated_targets
- Kind: task
- URL: ../x/grid-machine-language/machine.md#heterogeneous-target-implementations

## Prerequisites
- default/1793070676095011425 | desired | exact target ISA | ../x/grid-machine-language/machine.md#complete-synthesis

## Source evidence
- Repository owner's 2026-11-01 direction to execute the proposed next step
- Commit b3180557f5763b98a680d51bb674e3ec4882cf42 retains six generated role targets
- `x/grid-machine-language/target_execute.go` explicitly identifies itself as an in-process durability-test substitute

## Details
Complete this before returning to the modular order-fulfillment DSL task. Keep language-specific launch mechanics outside the pure reducers and compare exact accepted history rather than only final business values.

# 1793757109735776523 — Retain autonomous runtime stores

## Actor
specdot

## Purpose
Allow an operator to inspect every autonomous node's disk-backed CAS and durable runtime state after a successful or failed container test.

## Requested result
Add an explicit option that writes the autonomous workflow fixture beneath an operator-selected directory instead of an automatically deleted Go test temporary directory.

## Acceptance
- `GRID_AUTONOMOUS_FIXTURE_DIR` selects an explicit absolute fixture directory for `TestAutonomousGeneratedNodeWorkflow`.
- The test refuses a symlink, repository root, filesystem root, or nonempty destination instead of overwriting existing data.
- All eleven `runtime/<node>/store/` directories, the build store, launch CAR, manifest, configurations, keys, generated node executables, and verifier evidence remain available after the test exits.
- Container and Docker-network cleanup still runs normally and does not remove the retained fixture.
- The test prints the retained fixture's absolute path on success and failure.
- Default behavior remains isolated and automatically cleaned when the option is unset.
- Documentation gives an exact invocation and identifies CAS blocks, accepted heads, queues, service ledgers, restart markers, and completion evidence worth inspecting.
- Focused tests cover default cleanup behavior, retained output, collision refusal, and unsafe-path refusal; the normal repository tests pass.

## Graph
- Name: retain_autonomous_runtime_stores
- Kind: task
- URL: ../x/grid-machine-language/autonomous-container-test.md#exact-procedure

## Prerequisites
None.

## Source evidence
- Repository owner's 2026-11-03 request to push retention of the last autonomous run's disk-based CAS stores onto the stack
- `x/grid-machine-language/autonomous_container_test.go`
- `x/grid-machine-language/directory_store.go`

## Details
Retention is an explicit debugging and audit mode, not a change to node storage semantics. Keep each node's store private and preserve the existing read-only launch-fixture and writable per-node runtime mount separation.

# 1793922995119102520 — Compile complete autonomous heterogeneous agents

## Actor
specdot

## Purpose
Prove the complete Grid virtual-machine architecture in one run instead of combining an autonomous Go-node test with a separate heterogeneous-reducer test.

## Requested result
Compile each role and service node's application logic and `libgrid` runtime from Gridasm to its declared target, then run the single long-running order workflow across those complete heterogeneous agents without host workflow control.

## Acceptance
- One checked target matrix assigns every role and service a complete-node backend and target, not merely a reducer backend and target.
- Each complete node artifact and build receipt bind the shared program and ISA CIDs, subject, application or service implementation, `libgrid`, compiler, backend, target, source, source map, executable, and conformance evidence.
- Each complete-node source map covers both the application or service logic and the `libgrid` runtime compiled for that same target.
- No non-Go target is implemented as a foreign-language reducer behind a Go node; host adapters contain only the target's explicitly declared primitive boundary.
- Eleven independently restartable nodes exchange signed messages, invoke services, persist private state, recover after forced interruption, and finish the shared workflow while the host only builds, launches, observes, disrupts, and stops containers.
- The verifier checks every complete node's declared backend and target, rejects a mismatched wrapper, verifies all eleven restarts, and rejects pending delivery or repeated outside actions.
- Test names, manifests, documentation, and success output use "autonomous heterogeneous agents" only for this combined proof; the current partial test remains labeled "autonomous Go nodes with heterogeneous reducers."
- Generated outputs remain append-only, and all focused target, container, repository, vet, error-check, and stack validations pass.

## Graph
- Name: compile_autonomous_heterogeneous_agents
- Kind: task
- URL: ../x/grid-machine-language/machine.md#autonomous-heterogeneous-agent-acceptance

## Prerequisites
- default/1793070676095011425 | desired | exact Grid ISA | ../x/grid-machine-language/machine.md#complete-synthesis

## Source evidence
- Repository owner's 2026-11-05 correction that heterogeneous reducers behind complete Go nodes are not heterogeneous agents
- `AGENTS.md` locked autonomous and heterogeneous workflow definitions
- `x/grid-machine-language/autonomous-container-test.md` current partial boundary
- `x/grid-machine-language/protocols/grid-node-compiler-v1.md` current complete-Go-node limitation

## Details
Treat the existing Go-node runs as useful partial evidence, not the architectural finish line. Preserve their restart and outside-action tests while adding complete target-language node emitters and one combined acceptance run.

# 1795629913811376454 — Embed build inputs in compiler outputs

## Actor
specdot

## Purpose
Let an executable identify how it was compiled by inspecting the executable itself.

## Requested result
Embed an ordered `build-inputs` compiler chain in generated source, Grid images, WebAssembly modules, and native executables, and extract it without receipts or CAS access.

## Acceptance
- `BuildInputs` contains ordered `CompileStep` values; each step contains sorted unique source CIDs and one compiler CID.
- Every supported new compiler output embeds the complete known chain in its own bytes.
- `ExtractBuildInputs` reads only artifact bytes and never accepts a receipt or store.
- WebAssembly uses a `grid.build-inputs` custom section, native executables use a deterministic trailer, generated text uses a deterministic trailing comment, and Gridasm CARv2 images contain the typed record.
- Missing or malformed embedded records fail extraction but do not change ordinary loading or execution of older artifacts.
- Focused extraction tests, the normal validation suite, and applicable container workflows pass.

## Graph
- Name: embed_build_inputs_in_compiler_outputs
- Kind: task
- URL: ../docs/architecture.md#compiler-and-disassembler

## Prerequisites
None.

## Source evidence
- Repository owner's correction that the executable itself must contain its source and compiler CIDs
- Repository owner's choice of a full compiler chain named `build-inputs`
- Repository owner's rejection of receipt-based substitution and automatic CAS resolution

## Details
The embedded CIDs are inspectable claims. Resolving or rehashing referenced source and compiler blocks is separate work and is not performed by extraction or ordinary execution.
