# Experimental Effect Object v0

Status: experimental; non-normative.

The pCID is the raw CID of this document. The first slot selects one form:

```text
grid([pCID, "request", profile, run-context, transition-context, descriptor, PC,
      effect-kind, payload-value-CID])
grid([pCID, "observation", profile, request-CID, result-value-CID])
```

A request records intent and is not evidence that an effect happened. An
observation is supplied explicitly to a suspended continuation; this protocol
does not authorize or perform the external effect. The request binds the exact
run context, transition context, program descriptor, and instruction PC. The
transition context distinguishes later dynamic visits to the same PC while
remaining stable during verification replay. Payload and result CIDs name
independent profile-value blocks.
