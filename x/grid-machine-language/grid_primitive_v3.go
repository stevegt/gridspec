package gridmachine

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ipfs/go-cid"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/promisegrid/gridspec/gridwire"
)

const gridPrimitiveV3MaximumArguments = 32

type gridPrimitiveV3Instance struct {
	module api.Module
	cost   uint64
}

// GridPrimitiveV3Host implements only the versioned opaque primitive ABI. Its
// store, byte configuration, handles, and WebAssembly engine contain no
// application workflow, promise, capability, or continuation representation.
type GridPrimitiveV3Host struct {
	store     Store
	head      GridPrimitiveV3HeadStore
	config    []byte
	protocols TargetStepV1Protocols
	runtime   wazero.Runtime

	mutex      sync.Mutex
	nextHandle uint64
	instances  map[uint64]gridPrimitiveV3Instance
	streams    map[uint64]net.Conn
	stats      GridPrimitiveV3Stats
	closed     bool
}

// NewGridPrimitiveV3Host creates one native primitive boundary. The caller
// retains ownership of store and head; Close releases only host-owned network
// and WebAssembly resources.
func NewGridPrimitiveV3Host(ctx context.Context, store Store, head GridPrimitiveV3HeadStore, config []byte) (*GridPrimitiveV3Host, error) {
	if store == nil {
		return nil, fmt.Errorf("store is required")
	}
	protocols, err := BootstrapTargetStepV1Protocols(ctx, store)
	if err != nil {
		return nil, err
	}
	runtimeConfig := wazero.NewRuntimeConfig().
		WithMemoryLimitPages(targetStepV1MemoryPages).
		WithCloseOnContextDone(true)
	return &GridPrimitiveV3Host{
		store: store, head: head, config: bytes.Clone(config), protocols: protocols,
		runtime: wazero.NewRuntimeWithConfig(ctx, runtimeConfig), nextHandle: 1,
		instances: make(map[uint64]gridPrimitiveV3Instance), streams: make(map[uint64]net.Conn),
	}, nil
}

// EncodeGridPrimitiveV3Request produces the exact canonical request message
// and its Grid-CBOR CID. Limits must be explicit so no ambient default changes
// the promise made to the caller.
func EncodeGridPrimitiveV3Request(request GridPrimitiveV3Request) ([]byte, cid.Cid, error) {
	protocols, err := TargetStepV1ProtocolCIDs()
	if err != nil {
		return nil, cid.Undef, err
	}
	if !validGridPrimitiveV3Operation(request.Operation) || len(request.Arguments) > gridPrimitiveV3MaximumArguments {
		return nil, cid.Undef, fmt.Errorf("valid primitive operation and bounded arguments are required")
	}
	if request.Limits.MaxInputBytes == 0 || request.Limits.MaxOutputBytes == 0 ||
		request.Limits.MaxInstructions == 0 || request.Limits.Timeout <= 0 ||
		request.Limits.Timeout%time.Millisecond != 0 {
		return nil, cid.Undef, fmt.Errorf("positive byte, instruction, and whole-millisecond time limits are required")
	}
	messageType, err := gridwire.Encode("request")
	if err != nil {
		return nil, cid.Undef, err
	}
	operation, err := gridwire.Encode(string(request.Operation))
	if err != nil {
		return nil, cid.Undef, err
	}
	arguments, err := gridwire.Encode(clonePrimitiveArguments(request.Arguments))
	if err != nil {
		return nil, cid.Undef, err
	}
	maxInput, err := gridwire.Encode(request.Limits.MaxInputBytes)
	if err != nil {
		return nil, cid.Undef, err
	}
	maxOutput, err := gridwire.Encode(request.Limits.MaxOutputBytes)
	if err != nil {
		return nil, cid.Undef, err
	}
	maxInstructions, err := gridwire.Encode(request.Limits.MaxInstructions)
	if err != nil {
		return nil, cid.Undef, err
	}
	timeoutMilliseconds := uint64(request.Limits.Timeout / time.Millisecond)
	timeout, err := gridwire.Encode(timeoutMilliseconds)
	if err != nil {
		return nil, cid.Undef, err
	}
	message, err := gridwire.BuildEnvelope(
		protocols.Primitive, messageType, operation, arguments,
		maxInput, maxOutput, maxInstructions, timeout,
	)
	if err != nil {
		return nil, cid.Undef, err
	}
	if uint64(len(message)) > request.Limits.MaxInputBytes || len(message) > int(targetStepV1WireCapacity) {
		return nil, cid.Undef, fmt.Errorf("primitive request exceeds its input limit")
	}
	requestCID, err := gridwire.GridCID(message)
	return message, requestCID, err
}

