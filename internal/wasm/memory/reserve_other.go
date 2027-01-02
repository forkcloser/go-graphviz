//go:build !unix && !windows

package memory

// reserve has no address space to reserve on this system.
func reserve(uint64) ([]byte, bool) {
	return nil, false
}

func commit([]byte) bool {
	return false
}

func release([]byte) {}
