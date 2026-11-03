package gridmachine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ipfs/go-cid"
)

// TargetExportOptions names an append-only human-readable export location.
// RoleName and TargetName are path labels, not semantic identities.
type TargetExportOptions struct {
	Directory  string
	RoleName   string
	TargetName string
}

// TargetExport reports one retained source and metadata directory.
type TargetExport struct {
	Build      TargetBuildResult
	Directory  string
	SourcePath string
}

type targetExportRecord struct {
	Format       string   `json:"format"`
	Program      string   `json:"program"`
	ISA          string   `json:"isa"`
	Role         string   `json:"role"`
	RoleName     string   `json:"role_name"`
	Compiler     string   `json:"compiler"`
	Backend      string   `json:"backend"`
	Target       string   `json:"target"`
	TargetName   string   `json:"target_name"`
	Artifact     string   `json:"artifact"`
	Receipt      string   `json:"receipt"`
	Source       string   `json:"source"`
	SourceFile   string   `json:"source_file"`
	SourceMap    string   `json:"source_map"`
	Conformance  string   `json:"conformance"`
	AcceptedPCs  []string `json:"accepted_program_counters"`
	RequiredCIDs []string `json:"required_cids"`
}

type targetExportSourceMapEntry struct {
	PC         string `json:"program_counter"`
	Opcode     string `json:"opcode"`
	Executable string `json:"opcode_executable"`
}

// ExportRoleArtifact compiles, validates, materializes, and retains one role
// artifact. Published exports are append-only: an existing receipt directory
// is verified byte for byte and is never overwritten or removed.
func ExportRoleArtifact(ctx context.Context, store Store, request TargetBuildRequest, options TargetExportOptions) (TargetExport, error) {
	if store == nil || options.Directory == "" || !validExportLabel(options.RoleName) || !validExportLabel(options.TargetName) {
		return TargetExport{}, fmt.Errorf("store, output directory, role name, and target name are required")
	}
	build, err := CompileRoleArtifact(ctx, store, request)
	if err != nil {
		return TargetExport{}, err
	}
	if err := build.Materialize(ctx, store); err != nil {
		return TargetExport{}, err
	}
	artifact, err := LoadTargetArtifact(ctx, store, build.Artifact)
	if err != nil {
		return TargetExport{}, err
	}
	receipt, err := LoadTargetBuildReceipt(ctx, store, build.Receipt)
	if err != nil {
		return TargetExport{}, err
	}
	builtins, err := TargetCIDs()
	if err != nil {
		return TargetExport{}, err
	}
	_, _, sourceMap, err := loadTargetSourceMap(ctx, store, builtins.Protocols, build.SourceMap)
	if err != nil {
		return TargetExport{}, err
	}
	source, err := readExact(ctx, store, build.Source)
	if err != nil {
		return TargetExport{}, err
	}
	extension, err := targetSourceExtension(builtins, artifact.Backend)
	if err != nil {
		return TargetExport{}, err
	}
	sourceFile := options.RoleName + extension
	exportDirectory := filepath.Join(
		options.Directory, options.RoleName, options.TargetName, build.Receipt.String(),
	)
	accepted := make([]string, len(artifact.AcceptedPCs))
	for index, value := range artifact.AcceptedPCs {
		accepted[index] = value.String()
	}
	required := make([]string, len(build.Required))
	for index, value := range build.Required {
		required[index] = value.String()
	}
	record := targetExportRecord{
		Format: "grid-target-export/v0", Program: artifact.Program.String(), ISA: artifact.ISA.String(),
		Role: artifact.Role.String(), RoleName: options.RoleName, Compiler: receipt.Compiler.String(),
		Backend: artifact.Backend.String(), Target: artifact.Target.String(), TargetName: options.TargetName,
		Artifact: artifact.CID.String(), Receipt: receipt.CID.String(), Source: artifact.Source.String(),
		SourceFile: sourceFile, SourceMap: artifact.SourceMap.String(), Conformance: receipt.Conformance.String(),
		AcceptedPCs: accepted, RequiredCIDs: required,
	}
	recordBytes, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return TargetExport{}, err
	}
	recordBytes = append(recordBytes, '\n')
	humanMap := make([]targetExportSourceMapEntry, len(sourceMap))
	for index, entry := range sourceMap {
		humanMap[index] = targetExportSourceMapEntry{
			PC: entry.PC.String(), Opcode: entry.Opcode.String(), Executable: entry.Executable.String(),
		}
	}
	mapBytes, err := json.MarshalIndent(humanMap, "", "  ")
	if err != nil {
		return TargetExport{}, err
	}
	mapBytes = append(mapBytes, '\n')
	artifactBytes, err := readExact(ctx, store, build.Artifact)
	if err != nil {
		return TargetExport{}, err
	}
	sourceMapBytes, err := readExact(ctx, store, build.SourceMap)
	if err != nil {
		return TargetExport{}, err
	}
	receiptBytes, err := readExact(ctx, store, build.Receipt)
	if err != nil {
		return TargetExport{}, err
	}
	readme := []byte(fmt.Sprintf(
		"# Retained Grid target\n\n"+
			"This directory contains generated code for role %q and target %q.\n\n"+
			"- Program: %s\n- ISA: %s\n- Role: %s\n- Artifact: %s\n- Build receipt: %s\n\n"+
			"The receipt CID names this immutable export version. Do not delete or replace\n"+
			"generated code without repository-owner approval. Re-exporting the same\n"+
			"receipt verifies these files and never overwrites them.\n",
		options.RoleName, options.TargetName, artifact.Program, artifact.ISA, artifact.Role, artifact.CID, receipt.CID,
	))
	files := map[string][]byte{
		sourceFile: source, "build.json": recordBytes, "source-map.json": mapBytes,
		"artifact.cbor": artifactBytes, "source-map.cbor": sourceMapBytes,
		"build-receipt.cbor": receiptBytes, "README.md": readme,
	}
	if err := retainTargetExport(exportDirectory, files); err != nil {
		return TargetExport{}, err
	}
	return TargetExport{
		Build: build, Directory: exportDirectory, SourcePath: filepath.Join(exportDirectory, sourceFile),
	}, nil
}

