package gridmachine

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"go/format"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/gridwire"
)

type targetValue struct {
	Kind  string        `json:"kind"`
	Bool  bool          `json:"bool"`
	Int   string        `json:"int"`
	Text  string        `json:"text"`
	Bytes string        `json:"bytes"`
	CID   string        `json:"cid"`
	List  []targetValue `json:"list"`
}

type targetMicroInstruction struct {
	Operation string        `json:"operation"`
	Operands  []targetValue `json:"operands"`
	Target    int           `json:"target"`
	Fuel      uint64        `json:"fuel"`
}

type targetRoleInstruction struct {
	PC         string                   `json:"pc"`
	Opcode     string                   `json:"opcode"`
	Name       string                   `json:"name"`
	Executable string                   `json:"executable"`
	Operands   []targetValue            `json:"operands"`
	Microcode  []targetMicroInstruction `json:"microcode"`
}

type targetRoleProgram struct {
	Version      string                  `json:"version"`
	Program      string                  `json:"program"`
	ISA          string                  `json:"isa"`
	Role         string                  `json:"role"`
	Backend      string                  `json:"backend"`
	Target       string                  `json:"target"`
	Instructions []targetRoleInstruction `json:"instructions"`
}

var targetSupportedOperations = map[string]struct{}{
	"push-operand": {}, "stack-drop": {}, "state-get": {}, "state-put": {},
	"value-equal": {}, "value-compare": {}, "bool-and": {},
	"branch-if-label": {}, "jump-label": {},
}

// CompileRoleArtifact deterministically derives one role-restricted target
// implementation. Generated blocks remain detached until Materialize is
// called; exact compiler and target documents are materialized in base as
// dependencies.
func CompileRoleArtifact(ctx context.Context, base Store, request TargetBuildRequest) (TargetBuildResult, error) {
	if base == nil || !request.Program.Defined() || !request.Role.Defined() || !request.Backend.Defined() || !request.Target.Defined() {
		return TargetBuildResult{}, fmt.Errorf("complete target build request is required")
	}
	builtins, err := BootstrapTargets(ctx, base)
	if err != nil {
		return TargetBuildResult{}, err
	}
	if err := validateTargetSelection(builtins, request.Backend, request.Target); err != nil {
		return TargetBuildResult{}, err
	}
	machine, err := LoadISAProgram(ctx, base, request.Program)
	if err != nil {
		return TargetBuildResult{}, err
	}
	if !containsCID(machine.descriptor.Roles, request.Role) {
		return TargetBuildResult{}, machineError(ErrorInvalidProgram, request.Role, "target role is not declared by program")
	}
	plan, sourceMap, err := buildTargetRoleProgram(ctx, base, machine, request)
	if err != nil {
		return TargetBuildResult{}, err
	}
	compiler, err := targetCompilerForBackend(builtins, request.Backend)
	if err != nil {
		return TargetBuildResult{}, err
	}
	source, err := renderTargetSource(plan, builtins, request.Backend)
	if err != nil {
		return TargetBuildResult{}, err
	}
	// The generated source carries its own direct semantic inputs and compiler.
	// This comment is part of the compiler output, so later compilation stages
	// can copy the complete chain without consulting a receipt or a block store.
	inputs, err := appendCompileStep(BuildInputs{}, []cid.Cid{
		request.Program, request.Role, request.Backend, request.Target, builtins.Step,
	}, compiler)
	if err != nil {
		return TargetBuildResult{}, err
	}
	comment := "//"
	if request.Backend.Equals(builtins.WAT) {
		comment = ";;"
	}
	source, err = embedBuildInputsText(source, comment, inputs)
	if err != nil {
		return TargetBuildResult{}, err
	}
	overlay := cas.NewOverlay(base)
	sourceCID, err := gridwire.RawCID(source)
	if err != nil {
		return TargetBuildResult{}, err
	}
	if err := overlay.Put(ctx, sourceCID, source); err != nil {
		return TargetBuildResult{}, err
	}
	sourceMapCID, err := putTargetSourceMap(ctx, overlay, builtins.Protocols, request.Program, request.Role, sourceMap)
	if err != nil {
		return TargetBuildResult{}, err
	}
	accepted := make([]cid.Cid, len(sourceMap))
	for index, entry := range sourceMap {
		accepted[index] = entry.PC
	}
	accepted, err = canonicalCIDs(accepted)
	if err != nil {
		return TargetBuildResult{}, err
	}
	artifact, err := putTargetArtifact(ctx, overlay, builtins.Protocols, TargetArtifact{
		Program: request.Program, ISA: machine.descriptor.ISA, Role: request.Role,
		Backend: request.Backend, Target: request.Target, Source: sourceCID,
		SourceMap: sourceMapCID, AcceptedPCs: accepted,
	})
	if err != nil {
		return TargetBuildResult{}, err
	}
	receipt, err := putTargetBuildReceipt(ctx, overlay, builtins.Protocols, TargetBuildReceipt{
		Program: request.Program, ISA: machine.descriptor.ISA, Role: request.Role,
		Compiler: compiler, Backend: request.Backend, Target: request.Target,
		Artifact: artifact.CID, Source: sourceCID, SourceMap: sourceMapCID,
		Conformance: builtins.Conformance,
	})
	if err != nil {
		return TargetBuildResult{}, err
	}
	blocks, err := targetBlocks(ctx, overlay, sourceCID, sourceMapCID, artifact.CID, receipt.CID)
	if err != nil {
		return TargetBuildResult{}, err
	}
	required, err := targetBuildRequiredCIDs(ctx, base, request.Program, request.Backend, request.Target)
	if err != nil {
		return TargetBuildResult{}, err
	}
	result := TargetBuildResult{
		Artifact: artifact.CID, Receipt: receipt.CID, SourceMap: sourceMapCID,
		Source: sourceCID, Blocks: blocks, Required: required,
	}
	if err := validateTargetBuildResult(result); err != nil {
		return TargetBuildResult{}, err
	}
	return result, nil
}

func buildTargetRoleProgram(ctx context.Context, store Store, machine *ISAMachine, request TargetBuildRequest) (targetRoleProgram, []TargetSourceMapEntry, error) {
	ordered := orderedISAInstructions(machine)
	plan := targetRoleProgram{
		Version: "grid-target-role/v0", Program: request.Program.String(),
		ISA: machine.descriptor.ISA.String(), Role: request.Role.String(),
		Backend: request.Backend.String(), Target: request.Target.String(),
	}
	entries := make([]TargetSourceMapEntry, 0)
	for _, pc := range ordered {
		instruction := machine.instructions[pc.KeyString()]
		opcode := machine.opcodes[instruction.Opcode.KeyString()]
		if !opcode.Role.Equals(request.Role) {
			continue
		}
		executable, err := Load(ctx, store, opcode.Executable)
		if err != nil {
			return targetRoleProgram{}, nil, err
		}
		microcode, err := compileTargetMicrocode(executable)
		if err != nil {
			return targetRoleProgram{}, nil, machineError(ErrorUnsupportedOpcode, opcode.CID, "target opcode %q: %v", opcode.Name, err)
		}
		plan.Instructions = append(plan.Instructions, targetRoleInstruction{
			PC: pc.String(), Opcode: opcode.CID.String(), Name: opcode.Name,
			Executable: opcode.Executable.String(), Operands: targetValues(instruction.Operands),
			Microcode: microcode,
		})
		entries = append(entries, TargetSourceMapEntry{PC: pc, Opcode: opcode.CID, Executable: opcode.Executable})
	}
	if len(plan.Instructions) == 0 {
		return targetRoleProgram{}, nil, machineError(ErrorInvalidProgram, request.Role, "role has no program instructions")
	}
	return plan, entries, nil
}

