//go:build unix

package memory

import (
	"math"

	"golang.org/x/sys/unix"
)

// reserve maps size bytes of address space that nothing can read or write
// until commit makes them usable.
func reserve(size uint64) ([]byte, bool) {
	if size == 0 || size > math.MaxInt {
		return nil, false
	}

	region, err := unix.Mmap(-1, 0, int(size), unix.PROT_NONE, unix.MAP_PRIVATE|unix.MAP_ANON)

	return region, err == nil
}

// commit makes pages of a reserved region usable; they read as zero.
func commit(pages []byte) bool {
	return unix.Mprotect(pages, unix.PROT_READ|unix.PROT_WRITE) == nil
}

// release unmaps a region reserve returned. Its failure has nobody to hear
// of it: wazero frees a memory without asking how it went.
func release(region []byte) {
	_ = unix.Munmap(region)
}
