package gridmachine

import (
	"context"
	"embed"
	"fmt"
	"sort"

	"github.com/ipfs/go-cid"
)

//go:embed libgrid/*.gridasm
var libgridSourceFS embed.FS

var libgridSourcePaths = []string{
	"libgrid/node-v1.gridasm",
	"libgrid/service-finance-v1.gridasm",
	"libgrid/service-factory-v1.gridasm",
	"libgrid/service-inspection-v1.gridasm",
	"libgrid/service-carrier-a-v1.gridasm",
	"libgrid/service-carrier-b-v1.gridasm",
}

var libgridV2SourcePaths = []string{
	"libgrid/node-v2.gridasm",
	"libgrid/service-finance-v2.gridasm",
	"libgrid/service-factory-v2.gridasm",
	"libgrid/service-inspection-v2.gridasm",
	"libgrid/service-carrier-a-v2.gridasm",
	"libgrid/service-carrier-b-v2.gridasm",
}

type LibgridSources struct {
	Node     GridModule
	Services map[string]GridModule
}

// BootstrapLibgridSources parses and stores the maintained gridasm sources.
func BootstrapLibgridSources(ctx context.Context, store Store) (LibgridSources, error) {
	return bootstrapLibgridSourceSet(ctx, store, libgridSourcePaths, 1)
}

// BootstrapLibgridSourcesV2 parses and stores the complete-node source set.
// Keeping this entry point separate prevents a caller from silently changing
// the source identities used by version 1 compatibility artifacts.
func BootstrapLibgridSourcesV2(ctx context.Context, store Store) (LibgridSources, error) {
	return bootstrapLibgridSourceSet(ctx, store, libgridV2SourcePaths, 2)
}

func bootstrapLibgridSourceSet(ctx context.Context, store Store, paths []string, version uint64) (LibgridSources, error) {
	if store == nil {
		return LibgridSources{}, fmt.Errorf("store is required")
	}
	result := LibgridSources{Services: make(map[string]GridModule)}
	for _, path := range paths {
		source, err := libgridSourceFS.ReadFile(path)
		if err != nil {
			return LibgridSources{}, err
		}
		module, err := PutGridModuleSource(ctx, store, source)
		if err != nil {
			return LibgridSources{}, fmt.Errorf("%s: %w", path, err)
		}
		if module.Version != version {
			return LibgridSources{}, fmt.Errorf("%s selects module version %d, want %d", path, module.Version, version)
		}
		if module.Name == "libgrid.node" {
			result.Node = module
			continue
		}
		result.Services[module.Name] = module
	}
	if !result.Node.CID.Defined() || len(result.Services) != 5 {
		return LibgridSources{}, fmt.Errorf("maintained libgrid source set is incomplete")
	}
	if err := validateLibgridNodeModule(result.Node); err != nil {
		return LibgridSources{}, err
	}
	for name, module := range result.Services {
		if _, err := CompileServiceBehavior(module); err != nil {
			return LibgridSources{}, fmt.Errorf("%s: %w", name, err)
		}
	}
	return result, nil
}

func validateLibgridNodeModule(module GridModule) error {
	wantExports := []string{"run", "recover", "receive", "dispatch", "service", "send"}
	if module.Name != "libgrid.node" {
		return fmt.Errorf("libgrid node module has name %q", module.Name)
	}
	if len(module.Exports) != len(wantExports) {
		return fmt.Errorf("libgrid node exports are incomplete")
	}
	for index := range wantExports {
		if module.Exports[index] != wantExports[index] {
			return fmt.Errorf("libgrid node export %d is %q, want %q", index, module.Exports[index], wantExports[index])
		}
	}
	requiredFunctions := map[string]bool{
		"run": false, "recover": false, "receive": false, "verify-frame": false,
		"persist-incoming": false, "acknowledge": false, "dispatch": false,
		"service": false, "queue-outgoing": false, "send": false, "retry": false,
	}
	for _, function := range module.Functions {
		if _, found := requiredFunctions[function.Name]; found {
			requiredFunctions[function.Name] = true
		}
	}
	for name, found := range requiredFunctions {
		if !found {
			return fmt.Errorf("libgrid node function %q is missing", name)
		}
	}
	return nil
}

