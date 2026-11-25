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

# 1794012020200371637 — Design the pure-WASM Grid stack

## Actor
specdot

## Purpose
Determine whether Grid applications should compile to WebAssembly modules that use a WebAssembly Grid kernel, with all Grid semantics above a small native host interface for storage, networking, clocks, and other unavoidable platform operations.

## Requested result
Produce an evidence-backed architecture decision and minimal vertical slice for this four-layer design: application DSL to application WASM; application WASM to Grid-kernel WASM; Grid-kernel WASM to a host WASM virtual machine; and the host virtual machine to explicitly declared native platform functions.

## Acceptance
- Define the authority, identity, inputs, outputs, failure behavior, and versioned ABI at each of the four layer boundaries.
- Keep application modules dependent only on the Grid-kernel interface; they may not import native filesystem, network, clock, process, or device functions directly.
- Keep the native host interface free of Grid-specific policy: it must not parse pCIDs, Grid messages, workflows, promises, capability tokens, or application state.
- Decide how application and kernel WASM are composed and loaded by CID: host-instantiated linked modules, WebAssembly components, a WASM interpreter inside the kernel, ahead-of-time composition, or a precisely justified combination.
- Define how the kernel maps a pCID to an exact application module and export, validates the module and import allowlist, creates or reuses an instance, invokes the handler, and records the result.
- Define the native host functions needed for opaque block storage, durable publication or compare-and-swap, network input and output, waiting and cancellation, time, entropy, cryptography, diagnostics, and target-specific devices; explicitly decide which functions are required, optional, or implemented inside kernel WASM.
- Define capability-scoped handles so an application receives only the storage, network, device, and resource authority promised for that invocation, with no ambient authority inherited from the host.
- Define asynchronous and long-running execution without relying on a live WASM stack: waits produce durable continuations and state roots that can resume in another process, machine, organization, or compatible kernel instance.
- Define memory ownership, canonical data encoding, copying limits, streaming, maximum request and result sizes, cancellation, traps, resource exhaustion, and cleanup across both WASM boundaries.
- Bind the application-WASM CID, kernel-WASM CID, host-ABI CID, compiler CID, target CID, conformance vectors, and any ahead-of-time cache artifact into build and execution receipts.
- Build one minimal end-to-end example in which an application DSL compiles to application WASM, a pCID selects its handler, kernel WASM invokes it, and a native host supplies only the declared primitive operations.
- Test successful invocation, missing module and block, forbidden import, wrong ABI or kernel CID, trap, resource limit, host failure, restart after suspension, and replay without repeating an accepted outside action.
- Measure only the relevant in-process costs: module validation, instantiation, warm invocation, app-to-kernel calls, kernel-to-host calls, memory copying, and persistent instance memory. A separate-process or standard-I/O handler comparison is out of scope.
- Evaluate portability and exceptions for servers, browsers, mobile systems, WASI runtimes, and embedded or IoT devices that cannot afford a full WASM engine or nested execution.
- Record the architectural advantages, disadvantages, unresolved risks, and a recommendation about whether this becomes the normal Grid compilation and execution model.
- Reconcile the older pluggable-pCID-handler stack item with this decision so its standard-I/O comparison is not implemented later.

## Graph
- Name: design_pure_wasm_grid_stack
- Kind: decision
- URL: ../x/grid-machine-language/machine.md#portable-opcode-modules

## Prerequisites
- default/1793922995119102520 | ordinary | complete-node WASI evidence | ../x/grid-machine-language/machine.md#autonomous-heterogeneous-agent-acceptance

## Source evidence
- Repository owner's 2026-11-06 four-layer proposal: application DSL, application WASM, Grid-kernel WASM, and a native host WASM virtual machine
- Repository owner's decision that a separate-process or standard-I/O handler comparison is unnecessary
- `x/grid-machine-language/machine.md` portable opcode modules and heterogeneous target implementations
- Existing complete-node WASI experiment and its generated native primitive-host boundary

## Details
This investigation treats the native host as a small portability and capability boundary, not as a second Grid implementation. It must compare the practical composition choices because ordinary WebAssembly modules do not automatically create a nested module hierarchy: the host can link modules, the Component Model can compose components, or kernel WASM can contain an interpreter, and those choices have materially different performance, portability, security, and dynamic-loading properties. The result should preserve content-addressed application and kernel identities while allowing target-specific native implementations beneath one explicit host ABI.

# 1794169387653051490 — Prototype Grid-native WASM message layers

## Actor
specdot

## Purpose
Prove the four-layer pure-WASM Grid architecture without making WIT or transient WebAssembly instance state authoritative for Grid semantics.

## Requested result
Compile application and Grid-kernel semantics to separate WebAssembly modules, run them in one native WebAssembly engine through CID-versioned canonical Grid messages, and retain WIT only as an optional lossless adapter around those exact messages.

