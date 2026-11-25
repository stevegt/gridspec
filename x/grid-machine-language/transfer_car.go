package gridmachine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"

	blocks "github.com/ipfs/go-block-format"
	"github.com/ipfs/go-cid"
	car "github.com/ipld/go-car/v2"
	"github.com/ipld/go-car/v2/blockstore"
)

var transferCARProvisionalRoot = []byte("specdot:workflow-transfer-provisional-root:v1")

// TransferBundle is an exact one-root set of immutable blocks for file or
// network delivery. Blocks are sorted by complete CID bytes.
type TransferBundle struct {
	Root   cid.Cid
	Blocks []AssemblyBlock
}

// BuildTransferBundle reads and validates the named exact block set.
func BuildTransferBundle(ctx context.Context, store Store, root cid.Cid, cids []cid.Cid) (TransferBundle, error) {
	if store == nil || !root.Defined() {
		return TransferBundle{}, fmt.Errorf("store and root are required")
	}
	values := append([]cid.Cid(nil), cids...)
	values = append(values, root)
	values = uniqueSortedCIDs(values)
	result := TransferBundle{Root: root, Blocks: make([]AssemblyBlock, len(values))}
	for index, blockCID := range values {
		data, err := readExact(ctx, store, blockCID)
		if err != nil {
			return TransferBundle{}, err
		}
		result.Blocks[index] = AssemblyBlock{CID: blockCID, Data: data}
	}
	return result, nil
}

func validateTransferBundle(bundle TransferBundle) error {
	if !bundle.Root.Defined() || len(bundle.Blocks) == 0 {
		return fmt.Errorf("transfer root and blocks are required")
	}
	rootPresent := false
	for index, block := range bundle.Blocks {
		if !block.CID.Defined() || len(block.Data) > maxMachineBlockBytes {
			return fmt.Errorf("invalid transfer block")
		}
		recomputed, err := block.CID.Prefix().Sum(block.Data)
		if err != nil || !recomputed.Equals(block.CID) {
			return fmt.Errorf("transfer block bytes do not match CID %s", block.CID)
		}
		if index > 0 && bytes.Compare(bundle.Blocks[index-1].CID.Bytes(), block.CID.Bytes()) >= 0 {
			return fmt.Errorf("transfer blocks are not strictly sorted")
		}
		rootPresent = rootPresent || block.CID.Equals(bundle.Root)
	}
	if !rootPresent {
		return fmt.Errorf("transfer root block is absent")
	}
	return nil
}

// ImportTransferBundle verifies an in-memory transfer bundle before publishing
// any of its blocks. Socket transports use this path; CARv2 import applies the
// same validation after decoding the container.
func ImportTransferBundle(ctx context.Context, bundle TransferBundle, destination Store) error {
	if destination == nil {
		return fmt.Errorf("destination store is required")
	}
	if err := validateTransferBundle(bundle); err != nil {
		return err
	}
	for _, entry := range bundle.Blocks {
		if err := destination.Put(ctx, entry.CID, entry.Data); err != nil {
			return err
		}
	}
	return nil
}

// WriteTransferCARv2 writes one exact transfer bundle as CARv2.
func WriteTransferCARv2(ctx context.Context, bundle TransferBundle, path string) error {
	if path == "" {
		return fmt.Errorf("CAR path is required")
	}
	if err := validateTransferBundle(bundle); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	provisional, err := bundle.Root.Prefix().Sum(transferCARProvisionalRoot)
	if err != nil {
		return err
	}
	writer, err := blockstore.OpenReadWrite(
		path, []cid.Cid{provisional}, car.UseWholeCIDs(true), car.StoreIdentityCIDs(true),
		car.MaxAllowedSectionSize(maxMachineBlockBytes+512),
	)
	if err != nil {
		return err
	}
	finalized := false
	defer func() {
		if !finalized {
			writer.Discard()
		}
	}()
	for _, entry := range bundle.Blocks {
		if err := ctx.Err(); err != nil {
			return err
		}
		block, err := blocks.NewBlockWithCid(entry.Data, entry.CID)
		if err != nil {
			return err
		}
		if err := writer.Put(ctx, block); err != nil {
			return err
		}
	}
	if err := replaceAssemblyCARRoot(path, provisional, bundle.Root); err != nil {
		return err
	}
	if err := writer.Finalize(); err != nil {
		return err
	}
	finalized = true
	file, err = os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close())
}

// ImportTransferCARv2 verifies the complete container before publishing any
// blocks to destination.
func ImportTransferCARv2(ctx context.Context, path string, destination Store) (TransferBundle, error) {
	if path == "" || destination == nil {
		return TransferBundle{}, fmt.Errorf("CAR path and destination are required")
	}
	roots, entries, err := inspectAssemblyCAR(ctx, path)
	if err != nil {
		return TransferBundle{}, err
	}
	if len(roots) != 1 {
		return TransferBundle{}, fmt.Errorf("transfer CARv2 must have exactly one root")
	}
	root := roots[0]
	bundle := TransferBundle{Root: root, Blocks: entries}
	if err := validateTransferBundle(bundle); err != nil {
		return TransferBundle{}, err
	}
	if err := ImportTransferBundle(ctx, bundle, destination); err != nil {
		return TransferBundle{}, err
	}
	return bundle, nil
}

// VerifyTransferCARv2 compares semantic root and exact block membership.
func VerifyTransferCARv2(ctx context.Context, path string, expected TransferBundle) error {
	if err := validateTransferBundle(expected); err != nil {
		return err
	}
	roots, entries, err := inspectAssemblyCAR(ctx, path)
	if err != nil {
		return err
	}
	if len(roots) != 1 {
		return fmt.Errorf("transfer CARv2 must have exactly one root")
	}
	root := roots[0]
	if !root.Equals(expected.Root) || !sameAssemblyBlocks(entries, expected.Blocks) {
		return fmt.Errorf("CARv2 root or exact transfer block set differs")
	}
	return nil
}
