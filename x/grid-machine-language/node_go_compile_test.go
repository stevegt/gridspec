package gridmachine

import (
	"bytes"
	"context"
	"testing"
)

func TestCompileGoNodeFromGridasm(t *testing.T) {
	ctx := context.Background()
	fixture := prepareGeneratedWorkflowFixture(t, ctx, false)
	sources, err := BootstrapLibgridSources(ctx, fixture.source)
	if err != nil {
		t.Fatal(err)
	}
	request := NodeGoBuildRequest{
		Program: fixture.workflow.Image.Descriptor, ISA: fixture.workflow.Builtins.ISA,
		Subject:        fixture.workflow.Roles["accounting"].CID,
		Implementation: fixture.artifacts["accounting"], Libgrid: sources.Node.CID,
		Mode: NodeBuildRole,
	}
	first, err := CompileGoNode(ctx, fixture.source, request)
	if err != nil {
		t.Fatal(err)
	}
	second, err := CompileGoNode(ctx, fixture.source, request)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("same Go node build changed identities\nfirst: %#v\nsecond: %#v", first, second)
	}
	artifact, err := LoadNodeArtifact(ctx, fixture.source, first.Artifact)
	if err != nil {
		t.Fatal(err)
	}
	if !artifact.Implementation.Equals(fixture.artifacts["accounting"]) {
		t.Fatalf("node implementation = %s", artifact.Implementation)
	}
	entries, err := LoadNodeSourceMap(ctx, fixture.source, first.SourceMap)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 23 {
		t.Fatalf("generated function map has %d entries, want 23", len(entries))
	}
	source, err := fixture.source.Get(ctx, first.Source)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(source, []byte("AgentDaemon")) || !bytes.Contains(source, []byte(sources.Node.CID.String())) {
		t.Fatal("generated autonomous node contains a hand-written daemon or omits libgrid identity")
	}
}

func TestRenderGoServiceNodeUsesGridasmRules(t *testing.T) {
	ctx := context.Background()
	fixture := prepareGeneratedWorkflowFixture(t, ctx, false)
	sources, err := BootstrapLibgridSources(ctx, fixture.source)
	if err != nil {
		t.Fatal(err)
	}
	service := sources.Services["service.carrier-b"]
	behavior, err := CompileServiceBehavior(service)
	if err != nil {
		t.Fatal(err)
	}
	source, err := renderGoNode(NodeGoBuildRequest{
		Program: fixture.workflow.Image.Descriptor, ISA: fixture.workflow.Builtins.ISA,
		Subject: fixture.agentKeys["carrier-b"], Implementation: service.CID,
		Libgrid: sources.Node.CID, Mode: NodeBuildService,
	}, behavior)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(source, []byte("carrier-b-deliver")) || !bytes.Contains(source, []byte("unknown")) {
		t.Fatal("generated service source omits behavior declared by gridasm")
	}
	if _, err := mapGoNodeSource(source, sources.Node, service, NodeBuildService); err != nil {
		t.Fatal(err)
	}
}
