# Experimental Execution Object v0

Status: experimental; non-normative.

The pCID is the raw CID of this document. The first slot selects one form:

```text
grid([pCID, "budget", profile, remaining-fuel])
grid([pCID, "continuation", profile, descriptor, run-context,
      transition-context, resume-PC-or-null, state,
      pending-effect-request-or-null])
grid([pCID, "diagnostic", profile, code, message])
grid([pCID, "budget-receipt", profile, descriptor, PC, state,
      required-fuel, available-fuel])
```

A continuation identifies work but grants no capability. A continuation with
a pending request resumes only from a matching effect observation. A
continuation without a pending request retries its resume PC. Remaining,
required, and available fuel values are unsigned 64-bit integers. CIDs use
canonical tag 42; nullable CIDs use CBOR null.
