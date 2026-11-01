# Target build receipt v0

A target build receipt is `grid([target-build-receipt-pCID, program-CID,
ISA-CID, role-CID, compiler-CID, backend-CID, target-CID, artifact-CID,
generated-source-CID, source-map-CID, conformance-vector-CID])`.

The receipt records exact derivation provenance. It does not by itself prove
that the generated artifact conforms to the ISA.
