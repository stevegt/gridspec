package gridmachine

import (
	"context"
	"embed"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/gridwire"
)

//go:embed protocols/*.md
var protocolFS embed.FS

const (
	profilePath       = "protocols/machine-profile-v0.md"
	descriptorPath    = "protocols/program-descriptor-v0.md"
	instructionPath   = "protocols/machine-instruction-v0.md"
	controlPath       = "protocols/control-table-v0.md"
	opcodePath        = "protocols/opcode-module-v0.md"
	statePath         = "protocols/machine-state-v0.md"
	executionPath     = "protocols/execution-object-v0.md"
	effectPath        = "protocols/effect-object-v0.md"
	environmentPath   = "protocols/language-environment-v0.md"
	profilePathV1     = "protocols/machine-profile-v1.md"
	descriptorPathV1  = "protocols/program-descriptor-v1.md"
	instructionPathV1 = "protocols/machine-instruction-v1.md"
	controlPathV1     = "protocols/control-table-v1.md"
	opcodePathV1      = "protocols/opcode-module-v1.md"
	statePathV1       = "protocols/machine-state-v1.md"
	executionPathV1   = "protocols/execution-object-v1.md"
	effectPathV1      = "protocols/effect-object-v1.md"
	environmentPathV1 = "protocols/language-environment-v1.md"
)

var protocolPaths = []string{
	profilePath,
	descriptorPath,
	instructionPath,
	controlPath,
	opcodePath,
	statePath,
	executionPath,
	effectPath,
	environmentPath,
}

var protocolPathsV1 = []string{
	profilePathV1,
	descriptorPathV1,
	instructionPathV1,
	controlPathV1,
	opcodePathV1,
	statePathV1,
	executionPathV1,
	effectPathV1,
	environmentPathV1,
}

type machineTarget struct {
	Version   string
	Header    string
	Protocols Protocols
	Paths     []string
}

type moduleBody struct {
	_         struct{} `cbor:",toarray"`
	Operation string   `cbor:"operation"`
	Operand   uint64   `cbor:"operand"`
}

type opcodeModule struct {
	CID          cid.Cid
	Profile      cid.Cid
	Name         string
	OperandTypes []string
	Effect       string
	Fuel         uint64
	Body         moduleBody
}

// ProtocolCIDs derives the experimental identifiers from the exact embedded
// documents without materializing them into a store.
func ProtocolCIDs() (Protocols, error) {
	values, _, err := deriveProtocolsFor(protocolPaths)
	return values, err
}

// ProtocolCIDsV1 derives the parallel v1 identifiers without changing any v0
// document or identifier.
func ProtocolCIDsV1() (Protocols, error) {
	values, _, err := deriveProtocolsFor(protocolPathsV1)
	return values, err
}

// Bootstrap materializes the protocol texts, empty static data, and the five
// canonical portable opcode modules into store.
func Bootstrap(ctx context.Context, store Store) (Builtins, error) {
	if store == nil {
		return Builtins{}, fmt.Errorf("store is required")
	}
	protocols, documents, err := deriveProtocolsFor(protocolPaths)
	if err != nil {
		return Builtins{}, err
	}
	for index, path := range protocolPaths {
		blockCID := protocolCIDAt(protocols, index)
		if err := store.Put(ctx, blockCID, documents[path]); err != nil {
			return Builtins{}, fmt.Errorf("store %s: %w", path, err)
		}
	}
	staticData, err := putValue(ctx, store, Null())
	if err != nil {
		return Builtins{}, err
	}
	definitions := []opcodeModule{
		{Profile: protocols.Profile, Name: "constant", OperandTypes: []string{"any"}, Effect: "pure", Fuel: 1, Body: moduleBody{Operation: "push-operand", Operand: 0}},
		{Profile: protocols.Profile, Name: "add", Effect: "pure", Fuel: 1, Body: moduleBody{Operation: "add-i64", Operand: 0}},
		{Profile: protocols.Profile, Name: "branch-if", OperandTypes: []string{"text"}, Effect: "pure", Fuel: 1, Body: moduleBody{Operation: "branch-if-label", Operand: 0}},
		{Profile: protocols.Profile, Name: "state-put", OperandTypes: []string{"text"}, Effect: "state", Fuel: 1, Body: moduleBody{Operation: "state-put", Operand: 0}},
		{Profile: protocols.Profile, Name: "effect-request", OperandTypes: []string{"text"}, Effect: "external", Fuel: 1, Body: moduleBody{Operation: "await-effect", Operand: 0}},
	}
	moduleCIDs := make([]cid.Cid, len(definitions))
	for index, definition := range definitions {
		moduleCIDs[index], err = putOpcodeModule(ctx, store, protocols, definition)
		if err != nil {
			return Builtins{}, err
		}
	}
	return Builtins{
		Protocols: protocols, Constant: moduleCIDs[0], Add: moduleCIDs[1],
		BranchIf: moduleCIDs[2], StatePut: moduleCIDs[3],
		EffectRequest: moduleCIDs[4], StaticData: staticData,
	}, nil
}

