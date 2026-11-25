# Build inputs v1

`build-inputs` is an ordered record embedded in compiler output. It is not a
receipt and does not require a content-addressable store to inspect.

The canonical Grid-CBOR value is:

```text
grid([pCID, [
  [[source-CID, ...], compiler-CID],
  ...
]])
```

Steps are ordered from the earliest known compilation through the compilation
that produced the containing artifact. Each step contains at least one source
CID and exactly one compiler CID. Source CIDs are sorted by complete CID bytes
and contain no duplicates.

The record makes exact build identities inspectable. It does not assert that
the referenced blocks are locally available, fetch them, verify their bytes,
authorize execution, or replace any separate signature or service promise.
