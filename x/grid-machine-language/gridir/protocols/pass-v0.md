# Grid IR pass v0

An object is `grid([pass-pCID, profile-CID, name, input-dialect-CIDs,
output-dialect-CID])`.

The pass CID identifies the exact transformation contract. The executing
compiler is identified separately by a compiler artifact CID in the lowering
request and receipt. Grid IR v0 recognizes only explicitly registered native
pass CIDs.
