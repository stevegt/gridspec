# Grid node build receipt v2

A version 2 receipt is
`grid([pCID, artifact, plan, program, isa, subject, implementation, libgrid,
compiler, backend, target, primitive-abi, toolchain, source-bundle, source-map,
executable-bundle, conformance])`.

It repeats the complete artifact derivation so a verifier can compare the
receipt with the artifact without trusting build logs. Constructing a receipt
does not establish conformance; the separately named evidence must be checked.
Rebuilding from the same plan and immutable closure must reproduce every CID.
