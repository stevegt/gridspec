package gridmachine

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/fxamacker/cbor/v2"
	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

const (
	gridModuleHeader   = "#!gridasm/module-v1"
	gridModuleV2Header = "#!gridasm/module-v2"
)

// ParseGridModule parses reusable gridasm without touching a Store.
func ParseGridModule(source []byte) (GridModule, error) {
	if len(source) > maxSourceBytes {
		return GridModule{}, assemblyError("source-too-large", 1, 1, "source exceeds %d bytes", maxSourceBytes)
	}
	if !utf8.Valid(source) {
		return GridModule{}, assemblyError("invalid-encoding", 1, 1, "source must be UTF-8")
	}
	lines := strings.Split(string(source), "\n")
	for index := range lines {
		lines[index] = strings.TrimSuffix(lines[index], "\r")
	}
	if len(lines) == 0 {
		return GridModule{}, assemblyError("invalid-header", 1, 1, "first line must select a Gridasm module version")
	}
	var result GridModule
	var primitive cid.Cid
	switch lines[0] {
	case gridModuleHeader:
		result.Version = 1
		protocols, err := NodeProtocolCIDs()
		if err != nil {
			return GridModule{}, err
		}
		primitive = protocols.Primitive
	case gridModuleV2Header:
		result.Version = 2
		protocols, err := NodeV2ProtocolCIDs()
		if err != nil {
			return GridModule{}, err
		}
		primitive = protocols.Primitive
	default:
		return GridModule{}, assemblyError("invalid-header", 1, 1, "first line must be %s or %s", gridModuleHeader, gridModuleV2Header)
	}

	imports := make(map[string]int)
	exports := make(map[string]int)
	functions := make(map[string]int)
	usedImports := make(map[string]bool)
	phase := 0 // 0 module, 1 imports, 2 exports, 3 functions
	var current *GridModuleFunction

	for lineIndex := 1; lineIndex < len(lines); lineIndex++ {
		lineNumber := lineIndex + 1
		line := stripAssemblyComment(lines[lineIndex])
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		if current != nil {
			if trimmed == ".end" {
				if len(current.Instructions) == 0 {
					return GridModule{}, assemblyError("missing-instruction", lineNumber, firstAssemblyColumn(line), "function %q is empty", current.Name)
				}
				for name, index := range current.Labels {
					if index >= len(current.Instructions) {
						return GridModule{}, assemblyError("invalid-label", lineNumber, firstAssemblyColumn(line), "label %q does not precede an instruction", name)
					}
				}
				current.EndLine = lineNumber
				result.Functions = append(result.Functions, *current)
				current = nil
				continue
			}
			if body, column, matched := assemblyDirective(line, ".label"); matched {
				name, err := parseModuleIdentifier(body, lineNumber, column)
				if err != nil {
					return GridModule{}, err
				}
				if _, duplicate := current.Labels[name]; duplicate {
					return GridModule{}, assemblyError("duplicate-label", lineNumber, column, "label %q appears more than once", name)
				}
				current.Labels[name] = len(current.Instructions)
				continue
			}
			if strings.HasSuffix(trimmed, ":") {
				name := strings.TrimSuffix(trimmed, ":")
				if !isAssemblyIdentifier(name) {
					return GridModule{}, assemblyError("invalid-label", lineNumber, firstAssemblyColumn(line), "bare labels must be identifiers")
				}
				if _, duplicate := current.Labels[name]; duplicate {
					return GridModule{}, assemblyError("duplicate-label", lineNumber, firstAssemblyColumn(line), "label %q appears more than once", name)
				}
				current.Labels[name] = len(current.Instructions)
				continue
			}
			if strings.HasPrefix(trimmed, ".") {
				return GridModule{}, assemblyError("unexpected-token", lineNumber, firstAssemblyColumn(line), "unexpected directive in function")
			}
			instruction, err := parseGridModuleInstruction(line, lineNumber)
			if err != nil {
				return GridModule{}, err
			}
			markModuleImportUse(instruction, imports, usedImports)
			current.Instructions = append(current.Instructions, instruction)
			continue
		}

		if body, column, matched := assemblyDirective(line, ".module"); matched {
			if phase != 0 || result.Name != "" {
				return GridModule{}, assemblyError("duplicate-directive", lineNumber, firstAssemblyColumn(line), ".module must appear exactly once before other directives")
			}
			name, err := parseModuleIdentifier(body, lineNumber, column)
			if err != nil {
				return GridModule{}, err
			}
			result.Name = name
			phase = 1
			continue
		}
		if body, column, matched := assemblyDirective(line, ".import"); matched {
			if phase != 1 || result.Name == "" {
				return GridModule{}, assemblyError("unexpected-token", lineNumber, firstAssemblyColumn(line), ".import must follow .module and precede exports")
			}
			value, err := parseGridModuleImport(body, lineNumber, column, primitive)
			if err != nil {
				return GridModule{}, err
			}
			if _, duplicate := imports[value.Alias]; duplicate {
				return GridModule{}, assemblyError("duplicate-alias", lineNumber, column, "import alias %q appears more than once", value.Alias)
			}
			imports[value.Alias] = len(result.Imports)
			result.Imports = append(result.Imports, value)
			continue
		}
		if body, column, matched := assemblyDirective(line, ".export"); matched {
			if phase < 1 || phase > 2 || result.Name == "" {
				return GridModule{}, assemblyError("unexpected-token", lineNumber, firstAssemblyColumn(line), ".export must precede functions")
			}
			name, err := parseModuleIdentifier(body, lineNumber, column)
			if err != nil {
				return GridModule{}, err
			}
			if _, duplicate := exports[name]; duplicate {
				return GridModule{}, assemblyError("duplicate-export", lineNumber, column, "export %q appears more than once", name)
			}
			exports[name] = lineNumber
			result.Exports = append(result.Exports, name)
			phase = 2
			continue
		}
		if body, column, matched := assemblyDirective(line, ".func"); matched {
			if phase < 1 || result.Name == "" {
				return GridModule{}, assemblyError("missing-directive", lineNumber, firstAssemblyColumn(line), ".module is required before functions")
			}
			name, err := parseModuleIdentifier(body, lineNumber, column)
			if err != nil {
				return GridModule{}, err
			}
			if _, duplicate := functions[name]; duplicate {
				return GridModule{}, assemblyError("duplicate-function", lineNumber, column, "function %q appears more than once", name)
			}
			functions[name] = lineNumber
			phase = 3
			current = &GridModuleFunction{Name: name, Line: lineNumber, Labels: make(map[string]int)}
			continue
		}
		return GridModule{}, assemblyError("unexpected-token", lineNumber, firstAssemblyColumn(line), "unexpected module line %q", trimmed)
	}

	lastLine := len(lines)
	if current != nil {
		return GridModule{}, assemblyError("missing-directive", lastLine, 1, "function %q is missing .end", current.Name)
	}
	if result.Name == "" {
		return GridModule{}, assemblyError("missing-directive", lastLine, 1, ".module is required")
	}
	if len(result.Exports) == 0 {
		return GridModule{}, assemblyError("missing-export", lastLine, 1, "at least one export is required")
	}
	if len(result.Functions) == 0 {
		return GridModule{}, assemblyError("missing-function", lastLine, 1, "at least one function is required")
	}
	for name, line := range exports {
		if _, found := functions[name]; !found {
			return GridModule{}, assemblyError("unknown-export", line, 1, "export %q does not name a function", name)
		}
	}
	for _, imported := range result.Imports {
		if !usedImports[imported.Alias] {
			return GridModule{}, assemblyError("unused-import", imported.Line, 1, "import %q is not referenced", imported.Alias)
		}
	}
	if err := validateGridModuleControl(result); err != nil {
		return GridModule{}, err
	}
	return result, nil
}

