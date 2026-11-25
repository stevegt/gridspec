# Retained generated targets

This tree contains generated target source and build evidence. It is
append-only: every version is named by its build receipt CID.

Do not delete, replace, or prune generated files in this tree without explicit
repository-owner approval. The exporter verifies an existing version
byte-for-byte and fails on a difference instead of overwriting it.

Current generated source embeds its ordered `build-inputs` chain in a trailing
comment. Current WebAssembly modules embed the same chain in the
`grid.build-inputs` custom section. Historical exports remain unchanged.

Generate the current order-fulfillment target set with:

```sh
go run ./x/grid-machine-language/cmd/grid-target \
  -out x/grid-machine-language/generated/order-fulfillment
```

Exercise the generated implementations with:

```sh
go test ./x/grid-machine-language \
  -run TestGeneratedRustTargetLauncher
./scripts/test-rust-target-container
./scripts/test-generated-target-agent-containers
GRID_TARGET_BROWSER_TEST=1 go test ./x/grid-machine-language \
  -run TestGeneratedBrowserTargetLauncher
GRID_TARGET_EXTERNAL_TEST=1 go test ./x/grid-machine-language \
  -run 'TestGenerated(WASM|AVR)TargetLauncher'
GRID_TARGET_WORKFLOW_TEST=1 go test ./x/grid-machine-language \
  -run TestOrderWorkflowThroughGeneratedTargets
```

`test-generated-target-agent-containers` builds one pinned test image and
starts six role containers for the order workflow. Each container runs an
agent daemon plus its assigned generated implementation: browser JavaScript,
Go, C compiled to WebAssembly, C compiled for AVR and run by SimAVR, Rust, or
native C. A host test process routes the workflow, issues capabilities, and
simulates every outside service. The test therefore proves generated-reducer
conformance with the reference history, not autonomous node coordination.

The complete procedure, acceptance criteria, and distinction from narrower
tests are documented in
[`generated-target-container-test.md`](../generated-target-container-test.md).

The complete workflow test runs a separate reference history and requires
every generated activation to use its assigned launcher. It compares the two
ordered histories exactly, not only their final business result.
