# 1793400926915368435 — Compile a modular order-fulfillment DSL

## Actor
specdot

## Purpose
Let one complete application drive the surface language and lowering design instead of designing a general-purpose DSL framework in the abstract.

## Requested result
Check in a five-module, high-level order-fulfillment program and compile it deterministically through an explicit lower-level Grid representation to the existing Grid ISA and assembly format.

## Acceptance
- `order.grid`, `manufacturing.grid`, `shipping.grid`, `accounting.grid`, and `fulfill.grid` are checked in with one expected execution trace for the complete long-running workflow.
- Exact syntax, types, validation, and run-time meaning are defined for only the constructs exercised by the program: `module`, `use`, `service`, `promise`, `durable workflow`, `await`, `choose`, and `require`.
- The expected lower-level Grid IR and `gridasm` are hand-written before compiler implementation, with each source construct traceable to its lower-level representation.
- A deterministic lowering implementation produces the expected Grid IR and `gridasm` byte-for-byte from the checked-in DSL modules.
- Replacing factory and carrier provider modules does not require changing `fulfill.grid` or the shared service contracts.
- The caller's carrier-selection policy chooses among competing carrier promises explicitly; the runtime does not select a random provider or silently choose the lowest bidder.
- Restarting after every `await` resumes the same run without losing accepted state.
- Failure and replay tests prove that accepted outside actions are not repeated.
- The normal repository validation suite and focused DSL, lowering, restart, provider-substitution, and replay tests pass.

## Graph
- Name: compile_modular_order_fulfillment_dsl
- Kind: task
- URL: ../x/grid-machine-language/mlir.md#phase-6-whole-long-running-workflow

## Prerequisites
- default/1793070676095011425 | desired | exact target ISA | ../x/grid-machine-language/machine.md#complete-synthesis

## Source evidence
- Repository owner's 2026-10-30 direction to push the five-step order-fulfillment DSL vertical slice onto the stack
- `x/grid-machine-language/mlir.md` phases 4 through 6
- Existing exact ISA, Grid IR, assembly, and order-fulfillment runtime experiments under `x/grid-machine-language/`

## Details
Treat the five modules and their expected trace as the language-design fixture. Define only semantics required by that application, freeze the expected lowering before implementing it, and extend the language only when the reference workflow exposes a concrete need.

# 1793757109735776523 — Retain autonomous runtime stores

## Actor
specdot

## Purpose
Allow an operator to inspect every autonomous node's disk-backed CAS and durable runtime state after a successful or failed container test.

## Requested result
Add an explicit option that writes the autonomous workflow fixture beneath an operator-selected directory instead of an automatically deleted Go test temporary directory.

## Acceptance
- `GRID_AUTONOMOUS_FIXTURE_DIR` selects an explicit absolute fixture directory for `TestAutonomousGeneratedNodeWorkflow`.
- The test refuses a symlink, repository root, filesystem root, or nonempty destination instead of overwriting existing data.
- All eleven `runtime/<node>/store/` directories, the build store, launch CAR, manifest, configurations, keys, generated node executables, and verifier evidence remain available after the test exits.
- Container and Docker-network cleanup still runs normally and does not remove the retained fixture.
- The test prints the retained fixture's absolute path on success and failure.
- Default behavior remains isolated and automatically cleaned when the option is unset.
- Documentation gives an exact invocation and identifies CAS blocks, accepted heads, queues, service ledgers, restart markers, and completion evidence worth inspecting.
- Focused tests cover default cleanup behavior, retained output, collision refusal, and unsafe-path refusal; the normal repository tests pass.

## Graph
- Name: retain_autonomous_runtime_stores
- Kind: task
- URL: ../x/grid-machine-language/autonomous-container-test.md#exact-procedure

## Prerequisites
None.

## Source evidence
- Repository owner's 2026-11-03 request to push retention of the last autonomous run's disk-based CAS stores onto the stack
- `x/grid-machine-language/autonomous_container_test.go`
- `x/grid-machine-language/directory_store.go`

## Details
Retention is an explicit debugging and audit mode, not a change to node storage semantics. Keep each node's store private and preserve the existing read-only launch-fixture and writable per-node runtime mount separation.

# 1793819198517795229 — Prepare a future GridSpec rename

## Actor
gridspec

## Purpose
Make a later rename to `gridlang` or another owner-selected name safe and repeatable without losing Git identity, Codex continuity, TUIOS state, or unrelated sessions.

## Requested result
After the repository owner selects the next canonical name, rename the tracked Go module and approved project surfaces, then perform the checkout, TUIOS, and Codex cutover as a separately verified operation using the successful Specdot-to-GridSpec procedure recorded below.