// DecodeGridPrimitiveV3Request accepts only the exact v3 request message and
// checks its self-declared input bound before any primitive is attempted.
func DecodeGridPrimitiveV3Request(message []byte) (GridPrimitiveV3Request, cid.Cid, error) {
	protocols, err := TargetStepV1ProtocolCIDs()
	if err != nil {
		return GridPrimitiveV3Request{}, cid.Undef, err
	}
	envelope, err := expectEnvelope(message, protocols.Primitive, 7)
	if err != nil {
		return GridPrimitiveV3Request{}, cid.Undef, err
	}
	var messageType, operation string
	if err := gridwire.Canonical(envelope.Slots[0], &messageType); err != nil || messageType != "request" {
		return GridPrimitiveV3Request{}, cid.Undef, fmt.Errorf("primitive message is not a request")
	}
	if err := gridwire.Canonical(envelope.Slots[1], &operation); err != nil {
		return GridPrimitiveV3Request{}, cid.Undef, fmt.Errorf("primitive operation is malformed")
	}
	request := GridPrimitiveV3Request{Operation: GridPrimitiveV3Operation(operation)}
	if !validGridPrimitiveV3Operation(request.Operation) {
		return GridPrimitiveV3Request{}, cid.Undef, fmt.Errorf("unsupported primitive operation %q", operation)
	}
	if err := gridwire.Canonical(envelope.Slots[2], &request.Arguments); err != nil || len(request.Arguments) > gridPrimitiveV3MaximumArguments {
		return GridPrimitiveV3Request{}, cid.Undef, fmt.Errorf("primitive arguments are malformed or unbounded")
	}
	var timeoutMilliseconds uint64
	for index, destination := range []*uint64{
		&request.Limits.MaxInputBytes, &request.Limits.MaxOutputBytes,
		&request.Limits.MaxInstructions, &timeoutMilliseconds,
	} {
		if err := gridwire.Canonical(envelope.Slots[index+3], destination); err != nil || *destination == 0 {
			return GridPrimitiveV3Request{}, cid.Undef, fmt.Errorf("primitive limit %d is malformed", index)
		}
	}
	if timeoutMilliseconds > uint64((time.Duration(1<<63-1))/time.Millisecond) {
		return GridPrimitiveV3Request{}, cid.Undef, fmt.Errorf("primitive timeout overflows local duration")
	}
	request.Limits.Timeout = time.Duration(timeoutMilliseconds) * time.Millisecond
	if uint64(len(message)) > request.Limits.MaxInputBytes || len(message) > int(targetStepV1WireCapacity) {
		return GridPrimitiveV3Request{}, cid.Undef, fmt.Errorf("primitive request exceeds its input limit")
	}
	requestCID, err := gridwire.GridCID(message)
	return request, requestCID, err
}

// EncodeGridPrimitiveV3Response returns a canonical response that is bound to
// the exact request CID. Error responses deliberately carry a stable code but
// no ambient implementation error text.
func EncodeGridPrimitiveV3Response(response GridPrimitiveV3Response) ([]byte, error) {
	protocols, err := TargetStepV1ProtocolCIDs()
	if err != nil {
		return nil, err
	}
	if !response.Request.Defined() {
		return nil, fmt.Errorf("primitive response request CID is required")
	}
	if response.OK && response.Code != "" || !response.OK && !validPrimitiveCode(response.Code) {
		return nil, fmt.Errorf("primitive response status and code disagree")
	}
	messageType, err := gridwire.Encode("response")
	if err != nil {
		return nil, err
	}
	request, err := gridwire.EncodeCID(response.Request)
	if err != nil {
		return nil, err
	}
	status := "error"
	if response.OK {
		status = "ok"
	}
	statusSlot, err := gridwire.Encode(status)
	if err != nil {
		return nil, err
	}
	code, err := gridwire.Encode(response.Code)
	if err != nil {
		return nil, err
	}
	values, err := gridwire.Encode(clonePrimitiveArguments(response.Values))
	if err != nil {
		return nil, err
	}
	return gridwire.BuildEnvelope(protocols.Primitive, messageType, request, statusSlot, code, values)
}

