package gridmachine

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ipfs/go-cid"
)

const (
	assemblyHeader   = "#!gridasm/v0"
	assemblyHeaderV1 = "#!gridasm/v1"
	maxSourceBytes   = 1 << 20
)

// AssemblyError reports a source error using a stable classification and a
// one-based byte location.
type AssemblyError struct {
	Code    string
	Line    int
	Column  int
	Message string
}

func (err *AssemblyError) Error() string {
	if err == nil {
		return "<nil>"
	}
	return fmt.Sprintf("gridasm %s at %d:%d: %s", err.Code, err.Line, err.Column, err.Message)
}

type assemblyImport struct {
	alias  string
	module cid.Cid
	line   int
	column int
}

type assemblyEntry struct {
	ordinal *int
	label   string
	line    int
	column  int
}

// ParseAssembly parses the versioned Grid assembly notation into the existing
// low-level Assembly representation. It does not access or mutate a Store.
func ParseAssembly(source []byte) (Assembly, error) {
	if len(source) > maxSourceBytes {
		return Assembly{}, assemblyError("source-too-large", 1, 1, "source exceeds %d bytes", maxSourceBytes)
	}
	if !utf8.Valid(source) {
		return Assembly{}, assemblyError("invalid-encoding", 1, 1, "source must be UTF-8")
	}
	lines := strings.Split(string(source), "\n")
	for index := range lines {
		lines[index] = strings.TrimSuffix(lines[index], "\r")
	}
	if len(lines) == 0 {
		return Assembly{}, assemblyError("invalid-header", 1, 1, "source is empty")
	}
	target, err := targetForHeader(lines[0])
	if err != nil {
		return Assembly{}, assemblyError("invalid-header", 1, 1, "first line must select gridasm/v0 or gridasm/v1")
	}
	protocols := target.Protocols
	result := Assembly{Profile: protocols.Profile}
	var profile cid.Cid
	var entry assemblyEntry
	imports := make(map[string]assemblyImport)
	importOrder := make([]string, 0)
	moduleAliases := make(map[string]string)
	usedImports := make(map[string]bool)
	labels := make(map[string]Label)
	capabilities := make(map[string]bool)
	seenCore := make(map[string]bool)
	coreOrder := []string{".profile", ".environment", ".static", ".entry"}
	nextCore := 0
	inText := false
	sawText := false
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
			matchedCore := false
			for coreIndex, name := range coreOrder {
				body, column, matched := assemblyDirective(line, name)
				if !matched {
					continue
				}
				matchedCore = true
				if seenCore[name] {
					return Assembly{}, assemblyError("duplicate-directive", lineNumber, firstAssemblyColumn(line), "%s appears more than once", name)
				}
				if coreIndex != nextCore {
					return Assembly{}, assemblyError("unexpected-token", lineNumber, firstAssemblyColumn(line), "%s must follow %s", name, coreOrder[nextCore])
				}
				if body == "" {
					return Assembly{}, assemblyError("unexpected-token", lineNumber, column, "%s requires an argument", name)
				}
				switch name {
				case ".profile":
					profile, err = parseAssemblyCID(body, lineNumber, column)
					if err == nil && !profile.Equals(protocols.Profile) {
						code := "unsupported-profile"
						if targets, targetErr := machineTargets(); targetErr == nil {
							for _, candidate := range targets {
								if candidate.Protocols.Profile.Equals(profile) {
									code = "invalid-header"
								}
							}
						}
						err = assemblyError(code, lineNumber, column, "profile %s does not match %s profile %s", profile, target.Header, protocols.Profile)
					}
				case ".environment":
					result.Environment, err = parseAssemblyCID(body, lineNumber, column)
				case ".static":
					result.StaticData, err = parseAssemblyCID(body, lineNumber, column)
				case ".entry":
					entry, err = parseAssemblyEntry(body, lineNumber, column)
				}
				if err != nil {
					return Assembly{}, err
				}
				seenCore[name] = true
				nextCore++
				break
			}
			if matchedCore {
				continue
			}

			if body, column, matched := assemblyDirective(line, ".capability"); matched {
				if nextCore != len(coreOrder) {
					return Assembly{}, assemblyError("missing-directive", lineNumber, firstAssemblyColumn(line), "%s is required before .capability", coreOrder[nextCore])
				}
				capability, err := parseAssemblyCID(body, lineNumber, column)
				if err != nil {
					return Assembly{}, err
				}
				key := capability.String()
				if capabilities[key] {
					return Assembly{}, assemblyError("duplicate-capability", lineNumber, column, "capability %s appears more than once", capability)
				}
				capabilities[key] = true
				result.Capabilities = append(result.Capabilities, capability)
				continue
			}

			if body, column, matched := assemblyDirective(line, ".import"); matched {
				if nextCore != len(coreOrder) {
					return Assembly{}, assemblyError("missing-directive", lineNumber, firstAssemblyColumn(line), "%s is required before .import", coreOrder[nextCore])
				}
				imported, err := parseAssemblyImport(body, lineNumber, column)
				if err != nil {
					return Assembly{}, err
				}
				if _, found := imports[imported.alias]; found {
					return Assembly{}, assemblyError("duplicate-alias", lineNumber, column, "import alias %q appears more than once", imported.alias)
				}
				if alias, found := moduleAliases[imported.module.String()]; found {
					return Assembly{}, assemblyError("duplicate-import", lineNumber, column, "module %s is already imported as %q", imported.module, alias)
				}
				imports[imported.alias] = imported
				importOrder = append(importOrder, imported.alias)
				moduleAliases[imported.module.String()] = imported.alias
				continue
			}

			if trimmed == ".text" {
				if nextCore != len(coreOrder) {
					return Assembly{}, assemblyError("missing-directive", lineNumber, firstAssemblyColumn(line), "%s is required before .text", coreOrder[nextCore])
				}
				inText = true
				sawText = true
				continue
			}
			return Assembly{}, assemblyError("unexpected-token", lineNumber, firstAssemblyColumn(line), "unexpected assembly header line %q", trimmed)
		}

		if trimmed == ".text" {
			return Assembly{}, assemblyError("duplicate-directive", lineNumber, firstAssemblyColumn(line), ".text appears more than once")
		}
		if body, column, matched := assemblyDirective(line, ".label"); matched {
			label, err := parseAssemblyLabel(body, lineNumber, column)
			if err != nil {
				return Assembly{}, err
			}
			if _, found := labels[label]; found {
				return Assembly{}, assemblyError("duplicate-label", lineNumber, column, "label %q appears more than once", label)
			}
			value := Label{Name: label, Index: len(result.Instructions)}
			labels[label] = value
			result.Labels = append(result.Labels, value)
			continue
		}
		if strings.HasSuffix(trimmed, ":") {
			label := strings.TrimSuffix(trimmed, ":")
			if !isAssemblyIdentifier(label) {
				return Assembly{}, assemblyError("invalid-label", lineNumber, firstAssemblyColumn(line), "bare labels must be identifiers")
			}
			if _, found := labels[label]; found {
				return Assembly{}, assemblyError("duplicate-label", lineNumber, firstAssemblyColumn(line), "label %q appears more than once", label)
			}
			value := Label{Name: label, Index: len(result.Instructions)}
			labels[label] = value
			result.Labels = append(result.Labels, value)
			continue
		}
		if strings.HasPrefix(trimmed, ".") {
			return Assembly{}, assemblyError("unexpected-token", lineNumber, firstAssemblyColumn(line), "unexpected directive in text section")
		}
		instruction, alias, err := parseAssemblyInstruction(line, lineNumber, imports, target.Version == "v1")
		if err != nil {
			return Assembly{}, err
		}
		usedImports[alias] = true
		result.Instructions = append(result.Instructions, instruction)
	}

	if nextCore != len(coreOrder) {
		return Assembly{}, assemblyError("missing-directive", lastLine, 1, "%s is required", coreOrder[nextCore])
	}
	if !sawText {
		return Assembly{}, assemblyError("missing-directive", lastLine, 1, ".text is required")
	}
	if len(result.Instructions) == 0 {
		return Assembly{}, assemblyError("missing-instruction", lastLine, 1, "text section must contain at least one instruction")
	}
	for _, label := range result.Labels {
		if label.Index >= len(result.Instructions) {
			return Assembly{}, assemblyError("invalid-label", lastLine, 1, "label %q does not precede an instruction", label.Name)
		}
	}
	for _, alias := range importOrder {
		imported := imports[alias]
		if !usedImports[alias] {
			return Assembly{}, assemblyError("unused-import", imported.line, imported.column, "import %q is not referenced", alias)
		}
	}
	if entry.ordinal != nil {
		result.Entry = *entry.ordinal
		if result.Entry < 0 || result.Entry >= len(result.Instructions) {
			return Assembly{}, assemblyError("entry-out-of-range", entry.line, entry.column, "entry @%d is outside %d instructions", result.Entry, len(result.Instructions))
		}
	} else {
		label, found := labels[entry.label]
		if !found {
			return Assembly{}, assemblyError("unknown-entry-label", entry.line, entry.column, "entry label %q is not defined", entry.label)
		}
		result.Entry = label.Index
	}
	return result, nil
}

