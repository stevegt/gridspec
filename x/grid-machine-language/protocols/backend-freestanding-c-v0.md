# Freestanding C backend v0

The backend emits deterministic C11 with fixed-capacity state and stack
storage. It allocates no memory and calls no operating-system service. The
source exports its exact program, ISA, role, and target identities, a
role-restricted program-counter predicate, and a pure reducer for the
frozen-v1 operations used by the reference workflow.
