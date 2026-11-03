package gridmachine

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/promisegrid/gridspec/cas"
)

func TestGridModuleRoundTripAndClosure(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	protocols, err := BootstrapNodeProtocols(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	codecSource := []byte(`#!gridasm/module-v1
.module codec
.export decode
.func decode
    return
.end
`)
	codec, err := PutGridModuleSource(ctx, store, codecSource)
	if err != nil {
		t.Fatal(err)
	}
	rootSource := []byte(fmt.Sprintf(`#!gridasm/module-v1
.module libgrid
.import codec = module cid(%q)
.import block-get = primitive cid(%q)
.export run
.func run
    call ref(codec.decode)
    block-get
    return
.end
`, codec.CID.String(), protocols.Primitive.String()))
	root, err := PutGridModuleSource(ctx, store, rootSource)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadGridModule(ctx, store, root.CID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Name != "libgrid" || len(loaded.Imports) != 2 || len(loaded.Functions) != 1 {
		t.Fatalf("loaded module = %#v", loaded)
	}
	closure, err := LoadGridModuleClosure(ctx, store, root.CID)
	if err != nil {
		t.Fatal(err)
	}
	if len(closure) != 2 {
		t.Fatalf("closure length = %d, want 2", len(closure))
	}
	again, err := PutGridModuleSource(ctx, store, rootSource)
	if err != nil {
		t.Fatal(err)
	}
	if !again.CID.Equals(root.CID) || !again.Source.Equals(root.Source) {
		t.Fatalf("module build is not deterministic: %#v != %#v", again, root)
	}
}

func TestGridModuleRejectsInvalidSource(t *testing.T) {
	protocols, err := NodeProtocolCIDs()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		source string
		code   string
	}{
		{name: "duplicate function", code: "duplicate-function", source: `#!gridasm/module-v1
.module bad
.export run
.func run
 return
.end
.func run
 return
.end
`},
		{name: "unused import", code: "unused-import", source: fmt.Sprintf(`#!gridasm/module-v1
.module bad
.import block-get = primitive cid(%q)
.export run
.func run
 return
.end
`, protocols.Primitive.String())},
		{name: "unknown call", code: "unknown-function", source: `#!gridasm/module-v1
.module bad
.export run
.func run
 call ref(absent)
.end
`},
		{name: "unknown export", code: "unknown-export", source: `#!gridasm/module-v1
.module bad
.export absent
.func run
 return
.end
`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := ParseGridModule([]byte(test.source))
			if err == nil || !strings.Contains(err.Error(), test.code) {
				t.Fatalf("error = %v, want %s", err, test.code)
			}
		})
	}
}

func TestGridModuleClosureRejectsUnexportedCall(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	child, err := PutGridModuleSource(ctx, store, []byte(`#!gridasm/module-v1
.module child
.export public
.func public
 return
.end
.func private
 return
.end
`))
	if err != nil {
		t.Fatal(err)
	}
	root, err := PutGridModuleSource(ctx, store, []byte(fmt.Sprintf(`#!gridasm/module-v1
.module root
.import child = module cid(%q)
.export run
.func run
 call ref(child.private)
.end
`, child.CID.String())))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadGridModuleClosure(ctx, store, root.CID); err == nil || !strings.Contains(err.Error(), "unknown-export") {
		t.Fatalf("closure error = %v, want unknown-export", err)
	}
}
