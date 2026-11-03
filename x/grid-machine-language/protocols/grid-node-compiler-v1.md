# Grid node compiler v1

This deterministic compiler emits a complete autonomous node, not a
host-invoked reducer. The current emitter generates Go control-plane source
from the maintained `gridasm/module-v1` `libgrid` module and binds it to one
separately compiled implementation artifact:

- a role node uses a target artifact compiled from the complete `gridasm/v2`
  application program; or
- a service node uses a service target artifact compiled from a
  `gridasm/module-v1` service module.

The node build receipt binds the exact program, ISA, subject, implementation,
libgrid module, generated source, source map, and executable. A role or service
target has its own source map and build receipt. Consequently the node source
map attributes framing, durable queues, retry, recovery, capability handling,
and service-ledger mechanics to libgrid, while the implementation source map
attributes application or service decisions to their Gridasm source.

Backends translate portable instructions and raw primitive calls. They may
emit syntax, value representation, and ABI scaffolding, but may not invent
routing, framing, capability policy, retry, persistence, recovery, service
behavior, or workflow decisions outside mapped Gridasm functions and declared
primitive boundaries.

Only the complete Go node emitter is implemented today. Role and service
implementations already use the heterogeneous JavaScript, Go, C, WebAssembly,
AVR, and Rust targets. A future complete-node emitter for any of those targets
must consume the same libgrid module and pass the same node conformance checks;
it may not become an independent source of semantics.
