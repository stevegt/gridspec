# Capability token v2

A capability token is:

```text
grid([pCID, issuer-key, subject-key, capability-class, run,
      side-effect-protocol, not-before, expires])
```

It is a signed promise from a controller to accept a bounded class of requests
from one subject. `not-before` is inclusive and `expires` is exclusive.

The token is supplied at run time. It is not part of the program or
continuation and it does not define a universal price or resource unit.
