# WebAssembly 32 target v0

The target is a freestanding `wasm32-unknown-unknown` module with no WASI
dependency. Any imports must be explicitly listed by the host adapter; the
generated reducer in this version requires none.
