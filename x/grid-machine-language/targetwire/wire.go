// Package targetwire defines the deterministic message exchanged between a
// Grid host adapter and one generated role reducer.
package targetwire

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"unicode/utf8"
)

const (
	requestMagic  = "GSTEPQ0\n"
	responseMagic = "GSTEPR0\n"
	maxWireBytes  = 64 << 20
	maxCollection = 1 << 20
)

type Status string

const (
	StatusOK            Status = "ok"
	StatusWrongRole     Status = "wrong-role"
	StatusTrap          Status = "trap"
	StatusLimit         Status = "limit"
	StatusLauncherError Status = "launcher-error"
)

type Limits struct {
	MaxOpcodeFuel   uint64
	MaxOpcodeSteps  uint64
	MaxSegmentSteps uint64
	MaxInputBytes   uint64
	MaxStateBytes   uint64
	MaxOutputBytes  uint64
}

type Value struct {
	Kind  string
	Bool  bool
	Int   int64
	Text  string
	Bytes []byte
	CID   string
	List  []Value
}

type State struct {
	Data  map[string]Value
	Stack []Value
}

type Request struct {
	Protocol string
	Program  string
	ISA      string
	Role     string
	Target   string
	PC       string
	Limits   Limits
	State    State
}

type Result struct {
	Protocol   string
	Program    string
	ISA        string
	Role       string
	Target     string
	Status     Status
	Code       string
	State      State
	Action     Value
	Next       Value
	RoleValue  Value
	SideEffect Value
	Payload    Value
	Result     Value
}

func MarshalRequest(request Request) ([]byte, error) {
	writer := newWireWriter(requestMagic)
	for _, value := range []string{request.Protocol, request.Program, request.ISA, request.Role, request.Target, request.PC} {
		if err := writer.string(value); err != nil {
			return nil, err
		}
	}
	writer.u64(request.Limits.MaxOpcodeFuel)
	writer.u64(request.Limits.MaxOpcodeSteps)
	writer.u64(request.Limits.MaxSegmentSteps)
	writer.u64(request.Limits.MaxInputBytes)
	writer.u64(request.Limits.MaxStateBytes)
	writer.u64(request.Limits.MaxOutputBytes)
	if err := writer.state(request.State); err != nil {
		return nil, err
	}
	return writer.finish()
}

func UnmarshalRequest(data []byte) (Request, error) {
	reader, err := newWireReader(data, requestMagic)
	if err != nil {
		return Request{}, err
	}
	request := Request{}
	fields := []*string{&request.Protocol, &request.Program, &request.ISA, &request.Role, &request.Target, &request.PC}
	for _, field := range fields {
		if *field, err = reader.string(); err != nil {
			return Request{}, err
		}
	}
	if request.Limits.MaxOpcodeFuel, err = reader.u64(); err != nil {
		return Request{}, err
	}
	if request.Limits.MaxOpcodeSteps, err = reader.u64(); err != nil {
		return Request{}, err
	}
	if request.Limits.MaxSegmentSteps, err = reader.u64(); err != nil {
		return Request{}, err
	}
	if request.Limits.MaxInputBytes, err = reader.u64(); err != nil {
		return Request{}, err
	}
	if request.Limits.MaxStateBytes, err = reader.u64(); err != nil {
		return Request{}, err
	}
	if request.Limits.MaxOutputBytes, err = reader.u64(); err != nil {
		return Request{}, err
	}
	if request.State, err = reader.state(); err != nil {
		return Request{}, err
	}
	if err := reader.finish(); err != nil {
		return Request{}, err
	}
	return request, nil
}

func MarshalResult(result Result) ([]byte, error) {
	writer := newWireWriter(responseMagic)
	for _, value := range []string{result.Protocol, result.Program, result.ISA, result.Role, result.Target} {
		if err := writer.string(value); err != nil {
			return nil, err
		}
	}
	status, err := statusByte(result.Status)
	if err != nil {
		return nil, err
	}
	writer.byte(status)
	if err := writer.string(result.Code); err != nil {
		return nil, err
	}
	if result.Status == StatusOK {
		if err := writer.state(result.State); err != nil {
			return nil, err
		}
		for _, value := range []Value{result.Action, result.Next, result.RoleValue, result.SideEffect, result.Payload, result.Result} {
			if err := writer.value(value); err != nil {
				return nil, err
			}
		}
	}
	return writer.finish()
}

