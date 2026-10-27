# ISA continuation v2

A continuation is:

```text
grid([pCID, program, run, transition-or-null, resume-instruction,
      state, pending-message-or-null])
```

It contains no private key or ambient authority. A continuation is immutable
and may be resumed by another eligible process after all referenced blocks are
verified.
