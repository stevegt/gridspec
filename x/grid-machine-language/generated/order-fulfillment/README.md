# Order workflow target exports

These are role-restricted implementations of one complete order-fulfillment
Grid program. Each role retains the same program and ISA CIDs.

| Role | Assigned target |
| --- | --- |
| buyer | browser JavaScript |
| accounting | portable Go |
| manufacturer | direct WAT and no-WASI WebAssembly module |
| inspector | ATmega328P firmware source |
| carrier-a | native Rust |
| carrier-b | native C11 |

Each leaf directory is named by its build receipt CID and contains generated
source, human-readable build and source-map records, and the canonical CBOR
blocks. Direct WebAssembly module exports additionally retain `.wat`, `.wasm`,
and both source and module receipts. These generated files must not be removed
or replaced without explicit repository-owner approval.

New source and WebAssembly exports also carry their ordered `build-inputs`
compiler chain inside the generated artifact bytes. Older append-only versions
are retained as historical compiler output.
