# Grid node message v1

A node message is the signed semantic root carried by a grid-peer-v1 frame. It
is `grid([pCID, kind, program, run, role, protocol, request, message,
acceptance, capability, message-signature, clock])`.

CID slots other than `program` and `run` are nullable because their meaning
depends on `kind`:

- `delivery` names the destination role and optional incoming handoff;
- `capability-request` names the service protocol, request, and request
  acceptance;
- `capability-grant` adds the provider's signed capability;
- `service-request` invokes the request with that capability;
- `service-reply` names the reply plus its detached signature; and
- `ack` names the signed node-message CID that was durably received.

The sender signs the node-message object with the existing detached-signature
protocol. A peer frame's sender must equal that signature's signer and its root
must be the detached-signature CID. `clock` is a logical transition clock, not
wall time.
