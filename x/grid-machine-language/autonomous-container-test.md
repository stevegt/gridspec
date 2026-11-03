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

Run the all-Go first gate:

```sh
./scripts/test-autonomous-node-containers
```

Run the heterogeneous role-reducer gate:

```sh
./scripts/test-autonomous-heterogeneous-containers
```

The heterogeneous role assignment is buyer/browser JavaScript, accounting/Go,
manufacturer/C compiled to WebAssembly, inspector/C compiled for AVR,
carrier A/Rust, and carrier B/native C. The service assignment is finance/Go,
factory/C compiled to no-WASI WebAssembly, inspection/native C, carrier A/Rust,
and carrier B/native C. Service status and payload selection execute in those
generated targets; the Go node supplies transport, storage, signatures, and
the target launcher.

## Exact procedure

1. Build the pinned test image containing the Go, Rust, C, WebAssembly, AVR,
   Chromium, and simavr tools.
2. Assemble the one checked program and run descriptor.
3. Compile each role reducer and all eleven autonomous node executables.
4. Write one read-only CARv2 launch bundle, eleven private keys, eleven checked
   configurations, generated source, executables, and content-addressed build
   receipts into a temporary fixture. Fixture construction happens before the
   workflow begins; it is not a runtime workflow controller.
5. Create an isolated Docker network and start all eleven generated
   executables. The buyer creates the first delivery; after that, only nodes
   send workflow messages.
6. After each role durably queues its first outgoing message, the generated
   role intentionally blocks. After each service durably records its first
   outside-action result but before replying, that generated service blocks.
7. The host observes each durable fault marker, forcibly removes that
   container, and restarts the same executable with the same private store.
8. The nodes recover their inboxes, outboxes, reducer heads, and service
   ledgers, then finish the shared workflow without host participation.
9. The host observes the buyer's completion file, waits until every durable
   inbox and outbox remains empty, and stops every node.
10. A separate verifier container receives the fixture through a read-only
    mount. It verifies all artifact and receipt CIDs, all executable CIDs, all
    source-map classifications, eleven restart markers, six accepted role
    heads, empty pending queues, the expected final result, and exact service
    ledger counts. Repeated outside actions fail verification.

The fixture is temporary, but generated source remains present for the whole
test and is available in the failing test directory until Go removes that
test's temporary directory. Checked-in generated exports under `generated/`
remain append-only and are not deleted by this test.

The exact heterogeneous node and implementation sources are retained beneath
`generated/order-fulfillment/autonomous/`. Refreshing the export verifies an
existing receipt directory byte for byte and refuses to overwrite it.

The current complete-node/libgrid emitter is Go. The heterogeneous gate varies
the separately compiled role and service implementations; it does not yet
provide complete JavaScript, C, WebAssembly, AVR, or Rust libgrid runtimes.

## Failure diagnosis

On startup failure, the test prints the affected container log. On workflow
timeout, it prints all eleven logs. Docker containers and networks are removed
by test cleanup; private stores remain in the Go test fixture long enough for
the read-only verifier and failure reporting.
