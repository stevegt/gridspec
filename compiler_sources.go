package gridspec

import "embed"

// NodeCompilerSources is the exact project-owned Go source closure available
// to the whole-node compiler. Keeping the embed at the module root lets the
// compiler copy a complete, immutable module without reading the ambient
// checkout during a node build.
//
// The compiler filters tests and unrelated commands before constructing its
// content-addressed compiler and source bundles. Assets referenced by
// go:embed directives in the retained Grid machine package are included here
// so a detached bundle can be built in an otherwise empty directory.
//
//go:embed go.mod go.sum cas/*.go gridwire/*.go
//go:embed x/grid-machine-language/*.go x/grid-machine-language/targetwire/*.go
//go:embed x/grid-machine-language/protocols/*.md
//go:embed x/grid-machine-language/generated/*.wit
//go:embed x/grid-machine-language/libgrid/*.gridasm
//go:embed x/grid-machine-language/testdata/*.json x/grid-machine-language/testdata/*.gridasm
//go:embed x/grid-machine-language/target_launchers/* x/grid-machine-language/node_templates/*
//go:embed x/grid-machine-language/grid-assembler-v1.gridasm
var NodeCompilerSources embed.FS