## Acceptance
- Before editing, record an owner-approved rename matrix for the Go module path, command name, repository name and remote, checkout directory, TUIOS session, Codex trusted-project key, generated artifact labels, and compatibility names; explicitly mark every surface that will remain unchanged.
- Treat the tracked module rename and the operational directory/session cutover as two phases with independent rollback points. Do not move the live checkout while tracked rename edits are uncommitted.
- The tracked phase updates `go.mod`, Go imports, command paths, build files, tests, generated fixtures, documentation, and current configuration references selected by the rename matrix. Every remaining old-name match is classified as intentional legacy/history, compatibility behavior, or a defect.
- The tracked phase uses `git mv` for renamed files, preserves comments and history, passes `gofmt`, `go test ./...`, `errcheck ./...`, focused rename/layout checks, and the repository's normal validation before it is committed.
- Before the operational cutover, verify a clean worktree, the expected HEAD, branch, ahead/behind state, remote, exactly one worktree, an absent destination, exactly one old Codex project header, no new header, and a complete all-host TUIOS inventory.
- Record the TUIOS session ID, current Codex thread ID, current Codex pane, auxiliary pane IDs, all pane working directories, configured-host errors, and a machine-readable before snapshot. Refuse the cutover if another session has entered the old checkout.
- Run the cutover from a named coordinator pane whose working directory is the parent of both checkout paths. Use a parameterized, reviewable script with explicit status handling and rollback; do not rely on a pane whose working directory is about to move.
- Wait for the current Codex turn to finish, stop only its retired process, move the checkout, replace exactly one Codex trusted-project header, rename the TUIOS session while preserving its session ID, verify the renamed TUIOS state file, and refresh idle auxiliary shells with `cd -P .`.
- Start a replacement Codex pane in the new checkout and resume the exact prior thread with `codex resume -C`. Save an all-host after snapshot and focus the replacement pane.
- On any failure, close only a newly created replacement pane, rename the TUIOS session back, restore the Codex project header, move the checkout back, and resume the same Codex thread in a clearly named recovery pane.
- Verification proves the old directory is absent, the new directory is present, Git identity and cleanliness are unchanged, the old Codex/state references are absent, the new references occur exactly once, and no live pane still uses the old path.
- A normalized before/after diff proves every unrelated session, pane ID, command, and working directory is unchanged. Natural agent-state progress is reported separately rather than treated as a cutover mutation.
- Run the complete test suite with the host access needed by its normal Go cache and Docker-backed integration tests. Close retired and coordinator panes only after all checks pass, while preserving intended viewer and shell panes.
- Report exact identifiers and test results. Do not create a commit for the operational path/session/config cutover itself.

## Graph
- Name: rename_gridspec_module_and_checkout
- Kind: task
- URL: ../README.md

## Prerequisites
None.

## Source evidence
- Repository owner's 2026-11-04 request to retain the successful rename procedure for a possible future `~/lab/gridlang` rename
- Commit `805e70dfb29e31c488572c45a25b45109e8e448e`, which changed the Go module from `github.com/promisegrid/specdot` to `github.com/promisegrid/gridspec` and renamed the tracked command/configuration surfaces
- Revised Rename Plan v2 and the successful 2026-11-03 through 2026-11-04 checkout cutover
- Transient cutover script `/tmp/gridspec-cutover.sh`
- TUIOS snapshots `/tmp/gridspec-tuios-before-cutover.json` and `/tmp/gridspec-tuios-after.json`

## Details
The successful operational cutover used these exact historical values:

- Checkout: `/home/stevegt/lab/specdot` to `/home/stevegt/lab/gridspec`.
- TUIOS session: `specdot` to `gridspec`, preserving session ID `911d303d-dc69-4154-97e0-b46b67bcd745`.
- Codex thread: `01a147f3-e8a1-7352-96eb-bc29eb77b9bb`.
- Retired Codex pane: `f02bc08d-4fb6-4a16-b899-197a2b396b35`; replacement pane: `aeb40e8f-42cf-48bc-a08c-8a0d03b52ffa`.
- Preserved viewer and shell panes: `b79f9135-f441-43af-8a77-9a88bb87b597` and `512e807f-e95b-448e-95cc-b7b5c6618e50`.
- Coordinator pane: `387cd282-33d4-4def-912a-5d7b82c21f9b`, named `gridspec-cutover`, running from `/home/stevegt/lab`.
- Codex config header: `[projects."/home/stevegt/lab/specdot"]` to `[projects."/home/stevegt/lab/gridspec"]`.
- TUIOS state: `~/.local/state/tuios/sessions/specdot.json` to `gridspec.json`.
- Git stayed clean on `main` at `3233572b438643bc48b5c52b3efa78fb22b4ca8b`, 14 commits ahead of `origin/main`, with remote `git@github.com:stevegt/gridspec.git` and one worktree.
- Before and after snapshots each contained 28 panes. Excluding the renamed session, the normalized diff of session, pane ID, command, and working directory was empty; all 14 other local sessions were unchanged. The configured `tuios-relay` host consistently reported `no_tuios` and had no remote session to migrate.
- The retired Codex process did not return to a shell after two bounded interrupt/wait attempts, so the script closed only that retired pane and continued safely.
- `make test` passed with host access; the Docker-backed `x/grid-machine-language` package completed in 246.624 seconds. The final session retained only the viewer, auxiliary shell, and resumed Codex pane.
- The coordinator pane was closed only after all checks passed. No commit was created, and HEAD remained unchanged.

Use the procedure, not the literal transient script. In particular, rewrite its `header_count` status handling to comply with the current prohibition on `|| true`, and re-read the current TUIOS skill and repository instructions before any future cutover.
