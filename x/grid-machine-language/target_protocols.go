package gridmachine

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

var targetProtocolPaths = []string{
	"protocols/target-artifact-v0.md",
	"protocols/target-source-map-v0.md",
	"protocols/target-build-receipt-v0.md",
}

const (
	targetCompilerPath   = "protocols/role-aot-compiler-v0.md"
	targetCompilerV1Path = "protocols/role-aot-compiler-v1.md"
	targetCompilerV2Path = "protocols/role-aot-compiler-v2.md"
	browserBackendPath   = "protocols/backend-browser-js-v0.md"
	cBackendPath         = "protocols/backend-freestanding-c-v0.md"
	goBackendPath        = "protocols/backend-go-v0.md"
	rustBackendPath      = "protocols/backend-rust-v0.md"
	watBackendPath       = "protocols/backend-webassembly-text-v0.md"
	browserTargetPath    = "protocols/target-browser-es2022-v0.md"
	nativeTargetPath     = "protocols/target-native-c11-v0.md"
	wasmTargetPath       = "protocols/target-wasm32-v0.md"
	avrTargetPath        = "protocols/target-avr-atmega328p-v0.md"
	goTargetPath         = "protocols/target-go-source-v0.md"
	rustTargetPath       = "protocols/target-native-rust-v0.md"
	targetStepPath       = "protocols/target-step-v0.md"
)

//go:embed testdata/conformance-v2.json
var targetConformanceBytes []byte

func targetDocumentCID(path string) (cid.Cid, []byte, error) {
	data, err := protocolFS.ReadFile(path)
	if err != nil {
		return cid.Undef, nil, err
	}
	value, err := gridwire.RawCID(data)
	return value, data, err
}

// TargetCIDs derives the exact target-compiler identities without writing to
// a store.
func TargetCIDs() (TargetBuiltins, error) {
	protocolValues := make([]cid.Cid, len(targetProtocolPaths))
	for index, path := range targetProtocolPaths {
		value, _, err := targetDocumentCID(path)
		if err != nil {
			return TargetBuiltins{}, err
		}
		protocolValues[index] = value
	}
	paths := []string{
		targetCompilerPath, browserBackendPath, cBackendPath, goBackendPath,
		browserTargetPath, nativeTargetPath, wasmTargetPath, avrTargetPath, goTargetPath, targetStepPath,
		targetCompilerV1Path, rustBackendPath, rustTargetPath, targetCompilerV2Path, watBackendPath,
	}
	values := make([]cid.Cid, len(paths))
	for index, path := range paths {
		value, _, err := targetDocumentCID(path)
		if err != nil {
			return TargetBuiltins{}, err
		}
		values[index] = value
	}
	conformance, err := gridwire.RawCID(targetConformanceBytes)
	if err != nil {
		return TargetBuiltins{}, err
	}
	return TargetBuiltins{
		Protocols: TargetProtocols{Artifact: protocolValues[0], SourceMap: protocolValues[1], Receipt: protocolValues[2]},
		Compiler:  values[0], CompilerV1: values[10], CompilerV2: values[13],
		BrowserJS: values[1], FreestandingC: values[2], GoSource: values[3], RustSource: values[11],
		WAT:           values[14],
		BrowserES2022: values[4], NativeC11: values[5], WASM32: values[6], AVR: values[7], GoPortable: values[8],
		NativeRust: values[12], Step: values[9], Conformance: conformance,
	}, nil
}

// BootstrapTargets materializes the exact compiler, target, protocol, and
// conformance documents used by target builds.
func BootstrapTargets(ctx context.Context, store Store) (TargetBuiltins, error) {
	if store == nil {
		return TargetBuiltins{}, fmt.Errorf("store is required")
	}
	builtins, err := TargetCIDs()
	if err != nil {
		return TargetBuiltins{}, err
	}
	paths := append(append([]string{}, targetProtocolPaths...),
		targetCompilerPath, browserBackendPath, cBackendPath, goBackendPath,
		browserTargetPath, nativeTargetPath, wasmTargetPath, avrTargetPath, goTargetPath, targetStepPath,
		targetCompilerV1Path, rustBackendPath, rustTargetPath, targetCompilerV2Path, watBackendPath,
	)
	for _, path := range paths {
		value, data, err := targetDocumentCID(path)
		if err != nil {
			return TargetBuiltins{}, err
		}
		if err := store.Put(ctx, value, data); err != nil {
			return TargetBuiltins{}, fmt.Errorf("store %s: %w", path, err)
		}
	}
	if err := store.Put(ctx, builtins.Conformance, targetConformanceBytes); err != nil {
		return TargetBuiltins{}, fmt.Errorf("store conformance vectors: %w", err)
	}
	return builtins, nil
}

func targetProtocolCIDs(values TargetProtocols) []cid.Cid {
	return []cid.Cid{values.Artifact, values.SourceMap, values.Receipt}
}
