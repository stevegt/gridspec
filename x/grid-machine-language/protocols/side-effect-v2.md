# Side-effect messages v2

A side-effect protocol object is:

```text
grid([pCID, name, request-message-pCID, reply-message-pCID,
      required-capability-class-CID])
```

The name is trimmed nonempty UTF-8. The three imported CIDs are distinct. A
program's side-effect names are unique.

A request message uses the imported request pCID:

```text
grid([request-pCID, side-effect-protocol, program, run, transition,
      instruction, payload, continuation])
```

A reply uses the imported reply pCID:

```text
grid([reply-pCID, request, status, payload])
```

Before servicing a request, a controller verifies a detached signature over a
`request` transition whose message is that request CID. The transition signer
must be the agent bound to its originating role, and its program, run,
instruction, continuation, and continuation state must match the request. The
acceptance remains a separate block because putting its CID inside the request
would create a content-addressing cycle.

Status is `success`, `refused`, `failed`, or `unknown`. A reply may resume only
the exact pending local request. Neither message claims that an external
action occurred without signed evidence.
