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

# 1793070676095011425 — Define the exact Grid ISA

## Actor
specdot

## Purpose
Give compilers, programs, verifiers, and executors one immutable CID that identifies the exact deterministic machine semantics they use.

## Requested result
Define and implement a content-addressed Grid instruction set architecture, then exercise its generic effect boundary with one synthetic typed effect whose application protocol and capability requirement remain outside the ISA.

## Acceptance
- One canonical Grid ISA object and CID directly identify the value model, instruction encoding, machine state, control flow, opcode-module interface, transition rules, traps, and resource-bound semantics.
- Program descriptors target the ISA CID directly, without a redundant target-manifest or machine-profile indirection.
- The ISA defines the generic construction and consumption rules for effect requests and observations but does not absorb application-specific effect semantics, capability grants, scheduling, CAR packaging, or run acceptance.
- Existing frozen v0 and v1 machine, assembler, and program identities remain unchanged; incompatible semantics receive a new ISA identity.
- Effect instructions identify an imported effect-protocol CID rather than a free-form effect-kind string.
- The imported effect protocol binds canonical request and observation contracts to one required capability-class CID without embedding a live grant or conferring authority.
- Assembly, loading, verification, execution, materialization, and CARv2 closure checks reject missing ISA members, mixed instruction families, unlisted effects, wrong contracts, and capability-class mismatches.
- One fabricated effect demonstrates request, suspension, recorded observation, and deterministic resumption without performing external I/O.
- Positive and negative conformance vectors freeze canonical encoding, exact CIDs, failure classifications, and exact-closure behavior.
- Architecture, machine, assembly, and protocol documentation consistently distinguish the ISA, opcode modules, application effect protocols, capability requirements, live authority, and transport packaging.
- `go test ./...`, `go vet ./...`, `go run ./cmd/gridspec vet --profile build`, the Grid-machine race suite, todo-stack validation, and `git diff --check` pass.

## Graph
- Name: define_exact_grid_isa
- Kind: task
- URL: ../x/grid-machine-language/machine.md#complete-synthesis

## Prerequisites
None.

## Source evidence
- Repository owner's 2026-10-26 decision to call the semantic target an ISA rather than a target manifest or machine profile
- x/grid-machine-language/durable-runtime.md experiment 2
- x/grid-machine-language/runtime_wire.go currently encodes an effect kind as free-form text
- x/grid-machine-language/gridir/README.md establishes exact compiler conversion targets but not an exact runtime ISA root

## Details
The ISA is the compiler target and deterministic execution contract. CARv2 already transports exact closures, so the design must not add a packaging manifest under another name. Application-specific effects and live authority remain explicit imports and run-time inputs outside the ISA.
