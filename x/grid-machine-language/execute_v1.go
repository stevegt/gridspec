package gridmachine

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/fxamacker/cbor/v2"
	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/gridwire"
)

const (
	maxMachineBlockBytes = 64 << 20
	maxCallFrames        = 1024
)

func instructionFuel(module opcodeModule, event programEvent, state State) (uint64, error) {
	required := module.Fuel
	if !isVariableOperation(module.Body.Operation) {
		return required, nil
	}
	for _, value := range event.Operands {
		required = saturatingAdd(required, valueWeight(value))
	}
	for _, value := range state.Stack {
		required = saturatingAdd(required, valueWeight(value))
	}
	return required, nil
}

func isVariableOperation(operation string) bool {
	return strings.HasPrefix(operation, "list-") || strings.HasPrefix(operation, "bytes-") ||
		strings.HasPrefix(operation, "text-") || strings.HasPrefix(operation, "json-") ||
		strings.HasPrefix(operation, "hex-") || strings.HasPrefix(operation, "cbor-") ||
		strings.HasPrefix(operation, "value-") || operation == "grid-envelope"
}

func valueWeight(value Value) uint64 {
	switch value.Kind {
	case ValueText:
		return uint64(len(value.Text))
	case ValueBytes:
		return uint64(len(value.Bytes))
	case ValueList:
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
	if math.MaxUint64-left < right {
		return math.MaxUint64
	}
	return left + right
}

func (machine *Machine) executeV1(ctx context.Context, original cid.Cid, event programEvent, module opcodeModule, next cid.Cid, state State, budget cid.Cid) (Outcome, error) {
	trap := func(code, message string) (Outcome, error) {
		return machine.trap(ctx, original, budget, code, message)
	}
	finish := func(output Value) (Outcome, error) {
		return machine.finish(ctx, next, state, output, budget)
	}
	pop := func() (Value, bool) {
		if len(state.Stack) == 0 {
			return Value{}, false
		}
		index := len(state.Stack) - 1
		value := state.Stack[index]
		state.Stack = state.Stack[:index]
		return value, true
	}
	pop2 := func() (Value, Value, bool) {
		if len(state.Stack) < 2 {
			return Value{}, Value{}, false
		}
		right := state.Stack[len(state.Stack)-1]
		left := state.Stack[len(state.Stack)-2]
		state.Stack = state.Stack[:len(state.Stack)-2]
		return left, right, true
	}
	push := func(value Value) {
		state.Stack = append(state.Stack, cloneValue(value))
	}

	switch module.Body.Operation {
	case "stack-dup":
		if len(state.Stack) == 0 {
			return trap("stack-underflow", "dup requires one stack value")
		}
		output := cloneValue(state.Stack[len(state.Stack)-1])
		push(output)
		return finish(output)
	case "stack-drop":
		output, ok := pop()
		if !ok {
			return trap("stack-underflow", "drop requires one stack value")
		}
		return finish(output)
	case "stack-swap":
		if len(state.Stack) < 2 {
			return trap("stack-underflow", "swap requires two stack values")
		}
		last := len(state.Stack) - 1
		state.Stack[last], state.Stack[last-1] = state.Stack[last-1], state.Stack[last]
		return finish(state.Stack[last])
	case "jump-label":
		next = machine.control[event.Operands[0].Text]
		return finish(Null())
	case "call-label":
		if len(state.Frames) >= maxCallFrames {
			return trap("frame-limit", "call frames exceed 1024")
		}
		state.Frames = append(state.Frames, Frame{Return: next, Locals: make(map[string]Value)})
		next = machine.control[event.Operands[0].Text]
		return finish(Null())
	case "return":
		if len(state.Frames) == 0 {
			return trap("frame-underflow", "return requires a call frame")
		}
		frame := state.Frames[len(state.Frames)-1]
		state.Frames = state.Frames[:len(state.Frames)-1]
		next = frame.Return
		return finish(Null())
	case "local-get":
		if len(state.Frames) == 0 {
			return trap("frame-underflow", "local-get requires a call frame")
		}
		key := event.Operands[0].Text
		value, ok := state.Frames[len(state.Frames)-1].Locals[key]
		if !ok {
			return trap("missing-binding", "local binding is absent")
		}
		push(value)
		return finish(value)
	case "local-put":
		value, ok := pop()
		if !ok {
			return trap("stack-underflow", "local-put requires one stack value")
		}
		if len(state.Frames) == 0 {
			return trap("frame-underflow", "local-put requires a call frame")
		}
		frame := &state.Frames[len(state.Frames)-1]
		if frame.Locals == nil {
			frame.Locals = make(map[string]Value)
		}
		frame.Locals[event.Operands[0].Text] = cloneValue(value)
		return finish(value)
	case "state-get":
		value, ok := state.Data[event.Operands[0].Text]
		if !ok {
			return trap("missing-binding", "global binding is absent")
		}
		push(value)
		return finish(value)
	case "sub-i64", "mul-i64", "div-i64", "mod-i64":
		left, right, ok := pop2()
		if !ok {
			return trap("stack-underflow", "integer operation requires two stack values")
		}
		if left.Kind != ValueInt || right.Kind != ValueInt {
			return trap("type-error", "integer operation requires int64 values")
		}
		var value int64
		switch module.Body.Operation {
		case "sub-i64":
			if (right.Int < 0 && left.Int > math.MaxInt64+right.Int) || (right.Int > 0 && left.Int < math.MinInt64+right.Int) {
				return trap("integer-overflow", "subtraction exceeds int64 range")
			}
			value = left.Int - right.Int
		case "mul-i64":
			if (left.Int == math.MinInt64 && right.Int == -1) || (right.Int == math.MinInt64 && left.Int == -1) {
				return trap("integer-overflow", "multiplication exceeds int64 range")
			}
			value = left.Int * right.Int
			if left.Int != 0 && value/left.Int != right.Int {
				return trap("integer-overflow", "multiplication exceeds int64 range")
			}
		case "div-i64", "mod-i64":
			if right.Int == 0 {
				return trap("divide-by-zero", "division by zero")
			}
			if left.Int == math.MinInt64 && right.Int == -1 {
				return trap("integer-overflow", "division exceeds int64 range")
			}
			if module.Body.Operation == "div-i64" {
				value = left.Int / right.Int
			} else {
				value = left.Int % right.Int
			}
		}
		output := Int(value)
		push(output)
		return finish(output)
	case "bool-not":
		value, ok := pop()
		if !ok {
			return trap("stack-underflow", "bool-not requires one stack value")
		}
		if value.Kind != ValueBool {
			return trap("type-error", "bool-not requires a boolean")
		}
		output := Bool(!value.Bool)
		push(output)
		return finish(output)
	case "bool-and", "bool-or":
		left, right, ok := pop2()
		if !ok {
			return trap("stack-underflow", "boolean operation requires two stack values")
		}
		if left.Kind != ValueBool || right.Kind != ValueBool {
			return trap("type-error", "boolean operation requires booleans")
		}
		value := left.Bool && right.Bool
		if module.Body.Operation == "bool-or" {
			value = left.Bool || right.Bool
		}
		output := Bool(value)
		push(output)
		return finish(output)
	case "value-equal", "value-compare", "cid-compare", "bytes-compare":
		left, right, ok := pop2()
		if !ok {
			return trap("stack-underflow", "comparison requires two stack values")
		}
		if module.Body.Operation == "cid-compare" && (left.Kind != ValueCID || right.Kind != ValueCID) {
			return trap("type-error", "cid-compare requires CIDs")
		}
		if module.Body.Operation == "bytes-compare" && (left.Kind != ValueBytes || right.Kind != ValueBytes) {
			return trap("type-error", "bytes-compare requires byte strings")
		}
		comparison, comparable := compareValues(left, right)
		if !comparable {
			return trap("type-error", "values are not comparable")
		}
		var output Value
		if module.Body.Operation == "value-equal" {
			output = Bool(comparison == 0)
		} else {
			output = Int(int64(comparison))
		}
		push(output)
		return finish(output)
	case "list-new":
		output := List()
		push(output)
		return finish(output)
	case "list-append":
		left, item, ok := pop2()
		if !ok {
			return trap("stack-underflow", "list-append requires a list and value")
		}
		if left.Kind != ValueList {
			return trap("type-error", "list-append requires a list")
		}
		output := cloneValue(left)
		output.List = append(output.List, cloneValue(item))
		if err := validateValue(output); err != nil {
			return trap("value-limit", err.Error())
		}
		push(output)
		return finish(output)
	case "list-len":
		value, ok := pop()
		if !ok || value.Kind != ValueList {
			return trap("type-error", "list-len requires a list")
		}
		output := Int(int64(len(value.List)))
		push(output)
		return finish(output)
	case "list-get":
		listValue, index, ok := pop2()
		if !ok || listValue.Kind != ValueList || index.Kind != ValueInt {
			return trap("type-error", "list-get requires a list and int64 index")
		}
		if index.Int < 0 || index.Int >= int64(len(listValue.List)) {
			return trap("index-out-of-range", "list index is outside the list")
		}
		output := cloneValue(listValue.List[index.Int])
		push(output)
		return finish(output)
	case "list-sort":
		value, ok := pop()
		if !ok || value.Kind != ValueList {
			return trap("type-error", "list-sort requires a list")
		}
		output := cloneValue(value)
		comparable := true
		sort.SliceStable(output.List, func(left, right int) bool {
			comparison, ok := compareValues(output.List[left], output.List[right])
			comparable = comparable && ok
			return comparison < 0
		})
		if !comparable {
			return trap("type-error", "list contains incomparable values")
		}
		push(output)
		return finish(output)
	case "list-concat":
		left, right, ok := pop2()
		if !ok || left.Kind != ValueList || right.Kind != ValueList {
			return trap("type-error", "list-concat requires two lists")
		}
		output := cloneValue(left)
		for _, item := range right.List {
			output.List = append(output.List, cloneValue(item))
		}
		push(output)
		return finish(output)
	case "list-unique":
		value, ok := pop()
		if !ok || value.Kind != ValueList {
			return trap("type-error", "list-unique requires a sorted list")
		}
		output := List()
		for index, item := range value.List {
			if index > 0 {
				comparison, comparable := compareValues(value.List[index-1], item)
				if !comparable || comparison > 0 {
					return trap("noncanonical-list", "list-unique input must be sorted")
				}
				if comparison == 0 {
					continue
				}
			}
			output.List = append(output.List, cloneValue(item))
		}
		push(output)
		return finish(output)
	case "bytes-len":
		value, ok := pop()
		if !ok || value.Kind != ValueBytes {
			return trap("type-error", "bytes-len requires bytes")
		}
		output := Int(int64(len(value.Bytes)))
		push(output)
		return finish(output)
	case "bytes-at":
		value, index, ok := pop2()
		if !ok || value.Kind != ValueBytes || index.Kind != ValueInt {
			return trap("type-error", "bytes-at requires bytes and int64 index")
		}
		if index.Int < 0 || index.Int >= int64(len(value.Bytes)) {
			return trap("index-out-of-range", "byte index is outside the string")
		}
		output := Int(int64(value.Bytes[index.Int]))
		push(output)
		return finish(output)
	case "bytes-slice":
		if len(state.Stack) < 3 {
			return trap("stack-underflow", "bytes-slice requires bytes, start, and end")
		}
		end, _ := pop()
		start, _ := pop()
		value, _ := pop()
		if value.Kind != ValueBytes || start.Kind != ValueInt || end.Kind != ValueInt {
			return trap("type-error", "bytes-slice requires bytes and int64 bounds")
		}
		if start.Int < 0 || end.Int < start.Int || end.Int > int64(len(value.Bytes)) {
			return trap("index-out-of-range", "byte slice bounds are invalid")
		}
		output := Bytes(value.Bytes[start.Int:end.Int])
		push(output)
		return finish(output)
	case "bytes-concat":
		left, right, ok := pop2()
		if !ok || left.Kind != ValueBytes || right.Kind != ValueBytes {
			return trap("type-error", "bytes-concat requires byte strings")
		}
		if len(left.Bytes) > maxMachineBlockBytes-len(right.Bytes) {
			return trap("value-limit", "byte result exceeds 64 MiB")
		}
		output := Bytes(append(append([]byte(nil), left.Bytes...), right.Bytes...))
		push(output)
		return finish(output)
	case "bytes-search", "bytes-prefix":
		value, part, ok := pop2()
		if !ok || value.Kind != ValueBytes || part.Kind != ValueBytes {
			return trap("type-error", "byte operation requires two byte strings")
		}
		var output Value
		if module.Body.Operation == "bytes-search" {
			output = Int(int64(bytes.Index(value.Bytes, part.Bytes)))
		} else {
			output = Bool(bytes.HasPrefix(value.Bytes, part.Bytes))
		}
		push(output)
		return finish(output)
	case "text-encode-utf8":
		value, ok := pop()
		if !ok || value.Kind != ValueText {
			return trap("type-error", "text-encode-utf8 requires text")
		}
		output := Bytes([]byte(value.Text))
		push(output)
		return finish(output)
	case "text-decode-utf8":
		value, ok := pop()
		if !ok || value.Kind != ValueBytes || !utf8.Valid(value.Bytes) {
			return trap("invalid-utf8", "text-decode-utf8 requires valid UTF-8 bytes")
		}
		output := Text(string(value.Bytes))
		push(output)
		return finish(output)
	case "text-lines":
		value, ok := pop()
		if !ok || value.Kind != ValueText {
			return trap("type-error", "text-lines requires text")
		}
		parts := strings.Split(value.Text, "\n")
		values := make([]Value, len(parts))
		for index, part := range parts {
			values[index] = Text(part)
		}
		output := List(values...)
		push(output)
		return finish(output)
	case "text-len":
		value, ok := pop()
		if !ok || value.Kind != ValueText {
			return trap("type-error", "text-len requires text")
		}
		output := Int(int64(len(value.Text)))
		push(output)
		return finish(output)
	case "text-find":
		value, part, ok := pop2()
		if !ok || value.Kind != ValueText || part.Kind != ValueText {
			return trap("type-error", "text-find requires two text values")
		}
		output := Int(int64(strings.Index(value.Text, part.Text)))
		push(output)
		return finish(output)
	case "text-slice":
		if len(state.Stack) < 3 {
			return trap("stack-underflow", "text-slice requires text, start, and end")
		}
		end, _ := pop()
		start, _ := pop()
		value, _ := pop()
		if value.Kind != ValueText || start.Kind != ValueInt || end.Kind != ValueInt {
			return trap("type-error", "text-slice requires text and int64 bounds")
		}
		if start.Int < 0 || end.Int < start.Int || end.Int > int64(len(value.Text)) ||
			!utf8.ValidString(value.Text[start.Int:end.Int]) {
			return trap("index-out-of-range", "text slice bounds are invalid UTF-8 byte boundaries")
		}
		output := Text(value.Text[start.Int:end.Int])
		push(output)
		return finish(output)
	case "text-prefix", "text-strip-prefix", "text-suffix", "text-strip-suffix", "text-split":
		value, part, ok := pop2()
		if !ok || value.Kind != ValueText || part.Kind != ValueText {
			return trap("type-error", "text operation requires two text values")
		}
		var output Value
		switch module.Body.Operation {
		case "text-prefix":
			output = Bool(strings.HasPrefix(value.Text, part.Text))
		case "text-strip-prefix":
			if !strings.HasPrefix(value.Text, part.Text) {
				return trap("prefix-mismatch", "text does not have the required prefix")
			}
			output = Text(strings.TrimPrefix(value.Text, part.Text))
		case "text-suffix":
			output = Bool(strings.HasSuffix(value.Text, part.Text))
		case "text-strip-suffix":
			if !strings.HasSuffix(value.Text, part.Text) {
				return trap("suffix-mismatch", "text does not have the required suffix")
			}
			output = Text(strings.TrimSuffix(value.Text, part.Text))
		case "text-split":
			if part.Text == "" {
				return trap("invalid-separator", "text separator must be nonempty")
			}
			parts := strings.Split(value.Text, part.Text)
			items := make([]Value, len(parts))
			for index, item := range parts {
				items[index] = Text(item)
			}
			output = List(items...)
		}
		push(output)
		return finish(output)
	case "json-quote":
		value, ok := pop()
		if !ok || value.Kind != ValueText {
			return trap("type-error", "json-quote requires text")
		}
		output := Text(quoteAssemblyText(value.Text))
		push(output)
		return finish(output)
	case "json-unquote":
		value, ok := pop()
		if !ok || value.Kind != ValueText {
			return trap("type-error", "json-unquote requires text")
		}
		var decoded string
		if err := json.Unmarshal([]byte(value.Text), &decoded); err != nil || quoteAssemblyText(decoded) != value.Text {
			return trap("invalid-json-string", "text is not a canonical JSON string")
		}
		output := Text(decoded)
		push(output)
		return finish(output)
	case "value-source-parse":
		value, ok := pop()
		if !ok || value.Kind != ValueText {
			return trap("type-error", "value-source-parse requires text")
		}
		cursor := newAssemblyCursor(value.Text, 1, 1, true)
		parsed, err := cursor.value()
		if err != nil || !cursor.done() {
			return trap("invalid-value", "text is not one canonical value")
		}
		rendered, err := renderAssemblyValue(parsed)
		if err != nil || rendered != value.Text {
			return trap("noncanonical-value", "value text is not canonical")
		}
		push(parsed)
		return finish(parsed)
	case "values-source-parse":
		value, ok := pop()
		if !ok || value.Kind != ValueText {
			return trap("type-error", "values-source-parse requires text")
		}
		cursor := newAssemblyCursor(value.Text, 1, 1, true)
		items := make([]Value, 0)
		for !cursor.done() {
			parsed, err := cursor.value()
			if err != nil {
				return trap("invalid-value-list", err.Error())
			}
			items = append(items, parsed)
			if cursor.done() {
				break
			}
			if !cursor.consume(", ") {
				return trap("noncanonical-value-list", "values must be separated by comma and one space")
			}
		}
		rendered := make([]string, len(items))
		for index, item := range items {
			text, err := renderAssemblyValue(item)
			if err != nil {
				return trap("invalid-value-list", err.Error())
			}
			rendered[index] = text
		}
		if strings.Join(rendered, ", ") != value.Text {
			return trap("noncanonical-value-list", "value list is not canonical")
		}
		output := List(items...)
		push(output)
		return finish(output)
	case "decimal-format":
		value, ok := pop()
		if !ok || value.Kind != ValueInt {
			return trap("type-error", "decimal-format requires int64")
		}
		output := Text(strconv.FormatInt(value.Int, 10))
		push(output)
		return finish(output)
	case "decimal-parse":
		value, ok := pop()
		if !ok || value.Kind != ValueText {
			return trap("type-error", "decimal-parse requires text")
		}
		parsed, err := strconv.ParseInt(value.Text, 10, 64)
		if err != nil || strconv.FormatInt(parsed, 10) != value.Text {
			return trap("invalid-decimal", "text is not canonical signed decimal")
		}
		output := Int(parsed)
		push(output)
		return finish(output)
	case "hex-encode":
		value, ok := pop()
		if !ok || value.Kind != ValueBytes {
			return trap("type-error", "hex-encode requires bytes")
		}
		output := Text(hex.EncodeToString(value.Bytes))
		push(output)
		return finish(output)
	case "hex-decode":
		value, ok := pop()
		if !ok || value.Kind != ValueText || value.Text != strings.ToLower(value.Text) {
			return trap("invalid-hex", "hex-decode requires lowercase hexadecimal text")
		}
		decoded, err := hex.DecodeString(value.Text)
		if err != nil {
			return trap("invalid-hex", "hex text is malformed")
		}
		output := Bytes(decoded)
		push(output)
		return finish(output)
	case "cid-format":
		value, ok := pop()
		if !ok || value.Kind != ValueCID {
			return trap("type-error", "cid-format requires a CID")
		}
		output := Text(value.CID.String())
		push(output)
		return finish(output)
	case "cid-parse":
		value, ok := pop()
		if !ok || value.Kind != ValueText {
			return trap("type-error", "cid-parse requires text")
		}
		parsed, err := cid.Parse(value.Text)
		if err != nil || parsed.String() != value.Text {
			return trap("invalid-cid", "text is not a canonical CID")
		}
		output := Link(parsed)
		push(output)
		return finish(output)
	case "cbor-encode":
		value, ok := pop()
		if !ok {
			return trap("stack-underflow", "cbor-encode requires one value")
		}
		encoded, err := encodeBareCBOR(value)
		if err != nil || len(encoded) > maxMachineBlockBytes {
			return trap("invalid-cbor-value", fmt.Sprint(err))
		}
		output := Bytes(encoded)
		push(output)
		return finish(output)
	case "cbor-decode":
		value, ok := pop()
		if !ok || value.Kind != ValueBytes {
			return trap("type-error", "cbor-decode requires bytes")
		}
		decoded, err := decodeBareCBOR(value.Bytes)
		if err != nil {
			return trap("invalid-cbor", err.Error())
		}
		push(decoded)
		return finish(decoded)
	case "cbor-array":
		value, ok := pop()
		if !ok || value.Kind != ValueList {
			return trap("type-error", "cbor-array requires a list of encoded items")
		}
		items := make([]cbor.RawMessage, len(value.List))
		for index, item := range value.List {
			if item.Kind != ValueBytes {
				return trap("type-error", "cbor-array items must be bytes")
			}
			var decoded any
			if err := gridwire.Canonical(item.Bytes, &decoded); err != nil {
				return trap("invalid-cbor", err.Error())
			}
			items[index] = append([]byte(nil), item.Bytes...)
		}
		encoded, err := gridwire.Encode(items)
		if err != nil || len(encoded) > maxMachineBlockBytes {
			return trap("value-limit", "CBOR array exceeds 64 MiB")
		}
		output := Bytes(encoded)
		push(output)
		return finish(output)
	case "value-encode":
		value, ok := pop()
		if !ok {
			return trap("stack-underflow", "value-encode requires one value")
		}
		encoded, err := encodeValueDepth(value, true, 0)
		if err != nil || len(encoded) > maxMachineBlockBytes {
			return trap("invalid-value", fmt.Sprint(err))
		}
		output := Bytes(encoded)
		push(output)
		return finish(output)
	case "value-decode":
		value, ok := pop()
		if !ok || value.Kind != ValueBytes {
			return trap("type-error", "value-decode requires bytes")
		}
		decoded, err := decodeValueDepth(value.Bytes, true, 0)
		if err != nil {
			return trap("invalid-value", err.Error())
		}
		push(decoded)
		return finish(decoded)
	case "cid-raw", "cid-dag-cbor", "cid-grid":
		value, ok := pop()
		if !ok || value.Kind != ValueBytes {
			return trap("type-error", "CID hashing requires bytes")
		}
		var blockCID cid.Cid
		var err error
		switch module.Body.Operation {
		case "cid-raw":
			blockCID, err = gridwire.RawCID(value.Bytes)
		case "cid-dag-cbor":
			blockCID, err = gridwire.DAGCBORCID(value.Bytes)
		case "cid-grid":
			blockCID, err = gridwire.GridCID(value.Bytes)
		}
		if err != nil {
			return trap("cid-error", err.Error())
		}
		output := Link(blockCID)
		push(output)
		return finish(output)
	case "grid-envelope":
		protocol, slots, ok := pop2()
		if !ok || protocol.Kind != ValueCID || slots.Kind != ValueList {
			return trap("type-error", "grid-envelope requires a protocol CID and list of encoded slots")
		}
		rawSlots := make([][]byte, len(slots.List))
		for index, slot := range slots.List {
			if slot.Kind != ValueBytes {
				return trap("type-error", "grid-envelope slots must be encoded bytes")
			}
			rawSlots[index] = slot.Bytes
		}
		encoded, err := gridwire.BuildEnvelope(protocol.CID, rawSlots...)
		if err != nil || len(encoded) > maxMachineBlockBytes {
			return trap("invalid-envelope", fmt.Sprint(err))
		}
		blockCID, err := gridwire.GridCID(encoded)
		if err != nil {
			return trap("cid-error", err.Error())
		}
		output := List(Link(blockCID), Bytes(encoded))
		push(output)
		return finish(output)
	default:
		return Outcome{}, machineError(ErrorUnsupportedOpcode, event.Opcode, "unsupported v1 operation %q", module.Body.Operation)
	}
}

func compareValues(left, right Value) (int, bool) {
	if left.Kind != right.Kind {
		return strings.Compare(string(left.Kind), string(right.Kind)), true
	}
	switch left.Kind {
	case ValueNull:
		return 0, true
	case ValueBool:
		if left.Bool == right.Bool {
			return 0, true
		}
		if !left.Bool {
			return -1, true
		}
		return 1, true
	case ValueInt:
		if left.Int < right.Int {
			return -1, true
		}
		if left.Int > right.Int {
			return 1, true
		}
		return 0, true
	case ValueText:
		return strings.Compare(left.Text, right.Text), true
	case ValueBytes:
		return bytes.Compare(left.Bytes, right.Bytes), true
	case ValueCID:
		return bytes.Compare(left.CID.Bytes(), right.CID.Bytes()), true
	case ValueList:
		for index := 0; index < len(left.List) && index < len(right.List); index++ {
			comparison, ok := compareValues(left.List[index], right.List[index])
			if !ok || comparison != 0 {
				return comparison, ok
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

func encodeBareCBOR(value Value) ([]byte, error) {
	converted, err := bareCBORValue(value)
	if err != nil {
		return nil, err
	}
	return gridwire.Encode(converted)
}

func bareCBORValue(value Value) (any, error) {
	switch value.Kind {
	case ValueNull:
		return nil, nil
	case ValueBool:
		return value.Bool, nil
	case ValueInt:
		return value.Int, nil
	case ValueText:
		return value.Text, nil
	case ValueBytes:
		return append([]byte(nil), value.Bytes...), nil
	case ValueCID:
		return gridwire.TagCID(value.CID), nil
	case ValueList:
		items := make([]any, len(value.List))
		for index, item := range value.List {
			converted, err := bareCBORValue(item)
			if err != nil {
				return nil, err
			}
			items[index] = converted
		}
		return items, nil
	default:
		return nil, fmt.Errorf("unsupported value kind %q", value.Kind)
	}
}

func decodeBareCBOR(data []byte) (Value, error) {
	var decoded any
	if err := gridwire.Canonical(data, &decoded); err != nil {
		return Value{}, err
	}
	return valueFromBareCBOR(decoded, 0)
}

func valueFromBareCBOR(value any, depth int) (Value, error) {
	if depth > maxValueNesting {
		return Value{}, fmt.Errorf("CBOR nesting exceeds %d", maxValueNesting)
	}
	switch value := value.(type) {
	case nil:
		return Null(), nil
	case bool:
		return Bool(value), nil
	case int64:
		return Int(value), nil
	case uint64:
		if value > math.MaxInt64 {
			return Value{}, fmt.Errorf("unsigned integer exceeds int64")
		}
		return Int(int64(value)), nil
	case string:
		return Text(value), nil
	case []byte:
		return Bytes(value), nil
	case cbor.Tag:
		parsed, err := gridwire.ParseCIDTag(value)
		if err != nil {
			return Value{}, err
		}
		return Link(parsed), nil
	case []any:
		items := make([]Value, len(value))
		for index, item := range value {
			converted, err := valueFromBareCBOR(item, depth+1)
			if err != nil {
				return Value{}, err
			}
			items[index] = converted
		}
		return List(items...), nil
	default:
		return Value{}, fmt.Errorf("unsupported canonical CBOR type %T", value)
	}
}
