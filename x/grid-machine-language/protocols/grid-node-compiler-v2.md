# Grid node compiler v2

This deterministic compiler produces a complete autonomous node bundle. One
shared Gridasm workflow is projected into role and service nodes. Portable
workflow and `libgrid` decisions remain Gridasm; canonical encoders, CAS and
message machinery, runtime scheduling, and target integration may be emitted
by versioned compiler components. Source maps preserve that distinction.

The compiler emits every project-owned deployment file. It may emit calls to
the declared operating-system, browser, WebAssembly, firmware, device, or
standard-library interface, but it does not require a separately installed
Grid runtime. Target-language files cannot import an ambient mutable Grid
implementation.

Compilation proceeds through stored immutable objects:

1. linked program and module closure;
2. compiler-component closure;
3. compilation plan;
4. generated source bundle and source map;
5. executable bundle;
6. complete-node artifact and receipt.

Role and service logic, complete-node runtime, primitive adapter, and startup
entry point all use the node's declared target. A foreign reducer behind a Go
node remains reducer conformance and is not version 2 complete-node output.
