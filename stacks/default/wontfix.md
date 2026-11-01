# 1793403543047852537 — Generate role-specific agent executables

## Actor
specdot

## Purpose
Reduce each deployed agent's attack surface, dependencies, and exposure to confidential workflow material without creating separate sources of program meaning.

## Requested result
Derive role-specific executables or container images from the accepted generic Grid runtime and shared workflow program, while retaining exact links to the same program CID, ISA CID, and conformance requirements.

## Acceptance
- The generic multi-agent executable remains the reference implementation and completes the same workflow before role-specific generation is introduced.
- A deterministic build produces a separate derived artifact for each order-fulfillment role and records the generic runtime, workflow program, ISA, compiler, role binding, and build inputs by exact CID.
- Each role artifact includes only the outside-action adapters, dependencies, credentials interface, and program material required for that role.
- A role-specific artifact rejects transitions for every other role and cannot acquire another role's authority merely by changing a command-line option or configuration value.
- Differential tests show that each role artifact accepts, rejects, suspends, resumes, and signs exactly the same role-authorized transitions as the generic runtime.
- Every existing machine and workflow conformance vector passes against the generic runtime and the applicable role-specific artifacts.
- Any role projection used to reduce confidential-code disclosure remains linked to the complete workflow program CID and cannot silently change shared workflow meaning.
- Replacing a role-specific artifact with the generic runtime preserves the same accepted local history and permits the run to continue.

## Graph
- Name: generate_role_specific_agent_executables
- Kind: task
- URL: ../x/grid-machine-language/machine.md#derived-native-implementations

## Prerequisites
- default/1793113049775302040 | desired | generic multi-agent baseline | ../x/grid-machine-language/durable-runtime.md#cross-process-migration

## Source evidence
- Repository owner's 2026-10-30 direction to retain role-specific executables as later derived artifacts rather than independent sources of meaning
- `x/grid-machine-language/machine.md` derived-native-artifact model
- The generic multi-agent order-fulfillment workflow and exact ISA conformance vectors

## Details
Treat role-specific native code and container images as replaceable deployment products. The shared assembly program and ISA remain authoritative, and the generic runtime remains the comparison oracle and portability fallback.

Permanent abandonment reason: Superseded by the approved heterogeneous-target plan; a mandatory generic runtime is not the deployment boundary.

Approval evidence: Repository owner approved Revised Plan v2 on 2026-10-31.
