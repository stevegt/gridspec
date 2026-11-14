package gridmachine

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

// Run invokes a fresh kernel instance for each message turn. Kernel primitive
// requests are executed through GridPrimitiveV3Host and their exact canonical
// responses become the next fresh kernel request. No live WebAssembly memory
// crosses a turn, suspension, or return.
func (session TargetStepV1Session) Run(ctx context.Context, request []byte) (TargetStepV1ExecutionResult, error) {
	if session.Store == nil || session.Host == nil || !session.KernelArtifact.Defined() ||
		session.MaxKernelInvocations == 0 {
		return TargetStepV1ExecutionResult{}, fmt.Errorf("store, primitive host, kernel artifact, and invocation bound are required")
	}
	if session.Limits.MaxInputBytes == 0 || session.Limits.MaxOutputBytes == 0 ||
		session.Limits.MaxInstructions == 0 || session.Limits.Timeout <= 0 {
		return TargetStepV1ExecutionResult{}, fmt.Errorf("complete target-step-v1 limits are required")
	}
	if _, err := gridwire.ParseEnvelope(request); err != nil {
		return TargetStepV1ExecutionResult{}, fmt.Errorf("kernel request is not canonical Grid-CBOR: %w", err)
	}
	kernel, err := LoadTargetStepV1ModuleArtifact(ctx, session.Store, session.KernelArtifact)
	if err != nil {
		return TargetStepV1ExecutionResult{}, err
	}
	if kernel.Kind != TargetStepV1Kernel {
		return TargetStepV1ExecutionResult{}, fmt.Errorf("selected target-step-v1 artifact is not a kernel")
	}
	protocols, err := TargetStepV1ProtocolCIDs()
	if err != nil {
		return TargetStepV1ExecutionResult{}, err
	}
	requestCID, err := putTargetStepV1GridMessage(ctx, session.Store, request)
	if err != nil {
		return TargetStepV1ExecutionResult{}, err
	}
	startingStats := session.Host.Stats()
	current := bytes.Clone(request)
	applicationModule := cid.Undef
	applicationInvocations := uint64(0)
	kernelInvocations := uint64(0)
	status := "complete"
	suspended := false
	for kernelInvocations < session.MaxKernelInvocations {
		kernelInvocations++
		output, err := session.callModule(ctx, kernel.Module, current)
		if err != nil {
			return TargetStepV1ExecutionResult{}, fmt.Errorf("invoke Grid-kernel module: %w", err)
		}
		if active := session.Host.Stats().ActiveInstances; active != 0 {
			return TargetStepV1ExecutionResult{}, fmt.Errorf("kernel turn left %d live WebAssembly instances", active)
		}
		envelope, err := gridwire.ParseEnvelope(output)
		if err != nil {
			return TargetStepV1ExecutionResult{}, fmt.Errorf("kernel returned malformed Grid-CBOR: %w", err)
		}
		if envelope.Protocol.Equals(protocols.Primitive) {
			primitive, _, err := DecodeGridPrimitiveV3Request(output)
			if err != nil {
				return TargetStepV1ExecutionResult{}, fmt.Errorf("kernel returned malformed primitive request: %w", err)
			}
			if primitive.Operation == GridPrimitiveV3WASMCall && len(primitive.Arguments) == 3 {
				selected, parseErr := parsePrimitiveCID(primitive.Arguments[0])
				if parseErr != nil {
					return TargetStepV1ExecutionResult{}, fmt.Errorf("kernel selected malformed application module CID: %w", parseErr)
				}
				if applicationModule.Defined() && !applicationModule.Equals(selected) {
					return TargetStepV1ExecutionResult{}, fmt.Errorf("one kernel session selected multiple application modules")
				}
				applicationModule = selected
				applicationInvocations++
			}
			current, err = session.Host.Execute(ctx, output)
			if err != nil {
				return TargetStepV1ExecutionResult{}, fmt.Errorf("execute grid-primitive-v3 request: %w", err)
			}
			if active := session.Host.Stats().ActiveInstances; active != 0 {
				return TargetStepV1ExecutionResult{}, fmt.Errorf("primitive turn left %d live WebAssembly instances", active)
			}
			if _, err := putTargetStepV1GridMessage(ctx, session.Store, output); err != nil {
				return TargetStepV1ExecutionResult{}, err
			}
			if _, err := putTargetStepV1GridMessage(ctx, session.Store, current); err != nil {
				return TargetStepV1ExecutionResult{}, err
			}
			continue
		}
		if session.SuspensionProtocol.Defined() && envelope.Protocol.Equals(session.SuspensionProtocol) {
			status, suspended = "suspended", true
		}
		responseCID, err := putTargetStepV1GridMessage(ctx, session.Store, output)
		if err != nil {
			return TargetStepV1ExecutionResult{}, err
		}
		endingStats := session.Host.Stats()
		receipt, err := putTargetStepV1ExecutionReceipt(ctx, session.Store, protocols, TargetStepV1ExecutionReceipt{
			KernelArtifact: session.KernelArtifact, ApplicationModule: applicationModule,
			ABI: protocols.ABI, Primitive: protocols.Primitive, Engine: protocols.Engine,
			Request: requestCID, Response: responseCID, Status: status,
			KernelInvocations: kernelInvocations, ApplicationInvocations: applicationInvocations,
			DisposedInstances: endingStats.Disposals - startingStats.Disposals,
			CopiedBytes:       endingStats.CopiedBytes - startingStats.CopiedBytes,
		})
		if err != nil {
			return TargetStepV1ExecutionResult{}, err
		}
		return TargetStepV1ExecutionResult{Message: output, Receipt: receipt.CID, Suspended: suspended}, nil
	}
	return TargetStepV1ExecutionResult{}, fmt.Errorf("kernel exceeded %d message turns", session.MaxKernelInvocations)
}

