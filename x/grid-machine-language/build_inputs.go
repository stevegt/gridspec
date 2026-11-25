package gridmachine

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"

	"github.com/fxamacker/cbor/v2"
	"github.com/ipfs/go-cid"
	car "github.com/ipld/go-car/v2"

	"github.com/promisegrid/gridspec/gridwire"
)

const (
	buildInputsPath        = "protocols/build-inputs-v1.md"
	buildInputsMarker      = "grid.build-inputs.v1:"
	buildInputsWASMSection = "grid.build-inputs"
)

var (
	buildInputsTrailerMagic = []byte{0x00, 'g', 'r', 'i', 'd', '.', 'b', 'u', 'i', 'l', 'd', '-', 'i', 'n', 'p', 'u', 't', 's', '.', 'v', '1', 0x00}
	errBuildInputsMissing   = errors.New("build inputs are not embedded")
)

// CompileStep names the exact direct sources and compiler used by one
// compilation stage. Sources are a set and therefore use complete-CID byte
// order rather than caller order.
type CompileStep struct {
	Sources  []cid.Cid
	Compiler cid.Cid
}

// BuildInputs is the ordered compiler history embedded in an output. Steps
// run from the earliest known compilation to the stage that produced the
// containing artifact.
type BuildInputs struct {
	Steps []CompileStep
}

// EncodeBuildInputs returns the canonical Grid-CBOR build-input record. It
// rejects an empty or noncanonical history instead of silently changing the
// caller's claimed compiler chain.
func EncodeBuildInputs(inputs BuildInputs) ([]byte, error) {
	if err := validateBuildInputs(inputs); err != nil {
		return nil, err
	}
	protocol, err := buildInputsProtocolCID()
	if err != nil {
		return nil, err
	}
	steps := make([]cbor.RawMessage, len(inputs.Steps))
	for stepIndex, step := range inputs.Steps {
		sources := make([]cbor.RawMessage, len(step.Sources))
		for sourceIndex, source := range step.Sources {
			encoded, encodeErr := gridwire.EncodeCID(source)
			if encodeErr != nil {
				return nil, encodeErr
			}
			sources[sourceIndex] = encoded
		}
		encodedSources, err := gridwire.Encode(sources)
		if err != nil {
			return nil, err
		}
		compiler, err := gridwire.EncodeCID(step.Compiler)
		if err != nil {
			return nil, err
		}
		steps[stepIndex], err = gridwire.Encode([]cbor.RawMessage{encodedSources, compiler})
		if err != nil {
			return nil, err
		}
	}
	encodedSteps, err := gridwire.Encode(steps)
	if err != nil {
		return nil, err
	}
	return gridwire.BuildEnvelope(protocol, encodedSteps)
}

// ExtractBuildInputs reads a build-input record from the supplied artifact
// bytes. It deliberately has no Store or receipt parameter: extraction checks
// the embedded record's structure but never fetches the named blocks.
func ExtractBuildInputs(artifact []byte) (BuildInputs, error) {
	if len(artifact) == 0 {
		return BuildInputs{}, errBuildInputsMissing
	}
	if bytes.HasPrefix(artifact, []byte{0x00, 'a', 's', 'm'}) {
		return extractBuildInputsWASM(artifact)
	}
	if bytes.HasPrefix(artifact, car.Pragma) {
		return extractBuildInputsCAR(artifact)
	}
	if bytes.HasSuffix(artifact, buildInputsTrailerMagic) {
		return extractBuildInputsTrailer(artifact)
	}
	if inputs, err := decodeBuildInputs(artifact); err == nil {
		return inputs, nil
	}
	return extractBuildInputsText(artifact)
}

func buildInputsProtocolCID() (cid.Cid, error) {
	document, err := protocolFS.ReadFile(buildInputsPath)
	if err != nil {
		return cid.Undef, err
	}
	return gridwire.RawCID(document)
}

// validateBuildInputs enforces the representation invariants without sorting
// or otherwise repairing a caller's provenance claim. This makes a malformed
// or ambiguously ordered record fail before it can be embedded.
func validateBuildInputs(inputs BuildInputs) error {
	if len(inputs.Steps) == 0 {
		return fmt.Errorf("build inputs require at least one compile step")
	}
	for stepIndex, step := range inputs.Steps {
		if !step.Compiler.Defined() || len(step.Sources) == 0 {
			return fmt.Errorf("compile step %d requires sources and compiler", stepIndex)
		}
		for sourceIndex, source := range step.Sources {
			if !source.Defined() {
				return fmt.Errorf("compile step %d has an undefined source", stepIndex)
			}
			if sourceIndex > 0 && bytes.Compare(step.Sources[sourceIndex-1].Bytes(), source.Bytes()) >= 0 {
				return fmt.Errorf("compile step %d sources are not strictly CID-sorted", stepIndex)
			}
		}
	}
	return nil
}

