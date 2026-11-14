package gridmachine

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

// autonomousGridNativeWASMRecord preserves the exact application and kernel
// derivation roots used by one role in the retained container workflow.
type autonomousGridNativeWASMRecord struct {
	Role                string `json:"role"`
	ApplicationArtifact string `json:"application_artifact"`
	ApplicationReceipt  string `json:"application_receipt"`
	ApplicationModule   string `json:"application_module"`
	KernelArtifact      string `json:"kernel_artifact"`
	KernelReceipt       string `json:"kernel_receipt"`
	KernelModule        string `json:"kernel_module"`
}

// autonomousGridNativeWASMBuild is the test builder's detached result. The
// receipt list is expanded into the launch CAR; kernels select application
// module CIDs at runtime without native role-specific dispatch code.
type autonomousGridNativeWASMBuild struct {
	records  []autonomousGridNativeWASMRecord
	kernels  map[string]TargetStepV1BuildResult
	receipts []cid.Cid
}

// prepareAutonomousGridNativeWASM specializes the already checked autonomous
// order fixture with role reducers that cross the Grid-native WASM boundary.
// The pre-run records exact deterministic target-step pairs from the same run
// inputs. It is a trace-specialized compiler experiment, not yet a general
// Gridasm-to-WASM compiler, and the retained report says so explicitly.
func prepareAutonomousGridNativeWASM(t *testing.T, fixture autonomousFixture) autonomousFixture {
	t.Helper()
	ctx := context.Background()
	store, err := OpenDirectoryStore(filepath.Join(fixture.Root, "build-store"))
	if err != nil {
		t.Fatal(err)
	}
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	run := mustAutonomousCID(t, fixture.Manifest.Run)
	initialStore, err := OpenDirectoryStore(filepath.Join(t.TempDir(), "initial-store"))
	if err != nil {
		t.Fatal(err)
	}
	initialBundle, err := ImportTransferCARv2(ctx, filepath.Join(fixture.Root, "bootstrap.car"), initialStore)
	if err != nil {
		t.Fatal(err)
	}
	roleNames := []string{"buyer", "accounting", "manufacturer", "inspector", "carrier-a", "carrier-b"}
	privateKeys := make(map[string]ed25519.PrivateKey, len(roleNames))
	agentKeys := make(map[string]cid.Cid, len(roleNames))
	artifacts := make(map[string]cid.Cid, len(roleNames))
	reducers := make(map[string]*countedTargetReducer, len(roleNames))
	launcherRoot := filepath.Join(t.TempDir(), "launchers")
	for _, role := range roleNames {
		key, err := os.ReadFile(filepath.Join(fixture.Root, "keys", "role-"+role+".key"))
		if err != nil || len(key) != ed25519.PrivateKeySize {
			t.Fatalf("read %s role key: %v", role, err)
		}
		privateKeys[role] = ed25519.PrivateKey(key)
		agentKeys[role], err = PutAgentPublicKey(ctx, store, privateKeys[role].Public().(ed25519.PublicKey))
		if err != nil {
			t.Fatal(err)
		}
		node := autonomousNodeByName(t, fixture.Manifest, "role-"+role)
		artifacts[role] = mustAutonomousCID(t, node.Implementation)
		target, err := BuildTargetReducer(ctx, store, artifacts[role], TargetLauncherOptions{Directory: launcherRoot})
		if err != nil {
			t.Fatalf("build %s trace source reducer: %v", role, err)
		}
		reducers[role] = &countedTargetReducer{target: target}
	}
	traceFixture := generatedWorkflowFixture{
		source: store, workflow: workflow, run: run, privateKeys: privateKeys,
		agentKeys: agentKeys, initialBundle: initialBundle, initialStore: initialStore,
		artifacts: artifacts, reducers: reducers,
	}
	runGeneratedWorkflowScenario(t, ctx, traceFixture, filepath.Join(t.TempDir(), "trace"), true)
	build := buildAutonomousGridNativeWASM(t, ctx, store, roleNames, reducers)

	// Extend rather than replace the checked launch CAR. Every module, source,
	// protocol, source-map message, and receipt remains addressable in each
	// node's imported disk CAS before the first role activation.
	closure, err := TargetStepV1ClosureCIDs(ctx, store, build.receipts...)
	if err != nil {
		t.Fatal(err)
	}
	for _, block := range initialBundle.Blocks {
		closure = append(closure, block.CID)
	}
	bundle, err := BuildTransferBundle(ctx, store, initialBundle.Root, closure)
	if err != nil {
		t.Fatal(err)
	}
	bootstrapPath := filepath.Join(fixture.Root, "bootstrap-grid-native-wasm.car")
	if err := WriteTransferCARv2(ctx, bundle, bootstrapPath); err != nil {
		t.Fatal(err)
	}
	limits := autonomousGridNativeWASMLimits()
	for index := range fixture.Manifest.Nodes {
		node := &fixture.Manifest.Nodes[index]
		configPath := filepath.Join(fixture.Root, "config", node.Name+".json")
		data, err := os.ReadFile(configPath)
		if err != nil {
			t.Fatal(err)
		}
		var config autonomousConfig
		if err := json.Unmarshal(data, &config); err != nil {
			t.Fatal(err)
		}
		config.BootstrapCAR = "/fixture/bootstrap-grid-native-wasm.car"
		if node.Kind == "role" {
			role := node.Name[len("role-"):]
			kernel := build.kernels[role]
			// A Grid-native role uses only its kernel artifact and local limits.
			// Clearing the legacy process paths proves that it neither compiles nor
			// launches a role-specific child process after container startup.
			config.LauncherDir = ""
			config.RepositoryRoot = ""
			config.KernelArtifact = kernel.Artifact.String()
			config.TargetStepMaxInputBytes = limits.MaxInputBytes
			config.TargetStepMaxOutputBytes = limits.MaxOutputBytes
			config.TargetStepMaxInstructions = limits.MaxInstructions
			config.TargetStepTimeoutMillis = uint64(limits.Timeout / time.Millisecond)
			config.TargetStepMaxKernelInvocations = 4
			node.KernelArtifact = kernel.Artifact.String()
			for _, record := range build.records {
				if record.Role == role {
					node.ApplicationModule = record.ApplicationModule
				}
			}
			if node.ApplicationModule == "" {
				t.Fatalf("%s has no compiled application module", node.Name)
			}
		}
		writeAutonomousJSON(t, configPath, config, 0o600)
	}
	fixture.Manifest.Mode = autonomousModeGridNativeWASM
	writeAutonomousJSON(t, filepath.Join(fixture.Root, "manifest.json"), fixture.Manifest, 0o600)
	writeAutonomousJSON(t, filepath.Join(fixture.Root, "grid-native-wasm.json"), struct {
		Format  string                           `json:"format"`
		Scope   string                           `json:"scope"`
		Records []autonomousGridNativeWASMRecord `json:"records"`
	}{
		Format:  "grid-native-wasm-autonomous/v1",
		Scope:   "trace-specialized role decisions on Linux/wazero; service implementations unchanged",
		Records: build.records,
	}, 0o600)
	return fixture
}