// DecodeGridPrimitiveV3Response verifies the canonical response message without
// interpreting any returned opaque value.
func DecodeGridPrimitiveV3Response(message []byte) (GridPrimitiveV3Response, error) {
	protocols, err := TargetStepV1ProtocolCIDs()
	if err != nil {
		return GridPrimitiveV3Response{}, err
	}
	envelope, err := expectEnvelope(message, protocols.Primitive, 5)
	if err != nil {
		return GridPrimitiveV3Response{}, err
	}
	var messageType, status string
	if err := gridwire.Canonical(envelope.Slots[0], &messageType); err != nil || messageType != "response" {
		return GridPrimitiveV3Response{}, fmt.Errorf("primitive message is not a response")
	}
	response := GridPrimitiveV3Response{}
	if response.Request, err = gridwire.DecodeCID(envelope.Slots[1]); err != nil {
		return GridPrimitiveV3Response{}, err
	}
	if err := gridwire.Canonical(envelope.Slots[2], &status); err != nil || status != "ok" && status != "error" {
		return GridPrimitiveV3Response{}, fmt.Errorf("primitive response status is malformed")
	}
	response.OK = status == "ok"
	if err := gridwire.Canonical(envelope.Slots[3], &response.Code); err != nil {
		return GridPrimitiveV3Response{}, err
	}
	if response.OK && response.Code != "" || !response.OK && !validPrimitiveCode(response.Code) {
		return GridPrimitiveV3Response{}, fmt.Errorf("primitive response code is malformed")
	}
	if err := gridwire.Canonical(envelope.Slots[4], &response.Values); err != nil || len(response.Values) > gridPrimitiveV3MaximumArguments {
		return GridPrimitiveV3Response{}, fmt.Errorf("primitive response values are malformed or unbounded")
	}
	return response, nil
}

// Execute decodes one primitive request, applies its deadline, and always
// represents a well-formed operation failure as a canonical error response.
func (host *GridPrimitiveV3Host) Execute(ctx context.Context, message []byte) ([]byte, error) {
	request, requestCID, err := DecodeGridPrimitiveV3Request(message)
	if err != nil {
		return nil, err
	}
	callContext, cancel := context.WithTimeout(ctx, request.Limits.Timeout)
	defer cancel()
	values, code := host.execute(callContext, request)
	response := GridPrimitiveV3Response{Request: requestCID, OK: code == "", Code: code, Values: values}
	encoded, err := EncodeGridPrimitiveV3Response(response)
	if err != nil {
		return nil, err
	}
	if uint64(len(encoded)) > request.Limits.MaxOutputBytes || len(encoded) > int(targetStepV1WireCapacity) {
		limited, encodeErr := EncodeGridPrimitiveV3Response(GridPrimitiveV3Response{
			Request: requestCID, Code: "output-limit",
		})
		if encodeErr != nil {
			return nil, encodeErr
		}
		if uint64(len(limited)) > request.Limits.MaxOutputBytes {
			return nil, fmt.Errorf("primitive output limit cannot contain an error response")
		}
		return limited, nil
	}
	return encoded, nil
}

func (host *GridPrimitiveV3Host) execute(ctx context.Context, request GridPrimitiveV3Request) ([][]byte, string) {
	if err := ctx.Err(); err != nil {
		return nil, primitiveContextCode(err)
	}
	switch request.Operation {
	case GridPrimitiveV3ConfigRead:
		if !primitiveArgumentCount(request.Arguments, 0) {
			return nil, "invalid-arguments"
		}
		return [][]byte{bytes.Clone(host.config)}, ""
	case GridPrimitiveV3BlockGet:
		return host.blockGet(ctx, request.Arguments)
	case GridPrimitiveV3BlockPut:
		return host.blockPut(ctx, request.Arguments)
	case GridPrimitiveV3HeadCAS:
		return host.headCAS(ctx, request.Arguments)
	case GridPrimitiveV3StreamListen:
		return host.streamListen(ctx, request.Arguments)
	case GridPrimitiveV3StreamConnect:
		return host.streamConnect(ctx, request.Arguments)
	case GridPrimitiveV3StreamRead:
		return host.streamRead(ctx, request.Arguments)
	case GridPrimitiveV3StreamWrite:
		return host.streamWrite(ctx, request.Arguments)
	case GridPrimitiveV3StreamClose:
		return host.streamClose(request.Arguments)
	case GridPrimitiveV3RetryWait:
		return host.retryWait(ctx, request.Arguments)
	case GridPrimitiveV3SHA256:
		return host.sha256(request.Arguments)
	case GridPrimitiveV3Ed25519Sign:
		return host.ed25519Sign(request.Arguments)
	case GridPrimitiveV3Ed25519Verify:
		return host.ed25519Verify(request.Arguments)
	case GridPrimitiveV3WASMValidate:
		return host.wasmValidate(ctx, request.Arguments)
	case GridPrimitiveV3WASMInstantiate:
		return host.wasmInstantiate(ctx, request.Arguments)
	case GridPrimitiveV3WASMInvoke:
		return host.wasmInvoke(ctx, request.Arguments, request.Limits)
	case GridPrimitiveV3WASMDispose:
		return host.wasmDispose(ctx, request.Arguments)
	case GridPrimitiveV3WASMCall:
		return host.wasmCall(ctx, request.Arguments, request.Limits)
	default:
		return nil, "unsupported-operation"
	}
}

