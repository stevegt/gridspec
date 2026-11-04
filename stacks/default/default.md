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
