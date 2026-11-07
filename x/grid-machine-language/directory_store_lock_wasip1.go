//go:build wasip1

package gridmachine

// lockAcceptedHead uses a process-local mutex on WASI Preview 1, whose
// filesystem API has no advisory file lock. A generated WASI node owns one
// store and one semantic process, so this preserves compare-and-swap ordering
// without pretending the platform provides a cross-process guarantee.
func (store *DirectoryStore) lockAcceptedHead() (func() error, error) {
	store.headMu.Lock()
	return func() error {
		store.headMu.Unlock()
		return nil
	}, nil
}