func (host *GridPrimitiveV3Host) blockGet(ctx context.Context, arguments [][]byte) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 1) {
		return nil, "invalid-arguments"
	}
	blockCID, err := parsePrimitiveCID(arguments[0])
	if err != nil {
		return nil, "invalid-arguments"
	}
	data, err := readExact(ctx, host.store, blockCID)
	if err != nil {
		return nil, "missing-or-corrupt-block"
	}
	return [][]byte{data}, ""
}

func (host *GridPrimitiveV3Host) blockPut(ctx context.Context, arguments [][]byte) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 1) {
		return nil, "invalid-arguments"
	}
	blockCID, err := gridwire.RawCID(arguments[0])
	if err != nil {
		return nil, "primitive-failure"
	}
	if err := host.store.Put(ctx, blockCID, bytes.Clone(arguments[0])); err != nil {
		return nil, "primitive-failure"
	}
	return [][]byte{[]byte(blockCID.String())}, ""
}

func (host *GridPrimitiveV3Host) headCAS(ctx context.Context, arguments [][]byte) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 2) || host.head == nil {
		return nil, "invalid-arguments"
	}
	if err := host.head.CompareAndSwapHead(ctx, bytes.Clone(arguments[0]), bytes.Clone(arguments[1])); err != nil {
		return nil, "head-changed"
	}
	return nil, ""
}

func (host *GridPrimitiveV3Host) streamListen(ctx context.Context, arguments [][]byte) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 2) || !utf8.Valid(arguments[0]) {
		return nil, "invalid-arguments"
	}
	timeout, err := decodePrimitiveDuration(arguments[1])
	if err != nil {
		return nil, "invalid-arguments"
	}
	listener, err := net.Listen("tcp", string(arguments[0]))
	if err != nil {
		return nil, "stream-failure"
	}
	if tcpListener, ok := listener.(*net.TCPListener); ok {
		if err := tcpListener.SetDeadline(gridPrimitiveV3Deadline(ctx, timeout)); err != nil {
			if closeErr := listener.Close(); closeErr != nil {
				return nil, "stream-failure"
			}
			return nil, "stream-failure"
		}
	}
	connection, err := listener.Accept()
	closeErr := listener.Close()
	if err != nil {
		if closeErr != nil {
			return nil, "stream-failure"
		}
		if ctx.Err() != nil {
			return nil, primitiveContextCode(ctx.Err())
		}
		if errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			return nil, "time-limit"
		}
		return nil, "stream-failure"
	}
	if closeErr != nil {
		if connectionCloseErr := connection.Close(); connectionCloseErr != nil {
			return nil, "stream-failure"
		}
		return nil, "stream-failure"
	}
	handle, code := host.addStream(connection)
	if code != "" {
		if closeErr := connection.Close(); closeErr != nil {
			return nil, "stream-failure"
		}
		return nil, code
	}
	return [][]byte{encodePrimitiveHandle(handle), []byte(listener.Addr().String())}, ""
}

func (host *GridPrimitiveV3Host) streamConnect(ctx context.Context, arguments [][]byte) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 2) || !utf8.Valid(arguments[0]) {
		return nil, "invalid-arguments"
	}
	timeout, err := decodePrimitiveDuration(arguments[1])
	if err != nil {
		return nil, "invalid-arguments"
	}
	dialer := net.Dialer{Timeout: timeout}
	connection, err := dialer.DialContext(ctx, "tcp", string(arguments[0]))
	if err != nil {
		if ctx.Err() != nil {
			return nil, primitiveContextCode(ctx.Err())
		}
		if errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			return nil, "time-limit"
		}
		return nil, "stream-failure"
	}
	handle, code := host.addStream(connection)
	if code != "" {
		if closeErr := connection.Close(); closeErr != nil {
			return nil, "stream-failure"
		}
		return nil, code
	}
	return [][]byte{encodePrimitiveHandle(handle)}, ""
}

func (host *GridPrimitiveV3Host) streamRead(ctx context.Context, arguments [][]byte) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 3) {
		return nil, "invalid-arguments"
	}
	handle, err := decodePrimitiveHandle(arguments[0])
	if err != nil {
		return nil, "invalid-arguments"
	}
	maximum, err := decodePrimitiveUint64(arguments[1])
	if err != nil || maximum == 0 || maximum > uint64(targetStepV1WireCapacity) {
		return nil, "invalid-arguments"
	}
	timeout, err := decodePrimitiveDuration(arguments[2])
	if err != nil {
		return nil, "invalid-arguments"
	}
	connection := host.getStream(handle)
	if connection == nil {
		return nil, "stale-handle"
	}
	if err := connection.SetReadDeadline(gridPrimitiveV3Deadline(ctx, timeout)); err != nil {
		return nil, "stream-failure"
	}
	buffer := make([]byte, int(maximum))
	count, err := connection.Read(buffer)
	if err != nil && !errors.Is(err, io.EOF) {
		if ctx.Err() != nil {
			return nil, primitiveContextCode(ctx.Err())
		}
		if errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			return nil, "time-limit"
		}
		return nil, "stream-failure"
	}
	return [][]byte{buffer[:count]}, ""
}

