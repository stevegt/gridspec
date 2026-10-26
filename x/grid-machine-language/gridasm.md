# Grid Assembly v0 and v1

Status: implemented experimental tooling notation; non-normative.

`gridasm/v0` and `gridasm/v1` are readable, versioned notations for the
experimental Grid machine program image. They map nearly one-to-one to the immutable descriptor,
instruction timeline, control table, imports, and capability requirements.
It is useful for tests, inspection, interchange, and exact round trips.

Grid assembly is not an application DSL and does not replace the language
environment named by a program descriptor. The assembly header selects this
tooling grammar. The `.environment` directive retains the exact source-language
environment identity in the resulting program image.

## Interface

The `gridmachine` package exports:

```go
func ParseAssembly(source []byte) (Assembly, error)
func AssembleText(ctx context.Context, store Store, source []byte) (Image, error)
func Disassemble(ctx context.Context, store Store, descriptor cid.Cid) ([]byte, error)
func AssembleWithProgram(ctx context.Context, store Store, assembler cid.Cid, source []byte, fuel uint64) (AssemblyResult, error)
```

`ParseAssembly` is pure and does not access a block store. `AssembleText`
parses and then uses the low-level assembler. `Disassemble` first loads and
validates the complete selected program closure and then emits canonical text.

Source diagnostics are `*AssemblyError` values with a stable `Code` and
one-based byte `Line` and `Column`. Missing, corrupt, unsupported, or invalid
stored objects remain classified as `*MachineError` values.

The source codes include `invalid-encoding`, `invalid-header`,
`unexpected-token`, `duplicate-directive`, `missing-directive`, `invalid-cid`,
`invalid-value`, `unsupported-profile`, `duplicate-capability`,
`duplicate-alias`, `duplicate-import`, `unknown-alias`, `unused-import`,
`duplicate-label`, `invalid-label`, `unknown-entry-label`,
`entry-out-of-range`, and `missing-instruction`.

## Example

```asm
#!gridasm/v0

.profile cid("bafk...")
.environment cid("bafk...")
.static cid("bafy...")
.entry @0
.capability cid("bafk...")
.import push = cid("bagt...")
.import add.i64 = cid("bagt...")

.text

.label text("main")
    push i64(2)
    push i64(3)
    add.i64
```

The first physical line must be exactly `#!gridasm/v0`. Blank lines and
semicolon comments are accepted after it. A semicolon inside a JSON string is
text, not a comment delimiter.

The four singleton directives must appear once in this order:

1. `.profile` names the one machine profile supported by v0.
2. `.environment` names the exact language environment retained by the image.
3. `.static` names the immutable initial-data block.
4. `.entry` selects the first instruction to execute.

Zero or more `.capability` and `.import` directives follow, then one `.text`
directive and at least one instruction. Capability and imported module CIDs
must be unique. Imported opcode modules must also have unique declared names.
Import aliases must be unique and every import must be used. All referenced
blocks must be available to `AssembleText`, even when the v0 runtime does not
inspect their contents.

## Imports And Instructions

An import binds a local source alias to one exact portable opcode module:

```asm
.import local.name = cid("<opcode-module-CID>")
```

The alias comes first so that readable symbols remain aligned and easy to
scan. `opcode` is not a keyword. Aliases are conveniences and do not enter the
program image. The module CID is the executable identity.

An instruction contains an imported alias followed by zero or more typed
operands. Multiple operands are comma-separated:

```asm
    local.name text("first"), i64(-42)
```

The instruction ordinal is its zero-based position in the source text. It is
only an assembly-time coordinate. The assembled program counter is the CID of
the complete predecessor-linked instruction message.

## Entry And Labels

Canonical source selects entry by instruction ordinal:

```asm
.entry @12
```

Authored source may instead name a bare label, such as `.entry main`.
Disassembly always emits the corresponding ordinal so entry selection is
unambiguous even when several labels target one instruction.

Canonical labels preserve arbitrary trimmed, nonempty UTF-8 text:

```asm
.label text("await approval")
```

A label targets the instruction immediately following it. Several labels may
target the same instruction. Authored source may use `main:` as shorthand when
the label is an identifier. Duplicate labels and labels after the final
instruction are errors.

Labels are source names for entries in the CID-valued control table. They do
not turn the durable program counter into a string or integer.

## Values

The v0 value forms are:

```asm
null
bool(false)
bool(true)
i64(-42)
text("JSON-escaped UTF-8")
bytes(h"00deadff")
cid("bafk...")
```

Integers are signed decimal 64-bit values. Text uses JSON string escaping.
Bytes use even-length lowercase hexadecimal. CIDs use their canonical string
spelling inside the same parenthesized typed-value form as the other scalar
types; the former `cid"..."` spelling is not accepted. No Unicode normalization
is applied.

Profile v1 additionally admits recursive immutable lists:

```asm
list(i64(1), text("two"), list(cid("bafk...")))
```

Lists nest at most 64 levels. The v1 state also carries bounded call frames;
frames are runtime state and therefore do not have a source literal.

## Canonical Disassembly

Canonical disassembly is intentionally more restrictive than accepted authored
source. It:

- emits the singleton directives in fixed order;
- orders capability and module CIDs by complete CID bytes;
- uses each opcode module's unique declared name as its alias;
- emits entry as an instruction ordinal;
- emits labels in instruction order, then UTF-8 byte order at each target;
- emits canonical decimal, JSON, hexadecimal, and CID forms;
- discards comments, authored whitespace, shorthand, and local aliases; and
- ends with exactly one newline.

Given the same referenced blocks, the identity invariant is:

```text
AssembleText(Disassemble(descriptor)).Descriptor == descriptor
```

This reconstructs the executable program image. It does not reconstruct the
original source presentation, comments, aliases, or higher-level DSL.

The bootstrapped Grid assembler intentionally accepts only this canonical
disassembler form. The Go parser continues to accept the documented authored
conveniences. This keeps the first self-hosting proof small without treating
comments or shorthand as part of executable identity. See
[`self-hosted-assembler.md`](self-hosted-assembler.md). Its maintained source
is the checked-in
[`grid-assembler-v1.gridasm`](grid-assembler-v1.gridasm) file, not a Go
instruction builder.

The checked-in [`testdata/program-v0.gridasm`](testdata/program-v0.gridasm)
file is an exact canonical example. Tests also exercise all value forms,
non-genesis entry, multiple labels, duplicate-looking instructions, branches,
canonical idempotence, and representative malformed sources.
