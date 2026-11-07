# Complete Go node backend v2

This backend lowers one checked whole-node compilation plan into a complete Go
module. The emitted source includes the selected role or service logic,
portable `libgrid` behavior, canonical encoding and CAS machinery, the startup
entry point, and the target-specific primitive adapter.

The backend can produce either a native Linux executable or a `wasip1/wasm`
module. The latter uses a separately emitted primitive host only for opaque
byte-stream operations that WASI Preview 1 does not provide. That host cannot
parse Grid objects or choose workflow transitions.