func orderedISAInstructions(machine *ISAMachine) []cid.Cid {
	backward := make([]cid.Cid, 0, len(machine.instructions))
	for current := machine.descriptor.Head; current.Defined(); current = machine.instructions[current.KeyString()].Previous {
		backward = append(backward, current)
	}
	for left, right := 0, len(backward)-1; left < right; left, right = left+1, right-1 {
		backward[left], backward[right] = backward[right], backward[left]
	}
	return backward
}

func compileTargetMicrocode(machine *Machine) ([]targetMicroInstruction, error) {
	ordered := orderedMachineEvents(machine)
	indexByCID := make(map[string]int, len(ordered))
	for index, eventCID := range ordered {
		indexByCID[eventCID.KeyString()] = index
	}
	result := make([]targetMicroInstruction, len(ordered))
	for index, eventCID := range ordered {
		event := machine.events[eventCID.String()]
		module := machine.modules[event.Opcode.String()]
		if _, supported := targetSupportedOperations[module.Body.Operation]; !supported {
			return nil, fmt.Errorf("operation %q is not supported", module.Body.Operation)
		}
		item := targetMicroInstruction{
			Operation: module.Body.Operation, Operands: targetValues(event.Operands),
			Target: -1, Fuel: module.Fuel,
		}
		if module.Body.Operation == "branch-if-label" || module.Body.Operation == "jump-label" {
			if len(event.Operands) != 1 || event.Operands[0].Kind != ValueText {
				return nil, fmt.Errorf("control operation has invalid label")
			}
			targetCID := machine.control[event.Operands[0].Text]
			target, found := indexByCID[targetCID.KeyString()]
			if !found {
				return nil, fmt.Errorf("control target is outside opcode")
			}
			item.Target = target
		}
		result[index] = item
	}
	return result, nil
}

func renderTargetSource(plan targetRoleProgram, builtins TargetBuiltins, backend cid.Cid) ([]byte, error) {
	if backend.Equals(builtins.BrowserJS) {
		return renderJavaScriptTarget(plan, builtins.Step.String())
	}
	if backend.Equals(builtins.FreestandingC) {
		return renderCTarget(plan, builtins.Step.String())
	}
	if backend.Equals(builtins.GoSource) {
		return renderGoTarget(plan, builtins.Step.String())
	}
	if backend.Equals(builtins.RustSource) {
		return renderRustTarget(plan, builtins.Step.String())
	}
	if backend.Equals(builtins.WAT) {
		return renderWATTarget(plan, builtins.Step.String())
	}
	return nil, fmt.Errorf("unsupported target backend")
}

func targetValues(values []Value) []targetValue {
	result := make([]targetValue, len(values))
	for index, value := range values {
		result[index] = makeTargetValue(value)
	}
	return result
}

func makeTargetValue(value Value) targetValue {
	result := targetValue{Kind: string(value.Kind), Bool: value.Bool, Int: strconv.FormatInt(value.Int, 10), Text: value.Text}
	if len(value.Bytes) > 0 {
		result.Bytes = base64.RawStdEncoding.EncodeToString(value.Bytes)
	}
	if value.CID.Defined() {
		result.CID = value.CID.String()
	}
	result.List = targetValues(value.List)
	return result
}

