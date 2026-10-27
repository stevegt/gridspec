# ISA instruction v2

An instruction is `grid([pCID, previous, opcode, operands])`. `previous` is
null only for the first instruction. `opcode` is the descriptor CID of a
runnable frozen-v1 program. `operands` is a canonical v1 value list. The
complete instruction CID is the program counter.
