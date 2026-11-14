# Grid primitive ABI v3

This protocol is the Grid-blind message boundary between a restricted
Grid-kernel WebAssembly module and a native WebAssembly host. It retains the
version 2 platform operations and adds generic WebAssembly module mechanics.
The native implementation knows this ABI but does not interpret application
pCIDs, promises, capabilities, workflow state, continuations, or peer-message
meaning.

A request is `grid([grid-primitive-v3, "request", operation, arguments,
max-input-bytes, max-output-bytes, max-instructions, timeout-milliseconds])`.
`arguments` is an array of byte strings. A response is
`grid([grid-primitive-v3, "response", request-CID, status, code, values])`,
where `status` is `ok` or `error`, `code` is a stable single-line identifier,
and `values` is an array of byte strings. The request CID is the Grid-CBOR CID
of the complete canonical request.

The opaque platform operations are:

- `config-read`;
- `block-get` and `block-put`;
- `head-cas`;
- `stream-listen`, `stream-connect`, `stream-read`, `stream-write`, and
  `stream-close`;
- `retry-wait`;
- `sha256`;
- `ed25519-sign` and `ed25519-verify`.

The generic module operations are:

- `wasm-validate`, which retrieves exact module bytes by CID and verifies the
  selected ABI and import restrictions;
- `wasm-instantiate`, which creates a transient instance and returns an opaque
  process-local handle;
- `wasm-invoke`, which sends one canonical message through a live handle;
- `wasm-dispose`, which invalidates a handle and releases its instance; and
- `wasm-call`, which validates, instantiates, invokes, and disposes in one
  bounded operation.

Module CIDs, ABI CIDs, stream handles, instance handles, lengths, and timeouts
have operation-specific byte encodings defined by the conformance vectors.
Handles are local conveniences, never durable identities. A disposed handle,
a handle from a prior process, or a handle of another kind is stale and must
fail rather than silently select another resource.

The host loads blocks only through its configured immutable store and verifies
their CIDs. It may cache compiled engine artifacts, but those caches are
derived from the authoritative module CID, ABI CID, engine identity, and
target. Application and kernel messages, durable state, and continuation
roots remain in CAS rather than in a live instance or host handle table.

The host checks the request envelope and input limit before the operation,
applies the request deadline to waiting and I/O, and rejects an oversized
encoded response before returning it. Operations with caller-supplied buffer
lengths validate those lengths before allocating. A store implementation that
returns a whole block may necessarily read that block before the final output
check; deployments that accept untrusted large blocks also need a bounded
store implementation. WebAssembly calls additionally enforce the module's
declared compiler work cost and fixed memory bound. Cancellation or a trap
invalidates and closes the affected instance. Primitive failure produces an
error response and never a fabricated successful value.
