# Detached signature v2

A detached signature is:

```text
grid([pCID, signer-public-key-CID, object-CID, Ed25519-signature-bytes])
```

The signed bytes are the complete binary CID of the object. Public keys are
raw 32-byte blocks; private keys are never stored in content-addressed
storage.
