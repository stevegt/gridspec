package gridmachine

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/promisegrid/gridspec/cas"
)

func TestDirectWATRoleAndServiceModules(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := BootstrapTargets(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	roleSource, err := CompileRoleArtifact(ctx, store, TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles["manufacturer"].CID,
		Backend: targets.WAT, Target: targets.WASM32,
	})
	if err != nil {
		t.Fatal(err)
	}
	roleSourceAgain, err := CompileRoleArtifact(ctx, store, TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles["manufacturer"].CID,
		Backend: targets.WAT, Target: targets.WASM32,
	})
	if err != nil || !roleSource.Artifact.Equals(roleSourceAgain.Artifact) || !roleSource.Receipt.Equals(roleSourceAgain.Receipt) || !roleSource.Source.Equals(roleSourceAgain.Source) {
		t.Fatalf("direct WAT role compilation is not deterministic: %#v %#v %v", roleSource, roleSourceAgain, err)
	}
	if err := roleSource.Materialize(ctx, store); err != nil {
		t.Fatal(err)
	}
	roleReceipt, err := LoadTargetBuildReceipt(ctx, store, roleSource.Receipt)
	if err != nil || !roleReceipt.Compiler.Equals(targets.CompilerV2) {
		t.Fatalf("WAT role compiler receipt = %#v, %v", roleReceipt, err)
	}
	roleWAT, err := store.Get(ctx, roleSource.Source)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(roleWAT, []byte("(module\n")) || !bytes.Contains(roleWAT, []byte("grid_run_request")) ||
		bytes.Contains(roleWAT, []byte("#include")) || bytes.Contains(roleWAT, []byte("clang")) {
		t.Fatalf("role source is not direct WAT:\n%s", roleWAT)
	}

	sources, err := BootstrapLibgridSources(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	serviceModule := sources.Services["service.factory"]
	serviceSource, err := CompileServiceTarget(ctx, store, ServiceTargetBuildRequest{
		Module: serviceModule.CID, Backend: targets.WAT, Target: targets.WASM32,
	})
	if err != nil {
		t.Fatal(err)
	}
	serviceSourceAgain, err := CompileServiceTarget(ctx, store, ServiceTargetBuildRequest{
		Module: serviceModule.CID, Backend: targets.WAT, Target: targets.WASM32,
	})
	if err != nil || !serviceSource.Artifact.Equals(serviceSourceAgain.Artifact) || !serviceSource.Receipt.Equals(serviceSourceAgain.Receipt) || !serviceSource.Source.Equals(serviceSourceAgain.Source) {
		t.Fatalf("direct WAT service compilation is not deterministic: %#v %#v %v", serviceSource, serviceSourceAgain, err)
	}
	serviceWAT, err := store.Get(ctx, serviceSource.Source)
	if err != nil {
		t.Fatal(err)
	}
	serviceProtocols, err := ServiceTargetProtocolCIDs()
	if err != nil {
		t.Fatal(err)
	}
	serviceArtifact, err := LoadServiceTargetArtifact(ctx, store, serviceSource.Artifact)
	if err != nil || !serviceArtifact.Compiler.Equals(serviceProtocols.CompilerV2) {
		t.Fatalf("WAT service compiler artifact = %#v, %v", serviceArtifact, err)
	}
	if !bytes.Contains(serviceWAT, []byte("(module\n")) || !bytes.Contains(serviceWAT, []byte("grid_service")) ||
		bytes.Contains(serviceWAT, []byte("#include")) {
		t.Fatalf("service source is not direct WAT:\n%s", serviceWAT)
	}

	image := os.Getenv("GRID_WAT_ASSEMBLER_IMAGE")
	if image == "" {
		t.Skip("set GRID_WAT_ASSEMBLER_IMAGE to assemble and execute direct WAT modules")
	}
	assembler := DockerWATAssembler{Image: image}
	roleBuild, err := AssembleWASMModule(ctx, store, WASMModuleBuildRequest{
		SourceArtifact: roleSource.Artifact, SourceReceipt: roleSource.Receipt,
	}, assembler)
	if err != nil {
		t.Fatal(err)
	}
	roleBuildAgain, err := AssembleWASMModule(ctx, store, WASMModuleBuildRequest{
		SourceArtifact: roleSource.Artifact, SourceReceipt: roleSource.Receipt,
	}, assembler)
	if err != nil || !roleBuild.Artifact.Equals(roleBuildAgain.Artifact) ||
		!roleBuild.Receipt.Equals(roleBuildAgain.Receipt) || !roleBuild.Module.Equals(roleBuildAgain.Module) {
		t.Fatalf("WAT assembly is not deterministic: %#v %#v %v", roleBuild, roleBuildAgain, err)
	}
	if err := roleBuild.Materialize(ctx, store); err != nil {
		t.Fatal(err)
	}
	moduleBytes, err := readExact(ctx, store, roleBuild.Module)
	if err != nil {
		t.Fatal(err)
	}
	moduleInputs, err := ExtractBuildInputs(moduleBytes)
	if err != nil {
		t.Fatal(err)
	}
	moduleProtocols, err := WASMModuleCIDs()
	if err != nil {
		t.Fatal(err)
	}
	if len(moduleInputs.Steps) != 2 ||
		!moduleInputs.Steps[0].Compiler.Equals(targets.CompilerV2) ||
		!moduleInputs.Steps[1].Compiler.Equals(moduleProtocols.Assembler) ||
		len(moduleInputs.Steps[1].Sources) != 1 ||
		!moduleInputs.Steps[1].Sources[0].Equals(roleBuild.WATSource) {
		t.Fatalf("direct WebAssembly build inputs = %#v", moduleInputs)
	}
	if _, err := LoadWASMModuleBuildReceipt(ctx, store, roleBuild.Receipt); err != nil {
		t.Fatal(err)
	}
	reducer, err := BuildTargetReducer(ctx, store, roleBuild.Artifact, TargetLauncherOptions{
		Directory: t.TempDir(), Clang: "/missing-clang", WASMLD: "/missing-wasm-ld",
	})
	if err != nil {
		t.Fatal(err)
	}
	assertGeneratedRequestTarget(t, ctx, store, workflow, targets, reducer, "manufacturer", targets.WASM32, "manufacturer-request", "manufacturer-result")

	serviceBuild, err := AssembleWASMModule(ctx, store, WASMModuleBuildRequest{
		SourceArtifact: serviceSource.Artifact, SourceReceipt: serviceSource.Receipt,
	}, assembler)
	if err != nil {
		t.Fatal(err)
	}
	if err := serviceBuild.Materialize(ctx, store); err != nil {
		t.Fatal(err)
	}
	service, err := BuildServiceTarget(ctx, store, serviceBuild.Artifact, ServiceTargetOptions{
		Directory: t.TempDir(), Clang: "/missing-clang", WASMLD: "/missing-wasm-ld",
	})
	if err != nil {
		t.Fatal(err)
	}
	behavior, err := CompileServiceBehavior(serviceModule)
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.Evaluate(ctx, "manufacture", 0)
	if err != nil || result.Status != behavior.Rules[0].Statuses[0] || !equalValue(result.Payload, behavior.Rules[0].Payload) {
		t.Fatalf("direct WAT service result = %#v, %v", result, err)
	}
}

