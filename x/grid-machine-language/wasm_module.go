package gridmachine

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ipfs/go-cid"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/gridwire"
)

const (
	wasmModuleArtifactPath = "protocols/wasm-module-artifact-v1.md"
	wasmModuleReceiptPath  = "protocols/wasm-module-build-receipt-v1.md"
	wasmServiceABIPath     = "protocols/wasm-service-abi-v1.md"
	wabtAssemblerPath      = "protocols/assembler-wabt-wat2wasm-v1.md"
	wabtVersion            = "1.0.32"
)

//go:embed testdata/wasm-conformance-v1.json
var wasmConformanceBytes []byte

type WASMModuleProtocols struct {
	Artifact    cid.Cid
	Receipt     cid.Cid
	ServiceABI  cid.Cid
	Assembler   cid.Cid
	Conformance cid.Cid
}

type WASMModuleArtifact struct {
	CID            cid.Cid
	SourceArtifact cid.Cid
	Target         cid.Cid
	ABI            cid.Cid
	Module         cid.Cid
}

type WASMModuleBuildReceipt struct {
	CID            cid.Cid
	Artifact       cid.Cid
	SourceArtifact cid.Cid
	SourceReceipt  cid.Cid
	WATSource      cid.Cid
	Assembler      cid.Cid
	Target         cid.Cid
	ABI            cid.Cid
	Module         cid.Cid
	Conformance    cid.Cid
}

type WASMModuleBuildRequest struct {
	SourceArtifact cid.Cid
	SourceReceipt  cid.Cid
}

type WASMModuleBuildResult struct {
	Artifact       cid.Cid
	Receipt        cid.Cid
	SourceArtifact cid.Cid
	SourceReceipt  cid.Cid
	WATSource      cid.Cid
	Module         cid.Cid
	Blocks         []AssemblyBlock
	Required       []cid.Cid
}

// WATAssembler is the build-time boundary between canonical WAT and module
// bytes. Target nodes receive only the resulting CAS block.
type WATAssembler interface {
	Version(context.Context) (string, error)
	Assemble(context.Context, []byte) ([]byte, error)
}

// CommandWATAssembler invokes a locally installed wat2wasm executable.
type CommandWATAssembler struct {
	Command string
}

func (assembler CommandWATAssembler) command() string {
	if assembler.Command != "" {
		return assembler.Command
	}
	return "wat2wasm"
}

func (assembler CommandWATAssembler) Version(ctx context.Context) (string, error) {
	command, err := exec.LookPath(assembler.command())
	if err != nil {
		return "", fmt.Errorf("WAT assembler requires %s", assembler.command())
	}
	output, err := exec.CommandContext(ctx, command, "--version").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("read WAT assembler version: %w: %s", err, output)
	}
	return strings.TrimSpace(string(output)), nil
}

func (assembler CommandWATAssembler) Assemble(ctx context.Context, source []byte) ([]byte, error) {
	command, err := exec.LookPath(assembler.command())
	if err != nil {
		return nil, fmt.Errorf("WAT assembler requires %s", assembler.command())
	}
	directory, err := os.MkdirTemp("", "grid-wat2wasm-")
	if err != nil {
		return nil, err
	}
	defer func() {
		if removeErr := os.RemoveAll(directory); removeErr != nil {
			// Assembly output has already been copied into memory. Report cleanup
			// failure without replacing the assembler result.
			log.Printf("remove WAT assembler directory: %v", removeErr)
		}
	}()
	input, output := filepath.Join(directory, "input.wat"), filepath.Join(directory, "output.wasm")
	if err := writeExclusiveBuildFile(input, source); err != nil {
		return nil, err
	}
	process := exec.CommandContext(ctx, command, input, "-o", output)
	if combined, runErr := process.CombinedOutput(); runErr != nil {
		return nil, fmt.Errorf("assemble WebAssembly text: %w\n%s", runErr, combined)
	}
	return os.ReadFile(output)
}

// DockerWATAssembler runs the pinned assembler image without installing WABT
// on the build host. Image identity is supplied by the caller and belongs in
// the reproducible build procedure.
type DockerWATAssembler struct {
	Docker string
	Image  string
}

