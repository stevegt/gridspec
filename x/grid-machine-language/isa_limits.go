package gridmachine

import (
	"context"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

// PutExecutionLimits stores one fully explicit local execution-limit tuple.
func PutExecutionLimits(ctx context.Context, store Store, limits ISALimits) (ExecutionLimits, error) {
	if store == nil || !validISALimits(limits) {
		return ExecutionLimits{}, fmt.Errorf("store and positive execution limits are required")
	}
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return ExecutionLimits{}, err
	}
	if err := materializeISAProtocols(ctx, store, protocols); err != nil {
		return ExecutionLimits{}, err
	}
	values := []uint64{
		limits.MaxOpcodeFuel, limits.MaxOpcodeSteps, limits.MaxSegmentSteps,
		limits.MaxInputBytes, limits.MaxStateBytes, limits.MaxOutputBytes,
	}
	slots := make([][]byte, len(values))
	for index, value := range values {
		slots[index], err = gridwire.Encode(value)
		if err != nil {
			return ExecutionLimits{}, err
		}
	}
	blockCID, err := putGrid(ctx, store, protocols.Limits, slots...)
	if err != nil {
		return ExecutionLimits{}, err
	}
	return ExecutionLimits{CID: blockCID, ISALimits: limits}, nil
}

// LoadExecutionLimits verifies and decodes one execution-limit object.
func LoadExecutionLimits(ctx context.Context, store Store, blockCID cid.Cid) (ExecutionLimits, error) {
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return ExecutionLimits{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return ExecutionLimits{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Limits, 6)
	if err != nil {
		return ExecutionLimits{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	result := ExecutionLimits{CID: blockCID}
	values := []*uint64{
		&result.MaxOpcodeFuel, &result.MaxOpcodeSteps, &result.MaxSegmentSteps,
		&result.MaxInputBytes, &result.MaxStateBytes, &result.MaxOutputBytes,
	}
	for index, value := range values {
		if err := gridwire.Decode(envelope.Slots[index], value); err != nil {
			return ExecutionLimits{}, machineError(ErrorUnsupportedObject, blockCID, "invalid execution limit: %v", err)
		}
	}
	if !validISALimits(result.ISALimits) {
		return ExecutionLimits{}, machineError(ErrorUnsupportedObject, blockCID, "execution limits must be positive")
	}
	return result, nil
}

func validISALimits(limits ISALimits) bool {
	return limits.MaxOpcodeFuel > 0 && limits.MaxOpcodeSteps > 0 && limits.MaxSegmentSteps > 0 &&
		limits.MaxInputBytes > 0 && limits.MaxStateBytes > 0 && limits.MaxOutputBytes > 0
}
