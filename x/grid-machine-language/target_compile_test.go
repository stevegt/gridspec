package gridmachine

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/gridwire"
)

func TestCompileRoleArtifactsDeterministically(t *testing.T) {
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
	request := TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles["buyer"].CID,
		Backend: targets.BrowserJS, Target: targets.BrowserES2022,
	}
	first, err := CompileRoleArtifact(ctx, store, request)
	if err != nil {
		t.Fatal(err)
	}
	second, err := CompileRoleArtifact(ctx, store, request)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Artifact.Equals(second.Artifact) || !first.Receipt.Equals(second.Receipt) ||
		!first.Source.Equals(second.Source) || !first.SourceMap.Equals(second.SourceMap) ||
		!sameAssemblyBlocks(first.Blocks, second.Blocks) || !equalCIDs(first.Required, second.Required) {
		t.Fatal("identical target builds produced different exact results")
	}
	if err := first.Materialize(ctx, store); err != nil {
		t.Fatal(err)
	}
	artifact, err := LoadTargetArtifact(ctx, store, first.Artifact)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := LoadTargetBuildReceipt(ctx, store, first.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if !receipt.Artifact.Equals(artifact.CID) || !artifact.Program.Equals(workflow.Image.Descriptor) ||
		!artifact.ISA.Equals(workflow.Builtins.ISA) || !artifact.Role.Equals(workflow.Roles["buyer"].CID) {
		t.Fatalf("unexpected target identities: artifact=%#v receipt=%#v", artifact, receipt)
	}
	machine, err := LoadISAProgram(ctx, store, workflow.Image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	buyerPCs := 0
	wrongPCFound := false
	for _, pc := range orderedISAInstructions(machine) {
		opcode := machine.opcodes[machine.instructions[pc.KeyString()].Opcode.KeyString()]
		if opcode.Role.Equals(workflow.Roles["buyer"].CID) {
			buyerPCs++
			if !TargetArtifactAcceptsPC(artifact, pc) {
				t.Fatalf("buyer artifact rejected buyer PC %s", pc)
			}
		} else if !wrongPCFound {
			wrongPCFound = true
			if TargetArtifactAcceptsPC(artifact, pc) {
				t.Fatalf("buyer artifact accepted %s PC %s", opcode.Name, pc)
			}
		}
	}
	if buyerPCs != len(artifact.AcceptedPCs) || !wrongPCFound {
		t.Fatalf("buyer projection has %d PCs, want %d", len(artifact.AcceptedPCs), buyerPCs)
	}
	source := targetResultBlock(t, first, first.Source)
	inputs, err := ExtractBuildInputs(source)
	if err != nil {
		t.Fatal(err)
	}
	wantSources := uniqueSortedCIDs([]cid.Cid{
		request.Program, request.Role, request.Backend, request.Target, targets.Step,
	})
	if len(inputs.Steps) != 1 || !inputs.Steps[0].Compiler.Equals(targets.Compiler) ||
		!equalCIDs(inputs.Steps[0].Sources, wantSources) {
		t.Fatalf("embedded role build inputs = %#v, want sources %#v and compiler %s", inputs, wantSources, targets.Compiler)
	}
	for _, required := range []string{
		"export function gridReduce", "BigInt", workflow.Image.Descriptor.String(),
		workflow.Builtins.ISA.String(), workflow.Roles["buyer"].CID.String(),
	} {
		if !bytes.Contains(source, []byte(required)) {
			t.Fatalf("JavaScript target source lacks %q", required)
		}
	}
	for _, forbidden := range []string{"fetch(", "XMLHttpRequest", "Date.now", "Math.random", "require(", "node:"} {
		if bytes.Contains(source, []byte(forbidden)) {
			t.Fatalf("JavaScript reducer contains ambient API %q", forbidden)
		}
	}
	marker := bytes.LastIndex(source, []byte("// "+buildInputsMarker))
	if marker < 0 {
		t.Fatal("generated target source omits its trailing build-input comment")
	}
	legacySource := bytes.Clone(source[:marker])
	legacySourceCID, err := gridwire.RawCID(legacySource)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, legacySourceCID, legacySource); err != nil {
		t.Fatal(err)
	}
	legacyArtifact := artifact
	legacyArtifact.CID = cid.Undef
	legacyArtifact.Source = legacySourceCID
	legacyArtifact, err = putTargetArtifact(ctx, store, targets.Protocols, legacyArtifact)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTargetArtifact(ctx, store, legacyArtifact.CID); err != nil {
		t.Fatalf("legacy target artifact no longer loads: %v", err)
	}
	tamperedSource := append(append([]byte(nil), source...), '\n')
	tamperedSourceCID, err := gridwire.RawCID(tamperedSource)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, tamperedSourceCID, tamperedSource); err != nil {
		t.Fatal(err)
	}
	artifact.CID = cid.Undef
	artifact.Source = tamperedSourceCID
	tamperedArtifact, err := putTargetArtifact(ctx, store, targets.Protocols, artifact)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTargetArtifact(ctx, store, tamperedArtifact.CID); err == nil || !strings.Contains(err.Error(), "generated source differs") {
		t.Fatalf("tampered target source error = %v", err)
	}
}