func renderJavaScriptTarget(plan targetRoleProgram, stepProtocol string) ([]byte, error) {
	encoded, err := json.Marshal(plan)
	if err != nil {
		return nil, err
	}
	var source strings.Builder
	source.WriteString("// Code generated by the content-addressed Grid role compiler; DO NOT EDIT.\n")
	source.WriteString("const gridPlan = ")
	source.Write(encoded)
	source.WriteString(";\n")
	source.WriteString(`
export const gridProgramCID = gridPlan.program;
export const gridISACID = gridPlan.isa;
export const gridRoleCID = gridPlan.role;
export const gridTargetCID = gridPlan.target;
export const gridStepProtocolCID = ` + strconv.Quote(stepProtocol) + `;
export const gridInstructionCIDs = Object.freeze(gridPlan.instructions.map((item) => item.pc));

const reservedOutput = ["grid.action", "grid.next", "grid.role", "grid.side-effect", "grid.payload", "grid.result", "grid.operands"];
const reservedAll = [...reservedOutput, "grid.reply-status", "grid.reply-payload", "grid.reply-value"];

function cloneValue(value) {
  if (value === undefined) return undefined;
  return {kind: value.kind, bool: !!value.bool, int: String(value.int ?? "0"), text: value.text ?? "", bytes: value.bytes ?? "", cid: value.cid ?? "", list: (value.list ?? []).map(cloneValue)};
}
function cloneState(state) {
  const data = {};
  for (const [key, value] of Object.entries(state.data ?? {})) data[key] = cloneValue(value);
  return {data, stack: (state.stack ?? []).map(cloneValue)};
}
function compareValues(left, right) {
  if (left.kind !== right.kind) return left.kind < right.kind ? -1 : 1;
  if (left.kind === "null") return 0;
  if (left.kind === "bool") return left.bool === right.bool ? 0 : (left.bool ? 1 : -1);
  if (left.kind === "int64") { const a = BigInt(left.int), b = BigInt(right.int); return a === b ? 0 : (a < b ? -1 : 1); }
  const a = left.kind === "cid" ? left.cid : left.text;
  const b = right.kind === "cid" ? right.cid : right.text;
  return a === b ? 0 : (a < b ? -1 : 1);
}
function pop(stack) { if (stack.length === 0) throw new Error("stack-underflow"); return stack.pop(); }
function validAction(value) { return value && value.kind === "text" && ["continue", "request", "handoff", "halt"].includes(value.text); }
function valueWeight(value) {
  if (value.kind === "text") return BigInt(new TextEncoder().encode(value.text).length);
  if (value.kind === "bytes") return BigInt(atob(value.bytes).length);
  if (value.kind === "list") return BigInt(value.list.length) + value.list.reduce((sum, item) => sum + valueWeight(item), 0n);
  return 1n;
}
function variableOperation(operation) {
  return ["list-", "bytes-", "text-", "json-", "hex-", "cbor-", "value-"].some((prefix) => operation.startsWith(prefix)) || operation === "grid-envelope";
}

export function gridAcceptsPC(pc) { return gridPlan.instructions.some((item) => item.pc === pc); }

export function gridReduce(pc, inputState) {
  return gridReduceWithLimits(pc, inputState, {maxOpcodeFuel: (1n << 64n) - 1n, maxOpcodeSteps: (1n << 64n) - 1n});
}

export function gridReduceWithLimits(pc, inputState, limits) {
  const instruction = gridPlan.instructions.find((item) => item.pc === pc);
  if (!instruction) return {status: "wrong-role"};
  const state = cloneState(inputState);
  for (const key of reservedOutput) delete state.data[key];
  state.data["grid.operands"] = {kind: "list", bool: false, int: "0", text: "", bytes: "", cid: "", list: instruction.operands.map(cloneValue)};
  let cursor = 0;
  let remaining = BigInt(limits.maxOpcodeFuel);
  let steps = 0n;
  try {
    while (cursor < instruction.microcode.length) {
      const item = instruction.microcode[cursor];
      if (steps >= BigInt(limits.maxOpcodeSteps)) return {status: "limit", code: "opcode-steps"};
      let required = BigInt(item.fuel);
      if (variableOperation(item.operation)) {
        for (const value of item.operands) required += valueWeight(value);
        for (const value of state.stack) required += valueWeight(value);
      }
      if (remaining < required) return {status: "limit", code: "opcode-fuel"};
      remaining -= required;
      steps++;
      switch (item.operation) {
        case "push-operand": state.stack.push(cloneValue(item.operands[0])); cursor++; break;
        case "stack-drop": pop(state.stack); cursor++; break;
        case "state-get": {
          const value = state.data[item.operands[0].text];
          if (value === undefined) throw new Error("missing-binding");
          state.stack.push(cloneValue(value)); cursor++; break;
        }
        case "state-put": state.data[item.operands[0].text] = cloneValue(pop(state.stack)); cursor++; break;
        case "value-equal": {
          const right = pop(state.stack), left = pop(state.stack);
          state.stack.push({kind: "bool", bool: compareValues(left, right) === 0, int: "0", text: "", bytes: "", cid: "", list: []}); cursor++; break;
        }
        case "value-compare": {
          const right = pop(state.stack), left = pop(state.stack);
          state.stack.push({kind: "int64", bool: false, int: String(compareValues(left, right)), text: "", bytes: "", cid: "", list: []}); cursor++; break;
        }
        case "bool-and": {
          const right = pop(state.stack), left = pop(state.stack);
          if (left.kind !== "bool" || right.kind !== "bool") throw new Error("type-error");
          state.stack.push({kind: "bool", bool: left.bool && right.bool, int: "0", text: "", bytes: "", cid: "", list: []}); cursor++; break;
        }
        case "branch-if-label": {
          const condition = pop(state.stack);
          if (condition.kind !== "bool") throw new Error("type-error");
          cursor = condition.bool ? item.target : cursor + 1; break;
        }
        case "jump-label": cursor = item.target; break;
        default: throw new Error("unsupported-operation");
      }
    }
    const action = state.data["grid.action"];
    if (!validAction(action)) throw new Error("invalid-action");
    const result = {
      status: "ok", state, action: cloneValue(action), next: cloneValue(state.data["grid.next"]),
      role: cloneValue(state.data["grid.role"]), sideEffect: cloneValue(state.data["grid.side-effect"]),
      payload: cloneValue(state.data["grid.payload"]), result: cloneValue(state.data["grid.result"]),
    };
    for (const key of reservedAll) delete state.data[key];
    return result;
  } catch (error) {
    return {status: "trap", code: String(error.message || error)};
  }
}
`)
	return []byte(source.String()), nil
}

