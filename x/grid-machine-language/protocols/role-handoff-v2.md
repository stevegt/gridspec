# Role handoff v2

A role-handoff message is:

```text
grid([pCID, program, run, originating-signed-acceptance,
      continuation, required-role])
```

The acceptance must sign a `handoff` transition by the agent bound to its
originating role, and that transition must name the same continuation.
Delivery does not imply acceptance and grants no authority. The receiving
agent decides whether to advance its own local history.