func parseModuleIdentifier(source string, line, column int) (string, error) {
	cursor := newAssemblyCursor(source, line, column)
	cursor.skipSpace()
	name, err := cursor.identifier()
	if err != nil {
		return "", err
	}
	cursor.skipSpace()
	if !cursor.done() {
		return "", cursor.err("unexpected-token", "unexpected text after identifier")
	}
	return name, nil
}

func parseGridModuleImport(source string, line, column int, primitive cid.Cid) (GridModuleImport, error) {
	cursor := newAssemblyCursor(source, line, column)
	cursor.skipSpace()
	alias, err := cursor.identifier()
	if err != nil {
		return GridModuleImport{}, err
	}
	cursor.skipSpace()
	if !cursor.consume("=") {
		return GridModuleImport{}, cursor.err("unexpected-token", "import requires =")
	}
	cursor.skipSpace()
	kind, err := cursor.identifier()
	if err != nil {
		return GridModuleImport{}, err
	}
	value := GridModuleImport{Alias: alias, Kind: GridModuleImportKind(kind), Line: line}
	if value.Kind != GridModuleImportModule && value.Kind != GridModuleImportPrimitive {
		return GridModuleImport{}, cursor.err("invalid-import-kind", "import kind must be module or primitive")
	}
	cursor.skipSpace()
	if value.Kind == GridModuleImportPrimitive && cursor.done() {
		value.Target = primitive
	} else {
		value.Target, err = cursor.cidValue()
		if err != nil {
			return GridModuleImport{}, err
		}
	}
	cursor.skipSpace()
	if !cursor.done() {
		return GridModuleImport{}, cursor.err("unexpected-token", "unexpected text after import CID")
	}
	return value, nil
}

