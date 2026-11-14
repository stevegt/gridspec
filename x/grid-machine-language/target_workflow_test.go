package gridmachine

import (
	"context"
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/x/grid-machine-language/targetwire"
)

type countedTargetReducer struct {
	target    TargetReducer
	calls     int
	requests  [][]byte
	responses [][]byte
}

func (reducer *countedTargetReducer) ReduceTarget(ctx context.Context, request targetwire.Request) (targetwire.Result, error) {
	reducer.calls++
	encodedRequest, err := targetwire.MarshalRequest(request)
	if err != nil {
		return targetwire.Result{}, err
	}
	result, err := reducer.target.ReduceTarget(ctx, request)
	if err != nil {
		return targetwire.Result{}, err
	}
	encodedResponse, err := targetwire.MarshalResult(result)
	if err != nil {
		return targetwire.Result{}, err
	}
	// Retain detached exact wire bytes so a later compiler experiment can use
	// the exercised workflow without observing mutable Request or Result maps.
	reducer.requests = append(reducer.requests, append([]byte(nil), encodedRequest...))
	reducer.responses = append(reducer.responses, append([]byte(nil), encodedResponse...))
	return result, nil
}

type generatedWorkflowRecord struct {
	Role              string
	Incoming          string
	IncomingSignature string
	Capability        string
	Kind              ISAActionKind
	PC                string
	NextPC            string
	State             string
	Continuation      string
	OutcomeMessage    string
	Message           string
	NextRole          string
	Protocol          string
	Payload           string
	Result            string
	Transition        string
	Acceptance        string
}

type generatedWorkflowResult struct {
	Records     []generatedWorkflowRecord
	EffectCalls map[string]int
	Visited     map[string]int
	Heads       map[string]string
	FinalState  State
	Final       AgentRunResult
}

type generatedWorkflowFixture struct {
	source        Store
	workflow      OrderWorkflow
	run           cid.Cid
	privateKeys   map[string]ed25519.PrivateKey
	agentKeys     map[string]cid.Cid
	initialBundle TransferBundle
	initialStore  *DirectoryStore
	artifacts     map[string]cid.Cid
	reducers      map[string]*countedTargetReducer
}

func TestOrderWorkflowThroughGeneratedTargets(t *testing.T) {
	if os.Getenv("GRID_TARGET_WORKFLOW_TEST") != "1" {
		t.Skip("set GRID_TARGET_WORKFLOW_TEST=1 to run every generated target in the six-role workflow")
	}
	ctx := context.Background()
	fixture := prepareGeneratedWorkflowFixture(t, ctx, true)
	assertGeneratedWorkflowMatchesReference(t, ctx, fixture)
}

func assertGeneratedWorkflowMatchesReference(t *testing.T, ctx context.Context, fixture generatedWorkflowFixture) {
	t.Helper()
	reference := runGeneratedWorkflowScenario(t, ctx, fixture, filepath.Join(t.TempDir(), "reference"), false)
	generated := runGeneratedWorkflowScenario(t, ctx, fixture, filepath.Join(t.TempDir(), "generated"), true)
	assertGeneratedWorkflowResultsEqual(t, reference, generated)
	for name, reducer := range fixture.reducers {
		if reducer.calls == 0 || generated.Visited[name] == 0 {
			t.Fatalf("generated role %s did not execute: reducer calls=%d activations=%d", name, reducer.calls, generated.Visited[name])
		}
	}
}

func assertGeneratedWorkflowResultsEqual(t *testing.T, reference, generated generatedWorkflowResult) {
	t.Helper()
	if len(reference.Records) != len(generated.Records) {
		t.Fatalf("generated activation count = %d, reference = %d", len(generated.Records), len(reference.Records))
	}
	for index := range reference.Records {
		if !reflect.DeepEqual(reference.Records[index], generated.Records[index]) {
			t.Fatalf("generated activation %d differs\nreference: %#v\ngenerated: %#v", index, reference.Records[index], generated.Records[index])
		}
	}
	if !reflect.DeepEqual(reference.EffectCalls, generated.EffectCalls) {
		t.Fatalf("generated side-effect calls = %#v, reference = %#v", generated.EffectCalls, reference.EffectCalls)
	}
	if !reflect.DeepEqual(reference.FinalState, generated.FinalState) {
		t.Fatalf("generated final state = %#v, reference = %#v", generated.FinalState, reference.FinalState)
	}
	if !reflect.DeepEqual(reference.Heads, generated.Heads) {
		t.Fatalf("generated accepted heads = %#v, reference = %#v", generated.Heads, reference.Heads)
	}
}

