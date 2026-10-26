# Grid IR module v0

An object is `grid([module-pCID, profile-CID, dialect-CIDs, root-region])`.

`dialect-CIDs` is a strictly CID-sorted set. The root region and every nested
region is an ordered array of blocks. A block is `[argument-type-CIDs,
operations]`. An operation is `[definition-CID, operand-refs,
result-type-CIDs, attributes, regions, successors, source-location]`.

An argument reference is `[0, block-ordinal, argument-index]`. An operation
result reference is `[1, operation-ordinal, result-index]`. A successor is
`[block-ordinal, argument-value-refs]`. Attributes are strictly name-sorted
`[name, value]` pairs. A source location is null or
`[raw-source-CID, start-byte, end-byte]`, using a half-open byte range.

Grid IR values use `[kind, payload]`, where kind is `null`, `bool`, `int64`,
`text`, `bytes`, `cid`, or `list` and payload follows the Grid machine value
model.
