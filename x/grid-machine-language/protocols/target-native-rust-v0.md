# Native Rust target v0

The target is deterministic Rust 2021 source compiled by a host for its native
architecture. The exact source and build receipt are authoritative; a native
executable is replaceable local build output.

The host adapter supplies canonical target-step messages over standard input
and output. Content-addressed storage, signatures, transport, accepted-head
updates, and outside actions remain outside the generated reducer.
