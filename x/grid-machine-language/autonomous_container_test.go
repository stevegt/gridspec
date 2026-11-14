package gridmachine

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

var autonomousSerial atomic.Uint64

// These mode names state both halves of the current test boundary. Every
// complete node is generated as Go; only the separately compiled reducers may
// vary. In particular, neither mode claims complete heterogeneous agents.
const (
	autonomousModeGoNodesGoReducers            = "go-nodes-go-reducers"
	autonomousModeGoNodesHeterogeneousReducers = "go-nodes-heterogeneous-reducers"
	autonomousModeGridNativeWASM               = "grid-native-wasm"
)

type autonomousRoute struct {
	Selector    string `json:"selector"`
	Destination string `json:"destination"`
	Address     string `json:"address"`
	Key         string `json:"key"`
}

type autonomousConfig struct {
	Store                          string            `json:"store"`
	Listen                         string            `json:"listen"`
	Run                            string            `json:"run"`
	Key                            string            `json:"key"`
	BootstrapCAR                   string            `json:"bootstrap_car"`
	LauncherDir                    string            `json:"launcher_dir"`
	RepositoryRoot                 string            `json:"repository_root"`
	Ready                          string            `json:"ready"`
	Completion                     string            `json:"completion"`
	Fault                          string            `json:"fault"`
	RetryMillis                    int               `json:"retry_millis"`
	Start                          bool              `json:"start"`
	Routes                         []autonomousRoute `json:"routes"`
	KernelArtifact                 string            `json:"kernel_artifact,omitempty"`
	TargetStepMaxInputBytes        uint64            `json:"target_step_max_input_bytes,omitempty"`
	TargetStepMaxOutputBytes       uint64            `json:"target_step_max_output_bytes,omitempty"`
	TargetStepMaxInstructions      uint64            `json:"target_step_max_instructions,omitempty"`
	TargetStepTimeoutMillis        uint64            `json:"target_step_timeout_millis,omitempty"`
	TargetStepMaxKernelInvocations uint64            `json:"target_step_max_kernel_invocations,omitempty"`
}

// autonomousSourceExportNodeRecord is the byte-stable v1 node description in
// append-only generated receipt directories. The retained workflow manifest
// embeds it and adds evidence that did not exist in the source-export format.
type autonomousSourceExportNodeRecord struct {
	Name                  string `json:"name"`
	Kind                  string `json:"kind"`
	Subject               string `json:"subject"`
	Implementation        string `json:"implementation"`
	ImplementationReceipt string `json:"implementation_receipt"`
	ImplementationBackend string `json:"implementation_backend"`
	ImplementationTarget  string `json:"implementation_target"`
	Artifact              string `json:"artifact"`
	Receipt               string `json:"receipt"`
	Source                string `json:"source"`
	SourceMap             string `json:"source_map"`
	Executable            string `json:"executable"`
	Fault                 string `json:"fault"`
	KernelArtifact        string `json:"kernel_artifact,omitempty"`
	ApplicationModule     string `json:"application_module,omitempty"`
}

// autonomousNodeRecord adds the complete-node target to the separately
// recorded reducer target so a retained run cannot blur those two boundaries.
type autonomousNodeRecord struct {
	autonomousSourceExportNodeRecord
	NodeBackend string `json:"node_backend"`
	NodeTarget  string `json:"node_target"`
}

type autonomousManifest struct {
	Format         string                 `json:"format"`
	Mode           string                 `json:"mode"`
	Program        string                 `json:"program"`
	ISA            string                 `json:"isa"`
	Run            string                 `json:"run"`
	ExpectedResult string                 `json:"expected_result"`
	Nodes          []autonomousNodeRecord `json:"nodes"`
}

type autonomousFixture struct {
	Root      string
	Prefix    string
	Manifest  autonomousManifest
	NodeNames []string
}

// autonomousFixtureDirectory represents the operator-selected directory used
// to retain one complete autonomous workflow run. Preparation is deliberately
// conservative: it never follows symlinks, creates only the final directory,
// and refuses to remove or replace anything that already exists there.
type autonomousFixtureDirectory struct {
	requested  string
	repository string
}

type autonomousImplementation struct {
	artifact cid.Cid
	receipt  cid.Cid
}

type autonomousServiceLedger struct {
	Effect string `json:"effect"`
	Reply  string `json:"reply"`
}

