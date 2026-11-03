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

Exercise the generated implementations with:

```sh
go test ./x/grid-machine-language \
  -run TestGeneratedRustTargetLauncher
GRID_TARGET_BROWSER_TEST=1 go test ./x/grid-machine-language \
  -run TestGeneratedBrowserTargetLauncher
GRID_TARGET_EXTERNAL_TEST=1 go test ./x/grid-machine-language \
  -run 'TestGenerated(WASM|AVR)TargetLauncher'
GRID_TARGET_WORKFLOW_TEST=1 go test ./x/grid-machine-language \
  -run TestOrderWorkflowThroughGeneratedTargets
```

The complete workflow test runs a separate reference history and requires
every generated activation to use its assigned launcher. It compares the two
ordered histories exactly, not only their final business result.
