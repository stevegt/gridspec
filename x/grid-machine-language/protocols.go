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
	profilePath     = "protocols/machine-profile-v0.md"
	descriptorPath  = "protocols/program-descriptor-v0.md"
	instructionPath = "protocols/machine-instruction-v0.md"
	controlPath     = "protocols/control-table-v0.md"
	opcodePath      = "protocols/opcode-module-v0.md"
	statePath       = "protocols/machine-state-v0.md"
	executionPath   = "protocols/execution-object-v0.md"
	effectPath      = "protocols/effect-object-v0.md"
	environmentPath = "protocols/language-environment-v0.md"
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
	values, _, err := deriveProtocols()
	return values, err
}

// Bootstrap materializes the protocol texts, empty static data, and the five
// canonical portable opcode modules into store.
func Bootstrap(ctx context.Context, store Store) (Builtins, error) {
	if store == nil {
		return Builtins{}, fmt.Errorf("store is required")
	}
	protocols, documents, err := deriveProtocols()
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

func deriveProtocols() (Protocols, map[string][]byte, error) {
	documents := make(map[string][]byte, len(protocolPaths))
	values := make([]cid.Cid, len(protocolPaths))
	for index, path := range protocolPaths {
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
