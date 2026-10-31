# 1793403543047852537 — Generate role-specific agent executables

## Actor
specdot

## Purpose
Reduce each deployed agent's attack surface, dependencies, and exposure to confidential workflow material without creating separate sources of program meaning.

## Requested result
Derive role-specific executables or container images from the accepted generic Grid runtime and shared workflow program, while retaining exact links to the same program CID, ISA CID, and conformance requirements.

## Acceptance
- The generic multi-agent executable remains the reference implementation and completes the same workflow before role-specific generation is introduced.
- A deterministic build produces a separate derived artifact for each order-fulfillment role and records the generic runtime, workflow program, ISA, compiler, role binding, and build inputs by exact CID.
- Each role artifact includes only the outside-action adapters, dependencies, credentials interface, and program material required for that role.
- A role-specific artifact rejects transitions for every other role and cannot acquire another role's authority merely by changing a command-line option or configuration value.
- Differential tests show that each role artifact accepts, rejects, suspends, resumes, and signs exactly the same role-authorized transitions as the generic runtime.
- Every existing machine and workflow conformance vector passes against the generic runtime and the applicable role-specific artifacts.
- Any role projection used to reduce confidential-code disclosure remains linked to the complete workflow program CID and cannot silently change shared workflow meaning.
- Replacing a role-specific artifact with the generic runtime preserves the same accepted local history and permits the run to continue.

## Graph
- Name: generate_role_specific_agent_executables
- Kind: task
- URL: ../x/grid-machine-language/machine.md#derived-native-implementations

## Prerequisites
- default/1793113049775302040 | desired | generic multi-agent baseline | ../x/grid-machine-language/durable-runtime.md#cross-process-migration

## Source evidence
- Repository owner's 2026-10-30 direction to retain role-specific executables as later derived artifacts rather than independent sources of meaning
- `x/grid-machine-language/machine.md` derived-native-artifact model
- The generic multi-agent order-fulfillment workflow and exact ISA conformance vectors

## Details
Treat role-specific native code and container images as replaceable deployment products. The shared assembly program and ISA remain authoritative, and the generic runtime remains the comparison oracle and portability fallback.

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
