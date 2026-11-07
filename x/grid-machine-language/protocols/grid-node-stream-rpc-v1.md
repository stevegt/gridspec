# Grid node stream RPC v1

A WASI complete node and its generated primitive host exchange one canonical
JSON request or response per line on standard input and output. Requests carry
an integer ID, one operation, and bounded operation fields. Responses repeat
the ID and carry either a result or an error.

The only operations are `listen`, `accept`, `dial`, `read`, `write`,
`set-deadline`, and `close`. Handles are host-local unsigned integers. Byte
strings use unpadded base64. Addresses are opaque UTF-8 strings. Deadlines are
Unix nanoseconds. Dial, accept, and read timeouts are milliseconds.

WASI Preview 1 has no asynchronous standard-input primitive. The semantic
module therefore permits only one outstanding stream request and response at
a time. Accept and read are short bounded polls. The host returns the exact
error `stream operation pending` when such a poll expires; the module yields
its single-threaded scheduler before retrying. This keeps an idle listener or
partial frame from preventing durable workflow and retry ticks.

The native host may parse the checked deployment configuration only to select
filesystem directories that the WASI runtime must preopen. It does not receive
or interpret program, run, subject, route, capability, or workflow meaning.

The host must reject every other operation. It does not receive repository,
CAS, Grid object, identity, capability, workflow, service, or queue APIs. The
WASI module remains responsible for all such meaning.