// decodeBuildInputs parses the typed record and then re-encodes it to reject
// alternate CBOR spellings. It validates only the embedded identities and
// structure; it deliberately does not look up any named CID.
func decodeBuildInputs(encoded []byte) (BuildInputs, error) {
	envelope, err := gridwire.ParseEnvelope(encoded)
	if err != nil {
		return BuildInputs{}, err
	}
	protocol, err := buildInputsProtocolCID()
	if err != nil {
		return BuildInputs{}, err
	}
	if !envelope.Protocol.Equals(protocol) || len(envelope.Slots) != 1 {
		return BuildInputs{}, fmt.Errorf("unsupported build-inputs record")
	}
	var encodedSteps []cbor.RawMessage
	if err := gridwire.Canonical(envelope.Slots[0], &encodedSteps); err != nil {
		return BuildInputs{}, err
	}
	inputs := BuildInputs{Steps: make([]CompileStep, len(encodedSteps))}
	for stepIndex, encodedStep := range encodedSteps {
		var fields []cbor.RawMessage
		if err := gridwire.Canonical(encodedStep, &fields); err != nil || len(fields) != 2 {
			return BuildInputs{}, fmt.Errorf("compile step %d is invalid", stepIndex)
		}
		var encodedSources []cbor.RawMessage
		if err := gridwire.Canonical(fields[0], &encodedSources); err != nil {
			return BuildInputs{}, fmt.Errorf("compile step %d sources: %w", stepIndex, err)
		}
		step := CompileStep{Sources: make([]cid.Cid, len(encodedSources))}
		for sourceIndex, encodedSource := range encodedSources {
			step.Sources[sourceIndex], err = gridwire.DecodeCID(encodedSource)
			if err != nil {
				return BuildInputs{}, fmt.Errorf("compile step %d source %d: %w", stepIndex, sourceIndex, err)
			}
		}
		step.Compiler, err = gridwire.DecodeCID(fields[1])
		if err != nil {
			return BuildInputs{}, fmt.Errorf("compile step %d compiler: %w", stepIndex, err)
		}
		inputs.Steps[stepIndex] = step
	}
	if err := validateBuildInputs(inputs); err != nil {
		return BuildInputs{}, err
	}
	reencoded, err := EncodeBuildInputs(inputs)
	if err != nil || !bytes.Equal(reencoded, encoded) {
		return BuildInputs{}, fmt.Errorf("build inputs are not canonical")
	}
	return inputs, nil
}

// appendCompileStep copies the existing chain, canonicalizes the new source
// set, and appends one stage. Copying prevents later caller mutation from
// changing an already constructed chain.
func appendCompileStep(inputs BuildInputs, sources []cid.Cid, compiler cid.Cid) (BuildInputs, error) {
	canonicalSources := append([]cid.Cid(nil), sources...)
	sort.Slice(canonicalSources, func(left, right int) bool {
		return bytes.Compare(canonicalSources[left].Bytes(), canonicalSources[right].Bytes()) < 0
	})
	for index := 1; index < len(canonicalSources); index++ {
		if canonicalSources[index-1].Equals(canonicalSources[index]) {
			return BuildInputs{}, fmt.Errorf("compile step repeats source %s", canonicalSources[index])
		}
	}
	result := BuildInputs{Steps: make([]CompileStep, len(inputs.Steps), len(inputs.Steps)+1)}
	for index, step := range inputs.Steps {
		result.Steps[index] = CompileStep{Sources: append([]cid.Cid(nil), step.Sources...), Compiler: step.Compiler}
	}
	result.Steps = append(result.Steps, CompileStep{Sources: canonicalSources, Compiler: compiler})
	if err := validateBuildInputs(result); err != nil {
		return BuildInputs{}, err
	}
	return result, nil
}

