# Role AOT compiler v0

This compiler accepts one exact Grid ISA v2 program and one declared role. It
selects every program instruction whose opcode requires that role, preserves
the original program-counter and opcode identities, verifies that every
opcode body uses the supported frozen-v1 operation subset, and emits ES2022
JavaScript, freestanding C11, or a portable Go package.

The compiler's deterministic lowered role plan retains each original program
counter, opcode and executable CID, literal operand, control target, and local
fuel charge. The generated source is a deterministic lowering of that plan. A
test host adapter can execute the plan directly; deployed hosts execute the
emitted JavaScript or compiled C.

The generated reducer has no filesystem, network, clock, randomness, signing,
transport, or outside-action interface. Those responsibilities belong to the
agent's host adapter.
