# Grid node source map v2

A source map is `grid([pCID, entries])`. Each entry is
`[generated, class, source, symbol, start-line, end-line]`.

`generated` is a unique generated file or `file:symbol` name. `class` is one
of `gridasm`, `implementation`, `compiler`, `backend`, or `platform`.
`source` is always a defined CID:

- `gridasm` names exact Gridasm source and a declared function with inclusive
  source lines;
- `implementation` names a previously verified role or service implementation
  artifact or source map;
- `compiler` names an exact compiler source block;
- `backend` names the exact backend specification or generator component; and
- `platform` names the exact platform ABI specification.

Non-Grid compiler machinery is not falsely attributed to Gridasm. Every file
in a generated source bundle has at least one source-map entry, and every
generated workflow or portable `libgrid` decision has either a Gridasm or
verified implementation origin. Generated encoding, storage, scheduling, and
platform-integration machinery has an exact compiler, backend, or platform
origin rather than a false Gridasm attribution.
