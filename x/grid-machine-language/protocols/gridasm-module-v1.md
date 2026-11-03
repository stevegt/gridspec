# Gridasm module v1

This protocol identifies a reusable gridasm source module. The source is an
immutable raw block beginning with `#!gridasm/module-v1`. A module descriptor
is `grid([pCID, source, name, imports, exports])`, where:

1. `source` is the raw source CID;
2. `name` is the declared module name;
3. `imports` is an array in source order of `[alias, kind, target]`, where
   `kind` is `module` or `primitive` and `target` is a CID; and
4. `exports` is an array of unique function names in source order.

The source contains one `.module`, zero or more `.import` and `.export`
directives, and one or more `.func` bodies. Names are unique. Every export
names a declared function. Every import is used. Function instructions use
typed gridasm values or `ref(name)` operands. Labels and calls are resolved by
the deterministic linker; unresolved or multiply defined symbols are errors.

`.import name = primitive` deterministically selects the grid-primitive-v1 ABI
CID. `.import name = module cid("...")` selects an exact module descriptor.
The explicit `.import name = primitive cid("...")` spelling is also accepted
and must name that same ABI CID when the closure is linked.

The descriptor commits to the exact source bytes. Loading it requires parsing
the source again and reproducing the descriptor metadata exactly.
