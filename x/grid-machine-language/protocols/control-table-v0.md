# Experimental Control Table v0

Status: experimental; non-normative.

The pCID is the raw CID of this document. The value is:

```text
grid([pCID, profile, [[label, instruction-CID], ...]])
```

Entries are strictly sorted by the UTF-8 bytes of their nonempty labels and
contain no duplicate labels. No Unicode normalization is applied. Every target
belongs to the selected program ancestry.
