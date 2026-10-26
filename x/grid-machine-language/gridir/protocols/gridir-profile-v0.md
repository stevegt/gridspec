# Grid IR profile v0

This document identifies the experimental Grid IR v0 structural profile.

All globally identified Grid IR objects use deterministic Grid-CBOR envelopes.
CID references use canonical tag 42. Text is trimmed UTF-8 unless a field says
otherwise. Lists described as sets are strictly sorted by complete CID bytes
and contain no duplicates.

A v0 module is one content-addressed object. Regions, blocks, operations,
attributes, local references, successors, and source ranges are nested inside
that object. Block and operation ordinals are assigned by depth-first preorder;
they are not declared names.

Implementations must reject objects larger than 64 MiB, nesting deeper than
64 regions, modules containing more than 1,000,000 blocks or operations, and
lowerings performing more than the pipeline's bounded rewrite count.
