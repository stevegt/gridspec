package targetwire

import (
	"bytes"
	"reflect"
	"testing"
)

func TestRequestAndResultRoundTrip(t *testing.T) {
	request := Request{
		Protocol: "protocol", Program: "program", ISA: "isa", Role: "role", Target: "target", PC: "pc",
		Limits: Limits{1, 2, 3, 4, 5, 6},
		State: State{Data: map[string]Value{
			"z": {Kind: "list", List: []Value{{Kind: "bool", Bool: true}, {Kind: "bytes", Bytes: []byte{0, 1, 2}}}},
			"a": {Kind: "cid", CID: "cid-value"},
		}, Stack: []Value{{Kind: "int64", Int: -42}, {Kind: "text", Text: "hello"}}},
	}
	first, err := MarshalRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	second, err := MarshalRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("request encoding is not deterministic")
	}
	decodedRequest, err := UnmarshalRequest(first)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decodedRequest, request) {
		t.Fatalf("request round trip = %#v, want %#v", decodedRequest, request)
	}

	result := Result{
		Protocol: "protocol", Program: "program", ISA: "isa", Role: "role", Target: "target",
		Status: StatusOK, State: request.State,
		Action: Value{Kind: "text", Text: "handoff"}, Next: Value{Kind: "text", Text: "next"},
		RoleValue: Value{Kind: "cid", CID: "next-role"}, SideEffect: Value{Kind: "null"},
		Payload: Value{Kind: "null"}, Result: Value{Kind: "null"},
	}
	encodedResult, err := MarshalResult(result)
	if err != nil {
		t.Fatal(err)
	}
	decodedResult, err := UnmarshalResult(encodedResult)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decodedResult, result) {
		t.Fatalf("result round trip = %#v, want %#v", decodedResult, result)
	}
}

func TestWireRejectsMalformedMessages(t *testing.T) {
	request := Request{
		Protocol: "protocol", Program: "program", ISA: "isa", Role: "role", Target: "target", PC: "pc",
		State: State{Data: map[string]Value{}},
	}
	encoded, err := MarshalRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"bad magic": []byte("not-a-step"),
		"truncated": encoded[:len(encoded)-1],
		"trailing":  append(append([]byte(nil), encoded...), 0),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := UnmarshalRequest(data); err == nil {
				t.Fatal("malformed request was accepted")
			}
		})
	}
	badBool := Result{
		Protocol: "protocol", Program: "program", ISA: "isa", Role: "role", Target: "target",
		Status: StatusOK, State: State{Data: map[string]Value{}},
		Action: Value{Kind: "not-a-kind"},
	}
	if _, err := MarshalResult(badBool); err == nil {
		t.Fatal("unknown value kind was accepted")
	}
}
