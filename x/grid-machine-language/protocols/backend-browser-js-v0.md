# Browser JavaScript backend v0

The backend emits one deterministic ES2022 module. Grid int64 values are
represented as `BigInt`. The module exports its exact program, ISA, role, and
target identities, a role-restricted program-counter predicate, and a pure
reducer for the frozen-v1 operations used by the reference workflow.