func (assembler DockerWATAssembler) docker() string {
	if assembler.Docker != "" {
		return assembler.Docker
	}
	return "docker"
}

func (assembler DockerWATAssembler) Version(ctx context.Context) (string, error) {
	if assembler.Image == "" {
		return "", fmt.Errorf("WAT assembler image is required")
	}
	command, err := exec.LookPath(assembler.docker())
	if err != nil {
		return "", err
	}
	output, err := exec.CommandContext(ctx, command, "run", "--rm", "--entrypoint", "wat2wasm", assembler.Image, "--version").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("read container WAT assembler version: %w: %s", err, output)
	}
	return strings.TrimSpace(string(output)), nil
}

func (assembler DockerWATAssembler) Assemble(ctx context.Context, source []byte) ([]byte, error) {
	if assembler.Image == "" {
		return nil, fmt.Errorf("WAT assembler image is required")
	}
	command, err := exec.LookPath(assembler.docker())
	if err != nil {
		return nil, err
	}
	directory, err := os.MkdirTemp("", "grid-wat2wasm-container-")
	if err != nil {
		return nil, err
	}
	defer func() {
		if removeErr := os.RemoveAll(directory); removeErr != nil {
			// The containerized assembler result no longer depends on this staging
			// directory, but operators still need to know that cleanup failed.
			log.Printf("remove container WAT assembler directory: %v", removeErr)
		}
	}()
	if err := os.Chmod(directory, 0o755); err != nil {
		return nil, err
	}
	input := filepath.Join(directory, "input.wat")
	if err := writeExclusiveBuildFile(input, source); err != nil {
		return nil, err
	}
	arguments := []string{
		"run", "--rm", "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--mount", "type=bind,src=" + directory + ",dst=/work",
		"--entrypoint", "wat2wasm", assembler.Image, "/work/input.wat", "-o", "/work/output.wasm",
	}
	if combined, runErr := exec.CommandContext(ctx, command, arguments...).CombinedOutput(); runErr != nil {
		return nil, fmt.Errorf("assemble WebAssembly text in container: %w\n%s", runErr, combined)
	}
	return os.ReadFile(filepath.Join(directory, "output.wasm"))
}

func writeExclusiveBuildFile(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		closeErr := file.Close()
		return errors.Join(err, closeErr)
	}
	return file.Close()
}

func WASMModuleCIDs() (WASMModuleProtocols, error) {
	paths := []string{wasmModuleArtifactPath, wasmModuleReceiptPath, wasmServiceABIPath, wabtAssemblerPath}
	values := make([]cid.Cid, len(paths))
	for index, path := range paths {
		data, err := protocolFS.ReadFile(path)
		if err != nil {
			return WASMModuleProtocols{}, err
		}
		values[index], err = gridwire.RawCID(data)
		if err != nil {
			return WASMModuleProtocols{}, err
		}
	}
	conformance, err := gridwire.RawCID(wasmConformanceBytes)
	if err != nil {
		return WASMModuleProtocols{}, err
	}
	return WASMModuleProtocols{
		Artifact: values[0], Receipt: values[1], ServiceABI: values[2],
		Assembler: values[3], Conformance: conformance,
	}, nil
}

func BootstrapWASMModules(ctx context.Context, store Store) (WASMModuleProtocols, error) {
	if store == nil {
		return WASMModuleProtocols{}, fmt.Errorf("store is required")
	}
	protocols, err := WASMModuleCIDs()
	if err != nil {
		return WASMModuleProtocols{}, err
	}
	paths := []string{wasmModuleArtifactPath, wasmModuleReceiptPath, wasmServiceABIPath, wabtAssemblerPath}
	values := []cid.Cid{protocols.Artifact, protocols.Receipt, protocols.ServiceABI, protocols.Assembler}
	for index, path := range paths {
		data, err := protocolFS.ReadFile(path)
		if err != nil {
			return WASMModuleProtocols{}, err
		}
		if err := store.Put(ctx, values[index], data); err != nil {
			return WASMModuleProtocols{}, err
		}
	}
	if err := store.Put(ctx, protocols.Conformance, wasmConformanceBytes); err != nil {
		return WASMModuleProtocols{}, err
	}
	return protocols, nil
}

