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

# 1794009296555373039 — Evaluate WASM for pluggable pCID handlers

## Actor
specdot

## Purpose
Determine whether most or all Grid applications and pCID handlers should compile to restricted WebAssembly so handlers can be loaded as fast in-process plugins while preserving content-addressed identity, capability security, portability, failure isolation, and support for constrained targets.

## Requested result
Produce an evidence-backed architecture decision comparing in-process WASM pCID handlers with persistent out-of-process handlers using framed standard input and output, plus any justified hybrid or ahead-of-time option, and prototype and benchmark enough of each design to decide where each execution boundary belongs.

## Acceptance
- Define the separate boundaries for a whole Grid application, a role-specific artifact, and an individual pCID handler; do not treat whole-application WASM and per-handler WASM as the same decision.
- Compare at least restricted in-process WASM loaded from CAS by pCID, a persistent separate handler process using framed standard input and output, and a hybrid or ahead-of-time native cache derived from the same authoritative module.
- Prototype loading the exact WASM module selected by a pCID from CAS, validating its ABI and allowed imports, instantiating it, and dispatching repeated calls without ambient filesystem, network, clock, randomness, or process authority.
- Benchmark cold load and instantiation, warm-call latency and throughput, memory use, payload copying and serialization, and host-call overhead against a realistic persistent process; record the hardware, runtime, compiler, payload sizes, and benchmark method.
- Analyze crash and trap containment, memory isolation, capability-mediated host calls, cancellation, resource bounds, malicious modules, diagnostic output, framing failures, and secret leakage; verify rather than assume that a WASM trap cannot terminate or corrupt its host.
- Evaluate servers, browsers, WASI systems, mobile targets, and embedded or IoT targets where a WASM engine may be impractical; keep native or ahead-of-time outputs as derived artifacts keyed by the authoritative module, ABI, compiler, and target.
- Define content-addressed handler selection and versioning, including the handler-module CID, import-ABI CID, runtime or compiler identity, conformance vectors, and build or execution receipts; do not select semantic handlers through mutable names.
- Explain how durable workflow state remains outside a transient module instance and how restart, migration, replay, and multi-node execution behave under each option.
- Recommend a default execution boundary and explicit exceptions, supported by measured results; do not claim that standard-I/O process communication is slower without representative evidence.
- Add deterministic conformance tests and repeatable benchmark commands, and keep normal repository validation passing.

## Graph
- Name: evaluate_wasm_pcid_handlers
- Kind: decision
- URL: ../x/grid-machine-language/machine.md#portable-opcode-modules

## Prerequisites
- default/1793922995119102520 | ordinary | complete-node WASI evidence | ../x/grid-machine-language/machine.md#autonomous-heterogeneous-agent-acceptance

## Source evidence
- Repository owner's 2026-11-06 direction to investigate compiling most or all Grid applications as WASM modules for pluggable pCID handlers
- `x/grid-machine-language/machine.md` portable-opcode-module and heterogeneous-target boundaries
- `x/grid-machine-language/durable-runtime.md` unresolved portable opcode format decision
- Existing autonomous heterogeneous-agent proof and its WASI target experience

## Details
The central hypothesis is that restricted in-process WASM can combine portable content-addressed handlers with lower dispatch overhead than process IPC. Test that hypothesis rather than assuming it: a persistent process can amortize startup, while WASM can still incur validation, copying, serialization, host-call, and runtime costs. Treat stronger operating-system isolation and language freedom as real benefits of the process design, and preserve a hybrid when the evidence shows that different trust or target environments need different boundaries.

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

# 1794012202721493489 — Prototype component-composed WASM layers

## Actor
specdot

## Purpose
Turn the recommended four-layer Grid architecture into concrete interface and execution evidence without placing a second WebAssembly interpreter inside Grid-kernel WASM.

## Requested result
Build a minimal composed WebAssembly example in which an application component imports a Grid-aware kernel interface, a Grid-kernel component imports a Grid-blind native host interface, and one host WebAssembly virtual machine links and runs both components.

## Acceptance
- Define one typed application-to-kernel interface for pCID dispatch, messages, promises, capabilities, durable state, suspension, resumption, and results.
- Define a separate typed kernel-to-host interface limited to opaque storage, byte transport, waiting, cryptography, diagnostics, devices, and resource enforcement.
- Compile a small application source through application WASM and compose it with kernel WASM in one host engine; the baseline must not embed another WASM interpreter inside kernel WASM.
- Prove by import inspection that application WASM cannot call native storage, network, clock, process, or device functions directly.
- Prove by host implementation and tests that native code does not parse pCIDs, Grid messages, promises, capability tokens, continuations, or application state.
- Exercise dynamic pCID handling by having kernel semantics resolve an exact application-module CID while the host performs only generic module retrieval, validation, linking, instantiation, and invocation.
- If dynamic Component Model composition cannot safely provide that boundary, demonstrate the smallest alternative: precomposition, a generic host loader, or an embedded interpreter, and quantify what semantic authority moves at that boundary.
- Suspend one invocation into an explicit durable continuation, destroy every live WASM instance, and resume from stored state without repeating an accepted outside action.
- Measure module validation, composition, instantiation, warm invocation, application-to-kernel calls, kernel-to-host calls, memory copying, and persistent instance memory; do not add a standard-I/O or separate-process comparison.
- Test missing or corrupt module data, forbidden imports, incompatible interface versions, kernel mismatch, application trap, kernel trap, native host failure, cancellation, memory limits, and instruction or time bounds.
- Keep exact application, kernel, interface, compiler, target, engine, conformance, and derived-cache identities in build and execution receipts.
- Record the demonstrated advantages: portable content-addressed artifacts, typed capability boundaries, kernel mediation, cross-language applications, independent kernel and application versioning, and derived ahead-of-time caches.
- Record the demonstrated costs and risks: dynamic-loading complexity, boundary copying, explicit continuation machinery, uneven runtime support, constrained-device exceptions, native-host trust, debugging difficulty, and interface-version combinations.
- Feed the prototype results into default/1794012020200371637 before selecting the normal Grid compilation and execution architecture.

## Graph
- Name: prototype_component_composed_wasm_layers
- Kind: task
- URL: ../x/grid-machine-language/machine.md#portable-opcode-modules

## Prerequisites
- default/1793922995119102520 | ordinary | complete-node WASI evidence | ../x/grid-machine-language/machine.md#autonomous-heterogeneous-agent-acceptance

## Source evidence
- Repository owner's 2026-11-06 request to preserve the component-composition recommendation and its advantages and disadvantages on the stack
- Repository owner's decision that standard-I/O handler comparison is out of scope
- WebAssembly Component Model composition and WIT-world model
- WASI capability-oriented imports and current asynchronous component interfaces
- Existing Grid complete-node WASI experiment and native primitive-host boundary

## Details
Use one WebAssembly engine to compose application and kernel components as the preferred baseline. The application-to-kernel interface is intentionally Grid-aware; the kernel-to-host interface is intentionally Grid-blind. The main unresolved problem is dynamic pCID loading: component composition normally happens in the host runtime, so the prototype must show how the kernel retains module-selection meaning while native code performs only generic loading mechanics. Literal WASM-inside-WASM remains an evaluated fallback, not the default, because it adds another interpreter and memory boundary. Long-running execution must use explicit stored continuations rather than assuming that an in-process asynchronous WASM stack survives a restart.