// embedBuildInputsText adds one deterministic trailing source comment. The
// caller supplies the language's line-comment prefix, such as // or ;;.
func embedBuildInputsText(source []byte, comment string, inputs BuildInputs) ([]byte, error) {
	encoded, err := EncodeBuildInputs(inputs)
	if err != nil {
		return nil, err
	}
	if bytes.Contains(source, []byte(buildInputsMarker)) {
		return nil, fmt.Errorf("source already contains build inputs")
	}
	result := bytes.Clone(source)
	if len(result) > 0 && result[len(result)-1] != '\n' {
		result = append(result, '\n')
	}
	result = append(result, comment...)
	result = append(result, ' ')
	result = append(result, buildInputsMarker...)
	result = base64.RawURLEncoding.AppendEncode(result, encoded)
	result = append(result, '\n')
	return result, nil
}

// extractBuildInputsText accepts exactly one marker and stops at the first
// byte outside the unpadded base64url alphabet used by the trailing comment.
func extractBuildInputsText(artifact []byte) (BuildInputs, error) {
	marker := []byte(buildInputsMarker)
	index := bytes.Index(artifact, marker)
	if index < 0 {
		return BuildInputs{}, errBuildInputsMissing
	}
	if bytes.LastIndex(artifact, marker) != index {
		return BuildInputs{}, fmt.Errorf("artifact contains multiple build-inputs records")
	}
	start := index + len(marker)
	end := start
	for end < len(artifact) && isBuildInputsBase64(artifact[end]) {
		end++
	}
	if end == start {
		return BuildInputs{}, fmt.Errorf("embedded build inputs are empty")
	}
	if end != len(artifact)-1 || artifact[end] != '\n' {
		return BuildInputs{}, fmt.Errorf("embedded build inputs are not the final source line")
	}
	encoded, err := base64.RawURLEncoding.DecodeString(string(artifact[start:end]))
	if err != nil {
		return BuildInputs{}, fmt.Errorf("decode embedded build inputs: %w", err)
	}
	return decodeBuildInputs(encoded)
}

func isBuildInputsBase64(value byte) bool {
	return value >= 'A' && value <= 'Z' || value >= 'a' && value <= 'z' ||
		value >= '0' && value <= '9' || value == '-' || value == '_'
}

// embedBuildInputsTrailer appends a canonical record, its fixed-width length,
// and a magic footer. Appending preserves the executable's original offsets,
// allowing formats such as ELF to ignore the deterministic trailing bytes.
func embedBuildInputsTrailer(executable []byte, inputs BuildInputs) ([]byte, error) {
	encoded, err := EncodeBuildInputs(inputs)
	if err != nil {
		return nil, err
	}
	if bytes.HasSuffix(executable, buildInputsTrailerMagic) {
		return nil, fmt.Errorf("executable already contains a build-inputs trailer")
	}
	result := make([]byte, 0, len(executable)+len(encoded)+8+len(buildInputsTrailerMagic))
	result = append(result, executable...)
	result = append(result, encoded...)
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(encoded)))
	result = append(result, length[:]...)
	result = append(result, buildInputsTrailerMagic...)
	return result, nil
}

// extractBuildInputsTrailer uses the fixed footer to find the preceding record
// without scanning or interpreting the executable that contains it.
func extractBuildInputsTrailer(artifact []byte) (BuildInputs, error) {
	footerLength := 8 + len(buildInputsTrailerMagic)
	if len(artifact) < footerLength {
		return BuildInputs{}, fmt.Errorf("build-inputs trailer is truncated")
	}
	lengthOffset := len(artifact) - footerLength
	recordLength := binary.BigEndian.Uint64(artifact[lengthOffset : lengthOffset+8])
	if recordLength > uint64(lengthOffset) {
		return BuildInputs{}, fmt.Errorf("build-inputs trailer length exceeds artifact")
	}
	recordOffset := lengthOffset - int(recordLength)
	return decodeBuildInputs(artifact[recordOffset:lengthOffset])
}

