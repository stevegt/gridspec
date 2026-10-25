# Experimental Portable Opcode Module v0

Status: experimental; non-normative.

The pCID is the raw CID of this document. The value is:

```text
grid([pCID, profile, name, operand-types, effect-class, fuel, ast-body])
```

Operand types are `any` or `text`. Effect classes are `pure`, `state`, or
`external`. Fuel is positive. The v0 AST body is `[operation, operand-index]`.
Supported operations are `push-operand`, `add-i64`, `branch-if-label`,
`state-put`, and `await-effect`. Every v0 core module uses operand index zero;
`add-i64` ignores it.

- `push-operand` pushes and returns the indexed instruction operand.
- `add-i64` pops right then left, traps on type or checked overflow, and pushes
  and returns `left + right`.
- `branch-if-label` pops and returns a boolean, using the indexed text label
  when true and the ordinary successor when false.
- `state-put` pops a value, stores it under the indexed text key, and returns
  the value.
- `await-effect` pops a payload and suspends with an effect request whose kind
  is the indexed text operand.

The exact v0 metadata is respectively `(any, pure)`, `(none, pure)`,
`(text, pure)`, `(text, state)`, and `(text, external)`. Each core module costs
one fuel unit.
