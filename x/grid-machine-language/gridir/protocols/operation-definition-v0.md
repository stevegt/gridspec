# Grid IR operation definition v0

An object is `grid([operation-definition-pCID, profile-CID, name,
operand-type-CIDs, result-type-CIDs, attribute-definitions, region-count,
terminator, effect])`.

An attribute definition is `[name, value-kind, required]`; definitions are
strictly sorted by name. Operand and result type arrays are ordered signatures.
`effect` is `pure`, `control`, `state`, or `external`.

Operation definitions do not link back to a dialect manifest. This keeps the
content-addressed definition graph acyclic. A dialect manifest owns its exact
definition CIDs.
