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

Blocked waiting for: waiting for the repository owner to select the next canonical name and approve the rename matrix
