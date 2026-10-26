# Grid IR dialect v0

An object is `grid([dialect-pCID, profile-CID, name, imported-dialect-CIDs,
type-definition-CIDs, operation-definition-CIDs])`.

All three CID collections are strict sets. Type and operation names must each
be unique within the resolved manifest. Imports grant visibility, not native
execution authority.
