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
vectors; ordinary repository validation; existing autonomous Go-node/Go-reducer
container test. CI results must be inspected before claiming qualification.
This is not a test of independently networked plural ISAs.

No new compiled target artifact, provenance encoding, retention promise,
garbage collection or migration policy is introduced here. The test copies
only the existing selected program closure and verifies every block through
the recipient loader. It does not establish a production CAS migration or
retention guarantee.

Remaining under the open micro-ISA decision: distinct stack and register
machines with equivalent arithmetic, a manufacturing ISA with durable
observations, simultaneous autonomous networked execution across ISA
boundaries, and the promise-native control word, causal sequencing and
programmable retirement semantics. An incompatible future machine must
receive a new identity and protocol boundary; do not redefine frozen v2.
