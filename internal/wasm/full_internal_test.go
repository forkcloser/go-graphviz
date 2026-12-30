//go:build unix

package wasm

import (
	"errors"
	"strconv"
	"syscall"
	"testing"

	"github.com/tetratelabs/wazero/experimental"
)

// mapped is a module's memory in one mapping of all its addresses: the
// system commits a page of it when the module first writes there.
type mapped struct{ region []byte }

func (m *mapped) Reallocate(size uint64) []byte {
	if size > uint64(len(m.region)) {
		return nil
	}

	return m.region[:size:size]
}

func (m *mapped) Free() { _ = syscall.Munmap(m.region) }

// A module that is full refuses an allocation and goes on: malloc returns
// null, which is ErrOutOfMemory. With no maximum its memory grew to 2^32
// bytes, where the address past the last byte is 0, and malloc went outside
// it.
//
// The module is the test's own, its memory in a mapping. In the slice the
// host keeps a memory in, allocated anew and copied when the memory grows
// past it, a fill costs the process over 7 GiB.
func TestMallocRefusesInAFullModule(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("no mapping is that large where an int is 32 bits")
	}

	// A variable: as a constant the length overflows an int of 32 bits, and
	// the file does not compile there.
	whole := uint64(1) << 32

	region, err := syscall.Mmap(
		-1,
		0,
		int(whole),
		syscall.PROT_READ|syscall.PROT_WRITE,
		syscall.MAP_ANON|syscall.MAP_PRIVATE,
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := experimental.WithMemoryAllocator(t.Context(), experimental.MemoryAllocatorFunc(
		func(_, _ uint64) experimental.LinearMemory {
			return &mapped{region: region}
		},
	))

	full := newWasmModule()
	if err = full.load(ctx, wasmFile); err != nil {
		_ = syscall.Munmap(region)

		t.Fatal(err)
	}

	// Closing the module unmaps its memory.
	defer func() { _ = full.mod.Close(ctx) }()

	pages := func() uint32 {
		count, _ := full.mod.Memory().Grow(0)

		return count
	}

	var blocks []uint64

	for size := uint64(1) << 30; size >= 8; size >>= 1 {
		for {
			block, refused := full.malloc(t.Context(), size)
			if errors.Is(refused, ErrOutOfMemory) {
				break
			}

			if refused != nil {
				t.Fatalf("malloc(%d) with %d pages: %v", size, pages(), refused)
			}

			blocks = append(blocks, block)
		}
	}

	if len(blocks) == 0 {
		t.Fatal("malloc took no block")
	}

	if got := pages(); got != 1<<16-1 {
		t.Errorf("the full module has %d pages, want %d", got, 1<<16-1)
	}

	block, err := full.malloc(t.Context(), 8)
	if !errors.Is(err, ErrOutOfMemory) {
		t.Fatalf("malloc(8) in the full module = %d, %v; want ErrOutOfMemory", block, err)
	}

	if err = full.free(t.Context(), blocks[len(blocks)-1]); err != nil {
		t.Fatal(err)
	}

	block, err = full.malloc(t.Context(), 8)
	if err != nil || block == 0 {
		t.Fatalf("malloc(8) once a block is freed = %d, %v", block, err)
	}
}
