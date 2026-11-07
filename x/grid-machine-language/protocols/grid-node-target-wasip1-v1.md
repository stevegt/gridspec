# Complete node WASI Preview 1 target v1

The semantic executable is a `wasip1/wasm` module containing the complete
generated role or service node. Filesystem, clock, SHA-256, Ed25519, CAS,
canonical encoding, queue management, workflow decisions, and service rules
execute inside that module.

WASI Preview 1 lacks TCP streams. The executable bundle therefore also
contains a generated native primitive host. The host starts a declared WASI
runtime and exposes only opaque listen, accept, connect, read, write, deadline,
and close operations through the Grid stream RPC protocol. It cannot parse a
CID, Grid envelope, message, capability, workflow state, or service record.

The executable bundle contains both `node`, the native primitive host, and
`node.wasm`, the complete semantic node. The toolchain identity binds the Go
compiler plus the exact Wasmtime version and binary SHA-256 used by the
deployment.

Preview 1 can sync an ordinary block file but rejects directory `fsync` on a
preopened directory. The module syncs the temporary block before atomic
rename. This target therefore promises process and container restart recovery,
as exercised by the autonomous heterogeneous-agent test, but does not claim
sudden-power-loss durability for the directory entry.
