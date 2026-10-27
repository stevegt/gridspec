package layoutcheck

import (
	"bytes"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestTrackedPathsAndImportsExcludeInternal(t *testing.T) {
	t.Parallel()

	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate layout test")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(filename), ".."))
	command := exec.Command("git", "-C", root, "ls-files", "-z")
	output, err := command.Output()
	if err != nil {
		t.Fatalf("list tracked files: %v", err)
	}

	for _, rawPath := range bytes.Split(output, []byte{0}) {
		if len(rawPath) == 0 {
			continue
		}
		path := filepath.ToSlash(string(rawPath))
		if hasInternalComponent(path) {
			t.Errorf("tracked path uses prohibited internal component: %s", path)
		}
		if !strings.HasSuffix(path, ".go") {
			continue
		}

		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			t.Errorf("read tracked Go source %s: %v", path, err)
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, data, parser.ImportsOnly)
		if err != nil {
			t.Errorf("parse tracked Go source %s: %v", path, err)
			continue
		}
		for _, spec := range file.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Errorf("decode import in %s: %v", path, err)
				continue
			}
			if hasInternalComponent(importPath) {
				t.Errorf("Go import uses prohibited internal component: %s imports %s", path, importPath)
			}
		}
	}
}

func hasInternalComponent(path string) bool {
	for _, component := range strings.Split(filepath.ToSlash(path), "/") {
		if component == "internal" {
			return true
		}
	}
	return false
}

func TestInternalComponentRecognition(t *testing.T) {
	t.Parallel()

	tests := map[string]bool{
		"internal/package.go":               true,
		"package/internal/file.go":          true,
		"example.com/module/internal/api":   true,
		"package/check-no-internal/main.go": false,
		"package/internalized/file.go":      false,
	}
	for path, want := range tests {
		if got := hasInternalComponent(path); got != want {
			t.Errorf("hasInternalComponent(%q) = %t, want %t", path, got, want)
		}
	}
}
