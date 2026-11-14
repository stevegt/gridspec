package gridmachine

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

const (
	targetStepV1Path                 = "protocols/target-step-v1.md"
	gridPrimitiveV3Path              = "protocols/grid-primitive-v3.md"
	targetStepV1SourceMapPath        = "protocols/target-step-v1-source-map.md"
	targetStepV1ArtifactPath         = "protocols/target-step-v1-module-artifact.md"
	targetStepV1BuildReceiptPath     = "protocols/target-step-v1-build-receipt.md"
	targetStepV1ExecutionReceiptPath = "protocols/target-step-v1-execution-receipt.md"
	targetStepV1CompilerPath         = "protocols/target-step-v1-compiler.md"
	targetStepV1EnginePath           = "protocols/engine-wazero-v1.md"
)

//go:embed generated/target-step-v1.wit
var targetStepV1WITBytes []byte

//go:embed libgrid/kernel-wasm-v1.gridasm
var targetStepV1KernelSource []byte

//go:embed testdata/wasm-message-conformance-v1.json
var targetStepV1ConformanceBytes []byte

// TargetStepV1ProtocolCIDs derives all Grid-native message identities without
// writing to a store. Changing any document or vector changes its exact CID.
func TargetStepV1ProtocolCIDs() (TargetStepV1Protocols, error) {
	paths := []string{
		targetStepV1Path, gridPrimitiveV3Path, targetStepV1SourceMapPath,
		targetStepV1ArtifactPath, targetStepV1BuildReceiptPath,
		targetStepV1ExecutionReceiptPath, targetStepV1CompilerPath,
		targetStepV1EnginePath,
	}
	values := make([]cid.Cid, len(paths))
	for index, path := range paths {
		data, err := protocolFS.ReadFile(path)
		if err != nil {
			return TargetStepV1Protocols{}, err
		}
		values[index], err = gridwire.RawCID(data)
		if err != nil {
			return TargetStepV1Protocols{}, err
		}
	}
	wit, err := gridwire.RawCID(targetStepV1WITBytes)
	if err != nil {
		return TargetStepV1Protocols{}, err
	}
	conformance, err := gridwire.RawCID(targetStepV1ConformanceBytes)
	if err != nil {
		return TargetStepV1Protocols{}, err
	}
	return TargetStepV1Protocols{
		ABI: values[0], Primitive: values[1], SourceMap: values[2],
		Artifact: values[3], BuildReceipt: values[4], ExecutionReceipt: values[5],
		Compiler: values[6], Engine: values[7], WIT: wit, Conformance: conformance,
	}, nil
}

// BootstrapTargetStepV1Protocols publishes every document, the WIT adapter,
// and conformance vector before a build or execution receipt can refer to it.
func BootstrapTargetStepV1Protocols(ctx context.Context, store Store) (TargetStepV1Protocols, error) {
	if store == nil {
		return TargetStepV1Protocols{}, fmt.Errorf("store is required")
	}
	protocols, err := TargetStepV1ProtocolCIDs()
	if err != nil {
		return TargetStepV1Protocols{}, err
	}
	paths := []string{
		targetStepV1Path, gridPrimitiveV3Path, targetStepV1SourceMapPath,
		targetStepV1ArtifactPath, targetStepV1BuildReceiptPath,
		targetStepV1ExecutionReceiptPath, targetStepV1CompilerPath,
		targetStepV1EnginePath,
	}
	values := []cid.Cid{
		protocols.ABI, protocols.Primitive, protocols.SourceMap,
		protocols.Artifact, protocols.BuildReceipt, protocols.ExecutionReceipt,
		protocols.Compiler, protocols.Engine,
	}
	for index, path := range paths {
		data, readErr := protocolFS.ReadFile(path)
		if readErr != nil {
			return TargetStepV1Protocols{}, readErr
		}
		if putErr := store.Put(ctx, values[index], data); putErr != nil {
			return TargetStepV1Protocols{}, fmt.Errorf("store %s: %w", path, putErr)
		}
	}
	for blockCID, data := range map[cid.Cid][]byte{
		protocols.WIT:         targetStepV1WITBytes,
		protocols.Conformance: targetStepV1ConformanceBytes,
	} {
		if err := store.Put(ctx, blockCID, data); err != nil {
			return TargetStepV1Protocols{}, err
		}
	}
	return protocols, nil
}
