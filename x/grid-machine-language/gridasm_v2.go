package gridmachine

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ipfs/go-cid"
)

const assemblyHeaderV2 = "#!gridasm/v2"

// ParseISAAssembly parses the additive v2 assembly notation without accessing
// a store.
func ParseISAAssembly(source []byte) (ISAAssembly, error) {
	if len(source) > maxSourceBytes {
		return ISAAssembly{}, assemblyError("source-too-large", 1, 1, "source exceeds %d bytes", maxSourceBytes)
	}
	if !utf8.Valid(source) {
		return ISAAssembly{}, assemblyError("invalid-encoding", 1, 1, "source must be UTF-8")
	}
	lines := strings.Split(string(source), "\n")
	for index := range lines {
		lines[index] = strings.TrimSuffix(lines[index], "\r")
	}
	if len(lines) == 0 || lines[0] != assemblyHeaderV2 {
		return ISAAssembly{}, assemblyError("invalid-header", 1, 1, "first line must be %s", assemblyHeaderV2)
	}
	result := ISAAssembly{}
	imports := make(map[string]assemblyImport)
	importedCIDs := make(map[string]string)
	importOrder := make([]string, 0)
	used := make(map[string]bool)
	labels := make(map[string]Label)
	sets := map[string]map[string]bool{
		".role": {}, ".side-effect": {}, ".requires": {},
	}
	var entry assemblyEntry
	seenISA, seenEntry, inText := false, false, false
	lastLine := 1
	for lineIndex := 1; lineIndex < len(lines); lineIndex++ {
		lineNumber := lineIndex + 1
		lastLine = lineNumber
		line := stripAssemblyComment(lines[lineIndex])
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if !inText {
			if body, column, matched := assemblyDirective(line, ".isa"); matched {
				if seenISA || seenEntry {
					return ISAAssembly{}, assemblyError("duplicate-directive", lineNumber, column, ".isa must appear exactly once before .entry")
				}
				value, err := parseAssemblyCID(body, lineNumber, column)
				if err != nil {
					return ISAAssembly{}, err
				}
				result.ISA, seenISA = value, true
				continue
			}
			if body, column, matched := assemblyDirective(line, ".entry"); matched {
				if !seenISA {
					return ISAAssembly{}, assemblyError("missing-directive", lineNumber, column, ".isa is required before .entry")
				}
				if seenEntry {
					return ISAAssembly{}, assemblyError("duplicate-directive", lineNumber, column, ".entry appears more than once")
				}
				value, err := parseAssemblyEntry(body, lineNumber, column)
				if err != nil {
					return ISAAssembly{}, err
				}
				entry, seenEntry = value, true
				continue
			}
			if body, column, matched := assemblyDirective(line, ".import"); matched {
				if !seenEntry {
					return ISAAssembly{}, assemblyError("missing-directive", lineNumber, column, ".entry is required before .import")
				}
				value, err := parseAssemblyImport(body, lineNumber, column)
				if err != nil {
					return ISAAssembly{}, err
				}
				if _, duplicate := imports[value.alias]; duplicate {
					return ISAAssembly{}, assemblyError("duplicate-alias", lineNumber, column, "import alias %q appears more than once", value.alias)
				}
				if alias, duplicate := importedCIDs[value.module.KeyString()]; duplicate {
					return ISAAssembly{}, assemblyError("duplicate-import", lineNumber, column, "CID is already imported as %q", alias)
				}
				imports[value.alias] = value
				importedCIDs[value.module.KeyString()] = value.alias
				importOrder = append(importOrder, value.alias)
				continue
			}
			matchedDeclaration := false
			for _, directive := range []string{".role", ".side-effect", ".requires"} {
				body, column, matched := assemblyDirective(line, directive)
				if !matched {
					continue
				}
				matchedDeclaration = true
				alias := strings.TrimSpace(body)
				imported, found := imports[alias]
				if !found || !isAssemblyIdentifier(alias) {
					return ISAAssembly{}, assemblyError("unknown-import", lineNumber, column, "%s requires an imported name", directive)
				}
				key := imported.module.KeyString()
				if sets[directive][key] {
					return ISAAssembly{}, assemblyError("duplicate-directive", lineNumber, column, "%s %q appears more than once", directive, alias)
				}
				sets[directive][key] = true
				used[alias] = true
				switch directive {
				case ".role":
					result.Roles = append(result.Roles, imported.module)
				case ".side-effect":
					result.SideEffects = append(result.SideEffects, imported.module)
				case ".requires":
					result.Capabilities = append(result.Capabilities, imported.module)
				}
				break
			}
			if matchedDeclaration {
				continue
			}
			if trimmed == ".text" {
				if !seenEntry {
					return ISAAssembly{}, assemblyError("missing-directive", lineNumber, 1, ".entry is required before .text")
				}
				inText = true
				continue
			}
			return ISAAssembly{}, assemblyError("unexpected-token", lineNumber, firstAssemblyColumn(line), "unexpected v2 header line %q", trimmed)
		}
		if body, column, matched := assemblyDirective(line, ".label"); matched {
			label, err := parseAssemblyLabel(body, lineNumber, column)
			if err != nil {
				return ISAAssembly{}, err
			}
			if _, duplicate := labels[label]; duplicate {
				return ISAAssembly{}, assemblyError("duplicate-label", lineNumber, column, "label %q appears more than once", label)
			}
			value := Label{Name: label, Index: len(result.Instructions)}
			labels[label] = value
			result.Labels = append(result.Labels, value)
			continue
		}
		instruction, alias, err := parseAssemblyInstruction(line, lineNumber, imports, true)
		if err != nil {
			return ISAAssembly{}, err
		}
		used[alias] = true
		result.Instructions = append(result.Instructions, ISAInstruction{Opcode: instruction.Opcode, Operands: instruction.Operands})
	}
	if !seenISA || !seenEntry || !inText {
		return ISAAssembly{}, assemblyError("missing-directive", lastLine, 1, ".isa, .entry, and .text are required")
	}
	if len(result.Instructions) == 0 {
		return ISAAssembly{}, assemblyError("missing-instruction", lastLine, 1, "text section must contain at least one instruction")
	}
	for _, alias := range importOrder {
		if !used[alias] {
			imported := imports[alias]
			return ISAAssembly{}, assemblyError("unused-import", imported.line, imported.column, "import %q is not referenced", alias)
		}
	}
	if entry.ordinal != nil {
		result.Entry = *entry.ordinal
		if result.Entry < 0 || result.Entry >= len(result.Instructions) {
			return ISAAssembly{}, assemblyError("entry-out-of-range", entry.line, entry.column, "entry is outside the program")
		}
	} else {
		label, found := labels[entry.label]
		if !found {
			return ISAAssembly{}, assemblyError("unknown-entry-label", entry.line, entry.column, "entry label %q is not defined", entry.label)
		}
		result.Entry = label.Index
	}
	return result, nil
}