type wasmSourceSelection struct {
	Source cid.Cid
	Target cid.Cid
	ABI    cid.Cid
	Kind   string
}

func resolveWASMSource(ctx context.Context, store Store, artifactCID, receiptCID cid.Cid) (wasmSourceSelection, error) {
	targets, err := TargetCIDs()
	if err != nil {
		return wasmSourceSelection{}, err
	}
	protocols, err := WASMModuleCIDs()
	if err != nil {
		return wasmSourceSelection{}, err
	}
	data, err := readExact(ctx, store, artifactCID)
	if err != nil {
		return wasmSourceSelection{}, err
	}
	envelope, err := gridwire.ParseEnvelope(data)
	if err != nil {
		return wasmSourceSelection{}, err
	}
	if envelope.Protocol.Equals(targets.Protocols.Artifact) {
		artifact, err := LoadTargetArtifact(ctx, store, artifactCID)
		if err != nil {
			return wasmSourceSelection{}, err
		}
		receipt, err := LoadTargetBuildReceipt(ctx, store, receiptCID)
		if err != nil {
			return wasmSourceSelection{}, fmt.Errorf("load role source receipt: %w", err)
		}
		if !receipt.Artifact.Equals(artifact.CID) {
			return wasmSourceSelection{}, fmt.Errorf("role source receipt differs from artifact")
		}
		if !artifact.Backend.Equals(targets.WAT) || !artifact.Target.Equals(targets.WASM32) {
			return wasmSourceSelection{}, fmt.Errorf("role source is not a WAT/WASM32 artifact")
		}
		return wasmSourceSelection{Source: artifact.Source, Target: artifact.Target, ABI: targets.Step, Kind: "role"}, nil
	}
	serviceProtocols, err := ServiceTargetProtocolCIDs()
	if err != nil {
		return wasmSourceSelection{}, err
	}
	if envelope.Protocol.Equals(serviceProtocols.Artifact) {
		artifact, err := LoadServiceTargetArtifact(ctx, store, artifactCID)
		if err != nil {
			return wasmSourceSelection{}, err
		}
		receipt, err := LoadServiceTargetBuildReceipt(ctx, store, receiptCID)
		if err != nil {
			return wasmSourceSelection{}, fmt.Errorf("load service source receipt: %w", err)
		}
		if !receipt.Artifact.Equals(artifact.CID) {
			return wasmSourceSelection{}, fmt.Errorf("service source receipt differs from artifact")
		}
		if !artifact.Backend.Equals(targets.WAT) || !artifact.Target.Equals(targets.WASM32) {
			return wasmSourceSelection{}, fmt.Errorf("service source is not a WAT/WASM32 artifact")
		}
		return wasmSourceSelection{Source: artifact.Source, Target: artifact.Target, ABI: protocols.ServiceABI, Kind: "service"}, nil
	}
	return wasmSourceSelection{}, fmt.Errorf("WASM source artifact has an unsupported protocol")
}

