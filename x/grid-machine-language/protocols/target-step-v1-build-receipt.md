# Target step v1 build receipt

This object is `grid([target-step-v1-build-receipt, artifact, kind, source,
source-map, compiler, WAT, assembler, target, ABI, module, WIT,
conformance])`.

The receipt repeats the artifact derivation and binds the canonical
WebAssembly Text, pinned assembler, optional byte-only WIT adapter, and exact
conformance vector. Loading a receipt revalidates all repeated fields against
the artifact and revalidates the module ABI.
