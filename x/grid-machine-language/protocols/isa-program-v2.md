# ISA program v2

An ISA program is:

```text
grid([pCID, ISA, head, entry, control,
      [opcode-CID, ...], [role-CID, ...],
      [side-effect-protocol-CID, ...], [capability-class-CID, ...]])
```

Each list is strictly sorted by complete CID bytes and contains no duplicate.
Opcode, role, and side-effect diagnostic names are independently unique.

Every instruction and control target belongs to the selected predecessor
chain. Every referenced block is part of the exact program closure.
