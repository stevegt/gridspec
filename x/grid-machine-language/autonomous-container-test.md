# Autonomous generated-node container test

This test runs one long-lived order workflow across eleven independently
restartable containers:

- six role nodes: buyer, accounting, manufacturer, inspector, carrier A, and
  carrier B;
- five service nodes: finance, factory, inspection, carrier A, and carrier B.

Every complete node executable is generated as Go from the maintained
`libgrid` Gridasm module and is bound to a separately generated role or service
implementation. Role implementations are compiled from the application
Gridasm; service implementations are compiled from their service Gridasm
modules. Every node has a private block store and Ed25519 key. Nodes exchange
signed `grid-peer/v1` frames directly over their Docker network. During the
workflow the host does not route activations, issue capability tokens, invent
service replies, copy state between nodes, or decide what happens next.

Run the autonomous Go-node and Go-reducer baseline:

```sh
./scripts/test-autonomous-node-containers
```

Run autonomous Go nodes with heterogeneous reducers:

```sh
./scripts/test-autonomous-go-nodes-heterogeneous-reducers
```

Run the Grid-native WASM boundary plus this autonomous workflow:

```sh
./scripts/test-grid-native-wasm
```

That mode keeps the complete nodes as generated Linux/amd64 Go executables,
keeps the five service implementations unchanged, and routes all six role
decisions through separate no-import Grid-kernel and application modules under
wazero. It additionally verifies module build receipts and runtime execution
receipts after the same eleven forced restarts. The application lowering is a
trace-specialized finite-mapping prototype, not yet a general Gridasm-to-WASM
compiler. See [`grid-native-wasm-test.md`](grid-native-wasm-test.md) for the
exact procedure and claim boundary.

The heterogeneous reducer assignment is buyer/browser JavaScript, accounting/Go,
manufacturer/direct WebAssembly Text assembled before deployment, inspector/C
compiled for AVR, carrier A/Rust, and carrier B/native C. The service assignment
is finance/Go, factory/direct WebAssembly Text assembled before deployment,
inspection/native C, carrier A/Rust, and carrier B/native C. Service status and
payload selection execute in those generated targets; the Go node supplies
transport, storage, signatures, and the target launcher.

## Exact procedure

1. Build a separate pinned WABT `wat2wasm` 1.0.32 image used only while
   constructing artifacts.
2. Build the runtime image with Go, Rust, native C, AVR, Chromium, and simavr
   tools, and verify that it contains no `wat2wasm`, `clang`, or `wasm-ld`.
3. Assemble the one checked program and run descriptor.
4. Compile each role reducer and all eleven autonomous node executables. For
   the manufacturer and factory, emit canonical WAT, assemble it into raw
   WebAssembly bytes, and store those bytes plus module artifacts and receipts
   in CAS before any target node starts.
5. Write one read-only CARv2 launch bundle, eleven private keys, eleven checked
   configurations, generated source, executables, and content-addressed build
   receipts into a temporary fixture. Fixture construction happens before the
   workflow begins; it is not a runtime workflow controller.
6. Create an isolated Docker network and start all eleven generated
   executables. The buyer creates the first delivery; after that, only nodes
   send workflow messages.
7. After each role durably queues its first outgoing message, the generated
   role intentionally blocks. After each service durably records its first
   outside-action result but before replying, that generated service blocks.
8. The host observes each durable fault marker, forcibly removes that
   container, and restarts the same executable with the same private store.
9. The nodes recover their inboxes, outboxes, reducer heads, and service
   ledgers, then finish the shared workflow without host participation.
10. The host observes the buyer's completion file, waits until every durable
   inbox and outbox remains empty, and stops every node.
11. A separate verifier container receives the fixture through a read-only
    mount. It verifies all artifact and receipt CIDs, all executable CIDs, all
    source-map classifications, eleven restart markers, six accepted role
    heads, empty pending queues, the expected final result, and exact service
    ledger counts. Repeated outside actions fail verification.

