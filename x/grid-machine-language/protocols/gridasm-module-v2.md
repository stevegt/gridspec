# Gridasm module v2

This protocol identifies a reusable Gridasm source module whose first line is
`#!gridasm/module-v2`. A descriptor is
`grid([pCID, source, name, imports, exports])`, where `source` is the exact raw
source CID, imports are `[alias, kind, target]`, and exports name declared
functions.

Version 2 retains the version 1 directive and instruction syntax. It changes
the primitive pin and makes the compilation boundary explicit: role, service,
and portable `libgrid` decisions are module instructions, while a compiler may
generate ordinary machine support from versioned compiler components. A
source map must distinguish those origins instead of attributing compiler
machinery to a Gridasm function.

An omitted primitive CID selects `grid-primitive/v2`. An explicit primitive
CID must select that same protocol. A version 2 module may import only version
2 modules. Imports are exact descriptor CIDs; every import must be used;
functions, exports, labels, and import aliases are unique; and unresolved or
multiply defined calls are errors.

The descriptor commits to the exact UTF-8 source. Loading reparses those bytes
and requires the descriptor metadata to match exactly.
