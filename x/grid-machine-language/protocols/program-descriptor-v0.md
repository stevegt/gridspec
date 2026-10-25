# Experimental Program Descriptor v0

Status: experimental; non-normative.

The pCID is the raw CID of this document. The value is:

```text
grid([pCID, profile, environment, head, entry, static-data,
      control-table, imported-modules, required-capabilities])
```

Every CID is a canonical tag-42 CID. CID lists are strictly sorted by complete
CID bytes and contain no duplicates. The selected head defines one
predecessor-linked instruction ancestry. Entry and every control target must
belong to that ancestry. Imported modules must equal the modules referenced by
the selected instructions. Environment, static data, and required capability
CIDs must resolve to exact blocks even when the v0 evaluator does not inspect
their contents.
