package gridmachine

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/ipfs/go-cid"
)

// Assemble materializes a predecessor-linked instruction chain, CID-valued
// control table, and immutable program descriptor.
func Assemble(ctx context.Context, store Store, assembly Assembly) (Image, error) {
	if store == nil {
		return Image{}, fmt.Errorf("store is required")
	}
	target, err := targetForProfile(assembly.Profile)
	if err != nil {
		return Image{}, err
	}
	protocols := target.Protocols
	if err := ensureProtocolDocumentsFor(ctx, store, protocols, target.Paths); err != nil {
		return Image{}, err
	}
	if len(assembly.Instructions) == 0 {
		return Image{}, machineError(ErrorInvalidProgram, cid.Undef, "at least one instruction is required")
	}
	if assembly.Entry < 0 || assembly.Entry >= len(assembly.Instructions) {
		return Image{}, machineError(ErrorInvalidProgram, cid.Undef, "entry index %d is outside the program", assembly.Entry)
	}
	if !assembly.Environment.Defined() || !assembly.StaticData.Defined() {
		return Image{}, machineError(ErrorInvalidProgram, cid.Undef, "environment and static-data CIDs are required")
	}
	if _, err := readExact(ctx, store, assembly.Environment); err != nil {
		return Image{}, err
	}
	if _, err := readExact(ctx, store, assembly.StaticData); err != nil {
		return Image{}, err
	}

	events := make([]cid.Cid, len(assembly.Instructions))
	previous := cid.Undef
	moduleSet := make(map[string]cid.Cid)
	for index, instruction := range assembly.Instructions {
		if !instruction.Opcode.Defined() {
			return Image{}, machineError(ErrorInvalidProgram, cid.Undef, "instruction %d has no opcode module", index)
		}
		slots, err := encodeEvent(previous, instruction.Opcode, instruction.Operands, protocols)
		if err != nil {
			return Image{}, machineError(ErrorInvalidProgram, cid.Undef, "instruction %d: %v", index, err)
		}
		events[index], err = putGrid(ctx, store, protocols.Instruction, slots...)
		if err != nil {
			return Image{}, err
		}
		previous = events[index]
		moduleSet[instruction.Opcode.String()] = instruction.Opcode
	}

	entries := make([]controlEntry, len(assembly.Labels))
	for index, label := range assembly.Labels {
		if label.Name == "" || label.Name != strings.TrimSpace(label.Name) || !utf8.ValidString(label.Name) {
			return Image{}, machineError(ErrorInvalidProgram, cid.Undef, "label %d must be trimmed nonempty UTF-8", index)
		}
		if label.Index < 0 || label.Index >= len(events) {
			return Image{}, machineError(ErrorInvalidProgram, cid.Undef, "label %q index is outside the program", label.Name)
		}
		entries[index] = controlEntry{Label: label.Name, Target: events[label.Index]}
	}
	sort.Slice(entries, func(left, right int) bool { return entries[left].Label < entries[right].Label })
	for index := 1; index < len(entries); index++ {
		if entries[index].Label == entries[index-1].Label {
			return Image{}, machineError(ErrorInvalidProgram, cid.Undef, "duplicate label %q", entries[index].Label)
		}
	}
	controlSlots, err := encodeControl(entries, protocols)
	if err != nil {
		return Image{}, err
	}
	controlCID, err := putGrid(ctx, store, protocols.Control, controlSlots...)
	if err != nil {
		return Image{}, err
	}

	modules := make([]cid.Cid, 0, len(moduleSet))
	for _, moduleCID := range moduleSet {
		modules = append(modules, moduleCID)
	}
	modules, err = canonicalCIDs(modules)
	if err != nil {
		return Image{}, err
	}
	capabilities, err := canonicalCIDs(assembly.Capabilities)
	if err != nil {
		return Image{}, machineError(ErrorInvalidProgram, cid.Undef, "capabilities: %v", err)
	}
	for _, capability := range capabilities {
		if _, err := readExact(ctx, store, capability); err != nil {
			return Image{}, err
		}
	}
	descriptor := programDescriptor{
		Profile: protocols.Profile, Environment: assembly.Environment,
		Head: events[len(events)-1], Entry: events[assembly.Entry],
		StaticData: assembly.StaticData, Control: controlCID,
		Modules: modules, Capabilities: capabilities,
	}
	descriptorSlots, err := encodeDescriptor(descriptor, protocols)
	if err != nil {
		return Image{}, err
	}
	descriptorCID, err := putGrid(ctx, store, protocols.Descriptor, descriptorSlots...)
	if err != nil {
		return Image{}, err
	}
	if _, err := Load(ctx, store, descriptorCID); err != nil {
		return Image{}, err
	}
	return Image{
		Descriptor: descriptorCID,
		Head:       descriptor.Head,
		Entry:      descriptor.Entry,
		Control:    controlCID,
		Events:     append([]cid.Cid(nil), events...),
	}, nil
}

func ensureProtocolDocuments(ctx context.Context, store Store, protocols Protocols) error {
	return ensureProtocolDocumentsFor(ctx, store, protocols, protocolPaths)
}

func ensureProtocolDocumentsFor(ctx context.Context, store Store, protocols Protocols, paths []string) error {
	for index := range paths {
		if _, err := readExact(ctx, store, protocolCIDAt(protocols, index)); err != nil {
			return err
		}
	}
	return nil
}
