# Grid node compiler v1

This deterministic compiler links one `gridasm/v2` role or service program
with `gridasm/module-v1` `libgrid` and target-binding modules. It emits a
complete target-language node, not a host-invoked reducer.

Backends translate portable instructions and raw primitive calls. They may
emit syntax, value representation, and ABI scaffolding, but may not implement
routing, framing, capability policy, retry, persistence, recovery, service
behavior, or workflow decisions outside mapped gridasm functions.