// AssembleText parses and assembles a versioned Grid assembly source file.
func AssembleText(ctx context.Context, store Store, source []byte) (Image, error) {
	assembly, err := ParseAssembly(source)
	if err != nil {
		return Image{}, err
	}
	return Assemble(ctx, store, assembly)
}

// Disassemble renders a validated program descriptor in its canonical Grid
// assembly version. Reassembling it against the same dependencies reproduces
// the descriptor CID.
func Disassemble(ctx context.Context, store Store, descriptor cid.Cid) ([]byte, error) {
	machine, err := Load(ctx, store, descriptor)
	if err != nil {
		return nil, err
	}
	events := make([]programEvent, 0, len(machine.events))
	current := machine.descriptor.Head
	for current.Defined() {
		event, found := machine.events[current.String()]
		if !found {
			return nil, machineError(ErrorInvalidProgram, current, "validated instruction is absent")
		}
		events = append(events, event)
		current = event.Previous
	}
	for left, right := 0, len(events)-1; left < right; left, right = left+1, right-1 {
		events[left], events[right] = events[right], events[left]
	}

	indices := make(map[string]int, len(events))
	for index, event := range events {
		indices[event.CID.String()] = index
	}
	entry, found := indices[machine.descriptor.Entry.String()]
	if !found {
		return nil, machineError(ErrorInvalidProgram, descriptor, "entry is outside selected ancestry")
	}
	aliases := make(map[string]string, len(machine.descriptor.Modules))
	usedAliases := make(map[string]bool, len(machine.descriptor.Modules))
	for _, moduleCID := range machine.descriptor.Modules {
		module, found := machine.modules[moduleCID.String()]
		if !found {
			return nil, machineError(ErrorUnsupportedOpcode, moduleCID, "imported module is absent")
		}
		if !isAssemblyIdentifier(module.Name) {
			return nil, machineError(ErrorInvalidProgram, moduleCID, "opcode name %q is not an assembly identifier", module.Name)
		}
		alias := module.Name
		for suffix := 2; usedAliases[alias]; suffix++ {
			alias = fmt.Sprintf("%s.%d", module.Name, suffix)
		}
		usedAliases[alias] = true
		aliases[moduleCID.String()] = alias
	}
	labels := make(map[int][]string)
	for name, target := range machine.control {
		index, found := indices[target.String()]
		if !found {
			return nil, machineError(ErrorInvalidProgram, target, "label %q targets outside selected ancestry", name)
		}
		labels[index] = append(labels[index], name)
	}
	for index := range labels {
		sort.Strings(labels[index])
	}

	var output strings.Builder
	target, err := targetForProfile(machine.descriptor.Profile)
	if err != nil {
		return nil, err
	}
	output.WriteString(target.Header)
	output.WriteString("\n\n.profile ")
	output.WriteString(renderAssemblyCID(machine.descriptor.Profile))
	output.WriteString("\n.environment ")
	output.WriteString(renderAssemblyCID(machine.descriptor.Environment))
	output.WriteString("\n.static ")
	output.WriteString(renderAssemblyCID(machine.descriptor.StaticData))
	output.WriteString("\n.entry @")
	output.WriteString(strconv.Itoa(entry))
	output.WriteByte('\n')
	for _, capability := range machine.descriptor.Capabilities {
		output.WriteString(".capability ")
		output.WriteString(renderAssemblyCID(capability))
		output.WriteByte('\n')
	}
	for _, module := range machine.descriptor.Modules {
		output.WriteString(".import ")
		output.WriteString(aliases[module.String()])
		output.WriteString(" = ")
		output.WriteString(renderAssemblyCID(module))
		output.WriteByte('\n')
	}
	output.WriteString("\n.text\n\n")
	for index, event := range events {
		for _, label := range labels[index] {
			output.WriteString(".label text(")
			output.WriteString(quoteAssemblyText(label))
			output.WriteString(")\n")
		}
		alias, found := aliases[event.Opcode.String()]
		if !found {
			return nil, machineError(ErrorUnsupportedOpcode, event.Opcode, "instruction module is not imported")
		}
		output.WriteString("    ")
		output.WriteString(alias)
		if len(event.Operands) > 0 {
			output.WriteByte(' ')
		}
		for operandIndex, operand := range event.Operands {
			if operandIndex > 0 {
				output.WriteString(", ")
			}
			rendered, err := renderAssemblyValue(operand)
			if err != nil {
				return nil, machineError(ErrorInvalidProgram, event.CID, "operand %d: %v", operandIndex, err)
			}
			output.WriteString(rendered)
		}
		output.WriteByte('\n')
	}
	return []byte(output.String()), nil
}

