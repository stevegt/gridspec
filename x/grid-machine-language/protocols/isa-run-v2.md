# ISA run context v2

A run context is:

```text
grid([pCID, nonce, program, initial-state, [[role-CID, agent-key-CID], ...]])
```

Bindings are strictly sorted by role CID and contain no duplicate role.
Reusing a program and state with another caller-selected nonce creates another
run. The run grants no signing or side-effect authority.
