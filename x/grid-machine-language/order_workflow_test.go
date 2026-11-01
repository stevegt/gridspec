package gridmachine

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
)

type processAgentResult struct {
	Kind         ISAActionKind `json:"kind"`
	PC           string        `json:"pc"`
	State        string        `json:"state"`
	Continuation string        `json:"continuation"`
	Message      string        `json:"message"`
	Role         string        `json:"role"`
	Protocol     string        `json:"protocol"`
	Result       string        `json:"result"`
	Transition   string        `json:"transition"`
	Acceptance   string        `json:"acceptance"`
}

func TestAgentRunnerProcessHelper(t *testing.T) {
	if os.Getenv("GRID_AGENT_HELPER") != "1" {
		t.Skip("process helper")
	}
	store, err := OpenDirectoryStore(os.Getenv("GRID_AGENT_STORE"))
	if err != nil {
		t.Fatal(err)
	}
	private, err := os.ReadFile(os.Getenv("GRID_AGENT_KEY"))
	if err != nil {
		t.Fatal(err)
	}
	parse := func(name string) cid.Cid {
		text := os.Getenv(name)
		if text == "" {
			return cid.Undef
		}
		value, err := cid.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	clock, err := strconv.ParseInt(os.Getenv("GRID_AGENT_CLOCK"), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	result, err := RunAgentOnce(context.Background(), AgentRunner{
		Store: store, PrivateKey: ed25519.PrivateKey(private), Artifact: parse("GRID_AGENT_ARTIFACT"),
	}, AgentRunRequest{
		Program: parse("GRID_AGENT_PROGRAM"), Run: parse("GRID_AGENT_RUN"),
		Role: parse("GRID_AGENT_ROLE"), Incoming: parse("GRID_AGENT_INCOMING"),
		IncomingSignature: parse("GRID_AGENT_INCOMING_SIGNATURE"),
		Capability:        parse("GRID_AGENT_CAPABILITY"), Clock: clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	encoded := processAgentResult{
		Kind: result.Outcome.Kind, PC: result.Outcome.PC.String(), State: result.Outcome.State.String(),
		Continuation: optionalCIDText(result.Outcome.Continuation), Message: optionalCIDText(result.Message),
		Role: optionalCIDText(result.Outcome.Role), Protocol: optionalCIDText(result.Outcome.Protocol),
		Result: optionalCIDText(result.Outcome.Result), Transition: result.Transition.String(),
		Acceptance: result.Acceptance.String(),
	}
	data, err := json.Marshal(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("GRID_AGENT_RESULT"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOrderWorkflowAcrossRestartedAgentProcesses(t *testing.T) {
	ctx := context.Background()
	source := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	order, err := putOrderRaw(ctx, source, "order/parcel-7")
	if err != nil {
		t.Fatal(err)
	}
	initialState, err := PutOrderInitialState(ctx, source, workflow, order)
	if err != nil {
		t.Fatal(err)
	}
	privateKeys := make(map[string]ed25519.PrivateKey)
	agentKeys := make(map[string]cid.Cid)
	bindings := make([]RoleBinding, 0, len(workflow.Roles))
	for _, name := range []string{"buyer", "accounting", "manufacturer", "inspector", "carrier-a", "carrier-b"} {
		private := deterministicPrivateKey("agent/" + name)
		publicCID, err := PutAgentPublicKey(ctx, source, private.Public().(ed25519.PublicKey))
		if err != nil {
			t.Fatal(err)
		}
		privateKeys[name], agentKeys[name] = private, publicCID
		bindings = append(bindings, RoleBinding{Role: workflow.Roles[name].CID, Agent: publicCID})
	}
	nonce, err := putOrderRaw(ctx, source, "run/order/parcel-7")
	if err != nil {
		t.Fatal(err)
	}
	run, err := PutISARunContext(ctx, source, ISARunContext{
		Nonce: nonce, Program: workflow.Image.Descriptor, InitialState: initialState, Roles: bindings,
	})
	if err != nil {
		t.Fatal(err)
	}
	targets, err := TargetCIDs()
	if err != nil {
		t.Fatal(err)
	}
	targetByRole := map[string]struct{ backend, target cid.Cid }{
		"buyer":        {targets.BrowserJS, targets.BrowserES2022},
		"accounting":   {targets.FreestandingC, targets.NativeC11},
		"manufacturer": {targets.FreestandingC, targets.WASM32},
		"inspector":    {targets.FreestandingC, targets.AVR},
		"carrier-a":    {targets.BrowserJS, targets.BrowserES2022},
		"carrier-b":    {targets.FreestandingC, targets.NativeC11},
	}
	artifacts := make(map[string]cid.Cid, len(targetByRole))
	targetClosure := make([]cid.Cid, 0)
	for name, selection := range targetByRole {
		build, err := CompileRoleArtifact(ctx, source, TargetBuildRequest{
			Program: workflow.Image.Descriptor, Role: workflow.Roles[name].CID,
			Backend: selection.backend, Target: selection.target,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := build.Materialize(ctx, source); err != nil {
			t.Fatal(err)
		}
		artifacts[name] = build.Artifact
		targetClosure = append(targetClosure, build.Required...)
		for _, block := range build.Blocks {
			targetClosure = append(targetClosure, block.CID)
		}
	}

	testRoot := t.TempDir()
	stores := make(map[string]*DirectoryStore)
	keyPaths := make(map[string]string)
	initialClosure, err := WorkflowClosureCIDs(ctx, source, run.CID)
	if err != nil {
		t.Fatal(err)
	}
	initialClosure = uniqueSortedCIDs(append(initialClosure, targetClosure...))
	t.Logf("initial workflow closure: %d blocks", len(initialClosure))
	initialBundle, err := BuildTransferBundle(ctx, source, run.CID, initialClosure)
	if err != nil {
		t.Fatal(err)
	}
	initialCAR := filepath.Join(testRoot, "initial.car")
	if err := WriteTransferCARv2(ctx, initialBundle, initialCAR); err != nil {
		t.Fatal(err)
	}
	for name, private := range privateKeys {
		store, err := OpenDirectoryStore(filepath.Join(testRoot, "agents", name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ImportTransferCARv2(ctx, initialCAR, store); err != nil {
			t.Fatal(err)
		}
		keyPath := filepath.Join(testRoot, "keys", name)
		if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(keyPath, private, 0o600); err != nil {
			t.Fatal(err)
		}
		stores[name], keyPaths[name] = store, keyPath
	}

	roleNameByCID := make(map[string]string)
	for name, role := range workflow.Roles {
		roleNameByCID[role.CID.KeyString()] = name
	}
	currentRole := "buyer"
	var incoming, incomingSignature, capability cid.Cid
	visited := make(map[string]int)
	clock := int64(1)
	controllerStore, err := OpenDirectoryStore(filepath.Join(testRoot, "controller"))
	if err != nil {
		t.Fatal(err)
	}
	controllerPrivate := deterministicPrivateKey("controller")
	effectCalls := make(map[string]int)
	var final processAgentResult
	replayChecked := false
	wrongCapabilityChecked := false
	wrongHandoffChecked := false
	wrongRequestAcceptanceChecked := false
	runAgentProcessExpectFailure(
		t, stores["buyer"], keyPaths["buyer"], workflow, run.CID, "accounting", artifacts["accounting"],
		cid.Undef, cid.Undef, cid.Undef, clock, testRoot, "not bound",
	)
	genericFallbackChecked := false
	for activation := 0; activation < 80; activation++ {
		artifact := artifacts[currentRole]
		if !genericFallbackChecked && incoming.Defined() {
			artifact = cid.Undef
			genericFallbackChecked = true
		}
		result := runAgentProcess(t, stores[currentRole], keyPaths[currentRole], workflow, run.CID, currentRole, artifact, incoming, incomingSignature, capability, clock, testRoot)
		if incoming.Defined() && !replayChecked {
			runAgentProcessExpectFailure(t, stores[currentRole], keyPaths[currentRole], workflow, run.CID, currentRole, artifacts[currentRole], incoming, incomingSignature, capability, clock, testRoot, "already accepted")
			replayChecked = true
		}
		visited[currentRole]++
		clock++
		if result.Kind == ISAActionHalt {
			final = result
			break
		}
		message := mustCIDText(t, result.Message)
		switch result.Kind {
		case ISAActionHandoff:
			targetRole := mustCIDText(t, result.Role)
			nextRole, found := roleNameByCID[targetRole.KeyString()]
			if !found {
				t.Fatalf("unknown target role %s", targetRole)
			}
			if !wrongHandoffChecked {
				attackerPrivate := deterministicPrivateKey("unbound-handoff-signer")
				attacker, err := PutAgentPublicKey(ctx, stores[currentRole], attackerPrivate.Public().(ed25519.PublicKey))
				if err != nil {
					t.Fatal(err)
				}
				maliciousLimits, err := PutExecutionLimits(ctx, stores[currentRole], DefaultISALimits())
				if err != nil {
					t.Fatal(err)
				}
				malicious, err := PutAgentTransition(ctx, stores[currentRole], AgentTransition{
					Agent: attacker, Role: workflow.Roles[currentRole].CID,
					Program: workflow.Image.Descriptor, Run: run.CID,
					PC: mustCIDText(t, result.PC), StateBefore: initialState,
					Outcome: ISAActionHandoff, StateAfter: mustCIDText(t, result.State),
					Continuation: mustCIDText(t, result.Continuation), Limits: maliciousLimits.CID, Clock: clock - 1,
				})
				if err != nil {
					t.Fatal(err)
				}
				maliciousAcceptance, err := SignAgentTransition(ctx, stores[currentRole], attackerPrivate, malicious)
				if err != nil {
					t.Fatal(err)
				}
				maliciousHandoff, err := PutRoleHandoffMessage(
					ctx, stores[currentRole], workflow.Image.Descriptor, run.CID,
					maliciousAcceptance.CID, mustCIDText(t, result.Continuation), targetRole,
				)
				if err != nil {
					t.Fatal(err)
				}
				deliverWorkflowCAR(t, ctx, stores[currentRole], stores[nextRole], maliciousHandoff, cid.Undef, testRoot, activation+300)
				runAgentProcessExpectFailure(
					t, stores[nextRole], keyPaths[nextRole], workflow, run.CID, nextRole, artifacts[nextRole],
					maliciousHandoff, cid.Undef, cid.Undef, clock, testRoot, "handoff acceptance is invalid",
				)
				wrongHandoffChecked = true
			}
			deliverWorkflowCAR(t, ctx, stores[currentRole], stores[nextRole], message, cid.Undef, testRoot, activation)
			currentRole = nextRole
			incoming, incomingSignature, capability = message, cid.Undef, cid.Undef
		case ISAActionRequest:
			effectCID := mustCIDText(t, result.Protocol)
			requestAcceptance := mustCIDText(t, result.Acceptance)
			effect, err := LoadSideEffectProtocol(ctx, stores[currentRole], effectCID)
			if err != nil {
				t.Fatal(err)
			}
			deliverWorkflowCAR(t, ctx, stores[currentRole], controllerStore, message, requestAcceptance, testRoot, activation)
			if !wrongRequestAcceptanceChecked {
				wrongMessage, err := putOrderRaw(ctx, controllerStore, "wrong/request/message")
				if err != nil {
					t.Fatal(err)
				}
				limits, err := PutExecutionLimits(ctx, controllerStore, DefaultISALimits())
				if err != nil {
					t.Fatal(err)
				}
				wrongTransition, err := PutAgentTransition(ctx, controllerStore, AgentTransition{
					Agent: agentKeys[currentRole], Role: workflow.Roles[currentRole].CID,
					Program: workflow.Image.Descriptor, Run: run.CID, Message: wrongMessage,
					PC: mustCIDText(t, result.PC), StateBefore: mustCIDText(t, result.State),
					Outcome: ISAActionRequest, StateAfter: mustCIDText(t, result.State),
					Continuation: mustCIDText(t, result.Continuation), Limits: limits.CID, Clock: clock - 1,
				})
				if err != nil {
					t.Fatal(err)
				}
				wrongAcceptance, err := SignAgentTransition(ctx, controllerStore, privateKeys[currentRole], wrongTransition)
				if err != nil {
					t.Fatal(err)
				}
				_, err = VerifySideEffectRequestAcceptance(ctx, controllerStore, message, wrongAcceptance.CID)
				assertMachineCode(t, err, ErrorInvalidObservation)
				wrongRequestAcceptanceChecked = true
			}
			if _, err := VerifySideEffectRequestAcceptance(ctx, controllerStore, message, requestAcceptance); err != nil {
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
				ctx, controllerStore, controllerPrivate, grant.Signature, requestAcceptance, message,
				status, payload, clock,
			)
			if err != nil {
				t.Fatal(err)
			}
			deliverWorkflowCAR(t, ctx, controllerStore, stores[currentRole], signature, grant.Signature, testRoot, activation+100)
			if !wrongCapabilityChecked {
				wrongClass, err := putOrderRaw(ctx, controllerStore, "wrong/capability/class")
				if err != nil {
					t.Fatal(err)
				}
				wrongGrant, err := IssueCapabilityToken(
					ctx, controllerStore, controllerPrivate, agentKeys[currentRole], wrongClass,
					run.CID, effect.CID, clock-1, clock+10,
				)
				if err != nil {
					t.Fatal(err)
				}
				deliverWorkflowCAR(t, ctx, controllerStore, stores[currentRole], wrongGrant.Signature, cid.Undef, testRoot, activation+200)
				runAgentProcessExpectFailure(
					t, stores[currentRole], keyPaths[currentRole], workflow, run.CID, currentRole, artifacts[currentRole],
					reply, signature, wrongGrant.Signature, clock, testRoot, "capability token scope mismatch",
				)
				wrongCapabilityChecked = true
			}
			incoming, incomingSignature, capability = reply, signature, grant.Signature
		default:
			t.Fatalf("unexpected process outcome %q", result.Kind)
		}
	}
	if final.Kind != ISAActionHalt {
		t.Fatal("workflow did not halt")
	}
	if !replayChecked || !wrongCapabilityChecked || !wrongHandoffChecked || !wrongRequestAcceptanceChecked || !genericFallbackChecked {
		t.Fatalf(
			"checks incomplete: replay=%t capability=%t handoff=%t request=%t generic-fallback=%t",
			replayChecked, wrongCapabilityChecked, wrongHandoffChecked, wrongRequestAcceptanceChecked, genericFallbackChecked,
		)
	}
	if !mustCIDText(t, final.Result).Equals(workflow.Results["complete"]) {
		t.Fatalf("final result = %s, want complete", final.Result)
	}
	for name, want := range map[string]int{
		"manufacture": 2, "inspect": 2, "carrier-b-deliver": 1, "carrier-b-status": 1,
	} {
		if effectCalls[name] != want {
			t.Fatalf("%s calls = %d, want %d", name, effectCalls[name], want)
		}
	}
	finalStateCID := mustCIDText(t, final.State)
	finalState, err := getState(ctx, stores["buyer"], workflow.Builtins.Kernel.Protocols, finalStateCID)
	if err != nil {
		t.Fatal(err)
	}
	selected := finalState.Data["selected-carrier"]
	if selected.Kind != ValueCID || !selected.CID.Equals(workflow.Roles["carrier-b"].CID) {
		t.Fatalf("buyer selected %#v, want carrier-b", selected)
	}
	for _, name := range []string{"buyer", "accounting", "manufacturer", "inspector", "carrier-a", "carrier-b"} {
		if visited[name] == 0 {
			t.Fatalf("role %s never executed", name)
		}
		head, err := stores[name].ReadAcceptedHead(ctx)
		if err != nil || !head.Defined() {
			t.Fatalf("role %s has no accepted head: %s %v", name, head, err)
		}
		signature, err := VerifyCASSignature(ctx, stores[name], head)
		if err != nil {
			t.Fatal(err)
		}
		transition, err := LoadAgentTransition(ctx, stores[name], signature.Object)
		if err != nil {
			t.Fatal(err)
		}
		if !transition.Program.Equals(workflow.Image.Descriptor) || !transition.Run.Equals(run.CID) || !transition.Agent.Equals(agentKeys[name]) {
			t.Fatalf("role %s accepted the wrong workflow transition", name)
		}
		limits, err := LoadExecutionLimits(ctx, stores[name], transition.Limits)
		if err != nil {
			t.Fatal(err)
		}
		if limits.ISALimits != DefaultISALimits() {
			t.Fatalf("role %s recorded limits %#v", name, limits.ISALimits)
		}
	}
}

func runAgentProcess(t *testing.T, store *DirectoryStore, keyPath string, workflow OrderWorkflow, run cid.Cid, role string, artifact, incoming, incomingSignature, capability cid.Cid, clock int64, root string) processAgentResult {
	t.Helper()
	resultPath := filepath.Join(root, fmt.Sprintf("result-%03d-%s.json", clock, role))
	command := agentProcessCommand(store, keyPath, workflow, run, role, artifact, incoming, incomingSignature, capability, clock, resultPath)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("agent process %s: %v\n%s", role, err, output)
	}
	data, err := os.ReadFile(resultPath)
	if err != nil {
		t.Fatal(err)
	}
	var result processAgentResult
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func runAgentProcessExpectFailure(t *testing.T, store *DirectoryStore, keyPath string, workflow OrderWorkflow, run cid.Cid, role string, artifact, incoming, incomingSignature, capability cid.Cid, clock int64, root, want string) {
	t.Helper()
	resultPath := filepath.Join(root, fmt.Sprintf("replay-%03d-%s.json", clock, role))
	command := agentProcessCommand(store, keyPath, workflow, run, role, artifact, incoming, incomingSignature, capability, clock, resultPath)
	output, err := command.CombinedOutput()
	if err == nil || !strings.Contains(string(output), want) {
		t.Fatalf("replayed agent process error = %v\n%s\nwant text %q", err, output, want)
	}
}

func agentProcessCommand(store *DirectoryStore, keyPath string, workflow OrderWorkflow, run cid.Cid, role string, artifact, incoming, incomingSignature, capability cid.Cid, clock int64, resultPath string) *exec.Cmd {
	command := exec.Command(os.Args[0], "-test.run=^TestAgentRunnerProcessHelper$")
	command.Env = append(os.Environ(),
		"GRID_AGENT_HELPER=1",
		"GRID_AGENT_STORE="+store.Root(),
		"GRID_AGENT_KEY="+keyPath,
		"GRID_AGENT_PROGRAM="+workflow.Image.Descriptor.String(),
		"GRID_AGENT_RUN="+run.String(),
		"GRID_AGENT_ROLE="+workflow.Roles[role].CID.String(),
		"GRID_AGENT_ARTIFACT="+optionalCIDText(artifact),
		"GRID_AGENT_INCOMING="+optionalCIDText(incoming),
		"GRID_AGENT_INCOMING_SIGNATURE="+optionalCIDText(incomingSignature),
		"GRID_AGENT_CAPABILITY="+optionalCIDText(capability),
		"GRID_AGENT_CLOCK="+strconv.FormatInt(clock, 10),
		"GRID_AGENT_RESULT="+resultPath,
	)
	return command
}

func deliverWorkflowCAR(t *testing.T, ctx context.Context, source Store, destination Store, root, extra cid.Cid, directory string, serial int) {
	t.Helper()
	closure, err := WorkflowClosureCIDs(ctx, source, root)
	if err != nil {
		t.Fatal(err)
	}
	if extra.Defined() {
		extraClosure, err := WorkflowClosureCIDs(ctx, source, extra)
		if err != nil {
			t.Fatal(err)
		}
		closure = append(closure, extraClosure...)
	}
	bundle, err := BuildTransferBundle(ctx, source, root, closure)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, fmt.Sprintf("transfer-%03d.car", serial))
	if err := WriteTransferCARv2(ctx, bundle, path); err != nil {
		t.Fatal(err)
	}
	if err := VerifyTransferCARv2(ctx, path, bundle); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportTransferCARv2(ctx, path, destination); err != nil {
		t.Fatal(err)
	}
}

func deterministicPrivateKey(name string) ed25519.PrivateKey {
	seed := sha256.Sum256([]byte("specdot/grid-agent-test/" + name))
	return ed25519.NewKeyFromSeed(seed[:])
}

func optionalCIDText(value cid.Cid) string {
	if !value.Defined() {
		return ""
	}
	return value.String()
}

func mustCIDText(t *testing.T, text string) cid.Cid {
	t.Helper()
	value, err := cid.Parse(text)
	if err != nil {
		t.Fatalf("parse CID %q: %v", text, err)
	}
	return value
}