// BootstrapV1 materializes the v1 protocol family and its fixed portable
// microcode vocabulary. The operation names are stable source-level aliases;
// identity remains the returned module CID.
func BootstrapV1(ctx context.Context, store Store) (BuiltinsV1, error) {
	if store == nil {
		return BuiltinsV1{}, fmt.Errorf("store is required")
	}
	protocols, documents, err := deriveProtocolsFor(protocolPathsV1)
	if err != nil {
		return BuiltinsV1{}, err
	}
	for index, path := range protocolPathsV1 {
		if err := store.Put(ctx, protocolCIDAt(protocols, index), documents[path]); err != nil {
			return BuiltinsV1{}, fmt.Errorf("store %s: %w", path, err)
		}
	}
	staticData, err := putValueForProfile(ctx, store, protocols, Null())
	if err != nil {
		return BuiltinsV1{}, err
	}
	modules := make(map[string]cid.Cid)
	for _, definition := range v1OpcodeDefinitions(protocols.Profile) {
		moduleCID, err := putOpcodeModule(ctx, store, protocols, definition)
		if err != nil {
			return BuiltinsV1{}, err
		}
		modules[definition.Name] = moduleCID
	}
	return BuiltinsV1{Protocols: protocols, Modules: modules, StaticData: staticData}, nil
}

func deriveProtocols() (Protocols, map[string][]byte, error) {
	return deriveProtocolsFor(protocolPaths)
}

func deriveProtocolsFor(paths []string) (Protocols, map[string][]byte, error) {
	documents := make(map[string][]byte, len(paths))
	values := make([]cid.Cid, len(paths))
	for index, path := range paths {
		data, err := protocolFS.ReadFile(path)
		if err != nil {
			return Protocols{}, nil, err
		}
		blockCID, err := gridwire.RawCID(data)
		if err != nil {
			return Protocols{}, nil, err
		}
		documents[path] = data
		values[index] = blockCID
	}
	return Protocols{
		Profile: values[0], Descriptor: values[1], Instruction: values[2],
		Control: values[3], Opcode: values[4], State: values[5],
		Execution: values[6], Effect: values[7], Environment: values[8],
	}, documents, nil
}

func machineTargets() ([]machineTarget, error) {
	v0, err := ProtocolCIDs()
	if err != nil {
		return nil, err
	}
	v1, err := ProtocolCIDsV1()
	if err != nil {
		return nil, err
	}
	return []machineTarget{
		{Version: "v0", Header: "#!gridasm/v0", Protocols: v0, Paths: protocolPaths},
		{Version: "v1", Header: "#!gridasm/v1", Protocols: v1, Paths: protocolPathsV1},
	}, nil
}

func targetForProfile(profile cid.Cid) (machineTarget, error) {
	targets, err := machineTargets()
	if err != nil {
		return machineTarget{}, err
	}
	if !profile.Defined() {
		return targets[0], nil
	}
	for _, target := range targets {
		if target.Protocols.Profile.Equals(profile) {
			return target, nil
		}
	}
	return machineTarget{}, machineError(ErrorUnsupportedProfile, profile, "unknown machine profile")
}

func targetForDescriptorProtocol(protocol cid.Cid) (machineTarget, error) {
	targets, err := machineTargets()
	if err != nil {
		return machineTarget{}, err
	}
	for _, target := range targets {
		if target.Protocols.Descriptor.Equals(protocol) {
			return target, nil
		}
	}
	return machineTarget{}, machineError(ErrorUnsupportedProfile, protocol, "unknown descriptor protocol")
}

func targetForHeader(header string) (machineTarget, error) {
	targets, err := machineTargets()
	if err != nil {
		return machineTarget{}, err
	}
	for _, target := range targets {
		if target.Header == header {
			return target, nil
		}
	}
	return machineTarget{}, fmt.Errorf("unsupported assembly header %q", header)
}

func isV1Profile(profile cid.Cid) bool {
	v1, err := ProtocolCIDsV1()
	return err == nil && profile.Equals(v1.Profile)
}

func protocolCIDAt(protocols Protocols, index int) cid.Cid {
	return []cid.Cid{
		protocols.Profile,
		protocols.Descriptor,
		protocols.Instruction,
		protocols.Control,
		protocols.Opcode,
		protocols.State,
		protocols.Execution,
		protocols.Effect,
		protocols.Environment,
	}[index]
}

type opcodeSpec struct {
	Name         string
	Operation    string
	OperandTypes []string
	Effect       string
	Fuel         uint64
}