func AssembleWASMModule(ctx context.Context, base Store, request WASMModuleBuildRequest, assembler WATAssembler) (WASMModuleBuildResult, error) {
	if base == nil || assembler == nil || !request.SourceArtifact.Defined() || !request.SourceReceipt.Defined() {
		return WASMModuleBuildResult{}, fmt.Errorf("source artifact, receipt, store, and assembler are required")
	}
	protocols, err := BootstrapWASMModules(ctx, base)
	if err != nil {
		return WASMModuleBuildResult{}, err
	}
	selection, err := resolveWASMSource(ctx, base, request.SourceArtifact, request.SourceReceipt)
	if err != nil {
		return WASMModuleBuildResult{}, err
	}
	version, err := assembler.Version(ctx)
	if err != nil {
		return WASMModuleBuildResult{}, err
	}
	if version != wabtVersion {
		return WASMModuleBuildResult{}, fmt.Errorf("wat2wasm version %q does not equal pinned version %q", version, wabtVersion)
	}
	source, err := readExact(ctx, base, selection.Source)
	if err != nil {
		return WASMModuleBuildResult{}, err
	}
	moduleBytes, err := assembler.Assemble(ctx, source)
	if err != nil {
		return WASMModuleBuildResult{}, err
	}
	// Preserve the source compiler history when it is present, then append the
	// exact WAT source and pinned assembler used for this binary module. Older
	// source artifacts without an embedded record remain valid inputs and start
	// a new chain at this assembly step.
	inputs, err := ExtractBuildInputs(source)
	if err != nil && !errors.Is(err, errBuildInputsMissing) {
		return WASMModuleBuildResult{}, err
	}
	if errors.Is(err, errBuildInputsMissing) {
		inputs = BuildInputs{}
	}
	inputs, err = appendCompileStep(inputs, []cid.Cid{selection.Source}, protocols.Assembler)
	if err != nil {
		return WASMModuleBuildResult{}, err
	}
	moduleBytes, err = embedBuildInputsWASM(moduleBytes, inputs)
	if err != nil {
		return WASMModuleBuildResult{}, err
	}
	if err := validateWASMModule(ctx, moduleBytes, selection.Kind); err != nil {
		return WASMModuleBuildResult{}, err
	}
	overlay := cas.NewOverlay(base)
	moduleCID, err := gridwire.RawCID(moduleBytes)
	if err != nil {
		return WASMModuleBuildResult{}, err
	}
	if err := overlay.Put(ctx, moduleCID, moduleBytes); err != nil {
		return WASMModuleBuildResult{}, err
	}
	artifact, err := putWASMModuleArtifact(ctx, overlay, protocols, WASMModuleArtifact{
		SourceArtifact: request.SourceArtifact, Target: selection.Target, ABI: selection.ABI, Module: moduleCID,
	})
	if err != nil {
		return WASMModuleBuildResult{}, err
	}
	receipt, err := putWASMModuleBuildReceipt(ctx, overlay, protocols, WASMModuleBuildReceipt{
		Artifact: artifact.CID, SourceArtifact: request.SourceArtifact, SourceReceipt: request.SourceReceipt,
		WATSource: selection.Source, Assembler: protocols.Assembler, Target: selection.Target,
		ABI: selection.ABI, Module: moduleCID, Conformance: protocols.Conformance,
	})
	if err != nil {
		return WASMModuleBuildResult{}, err
	}
	blocks, err := targetBlocks(ctx, overlay, moduleCID, artifact.CID, receipt.CID)
	if err != nil {
		return WASMModuleBuildResult{}, err
	}
	required := uniqueSortedCIDs([]cid.Cid{
		request.SourceArtifact, request.SourceReceipt, selection.Source, selection.Target, selection.ABI,
		protocols.Artifact, protocols.Receipt, protocols.Assembler, protocols.Conformance,
	})
	return WASMModuleBuildResult{
		Artifact: artifact.CID, Receipt: receipt.CID, SourceArtifact: request.SourceArtifact,
		SourceReceipt: request.SourceReceipt, WATSource: selection.Source, Module: moduleCID,
		Blocks: blocks, Required: required,
	}, nil
}

func putWASMModuleArtifact(ctx context.Context, store Store, protocols WASMModuleProtocols, value WASMModuleArtifact) (WASMModuleArtifact, error) {
	fields := []cid.Cid{value.SourceArtifact, value.Target, value.ABI, value.Module}
	for _, field := range fields {
		if !field.Defined() {
			return WASMModuleArtifact{}, fmt.Errorf("complete WebAssembly module artifact is required")
		}
	}
	var err error
	value.CID, err = putGrid(ctx, store, protocols.Artifact, encodeDefinedCIDSlots(fields)...)
	return value, err
}

