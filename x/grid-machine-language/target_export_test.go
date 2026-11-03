package gridmachine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/promisegrid/gridspec/cas"
)

func TestExportRoleArtifactRetainsGeneratedCode(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := TargetCIDs()
	if err != nil {
		t.Fatal(err)
	}
	request := TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles["accounting"].CID,
		Backend: targets.GoSource, Target: targets.GoPortable,
	}
	root := t.TempDir()
	options := TargetExportOptions{Directory: root, RoleName: "accounting", TargetName: "go"}
	first, err := ExportRoleArtifact(ctx, store, request, options)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(first.SourcePath) != ".go" {
		t.Fatalf("source path = %q", first.SourcePath)
	}
	source, err := os.ReadFile(first.SourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "package gridrole") {
		t.Fatal("exported source is not a Go role")
	}
	buildJSON, err := os.ReadFile(filepath.Join(first.Directory, "build.json"))
	if err != nil {
		t.Fatal(err)
	}
	var record targetExportRecord
	if err := json.Unmarshal(buildJSON, &record); err != nil {
		t.Fatal(err)
	}
	if record.Receipt != first.Build.Receipt.String() || record.Source != first.Build.Source.String() ||
		record.RoleName != "accounting" || record.TargetName != "go" {
		t.Fatalf("export record = %#v", record)
	}

	extraPath := filepath.Join(first.Directory, "owner-note.txt")
	if err := os.WriteFile(extraPath, []byte("retain me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := ExportRoleArtifact(ctx, store, request, options)
	if err != nil {
		t.Fatal(err)
	}
	if second.Directory != first.Directory || second.SourcePath != first.SourcePath {
		t.Fatalf("repeat export moved: first=%#v second=%#v", first, second)
	}
	if contents, err := os.ReadFile(extraPath); err != nil || string(contents) != "retain me\n" {
		t.Fatalf("repeat export did not preserve owner file: contents=%q err=%v", contents, err)
	}

	tampered := append(append([]byte(nil), source...), []byte("// owner edit\n")...)
	if err := os.WriteFile(first.SourcePath, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ExportRoleArtifact(ctx, store, request, options); err == nil ||
		!strings.Contains(err.Error(), "refusing to overwrite retained generated file") {
		t.Fatalf("changed retained source error = %v", err)
	}
	contents, err := os.ReadFile(first.SourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != string(tampered) {
		t.Fatal("exporter replaced changed retained source")
	}
}

func TestExportRustRoleArtifact(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := TargetCIDs()
	if err != nil {
		t.Fatal(err)
	}
	exported, err := ExportRoleArtifact(ctx, store, TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles["carrier-a"].CID,
		Backend: targets.RustSource, Target: targets.NativeRust,
	}, TargetExportOptions{Directory: t.TempDir(), RoleName: "carrier-a", TargetName: "rust"})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(exported.SourcePath) != ".rs" {
		t.Fatalf("Rust source path = %q", exported.SourcePath)
	}
	source, err := os.ReadFile(exported.SourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "pub fn reduce_with_limits") {
		t.Fatal("exported source is not a Rust role reducer")
	}
}

func TestExportRoleArtifactRejectsUnsafeLabels(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := TargetCIDs()
	if err != nil {
		t.Fatal(err)
	}
	_, err = ExportRoleArtifact(ctx, store, TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles["buyer"].CID,
		Backend: targets.GoSource, Target: targets.GoPortable,
	}, TargetExportOptions{Directory: t.TempDir(), RoleName: "../buyer", TargetName: "go"})
	if err == nil {
		t.Fatal("unsafe export role label was accepted")
	}
}
