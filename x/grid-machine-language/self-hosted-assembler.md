# Self-hosted Grid assembler

Status: implemented experimental reference; non-normative.

The v1 Grid machine can assemble canonical `gridasm/v0` and `gridasm/v1`
source without asking the host to parse Grid assembly or construct a program
image. The assembler is an ordinary predecessor-linked v1 program.

Its exact identities are pinned:

```text
source      bafkreifi3loyaxvz3jyhjlhqp5mwfvjnme7f2ruv23tytrn3wcf57jqsf4
descriptor  bagtsaera46tajj6t75rkbqkgskvobf4nikabmljomutnhk3yfpkuipeka2dq
```

[`grid-assembler-v1.gridasm`](grid-assembler-v1.gridasm) is the maintained
source of truth. `BootstrapGridAssembler` uses the Go parser and low-level
assembler once to assemble those exact checked-in bytes, verifies that they
are canonical, and checks both pinned identities. `GridAssemblerSource`
returns an independent copy of the checked-in source rather than generating
source from Go instructions.
`AssembleWithProgram` then runs any exact assembler descriptor through the
normal machine boundary; the host supplies `source` bytes in initial state and
validates the returned data structure.

## Trust boundary

There is no `parse-gridasm`, `assemble`, host-call, or external-effect opcode.
The program imports only general deterministic v1 microcode:

- immutable stack, global, list, integer, boolean, and comparison operations;
- UTF-8, text slicing, canonical JSON, decimal, lowercase hexadecimal, and CID
  conversion;
- canonical CBOR scalar, array, and typed-value conversion;
- SHA-256 CID construction for the admitted codecs; and
- deterministic Grid-envelope construction returning `[CID, bytes]`.

The assembler program itself selects one of an exact two-entry v0/v1 target
table, parses canonical lines, resolves imports and labels, builds every event,
control table, and descriptor envelope, and returns the blocks. These general
microcode operations are part of the portable semantic kernel; a native Go or
Rust implementation is a cache of their specified behavior, not authority to
change it.

## Result ABI

The program leaves this recursive value on its stack:

```text
[
  [descriptor, head, entry, control, [event-CID...]],
  [[generated-CID, exact-bytes]...],
  [required-CID...]
]
```

Generated blocks are strictly sorted by complete CID bytes. Required CIDs are
strictly sorted, unique, disjoint from generated blocks, and name protocol
documents, the language environment, static data, opcode modules, and declared
capabilities. The host rehashes every generated block and verifies every
required block before accepting the value as an `AssemblyResult`.

`AssemblyResult.Materialize` first stages generated blocks over the caller's
store, loads the descriptor through the ordinary validator, and only then
copies generated blocks into the destination. This makes CAS materialization
part of compilation: later code generation and documentation consume the
validated immutable image, not unchecked source text.

## Fixed point

The qualification test establishes all three identities:

```text
GridAssembler(canonical v0 source) == GoBootstrap(canonical v0 source)
GridAssembler(canonical v1 source) == GoBootstrap(canonical v1 source)
GridAssembler(source(GridAssembler)) == GridAssembler
```

Equality means the same descriptor, image CIDs, generated CID-to-bytes map,
and required CID set. This is stronger than equivalent behavior.

The final identity starts with the checked-in `.gridasm` file. There is no Go
instruction builder for the assembler program. Go remains the seed parser,
low-level assembler, and one reference machine implementation; after that
seed step, the checked-in Grid assembly program can assemble its own exact
source and reproduce its descriptor and block map.

The first proof accepts canonical disassembler output only. Authored aliases,
comments, shorthand labels, and flexible whitespace remain a separate front
end and are deliberately not smuggled into a privileged runtime opcode.

## Bounded execution

The profile enforces a 1 MiB source limit, 64-level value nesting, 1024 call
frames, 1,000,000 instructions per bounded run, and 64 MiB per block.
Variable-size operations charge by input bytes or elements before mutation.
Local `Run` reductions use a disposable state frontier and publish only their
terminal state closure; this avoids retaining thousands of full intermediate
compiler states while preserving exact terminal CIDs.

## CARv2 transport

`WriteAssemblyCARv2` derives a transport from the validated result. It writes
the exact generated-plus-required closure, one descriptor root, a native
CARv2 index, whole CIDs, and a 64 MiB block limit to an exclusively created
private path. The function does not publish, rename, or delete the
caller-owned file.

`VerifyAssemblyCARv2` compares meaning rather than incidental container bytes:
the sole root and exact complete-CID-to-bytes set must match.
`ImportAssemblyCARv2` verifies the root, index, every block hash, and the full
program closure before loading the descriptor in a fresh store.

CAR is derived transport. CAS remains in the generation path because exact
object identity, dependency separation, validation, reuse, and fixed-point
comparison all operate on blocks before a transport container exists.

## Where the referenced blocks live

The checked-in `.gridasm` file contains addresses, not the addressed bytes.
In the current reference implementation, `BootstrapV1` deterministically
constructs the protocol, static-data, and opcode-module blocks and writes them
to the `Store` supplied by its caller. Tests and examples supply
`internal/cas.Memory`, so those blocks exist only in process memory. Protocol
text also has checked-in Markdown source, but opcode-module envelopes are not
currently checked in as individual block files.

`WriteAssemblyCARv2` can persist a validated generated-plus-required closure
to a caller-selected CARv2 file. This repository does not yet check in such a
bootstrap archive or a persistent block directory. Consequently, a checkout
contains the authoritative assembler text but still relies on the Go
bootstrap to materialize its imported blocks. A checked-in, verified bootstrap
CAR is the natural next step if the assembler must bootstrap from stored blocks
without reconstructing them in Go.
