# Grid node compilation plan v1

A compilation plan is
`grid([pCID, program, isa, subject, implementation, libgrid, mode, compiler,
backend, target, primitive-abi, toolchain])`.

Every CID names an already stored immutable input. `mode` is `role` or
`service`. `compiler` is the exact file-bundle closure of the compiler
components that can affect output. The plan is stored before source generation
and is itself an input to the generated source and final artifact.

The same plan and the same stored blocks must produce byte-identical source,
executable, artifact, and receipt objects. Ambient repository files,
environment-dependent Grid packages, and unrecorded target adapters are not
inputs.
