# Grid service target artifact v1

A service target artifact is
`grid([pCID, module, compiler, backend, target, source, source-map,
conformance])`.

`module` is the exact `gridasm/module-v1` service implementation. `source` is
generated target-language code. The source map names the module's `handle`
function. A launcher must re-derive and verify the source before compiling or
executing it.