func renderGoTarget(plan targetRoleProgram, stepProtocol string) ([]byte, error) {
	encoded, err := json.Marshal(plan)
	if err != nil {
		return nil, err
	}
	var source strings.Builder
	source.WriteString("// Code generated by the content-addressed Grid role compiler; DO NOT EDIT.\n")
	source.WriteString("package gridrole\n\n")
	source.WriteString("import (\n\t\"encoding/base64\"\n\t\"encoding/json\"\n\t\"strconv\"\n\t\"strings\"\n)\n\n")
	source.WriteString("const GridProgramCID = " + strconv.Quote(plan.Program) + "\n")
	source.WriteString("const GridISACID = " + strconv.Quote(plan.ISA) + "\n")
	source.WriteString("const GridRoleCID = " + strconv.Quote(plan.Role) + "\n")
	source.WriteString("const GridTargetCID = " + strconv.Quote(plan.Target) + "\n")
	source.WriteString("const GridStepProtocolCID = " + strconv.Quote(stepProtocol) + "\n")
	source.WriteString("const gridPlanJSON = " + strconv.Quote(string(encoded)) + "\n")
	source.WriteString(`

type Value struct {
	Kind  string  ` + "`json:\"kind\"`" + `
	Bool  bool    ` + "`json:\"bool\"`" + `
	Int   string  ` + "`json:\"int\"`" + `
	Text  string  ` + "`json:\"text\"`" + `
	Bytes string  ` + "`json:\"bytes\"`" + `
	CID   string  ` + "`json:\"cid\"`" + `
	List  []Value ` + "`json:\"list\"`" + `
}

type State struct {
	Data  map[string]Value
	Stack []Value
}

type Limits struct {
	MaxOpcodeFuel  uint64
	MaxOpcodeSteps uint64
}

type Result struct {
	Status     string
	Code       string
	State      State
	Action     Value
	Next       Value
	Role       Value
	SideEffect Value
	Payload    Value
	Result     Value
}

type gridOperation struct {
	Operation string  ` + "`json:\"operation\"`" + `
	Operands  []Value ` + "`json:\"operands\"`" + `
	Target    int     ` + "`json:\"target\"`" + `
	Fuel      uint64  ` + "`json:\"fuel\"`" + `
}

type gridInstruction struct {
	PC         string          ` + "`json:\"pc\"`" + `
	Opcode     string          ` + "`json:\"opcode\"`" + `
	Name       string          ` + "`json:\"name\"`" + `
	Executable string          ` + "`json:\"executable\"`" + `
	Operands   []Value         ` + "`json:\"operands\"`" + `
	Microcode  []gridOperation ` + "`json:\"microcode\"`" + `
}

type gridRolePlan struct {
	Instructions []gridInstruction ` + "`json:\"instructions\"`" + `
}

var gridPlan gridRolePlan
var GridInstructionCIDs []string

func init() {
	if err := json.Unmarshal([]byte(gridPlanJSON), &gridPlan); err != nil {
		panic("invalid generated Grid role plan: " + err.Error())
	}
	GridInstructionCIDs = make([]string, len(gridPlan.Instructions))
	for index, instruction := range gridPlan.Instructions {
		GridInstructionCIDs[index] = instruction.PC
	}
}

var reservedOutput = []string{
	"grid.action", "grid.next", "grid.role", "grid.side-effect",
	"grid.payload", "grid.result", "grid.operands",
}

var reservedAll = append(append([]string{}, reservedOutput...),
	"grid.reply-status", "grid.reply-payload", "grid.reply-value")

func cloneValue(value Value) Value {
	result := value
	result.List = make([]Value, len(value.List))
	for index, item := range value.List {
		result.List[index] = cloneValue(item)
	}
	return result
}

func cloneState(input State) State {
	state := State{Data: make(map[string]Value, len(input.Data)), Stack: make([]Value, len(input.Stack))}
	for key, value := range input.Data {
		state.Data[key] = cloneValue(value)
	}
	for index, value := range input.Stack {
		state.Stack[index] = cloneValue(value)
	}
	return state
}

func compareValues(left, right Value) (int, bool) {
	if left.Kind != right.Kind {
		return strings.Compare(left.Kind, right.Kind), true
	}
	switch left.Kind {
	case "null":
		return 0, true
	case "bool":
		if left.Bool == right.Bool {
			return 0, true
		}
		if left.Bool {
			return 1, true
		}
		return -1, true
	case "int64":
		leftInt, leftErr := strconv.ParseInt(left.Int, 10, 64)
		rightInt, rightErr := strconv.ParseInt(right.Int, 10, 64)
		if leftErr != nil || rightErr != nil {
			return 0, false
		}
		if leftInt < rightInt {
			return -1, true
		}
		if leftInt > rightInt {
			return 1, true
		}
		return 0, true
	case "text":
		return strings.Compare(left.Text, right.Text), true
	case "bytes":
		return strings.Compare(left.Bytes, right.Bytes), true
	case "cid":
		return strings.Compare(left.CID, right.CID), true
	case "list":
		for index := 0; index < len(left.List) && index < len(right.List); index++ {
			comparison, valid := compareValues(left.List[index], right.List[index])
			if !valid || comparison != 0 {
				return comparison, valid
			}
		}
		if len(left.List) < len(right.List) {
			return -1, true
		}
		if len(left.List) > len(right.List) {
			return 1, true
		}
		return 0, true
	default:
		return 0, false
	}
}

func pop(stack *[]Value) (Value, bool) {
	if len(*stack) == 0 {
		return Value{}, false
	}
	index := len(*stack) - 1
	value := (*stack)[index]
	*stack = (*stack)[:index]
	return value, true
}

func validAction(value Value) bool {
	if value.Kind != "text" {
		return false
	}
	switch value.Text {
	case "continue", "request", "handoff", "halt":
		return true
	default:
		return false
	}
}

func valueWeight(value Value) uint64 {
	switch value.Kind {
	case "text":
		return uint64(len(value.Text))
	case "bytes":
		decoded, err := base64.RawStdEncoding.DecodeString(value.Bytes)
		if err != nil {
			return ^uint64(0)
		}
		return uint64(len(decoded))
	case "list":
		result := uint64(len(value.List))
		for _, item := range value.List {
			result = saturatingAdd(result, valueWeight(item))
		}
		return result
	default:
		return 1
	}
}

func saturatingAdd(left, right uint64) uint64 {
	if ^uint64(0)-left < right {
		return ^uint64(0)
	}
	return left + right
}

func variableOperation(operation string) bool {
	for _, prefix := range []string{"list-", "bytes-", "text-", "json-", "hex-", "cbor-", "value-"} {
		if strings.HasPrefix(operation, prefix) {
			return true
		}
	}
	return operation == "grid-envelope"
}

func AcceptsPC(pc string) bool {
	for _, instruction := range gridPlan.Instructions {
		if instruction.PC == pc {
			return true
		}
	}
	return false
}

func Reduce(pc string, input State) Result {
	return ReduceWithLimits(pc, input, Limits{MaxOpcodeFuel: ^uint64(0), MaxOpcodeSteps: ^uint64(0)})
}

func ReduceWithLimits(pc string, input State, limits Limits) Result {
	var selected *gridInstruction
	for index := range gridPlan.Instructions {
		if gridPlan.Instructions[index].PC == pc {
			selected = &gridPlan.Instructions[index]
			break
		}
	}
	if selected == nil {
		return Result{Status: "wrong-role"}
	}
	state := cloneState(input)
	for _, key := range reservedOutput {
		delete(state.Data, key)
	}
	operands := make([]Value, len(selected.Operands))
	for index, value := range selected.Operands {
		operands[index] = cloneValue(value)
	}
	state.Data["grid.operands"] = Value{Kind: "list", List: operands}
	cursor := 0
	remaining := limits.MaxOpcodeFuel
	steps := uint64(0)
	for cursor < len(selected.Microcode) {
		if cursor < 0 {
			return Result{Status: "trap", Code: "invalid-control-target"}
		}
		operation := selected.Microcode[cursor]
		if steps >= limits.MaxOpcodeSteps {
			return Result{Status: "limit", Code: "opcode-steps"}
		}
		required := operation.Fuel
		if variableOperation(operation.Operation) {
			for _, value := range operation.Operands {
				required = saturatingAdd(required, valueWeight(value))
			}
			for _, value := range state.Stack {
				required = saturatingAdd(required, valueWeight(value))
			}
		}
		if remaining < required {
			return Result{Status: "limit", Code: "opcode-fuel"}
		}
		remaining -= required
		steps++
		next := cursor + 1
		switch operation.Operation {
		case "push-operand":
			if len(operation.Operands) != 1 {
				return Result{Status: "trap", Code: "invalid-operand"}
			}
			state.Stack = append(state.Stack, cloneValue(operation.Operands[0]))
		case "stack-drop":
			if _, ok := pop(&state.Stack); !ok {
				return Result{Status: "trap", Code: "stack-underflow"}
			}
		case "state-get":
			if len(operation.Operands) != 1 || operation.Operands[0].Kind != "text" {
				return Result{Status: "trap", Code: "invalid-operand"}
			}
			value, found := state.Data[operation.Operands[0].Text]
			if !found {
				return Result{Status: "trap", Code: "missing-binding"}
			}
			state.Stack = append(state.Stack, cloneValue(value))
		case "state-put":
			if len(operation.Operands) != 1 || operation.Operands[0].Kind != "text" {
				return Result{Status: "trap", Code: "invalid-operand"}
			}
			value, ok := pop(&state.Stack)
			if !ok {
				return Result{Status: "trap", Code: "stack-underflow"}
			}
			state.Data[operation.Operands[0].Text] = cloneValue(value)
		case "value-equal", "value-compare":
			right, rightOK := pop(&state.Stack)
			left, leftOK := pop(&state.Stack)
			if !leftOK || !rightOK {
				return Result{Status: "trap", Code: "stack-underflow"}
			}
			comparison, valid := compareValues(left, right)
			if !valid {
				return Result{Status: "trap", Code: "type-error"}
			}
			if operation.Operation == "value-equal" {
				state.Stack = append(state.Stack, Value{Kind: "bool", Bool: comparison == 0})
			} else {
				state.Stack = append(state.Stack, Value{Kind: "int64", Int: strconv.Itoa(comparison)})
			}
		case "bool-and":
			right, rightOK := pop(&state.Stack)
			left, leftOK := pop(&state.Stack)
			if !leftOK || !rightOK {
				return Result{Status: "trap", Code: "stack-underflow"}
			}
			if left.Kind != "bool" || right.Kind != "bool" {
				return Result{Status: "trap", Code: "type-error"}
			}
			state.Stack = append(state.Stack, Value{Kind: "bool", Bool: left.Bool && right.Bool})
		case "branch-if-label":
			condition, ok := pop(&state.Stack)
			if !ok {
				return Result{Status: "trap", Code: "stack-underflow"}
			}
			if condition.Kind != "bool" {
				return Result{Status: "trap", Code: "type-error"}
			}
			if condition.Bool {
				next = operation.Target
			}
		case "jump-label":
			next = operation.Target
		default:
			return Result{Status: "trap", Code: "unsupported-operation"}
		}
		cursor = next
	}
	if cursor != len(selected.Microcode) {
		return Result{Status: "trap", Code: "invalid-control-target"}
	}
	action, found := state.Data["grid.action"]
	if !found || !validAction(action) {
		return Result{Status: "trap", Code: "invalid-action"}
	}
	result := Result{Status: "ok", Action: cloneValue(action)}
	result.Next = cloneValue(state.Data["grid.next"])
	result.Role = cloneValue(state.Data["grid.role"])
	result.SideEffect = cloneValue(state.Data["grid.side-effect"])
	result.Payload = cloneValue(state.Data["grid.payload"])
	result.Result = cloneValue(state.Data["grid.result"])
	for _, key := range reservedAll {
		delete(state.Data, key)
	}
	result.State = state
	return result
}
`)
	formatted, err := format.Source([]byte(source.String()))
	if err != nil {
		return nil, fmt.Errorf("format generated Go target: %w", err)
	}
	return formatted, nil
}

