# Target artifact v0

A target artifact is `grid([target-artifact-pCID, program-CID, ISA-CID,
role-CID, backend-CID, target-CID, generated-source-CID, source-map-CID,
accepted-program-counter-CIDs])`.

It is a derived implementation of one role in the complete program. It is not
a new program and grants no authority. The program-counter list is strictly
CID-sorted and contains exactly the instructions whose opcode requires the
named role.
