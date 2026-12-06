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

# 1796587742062172818 — Revisit compiled libgrid runtime

## Actor
specdot

## Purpose
Preserve an accurate snapshot of the current compiled `libgrid` implementation so it can be reconciled after the Grid micro-ISA and promise primitives are reconsidered.

## Requested result
Review the current complete-node runtime against the future promise-native micro-ISA, retain the parts that still fit, and replace assumptions inherited from the conventional ISA.

## Acceptance
- Retain the repository-grounded description below of current `libgrid` source, compilation, storage, networking, recovery, security, targets, provenance, evidence, and limitations.
- After the micro-ISA decision, audit each described runtime responsibility against the new machine state, primitives, and promise encoding.
- Update runtime specifications, implementation, and tests without misrepresenting template mapping as general Gridasm lowering.
- Preserve immutable historical CIDs and identities; incompatible results receive new identities.

## Graph
- Name: revisit_compiled_libgrid_runtime
- Kind: task
- URL: ../x/grid-machine-language/machine.md#autonomous-heterogeneous-agent-acceptance

## Prerequisites
- default/1796587742062172819 | desired | promise-native micro-ISA decision | ../x/grid-machine-language/machine.md#unresolved-decisions

## Source evidence
- Repository owner's 2026-12-06 request to retain the complete current `libgrid` description and revisit it after reconsidering the ISA
- Current complete-node implementation, protocols, tests, and generated targets described below
- Import alias: reconsider_grid_promise_micro_isa

