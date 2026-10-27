# ISA control table v2

A control table is:

```text
grid([pCID, ISA, [[label, instruction-CID], ...]])
```

Pairs are strictly sorted by label. Labels are unique trimmed nonempty UTF-8,
and every target belongs to the containing program's instruction chain.
