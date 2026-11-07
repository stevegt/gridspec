//go:build !wasip1

package gridmachine

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// lockAcceptedHead combines the in-process mutex with a Unix advisory lock.
// The mutex protects goroutines sharing this DirectoryStore, while flock
// preserves the original process-safe accepted-head behavior.
func (store *DirectoryStore) lockAcceptedHead() (func() error, error) {
	store.headMu.Lock()
	lock, err := os.OpenFile(filepath.Join(store.root, "accepted-head.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		store.headMu.Unlock()
		return nil, err
	}
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		closeErr := lock.Close()
		store.headMu.Unlock()
		return nil, errors.Join(err, closeErr)
	}
	return func() error {
		unlockErr := unix.Flock(int(lock.Fd()), unix.LOCK_UN)
		closeErr := lock.Close()
		store.headMu.Unlock()
		return errors.Join(unlockErr, closeErr)
	}, nil
}
