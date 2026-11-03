# Grid peer frame v1

A peer frame is a four-byte unsigned big-endian body length followed by one
canonical Grid-CBOR envelope:

`grid([pCID, kind, sender, destination, root, blocks])`

The slots are:

1. `kind`: one of `capability-request`, `capability-grant`, `delivery`,
   `service-request`, `service-reply`, or `ack`;
2. `sender`: the sender public-key CID;
3. `destination`: the exact role, service-provider, or public-key CID selected
   by the sender;
4. `root`: the semantic message or acknowledgement CID; and
5. `blocks`: a strictly CID-sorted array of `[CID, bytes]` pairs.

Every block CID must match its bytes, no CID may repeat, and `root` must be
present. The frame transports immutable blocks; it does not replace their
protocols. Receivers persist and verify a frame before acknowledging `root`.
Implementations must enforce a configured frame bound and may decode the block
array incrementally.
