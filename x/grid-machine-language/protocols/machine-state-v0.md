# Experimental Machine State v0

Status: experimental; non-normative.

The pCID is the raw CID of this document. The value is:

```text
grid([pCID, profile, stack, [[text-key, value], ...]])
```

`stack` is an array of profile values. Each binding is a two-item array.
Bindings are strictly sorted by the UTF-8 bytes of their nonempty keys and
contain no duplicates; no Unicode normalization is applied. Stack order is
bottom to top.
