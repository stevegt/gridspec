# Target step v1 module artifact

This object is `grid([target-step-v1-module-artifact, kind, source,
source-map, compiler, target, ABI, module, conformance])`.

`kind` is `application` or `kernel`. `source` names exact authored or lowered
source bytes. `source-map` accounts for every generated request branch.
`compiler`, `target`, `ABI`, and `conformance` are exact document or vector
CIDs. `module` names the resulting core WebAssembly bytes. The module is a
derived artifact and does not replace its source or receipt.
