package gridmachine

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"strings"
	"testing"

	"github.com/ipfs/go-cid"
)

// The test supplies simulated provider observations. The portable program
// chooses what to do with them; no host code chooses its next instruction.
// Reopening the disk store tests durable local state, not network autonomy.
func TestManufacturingISAReferenceExecutor(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name               string
		manufactureUnknown bool
		badManufacture     bool
		badInspection      bool
	}{
		{name: "success"},
		{name: "unknown-reconciled", manufactureUnknown: true},
		{name: "wrong-manufacture-evidence", badManufacture: true},
		{name: "wrong-inspection-evidence", badInspection: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			reopen := func() *DirectoryStore {
				t.Helper()
				store, err := OpenDirectoryStore(dir)
				if err != nil {
					t.Fatal(err)
				}
				return store
			}
			store := reopen()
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
				module, ok := builtins.Kernel.Module(name)
				if !ok {
					t.Fatalf("missing frozen module %q", name)
				}
				return Instruction{Opcode: module, Operands: args}
			}
			// This third coordinator accepts only the manufacturing mode
			// and the continue/request/halt subset of the existing ABI.
			coordinator := []Instruction{
				op("global-get", Text("demo.mode")),
				op("constant", Text("manufacturing")),
				op("equal"),
				op("branch-if", Text("action")),
				op("global-get", Text("grid.invalid-action")),
			}
			for _, action := range []string{"continue", "request", "halt"} {
				coordinator = append(coordinator,
					op("global-get", Text(isaActionKey)),
					op("constant", Text(action)),
					op("equal"),
					op("branch-if", Text("valid")))
			}
			coordinator = append(coordinator, op("global-get", Text("grid.invalid-action")))
			labels := []Label{{Name: "action", Index: 5}, {Name: "valid", Index: len(coordinator)}}
			coordinator = append(coordinator, op("constant", Bool(true)))
			isa, err := Assemble(ctx, store, Assembly{
				Profile:      builtins.Kernel.Protocols.Profile,
				Environment:  builtins.Kernel.Protocols.Environment,
				StaticData:   standard.descriptor.StaticData,
				Instructions: coordinator,
				Labels:       labels,
			})
			if err != nil {
				t.Fatal(err)
			}
			if isa.Descriptor.Equals(builtins.ISA) {
				t.Fatal("manufacturing must select a different coordinator")
			}

			role, err := PutRoleDefinition(ctx, store, "manufacturing-worker")
			if err != nil {
				t.Fatal(err)
			}
			raw := func(text string) cid.Cid {
				return putRawBlock(t, ctx, store, []byte(text))
			}
			job := raw("job-17: make a cable assembly")
			made := raw("job-17: manufacturing evidence")
			inspected := raw("job-17: independent inspection passed")
			unrelated := raw("job-99: unrelated evidence")
			unknown := raw("job-17: provider cannot yet determine outcome")
			complete := raw("job-17: accepted")
			incomplete := raw("job-17: not accepted")
			effect := func(name string) SideEffectProtocol {
				t.Helper()
				value, err := PutSideEffectProtocol(ctx, store, SideEffectProtocol{
					Name: name, RequestProtocol: raw(name+"/request"),
					ReplyProtocol: raw(name+"/reply"), CapabilityClass: raw(name+"/class"),
				})
				if err != nil {
					t.Fatal(err)
				}
				return value
			}
			makeEffect := effect("manufacture")
			checkEffect := effect("inspect")
			statusEffect := effect("reconcile")
			set := func(key string, value Value) []Instruction {
				return []Instruction{op("constant", value), op("global-put", Text(key))}
			}
			add := func(body []Instruction, key string, value Value) []Instruction {
				return append(body, set(key, value)...)
			}
			build := func(name string, body []Instruction, labels []Label) cid.Cid {
				t.Helper()
				value, err := BuildISAOpcode(ctx, store, isa.Descriptor, name, role.CID, nil, body, labels)
				if err != nil {
					t.Fatal(err)
				}
				return value.CID
			}
			request := func(name string, service SideEffectProtocol, next string) cid.Cid {
				body := set(isaSideEffectKey, Link(service.CID))
				body = add(body, isaPayloadKey, Link(job))
				body = add(body, isaNextKey, Text(next))
				body = add(body, isaActionKey, Text("request"))
				return build(name, body, nil)
			}
			manufacture := request("manufacture", makeEffect, "assess")
			inspect := request("inspect", checkEffect, "accept")
			reconcile := request("reconcile", statusEffect, "assess")

			// Success status alone is insufficient. A portable predicate
			// checks the exact observation payload as well as the status.
			evidence := func(expected cid.Cid) []Instruction {
				return []Instruction{
					op("global-get", Text(isaReplyStatusKey)),
					op("constant", Text("success")),
					op("equal"),
					op("global-get", Text(isaReplyPayloadKey)),
					op("constant", Link(expected)),
					op("equal"),
					op("bool-and"),
				}
			}
			reject := func(body []Instruction) []Instruction {
				body = add(body, isaResultKey, Link(incomplete))
				body = add(body, isaActionKey, Text("halt"))
				return append(body, op("jump", Text("done")))
			}
			body := []Instruction{
				op("global-get", Text(isaReplyStatusKey)),
				op("constant", Text("unknown")),
				op("equal"),
				op("branch-if", Text("uncertain")),
			}
			body = append(body, evidence(made)...)
			body = append(body, op("branch-if", Text("verified")))
			body = reject(body)
			assessLabels := []Label{{Name: "uncertain", Index: len(body)}}
			body = add(body, isaNextKey, Text("reconcile"))
			body = add(body, isaActionKey, Text("continue"))
			body = append(body, op("jump", Text("done")))
			assessLabels = append(assessLabels, Label{Name: "verified", Index: len(body)})
			body = add(body, isaNextKey, Text("inspect"))
			body = add(body, isaActionKey, Text("continue"))
			assessLabels = append(assessLabels, Label{Name: "done", Index: len(body)})
			body = append(body, op("constant", Null()), op("drop"))
			assess := build("assess", body, assessLabels)

			body = evidence(inspected)
			body = append(body, op("branch-if", Text("verified")))
			body = reject(body)
			acceptLabels := []Label{{Name: "verified", Index: len(body)}}
			body = add(body, isaResultKey, Link(complete))
			body = add(body, isaActionKey, Text("halt"))
			acceptLabels = append(acceptLabels, Label{Name: "done", Index: len(body)})
			body = append(body, op("constant", Null()), op("drop"))
			accept := build("accept", body, acceptLabels)

			// Both protocol and opcode identities are explicit imports.
			var source strings.Builder
			fmt.Fprintf(&source, "#!gridasm/v2\n\n.isa cid(%q)\n.entry @0\n", isa.Descriptor.String())
			imports := []struct {
				name string
				cid  cid.Cid
			}{
				{"worker", role.CID},
				{"make-effect", makeEffect.CID}, {"check-effect", checkEffect.CID}, {"status-effect", statusEffect.CID},
				{"make-class", makeEffect.CapabilityClass}, {"check-class", checkEffect.CapabilityClass}, {"status-class", statusEffect.CapabilityClass},
				{"manufacture", manufacture}, {"assess", assess}, {"inspect", inspect}, {"accept", accept}, {"reconcile", reconcile},
			}
			for _, item := range imports {
				fmt.Fprintf(&source, ".import %s = cid(%q)\n", item.name, item.cid.String())
			}
			source.WriteString(".role worker\n.side-effect make-effect\n.side-effect check-effect\n.side-effect status-effect\n.requires make-class\n.requires check-class\n.requires status-class\n.text\n")
			for _, name := range []string{"manufacture", "assess", "inspect", "accept", "reconcile"} {
				fmt.Fprintf(&source, ".label text(%q)\n    %s\n", name, name)
			}
			image, err := AssembleISAText(ctx, store, []byte(source.String()))
			if err != nil {
				t.Fatal(err)
			}
			linked, err := DisassembleISAProgram(ctx, store, image.Descriptor)
			if err != nil {
				t.Fatal(err)
			}
			roundTrip, err := AssembleISAText(ctx, store, linked)
			if err != nil || !roundTrip.Descriptor.Equals(image.Descriptor) {
				t.Fatalf("manufacturing program identity changed: %v", err)
			}
			private := conformancePrivateKey("manufacturing-worker")
			worker, err := PutAgentPublicKey(ctx, store, private.Public().(ed25519.PublicKey))
			if err != nil {
				t.Fatal(err)
			}
			factory := conformancePrivateKey("factory")
			inspector := conformancePrivateKey("independent-inspector")
			initial, err := PutStateForProfile(ctx, store, builtins.Kernel.Protocols.Profile,
				State{Data: map[string]Value{"demo.mode": Text("manufacturing")}})
			if err != nil {
				t.Fatal(err)
			}
			run, err := PutISARunContext(ctx, store, ISARunContext{
				Nonce: raw("manufacturing-"+tc.name), Program: image.Descriptor, InitialState: initial,
				Roles: []RoleBinding{{Role: role.CID, Agent: worker}},
			})
			if err != nil {
				t.Fatal(err)
			}
			const day int64 = 86400
			grant := func(service SideEffectProtocol, provider ed25519.PrivateKey) cid.Cid {
				t.Helper()
				value, err := IssueCapabilityToken(ctx, store, provider, worker,
					service.CapabilityClass, run.CID, service.CID, 1, 30*day)
				if err != nil {
					t.Fatal(err)
				}
				return value.Signature
			}
			makeGrant := grant(makeEffect, factory)
			statusGrant := grant(statusEffect, factory)
			checkGrant := grant(checkEffect, inspector)
			activate := func(req AgentRunRequest) (AgentRunResult, error) {
				req.Program, req.Run, req.Role = image.Descriptor, run.CID, role.CID
				// New store handle and runner for every activation; no
				// live interpreter or stack is kept between these calls.
				return RunAgentOnce(ctx, AgentRunner{Store: reopen(), PrivateKey: private}, req)
			}
			first, err := activate(AgentRunRequest{Clock: 1})
			if err != nil {
				t.Fatal(err)
			}
			expectRequest := func(result AgentRunResult, service SideEffectProtocol) {
				t.Helper()
				if result.Outcome.Kind != ISAActionRequest || !result.Outcome.Protocol.Equals(service.CID) ||
					!result.Outcome.Continuation.Defined() || !result.Message.Defined() {
					t.Fatalf("expected %s request: %#v", service.Name, result)
				}
			}
			expectHead := func(want cid.Cid) {
				t.Helper()
				head, err := reopen().ReadAcceptedHead(ctx)
				if err != nil || !head.Equals(want) {
					t.Fatalf("accepted head changed: %s, %v; want %s", head, err, want)
				}
			}
			expectRequest(first, makeEffect)
			expectHead(first.Acceptance)
			// Host test fixture signs simulated outside observations; it
			// never supplies the next PC or writes application state.
			reply := func(pending AgentRunResult, status SideEffectStatus, payload, capability cid.Cid, provider ed25519.PrivateKey, clock int64) AgentRunRequest {
				t.Helper()
				s := reopen()
				message, err := PutSideEffectReply(ctx, s, pending.Message, status, payload)
				if err != nil {
					t.Fatal(err)
				}
				signature, err := SignCASObject(ctx, s, provider, message)
				if err != nil {
					t.Fatal(err)
				}
				return AgentRunRequest{Incoming: message, IncomingSignature: signature.CID, Capability: capability, Clock: clock}
			}
			status, payload := SideEffectSuccess, made
			if tc.manufactureUnknown {
				status, payload = SideEffectUnknown, unknown
			} else if tc.badManufacture {
				payload = unrelated
			}
			firstReply := reply(first, status, payload, makeGrant, factory, 3*day)
			unsigned := firstReply
			unsigned.IncomingSignature = cid.Undef
			_, err = activate(unsigned)
			assertMachineCode(t, err, ErrorInvalidObservation)
			expectHead(first.Acceptance)
			wrongSigner := reply(first, status, payload, makeGrant, inspector, 3*day)
			_, err = activate(wrongSigner)
			assertMachineCode(t, err, ErrorInvalidObservation)
			expectHead(first.Acceptance)

			next, err := activate(firstReply)
			if err != nil {
				t.Fatal(err)
			}
			_, err = activate(firstReply)
			assertMachineCode(t, err, ErrorInvalidObservation)
			expectHead(next.Acceptance)
			if tc.manufactureUnknown {
				expectRequest(next, statusEffect)
				next, err = activate(reply(next, SideEffectSuccess, made, statusGrant, factory, 5*day))
				if err != nil {
					t.Fatal(err)
				}
			}
			if tc.badManufacture {
				if next.Outcome.Kind != ISAActionHalt || !next.Outcome.Result.Equals(incomplete) || next.Message.Defined() {
					t.Fatalf("unrelated manufacturing evidence must not retire successfully: %#v", next)
				}
				expectHead(next.Acceptance)
				return
			}
			expectRequest(next, checkEffect)
			inspectionPayload := inspected
			if tc.badInspection {
				inspectionPayload = unrelated
			}
			final, err := activate(reply(next, SideEffectSuccess, inspectionPayload, checkGrant, inspector, 7*day))
			if err != nil {
				t.Fatal(err)
			}
			want := complete
			if tc.badInspection {
				want = incomplete
			}
			if final.Outcome.Kind != ISAActionHalt || !final.Outcome.Result.Equals(want) || final.Message.Defined() {
				t.Fatalf("unexpected terminal assessment: %#v", final)
			}
			expectHead(final.Acceptance)
			t.Logf("manufacturing ISA %s: accepted result %s at simulated day 7", isa.Descriptor, want)
		})
	}
}
