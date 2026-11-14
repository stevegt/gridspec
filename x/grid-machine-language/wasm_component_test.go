package gridmachine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/promisegrid/gridspec/gridwire"
)

// TestTargetStepV1WITComponent packages one generated core application with
// the byte-only WIT view and executes the resulting Component. This proves the
// optional adapter preserves exact request and response bytes; it does not
// make the Component, WIT resources, or engine handles durable authority.
func TestTargetStepV1WITComponent(t *testing.T) {
	image := os.Getenv("GRID_COMPONENT_TOOLS_IMAGE")
	if image == "" {
		t.Skip("set GRID_COMPONENT_TOOLS_IMAGE to package and execute the target-step-v1 Component")
	}
	fixture := buildTargetStepV1Fixture(t)
	componentDirectory := filepath.Join(fixture.root, "component")
	corePath := filepath.Join(componentDirectory, "application.core.wasm")
	componentPath := filepath.Join(componentDirectory, "application.component.wasm")
	module, err := readExact(context.Background(), fixture.store, fixture.application.Module)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeTargetStepV1ComponentFile(corePath, module); err != nil {
		t.Fatal(err)
	}
	repository, err := findGoModuleRoot()
	if err != nil {
		t.Fatal(err)
	}
	runTargetStepV1ComponentTool(t, image, repository, fixture.root, "wasm-tools",
		"component", "embed", "/src/x/grid-machine-language/generated/target-step-v1.wit",
		"--world", "target-step-v1-adapter", "/fixture/component/application.core.wasm",
		"-o", "/fixture/component/application.embedded.wasm")
	runTargetStepV1ComponentTool(t, image, repository, fixture.root, "wasm-tools",
		"component", "new", "/fixture/component/application.embedded.wasm",
		"-o", "/fixture/component/application.component.wasm")
	runTargetStepV1ComponentTool(t, image, repository, fixture.root, "wasm-tools",
		"validate", "/fixture/component/application.component.wasm")

	invocation := "run(" + targetStepV1WaveBytes(fixture.applicationRequest) + ")"
	output := runTargetStepV1ComponentTool(t, image, repository, fixture.root, "wasmtime",
		"run", "--invoke", invocation, "/fixture/component/application.component.wasm")
	want := "ok(" + targetStepV1WaveBytes(fixture.applicationResult) + ")"
	if strings.TrimSpace(output) != want {
		t.Fatalf("Component result = %q, want %q", strings.TrimSpace(output), want)
	}

	component, err := os.ReadFile(componentPath)
	if err != nil {
		t.Fatal(err)
	}
	componentCID, err := putTargetStepV1Raw(context.Background(), fixture.store, component)
	if err != nil {
		t.Fatal(err)
	}
	requestCID, err := gridwire.GridCID(fixture.applicationRequest)
	if err != nil {
		t.Fatal(err)
	}
	resultCID, err := gridwire.GridCID(fixture.applicationResult)
	if err != nil {
		t.Fatal(err)
	}
	report := struct {
		Format     string `json:"format"`
		CoreModule string `json:"core_module"`
		Component  string `json:"component"`
		Request    string `json:"request"`
		Result     string `json:"result"`
		WasmTools  string `json:"wasm_tools"`
		Wasmtime   string `json:"wasmtime"`
		Authority  string `json:"authority"`
	}{
		Format: "target-step-v1-component-evidence/v1", CoreModule: fixture.application.Module.String(),
		Component: componentCID.String(), Request: requestCID.String(), Result: resultCID.String(),
		WasmTools: strings.TrimSpace(runTargetStepV1ComponentTool(t, image, repository, fixture.root, "wasm-tools", "--version")),
		Wasmtime:  strings.TrimSpace(runTargetStepV1ComponentTool(t, image, repository, fixture.root, "wasmtime", "--version")),
		Authority: "derived byte-only view; core module and Grid messages remain authoritative",
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	if err := writeTargetStepV1ComponentFile(filepath.Join(componentDirectory, "component.json"), data); err != nil {
		t.Fatal(err)
	}
}

// runTargetStepV1ComponentTool gives the pinned tools no network and only one
// writable retained fixture mount. The repository is present solely so
// wasm-tools can read the generated WIT declaration.
func runTargetStepV1ComponentTool(
	t *testing.T,
	image string,
	repository string,
	fixture string,
	entrypoint string,
	arguments ...string,
) string {
	t.Helper()
	dockerArguments := []string{
		"run", "--rm", "--network", "none", "--read-only", "--tmpfs", "/tmp",
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()), "--env", "HOME=/tmp",
		"--mount", "type=bind,src=" + fixture + ",dst=/fixture",
		"--mount", "type=bind,src=" + repository + ",dst=/src,readonly",
		"--entrypoint", entrypoint, image,
	}
	dockerArguments = append(dockerArguments, arguments...)
	command := exec.Command("docker", dockerArguments...)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("run %s Component tool: %v\n%s", entrypoint, err, output)
	}
	return string(output)
}

// targetStepV1WaveBytes renders the Component CLI's deterministic list<u8>
// notation without interpreting the canonical Grid-CBOR message.
func targetStepV1WaveBytes(data []byte) string {
	var result strings.Builder
	result.WriteByte('[')
	for index, value := range data {
		if index > 0 {
			result.WriteString(", ")
		}
		result.WriteString(strconv.Itoa(int(value)))
	}
	result.WriteByte(']')
	return result.String()
}

// writeTargetStepV1ComponentFile is append-only for retained evidence. A
// repeated deterministic test may reuse identical bytes but cannot replace a
// prior module, Component, or report with different content.
func writeTargetStepV1ComponentFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	existing, err := os.ReadFile(path)
	if err == nil {
		if !bytes.Equal(existing, data) {
			return fmt.Errorf("refusing to overwrite different retained Component file %s", path)
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return errors.Join(err, file.Close())
	}
	return errors.Join(file.Sync(), file.Close())
}
