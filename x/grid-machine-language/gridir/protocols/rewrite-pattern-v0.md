# Grid IR rewrite pattern v0

An object is `grid([rewrite-pattern-pCID, profile-CID,
matched-operation-definition-CID, guards, replacements, exports])`.

A guard is `[source-attribute-name, predicate, value]`, where `predicate` is
`equal` or `not-equal`. All guards must hold. Guards are strictly ordered by
their complete canonical encoding.

A replacement is `[operation-definition-CID, operand-expressions,
attribute-expressions]`. An operand expression is `[0, source-operand-index,
0]` or `[1, earlier-replacement-index, result-index]`. An attribute expression
is `[target-name, 0, source-attribute-name]` or `[target-name, 1, literal]`.
Attribute expressions are strictly target-name-sorted.

Guard and literal values use the Grid machine value model. Every CID nested in
such a value is a required member of the rewrite program's exact closure.

`exports` contains one operand expression for each result of the matched
operation. It maps later source uses to replacement values. Replacement
operations execute in order, may refer only to earlier replacement results,
and inherit the matched operation's source location. Version zero patterns do
not create regions, successors, or block arguments.
