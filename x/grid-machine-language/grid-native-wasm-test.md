# Grid-native WASM message test

This experiment tests a four-layer execution boundary without making a host
language, WIT type, or live WebAssembly instance authoritative for Grid
meaning:

~~~text
application source or DSL
    -> application core WebAssembly
    -> target-step-v1 Grid messages

Grid-kernel source
    -> Grid-kernel core WebAssembly
    -> grid-primitive-v3 Grid messages

native host
    -> CAS, WebAssembly engine, sockets, signatures, hashes, and waiting
~~~

Application and Grid-kernel modules are separate no-import core WebAssembly
modules. The native host loads exact blocks by CID, applies local bounds, and
implements only generic primitive operations. A Grid-kernel module, not native
Go code, selects the application-module CID for a request.

## Authority and message flow

`target-step-v1` is a canonical Grid-CBOR message ABI. Both module kinds
retain the core exports `memory`, `grid_request_pointer`,
`grid_response_pointer`, `grid_wire_capacity`, `grid_instruction_cost`, and
`grid_run_request`. Four fixed memory pages hold request, response, compiled
mapping data, and a twelve-byte optional Component return record.

The existing deterministic target-step wire message is carried unchanged as:

~~~text
grid([target-step-v1, "target-request", target-bytes])
grid([target-step-v1, "target-response", target-bytes])
~~~

The flow for one role decision is:

~~~text
checked target request
    -> canonical target-request message
    -> fresh Grid-kernel instance
    -> grid-primitive-v3 wasm-call(module-CID, ABI-CID, request)
    -> fresh application instance loaded from disk CAS
    -> canonical target-response message
    -> fresh Grid-kernel instance
    -> checked target result
~~~

Every instance is disposed before the next message turn. Execution receipts
bind the kernel artifact, selected application module, ABI, primitive ABI,
engine description, request, response, status, invocation counts, disposal
counts, and copied bytes. Loading a receipt reopens and validates its kernel,
application module, and messages from CAS.

`grid-primitive-v3` retains the opaque version 2 host operations and adds
generic WebAssembly validate, instantiate, invoke, dispose, and call
operations. The native implementation does not parse application promises,
roles, continuations, or handler names. Modules have no ambient filesystem,
network, clock, process, randomness, device, or host imports.

## CAS is in the execution path

The compiler publishes source, source map, generated WAT, raw module,
application or kernel artifact, build receipt, protocol documents, WIT,
conformance vectors, compiler description, target description, and assembler
description as immutable blocks. `TargetStepV1ClosureCIDs` expands build
receipts into the exact deployment closure, including every mapped request and
response.

The eleven-node launch CAR extends the existing checked workflow closure with
those blocks. Each node imports that CAR into its private disk CAS before
execution. The primitive host retrieves and verifies the selected module block
by CID for every fresh instance. CAS is therefore neither an optional archive
nor a packaging step after code generation.

## Optional WIT Component view

The generated WIT interface is deliberately only:

~~~wit
run: func(request: list<u8>) -> result<list<u8>, list<u8>>;
~~~

It contains no resource, future, stream, promise, capability, state, or
continuation type. Generated core modules also expose the legacy Canonical ABI
names needed to wrap that byte function. Legacy naming is intentional: the
standard32 form requires a second memory export name, while current Component
tooling rejects a core module that exports one memory twice.

The pinned component-tools image contains:

- `wasm-tools` 1.260.0, archive SHA-256
  `2112785b5cf397dc348002988ce65c4db48fea728543eb18e4df21f674c7fcdc`;
- Wasmtime 50.0.1, archive SHA-256
  `685466455dd42a14774a86c36c8f2e45cbb9bd6d92a850139315df60a75498a5`.

The Component test embeds WIT metadata, packages the generated core module,
validates the Component, invokes it under Wasmtime with the exact request
bytes, and requires the exact expected response bytes. The tool containers run
without networking. The resulting Component and evidence report are retained,
and the Component bytes are put in CAS. This is a derived interoperability
view: the core module CID and Grid messages remain authoritative.

