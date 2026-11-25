# Autonomous heterogeneous-agent test

This test runs one long-lived order workflow across eleven complete nodes. It
is the first combined proof in this repository that is both autonomous and
heterogeneous at the complete-node boundary:

- after launch, the host only observes durable markers, restarts containers,
  observes completion, stops containers, and starts a read-only verifier;
- every role or service implementation and its `libgrid` runtime are linked
  into the executable for that node's declared target; and
- no target is a foreign reducer hidden behind a complete Go node.

The current proof deliberately covers two complete-node targets. It does not
claim complete JavaScript, C, Rust, AVR, browser, or device nodes.

| Complete node | Target |
| --- | --- |
| buyer role | WASI Preview 1 |
| accounting role | Linux amd64 |
| manufacturer role | WASI Preview 1 |
| inspector role | Linux amd64 |
| carrier A role | WASI Preview 1 |
| carrier B role | Linux amd64 |
| finance service | WASI Preview 1 |
| factory service | Linux amd64 |
| inspection service | WASI Preview 1 |
| carrier A service | Linux amd64 |
| carrier B service | WASI Preview 1 |

Both targets use the versioned complete-Go-node backend. The Linux target is
one static native executable. The WASI target is a semantic `wasip1/wasm`
module plus a generated native host that supplies only opaque TCP stream
operations missing from WASI Preview 1. CAS, signatures, durable queues,
workflow scheduling, role decisions, and service rules remain in the WASI
module.

## Run it

The required tools are Docker, Go, and Wasmtime:

```sh
./scripts/test-autonomous-heterogeneous-agents
```

The script builds the pinned observation/verifier image, compiles all eleven
complete nodes, and runs this one test:

```text
TestAutonomousHeterogeneousAgentWorkflow
```

The six-minute no-progress guard resets after every observed durable marker
and successful restart. Six sequential WASI restarts each recheck the launch
CAR against that node's own disk CAS, so one fixed budget for the entire run
would confuse continued progress with failure. The guard is not a workflow
clock and does not let the host advance a node.

## Exact procedure

1. Assemble the checked order program and create its run descriptor.
2. Store the version 2 Gridasm `libgrid` and service modules, compiler
   components, backend, target, primitive, conformance, and toolchain
   identities in the build CAS.
3. Compile six linked role implementations and five linked service
   implementations.
4. Compile every complete node from one immutable compilation plan. Retain its
   source bundle, source map, executable bundle, artifact, and receipt.
5. Materialize each source bundle and executable bundle. A WASI executable
   bundle contains `node`, the generated primitive host, and `node.wasm`, the
   complete semantic node.
6. Write one checked CARv2 launch bundle, eleven independent Ed25519 private
   keys, and eleven deployment configurations before starting any node.
7. Create an isolated Docker network and start all eleven complete-node
   artifacts. The buyer emits the initial message; after that only nodes route
   signed peer frames and invoke services.
8. Each role blocks after durably queuing its first outgoing message. Each
   service blocks after durably recording its first outside action but before
   replying.
9. The host observes each marker, removes that container, and starts the same
   artifact against the same private store. It does not deliver the pending
   frame or create the reply.
10. The nodes recover, finish the workflow, and drain every durable inbox and
    outbox. The host then stops them.
11. A separate verifier container receives only a read-only fixture mount and
    validates the result.

## What the verifier checks

For every node, the verifier loads the canonical version 2 artifact and
receipt, checks the receipt against every artifact field, and checks the
declared complete-node backend and target. It rejects targets outside the
checked Linux/WASI matrix and rejects a matrix containing only one target.

It also checks:

- every executable file against the CID in its bundle;
- a WebAssembly magic header for each WASI semantic module and no unexpected
  module in a native bundle;
- source-map provenance for both the selected implementation and version 2
  `libgrid` source;
- all eleven durable restart markers;
- an accepted transition head for every role;
- empty durable inboxes and outboxes;
- the exact program, run, and final result in the buyer's completion record;
  and
- exact service-ledger counts, including three distinct carrier-B actions.

Any repeated outside action changes a ledger count and fails verification.

## Retain a run

Choose a new or empty private directory outside the repository:

```sh
mkdir -m 700 /tmp/gridspec-heterogeneous-retained
GRID_AUTONOMOUS_FIXTURE_DIR=/tmp/gridspec-heterogeneous-retained \
    ./scripts/test-autonomous-heterogeneous-agents
```

The retained directory contains private keys, so do not publish it. Useful
evidence includes:

- `heterogeneous-manifest.json` for complete-node and implementation
  identities;
- `bootstrap-v2.car` and `build-store/blocks/` for checked launch inputs;
- `source-v2/<node>/` and `bin-v2/<node>/` for exact generated output;
- `runtime/<node>/store/` for each independent disk CAS, durable queues,
  accepted head, restart marker, and service ledger;
- `runtime/role-buyer/completion.json` for the result; and
- `verifier.log` for the read-only verifier command, status, and output.

The test never removes or overwrites checked-in generated code.

## WASI durability boundary

WASI Preview 1 permits syncing each temporary block file before atomic rename
but rejects directory `fsync` on a preopened directory. The passing test proves
recovery after process and container interruption on the mounted filesystem.
It does not claim sudden-power-loss durability for the WASI target. A later
target or primitive host can add a directory-sync operation without moving
Grid object, queue, or workflow semantics out of the module.