func parseAssemblyEntry(source string, line, column int) (assemblyEntry, error) {
	trimmed := strings.TrimSpace(source)
	if strings.HasPrefix(trimmed, "@") {
		value, err := strconv.ParseInt(strings.TrimPrefix(trimmed, "@"), 10, 32)
		if err != nil {
			return assemblyEntry{}, assemblyError("entry-out-of-range", line, column, "entry must be @ followed by a nonnegative instruction ordinal")
		}
		ordinal := int(value)
		return assemblyEntry{ordinal: &ordinal, line: line, column: column}, nil
	}
	if !isAssemblyIdentifier(trimmed) {
		return assemblyEntry{}, assemblyError("unexpected-token", line, column, "entry must be an instruction ordinal or bare label")
	}
	return assemblyEntry{label: trimmed, line: line, column: column}, nil
}

func parseAssemblyImport(source string, line, column int) (assemblyImport, error) {
	cursor := newAssemblyCursor(source, line, column)
	cursor.skipSpace()
	alias, err := cursor.identifier()
	if err != nil {
		return assemblyImport{}, err
	}
	cursor.skipSpace()
	if !cursor.consume("=") {
		return assemblyImport{}, cursor.err("unexpected-token", "import alias must be followed by =")
	}
	cursor.skipSpace()
	module, err := cursor.cidValue()
	if err != nil {
		return assemblyImport{}, err
	}
	cursor.skipSpace()
	if !cursor.done() {
		return assemblyImport{}, cursor.err("unexpected-token", "unexpected text after imported CID")
	}
	return assemblyImport{alias: alias, module: module, line: line, column: column}, nil
}

