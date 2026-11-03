# Grid primitive ABI v1

This protocol identifies the only operations that generated autonomous nodes
may obtain from an operating system, browser, WebAssembly host, or device:

- read startup configuration bytes;
- get and put an immutable block;
- compare and replace one mutable local-head byte string;
- listen, connect, read, write, and close an opaque byte stream;
- wait for a locally configured retry interval;
- calculate SHA-256; and
- sign and verify bytes with Ed25519.

Every operation receives and returns bounded byte strings, integers, or status
codes. A primitive does not parse a CID, Grid envelope, workflow message,
role, capability, queue, or retry record. Those meanings belong to gridasm
`libgrid` modules. Target bindings may implement this ABI but may not add Grid
behavior.
