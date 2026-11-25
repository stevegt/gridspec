package gridmachine

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/gridwire"
)

// AssembleWithProgram executes an exact Grid program as the assembler. The
// host supplies source bytes and validates the returned data structure; it does
// not parse the source or construct any program-image block.
func AssembleWithProgram(ctx context.Context, store Store, assembler cid.Cid, source []byte, fuel uint64) (AssemblyResult, error) {
	if store == nil || !assembler.Defined() {
		return AssemblyResult{}, machineError(ErrorInvalidProgram, assembler, "store and assembler descriptor are required")
	}
	if len(source) > maxSourceBytes {
		return AssemblyResult{}, assemblyError("source-too-large", 1, 1, "source exceeds %d bytes", maxSourceBytes)
	}
	if !utf8.Valid(source) {
		return AssemblyResult{}, assemblyError("invalid-encoding", 1, 1, "source must be UTF-8")
	}
	overlay := cas.NewOverlay(store)
	run, err := Run(ctx, overlay, RunRequest{
		Descriptor: assembler,
		Initial: State{Data: map[string]Value{
			"source": Bytes(source),
		}},
		Fuel: fuel, MaxSteps: maxProgramEvents,
	})
	if err != nil {
		return AssemblyResult{}, err
	}
	switch run.Outcome.Kind {
	case OutcomeHalt:
	case OutcomeTrap:
		code, message := decodeDiagnostic(ctx, overlay, run.Outcome.Diagnostic)
		return AssemblyResult{}, assemblyError(code, 1, 1, "%s", message)
	case OutcomeExhausted:
		return AssemblyResult{}, machineError(ErrorInvalidBudget, run.Outcome.Budget, "assembler exhausted its fuel or step limit")
	case OutcomeAwait:
		return AssemblyResult{}, machineError(ErrorInvalidProgram, assembler, "assembler requested an external effect")
	default:
		return AssemblyResult{}, machineError(ErrorInvalidProgram, assembler, "assembler returned outcome %q", run.Outcome.Kind)
	}
	if len(run.State.Stack) == 0 {
		return AssemblyResult{}, machineError(ErrorInvalidProgram, assembler, "assembler returned no result value")
	}
	result, err := decodeAssemblyResultValue(run.State.Stack[len(run.State.Stack)-1])
	if err != nil {
		return AssemblyResult{}, machineError(ErrorInvalidProgram, assembler, "assembler result: %v", err)
	}
	if err := validateAssemblyResultClosure(ctx, store, result); err != nil {
		return AssemblyResult{}, machineError(ErrorInvalidProgram, assembler, "assembler result: %v", err)
	}
	// The host knows the exact source bytes supplied to the content-addressed
	// assembler program. Record those two identities on the detached result so
	// CARv2 packaging can embed them without changing the program image itself.
	sourceCID, err := gridwire.RawCID(source)
	if err != nil {
		return AssemblyResult{}, err
	}
	result.BuildInputs, err = appendCompileStep(BuildInputs{}, []cid.Cid{sourceCID}, assembler)
	if err != nil {
		return AssemblyResult{}, err
	}
	return result, nil
}

func assemblyResultValue(result AssemblyResult) Value {
	events := make([]Value, len(result.Image.Events))
	for index, event := range result.Image.Events {
		events[index] = Link(event)
	}
	image := List(
		Link(result.Image.Descriptor), Link(result.Image.Head), Link(result.Image.Entry),
		Link(result.Image.Control), List(events...),
	)
	blocks := make([]Value, len(result.Blocks))
	for index, block := range result.Blocks {
		blocks[index] = List(Link(block.CID), Bytes(block.Data))
	}
	required := make([]Value, len(result.Required))
	for index, blockCID := range result.Required {
		required[index] = Link(blockCID)
	}
	return List(image, List(blocks...), List(required...))
}

func decodeAssemblyResultValue(value Value) (AssemblyResult, error) {
	if value.Kind != ValueList || len(value.List) != 3 {
		return AssemblyResult{}, fmt.Errorf("result must be [image, blocks, required]")
	}
	imageValue, blocksValue, requiredValue := value.List[0], value.List[1], value.List[2]
	if imageValue.Kind != ValueList || len(imageValue.List) != 5 || blocksValue.Kind != ValueList || requiredValue.Kind != ValueList {
		return AssemblyResult{}, fmt.Errorf("result sections are malformed")
	}
	for index := 0; index < 4; index++ {
		if imageValue.List[index].Kind != ValueCID {
			return AssemblyResult{}, fmt.Errorf("image CID %d is malformed", index)
		}
	}
	eventValues := imageValue.List[4]
	if eventValues.Kind != ValueList {
		return AssemblyResult{}, fmt.Errorf("image events are malformed")
	}
	result := AssemblyResult{Image: Image{
		Descriptor: imageValue.List[0].CID,
		Head:       imageValue.List[1].CID,
		Entry:      imageValue.List[2].CID,
		Control:    imageValue.List[3].CID,
		Events:     make([]cid.Cid, len(eventValues.List)),
	}}
	for index, event := range eventValues.List {
		if event.Kind != ValueCID {
			return AssemblyResult{}, fmt.Errorf("event %d is not a CID", index)
		}
		result.Image.Events[index] = event.CID
	}
	result.Blocks = make([]AssemblyBlock, len(blocksValue.List))
	for index, block := range blocksValue.List {
		if block.Kind != ValueList || len(block.List) != 2 || block.List[0].Kind != ValueCID || block.List[1].Kind != ValueBytes {
			return AssemblyResult{}, fmt.Errorf("generated block %d is malformed", index)
		}
		result.Blocks[index] = AssemblyBlock{CID: block.List[0].CID, Data: append([]byte(nil), block.List[1].Bytes...)}
	}
	result.Required = make([]cid.Cid, len(requiredValue.List))
	for index, required := range requiredValue.List {
		if required.Kind != ValueCID {
			return AssemblyResult{}, fmt.Errorf("required value %d is not a CID", index)
		}
		result.Required[index] = required.CID
	}
	return result, nil
}

func decodeDiagnostic(ctx context.Context, store Store, diagnostic cid.Cid) (string, string) {
	data, err := readExact(ctx, store, diagnostic)
	if err != nil {
		return "assembler-trap", err.Error()
	}
	envelope, err := gridwire.ParseEnvelope(data)
	if err != nil || len(envelope.Slots) != 4 {
		return "assembler-trap", "assembler trapped"
	}
	var kind, code, message string
	if gridwire.Decode(envelope.Slots[0], &kind) != nil || kind != "diagnostic" ||
		gridwire.Decode(envelope.Slots[2], &code) != nil || gridwire.Decode(envelope.Slots[3], &message) != nil {
		return "assembler-trap", "assembler trapped"
	}
	if code == "" {
		code = "assembler-trap"
	}
	return code, message
}
