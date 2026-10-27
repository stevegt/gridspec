# Grid ISA v2

The Grid ISA is the descriptor CID of a portable coordinator program executed
by the frozen v1 kernel. Its static-data block contains the sorted CIDs of this
protocol family. The coordinator accepts only `continue`, `request`,
`handoff`, and `halt` action values produced by runnable opcode programs.

The coordinator receives and returns frozen-v1 state. An opcode returns its
action in `grid.action` and may also set `grid.next`, `grid.role`,
`grid.side-effect`, `grid.payload`, or `grid.result`. The host clears these
reserved bindings before the next opcode. It chooses the next instruction,
constructs standard messages, and checks declarations; it never switches on
an opcode CID or diagnostic name.

The ISA closure fixes the value model, instruction envelope, program
descriptor, opcode ABI, transition actions, traps, and the interpretation of
the local byte and step ceilings. The exact ceilings used by an activation are
stored in an execution-limits object and named by its signed transition.

The ISA does not grant authority, deliver messages, perform side effects,
select an executor, or define a universal price or resource currency.
