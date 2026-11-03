# Role AOT compiler v1

This compiler extends the role AOT compiler v0 with deterministic Rust 2021
source output. It accepts one exact Grid ISA v2 program and one declared role,
selects the instructions owned by that role, preserves their original
identities, and rejects opcode bodies outside the supported frozen-v1
operation subset.

The Rust output contains the complete lowered role plan and pure reducer. It
uses only the Rust standard library and requires no Cargo packages. Existing
JavaScript, C, and Go builds continue to use the v0 compiler identity so their
source, artifacts, receipts, and dependency closures remain unchanged.

Operations that require multiple stack values pop all required values before
checking their types, preserving the ISA's stack-underflow precedence.

The generated reducer has no filesystem, network, clock, randomness, signing,
transport, process, or outside-action interface. Those responsibilities belong
to the agent's host adapter.