func UnmarshalResult(data []byte) (Result, error) {
	reader, err := newWireReader(data, responseMagic)
	if err != nil {
		return Result{}, err
	}
	result := Result{}
	fields := []*string{&result.Protocol, &result.Program, &result.ISA, &result.Role, &result.Target}
	for _, field := range fields {
		if *field, err = reader.string(); err != nil {
			return Result{}, err
		}
	}
	encodedStatus, err := reader.byte()
	if err != nil {
		return Result{}, err
	}
	if result.Status, err = byteStatus(encodedStatus); err != nil {
		return Result{}, err
	}
	if result.Code, err = reader.string(); err != nil {
		return Result{}, err
	}
	if result.Status == StatusOK {
		if result.State, err = reader.state(); err != nil {
			return Result{}, err
		}
		values := []*Value{&result.Action, &result.Next, &result.RoleValue, &result.SideEffect, &result.Payload, &result.Result}
		for _, value := range values {
			if *value, err = reader.value(); err != nil {
				return Result{}, err
			}
		}
	}
	if err := reader.finish(); err != nil {
		return Result{}, err
	}
	return result, nil
}

type wireWriter struct {
	buffer bytes.Buffer
	err    error
}

func newWireWriter(magic string) *wireWriter {
	writer := &wireWriter{}
	_, writer.err = writer.buffer.WriteString(magic)
	return writer
}

func (writer *wireWriter) byte(value byte) {
	if writer.err == nil {
		writer.err = writer.buffer.WriteByte(value)
	}
}

func (writer *wireWriter) u32(value uint32) {
	if writer.err == nil {
		writer.err = binary.Write(&writer.buffer, binary.BigEndian, value)
	}
}

func (writer *wireWriter) u64(value uint64) {
	if writer.err == nil {
		writer.err = binary.Write(&writer.buffer, binary.BigEndian, value)
	}
}

func (writer *wireWriter) blob(value []byte) error {
	if len(value) > math.MaxUint32 {
		return fmt.Errorf("target wire value is too large")
	}
	writer.u32(uint32(len(value)))
	if writer.err == nil {
		_, writer.err = writer.buffer.Write(value)
	}
	return writer.err
}

func (writer *wireWriter) string(value string) error {
	if !utf8.ValidString(value) {
		return fmt.Errorf("target wire string is not UTF-8")
	}
	return writer.blob([]byte(value))
}

