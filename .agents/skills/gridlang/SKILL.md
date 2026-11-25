---
name: gridlang
description: Design, implement, review, or verify the Grid language toolchain from DSLs and semantic dialects through IR, Gridasm, compilers, verifiers, generated Go or WASM, program images, provenance, component composition, and CAS-backed retention or migration of those artifacts.
---

# Work On The Grid Language Toolchain

Accepted specifications, DIs, and protocol documents define semantics. This
skill supplies the repeatable procedure for preserving provenance and proving
that independently developed language and storage components compose correctly.
Source: DI-gihaf

## Load Authority

1. Load the governing stack item or TODO task, its active DI closure, the
   applicable glossary terms, and the exact language, IR, Gridasm, ABI, storage,
   or protocol specifications named by that work.
2. Classify each premise as accepted, proposed, experimental, or unresolved.
   Use `decision-first-change` before changing behavior, names, schemas, or
   paths. Do not let this skill fill an unresolved semantic gap.
3. Identify the source blocks, compiler blocks, dialect and protocol versions,
   component boundaries, accepted reference sets, and validation commands that
   govern the selected result. Record their CIDs when the governing encoding
   defines those fields; do not invent replacement field names.

## Preserve Provenance And Composition

1. Make every compiled result embed the accepted ordered `build-inputs` chain
   in its own bytes. Each step names its sorted unique source CIDs and one
   compiler CID. Extraction accepts only artifact bytes; a receipt or store
   cannot substitute for the embedded record.
2. Keep components small enough to test independently. Give each boundary an
   accepted version or content identity and state its inputs, outputs, failure
   behavior, and compatibility rules.
3. Emit the accepted composition evidence for the selected component set. It
   must identify enough content-addressed inputs for another verifier to
   reconstruct what was combined without trusting local filenames or ambient
   process state.
4. Keep target-independent semantics separate from generated Go, WASM, or other
   target artifacts. A backend change must not silently change accepted source
   semantics.

## Build And Verify

1. Run the deterministic compiler and validator path selected by the governing
   work. The retained build must not depend on an LLM, network response,
   wall-clock value, uncontrolled randomness, or unpinned dependency lookup.
2. Extract and validate the embedded `build-inputs` structure directly from the
   compiled bytes. Do not fetch, resolve, or rehash its named blocks unless the
   governing task separately requests that operation; ordinary loading and
   execution do not depend on external provenance blocks being available.
3. Validate each component independently, then run integration or differential
   checks that prove the selected components compose into the intended complete
   behavior. Compare the reference interpreter, generated backends, or retained
   traces whenever the governing task requires them.
4. Treat every mismatch, unexplained nondeterminism, timeout, crash, or
   inconclusive test as a blocking result. Report what happened, what was
   expected, what it blocks, and the next diagnostic action in plain English.

## Protect And Migrate Artifacts

1. The existing local CAS may remain behind an explicit adapter while later CAS
   work proceeds. Do not make a replacement store a prerequisite unless an
   accepted task requires its behavior.
2. Identify the accepted retention promises and reference sets covering source,
   compiler, output, composition evidence, and any other required blocks.
   Garbage collection must preserve every promised or reachable block in those
   selected closures.
3. For migration, enumerate every selected reference-set closure, copy and
   verify canonical bytes, preserve each CID, and record the accepted completion
   evidence. Missing blocks, changed bytes, mismatched CIDs, or an incomplete
   closure make the migration incomplete; do not report a partial copy as a
   migration.

## Report

State:

- the governing source, compiler, component, and reference-set identities;
- the independently tested components and their selected composition;
- the provenance, integration, differential, retention, garbage-collection,
  and migration checks that applied and their results;
- which behavior is implemented, which retention or service behavior is a
  named provider's promise, and which work remains open; and
- every unexpected or inconclusive result before dependent work continues.

Run the ordinary repository validation suite in addition to the focused checks.