func parseAssemblyLabel(source string, line, column int) (string, error) {
	cursor := newAssemblyCursor(source, line, column)
	cursor.skipSpace()
	value, err := cursor.value()
	if err != nil {
		return "", err
	}
	cursor.skipSpace()
	if !cursor.done() || value.Kind != ValueText {
		return "", assemblyError("invalid-label", line, column, ".label requires exactly one text(...) value")
	}
	if value.Text == "" || value.Text != strings.TrimSpace(value.Text) || !utf8.ValidString(value.Text) {
		return "", assemblyError("invalid-label", line, column, "label must be trimmed nonempty UTF-8")
	}
	return value.Text, nil
}

func parseAssemblyInstruction(line string, lineNumber int, imports map[string]assemblyImport, allowList bool) (Instruction, string, error) {
	column := firstAssemblyColumn(line)
	cursor := newAssemblyCursor(strings.TrimLeft(line, " \t"), lineNumber, column, allowList)
	alias, err := cursor.identifier()
	if err != nil {
		return Instruction{}, "", err
	}
	imported, found := imports[alias]
	if !found {
		return Instruction{}, "", assemblyError("unknown-alias", lineNumber, column, "opcode alias %q is not imported", alias)
	}
	if !cursor.done() && !isAssemblySpace(cursor.peek()) {
		return Instruction{}, "", cursor.err("unexpected-token", "opcode alias must be followed by whitespace")
	}
	cursor.skipSpace()
	operands := make([]Value, 0)
	for !cursor.done() {
		value, err := cursor.value()
		if err != nil {
			return Instruction{}, "", err
		}
		operands = append(operands, value)
		cursor.skipSpace()
		if cursor.done() {
			break
		}
		if !cursor.consume(",") {
			return Instruction{}, "", cursor.err("unexpected-token", "operands must be separated by commas")
		}
		cursor.skipSpace()
		if cursor.done() {
			return Instruction{}, "", cursor.err("invalid-value", "trailing operand comma")
		}
	}
	return Instruction{Opcode: imported.module, Operands: operands}, alias, nil
}

