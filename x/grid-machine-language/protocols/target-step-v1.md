# Target step message v1

This protocol is the canonical message boundary for restricted application
and Grid-kernel WebAssembly modules. A request and a successful response are
each exactly one deterministic Grid-CBOR envelope. The envelope's pCID, slots,
and referenced blocks define meaning; this ABI does not replace them with an
engine-specific object model.

A conforming core WebAssembly module imports no functions, memories, tables,
or globals. It exports one fixed four-page memory and these functions:

- `grid_request_pointer() -> i32`;
- `grid_response_pointer() -> i32`;
- `grid_wire_capacity() -> i32`;
- `grid_instruction_cost() -> i64`; and
- `grid_run_request(request_length: i32) -> i32`.

The existing memory is reused by the legacy-name Canonical ABI functions
generated for the optional WIT view:

- `promisegrid:grid-message/target-step-v1@1.0.0#run`;
- `cabi_post_promisegrid:grid-message/target-step-v1@1.0.0#run`;
- `cabi_realloc`; and
- `_initialize`.

These adapter exports add no imports or authority. They copy one `list<u8>`
into the core request region, call `grid_run_request`, and lift the unchanged
response bytes as `result<list<u8>, list<u8>>`. Component packaging is a
derived view; the core module CID and Grid messages remain authoritative. The
legacy names are intentional: current standard32 naming requires a second
memory export name, while component tooling rejects a core module that exports
the same memory twice.

The inherited `memory` export and four functions—the two pointer functions,
`grid_wire_capacity`, and `grid_run_request`—keep the target-step-v0 calling
convention. `grid_instruction_cost` returns a nonzero conservative bound in
compiler-defined local work units for one generated invocation. It is not a
hardware-cycle count, universal price, or currency. The caller rejects an
invocation whose promised local allowance is smaller. The compiler and
conformance vector verify the declared bound against the generated module;
arbitrary unreviewed modules do not gain authority by returning a small
number.

The caller writes a canonical request at `grid_request_pointer`, calls
`grid_run_request`, and copies the returned number of bytes from
`grid_response_pointer`. Zero is not a successful length. Both lengths must be
positive and no greater than `grid_wire_capacity`. Input and output regions
must not overlap. The caller validates canonical Grid-CBOR before invocation
and after return.

Application and kernel modules use the same byte ABI but have distinct source,
module, and receipt identities. An application module receives only messages
selected by kernel semantics. A kernel module may return a
grid-primitive-v3 request; the native host recognizes only that primitive ABI,
performs the requested generic operation, and returns its canonical response
to a new kernel invocation.

When this ABI carries the existing deterministic target-step message, the
request is `grid([target-step-v1, "target-request", target-bytes])` and the
response is `grid([target-step-v1, "target-response", target-bytes])`. The
payload is one CBOR byte string containing the exact existing wire encoding;
neither the kernel nor the native adapter may silently translate its fields.
This bridge form lets an existing checked role artifact retain its program,
ISA, role, and program-counter identity while a Grid-kernel module selects the
application module that computes its next step.

Modules have no ambient filesystem, network, clock, process, randomness,
device, or host authority. Waiting and outside actions return explicit
messages and durable continuation roots. A host may discard every instance
after each call. Correctness therefore cannot depend on live WebAssembly
memory, a WIT resource, a future, a stream handle, or an engine stack surviving
suspension.

Each invocation is bounded independently by input bytes, output bytes, four
memory pages, the declared instruction cost, and a caller deadline. A trap,
cancellation, malformed output, limit failure, missing block, or incompatible
ABI is an explicit failed invocation and never a partial successful response.
