# Order workflow target exports

These are role-restricted implementations of one complete order-fulfillment
Grid program. Each role retains the same program and ISA CIDs.

| Role | Assigned target |
| --- | --- |
| buyer | browser JavaScript |
| accounting | portable Go |
| manufacturer | no-WASI WebAssembly source |
| inspector | ATmega328P firmware source |
| carrier-a | browser JavaScript |
| carrier-b | native C11 |

Each leaf directory is named by its build receipt CID and contains generated
source, human-readable build and source-map records, and the canonical CBOR
blocks. These generated files must not be removed or replaced without explicit
repository-owner approval.
