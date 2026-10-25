package gridmachine

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"

	blocks "github.com/ipfs/go-block-format"
	"github.com/ipfs/go-cid"
	car "github.com/ipld/go-car/v2"
	"github.com/ipld/go-car/v2/blockstore"

	internalcas "github.com/promisegrid/gridspec/internal/cas"
)

var assemblyCARProvisionalRoot = []byte("specdot:assembly-car-provisional-root:v1")

// WriteAssemblyCARv2 writes the exact generated-plus-required closure as a
// one-root CARv2 file. The caller owns path; this function creates it
// exclusively with mode 0600 and never renames, publishes, or removes it.
func WriteAssemblyCARv2(ctx context.Context, source Store, result AssemblyResult, path string) error {
	if source == nil || path == "" {
		return fmt.Errorf("source store and CAR path are required")
	}
	if err := validateAssemblyResultClosure(ctx, source, result); err != nil {
		return err
	}
	closure, err := assemblyClosure(ctx, source, result)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("create CARv2: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	provisional, err := result.Image.Descriptor.Prefix().Sum(assemblyCARProvisionalRoot)
	if err != nil {
		return err
	}
	writer, err := blockstore.OpenReadWrite(
		path, []cid.Cid{provisional}, car.UseWholeCIDs(true), car.StoreIdentityCIDs(true),
		car.MaxAllowedSectionSize(maxMachineBlockBytes+512),
	)
	if err != nil {
		return fmt.Errorf("open CARv2 writer: %w", err)
	}
	finalized := false
	defer func() {
		if !finalized {
			writer.Discard()
		}
	}()
	for _, block := range closure {
		if err := ctx.Err(); err != nil {
			return err
		}
		stored, err := blocks.NewBlockWithCid(append([]byte(nil), block.Data...), block.CID)
		if err != nil {
			return fmt.Errorf("construct CAR block %s: %w", block.CID, err)
		}
		if err := writer.Put(ctx, stored); err != nil {
			return fmt.Errorf("write CAR block %s: %w", block.CID, err)
		}
	}
	if err := replaceAssemblyCARRoot(path, provisional, result.Image.Descriptor); err != nil {
		return fmt.Errorf("replace CAR root: %w", err)
	}
	if err := writer.Finalize(); err != nil {
		return fmt.Errorf("finalize CARv2: %w", err)
	}
	finalized = true
	file, err = os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	syncErr := file.Sync()
	closeErr := file.Close()
	if syncErr != nil || closeErr != nil {
		return errors.Join(syncErr, closeErr)
	}
	root, installed, err := inspectAssemblyCAR(ctx, path)
	if err != nil {
		return fmt.Errorf("verify CARv2: %w", err)
	}
	if !root.Equals(result.Image.Descriptor) || !sameAssemblyBlocks(installed, closure) {
		return fmt.Errorf("CARv2 semantic closure differs from assembly result")
	}
	return nil
}

// ImportAssemblyCARv2 verifies a complete CARv2 before copying its exact
// blocks into destination, then validates and returns the selected image.
func ImportAssemblyCARv2(ctx context.Context, path string, destination Store) (Image, error) {
	if destination == nil || path == "" {
		return Image{}, fmt.Errorf("destination store and CAR path are required")
	}
	root, installed, err := inspectAssemblyCAR(ctx, path)
	if err != nil {
		return Image{}, err
	}
	staged := internalcas.NewMemory()
	for _, block := range installed {
		if err := staged.Put(ctx, block.CID, block.Data); err != nil {
			return Image{}, err
		}
	}
	machine, err := Load(ctx, staged, root)
	if err != nil {
		return Image{}, err
	}
	events := orderedMachineEvents(machine)
	image := Image{
		Descriptor: root, Head: machine.descriptor.Head, Entry: machine.descriptor.Entry,
		Control: machine.descriptor.Control, Events: events,
	}
	wantCIDs, err := machineClosureCIDs(machine, image)
	if err != nil {
		return Image{}, err
	}
	if len(installed) != len(wantCIDs) {
		return Image{}, fmt.Errorf("CARv2 block set is not the exact program closure")
	}
	for index, block := range installed {
		if !block.CID.Equals(wantCIDs[index]) {
			return Image{}, fmt.Errorf("CARv2 block set is not the exact program closure")
		}
	}
	for _, block := range installed {
		if err := destination.Put(ctx, block.CID, block.Data); err != nil {
			return Image{}, err
		}
	}
	return image, nil
}

// VerifyAssemblyCARv2 compares CAR meaning, not container byte layout: the
// sole root and exact complete-CID-to-bytes set must match.
func VerifyAssemblyCARv2(ctx context.Context, source Store, result AssemblyResult, path string) error {
	if err := validateAssemblyResultClosure(ctx, source, result); err != nil {
		return err
	}
	want, err := assemblyClosure(ctx, source, result)
	if err != nil {
		return err
	}
	root, got, err := inspectAssemblyCAR(ctx, path)
	if err != nil {
		return err
	}
	if !root.Equals(result.Image.Descriptor) || !sameAssemblyBlocks(got, want) {
		return fmt.Errorf("CARv2 root or exact block set differs")
	}
	return nil
}

func assemblyClosure(ctx context.Context, source Store, result AssemblyResult) ([]AssemblyBlock, error) {
	closure := make([]AssemblyBlock, 0, len(result.Blocks)+len(result.Required))
	for _, block := range result.Blocks {
		closure = append(closure, AssemblyBlock{CID: block.CID, Data: append([]byte(nil), block.Data...)})
	}
	for _, blockCID := range result.Required {
		data, err := readExact(ctx, source, blockCID)
		if err != nil {
			return nil, err
		}
		if len(data) > maxMachineBlockBytes {
			return nil, fmt.Errorf("required block %s exceeds 64 MiB", blockCID)
		}
		closure = append(closure, AssemblyBlock{CID: blockCID, Data: data})
	}
	sort.Slice(closure, func(left, right int) bool {
		return bytes.Compare(closure[left].CID.Bytes(), closure[right].CID.Bytes()) < 0
	})
	for index := 1; index < len(closure); index++ {
		if closure[index-1].CID.Equals(closure[index].CID) {
			return nil, fmt.Errorf("closure contains duplicate CID %s", closure[index].CID)
		}
	}
	return closure, nil
}

func inspectAssemblyCAR(ctx context.Context, path string) (root cid.Cid, result []AssemblyBlock, resultErr error) {
	options := []car.Option{
		car.UseWholeCIDs(true), car.StoreIdentityCIDs(true),
		car.MaxAllowedSectionSize(maxMachineBlockBytes + 512),
	}
	reader, err := car.OpenReader(path, options...)
	if err != nil {
		return cid.Undef, nil, err
	}
	if reader.Version != 2 || !reader.Header.HasIndex() {
		_ = reader.Close()
		return cid.Undef, nil, fmt.Errorf("transport must be CARv2 with an embedded index")
	}
	roots, rootsErr := reader.Roots()
	closeErr := reader.Close()
	if rootsErr != nil || closeErr != nil {
		return cid.Undef, nil, errors.Join(rootsErr, closeErr)
	}
	if len(roots) != 1 {
		return cid.Undef, nil, fmt.Errorf("CARv2 must have exactly one root")
	}
	payload, err := os.Open(path)
	if err != nil {
		return cid.Undef, nil, err
	}
	blockReader, err := car.NewBlockReader(payload, options...)
	if err != nil {
		_ = payload.Close()
		return cid.Undef, nil, err
	}
	if blockReader.Version != 2 || len(blockReader.Roots) != 1 || !blockReader.Roots[0].Equals(roots[0]) {
		_ = payload.Close()
		return cid.Undef, nil, fmt.Errorf("CARv2 payload root differs from container root")
	}
	byCID := make(map[string]AssemblyBlock)
	rootPresent := false
	for {
		if err := ctx.Err(); err != nil {
			_ = payload.Close()
			return cid.Undef, nil, err
		}
		block, err := blockReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			_ = payload.Close()
			return cid.Undef, nil, err
		}
		blockCID := block.Cid()
		data := append([]byte(nil), block.RawData()...)
		if len(data) > maxMachineBlockBytes {
			_ = payload.Close()
			return cid.Undef, nil, fmt.Errorf("block %s exceeds 64 MiB", blockCID)
		}
		if _, duplicate := byCID[blockCID.KeyString()]; duplicate {
			_ = payload.Close()
			return cid.Undef, nil, fmt.Errorf("CARv2 payload repeats block %s", blockCID)
		}
		entry := AssemblyBlock{CID: blockCID, Data: data}
		byCID[blockCID.KeyString()] = entry
		result = append(result, entry)
		rootPresent = rootPresent || blockCID.Equals(roots[0])
	}
	if err := payload.Close(); err != nil {
		return cid.Undef, nil, err
	}
	if !rootPresent {
		return cid.Undef, nil, fmt.Errorf("CARv2 root block is absent")
	}

	// The payload scan above is authoritative for membership and hashes. Now
	// prove that the embedded native index names exactly those same blocks and
	// resolves each one to the same bytes.
	readOnly, err := blockstore.OpenReadOnly(
		path, options...,
	)
	if err != nil {
		return cid.Undef, nil, err
	}
	scanContext, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		resultErr = errors.Join(resultErr, readOnly.Close())
	}()
	keys, err := readOnly.AllKeysChan(scanContext)
	if err != nil {
		return cid.Undef, nil, err
	}
	indexed := make(map[string]struct{}, len(byCID))
	for blockCID := range keys {
		if err := ctx.Err(); err != nil {
			return cid.Undef, nil, err
		}
		expected, found := byCID[blockCID.KeyString()]
		if !found {
			return cid.Undef, nil, fmt.Errorf("CARv2 index names block absent from payload: %s", blockCID)
		}
		if _, duplicate := indexed[blockCID.KeyString()]; duplicate {
			return cid.Undef, nil, fmt.Errorf("CARv2 index repeats block %s", blockCID)
		}
		block, err := readOnly.Get(ctx, blockCID)
		if err != nil {
			return cid.Undef, nil, err
		}
		if !bytes.Equal(block.RawData(), expected.Data) {
			return cid.Undef, nil, fmt.Errorf("CARv2 index resolves block %s to different bytes", blockCID)
		}
		indexed[blockCID.KeyString()] = struct{}{}
	}
	if len(indexed) != len(byCID) {
		return cid.Undef, nil, fmt.Errorf("CARv2 index omits one or more payload blocks")
	}
	sort.Slice(result, func(left, right int) bool {
		return bytes.Compare(result[left].CID.Bytes(), result[right].CID.Bytes()) < 0
	})
	return roots[0], result, nil
}

