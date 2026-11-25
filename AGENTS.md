# Repository-specific acceptance rules

These rules supplement the user and global repository instructions. They lock
the meaning of the Grid machine-language acceptance claims so that a partial
implementation cannot silently replace the requested architecture.

## Deterministic Grid Language And CAS Provenance (Required)
- Use `.agents/skills/gridlang` for work that designs, implements, reviews, or
  verifies a Grid DSL, semantic dialect, IR, Gridasm, compiler, verifier,
  reference interpreter, generated Go or WASM backend, program image, source
  map, or composition of those parts. The skill is a procedure; accepted
  specifications and decisions remain semantic authority. Source: DI-gihaf
- Every compiled result must embed an ordered `build-inputs` chain in its own
  bytes. Each compile step names sorted unique source CIDs and one compiler CID.
  `ExtractBuildInputs` inspects only the artifact bytes: it does not accept a
  receipt or store, resolve the named CIDs, or rehash external blocks. Fetching
  and checking those blocks is separate, explicitly requested work and is not a
  condition of ordinary loading or execution. Source: repository-owner
  correction superseding the provenance-resolution clause of DI-gihaf
- Build complex Grid systems from small independently tested components with
  narrow versioned boundaries. Record explicit composition evidence identifying
  the selected components and run integration tests proving that those parts
  compose into the intended complete behavior. Do not make one monolithic
  compiler or runtime the only place where their relationship can be
  understood. Source: DI-gihaf
- Useful Grid programs may initially use the existing local CAS through an
  explicit adapter; replacing that CAS is not a prerequisite for language or
  application progress. Retention promises and explicit reference sets identify
  the blocks that must remain available. Garbage collection must not remove a
  block covered by an accepted retention promise or reachable through its
  selected reference-set closure. Source: DI-gihaf
- Migration to another CAS or physical representation must preserve canonical
  bytes and their CIDs, traverse and verify every complete selected reference
  set, and retain evidence that distinguishes a complete migration from a
  partial copy. Missing selected blocks, changed canonical bytes, mismatched
  CIDs, or incomplete closure are migration failures. Source: DI-gihaf
- Documentation must state separately which provenance, composition, retention,
  garbage-collection, and migration properties are implemented, which are
  promises made by named providers, and which remain future work. Acceptance
  requires focused tests for each applicable property plus the ordinary
  repository validation suite. An unexpected or inconclusive result stops
  dependent qualification and is reported immediately in plain English.
  Source: DI-gihaf

## Autonomous and heterogeneous workflows

- An **autonomous workflow** is one in which the host only builds, launches,
  observes, disrupts, and stops nodes. After launch, the nodes themselves must
  exchange messages, invoke services, persist state, recover, and finish the
  shared workflow. A host that routes workflow messages, creates service
  replies, chooses transitions, or copies state between nodes is a workflow
  controller, so that run is not autonomous.
- A **heterogeneous agent** is a complete node whose application or service
  logic and `libgrid` runtime are compiled for the node's declared target. A
  JavaScript, C, WebAssembly, AVR, Rust, or other reducer invoked behind a Go
  node is not a heterogeneous agent; describe that boundary as **autonomous Go
  nodes with heterogeneous reducers**.
- An **autonomous heterogeneous-agent workflow** must satisfy both definitions
  in the same run. Separate autonomous-Go-node and host-driven heterogeneous-
  reducer tests do not satisfy the combined claim.
- Manifests and verification output must identify the backend and target of
  each complete node separately from the backend and target of its reducer.
  Verification must reject a claim whose complete-node artifacts do not match
  the claimed target matrix.
- Source maps and build receipts for a complete node must cover both its
  application or service logic and its `libgrid` runtime. A target-language
  reducer plus an unmapped or differently targeted runtime is partial output.

## Plans and completion claims

- Plans, stack items, documentation, test names, and commit messages must name
  the exact boundary being implemented. Do not shorten "heterogeneous
  reducers" to "heterogeneous agents" or "heterogeneous workflow."
- Map every locked acceptance requirement to the implementation artifact and
  passing test that supply its evidence. If any requirement lacks evidence,
  describe the result as partial and leave the missing work on the runnable
  stack.
- Any proposed plan that weakens or substitutes for a locked requirement must
  label the change as a deviation and stop for explicit repository-owner
  approval before implementation.
