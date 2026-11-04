# Grid service ahead-of-time compiler v2

This compiler extends service AOT compiler v1 with deterministic WebAssembly
Text output. It accepts the same verified `gridasm/module-v1` service module
and emits a no-WASI module containing the complete declared service behavior.

The generated module imports nothing and exports only `grid_service` with the
wasm-service-abi-v1 signature. It contains no C source, C ABI shim, system
call, clock, network, filesystem, or random-number interface.

Existing Go, C, and Rust service targets retain the v1 compiler identity and
source bytes.
