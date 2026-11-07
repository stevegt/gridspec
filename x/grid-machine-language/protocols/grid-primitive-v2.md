# Grid primitive ABI v2

This protocol describes the external platform facilities that a complete
generated node may use:

- bounded startup configuration;
- immutable block get and put;
- atomic comparison and replacement of one local-head byte string;
- opaque byte-stream listen, connect, read, write, and close;
- a locally configured retry wait;
- SHA-256; and
- Ed25519 signing and verification.

The compiler emits the implementation or adapter for this ABI as part of the
node bundle. The adapter may call an operating system, browser, WebAssembly
host, device driver, firmware interface, or pinned standard library. No
separately handwritten Grid adapter is a deployment prerequisite.

Primitive arguments and results are bounded byte strings, integers, and
status codes. A primitive does not parse CIDs, Grid envelopes, peer messages,
capabilities, queues, workflow state, or service records. Generated Gridasm
and compiler-runtime code retain those responsibilities.