func parseAssemblyCID(source string, line, column int) (cid.Cid, error) {
	cursor := newAssemblyCursor(source, line, column)
	cursor.skipSpace()
	value, err := cursor.cidValue()
	if err != nil {
		return cid.Undef, err
	}
	cursor.skipSpace()
	if !cursor.done() {
		return cid.Undef, cursor.err("unexpected-token", "unexpected text after CID")
	}
	return value, nil
}

func assemblyDirective(line, name string) (string, int, bool) {
	start := 0
	for start < len(line) && isAssemblySpace(line[start]) {
		start++
	}
	if !strings.HasPrefix(line[start:], name) {
		return "", 0, false
	}
	position := start + len(name)
	if position < len(line) && !isAssemblySpace(line[position]) {
		return "", 0, false
	}
	for position < len(line) && isAssemblySpace(line[position]) {
		position++
	}
	return strings.TrimSpace(line[position:]), position + 1, true
}

func stripAssemblyComment(line string) string {
	inString := false
	escaped := false
	for index := 0; index < len(line); index++ {
		switch {
		case escaped:
			escaped = false
		case inString && line[index] == '\\':
			escaped = true
		case line[index] == '"':
			inString = !inString
		case line[index] == ';' && !inString:
			return line[:index]
		}
	}
	return line
}

func firstAssemblyColumn(line string) int {
	for index := 0; index < len(line); index++ {
		if !isAssemblySpace(line[index]) {
			return index + 1
		}
	}
	return 1
}

func isAssemblySpace(value byte) bool {
	return value == ' ' || value == '\t' || value == '\r'
}

func isAssemblyIdentifier(value string) bool {
	if value == "" || !isAssemblyIdentifierStart(value[0]) {
		return false
	}
	for index := 1; index < len(value); index++ {
		if !isAssemblyIdentifierPart(value[index]) {
			return false
		}
	}
	return true
}

func isAssemblyIdentifierStart(value byte) bool {
	return value == '_' || value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z'
}

func isAssemblyIdentifierPart(value byte) bool {
	return isAssemblyIdentifierStart(value) || value >= '0' && value <= '9' || value == '.' || value == '-'
}

func assemblyError(code string, line, column int, format string, args ...any) error {
	return &AssemblyError{Code: code, Line: line, Column: column, Message: fmt.Sprintf(format, args...)}
}

