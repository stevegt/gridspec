package gridmachine

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/x/grid-machine-language/targetwire"
)

func TestGeneratedRustTargetLauncher(t *testing.T) {
	if _, err := exec.LookPath("rustc"); err != nil {
		t.Skip("rustc is unavailable")
	}
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := TargetCIDs()
	if err != nil {
		t.Fatal(err)
	}
	reducer := buildOrderTargetReducer(t, ctx, store, workflow, "carrier-a", targets.RustSource, targets.NativeRust)
	order, err := putOrderRaw(ctx, store, "launcher/rust/order")
	if err != nil {
		t.Fatal(err)
	}
	request := targetLauncherRequest(
		targets, workflow, "carrier-a", targets.NativeRust,
		targetPCByOpcodeName(t, ctx, store, workflow.Image.Descriptor, "carrier-a-quote-request"),
		targetwire.State{Data: map[string]targetwire.Value{"order": {Kind: "cid", CID: order.String()}}},
	)
	result, err := reducer.ReduceTarget(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != targetwire.StatusOK || result.Action.Text != "request" ||
		result.Next.Text != "carrier-a-quote-result" || result.Payload.CID != order.String() {
		t.Fatalf("Rust target result = %#v", result)
	}
	request.PC = targetPCByOpcodeName(t, ctx, store, workflow.Image.Descriptor, "carrier-a-quote-result").String()
	request.State = targetwire.State{Data: map[string]targetwire.Value{
		"order":              {Kind: "cid", CID: order.String()},
		"rework-count":       {Kind: "int64", Int: 1},
		"grid.reply-status":  {Kind: "text", Text: string(SideEffectSuccess)},
		"grid.reply-payload": {Kind: "cid", CID: order.String()},
		"grid.reply-value":   {Kind: "int64", Int: 20},
	}}
	resumed, err := reducer.ReduceTarget(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Status != targetwire.StatusOK || resumed.Action.Text != "handoff" ||
		resumed.Next.Text != "carrier-b-quote-request" || resumed.RoleValue.CID != workflow.Roles["carrier-b"].CID.String() ||
		resumed.State.Data["quote-a"].Int != 20 {
		t.Fatalf("Rust resumed target result = %#v", resumed)
	}
	request.Limits.MaxOpcodeSteps = 1
	limited, err := reducer.ReduceTarget(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if limited.Status != targetwire.StatusLimit || limited.Code != "opcode-steps" {
		t.Fatalf("Rust target limit result = %#v", limited)
	}
	request.Limits = targetLauncherLimits()
	request.State = targetwire.State{Data: map[string]targetwire.Value{}}
	trapped, err := reducer.ReduceTarget(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if trapped.Status != targetwire.StatusTrap || trapped.Code != "missing-binding" {
		t.Fatalf("Rust target trap result = %#v", trapped)
	}
	request.State = resumed.State
	request.Limits.MaxOutputBytes = 1
	outputLimited, err := reducer.ReduceTarget(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if outputLimited.Status != targetwire.StatusLimit || outputLimited.Code != "output-bytes" {
		t.Fatalf("Rust target output limit result = %#v", outputLimited)
	}
	request.Limits = targetLauncherLimits()
	request.PC = workflow.Image.Entry.String()
	wrong, err := reducer.ReduceTarget(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if wrong.Status != targetwire.StatusWrongRole {
		t.Fatalf("Rust wrong-role result = %#v", wrong)
	}
	command, ok := reducer.(*commandTargetReducer)
	if !ok {
		t.Fatalf("Rust reducer type = %T", reducer)
	}
	malformedBytes, err := command.runWire(ctx, []byte("not-a-target-request"))
	if err != nil {
		t.Fatal(err)
	}
	malformed, err := targetwire.UnmarshalResult(malformedBytes)
	if err != nil {
		t.Fatal(err)
	}
	if malformed.Status != targetwire.StatusLauncherError || !strings.Contains(malformed.Code, "malformed-request") {
		t.Fatalf("malformed Rust request result = %#v", malformed)
	}
}

func TestRustTargetLauncherUnavailable(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := TargetCIDs()
	if err != nil {
		t.Fatal(err)
	}
	build, err := CompileRoleArtifact(ctx, store, TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles["carrier-a"].CID,
		Backend: targets.RustSource, Target: targets.NativeRust,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := build.Materialize(ctx, store); err != nil {
		t.Fatal(err)
	}
	_, err = BuildTargetReducer(ctx, store, build.Artifact, TargetLauncherOptions{
		Directory: t.TempDir(), RustC: "specdot-deliberately-unavailable-rustc-command",
	})
	if err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("unavailable Rust launcher error = %v", err)
	}
}

func TestGeneratedGoTargetLauncher(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := TargetCIDs()
	if err != nil {
		t.Fatal(err)
	}
	build, err := CompileRoleArtifact(ctx, store, TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles["accounting"].CID,
		Backend: targets.GoSource, Target: targets.GoPortable,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := build.Materialize(ctx, store); err != nil {
		t.Fatal(err)
	}
	reducer, err := BuildTargetReducer(ctx, store, build.Artifact, TargetLauncherOptions{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	pc := targetPCByOpcodeName(t, ctx, store, workflow.Image.Descriptor, "accounting-reserve-request")
	order, err := putOrderRaw(ctx, store, "launcher/order")
	if err != nil {
		t.Fatal(err)
	}
	request := targetLauncherRequest(targets, workflow, "accounting", targets.GoPortable, pc, targetwire.State{Data: map[string]targetwire.Value{
		"order": {Kind: "cid", CID: order.String()},
	}})
	result, err := reducer.ReduceTarget(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != targetwire.StatusOK || result.Action.Text != "request" ||
		result.Next.Text != "accounting-reserve-result" || result.Payload.CID != order.String() {
		t.Fatalf("Go target result = %#v", result)
	}
	request.Limits.MaxOpcodeSteps = 1
	limited, err := reducer.ReduceTarget(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if limited.Status != targetwire.StatusLimit || limited.Code != "opcode-steps" {
		t.Fatalf("Go target limit result = %#v", limited)
	}
	trapRequest := request
	trapRequest.Limits = targetLauncherLimits()
	trapRequest.State = targetwire.State{Data: map[string]targetwire.Value{}}
	trapped, err := reducer.ReduceTarget(ctx, trapRequest)
	if err != nil {
		t.Fatal(err)
	}
	if trapped.Status != targetwire.StatusTrap || trapped.Code != "missing-binding" {
		t.Fatalf("Go target trap result = %#v", trapped)
	}
	outputLimitedRequest := request
	outputLimitedRequest.Limits = targetLauncherLimits()
	outputLimitedRequest.Limits.MaxOutputBytes = 1
	outputLimited, err := reducer.ReduceTarget(ctx, outputLimitedRequest)
	if err != nil {
		t.Fatal(err)
	}
	if outputLimited.Status != targetwire.StatusLimit || outputLimited.Code != "output-bytes" {
		t.Fatalf("Go target output limit result = %#v", outputLimited)
	}
	request.Limits = targetLauncherLimits()
	request.PC = workflow.Image.Entry.String()
	wrong, err := reducer.ReduceTarget(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if wrong.Status != targetwire.StatusWrongRole {
		t.Fatalf("Go wrong-role result = %#v", wrong)
	}
	command, ok := reducer.(*commandTargetReducer)
	if !ok {
		t.Fatalf("Go reducer type = %T", reducer)
	}
	malformedBytes, err := command.runWire(ctx, []byte("not-a-target-request"))
	if err != nil {
		t.Fatal(err)
	}
	malformed, err := targetwire.UnmarshalResult(malformedBytes)
	if err != nil {
		t.Fatal(err)
	}
	if malformed.Status != targetwire.StatusLauncherError || !strings.Contains(malformed.Code, "malformed-request") {
		t.Fatalf("malformed Go request result = %#v", malformed)
	}
}

func TestTargetLauncherUnavailable(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := TargetCIDs()
	if err != nil {
		t.Fatal(err)
	}
	build, err := CompileRoleArtifact(ctx, store, TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles["accounting"].CID,
		Backend: targets.GoSource, Target: targets.GoPortable,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := build.Materialize(ctx, store); err != nil {
		t.Fatal(err)
	}
	_, err = BuildTargetReducer(ctx, store, build.Artifact, TargetLauncherOptions{
		Directory: t.TempDir(), Go: "specdot-deliberately-unavailable-go-command",
	})
	if err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("unavailable launcher error = %v", err)
	}
}

func TestGeneratedBrowserTargetLauncher(t *testing.T) {
	if os.Getenv("GRID_TARGET_BROWSER_TEST") != "1" {
		t.Skip("set GRID_TARGET_BROWSER_TEST=1 to run the generated browser launcher")
	}
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := TargetCIDs()
	if err != nil {
		t.Fatal(err)
	}
	build, err := CompileRoleArtifact(ctx, store, TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles["buyer"].CID,
		Backend: targets.BrowserJS, Target: targets.BrowserES2022,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := build.Materialize(ctx, store); err != nil {
		t.Fatal(err)
	}
	reducer, err := BuildTargetReducer(ctx, store, build.Artifact, TargetLauncherOptions{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	pc := targetPCByOpcodeName(t, ctx, store, workflow.Image.Descriptor, "buyer-start")
	result, err := reducer.ReduceTarget(ctx, targetLauncherRequest(
		targets, workflow, "buyer", targets.BrowserES2022, pc, targetwire.State{Data: map[string]targetwire.Value{}},
	))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != targetwire.StatusOK || result.Action.Text != "handoff" ||
		result.Next.Text != "accounting-reserve-request" || result.RoleValue.CID != workflow.Roles["accounting"].CID.String() {
		t.Fatalf("browser target result = %#v", result)
	}
	carrierReducer := buildOrderTargetReducer(t, ctx, store, workflow, "carrier-a", targets.BrowserJS, targets.BrowserES2022)
	order, err := putOrderRaw(ctx, store, "launcher/carrier-a/resume-order")
	if err != nil {
		t.Fatal(err)
	}
	carrierResult, err := carrierReducer.ReduceTarget(ctx, targetLauncherRequest(
		targets, workflow, "carrier-a", targets.BrowserES2022,
		targetPCByOpcodeName(t, ctx, store, workflow.Image.Descriptor, "carrier-a-quote-result"),
		targetwire.State{Data: map[string]targetwire.Value{
			"order":              {Kind: "cid", CID: order.String()},
			"rework-count":       {Kind: "int64", Int: 1},
			"grid.reply-status":  {Kind: "text", Text: string(SideEffectSuccess)},
			"grid.reply-payload": {Kind: "cid", CID: order.String()},
			"grid.reply-value":   {Kind: "int64", Int: 20},
		}},
	))
	if err != nil {
		t.Fatal(err)
	}
	if carrierResult.Status != targetwire.StatusOK || carrierResult.Action.Text != "handoff" ||
		carrierResult.Next.Text != "carrier-b-quote-request" || carrierResult.RoleValue.CID != workflow.Roles["carrier-b"].CID.String() ||
		carrierResult.State.Data["quote-a"].Int != 20 {
		t.Fatalf("browser resumed target result = %#v", carrierResult)
	}
}

func TestGeneratedNativeCTargetLauncher(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := TargetCIDs()
	if err != nil {
		t.Fatal(err)
	}
	reducer := buildOrderTargetReducer(t, ctx, store, workflow, "carrier-b", targets.FreestandingC, targets.NativeC11)
	order, err := putOrderRaw(ctx, store, "launcher/native-c/order")
	if err != nil {
		t.Fatal(err)
	}
	request := targetLauncherRequest(
		targets, workflow, "carrier-b", targets.NativeC11,
		targetPCByOpcodeName(t, ctx, store, workflow.Image.Descriptor, "carrier-b-quote-request"),
		targetwire.State{Data: map[string]targetwire.Value{"order": {Kind: "cid", CID: order.String()}}},
	)
	result, err := reducer.ReduceTarget(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != targetwire.StatusOK || result.Action.Text != "request" ||
		result.Next.Text != "carrier-b-quote-result" || result.Payload.CID != order.String() {
		t.Fatalf("native C target result = %#v", result)
	}
	request.Limits.MaxOpcodeSteps = 1
	limited, err := reducer.ReduceTarget(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if limited.Status != targetwire.StatusLimit || limited.Code != "opcode-limit" {
		t.Fatalf("native C target limit result = %#v", limited)
	}
	request.Limits = targetLauncherLimits()
	request.PC = workflow.Image.Entry.String()
	wrong, err := reducer.ReduceTarget(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if wrong.Status != targetwire.StatusWrongRole {
		t.Fatalf("native C wrong-role result = %#v", wrong)
	}
}

func TestGeneratedWASMTargetLauncher(t *testing.T) {
	if os.Getenv("GRID_TARGET_EXTERNAL_TEST") != "1" {
		t.Skip("set GRID_TARGET_EXTERNAL_TEST=1 to run the generated no-WASI WebAssembly launcher")
	}
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := TargetCIDs()
	if err != nil {
		t.Fatal(err)
	}
	reducer := buildOrderTargetReducer(t, ctx, store, workflow, "manufacturer", targets.FreestandingC, targets.WASM32)
	assertGeneratedRequestTarget(t, ctx, store, workflow, targets, reducer, "manufacturer", targets.WASM32, "manufacturer-request", "manufacturer-result")
}

func TestGeneratedAVRTargetLauncher(t *testing.T) {
	if os.Getenv("GRID_TARGET_EXTERNAL_TEST") != "1" {
		t.Skip("set GRID_TARGET_EXTERNAL_TEST=1 to run the generated AVR launcher in simavr")
	}
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := TargetCIDs()
	if err != nil {
		t.Fatal(err)
	}
	reducer := buildOrderTargetReducer(t, ctx, store, workflow, "inspector", targets.FreestandingC, targets.AVR)
	assertGeneratedRequestTarget(t, ctx, store, workflow, targets, reducer, "inspector", targets.AVR, "inspector-request", "inspector-result")
	order, err := putOrderRaw(ctx, store, "launcher/inspector/resume-order")
	if err != nil {
		t.Fatal(err)
	}
	result, err := reducer.ReduceTarget(ctx, targetLauncherRequest(
		targets, workflow, "inspector", targets.AVR,
		targetPCByOpcodeName(t, ctx, store, workflow.Image.Descriptor, "inspector-result"),
		targetwire.State{Data: map[string]targetwire.Value{
			"order":              {Kind: "cid", CID: order.String()},
			"rework-count":       {Kind: "int64", Int: 0},
			"grid.reply-status":  {Kind: "text", Text: string(SideEffectFailed)},
			"grid.reply-payload": {Kind: "cid", CID: order.String()},
			"grid.reply-value":   {Kind: "null"},
		}},
	))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != targetwire.StatusOK || result.Action.Text != "handoff" ||
		result.Next.Text != "manufacturer-request" || result.RoleValue.CID != workflow.Roles["manufacturer"].CID.String() ||
		result.State.Data["rework-count"].Int != 1 {
		t.Fatalf("AVR resumed target result = %#v", result)
	}
}

func buildOrderTargetReducer(t *testing.T, ctx context.Context, store Store, workflow OrderWorkflow, role string, backend, target cid.Cid) TargetReducer {
	t.Helper()
	build, err := CompileRoleArtifact(ctx, store, TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles[role].CID,
		Backend: backend, Target: target,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := build.Materialize(ctx, store); err != nil {
		t.Fatal(err)
	}
	reducer, err := BuildTargetReducer(ctx, store, build.Artifact, TargetLauncherOptions{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return reducer
}

func assertGeneratedRequestTarget(t *testing.T, ctx context.Context, store Store, workflow OrderWorkflow, targets TargetBuiltins, reducer TargetReducer, role string, target cid.Cid, opcode, next string) {
	t.Helper()
	order, err := putOrderRaw(ctx, store, "launcher/"+role+"/order")
	if err != nil {
		t.Fatal(err)
	}
	result, err := reducer.ReduceTarget(ctx, targetLauncherRequest(
		targets, workflow, role, target,
		targetPCByOpcodeName(t, ctx, store, workflow.Image.Descriptor, opcode),
		targetwire.State{Data: map[string]targetwire.Value{"order": {Kind: "cid", CID: order.String()}}},
	))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != targetwire.StatusOK || result.Action.Text != "request" ||
		result.Next.Text != next || result.Payload.CID != order.String() {
		t.Fatalf("%s target result = %#v", role, result)
	}
}

func targetPCByOpcodeName(t *testing.T, ctx context.Context, store Store, program cid.Cid, name string) cid.Cid {
	t.Helper()
	machine, err := LoadISAProgram(ctx, store, program)
	if err != nil {
		t.Fatal(err)
	}
	for _, pc := range orderedISAInstructions(machine) {
		opcode := machine.opcodes[machine.instructions[pc.KeyString()].Opcode.KeyString()]
		if opcode.Name == name {
			return pc
		}
	}
	t.Fatalf("opcode %q is absent", name)
	return cid.Undef
}

func targetLauncherRequest(targets TargetBuiltins, workflow OrderWorkflow, role string, target, pc cid.Cid, state targetwire.State) targetwire.Request {
	return targetwire.Request{
		Protocol: targets.Step.String(), Program: workflow.Image.Descriptor.String(), ISA: workflow.Builtins.ISA.String(),
		Role: workflow.Roles[role].CID.String(), Target: target.String(), PC: pc.String(),
		Limits: targetLauncherLimits(), State: state,
	}
}

func targetLauncherLimits() targetwire.Limits {
	limits := DefaultISALimits()
	return targetwire.Limits{
		MaxOpcodeFuel: limits.MaxOpcodeFuel, MaxOpcodeSteps: limits.MaxOpcodeSteps,
		MaxSegmentSteps: limits.MaxSegmentSteps, MaxInputBytes: limits.MaxInputBytes,
		MaxStateBytes: limits.MaxStateBytes, MaxOutputBytes: limits.MaxOutputBytes,
	}
}

func TestTargetLauncherNeverOverwritesInputs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "launcher", "role.go")
	if err := writeExactLauncherFile(path, []byte("first\n")); err != nil {
		t.Fatal(err)
	}
	if err := writeExactLauncherFile(path, []byte("second\n")); err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("changed launcher input error = %v", err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != "first\n" {
		t.Fatal("launcher input was overwritten")
	}
}
