# 1793060644015380157 — Remove and prohibit internal packages

## Actor
specdot

## Purpose
Make every repository package importable without Go's internal-directory restriction and prevent that layout from returning.

## Requested result
Relocate every package below `internal/` to a same-named top-level package, update all imports and references, remove the directory, and add an automated repository gate that rejects future internal paths or imports.

## Acceptance
- All 30 current `internal/<name>` package trees move to collision-free top-level `<name>` directories with package names, tests, and behavior preserved.
- The tracked tree contains no path whose directory components include `internal`, and the `internal/` directory no longer exists.
- No Go source imports `github.com/promisegrid/gridspec/internal/...` or any other package path containing an `internal` component.
- A test or build check scans tracked paths and Go imports, fails on any future `internal` directory or import, and runs in the repository's normal validation path.
- Import and documentation references are updated without compatibility shims, forwarding packages, or duplicate old package trees.
- Frozen protocol, assembler, program-image, conformance-vector, and other canonical CIDs remain unchanged.
- `go test ./...`, `go vet ./...`, `go run ./cmd/gridspec vet --profile build`, the Grid-machine race suite, and `git diff --check` pass after the migration.

## Graph
- Name: remove_internal_packages
- Kind: task
- URL: ../README.md#build-and-initialize

## Prerequisites
None.

## Source evidence
- Repository owner's 2026-10-26 direction to remove and prohibit internal packages
- Current inventory: 30 direct package trees and 89 Go files importing the internal module path

## Details
Move each direct child of `internal/` to the repository root using history-preserving moves, then update module imports mechanically. There are currently no target-directory collisions. The permanent gate concerns path components and Go import paths, not incidental prose using the English word “internal.” Do not change package responsibilities or public symbols as part of this structural migration.
