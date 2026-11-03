package gridmachine

import (
	"context"
	"fmt"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/gridwire"
)

func TestNodeArtifactAndReceiptRoundTrip(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	protocols, err := BootstrapNodeProtocols(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	module, err := PutGridModuleSource(ctx, store, []byte(fmt.Sprintf(`#!gridasm/module-v1
.module libgrid
.import block-get = primitive cid(%q)
.export run
.func run
 block-get
 return
.end
`, protocols.Primitive.String())))
	if err != nil {
		t.Fatal(err)
	}
	putRaw := func(text string) cid.Cid {
		t.Helper()
		data := []byte(text)
		blockCID, err := gridwire.RawCID(data)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Put(ctx, blockCID, data); err != nil {
			t.Fatal(err)
		}
		return blockCID
	}
	sourceMap, err := PutNodeSourceMap(ctx, store, []NodeSourceMapEntry{
		{Generated: "grid_run", Class: NodeSourceGridasm, Source: module.Source, Function: "run", StartLine: 4, EndLine: 7},
		{Generated: "main", Class: NodeSourceScaffold},
		{Generated: "store_get", Class: NodeSourcePrimitive},
	})
	if err != nil {
		t.Fatal(err)
	}
	artifact, err := PutNodeArtifact(ctx, store, NodeArtifact{
		Program: putRaw("program"), ISA: putRaw("isa"), Subject: putRaw("subject"),
		Implementation: putRaw("implementation"), Libgrid: module.CID,
		Compiler: protocols.Compiler, Backend: putRaw("backend"), Target: putRaw("target"),
		PrimitiveABI: protocols.Primitive, Source: putRaw("generated source"), SourceMap: sourceMap,
		Executable: putRaw("executable"), Conformance: putRaw("conformance"),
	})
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadNodeArtifact(ctx, store, artifact.CID)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Libgrid.Equals(module.CID) || !loaded.SourceMap.Equals(sourceMap) {
		t.Fatalf("loaded artifact = %#v", loaded)
	}
	receipt, err := PutNodeBuildReceipt(ctx, store, NodeBuildReceipt{Artifact: artifact.CID})
	if err != nil {
		t.Fatal(err)
	}
	loadedReceipt, err := LoadNodeBuildReceipt(ctx, store, receipt.CID)
	if err != nil {
		t.Fatal(err)
	}
	if !loadedReceipt.Artifact.Equals(artifact.CID) || !loadedReceipt.Executable.Equals(artifact.Executable) {
		t.Fatalf("loaded receipt = %#v", loadedReceipt)
	}
}

func TestNodeSourceMapRejectsSemanticScaffoldClaim(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	if _, err := PutNodeSourceMap(ctx, store, []NodeSourceMapEntry{{
		Generated: "hidden_retry", Class: NodeSourceScaffold, Function: "retry", StartLine: 1, EndLine: 1,
	}}); err == nil {
		t.Fatal("scaffold entry claiming gridasm source was accepted")
	}
}
