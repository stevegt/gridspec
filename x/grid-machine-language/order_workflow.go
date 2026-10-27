package gridmachine

import (
	"context"
	_ "embed"
	"fmt"
	"math"
	"sort"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

//go:embed testdata/order-fulfillment-v2.gridasm
var orderWorkflowSource []byte

// OrderWorkflow is the deterministic reference program and its declared
// application boundaries.
type OrderWorkflow struct {
	Builtins          ISABuiltins
	Image             ISAImage
	Roles             map[string]RoleDefinition
	SideEffects       map[string]SideEffectProtocol
	CapabilityClasses map[string]cid.Cid
	Results           map[string]cid.Cid
}

type orderProgramBuilder struct {
	builtins     ISABuiltins
	instructions []Instruction
	labels       []Label
}

func (builder *orderProgramBuilder) module(name string) cid.Cid {
	value, ok := builder.builtins.Kernel.Module(name)
	if !ok {
		panic("missing frozen-v1 module " + name)
	}
	return value
}

func (builder *orderProgramBuilder) emit(name string, operands ...Value) {
	builder.instructions = append(builder.instructions, Instruction{Opcode: builder.module(name), Operands: operands})
}

func (builder *orderProgramBuilder) label(name string) {
	builder.labels = append(builder.labels, Label{Name: name, Index: len(builder.instructions)})
}

func (builder *orderProgramBuilder) put(key string, value Value) {
	builder.emit("constant", value)
	builder.emit("global-put", Text(key))
}

func (builder *orderProgramBuilder) copy(source, destination string) {
	builder.emit("global-get", Text(source))
	builder.emit("global-put", Text(destination))
}

func (builder *orderProgramBuilder) status(status SideEffectStatus, label string) {
	builder.emit("global-get", Text(isaReplyStatusKey))
	builder.emit("constant", Text(string(status)))
	builder.emit("equal")
	builder.emit("branch-if", Text(label))
}

func (builder *orderProgramBuilder) action(kind ISAActionKind, next string, role, effect cid.Cid, payloadKey string, result cid.Cid) {
	if role.Defined() {
		builder.put(isaRoleKey, Link(role))
	}
	if effect.Defined() {
		builder.put(isaSideEffectKey, Link(effect))
	}
	if payloadKey != "" {
		builder.copy(payloadKey, isaPayloadKey)
	}
	if result.Defined() {
		builder.put(isaResultKey, Link(result))
	}
	if next != "" {
		builder.put(isaNextKey, Text(next))
	}
	builder.put(isaActionKey, Text(string(kind)))
}

func (builder *orderProgramBuilder) done() {
	builder.emit("constant", Null())
	builder.emit("drop")
}

func putOrderRaw(ctx context.Context, store Store, text string) (cid.Cid, error) {
	data := []byte(text)
	blockCID, err := gridwire.RawCID(data)
	if err != nil {
		return cid.Undef, err
	}
	if err := store.Put(ctx, blockCID, data); err != nil {
		return cid.Undef, err
	}
	return blockCID, nil
}

// BootstrapOrderWorkflow constructs the single-program, six-agent reference
// workflow used by conformance and process-recovery tests.
func BootstrapOrderWorkflow(ctx context.Context, store Store) (OrderWorkflow, error) {
	return bootstrapOrderWorkflow(ctx, store, orderWorkflowSource)
}

// bootstrapOrderWorkflow uses the maintained assembly when source is nonempty.
// A nil source enables only the deliberate test-only seed path used to propose
// updated canonical source after an imported artifact changes.
func bootstrapOrderWorkflow(ctx context.Context, store Store, source []byte) (OrderWorkflow, error) {
	if store == nil {
		return OrderWorkflow{}, fmt.Errorf("store is required")
	}
	builtins, err := BootstrapISA(ctx, store)
	if err != nil {
		return OrderWorkflow{}, err
	}
	workflow := OrderWorkflow{
		Builtins: builtins, Roles: make(map[string]RoleDefinition),
		SideEffects:       make(map[string]SideEffectProtocol),
		CapabilityClasses: make(map[string]cid.Cid), Results: make(map[string]cid.Cid),
	}
	roleNames := []string{"buyer", "accounting", "manufacturer", "inspector", "carrier-a", "carrier-b"}
	for _, name := range roleNames {
		role, err := PutRoleDefinition(ctx, store, name)
		if err != nil {
			return OrderWorkflow{}, err
		}
		workflow.Roles[name] = role
	}
	effectNames := []string{
		"reserve-funds", "release-funds", "manufacture", "inspect",
		"carrier-a-quote", "carrier-b-quote", "carrier-a-deliver", "carrier-b-deliver",
		"carrier-a-status", "carrier-b-status", "settle-payment",
	}
	for _, name := range effectNames {
		class, err := putOrderRaw(ctx, store, "grid-order/"+name+"/capability-class/v1")
		if err != nil {
			return OrderWorkflow{}, err
		}
		request, err := putOrderRaw(ctx, store, "grid-order/"+name+"/request-message/v1")
		if err != nil {
			return OrderWorkflow{}, err
		}
		reply, err := putOrderRaw(ctx, store, "grid-order/"+name+"/reply-message/v1")
		if err != nil {
			return OrderWorkflow{}, err
		}
		effect, err := PutSideEffectProtocol(ctx, store, SideEffectProtocol{
			Name: name, RequestProtocol: request, ReplyProtocol: reply, CapabilityClass: class,
		})
		if err != nil {
			return OrderWorkflow{}, err
		}
		workflow.CapabilityClasses[name] = class
		workflow.SideEffects[name] = effect
	}
	for _, name := range []string{"complete", "cancelled", "delivery-uncertain", "settlement-pending"} {
		result, err := putOrderRaw(ctx, store, "grid-order/result/"+name+"/v1")
		if err != nil {
			return OrderWorkflow{}, err
		}
		workflow.Results[name] = result
	}

	type opcodeSpec struct {
		name  string
		role  string
		build func(*orderProgramBuilder)
	}
	role := func(name string) cid.Cid { return workflow.Roles[name].CID }
	effect := func(name string) cid.Cid { return workflow.SideEffects[name].CID }
	action := func(kind ISAActionKind, next, targetRole, sideEffect string, result cid.Cid) func(*orderProgramBuilder) {
		return func(builder *orderProgramBuilder) {
			var roleCID, effectCID cid.Cid
			if targetRole != "" {
				roleCID = role(targetRole)
			}
			if sideEffect != "" {
				effectCID = effect(sideEffect)
			}
			payloadKey := ""
			if kind == ISAActionRequest {
				payloadKey = "order"
			}
			builder.action(kind, next, roleCID, effectCID, payloadKey, result)
		}
	}
	statusBranch := func(success func(*orderProgramBuilder), failure func(*orderProgramBuilder)) func(*orderProgramBuilder) {
		return func(builder *orderProgramBuilder) {
			builder.status(SideEffectSuccess, "success")
			failure(builder)
			builder.emit("jump", Text("done"))
			builder.label("success")
			success(builder)
			builder.label("done")
			builder.done()
		}
	}
	specs := []opcodeSpec{
		{"buyer-start", "buyer", action(ISAActionHandoff, "accounting-reserve-request", "accounting", "", cid.Undef)},
		{"accounting-reserve-request", "accounting", action(ISAActionRequest, "accounting-reserve-result", "", "reserve-funds", cid.Undef)},
		{"accounting-reserve-result", "accounting", statusBranch(
			action(ISAActionHandoff, "manufacturer-request", "manufacturer", "", cid.Undef),
			action(ISAActionHandoff, "buyer-cancelled", "buyer", "", cid.Undef),
		)},
		{"manufacturer-request", "manufacturer", action(ISAActionRequest, "manufacturer-result", "", "manufacture", cid.Undef)},
		{"manufacturer-result", "manufacturer", statusBranch(
			action(ISAActionHandoff, "inspector-request", "inspector", "", cid.Undef),
			action(ISAActionHandoff, "accounting-release-request", "accounting", "", cid.Undef),
		)},
		{"inspector-request", "inspector", action(ISAActionRequest, "inspector-result", "", "inspect", cid.Undef)},
		{"inspector-result", "inspector", func(builder *orderProgramBuilder) {
			builder.status(SideEffectSuccess, "accepted")
			builder.emit("global-get", Text("rework-count"))
			builder.emit("constant", Int(0))
			builder.emit("equal")
			builder.emit("branch-if", Text("rework"))
			builder.action(ISAActionHandoff, "accounting-release-request", role("accounting"), cid.Undef, "", cid.Undef)
			builder.emit("jump", Text("done"))
			builder.label("rework")
			builder.put("rework-count", Int(1))
			builder.action(ISAActionHandoff, "manufacturer-request", role("manufacturer"), cid.Undef, "", cid.Undef)
			builder.emit("jump", Text("done"))
			builder.label("accepted")
			builder.action(ISAActionHandoff, "carrier-a-quote-request", role("carrier-a"), cid.Undef, "", cid.Undef)
			builder.label("done")
			builder.done()
		}},
		{"carrier-a-quote-request", "carrier-a", action(ISAActionRequest, "carrier-a-quote-result", "", "carrier-a-quote", cid.Undef)},
		{"carrier-a-quote-result", "carrier-a", quoteResultBuilder("quote-a", "carrier-b-quote-request", role("carrier-b"))},
		{"carrier-b-quote-request", "carrier-b", action(ISAActionRequest, "carrier-b-quote-result", "", "carrier-b-quote", cid.Undef)},
		{"carrier-b-quote-result", "carrier-b", quoteResultBuilder("quote-b", "buyer-select-carrier", role("buyer"))},
		{"buyer-select-carrier", "buyer", func(builder *orderProgramBuilder) {
			builder.emit("global-get", Text("quote-a"))
			builder.emit("constant", Int(math.MaxInt64))
			builder.emit("equal")
			builder.emit("global-get", Text("quote-b"))
			builder.emit("constant", Int(math.MaxInt64))
			builder.emit("equal")
			builder.emit("bool-and")
			builder.emit("branch-if", Text("none"))
			builder.emit("global-get", Text("quote-a"))
			builder.emit("global-get", Text("quote-b"))
			builder.emit("compare")
			builder.emit("constant", Int(1))
			builder.emit("equal")
			builder.emit("branch-if", Text("carrier-b"))
			builder.put("selected-carrier", Link(role("carrier-a")))
			builder.action(ISAActionHandoff, "carrier-a-deliver-request", role("carrier-a"), cid.Undef, "", cid.Undef)
			builder.emit("jump", Text("done"))
			builder.label("carrier-b")
			builder.put("selected-carrier", Link(role("carrier-b")))
			builder.action(ISAActionHandoff, "carrier-b-deliver-request", role("carrier-b"), cid.Undef, "", cid.Undef)
			builder.emit("jump", Text("done"))
			builder.label("none")
			builder.action(ISAActionHandoff, "accounting-release-request", role("accounting"), cid.Undef, "", cid.Undef)
			builder.label("done")
			builder.done()
		}},
		{"carrier-a-deliver-request", "carrier-a", action(ISAActionRequest, "carrier-a-deliver-result", "", "carrier-a-deliver", cid.Undef)},
		{"carrier-a-deliver-result", "carrier-a", deliveryResultBuilder(
			"carrier-a-status-request", "carrier-b-deliver-request", role("carrier-b"), role("accounting"),
		)},
		{"carrier-a-status-request", "carrier-a", action(ISAActionRequest, "carrier-a-status-result", "", "carrier-a-status", cid.Undef)},
		{"carrier-a-status-result", "carrier-a", deliveryStatusBuilder(role("accounting"), role("buyer"))},
		{"carrier-b-deliver-request", "carrier-b", action(ISAActionRequest, "carrier-b-deliver-result", "", "carrier-b-deliver", cid.Undef)},
		{"carrier-b-deliver-result", "carrier-b", deliveryResultBuilder(
			"carrier-b-status-request", "buyer-delivery-uncertain", role("buyer"), role("accounting"),
		)},
		{"carrier-b-status-request", "carrier-b", action(ISAActionRequest, "carrier-b-status-result", "", "carrier-b-status", cid.Undef)},
		{"carrier-b-status-result", "carrier-b", deliveryStatusBuilder(role("accounting"), role("buyer"))},
		{"accounting-settle-request", "accounting", action(ISAActionRequest, "accounting-settle-result", "", "settle-payment", cid.Undef)},
		{"accounting-settle-result", "accounting", statusBranch(
			action(ISAActionHandoff, "buyer-complete", "buyer", "", cid.Undef),
			action(ISAActionHandoff, "buyer-settlement-pending", "buyer", "", cid.Undef),
		)},
		{"accounting-release-request", "accounting", action(ISAActionRequest, "accounting-release-result", "", "release-funds", cid.Undef)},
		{"accounting-release-result", "accounting", statusBranch(
			action(ISAActionHandoff, "buyer-cancelled", "buyer", "", cid.Undef),
			action(ISAActionHandoff, "buyer-settlement-pending", "buyer", "", cid.Undef),
		)},
		{"buyer-complete", "buyer", action(ISAActionHalt, "", "", "", workflow.Results["complete"])},
		{"buyer-cancelled", "buyer", action(ISAActionHalt, "", "", "", workflow.Results["cancelled"])},
		{"buyer-delivery-uncertain", "buyer", action(ISAActionHalt, "", "", "", workflow.Results["delivery-uncertain"])},
		{"buyer-settlement-pending", "buyer", action(ISAActionHalt, "", "", "", workflow.Results["settlement-pending"])},
	}
	opcodes := make(map[string]ISAOpcode, len(specs))
	for _, spec := range specs {
		builder := &orderProgramBuilder{builtins: builtins}
		spec.build(builder)
		opcode, err := BuildISAOpcode(
			ctx, store, builtins.ISA, spec.name, role(spec.role), nil,
			builder.instructions, builder.labels,
		)
		if err != nil {
			return OrderWorkflow{}, fmt.Errorf("build opcode %s: %w", spec.name, err)
		}
		opcodes[spec.name] = opcode
	}
	if len(source) > 0 {
		workflow.Image, err = AssembleISAText(ctx, store, source)
		if err != nil {
			return OrderWorkflow{}, err
		}
		return workflow, nil
	}
	assembly := ISAAssembly{ISA: builtins.ISA}
	for index, spec := range specs {
		assembly.Labels = append(assembly.Labels, Label{Name: spec.name, Index: index})
		assembly.Instructions = append(assembly.Instructions, ISAInstruction{Opcode: opcodes[spec.name].CID})
	}
	for _, name := range roleNames {
		assembly.Roles = append(assembly.Roles, workflow.Roles[name].CID)
	}
	for _, name := range effectNames {
		assembly.SideEffects = append(assembly.SideEffects, workflow.SideEffects[name].CID)
		assembly.Capabilities = append(assembly.Capabilities, workflow.CapabilityClasses[name])
	}
	workflow.Image, err = AssembleISAProgram(ctx, store, assembly)
	if err != nil {
		return OrderWorkflow{}, err
	}
	return workflow, nil
}

func quoteResultBuilder(key, next string, nextRole cid.Cid) func(*orderProgramBuilder) {
	return func(builder *orderProgramBuilder) {
		builder.status(SideEffectSuccess, "quoted")
		builder.put(key, Int(math.MaxInt64))
		builder.emit("jump", Text("handoff"))
		builder.label("quoted")
		builder.copy(isaReplyValueKey, key)
		builder.label("handoff")
		builder.action(ISAActionHandoff, next, nextRole, cid.Undef, "", cid.Undef)
	}
}

func deliveryResultBuilder(statusRequest, failureNext string, failureRole, accountingRole cid.Cid) func(*orderProgramBuilder) {
	return func(builder *orderProgramBuilder) {
		builder.status(SideEffectSuccess, "delivered")
		builder.status(SideEffectUnknown, "unknown")
		builder.action(ISAActionHandoff, failureNext, failureRole, cid.Undef, "", cid.Undef)
		builder.emit("jump", Text("done"))
		builder.label("unknown")
		builder.action(ISAActionContinue, statusRequest, cid.Undef, cid.Undef, "", cid.Undef)
		builder.emit("jump", Text("done"))
		builder.label("delivered")
		builder.action(ISAActionHandoff, "accounting-settle-request", accountingRole, cid.Undef, "", cid.Undef)
		builder.label("done")
		builder.done()
	}
}

func deliveryStatusBuilder(accounting, buyer cid.Cid) func(*orderProgramBuilder) {
	return func(builder *orderProgramBuilder) {
		builder.status(SideEffectSuccess, "delivered")
		builder.action(ISAActionHandoff, "buyer-delivery-uncertain", buyer, cid.Undef, "", cid.Undef)
		builder.emit("jump", Text("done"))
		builder.label("delivered")
		builder.action(ISAActionHandoff, "accounting-settle-request", accounting, cid.Undef, "", cid.Undef)
		builder.label("done")
		builder.done()
	}
}

// PutOrderInitialState stores the initial durable state for one order run.
func PutOrderInitialState(ctx context.Context, store Store, workflow OrderWorkflow, order cid.Cid) (cid.Cid, error) {
	if store == nil || !order.Defined() {
		return cid.Undef, fmt.Errorf("store and order are required")
	}
	return PutStateForProfile(ctx, store, workflow.Builtins.Kernel.Protocols.Profile, State{Data: map[string]Value{
		"order": Link(order), "rework-count": Int(0),
	}})
}

// PutISAValue stores one canonical value block for side-effect reply payloads.
func PutISAValue(ctx context.Context, store Store, workflow OrderWorkflow, value Value) (cid.Cid, error) {
	return putValueForProfile(ctx, store, workflow.Builtins.Kernel.Protocols, value)
}

// OrderedWorkflowNames returns stable names for harnesses and documentation.
func OrderedWorkflowNames(values map[string]cid.Cid) []string {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