## Focused restart and provider selection

The focused test builds two competing application modules. One kernel selects
the requested provider by module CID. Provider A cannot perform provider B's
outside action. Provider B writes one action block, returns a durable
suspension message, destroys every instance and host, reopens the disk store,
and finishes from the suspension message. Replaying the same accepted input
does not write the outside-action block again.

Failure tests cover malformed messages, missing and corrupt blocks, forbidden
imports, wrong memory shape, ABI mismatch, instruction and byte limits, module
and kernel traps, deadline and parent cancellation, stream cancellation, stale
handles, primitive failure, capability denial, and replay.

Local byte, instruction, turn, and time ceilings are one executor's explicit
service promise. They are not fuel with a universally agreed price and do not
replace capability promises.

## Eleven-node autonomous workflow

The `grid-native-wasm` autonomous mode runs the existing order workflow in six
role containers and five service containers. After launch, the host only
observes, disrupts, restarts, and stops containers. Nodes exchange messages,
grant and redeem capabilities, invoke services, persist state, recover, and
finish the shared workflow themselves.

All six role decisions pass through role-specific Grid-kernel modules and
application modules under wazero. Every role writes validated execution
receipts. All eleven nodes are forcibly stopped at their durable fault point
and recover. The read-only verifier requires all restart markers, six accepted
heads, empty queues, the expected final result, exact outside-action ledger
counts, exact module build receipts, and at least one valid execution receipt
for every role.

The six role configurations deliberately omit the legacy launcher-directory
and repository-root paths. This proves that those roles do not compile or
launch child reducer processes after startup. The five unchanged service
implementations still use their existing process-target path, which is part of
the explicit scope limitation below.

This is exact evidence for generated Linux/amd64 Go nodes using wazero for the
new role boundary. It is not a new complete heterogeneous-host result, and it
does not claim browser, mobile, IoT, another WebAssembly engine, or pure-WASM
libgrid support.

The application modules in this experiment are finite mapping modules. Their
inputs and outputs are recorded by exercising the already checked generated
role artifacts against the exact run inputs before deployment. At runtime the
containers use the WASM modules, not those build-time reducers. This proves the
message, CAS, selection, lifecycle, restart, and host boundaries, but it is a
trace-specialized compiler experiment—not yet a general Gridasm-to-WASM
compiler. The retained `grid-native-wasm.json` report states that limitation.

The five service implementations are unchanged in this mode. Their durable
ledgers remain the authority for outside-action idempotency.

## Repeatable procedure

Run:

~~~sh
scripts/test-grid-native-wasm
~~~

The script builds or reuses the pinned WAT assembler and Component tool
images, then runs:

1. protocol, focused restart, failure, and Component conformance tests;
2. validation, instantiation, warm-call, application/kernel, kernel/host,
   copying, and retained-linear-memory benchmarks; and
3. the eleven-container autonomous workflow with forced restarts and a
   read-only verifier.

Set `GRID_AUTONOMOUS_FIXTURE_DIR` to an existing empty directory to choose the
retained root. Otherwise the script creates a root under `/tmp` and prints it.
Important retained paths are:

~~~text
environment.log
conformance.log
benchmarks.log
autonomous.log
store/blocks/                         focused disk CAS
component/application.core.wasm
component/application.component.wasm
component/component.json
autonomous/bootstrap-grid-native-wasm.car
autonomous/grid-native-wasm.json
autonomous/runtime/<node>/store/      eleven private disk stores
autonomous/verifier.log
~~~

The benchmark log is machine-specific evidence, not a portable performance
promise. It separately reports cold validation, validation-plus-instantiation,
warm invocation, complete application/kernel exchange, kernel/host primitive
exchange, byte-copy sizes, and exactly 262144 bytes of retained linear memory
for one live four-page instance.
