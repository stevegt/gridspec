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
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/gridwire"
)

const autonomousModeHeterogeneousAgents = "autonomous-heterogeneous-agents"

// heterogeneousNodeRecord retains the version 2 derivation and bundle roots
// in addition to the role or service implementation identity inherited from
// the earlier autonomous fixture format.
type heterogeneousNodeRecord struct {
	autonomousNodeRecord
	Plan             string `json:"plan"`
	SourceBundle     string `json:"source_bundle"`
	ExecutableBundle string `json:"executable_bundle"`
	Toolchain        string `json:"toolchain"`
}

type heterogeneousManifest struct {
	Format         string                    `json:"format"`
	Mode           string                    `json:"mode"`
	Program        string                    `json:"program"`
	ISA            string                    `json:"isa"`
	Run            string                    `json:"run"`
	ExpectedResult string                    `json:"expected_result"`
	Nodes          []heterogeneousNodeRecord `json:"nodes"`
}

type heterogeneousFixture struct {
	Root      string
	Prefix    string
	Manifest  heterogeneousManifest
	NodeNames []string
}

func TestAutonomousHeterogeneousAgentWorkflow(t *testing.T) {
	image := os.Getenv("GRID_AUTONOMOUS_HETEROGENEOUS_IMAGE")
	if image == "" {
		t.Skip("set GRID_AUTONOMOUS_HETEROGENEOUS_IMAGE to run complete native and WASI agents")
	}
	runtimePath := os.Getenv("GRID_WASMTIME")
	if runtimePath == "" {
		var err error
		runtimePath, err = exec.LookPath("wasmtime")
		if err != nil {
			t.Fatal("GRID_WASMTIME or wasmtime in PATH is required")
		}
	}
	prefix := fmt.Sprintf("gridspec-heterogeneous-%d-%d", os.Getpid(), autonomousSerial.Add(1))
	root := prepareAutonomousFixtureRoot(t)
	writeAutonomousFile(t, filepath.Join(root, "verifier.log"), []byte("status=not-run\nexit_code=not-run\n"), 0o600)
	fixture := prepareHeterogeneousContainerFixture(t, root, prefix, runtimePath)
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
		startHeterogeneousContainer(t, image, network, fixture, name)
	}
	for _, name := range fixture.NodeNames {
		waitForHeterogeneousReady(t, fixture, name, 3*time.Minute)
	}

	// The host observes durable fault markers and restarts containers, but it
	// never routes a frame, invokes a service, chooses a transition, or copies
	// state between nodes.
	restarted := make(map[string]bool, len(fixture.NodeNames))
	// The no-progress guard resets after every durable interruption and
	// successful restart. Six sequential WASI restarts each verify the complete
	// launch CAR against that node's private disk CAS, so a single wall-clock
	// budget for the whole workflow would mistake observed progress for failure.
	// The reset guard still bounds a run that stops making durable progress
	// without turning measured target speed into workflow semantics.
	deadline := time.Now().Add(6 * time.Minute)
	completion := filepath.Join(fixture.Root, "runtime", "role-buyer", "completion.json")
	for time.Now().Before(deadline) {
		for _, node := range fixture.Manifest.Nodes {
			if restarted[node.Name] {
				continue
			}
			marker := filepath.Join(fixture.Root, "runtime", node.Name, "store", "fault-markers", node.Fault)
			if _, err := os.Stat(marker); err == nil {
				restartHeterogeneousContainer(t, image, network, fixture, node.Name)
				restarted[node.Name] = true
				deadline = time.Now().Add(6 * time.Minute)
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
		t.Fatalf("only %d/%d complete heterogeneous agents recovered from forced interruption\n%s",
			len(restarted), len(fixture.NodeNames), heterogeneousContainerLogs(fixture))
	}
	if _, err := os.Stat(completion); err != nil {
		t.Fatalf("autonomous heterogeneous-agent workflow did not complete: %v\n%s", err, heterogeneousContainerLogs(fixture))
	}
	waitForHeterogeneousQuiescence(t, fixture, 2*time.Minute)
	for _, name := range fixture.NodeNames {
		runDockerTestCommand(t, "rm", "-f", prefix+"-"+name)
	}
	runHeterogeneousVerifierContainer(t, image, fixture)
}

func TestAutonomousHeterogeneousAgentVerifier(t *testing.T) {
	if os.Getenv("GRID_AUTONOMOUS_HETEROGENEOUS_VERIFY") != "1" {
		t.Skip("autonomous heterogeneous-agent read-only verifier helper")
	}
	verifyHeterogeneousContainerFixture(t, os.Getenv("GRID_AUTONOMOUS_FIXTURE"))
}

// prepareHeterogeneousContainerFixture reuses the established order workflow,
// routes, identities, and disruption configuration, then replaces only the
// complete-node build layer. This keeps the scenario identical while avoiding
// a second hand-maintained workflow controller in the test code.
func prepareHeterogeneousContainerFixture(t *testing.T, root, prefix, runtimePath string) heterogeneousFixture {
	t.Helper()
	base := prepareAutonomousContainerFixture(t, root, autonomousModeGoNodesGoReducers, prefix)
	ctx := context.Background()
	store, err := OpenDirectoryStore(filepath.Join(root, "build-store"))
	if err != nil {
		t.Fatal(err)
	}
	protocols, err := BootstrapNodeV2Protocols(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	sources, err := BootstrapLibgridSourcesV2(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := BootstrapTargets(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	nativeToolchain, err := BootstrapGoNodeToolchain(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	wasiToolchain, err := BootstrapWASINodeToolchain(ctx, store, runtimePath)
	if err != nil {
		t.Fatal(err)
	}
	runtimeBytes, err := os.ReadFile(runtimePath)
	if err != nil {
		t.Fatal(err)
	}
	writeAutonomousFile(t, filepath.Join(root, "tools", "wasmtime"), runtimeBytes, 0o755)

	manifest := heterogeneousManifest{
		Format: "grid-autonomous-heterogeneous-fixture/v1", Mode: autonomousModeHeterogeneousAgents,
		Program: base.Manifest.Program, ISA: base.Manifest.ISA, Run: base.Manifest.Run,
		ExpectedResult: base.Manifest.ExpectedResult,
	}
	additionalTransferCIDs := []cid.Cid{sources.Node.CID, sources.Node.Source}
	for index, oldNode := range base.Manifest.Nodes {
		implementation := mustAutonomousCID(t, oldNode.Implementation)
		implementationReceipt := mustAutonomousCID(t, oldNode.ImplementationReceipt)
		serviceModule := cid.Undef
		if oldNode.Kind == "service" {
			serviceName := strings.TrimPrefix(oldNode.Name, "service-")
			serviceModule = sources.Services["service."+serviceName].CID
			serviceBuild, buildErr := CompileServiceTarget(ctx, store, ServiceTargetBuildRequest{
				Module: serviceModule, Backend: targets.GoSource, Target: targets.GoPortable,
			})
			if buildErr != nil {
				t.Fatalf("compile version 2 service implementation %s: %v", oldNode.Name, buildErr)
			}
			implementation, implementationReceipt = serviceBuild.Artifact, serviceBuild.Receipt
			module := sources.Services["service."+serviceName]
			additionalTransferCIDs = append(additionalTransferCIDs,
				module.CID, module.Source, serviceBuild.Artifact, serviceBuild.Receipt,
				serviceBuild.Source, serviceBuild.SourceMap,
			)
		}
		target, toolchain := protocols.LinuxAMD64, nativeToolchain
		if index%2 == 0 {
			target, toolchain = protocols.WASIP1, wasiToolchain
		}
		request := NodeBuildRequest{
			Program: mustAutonomousCID(t, base.Manifest.Program), ISA: mustAutonomousCID(t, base.Manifest.ISA),
			Subject: mustAutonomousCID(t, oldNode.Subject), Implementation: implementation,
			ServiceModule: serviceModule, Libgrid: sources.Node.CID,
			Mode: NodeBuildMode(oldNode.Kind), Backend: protocols.GoBackend,
			Target: target, Toolchain: toolchain,
		}
		build, buildErr := CompileNode(ctx, store, request)
		if buildErr != nil {
			t.Fatalf("compile complete node %s: %v", oldNode.Name, buildErr)
		}
		record := retainHeterogeneousNode(
			t, ctx, root, store, oldNode, build, implementationReceipt, toolchain,
		)
		manifest.Nodes = append(manifest.Nodes, record)
	}
	writeHeterogeneousBootstrap(t, ctx, root, store, additionalTransferCIDs)
	for _, node := range manifest.Nodes {
		path := filepath.Join(root, "config", node.Name+".json")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var config autonomousConfig
		if err := json.Unmarshal(data, &config); err != nil {
			t.Fatal(err)
		}
		config.BootstrapCAR = "/fixture/bootstrap-v2.car"
		config.LauncherDir = ""
		config.RepositoryRoot = ""
		writeAutonomousJSON(t, path, config, 0o600)
	}
	writeAutonomousJSON(t, filepath.Join(root, "heterogeneous-manifest.json"), manifest, 0o600)
	return heterogeneousFixture{Root: root, Prefix: prefix, Manifest: manifest, NodeNames: base.NodeNames}
}

// retainHeterogeneousNode verifies the compiler result through its version 2
// artifact, materializes both checked bundles, and records the independent
// implementation and complete-node target identities used by the verifier.
func retainHeterogeneousNode(
	t *testing.T,
	ctx context.Context,
	root string,
	store Store,
	oldNode autonomousNodeRecord,
	build NodeBuildResult,
	implementationReceipt cid.Cid,
	toolchain cid.Cid,
) heterogeneousNodeRecord {
	t.Helper()
	artifact, err := LoadNodeArtifactV2(ctx, store, build.Artifact)
	if err != nil {
		t.Fatal(err)
	}
	executable, err := LoadNodeFileBundle(ctx, store, build.ExecutableBundle)
	if err != nil {
		t.Fatal(err)
	}
	executableDirectory := filepath.Join(root, "bin-v2", oldNode.Name)
	if err := executable.Materialize(ctx, store, executableDirectory); err != nil {
		t.Fatal(err)
	}
	source, err := LoadNodeFileBundle(ctx, store, build.SourceBundle)
	if err != nil {
		t.Fatal(err)
	}
	if err := source.Materialize(ctx, store, filepath.Join(root, "source-v2", oldNode.Name)); err != nil {
		t.Fatal(err)
	}
	record := autonomousNodeRecord{
		autonomousSourceExportNodeRecord: autonomousSourceExportNodeRecord{
			Name: oldNode.Name, Kind: oldNode.Kind, Subject: artifact.Subject.String(),
			Implementation: artifact.Implementation.String(), ImplementationReceipt: implementationReceipt.String(),
			Artifact: build.Artifact.String(), Receipt: build.Receipt.String(), Source: build.Source.String(),
			SourceMap: build.SourceMap.String(), Executable: build.Executable.String(), Fault: oldNode.Fault,
		},
		NodeBackend: artifact.Backend.String(), NodeTarget: artifact.Target.String(),
	}
	if oldNode.Kind == "role" {
		implementation, loadErr := ResolveRoleTargetArtifact(ctx, store, artifact.Implementation)
		if loadErr != nil {
			t.Fatal(loadErr)
		}
		record.ImplementationBackend = implementation.Backend.String()
		record.ImplementationTarget = implementation.Target.String()
	} else {
		implementation, loadErr := ResolveServiceTargetArtifact(ctx, store, artifact.Implementation)
		if loadErr != nil {
			t.Fatal(loadErr)
		}
		record.ImplementationBackend = implementation.Backend.String()
		record.ImplementationTarget = implementation.Target.String()
	}
	return heterogeneousNodeRecord{
		autonomousNodeRecord: record, Plan: build.Plan.String(), SourceBundle: build.SourceBundle.String(),
		ExecutableBundle: build.ExecutableBundle.String(), Toolchain: toolchain.String(),
	}
}

// writeHeterogeneousBootstrap combines the established launch closure with
// all version 2 modules and implementation artifacts required by complete
// nodes, then writes one checked CARv2 file for independent node import.
func writeHeterogeneousBootstrap(t *testing.T, ctx context.Context, root string, store Store, additional []cid.Cid) {
	t.Helper()
	baseStore := cas.NewMemory()
	base, err := ImportTransferCARv2(ctx, filepath.Join(root, "bootstrap.car"), baseStore)
	if err != nil {
		t.Fatal(err)
	}
	cids := append([]cid.Cid(nil), additional...)
	for _, block := range base.Blocks {
		cids = append(cids, block.CID)
	}
	bundle, err := BuildTransferBundle(ctx, store, base.Root, cids)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteTransferCARv2(ctx, bundle, filepath.Join(root, "bootstrap-v2.car")); err != nil {
		t.Fatal(err)
	}
}

// startHeterogeneousContainer launches the retained artifact selected by the
// manifest. WASI nodes receive only the pinned runtime path in addition to the
// same checked node configuration used by native nodes.
func startHeterogeneousContainer(t *testing.T, image, network string, fixture heterogeneousFixture, name string) {
	t.Helper()
	runtimeRoot := filepath.Join(fixture.Root, "runtime", name)
	for _, directory := range []string{"home", "go-cache"} {
		if err := os.MkdirAll(filepath.Join(runtimeRoot, directory), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	node := heterogeneousNodeByName(t, fixture.Manifest, name)
	arguments := []string{
		"run", "-d", "--name", fixture.Prefix + "-" + name, "--network", network, "--shm-size", "256m",
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--mount", "type=bind,src=" + fixture.Root + ",dst=/fixture,readonly",
		"--mount", "type=bind,src=" + runtimeRoot + ",dst=/runtime",
		"--env", "HOME=/runtime/home", "--env", "GOCACHE=/runtime/go-cache",
		"--entrypoint", "/fixture/bin-v2/" + name + "/node", image,
	}
	protocols, err := NodeV2ProtocolCIDs()
	if err != nil {
		t.Fatal(err)
	}
	if node.NodeTarget == protocols.WASIP1.String() {
		arguments = append(arguments, "-wasmtime", "/fixture/tools/wasmtime")
	}
	arguments = append(arguments, "-config", "/fixture/config/"+name+".json")
	runDockerTestCommand(t, arguments...)
}

// restartHeterogeneousContainer destroys the process boundary and starts the
// same artifact against the same private store without moving or replaying any
// message on the host.
func restartHeterogeneousContainer(t *testing.T, image, network string, fixture heterogeneousFixture, name string) {
	t.Helper()
	runDockerTestCommand(t, "rm", "-f", fixture.Prefix+"-"+name)
	ready := filepath.Join(fixture.Root, "runtime", name, "ready")
	if err := os.Remove(ready); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	startHeterogeneousContainer(t, image, network, fixture, name)
	waitForHeterogeneousReady(t, fixture, name, 3*time.Minute)
}

// waitForHeterogeneousReady observes only the node's deployment marker and
// container liveness; it does not advance workflow state.
func waitForHeterogeneousReady(t *testing.T, fixture heterogeneousFixture, name string, timeout time.Duration) {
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
			t.Fatalf("complete node %s exited before ready: %v\n%s\n%s", name, err, output, heterogeneousContainerLog(fixture, name))
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("complete node %s did not become ready\n%s", name, heterogeneousContainerLog(fixture, name))
}

// waitForHeterogeneousQuiescence requires every independent inbox and outbox
// to remain empty across repeated observations before verification begins.
func waitForHeterogeneousQuiescence(t *testing.T, fixture heterogeneousFixture, timeout time.Duration) {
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
	t.Fatalf("complete nodes did not reach durable queue quiescence\n%s", heterogeneousContainerLogs(fixture))
}

// runHeterogeneousVerifierContainer gives a separate process a read-only
// fixture mount and preserves both its command and output as retained evidence.
func runHeterogeneousVerifierContainer(t *testing.T, image string, fixture heterogeneousFixture) {
	t.Helper()
	arguments := []string{
		"run", "--rm", "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--mount", "type=bind,src=" + fixture.Root + ",dst=/fixture,readonly",
		"--env", "GRID_AUTONOMOUS_HETEROGENEOUS_VERIFY=1", "--env", "GRID_AUTONOMOUS_FIXTURE=/fixture",
		image, "-test.run=^TestAutonomousHeterogeneousAgentVerifier$", "-test.count=1", "-test.v",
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
	report := fmt.Sprintf("status=%s\nexit_code=%d\ncommand=docker %s\n\n%s", status, exitCode, strings.Join(arguments, " "), output)
	if err := os.WriteFile(filepath.Join(fixture.Root, "verifier.log"), []byte(report), 0o600); err != nil {
		t.Fatalf("write heterogeneous verifier evidence: %v", err)
	}
	if runErr != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(arguments, " "), runErr, output)
	}
}

// verifyHeterogeneousContainerFixture reopens every immutable derivation from
// disk, enforces a genuinely mixed complete-node target matrix, and delegates
// runtime and outcome checks without trusting the launcher process.
func verifyHeterogeneousContainerFixture(t *testing.T, root string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "heterogeneous-manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest heterogeneousManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Format != "grid-autonomous-heterogeneous-fixture/v1" ||
		manifest.Mode != autonomousModeHeterogeneousAgents || len(manifest.Nodes) != 11 {
		t.Fatalf("invalid autonomous heterogeneous-agent manifest: %#v", manifest)
	}
	store, err := OpenDirectoryStore(filepath.Join(root, "build-store"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	protocols, err := NodeV2ProtocolCIDs()
	if err != nil {
		t.Fatal(err)
	}
	targetCounts := map[string]int{}
	for _, node := range manifest.Nodes {
		artifact, err := LoadNodeArtifactV2(ctx, store, mustAutonomousCID(t, node.Artifact))
		if err != nil {
			t.Fatalf("load %s version 2 artifact: %v", node.Name, err)
		}
		receipt, err := LoadNodeBuildReceiptV2(ctx, store, mustAutonomousCID(t, node.Receipt))
		if err != nil || !receipt.Artifact.Equals(artifact.CID) {
			t.Fatalf("load %s version 2 receipt: %v", node.Name, err)
		}
		if node.NodeBackend != protocols.GoBackend.String() || !artifact.Backend.Equals(protocols.GoBackend) ||
			node.NodeTarget != artifact.Target.String() {
			t.Fatalf("%s complete-node backend or target differs from manifest", node.Name)
		}
		if !artifact.Target.Equals(protocols.LinuxAMD64) && !artifact.Target.Equals(protocols.WASIP1) {
			t.Fatalf("%s uses unsupported complete-node target %s", node.Name, artifact.Target)
		}
		targetCounts[artifact.Target.KeyString()]++
		verifyHeterogeneousBundleFiles(t, ctx, root, store, node, artifact)
		entries, err := LoadNodeSourceMapV2(ctx, store, artifact.SourceMap)
		if err != nil {
			t.Fatalf("load %s complete source map: %v", node.Name, err)
		}
		mappedLibgrid, mappedImplementation := false, false
		libgrid, err := LoadGridModule(ctx, store, artifact.Libgrid)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			mappedLibgrid = mappedLibgrid || entry.Class == NodeV2SourceGridasm && entry.Source.Equals(libgrid.Source)
			mappedImplementation = mappedImplementation || entry.Class == NodeV2SourceImplementation && entry.Source.Equals(artifact.Implementation)
		}
		if !mappedLibgrid || !mappedImplementation {
			t.Fatalf("%s source map omits libgrid or implementation provenance", node.Name)
		}
		verifyHeterogeneousNodeRuntime(t, ctx, root, node)
	}
	if targetCounts[protocols.LinuxAMD64.KeyString()] == 0 || targetCounts[protocols.WASIP1.KeyString()] == 0 {
		t.Fatalf("complete-node target matrix is not heterogeneous: %v", targetCounts)
	}
	verifyHeterogeneousWorkflowOutcome(t, root, manifest)
	t.Logf("verified autonomous heterogeneous agents: 11 complete native/WASI nodes, 11 forced restarts, no repeated outside action")
}

// verifyHeterogeneousBundleFiles compares each materialized executable byte
// for byte through its CAS identity and checks the target-specific module
// shape promised by the artifact.
func verifyHeterogeneousBundleFiles(
	t *testing.T,
	ctx context.Context,
	root string,
	store Store,
	node heterogeneousNodeRecord,
	artifact NodeArtifactV2,
) {
	t.Helper()
	bundle, err := LoadNodeFileBundle(ctx, store, artifact.ExecutableBundle)
	if err != nil || !bundle.CID.Equals(mustAutonomousCID(t, node.ExecutableBundle)) {
		t.Fatalf("load %s executable bundle: %v", node.Name, err)
	}
	for _, file := range bundle.Files {
		path := filepath.Join(root, "bin-v2", node.Name, filepath.FromSlash(file.Path))
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		blockCID, err := gridwire.RawCID(data)
		if err != nil || !blockCID.Equals(file.Content) {
			t.Fatalf("%s executable file %s differs from CAS", node.Name, file.Path)
		}
	}
	protocols, err := NodeV2ProtocolCIDs()
	if err != nil {
		t.Fatal(err)
	}
	modulePath := filepath.Join(root, "bin-v2", node.Name, generatedNodeWASMPath)
	module, moduleErr := os.ReadFile(modulePath)
	if artifact.Target.Equals(protocols.WASIP1) {
		if moduleErr != nil || len(module) < 4 || !bytes.Equal(module[:4], []byte{0, 'a', 's', 'm'}) {
			t.Fatalf("%s WASI target has no WebAssembly semantic module: %v", node.Name, moduleErr)
		}
	} else if !errors.Is(moduleErr, os.ErrNotExist) {
		t.Fatalf("%s native target unexpectedly carries a WASI module", node.Name)
	}
}

// verifyHeterogeneousNodeRuntime proves each private store contains its forced
// interruption marker, no pending delivery, and role continuation state.
func verifyHeterogeneousNodeRuntime(t *testing.T, ctx context.Context, root string, node heterogeneousNodeRecord) {
	t.Helper()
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
}

// verifyHeterogeneousWorkflowOutcome checks the final program/run identity and
// exact outside-action ledger counts, making a repeated service call fail the
// proof even when the final business result appears correct.
func verifyHeterogeneousWorkflowOutcome(t *testing.T, root string, manifest heterogeneousManifest) {
	t.Helper()
	completionData, err := os.ReadFile(filepath.Join(root, "runtime", "role-buyer", "completion.json"))
	if err != nil {
		t.Fatal(err)
	}
	var completion map[string]string
	if err := json.Unmarshal(completionData, &completion); err != nil {
		t.Fatal(err)
	}
	if completion["program"] != manifest.Program || completion["run"] != manifest.Run ||
		completion["result"] != manifest.ExpectedResult {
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
}

func heterogeneousNodeByName(t *testing.T, manifest heterogeneousManifest, name string) heterogeneousNodeRecord {
	t.Helper()
	for _, node := range manifest.Nodes {
		if node.Name == name {
			return node
		}
	}
	t.Fatalf("heterogeneous manifest omits %s", name)
	return heterogeneousNodeRecord{}
}

func heterogeneousContainerLog(fixture heterogeneousFixture, name string) string {
	output, err := exec.Command("docker", "logs", fixture.Prefix+"-"+name).CombinedOutput()
	if err != nil {
		return fmt.Sprintf("docker logs failed: %v\n%s", err, output)
	}
	return string(output)
}

func heterogeneousContainerLogs(fixture heterogeneousFixture) string {
	var result strings.Builder
	for _, name := range fixture.NodeNames {
		result.WriteString("\n--- " + name + " ---\n")
		result.WriteString(heterogeneousContainerLog(fixture, name))
	}
	return result.String()
}