type fakeWATAssembler struct {
	version  string
	module   []byte
	assemble bool
}

func (assembler *fakeWATAssembler) Version(context.Context) (string, error) {
	return assembler.version, nil
}

func (assembler *fakeWATAssembler) Assemble(context.Context, []byte) ([]byte, error) {
	assembler.assemble = true
	if assembler.module == nil {
		return nil, errors.New("unexpected assembly")
	}
	return assembler.module, nil
}

func TestAssembleWASMModuleRejectsUnpinnedAssembler(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := BootstrapTargets(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	source, err := CompileRoleArtifact(ctx, store, TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles["manufacturer"].CID,
		Backend: targets.WAT, Target: targets.WASM32,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := source.Materialize(ctx, store); err != nil {
		t.Fatal(err)
	}
	assembler := &fakeWATAssembler{version: "1.0.33"}
	_, err = AssembleWASMModule(ctx, store, WASMModuleBuildRequest{
		SourceArtifact: source.Artifact, SourceReceipt: source.Receipt,
	}, assembler)
	if err == nil || !strings.Contains(err.Error(), "pinned version") {
		t.Fatalf("unpinned assembler error = %v", err)
	}
	if assembler.assemble {
		t.Fatal("assembly ran after version mismatch")
	}
}

func equalValue(left, right Value) bool {
	leftCID, rightCID := left.CID.String(), right.CID.String()
	return left.Kind == right.Kind && left.Bool == right.Bool && left.Int == right.Int && left.Text == right.Text &&
		bytes.Equal(left.Bytes, right.Bytes) && leftCID == rightCID
}
