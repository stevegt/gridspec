# Go backend v0

The backend emits one deterministic `gridrole` Go package using only the Go
standard library. It exports exact program, ISA, role, and target identities,
a role-restricted program-counter predicate, and a pure reducer for the
frozen-v1 operations used by the reference workflow.

The generated package has no filesystem, network, clock, randomness, signing,
transport, or outside-action interface.