## Details
> The compiled `libgrid` runtime is the self-contained node framework that surrounds one compiled workflow role or service. It owns persistence, networking, signatures, capability checks, restart recovery, message queues, and dispatch into the application logic.
>
> The most important caveat: today, `libgrid` is only partially compiled from Gridasm. The service rules are directly lowered, but the node orchestration in [node-v2.gridasm](/home/stevegt/lab/gridspec/x/grid-machine-language/libgrid/node-v2.gridasm:1) is implemented primarily by a maintained Go template and supporting Go package, with source-map entries connecting generated functions back to Gridasm functions. It is not yet a general instruction-by-instruction lowering of the `libgrid` Gridasm module.
>
> ## What gets compiled
>
> A complete node build combines:
>
> ```text
> shared workflow program and ISA
> + one role or one service
> + libgrid.node Gridasm
> + service Gridasm, when applicable
> + compiler components
> + backend and target specifications
> + exact toolchain identity
>               ↓
>        complete node bundle
> ```
>
> Each node represents one participant in the shared workflow. There is no central workflow process commanding all participants. A buyer node, manufacturer node, carrier node, finance-service node, and so forth each contain their own projection of the shared program and communicate directly.
>
> The immutable compilation plan records the program, ISA, role or service identity, implementation, `libgrid`, compiler bundle, backend, target, primitive ABI, and toolchain. See [grid-node-compilation-plan-v1.md](/home/stevegt/lab/gridspec/x/grid-machine-language/protocols/grid-node-compilation-plan-v1.md:1).
>
> The compiler then produces:
>
> 1. A generated source bundle.
> 2. A source map.
> 3. An executable bundle.
> 4. A complete-node artifact describing those objects.
>
> There is no separately installed Grid daemon or `libgrid` shared library. The necessary Grid code is linked into each node.
>
> ## What `libgrid.node` specifies
>
> [node-v2.gridasm](/home/stevegt/lab/gridspec/x/grid-machine-language/libgrid/node-v2.gridasm:22) defines this lifecycle:
>
> ```text
> recover
> receive
> dispatch
> send
> ```
>
> Its detailed responsibilities are:
>
> - `recover`: load and verify durable state and update the accepted-head pointer.
> - `receive`: accept a stream, read a peer frame, verify it, persist it, then acknowledge it.
> - `verify-frame`: decode the message, verify its hash and signature, and check its capability scope.
> - `persist-incoming`: deduplicate and durably record incoming data.
> - `dispatch`: execute the linked workflow role.
> - `service`: validate a service request, consult the service ledger, invoke the linked service logic, and record the result.
> - `queue-outgoing`: sign and persist a message before attempting delivery.
> - `send`: connect to another node, send the message, and verify its acknowledgement.
> - `retry`: wait according to local policy and retry queued output.
>
> It imports a narrow platform interface:
>
> - configuration
> - immutable block get/put
> - accepted-head compare-and-swap
> - stream listen/connect/read/write/close
> - retry waiting
> - SHA-256
> - Ed25519 signing and verification
>
> That interface is specified by [grid-primitive-v2.md](/home/stevegt/lab/gridspec/x/grid-machine-language/protocols/grid-primitive-v2.md:1).
>
> ## What the generated runtime actually contains
>
> The generated node contains:
>
> - Startup and configuration handling.
> - The selected role reducer or service evaluator.
> - The ISA interpreter and Grid object encoders.
> - The local disk CAS.
> - Signed transition-history handling.
> - Durable inbox and outbox management.
> - Peer-message encoding and decoding.
> - Routing.
> - Capability-token creation and validation.
> - Service-request deduplication.
> - Restart recovery.
> - Target-specific disk and network code.
>
> The entry point is generated from [go-node-v1.go.tmpl](/home/stevegt/lab/gridspec/x/grid-machine-language/node_templates/go-node-v1.go.tmpl:1), although the version-2 compiler rewrites the old process-launching portions so that role and service code is linked into the node.
>
> The compiler also copies a broad, immutable source closure into the detached build bundle. That closure includes the Grid machine package, CAS code, wire encoding, protocols, templates, and dependencies. The generated source can therefore be built without consulting the ambient repository. See [compiler_sources.go](/home/stevegt/lab/gridspec/compiler_sources.go:5).
>
> ## Startup
>
> At startup, a node:
>
> 1. Reads its deployment configuration.
> 2. Opens its private disk store.
> 3. Imports a checked CARv2 bootstrap bundle into that store.
> 4. Loads its Ed25519 private key.
> 5. Checks that its compiled program, ISA, role or service, and run descriptor agree.
> 6. Loads its explicitly configured routes.
> 7. Opens its listener.
> 8. Processes any inbox or outbox work left by an earlier process.
> 9. Enters a polling loop for incoming work and delivery retries.
>
> The current node configuration supplies local facts such as:
>
> - store directory
> - listening address
> - workflow run CID
> - private-key path
> - bootstrap CAR path
> - routes to other participants
> - retry interval
> - readiness and completion marker paths
>
> Routes bind a selector CID to an exact destination identity, public key, and network address. This lets the caller select a particular provider rather than dispatching to an arbitrary provider.
>
> ## Disk storage
>
> Every node has an independent disk store. Its important layout is approximately:
>
> ```text
> store/
> ├── blocks/<CID>
> ├── accepted-head
> ├── node-inbox/
> │   ├── pending/
> │   └── processed/
> ├── node-outbox/
> │   ├── pending/
> │   └── sent/
> ├── service-ledger/
> └── fault-markers/
> ```
>
> The CAS implementation is [directory_store.go](/home/stevegt/lab/gridspec/x/grid-machine-language/directory_store.go:16):
>
> - Each immutable block is stored as `blocks/<CID>`.
> - Reads recompute and verify the CID.
> - Writes verify the CID before writing.
> - Blocks are written to temporary files, synced, and atomically renamed.
> - `accepted-head` points to the latest signed local transition.
> - Updating `accepted-head` uses comparison-and-swap and verifies that the new transition extends the expected predecessor.
>
> Not everything is currently in CAS. Inbox frames, outbox records, service-ledger entries, and operational markers are ordinary durable files. The semantic messages, states, transitions, signatures, capabilities, continuations, and results they reference are CAS blocks.
>
> ## Network protocol
>
> Nodes exchange length-prefixed canonical CBOR frames:
>
> ```text
> length
> grid([
>     protocol,
>     kind,
>     sender,
>     destination,
>     root,
>     blocks
> ])
> ```
>
> The frame carries a root CID plus the exact immutable blocks needed by the receiver. See [grid-peer-v1.md](/home/stevegt/lab/gridspec/x/grid-machine-language/protocols/grid-peer-v1.md:1).
>
> When receiving a frame, the node:
>
> 1. Enforces the frame-size limit.
> 2. Checks canonical encoding.
> 3. Verifies every block against its CID.
> 4. Imports the blocks into its own CAS.
> 5. Verifies the signed semantic message.
> 6. Verifies program, run, sender, and destination.
> 7. Writes the frame to its durable inbox.
> 8. Only then returns a signed acknowledgement.
> 9. Processes the inbox independently of the network connection.
>
> When sending, the node:
>
> 1. Signs the semantic message.
> 2. Builds the required block closure.
> 3. Writes the entire frame to its pending outbox.
> 4. Connects to the selected peer.
> 5. Sends the frame.
> 6. Waits for a signed acknowledgement naming the original root.
> 7. Moves the outbox record from `pending` to `sent`.
>
> Failure before acknowledgement leaves the record pending, so it is retried after a process or container restart.
>
> ## Role execution
>
> A role node processes either a handoff from another role or a reply from a service.
>
> It executes one bounded region of the shared workflow until it reaches one of three boundaries:
>
> - `handoff`: send the continuation to another role.
> - `request`: request an outside service.
> - `halt`: record final completion.
>
> Before accepting the result, it stores and signs an `AgentTransition` containing:
>
> - the previous accepted transition
> - program and run
> - incoming message
> - program counter
> - state before and after
> - outcome
> - continuation
> - outgoing message
> - execution limits
> - logical clock
>
> It then atomically advances `accepted-head`.
>
> `local-get`, `local-put`, `global-get`, and `global-put` are logical program-memory operations inside this bounded execution. They do not perform network requests or arbitrary filesystem access. `libgrid` handles the persistence and communication around the reducer.
>
> ## Service execution
>
> A service node handles two message types:
>
> - A capability request.
> - A service invocation.
>
> For a capability request, the selected provider issues a signed token scoped to the caller, run, protocol, capability class, and logical-clock interval.
>
> For a service request, the node:
>
> 1. Verifies that the caller signed the corresponding accepted workflow transition.
> 2. Verifies the capability token.
> 3. Uses the request CID as its service-ledger key.
> 4. Reuses an existing recorded reply if that request was already handled.
> 5. Otherwise invokes the linked service evaluator.
> 6. Stores and signs the reply.
> 7. Commits the ledger record.
> 8. Queues the reply.
>
> This prevents the current simulated service action from being repeated after a restart. It does not yet provide general exactly-once execution against UPS, a bank, or another external system; a production adapter would need an idempotency or reconciliation protocol with that system.
>
> The current service modules are small deterministic fixtures such as [service-finance-v2.gridasm](/home/stevegt/lab/gridspec/x/grid-machine-language/libgrid/service-finance-v2.gridasm:1). They simulate outcomes rather than calling production services.
>
> ## Recovery
>
> Recovery is based on signed immutable history, not process memory.
>
> If a node crashes after committing a transition but before finishing inbox or outbox bookkeeping, `RunOrRecoverAgentOnce` searches the accepted transition chain for the same input. It reconstructs the deterministic result and checks it against the stored transition instead of executing a second transition.
>
> The pending outbox is then recreated or reused byte-for-byte and delivery resumes. Service nodes similarly consult the service ledger before invoking their service logic again.
>
> This gives process/container restart recovery for the tested workflow. It does not yet provide automatic store replication, machine migration, or recovery after loss of the node’s disk.
>
> ## Current targets
>
> The complete-node compiler currently has one backend: Go.
>
> It supports two complete-node targets:
>
> - Linux/amd64: one statically linked executable that calls the operating system directly.
> - WASI Preview 1: a complete semantic `node.wasm` plus a generated native `node` host.
>
> For WASI, filesystem access, CAS, encoding, signatures, queues, workflow decisions, and service logic remain inside `node.wasm`. WASI Preview 1 lacks TCP, so the native host provides only opaque listen, accept, connect, read, write, deadline, and close operations through JSON messages over standard input/output. It cannot interpret Grid messages or choose workflow transitions. See [grid-node-target-wasip1-v1.md](/home/stevegt/lab/gridspec/x/grid-machine-language/protocols/grid-node-target-wasip1-v1.md:1).
>
> The WASI bundle still requires the exact declared Wasmtime runtime. Its filename, version, and SHA-256 are included in the toolchain identity.
>
> The C, Rust, JavaScript, browser, AVR, and standalone WASM outputs elsewhere in the repository are currently reducer implementations—not complete nodes containing a target-native `libgrid` runtime.
>
> ## Provenance
>
> The generated source and executable bytes carry an ordered `build-inputs` chain:
>
> - Source generation names the compilation-plan CID and compiler-bundle CID.
> - Executable generation adds the source-bundle CID and toolchain CID.
>
> Native executables carry this in a binary trailer. WebAssembly modules carry it inside the module. `ExtractBuildInputs` reads it directly from the executable bytes; executing a node does not require fetching or rehashing the named source blocks.
>
> The source map separately labels generated material as:
>
> - Gridasm semantics
> - role/service implementation
> - compiler machinery
> - backend machinery
> - platform machinery
>
> That distinction is defined in [grid-node-source-map-v2.md](/home/stevegt/lab/gridspec/x/grid-machine-language/protocols/grid-node-source-map-v2.md:1).
>
> ## Security properties
>
> Currently implemented:
>
> - Ed25519 identities.
> - Signed workflow transitions.
> - Signed peer messages and acknowledgements.
> - Explicit provider selection.
> - Capability tokens scoped by caller, run, protocol, capability class, and clock.
> - CID verification of transferred blocks.
> - Bounded frame sizes and execution limits.
>
> Not currently implemented:
>
> - Transport encryption or message confidentiality.
> - Key-management hardware or production secret storage.
> - Provider discovery or route migration.
> - Network-level resistance to traffic analysis.
> - Automatic trust scoring, financial settlement, or promise accounting.
>
> ## Evidence
>
> The repository’s combined test runs one order workflow across eleven independent complete nodes: six WASI nodes and five native Linux nodes. The host launches, disrupts, restarts, observes, and stops containers; it does not route workflow messages or manufacture service replies. See [autonomous-heterogeneous-agent-test.md](/home/stevegt/lab/gridspec/x/grid-machine-language/autonomous-heterogeneous-agent-test.md:1).
>
> That test exercises:
>
> - direct node-to-node messaging
> - capability negotiation
> - role handoffs
> - service calls
> - disk CAS per node
> - durable inboxes and outboxes
> - restart after queued output
> - restart after a recorded service action
> - recovery without repeating that action
> - final completion and ledger verification
>
> It proves heterogeneous deployment targets—Linux and WASI—not multiple complete-node compiler backends.
>
> ## Important shortcomings
>
> The main architectural shortcomings are:
>
> - The runtime is still hardwired to `OrderWorkflow` and `BootstrapOrderWorkflow`; it is not yet application-independent.
> - `node-v2.gridasm` is currently more of a checked semantic contract than the sole executable implementation. The substantial behavior lives in a Go template and Go support code.
> - The source map proves attribution, not semantic equivalence between every Gridasm instruction and the Go implementation.
> - The detached source bundle contains a much broader Go source closure than a cleanly factored runtime should require.
> - Inbox, outbox, and service-ledger state are ordinary files rather than a unified CAS-rooted node state.
> - Scheduling is a simple polling ticker.
> - Routes are static deployment configuration.
> - Only Linux/amd64 and WASI Preview 1 are complete-node targets.
> - The service implementations are deterministic test fixtures.
> - The runtime has no retention-promise, garbage-collection, or CAS-migration loop.
> - The WASI test proves process/container restart recovery, not sudden-power-loss durability.
>
> The most important next step is to replace the hand-maintained Go-template correspondence with a real `libgrid` lowering boundary: compile the node Gridasm semantics into a target-independent runtime representation, generate the platform implementation from that representation, and use differential tests to compare it with the present runtime.
>
> Comment audit: PASS — no files changed.
> Intent provenance audit: PASS — no behavior changes.