By default the fixture is temporary, but generated source remains present for
the whole test and is available in the failing test directory until Go removes
that test's temporary directory. Checked-in generated exports under
`generated/` remain append-only and are not deleted by this test.

To retain a complete run, first choose a new or empty directory outside the
repository, then pass its absolute path to the existing test script:

```sh
mkdir -m 700 /tmp/gridspec-autonomous-retained
GRID_AUTONOMOUS_FIXTURE_DIR=/tmp/gridspec-autonomous-retained \
    ./scripts/test-autonomous-node-containers
```

Use the heterogeneous-reducer script in the same way when the retained run
should exercise every configured reducer language:

```sh
mkdir -m 700 /tmp/gridspec-autonomous-go-nodes-heterogeneous-reducers
GRID_AUTONOMOUS_FIXTURE_DIR=/tmp/gridspec-autonomous-go-nodes-heterogeneous-reducers \
    ./scripts/test-autonomous-go-nodes-heterogeneous-reducers
```

The selected directory's parent must already exist. The test refuses relative
paths, filesystem roots, paths in the repository, symlinks, files, and
nonempty directories. It prints the absolute retained path before building the
fixture and again when the test exits. Docker containers and the test network
are still removed; the retained directory is not.

The retained directory includes private Ed25519 keys and executable files.
Keep it private, do not publish it, and delete that exact directory manually
after inspection. Useful evidence includes:

- `manifest.json`, `bootstrap.car`, `config/`, `keys/`, `bin/`, and
  `generated/` for the launch description and generated artifacts;
- `build-store/blocks/<CID>` for build-time CAS blocks;
- `runtime/<node>/store/blocks/<CID>` for each node's private runtime CAS;
- `runtime/<role>/store/accepted-head` for the six accepted role transitions;
- `runtime/<node>/store/node-inbox/pending/` and
  `runtime/<node>/store/node-outbox/pending/` for durable queues, which should
  be empty after successful completion;
- `runtime/<service>/store/service-ledger/` for recorded outside actions;
- `runtime/<node>/store/fault-markers/` for forced-restart evidence;
- `runtime/role-buyer/completion.json` for the final workflow result; and
- `verifier.log` for the read-only verifier command, exit status, and output;
  an early workflow failure leaves its status as `not-run`.

Grid-native WASM runs additionally retain
`bootstrap-grid-native-wasm.car`, `grid-native-wasm.json`, and target-step-v1
execution receipts in each role's runtime CAS.

The exact Go-node and target-language reducer sources are retained beneath
`generated/order-fulfillment/autonomous/`. Refreshing the export verifies an
existing receipt directory byte for byte and refuses to overwrite it.
WAT-assigned directories retain both `implementation.wat` and the exact
`implementation.wasm` CAS bytes, plus separate source and module receipts.

The current complete-node/libgrid emitter is Go. The heterogeneous-reducer
gate varies the separately compiled role and service implementations; it does
not provide complete JavaScript, C, WebAssembly, AVR, or Rust agents. Therefore
this procedure must not be described as an autonomous heterogeneous-agent
workflow.

The separate version 2 proof in
[`autonomous-heterogeneous-agent-test.md`](autonomous-heterogeneous-agent-test.md)
does satisfy the combined boundary for complete Linux amd64 and WASI Preview 1
nodes. It does not retroactively turn this heterogeneous-reducer test into a
complete heterogeneous-agent test.

The fixture manifest records `node_backend` and `node_target` separately from
`implementation_backend` and `implementation_target`. The verifier checks both
pairs against their content-addressed artifacts and rejects any mode name that
overstates this boundary. It also checks that the complete-node source map
covers the selected `libgrid` source.

## Failure diagnosis

On startup failure, the test prints the affected container log. On workflow
timeout, it prints all eleven logs. Docker containers and networks are removed
by test cleanup; private stores remain in the Go test fixture long enough for
the read-only verifier and failure reporting.
