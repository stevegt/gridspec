# Grid IR source map v0

An object is `grid([source-map-pCID, profile-CID, input-module-CID,
output-module-CID, operation-entries, event-entries])`.

An operation entry is `[output-operation-ordinal, input-operation-ordinal]`.
An event entry is `[instruction-index, instruction-CID,
output-operation-ordinal-or-null]`. Null marks compiler-generated framing.
Operation entries densely cover every output operation in ordinal order. Event
entries densely cover every emitted instruction in instruction order.