## Acceptance
- Define and implement `target-step-v1` as the canonical Grid-native application and kernel message ABI while retaining the existing `memory`, `grid_request_pointer`, `grid_response_pointer`, `grid_wire_capacity`, and `grid_run_request` exports.
- Define and implement `grid-primitive-v3` as a Grid-blind host ABI with the existing opaque platform operations plus generic WebAssembly validation, instantiation, invocation, and disposal.
- Keep application and kernel modules free of ambient filesystem, network, clock, process, device, or host imports; suspension and outside actions cross explicit messages and durable continuations.
- Store application modules, kernel modules, protocol documents, conformance vectors, source maps, and receipts in CAS and load the exact selected blocks by CID during execution.
- Resolve handler pCIDs and application-module CIDs inside Grid-kernel semantics while native code performs only generic block and WebAssembly mechanics.
- Generate a WIT wrapper that transports the exact Grid message bytes without representing promises, capabilities, state, or continuations as WIT resources, futures, or streams.
- Destroy every live WebAssembly instance after suspension, resume from disk CAS, and finish without repeating an accepted outside action.
- Exercise the boundary in the existing eleven-node order workflow without changing the host-only-launches-disrupts-observes rule; describe the resulting Linux/wazero target boundary exactly rather than calling it a new heterogeneous-host proof.
- Test malformed messages, missing or corrupt blocks, forbidden imports, ABI and kernel mismatch, traps, cancellation, stale handles, primitive failures, capability denial, replay, and local memory, instruction, time, and data limits.
- Measure in-process validation, instantiation, warm invocation, application/kernel message exchange, kernel/host primitive exchange, copying, and retained instance memory; do not add a standard-I/O or separate-process comparison.
- Keep generated artifacts and retained disk stores available for inspection, and pass focused conformance tests, the repository test suite, `errcheck ./...`, the container restart workflow, stack validation, and comment and intent-provenance audits.

## Graph
- Name: prototype_grid_native_wasm_message_layers
- Kind: task
- URL: ../x/grid-machine-language/machine.md#portable-opcode-modules

## Prerequisites
- default/1793922995119102520 | ordinary | complete-node WASI evidence | ../x/grid-machine-language/machine.md#autonomous-heterogeneous-agent-acceptance

## Source evidence
- Repository owner's 2026-11-08 approval of Revised Plan v3, Grid-Native WASM ABI
- Repository owner's correction that WIT is acceptable only when it does not impose unwanted Grid restrictions
- Existing `target-step-v0`, `grid-primitive-v2`, ISA v2, continuation, capability, and execution-limit protocols
- Existing complete native Linux amd64 and WASI Preview 1 node proof

## Details
Grid-CBOR messages and their pCID-addressed protocol documents remain the type system and durable authority. WIT may generate bindings for bounded byte messages, but WIT resources and asynchronous handles cannot replace content-addressed promises, capabilities, state, or continuations. One native engine runs the application and kernel modules without a nested interpreter. The CAS is in the build and execution path rather than being an optional packaging step.

# 1795629913811376451 — Compose independently tested Grid components

## Actor
specdot

## Purpose
Keep the relationship among independently developed compiler and runtime components explicit and testable.

## Requested result
Assemble complex Grid systems from small components with narrow versioned boundaries and prove the selected components work together.

## Acceptance
- Each component states its versioned inputs, outputs, and failure behavior.
- Composition evidence identifies the exact selected components without depending on ambient paths.
- Focused component tests and complete integration tests pass.

## Graph
- Name: compose_tested_grid_components
- Kind: task
- URL: ../docs/architecture.md#compiler-and-disassembler

## Prerequisites
None.

## Source evidence
- Split from superseded item 1794690183306933487 at the repository owner's direction

## Details
This task is separate from executable build-input embedding, CAS retention, garbage collection, and migration.

# 1795629913811376452 — Define promise-guided CAS retention and garbage collection

## Actor
specdot

## Purpose
Keep required blocks available without treating incidental local access as a retention policy.

## Requested result
Use accepted retention promises and explicit reference sets to decide which blocks garbage collection must preserve.

## Acceptance
- Retention promises name their provider and selected reference sets.
- Garbage collection preserves every promised block and every block reachable through the selected reference-set closure.
- Missing promises, incomplete closures, and provider failures have explicit behavior and focused tests.

## Graph
- Name: define_promise_guided_cas_retention
- Kind: task
- URL: ../docs/architecture.md#cas-materialization-boundary

## Prerequisites
None.

## Source evidence
- Split from superseded item 1794690183306933487 at the repository owner's direction

## Details
This task does not define compiler output metadata or CAS migration.

# 1795629913811376453 — Define complete CAS migration evidence

## Actor
specdot

## Purpose
Distinguish a complete content-preserving storage migration from a partial copy.

## Requested result
Migrate selected reference-set closures while preserving canonical bytes and CIDs and retain explicit completion evidence.

## Acceptance
- Migration traverses every complete selected reference set.
- Every copied block is checked against its existing CID.
- Missing blocks, changed bytes, mismatched CIDs, and incomplete closure are migration failures.
- Completion evidence distinguishes a complete migration from a partial copy.

## Graph
- Name: define_complete_cas_migration_evidence
- Kind: task
- URL: ../docs/architecture.md#cas-materialization-boundary

## Prerequisites
None.

## Source evidence
- Split from superseded item 1794690183306933487 at the repository owner's direction

## Details
This task is separate from retention policy and executable build-input embedding.