func LoadWASMModuleArtifact(ctx context.Context, store Store, blockCID cid.Cid) (WASMModuleArtifact, error) {
	protocols, err := WASMModuleCIDs()
	if err != nil {
		return WASMModuleArtifact{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return WASMModuleArtifact{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Artifact, 4)
	if err != nil {
		return WASMModuleArtifact{}, err
	}
	value := WASMModuleArtifact{CID: blockCID}
	fields := []*cid.Cid{&value.SourceArtifact, &value.Target, &value.ABI, &value.Module}
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return WASMModuleArtifact{}, err
		}
	}
	targets, err := TargetCIDs()
	if err != nil {
		return WASMModuleArtifact{}, err
	}
	if !value.Target.Equals(targets.WASM32) {
		return WASMModuleArtifact{}, fmt.Errorf("WebAssembly module selects another target")
	}
	kind := ""
	if value.ABI.Equals(targets.Step) {
		source, err := LoadTargetArtifact(ctx, store, value.SourceArtifact)
		if err != nil {
			return WASMModuleArtifact{}, err
		}
		if !source.Backend.Equals(targets.WAT) || !source.Target.Equals(value.Target) {
			return WASMModuleArtifact{}, fmt.Errorf("WebAssembly role module wraps another source backend or target")
		}
		kind = "role"
	} else if value.ABI.Equals(protocols.ServiceABI) {
		source, err := LoadServiceTargetArtifact(ctx, store, value.SourceArtifact)
		if err != nil {
			return WASMModuleArtifact{}, err
		}
		if !source.Backend.Equals(targets.WAT) || !source.Target.Equals(value.Target) {
			return WASMModuleArtifact{}, fmt.Errorf("WebAssembly service module wraps another source backend or target")
		}
		kind = "service"
	} else {
		return WASMModuleArtifact{}, fmt.Errorf("WebAssembly module selects an unsupported ABI")
	}
	module, err := readExact(ctx, store, value.Module)
	if err != nil {
		return WASMModuleArtifact{}, err
	}
	if err := validateWASMModule(ctx, module, kind); err != nil {
		return WASMModuleArtifact{}, err
	}
	return value, nil
}

func putWASMModuleBuildReceipt(ctx context.Context, store Store, protocols WASMModuleProtocols, value WASMModuleBuildReceipt) (WASMModuleBuildReceipt, error) {
	fields := []cid.Cid{
		value.Artifact, value.SourceArtifact, value.SourceReceipt, value.WATSource, value.Assembler,
		value.Target, value.ABI, value.Module, value.Conformance,
	}
	for _, field := range fields {
		if !field.Defined() {
			return WASMModuleBuildReceipt{}, fmt.Errorf("complete WebAssembly module receipt is required")
		}
	}
	var err error
	value.CID, err = putGrid(ctx, store, protocols.Receipt, encodeDefinedCIDSlots(fields)...)
	return value, err
}

func LoadWASMModuleBuildReceipt(ctx context.Context, store Store, blockCID cid.Cid) (WASMModuleBuildReceipt, error) {
	protocols, err := WASMModuleCIDs()
	if err != nil {
		return WASMModuleBuildReceipt{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return WASMModuleBuildReceipt{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Receipt, 9)
	if err != nil {
		return WASMModuleBuildReceipt{}, err
	}
	value := WASMModuleBuildReceipt{CID: blockCID}
	fields := []*cid.Cid{
		&value.Artifact, &value.SourceArtifact, &value.SourceReceipt, &value.WATSource, &value.Assembler,
		&value.Target, &value.ABI, &value.Module, &value.Conformance,
	}
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return WASMModuleBuildReceipt{}, err
		}
	}
	artifact, err := LoadWASMModuleArtifact(ctx, store, value.Artifact)
	if err != nil {
		return WASMModuleBuildReceipt{}, err
	}
	selection, err := resolveWASMSource(ctx, store, value.SourceArtifact, value.SourceReceipt)
	if err != nil {
		return WASMModuleBuildReceipt{}, err
	}
	if !value.SourceArtifact.Equals(artifact.SourceArtifact) || !value.WATSource.Equals(selection.Source) ||
		!value.Target.Equals(artifact.Target) || !value.Target.Equals(selection.Target) ||
		!value.ABI.Equals(artifact.ABI) || !value.ABI.Equals(selection.ABI) || !value.Module.Equals(artifact.Module) ||
		!value.Assembler.Equals(protocols.Assembler) || !value.Conformance.Equals(protocols.Conformance) {
		return WASMModuleBuildReceipt{}, fmt.Errorf("WebAssembly build receipt differs from artifact or source")
	}
	return value, nil
}

