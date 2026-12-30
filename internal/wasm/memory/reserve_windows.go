//go:build windows

package memory

import (
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

// reserve reserves size bytes of address space that nothing can read or
// write until commit makes them usable.
func reserve(size uint64) ([]byte, bool) {
	if size == 0 || size > math.MaxInt {
		return nil, false
	}

	address, err := windows.VirtualAlloc(0, uintptr(size), windows.MEM_RESERVE, windows.PAGE_NOACCESS)
	if err != nil {
		return nil, false
	}

	// #nosec G103 -- the address is the system's, of memory Go's collector does not know: nothing moves or frees it
	return unsafe.Slice((*byte)(unsafe.Add(unsafe.Pointer(nil), address)), size), true
}

// commit makes pages of a reserved region usable; they read as zero.
func commit(pages []byte) bool {
	_, err := windows.VirtualAlloc(base(pages), uintptr(len(pages)), windows.MEM_COMMIT, windows.PAGE_READWRITE)

	return err == nil
}

// release gives back a region reserve returned. Its failure has nobody to
// hear of it: wazero frees a memory without asking how it went.
func release(region []byte) {
	_ = windows.VirtualFree(base(region), 0, windows.MEM_RELEASE)
}

// base is the address of a region, as the system's calls take it.
func base(region []byte) uintptr {
	// #nosec G103 -- an address handed to the system, of memory the system gave
	return uintptr(unsafe.Pointer(unsafe.SliceData(region)))
}
