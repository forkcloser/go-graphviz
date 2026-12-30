// Package memory holds a WebAssembly module's memory for wazero in address
// space reserved once, where wazero by itself holds it in a Go slice.
package memory

import (
	"math"
	"os"

	"github.com/tetratelabs/wazero/experimental"
)

// Allocator gives wazero a module's memory at an address that does not
// change: the module's maximum is reserved as address space when the module
// is made, and the pages are made usable as the memory grows. wazero's own
// memory is a slice it appends to, allocated anew and copied when the memory
// grows past it, and a module that grew to its end cost the process several
// times its size.
//
// Where the maximum cannot be reserved (a process with a limit on its
// address space, one of 32 bits, a system this package has no reservation
// for), the memory is a slice, as wazero's own.
//
// The memory is unmapped when the module is closed: a read of it after that
// is a fault that ends the process, where a read of wazero's own memory gave
// what the slice still held.
func Allocator() experimental.MemoryAllocator {
	return experimental.MemoryAllocatorFunc(allocate)
}

func allocate(_, limit uint64) experimental.LinearMemory {
	if region, ok := reserve(limit); ok {
		return &reserved{region: region}
	}

	return &appended{}
}

// reserved is a module's memory in the address space reserved for its
// maximum. The memory is the first usable bytes of region; a read past them
// is a fault.
type reserved struct {
	region []byte
	usable uint64
}

// Reallocate makes the memory size bytes long, and returns nil when the
// system refuses the pages: the module then sees its memory fail to grow.
func (m *reserved) Reallocate(size uint64) []byte {
	if size > uint64(len(m.region)) {
		return nil
	}

	if size > m.usable {
		// The system makes whole pages usable. A WebAssembly page is 64 KiB,
		// a multiple of the system's, so this rounds nothing for wazero.
		page := uint64(os.Getpagesize()) // #nosec G115 -- a page size is no negative number
		end := min((size+page-1)/page*page, uint64(len(m.region)))

		if !commit(m.region[m.usable:end]) {
			return nil
		}

		m.usable = end
	}

	return m.region[:size:size]
}

// Free gives the address space back.
func (m *reserved) Free() {
	if m.region == nil {
		return
	}

	release(m.region)

	m.region, m.usable = nil, 0
}

// appended is a module's memory in a Go slice, as wazero's own.
type appended struct {
	buffer []byte
}

func (m *appended) Reallocate(size uint64) []byte {
	if size > math.MaxInt {
		return nil
	}

	if held := uint64(len(m.buffer)); size > held {
		m.buffer = append(m.buffer, make([]byte, size-held)...)
	}

	return m.buffer[:size]
}

func (m *appended) Free() {
	m.buffer = nil
}
