package gridmachine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ipfs/go-cid"
)

// DirectoryStore is a small process-safe immutable block store used by the
// durable workflow experiment. Blocks and the recoverable accepted-head index
// are kept beneath one explicit directory.
type DirectoryStore struct {
	root   string
	blocks string
	// headMu supplies the single-process lock used on targets without a
	// process-shared file-lock primitive. Native Unix builds additionally use
	// an advisory file lock in lockAcceptedHead.
	headMu sync.Mutex
}

// OpenDirectoryStore creates or opens an explicit store directory.
func OpenDirectoryStore(path string) (*DirectoryStore, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("store path is required")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("store root must be a non-symlink directory")
	}
	blocks := filepath.Join(abs, "blocks")
	if err := os.MkdirAll(blocks, 0o700); err != nil {
		return nil, err
	}
	return &DirectoryStore{root: abs, blocks: blocks}, nil
}

// Root returns the absolute store directory.
func (store *DirectoryStore) Root() string {
	if store == nil {
		return ""
	}
	return store.root
}

func (store *DirectoryStore) blockPath(blockCID cid.Cid) (string, error) {
	if store == nil || !blockCID.Defined() {
		return "", fmt.Errorf("store and defined CID are required")
	}
	name := blockCID.String()
	if strings.ContainsAny(name, `/\\`) || name == "." || name == ".." {
		return "", fmt.Errorf("invalid CID filename")
	}
	return filepath.Join(store.blocks, name), nil
}

func (store *DirectoryStore) Get(ctx context.Context, blockCID cid.Cid) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := store.blockPath(blockCID)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	recomputed, err := blockCID.Prefix().Sum(data)
	if err != nil || !recomputed.Equals(blockCID) {
		return nil, fmt.Errorf("block bytes do not match CID %s", blockCID)
	}
	return data, nil
}

func (store *DirectoryStore) Put(ctx context.Context, blockCID cid.Cid, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := store.blockPath(blockCID)
	if err != nil {
		return err
	}
	recomputed, err := blockCID.Prefix().Sum(data)
	if err != nil || !recomputed.Equals(blockCID) {
		return fmt.Errorf("block bytes do not match CID %s", blockCID)
	}
	if existing, err := os.ReadFile(path); err == nil {
		if !bytes.Equal(existing, data) {
			return fmt.Errorf("CID %s already names different bytes", blockCID)
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	temporary, err := os.CreateTemp(store.blocks, ".block-")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	keep := false
	defer func() {
		if closeErr := temporary.Close(); closeErr != nil && !errors.Is(closeErr, os.ErrClosed) {
			fmt.Fprintf(os.Stderr, "close temporary block %s: %v\n", temporaryPath, closeErr)
		}
		if !keep {
			if removeErr := os.Remove(temporaryPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				fmt.Fprintf(os.Stderr, "remove temporary block %s: %v\n", temporaryPath, removeErr)
			}
		}
	}()
	if err := temporary.Chmod(0o600); err != nil {
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		return err
	}
	if err := temporary.Sync(); err != nil {
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return err
	}
	keep = true
	return syncDirectory(store.blocks)
}

// ReadAcceptedHead returns the recoverable local accepted-head pointer. An
// absent pointer is reported as cid.Undef.
func (store *DirectoryStore) ReadAcceptedHead(ctx context.Context) (cid.Cid, error) {
	if err := ctx.Err(); err != nil {
		return cid.Undef, err
	}
	if store == nil {
		return cid.Undef, fmt.Errorf("store is required")
	}
	data, err := os.ReadFile(filepath.Join(store.root, "accepted-head"))
	if errors.Is(err, os.ErrNotExist) {
		return cid.Undef, nil
	}
	if err != nil {
		return cid.Undef, err
	}
	parsed, err := cid.Parse(strings.TrimSpace(string(data)))
	if err != nil {
		return cid.Undef, fmt.Errorf("invalid accepted head: %w", err)
	}
	return parsed, nil
}

// CompareAndSwapAcceptedHead atomically replaces the local pointer only when
// it still equals expected. The signed predecessor chain remains authoritative.
func (store *DirectoryStore) CompareAndSwapAcceptedHead(ctx context.Context, expected, next cid.Cid) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if store == nil || !next.Defined() {
		return fmt.Errorf("store and next accepted head are required")
	}
	signature, err := VerifyCASSignature(ctx, store, next)
	if err != nil {
		return fmt.Errorf("verify next accepted head: %w", err)
	}
	transition, err := LoadAgentTransition(ctx, store, signature.Object)
	if err != nil {
		return fmt.Errorf("load next accepted transition: %w", err)
	}
	if !signature.Signer.Equals(transition.Agent) || transition.Previous.Defined() != expected.Defined() ||
		(transition.Previous.Defined() && !transition.Previous.Equals(expected)) {
		return fmt.Errorf("next accepted transition does not extend expected head")
	}
	unlock, err := store.lockAcceptedHead()
	if err != nil {
		return err
	}
	defer func() {
		if unlockErr := unlock(); unlockErr != nil {
			fmt.Fprintf(os.Stderr, "unlock accepted head: %v\n", unlockErr)
		}
	}()
	current, err := store.ReadAcceptedHead(ctx)
	if err != nil {
		return err
	}
	if current.Defined() != expected.Defined() || (current.Defined() && !current.Equals(expected)) {
		return fmt.Errorf("accepted head changed: have %s, expected %s", current, expected)
	}
	temporary, err := os.CreateTemp(store.root, ".accepted-head-")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	keep := false
	defer func() {
		if closeErr := temporary.Close(); closeErr != nil && !errors.Is(closeErr, os.ErrClosed) {
			fmt.Fprintf(os.Stderr, "close temporary accepted head %s: %v\n", temporaryPath, closeErr)
		}
		if !keep {
			if removeErr := os.Remove(temporaryPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				fmt.Fprintf(os.Stderr, "remove temporary accepted head %s: %v\n", temporaryPath, removeErr)
			}
		}
	}()
	if err := temporary.Chmod(0o600); err != nil {
		return err
	}
	if _, err := temporary.WriteString(next.String() + "\n"); err != nil {
		return err
	}
	if err := temporary.Sync(); err != nil {
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, filepath.Join(store.root, "accepted-head")); err != nil {
		return err
	}
	keep = true
	return syncDirectory(store.root)
}