func parseGridModuleInstruction(line string, lineNumber int) (GridModuleInstruction, error) {
	column := firstAssemblyColumn(line)
	cursor := newAssemblyCursor(strings.TrimSpace(line), lineNumber, column, true)
	operation, err := cursor.identifier()
	if err != nil {
		return GridModuleInstruction{}, err
	}
	result := GridModuleInstruction{Operation: operation, Line: lineNumber}
	cursor.skipSpace()
	for !cursor.done() {
		operand := GridModuleOperand{}
		if cursor.consume("ref(") {
			cursor.skipSpace()
			operand.Reference, err = cursor.identifier()
			if err == nil {
				cursor.skipSpace()
				if !cursor.consume(")") {
					err = cursor.err("invalid-reference", "reference is missing )")
				}
			}
		} else {
			operand.Value, err = cursor.value()
			operand.IsValue = err == nil
		}
		if err != nil {
			return GridModuleInstruction{}, err
		}
		result.Operands = append(result.Operands, operand)
		cursor.skipSpace()
		if cursor.done() {
			break
		}
		if !cursor.consume(",") {
			return GridModuleInstruction{}, cursor.err("unexpected-token", "operands must be separated by commas")
		}
		cursor.skipSpace()
	}
	return result, nil
}

func markModuleImportUse(instruction GridModuleInstruction, imports map[string]int, used map[string]bool) {
	if _, found := imports[instruction.Operation]; found {
		used[instruction.Operation] = true
	}
	for _, operand := range instruction.Operands {
		if operand.IsValue || operand.Reference == "" {
			continue
		}
		alias := operand.Reference
		if dot := strings.IndexByte(alias, '.'); dot >= 0 {
			alias = alias[:dot]
		}
		if _, found := imports[alias]; found {
			used[alias] = true
		}
	}
}

func validateGridModuleControl(module GridModule) error {
	functions := make(map[string]GridModuleFunction, len(module.Functions))
	for _, function := range module.Functions {
		functions[function.Name] = function
	}
	for _, function := range module.Functions {
		for _, instruction := range function.Instructions {
			switch instruction.Operation {
			case "call":
				if len(instruction.Operands) != 1 || instruction.Operands[0].IsValue {
					return assemblyError("invalid-call", instruction.Line, 1, "call requires one ref(function) operand")
				}
				name := instruction.Operands[0].Reference
				if !strings.Contains(name, ".") {
					if _, found := functions[name]; !found {
						return assemblyError("unknown-function", instruction.Line, 1, "function %q is not declared", name)
					}
				}
			case "jump", "branch-if":
				if len(instruction.Operands) != 1 || instruction.Operands[0].IsValue {
					return assemblyError("invalid-control", instruction.Line, 1, "%s requires one ref(label) operand", instruction.Operation)
				}
				name := instruction.Operands[0].Reference
				if _, found := function.Labels[name]; !found {
					return assemblyError("unknown-label", instruction.Line, 1, "label %q is not declared in function %q", name, function.Name)
				}
			}
		}
	}
	return nil
}

// PutGridModuleSource parses and stores exact module source plus its verified
// descriptor. Existing immutable blocks are safe to put again.
func PutGridModuleSource(ctx context.Context, store Store, source []byte) (GridModule, error) {
	if store == nil {
		return GridModule{}, fmt.Errorf("store is required")
	}
	module, err := ParseGridModule(source)
	if err != nil {
		return GridModule{}, err
	}
	module.Source, err = gridwire.RawCID(source)
	if err != nil {
		return GridModule{}, err
	}
	if err := store.Put(ctx, module.Source, bytes.Clone(source)); err != nil {
		return GridModule{}, err
	}
	// The header, descriptor protocol, and default primitive pin form one
	// versioned unit. Keeping the dispatch here prevents identical descriptor
	// fields from disguising a module-v1 source as module-v2 or vice versa.
	var moduleProtocol cid.Cid
	switch module.Version {
	case 1:
		protocols, protocolErr := BootstrapNodeProtocols(ctx, store)
		if protocolErr != nil {
			return GridModule{}, protocolErr
		}
		moduleProtocol = protocols.Module
	case 2:
		protocols, protocolErr := BootstrapNodeV2Protocols(ctx, store)
		if protocolErr != nil {
			return GridModule{}, protocolErr
		}
		moduleProtocol = protocols.Module
	default:
		return GridModule{}, fmt.Errorf("unsupported Gridasm module version %d", module.Version)
	}
	module.CID, err = putGridModuleDescriptor(ctx, store, moduleProtocol, module)
	return module, err
}

