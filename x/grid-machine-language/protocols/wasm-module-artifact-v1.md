# WebAssembly module artifact v1

This object identifies one deployable WebAssembly implementation assembled
from a reviewed source artifact. Its canonical envelope is:

`grid([pCID, source-artifact, target, abi, wasm-module])`

`source-artifact` is a verified role or service target artifact. `target` is
the exact WebAssembly target document. `abi` identifies the complete exported
interface. `wasm-module` is the raw WebAssembly binary block.

Because the module CID is in the object, two assemblers producing different
bytes produce different artifact identities even when their WAT input is the
same.
