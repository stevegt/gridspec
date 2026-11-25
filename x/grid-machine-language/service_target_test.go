package gridmachine

import (
	"bytes"
	"context"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/gridwire"
)

func TestServiceTargetArtifactRoundTripAndGoExecution(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	sources, err := BootstrapLibgridSources(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := BootstrapTargets(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	module := sources.Services["service.inspection"]
	build, err := CompileServiceTarget(ctx, store, ServiceTargetBuildRequest{
		Module: module.CID, Backend: targets.GoSource, Target: targets.GoPortable,
	})
	if err != nil {
		t.Fatal(err)
	}
	artifact, err := LoadServiceTargetArtifact(ctx, store, build.Artifact)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := LoadServiceTargetBuildReceipt(ctx, store, build.Receipt)
	if err != nil || !receipt.Artifact.Equals(artifact.CID) || !artifact.Module.Equals(module.CID) {
		t.Fatalf("service artifact or receipt differs: %#v %#v %v", artifact, receipt, err)
	}
	source, err := readExact(ctx, store, build.Source)
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := ExtractBuildInputs(source)
	if err != nil {
		t.Fatal(err)
	}
	wantSources := uniqueSortedCIDs([]cid.Cid{module.CID, module.Source, targets.GoSource, targets.GoPortable})
	protocols, err := ServiceTargetProtocolCIDs()
	if err != nil {
		t.Fatal(err)
	}
	if len(inputs.Steps) != 1 || !inputs.Steps[0].Compiler.Equals(protocols.Compiler) ||
		!equalCIDs(inputs.Steps[0].Sources, wantSources) {
		t.Fatalf("embedded service build inputs = %#v, want sources %#v and compiler %s", inputs, wantSources, protocols.Compiler)
	}
	marker := bytes.LastIndex(source, []byte("// "+buildInputsMarker))
	if marker < 0 {
		t.Fatal("generated service source omits its trailing build-input comment")
	}
	legacySource := bytes.Clone(source[:marker])
	legacySourceCID, err := gridwire.RawCID(legacySource)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, legacySourceCID, legacySource); err != nil {
		t.Fatal(err)
	}
	legacyArtifact := artifact
	legacyArtifact.CID = cid.Undef
	legacyArtifact.Source = legacySourceCID
	legacyArtifact, err = putServiceTargetArtifact(ctx, store, legacyArtifact)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadServiceTargetArtifact(ctx, store, legacyArtifact.CID); err != nil {
		t.Fatalf("legacy service target no longer loads: %v", err)
	}
	target, err := BuildServiceTarget(ctx, store, artifact.CID, ServiceTargetOptions{Directory: t.TempDir(), Go: "go"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := target.Evaluate(ctx, "inspect", 0)
	if err != nil || first.Status != SideEffectFailed || first.Payload.Kind != ValueNull {
		t.Fatalf("first inspection = %#v, %v", first, err)
	}
	second, err := target.Evaluate(ctx, "inspect", 1)
	if err != nil || second.Status != SideEffectSuccess || second.Payload.Kind != ValueNull {
		t.Fatalf("second inspection = %#v, %v", second, err)
	}
}

func TestServiceTargetBackendsDeriveDifferentSources(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	sources, err := BootstrapLibgridSources(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := BootstrapTargets(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	module := sources.Services["service.carrier-b"]
	requests := []ServiceTargetBuildRequest{
		{Module: module.CID, Backend: targets.GoSource, Target: targets.GoPortable},
		{Module: module.CID, Backend: targets.FreestandingC, Target: targets.NativeC11},
		{Module: module.CID, Backend: targets.FreestandingC, Target: targets.WASM32},
		{Module: module.CID, Backend: targets.RustSource, Target: targets.NativeRust},
		{Module: module.CID, Backend: targets.WAT, Target: targets.WASM32},
	}
	sourcesSeen := make(map[string]bool)
	artifactsSeen := make(map[string]bool)
	for _, request := range requests {
		build, err := CompileServiceTarget(ctx, store, request)
		if err != nil {
			t.Fatal(err)
		}
		if artifactsSeen[build.Artifact.KeyString()] {
			t.Fatalf("target reused artifact %s", build.Artifact)
		}
		artifactsSeen[build.Artifact.KeyString()] = true
		sourcesSeen[build.Source.KeyString()] = true
	}
	if len(sourcesSeen) != 5 {
		t.Fatalf("each backend and target selection produced %d distinct sources, want 5", len(sourcesSeen))
	}
}
