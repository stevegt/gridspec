//go:build wasip1

package gridmachine

// syncDirectory records the WASI Preview 1 durability boundary. The store
// syncs every temporary block file before its atomic rename, but Preview 1
// rejects fsync on a preopened directory. The generated-node restart test
// therefore verifies process and container recovery for this target without
// claiming power-loss durability that the platform API cannot provide.
func syncDirectory(string) error {
	return nil
}
