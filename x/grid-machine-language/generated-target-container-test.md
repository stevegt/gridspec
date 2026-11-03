# Containerized generated-reducer conformance

This procedure supports the deliberately narrow claim:

> A host test process drove one complete order workflow through six
> containerized generated role reducers, and their resulting history matched
> the reference interpreter history exactly.

This is not evidence that the containers communicate, call services, recover,
or complete the workflow autonomously. The host routes every role handoff,
issues capabilities, creates service replies, and advances the logical clock.

## Run it

From any directory in a checkout, run:

```sh
/path/to/checkout/scripts/test-generated-target-agent-containers
```

From the repository root, the usual form is:

```sh
./scripts/test-generated-target-agent-containers
```

Prerequisites are a working Go installation and a Docker daemon available to
the current user. The initial run needs network access to obtain the two
digest-pinned base images and Debian packages. It also needs enough disk space
for Chromium, Go, Rust, Clang/LLD, GCC, the AVR toolchain, and SimAVR.

The script always rebuilds the test image from the current worktree before it
runs the test. It does not silently reuse a test binary from an older checkout.
Set these optional variables only to change local names and cache placement:

```sh
GRID_GENERATED_AGENT_CONTAINER_IMAGE=my-test-image:local \
GRID_GENERATED_AGENT_GO_CACHE=/tmp/my-grid-go-cache \
./scripts/test-generated-target-agent-containers
```

Success ends with both the Go test result and the script's explicit acceptance
line:

```text
--- PASS: TestContainerizedGeneratedReducerConformance (...)
PASS
PASS: all six containerized reducers matched the host-driven reference workflow
```

Elapsed time is not a correctness criterion. Image downloads, compilation, and
machine load can change it substantially.

## What runs where

The test starts exactly one role-bound agent daemon per container:

| Role | Generated source | Execution target |
| --- | --- | --- |
| buyer | browser JavaScript | headless Chromium |
| accounting | Go | native Go executable |
| manufacturer | freestanding C | WebAssembly under wazero |
| inspector | freestanding C | ATmega328P AVR under SimAVR |
| carrier A | Rust | native Rust executable |
| carrier B | freestanding C | native C11 executable |

Each container receives the same program and ISA CIDs, its own role CID,
private key, durable store, and role-specific target artifact CID. It builds
that target inside the container before announcing that it is ready. The
container then runs both the agent daemon and the generated role reducer.

During the generated run, the host test process routes every delivery between
role containers, imports returned blocks, issues every capability, simulates
all outside services, constructs their signed replies, and chooses the next
activation clock. It does not execute the role reducers themselves. The host
also runs the reference interpreter to produce the comparison history.

## Workflow exercised

The scenario deliberately takes more than a happy path:

1. The buyer starts the order.
2. Accounting reserves funds.
3. Manufacturing produces the order.
4. The first inspection fails.
5. Manufacturing performs the rework path.
6. The second inspection succeeds.
7. Both carriers provide quotes.
8. The workflow explicitly selects carrier B.
9. Carrier B's first delivery result is unknown.
10. The workflow requests status and learns the delivery succeeded.
11. Accounting settles payment.
12. The buyer halts with the complete result.

This causes every role and every assigned generated target to run at least
once, including resume paths after outside-service replies.

## Acceptance checks

The test fails unless all of the following are true:

- all six containers build their assigned generated target and become ready;
- every role receives at least one activation;
- every container records at least one call to its generated target;
- the workflow reaches the expected complete result;
- manufacturing and inspection take the expected failure-and-rework path;
- both carrier quotes run and carrier B is selected explicitly;
- the unknown delivery result is reconciled through a status request;
- every expected outside-service call occurs exactly the expected number of
  times;
- every role has a durable accepted head;
- the generated run and reference run have identical ordered activation
  records;
- their side-effect call counts, accepted-head CIDs, and final machine state
  are identical.

The comparison is stronger than checking only the final business result. It
compares program counters, state and continuation CIDs, messages, target roles,
protocols, payloads, results, transitions, and acceptance signatures for every
activation.

## Test boundaries: do not confuse these

| Procedure | What it proves | What it does not prove |
| --- | --- | --- |
| `scripts/test-rust-target-container` | One Rust reducer is generated, compiled, and exercised in one container. | It does not run the six-role workflow. |
| `scripts/test-agent-containers` | Six generic agent daemons coordinate over containers, including restart and delivery behavior. | Those agents use the reference interpreter, not all generated targets. |
| `GRID_TARGET_WORKFLOW_TEST=1 go test ./x/grid-machine-language -run '^TestOrderWorkflowThroughGeneratedTargets$'` | All six generated targets produce the same history as the interpreter on the host. | It does not place each role and target in its own container. |
| `scripts/test-generated-target-agent-containers` | A host drives one workflow through all six containerized generated reducers and compares it with the reference history. | It does not prove autonomous routing, service invocation, persistence, or recovery inside the containers. |

None of these procedures proves an autonomous heterogeneous deployment. That
requires nodes that exchange messages, invoke services, persist their own
queues, and recover without host-authored workflow traffic.

## Implementation and cleanup

The script builds
`Dockerfile.generated-target-agents-test`, then runs
`TestContainerizedGeneratedReducerConformance`. Containers use unique
names beginning with `gridspec-generated-` and are registered for cleanup even
when an assertion fails.

The two base images are pinned by digest. Debian package versions are obtained
from the configured Bookworm repositories, so the procedure is functionally
repeatable but the resulting image is not promised to be byte-for-byte
reproducible over time.

If a restricted execution environment reports `socket: operation not
permitted`, run the procedure with permission to use Docker and bind host
loopback sockets. That message is an environment restriction, not a successful
test result.
