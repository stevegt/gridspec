# Experimental Machine Instruction v0

Status: experimental; non-normative.

The pCID is the raw CID of this document. The value is:

```text
grid([pCID, null | previous-instruction-CID, opcode-module-CID, operands])
```

`operands` is a canonical CBOR array of profile values. The genesis instruction
has a null predecessor. Every later instruction names its exact predecessor.
The complete Grid-CBOR instruction CID is the program-counter value.
