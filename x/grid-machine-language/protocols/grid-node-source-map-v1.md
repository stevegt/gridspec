# Grid node source map v1

A node source map is `grid([pCID, entries])`. Each entry is
`[generated-name, class, source, function, start-line, end-line]`.

`class` is `gridasm`, `scaffold`, or `primitive`. A `gridasm` entry names the
raw gridasm source CID, declared function, and inclusive source line range.
Scaffold and primitive entries use an undefined source and empty function.
Generated semantic functions must all have class `gridasm`; scaffold and
primitive entries may contain no Grid-specific decisions.
