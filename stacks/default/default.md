# 1793400926915368435 — Compile a modular order-fulfillment DSL

## Actor
specdot

## Purpose
Let one complete application drive the surface language and lowering design instead of designing a general-purpose DSL framework in the abstract.

## Requested result
Check in a five-module, high-level order-fulfillment program and compile it deterministically through an explicit lower-level Grid representation to the existing Grid ISA and assembly format.

## Acceptance
- `order.grid`, `manufacturing.grid`, `shipping.grid`, `accounting.grid`, and `fulfill.grid` are checked in with one expected execution trace for the complete long-running workflow.
- Exact syntax, types, validation, and run-time meaning are defined for only the constructs exercised by the program: `module`, `use`, `service`, `promise`, `durable workflow`, `await`, `choose`, and `require`.
- The expected lower-level Grid IR and `gridasm` are hand-written before compiler implementation, with each source construct traceable to its lower-level representation.
- A deterministic lowering implementation produces the expected Grid IR and `gridasm` byte-for-byte from the checked-in DSL modules.
- Replacing factory and carrier provider modules does not require changing `fulfill.grid` or the shared service contracts.
- The caller's carrier-selection policy chooses among competing carrier promises explicitly; the runtime does not select a random provider or silently choose the lowest bidder.
- Restarting after every `await` resumes the same run without losing accepted state.
- Failure and replay tests prove that accepted outside actions are not repeated.
- The normal repository validation suite and focused DSL, lowering, restart, provider-substitution, and replay tests pass.

## Graph
- Name: compile_modular_order_fulfillment_dsl
- Kind: task
- URL: ../x/grid-machine-language/mlir.md#phase-6-whole-long-running-workflow

## Prerequisites
- default/1793070676095011425 | desired | exact target ISA | ../x/grid-machine-language/machine.md#complete-synthesis

## Source evidence
- Repository owner's 2026-10-30 direction to push the five-step order-fulfillment DSL vertical slice onto the stack
- `x/grid-machine-language/mlir.md` phases 4 through 6
- Existing exact ISA, Grid IR, assembly, and order-fulfillment runtime experiments under `x/grid-machine-language/`

## Details
Treat the five modules and their expected trace as the language-design fixture. Define only semantics required by that application, freeze the expected lowering before implementing it, and extend the language only when the reference workflow exposes a concrete need.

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