func v1OpcodeSpecs() []opcodeSpec {
	return []opcodeSpec{
		{Name: "constant", Operation: "push-operand", OperandTypes: []string{"any"}},
		{Name: "dup", Operation: "stack-dup"},
		{Name: "drop", Operation: "stack-drop"},
		{Name: "swap", Operation: "stack-swap"},
		{Name: "branch-if", Operation: "branch-if-label", OperandTypes: []string{"text"}},
		{Name: "jump", Operation: "jump-label", OperandTypes: []string{"text"}},
		{Name: "call", Operation: "call-label", OperandTypes: []string{"text"}, Effect: "state"},
		{Name: "return", Operation: "return", Effect: "state"},
		{Name: "local-get", Operation: "local-get", OperandTypes: []string{"text"}},
		{Name: "local-put", Operation: "local-put", OperandTypes: []string{"text"}, Effect: "state"},
		{Name: "global-get", Operation: "state-get", OperandTypes: []string{"text"}},
		{Name: "global-put", Operation: "state-put", OperandTypes: []string{"text"}, Effect: "state"},
		{Name: "int-add", Operation: "add-i64"},
		{Name: "int-sub", Operation: "sub-i64"},
		{Name: "int-mul", Operation: "mul-i64"},
		{Name: "int-div", Operation: "div-i64"},
		{Name: "int-mod", Operation: "mod-i64"},
		{Name: "bool-not", Operation: "bool-not"},
		{Name: "bool-and", Operation: "bool-and"},
		{Name: "bool-or", Operation: "bool-or"},
		{Name: "equal", Operation: "value-equal"},
		{Name: "compare", Operation: "value-compare"},
		{Name: "list-new", Operation: "list-new"},
		{Name: "list-append", Operation: "list-append"},
		{Name: "list-len", Operation: "list-len"},
		{Name: "list-get", Operation: "list-get"},
		{Name: "list-sort", Operation: "list-sort"},
		{Name: "list-concat", Operation: "list-concat"},
		{Name: "list-unique", Operation: "list-unique"},
		{Name: "bytes-len", Operation: "bytes-len"},
		{Name: "bytes-at", Operation: "bytes-at"},
		{Name: "bytes-slice", Operation: "bytes-slice"},
		{Name: "bytes-concat", Operation: "bytes-concat"},
		{Name: "bytes-search", Operation: "bytes-search"},
		{Name: "bytes-prefix", Operation: "bytes-prefix"},
		{Name: "bytes-compare", Operation: "bytes-compare"},
		{Name: "text-encode-utf8", Operation: "text-encode-utf8"},
		{Name: "text-decode-utf8", Operation: "text-decode-utf8"},
		{Name: "text-lines", Operation: "text-lines"},
		{Name: "text-len", Operation: "text-len"},
		{Name: "text-find", Operation: "text-find"},
		{Name: "text-slice", Operation: "text-slice"},
		{Name: "text-prefix", Operation: "text-prefix"},
		{Name: "text-strip-prefix", Operation: "text-strip-prefix"},
		{Name: "text-suffix", Operation: "text-suffix"},
		{Name: "text-strip-suffix", Operation: "text-strip-suffix"},
		{Name: "text-split", Operation: "text-split"},
		{Name: "json-quote", Operation: "json-quote"},
		{Name: "json-unquote", Operation: "json-unquote"},
		{Name: "value-source-parse", Operation: "value-source-parse"},
		{Name: "values-source-parse", Operation: "values-source-parse"},
		{Name: "decimal-format", Operation: "decimal-format"},
		{Name: "decimal-parse", Operation: "decimal-parse"},
		{Name: "hex-encode", Operation: "hex-encode"},
		{Name: "hex-decode", Operation: "hex-decode"},
		{Name: "cid-format", Operation: "cid-format"},
		{Name: "cid-parse", Operation: "cid-parse"},
		{Name: "cid-compare", Operation: "cid-compare"},
		{Name: "cbor-encode", Operation: "cbor-encode"},
		{Name: "cbor-decode", Operation: "cbor-decode"},
		{Name: "cbor-array", Operation: "cbor-array"},
		{Name: "value-encode", Operation: "value-encode"},
		{Name: "value-decode", Operation: "value-decode"},
		{Name: "cid-raw", Operation: "cid-raw"},
		{Name: "cid-dag-cbor", Operation: "cid-dag-cbor"},
		{Name: "cid-grid", Operation: "cid-grid"},
		{Name: "grid-envelope", Operation: "grid-envelope"},
	}
}

func v1OpcodeDefinitions(profile cid.Cid) []opcodeModule {
	specs := v1OpcodeSpecs()
	result := make([]opcodeModule, len(specs))
	for index, spec := range specs {
		effect := spec.Effect
		if effect == "" {
			effect = "pure"
		}
		fuel := spec.Fuel
		if fuel == 0 {
			fuel = 1
		}
		result[index] = opcodeModule{
			Profile: profile, Name: spec.Name, OperandTypes: spec.OperandTypes,
			Effect: effect, Fuel: fuel, Body: moduleBody{Operation: spec.Operation},
		}
	}
	return result
}
