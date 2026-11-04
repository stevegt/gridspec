# WABT wat2wasm assembler v1

The build uses Debian bookworm's `wabt` package version `1.0.32-1`. Its amd64
package SHA-256 is
`f258a5cd377afac3361fc1dcb6fb10e813a88ab32c1895eba63fd7422801e9f1`.

The assembler must report `1.0.32` from `wat2wasm --version`. It is invoked as
`wat2wasm input.wat -o output.wasm`, with validation enabled and without debug
names or optional feature flags. Build code refuses to overwrite either file.

The resulting raw `.wasm` bytes are stored as their own CAS block. The
assembler is a build dependency only; deployed target nodes do not need WABT.