func renderRustTarget(plan targetRoleProgram, stepProtocol string) ([]byte, error) {
	var source strings.Builder
	write := func(format string, values ...any) { _, _ = fmt.Fprintf(&source, format, values...) }
	source.WriteString("// Code generated by the content-addressed Grid role compiler; DO NOT EDIT.\n")
	source.WriteString("use std::cmp::Ordering;\nuse std::collections::BTreeMap;\n\n")
	write("pub const GRID_PROGRAM_CID: &str = %s;\n", rustString(plan.Program))
	write("pub const GRID_ISA_CID: &str = %s;\n", rustString(plan.ISA))
	write("pub const GRID_ROLE_CID: &str = %s;\n", rustString(plan.Role))
	write("pub const GRID_TARGET_CID: &str = %s;\n", rustString(plan.Target))
	write("pub const GRID_STEP_PROTOCOL_CID: &str = %s;\n", rustString(stepProtocol))
	source.WriteString("pub static GRID_INSTRUCTION_CIDS: &[&str] = &[\n")
	for _, instruction := range plan.Instructions {
		write("    %s,\n", rustString(instruction.PC))
	}
	source.WriteString("];\n\n")
	source.WriteString(`#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Value {
    Null,
    Bool(bool),
    Int(i64),
    Text(String),
    Bytes(Vec<u8>),
    Cid(String),
    List(Vec<Value>),
}

impl Default for Value {
    fn default() -> Self { Self::Null }
}

#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct State {
    pub data: BTreeMap<String, Value>,
    pub stack: Vec<Value>,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Limits {
    pub max_opcode_fuel: u64,
    pub max_opcode_steps: u64,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Result {
    pub status: &'static str,
    pub code: &'static str,
    pub state: State,
    pub action: Value,
    pub next: Value,
    pub role: Value,
    pub side_effect: Value,
    pub payload: Value,
    pub result: Value,
}

impl Result {
    fn failure(status: &'static str, code: &'static str) -> Self {
        Self {
            status,
            code,
            state: State::default(),
            action: Value::Null,
            next: Value::Null,
            role: Value::Null,
            side_effect: Value::Null,
            payload: Value::Null,
            result: Value::Null,
        }
    }
}

#[derive(Clone, Debug)]
struct Operation {
    operation: &'static str,
    operands: Vec<Value>,
    target: isize,
    fuel: u64,
}

#[derive(Clone, Debug)]
struct Instruction {
    operands: Vec<Value>,
    microcode: Vec<Operation>,
}

fn instruction_for(pc: &str) -> Option<Instruction> {
    match pc {
`)
	for _, instruction := range plan.Instructions {
		write("        %s => Some(Instruction {\n", rustString(instruction.PC))
		source.WriteString("            operands: vec![\n")
		for _, operand := range instruction.Operands {
			literal, err := rustValue(operand)
			if err != nil {
				return nil, err
			}
			write("                %s,\n", literal)
		}
		source.WriteString("            ],\n            microcode: vec![\n")
		for _, operation := range instruction.Microcode {
			source.WriteString("                Operation {\n")
			write("                    operation: %s,\n", rustString(operation.Operation))
			source.WriteString("                    operands: vec![\n")
			for _, operand := range operation.Operands {
				literal, err := rustValue(operand)
				if err != nil {
					return nil, err
				}
				write("                        %s,\n", literal)
			}
			write("                    ],\n                    target: %d_isize,\n                    fuel: %d_u64,\n                },\n", operation.Target, operation.Fuel)
		}
		source.WriteString("            ],\n        }),\n")
	}
	source.WriteString(`        _ => None,
    }
}

const RESERVED_OUTPUT: &[&str] = &[
    "grid.action", "grid.next", "grid.role", "grid.side-effect",
    "grid.payload", "grid.result", "grid.operands",
];
const RESERVED_ALL: &[&str] = &[
    "grid.action", "grid.next", "grid.role", "grid.side-effect",
    "grid.payload", "grid.result", "grid.operands", "grid.reply-status",
    "grid.reply-payload", "grid.reply-value",
];

fn kind_name(value: &Value) -> &'static str {
    match value {
        Value::Null => "null",
        Value::Bool(_) => "bool",
        Value::Int(_) => "int64",
        Value::Text(_) => "text",
        Value::Bytes(_) => "bytes",
        Value::Cid(_) => "cid",
        Value::List(_) => "list",
    }
}

fn compare_values(left: &Value, right: &Value) -> Option<Ordering> {
    let left_kind = kind_name(left);
    let right_kind = kind_name(right);
    if left_kind != right_kind {
        return Some(left_kind.cmp(right_kind));
    }
    match (left, right) {
        (Value::Null, Value::Null) => Some(Ordering::Equal),
        (Value::Bool(a), Value::Bool(b)) => Some(a.cmp(b)),
        (Value::Int(a), Value::Int(b)) => Some(a.cmp(b)),
        (Value::Text(a), Value::Text(b)) => Some(a.cmp(b)),
        (Value::Bytes(a), Value::Bytes(b)) => Some(a.cmp(b)),
        (Value::Cid(a), Value::Cid(b)) => Some(a.cmp(b)),
        (Value::List(a), Value::List(b)) => {
            for (left_item, right_item) in a.iter().zip(b.iter()) {
                let ordering = compare_values(left_item, right_item)?;
                if ordering != Ordering::Equal { return Some(ordering); }
            }
            Some(a.len().cmp(&b.len()))
        }
        _ => None,
    }
}

fn valid_action(value: &Value) -> bool {
    matches!(value, Value::Text(action) if matches!(action.as_str(), "continue" | "request" | "handoff" | "halt"))
}

fn value_weight(value: &Value) -> u64 {
    match value {
        Value::Text(text) => text.len() as u64,
        Value::Bytes(bytes) => bytes.len() as u64,
        Value::List(items) => items.iter().fold(items.len() as u64, |total, item| total.saturating_add(value_weight(item))),
        _ => 1,
    }
}

fn variable_operation(operation: &str) -> bool {
    ["list-", "bytes-", "text-", "json-", "hex-", "cbor-", "value-"]
        .iter().any(|prefix| operation.starts_with(prefix)) || operation == "grid-envelope"
}

pub fn accepts_pc(pc: &str) -> bool {
    GRID_INSTRUCTION_CIDS.contains(&pc)
}

pub fn reduce(pc: &str, input: State) -> Result {
    reduce_with_limits(pc, input, Limits { max_opcode_fuel: u64::MAX, max_opcode_steps: u64::MAX })
}

pub fn reduce_with_limits(pc: &str, input: State, limits: Limits) -> Result {
    let selected = match instruction_for(pc) {
        Some(instruction) => instruction,
        None => return Result::failure("wrong-role", ""),
    };
    let mut state = input;
    for key in RESERVED_OUTPUT { state.data.remove(*key); }
    state.data.insert("grid.operands".to_string(), Value::List(selected.operands));
    let mut cursor: isize = 0;
    let mut remaining = limits.max_opcode_fuel;
    let mut steps = 0_u64;
    while cursor >= 0 && (cursor as usize) < selected.microcode.len() {
        let operation = &selected.microcode[cursor as usize];
        if steps >= limits.max_opcode_steps {
            return Result::failure("limit", "opcode-steps");
        }
        let mut required = operation.fuel;
        if variable_operation(operation.operation) {
            for value in &operation.operands { required = required.saturating_add(value_weight(value)); }
            for value in &state.stack { required = required.saturating_add(value_weight(value)); }
        }
        if remaining < required { return Result::failure("limit", "opcode-fuel"); }
        remaining -= required;
        steps += 1;
        let mut next = cursor + 1;
        match operation.operation {
            "push-operand" => {
                if operation.operands.len() != 1 { return Result::failure("trap", "invalid-operand"); }
                state.stack.push(operation.operands[0].clone());
            }
            "stack-drop" => {
                if state.stack.pop().is_none() { return Result::failure("trap", "stack-underflow"); }
            }
            "state-get" => {
                let key = match operation.operands.as_slice() {
                    [Value::Text(key)] => key,
                    _ => return Result::failure("trap", "invalid-operand"),
                };
                let value = match state.data.get(key) {
                    Some(value) => value.clone(),
                    None => return Result::failure("trap", "missing-binding"),
                };
                state.stack.push(value);
            }
            "state-put" => {
                let key = match operation.operands.as_slice() {
                    [Value::Text(key)] => key.clone(),
                    _ => return Result::failure("trap", "invalid-operand"),
                };
                let value = match state.stack.pop() {
                    Some(value) => value,
                    None => return Result::failure("trap", "stack-underflow"),
                };
                state.data.insert(key, value);
            }
            "value-equal" | "value-compare" => {
                let right = match state.stack.pop() { Some(value) => value, None => return Result::failure("trap", "stack-underflow") };
                let left = match state.stack.pop() { Some(value) => value, None => return Result::failure("trap", "stack-underflow") };
                let comparison = match compare_values(&left, &right) { Some(value) => value, None => return Result::failure("trap", "type-error") };
                if operation.operation == "value-equal" {
                    state.stack.push(Value::Bool(comparison == Ordering::Equal));
                } else {
                    let value = match comparison { Ordering::Less => -1, Ordering::Equal => 0, Ordering::Greater => 1 };
                    state.stack.push(Value::Int(value));
                }
            }
            "bool-and" => {
                let right = match state.stack.pop() { Some(value) => value, None => return Result::failure("trap", "stack-underflow") };
                let left = match state.stack.pop() { Some(value) => value, None => return Result::failure("trap", "stack-underflow") };
                match (left, right) {
                    (Value::Bool(left_value), Value::Bool(right_value)) => state.stack.push(Value::Bool(left_value && right_value)),
                    _ => return Result::failure("trap", "type-error"),
                }
            }
            "branch-if-label" => {
                let condition = match state.stack.pop() { Some(Value::Bool(value)) => value, Some(_) => return Result::failure("trap", "type-error"), None => return Result::failure("trap", "stack-underflow") };
                if condition { next = operation.target; }
            }
            "jump-label" => next = operation.target,
            _ => return Result::failure("trap", "unsupported-operation"),
        }
        cursor = next;
    }
    if cursor != selected.microcode.len() as isize {
        return Result::failure("trap", "invalid-control-target");
    }
    let action = match state.data.get("grid.action") {
        Some(value) if valid_action(value) => value.clone(),
        _ => return Result::failure("trap", "invalid-action"),
    };
    let next = state.data.get("grid.next").cloned().unwrap_or_default();
    let role = state.data.get("grid.role").cloned().unwrap_or_default();
    let side_effect = state.data.get("grid.side-effect").cloned().unwrap_or_default();
    let payload = state.data.get("grid.payload").cloned().unwrap_or_default();
    let result = state.data.get("grid.result").cloned().unwrap_or_default();
    for key in RESERVED_ALL { state.data.remove(*key); }
    Result { status: "ok", code: "", state, action, next, role, side_effect, payload, result }
}
`)
	return []byte(source.String()), nil
}