func TestCompileRustRoleArtifactDeterministically(t *testing.T) {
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
	request := TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles["carrier-a"].CID,
		Backend: targets.RustSource, Target: targets.NativeRust,
	}
	first, err := CompileRoleArtifact(ctx, store, request)
	if err != nil {
		t.Fatal(err)
	}
	second, err := CompileRoleArtifact(ctx, store, request)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Artifact.Equals(second.Artifact) || !first.Receipt.Equals(second.Receipt) ||
		!first.Source.Equals(second.Source) || !first.SourceMap.Equals(second.SourceMap) ||
		!sameAssemblyBlocks(first.Blocks, second.Blocks) || !equalCIDs(first.Required, second.Required) {
		t.Fatal("identical Rust target builds produced different exact results")
	}
	if err := first.Materialize(ctx, store); err != nil {
		t.Fatal(err)
	}
	receipt, err := LoadTargetBuildReceipt(ctx, store, first.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if !receipt.Compiler.Equals(targets.CompilerV1) || !receipt.Backend.Equals(targets.RustSource) ||
		!receipt.Target.Equals(targets.NativeRust) {
		t.Fatalf("Rust receipt identities = %#v", receipt)
	}
	source := targetResultBlock(t, first, first.Source)
	for _, expected := range []string{
		"pub enum Value", "pub fn reduce_with_limits", "BTreeMap",
		workflow.Image.Descriptor.String(), workflow.Builtins.ISA.String(), workflow.Roles["carrier-a"].CID.String(),
	} {
		if !bytes.Contains(source, []byte(expected)) {
			t.Fatalf("generated Rust target lacks %q", expected)
		}
	}
	for _, forbidden := range []string{"std::fs", "std::net", "std::time", "std::process", "extern crate", "serde", "rand::"} {
		if bytes.Contains(source, []byte(forbidden)) {
			t.Fatalf("generated Rust reducer contains ambient API or dependency %q", forbidden)
		}
	}
}

