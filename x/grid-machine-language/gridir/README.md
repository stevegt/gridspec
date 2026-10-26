# Grid IR v0

`gridir` is an experimental build-time representation above the portable Grid
machine. It proves that a typed, content-addressed application dialect can be
verified and lowered into the existing `gridasm/v1` program image without
making high-level compiler tooling part of the final executor.

The implemented path is:

~~~text
Grid IR module CID
    -> structural and dialect verification
    -> exact CID-selected portable rewrite set
    -> full conversion-target legality
    -> terminal Grid IR module CID
    -> detached gridasm/v1 AssemblyResult
    -> source map and transformation receipt
~~~

## Authority boundaries

The canonical Grid-CBOR objects are authoritative. Text and DOT renderings are
derived diagnostic views. The generated v1 image is portable compiler output;
it does not replace the rich input IR as design authority. A transformation
receipt records exact provenance but is not a proof of semantic equivalence.

Protocol documents in `protocols/` define each envelope shape and serve as the
pCIDs embedded in those envelopes. Dialect, type, operation, rewrite-pattern,
rewrite-set, pass, pipeline, and conversion-target descriptors are immutable
CAS objects. Names are for diagnostics; their containing descriptor CIDs are
identities.

## Object model

Version 0 stores a complete module in one canonical block. Regions and blocks
are ordered. Block and operation ordinals are assigned by depth-first preorder,
so authors do not supply duplicate-prone local IDs. Values refer to a block
argument or earlier result by local ordinal. Global definitions and source
files are referenced by CID.

The verifier resolves the exact dialect closure and checks:

- unique dialect, type, operation, and attribute names and identities;
- exact operand, result, attribute, region, and terminator constraints;
- local scope, dominance, successor arguments, and type agreement;
- source byte ranges and linked attribute blocks;
- fixed byte, nesting, object-count, and rewrite limits; and
- full target legality, where both illegal and unknown operations fail.

## Portable rewriting

Each pass links an exact rewrite set. Its patterns match operation-definition
CIDs, test canonical equality or inequality guards, construct ordered
replacement operations, copy or supply attributes, and export replacement
values for later source uses. Pattern order has no meaning: zero matches fail
as missing and multiple matches fail as ambiguous.

The default engine interprets those objects directly under the pipeline's
rewrite budget. The retained native Go order pass is optional; tests require it
to produce the same terminal module, source map, and machine image as the
portable engine. Their receipts name their distinct compiler artifacts. Native
registration therefore accelerates an existing content-addressed contract
rather than supplying otherwise-missing semantics.

## Detached lowering

`Lower` accepts input, pipeline, conversion-target, and compiler artifact CIDs.
It writes only to an overlay and returns a `LoweringResult`. The result separates
new Grid IR provenance blocks, their required dependencies, and the existing
detached machine `AssemblyResult`.

`Materialize` reconstructs exactly the reported IR and machine closures,
including every pass, rewrite set, and pattern, in an isolated store. Missing,
extra, overlapping, reordered, corrupt, or unreachable members are rejected
before immutable output blocks are published. An unrelated block already
present in the destination cannot hide an omitted dependency.

## Demonstration dialect

`Bootstrap` installs a pure `order-v0` demonstration:

~~~text
line-total(quantity=2, unit-price=15) -> amount
line-total(quantity=3, unit-price=4)  -> amount
total(first, second)                 -> amount
yield(total)
~~~

Three portable patterns expand this into terminal constants, multiplication,
addition, and yield operations. The v1 emitter uses a private call frame and
stable local names to carry SSA results without application-visible global
state. Running the emitted program halts with one `int64(42)` value.

Source-map entries retain every one-to-many operation rewrite and map emitted
instruction CIDs back to terminal and input operations. Compiler-generated
entry, control-transfer, and halt framing is marked synthetic.

## Deliberate v0 limits

- Portable patterns rewrite one operation at a time. They cannot yet create
  regions, successors, block arguments, or multi-operation matches.
- Guards support exact attribute equality and inequality; there is no portable
  arithmetic, constraint solver, or general rewrite-side computation yet.
- A native implementation may be registered for an exact pass CID, but the
  current experiment establishes equivalence through tests rather than a
  portable proof object.
- There is no surface DSL parser, LLM call, optimizer, effect operation,
  capability model, CLI, or CAR packaging in this experiment.
- The generic IR can represent nested regions and multiple blocks, but the
  first order pass and v1 emitter accept one argument-free root block ending in
  one yield.
- A later profile may chunk large modules into Merkle regions. Changing that
  identity boundary requires a new profile and cannot silently alter v0.
