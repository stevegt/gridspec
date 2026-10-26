# Grid IR conversion target v0

An object is `grid([conversion-target-pCID, profile-CID,
terminal-dialect-CID, illegal-dialect-CIDs, bindings])`.

A binding is `[operation-definition-CID, emission-kind, opcode-module-CID]`.
Bindings are strictly sorted by definition CID and make those operations
legal. `emission-kind` is `constant`, `binary`, or `yield`; `yield` uses a null
opcode CID. Operations owned by an illegal dialect are illegal. Every other
operation is unknown. Full conversion rejects both illegal and unknown
operations.
