# Retained generated targets

This tree contains generated target source and build evidence. It is
append-only: every version is named by its build receipt CID.

Do not delete, replace, or prune generated files in this tree without explicit
repository-owner approval. The exporter verifies an existing version
byte-for-byte and fails on a difference instead of overwriting it.

Generate the current order-fulfillment target set with:

```sh
go run ./x/grid-machine-language/cmd/grid-target \
  -out x/grid-machine-language/generated/order-fulfillment
```