func replaceAssemblyCARRoot(path string, provisional, final cid.Cid) (resultErr error) {
	if provisional.Prefix() != final.Prefix() || len(provisional.Bytes()) != len(final.Bytes()) {
		return fmt.Errorf("final root differs in CID profile or width")
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer func() {
		if file != nil {
			resultErr = errors.Join(resultErr, file.Close())
		}
	}()
	dataOffset := int64(car.NewHeader(0).DataOffset)
	headerBytes := make([]byte, 4096)
	count, readErr := file.ReadAt(headerBytes, dataOffset)
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return readErr
	}
	headerBytes = headerBytes[:count]
	headerLength, prefixLength := binary.Uvarint(headerBytes)
	if prefixLength <= 0 || headerLength > uint64(len(headerBytes)-prefixLength) {
		return fmt.Errorf("staging CARv1 header length is invalid")
	}
	headerBytes = headerBytes[:prefixLength+int(headerLength)]
	oldBytes, newBytes := provisional.Bytes(), final.Bytes()
	position := bytes.Index(headerBytes, oldBytes)
	if position < 0 || bytes.Index(headerBytes[position+len(oldBytes):], oldBytes) >= 0 {
		return fmt.Errorf("staging header does not contain exactly one provisional root")
	}
	if _, err := file.WriteAt(newBytes, dataOffset+int64(position)); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	file = nil
	return nil
}

func sameAssemblyBlocks(left, right []AssemblyBlock) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if !left[index].CID.Equals(right[index].CID) || !bytes.Equal(left[index].Data, right[index].Data) {
			return false
		}
	}
	return true
}

func orderedMachineEvents(machine *Machine) []cid.Cid {
	backward := make([]cid.Cid, 0, len(machine.events))
	for current := machine.descriptor.Head; current.Defined(); {
		backward = append(backward, current)
		current = machine.events[current.String()].Previous
	}
	for left, right := 0, len(backward)-1; left < right; left, right = left+1, right-1 {
		backward[left], backward[right] = backward[right], backward[left]
	}
	return backward
}
