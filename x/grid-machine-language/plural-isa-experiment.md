# Plural exact ISA reference-executor experiment

Status: proposed experimental qualification, not a decision to retain v2 as
the production micro-ISA. Governing open decision:
`stacks/default/default.md`, item 1796587742062172819.

The v2 standard coordinator and all frozen protocol bytes remain unchanged.
A second coordinator may be selected by its executable descriptor CID if it
loads on frozen v1 and its static data commits to the same ordered v2
protocol family. The host still implements exactly four actions and checks
program, opcode, role, capability and continuation identities. The selected
coordinator can reject actions but cannot add host actions or grant authority.
A compatible closure is not evidence of approval or semantic conformance;
agent selection and qualification remain separate.

The initial test intentionally uses a halt-only coordinator and the standard
coordinator. Both are executed by the same reference executor. The test
assembles local opcode declarations with each selected ISA, round-trips
the resulting image, transfers its exact program closure to an initially
empty store, and checks a behavioral difference (continue rejected by the
halt-only coordinator). It also rejects mixed-ISA opcodes and a coordinator
without the required protocol-family commitment.

Evidence: TestPluralExactISAReferenceExecutor; existing pinned v2 conformance
vectors; repository-wide Go tests and Go vet; existing autonomous Go-node/Go-reducer
container test. CI results must be inspected before claiming qualification.
This is not a test of independently networked plural ISAs.

No new compiled target artifact, provenance encoding, retention promise,
garbage collection or migration policy is introduced here. The test copies
only the existing selected program closure and verifies every block through
the recipient loader. It does not establish a production CAS migration or
retention guarantee.

Remaining under the open micro-ISA decision: qualification of the stack and
register fixtures below, a manufacturing ISA with durable observations,
simultaneous autonomous networked execution across ISA
boundaries, and the promise-native control word, causal sequencing and
programmable retirement semantics. An incompatible future machine must
receive a new identity and protocol boundary; do not redefine frozen v2.

## Owner-approved CI scope (2026-12-06)

Run 47710604287 passed the existing eleven-node autonomous container test,
the plural reference-executor test, all packages' Go tests, and Go vet.
The original root specification-management CLI failed with "repository is
not initialized" because the runner has no accepted GridSpec project state.
Its conformance command was not reached. The owner approved limiting this VM
experiment to the repository-wide Go checks, exact Grid machine vectors,
focused tests and autonomous network baseline. This is a deliberate exception
to the ordinary semantic vet/conform requirement in AGENTS.md for this
experimental branch only. No legacy code or acceptance rule on main changes;
no empty project is created as substitute authority.

## Stack and register reference-executor fixtures

The same frozen v1 executor hosts two experimental v2 coordinator identities.
Each checks an explicit application mode in state and allows continue/halt.
The stack fixture has typed push, add and halt instructions; its operand
stack persists between application instructions. The register fixture has
typed mov-r1, mov-r2, add-r3 and halt instructions; its three fixed named
registers persist as state bindings, and its operand stack is empty after
every instruction. Fixed register opcodes deliberately avoid inventing a
dynamic register-addressing ABI. Both use ordinary gridasm/v2 linked source,
exact imported opcode CIDs, and portable integer addition, not host Go
arithmetic or an opcode-name switch.

TestStackAndRegisterISAReferenceExecutor exercises two input pairs, observes
each application's intermediate stack/register state, checks equivalent
results and deterministic image round trips, and requires a wrong-mode
activation to fail. The coordinator and opcode bodies are executable images
using existing v2 assembly and v1 primitives. They are fixtures, not a new
general ISA-definition format, a proof of arbitrary ISA conformance, or
networked cross-ISA execution. The full set of opcodes is not committed by a
new ISA manifest; each selected program commits to the opcodes it uses.
No new target compiler, artifact format, retention or migration policy is
introduced. CI must pass before qualification is claimed.

## Arithmetic qualification

Run 47712751634 passed the plural coordinator test, stack/register test,
repository-wide Go tests and Go vet, and eleven-node autonomous container
baseline (120.60 seconds). Both arithmetic input pairs returned the expected
results. Exact observed coordinator CIDs:

- Stack: bagtsaeradyj2e4s3lyg2q3ri45y32t5kniv3cnxoixgvy5kg5cgihsnr26fa
- Register: bagtsaerayncwqyuw3lmaw4uz6v4klj3cnuknmkcwezbdvj2ntvotpdukflkq

## Manufacturing reference-executor fixture

TestManufacturingISAReferenceExecutor selects another exact coordinator and
five portable application opcode definitions: manufacture, assess, inspect,
accept and reconcile. A manufacturing request persists as a signed local
transition plus continuation. Each activation opens the disk store anew.
The test uses simulated clock values spanning seven days, not seven days of
wall-clock execution. No process termination or real provider is claimed.

A simulated provider signs the reply under a run- and protocol-scoped
capability. A portable predicate checks both success status and the exact
expected observation payload before requesting inspection. A distinct
inspector signs its observation; success is reported only if that exact
inspection evidence also satisfies the predicate. A wrong payload yields a
distinct non-acceptance result. Unknown manufacturing status issues a
reconciliation request rather than manufacturing again. Unsigned, wrong
signer and replayed replies must leave the accepted head unchanged.

The evidence payloads and expected CIDs are intentionally synthetic, not a
production inspection protocol. The test harness supplies simulated provider
replies and capability grants, so this is a host-driven reference-executor
fixture with disk reopen, not an autonomous network test or a claim of
exactly-once physical manufacture. The provider is assumed to implement
reconciliation without repeating the physical effect. No new protocol,
compiler, retention guarantee or CAS migration is introduced. V2 still has
one pending request per local timeline. The future micro-ISA must separate
retirement of the abstract instruction from suspension of its implementation
without relying on the fixed v2 request/continue/halt host actions.

CI must pass before manufacturing qualification is claimed. Concurrent
multi-ISA network execution, horizontal microinstructions and general
programmable retirement remain open.

## Manufacturing qualification

Run 47715332754 passed the four manufacturing subtests (0.86 seconds),
all previous focused tests, repository-wide Go tests and Go vet, and the
eleven-node autonomous container baseline (86.08 seconds). The observed
manufacturing coordinator CID was
bagtsaera44tlgpog5yx7oqz4tcvla4go7rbxzd4zgzu4lmnsriob6lv6r25q.

## Autonomous plural-ISA reference-node experiment

TestAutonomousPluralISAReferenceNodes launches three independent Go reference
executor test processes on one Docker network, each with its own writable
store, local run and random Ed25519 signing key. Only that node's key file
is mounted read-only with mode 0600; no private bytes are supplied in
environment variables, common mounts or logs. The host Docker administrator
is still trusted. The temporary fixture is not uploaded as an artifact.

The three coordinator identities are exactly those from the qualified local
fixtures. New application programs use these coordinators. The manufacturing
node requests a synthetic job from the stack provider, evaluates the sum
of 10 and 20, then requests inspection of the returned value from the
register provider, whose portable code computes the residual against 30.
The final portable predicate accepts only zero. No run changes ISA.

Nodes exchange existing grid-peer/v1 frames carrying signed node messages
and CAS bundles. Each provider verifies the caller's signed pending
transition and run binding, issues a scoped capability, checks the invocation,
executes its own program and signs its evidence. The host only launches,
observes and verifies. Post-run verification checks all three exact ISA
identities, signed local heads, input and output state and both incoming
replies consumed by the manufacturing timeline.

This is a handwritten Go reference-executor transport fixture, not generated
libgrid nodes, heterogeneous complete agents, a new production artifact, or
actual manufacture. The provider's Go adapter extracts the result but does
not compute arithmetic. It handles one request and has no retry or restart
recovery; the separate eleven-node generated baseline still tests restarts.
It proves only the stated synthetic cross-ISA interaction if CI passes.
Concurrent outstanding instructions, the promise-native micro-ISA and
general programmable retirement remain open.

## Network qualification

Run 47716884890 passed all required checks including
TestAutonomousPluralISAReferenceNodes (2.42 seconds). The three processes
exited successfully; post-run checks verified their exact ISA identities,
signed local histories and causal network data flow. The separate eleven-node
generated baseline passed in 140.55 seconds. The next bounded experiment
is documented in [horizontal-experiment.md](horizontal-experiment.md).
