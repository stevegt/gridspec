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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
)

var daemonProcessSerial atomic.Uint64

func TestAgentDaemonProcessHelper(t *testing.T) {
	if os.Getenv("GRID_AGENT_DAEMON_HELPER") != "1" {
		t.Skip("daemon process helper")
	}
	store, err := OpenDirectoryStore(os.Getenv("GRID_AGENT_DAEMON_STORE"))
	if err != nil {
		t.Fatal(err)
	}
	private, err := os.ReadFile(os.Getenv("GRID_AGENT_DAEMON_KEY"))
	if err != nil {
		t.Fatal(err)
	}
	if len(private) != ed25519.PrivateKeySize {
		t.Fatal("invalid daemon private key")
	}
	parse := func(name string) cid.Cid {
		value, err := cid.Parse(os.Getenv(name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return value
	}
	listener, err := net.Listen("tcp", os.Getenv("GRID_AGENT_DAEMON_LISTEN"))
	if err != nil {
		t.Fatal(err)
	}
	daemon := &AgentDaemon{
		Runner:  AgentRunner{Store: store, PrivateKey: ed25519.PrivateKey(private)},
		Program: parse("GRID_AGENT_DAEMON_PROGRAM"),
		Run:     parse("GRID_AGENT_DAEMON_RUN"),
		Role:    parse("GRID_AGENT_DAEMON_ROLE"),
	}
	if os.Getenv("GRID_AGENT_DAEMON_CRASH_AFTER_ACCEPT") == "1" {
		daemon.AfterAccept = func(AgentRunResult) error {
			os.Exit(86)
			return nil
		}
	}
	if err := os.WriteFile(os.Getenv("GRID_AGENT_DAEMON_READY"), []byte(listener.Addr().String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := daemon.Serve(context.Background(), listener); err != nil {
		t.Fatal(err)
	}
}

type daemonProcess struct {
	command       *exec.Cmd
	wait          <-chan error
	address       string
	output        *bytes.Buffer
	containerName string
}

func startDaemonProcess(t *testing.T, store *DirectoryStore, keyPath string, workflow OrderWorkflow, run cid.Cid, role string, crashAfterAccept bool, root string) *daemonProcess {
	t.Helper()
	serial := daemonProcessSerial.Add(1)
	ready := filepath.Join(root, fmt.Sprintf("daemon-%s-%d.ready", role, serial))
	image := os.Getenv("GRID_AGENT_CONTAINER_IMAGE")
	var command *exec.Cmd
	containerName := ""
	if image == "" {
		command = exec.Command(os.Args[0], "-test.run=^TestAgentDaemonProcessHelper$")
		command.Env = append(os.Environ(),
			"GRID_AGENT_DAEMON_HELPER=1",
			"GRID_AGENT_DAEMON_STORE="+store.Root(),
			"GRID_AGENT_DAEMON_KEY="+keyPath,
			"GRID_AGENT_DAEMON_PROGRAM="+workflow.Image.Descriptor.String(),
			"GRID_AGENT_DAEMON_RUN="+run.String(),
			"GRID_AGENT_DAEMON_ROLE="+workflow.Roles[role].CID.String(),
			"GRID_AGENT_DAEMON_LISTEN=127.0.0.1:0",
			"GRID_AGENT_DAEMON_READY="+ready,
		)
		if crashAfterAccept {
			command.Env = append(command.Env, "GRID_AGENT_DAEMON_CRASH_AFTER_ACCEPT=1")
		}
	} else {
		containerName = fmt.Sprintf("gridspec-agent-%s-%d", role, serial)
		arguments := []string{
			"run", "--rm", "--name", containerName, "--network", "host",
			"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
			"--mount", "type=bind,src=" + root + ",dst=" + root,
			image,
			"-store=" + store.Root(), "-key=" + keyPath,
			"-program=" + workflow.Image.Descriptor.String(), "-run=" + run.String(),
			"-role=" + workflow.Roles[role].CID.String(), "-listen=127.0.0.1:0",
			"-ready-file=" + ready,
		}
		if crashAfterAccept {
			arguments = append(arguments, "-test-crash-after-accept")
		}
		command = exec.Command("docker", arguments...)
	}
	output := new(bytes.Buffer)
	command.Stdout, command.Stderr = output, output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	wait := make(chan error, 1)
	go func() { wait <- command.Wait() }()
	process := &daemonProcess{command: command, wait: wait, output: output, containerName: containerName}
	t.Cleanup(func() { process.stop() })
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(ready); err == nil {
			process.address = string(bytes.TrimSpace(data))
			return process
		}
		select {
		case err := <-wait:
			t.Fatalf("daemon %s exited before ready: %v\n%s", role, err, output.String())
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	process.stop()
	t.Fatalf("daemon %s did not become ready\n%s", role, output.String())
	return nil
}

func (process *daemonProcess) stop() {
	if process == nil || process.command == nil || process.command.Process == nil {
		return
	}
	if process.containerName != "" {
		_ = exec.Command("docker", "rm", "-f", process.containerName).Run()
	} else {
		_ = process.command.Process.Kill()
	}
	select {
	case <-process.wait:
	case <-time.After(5 * time.Second):
	}
	process.command = nil
}

func TestOrderWorkflowAcrossNetworkedAgentDaemons(t *testing.T) {
	ctx := context.Background()
	source := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	order, err := putOrderRaw(ctx, source, "order/network-parcel-7")
	if err != nil {
		t.Fatal(err)
	}
	initialState, err := PutOrderInitialState(ctx, source, workflow, order)
	if err != nil {
		t.Fatal(err)
	}
	roleNames := []string{"buyer", "accounting", "manufacturer", "inspector", "carrier-a", "carrier-b"}
	privateKeys := make(map[string]ed25519.PrivateKey)
	agentKeys := make(map[string]cid.Cid)
	bindings := make([]RoleBinding, 0, len(roleNames))
	for _, name := range roleNames {
		private := deterministicPrivateKey("network-agent/" + name)
		agent, err := PutAgentPublicKey(ctx, source, private.Public().(ed25519.PublicKey))
		if err != nil {
			t.Fatal(err)
		}
		privateKeys[name], agentKeys[name] = private, agent
		bindings = append(bindings, RoleBinding{Role: workflow.Roles[name].CID, Agent: agent})
	}
	nonce, err := putOrderRaw(ctx, source, "run/network/order/parcel-7")
	if err != nil {
		t.Fatal(err)
	}
	run, err := PutISARunContext(ctx, source, ISARunContext{
		Nonce: nonce, Program: workflow.Image.Descriptor, InitialState: initialState, Roles: bindings,
	})
	if err != nil {
		t.Fatal(err)
	}
	closure, err := WorkflowClosureCIDs(ctx, source, run.CID)
	if err != nil {
		t.Fatal(err)
	}
	initialBundle, err := BuildTransferBundle(ctx, source, run.CID, closure)
	if err != nil {
		t.Fatal(err)
	}

	testRoot := t.TempDir()
	stores := make(map[string]*DirectoryStore)
	keyPaths := make(map[string]string)
	outboxes := make(map[string]*AgentOutbox)
	processes := make(map[string]*daemonProcess)
	for _, name := range roleNames {
		store, err := OpenDirectoryStore(filepath.Join(testRoot, "agents", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := ImportTransferBundle(ctx, initialBundle, store); err != nil {
			t.Fatal(err)
		}
		keyPath := filepath.Join(testRoot, "keys", name)
		if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(keyPath, privateKeys[name], 0o600); err != nil {
			t.Fatal(err)
		}
		outbox, err := OpenAgentOutbox(filepath.Join(store.Root(), "network-outbox"))
		if err != nil {
			t.Fatal(err)
		}
		stores[name], keyPaths[name], outboxes[name] = store, keyPath, outbox
		processes[name] = startDaemonProcess(t, store, keyPath, workflow, run.CID, name, name == "manufacturer", testRoot)
		machine, err := LoadISAProgram(ctx, store, workflow.Image.Descriptor)
		if err != nil {
			t.Fatal(err)
		}
		if !machine.descriptor.ISA.Equals(workflow.Builtins.ISA) {
			t.Fatalf("%s loaded ISA %s, want %s", name, machine.descriptor.ISA, workflow.Builtins.ISA)
		}
	}
	controllerStore, err := OpenDirectoryStore(filepath.Join(testRoot, "controller"))
	if err != nil {
		t.Fatal(err)
	}
	controllerOutbox, err := OpenAgentOutbox(filepath.Join(controllerStore.Root(), "network-outbox"))
	if err != nil {
		t.Fatal(err)
	}
	controllerPrivate := deterministicPrivateKey("network-controller")

	roleNameByCID := make(map[string]string)
	for name, role := range workflow.Roles {
		roleNameByCID[role.CID.KeyString()] = name
	}
	initial := AgentDelivery{Request: AgentRunRequest{
		Program: workflow.Image.Descriptor, Run: run.CID, Role: workflow.Roles["buyer"].CID, Clock: 1,
	}}
	initial, _, err = normalizeAgentDelivery(initial)
	if err != nil {
		t.Fatal(err)
	}
	type raceResult struct {
		response AgentDeliveryResponse
		err      error
	}
	raceResults := make(chan raceResult, 8)
	var race sync.WaitGroup
	for index := 0; index < cap(raceResults); index++ {
		race.Add(1)
		go func() {
			defer race.Done()
			attempt, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			response, err := SendAgentDelivery(attempt, processes["buyer"].address, initial)
			raceResults <- raceResult{response: response, err: err}
		}()
	}
	race.Wait()
	close(raceResults)
	var response AgentDeliveryResponse
	firstCount := 0
	for item := range raceResults {
		if item.err != nil {
			t.Fatal(item.err)
		}
		if !item.response.Duplicate {
			firstCount++
		}
		if !response.Result.Acceptance.Defined() {
			response = item.response
		} else if !response.Result.Acceptance.Equals(item.response.Result.Acceptance) {
			t.Fatal("concurrent duplicate delivery produced different acceptances")
		}
	}
	if firstCount != 1 {
		t.Fatalf("first acknowledgements = %d, want 1", firstCount)
	}
	wrongRetry := initial
	wrongRetry.ID = ""
	wrongRetry.Request.Clock++
	if _, err := SendAgentDelivery(ctx, processes["buyer"].address, wrongRetry); err == nil {
		t.Fatal("changed retry metadata recovered an accepted activation")
	}

	currentRole := "buyer"
	currentDelivery := initial
	clock := int64(1)
	visited := make(map[string]int)
	restarted := make(map[string]int)
	effectCalls := make(map[string]int)
	manufacturerCrashRecovered := false
	unavailabilityChecked := false
	var final AgentRunResult
	for activation := 0; activation < 80; activation++ {
		visited[currentRole]++
		headBefore, err := stores[currentRole].ReadAcceptedHead(ctx)
		if err != nil || !headBefore.Equals(response.Result.Acceptance) {
			t.Fatalf("%s accepted head = %s, response = %s: %v", currentRole, headBefore, response.Result.Acceptance, err)
		}
		processes[currentRole].stop()
		processes[currentRole] = startDaemonProcess(t, stores[currentRole], keyPaths[currentRole], workflow, run.CID, currentRole, false, testRoot)
		restarted[currentRole]++
		headAfter, err := stores[currentRole].ReadAcceptedHead(ctx)
		if err != nil || !headAfter.Equals(headBefore) {
			t.Fatalf("%s restart changed accepted head: %s -> %s: %v", currentRole, headBefore, headAfter, err)
		}
		duplicate, err := SendAgentDelivery(ctx, processes[currentRole].address, currentDelivery)
		if err != nil {
			t.Fatal(err)
		}
		if !duplicate.Duplicate || !duplicate.Result.Acceptance.Equals(response.Result.Acceptance) {
			t.Fatalf("%s did not suppress a duplicate after restart", currentRole)
		}

		result := response.Result
		clock++
		if result.Outcome.Kind == ISAActionHalt {
			final = result
			break
		}
		switch result.Outcome.Kind {
		case ISAActionHandoff:
			nextRole, found := roleNameByCID[result.Outcome.Role.KeyString()]
			if !found {
				t.Fatalf("unknown target role %s", result.Outcome.Role)
			}
			next := AgentDelivery{Request: AgentRunRequest{
				Program: workflow.Image.Descriptor, Run: run.CID, Role: workflow.Roles[nextRole].CID,
				Incoming: result.Message, Clock: clock,
			}, Bundle: response.Bundle}
			id, err := outboxes[currentRole].Queue(next)
			if err != nil {
				t.Fatal(err)
			}
			if nextRole == "accounting" && !unavailabilityChecked {
				processes[nextRole].stop()
				attempt, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
				_, sendErr := outboxes[currentRole].Send(attempt, id, processes[nextRole].address)
				cancel()
				if sendErr == nil {
					t.Fatal("delivery to unavailable accounting daemon succeeded")
				}
				pending, err := outboxes[currentRole].Pending()
				if err != nil || len(pending) != 1 || pending[0] != id {
					t.Fatalf("failed delivery was not retained: %v %v", pending, err)
				}
				outboxes[currentRole], err = OpenAgentOutbox(filepath.Join(stores[currentRole].Root(), "network-outbox"))
				if err != nil {
					t.Fatal(err)
				}
				processes[nextRole] = startDaemonProcess(t, stores[nextRole], keyPaths[nextRole], workflow, run.CID, nextRole, false, testRoot)
				unavailabilityChecked = true
			}
			attempt, cancel := context.WithTimeout(ctx, 20*time.Second)
			nextResponse, sendErr := outboxes[currentRole].Send(attempt, id, processes[nextRole].address)
			cancel()
			if sendErr != nil && nextRole == "manufacturer" && !manufacturerCrashRecovered {
				pending, pendingErr := outboxes[currentRole].Pending()
				if pendingErr != nil || len(pending) != 1 || pending[0] != id {
					t.Fatalf("crashed delivery was not retained: %v %v", pending, pendingErr)
				}
				processes[nextRole].stop()
				processes[nextRole] = startDaemonProcess(t, stores[nextRole], keyPaths[nextRole], workflow, run.CID, nextRole, false, testRoot)
				attempt, cancel = context.WithTimeout(ctx, 20*time.Second)
				nextResponse, sendErr = outboxes[currentRole].Send(attempt, id, processes[nextRole].address)
				cancel()
				if sendErr == nil && !nextResponse.Duplicate {
					t.Fatal("crash-window retry was not recovered as a duplicate")
				}
				manufacturerCrashRecovered = sendErr == nil
			}
			if sendErr != nil {
				t.Fatal(sendErr)
			}
			currentRole, currentDelivery, response = nextRole, next, nextResponse

		case ISAActionRequest:
			if err := ImportTransferBundle(ctx, response.Bundle, controllerStore); err != nil {
				t.Fatal(err)
			}
			effect, err := LoadSideEffectProtocol(ctx, controllerStore, result.Outcome.Protocol)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := VerifySideEffectRequestAcceptance(ctx, controllerStore, result.Message, result.Acceptance); err != nil {
				t.Fatal(err)
			}
			grant, err := IssueCapabilityToken(
				ctx, controllerStore, controllerPrivate, agentKeys[currentRole], effect.CapabilityClass,
				run.CID, effect.CID, clock-1, clock+10,
			)
			if err != nil {
				t.Fatal(err)
			}
			effectCalls[effect.Name]++
			status := SideEffectSuccess
			if effect.Name == "inspect" && effectCalls[effect.Name] == 1 {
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
			payload, err := PutISAValue(ctx, controllerStore, workflow, payloadValue)
			if err != nil {
				t.Fatal(err)
			}
			reply, signature, err := CreateSignedSideEffectReply(
				ctx, controllerStore, controllerPrivate, grant.Signature, result.Acceptance,
				result.Message, status, payload, clock,
			)
			if err != nil {
				t.Fatal(err)
			}
			replyBundle := buildNetworkTestBundle(t, ctx, controllerStore, signature, grant.Signature)
			next := AgentDelivery{Request: AgentRunRequest{
				Program: workflow.Image.Descriptor, Run: run.CID, Role: workflow.Roles[currentRole].CID,
				Incoming: reply, IncomingSignature: signature, Capability: grant.Signature, Clock: clock,
			}, Bundle: replyBundle}
			id, err := controllerOutbox.Queue(next)
			if err != nil {
				t.Fatal(err)
			}
			attempt, cancel := context.WithTimeout(ctx, 20*time.Second)
			nextResponse, err := controllerOutbox.Send(attempt, id, processes[currentRole].address)
			cancel()
			if err != nil {
				t.Fatal(err)
			}
			currentDelivery, response = next, nextResponse

		default:
			t.Fatalf("unexpected outcome %q", result.Outcome.Kind)
		}
	}
	if final.Outcome.Kind != ISAActionHalt || !final.Outcome.Result.Equals(workflow.Results["complete"]) {
		t.Fatalf("workflow final outcome = %s %s", final.Outcome.Kind, final.Outcome.Result)
	}
	if !manufacturerCrashRecovered || !unavailabilityChecked {
		t.Fatalf("network failure checks incomplete: crash=%t unavailable=%t", manufacturerCrashRecovered, unavailabilityChecked)
	}
	for name, want := range map[string]int{
		"reserve-funds": 1, "release-funds": 0,
		"manufacture": 2, "inspect": 2,
		"carrier-a-quote": 1, "carrier-b-quote": 1,
		"carrier-a-deliver": 0, "carrier-b-deliver": 1,
		"carrier-a-status": 0, "carrier-b-status": 1,
		"settle-payment": 1,
	} {
		if effectCalls[name] != want {
			t.Fatalf("%s outside calls = %d, want %d", name, effectCalls[name], want)
		}
	}
	for _, name := range roleNames {
		if visited[name] == 0 || restarted[name] == 0 {
			t.Fatalf("role %s visits=%d restarts=%d", name, visited[name], restarted[name])
		}
		assertUniqueAgentInputs(t, ctx, stores[name], workflow.Image.Descriptor, run.CID, agentKeys[name])
	}
	late, err := SendAgentDelivery(ctx, processes["buyer"].address, initial)
	if err != nil {
		t.Fatal(err)
	}
	if !late.Duplicate || !late.Result.Acceptance.Defined() {
		t.Fatal("late reordered delivery was not suppressed")
	}
	finalState, err := getState(ctx, stores["buyer"], workflow.Builtins.Kernel.Protocols, final.Outcome.State)
	if err != nil {
		t.Fatal(err)
	}
	selected := finalState.Data["selected-carrier"]
	if selected.Kind != ValueCID || !selected.CID.Equals(workflow.Roles["carrier-b"].CID) {
		t.Fatalf("selected carrier = %#v, want carrier-b", selected)
	}
}

func buildNetworkTestBundle(t *testing.T, ctx context.Context, store Store, root cid.Cid, extras ...cid.Cid) TransferBundle {
	t.Helper()
	closure, err := WorkflowClosureCIDs(ctx, store, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, extra := range extras {
		extraClosure, err := WorkflowClosureCIDs(ctx, store, extra)
		if err != nil {
			t.Fatal(err)
		}
		closure = append(closure, extraClosure...)
	}
	bundle, err := BuildTransferBundle(ctx, store, root, closure)
	if err != nil {
		t.Fatal(err)
	}
	return bundle
}

func assertUniqueAgentInputs(t *testing.T, ctx context.Context, store *DirectoryStore, program, run, agent cid.Cid) {
	t.Helper()
	head, err := store.ReadAcceptedHead(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seenAcceptances := make(map[string]struct{})
	seenInputs := make(map[string]struct{})
	for head.Defined() {
		if _, found := seenAcceptances[head.KeyString()]; found {
			t.Fatal("accepted history contains a cycle")
		}
		seenAcceptances[head.KeyString()] = struct{}{}
		signature, err := VerifyCASSignature(ctx, store, head)
		if err != nil {
			t.Fatal(err)
		}
		transition, err := LoadAgentTransition(ctx, store, signature.Object)
		if err != nil {
			t.Fatal(err)
		}
		if !transition.Program.Equals(program) || !transition.Run.Equals(run) || !transition.Agent.Equals(agent) {
			t.Fatal("accepted transition belongs to another program, run, or agent")
		}
		input := "initial"
		if transition.Incoming.Defined() {
			input = transition.Incoming.String()
		}
		if _, found := seenInputs[input]; found {
			t.Fatalf("incoming %s was accepted more than once", input)
		}
		seenInputs[input] = struct{}{}
		head = transition.Previous
	}
}

func TestAgentDeliveryRejectsChangedIDAndBundle(t *testing.T) {
	workflowStore := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(context.Background(), workflowStore)
	if err != nil {
		t.Fatal(err)
	}
	delivery := AgentDelivery{Request: AgentRunRequest{
		Program: workflow.Image.Descriptor, Run: workflow.Image.Descriptor,
		Role: workflow.Roles["buyer"].CID, Clock: 1,
	}}
	normalized, encoded, err := normalizeAgentDelivery(delivery)
	if err != nil {
		t.Fatal(err)
	}
	normalized.ID = fmt.Sprintf("%064d", 1)
	if _, _, err := normalizeAgentDelivery(normalized); err == nil {
		t.Fatal("changed delivery ID was accepted")
	}
	decoded, err := decodeAgentDelivery(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.ID == "" || decoded.Request.Clock != 1 {
		t.Fatal("delivery did not round-trip")
	}
	if strconv.FormatInt(decoded.Request.Clock, 10) != "1" {
		t.Fatal("delivery clock changed")
	}
}