# 1796587742062172819 — Reconsider Grid promise micro-ISA

## Actor
specdot

## Purpose
Determine whether the Grid machine should target a small promise-native micro-ISA inspired by bit-slice and microprogrammed architectures rather than the current conventional instruction set.

## Requested result
Derive the machine’s low-level state, control format, primitives, and promise operations from first principles, then decide what replaces or remains beneath ISA v2.

## Acceptance
- Study relevant bit-slice and microprogrammed architecture patterns and state exactly which ideas apply to decentralized content-addressed Grid execution.
- Distinguish ISA, micro-ISA, microinstruction or control-word format, opcode modules, microcode, and implementation-specific microarchitecture.
- Inventory current ISA v2 operations and primitives and classify each as keep, lower, decompose, or remove; do not assume the current primitive set is correct.
- Specify promise creation, offering, selection, acceptance, invocation, keeping, breaking, and observation at the lowest useful deterministic level rather than only as side-action or capability metadata.
- Define canonical machine state, control and next-step rules, the CAS and message boundary, the authority and capability relationship, traps, resource bounds, and content identity.
- Lower at least one cross-agent promise interaction and one existing workflow fragment to proposed microinstructions and compare them with ISA v2.
- Decide the assembler, verifier, interpreter, conformance, and compatibility implications; preserve old identities and give an incompatible ISA a new CID.
- Reconcile dependent `libgrid`, DSL, Grid IR, WebAssembly, assembler, compiler, and stack work before treating any of it as final.
- Record unresolved tradeoffs; do not accept a merely conventional ISA renamed as a micro-ISA.

## Graph
- Name: reconsider_grid_promise_micro_isa
- Kind: decision
- URL: ../x/grid-machine-language/machine.md#unresolved-decisions

## Prerequisites
- default/1793070676095011425 | ordinary | conventional ISA v2 baseline | ../x/grid-machine-language/machine.md#implemented-exact-isa-v2

## Source evidence
- Repository owner's 2026-12-06 concern: “I think the right ISA is actually a micro-ISA similar to that used with bit-slice architectures.”
- Repository owner's 2026-12-06 concern: “I don't think we have the right primitives yet.”
- Repository owner's 2026-12-06 concern: “I don't think we have promises encoded at a low-enough level yet—the ISA we have so far looks pretty conventional instead.”
- Completed item 1793070676095011425, which defines the current conventional ISA v2 baseline

## Details
Treat the concern as an unresolved architectural decision. The existing ISA remains an immutable experimental baseline, not the accepted final machine. Do not silently redefine its semantics or reuse its CID for an incompatible design.