func (session TargetStepV1Session) callModule(ctx context.Context, module cid.Cid, request []byte) ([]byte, error) {
	primitiveRequest, _, err := EncodeGridPrimitiveV3Request(GridPrimitiveV3Request{
		Operation: GridPrimitiveV3WASMCall,
		Arguments: [][]byte{
			[]byte(module.String()),
			[]byte(session.Host.protocols.ABI.String()),
			bytes.Clone(request),
		},
		Limits: session.Limits,
	})
	if err != nil {
		return nil, err
	}
	primitiveResponse, err := session.Host.Execute(ctx, primitiveRequest)
	if err != nil {
		return nil, err
	}
	response, err := DecodeGridPrimitiveV3Response(primitiveResponse)
	if err != nil {
		return nil, err
	}
	if !response.OK {
		return nil, fmt.Errorf("WebAssembly call failed: %s", response.Code)
	}
	if len(response.Values) != 1 {
		return nil, fmt.Errorf("WebAssembly call returned %d values", len(response.Values))
	}
	return bytes.Clone(response.Values[0]), nil
}

func putTargetStepV1GridMessage(ctx context.Context, store Store, message []byte) (cid.Cid, error) {
	if _, err := gridwire.ParseEnvelope(message); err != nil {
		return cid.Undef, err
	}
	blockCID, err := gridwire.GridCID(message)
	if err != nil {
		return cid.Undef, err
	}
	if err := store.Put(ctx, blockCID, bytes.Clone(message)); err != nil {
		return cid.Undef, err
	}
	return blockCID, nil
}

func putTargetStepV1ExecutionReceipt(
	ctx context.Context,
	store Store,
	protocols TargetStepV1Protocols,
	value TargetStepV1ExecutionReceipt,
) (TargetStepV1ExecutionReceipt, error) {
	for _, field := range []cid.Cid{
		value.KernelArtifact, value.ABI, value.Primitive, value.Engine,
		value.Request, value.Response,
	} {
		if !field.Defined() {
			return TargetStepV1ExecutionReceipt{}, fmt.Errorf("complete execution receipt identities are required")
		}
	}
	if value.Status != "complete" && value.Status != "suspended" || value.KernelInvocations == 0 {
		return TargetStepV1ExecutionReceipt{}, fmt.Errorf("execution receipt status and counters are invalid")
	}
	application, err := encodeNullableCID(value.ApplicationModule)
	if err != nil {
		return TargetStepV1ExecutionReceipt{}, err
	}
	encodedCIDs := make([][]byte, 6)
	for index, field := range []cid.Cid{
		value.KernelArtifact, value.ABI, value.Primitive, value.Engine,
		value.Request, value.Response,
	} {
		encodedCIDs[index], err = gridwire.EncodeCID(field)
		if err != nil {
			return TargetStepV1ExecutionReceipt{}, err
		}
	}
	status, err := gridwire.Encode(value.Status)
	if err != nil {
		return TargetStepV1ExecutionReceipt{}, err
	}
	counters := make([][]byte, 4)
	for index, counter := range []uint64{
		value.KernelInvocations, value.ApplicationInvocations,
		value.DisposedInstances, value.CopiedBytes,
	} {
		counters[index], err = gridwire.Encode(counter)
		if err != nil {
			return TargetStepV1ExecutionReceipt{}, err
		}
	}
	value.CID, err = putGrid(
		ctx, store, protocols.ExecutionReceipt, encodedCIDs[0], application,
		encodedCIDs[1], encodedCIDs[2], encodedCIDs[3], encodedCIDs[4],
		encodedCIDs[5], status, counters[0], counters[1], counters[2], counters[3],
	)
	return value, err
}