// putGridModuleDescriptor serializes already parsed module metadata and
// propagates every encoding error before publishing the descriptor root.
func putGridModuleDescriptor(ctx context.Context, store Store, moduleProtocol cid.Cid, module GridModule) (cid.Cid, error) {
	imports := make([]cbor.RawMessage, len(module.Imports))
	for index, imported := range module.Imports {
		target, err := gridwire.EncodeCID(imported.Target)
		if err != nil {
			return cid.Undef, fmt.Errorf("encode module import %q target: %w", imported.Alias, err)
		}
		encoded, err := gridwire.Encode([]cbor.RawMessage{
			mustGridSlot(imported.Alias), mustGridSlot(string(imported.Kind)), target,
		})
		if err != nil {
			return cid.Undef, err
		}
		imports[index] = encoded
	}
	source, err := gridwire.EncodeCID(module.Source)
	if err != nil {
		return cid.Undef, fmt.Errorf("encode module source: %w", err)
	}
	name, err := gridwire.Encode(module.Name)
	if err != nil {
		return cid.Undef, fmt.Errorf("encode module name: %w", err)
	}
	importSlot, err := gridwire.Encode(imports)
	if err != nil {
		return cid.Undef, fmt.Errorf("encode module imports: %w", err)
	}
	exportSlot, err := gridwire.Encode(module.Exports)
	if err != nil {
		return cid.Undef, fmt.Errorf("encode module exports: %w", err)
	}
	return putGrid(ctx, store, moduleProtocol, source, name, importSlot, exportSlot)
}

func mustGridSlot(value any) cbor.RawMessage {
	encoded, err := gridwire.Encode(value)
	if err != nil {
		panic(err)
	}
	return encoded
}