func (result WASMModuleBuildResult) Materialize(ctx context.Context, destination Store) error {
	if destination == nil {
		return fmt.Errorf("destination store is required")
	}
	if !result.Artifact.Defined() || !result.Receipt.Defined() || !result.Module.Defined() {
		return fmt.Errorf("WebAssembly build roots are required")
	}
	blocks := append([]AssemblyBlock(nil), result.Blocks...)
	sort.Slice(blocks, func(left, right int) bool {
		return bytes.Compare(blocks[left].CID.Bytes(), blocks[right].CID.Bytes()) < 0
	})
	for index, block := range blocks {
		if index > 0 && bytes.Compare(blocks[index-1].CID.Bytes(), block.CID.Bytes()) >= 0 {
			return fmt.Errorf("WebAssembly generated blocks are not unique")
		}
		recomputed, err := block.CID.Prefix().Sum(block.Data)
		if err != nil || !recomputed.Equals(block.CID) {
			return fmt.Errorf("WebAssembly block %s differs from its CID", block.CID)
		}
	}
	overlay := cas.NewOverlay(destination)
	for _, block := range blocks {
		if err := overlay.Put(ctx, block.CID, block.Data); err != nil {
			return err
		}
	}
	receipt, err := LoadWASMModuleBuildReceipt(ctx, overlay, result.Receipt)
	if err != nil {
		return err
	}
	if !receipt.Artifact.Equals(result.Artifact) || !receipt.Module.Equals(result.Module) {
		return fmt.Errorf("WebAssembly result roots differ from receipt")
	}
	for _, block := range blocks {
		if err := destination.Put(ctx, block.CID, block.Data); err != nil {
			return err
		}
	}
	return nil
}

func validateWASMModule(ctx context.Context, moduleBytes []byte, kind string) error {
	runtime := wazero.NewRuntime(ctx)
	// Validation creates three nested wazero resources. Each cleanup is
	// observable, while validation errors still remain the function's primary
	// result because closing an in-memory verifier cannot repair the module.
	defer func() {
		if err := runtime.Close(ctx); err != nil {
			log.Printf("close WebAssembly validation runtime: %v", err)
		}
	}()
	compiled, err := runtime.CompileModule(ctx, moduleBytes)
	if err != nil {
		return fmt.Errorf("validate WebAssembly module: %w", err)
	}
	defer func() {
		if err := compiled.Close(ctx); err != nil {
			log.Printf("close compiled WebAssembly validation module: %v", err)
		}
	}()
	instance, err := runtime.InstantiateModule(ctx, compiled, wazero.NewModuleConfig())
	if err != nil {
		return fmt.Errorf("instantiate WebAssembly module without host imports: %w", err)
	}
	defer func() {
		if err := instance.Close(ctx); err != nil {
			log.Printf("close WebAssembly validation instance: %v", err)
		}
	}()
	if len(compiled.ImportedFunctions()) != 0 || len(compiled.ImportedMemories()) != 0 {
		return fmt.Errorf("WebAssembly module imports host functions or memory")
	}
	functions := compiled.ExportedFunctions()
	memories := compiled.ExportedMemories()
	switch kind {
	case "role":
		want := map[string]struct {
			params  []api.ValueType
			results []api.ValueType
		}{
			"grid_request_pointer":  {results: []api.ValueType{api.ValueTypeI32}},
			"grid_response_pointer": {results: []api.ValueType{api.ValueTypeI32}},
			"grid_wire_capacity":    {results: []api.ValueType{api.ValueTypeI32}},
			"grid_run_request":      {params: []api.ValueType{api.ValueTypeI32}, results: []api.ValueType{api.ValueTypeI32}},
		}
		if len(functions) != len(want) || len(memories) != 1 || memories["memory"] == nil {
			return fmt.Errorf("role WebAssembly exports do not match target-step-v0")
		}
		memory := memories["memory"]
		maximum, hasMaximum := memory.Max()
		if memory.Min() != 4 || !hasMaximum || maximum != 4 {
			return fmt.Errorf("role WebAssembly memory is not fixed at four pages")
		}
		for name, signature := range want {
			definition, found := functions[name]
			if !found || !equalValueTypes(definition.ParamTypes(), signature.params) || !equalValueTypes(definition.ResultTypes(), signature.results) {
				return fmt.Errorf("role WebAssembly export %s has another signature", name)
			}
		}
	case "service":
		definition, found := functions["grid_service"]
		if len(functions) != 1 || !found || len(memories) != 0 ||
			!equalValueTypes(definition.ParamTypes(), []api.ValueType{api.ValueTypeI32, api.ValueTypeI32}) ||
			!equalValueTypes(definition.ResultTypes(), []api.ValueType{api.ValueTypeI64}) {
			return fmt.Errorf("service WebAssembly exports do not match wasm-service-abi-v1")
		}
	default:
		return fmt.Errorf("unknown WebAssembly module kind %q", kind)
	}
	return nil
}

