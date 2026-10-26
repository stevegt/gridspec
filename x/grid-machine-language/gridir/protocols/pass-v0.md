# Grid IR pass v0

An object is `grid([pass-pCID, profile-CID, name, input-dialect-CIDs,
output-dialect-CID, rewrite-set-CID])`.

The pass CID identifies the exact transformation contract and its portable
rewrite-set closure. The executing compiler is identified separately by a
compiler artifact CID in the lowering request and receipt. A native compiler
may accelerate the same exact pass, but it must preserve the portable rewrite
semantics.