type assemblyCursor struct {
	source    string
	line      int
	base      int
	pos       int
	allowList bool
}

func newAssemblyCursor(source string, line, column int, allowList ...bool) *assemblyCursor {
	value := false
	if len(allowList) > 0 {
		value = allowList[0]
	}
	return &assemblyCursor{source: source, line: line, base: column, allowList: value}
}

func (cursor *assemblyCursor) done() bool { return cursor.pos >= len(cursor.source) }

func (cursor *assemblyCursor) peek() byte {
	if cursor.done() {
		return 0
	}
	return cursor.source[cursor.pos]
}

func (cursor *assemblyCursor) skipSpace() {
	for !cursor.done() && isAssemblySpace(cursor.peek()) {
		cursor.pos++
	}
}

func (cursor *assemblyCursor) consume(value string) bool {
	if !strings.HasPrefix(cursor.source[cursor.pos:], value) {
		return false
	}
	cursor.pos += len(value)
	return true
}

func (cursor *assemblyCursor) identifier() (string, error) {
	if cursor.done() || !isAssemblyIdentifierStart(cursor.peek()) {
		return "", cursor.err("unexpected-token", "expected identifier")
	}
	start := cursor.pos
	cursor.pos++
	for !cursor.done() && isAssemblyIdentifierPart(cursor.peek()) {
		cursor.pos++
	}
	return cursor.source[start:cursor.pos], nil
}

func (cursor *assemblyCursor) value() (Value, error) {
	switch {
	case cursor.consume("null"):
		if !cursor.valueBoundary() {
			return Value{}, cursor.err("invalid-value", "invalid null value")
		}
		return Null(), nil
	case cursor.consume("bool("):
		cursor.skipSpace()
		var result Value
		switch {
		case cursor.consume("true"):
			result = Bool(true)
		case cursor.consume("false"):
			result = Bool(false)
		default:
			return Value{}, cursor.err("invalid-value", "bool value must be true or false")
		}
		cursor.skipSpace()
		if !cursor.consume(")") {
			return Value{}, cursor.err("invalid-value", "bool value is missing )")
		}
		return result, nil
	case cursor.consume("i64("):
		cursor.skipSpace()
		start := cursor.pos
		for !cursor.done() && cursor.peek() != ')' && !isAssemblySpace(cursor.peek()) {
			cursor.pos++
		}
		raw := cursor.source[start:cursor.pos]
		cursor.skipSpace()
		if !cursor.consume(")") || raw == "" {
			return Value{}, cursor.err("invalid-value", "i64 value is missing ) or integer")
		}
		integer, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return Value{}, cursor.err("invalid-value", "i64 value is outside signed 64-bit decimal range")
		}
		return Int(integer), nil
	case cursor.consume("text("):
		cursor.skipSpace()
		text, err := cursor.jsonString()
		if err != nil {
			return Value{}, err
		}
		cursor.skipSpace()
		if !cursor.consume(")") {
			return Value{}, cursor.err("invalid-value", "text value is missing )")
		}
		return Text(text), nil
	case cursor.consume("bytes("):
		cursor.skipSpace()
		if !cursor.consume("h") {
			return Value{}, cursor.err("invalid-value", "bytes value must use h\"...\" hexadecimal form")
		}
		hexadecimal, err := cursor.jsonString()
		if err != nil {
			return Value{}, err
		}
		if hexadecimal != strings.ToLower(hexadecimal) {
			return Value{}, cursor.err("invalid-value", "byte hexadecimal must be lowercase")
		}
		decoded, err := hex.DecodeString(hexadecimal)
		if err != nil {
			return Value{}, cursor.err("invalid-value", "byte hexadecimal must have even length and contain only hex digits")
		}
		cursor.skipSpace()
		if !cursor.consume(")") {
			return Value{}, cursor.err("invalid-value", "bytes value is missing )")
		}
		return Bytes(decoded), nil
	case strings.HasPrefix(cursor.source[cursor.pos:], "cid\""):
		value, err := cursor.cidValue()
		if err != nil {
			return Value{}, err
		}
		return Link(value), nil
	case cursor.allowList && cursor.consume("list("):
		cursor.skipSpace()
		values := make([]Value, 0)
		if cursor.consume(")") {
			return List(), nil
		}
		for {
			value, err := cursor.value()
			if err != nil {
				return Value{}, err
			}
			values = append(values, value)
			cursor.skipSpace()
			if cursor.consume(")") {
				return List(values...), nil
			}
			if !cursor.consume(",") {
				return Value{}, cursor.err("invalid-value", "list items must be separated by commas")
			}
			cursor.skipSpace()
		}
	default:
		return Value{}, cursor.err("invalid-value", "expected a value admitted by the selected profile")
	}
}

