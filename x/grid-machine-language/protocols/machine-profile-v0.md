# Experimental Grid Machine Profile v0

Status: experimental; non-normative.

The raw CID of this document identifies the v0 reference machine profile. The
profile admits canonical Grid-CBOR objects defined by the sibling experimental
protocols. A profile value is the canonical CBOR array `[kind, payload]` and is
stored with the DAG-CBOR codec when it is an independent block. The forms are:

```text
["null", null]
["bool", boolean]
["int64", signed-64-bit-integer]
["text", UTF-8-text]
["bytes", byte-string]
["cid", tag-42-CID]
```

No Unicode normalization is applied. State contains a value stack and sorted
text-keyed bindings.

Every opcode module costs one or more integral fuel units. An instruction is
transactional: a trap retains the input state but consumes the module's fuel.
Insufficient fuel consumes nothing and produces an exhausted continuation.

The portable opcode body is a typed AST operation interpreted from the module
bytes. Implementations must not infer semantics from a module name or CID.
Ordinary execution advances to the successor derived from the selected
predecessor chain. Completing an instruction with no selected successor halts.
Each step also receives an exact transition-context CID. In a complete run
protocol this is normally the previous accepted run/state event or launch
identity. Replaying one attempted transition reuses it; a later dynamic visit
to the same instruction uses a new transition context.
