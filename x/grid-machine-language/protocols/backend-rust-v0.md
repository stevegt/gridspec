# Rust backend v0

The backend emits deterministic Rust 2021 source using only the standard
library. It exports exact program, ISA, role, target, and target-step protocol
identities, a role-restricted program-counter predicate, and pure reducers for
the frozen-v1 operations used by the reference workflow.

The generated module uses owned values, vectors, and ordered maps. It does not
import filesystem, network, clock, randomness, process, signing, transport, or
outside-action APIs.