type ServiceRule struct {
	Effect   string
	Statuses []SideEffectStatus
	Payload  Value
}

type ServiceBehavior struct {
	Module cid.Cid
	Name   string
	Rules  []ServiceRule
}

// CompileServiceBehavior derives deterministic service rules exclusively from
// the maintained gridasm module instructions.
func CompileServiceBehavior(module GridModule) (ServiceBehavior, error) {
	if len(module.Functions) != 1 || module.Functions[0].Name != "handle" ||
		len(module.Exports) != 1 || module.Exports[0] != "handle" {
		return ServiceBehavior{}, fmt.Errorf("service module must export one handle function")
	}
	result := ServiceBehavior{Module: module.CID, Name: module.Name}
	seen := make(map[string]bool)
	instructions := module.Functions[0].Instructions
	for index, instruction := range instructions {
		if instruction.Operation == "return" {
			if index != len(instructions)-1 || len(instruction.Operands) != 0 {
				return ServiceBehavior{}, fmt.Errorf("service return must be the final instruction")
			}
			continue
		}
		if instruction.Operation != "service-accept" && instruction.Operation != "service-sequence" {
			return ServiceBehavior{}, fmt.Errorf("unsupported service instruction %q", instruction.Operation)
		}
		if len(instruction.Operands) != 3 || !instruction.Operands[0].IsValue ||
			instruction.Operands[0].Value.Kind != ValueText || !instruction.Operands[2].IsValue {
			return ServiceBehavior{}, fmt.Errorf("service instruction at line %d has invalid operands", instruction.Line)
		}
		effect := instruction.Operands[0].Value.Text
		if effect == "" || seen[effect] {
			return ServiceBehavior{}, fmt.Errorf("service effect %q is empty or duplicated", effect)
		}
		seen[effect] = true
		rule := ServiceRule{Effect: effect, Payload: cloneValue(instruction.Operands[2].Value)}
		statusValue := instruction.Operands[1]
		if !statusValue.IsValue {
			return ServiceBehavior{}, fmt.Errorf("service status at line %d is not a value", instruction.Line)
		}
		switch instruction.Operation {
		case "service-accept":
			if statusValue.Value.Kind != ValueText {
				return ServiceBehavior{}, fmt.Errorf("service status at line %d is not text", instruction.Line)
			}
			rule.Statuses = []SideEffectStatus{SideEffectStatus(statusValue.Value.Text)}
		case "service-sequence":
			if statusValue.Value.Kind != ValueList || len(statusValue.Value.List) == 0 {
				return ServiceBehavior{}, fmt.Errorf("service status sequence at line %d is empty", instruction.Line)
			}
			for _, item := range statusValue.Value.List {
				if item.Kind != ValueText {
					return ServiceBehavior{}, fmt.Errorf("service status sequence at line %d contains non-text", instruction.Line)
				}
				rule.Statuses = append(rule.Statuses, SideEffectStatus(item.Text))
			}
		}
		for _, status := range rule.Statuses {
			switch status {
			case SideEffectSuccess, SideEffectFailed, SideEffectUnknown:
			default:
				return ServiceBehavior{}, fmt.Errorf("service effect %q has invalid status %q", effect, status)
			}
		}
		result.Rules = append(result.Rules, rule)
	}
	if len(result.Rules) == 0 || len(instructions) == 0 || instructions[len(instructions)-1].Operation != "return" {
		return ServiceBehavior{}, fmt.Errorf("service module has no rules or final return")
	}
	sort.Slice(result.Rules, func(left, right int) bool { return result.Rules[left].Effect < result.Rules[right].Effect })
	return result, nil
}

func (behavior ServiceBehavior) Rule(effect string) (ServiceRule, bool) {
	index := sort.Search(len(behavior.Rules), func(index int) bool { return behavior.Rules[index].Effect >= effect })
	if index >= len(behavior.Rules) || behavior.Rules[index].Effect != effect {
		return ServiceRule{}, false
	}
	return behavior.Rules[index], true
}
