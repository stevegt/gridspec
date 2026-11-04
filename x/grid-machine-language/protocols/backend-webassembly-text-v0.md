# WebAssembly text backend v0

The backend emits canonical WebAssembly Text (`.wat`) for a no-WASI
`wasm32-unknown-unknown` module. The source imports no host function, has a
fixed four-page memory when it implements a role reducer, and exposes only the
functions and memory required by its selected ABI.

Role modules implement the target-step-v0 memory interface directly. Service
modules implement the wasm-service-abi-v1 numeric interface directly. The
generated text contains the application logic; it is not a wrapper around C,
Go, JavaScript, Rust, or another generated language.

The source is an intermediate build artifact. A separately identified,
pinned assembler turns it into WebAssembly bytes before deployment. Target
nodes load those bytes from CAS and do not run an assembler or source-language
compiler.
