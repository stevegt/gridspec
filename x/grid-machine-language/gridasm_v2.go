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
	declarations := &ISASourceDeclarations{}
	imports := make(map[string]assemblyImport)
	importedCIDs := make(map[string]string)
	importOrder := make([]string, 0)
	used := make(map[string]bool)
	symbols := make(map[string]string)
	opcodes := make(map[string]bool)
	labels := make(map[string]Label)
	sets := map[string]map[string]bool{
		".role": {}, ".side-effect": {}, ".requires": {},
	}
	var entry assemblyEntry
	var currentOpcode *ISAOpcodeDeclaration
	seenISA, seenEntry, inText := false, false, false
	hasDeclarations := false
	lastLine := 1
	for lineIndex := 1; lineIndex < len(lines); lineIndex++ {
		lineNumber := lineIndex + 1
		lastLine = lineNumber
		line := stripAssemblyComment(lines[lineIndex])
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if currentOpcode != nil {
			if trimmed == ".end" {
				if len(currentOpcode.Instructions) == 0 {
					return ISAAssembly{}, assemblyError("missing-instruction", lineNumber, firstAssemblyColumn(line), "opcode %q has no instructions", currentOpcode.Name)
				}
				for _, label := range currentOpcode.Labels {
					if label.Index >= len(currentOpcode.Instructions) {
						return ISAAssembly{}, assemblyError("invalid-label", lineNumber, firstAssemblyColumn(line), "label %q does not precede an instruction", label.Name)
					}
				}
				declarations.Opcodes = append(declarations.Opcodes, *currentOpcode)
				currentOpcode = nil
				continue
			}
			if body, column, matched := assemblyDirective(line, ".label"); matched {
				label, err := parseAssemblyLabel(body, lineNumber, column)
				if err != nil {
					return ISAAssembly{}, err
				}
				for _, existing := range currentOpcode.Labels {
					if existing.Name == label {
						return ISAAssembly{}, assemblyError("duplicate-label", lineNumber, column, "label %q appears more than once in opcode %q", label, currentOpcode.Name)
					}
				}
				currentOpcode.Labels = append(currentOpcode.Labels, Label{Name: label, Index: len(currentOpcode.Instructions)})
				continue
			}
			instruction, alias, err := parseISASourceInstruction(line, lineNumber, imports, nil, symbols)
			if err != nil {
				return ISAAssembly{}, err
			}
			used[alias] = true
			currentOpcode.Instructions = append(currentOpcode.Instructions, instruction)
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
				if prior := symbols[value.alias]; prior != "" {
					return ISAAssembly{}, assemblyError("duplicate-alias", lineNumber, column, "symbol %q is already declared as %s", value.alias, prior)
				}
				symbols[value.alias] = "import"
				continue
			}
			if body, column, matched := assemblyDirective(line, ".data"); matched {
				definition, err := parseISADataDeclaration(body, lineNumber, column)
				if err != nil {
					return ISAAssembly{}, err
				}
				if prior := symbols[definition.Name]; prior != "" {
					return ISAAssembly{}, assemblyError("duplicate-alias", lineNumber, column, "symbol %q is already declared as %s", definition.Name, prior)
				}
				symbols[definition.Name] = "data"
				declarations.Data = append(declarations.Data, definition)
				hasDeclarations = true
				continue
			}
			if body, column, matched := assemblyDirective(line, ".role"); matched {
				alias, name, defined, err := parseISANamedDeclaration(body, lineNumber, column)
				if err != nil {
					return ISAAssembly{}, err
				}
				if defined {
					if prior := symbols[alias]; prior != "" {
						return ISAAssembly{}, assemblyError("duplicate-alias", lineNumber, column, "symbol %q is already declared as %s", alias, prior)
					}
					symbols[alias] = "role"
					declarations.Roles = append(declarations.Roles, ISARoleDeclaration{Symbol: alias, Name: name})
					hasDeclarations = true
					continue
				}
				imported, found := imports[alias]
				if !found {
					return ISAAssembly{}, assemblyError("unknown-import", lineNumber, column, ".role requires an imported name or a source definition")
				}
				key := imported.module.KeyString()
				if sets[".role"][key] {
					return ISAAssembly{}, assemblyError("duplicate-directive", lineNumber, column, ".role %q appears more than once", alias)
				}
				sets[".role"][key], used[alias] = true, true
				result.Roles = append(result.Roles, imported.module)
				continue
			}
			if body, column, matched := assemblyDirective(line, ".side-effect"); matched {
				definition, defined, err := parseISASideEffectDeclaration(body, lineNumber, column)
				if err != nil {
					return ISAAssembly{}, err
				}
				if defined {
					if prior := symbols[definition.Symbol]; prior != "" {
						return ISAAssembly{}, assemblyError("duplicate-alias", lineNumber, column, "symbol %q is already declared as %s", definition.Symbol, prior)
					}
					for _, dependency := range []string{definition.Request, definition.Reply, definition.Capability} {
						if symbols[dependency] != "data" {
							return ISAAssembly{}, assemblyError("unknown-alias", lineNumber, column, "side-effect dependency %q is not declared data", dependency)
						}
					}
					symbols[definition.Symbol] = "side-effect"
					declarations.SideEffects = append(declarations.SideEffects, definition)
					hasDeclarations = true
					continue
				}
				alias := definition.Symbol
				imported, found := imports[alias]
				if !found {
					return ISAAssembly{}, assemblyError("unknown-import", lineNumber, column, ".side-effect requires an imported name or a source definition")
				}
				key := imported.module.KeyString()
				if sets[".side-effect"][key] {
					return ISAAssembly{}, assemblyError("duplicate-directive", lineNumber, column, ".side-effect %q appears more than once", alias)
				}
				sets[".side-effect"][key], used[alias] = true, true
				result.SideEffects = append(result.SideEffects, imported.module)
				continue
			}
			if body, column, matched := assemblyDirective(line, ".requires"); matched {
				alias := strings.TrimSpace(body)
				if !isAssemblyIdentifier(alias) {
					return ISAAssembly{}, assemblyError("unexpected-token", lineNumber, column, ".requires expects one source name")
				}
				if imported, found := imports[alias]; found {
					key := imported.module.KeyString()
					if sets[".requires"][key] {
						return ISAAssembly{}, assemblyError("duplicate-directive", lineNumber, column, ".requires %q appears more than once", alias)
					}
					sets[".requires"][key], used[alias] = true, true
					result.Capabilities = append(result.Capabilities, imported.module)
					continue
				}
				if symbols[alias] != "data" {
					return ISAAssembly{}, assemblyError("unknown-alias", lineNumber, column, ".requires name %q is not declared data", alias)
				}
				for _, existing := range declarations.Capabilities {
					if existing == alias {
						return ISAAssembly{}, assemblyError("duplicate-directive", lineNumber, column, ".requires %q appears more than once", alias)
					}
				}
				declarations.Capabilities = append(declarations.Capabilities, alias)
				hasDeclarations = true
				continue
			}
			if body, column, matched := assemblyDirective(line, ".opcode"); matched {
				name, role, err := parseISAOpcodeDeclaration(body, lineNumber, column)
				if err != nil {
					return ISAAssembly{}, err
				}
				if prior := symbols[name]; prior != "" {
					return ISAAssembly{}, assemblyError("duplicate-alias", lineNumber, column, "symbol %q is already declared as %s", name, prior)
				}
				if symbols[role] != "role" {
					return ISAAssembly{}, assemblyError("unknown-alias", lineNumber, column, "opcode role %q is not declared", role)
				}
				symbols[name], opcodes[name] = "opcode", true
				currentOpcode = &ISAOpcodeDeclaration{Name: name, Role: role}
				hasDeclarations = true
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
			index := len(result.Instructions)
			if hasDeclarations {
				index = len(declarations.Program)
			}
			value := Label{Name: label, Index: index}
			labels[label] = value
			result.Labels = append(result.Labels, value)
			continue
		}
		instruction, alias, err := parseISASourceInstruction(line, lineNumber, imports, opcodes, symbols)
		if err != nil {
			return ISAAssembly{}, err
		}
		if instruction.Opcode.Defined() {
			used[alias] = true
		}
		if hasDeclarations {
			declarations.Program = append(declarations.Program, instruction)
		} else {
			operands := make([]Value, len(instruction.Operands))
			for index, operand := range instruction.Operands {
				if operand.Reference != "" {
					return ISAAssembly{}, assemblyError("unknown-alias", lineNumber, firstAssemblyColumn(line), "legacy instruction cannot reference local symbol %q", operand.Reference)
				}
				operands[index] = operand.Value
			}
			result.Instructions = append(result.Instructions, ISAInstruction{Opcode: instruction.Opcode, Operands: operands})
		}
	}
	if currentOpcode != nil {
		return ISAAssembly{}, assemblyError("missing-directive", lastLine, 1, "opcode %q is missing .end", currentOpcode.Name)
	}
	if !seenISA || !seenEntry || !inText {
		return ISAAssembly{}, assemblyError("missing-directive", lastLine, 1, ".isa, .entry, and .text are required")
	}
	instructionCount := len(result.Instructions)
	if hasDeclarations {
		instructionCount = len(declarations.Program)
		result.Source = declarations
	}
	if instructionCount == 0 {
		return ISAAssembly{}, assemblyError("missing-instruction", lastLine, 1, "text section must contain at least one instruction")
	}
	for _, label := range result.Labels {
		if label.Index >= instructionCount {
			return ISAAssembly{}, assemblyError("invalid-label", lastLine, 1, "label %q does not precede an instruction", label.Name)
		}
	}
	for _, alias := range importOrder {
		if !used[alias] {
			imported := imports[alias]
			return ISAAssembly{}, assemblyError("unused-import", imported.line, imported.column, "import %q is not referenced", alias)
		}
	}
	if entry.ordinal != nil {
		result.Entry = *entry.ordinal
		if result.Entry < 0 || result.Entry >= instructionCount {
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

func parseISADataDeclaration(source string, line, column int) (ISADataDeclaration, error) {
	alias, text, defined, err := parseISANamedDeclaration(source, line, column)
	if err != nil {
		return ISADataDeclaration{}, err
	}
	if !defined {
		return ISADataDeclaration{}, assemblyError("unexpected-token", line, column, ".data requires name = text(\"...\")")
	}
	return ISADataDeclaration{Name: alias, Text: text}, nil
}

func parseISANamedDeclaration(source string, line, column int) (string, string, bool, error) {
	cursor := newAssemblyCursor(source, line, column, true)
	cursor.skipSpace()
	alias, err := cursor.identifier()
	if err != nil {
		return "", "", false, err
	}
	cursor.skipSpace()
	if cursor.done() {
		return alias, "", false, nil
	}
	if !cursor.consume("=") {
		return "", "", false, cursor.err("unexpected-token", "declaration name must be followed by =")
	}
	cursor.skipSpace()
	value, err := cursor.value()
	if err != nil {
		return "", "", false, err
	}
	cursor.skipSpace()
	if !cursor.done() || value.Kind != ValueText || !validText(value.Text) {
		return "", "", false, cursor.err("invalid-value", "declaration requires one trimmed nonempty text value")
	}
	return alias, value.Text, true, nil
}

func parseISASideEffectDeclaration(source string, line, column int) (ISASideEffectDeclaration, bool, error) {
	cursor := newAssemblyCursor(source, line, column, true)
	cursor.skipSpace()
	alias, err := cursor.identifier()
	if err != nil {
		return ISASideEffectDeclaration{}, false, err
	}
	cursor.skipSpace()
	if cursor.done() {
		return ISASideEffectDeclaration{Symbol: alias}, false, nil
	}
	if !cursor.consume("=") {
		return ISASideEffectDeclaration{}, false, cursor.err("unexpected-token", "side-effect name must be followed by =")
	}
	cursor.skipSpace()
	name, err := cursor.value()
	if err != nil || name.Kind != ValueText || !validText(name.Text) {
		return ISASideEffectDeclaration{}, false, cursor.err("invalid-value", "side-effect requires a trimmed text name")
	}
	values := make([]string, 0, 3)
	for len(values) < 3 {
		cursor.skipSpace()
		if !cursor.consume(",") {
			return ISASideEffectDeclaration{}, false, cursor.err("unexpected-token", "side-effect requires request, reply, and capability data names")
		}
		cursor.skipSpace()
		value, err := cursor.identifier()
		if err != nil {
			return ISASideEffectDeclaration{}, false, err
		}
		values = append(values, value)
	}
	cursor.skipSpace()
	if !cursor.done() {
		return ISASideEffectDeclaration{}, false, cursor.err("unexpected-token", "unexpected text after side-effect declaration")
	}
	return ISASideEffectDeclaration{Symbol: alias, Name: name.Text, Request: values[0], Reply: values[1], Capability: values[2]}, true, nil
}

func parseISAOpcodeDeclaration(source string, line, column int) (string, string, error) {
	cursor := newAssemblyCursor(source, line, column)
	cursor.skipSpace()
	name, err := cursor.identifier()
	if err != nil {
		return "", "", err
	}
	if cursor.done() || !isAssemblySpace(cursor.peek()) {
		return "", "", cursor.err("unexpected-token", "opcode name must be followed by a role name")
	}
	cursor.skipSpace()
	role, err := cursor.identifier()
	if err != nil {
		return "", "", err
	}
	cursor.skipSpace()
	if !cursor.done() {
		return "", "", cursor.err("unexpected-token", "unexpected text after opcode role")
	}
	return name, role, nil
}

func parseISASourceInstruction(line string, lineNumber int, imports map[string]assemblyImport, opcodes map[string]bool, symbols map[string]string) (ISASourceInstruction, string, error) {
	column := firstAssemblyColumn(line)
	cursor := newAssemblyCursor(strings.TrimLeft(line, " \t"), lineNumber, column, true)
	alias, err := cursor.identifier()
	if err != nil {
		return ISASourceInstruction{}, "", err
	}
	result := ISASourceInstruction{}
	if imported, found := imports[alias]; found {
		result.Opcode = imported.module
	} else if opcodes != nil && opcodes[alias] {
		result.OpcodeName = alias
	} else {
		return ISASourceInstruction{}, "", assemblyError("unknown-alias", lineNumber, column, "opcode alias %q is not imported or locally defined", alias)
	}
	if !cursor.done() && !isAssemblySpace(cursor.peek()) {
		return ISASourceInstruction{}, "", cursor.err("unexpected-token", "opcode alias must be followed by whitespace")
	}
	cursor.skipSpace()
	for !cursor.done() {
		operand := ISASourceOperand{}
		if cursor.consume("ref(") {
			cursor.skipSpace()
			reference, err := cursor.identifier()
			if err != nil {
				return ISASourceInstruction{}, "", err
			}
			cursor.skipSpace()
			if !cursor.consume(")") {
				return ISASourceInstruction{}, "", cursor.err("invalid-value", "ref value is missing )")
			}
			if kind := symbols[reference]; kind == "data" || kind == "role" || kind == "side-effect" {
				operand.Reference = reference
			} else {
				return ISASourceInstruction{}, "", cursor.err("unknown-alias", "reference %q is not declared data, role, or side-effect", reference)
			}
		} else {
			value, err := cursor.value()
			if err != nil {
				return ISASourceInstruction{}, "", err
			}
			operand.Value = value
		}
		result.Operands = append(result.Operands, operand)
		cursor.skipSpace()
		if cursor.done() {
			break
		}
		if !cursor.consume(",") {
			return ISASourceInstruction{}, "", cursor.err("unexpected-token", "operands must be separated by commas")
		}
		cursor.skipSpace()
		if cursor.done() {
			return ISASourceInstruction{}, "", cursor.err("invalid-value", "trailing operand comma")
		}
	}
	return result, alias, nil
}

// AssembleISAText parses and assembles gridasm/v2 source.
func AssembleISAText(ctx context.Context, store Store, source []byte) (ISAImage, error) {
	assembly, err := ParseISAAssembly(source)
	if err != nil {
		return ISAImage{}, err
	}
	return AssembleISAProgram(ctx, store, assembly)
}

// DisassembleISAProgram renders canonical linked gridasm/v2 source. The linked
// form reproduces the executable descriptor when its imported closure exists;
// it does not reconstruct self-contained source declarations.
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
