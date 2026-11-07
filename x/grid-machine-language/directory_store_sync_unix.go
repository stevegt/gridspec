//go:build !wasip1

package gridmachine

import (
	"errors"
	"os"
)

// syncDirectory makes a completed rename durable on targets that expose
// directory fsync. The immutable block file itself is synced before rename;
// this second barrier preserves the new directory entry across power loss.
func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}