func targetSourceExtension(builtins TargetBuiltins, backend cid.Cid) (string, error) {
	switch {
	case backend.Equals(builtins.BrowserJS):
		return ".mjs", nil
	case backend.Equals(builtins.FreestandingC):
		return ".c", nil
	case backend.Equals(builtins.GoSource):
		return ".go", nil
	case backend.Equals(builtins.RustSource):
		return ".rs", nil
	default:
		return "", fmt.Errorf("unsupported exported target backend")
	}
}

func validExportLabel(value string) bool {
	if value == "" || value == "." || value == ".." {
		return false
	}
	for _, character := range value {
		if (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') || character == '-' {
			continue
		}
		return false
	}
	return true
}

func retainTargetExport(directory string, files map[string][]byte) error {
	if info, err := os.Stat(directory); err == nil {
		if !info.IsDir() {
			return fmt.Errorf("retained target path is not a directory: %s", directory)
		}
		return verifyRetainedTargetExport(directory, files)
	} else if !os.IsNotExist(err) {
		return err
	}
	parent := filepath.Dir(directory)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(parent, ".grid-target-export-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if filepath.Base(name) != name || strings.Contains(name, string(filepath.Separator)) {
			return fmt.Errorf("invalid export filename %q", name)
		}
		path := filepath.Join(staging, name)
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		if _, err := file.Write(files[name]); err != nil {
			_ = file.Close()
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
	}
	if err := os.Rename(staging, directory); err != nil {
		if info, statErr := os.Stat(directory); statErr == nil && info.IsDir() {
			return verifyRetainedTargetExport(directory, files)
		}
		return err
	}
	return nil
}

func verifyRetainedTargetExport(directory string, files map[string][]byte) error {
	for name, expected := range files {
		actual, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil {
			return fmt.Errorf("retained target export %s is incomplete: %w", directory, err)
		}
		if !bytes.Equal(actual, expected) {
			return fmt.Errorf("refusing to overwrite retained generated file %s", filepath.Join(directory, name))
		}
	}
	return nil
}
