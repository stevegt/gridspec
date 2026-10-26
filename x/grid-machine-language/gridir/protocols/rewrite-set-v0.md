# Grid IR rewrite set v0

An object is `grid([rewrite-set-pCID, profile-CID, input-dialect-CIDs,
output-dialect-CID, rewrite-pattern-CIDs])`.

Input dialect and pattern collections are strict CID-sorted sets. Every
pattern matches an operation owned by the resolved input dialect closure and
emits only operations owned by the output dialect closure. At execution,
exactly one pattern must have a matching operation definition and true guards.
No match is a missing-rewrite error; more than one match is an
ambiguous-rewrite error.

Each candidate pattern considered, guard evaluated, and replacement operation
emitted consumes one unit of the enclosing pipeline's rewrite budget. Pattern
lookup is indexed by exact matched-operation CID, so unrelated patterns do not
consume time proportional to module size. A rewrite set is declarative data
and grants no authority for external effects.
