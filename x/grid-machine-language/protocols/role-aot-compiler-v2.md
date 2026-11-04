# Role AOT compiler v2

This compiler extends the role AOT compiler family with deterministic
WebAssembly Text output. It accepts one exact Grid ISA v2 program and one
declared role, retains only instructions owned by that role, preserves their
program-counter identities, and rejects opcode bodies outside the supported
frozen-v1 operation subset.

The generated module implements target-step-v0 without imports or WASI. It
contains the complete role reducer, request decoder, result encoder, fixed
state storage, and fixed stack storage. It exports memory,
`grid_request_pointer`, `grid_response_pointer`, `grid_wire_capacity`, and
`grid_run_request`.

Canonical output uses stable numeric identifiers, stable declaration order,
lowercase integer literals, one instruction per line, and deterministic byte
string escaping. The compiler rejects a plan whose static data or fixed
working storage does not fit the four-page module memory.

Existing JavaScript, C, Go, and Rust builds retain their previous compiler
identities and source bytes.