func (host *GridPrimitiveV3Host) streamWrite(ctx context.Context, arguments [][]byte) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 3) {
		return nil, "invalid-arguments"
	}
	handle, err := decodePrimitiveHandle(arguments[0])
	if err != nil {
		return nil, "invalid-arguments"
	}
	timeout, err := decodePrimitiveDuration(arguments[2])
	if err != nil {
		return nil, "invalid-arguments"
	}
	connection := host.getStream(handle)
	if connection == nil {
		return nil, "stale-handle"
	}
	if err := connection.SetWriteDeadline(gridPrimitiveV3Deadline(ctx, timeout)); err != nil {
		return nil, "stream-failure"
	}
	count, err := connection.Write(arguments[1])
	if err != nil || count != len(arguments[1]) {
		if ctx.Err() != nil {
			return nil, primitiveContextCode(ctx.Err())
		}
		if errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			return nil, "time-limit"
		}
		return nil, "stream-failure"
	}
	return [][]byte{encodePrimitiveUint64(uint64(count))}, ""
}

func (host *GridPrimitiveV3Host) streamClose(arguments [][]byte) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 1) {
		return nil, "invalid-arguments"
	}
	handle, err := decodePrimitiveHandle(arguments[0])
	if err != nil {
		return nil, "invalid-arguments"
	}
	host.mutex.Lock()
	connection := host.streams[handle]
	delete(host.streams, handle)
	host.mutex.Unlock()
	if connection == nil {
		return nil, "stale-handle"
	}
	if err := connection.Close(); err != nil {
		return nil, "stream-failure"
	}
	return nil, ""
}

func (host *GridPrimitiveV3Host) retryWait(ctx context.Context, arguments [][]byte) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 1) {
		return nil, "invalid-arguments"
	}
	duration, err := decodePrimitiveDuration(arguments[0])
	if err != nil {
		return nil, "invalid-arguments"
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil, ""
	case <-ctx.Done():
		return nil, primitiveContextCode(ctx.Err())
	}
}

// gridPrimitiveV3Deadline applies the earlier of the operation-specific
// timeout and the surrounding primitive request deadline. Network waits must
// not outlive cancellation merely because their opaque argument allowed more
// time.
func gridPrimitiveV3Deadline(ctx context.Context, timeout time.Duration) time.Time {
	deadline := time.Now().Add(timeout)
	if contextDeadline, ok := ctx.Deadline(); ok && contextDeadline.Before(deadline) {
		return contextDeadline
	}
	return deadline
}

func (host *GridPrimitiveV3Host) sha256(arguments [][]byte) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 1) {
		return nil, "invalid-arguments"
	}
	digest := sha256.Sum256(arguments[0])
	return [][]byte{digest[:]}, ""
}

func (host *GridPrimitiveV3Host) ed25519Sign(arguments [][]byte) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 2) || len(arguments[0]) != ed25519.PrivateKeySize {
		return nil, "invalid-arguments"
	}
	return [][]byte{ed25519.Sign(ed25519.PrivateKey(arguments[0]), arguments[1])}, ""
}

func (host *GridPrimitiveV3Host) ed25519Verify(arguments [][]byte) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 3) || len(arguments[0]) != ed25519.PublicKeySize || len(arguments[2]) != ed25519.SignatureSize {
		return nil, "invalid-arguments"
	}
	verified := byte(0)
	if ed25519.Verify(ed25519.PublicKey(arguments[0]), arguments[1], arguments[2]) {
		verified = 1
	}
	return [][]byte{{verified}}, ""
}

func (host *GridPrimitiveV3Host) wasmValidate(ctx context.Context, arguments [][]byte) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 2) {
		return nil, "invalid-arguments"
	}
	moduleCID, abi, code := host.parseWASMSelection(arguments[0], arguments[1])
	if code != "" {
		return nil, code
	}
	if _, code := host.validateWASM(ctx, moduleCID, abi); code != "" {
		return nil, code
	}
	return nil, ""
}

func (host *GridPrimitiveV3Host) wasmInstantiate(ctx context.Context, arguments [][]byte) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 2) {
		return nil, "invalid-arguments"
	}
	moduleCID, abi, code := host.parseWASMSelection(arguments[0], arguments[1])
	if code != "" {
		return nil, code
	}
	handle, code := host.instantiateWASM(ctx, moduleCID, abi)
	if code != "" {
		return nil, code
	}
	return [][]byte{encodePrimitiveHandle(handle)}, ""
}

