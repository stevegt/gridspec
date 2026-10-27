# ISA opcode v2

An opcode artifact is:

```text
grid([pCID, ISA, name, executable, role-or-null, [operand-type, ...]])
```

`name` is trimmed nonempty UTF-8. Operand types are `any`, `null`, `bool`,
`int64`, `text`, `bytes`, `cid`, or `list`. Names are unique in a program.
`executable` is a runnable frozen-v1 program descriptor. A non-null role must
be declared by the containing program.

The runnable program receives application state plus the instruction operands
under reserved `grid.*` bindings. It returns one standard action through those
bindings. The host dispatches the action and never switches on opcode identity.
