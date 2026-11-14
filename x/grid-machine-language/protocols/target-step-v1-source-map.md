# Target step v1 source map

This object is `grid([target-step-v1-source-map, entries])`. Each entry is the
canonical array `[request-CID, response-CID, source-CID, symbol, line]`.
Entries are sorted by request CID bytes and request CIDs are unique.

The request and response CIDs name the exact canonical Grid messages compiled
into one deterministic lookup branch. `source-CID`, `symbol`, and one-based
`line` identify the Gridasm or lower-level source that supplied its meaning.
The map is provenance, not an alternate dispatch table.