func TestAutonomousGeneratedNodeWorkflow(t *testing.T) {
	image := os.Getenv("GRID_AUTONOMOUS_CONTAINER_IMAGE")
	if image == "" {
		t.Skip("set GRID_AUTONOMOUS_CONTAINER_IMAGE to run the autonomous eleven-node workflow")
	}
	mode := os.Getenv("GRID_AUTONOMOUS_MODE")
	if mode == "" {
		mode = autonomousModeGoNodesGoReducers
	}
	if mode != autonomousModeGoNodesGoReducers && mode != autonomousModeGoNodesHeterogeneousReducers &&
		mode != autonomousModeGridNativeWASM {
		t.Fatalf("unsupported autonomous mode %q", mode)
	}
	prefix := fmt.Sprintf("gridspec-auto-%d-%d", os.Getpid(), autonomousSerial.Add(1))
	// Write the initial verifier status before the expensive build so a retained
	// failure always says whether read-only verification was ever reached.
	root := prepareAutonomousFixtureRoot(t)
	writeAutonomousFile(t, filepath.Join(root, "verifier.log"), []byte("status=not-run\nexit_code=not-run\n"), 0o600)
	fixture := prepareAutonomousContainerFixture(t, root, mode, prefix)
	if mode == autonomousModeGridNativeWASM {
		fixture = prepareAutonomousGridNativeWASM(t, fixture)
	}
	network := prefix + "-net"
	runDockerTestCommand(t, "network", "create", network)
	t.Cleanup(func() {
		runDockerCleanupCommand(t, "No such network", "network", "rm", network)
	})
	t.Cleanup(func() {
		for _, name := range fixture.NodeNames {
			runDockerCleanupCommand(t, "No such container", "rm", "-f", prefix+"-"+name)
		}
	})
	for _, name := range fixture.NodeNames {
		startAutonomousContainer(t, image, network, fixture, name)
	}
	for _, name := range fixture.NodeNames {
		waitForAutonomousReady(t, fixture, name, 3*time.Minute)
	}

	restarted := make(map[string]bool, len(fixture.NodeNames))
	deadline := time.Now().Add(8 * time.Minute)
	completion := filepath.Join(fixture.Root, "runtime", "role-buyer", "completion.json")
	for time.Now().Before(deadline) {
		for _, node := range fixture.Manifest.Nodes {
			if restarted[node.Name] {
				continue
			}
			marker := filepath.Join(fixture.Root, "runtime", node.Name, "store", "fault-markers", node.Fault)
			if _, err := os.Stat(marker); err == nil {
				restartAutonomousContainer(t, image, network, fixture, node.Name)
				restarted[node.Name] = true
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		}
		_, completeErr := os.Stat(completion)
		if completeErr == nil && len(restarted) == len(fixture.NodeNames) {
			break
		}
		if completeErr != nil && !errors.Is(completeErr, os.ErrNotExist) {
			t.Fatal(completeErr)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(restarted) != len(fixture.NodeNames) {
		t.Fatalf("only %d/%d generated nodes reached and recovered from their forced restart", len(restarted), len(fixture.NodeNames))
	}
	if _, err := os.Stat(completion); err != nil {
		t.Fatalf("autonomous workflow did not complete: %v\n%s", err, autonomousContainerLogs(fixture))
	}
	waitForAutonomousQuiescence(t, fixture, 2*time.Minute)
	for _, name := range fixture.NodeNames {
		runDockerTestCommand(t, "rm", "-f", prefix+"-"+name)
	}
	runAutonomousVerifierContainer(t, image, fixture)
}

func waitForAutonomousQuiescence(t *testing.T, fixture autonomousFixture, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	stable := 0
	for time.Now().Before(deadline) {
		empty := true
		for _, name := range fixture.NodeNames {
			for _, queue := range []string{"node-inbox/pending", "node-outbox/pending"} {
				entries, err := os.ReadDir(filepath.Join(fixture.Root, "runtime", name, "store", queue))
				if err != nil || len(entries) != 0 {
					empty = false
				}
			}
		}
		if empty {
			stable++
			if stable == 10 {
				return
			}
		} else {
			stable = 0
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("generated nodes did not reach durable queue quiescence\n%s", autonomousContainerLogs(fixture))
}

func TestAutonomousGeneratedNodeVerifier(t *testing.T) {
	if os.Getenv("GRID_AUTONOMOUS_VERIFY") != "1" {
		t.Skip("autonomous read-only verifier helper")
	}
	verifyAutonomousContainerFixture(t, os.Getenv("GRID_AUTONOMOUS_FIXTURE"))
}

func TestExportAutonomousGeneratedSources(t *testing.T) {
	output := os.Getenv("GRID_AUTONOMOUS_EXPORT_DIR")
	if output == "" {
		t.Skip("set GRID_AUTONOMOUS_EXPORT_DIR to retain generated autonomous sources")
	}
	fixture := prepareAutonomousContainerFixture(t, t.TempDir(), autonomousModeGoNodesHeterogeneousReducers, "retained-autonomous")
	exportAutonomousGeneratedSources(t, fixture, output)
}

// prepareAutonomousFixtureRoot preserves the ordinary Go-test lifetime unless
// the caller explicitly requests retention. The cleanup message is registered
// before fixture construction so a later fatal error still reports the exact
// directory containing whatever evidence was written before the failure.
func prepareAutonomousFixtureRoot(t *testing.T) string {
	t.Helper()
	requested := os.Getenv("GRID_AUTONOMOUS_FIXTURE_DIR")
	if requested == "" {
		return t.TempDir()
	}
	repository, err := findGoModuleRoot()
	if err != nil {
		t.Fatalf("find repository root for retained autonomous fixture: %v", err)
	}
	root, err := (autonomousFixtureDirectory{requested: requested, repository: repository}).prepare()
	if err != nil {
		t.Fatalf("prepare retained autonomous fixture %q: %v", requested, err)
	}
	t.Logf("retaining autonomous fixture at %s", root)
	t.Cleanup(func() {
		t.Logf("retained autonomous fixture at %s", root)
	})
	return root
}

// prepare validates the retained directory before creating or changing it.
// Requiring every parent to exist and be a real directory avoids an ambiguous
// path where a symlink could redirect private keys or runtime state elsewhere.
func (directory autonomousFixtureDirectory) prepare() (string, error) {
	if directory.requested == "" || !filepath.IsAbs(directory.requested) {
		return "", fmt.Errorf("fixture directory must be an absolute path")
	}
	root := filepath.Clean(directory.requested)
	if filepath.Dir(root) == root {
		return "", fmt.Errorf("fixture directory must not be a filesystem root")
	}
	repository := filepath.Clean(directory.repository)
	if !filepath.IsAbs(repository) {
		return "", fmt.Errorf("repository root must be an absolute path")
	}
	relative, err := filepath.Rel(repository, root)
	if err != nil {
		return "", fmt.Errorf("compare fixture directory with repository root: %w", err)
	}
	if relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))) {
		return "", fmt.Errorf("fixture directory must be outside repository %s", repository)
	}

	// Walk toward the filesystem root with Lstat so no parent symlink is ever
	// followed. Only the final selected directory may be absent.
	for parent := filepath.Dir(root); ; parent = filepath.Dir(parent) {
		info, err := os.Lstat(parent)
		if err != nil {
			return "", fmt.Errorf("inspect fixture parent %s: %w", parent, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return "", fmt.Errorf("fixture parent must be a non-symlink directory: %s", parent)
		}
		if filepath.Dir(parent) == parent {
			break
		}
	}

	info, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(root, 0o700); err != nil {
			return "", fmt.Errorf("create fixture directory: %w", err)
		}
		return root, nil
	}
	if err != nil {
		return "", fmt.Errorf("inspect fixture directory: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", fmt.Errorf("fixture destination must be a non-symlink directory")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", fmt.Errorf("read fixture directory: %w", err)
	}
	if len(entries) != 0 {
		return "", fmt.Errorf("fixture directory must be empty")
	}
	if err := os.Chmod(root, 0o700); err != nil {
		return "", fmt.Errorf("protect fixture directory: %w", err)
	}
	return root, nil
}

// prepareAutonomousContainerFixture builds the complete read-only launch
// fixture in a directory whose lifetime was already selected by the caller.
// Keeping lifetime selection outside the builder prevents source-export tests
// from accidentally inheriting the workflow retention setting.
func prepareAutonomousContainerFixture(t *testing.T, root, mode, prefix string) autonomousFixture {
	t.Helper()
	ctx := context.Background()
	store, err := OpenDirectoryStore(filepath.Join(root, "build-store"))
	if err != nil {
		t.Fatal(err)
	}
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	order, err := putOrderRaw(ctx, store, "order/autonomous/generated-nodes")
	if err != nil {
		t.Fatal(err)
	}
	initialState, err := PutOrderInitialState(ctx, store, workflow, order)
	if err != nil {
		t.Fatal(err)
	}
	roleNames := []string{"buyer", "accounting", "manufacturer", "inspector", "carrier-a", "carrier-b"}
	roleKeys := make(map[string]ed25519.PrivateKey, len(roleNames))
	roleAgents := make(map[string]cid.Cid, len(roleNames))
	bindings := make([]RoleBinding, 0, len(roleNames))
	for _, name := range roleNames {
		key := deterministicPrivateKey("autonomous/role/" + name)
		agent, err := PutAgentPublicKey(ctx, store, key.Public().(ed25519.PublicKey))
		if err != nil {
			t.Fatal(err)
		}
		roleKeys[name], roleAgents[name] = key, agent
		bindings = append(bindings, RoleBinding{Role: workflow.Roles[name].CID, Agent: agent})
	}
	nonce, err := putOrderRaw(ctx, store, "run/autonomous/generated-nodes")
	if err != nil {
		t.Fatal(err)
	}
	run, err := PutISARunContext(ctx, store, ISARunContext{
		Nonce: nonce, Program: workflow.Image.Descriptor, InitialState: initialState, Roles: bindings,
	})
	if err != nil {
		t.Fatal(err)
	}

	targets, err := BootstrapTargets(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	type targetSelection struct{ backend, target cid.Cid }
	selections := make(map[string]targetSelection, len(roleNames))
	for _, name := range roleNames {
		selections[name] = targetSelection{targets.GoSource, targets.GoPortable}
	}
	if mode == autonomousModeGoNodesHeterogeneousReducers {
		selections = map[string]targetSelection{
			"buyer":        {targets.BrowserJS, targets.BrowserES2022},
			"accounting":   {targets.GoSource, targets.GoPortable},
			"manufacturer": {targets.WAT, targets.WASM32},
			"inspector":    {targets.FreestandingC, targets.AVR},
			"carrier-a":    {targets.RustSource, targets.NativeRust},
			"carrier-b":    {targets.FreestandingC, targets.NativeC11},
		}
	}
	var watAssembler WATAssembler
	if mode == autonomousModeGoNodesHeterogeneousReducers {
		image := os.Getenv("GRID_WAT_ASSEMBLER_IMAGE")
		if image == "" {
			t.Fatal("GRID_WAT_ASSEMBLER_IMAGE is required for the heterogeneous-reducer WAT build")
		}
		watAssembler = DockerWATAssembler{Image: image}
	}
	roleBuilds := make(map[string]autonomousImplementation, len(roleNames))
	targetClosure := make([]cid.Cid, 0)
	for _, name := range roleNames {
		selection := selections[name]
		build, err := CompileRoleArtifact(ctx, store, TargetBuildRequest{
			Program: workflow.Image.Descriptor, Role: workflow.Roles[name].CID,
			Backend: selection.backend, Target: selection.target,
		})
		if err != nil {
			t.Fatalf("compile %s role: %v", name, err)
		}
		if err := build.Materialize(ctx, store); err != nil {
			t.Fatal(err)
		}
		implementation := autonomousImplementation{artifact: build.Artifact, receipt: build.Receipt}
		targetClosure = append(targetClosure, build.Required...)
		for _, block := range build.Blocks {
			targetClosure = append(targetClosure, block.CID)
		}
		if selection.backend.Equals(targets.WAT) {
			module, err := AssembleWASMModule(ctx, store, WASMModuleBuildRequest{
				SourceArtifact: build.Artifact, SourceReceipt: build.Receipt,
			}, watAssembler)
			if err != nil {
				t.Fatalf("assemble %s role WAT: %v", name, err)
			}
			if err := module.Materialize(ctx, store); err != nil {
				t.Fatal(err)
			}
			implementation = autonomousImplementation{artifact: module.Artifact, receipt: module.Receipt}
			targetClosure = append(targetClosure, module.Required...)
			for _, block := range module.Blocks {
				targetClosure = append(targetClosure, block.CID)
			}
		}
		roleBuilds[name] = implementation
	}
	sources, err := BootstrapLibgridSources(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	serviceNames := []string{"finance", "factory", "inspection", "carrier-a", "carrier-b"}
	serviceModules := map[string]GridModule{
		"finance": sources.Services["service.finance"], "factory": sources.Services["service.factory"],
		"inspection": sources.Services["service.inspection"], "carrier-a": sources.Services["service.carrier-a"],
		"carrier-b": sources.Services["service.carrier-b"],
	}
	serviceKeys := make(map[string]ed25519.PrivateKey, len(serviceNames))
	serviceAgents := make(map[string]cid.Cid, len(serviceNames))
	for _, name := range serviceNames {
		key := deterministicPrivateKey("autonomous/service/" + name)
		agent, err := PutAgentPublicKey(ctx, store, key.Public().(ed25519.PublicKey))
		if err != nil {
			t.Fatal(err)
		}
		serviceKeys[name], serviceAgents[name] = key, agent
	}
	serviceSelections := make(map[string]targetSelection, len(serviceNames))
	for _, name := range serviceNames {
		serviceSelections[name] = targetSelection{targets.GoSource, targets.GoPortable}
	}
	if mode == autonomousModeGoNodesHeterogeneousReducers {
		serviceSelections = map[string]targetSelection{
			"finance":    {targets.GoSource, targets.GoPortable},
			"factory":    {targets.WAT, targets.WASM32},
			"inspection": {targets.FreestandingC, targets.NativeC11},
			"carrier-a":  {targets.RustSource, targets.NativeRust},
			"carrier-b":  {targets.FreestandingC, targets.NativeC11},
		}
	}
	serviceBuilds := make(map[string]autonomousImplementation, len(serviceNames))
	serviceTargetClosure := make([]cid.Cid, 0)
	for _, name := range serviceNames {
		selection := serviceSelections[name]
		build, err := CompileServiceTarget(ctx, store, ServiceTargetBuildRequest{
			Module: serviceModules[name].CID, Backend: selection.backend, Target: selection.target,
		})
		if err != nil {
			t.Fatalf("compile service target %s: %v", name, err)
		}
		implementation := autonomousImplementation{artifact: build.Artifact, receipt: build.Receipt}
		serviceTargetClosure = append(serviceTargetClosure,
			build.Artifact, build.Receipt, build.Source, build.SourceMap,
			serviceModules[name].CID, serviceModules[name].Source,
		)
		if selection.backend.Equals(targets.WAT) {
			module, err := AssembleWASMModule(ctx, store, WASMModuleBuildRequest{
				SourceArtifact: build.Artifact, SourceReceipt: build.Receipt,
			}, watAssembler)
			if err != nil {
				t.Fatalf("assemble service target %s WAT: %v", name, err)
			}
			if err := module.Materialize(ctx, store); err != nil {
				t.Fatal(err)
			}
			implementation = autonomousImplementation{artifact: module.Artifact, receipt: module.Receipt}
			serviceTargetClosure = append(serviceTargetClosure, module.Required...)
			for _, block := range module.Blocks {
				serviceTargetClosure = append(serviceTargetClosure, block.CID)
			}
		}
		serviceBuilds[name] = implementation
	}

	manifest := autonomousManifest{
		Format: "grid-autonomous-fixture/v2", Mode: mode, Program: workflow.Image.Descriptor.String(),
		ISA: workflow.Builtins.ISA.String(), Run: run.CID.String(), ExpectedResult: workflow.Results["complete"].String(),
	}
	nodeNames := make([]string, 0, 11)
	for _, name := range roleNames {
		nodeName := "role-" + name
		roleBuild := roleBuilds[name]
		build, err := CompileGoNode(ctx, store, NodeGoBuildRequest{
			Program: workflow.Image.Descriptor, ISA: workflow.Builtins.ISA,
			Subject: workflow.Roles[name].CID, Implementation: roleBuild.artifact,
			Libgrid: sources.Node.CID, Mode: NodeBuildRole,
		})
		if err != nil {
			t.Fatalf("compile node %s: %v", nodeName, err)
		}
		record := retainAutonomousNode(t, ctx, root, store, nodeName, "role", "after-queue", roleKeys[name], build, roleBuild.receipt)
		manifest.Nodes, nodeNames = append(manifest.Nodes, record), append(nodeNames, nodeName)
	}
	for _, name := range serviceNames {
		nodeName := "service-" + name
		serviceBuild := serviceBuilds[name]
		build, err := CompileGoNode(ctx, store, NodeGoBuildRequest{
			Program: workflow.Image.Descriptor, ISA: workflow.Builtins.ISA,
			Subject: serviceAgents[name], Implementation: serviceBuild.artifact,
			ServiceModule: serviceModules[name].CID, Libgrid: sources.Node.CID, Mode: NodeBuildService,
		})
		if err != nil {
			t.Fatalf("compile node %s: %v", nodeName, err)
		}
		record := retainAutonomousNode(t, ctx, root, store, nodeName, "service", "after-service-commit", serviceKeys[name], build, serviceBuild.receipt)
		manifest.Nodes, nodeNames = append(manifest.Nodes, record), append(nodeNames, nodeName)
	}

	closure, err := WorkflowClosureCIDs(ctx, store, run.CID)
	if err != nil {
		t.Fatal(err)
	}
	closure = uniqueSortedCIDs(append(append(closure, targetClosure...), serviceTargetClosure...))
	bundle, err := BuildTransferBundle(ctx, store, run.CID, closure)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteTransferCARv2(ctx, bundle, filepath.Join(root, "bootstrap.car")); err != nil {
		t.Fatal(err)
	}

	routes := make([]autonomousRoute, 0, len(roleNames)+len(workflow.SideEffects))
	for _, name := range roleNames {
		routes = append(routes, autonomousRoute{
			Selector: workflow.Roles[name].CID.String(), Destination: workflow.Roles[name].CID.String(),
			Address: prefix + "-role-" + name + ":7777", Key: roleAgents[name].String(),
		})
	}
	for effectName, effect := range workflow.SideEffects {
		serviceName := serviceForEffect(effectName)
		routes = append(routes, autonomousRoute{
			Selector: effect.CID.String(), Destination: serviceAgents[serviceName].String(),
			Address: prefix + "-service-" + serviceName + ":7777", Key: serviceAgents[serviceName].String(),
		})
	}
	sort.Slice(routes, func(left, right int) bool { return routes[left].Selector < routes[right].Selector })
	for _, node := range manifest.Nodes {
		config := autonomousConfig{
			Store: "/runtime/store", Listen: ":7777", Run: run.CID.String(),
			Key: "/fixture/keys/" + node.Name + ".key", BootstrapCAR: "/fixture/bootstrap.car",
			LauncherDir: "/runtime/launchers", RepositoryRoot: "/src", Ready: "/runtime/ready",
			Fault: node.Fault, RetryMillis: 50, Start: node.Name == "role-buyer", Routes: routes,
		}
		if node.Name == "role-buyer" {
			config.Completion = "/runtime/completion.json"
		}
		writeAutonomousJSON(t, filepath.Join(root, "config", node.Name+".json"), config, 0o600)
		if err := os.MkdirAll(filepath.Join(root, "runtime", node.Name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeAutonomousJSON(t, filepath.Join(root, "manifest.json"), manifest, 0o600)
	return autonomousFixture{Root: root, Prefix: prefix, Manifest: manifest, NodeNames: nodeNames}
}

func retainAutonomousNode(
	t *testing.T, ctx context.Context, root string, store Store, name, kind, fault string,
	key ed25519.PrivateKey, build NodeBuildResult, implementationReceipt cid.Cid,
) autonomousNodeRecord {
	t.Helper()
	artifact, err := LoadNodeArtifact(ctx, store, build.Artifact)
	if err != nil {
		t.Fatal(err)
	}
	executable, err := store.Get(ctx, build.Executable)
	if err != nil {
		t.Fatal(err)
	}
	source, err := store.Get(ctx, build.Source)
	if err != nil {
		t.Fatal(err)
	}
	writeAutonomousFile(t, filepath.Join(root, "bin", name), executable, 0o755)
	writeAutonomousFile(t, filepath.Join(root, "generated", name+".go"), source, 0o600)
	writeAutonomousFile(t, filepath.Join(root, "keys", name+".key"), key, 0o600)
	record := autonomousNodeRecord{
		autonomousSourceExportNodeRecord: autonomousSourceExportNodeRecord{
			Name: name, Kind: kind, Subject: artifact.Subject.String(), Implementation: artifact.Implementation.String(),
			ImplementationReceipt: implementationReceipt.String(),
			Artifact:              build.Artifact.String(), Receipt: build.Receipt.String(), Source: build.Source.String(),
			SourceMap: build.SourceMap.String(), Executable: build.Executable.String(), Fault: fault,
		},
		NodeBackend: artifact.Backend.String(), NodeTarget: artifact.Target.String(),
	}
	if kind == "role" {
		implementation, err := ResolveRoleTargetArtifact(ctx, store, artifact.Implementation)
		if err != nil {
			t.Fatal(err)
		}
		record.ImplementationBackend, record.ImplementationTarget = implementation.Backend.String(), implementation.Target.String()
	} else {
		implementation, err := ResolveServiceTargetArtifact(ctx, store, artifact.Implementation)
		if err != nil {
			t.Fatal(err)
		}
		record.ImplementationBackend, record.ImplementationTarget = implementation.Backend.String(), implementation.Target.String()
	}
	return record
}

func exportAutonomousGeneratedSources(t *testing.T, fixture autonomousFixture, output string) {
	t.Helper()
	ctx := context.Background()
	store, err := OpenDirectoryStore(filepath.Join(fixture.Root, "build-store"))
	if err != nil {
		t.Fatal(err)
	}
	targets, err := TargetCIDs()
	if err != nil {
		t.Fatal(err)
	}
	rootReadme := []byte("# Autonomous order-fulfillment exports\n\n" +
		"Each receipt directory retains a generated autonomous node and the exact\n" +
		"target-language role or service implementation it invokes. These files are\n" +
		"append-only and must not be removed or replaced without repository-owner\n" +
		"approval. Executable bytes remain content-addressed by the build record but\n" +
		"are not checked into Git. The nested Go module boundary keeps these mixed-\n" +
		"language archival directories out of the repository's ordinary `go test ./...`\n" +
		"package walk.\n")
	rootGoMod := []byte("module github.com/promisegrid/gridspec-generated/order-fulfillment/autonomous\n\ngo 1.25.7\n")
	if err := os.MkdirAll(output, 0o755); err != nil {
		t.Fatal(err)
	}
	retainAutonomousExportFile(t, filepath.Join(output, "README.md"), rootReadme)
	retainAutonomousExportFile(t, filepath.Join(output, "go.mod"), rootGoMod)
	for _, node := range fixture.Manifest.Nodes {
		nodeArtifact := mustAutonomousCID(t, node.Artifact)
		nodeReceipt := mustAutonomousCID(t, node.Receipt)
		artifact, err := LoadNodeArtifact(ctx, store, nodeArtifact)
		if err != nil {
			t.Fatal(err)
		}
		nodeSource, err := store.Get(ctx, artifact.Source)
		if err != nil {
			t.Fatal(err)
		}
		implementationReceipt := mustAutonomousCID(t, node.ImplementationReceipt)
		var implementationSource, implementationMap, sourceArtifact cid.Cid
		var backend cid.Cid
		if node.Kind == "role" {
			implementation, err := ResolveRoleTargetArtifact(ctx, store, artifact.Implementation)
			if err != nil {
				t.Fatal(err)
			}
			implementationSource, implementationMap, sourceArtifact, backend = implementation.Source, implementation.SourceMap, implementation.CID, implementation.Backend
		} else {
			implementation, err := ResolveServiceTargetArtifact(ctx, store, artifact.Implementation)
			if err != nil {
				t.Fatal(err)
			}
			implementationSource, implementationMap, sourceArtifact, backend = implementation.Source, implementation.SourceMap, implementation.CID, implementation.Backend
		}
		extension, err := targetSourceExtension(targets, backend)
		if err != nil {
			t.Fatal(err)
		}
		implementationBytes, err := store.Get(ctx, implementationSource)
		if err != nil {
			t.Fatal(err)
		}
		// Receipt directories are append-only. Marshal only their byte-stable v1
		// record while the workflow manifest carries the newer node-target evidence.
		record, err := json.MarshalIndent(struct {
			Format  string                           `json:"format"`
			Program string                           `json:"program"`
			ISA     string                           `json:"isa"`
			Node    autonomousSourceExportNodeRecord `json:"node"`
		}{"grid-autonomous-source-export/v1", fixture.Manifest.Program, fixture.Manifest.ISA, node.autonomousSourceExportNodeRecord}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		record = append(record, '\n')
		readme := []byte(fmt.Sprintf(
			"# Generated autonomous node\n\nNode: `%s`\n\nNode receipt: `%s`\n\nImplementation: `%s`\n\n"+
				"`node.go` is compiled from the maintained libgrid gridasm module. `implementation%s` is compiled from the application role or service gridasm. This receipt directory is append-only.\n",
			node.Name, node.Receipt, node.Implementation, extension,
		))
		files := map[string][]byte{
			"README.md": readme, "build.json": record, "node.go": nodeSource,
			"node-artifact.cbor":                  mustAutonomousBlock(t, ctx, store, nodeArtifact),
			"node-build-receipt.cbor":             mustAutonomousBlock(t, ctx, store, nodeReceipt),
			"node-source-map.cbor":                mustAutonomousBlock(t, ctx, store, artifact.SourceMap),
			"implementation" + extension:          implementationBytes,
			"implementation-artifact.cbor":        mustAutonomousBlock(t, ctx, store, artifact.Implementation),
			"implementation-build-receipt.cbor":   mustAutonomousBlock(t, ctx, store, implementationReceipt),
			"implementation-source-map.cbor":      mustAutonomousBlock(t, ctx, store, implementationMap),
			"implementation-source-artifact.cbor": mustAutonomousBlock(t, ctx, store, sourceArtifact),
		}
		protocol, err := implementationProtocol(ctx, store, artifact.Implementation)
		if err != nil {
			t.Fatal(err)
		}
		wasmProtocols, err := WASMModuleCIDs()
		if err != nil {
			t.Fatal(err)
		}
		if protocol.Equals(wasmProtocols.Artifact) {
			module, err := LoadWASMModuleArtifact(ctx, store, artifact.Implementation)
			if err != nil {
				t.Fatal(err)
			}
			receipt, err := LoadWASMModuleBuildReceipt(ctx, store, implementationReceipt)
			if err != nil {
				t.Fatal(err)
			}
			files["implementation.wasm"] = mustAutonomousBlock(t, ctx, store, module.Module)
			files["implementation-source-build-receipt.cbor"] = mustAutonomousBlock(t, ctx, store, receipt.SourceReceipt)
		} else {
			files["implementation-source-build-receipt.cbor"] = mustAutonomousBlock(t, ctx, store, implementationReceipt)
		}
		directory := filepath.Join(output, node.Name, node.Receipt)
		if err := retainTargetExport(directory, files); err != nil {
			t.Fatal(err)
		}
	}
}

func mustAutonomousBlock(t *testing.T, ctx context.Context, store Store, blockCID cid.Cid) []byte {
	t.Helper()
	data, err := store.Get(ctx, blockCID)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func verifyAutonomousImplementationReceipt(ctx context.Context, store Store, implementation, receipt, sourceArtifact cid.Cid) error {
	protocol, err := implementationProtocol(ctx, store, implementation)
	if err != nil {
		return err
	}
	wasmProtocols, err := WASMModuleCIDs()
	if err != nil {
		return err
	}
	if protocol.Equals(wasmProtocols.Artifact) {
		record, err := LoadWASMModuleBuildReceipt(ctx, store, receipt)
		if err != nil {
			return err
		}
		if !record.Artifact.Equals(implementation) || !record.SourceArtifact.Equals(sourceArtifact) {
			return fmt.Errorf("WebAssembly receipt differs from implementation")
		}
		return nil
	}
	targets, err := TargetCIDs()
	if err != nil {
		return err
	}
	if protocol.Equals(targets.Protocols.Artifact) {
		record, err := LoadTargetBuildReceipt(ctx, store, receipt)
		if err != nil {
			return fmt.Errorf("load role implementation receipt: %w", err)
		}
		if !record.Artifact.Equals(implementation) {
			return fmt.Errorf("role receipt differs from implementation")
		}
		return nil
	}
	serviceProtocols, err := ServiceTargetProtocolCIDs()
	if err != nil {
		return err
	}
	if protocol.Equals(serviceProtocols.Artifact) {
		record, err := LoadServiceTargetBuildReceipt(ctx, store, receipt)
		if err != nil {
			return fmt.Errorf("load service implementation receipt: %w", err)
		}
		if !record.Artifact.Equals(implementation) {
			return fmt.Errorf("service receipt differs from implementation")
		}
		return nil
	}
	return fmt.Errorf("unknown implementation protocol")
}

func retainAutonomousExportFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if existing, err := os.ReadFile(path); err == nil {
		if !bytes.Equal(existing, data) {
			t.Fatalf("refusing to overwrite retained generated file %s", path)
		}
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(data); err != nil {
		closeErr := file.Close()
		t.Fatal(errors.Join(err, closeErr))
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func serviceForEffect(effect string) string {
	switch {
	case effect == "reserve-funds" || effect == "release-funds" || effect == "settle-payment":
		return "finance"
	case effect == "manufacture":
		return "factory"
	case effect == "inspect":
		return "inspection"
	case strings.HasPrefix(effect, "carrier-a-"):
		return "carrier-a"
	case strings.HasPrefix(effect, "carrier-b-"):
		return "carrier-b"
	default:
		panic("no service for " + effect)
	}
}

func startAutonomousContainer(t *testing.T, image, network string, fixture autonomousFixture, name string) {
	t.Helper()
	runtimeRoot := filepath.Join(fixture.Root, "runtime", name)
	for _, directory := range []string{"home", "go-cache", "launchers"} {
		if err := os.MkdirAll(filepath.Join(runtimeRoot, directory), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	container := fixture.Prefix + "-" + name
	arguments := []string{
		"run", "-d", "--name", container, "--network", network, "--shm-size", "256m",
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--mount", "type=bind,src=" + fixture.Root + ",dst=/fixture,readonly",
		"--mount", "type=bind,src=" + runtimeRoot + ",dst=/runtime",
		"--env", "HOME=/runtime/home", "--env", "GOCACHE=/runtime/go-cache",
		"--env", "GOMODCACHE=/go/pkg/mod", "--env", "GOTOOLCHAIN=local",
		"--entrypoint", "/fixture/bin/" + name, image,
		"-config", "/fixture/config/" + name + ".json",
	}
	runDockerTestCommand(t, arguments...)
}

func restartAutonomousContainer(t *testing.T, image, network string, fixture autonomousFixture, name string) {
	t.Helper()
	runDockerTestCommand(t, "rm", "-f", fixture.Prefix+"-"+name)
	ready := filepath.Join(fixture.Root, "runtime", name, "ready")
	if err := os.Remove(ready); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	startAutonomousContainer(t, image, network, fixture, name)
	waitForAutonomousReady(t, fixture, name, 3*time.Minute)
}

func waitForAutonomousReady(t *testing.T, fixture autonomousFixture, name string, timeout time.Duration) {
	t.Helper()
	path := filepath.Join(fixture.Root, "runtime", name, "ready")
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(data))) > 0 {
			return
		}
		container := fixture.Prefix + "-" + name
		output, err := exec.Command("docker", "inspect", "-f", "{{.State.Running}}", container).CombinedOutput()
		if err != nil || strings.TrimSpace(string(output)) != "true" {
			t.Fatalf("generated node %s exited before ready: %v\n%s\n%s", name, err, output, autonomousContainerLog(fixture, name))
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("generated node %s did not become ready\n%s", name, autonomousContainerLog(fixture, name))
}

func runAutonomousVerifierContainer(t *testing.T, image string, fixture autonomousFixture) {
	t.Helper()
	arguments := []string{
		"run", "--rm", "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--mount", "type=bind,src=" + fixture.Root + ",dst=/fixture,readonly",
		"--env", "GRID_AUTONOMOUS_VERIFY=1", "--env", "GRID_AUTONOMOUS_FIXTURE=/fixture",
		image, "-test.run=^TestAutonomousGeneratedNodeVerifier$", "-test.count=1", "-test.v",
	}
	command := exec.Command("docker", arguments...)
	output, runErr := command.CombinedOutput()
	status, exitCode := "passed", 0
	if runErr != nil {
		status, exitCode = "failed", -1
		var exitError *exec.ExitError
		if errors.As(runErr, &exitError) {
			exitCode = exitError.ExitCode()
		}
	}
	// Persist the verifier result before reporting a failure to testing.T. That
	// ordering leaves useful evidence in a retained fixture on either outcome.
	report := fmt.Sprintf("status=%s\nexit_code=%d\ncommand=docker %s\n\n%s", status, exitCode, strings.Join(arguments, " "), output)
	if err := os.WriteFile(filepath.Join(fixture.Root, "verifier.log"), []byte(report), 0o600); err != nil {
		t.Fatalf("write autonomous verifier evidence: %v", err)
	}
	if runErr != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(arguments, " "), runErr, output)
	}
}

func verifyAutonomousContainerFixture(t *testing.T, root string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest autonomousManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Format != "grid-autonomous-fixture/v2" || len(manifest.Nodes) != 11 {
		t.Fatalf("invalid autonomous manifest: %#v", manifest)
	}
	if manifest.Mode != autonomousModeGoNodesGoReducers && manifest.Mode != autonomousModeGoNodesHeterogeneousReducers &&
		manifest.Mode != autonomousModeGridNativeWASM {
		t.Fatalf("autonomous manifest uses an unsupported or overstated mode %q", manifest.Mode)
	}
	store, err := OpenDirectoryStore(filepath.Join(root, "build-store"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	targets, err := TargetCIDs()
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range manifest.Nodes {
		artifactCID := mustAutonomousCID(t, node.Artifact)
		receiptCID := mustAutonomousCID(t, node.Receipt)
		artifact, err := LoadNodeArtifact(ctx, store, artifactCID)
		if err != nil {
			t.Fatalf("load %s artifact: %v", node.Name, err)
		}
		if node.NodeBackend != artifact.Backend.String() || node.NodeTarget != artifact.Target.String() {
			t.Fatalf("%s complete-node target differs from manifest", node.Name)
		}
		if !artifact.Backend.Equals(targets.GoSource) || !artifact.Target.Equals(targets.GoPortable) {
			t.Fatalf("%s complete node = %s/%s, but current test only implements Go nodes", node.Name, artifact.Backend, artifact.Target)
		}
		receipt, err := LoadNodeBuildReceipt(ctx, store, receiptCID)
		if err != nil || !receipt.Artifact.Equals(artifact.CID) {
			t.Fatalf("load %s receipt: %v", node.Name, err)
		}
		executable, err := os.ReadFile(filepath.Join(root, "bin", node.Name))
		if err != nil {
			t.Fatal(err)
		}
		executableCID, err := gridwire.RawCID(executable)
		if err != nil || !executableCID.Equals(artifact.Executable) || node.Executable != executableCID.String() {
			t.Fatalf("%s executable differs from its build receipt", node.Name)
		}
		implementationReceipt := mustAutonomousCID(t, node.ImplementationReceipt)
		if node.Kind == "role" {
			implementation, err := ResolveRoleTargetArtifact(ctx, store, artifact.Implementation)
			if err != nil {
				t.Fatalf("load %s role implementation: %v", node.Name, err)
			}
			if err := verifyAutonomousImplementationReceipt(ctx, store, artifact.Implementation, implementationReceipt, implementation.CID); err != nil {
				t.Fatalf("load %s role implementation receipt: %v", node.Name, err)
			}
			if node.ImplementationBackend != implementation.Backend.String() || node.ImplementationTarget != implementation.Target.String() {
				t.Fatalf("%s role target differs from manifest", node.Name)
			}
		} else {
			implementation, err := ResolveServiceTargetArtifact(ctx, store, artifact.Implementation)
			if err != nil {
				t.Fatalf("load %s service implementation: %v", node.Name, err)
			}
			if err := verifyAutonomousImplementationReceipt(ctx, store, artifact.Implementation, implementationReceipt, implementation.CID); err != nil {
				t.Fatalf("load %s service implementation receipt: %v", node.Name, err)
			}
			if node.ImplementationBackend != implementation.Backend.String() || node.ImplementationTarget != implementation.Target.String() {
				t.Fatalf("%s service target differs from manifest", node.Name)
			}
		}
		entries, err := LoadNodeSourceMap(ctx, store, artifact.SourceMap)
		if err != nil || len(entries) != 23 {
			t.Fatalf("%s source map has %d entries: %v", node.Name, len(entries), err)
		}
		libgrid, err := LoadGridModule(ctx, store, artifact.Libgrid)
		if err != nil {
			t.Fatalf("load %s libgrid module: %v", node.Name, err)
		}
		mappedLibgrid := false
		for _, entry := range entries {
			if entry.Class == NodeSourceGridasm && entry.Source.Equals(libgrid.Source) {
				mappedLibgrid = true
				break
			}
		}
		if !mappedLibgrid {
			t.Fatalf("%s complete-node source map does not cover its libgrid source", node.Name)
		}
		marker := filepath.Join(root, "runtime", node.Name, "store", "fault-markers", node.Fault)
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("%s has no durable forced-restart marker: %v", node.Name, err)
		}
		for _, queue := range []string{"node-inbox/pending", "node-outbox/pending"} {
			entries, err := os.ReadDir(filepath.Join(root, "runtime", node.Name, "store", queue))
			if err != nil || len(entries) != 0 {
				t.Fatalf("%s has undrained %s: %d entries, %v", node.Name, queue, len(entries), err)
			}
		}
		if node.Kind == "role" {
			runtimeStore, err := OpenDirectoryStore(filepath.Join(root, "runtime", node.Name, "store"))
			if err != nil {
				t.Fatal(err)
			}
			head, err := runtimeStore.ReadAcceptedHead(ctx)
			if err != nil || !head.Defined() {
				t.Fatalf("%s has no accepted transition head: %v", node.Name, err)
			}
		}
		if manifest.Mode == autonomousModeGridNativeWASM {
			verifyAutonomousGridNativeWASMNode(t, ctx, root, store, node)
		}
	}
	wantTargets := make(map[string][2]cid.Cid, len(manifest.Nodes))
	for _, node := range manifest.Nodes {
		wantTargets[node.Name] = [2]cid.Cid{targets.GoSource, targets.GoPortable}
	}
	if manifest.Mode == autonomousModeGoNodesHeterogeneousReducers {
		wantTargets["role-buyer"] = [2]cid.Cid{targets.BrowserJS, targets.BrowserES2022}
		wantTargets["role-manufacturer"] = [2]cid.Cid{targets.WAT, targets.WASM32}
		wantTargets["role-inspector"] = [2]cid.Cid{targets.FreestandingC, targets.AVR}
		wantTargets["role-carrier-a"] = [2]cid.Cid{targets.RustSource, targets.NativeRust}
		wantTargets["role-carrier-b"] = [2]cid.Cid{targets.FreestandingC, targets.NativeC11}
		wantTargets["service-factory"] = [2]cid.Cid{targets.WAT, targets.WASM32}
		wantTargets["service-inspection"] = [2]cid.Cid{targets.FreestandingC, targets.NativeC11}
		wantTargets["service-carrier-a"] = [2]cid.Cid{targets.RustSource, targets.NativeRust}
		wantTargets["service-carrier-b"] = [2]cid.Cid{targets.FreestandingC, targets.NativeC11}
	}
	for _, node := range manifest.Nodes {
		want := wantTargets[node.Name]
		if node.ImplementationBackend != want[0].String() || node.ImplementationTarget != want[1].String() {
			t.Fatalf("%s implementation target = %s/%s, want %s/%s", node.Name,
				node.ImplementationBackend, node.ImplementationTarget, want[0], want[1])
		}
	}
	completionData, err := os.ReadFile(filepath.Join(root, "runtime", "role-buyer", "completion.json"))
	if err != nil {
		t.Fatal(err)
	}
	var completion map[string]string
	if err := json.Unmarshal(completionData, &completion); err != nil {
		t.Fatal(err)
	}
	if completion["program"] != manifest.Program || completion["run"] != manifest.Run || completion["result"] != manifest.ExpectedResult {
		t.Fatalf("completion differs from checked fixture: %#v", completion)
	}
	wantEffects := map[string]map[string]int{
		"service-finance": {"reserve-funds": 1, "settle-payment": 1},
		"service-factory": {"manufacture": 2}, "service-inspection": {"inspect": 2},
		"service-carrier-a": {"carrier-a-quote": 1},
		"service-carrier-b": {"carrier-b-quote": 1, "carrier-b-deliver": 1, "carrier-b-status": 1},
	}
	for node, want := range wantEffects {
		ledger := filepath.Join(root, "runtime", node, "store", "service-ledger")
		entries, err := os.ReadDir(ledger)
		if err != nil {
			t.Fatal(err)
		}
		got := make(map[string]int)
		for _, entry := range entries {
			data, err := os.ReadFile(filepath.Join(ledger, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			var record autonomousServiceLedger
			if err := json.Unmarshal(data, &record); err != nil || record.Effect == "" || record.Reply == "" {
				t.Fatalf("invalid %s ledger record %s: %v", node, entry.Name(), err)
			}
			got[record.Effect]++
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s outside-action ledger = %v, want %v", node, got, want)
		}
	}
	if manifest.Mode == autonomousModeGridNativeWASM {
		verifyAutonomousGridNativeWASMReport(t, ctx, root, store)
	}
	t.Logf("verified %s: 11 autonomous generated nodes, 11 forced restarts, and no repeated outside action", manifest.Mode)
}

func runDockerTestCommand(t *testing.T, arguments ...string) string {
	t.Helper()
	command := exec.Command("docker", arguments...)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(arguments, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}

// runDockerCleanupCommand makes cleanup outcomes visible without turning an
// already-absent resource into a second test failure. Every other failure is
// reported because retained fixtures must not change Docker cleanup behavior.
func runDockerCleanupCommand(t *testing.T, absentMessage string, arguments ...string) {
	t.Helper()
	command := exec.Command("docker", arguments...)
	output, err := command.CombinedOutput()
	if err == nil {
		t.Logf("docker cleanup succeeded: docker %s", strings.Join(arguments, " "))
		return
	}
	trimmed := strings.TrimSpace(string(output))
	if strings.Contains(trimmed, absentMessage) {
		t.Logf("docker cleanup found resource already absent: docker %s: %s", strings.Join(arguments, " "), trimmed)
		return
	}
	t.Errorf("docker cleanup failed: docker %s: %v\n%s", strings.Join(arguments, " "), err, output)
}

func autonomousContainerLog(fixture autonomousFixture, name string) string {
	output, _ := exec.Command("docker", "logs", fixture.Prefix+"-"+name).CombinedOutput()
	return string(output)
}

func autonomousContainerLogs(fixture autonomousFixture) string {
	var result strings.Builder
	for _, name := range fixture.NodeNames {
		result.WriteString("\n--- " + name + " ---\n")
		result.WriteString(autonomousContainerLog(fixture, name))
	}
	return result.String()
}

func writeAutonomousJSON(t *testing.T, path string, value any, mode os.FileMode) {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeAutonomousFile(t, path, append(data, '\n'), mode)
}

func writeAutonomousFile(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
}

func mustAutonomousCID(t *testing.T, text string) cid.Cid {
	t.Helper()
	value, err := cid.Parse(text)
	if err != nil || value.String() != text {
		t.Fatalf("invalid manifest CID %q", text)
	}
	return value
}

// TestAutonomousFixtureDirectory uses nested tests because Go removes a
// t.TempDir when its owning test ends. This proves the default disappears while
// an explicitly retained directory survives the same test-lifetime boundary.
func TestAutonomousFixtureDirectory(t *testing.T) {
	t.Run("default directory is temporary", func(t *testing.T) {
		t.Setenv("GRID_AUTONOMOUS_FIXTURE_DIR", "")
		var root string
		t.Run("fixture lifetime", func(t *testing.T) {
			root = prepareAutonomousFixtureRoot(t)
			writeAutonomousFile(t, filepath.Join(root, "marker"), []byte("temporary\n"), 0o600)
		})
		if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("temporary fixture still exists after test cleanup: %s: %v", root, err)
		}
	})

	t.Run("selected directory is retained", func(t *testing.T) {
		requested := filepath.Join(t.TempDir(), "retained")
		var root string
		t.Run("fixture lifetime", func(t *testing.T) {
			t.Setenv("GRID_AUTONOMOUS_FIXTURE_DIR", requested)
			root = prepareAutonomousFixtureRoot(t)
			writeAutonomousFile(t, filepath.Join(root, "marker"), []byte("retained\n"), 0o600)
		})
		data, err := os.ReadFile(filepath.Join(root, "marker"))
		if err != nil || string(data) != "retained\n" {
			t.Fatalf("retained fixture is not inspectable: %v", err)
		}
	})

	repository, err := findGoModuleRoot()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("safe empty destinations", func(t *testing.T) {
		parent := t.TempDir()
		for _, requested := range []string{filepath.Join(parent, "absent"), filepath.Join(parent, "empty")} {
			if filepath.Base(requested) == "empty" {
				if err := os.Mkdir(requested, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			root, err := (autonomousFixtureDirectory{requested: requested, repository: repository}).prepare()
			if err != nil {
				t.Fatalf("prepare safe destination %s: %v", requested, err)
			}
			info, err := os.Stat(root)
			if err != nil || info.Mode().Perm() != 0o700 {
				t.Fatalf("safe destination mode = %v, %v; want 0700", info, err)
			}
		}
	})

	t.Run("unsafe destinations are refused", func(t *testing.T) {
		parent := t.TempDir()
		file := filepath.Join(parent, "file")
		if err := os.WriteFile(file, []byte("existing\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		nonempty := filepath.Join(parent, "nonempty")
		if err := os.Mkdir(nonempty, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(nonempty, "sentinel"), []byte("keep\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		realTarget := filepath.Join(parent, "real-target")
		if err := os.Mkdir(realTarget, 0o700); err != nil {
			t.Fatal(err)
		}
		symlinkTarget := filepath.Join(parent, "symlink-target")
		if err := os.Symlink(realTarget, symlinkTarget); err != nil {
			t.Fatal(err)
		}
		realParent := filepath.Join(parent, "real-parent")
		if err := os.Mkdir(realParent, 0o700); err != nil {
			t.Fatal(err)
		}
		symlinkParent := filepath.Join(parent, "symlink-parent")
		if err := os.Symlink(realParent, symlinkParent); err != nil {
			t.Fatal(err)
		}
		cases := []struct {
			name      string
			requested string
		}{
			{name: "relative path", requested: "relative-autonomous-fixture"},
			{name: "filesystem root", requested: string(filepath.Separator)},
			{name: "repository root", requested: repository},
			{name: "inside repository", requested: filepath.Join(repository, ".retained-autonomous-fixture")},
			{name: "existing file", requested: file},
			{name: "nonempty directory", requested: nonempty},
			{name: "symlink destination", requested: symlinkTarget},
			{name: "symlink parent", requested: filepath.Join(symlinkParent, "fixture")},
		}
		for _, testCase := range cases {
			t.Run(testCase.name, func(t *testing.T) {
				if _, err := (autonomousFixtureDirectory{requested: testCase.requested, repository: repository}).prepare(); err == nil {
					t.Fatalf("unsafe fixture destination was accepted: %s", testCase.requested)
				}
			})
		}
		data, err := os.ReadFile(filepath.Join(nonempty, "sentinel"))
		if err != nil || string(data) != "keep\n" {
			t.Fatalf("collision refusal changed existing data: %v", err)
		}
	})
}

func TestAutonomousFixtureServiceMapping(t *testing.T) {
	for effect, want := range map[string]string{
		"reserve-funds": "finance", "manufacture": "factory", "inspect": "inspection",
		"carrier-a-quote": "carrier-a", "carrier-b-status": "carrier-b",
	} {
		if got := serviceForEffect(effect); got != want {
			t.Fatalf("serviceForEffect(%q) = %q, want %q", effect, got, want)
		}
	}
}
