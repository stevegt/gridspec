# Grid node build receipt v1

A node build receipt is `grid([pCID, artifact, program, isa, subject,
implementation, libgrid, compiler, backend, target, primitive-abi, source, source-map, executable,
conformance])`.

It records the exact inputs and outputs used to derive one autonomous node.
Conformance is an independently checked claim, not a consequence of merely
constructing this object. Rebuilding the same inputs must reproduce every
named CID byte-for-byte.
