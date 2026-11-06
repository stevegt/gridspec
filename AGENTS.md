# Repository-specific acceptance rules

These rules supplement the user and global repository instructions. They lock
the meaning of the Grid machine-language acceptance claims so that a partial
implementation cannot silently replace the requested architecture.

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
