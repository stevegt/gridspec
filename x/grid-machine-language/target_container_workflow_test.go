package gridmachine

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/x/grid-machine-language/targetwire"
)

type fileCountTargetReducer struct {
	target TargetReducer
	path   string

	mu    sync.Mutex
	count int
}

func (reducer *fileCountTargetReducer) ReduceTarget(ctx context.Context, request targetwire.Request) (targetwire.Result, error) {
	reducer.mu.Lock()
	reducer.count++
	err := os.WriteFile(reducer.path, []byte(strconv.Itoa(reducer.count)+"\n"), 0o600)
	reducer.mu.Unlock()
	if err != nil {
		return targetwire.Result{}, err
	}
	return reducer.target.ReduceTarget(ctx, request)
}

func TestGeneratedTargetAgentContainerHelper(t *testing.T) {
	if os.Getenv("GRID_GENERATED_AGENT_HELPER") != "1" {
		t.Skip("generated target agent container helper")
	}
	store, err := OpenDirectoryStore(os.Getenv("GRID_GENERATED_AGENT_STORE"))
	if err != nil {
		t.Fatal(err)
	}
	private, err := os.ReadFile(os.Getenv("GRID_GENERATED_AGENT_KEY"))
	if err != nil {
		t.Fatal(err)
	}
	if len(private) != ed25519.PrivateKeySize {
		t.Fatal("invalid generated target agent private key")
	}
	parse := func(name string) cid.Cid {
		value, err := cid.Parse(os.Getenv(name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return value
	}
	artifact := parse("GRID_GENERATED_AGENT_ARTIFACT")
	target, err := BuildTargetReducer(context.Background(), store, artifact, TargetLauncherOptions{
		Directory:      os.Getenv("GRID_GENERATED_AGENT_LAUNCHERS"),
		RepositoryRoot: "/src",
		Go:             "go",
		Chrome:         "chromium",
		CC:             "cc",
		Clang:          "clang",
		WASMLD:         "wasm-ld",
		AVRGCC:         "avr-gcc",
		SimAVR:         "simavr",
		RustC:          "rustc",
	})
	if err != nil {
		t.Fatal(err)
	}
	counted := &fileCountTargetReducer{target: target, path: os.Getenv("GRID_GENERATED_AGENT_COUNT")}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	daemon := &AgentDaemon{
		Runner: AgentRunner{
			Store: store, PrivateKey: ed25519.PrivateKey(private),
			Artifact: artifact, Reducer: counted,
		},
		Program: parse("GRID_GENERATED_AGENT_PROGRAM"),
		Run:     parse("GRID_GENERATED_AGENT_RUN"),
		Role:    parse("GRID_GENERATED_AGENT_ROLE"),
	}
	if err := os.WriteFile(os.Getenv("GRID_GENERATED_AGENT_READY"), []byte(listener.Addr().String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := daemon.Serve(context.Background(), listener); err != nil {
		t.Fatal(err)
	}
}

func startGeneratedTargetAgentContainer(
	t *testing.T,
	image, role, root string,
	store *DirectoryStore,
	keyPath string,
	fixture generatedWorkflowFixture,
) *daemonProcess {
	t.Helper()
	serial := daemonProcessSerial.Add(1)
	roleRoot := filepath.Join(root, "container-runtime", role)
	launcherRoot := filepath.Join(roleRoot, "launchers")
	home := filepath.Join(roleRoot, "home")
	goCache := filepath.Join(roleRoot, "go-cache")
	ready := filepath.Join(roleRoot, "ready")
	count := filepath.Join(roleRoot, "target-calls")
	for _, directory := range []string{launcherRoot, home, goCache} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	containerName := fmt.Sprintf("gridspec-generated-%s-%d", role, serial)
	arguments := []string{
		"run", "--rm", "--name", containerName,
		"--network", "host", "--shm-size", "256m",
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--mount", "type=bind,src=" + root + ",dst=" + root,
		"--env", "HOME=" + home,
		"--env", "GOCACHE=" + goCache,
		"--env", "GOMODCACHE=/go/pkg/mod",
		"--env", "GOTOOLCHAIN=local",
		"--env", "GRID_GENERATED_AGENT_HELPER=1",
		"--env", "GRID_GENERATED_AGENT_STORE=" + store.Root(),
		"--env", "GRID_GENERATED_AGENT_KEY=" + keyPath,
		"--env", "GRID_GENERATED_AGENT_PROGRAM=" + fixture.workflow.Image.Descriptor.String(),
		"--env", "GRID_GENERATED_AGENT_RUN=" + fixture.run.String(),
		"--env", "GRID_GENERATED_AGENT_ROLE=" + fixture.workflow.Roles[role].CID.String(),
		"--env", "GRID_GENERATED_AGENT_ARTIFACT=" + fixture.artifacts[role].String(),
		"--env", "GRID_GENERATED_AGENT_LAUNCHERS=" + launcherRoot,
		"--env", "GRID_GENERATED_AGENT_READY=" + ready,
		"--env", "GRID_GENERATED_AGENT_COUNT=" + count,
		image,
		"-test.run=^TestGeneratedTargetAgentContainerHelper$", "-test.count=1", "-test.v",
	}
	command := exec.Command("docker", arguments...)
	output := new(bytes.Buffer)
	command.Stdout, command.Stderr = output, output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	wait := make(chan error, 1)
	go func() { wait <- command.Wait() }()
	process := &daemonProcess{
		command: command, wait: wait, output: output, containerName: containerName,
	}
	t.Cleanup(func() { process.stop() })
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(ready); err == nil {
			process.address = string(bytes.TrimSpace(data))
			return process
		}
		select {
		case err := <-wait:
			t.Fatalf("generated target agent %s exited before ready: %v\n%s", role, err, output.String())
		default:
		}
		time.Sleep(25 * time.Millisecond)
	}
	process.stop()
	t.Fatalf("generated target agent %s did not become ready\n%s", role, output.String())
	return nil
}

// TestContainerizedGeneratedReducerConformance proves that every generated
// role reducer can participate in the complete workflow while a host test
// process routes activations, supplies capabilities, and simulates services.
// It is deliberately not an autonomous-node deployment test.
func TestContainerizedGeneratedReducerConformance(t *testing.T) {
	image := os.Getenv("GRID_GENERATED_AGENT_CONTAINER_IMAGE")
	if image == "" {
		t.Skip("set GRID_GENERATED_AGENT_CONTAINER_IMAGE to run all generated targets in six role containers")
	}
	ctx := context.Background()
	fixture := prepareGeneratedWorkflowFixture(t, ctx, false)
	reference := runGeneratedWorkflowScenario(t, ctx, fixture, filepath.Join(t.TempDir(), "reference"), false)
	generated := runContainerizedGeneratedWorkflowScenario(t, ctx, fixture, t.TempDir(), image)
	assertGeneratedWorkflowResultsEqual(t, reference, generated)
}

func runContainerizedGeneratedWorkflowScenario(
	t *testing.T,
	ctx context.Context,
	fixture generatedWorkflowFixture,
	root, image string,
) generatedWorkflowResult {
	t.Helper()
	roleNames := []string{"buyer", "accounting", "manufacturer", "inspector", "carrier-a", "carrier-b"}
	stores := make(map[string]*DirectoryStore, len(roleNames))
	processes := make(map[string]*daemonProcess, len(roleNames))
	countPaths := make(map[string]string, len(roleNames))
	for _, name := range roleNames {
		store, err := OpenDirectoryStore(filepath.Join(root, "agents", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := ImportTransferBundle(ctx, fixture.initialBundle, store); err != nil {
			t.Fatal(err)
		}
		keyPath := filepath.Join(root, "keys", name)
		if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(keyPath, fixture.privateKeys[name], 0o600); err != nil {
			t.Fatal(err)
		}
		stores[name] = store
		processes[name] = startGeneratedTargetAgentContainer(t, image, name, root, store, keyPath, fixture)
		countPaths[name] = filepath.Join(root, "container-runtime", name, "target-calls")
	}
	controllerStore, err := OpenDirectoryStore(filepath.Join(root, "controller"))
	if err != nil {
		t.Fatal(err)
	}
	controllerPrivate := deterministicPrivateKey("generated-target/controller")
	roleNameByCID := make(map[string]string, len(fixture.workflow.Roles))
	for name, role := range fixture.workflow.Roles {
		roleNameByCID[role.CID.KeyString()] = name
	}

	result := generatedWorkflowResult{
		EffectCalls: make(map[string]int), Visited: make(map[string]int), Heads: make(map[string]string),
	}
	currentRole := "buyer"
	delivery := AgentDelivery{Request: AgentRunRequest{
		Program: fixture.workflow.Image.Descriptor, Run: fixture.run,
		Role: fixture.workflow.Roles[currentRole].CID, Clock: 1,
	}}
	clock := int64(1)
	for activation := 0; activation < 80; activation++ {
		attempt, cancel := context.WithTimeout(ctx, 90*time.Second)
		response, err := SendAgentDelivery(attempt, processes[currentRole].address, delivery)
		cancel()
		if err != nil {
			t.Fatalf("run containerized %s activation %d: %v\n%s", currentRole, activation, err, processes[currentRole].output.String())
		}
		runResult := response.Result
		result.Visited[currentRole]++
		result.Records = append(result.Records, generatedWorkflowRecord{
			Role: currentRole, Incoming: optionalCIDText(delivery.Request.Incoming),
			IncomingSignature: optionalCIDText(delivery.Request.IncomingSignature),
			Capability:        optionalCIDText(delivery.Request.Capability), Kind: runResult.Outcome.Kind,
			PC: optionalCIDText(runResult.Outcome.PC), NextPC: optionalCIDText(runResult.Outcome.NextPC),
			State: optionalCIDText(runResult.Outcome.State), Continuation: optionalCIDText(runResult.Outcome.Continuation),
			OutcomeMessage: optionalCIDText(runResult.Outcome.Message), Message: optionalCIDText(runResult.Message),
			NextRole: optionalCIDText(runResult.Outcome.Role), Protocol: optionalCIDText(runResult.Outcome.Protocol),
			Payload: optionalCIDText(runResult.Outcome.Payload), Result: optionalCIDText(runResult.Outcome.Result),
			Transition: runResult.Transition.String(), Acceptance: runResult.Acceptance.String(),
		})
		clock++
		if runResult.Outcome.Kind == ISAActionHalt {
			result.Final = runResult
			break
		}
		switch runResult.Outcome.Kind {
		case ISAActionHandoff:
			nextRole, found := roleNameByCID[runResult.Outcome.Role.KeyString()]
			if !found {
				t.Fatalf("unknown target role %s", runResult.Outcome.Role)
			}
			currentRole = nextRole
			delivery = AgentDelivery{Request: AgentRunRequest{
				Program: fixture.workflow.Image.Descriptor, Run: fixture.run,
				Role: fixture.workflow.Roles[currentRole].CID, Incoming: runResult.Message, Clock: clock,
			}, Bundle: response.Bundle}
		case ISAActionRequest:
			if err := ImportTransferBundle(ctx, response.Bundle, controllerStore); err != nil {
				t.Fatal(err)
			}
			effect, err := LoadSideEffectProtocol(ctx, controllerStore, runResult.Outcome.Protocol)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := VerifySideEffectRequestAcceptance(ctx, controllerStore, runResult.Message, runResult.Acceptance); err != nil {
				t.Fatal(err)
			}
			grant, err := IssueCapabilityToken(
				ctx, controllerStore, controllerPrivate, fixture.agentKeys[currentRole], effect.CapabilityClass,
				fixture.run, effect.CID, clock-1, clock+10,
			)
			if err != nil {
				t.Fatal(err)
			}
			result.EffectCalls[effect.Name]++
			status := SideEffectSuccess
			if effect.Name == "inspect" && result.EffectCalls[effect.Name] == 1 {
				status = SideEffectFailed
			}
			if effect.Name == "carrier-b-deliver" {
				status = SideEffectUnknown
			}
			payloadValue := Null()
			if effect.Name == "carrier-a-quote" {
				payloadValue = Int(20)
			}
			if effect.Name == "carrier-b-quote" {
				payloadValue = Int(15)
			}
			payload, err := PutISAValue(ctx, controllerStore, fixture.workflow, payloadValue)
			if err != nil {
				t.Fatal(err)
			}
			reply, signature, err := CreateSignedSideEffectReply(
				ctx, controllerStore, controllerPrivate, grant.Signature, runResult.Acceptance,
				runResult.Message, status, payload, clock,
			)
			if err != nil {
				t.Fatal(err)
			}
			delivery = AgentDelivery{Request: AgentRunRequest{
				Program: fixture.workflow.Image.Descriptor, Run: fixture.run,
				Role: fixture.workflow.Roles[currentRole].CID, Incoming: reply,
				IncomingSignature: signature, Capability: grant.Signature, Clock: clock,
			}, Bundle: buildNetworkTestBundle(t, ctx, controllerStore, signature, grant.Signature)}
		default:
			t.Fatalf("unexpected workflow outcome %q", runResult.Outcome.Kind)
		}
	}
	if result.Final.Outcome.Kind != ISAActionHalt || !result.Final.Outcome.Result.Equals(fixture.workflow.Results["complete"]) {
		t.Fatalf("workflow final outcome = %#v", result.Final.Outcome)
	}
	for name, want := range map[string]int{
		"reserve-funds": 1, "manufacture": 2, "inspect": 2,
		"carrier-a-quote": 1, "carrier-b-quote": 1, "carrier-b-deliver": 1,
		"carrier-b-status": 1, "settle-payment": 1,
	} {
		if result.EffectCalls[name] != want {
			t.Fatalf("%s calls = %d, want %d", name, result.EffectCalls[name], want)
		}
	}
	for _, name := range roleNames {
		if result.Visited[name] == 0 {
			t.Fatalf("containerized role %s never executed", name)
		}
		data, err := os.ReadFile(countPaths[name])
		if err != nil {
			t.Fatalf("read %s generated target count: %v\n%s", name, err, processes[name].output.String())
		}
		calls, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil || calls == 0 {
			t.Fatalf("containerized role %s generated target calls = %q: %v", name, data, err)
		}
		t.Logf("containerized role %s generated target calls: %d", name, calls)
		head, err := stores[name].ReadAcceptedHead(ctx)
		if err != nil || !head.Defined() {
			t.Fatalf("role %s accepted head = %s: %v", name, head, err)
		}
		result.Heads[name] = head.String()
	}
	finalState, err := getState(ctx, stores["buyer"], fixture.workflow.Builtins.Kernel.Protocols, result.Final.Outcome.State)
	if err != nil {
		t.Fatal(err)
	}
	selected := finalState.Data["selected-carrier"]
	if selected.Kind != ValueCID || !selected.CID.Equals(fixture.workflow.Roles["carrier-b"].CID) {
		t.Fatalf("buyer selected %#v, want carrier-b", selected)
	}
	result.FinalState = finalState
	t.Logf("containerized workflow matched business assertions: %d activations, %d roles, %d outside-service kinds",
		len(result.Records), len(result.Visited), len(result.EffectCalls))
	return result
}
