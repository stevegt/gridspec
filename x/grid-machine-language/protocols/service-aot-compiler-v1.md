# Grid service ahead-of-time compiler v1

This compiler accepts a verified `gridasm/module-v1` service module whose
exported `handle` function contains `service-accept` and `service-sequence`
instructions. It emits Go, freestanding C, or Rust source. The selected target
launcher executes that generated source through a bounded numeric request and
response interface.

The compiler, not a wrapper or host controller, selects the declared status
and payload for each effect and invocation number. Native launchers and the
WebAssembly host provide only process, memory, and byte-conversion primitives.