// buildAutonomousGridNativeWASM compiles one application and one kernel
// module per role. Every kernel maps exact canonical requests to generic
// wasm-call primitives, so the native adapter never chooses a role handler.
func buildAutonomousGridNativeWASM(
	t *testing.T,
	ctx context.Context,
	store Store,
	roleNames []string,
	reducers map[string]*countedTargetReducer,
) autonomousGridNativeWASMBuild {
	t.Helper()
	image := os.Getenv("GRID_WAT_ASSEMBLER_IMAGE")
	if image == "" {
		t.Fatal("GRID_WAT_ASSEMBLER_IMAGE is required for the Grid-native WASM workflow")
	}
	assembler := DockerWATAssembler{Image: image}
	protocols, err := BootstrapTargetStepV1Protocols(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	limits := autonomousGridNativeWASMLimits()
	result := autonomousGridNativeWASMBuild{
		records: make([]autonomousGridNativeWASMRecord, 0, len(roleNames)),
		kernels: make(map[string]TargetStepV1BuildResult, len(roleNames)),
	}
	for _, role := range roleNames {
		reducer := reducers[role]
		if reducer == nil || len(reducer.requests) == 0 || len(reducer.requests) != len(reducer.responses) {
			t.Fatalf("%s trace source has %d requests and %d responses", role, len(reducer.requests), len(reducer.responses))
		}
		sourceText := autonomousGridNativeWASMSource(role, len(reducer.requests))
		applicationSource, err := putTargetStepV1Raw(ctx, store, sourceText)
		if err != nil {
			t.Fatal(err)
		}
		applicationMappings := make([]TargetStepV1Mapping, len(reducer.requests))
		requests := make([][]byte, len(reducer.requests))
		responses := make([][]byte, len(reducer.responses))
		for index := range reducer.requests {
			requests[index], err = encodeTargetStepV1TargetMessage(targetStepV1TargetRequest, reducer.requests[index])
			if err != nil {
				t.Fatal(err)
			}
			responses[index], err = encodeTargetStepV1TargetMessage(targetStepV1TargetResponse, reducer.responses[index])
			if err != nil {
				t.Fatal(err)
			}
			applicationMappings[index] = TargetStepV1Mapping{
				Request: requests[index], Response: responses[index], Source: applicationSource,
				Symbol: fmt.Sprintf("%s-target-step-%d", role, index+1), Line: uint64(index + 5),
			}
		}
		application, err := BuildTargetStepV1Module(ctx, store, TargetStepV1BuildRequest{
			Kind: TargetStepV1Application, Source: applicationSource, Mappings: applicationMappings,
		}, assembler)
		if err != nil {
			t.Fatalf("build %s application module: %v", role, err)
		}
		kernelSourceText, firstKernelMappingLine := autonomousGridNativeWASMKernelSource(role, len(requests))
		kernelSource, err := putTargetStepV1Raw(ctx, store, kernelSourceText)
		if err != nil {
			t.Fatal(err)
		}
		kernelMappings := make([]TargetStepV1Mapping, 0, len(requests)*2)
		for index := range requests {
			call, callCID, err := EncodeGridPrimitiveV3Request(GridPrimitiveV3Request{
				Operation: GridPrimitiveV3WASMCall,
				Arguments: [][]byte{
					[]byte(application.Module.String()), []byte(protocols.ABI.String()), requests[index],
				},
				Limits: limits,
			})
			if err != nil {
				t.Fatal(err)
			}
			callResponse, err := EncodeGridPrimitiveV3Response(GridPrimitiveV3Response{
				Request: callCID, OK: true, Values: [][]byte{responses[index]},
			})
			if err != nil {
				t.Fatal(err)
			}
			kernelMappings = append(kernelMappings,
				TargetStepV1Mapping{
					Request: requests[index], Response: call, Source: kernelSource,
					Symbol: fmt.Sprintf("dispatch-%s-%d", role, index+1), Line: firstKernelMappingLine + uint64(index*2),
				},
				TargetStepV1Mapping{
					Request: callResponse, Response: responses[index], Source: kernelSource,
					Symbol: fmt.Sprintf("accept-%s-%d", role, index+1), Line: firstKernelMappingLine + uint64(index*2+1),
				},
			)
		}
		kernel, err := BuildTargetStepV1Module(ctx, store, TargetStepV1BuildRequest{
			Kind: TargetStepV1Kernel, Source: kernelSource, Mappings: kernelMappings,
		}, assembler)
		if err != nil {
			t.Fatalf("build %s kernel module: %v", role, err)
		}
		result.kernels[role] = kernel
		result.receipts = append(result.receipts, application.Receipt, kernel.Receipt)
		result.records = append(result.records, autonomousGridNativeWASMRecord{
			Role: role, ApplicationArtifact: application.Artifact.String(),
			ApplicationReceipt: application.Receipt.String(), ApplicationModule: application.Module.String(),
			KernelArtifact: kernel.Artifact.String(), KernelReceipt: kernel.Receipt.String(),
			KernelModule: kernel.Module.String(),
		})
	}
	return result
}

// autonomousGridNativeWASMSource gives every trace-specialized mapping a real
// retained source line. This avoids pretending that a generated lookup branch
// came directly from a line in the higher-level application Gridasm.
func autonomousGridNativeWASMSource(role string, entries int) []byte {
	var source strings.Builder
	source.WriteString("target-step-v1 finite mapping source v1\n")
	source.WriteString(fmt.Sprintf("role=%s\n", role))
	source.WriteString(fmt.Sprintf("entries=%d\n", entries))
	source.WriteString("provenance=exercised checked target artifact\n")
	for index := 0; index < entries; index++ {
		source.WriteString(fmt.Sprintf("mapping=%d\n", index+1))
	}
	return []byte(source.String())
}

// autonomousGridNativeWASMKernelSource retains the maintained kernel sketch
// and appends one real provenance line for every generated dispatch and accept
// branch. The returned line number names the first appended mapping.
func autonomousGridNativeWASMKernelSource(role string, entries int) ([]byte, uint64) {
	var source strings.Builder
	source.WriteString(string(targetStepV1KernelSource))
	if !strings.HasSuffix(source.String(), "\n") {
		source.WriteByte('\n')
	}
	source.WriteString(fmt.Sprintf("# trace-specialized role=%s\n", role))
	firstMappingLine := uint64(strings.Count(source.String(), "\n") + 1)
	for index := 0; index < entries; index++ {
		source.WriteString(fmt.Sprintf("dispatch=%d\n", index+1))
		source.WriteString(fmt.Sprintf("accept=%d\n", index+1))
	}
	return []byte(source.String()), firstMappingLine
}

// autonomousGridNativeWASMLimits is the explicit local execution promise used
// both while compiling kernel primitive messages and while running nodes. The
// matching bytes are important because each primitive response names the
// exact request CID.
func autonomousGridNativeWASMLimits() TargetStepV1Limits {
	return TargetStepV1Limits{
		MaxInputBytes: 65536, MaxOutputBytes: 65536,
		MaxInstructions: 1 << 24, Timeout: 5 * time.Second,
	}
}

// autonomousNodeByName returns one retained checked node record. A missing or
// duplicate name is a malformed fixture rather than an optional lookup.
func autonomousNodeByName(t *testing.T, manifest autonomousManifest, name string) autonomousNodeRecord {
	t.Helper()
	var found *autonomousNodeRecord
	for index := range manifest.Nodes {
		if manifest.Nodes[index].Name != name {
			continue
		}
		if found != nil {
			t.Fatalf("autonomous manifest contains duplicate node %s", name)
		}
		found = &manifest.Nodes[index]
	}
	if found == nil {
		t.Fatalf("autonomous manifest has no node %s", name)
	}
	return *found
}

// verifyAutonomousGridNativeWASMNode proves that every role used the retained
// Grid-kernel artifact and wrote independently loadable execution receipts.
// Service nodes must not claim this role-only boundary.
func verifyAutonomousGridNativeWASMNode(
	t *testing.T,
	ctx context.Context,
	root string,
	buildStore Store,
	node autonomousNodeRecord,
) {
	t.Helper()
	configData, err := os.ReadFile(filepath.Join(root, "config", node.Name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var config autonomousConfig
	if err := json.Unmarshal(configData, &config); err != nil {
		t.Fatal(err)
	}
	if config.BootstrapCAR != "/fixture/bootstrap-grid-native-wasm.car" {
		t.Fatalf("%s did not select the Grid-native WASM launch CAR", node.Name)
	}
	if node.Kind != "role" {
		if node.KernelArtifact != "" || node.ApplicationModule != "" || config.KernelArtifact != "" {
			t.Fatalf("service node %s unexpectedly selects a role kernel", node.Name)
		}
		return
	}
	if node.KernelArtifact == "" || node.ApplicationModule == "" || config.KernelArtifact != node.KernelArtifact ||
		config.LauncherDir != "" || config.RepositoryRoot != "" ||
		config.TargetStepMaxInputBytes == 0 || config.TargetStepMaxOutputBytes == 0 ||
		config.TargetStepMaxInstructions == 0 || config.TargetStepTimeoutMillis == 0 ||
		config.TargetStepMaxKernelInvocations == 0 {
		t.Fatalf("%s has an incomplete Grid-native WASM configuration", node.Name)
	}
	kernelCID := mustAutonomousCID(t, node.KernelArtifact)
	applicationCID := mustAutonomousCID(t, node.ApplicationModule)
	kernel, err := LoadTargetStepV1ModuleArtifact(ctx, buildStore, kernelCID)
	if err != nil || kernel.Kind != TargetStepV1Kernel {
		t.Fatalf("load %s Grid-kernel artifact: %v", node.Name, err)
	}
	runtimeStore, err := OpenDirectoryStore(filepath.Join(root, "runtime", node.Name, "store"))
	if err != nil {
		t.Fatal(err)
	}
	protocols, err := TargetStepV1ProtocolCIDs()
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(runtimeStore.blocks)
	if err != nil {
		t.Fatal(err)
	}
	receipts := 0
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(runtimeStore.blocks, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		envelope, err := gridwire.ParseEnvelope(data)
		if err != nil || !envelope.Protocol.Equals(protocols.ExecutionReceipt) {
			continue
		}
		receiptCID, err := gridwire.GridCID(data)
		if err != nil {
			t.Fatal(err)
		}
		receipt, err := LoadTargetStepV1ExecutionReceipt(ctx, runtimeStore, receiptCID)
		if err != nil {
			t.Fatalf("load %s execution receipt: %v", node.Name, err)
		}
		if !receipt.KernelArtifact.Equals(kernelCID) || !receipt.ApplicationModule.Equals(applicationCID) {
			t.Fatalf("%s execution receipt selects another kernel or application", node.Name)
		}
		receipts++
	}
	if receipts == 0 {
		t.Fatalf("%s wrote no target-step-v1 execution receipt", node.Name)
	}
}

// verifyAutonomousGridNativeWASMReport checks every retained build root. This
// complements runtime receipts: build provenance and executed identities must
// both remain inspectable after all containers have stopped.
func verifyAutonomousGridNativeWASMReport(t *testing.T, ctx context.Context, root string, store Store) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "grid-native-wasm.json"))
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Format  string                           `json:"format"`
		Scope   string                           `json:"scope"`
		Records []autonomousGridNativeWASMRecord `json:"records"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.Format != "grid-native-wasm-autonomous/v1" || len(report.Records) != 6 || report.Scope == "" {
		t.Fatalf("invalid Grid-native WASM report: %#v", report)
	}
	for _, record := range report.Records {
		application, err := LoadTargetStepV1BuildReceipt(ctx, store, mustAutonomousCID(t, record.ApplicationReceipt))
		if err != nil {
			t.Fatalf("load %s application receipt: %v", record.Role, err)
		}
		kernel, err := LoadTargetStepV1BuildReceipt(ctx, store, mustAutonomousCID(t, record.KernelReceipt))
		if err != nil {
			t.Fatalf("load %s kernel receipt: %v", record.Role, err)
		}
		if application.Kind != TargetStepV1Application || kernel.Kind != TargetStepV1Kernel ||
			application.Artifact.String() != record.ApplicationArtifact || application.Module.String() != record.ApplicationModule ||
			kernel.Artifact.String() != record.KernelArtifact || kernel.Module.String() != record.KernelModule {
			t.Fatalf("%s Grid-native WASM report differs from build receipts", record.Role)
		}
	}
}
