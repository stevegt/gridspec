# Grid node artifact v2

A version 2 complete-node artifact is
`grid([pCID, plan, program, isa, subject, implementation, libgrid, compiler,
backend, target, primitive-abi, toolchain, source-bundle, source-map,
executable-bundle, conformance])`.

The artifact describes one autonomous role or service node. `compiler` is an
exact compiler-component file bundle, not merely a compiler name. Source and
executable fields are complete file bundles. A browser, WebAssembly, or device
node may therefore contain more than one generated file while still having
one declared entry path.

Every project-owned deployment file is generated and included. A node may use
the external platform named by its target and primitive ABI, but it cannot
depend on a separately installed Grid daemon or mutable repository package.
The artifact changes whenever any named dependency changes.