// AssembleISAText parses and assembles gridasm/v2 source.
func AssembleISAText(ctx context.Context, store Store, source []byte) (ISAImage, error) {
	assembly, err := ParseISAAssembly(source)
	if err != nil {
		return ISAImage{}, err
	}
	return AssembleISAProgram(ctx, store, assembly)
}

// DisassembleISAProgram renders canonical gridasm/v2 source.
func DisassembleISAProgram(ctx context.Context, store Store, descriptorCID cid.Cid) ([]byte, error) {
	machine, err := LoadISAProgram(ctx, store, descriptorCID)
	if err != nil {
		return nil, err
	}
	ordered := make([]isaProgramInstruction, 0, len(machine.instructions))
	for current := machine.descriptor.Head; current.Defined(); {
		instruction := machine.instructions[current.KeyString()]
		ordered = append(ordered, instruction)
		current = instruction.Previous
	}
	for left, right := 0, len(ordered)-1; left < right; left, right = left+1, right-1 {
		ordered[left], ordered[right] = ordered[right], ordered[left]
	}
	indices := make(map[string]int, len(ordered))
	for index, instruction := range ordered {
		indices[instruction.CID.KeyString()] = index
	}
	entry := indices[machine.descriptor.Entry.KeyString()]
	aliases := make(map[string]string)
	usedAliases := make(map[string]bool)
	claimAlias := func(candidate string, value cid.Cid) string {
		alias := candidate
		for suffix := 2; usedAliases[alias]; suffix++ {
			alias = candidate + "-" + strconv.Itoa(suffix)
		}
		usedAliases[alias] = true
		aliases[value.KeyString()] = alias
		return alias
	}
	for _, opcodeCID := range machine.descriptor.Opcodes {
		claimAlias(machine.opcodes[opcodeCID.KeyString()].Name, opcodeCID)
	}
	for _, roleCID := range machine.descriptor.Roles {
		role, _ := LoadRoleDefinition(ctx, store, roleCID)
		claimAlias("role-"+role.Name, roleCID)
	}
	for _, effectCID := range machine.descriptor.SideEffects {
		effect, _ := LoadSideEffectProtocol(ctx, store, effectCID)
		claimAlias("side-effect-"+effect.Name, effectCID)
	}
	for index, classCID := range machine.descriptor.Capabilities {
		claimAlias("capability-"+strconv.Itoa(index+1), classCID)
	}
	var output strings.Builder
	output.WriteString(assemblyHeaderV2)
	output.WriteString("\n\n.isa ")
	output.WriteString(renderAssemblyCID(machine.descriptor.ISA))
	output.WriteString("\n.entry @")
	output.WriteString(strconv.Itoa(entry))
	output.WriteByte('\n')
	all := make([]cid.Cid, 0, len(aliases))
	all = append(all, machine.descriptor.Opcodes...)
	all = append(all, machine.descriptor.Roles...)
	all = append(all, machine.descriptor.SideEffects...)
	all = append(all, machine.descriptor.Capabilities...)
	all = uniqueSortedCIDs(all)
	sort.Slice(all, func(left, right int) bool { return aliases[all[left].KeyString()] < aliases[all[right].KeyString()] })
	for _, value := range all {
		output.WriteString(".import ")
		output.WriteString(aliases[value.KeyString()])
		output.WriteString(" = ")
		output.WriteString(renderAssemblyCID(value))
		output.WriteByte('\n')
	}
	for _, role := range machine.descriptor.Roles {
		output.WriteString(".role ")
		output.WriteString(aliases[role.KeyString()])
		output.WriteByte('\n')
	}
	for _, effect := range machine.descriptor.SideEffects {
		output.WriteString(".side-effect ")
		output.WriteString(aliases[effect.KeyString()])
		output.WriteByte('\n')
	}
	for _, class := range machine.descriptor.Capabilities {
		output.WriteString(".requires ")
		output.WriteString(aliases[class.KeyString()])
		output.WriteByte('\n')
	}
	labels := make(map[int][]string)
	for name, target := range machine.control {
		labels[indices[target.KeyString()]] = append(labels[indices[target.KeyString()]], name)
	}
	for index := range labels {
		sort.Strings(labels[index])
	}
	output.WriteString("\n.text\n\n")
	for index, instruction := range ordered {
		for _, label := range labels[index] {
			output.WriteString(".label text(")
			output.WriteString(quoteAssemblyText(label))
			output.WriteString(")\n")
		}
		output.WriteString("    ")
		output.WriteString(aliases[instruction.Opcode.KeyString()])
		if len(instruction.Operands) > 0 {
			output.WriteByte(' ')
		}
		for operandIndex, operand := range instruction.Operands {
			if operandIndex > 0 {
				output.WriteString(", ")
			}
			rendered, err := renderAssemblyValue(operand)
			if err != nil {
				return nil, fmt.Errorf("render operand: %w", err)
			}
			output.WriteString(rendered)
		}
		output.WriteByte('\n')
	}
	return []byte(output.String()), nil
}