// LoadGridModule verifies the descriptor against its exact reparsed source.
func LoadGridModule(ctx context.Context, store Store, blockCID cid.Cid) (GridModule, error) {
	protocols, err := NodeProtocolCIDs()
	if err != nil {
		return GridModule{}, err
	}
	protocolsV2, err := NodeV2ProtocolCIDs()
	if err != nil {
		return GridModule{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return GridModule{}, err
	}
	envelope, err := gridwire.ParseEnvelope(data)
	if err != nil || len(envelope.Slots) != 4 ||
		(!envelope.Protocol.Equals(protocols.Module) && !envelope.Protocol.Equals(protocolsV2.Module)) {
		return GridModule{}, machineError(ErrorUnsupportedObject, blockCID, "object is not a supported Gridasm module descriptor")
	}
	sourceCID, err := gridwire.DecodeCID(envelope.Slots[0])
	if err != nil {
		return GridModule{}, machineError(ErrorUnsupportedObject, blockCID, "invalid module source CID")
	}
	source, err := readExact(ctx, store, sourceCID)
	if err != nil {
		return GridModule{}, err
	}
	wantSource, err := gridwire.RawCID(source)
	if err != nil || !wantSource.Equals(sourceCID) {
		return GridModule{}, machineError(ErrorUnsupportedObject, blockCID, "module source CID does not match bytes")
	}
	module, err := ParseGridModule(source)
	if err != nil {
		return GridModule{}, machineError(ErrorUnsupportedObject, blockCID, "invalid module source: %v", err)
	}
	module.CID, module.Source = blockCID, sourceCID
	if module.Version == 1 && !envelope.Protocol.Equals(protocols.Module) ||
		module.Version == 2 && !envelope.Protocol.Equals(protocolsV2.Module) {
		return GridModule{}, machineError(ErrorUnsupportedObject, blockCID, "module descriptor protocol differs from source header")
	}
	if err := verifyGridModuleDescriptor(envelope, module); err != nil {
		return GridModule{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	return module, nil
}

func verifyGridModuleDescriptor(envelope gridwire.Envelope, module GridModule) error {
	var name string
	if err := gridwire.Canonical(envelope.Slots[1], &name); err != nil || name != module.Name {
		return fmt.Errorf("module name differs from source")
	}
	var rawImports []cbor.RawMessage
	if err := gridwire.Canonical(envelope.Slots[2], &rawImports); err != nil || len(rawImports) != len(module.Imports) {
		return fmt.Errorf("module imports differ from source")
	}
	for index, raw := range rawImports {
		var fields []cbor.RawMessage
		if err := gridwire.Canonical(raw, &fields); err != nil || len(fields) != 3 {
			return fmt.Errorf("module import %d is malformed", index)
		}
		var alias, kind string
		if err := gridwire.Canonical(fields[0], &alias); err != nil {
			return fmt.Errorf("module import %d alias is malformed", index)
		}
		if err := gridwire.Canonical(fields[1], &kind); err != nil {
			return fmt.Errorf("module import %d kind is malformed", index)
		}
		target, err := gridwire.DecodeCID(fields[2])
		if err != nil || alias != module.Imports[index].Alias || kind != string(module.Imports[index].Kind) || !target.Equals(module.Imports[index].Target) {
			return fmt.Errorf("module import %d differs from source", index)
		}
	}
	var exports []string
	if err := gridwire.Canonical(envelope.Slots[3], &exports); err != nil || len(exports) != len(module.Exports) {
		return fmt.Errorf("module exports differ from source")
	}
	for index := range exports {
		if exports[index] != module.Exports[index] {
			return fmt.Errorf("module export %d differs from source", index)
		}
	}
	return nil
}

// LoadGridModuleClosure loads a module and every module import, rejects cycles,
// verifies primitive ABI pins, and resolves imported function calls. Returned
// modules are sorted by complete CID bytes.
func LoadGridModuleClosure(ctx context.Context, store Store, root cid.Cid) ([]GridModule, error) {
	protocols, err := NodeProtocolCIDs()
	if err != nil {
		return nil, err
	}
	protocolsV2, err := NodeV2ProtocolCIDs()
	if err != nil {
		return nil, err
	}
	loaded := make(map[string]GridModule)
	visiting := make(map[string]bool)
	var closureVersion uint64
	var visit func(cid.Cid) error
	visit = func(moduleCID cid.Cid) error {
		key := moduleCID.KeyString()
		if visiting[key] {
			return machineError(ErrorInvalidProgram, moduleCID, "gridasm module import cycle")
		}
		if _, found := loaded[key]; found {
			return nil
		}
		visiting[key] = true
		module, err := LoadGridModule(ctx, store, moduleCID)
		if err != nil {
			return err
		}
		if closureVersion == 0 {
			closureVersion = module.Version
		} else if module.Version != closureVersion {
			return machineError(ErrorInvalidProgram, moduleCID, "Gridasm module closure mixes versions %d and %d", closureVersion, module.Version)
		}
		for _, imported := range module.Imports {
			switch imported.Kind {
			case GridModuleImportModule:
				if err := visit(imported.Target); err != nil {
					return err
				}
			case GridModuleImportPrimitive:
				want := protocols.Primitive
				name := "grid-primitive-v1"
				if module.Version == 2 {
					want = protocolsV2.Primitive
					name = "grid-primitive-v2"
				}
				if !imported.Target.Equals(want) {
					return machineError(ErrorInvalidProgram, imported.Target, "primitive import %q does not select %s", imported.Alias, name)
				}
			}
		}
		visiting[key] = false
		loaded[key] = module
		return nil
	}
	if err := visit(root); err != nil {
		return nil, err
	}
	modules := make([]GridModule, 0, len(loaded))
	for _, module := range loaded {
		modules = append(modules, module)
	}
	sort.Slice(modules, func(left, right int) bool {
		return bytes.Compare(modules[left].CID.Bytes(), modules[right].CID.Bytes()) < 0
	})
	byCID := make(map[string]GridModule, len(modules))
	for _, module := range modules {
		byCID[module.CID.KeyString()] = module
	}
	for _, module := range modules {
		imports := make(map[string]GridModuleImport, len(module.Imports))
		for _, imported := range module.Imports {
			imports[imported.Alias] = imported
		}
		for _, function := range module.Functions {
			for _, instruction := range function.Instructions {
				if instruction.Operation != "call" || len(instruction.Operands) != 1 || instruction.Operands[0].IsValue {
					continue
				}
				parts := strings.SplitN(instruction.Operands[0].Reference, ".", 2)
				if len(parts) != 2 {
					continue
				}
				imported, found := imports[parts[0]]
				if !found || imported.Kind != GridModuleImportModule {
					return nil, assemblyError("unknown-module", instruction.Line, 1, "module alias %q is not imported", parts[0])
				}
				target := byCID[imported.Target.KeyString()]
				if !containsString(target.Exports, parts[1]) {
					return nil, assemblyError("unknown-export", instruction.Line, 1, "module %q does not export %q", target.Name, parts[1])
				}
			}
		}
	}
	return modules, nil
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