func (host *GridPrimitiveV3Host) wasmInvoke(ctx context.Context, arguments [][]byte, limits TargetStepV1Limits) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 2) {
		return nil, "invalid-arguments"
	}
	handle, err := decodePrimitiveHandle(arguments[0])
	if err != nil {
		return nil, "invalid-arguments"
	}
	response, code := host.invokeWASM(ctx, handle, arguments[1], limits)
	if code != "" {
		return nil, code
	}
	return [][]byte{response}, ""
}

func (host *GridPrimitiveV3Host) wasmDispose(ctx context.Context, arguments [][]byte) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 1) {
		return nil, "invalid-arguments"
	}
	handle, err := decodePrimitiveHandle(arguments[0])
	if err != nil {
		return nil, "invalid-arguments"
	}
	if code := host.disposeWASM(ctx, handle); code != "" {
		return nil, code
	}
	return nil, ""
}

func (host *GridPrimitiveV3Host) wasmCall(ctx context.Context, arguments [][]byte, limits TargetStepV1Limits) ([][]byte, string) {
	if !primitiveArgumentCount(arguments, 3) {
		return nil, "invalid-arguments"
	}
	moduleCID, abi, code := host.parseWASMSelection(arguments[0], arguments[1])
	if code != "" {
		return nil, code
	}
	handle, code := host.instantiateWASM(ctx, moduleCID, abi)
	if code != "" {
		return nil, code
	}
	response, invokeCode := host.invokeWASM(ctx, handle, arguments[2], limits)
	disposeCode := host.disposeWASM(context.WithoutCancel(ctx), handle)
	if invokeCode != "" {
		return nil, invokeCode
	}
	if disposeCode != "" {
		return nil, disposeCode
	}
	return [][]byte{response}, ""
}

func (host *GridPrimitiveV3Host) parseWASMSelection(moduleBytes, abiBytes []byte) (cid.Cid, cid.Cid, string) {
	moduleCID, err := parsePrimitiveCID(moduleBytes)
	if err != nil {
		return cid.Undef, cid.Undef, "invalid-arguments"
	}
	abi, err := parsePrimitiveCID(abiBytes)
	if err != nil {
		return cid.Undef, cid.Undef, "invalid-arguments"
	}
	if !abi.Equals(host.protocols.ABI) {
		return cid.Undef, cid.Undef, "abi-mismatch"
	}
	return moduleCID, abi, ""
}

func (host *GridPrimitiveV3Host) validateWASM(ctx context.Context, moduleCID, abi cid.Cid) ([]byte, string) {
	if !abi.Equals(host.protocols.ABI) {
		return nil, "abi-mismatch"
	}
	module, err := readExact(ctx, host.store, moduleCID)
	if err != nil {
		return nil, "missing-or-corrupt-block"
	}
	started := time.Now()
	if err := validateTargetStepV1Module(ctx, module, 0); err != nil {
		if strings.Contains(err.Error(), "ambient imports") || strings.Contains(err.Error(), "without host imports") {
			return nil, "forbidden-import"
		}
		return nil, "invalid-module"
	}
	host.mutex.Lock()
	host.stats.Validations++
	host.stats.ValidationNanos += uint64(time.Since(started))
	host.mutex.Unlock()
	return module, ""
}

func (host *GridPrimitiveV3Host) instantiateWASM(ctx context.Context, moduleCID, abi cid.Cid) (uint64, string) {
	moduleBytes, code := host.validateWASM(ctx, moduleCID, abi)
	if code != "" {
		return 0, code
	}
	started := time.Now()
	compiled, err := host.runtime.CompileModule(ctx, moduleBytes)
	if err != nil {
		return 0, "invalid-module"
	}
	host.mutex.Lock()
	if host.closed {
		host.mutex.Unlock()
		if closeErr := compiled.Close(ctx); closeErr != nil {
			return 0, "primitive-failure"
		}
		return 0, "host-closed"
	}
	handle := host.nextHandle
	host.nextHandle++
	host.mutex.Unlock()
	instance, err := host.runtime.InstantiateModule(ctx, compiled, wazero.NewModuleConfig().WithName("grid-message-"+strconv.FormatUint(handle, 10)))
	if closeErr := compiled.Close(ctx); closeErr != nil && err == nil {
		if instance != nil {
			if instanceCloseErr := instance.Close(ctx); instanceCloseErr != nil {
				return 0, "primitive-failure"
			}
		}
		return 0, "primitive-failure"
	}
	if err != nil {
		return 0, "invalid-module"
	}
	costResult, err := instance.ExportedFunction("grid_instruction_cost").Call(ctx)
	if err != nil || len(costResult) != 1 || costResult[0] == 0 {
		if closeErr := instance.Close(ctx); closeErr != nil {
			return 0, "primitive-failure"
		}
		return 0, "invalid-module"
	}
	host.mutex.Lock()
	host.instances[handle] = gridPrimitiveV3Instance{module: instance, cost: costResult[0]}
	host.stats.Instantiations++
	host.stats.ActiveInstances++
	if host.stats.ActiveInstances > host.stats.PeakInstances {
		host.stats.PeakInstances = host.stats.ActiveInstances
	}
	host.stats.InstantiationNanos += uint64(time.Since(started))
	host.mutex.Unlock()
	return handle, ""
}

