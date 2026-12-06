package gridmachine

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

// These are public coordinator CIDs from the qualified local fixtures,
// not credentials. Every process receives a fresh random signing key.
var pluralNetworkISAs = map[string]string{
	"stack":         "bagtsaeradyj2e4s3lyg2q3ri45y32t5kniv3cnxoixgvy5kg5cgihsnr26fa",
	"register":      "bagtsaerayncwqyuw3lmaw4uz6v4klj3cnuknmkcwezbdvj2ntvotpdukflkq",
	"manufacturing": "bagtsaera44tlgpog5yx7oqz4tcvla4go7rbxzd4zgzu4lmnsriob6lv6r25q",
}

type pluralNetworkReceipt struct {
	Mode, ISA, Program, Run, Head, Input, Output string
	Replies                                    []string
}

// These are handwritten reference-executor processes, not generated libgrid
// executables. After launch the host only observes and verifies.
func TestAutonomousPluralISAReferenceNodes(t *testing.T) {
	image := os.Getenv("GRID_PLURAL_ISA_CONTAINER_IMAGE")
	if image == "" {
		t.Skip("set GRID_PLURAL_ISA_CONTAINER_IMAGE for the network fixture")
	}
	ctx := context.Background()
	root := t.TempDir()
	modes := []string{"stack", "register", "manufacturing"}
	ids := make(map[string]cid.Cid)
	for _, mode := range modes {
		public, private, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		ids[mode], err = gridwire.RawCID(public)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(root, mode), 0o700); err != nil {
			t.Fatal(err)
		}
		// Never pass private bytes in an environment variable, command
		// argument, common mount, source file, or retained CI artifact.
		if err := os.WriteFile(filepath.Join(root, mode+".key"), private, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prefix := fmt.Sprintf("gridspec-plural-%d-%d", os.Getpid(), autonomousSerial.Add(1))
	network := prefix + "-net"
	runDockerTestCommand(t, "network", "create", network)
	t.Cleanup(func() { runDockerCleanupCommand(t, "No such network", "network", "rm", network) })
	t.Cleanup(func() {
		for _, mode := range modes {
			runDockerCleanupCommand(t, "No such container", "rm", "-f", prefix+"-"+mode)
		}
	})
	for _, mode := range modes {
		args := []string{"run", "-d", "--name", prefix+"-"+mode, "--network", network,
			"--network-alias", mode, "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
			"--mount", "type=bind,src=" + filepath.Join(root, mode) + ",dst=/runtime",
			"--mount", "type=bind,src=" + filepath.Join(root, mode+".key") + ",dst=/node.key,readonly",
			"--env", "GRID_PLURAL_MODE=" + mode}
		for _, peer := range modes {
			args = append(args, "--env", "GRID_PLURAL_ID_"+strings.ToUpper(peer)+"="+ids[peer].String())
		}
		args = append(args, image, "-test.run=^TestPluralISAReferenceNodeProcess$", "-test.v", "-test.timeout=90s")
		runDockerTestCommand(t, args...)
	}
	for _, mode := range modes {
		exit := runDockerTestCommand(t, "wait", prefix+"-"+mode)
		t.Logf("%s exit=%s\n%s", mode, exit, runDockerTestCommand(t, "logs", prefix+"-"+mode))
		if exit != "0" {
			t.Fatalf("%s node failed", mode)
		}
	}

	receipts := make(map[string]pluralNetworkReceipt)
	kernel, err := ProtocolCIDsV1()
	if err != nil {
		t.Fatal(err)
	}
	var clientStore *DirectoryStore
	for _, mode := range modes {
		data, err := os.ReadFile(filepath.Join(root, mode, "receipt.json"))
		if err != nil {
			t.Fatal(err)
		}
		var r pluralNetworkReceipt
		if err := json.Unmarshal(data, &r); err != nil {
			t.Fatal(err)
		}
		receipts[mode] = r
		if r.Mode != mode || r.ISA != pluralNetworkISAs[mode] {
			t.Fatalf("wrong node ISA identity: %#v", r)
		}
		store, err := OpenDirectoryStore(filepath.Join(root, mode, "store"))
		if err != nil {
			t.Fatal(err)
		}
		parse := func(s string) cid.Cid { return mustAutonomousCID(t, s) }
		machine, err := LoadISAProgram(ctx, store, parse(r.Program))
		if err != nil || !machine.descriptor.ISA.Equals(parse(r.ISA)) {
			t.Fatalf("wrong program ISA: %v", err)
		}
		run, err := LoadISARunContext(ctx, store, parse(r.Run))
		if err != nil || !run.Program.Equals(parse(r.Program)) || len(run.Roles) != 1 ||
			!run.Roles[0].Agent.Equals(ids[mode]) {
			t.Fatalf("wrong run binding: %v", err)
		}
		initial, err := getState(ctx, store, kernel, run.InitialState)
		if err != nil || !initial.Data["demo.input-cid"].CID.Equals(parse(r.Input)) {
			t.Fatalf("wrong input binding: %v", err)
		}
		head, err := store.ReadAcceptedHead(ctx)
		if err != nil || !head.Equals(parse(r.Head)) {
			t.Fatalf("wrong durable head: %v", err)
		}
		sig, err := VerifyCASSignature(ctx, store, head)
		if err != nil || !sig.Signer.Equals(ids[mode]) {
			t.Fatalf("wrong head signature: %v", err)
		}
		tr, err := LoadAgentTransition(ctx, store, sig.Object)
		if err != nil || tr.Outcome != ISAActionHalt || !tr.Run.Equals(run.CID) ||
			!tr.Program.Equals(run.Program) || !tr.Agent.Equals(ids[mode]) {
			t.Fatalf("wrong terminal transition: %v", err)
		}
		state, err := getState(ctx, store, kernel, tr.StateAfter)
		if err != nil {
			t.Fatal(err)
		}
		if mode == "manufacturing" {
			clientStore = store
			if !state.Data["demo.accepted"].Bool || !tr.StateAfter.Equals(parse(r.Output)) || !tr.Previous.Defined() {
				t.Fatal("manufacturing did not accept the evidence")
			}
			continue
		}
		if tr.Previous.Defined() {
			t.Fatal("provider executed more than one local activation")
		}
		value, err := getValueForProfile(ctx, store, kernel, parse(r.Output))
		if err != nil || value.Kind != ValueInt {
			t.Fatalf("provider output is not an integer: %v", err)
		}
		if mode == "stack" {
			if len(state.Stack) != 1 || state.Stack[0].Kind != ValueInt || state.Stack[0].Int != 30 || value.Int != 30 {
				t.Fatal("stack provider did not compute 30")
			}
		} else if len(state.Stack) != 0 || state.Data["r3"].Kind != ValueInt || state.Data["r3"].Int != 0 || value.Int != 0 {
			t.Fatal("register provider did not compute zero residual")
		}
	}
	client := receipts["manufacturing"]
	stack, register := receipts["stack"], receipts["register"]
	if len(client.Replies) != 2 || len(stack.Replies) != 1 || len(register.Replies) != 1 ||
		client.Input != stack.Input || stack.Output != register.Input ||
		client.Replies[0] != stack.Replies[0] || client.Replies[1] != register.Replies[0] {
		t.Fatal("receipts do not establish causal cross-ISA data flow")
	}
	head := mustAutonomousCID(t, client.Head)
	for i := 1; i >= 0; i-- {
		mode := modes[i]
		msg, sig, err := LoadSignedNodeMessage(ctx, clientStore, mustAutonomousCID(t, client.Replies[i]))
		if err != nil || msg.Kind != PeerServiceReply || !sig.Signer.Equals(ids[mode]) {
			t.Fatalf("invalid signed %s reply: %v", mode, err)
		}
		reply, request, err := loadSideEffectReply(ctx, clientStore, msg.Message)
		if err != nil || reply.Status != SideEffectSuccess || reply.Payload.String() != receipts[mode].Output ||
			request.Payload.String() != receipts[mode].Input || request.Program.String() != client.Program || request.Run.String() != client.Run {
			t.Fatalf("reply not bound to input/output: %v", err)
		}
		signed, err := VerifyCASSignature(ctx, clientStore, msg.MessageSignature)
		if err != nil || !signed.Object.Equals(msg.Message) || !signed.Signer.Equals(ids[mode]) {
			t.Fatalf("invalid evidence signature: %v", err)
		}
		accepted, err := VerifyCASSignature(ctx, clientStore, head)
		if err != nil || !accepted.Signer.Equals(ids["manufacturing"]) {
			t.Fatalf("invalid accepted history signature: %v", err)
		}
		tr, err := LoadAgentTransition(ctx, clientStore, accepted.Object)
		if err != nil || !tr.Incoming.Equals(msg.Message) {
			t.Fatalf("reply not consumed in signed local history: %v", err)
		}
		head = tr.Previous
	}
	sig, err := VerifyCASSignature(ctx, clientStore, head)
	if err != nil || !sig.Signer.Equals(ids["manufacturing"]) {
		t.Fatalf("invalid initial acceptance: %v", err)
	}
	tr, err := LoadAgentTransition(ctx, clientStore, sig.Object)
	if err != nil || tr.Previous.Defined() || tr.Outcome != ISAActionRequest || tr.Incoming.Defined() {
		t.Fatalf("wrong initial client transition: %v", err)
	}
	t.Log("verified three distinct ISA identities and causal signed network data flow")
}

func TestPluralISAReferenceNodeProcess(t *testing.T) {
	mode := os.Getenv("GRID_PLURAL_MODE")
	if mode == "" {
		t.Skip("container-only node entry point")
	}
	ctx := context.Background()
	info, err := os.Stat("/node.key")
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("node key file must have mode 0600")
	}
	key, err := os.ReadFile("/node.key")
	if err != nil || len(key) != ed25519.PrivateKeySize {
		t.Fatal("invalid node key")
	}
	private := ed25519.PrivateKey(key)
	store, err := OpenDirectoryStore("/runtime/store")
	if err != nil {
		t.Fatal(err)
	}
	self, err := PutAgentPublicKey(ctx, store, private.Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	peer := func(mode string) cid.Cid {
		return mustAutonomousCID(t, os.Getenv("GRID_PLURAL_ID_"+strings.ToUpper(mode)))
	}
	if !self.Equals(peer(mode)) {
		t.Fatal("node key does not match public launch identity")
	}
	builtins, err := BootstrapISA(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	standard, err := Load(ctx, store, builtins.ISA)
	if err != nil {
		t.Fatal(err)
	}
	op := func(name string, args ...Value) Instruction {
		t.Helper()
		value, ok := builtins.Kernel.Module(name)
		if !ok {
			t.Fatalf("missing primitive %q", name)
		}
		return Instruction{Opcode: value, Operands: args}
	}
	actions, label := []string{"continue", "halt"}, "check-action"
	if mode == "manufacturing" {
		actions, label = []string{"continue", "request", "halt"}, "action"
	}
	body := []Instruction{
		op("global-get", Text("demo.mode")), op("constant", Text(mode)), op("equal"),
		op("branch-if", Text(label)), op("global-get", Text("grid.invalid-action")),
	}
	for _, action := range actions {
		body = append(body, op("global-get", Text(isaActionKey)), op("constant", Text(action)),
			op("equal"), op("branch-if", Text("valid")))
	}
	body = append(body, op("global-get", Text("grid.invalid-action")))
	labels := []Label{{Name: label, Index: 5}, {Name: "valid", Index: len(body)}}
	body = append(body, op("constant", Bool(true)))
	coordinator, err := Assemble(ctx, store, Assembly{
		Profile: builtins.Kernel.Protocols.Profile, Environment: builtins.Kernel.Protocols.Environment,
		StaticData: standard.descriptor.StaticData, Instructions: body, Labels: labels,
	})
	if err != nil || coordinator.Descriptor.String() != pluralNetworkISAs[mode] {
		t.Fatalf("unexpected coordinator identity: %s %v", coordinator.Descriptor, err)
	}
	role, err := PutRoleDefinition(ctx, store, mode+"-network-worker")
	if err != nil {
		t.Fatal(err)
	}
	build := func(name, action string, body []Instruction, labels []Label) ISAInstruction {
		t.Helper()
		body = append(body, op("constant", Text(action)), op("global-put", Text(isaActionKey)))
		value, err := BuildISAOpcode(ctx, store, coordinator.Descriptor, name, role.CID, nil, body, labels)
		if err != nil {
			t.Fatal(err)
		}
		return ISAInstruction{Opcode: value.CID}
	}
	makeRun := func(assembly ISAAssembly, input cid.Cid, value Value) (ISAImage, ISARunContext) {
		t.Helper()
		assembly.ISA, assembly.Roles = coordinator.Descriptor, []cid.Cid{role.CID}
		image, err := AssembleISAProgram(ctx, store, assembly)
		if err != nil {
			t.Fatal(err)
		}
		state, err := PutStateForProfile(ctx, store, builtins.Kernel.Protocols.Profile, State{Data: map[string]Value{
			"demo.mode": Text(mode), "demo.input": value, "demo.input-cid": Link(input),
		}})
		if err != nil {
			t.Fatal(err)
		}
		run, err := PutISARunContext(ctx, store, ISARunContext{
			Nonce: putRawBlock(t, ctx, store, []byte("plural-network/"+mode)),
			Program: image.Descriptor, InitialState: state, Roles: []RoleBinding{{Role: role.CID, Agent: self}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return image, run
	}
	activate := func(image ISAImage, run ISARunContext, request AgentRunRequest) AgentRunResult {
		t.Helper()
		request.Program, request.Run, request.Role = image.Descriptor, run.CID, role.CID
		result, err := RunAgentOnce(ctx, AgentRunner{Store: store, PrivateKey: private}, request)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	send := func(conn net.Conn, destination cid.Cid, message NodeMessage) cid.Cid {
		t.Helper()
		_, signature, err := SignNodeMessage(ctx, store, private, message)
		if err != nil {
			t.Fatal(err)
		}
		bundle, err := BuildNodeMessageBundle(ctx, store, signature.CID)
		if err != nil {
			t.Fatal(err)
		}
		if err := WritePeerFrame(conn, PeerFrame{Kind: message.Kind, Sender: self, Destination: destination, Bundle: bundle}); err != nil {
			t.Fatal(err)
		}
		return signature.CID
	}
	receive := func(conn net.Conn, sender cid.Cid, kind PeerMessageKind) (NodeMessage, cid.Cid) {
		t.Helper()
		frame, err := ReadPeerFrame(conn, 0)
		if err != nil || frame.Kind != kind || !frame.Sender.Equals(sender) || !frame.Destination.Equals(self) {
			t.Fatalf("unexpected peer frame: %v", err)
		}
		if err := ImportTransferBundle(ctx, frame.Bundle, store); err != nil {
			t.Fatal(err)
		}
		msg, sig, err := LoadSignedNodeMessage(ctx, store, frame.Bundle.Root)
		if err != nil || msg.Kind != kind || !sig.Signer.Equals(sender) {
			t.Fatalf("invalid signed peer message: %v", err)
		}
		return msg, frame.Bundle.Root
	}
	receipt := pluralNetworkReceipt{Mode: mode, ISA: coordinator.Descriptor.String()}
	record := func(image ISAImage, run ISARunContext, result AgentRunResult, input, output cid.Cid) {
		t.Helper()
		receipt.Program, receipt.Run, receipt.Head = image.Descriptor.String(), run.CID.String(), result.Acceptance.String()
		receipt.Input, receipt.Output = input.String(), output.String()
		data, err := json.Marshal(receipt)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("/runtime/receipt.json", data, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s ISA %s, program %s, accepted head %s", mode, receipt.ISA, receipt.Program, receipt.Head)
	}
	match := func(a, b NodeMessage) bool {
		return a.Program.Equals(b.Program) && a.Run.Equals(b.Run) && a.Role.Equals(b.Role) &&
			a.Protocol.Equals(b.Protocol) && a.Request.Equals(b.Request)
	}
	if mode != "manufacturing" {
		listener, err := net.Listen("tcp", ":7612")
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		if err := listener.(*net.TCPListener).SetDeadline(time.Now().Add(45 * time.Second)); err != nil {
			t.Fatal(err)
		}
		conn, err := listener.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if err := conn.SetDeadline(time.Now().Add(45 * time.Second)); err != nil {
			t.Fatal(err)
		}
		client := peer("manufacturing")
		request, _ := receive(conn, client, PeerCapabilityRequest)
		source, effect, err := loadSideEffectRequest(ctx, store, request.Request)
		if err != nil {
			t.Fatal(err)
		}
		wantEffect := "plural-make"
		if mode == "register" {
			wantEffect = "plural-inspect"
		}
		if effect.Name != wantEffect || !source.Program.Equals(request.Program) ||
			!source.Run.Equals(request.Run) || !source.Protocol.Equals(request.Protocol) {
			t.Fatal("wrong provider request")
		}
		callerRun, err := LoadISARunContext(ctx, store, request.Run)
		if err != nil {
			t.Fatal(err)
		}
		bound, ok := callerRun.agentFor(request.Role)
		if !ok || !bound.Equals(client) || !callerRun.Program.Equals(request.Program) {
			t.Fatal("wrong caller role binding")
		}
		sig, err := VerifyCASSignature(ctx, store, request.Acceptance)
		if err != nil || !sig.Signer.Equals(client) {
			t.Fatalf("invalid requesting acceptance: %v", err)
		}
		pending, err := LoadAgentTransition(ctx, store, sig.Object)
		if err != nil || !pending.Agent.Equals(client) || !pending.Role.Equals(request.Role) ||
			!pending.Program.Equals(request.Program) || !pending.Run.Equals(request.Run) ||
			pending.Outcome != ISAActionRequest || !pending.Message.Equals(request.Request) ||
			!pending.Continuation.Equals(source.Continuation) {
			t.Fatalf("request was not locally accepted: %v", err)
		}
		grant, err := IssueCapabilityToken(ctx, store, private, client, effect.CapabilityClass,
			request.Run, request.Protocol, 1, 100)
		if err != nil {
			t.Fatal(err)
		}
		grantMessage := request
		grantMessage.Kind, grantMessage.Capability = PeerCapabilityGrant, grant.Signature
		send(conn, client, grantMessage)
		invoke, _ := receive(conn, client, PeerServiceRequest)
		if !match(invoke, request) || !invoke.Acceptance.Equals(request.Acceptance) ||
			!invoke.Capability.Equals(grant.Signature) {
			t.Fatal("service invocation changed the granted request")
		}
		token, err := VerifyCapabilityToken(ctx, store, invoke.Capability, client,
			effect.CapabilityClass, invoke.Run, invoke.Protocol, invoke.Clock)
		if err != nil || !token.Issuer.Equals(self) {
			t.Fatalf("invalid service capability: %v", err)
		}
		input, err := getValueForProfile(ctx, store, builtins.Kernel.Protocols, source.Payload)
		if err != nil {
			t.Fatal(err)
		}
		var instructions []ISAInstruction
		if mode == "stack" {
			for i, name := range []string{"push-first", "push-second"} {
				instructions = append(instructions, build(name, "continue", []Instruction{
					op("global-get", Text("demo.input")), op("constant", Int(int64(i))), op("list-get"),
				}, nil))
			}
			instructions = append(instructions, build("add", "continue", []Instruction{op("int-add")}, nil))
		} else {
			instructions = append(instructions,
				build("mov-r1", "continue", []Instruction{op("global-get", Text("demo.input")), op("global-put", Text("r1"))}, nil),
				build("mov-r2", "continue", []Instruction{op("constant", Int(-30)), op("global-put", Text("r2"))}, nil),
				build("add-r3", "continue", []Instruction{op("global-get", Text("r1")), op("global-get", Text("r2")),
					op("int-add"), op("global-put", Text("r3"))}, nil))
		}
		instructions = append(instructions, build("halt", "halt", nil, nil))
		image, run := makeRun(ISAAssembly{Instructions: instructions}, source.Payload, input)
		result := activate(image, run, AgentRunRequest{Clock: 1})
		if result.Outcome.Kind != ISAActionHalt {
			t.Fatal("provider did not halt")
		}
		state, err := getState(ctx, store, builtins.Kernel.Protocols, result.Outcome.State)
		if err != nil {
			t.Fatal(err)
		}
		var output Value
		if mode == "stack" {
			if len(state.Stack) != 1 {
				t.Fatal("wrong provider stack shape")
			}
			output = state.Stack[0]
		} else {
			output = state.Data["r3"]
		}
		payload, err := putValueForProfile(ctx, store, builtins.Kernel.Protocols, output)
		if err != nil {
			t.Fatal(err)
		}
		reply, err := PutSideEffectReply(ctx, store, request.Request, SideEffectSuccess, payload)
		if err != nil {
			t.Fatal(err)
		}
		signed, err := SignCASObject(ctx, store, private, reply)
		if err != nil {
			t.Fatal(err)
		}
		root := send(conn, client, NodeMessage{Kind: PeerServiceReply, Program: request.Program, Run: request.Run,
			Role: request.Role, Protocol: request.Protocol, Request: request.Request, Message: reply,
			Capability: grant.Signature, MessageSignature: signed.CID, Clock: invoke.Clock + 1})
		receipt.Replies = []string{root.String()}
		record(image, run, result, source.Payload, payload)
		return
	}

	effect := func(name string) SideEffectProtocol {
		t.Helper()
		raw := func(s string) cid.Cid { return putRawBlock(t, ctx, store, []byte(s)) }
		value, err := PutSideEffectProtocol(ctx, store, SideEffectProtocol{
			Name: name, RequestProtocol: raw(name+"/request"), ReplyProtocol: raw(name+"/reply"),
			CapabilityClass: raw(name+"/class"),
		})
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	makeEffect, inspectEffect := effect("plural-make"), effect("plural-inspect")
	requestOpcode := func(name string, service SideEffectProtocol, payloadKey string) ISAInstruction {
		return build(name, "request", []Instruction{
			op("constant", Link(service.CID)), op("global-put", Text(isaSideEffectKey)),
			op("global-get", Text(payloadKey)), op("global-put", Text(isaPayloadKey)),
		}, nil)
	}
	predicate := func(name string, want int64, final bool) ISAInstruction {
		body := []Instruction{
			op("global-get", Text(isaReplyStatusKey)), op("constant", Text("success")), op("equal"),
			op("global-get", Text(isaReplyValueKey)), op("constant", Int(want)), op("equal"), op("bool-and"),
			op("branch-if", Text("verified")), op("global-get", Text("demo.invalid")),
		}
		labels := []Label{{Name: "verified", Index: len(body)}}
		action := "continue"
		if final {
			body = append(body, op("constant", Bool(true)), op("global-put", Text("demo.accepted")))
			action = "halt"
		} else {
			body = append(body, op("global-get", Text(isaReplyPayloadKey)), op("global-put", Text("demo.evidence")))
		}
		return build(name, action, body, labels)
	}
	input := List(Int(10), Int(20))
	inputCID, err := putValueForProfile(ctx, store, builtins.Kernel.Protocols, input)
	if err != nil {
		t.Fatal(err)
	}
	image, run := makeRun(ISAAssembly{
		Instructions: []ISAInstruction{requestOpcode("manufacture", makeEffect, "demo.input-cid"),
			predicate("assess", 30, false), requestOpcode("inspect", inspectEffect, "demo.evidence"), predicate("accept", 0, true)},
		SideEffects: []cid.Cid{makeEffect.CID, inspectEffect.CID},
		Capabilities: []cid.Cid{makeEffect.CapabilityClass, inspectEffect.CapabilityClass},
	}, inputCID, input)
	routes := map[string]string{makeEffect.CID.KeyString(): "stack", inspectEffect.CID.KeyString(): "register"}
	result := activate(image, run, AgentRunRequest{Clock: 1})
	for step := int64(1); result.Outcome.Kind == ISAActionRequest; step++ {
		if step > 2 {
			t.Fatal("unexpected extra service request")
		}
		destination, ok := routes[result.Outcome.Protocol.KeyString()]
		if !ok {
			t.Fatal("no configured route for requested protocol")
		}
		target := peer(destination)
		var conn net.Conn
		until := time.Now().Add(25 * time.Second)
		for time.Now().Before(until) {
			conn, err = net.DialTimeout("tcp", destination+":7612", time.Second)
			if err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if conn == nil {
			t.Fatalf("dial %s: %v", destination, err)
		}
		if err := conn.SetDeadline(time.Now().Add(35 * time.Second)); err != nil {
			t.Fatal(err)
		}
		request := NodeMessage{Kind: PeerCapabilityRequest, Program: image.Descriptor, Run: run.CID,
			Role: role.CID, Protocol: result.Outcome.Protocol, Request: result.Message,
			Acceptance: result.Acceptance, Clock: step * 10}
		send(conn, target, request)
		grant, _ := receive(conn, target, PeerCapabilityGrant)
		if !match(grant, request) || !grant.Acceptance.Equals(request.Acceptance) {
			t.Fatal("capability grant does not match request")
		}
		effect, err := LoadSideEffectProtocol(ctx, store, request.Protocol)
		if err != nil {
			t.Fatal(err)
		}
		token, err := VerifyCapabilityToken(ctx, store, grant.Capability, self, effect.CapabilityClass,
			request.Run, request.Protocol, request.Clock)
		if err != nil || !token.Issuer.Equals(target) {
			t.Fatalf("invalid provider grant: %v", err)
		}
		request.Kind, request.Capability = PeerServiceRequest, grant.Capability
		send(conn, target, request)
		reply, root := receive(conn, target, PeerServiceReply)
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
		if !match(reply, request) || !reply.Capability.Equals(request.Capability) {
			t.Fatal("reply does not match invocation")
		}
		receipt.Replies = append(receipt.Replies, root.String())
		result = activate(image, run, AgentRunRequest{Incoming: reply.Message,
			IncomingSignature: reply.MessageSignature, Capability: reply.Capability, Clock: reply.Clock})
	}
	if result.Outcome.Kind != ISAActionHalt || len(receipt.Replies) != 2 {
		t.Fatal("manufacturing did not complete through both peer services")
	}
	record(image, run, result, inputCID, result.Outcome.State)
}
