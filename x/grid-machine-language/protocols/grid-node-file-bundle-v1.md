# Grid node file bundle v1

A file bundle is `grid([pCID, kind, entry, files])`. `kind` is `compiler`,
`source`, or `executable`; `entry` is the relative entry path; and each file is
`[path, mode, content]`, where `content` is a raw block CID.

Paths are clean, relative slash-separated paths. They cannot be empty,
absolute, contain `.` or `..` components, or repeat. Files are sorted by path.
Modes contain only ordinary permission bits. Every content block must be
present before the bundle is accepted.

A source bundle contains every project-owned source file needed to build the
node. An executable bundle contains every project-owned file needed to launch
it. Neither kind implies that hardware, an operating system, a browser, a
WebAssembly engine, or a declared standard library is included.
