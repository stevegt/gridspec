package gridmachine

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fxamacker/cbor/v2"
	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

// PutNodeFileBundle stores every file before storing the canonical bundle
// descriptor. Callers may supply Data, Content, or both; when both are present
// they must describe exactly the same immutable block.
func PutNodeFileBundle(ctx context.Context, store Store, bundle NodeFileBundle) (NodeFileBundle, error) {
	if store == nil || !validNodeBundleKind(bundle.Kind) {
		return NodeFileBundle{}, fmt.Errorf("store and valid node bundle kind are required")
	}
	protocols, err := BootstrapNodeV2Protocols(ctx, store)
	if err != nil {
		return NodeFileBundle{}, err
	}
	files := append([]NodeBundleFile(nil), bundle.Files...)
	sort.Slice(files, func(left, right int) bool { return files[left].Path < files[right].Path })
	for index := range files {
		if err := prepareNodeBundleFile(ctx, store, &files[index]); err != nil {
			return NodeFileBundle{}, err
		}
		if index > 0 && files[index-1].Path == files[index].Path {
			return NodeFileBundle{}, fmt.Errorf("node bundle path %q is duplicated", files[index].Path)
		}
	}
	if len(files) == 0 || !validNodeBundlePath(bundle.Entry) || !nodeBundleContains(files, bundle.Entry) {
		return NodeFileBundle{}, fmt.Errorf("node bundle entry must name one bundled file")
	}
	items := make([]cbor.RawMessage, len(files))
	for index, file := range files {
		content, encodeErr := gridwire.EncodeCID(file.Content)
		if encodeErr != nil {
			return NodeFileBundle{}, encodeErr
		}
		items[index], encodeErr = gridwire.Encode([]cbor.RawMessage{
			mustGridSlot(file.Path), mustGridSlot(uint64(file.Mode)), content,
		})
		if encodeErr != nil {
			return NodeFileBundle{}, encodeErr
		}
		files[index].Data = nil
	}
	encodedFiles, err := gridwire.Encode(items)
	if err != nil {
		return NodeFileBundle{}, err
	}
	bundle.Files = files
	bundle.CID, err = putGrid(
		ctx, store, protocols.Bundle,
		mustGridSlot(string(bundle.Kind)), mustGridSlot(bundle.Entry), encodedFiles,
	)
	return bundle, err
}

// prepareNodeBundleFile reconciles caller-supplied bytes and content identity,
// stores new bytes, and refuses references to absent content blocks.
func prepareNodeBundleFile(ctx context.Context, store Store, file *NodeBundleFile) error {
	if file == nil || !validNodeBundlePath(file.Path) || file.Mode == 0 || file.Mode&^0o777 != 0 {
		return fmt.Errorf("node bundle file path or mode is invalid")
	}
	if file.Data != nil {
		content, err := gridwire.RawCID(file.Data)
		if err != nil {
			return err
		}
		if file.Content.Defined() && !file.Content.Equals(content) {
			return fmt.Errorf("node bundle file %q content CID differs from data", file.Path)
		}
		file.Content = content
		if err := store.Put(ctx, content, bytes.Clone(file.Data)); err != nil {
			return fmt.Errorf("store node bundle file %q: %w", file.Path, err)
		}
	}
	if !file.Content.Defined() {
		return fmt.Errorf("node bundle file %q has no content", file.Path)
	}
	if _, err := readExact(ctx, store, file.Content); err != nil {
		return fmt.Errorf("load node bundle file %q: %w", file.Path, err)
	}
	return nil
}

