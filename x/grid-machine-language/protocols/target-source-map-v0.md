# Target source map v0

A target source map is `grid([target-source-map-pCID, program-CID, role-CID,
entries])`. Each entry is `[program-counter-CID, opcode-CID,
opcode-executable-CID]`. Entries are in program order and contain exactly the
instructions compiled into the role artifact.