func prepareGeneratedWorkflowFixture(t *testing.T, ctx context.Context, launchLocalTargets bool) generatedWorkflowFixture {
	t.Helper()
	source := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	order, err := putOrderRaw(ctx, source, "order/generated-target-parcel-7")
	if err != nil {
		t.Fatal(err)
	}
	initialState, err := PutOrderInitialState(ctx, source, workflow, order)
	if err != nil {
		t.Fatal(err)
	}
	roleNames := []string{"buyer", "accounting", "manufacturer", "inspector", "carrier-a", "carrier-b"}
	privateKeys := make(map[string]ed25519.PrivateKey, len(roleNames))
	agentKeys := make(map[string]cid.Cid, len(roleNames))
	bindings := make([]RoleBinding, 0, len(roleNames))
	for _, name := range roleNames {
		private := deterministicPrivateKey("generated-target/agent/" + name)
		agent, err := PutAgentPublicKey(ctx, source, private.Public().(ed25519.PublicKey))
		if err != nil {
			t.Fatal(err)
		}
		privateKeys[name], agentKeys[name] = private, agent
		bindings = append(bindings, RoleBinding{Role: workflow.Roles[name].CID, Agent: agent})
	}
	nonce, err := putOrderRaw(ctx, source, "run/generated-target/order/parcel-7")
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
		"accounting":   {targets.GoSource, targets.GoPortable},
		"manufacturer": {targets.WAT, targets.WASM32},
		"inspector":    {targets.FreestandingC, targets.AVR},
		"carrier-a":    {targets.RustSource, targets.NativeRust},
		"carrier-b":    {targets.FreestandingC, targets.NativeC11},
	}
	artifacts := make(map[string]cid.Cid, len(roleNames))
	reducers := make(map[string]*countedTargetReducer, len(roleNames))
	targetClosure := make([]cid.Cid, 0)
	launcherRoot := filepath.Join(t.TempDir(), "launchers")
	for _, name := range roleNames {
		selection := targetByRole[name]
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
		launchArtifact := build.Artifact
		if launchLocalTargets && selection.backend.Equals(targets.WAT) {
			image := os.Getenv("GRID_WAT_ASSEMBLER_IMAGE")
			if image == "" {
				t.Fatal("GRID_WAT_ASSEMBLER_IMAGE is required to launch the WAT workflow target")
			}
			module, err := AssembleWASMModule(ctx, source, WASMModuleBuildRequest{
				SourceArtifact: build.Artifact, SourceReceipt: build.Receipt,
			}, DockerWATAssembler{Image: image})
			if err != nil {
				t.Fatal(err)
			}
			if err := module.Materialize(ctx, source); err != nil {
				t.Fatal(err)
			}
			launchArtifact = module.Artifact
			targetClosure = append(targetClosure, module.Required...)
			for _, block := range module.Blocks {
				targetClosure = append(targetClosure, block.CID)
			}
		}
		if launchLocalTargets {
			launched, err := BuildTargetReducer(ctx, source, launchArtifact, TargetLauncherOptions{Directory: launcherRoot})
			if err != nil {
				t.Fatalf("build %s generated target: %v", name, err)
			}
			reducers[name] = &countedTargetReducer{target: launched}
		}
		artifacts[name] = build.Artifact
		targetClosure = append(targetClosure, build.Required...)
		for _, block := range build.Blocks {
			targetClosure = append(targetClosure, block.CID)
		}
	}
	initialClosure, err := WorkflowClosureCIDs(ctx, source, run.CID)
	if err != nil {
		t.Fatal(err)
	}
	initialClosure = uniqueSortedCIDs(append(initialClosure, targetClosure...))
	initialBundle, err := BuildTransferBundle(ctx, source, run.CID, initialClosure)
	if err != nil {
		t.Fatal(err)
	}
	initialStore, err := OpenDirectoryStore(filepath.Join(t.TempDir(), "initial-store"))
	if err != nil {
		t.Fatal(err)
	}
	materializeInitialBundleForTest(t, initialBundle, initialStore)
	return generatedWorkflowFixture{
		source: source, workflow: workflow, run: run.CID, privateKeys: privateKeys,
		agentKeys: agentKeys, initialBundle: initialBundle, initialStore: initialStore,
		artifacts: artifacts, reducers: reducers,
	}
}