func (writer *wireWriter) value(value Value) error {
	switch value.Kind {
	case "null":
		writer.byte(0)
	case "bool":
		writer.byte(1)
		if value.Bool {
			writer.byte(1)
		} else {
			writer.byte(0)
		}
	case "int64":
		writer.byte(2)
		writer.u64(uint64(value.Int))
	case "text":
		writer.byte(3)
		if err := writer.string(value.Text); err != nil {
			return err
		}
	case "bytes":
		writer.byte(4)
		if err := writer.blob(value.Bytes); err != nil {
			return err
		}
	case "cid":
		writer.byte(5)
		if err := writer.string(value.CID); err != nil {
			return err
		}
	case "list":
		writer.byte(6)
		if len(value.List) > maxCollection {
			return fmt.Errorf("target wire list has too many values")
		}
		writer.u32(uint32(len(value.List)))
		for _, item := range value.List {
			if err := writer.value(item); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("unknown target wire value kind %q", value.Kind)
	}
	return writer.err
}

func (writer *wireWriter) state(state State) error {
	if len(state.Data) > maxCollection || len(state.Stack) > maxCollection {
		return fmt.Errorf("target wire state has too many values")
	}
	keys := make([]string, 0, len(state.Data))
	for key := range state.Data {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	writer.u32(uint32(len(keys)))
	for _, key := range keys {
		if err := writer.string(key); err != nil {
			return err
		}
		if err := writer.value(state.Data[key]); err != nil {
			return err
		}
	}
	writer.u32(uint32(len(state.Stack)))
	for _, value := range state.Stack {
		if err := writer.value(value); err != nil {
			return err
		}
	}
	return writer.err
}

func (writer *wireWriter) finish() ([]byte, error) {
	if writer.err != nil {
		return nil, writer.err
	}
	if writer.buffer.Len() > maxWireBytes {
		return nil, fmt.Errorf("target wire message exceeds %d bytes", maxWireBytes)
	}
	return append([]byte(nil), writer.buffer.Bytes()...), nil
}

type wireReader struct {
	data   []byte
	offset int
}

func newWireReader(data []byte, magic string) (*wireReader, error) {
	if len(data) > maxWireBytes {
		return nil, fmt.Errorf("target wire message exceeds %d bytes", maxWireBytes)
	}
	if !bytes.HasPrefix(data, []byte(magic)) {
		return nil, fmt.Errorf("target wire message has invalid magic")
	}
	return &wireReader{data: data, offset: len(magic)}, nil
}

func (reader *wireReader) byte() (byte, error) {
	if reader.offset >= len(reader.data) {
		return 0, fmt.Errorf("target wire message is truncated")
	}
	value := reader.data[reader.offset]
	reader.offset++
	return value, nil
}

func (reader *wireReader) u32() (uint32, error) {
	if len(reader.data)-reader.offset < 4 {
		return 0, fmt.Errorf("target wire message is truncated")
	}
	value := binary.BigEndian.Uint32(reader.data[reader.offset : reader.offset+4])
	reader.offset += 4
	return value, nil
}

func (reader *wireReader) u64() (uint64, error) {
	if len(reader.data)-reader.offset < 8 {
		return 0, fmt.Errorf("target wire message is truncated")
	}
	value := binary.BigEndian.Uint64(reader.data[reader.offset : reader.offset+8])
	reader.offset += 8
	return value, nil
}

func (reader *wireReader) blob() ([]byte, error) {
	length, err := reader.u32()
	if err != nil {
		return nil, err
	}
	if uint64(length) > uint64(len(reader.data)-reader.offset) {
		return nil, fmt.Errorf("target wire message is truncated")
	}
	value := reader.data[reader.offset : reader.offset+int(length)]
	reader.offset += int(length)
	return value, nil
}

func (reader *wireReader) string() (string, error) {
	data, err := reader.blob()
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("target wire string is not UTF-8")
	}
	return string(data), nil
}

func (reader *wireReader) value() (Value, error) {
	tag, err := reader.byte()
	if err != nil {
		return Value{}, err
	}
	switch tag {
	case 0:
		return Value{Kind: "null"}, nil
	case 1:
		encoded, err := reader.byte()
		if err != nil {
			return Value{}, err
		}
		if encoded > 1 {
			return Value{}, fmt.Errorf("target wire bool is not canonical")
		}
		return Value{Kind: "bool", Bool: encoded == 1}, nil
	case 2:
		encoded, err := reader.u64()
		if err != nil {
			return Value{}, err
		}
		return Value{Kind: "int64", Int: int64(encoded)}, nil
	case 3:
		value, err := reader.string()
		return Value{Kind: "text", Text: value}, err
	case 4:
		value, err := reader.blob()
		return Value{Kind: "bytes", Bytes: append([]byte(nil), value...)}, err
	case 5:
		value, err := reader.string()
		return Value{Kind: "cid", CID: value}, err
	case 6:
		count, err := reader.count()
		if err != nil {
			return Value{}, err
		}
		items := make([]Value, count)
		for index := range items {
			if items[index], err = reader.value(); err != nil {
				return Value{}, err
			}
		}
		return Value{Kind: "list", List: items}, nil
	default:
		return Value{}, fmt.Errorf("unknown target wire value tag %d", tag)
	}
}

func (reader *wireReader) count() (int, error) {
	count, err := reader.u32()
	if err != nil {
		return 0, err
	}
	if count > maxCollection || uint64(count) > uint64(len(reader.data)-reader.offset) {
		return 0, fmt.Errorf("target wire collection count is invalid")
	}
	return int(count), nil
}

func (reader *wireReader) state() (State, error) {
	count, err := reader.count()
	if err != nil {
		return State{}, err
	}
	state := State{Data: make(map[string]Value, count)}
	previous := ""
	for index := 0; index < count; index++ {
		key, err := reader.string()
		if err != nil {
			return State{}, err
		}
		if index > 0 && key <= previous {
			return State{}, fmt.Errorf("target wire state keys are not strictly sorted")
		}
		previous = key
		value, err := reader.value()
		if err != nil {
			return State{}, err
		}
		state.Data[key] = value
	}
	stackCount, err := reader.count()
	if err != nil {
		return State{}, err
	}
	state.Stack = make([]Value, stackCount)
	for index := range state.Stack {
		if state.Stack[index], err = reader.value(); err != nil {
			return State{}, err
		}
	}
	return state, nil
}

func (reader *wireReader) finish() error {
	if reader.offset != len(reader.data) {
		return fmt.Errorf("target wire message has trailing bytes")
	}
	return nil
}

func statusByte(status Status) (byte, error) {
	switch status {
	case StatusOK:
		return 0, nil
	case StatusWrongRole:
		return 1, nil
	case StatusTrap:
		return 2, nil
	case StatusLimit:
		return 3, nil
	case StatusLauncherError:
		return 4, nil
	default:
		return 0, fmt.Errorf("unknown target wire status %q", status)
	}
}

func byteStatus(value byte) (Status, error) {
	switch value {
	case 0:
		return StatusOK, nil
	case 1:
		return StatusWrongRole, nil
	case 2:
		return StatusTrap, nil
	case 3:
		return StatusLimit, nil
	case 4:
		return StatusLauncherError, nil
	default:
		return "", fmt.Errorf("unknown target wire status tag %d", value)
	}
}