// LoadNodeFileBundle validates a stored descriptor and every referenced file.
func LoadNodeFileBundle(ctx context.Context, store Store, blockCID cid.Cid) (NodeFileBundle, error) {
	protocols, err := NodeV2ProtocolCIDs()
	if err != nil {
		return NodeFileBundle{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return NodeFileBundle{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Bundle, 3)
	if err != nil {
		return NodeFileBundle{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	bundle := NodeFileBundle{CID: blockCID}
	var kind string
	if err := gridwire.Canonical(envelope.Slots[0], &kind); err != nil {
		return NodeFileBundle{}, machineError(ErrorUnsupportedObject, blockCID, "bundle kind is malformed")
	}
	bundle.Kind = NodeBundleKind(kind)
	if err := gridwire.Canonical(envelope.Slots[1], &bundle.Entry); err != nil {
		return NodeFileBundle{}, machineError(ErrorUnsupportedObject, blockCID, "bundle entry is malformed")
	}
	var items []cbor.RawMessage
	if err := gridwire.Canonical(envelope.Slots[2], &items); err != nil || len(items) == 0 {
		return NodeFileBundle{}, machineError(ErrorUnsupportedObject, blockCID, "bundle files are empty or malformed")
	}
	bundle.Files = make([]NodeBundleFile, len(items))
	for index, item := range items {
		if err := decodeNodeBundleFile(item, &bundle.Files[index]); err != nil {
			return NodeFileBundle{}, machineError(ErrorUnsupportedObject, blockCID, "bundle file %d: %v", index, err)
		}
		if index > 0 && bundle.Files[index-1].Path >= bundle.Files[index].Path {
			return NodeFileBundle{}, machineError(ErrorUnsupportedObject, blockCID, "bundle paths are not unique and sorted")
		}
		if _, err := readExact(ctx, store, bundle.Files[index].Content); err != nil {
			return NodeFileBundle{}, err
		}
	}
	if !validNodeBundleKind(bundle.Kind) || !validNodeBundlePath(bundle.Entry) ||
		!nodeBundleContains(bundle.Files, bundle.Entry) {
		return NodeFileBundle{}, machineError(ErrorUnsupportedObject, blockCID, "bundle kind or entry is invalid")
	}
	return bundle, nil
}

// decodeNodeBundleFile accepts only the canonical three-field file record and
// repeats path, mode, and CID validation before a bundle can be materialized.
func decodeNodeBundleFile(item cbor.RawMessage, file *NodeBundleFile) error {
	var fields []cbor.RawMessage
	if err := gridwire.Canonical(item, &fields); err != nil || len(fields) != 3 {
		return fmt.Errorf("file tuple is malformed")
	}
	if err := gridwire.Canonical(fields[0], &file.Path); err != nil {
		return fmt.Errorf("path is malformed")
	}
	var mode uint64
	if err := gridwire.Canonical(fields[1], &mode); err != nil || mode == 0 || mode > 0o777 {
		return fmt.Errorf("mode is malformed")
	}
	file.Mode = uint32(mode)
	content, err := gridwire.DecodeCID(fields[2])
	if err != nil || !content.Defined() || !validNodeBundlePath(file.Path) {
		return fmt.Errorf("content or path is invalid")
	}
	file.Content = content
	return nil
}

// Materialize writes a checked file bundle beneath a caller-owned directory.
// Path validation and exclusive directory ownership prevent a bundle from
// escaping that directory or overwriting an unrelated file.
func (bundle NodeFileBundle) Materialize(ctx context.Context, store Store, directory string) error {
	if strings.TrimSpace(directory) == "" {
		return fmt.Errorf("materialization directory is required")
	}
	loaded, err := LoadNodeFileBundle(ctx, store, bundle.CID)
	if err != nil {
		return err
	}
	for _, file := range loaded.Files {
		data, readErr := readExact(ctx, store, file.Content)
		if readErr != nil {
			return readErr
		}
		destination := filepath.Join(directory, filepath.FromSlash(file.Path))
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return fmt.Errorf("create bundle directory for %q: %w", file.Path, err)
		}
		if err := os.WriteFile(destination, data, os.FileMode(file.Mode)); err != nil {
			return fmt.Errorf("write bundle file %q: %w", file.Path, err)
		}
	}
	return nil
}

func validNodeBundleKind(kind NodeBundleKind) bool {
	switch kind {
	case NodeBundleCompiler, NodeBundleSource, NodeBundleExecutable:
		return true
	default:
		return false
	}
}

func validNodeBundlePath(value string) bool {
	if value == "" || strings.HasPrefix(value, "/") || strings.Contains(value, "\\") || path.Clean(value) != value {
		return false
	}
	for _, component := range strings.Split(value, "/") {
		if component == "" || component == "." || component == ".." {
			return false
		}
	}
	return true
}

func nodeBundleContains(files []NodeBundleFile, entry string) bool {
	index := sort.Search(len(files), func(index int) bool { return files[index].Path >= entry })
	return index < len(files) && files[index].Path == entry
}
