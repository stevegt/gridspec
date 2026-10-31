package gridmachine

import (
	"context"
	_ "embed"
	"fmt"
	"sort"
	"strings"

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

// bootstrapOrderWorkflow assembles the maintained source without any
// application-specific Go builder. The source declares its data, roles,
// side-effect protocols, opcode bodies, and top-level instruction sequence.
func bootstrapOrderWorkflow(ctx context.Context, store Store, source []byte) (OrderWorkflow, error) {
	if store == nil {
		return OrderWorkflow{}, fmt.Errorf("store is required")
	}
	if len(source) == 0 {
		return OrderWorkflow{}, fmt.Errorf("order workflow gridasm source is required")
	}
	builtins, err := BootstrapISA(ctx, store)
	if err != nil {
		return OrderWorkflow{}, err
	}
	assembly, err := ParseISAAssembly(source)
	if err != nil {
		return OrderWorkflow{}, err
	}
	image, err := AssembleISAProgram(ctx, store, assembly)
	if err != nil {
		return OrderWorkflow{}, err
	}
	workflow := OrderWorkflow{
		Builtins: builtins, Image: image, Roles: make(map[string]RoleDefinition),
		SideEffects:       make(map[string]SideEffectProtocol),
		CapabilityClasses: make(map[string]cid.Cid), Results: make(map[string]cid.Cid),
	}
	machine, err := LoadISAProgram(ctx, store, image.Descriptor)
	if err != nil {
		return OrderWorkflow{}, err
	}
	for _, roleCID := range machine.descriptor.Roles {
		role, err := LoadRoleDefinition(ctx, store, roleCID)
		if err != nil {
			return OrderWorkflow{}, err
		}
		workflow.Roles[role.Name] = role
	}
	for _, effectCID := range machine.descriptor.SideEffects {
		effect, err := LoadSideEffectProtocol(ctx, store, effectCID)
		if err != nil {
			return OrderWorkflow{}, err
		}
		workflow.CapabilityClasses[effect.Name] = effect.CapabilityClass
		workflow.SideEffects[effect.Name] = effect
	}
	if assembly.Source == nil {
		return OrderWorkflow{}, fmt.Errorf("order workflow source has no local declarations")
	}
	for _, declaration := range assembly.Source.Data {
		if !strings.HasPrefix(declaration.Name, "result-") {
			continue
		}
		result, err := gridwire.RawCID([]byte(declaration.Text))
		if err != nil {
			return OrderWorkflow{}, err
		}
		if _, err := readExact(ctx, store, result); err != nil {
			return OrderWorkflow{}, err
		}
		workflow.Results[strings.TrimPrefix(declaration.Name, "result-")] = result
	}
	return workflow, nil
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
