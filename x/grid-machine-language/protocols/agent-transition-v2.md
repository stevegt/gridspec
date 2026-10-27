# Agent transition v2

A transition record is:

```text
grid([pCID, agent, role, previous-signed-head-or-null, program, run,
      incoming-message-or-null, instruction, state-before, outcome,
      state-after, outgoing-message-or-null, continuation-or-null,
      execution-limits, clock])
```

Outcome is `continue`, `request`, `handoff`, or `halt`. The agent must be bound
to the role for this run. The detached signature signer must equal `agent`.

A signed acceptance refers to the transition record. Each agent may append
only to its own predecessor-linked local history, and compare-and-swap rejects
a candidate that does not extend the expected signed head. No global accepted
head is defined.
