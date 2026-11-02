# Target step message v0

A host adapter sends one deterministic binary request to a generated role
reducer and receives one deterministic binary result. The reducer receives no
filesystem, network, clock, randomness, signing, transport, or outside-action
handle through this message.

All counts and byte lengths are unsigned 32-bit big-endian integers. All
resource limits and signed `int64` bit patterns occupy eight big-endian bytes.
Text is UTF-8. State-map keys are strictly increasing UTF-8 byte strings.

A request contains, in order:

1. the eight bytes `GSTEPQ0\n`;
2. length-prefixed protocol, complete-program, ISA, role, target, and program
   counter strings;
3. opcode fuel, opcode step, segment step, input byte, state byte, and output
   byte limits; and
4. one state value containing a sorted data map followed by a stack.

A result contains, in order:

1. the eight bytes `GSTEPR0\n`;
2. length-prefixed protocol, complete-program, ISA, role, and target strings;
3. one status byte: `0` success, `1` wrong role, `2` reducer trap, `3` local
   limit, or `4` launcher failure;
4. one length-prefixed failure-code string; and
5. on success only, the resulting state followed by action, next label, role,
   side-effect protocol, payload, and result values.

Values use one tag byte: `0` null, `1` bool plus a canonical zero-or-one byte,
`2` int64, `3` text, `4` bytes, `5` CID text, and `6` a counted value list.
This launcher version does not admit call frames. A backend that cannot
represent a valid input value must return an explicit launcher failure rather
than silently changing it.

The result identities come from the loaded generated implementation. The host
must reject a result whose protocol, program, ISA, role, or target differs from
the reviewed target artifact.

The input-byte limit covers the complete encoded request and the output-byte
limit covers the complete encoded result. Opcode fuel and opcode steps are
enforced inside the generated reducer. The host enforces segment steps and the
canonical CAS state byte limits before and after each reducer call. A limit is
reported as status `3` with a stable code such as `input-bytes`,
`output-bytes`, `opcode-fuel`, or `opcode-steps`; it is not silently replaced
with a default after the host has normalized the request.

The adapters execute only the reviewed generated source:

- portable Go and native C are independently compiled and launched with this
  message on standard input and the result on standard output;
- browser ES2022 receives the same bytes in a generated local page and returns
  the encoded result in the rendered document;
- no-WASI WebAssembly exports request and result memory regions plus one pure
  reduction function and imports no host functions; and
- AVR embeds one request in flash, executes ATmega328P machine code, and emits
  chunked result bytes through its UART under emulation.

CAS access, signatures, clocks, transport, accepted-head updates, capability
checks, and outside actions remain in the host. None is an operation in this
message or the generated reducer API.
