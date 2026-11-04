# WebAssembly module build receipt v1

This object records the exact provenance of one WebAssembly module artifact.
Its canonical envelope is:

`grid([pCID, artifact, source-artifact, source-receipt, wat-source, assembler, target, abi, wasm-module, conformance])`

The receipt binds reviewed WAT source and its source-level receipt to the
assembler definition, executable module bytes, ABI, target, and conformance
vectors. It is evidence of a build; it does not make an assembler's output
semantically correct by assertion.
