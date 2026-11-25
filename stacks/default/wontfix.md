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

Permanent abandonment reason: Superseded by the approved heterogeneous-target plan; a mandatory generic runtime is not the deployment boundary.

Approval evidence: Repository owner approved Revised Plan v2 on 2026-10-31.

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

Permanent abandonment reason: Superseded by the pure-WASM Grid stack; the standard-I/O handler comparison is explicitly out of scope.

Approval evidence: Repository owner on 2026-11-06: we do not need to test the stdio handler.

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

Permanent abandonment reason: Superseded by the approved Grid-native message ABI plan; WIT remains an optional generated adapter rather than semantic authority.

Approval evidence: Repository owner on 2026-11-08 approved Revised Plan v3 and requested implementation.

# 1794690183306933487 — Preserve provenance and compositional CAS

## Actor
specdot

## Purpose
Keep compilation reproducible, system construction understandable, and storage replaceable without making a future CAS migration a prerequisite for useful Grid programs.

## Requested result
Make source and compiler identity part of every compile result, compose larger Grid systems from small independently tested components, and use the existing local rudimentary CAS while promises and reference sets control retention, garbage collection, and later storage migration.

## Acceptance
- Every compile output includes the CID of its exact source and the CID of its exact compiler.
- Loading or verifying a compile output resolves both CIDs, verifies their bytes, and rejects missing, corrupt, or substituted source and compiler blocks.
- Complex systems are assembled from small components with narrow versioned boundaries, focused tests, and explicit composition receipts rather than one monolithic compiler or runtime.
- Integration tests prove that the independently tested components compose into the intended complete behavior.
- The first implementation builds on the existing local rudimentary CAS instead of requiring a replacement CAS.
- Retention promises and explicit reference sets identify the blocks that must remain available; garbage collection cannot remove promised or reachable blocks.
- Migration to a later CAS preserves canonical bytes and CIDs, verifies the complete selected reference sets, and records enough evidence to distinguish a complete migration from a partial copy.
- Documentation states which retention and migration properties are currently implemented, which are promises made by providers, and which remain future work.
- Focused provenance, composition, retention, garbage-collection, and migration tests plus the normal repository validation suite pass.

## Graph
- Name: preserve_provenance_and_compositional_cas
- Kind: task
- URL: ../docs/architecture.md#cas-materialization-boundary

## Prerequisites
None.

## Source evidence
- Repository owner's 2026-11-14 direction that every compile output name its source and compiler CIDs, complex systems use small tested components, and local CAS evolve through promise- and reference-set-guided retention and migration

## Details
Treat the local CAS as a useful first storage implementation, not as disposable scaffolding and not as the final universal store. Content identity stays stable across providers. Promises describe who undertakes to retain or serve blocks; reference sets describe the exact closures those promises cover. Later garbage collection and migration must consume those explicit records rather than infer importance from incidental local access.

Permanent abandonment reason: Superseded by separate build-input, composition, retention, and migration tasks

Approval evidence: Repository owner approved the split in the Embed Build Inputs in Executables plan and requested implementation on 2026-11-25
