# Grid node artifact v1

A node artifact is a derived implementation of one role or service. It is
`grid([pCID, program, isa, subject, implementation, libgrid, compiler, backend, target,
primitive-abi, source, source-map, executable, conformance])`.

`subject` is the exact role or service-provider CID. `implementation` is the
role reducer artifact or service gridasm module compiled into this node.
`libgrid` is the root of
the linked gridasm module closure. `source` and `executable` identify generated
target-language source and its built result. The source map covers every
generated semantic function; target scaffolding and raw primitive bindings are
classified separately. A node artifact changes whenever any named dependency
changes.

The artifact describes an autonomous executable, not a reducer invoked by a
host adapter. Reducer-only target artifacts retain their existing protocol.