func equalValueTypes(left, right []api.ValueType) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func implementationProtocol(ctx context.Context, store Store, blockCID cid.Cid) (cid.Cid, error) {
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return cid.Undef, err
	}
	envelope, err := gridwire.ParseEnvelope(data)
	if err != nil {
		return cid.Undef, err
	}
	return envelope.Protocol, nil
}

// ResolveRoleTargetArtifact unwraps a deployable WebAssembly artifact when
// necessary and returns the source-level role artifact that defines program,
// ISA, role, and accepted program counters.
func ResolveRoleTargetArtifact(ctx context.Context, store Store, implementation cid.Cid) (TargetArtifact, error) {
	protocol, err := implementationProtocol(ctx, store, implementation)
	if err != nil {
		return TargetArtifact{}, err
	}
	targets, err := TargetCIDs()
	if err != nil {
		return TargetArtifact{}, err
	}
	if protocol.Equals(targets.Protocols.Artifact) {
		return LoadTargetArtifact(ctx, store, implementation)
	}
	wasmProtocols, err := WASMModuleCIDs()
	if err != nil {
		return TargetArtifact{}, err
	}
	if !protocol.Equals(wasmProtocols.Artifact) {
		return TargetArtifact{}, fmt.Errorf("implementation is not a role target artifact")
	}
	module, err := LoadWASMModuleArtifact(ctx, store, implementation)
	if err != nil {
		return TargetArtifact{}, err
	}
	if !module.ABI.Equals(targets.Step) {
		return TargetArtifact{}, fmt.Errorf("WebAssembly implementation does not use the role ABI")
	}
	return LoadTargetArtifact(ctx, store, module.SourceArtifact)
}

// ResolveServiceTargetArtifact unwraps a deployable WebAssembly artifact when
// necessary and returns the source-level service artifact.
func ResolveServiceTargetArtifact(ctx context.Context, store Store, implementation cid.Cid) (ServiceTargetArtifact, error) {
	protocol, err := implementationProtocol(ctx, store, implementation)
	if err != nil {
		return ServiceTargetArtifact{}, err
	}
	serviceProtocols, err := ServiceTargetProtocolCIDs()
	if err != nil {
		return ServiceTargetArtifact{}, err
	}
	if protocol.Equals(serviceProtocols.Artifact) {
		return LoadServiceTargetArtifact(ctx, store, implementation)
	}
	wasmProtocols, err := WASMModuleCIDs()
	if err != nil {
		return ServiceTargetArtifact{}, err
	}
	if !protocol.Equals(wasmProtocols.Artifact) {
		return ServiceTargetArtifact{}, fmt.Errorf("implementation is not a service target artifact")
	}
	module, err := LoadWASMModuleArtifact(ctx, store, implementation)
	if err != nil {
		return ServiceTargetArtifact{}, err
	}
	if !module.ABI.Equals(wasmProtocols.ServiceABI) {
		return ServiceTargetArtifact{}, fmt.Errorf("WebAssembly implementation does not use the service ABI")
	}
	return LoadServiceTargetArtifact(ctx, store, module.SourceArtifact)
}

func resolveWASMModuleForABI(ctx context.Context, store Store, implementation, abi cid.Cid) (*WASMModuleArtifact, error) {
	protocol, err := implementationProtocol(ctx, store, implementation)
	if err != nil {
		return nil, err
	}
	wasmProtocols, err := WASMModuleCIDs()
	if err != nil {
		return nil, err
	}
	if !protocol.Equals(wasmProtocols.Artifact) {
		return nil, nil
	}
	module, err := LoadWASMModuleArtifact(ctx, store, implementation)
	if err != nil {
		return nil, err
	}
	if !module.ABI.Equals(abi) {
		return nil, fmt.Errorf("WebAssembly implementation selects another ABI")
	}
	return &module, nil
}