// LoadTargetStepV1ExecutionReceipt validates exact protocol identities,
// module artifacts, stored messages, counters, and the zero-live-instance
// lifecycle claim represented by one receipt.
func LoadTargetStepV1ExecutionReceipt(ctx context.Context, store Store, blockCID cid.Cid) (TargetStepV1ExecutionReceipt, error) {
	protocols, err := TargetStepV1ProtocolCIDs()
	if err != nil {
		return TargetStepV1ExecutionReceipt{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return TargetStepV1ExecutionReceipt{}, err
	}
	envelope, err := expectEnvelope(data, protocols.ExecutionReceipt, 12)
	if err != nil {
		return TargetStepV1ExecutionReceipt{}, err
	}
	value := TargetStepV1ExecutionReceipt{CID: blockCID}
	fields := []*cid.Cid{
		&value.KernelArtifact, &value.ABI, &value.Primitive, &value.Engine,
		&value.Request, &value.Response,
	}
	for index, destination := range fields {
		slot := index
		if index > 0 {
			slot++
		}
		*destination, err = gridwire.DecodeCID(envelope.Slots[slot])
		if err != nil {
			return TargetStepV1ExecutionReceipt{}, err
		}
	}
	value.ApplicationModule, err = decodeNullableCID(envelope.Slots[1])
	if err != nil {
		return TargetStepV1ExecutionReceipt{}, err
	}
	if err := gridwire.Canonical(envelope.Slots[7], &value.Status); err != nil {
		return TargetStepV1ExecutionReceipt{}, err
	}
	for index, destination := range []*uint64{
		&value.KernelInvocations, &value.ApplicationInvocations,
		&value.DisposedInstances, &value.CopiedBytes,
	} {
		if err := gridwire.Canonical(envelope.Slots[index+8], destination); err != nil {
			return TargetStepV1ExecutionReceipt{}, err
		}
	}
	if value.Status != "complete" && value.Status != "suspended" || value.KernelInvocations == 0 ||
		!value.ABI.Equals(protocols.ABI) || !value.Primitive.Equals(protocols.Primitive) ||
		!value.Engine.Equals(protocols.Engine) {
		return TargetStepV1ExecutionReceipt{}, fmt.Errorf("execution receipt has incompatible identities, status, or counters")
	}
	kernel, err := LoadTargetStepV1ModuleArtifact(ctx, store, value.KernelArtifact)
	if err != nil {
		return TargetStepV1ExecutionReceipt{}, fmt.Errorf("execution receipt kernel is invalid: %w", err)
	}
	if kernel.Kind != TargetStepV1Kernel {
		return TargetStepV1ExecutionReceipt{}, fmt.Errorf("execution receipt names a non-kernel artifact")
	}
	if value.ApplicationInvocations > 0 && !value.ApplicationModule.Defined() ||
		value.ApplicationInvocations == 0 && value.ApplicationModule.Defined() {
		return TargetStepV1ExecutionReceipt{}, fmt.Errorf("execution receipt application identity and count disagree")
	}
	if value.ApplicationModule.Defined() {
		module, err := readExact(ctx, store, value.ApplicationModule)
		if err != nil {
			return TargetStepV1ExecutionReceipt{}, err
		}
		if err := validateTargetStepV1Module(ctx, module, 0); err != nil {
			return TargetStepV1ExecutionReceipt{}, fmt.Errorf("execution receipt application module is invalid: %w", err)
		}
	}
	if value.DisposedInstances != value.KernelInvocations+value.ApplicationInvocations {
		return TargetStepV1ExecutionReceipt{}, fmt.Errorf("execution receipt does not dispose every module invocation")
	}
	for _, messageCID := range []cid.Cid{value.Request, value.Response} {
		message, err := readExact(ctx, store, messageCID)
		if err != nil {
			return TargetStepV1ExecutionReceipt{}, err
		}
		if _, err := gridwire.ParseEnvelope(message); err != nil {
			return TargetStepV1ExecutionReceipt{}, fmt.Errorf("execution receipt message is not canonical: %w", err)
		}
	}
	return value, nil
}

// TargetStepV1WIT returns a detached copy of the optional generated adapter.
// The adapter transports bytes only and does not define durable Grid meaning.
func TargetStepV1WIT() []byte {
	return bytes.Clone(targetStepV1WITBytes)
}

// ValidateTargetStepV1WIT rejects accidental semantic expansion of the
// optional adapter into instance-local resources or asynchronous handles.
func ValidateTargetStepV1WIT(source []byte) error {
	text := string(source)
	if !utf8.ValidString(text) || !strings.Contains(text, "run: func(request: list<u8>) -> result<list<u8>, list<u8>>") {
		return fmt.Errorf("target-step-v1 WIT does not carry exact request and result bytes")
	}
	for _, forbidden := range []string{"resource ", "future<", "stream<"} {
		if strings.Contains(strings.ToLower(text), forbidden) {
			return fmt.Errorf("target-step-v1 WIT contains forbidden semantic type %q", forbidden)
		}
	}
	return nil
}