func rustString(value string) string {
	var result strings.Builder
	result.WriteByte('"')
	for _, character := range value {
		switch character {
		case '\\':
			result.WriteString("\\\\")
		case '"':
			result.WriteString("\\\"")
		case '\n':
			result.WriteString("\\n")
		case '\r':
			result.WriteString("\\r")
		case '\t':
			result.WriteString("\\t")
		default:
			if character < 0x20 || character == 0x7f {
				_, _ = fmt.Fprintf(&result, "\\u{%x}", character)
			} else {
				result.WriteRune(character)
			}
		}
	}
	result.WriteByte('"')
	return result.String()
}

func rustValue(value targetValue) (string, error) {
	switch ValueKind(value.Kind) {
	case ValueNull:
		return "Value::Null", nil
	case ValueBool:
		return fmt.Sprintf("Value::Bool(%t)", value.Bool), nil
	case ValueInt:
		parsed, err := strconv.ParseInt(value.Int, 10, 64)
		if err != nil {
			return "", err
		}
		if parsed == math.MinInt64 {
			return "Value::Int(i64::MIN)", nil
		}
		return fmt.Sprintf("Value::Int(%d_i64)", parsed), nil
	case ValueText:
		return "Value::Text(String::from(" + rustString(value.Text) + "))", nil
	case ValueBytes:
		decoded, err := base64.RawStdEncoding.DecodeString(value.Bytes)
		if err != nil {
			return "", err
		}
		items := make([]string, len(decoded))
		for index, item := range decoded {
			items[index] = fmt.Sprintf("0x%02x_u8", item)
		}
		return "Value::Bytes(vec![" + strings.Join(items, ", ") + "])", nil
	case ValueCID:
		return "Value::Cid(String::from(" + rustString(value.CID) + "))", nil
	case ValueList:
		items := make([]string, len(value.List))
		for index, item := range value.List {
			literal, err := rustValue(item)
			if err != nil {
				return "", err
			}
			items[index] = literal
		}
		return "Value::List(vec![" + strings.Join(items, ", ") + "])", nil
	default:
		return "", fmt.Errorf("Rust target does not support literal kind %q", value.Kind)
	}
}