// embedBuildInputsWASM appends a standard custom section. WebAssembly engines
// ignore this section during execution while byte-level inspection can recover
// the compiler chain directly from the module.
func embedBuildInputsWASM(module []byte, inputs BuildInputs) ([]byte, error) {
	if !bytes.HasPrefix(module, []byte{0x00, 'a', 's', 'm'}) || len(module) < 8 {
		return nil, fmt.Errorf("WebAssembly module header is invalid")
	}
	if _, err := extractBuildInputsWASM(module); err == nil {
		return nil, fmt.Errorf("WebAssembly module already contains build inputs")
	} else if !errors.Is(err, errBuildInputsMissing) {
		return nil, err
	}
	encoded, err := EncodeBuildInputs(inputs)
	if err != nil {
		return nil, err
	}
	payload := appendULEB128(nil, uint64(len(buildInputsWASMSection)))
	payload = append(payload, buildInputsWASMSection...)
	payload = append(payload, encoded...)
	result := bytes.Clone(module)
	result = append(result, 0)
	result = appendULEB128(result, uint64(len(payload)))
	result = append(result, payload...)
	return result, nil
}

// extractBuildInputsWASM walks length-delimited sections and requires exactly
// one custom section with the accepted build-input name.
func extractBuildInputsWASM(module []byte) (BuildInputs, error) {
	if len(module) < 8 || !bytes.Equal(module[:4], []byte{0x00, 'a', 's', 'm'}) {
		return BuildInputs{}, fmt.Errorf("WebAssembly module header is invalid")
	}
	var found []byte
	for offset := 8; offset < len(module); {
		sectionID := module[offset]
		offset++
		sectionLength, count, err := readULEB128(module[offset:])
		if err != nil {
			return BuildInputs{}, err
		}
		offset += count
		if sectionLength > uint64(len(module)-offset) {
			return BuildInputs{}, fmt.Errorf("WebAssembly section exceeds module")
		}
		section := module[offset : offset+int(sectionLength)]
		offset += int(sectionLength)
		if sectionID != 0 {
			continue
		}
		nameLength, nameBytes, err := readULEB128(section)
		if err != nil || nameLength > uint64(len(section)-nameBytes) {
			return BuildInputs{}, fmt.Errorf("WebAssembly custom section name is invalid")
		}
		nameEnd := nameBytes + int(nameLength)
		if string(section[nameBytes:nameEnd]) != buildInputsWASMSection {
			continue
		}
		if found != nil {
			return BuildInputs{}, fmt.Errorf("WebAssembly contains multiple build-inputs sections")
		}
		found = bytes.Clone(section[nameEnd:])
	}
	if found == nil {
		return BuildInputs{}, errBuildInputsMissing
	}
	return decodeBuildInputs(found)
}

// appendULEB128 emits the unsigned length encoding used by WebAssembly section
// and custom-section-name fields.
func appendULEB128(destination []byte, value uint64) []byte {
	for {
		current := byte(value & 0x7f)
		value >>= 7
		if value != 0 {
			current |= 0x80
		}
		destination = append(destination, current)
		if value == 0 {
			return destination
		}
	}
}

// readULEB128 decodes a bounded uint64 and rejects truncated or overflowing
// encodings before a section length is converted to an int.
func readULEB128(source []byte) (uint64, int, error) {
	var value uint64
	for index, current := range source {
		if index >= 10 || index == 9 && current > 1 {
			return 0, 0, fmt.Errorf("unsigned LEB128 value overflows")
		}
		value |= uint64(current&0x7f) << (7 * index)
		if current&0x80 == 0 {
			return value, index + 1, nil
		}
	}
	return 0, 0, io.ErrUnexpectedEOF
}

// extractBuildInputsCAR considers only declared CAR roots. A program block that
// happens to contain similar bytes cannot substitute for the typed second root
// of a new assembly image.
func extractBuildInputsCAR(artifact []byte) (BuildInputs, error) {
	reader, err := car.NewBlockReader(bytes.NewReader(artifact), car.UseWholeCIDs(true), car.StoreIdentityCIDs(true))
	if err != nil {
		return BuildInputs{}, err
	}
	rootSet := make(map[string]struct{}, len(reader.Roots))
	for _, root := range reader.Roots {
		rootSet[root.KeyString()] = struct{}{}
	}
	var found []byte
	for {
		block, nextErr := reader.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return BuildInputs{}, nextErr
		}
		if _, isRoot := rootSet[block.Cid().KeyString()]; !isRoot {
			continue
		}
		if _, decodeErr := decodeBuildInputs(block.RawData()); decodeErr != nil {
			continue
		}
		if found != nil {
			return BuildInputs{}, fmt.Errorf("CAR contains multiple build-inputs roots")
		}
		found = bytes.Clone(block.RawData())
	}
	if found == nil {
		return BuildInputs{}, errBuildInputsMissing
	}
	return decodeBuildInputs(found)
}