func TestTargetExecutorAndReferenceAcceptSameHistory(t *testing.T) {
	ctx := context.Background()
	source := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	order, err := putOrderRaw(ctx, source, "order/target-history")
	if err != nil {
		t.Fatal(err)
	}
	initialState, err := PutOrderInitialState(ctx, source, workflow, order)
	if err != nil {
		t.Fatal(err)
	}
	private := deterministicPrivateKey("target-history/buyer")
	bindings := make([]RoleBinding, 0, len(workflow.Roles))
	for name, role := range workflow.Roles {
		key := deterministicPrivateKey("target-history/" + name)
		if name == "buyer" {
			key = private
		}
		agent, err := PutAgentPublicKey(ctx, source, key.Public().(ed25519.PublicKey))
		if err != nil {
			t.Fatal(err)
		}
		bindings = append(bindings, RoleBinding{Role: role.CID, Agent: agent})
	}
	nonce, err := putOrderRaw(ctx, source, "run/target-history")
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
	build, err := CompileRoleArtifact(ctx, source, TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles["buyer"].CID,
		Backend: targets.BrowserJS, Target: targets.BrowserES2022,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := build.Materialize(ctx, source); err != nil {
		t.Fatal(err)
	}
	closure, err := WorkflowClosureCIDs(ctx, source, run.CID)
	if err != nil {
		t.Fatal(err)
	}
	closure = append(closure, build.Required...)
	for _, block := range build.Blocks {
		closure = append(closure, block.CID)
	}
	bundle, err := BuildTransferBundle(ctx, source, run.CID, closure)
	if err != nil {
		t.Fatal(err)
	}
	referenceStore, err := OpenDirectoryStore(filepath.Join(t.TempDir(), "reference"))
	if err != nil {
		t.Fatal(err)
	}
	targetStore, err := OpenDirectoryStore(filepath.Join(t.TempDir(), "target"))
	if err != nil {
		t.Fatal(err)
	}
	for _, store := range []*DirectoryStore{referenceStore, targetStore} {
		if err := ImportTransferBundle(ctx, bundle, store); err != nil {
			t.Fatal(err)
		}
	}
	request := AgentRunRequest{
		Program: workflow.Image.Descriptor, Run: run.CID,
		Role: workflow.Roles["buyer"].CID, Clock: 1,
	}
	reference, err := RunAgentOnce(ctx, AgentRunner{Store: referenceStore, PrivateKey: private}, request)
	if err != nil {
		t.Fatal(err)
	}
	target, err := RunAgentOnce(ctx, AgentRunner{Store: targetStore, PrivateKey: private, Artifact: build.Artifact}, request)
	if err != nil {
		t.Fatal(err)
	}
	if reference.Outcome.Kind != target.Outcome.Kind ||
		!reference.Outcome.PC.Equals(target.Outcome.PC) ||
		!reference.Outcome.NextPC.Equals(target.Outcome.NextPC) ||
		!reference.Outcome.State.Equals(target.Outcome.State) ||
		!reference.Outcome.Continuation.Equals(target.Outcome.Continuation) ||
		!reference.Outcome.Message.Equals(target.Outcome.Message) ||
		!reference.Outcome.Role.Equals(target.Outcome.Role) ||
		!reference.Outcome.Protocol.Equals(target.Outcome.Protocol) ||
		!reference.Outcome.Payload.Equals(target.Outcome.Payload) ||
		!reference.Outcome.Result.Equals(target.Outcome.Result) ||
		!reference.Transition.Equals(target.Transition) ||
		!reference.Acceptance.Equals(target.Acceptance) ||
		!reference.Message.Equals(target.Message) {
		t.Fatalf("target and reference histories differ:\nreference=%#v\ntarget=%#v", reference, target)
	}
	for _, store := range []*DirectoryStore{referenceStore, targetStore} {
		head, err := store.ReadAcceptedHead(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !head.Equals(reference.Acceptance) {
			t.Fatalf("accepted head = %s, want %s", head, reference.Acceptance)
		}
	}
}

func TestFreestandingCTargetsBuildAndReduce(t *testing.T) {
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
	machine, err := LoadISAProgram(ctx, store, workflow.Image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	var buyerStart, buyerSelect, wrongRolePC string
	for _, pc := range orderedISAInstructions(machine) {
		opcode := machine.opcodes[machine.instructions[pc.KeyString()].Opcode.KeyString()]
		switch opcode.Name {
		case "buyer-start":
			buyerStart = pc.String()
		case "buyer-select-carrier":
			buyerSelect = pc.String()
		}
		if !opcode.Role.Equals(workflow.Roles["buyer"].CID) && wrongRolePC == "" {
			wrongRolePC = pc.String()
		}
	}
	if buyerStart == "" || buyerSelect == "" || wrongRolePC == "" {
		t.Fatal("buyer target PCs are absent")
	}
	bindings := make([]RoleBinding, 0, len(workflow.Roles))
	for name, role := range workflow.Roles {
		seed := sha256.Sum256([]byte("target-oracle/" + name))
		private := ed25519.NewKeyFromSeed(seed[:])
		agent, err := PutAgentPublicKey(ctx, store, private.Public().(ed25519.PublicKey))
		if err != nil {
			t.Fatal(err)
		}
		bindings = append(bindings, RoleBinding{Role: role.CID, Agent: agent})
	}
	order, err := putOrderRaw(ctx, store, "order/target-oracle")
	if err != nil {
		t.Fatal(err)
	}
	selectionState, err := PutStateForProfile(ctx, store, workflow.Builtins.Kernel.Protocols.Profile, State{Data: map[string]Value{
		"order": Link(order), "quote-a": Int(20), "quote-b": Int(15), "rework-count": Int(0),
	}})
	if err != nil {
		t.Fatal(err)
	}
	nonce, err := putOrderRaw(ctx, store, "run/target-oracle")
	if err != nil {
		t.Fatal(err)
	}
	run, err := PutISARunContext(ctx, store, ISARunContext{
		Nonce: nonce, Program: workflow.Image.Descriptor, InitialState: selectionState, Roles: bindings,
	})
	if err != nil {
		t.Fatal(err)
	}
	selectionPC, err := cid.Parse(buyerSelect)
	if err != nil {
		t.Fatal(err)
	}
	oracle, err := machine.StepISAProgram(ctx, ISAStepRequest{
		Run: run.CID, PC: selectionPC, State: selectionState, Role: workflow.Roles["buyer"].CID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if oracle.Kind != ISAActionHandoff || !oracle.Role.Equals(workflow.Roles["carrier-b"].CID) {
		t.Fatalf("reference carrier selection = %#v", oracle)
	}
	oracleState, err := getState(ctx, store, workflow.Builtins.Kernel.Protocols, oracle.State)
	if err != nil {
		t.Fatal(err)
	}
	selected := oracleState.Data["selected-carrier"]
	if selected.Kind != ValueCID || !selected.CID.Equals(workflow.Roles["carrier-b"].CID) {
		t.Fatalf("reference selected carrier = %#v", selected)
	}

	build := func(targetName string) TargetBuildResult {
		t.Helper()
		var selected = targets.NativeC11
		switch targetName {
		case "wasm32":
			selected = targets.WASM32
		case "avr":
			selected = targets.AVR
		}
		result, err := CompileRoleArtifact(ctx, store, TargetBuildRequest{
			Program: workflow.Image.Descriptor, Role: workflow.Roles["buyer"].CID,
			Backend: targets.FreestandingC, Target: selected,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := result.Materialize(ctx, store); err != nil {
			t.Fatal(err)
		}
		return result
	}

	native := build("native")
	nativeSource := targetResultBlock(t, native, native.Source)
	for _, forbidden := range []string{"malloc(", "free(", "fopen(", "socket(", "time(", "rand("} {
		if bytes.Contains(nativeSource, []byte(forbidden)) {
			t.Fatalf("freestanding reducer contains ambient API %q", forbidden)
		}
	}
	cc := requireCommand(t, "cc")
	temporary := t.TempDir()
	driver := append(append([]byte(nil), nativeSource...), []byte(`
int main(void) {
  grid_state state = {0};
  grid_result result;
  if (grid_reduce("`+buyerStart+`", &state, &result) != GRID_OK) return 10;
  if (result.action.kind != GRID_TEXT || !grid_streq(result.action.text, "handoff")) return 11;
  if (result.next.kind != GRID_TEXT || !grid_streq(result.next.text, "accounting-reserve-request")) return 12;
  if (result.role.kind != GRID_CID || !grid_streq(result.role.text, "`+workflow.Roles["accounting"].CID.String()+`")) return 13;
  state.data_len = 0; state.stack_len = 0;
  if (!grid_put(&state, "quote-a", grid_int(20)) || !grid_put(&state, "quote-b", grid_int(15))) return 20;
  if (grid_reduce("`+buyerSelect+`", &state, &result) != GRID_OK) return 21;
  if (result.action.kind != GRID_TEXT || !grid_streq(result.action.text, "`+string(oracle.Kind)+`")) return 22;
  if (result.role.kind != GRID_CID || !grid_streq(result.role.text, "`+oracle.Role.String()+`")) return 23;
  { grid_value *selected = grid_get(&state, "selected-carrier"); if (!selected || selected->kind != GRID_CID || !grid_streq(selected->text, "`+selected.CID.String()+`")) return 24; }
  if (grid_accepts_pc("`+wrongRolePC+`")) return 30;
  if (grid_reduce("`+wrongRolePC+`", &state, &result) != GRID_WRONG_ROLE) return 31;
  return 0;
}
`)...)
	driverPath := filepath.Join(temporary, "buyer-native.c")
	if err := os.WriteFile(driverPath, driver, 0o600); err != nil {
		t.Fatal(err)
	}
	nativePath := filepath.Join(temporary, "buyer-native")
	runCommand(t, cc, "-std=c11", "-Wall", "-Wextra", "-Werror", driverPath, "-o", nativePath)
	runCommand(t, nativePath)

	wasm := build("wasm32")
	wasmSourcePath := filepath.Join(temporary, "buyer-wasm.c")
	if err := os.WriteFile(wasmSourcePath, targetResultBlock(t, wasm, wasm.Source), 0o600); err != nil {
		t.Fatal(err)
	}
	clang := requireCommand(t, "clang")
	wasmPath := filepath.Join(temporary, "buyer.wasm")
	wasmObject := filepath.Join(temporary, "buyer-wasm.o")
	runCommand(t, clang, "--target=wasm32", "-std=c11", "-O2", "-nostdlib", "-ffreestanding", "-c", wasmSourcePath, "-o", wasmObject)
	runCommand(t, requireWASMLinker(t), "--no-entry", "--gc-sections", "--export=grid_accepts_index", wasmObject, "-o", wasmPath)
	if wasmtime, lookupErr := exec.LookPath("wasmtime"); lookupErr == nil {
		runCommand(t, wasmtime, "run", "--invoke", "grid_accepts_index", wasmPath, "0")
	}
	wasmBytes, err := os.ReadFile(wasmPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(wasmBytes) < 4 || !bytes.Equal(wasmBytes[:4], []byte{'\x00', 'a', 's', 'm'}) {
		t.Fatal("clang output is not WebAssembly")
	}

	avr := build("avr")
	avrSourcePath := filepath.Join(temporary, "buyer-avr.c")
	avrDriver := append(targetResultBlock(t, avr, avr.Source), []byte("\nint main(void) { return grid_accepts_index(0) ? 0 : 1; }\n")...)
	if err := os.WriteFile(avrSourcePath, avrDriver, 0o600); err != nil {
		t.Fatal(err)
	}
	avrCC := requireCommand(t, "avr-gcc")
	runCommand(t, avrCC, "-mmcu=atmega328p", "-std=c11", "-Os", "-ffreestanding", avrSourcePath, "-o", filepath.Join(temporary, "buyer-avr.elf"))
}

func TestBrowserJavaScriptTargetReducesBuyerStart(t *testing.T) {
	if os.Getenv("GRID_TARGET_BROWSER_TEST") != "1" {
		t.Skip("set GRID_TARGET_BROWSER_TEST=1 to run the headless-browser target")
	}
	chrome := requireCommand(t, "google-chrome")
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
	result, err := CompileRoleArtifact(ctx, store, TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles["buyer"].CID,
		Backend: targets.BrowserJS, Target: targets.BrowserES2022,
	})
	if err != nil {
		t.Fatal(err)
	}
	machine, err := LoadISAProgram(ctx, store, workflow.Image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	buyerStart := ""
	buyerSelect := ""
	wrongRolePC := ""
	for _, pc := range orderedISAInstructions(machine) {
		opcode := machine.opcodes[machine.instructions[pc.KeyString()].Opcode.KeyString()]
		if opcode.Name == "buyer-start" {
			buyerStart = pc.String()
		}
		if opcode.Name == "buyer-select-carrier" {
			buyerSelect = pc.String()
		}
		if !opcode.Role.Equals(workflow.Roles["buyer"].CID) && wrongRolePC == "" {
			wrongRolePC = pc.String()
		}
	}
	if buyerStart == "" || buyerSelect == "" || wrongRolePC == "" {
		t.Fatal("browser target PCs are absent")
	}
	root := t.TempDir()
	modulePath := filepath.Join(root, "buyer.mjs")
	if err := os.WriteFile(modulePath, targetResultBlock(t, result, result.Source), 0o600); err != nil {
		t.Fatal(err)
	}
	html := `<!doctype html><body>pending<script type="module">
import {gridReduce} from "./buyer.mjs";
const value = gridReduce("` + buyerStart + `", {data: {}, stack: []});
const selected = gridReduce("` + buyerSelect + `", {data: {
  "quote-a": {kind: "int64", int: "20"},
  "quote-b": {kind: "int64", int: "15"}
}, stack: []});
const wrong = gridReduce("` + wrongRolePC + `", {data: {}, stack: []});
document.body.textContent = [value.status, value.action?.text, value.next?.text, value.role?.cid,
  selected.status, selected.action?.text, selected.role?.cid, selected.state?.data?.["selected-carrier"]?.cid,
  wrong.status].join("|");
</script></body>`
	htmlPath := filepath.Join(root, "index.html")
	if err := os.WriteFile(htmlPath, []byte(html), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(
		chrome, "--headless=new", "--no-sandbox", "--disable-gpu", "--disable-crash-reporter",
		"--allow-file-access-from-files", "--virtual-time-budget=1000", "--dump-dom",
		"--user-data-dir="+filepath.Join(root, "chrome"), "file://"+htmlPath,
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("headless browser: %v\n%s", err, output)
	}
	want := "ok|handoff|accounting-reserve-request|" + workflow.Roles["accounting"].CID.String() +
		"|ok|handoff|" + workflow.Roles["carrier-b"].CID.String() + "|" + workflow.Roles["carrier-b"].CID.String() + "|wrong-role"
	if !bytes.Contains(output, []byte(want)) {
		t.Fatalf("browser result lacks %q:\n%s", want, output)
	}
}

func TestGoTargetBuildsAndReduces(t *testing.T) {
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
	machine, err := LoadISAProgram(ctx, store, workflow.Image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	buyerStart := ""
	buyerSelect := ""
	wrongRolePC := ""
	for _, pc := range orderedISAInstructions(machine) {
		opcode := machine.opcodes[machine.instructions[pc.KeyString()].Opcode.KeyString()]
		switch opcode.Name {
		case "buyer-start":
			buyerStart = pc.String()
		case "buyer-select-carrier":
			buyerSelect = pc.String()
		}
		if !opcode.Role.Equals(workflow.Roles["buyer"].CID) && wrongRolePC == "" {
			wrongRolePC = pc.String()
		}
	}
	if buyerStart == "" || buyerSelect == "" || wrongRolePC == "" {
		t.Fatal("Go target PCs are absent")
	}
	result, err := CompileRoleArtifact(ctx, store, TargetBuildRequest{
		Program: workflow.Image.Descriptor, Role: workflow.Roles["buyer"].CID,
		Backend: targets.GoSource, Target: targets.GoPortable,
	})
	if err != nil {
		t.Fatal(err)
	}
	source := targetResultBlock(t, result, result.Source)
	for _, expected := range []string{
		"package gridrole", "func Reduce", workflow.Image.Descriptor.String(),
		workflow.Builtins.ISA.String(), workflow.Roles["buyer"].CID.String(),
	} {
		if !bytes.Contains(source, []byte(expected)) {
			t.Fatalf("generated Go target lacks %q", expected)
		}
	}
	for _, forbidden := range []string{"\"os\"", "\"net", "\"time\"", "math/rand", "os/exec", "unsafe"} {
		if bytes.Contains(source, []byte(forbidden)) {
			t.Fatalf("generated Go reducer contains ambient API %q", forbidden)
		}
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module generated.test\n\ngo 1.23\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "buyer.go"), source, 0o600); err != nil {
		t.Fatal(err)
	}
	testSource := []byte(`package gridrole

import "testing"

func TestGeneratedBuyerReducer(t *testing.T) {
	start := Reduce("` + buyerStart + `", State{})
	if start.Status != "ok" || start.Action.Kind != "text" || start.Action.Text != "handoff" ||
		start.Next.Kind != "text" || start.Next.Text != "accounting-reserve-request" ||
		start.Role.Kind != "cid" || start.Role.CID != "` + workflow.Roles["accounting"].CID.String() + `" {
		t.Fatalf("buyer start = %#v", start)
	}
	selected := Reduce("` + buyerSelect + `", State{Data: map[string]Value{
		"quote-a": {Kind: "int64", Int: "20"},
		"quote-b": {Kind: "int64", Int: "15"},
	}})
	if selected.Status != "ok" || selected.Action.Text != "handoff" ||
		selected.Role.Kind != "cid" || selected.Role.CID != "` + workflow.Roles["carrier-b"].CID.String() + `" {
		t.Fatalf("carrier selection = %#v", selected)
	}
	carrier := selected.State.Data["selected-carrier"]
	if carrier.Kind != "cid" || carrier.CID != "` + workflow.Roles["carrier-b"].CID.String() + `" {
		t.Fatalf("selected carrier = %#v", carrier)
	}
	if wrong := Reduce("` + wrongRolePC + `", State{}); wrong.Status != "wrong-role" {
		t.Fatalf("wrong-role result = %#v", wrong)
	}
}
`)
	if err := os.WriteFile(filepath.Join(root, "buyer_test.go"), testSource, 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(requireCommand(t, "go"), "test", "./...")
	command.Dir = root
	command.Env = append(os.Environ(), "GOWORK=off", "GOCACHE="+filepath.Join(root, ".gocache"))
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("generated Go target: %v\n%s", err, output)
	}
}

func TestTargetCompilerRejectsUnsupportedOpcodeOperation(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := BootstrapISA(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	role, err := PutRoleDefinition(ctx, store, "unsupported-role")
	if err != nil {
		t.Fatal(err)
	}
	constant, _ := builtins.Kernel.Module("constant")
	add, _ := builtins.Kernel.Module("int-add")
	put, _ := builtins.Kernel.Module("global-put")
	opcode, err := BuildISAOpcode(ctx, store, builtins.ISA, "unsupported-add", role.CID, nil, []Instruction{
		{Opcode: constant, Operands: []Value{Int(1)}},
		{Opcode: constant, Operands: []Value{Int(2)}},
		{Opcode: add},
		{Opcode: constant, Operands: []Value{Text("halt")}},
		{Opcode: put, Operands: []Value{Text(isaActionKey)}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	image, err := AssembleISAProgram(ctx, store, ISAAssembly{
		ISA: builtins.ISA, Entry: 0, Roles: []cid.Cid{role.CID},
		Instructions: []ISAInstruction{{Opcode: opcode.CID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	targets, err := TargetCIDs()
	if err != nil {
		t.Fatal(err)
	}
	_, err = CompileRoleArtifact(ctx, store, TargetBuildRequest{
		Program: image.Descriptor, Role: role.CID,
		Backend: targets.BrowserJS, Target: targets.BrowserES2022,
	})
	if err == nil || !strings.Contains(err.Error(), "operation \"add-i64\" is not supported") {
		t.Fatalf("unsupported target operation error = %v", err)
	}
}

func targetResultBlock(t *testing.T, result TargetBuildResult, blockCID cid.Cid) []byte {
	t.Helper()
	for _, block := range result.Blocks {
		if block.CID.KeyString() == blockCID.KeyString() {
			return append([]byte(nil), block.Data...)
		}
	}
	t.Fatalf("target block %s is absent", blockCID.KeyString())
	return nil
}

func requireCommand(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s is not installed", name)
	}
	return path
}

func requireWASMLinker(t *testing.T) string {
	t.Helper()
	if path, err := exec.LookPath("wasm-ld"); err == nil {
		return path
	}
	rustc, err := exec.LookPath("rustc")
	if err == nil {
		output, commandErr := exec.Command(rustc, "--print", "target-libdir").Output()
		if commandErr == nil {
			path := filepath.Clean(filepath.Join(strings.TrimSpace(string(output)), "..", "bin", "gcc-ld", "wasm-ld"))
			if info, statErr := os.Stat(path); statErr == nil && info.Mode().IsRegular() {
				return path
			}
		}
	}
	t.Skip("wasm-ld is not installed")
	return ""
}

func runCommand(t *testing.T, name string, arguments ...string) {
	t.Helper()
	command := exec.Command(name, arguments...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(arguments, " "), err, output)
	}
}