func (host *GridPrimitiveV3Host) invokeWASM(ctx context.Context, handle uint64, request []byte, limits TargetStepV1Limits) ([]byte, string) {
	if uint64(len(request)) > limits.MaxInputBytes || len(request) > int(targetStepV1WireCapacity) {
		return nil, "input-limit"
	}
	if _, err := gridwire.ParseEnvelope(request); err != nil {
		return nil, "malformed-message"
	}
	host.mutex.Lock()
	instance, found := host.instances[handle]
	host.mutex.Unlock()
	if !found {
		return nil, "stale-handle"
	}
	if instance.cost > limits.MaxInstructions {
		return nil, "instruction-limit"
	}
	started := time.Now()
	requestPointer, code := callTargetStepV1Pointer(ctx, instance.module, "grid_request_pointer")
	if code != "" {
		return nil, code
	}
	responsePointer, code := callTargetStepV1Pointer(ctx, instance.module, "grid_response_pointer")
	if code != "" {
		return nil, code
	}
	capacity, code := callTargetStepV1Pointer(ctx, instance.module, "grid_wire_capacity")
	if code != "" || capacity == 0 || uint64(len(request)) > capacity {
		return nil, "input-limit"
	}
	if !instance.module.Memory().Write(uint32(requestPointer), request) {
		return nil, "memory-limit"
	}
	runResult, err := instance.module.ExportedFunction("grid_run_request").Call(ctx, uint64(len(request)))
	if err != nil {
		code = "module-trap"
		if ctx.Err() != nil {
			code = primitiveContextCode(ctx.Err())
		}
		// A failed invocation invalidates the transient handle. Closing through
		// the ordinary disposal path keeps lifecycle counters honest and avoids
		// retaining a trapped or context-closed module behind a live handle.
		if disposeCode := host.disposeWASM(context.WithoutCancel(ctx), handle); disposeCode != "" {
			return nil, disposeCode
		}
		return nil, code
	}
	if len(runResult) != 1 || runResult[0] == 0 || runResult[0] > capacity || runResult[0] > limits.MaxOutputBytes {
		return nil, "output-limit"
	}
	response, ok := instance.module.Memory().Read(uint32(responsePointer), uint32(runResult[0]))
	if !ok {
		return nil, "memory-limit"
	}
	result := bytes.Clone(response)
	if _, err := gridwire.ParseEnvelope(result); err != nil {
		return nil, "malformed-message"
	}
	host.mutex.Lock()
	host.stats.Invocations++
	host.stats.CopiedBytes += uint64(len(request) + len(result))
	host.stats.InvocationNanos += uint64(time.Since(started))
	host.mutex.Unlock()
	return result, ""
}

func callTargetStepV1Pointer(ctx context.Context, module api.Module, name string) (uint64, string) {
	function := module.ExportedFunction(name)
	if function == nil {
		return 0, "invalid-module"
	}
	result, err := function.Call(ctx)
	if err != nil || len(result) != 1 || result[0] > uint64(^uint32(0)) {
		if ctx.Err() != nil {
			return 0, primitiveContextCode(ctx.Err())
		}
		return 0, "module-trap"
	}
	return result[0], ""
}

func (host *GridPrimitiveV3Host) disposeWASM(ctx context.Context, handle uint64) string {
	host.mutex.Lock()
	instance, found := host.instances[handle]
	if found {
		delete(host.instances, handle)
		if host.stats.ActiveInstances > 0 {
			host.stats.ActiveInstances--
		}
		host.stats.Disposals++
	}
	host.mutex.Unlock()
	if !found {
		return "stale-handle"
	}
	if err := instance.module.Close(ctx); err != nil {
		return "primitive-failure"
	}
	return ""
}

func (host *GridPrimitiveV3Host) addStream(connection net.Conn) (uint64, string) {
	host.mutex.Lock()
	defer host.mutex.Unlock()
	if host.closed {
		return 0, "host-closed"
	}
	handle := host.nextHandle
	host.nextHandle++
	host.streams[handle] = connection
	return handle, ""
}

