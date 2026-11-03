# Grid service target build receipt v1

A service target build receipt is
`grid([pCID, artifact, module, compiler, backend, target, source, source-map,
conformance])`.

It records the complete deterministic lowering of one service gridasm module
to one target-language source artifact. Building or storing a receipt does not
by itself establish conformance; the named checks must run independently.