func materializeInitialBundleForTest(t *testing.T, bundle TransferBundle, store *DirectoryStore) {
	t.Helper()
	if err := validateTransferBundle(bundle); err != nil {
		t.Fatal(err)
	}
	for _, block := range bundle.Blocks {
		path, err := store.blockPath(block.CID)
		if err != nil {
			t.Fatal(err)
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(block.Data); err != nil {
			closeErr := file.Close()
			t.Fatal(errors.Join(err, closeErr))
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func linkInitialBundleForTest(t *testing.T, bundle TransferBundle, source, destination *DirectoryStore) {
	t.Helper()
	for _, block := range bundle.Blocks {
		sourcePath, err := source.blockPath(block.CID)
		if err != nil {
			t.Fatal(err)
		}
		destinationPath, err := destination.blockPath(block.CID)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Link(sourcePath, destinationPath); err != nil {
			t.Fatal(err)
		}
	}
}

func deliverWorkflowLinksForTest(t *testing.T, ctx context.Context, source, destination *DirectoryStore, root, extra cid.Cid) {
	t.Helper()
	for _, required := range []cid.Cid{root, extra} {
		if required.Defined() {
			if _, err := source.Get(ctx, required); err != nil {
				t.Fatal(err)
			}
		}
	}
	entries, err := os.ReadDir(source.blocks)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		sourcePath := filepath.Join(source.blocks, entry.Name())
		destinationPath := filepath.Join(destination.blocks, entry.Name())
		if _, err := os.Stat(destinationPath); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := os.Link(sourcePath, destinationPath); err != nil {
			t.Fatal(err)
		}
	}
}

func runGeneratedWorkflowScenario(t *testing.T, ctx context.Context, fixture generatedWorkflowFixture, root string, generated bool) generatedWorkflowResult {
	t.Helper()
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	stores := make(map[string]*DirectoryStore, len(fixture.privateKeys))
	for name := range fixture.privateKeys {
		store, err := OpenDirectoryStore(filepath.Join(root, "agents", name))
		if err != nil {
			t.Fatal(err)
		}
		linkInitialBundleForTest(t, fixture.initialBundle, fixture.initialStore, store)
		stores[name] = store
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
	var incoming, incomingSignature, capability cid.Cid
	clock := int64(1)
	for activation := 0; activation < 80; activation++ {
		store, err := OpenDirectoryStore(stores[currentRole].Root())
		if err != nil {
			t.Fatal(err)
		}
		stores[currentRole] = store
		runner := AgentRunner{Store: store, PrivateKey: fixture.privateKeys[currentRole]}
		callsBefore := 0
		if generated {
			runner.Artifact = fixture.artifacts[currentRole]
			runner.Reducer = fixture.reducers[currentRole]
			callsBefore = fixture.reducers[currentRole].calls
		}
		runResult, err := RunAgentOnce(ctx, runner, AgentRunRequest{
			Program: fixture.workflow.Image.Descriptor, Run: fixture.run, Role: fixture.workflow.Roles[currentRole].CID,
			Incoming: incoming, IncomingSignature: incomingSignature, Capability: capability, Clock: clock,
		})
		if err != nil {
			t.Fatalf("run %s activation %d: %v", currentRole, activation, err)
		}
		if generated && fixture.reducers[currentRole].calls == callsBefore {
			t.Fatalf("run %s activation %d used no generated target", currentRole, activation)
		}
		result.Visited[currentRole]++
		result.Records = append(result.Records, generatedWorkflowRecord{
			Role: currentRole, Incoming: optionalCIDText(incoming), IncomingSignature: optionalCIDText(incomingSignature),
			Capability: optionalCIDText(capability), Kind: runResult.Outcome.Kind,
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
			deliverWorkflowLinksForTest(t, ctx, store, stores[nextRole], runResult.Message, cid.Undef)
			currentRole = nextRole
			incoming, incomingSignature, capability = runResult.Message, cid.Undef, cid.Undef
		case ISAActionRequest:
			effect, err := LoadSideEffectProtocol(ctx, store, runResult.Outcome.Protocol)
			if err != nil {
				t.Fatal(err)
			}
			deliverWorkflowLinksForTest(t, ctx, store, controllerStore, runResult.Message, runResult.Acceptance)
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
				ctx, controllerStore, controllerPrivate, grant.Signature, runResult.Acceptance, runResult.Message,
				status, payload, clock,
			)
			if err != nil {
				t.Fatal(err)
			}
			deliverWorkflowLinksForTest(t, ctx, controllerStore, store, signature, grant.Signature)
			incoming, incomingSignature, capability = reply, signature, grant.Signature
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
	for name := range fixture.privateKeys {
		if result.Visited[name] == 0 {
			t.Fatalf("role %s never executed", name)
		}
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
	return result
}