func (host *GridPrimitiveV3Host) getStream(handle uint64) net.Conn {
	host.mutex.Lock()
	defer host.mutex.Unlock()
	return host.streams[handle]
}

// Stats returns a value copy so callers can retain evidence without observing
// or mutating the live handle maps.
func (host *GridPrimitiveV3Host) Stats() GridPrimitiveV3Stats {
	host.mutex.Lock()
	defer host.mutex.Unlock()
	return host.stats
}

// Close releases every host-owned stream, instance, and runtime. It reports
// all cleanup failures instead of silently treating diagnostics as success.
func (host *GridPrimitiveV3Host) Close(ctx context.Context) error {
	host.mutex.Lock()
	if host.closed {
		host.mutex.Unlock()
		return nil
	}
	host.closed = true
	instances := host.instances
	streams := host.streams
	host.instances = make(map[uint64]gridPrimitiveV3Instance)
	host.streams = make(map[uint64]net.Conn)
	host.stats.ActiveInstances = 0
	host.stats.Disposals += uint64(len(instances))
	host.mutex.Unlock()
	var result error
	for _, instance := range instances {
		result = errors.Join(result, instance.module.Close(ctx))
	}
	for _, stream := range streams {
		result = errors.Join(result, stream.Close())
	}
	result = errors.Join(result, host.runtime.Close(ctx))
	return result
}

func validGridPrimitiveV3Operation(operation GridPrimitiveV3Operation) bool {
	switch operation {
	case GridPrimitiveV3ConfigRead, GridPrimitiveV3BlockGet, GridPrimitiveV3BlockPut,
		GridPrimitiveV3HeadCAS, GridPrimitiveV3StreamListen, GridPrimitiveV3StreamConnect,
		GridPrimitiveV3StreamRead, GridPrimitiveV3StreamWrite, GridPrimitiveV3StreamClose,
		GridPrimitiveV3RetryWait, GridPrimitiveV3SHA256, GridPrimitiveV3Ed25519Sign,
		GridPrimitiveV3Ed25519Verify, GridPrimitiveV3WASMValidate,
		GridPrimitiveV3WASMInstantiate, GridPrimitiveV3WASMInvoke,
		GridPrimitiveV3WASMDispose, GridPrimitiveV3WASMCall:
		return true
	default:
		return false
	}
}

func validPrimitiveCode(code string) bool {
	if code == "" || code != strings.TrimSpace(code) || strings.ContainsAny(code, "\r\n") || !utf8.ValidString(code) || len(code) > 80 {
		return false
	}
	for _, character := range code {
		if character != '-' && (character < 'a' || character > 'z') {
			return false
		}
	}
	return true
}

func clonePrimitiveArguments(arguments [][]byte) [][]byte {
	result := make([][]byte, len(arguments))
	for index, argument := range arguments {
		result[index] = bytes.Clone(argument)
	}
	return result
}

func primitiveArgumentCount(arguments [][]byte, count int) bool {
	return len(arguments) == count
}

func parsePrimitiveCID(data []byte) (cid.Cid, error) {
	if !utf8.Valid(data) {
		return cid.Undef, fmt.Errorf("CID is not UTF-8")
	}
	value, err := cid.Parse(string(data))
	if err != nil || !value.Defined() || value.String() != string(data) {
		return cid.Undef, fmt.Errorf("CID is not canonical")
	}
	return value, nil
}

func encodePrimitiveUint64(value uint64) []byte {
	result := make([]byte, 8)
	binary.BigEndian.PutUint64(result, value)
	return result
}

func decodePrimitiveUint64(value []byte) (uint64, error) {
	if len(value) != 8 {
		return 0, fmt.Errorf("uint64 requires eight bytes")
	}
	return binary.BigEndian.Uint64(value), nil
}

func encodePrimitiveHandle(value uint64) []byte {
	return encodePrimitiveUint64(value)
}

func decodePrimitiveHandle(value []byte) (uint64, error) {
	handle, err := decodePrimitiveUint64(value)
	if err != nil || handle == 0 {
		return 0, fmt.Errorf("positive handle is required")
	}
	return handle, nil
}

func decodePrimitiveDuration(value []byte) (time.Duration, error) {
	milliseconds, err := decodePrimitiveUint64(value)
	if err != nil || milliseconds == 0 || milliseconds > uint64((time.Duration(1<<63-1))/time.Millisecond) {
		return 0, fmt.Errorf("positive bounded duration is required")
	}
	return time.Duration(milliseconds) * time.Millisecond, nil
}

func primitiveContextCode(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "time-limit"
	}
	return "canceled"
}