func (cursor *assemblyCursor) cidValue() (cid.Cid, error) {
	if !cursor.consume("cid") {
		return cid.Undef, cursor.err("invalid-cid", "expected cid\"...\"")
	}
	encoded, err := cursor.jsonString()
	if err != nil {
		return cid.Undef, cursor.err("invalid-cid", "CID must be a quoted canonical CID: %v", err)
	}
	parsed, err := cid.Parse(encoded)
	if err != nil || !parsed.Defined() {
		return cid.Undef, cursor.err("invalid-cid", "%q is not a CID", encoded)
	}
	if parsed.String() != encoded {
		return cid.Undef, cursor.err("invalid-cid", "CID must use canonical spelling %q", parsed.String())
	}
	return parsed, nil
}

func (cursor *assemblyCursor) jsonString() (string, error) {
	if cursor.done() || cursor.peek() != '"' {
		return "", cursor.err("invalid-value", "expected JSON string")
	}
	start := cursor.pos
	cursor.pos++
	escaped := false
	for !cursor.done() {
		value := cursor.peek()
		cursor.pos++
		if escaped {
			escaped = false
			continue
		}
		if value == '\\' {
			escaped = true
			continue
		}
		if value == '"' {
			var decoded string
			if err := json.Unmarshal([]byte(cursor.source[start:cursor.pos]), &decoded); err != nil {
				return "", cursor.err("invalid-value", "invalid JSON string: %v", err)
			}
			return decoded, nil
		}
	}
	return "", cursor.err("invalid-value", "unterminated JSON string")
}

func (cursor *assemblyCursor) valueBoundary() bool {
	return cursor.done() || isAssemblySpace(cursor.peek()) || cursor.peek() == ',' || cursor.peek() == ')'
}

func (cursor *assemblyCursor) err(code, format string, args ...any) error {
	return assemblyError(code, cursor.line, cursor.base+cursor.pos, format, args...)
}

func renderAssemblyCID(value cid.Cid) string {
	return "cid\"" + value.String() + "\""
}

func renderAssemblyValue(value Value) (string, error) {
	if err := validateValue(value); err != nil {
		return "", err
	}
	switch value.Kind {
	case ValueNull:
		return "null", nil
	case ValueBool:
		return fmt.Sprintf("bool(%t)", value.Bool), nil
	case ValueInt:
		return "i64(" + strconv.FormatInt(value.Int, 10) + ")", nil
	case ValueText:
		return "text(" + quoteAssemblyText(value.Text) + ")", nil
	case ValueBytes:
		return "bytes(h\"" + hex.EncodeToString(value.Bytes) + "\")", nil
	case ValueCID:
		return renderAssemblyCID(value.CID), nil
	case ValueList:
		items := make([]string, len(value.List))
		for index, item := range value.List {
			rendered, err := renderAssemblyValue(item)
			if err != nil {
				return "", err
			}
			items[index] = rendered
		}
		return "list(" + strings.Join(items, ", ") + ")", nil
	default:
		return "", fmt.Errorf("unsupported value kind %q", value.Kind)
	}
}

func quoteAssemblyText(value string) string {
	var output bytes.Buffer
	encoder := json.NewEncoder(&output)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
	return strings.TrimSuffix(output.String(), "\n")
}