func renderCTarget(plan targetRoleProgram, stepProtocol string) ([]byte, error) {
	var source strings.Builder
	write := func(format string, values ...any) { _, _ = fmt.Fprintf(&source, format, values...) }
	source.WriteString("/* Code generated by the content-addressed Grid role compiler; DO NOT EDIT. */\n")
	source.WriteString("#include <stdint.h>\n#include <stddef.h>\n\n")
	source.WriteString(`#ifndef GRID_STATE_CAPACITY
#define GRID_STATE_CAPACITY 64
#endif
#ifndef GRID_STACK_CAPACITY
#define GRID_STACK_CAPACITY 64
#endif
enum { GRID_OK = 0, GRID_WRONG_ROLE = 1, GRID_TRAP = 2, GRID_LIMIT = 3 };
typedef enum { GRID_NULL, GRID_BOOL, GRID_INT64, GRID_TEXT, GRID_CID } grid_kind;
typedef struct { grid_kind kind; int boolean; int64_t integer; const char *text; } grid_value;
typedef struct { const char *key; grid_value value; } grid_binding;
typedef struct { grid_binding data[GRID_STATE_CAPACITY]; size_t data_len; grid_value stack[GRID_STACK_CAPACITY]; size_t stack_len; } grid_state;
typedef struct { grid_value action, next, role, side_effect, payload, result; } grid_result;

static int grid_streq(const char *a, const char *b) { if (!a || !b) return a == b; while (*a && *a == *b) { a++; b++; } return *a == *b; }
static int grid_strcmp(const char *a, const char *b) { while (*a && *a == *b) { a++; b++; } return (unsigned char)*a < (unsigned char)*b ? -1 : ((unsigned char)*a > (unsigned char)*b ? 1 : 0); }
static grid_value grid_null(void) { grid_value v = {GRID_NULL, 0, 0, 0}; return v; }
static grid_value grid_bool(int x) { grid_value v = {GRID_BOOL, !!x, 0, 0}; return v; }
static grid_value grid_int(int64_t x) { grid_value v = {GRID_INT64, 0, x, 0}; return v; }
static grid_value grid_text(const char *x) { grid_value v = {GRID_TEXT, 0, 0, x}; return v; }
static grid_value grid_cid(const char *x) { grid_value v = {GRID_CID, 0, 0, x}; return v; }
static grid_value *grid_get(grid_state *state, const char *key) { size_t i; for (i = 0; i < state->data_len; i++) if (grid_streq(state->data[i].key, key)) return &state->data[i].value; return 0; }
static int grid_put(grid_state *state, const char *key, grid_value value) { grid_value *old = grid_get(state, key); if (old) { *old = value; return 1; } if (state->data_len >= GRID_STATE_CAPACITY) return 0; state->data[state->data_len].key = key; state->data[state->data_len].value = value; state->data_len++; return 1; }
static void grid_remove(grid_state *state, const char *key) { size_t i; for (i = 0; i < state->data_len; i++) if (grid_streq(state->data[i].key, key)) { state->data[i] = state->data[state->data_len - 1]; state->data_len--; return; } }
static int grid_push(grid_state *state, grid_value value) { if (state->stack_len >= GRID_STACK_CAPACITY) return 0; state->stack[state->stack_len++] = value; return 1; }
static int grid_pop(grid_state *state, grid_value *value) { if (!state->stack_len) return 0; *value = state->stack[--state->stack_len]; return 1; }
static int grid_compare(grid_value a, grid_value b, int *out) { if (a.kind != b.kind) { *out = a.kind < b.kind ? -1 : 1; return 1; } switch (a.kind) { case GRID_NULL: *out = 0; return 1; case GRID_BOOL: *out = a.boolean == b.boolean ? 0 : (a.boolean ? 1 : -1); return 1; case GRID_INT64: *out = a.integer == b.integer ? 0 : (a.integer < b.integer ? -1 : 1); return 1; case GRID_TEXT: case GRID_CID: *out = grid_strcmp(a.text, b.text); return 1; default: return 0; } }
static uint64_t grid_strlen(const char *value) { uint64_t size = 0; while (value && value[size]) size++; return size; }
static uint64_t grid_sat_add(uint64_t left, uint64_t right) { return UINT64_MAX - left < right ? UINT64_MAX : left + right; }
static uint64_t grid_weight(grid_value value) { return value.kind == GRID_TEXT ? grid_strlen(value.text) : UINT64_C(1); }
static int grid_charge(grid_state *state, uint64_t *remaining, uint64_t *steps, uint64_t max_steps, uint64_t base, int include_stack) { size_t index; uint64_t required = base; if (*steps >= max_steps) return 0; if (include_stack) for (index = 0; index < state->stack_len; index++) required = grid_sat_add(required, grid_weight(state->stack[index])); if (*remaining < required) return 0; *remaining -= required; (*steps)++; return 1; }
static void grid_clear_output(grid_state *state) { grid_remove(state, "grid.action"); grid_remove(state, "grid.next"); grid_remove(state, "grid.role"); grid_remove(state, "grid.side-effect"); grid_remove(state, "grid.payload"); grid_remove(state, "grid.result"); grid_remove(state, "grid.operands"); }
static int grid_finish(grid_state *state, grid_result *out) { grid_value *v; out->action = grid_null(); out->next = grid_null(); out->role = grid_null(); out->side_effect = grid_null(); out->payload = grid_null(); out->result = grid_null(); v = grid_get(state, "grid.action"); if (!v || v->kind != GRID_TEXT || !(grid_streq(v->text, "continue") || grid_streq(v->text, "request") || grid_streq(v->text, "handoff") || grid_streq(v->text, "halt"))) return GRID_TRAP; out->action = *v; if ((v = grid_get(state, "grid.next"))) out->next = *v; if ((v = grid_get(state, "grid.role"))) out->role = *v; if ((v = grid_get(state, "grid.side-effect"))) out->side_effect = *v; if ((v = grid_get(state, "grid.payload"))) out->payload = *v; if ((v = grid_get(state, "grid.result"))) out->result = *v; grid_clear_output(state); grid_remove(state, "grid.reply-status"); grid_remove(state, "grid.reply-payload"); grid_remove(state, "grid.reply-value"); return GRID_OK; }

`)
	write("const char *grid_program_cid(void) { return %s; }\n", cString(plan.Program))
	write("const char *grid_isa_cid(void) { return %s; }\n", cString(plan.ISA))
	write("const char *grid_role_cid(void) { return %s; }\n", cString(plan.Role))
	write("const char *grid_target_cid(void) { return %s; }\n", cString(plan.Target))
	write("const char *grid_step_protocol_cid(void) { return %s; }\n", cString(stepProtocol))
	write("int32_t grid_accepts_index(int32_t index) { return index >= 0 && index < %d; }\n", len(plan.Instructions))
	source.WriteString("int grid_accepts_pc(const char *pc) {\n")
	for _, instruction := range plan.Instructions {
		write("  if (grid_streq(pc, %s)) return 1;\n", cString(instruction.PC))
	}
	source.WriteString("  return 0;\n}\n\n")
	source.WriteString("int grid_reduce_limited(const char *pc, grid_state *state, grid_result *out, uint64_t max_fuel, uint64_t max_steps) {\n  grid_value left, right, value; int comparison; uint64_t remaining = max_fuel, steps = 0;\n  grid_clear_output(state);\n")
	for instructionIndex, instruction := range plan.Instructions {
		write("  if (grid_streq(pc, %s)) goto grid_i%d_o0;\n", cString(instruction.PC), instructionIndex)
	}
	source.WriteString("  return GRID_WRONG_ROLE;\n")
	for instructionIndex, instruction := range plan.Instructions {
		for operationIndex, operation := range instruction.Microcode {
			write("grid_i%d_o%d:\n", instructionIndex, operationIndex)
			baseFuel := operation.Fuel
			for _, operand := range operation.Operands {
				if isVariableOperation(operation.Operation) {
					baseFuel = saturatingAdd(baseFuel, targetValueWeight(operand))
				}
			}
			write("  if (!grid_charge(state, &remaining, &steps, max_steps, UINT64_C(%d), %d)) return GRID_LIMIT;\n", baseFuel, boolInt(isVariableOperation(operation.Operation)))
			next := fmt.Sprintf("grid_i%d_o%d", instructionIndex, operationIndex+1)
			if operationIndex+1 == len(instruction.Microcode) {
				next = fmt.Sprintf("grid_i%d_finish", instructionIndex)
			}
			switch operation.Operation {
			case "push-operand":
				literal, err := cValue(operation.Operands[0])
				if err != nil {
					return nil, err
				}
				write("  if (!grid_push(state, %s)) { return GRID_LIMIT; }\n  goto %s;\n", literal, next)
			case "stack-drop":
				write("  if (!grid_pop(state, &value)) { return GRID_TRAP; }\n  goto %s;\n", next)
			case "state-get":
				write("  { grid_value *found = grid_get(state, %s); if (!found || !grid_push(state, *found)) return GRID_TRAP; } goto %s;\n", cString(operation.Operands[0].Text), next)
			case "state-put":
				write("  if (!grid_pop(state, &value) || !grid_put(state, %s, value)) { return GRID_TRAP; }\n  goto %s;\n", cString(operation.Operands[0].Text), next)
			case "value-equal":
				write("  if (!grid_pop(state, &right) || !grid_pop(state, &left) || !grid_compare(left, right, &comparison) || !grid_push(state, grid_bool(comparison == 0))) { return GRID_TRAP; }\n  goto %s;\n", next)
			case "value-compare":
				write("  if (!grid_pop(state, &right) || !grid_pop(state, &left) || !grid_compare(left, right, &comparison) || !grid_push(state, grid_int(comparison))) { return GRID_TRAP; }\n  goto %s;\n", next)
			case "bool-and":
				write("  if (!grid_pop(state, &right) || !grid_pop(state, &left) || left.kind != GRID_BOOL || right.kind != GRID_BOOL || !grid_push(state, grid_bool(left.boolean && right.boolean))) { return GRID_TRAP; }\n  goto %s;\n", next)
			case "branch-if-label":
				write("  if (!grid_pop(state, &value) || value.kind != GRID_BOOL) { return GRID_TRAP; }\n  if (value.boolean) { goto grid_i%d_o%d; }\n  goto %s;\n", instructionIndex, operation.Target, next)
			case "jump-label":
				write("  goto grid_i%d_o%d;\n", instructionIndex, operation.Target)
			default:
				return nil, fmt.Errorf("unsupported C target operation %q", operation.Operation)
			}
		}
		write("grid_i%d_finish:\n  return grid_finish(state, out);\n", instructionIndex)
	}
	source.WriteString("}\nint grid_reduce(const char *pc, grid_state *state, grid_result *out) { return grid_reduce_limited(pc, state, out, UINT64_MAX, UINT64_MAX); }\n")
	return []byte(source.String()), nil
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func targetValueWeight(value targetValue) uint64 {
	switch ValueKind(value.Kind) {
	case ValueText:
		return uint64(len(value.Text))
	case ValueBytes:
		decoded, err := base64.RawStdEncoding.DecodeString(value.Bytes)
		if err != nil {
			return math.MaxUint64
		}
		return uint64(len(decoded))
	case ValueList:
		result := uint64(len(value.List))
		for _, item := range value.List {
			result = saturatingAdd(result, targetValueWeight(item))
		}
		return result
	default:
		return 1
	}
}

func cString(value string) string { return strconv.Quote(value) }

func cValue(value targetValue) (string, error) {
	switch ValueKind(value.Kind) {
	case ValueNull:
		return "grid_null()", nil
	case ValueBool:
		if value.Bool {
			return "grid_bool(1)", nil
		}
		return "grid_bool(0)", nil
	case ValueInt:
		parsed, err := strconv.ParseInt(value.Int, 10, 64)
		if err != nil {
			return "", err
		}
		if parsed == math.MinInt64 {
			return "grid_int((-INT64_C(9223372036854775807) - 1))", nil
		}
		return fmt.Sprintf("grid_int(INT64_C(%d))", parsed), nil
	case ValueText:
		return "grid_text(" + cString(value.Text) + ")", nil
	case ValueCID:
		return "grid_cid(" + cString(value.CID) + ")", nil
	default:
		return "", fmt.Errorf("C target does not support literal kind %q", value.Kind)
	}
}

// TargetArtifactAcceptsPC reports whether a derived artifact contains the
// named original program counter.
func TargetArtifactAcceptsPC(artifact TargetArtifact, pc cid.Cid) bool {
	index := sort.Search(len(artifact.AcceptedPCs), func(index int) bool {
		return bytes.Compare(artifact.AcceptedPCs[index].Bytes(), pc.Bytes()) >= 0
	})
	return index < len(artifact.AcceptedPCs) && artifact.AcceptedPCs[index].Equals(pc)
}
