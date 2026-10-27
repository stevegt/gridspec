package gridmachine

import (
	"bytes"
	"context"
	"fmt"
	"sort"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

var isaProtocolPaths = []string{
	"protocols/grid-isa-v2.md",
	"protocols/isa-program-v2.md",
	"protocols/isa-instruction-v2.md",
	"protocols/isa-opcode-v2.md",
	"protocols/isa-control-v2.md",
	"protocols/isa-run-v2.md",
	"protocols/isa-continuation-v2.md",
	"protocols/role-handoff-v2.md",
	"protocols/side-effect-v2.md",
	"protocols/agent-transition-v2.md",
	"protocols/execution-limits-v2.md",
	"protocols/detached-signature-v2.md",
	"protocols/capability-token-v2.md",
	"protocols/role-definition-v2.md",
}

// ISAProtocolCIDs derives the exact protocol document identities without
// writing them to a store.
func ISAProtocolCIDs() (ISAProtocols, error) {
	values := make([]cid.Cid, len(isaProtocolPaths))
	for index, path := range isaProtocolPaths {
		data, err := protocolFS.ReadFile(path)
		if err != nil {
			return ISAProtocols{}, err
		}
		values[index], err = gridwire.RawCID(data)
		if err != nil {
			return ISAProtocols{}, err
		}
	}
	return ISAProtocols{
		Document: values[0], Program: values[1], Instruction: values[2],
		Opcode: values[3], Control: values[4], Run: values[5],
		Continuation: values[6], Handoff: values[7], SideEffect: values[8],
		Transition: values[9], Limits: values[10], Signature: values[11],
		Capability: values[12], Role: values[13],
	}, nil
}

func isaProtocolCIDAt(protocols ISAProtocols, index int) cid.Cid {
	return []cid.Cid{
		protocols.Document, protocols.Program, protocols.Instruction,
		protocols.Opcode, protocols.Control, protocols.Run,
		protocols.Continuation, protocols.Handoff, protocols.SideEffect,
		protocols.Transition, protocols.Limits, protocols.Signature,
		protocols.Capability, protocols.Role,
	}[index]
}

func materializeISAProtocols(ctx context.Context, store Store, protocols ISAProtocols) error {
	for index, path := range isaProtocolPaths {
		data, err := protocolFS.ReadFile(path)
		if err != nil {
			return err
		}
		if err := store.Put(ctx, isaProtocolCIDAt(protocols, index), data); err != nil {
			return fmt.Errorf("store %s: %w", path, err)
		}
	}
	return nil
}

// BootstrapISA materializes the protocol family and deterministic portable
// coordinator. The coordinator descriptor CID is the ISA identity.
func BootstrapISA(ctx context.Context, store Store) (ISABuiltins, error) {
	if store == nil {
		return ISABuiltins{}, fmt.Errorf("store is required")
	}
	kernel, err := BootstrapV1(ctx, store)
	if err != nil {
		return ISABuiltins{}, err
	}
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return ISABuiltins{}, err
	}
	if err := materializeISAProtocols(ctx, store, protocols); err != nil {
		return ISABuiltins{}, err
	}
	protocolCIDs := make([]cid.Cid, len(isaProtocolPaths))
	for index := range protocolCIDs {
		protocolCIDs[index] = isaProtocolCIDAt(protocols, index)
	}
	sort.Slice(protocolCIDs, func(left, right int) bool {
		return bytes.Compare(protocolCIDs[left].Bytes(), protocolCIDs[right].Bytes()) < 0
	})
	staticValues := make([]Value, len(protocolCIDs))
	for index, value := range protocolCIDs {
		staticValues[index] = Link(value)
	}
	staticData, err := putValueForProfile(ctx, store, kernel.Protocols, List(staticValues...))
	if err != nil {
		return ISABuiltins{}, err
	}
	module := func(name string) cid.Cid {
		value, ok := kernel.Module(name)
		if !ok {
			panic("missing frozen-v1 module " + name)
		}
		return value
	}
	instructions := make([]Instruction, 0, 25)
	labels := make([]Label, 0, 1)
	for _, action := range []string{"continue", "request", "handoff", "halt"} {
		instructions = append(instructions,
			Instruction{Opcode: module("global-get"), Operands: []Value{Text(isaActionKey)}},
			Instruction{Opcode: module("constant"), Operands: []Value{Text(action)}},
			Instruction{Opcode: module("equal")},
			Instruction{Opcode: module("branch-if"), Operands: []Value{Text("valid")}},
		)
	}
	// An absent binding traps deterministically for an unrecognized action.
	instructions = append(instructions, Instruction{Opcode: module("global-get"), Operands: []Value{Text("grid.invalid-action")}})
	labels = append(labels, Label{Name: "valid", Index: len(instructions)})
	instructions = append(instructions, Instruction{Opcode: module("constant"), Operands: []Value{Bool(true)}})
	image, err := Assemble(ctx, store, Assembly{
		Profile: kernel.Protocols.Profile, Environment: kernel.Protocols.Environment,
		StaticData: staticData, Instructions: instructions, Labels: labels,
	})
	if err != nil {
		return ISABuiltins{}, err
	}
	return ISABuiltins{Protocols: protocols, Kernel: kernel, ISA: image.Descriptor}, nil
}
