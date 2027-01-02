package wasm

import (
	"context"
	"errors"
	"fmt"
	"unsafe"
)

// LoadModule loads blob into a fresh module the way the package does at
// import, for tests of a load that fails.
func LoadModule(ctx context.Context, blob []byte) (*WasmModule, error) {
	m := newWasmModule()
	m.initErr = m.load(ctx, blob)

	return m, m.initErr
}

// Trap makes the package's module trap, for tests of what follows one: a
// field is read through a pointer outside the module's memory. The module
// is the process's, so the test runs it in a process of its own.
func Trap(ctx context.Context) error {
	_, err := mod.getField(ctx, "Color_rgba_double", uint64(mod.mod.Memory().Size())+1<<20)

	return err
}

// FailedModule is a module whose load failed with err.
func FailedModule(err error) *WasmModule {
	m := newWasmModule()
	m.initErr = err

	return m
}

// CallExport calls an exported function of m.
func (m *WasmModule) CallExport(ctx context.Context, name string) error {
	_, err := m.invoke(ctx, name)

	return err
}

// ReadWord reads a 32-bit word of m's memory.
func (m *WasmModule) ReadWord(ctx context.Context, addr uint64) error {
	_, err := m.readU32(ctx, addr)

	return err
}

// Where textspan_t (Graphviz's lib/common/textspan.h) keeps its layout
// pointer and the function that frees it, in wasm32: after the str and font
// pointers. The test reads them to check the bridge's clearLayout.
const (
	textspanLayout     = 8
	textspanFreeLayout = 12
)

// TextspanLayoutWords reads the layout and free_layout words of a span.
func TextspanLayoutWords(ctx context.Context, span *Textspan) (layout, freeLayout uint64, err error) {
	if layout, err = mod.readU32(ctx, span.getPtr()+textspanLayout); err != nil {
		return 0, 0, err
	}

	freeLayout, err = mod.readU32(ctx, span.getPtr()+textspanFreeLayout)

	return layout, freeLayout, err
}

// TextspanAfterLayout reads the eight bytes after a span's free_layout
// word, where textspan_t keeps yoffset_layout.
func TextspanAfterLayout(ctx context.Context, span *Textspan) ([]byte, error) {
	return mod.read(ctx, span.getPtr()+textspanFreeLayout+4, 8)
}

// FillTextspanLayout writes ones over a span's layout and free_layout words,
// as an uninitialized span holds garbage there.
func FillTextspanLayout(span *Textspan) {
	base := uint32(span.getPtr())
	mod.mod.Memory().WriteUint32Le(base+textspanLayout, ^uint32(0))
	mod.mod.Memory().WriteUint32Le(base+textspanFreeLayout, ^uint32(0))
}

// PoisonNullPage writes ones over the module's first eight bytes, where a
// read through a NULL pointer lands, and returns what restores them.
func PoisonNullPage() func() {
	memory := mod.mod.Memory()
	saved, _ := memory.Read(0, 8)
	saved = append([]byte(nil), saved...)

	memory.Write(0, []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff})

	return func() { memory.Write(0, saved) }
}

// Fill takes the memory the module has and all it can grow by, and returns
// spare blocks of eight bytes, taken first, for a test to free when it needs
// room. No two of them are neighbours: freeing them leaves room for blocks
// of their size and for nothing larger. After them it takes blocks of a
// GiB, then of half the size each time malloc refuses one, until malloc
// refuses eight bytes. The blocks are not written to. The module is the
// process's: the test runs in a process of its own.
//
// It fills no memory that moves when it grows: that one is a slice the host
// allocates anew and copies, and filling it costs the process several times
// the module's 4 GiB.
func Fill(ctx context.Context, spare int) ([]uint64, error) {
	spares := make([]uint64, 0, spare)

	for range spare {
		block, err := mod.malloc(ctx, 8)
		if err != nil {
			return nil, err
		}

		spares = append(spares, block)

		if _, err := mod.malloc(ctx, 8); err != nil {
			return nil, err
		}
	}

	before, pages := memoryAddress(), Pages()

	if _, err := mod.malloc(ctx, 1<<24); err != nil {
		return nil, err
	}

	if Pages() == pages || memoryAddress() != before {
		return nil, fmt.Errorf("%w: from %d pages at %p to %d at %p",
			errNotReserved, pages, before, Pages(), memoryAddress())
	}

	for size := uint64(1) << 30; size >= 8; size >>= 1 {
		for {
			_, err := mod.malloc(ctx, size)
			if errors.Is(err, ErrOutOfMemory) {
				break
			}

			if err != nil {
				return nil, fmt.Errorf("malloc(%d) with %d pages: %w", size, Pages(), err)
			}
		}
	}

	return spares, nil
}

// errNotReserved is Fill's refusal of a memory that moved when it grew, or
// did not grow.
var errNotReserved = errors.New("the module's memory is not in reserved address space")

// memoryAddress is where the module's memory is in the process.
func memoryAddress() *byte {
	view, _ := mod.mod.Memory().Read(0, 1)

	return unsafe.SliceData(view)
}

// Pages is the module's memory size in 64 KiB pages.
func Pages() uint32 {
	pages, _ := mod.mod.Memory().Grow(0)

	return pages
}

// NullPage reads the module's first eight bytes.
func NullPage() []byte {
	view, _ := mod.mod.Memory().Read(0, 8)

	return append([]byte(nil), view...)
}

// ReadWord reads a 32-bit word of the package's module through the helper
// the bindings read memory with.
func ReadWord(ctx context.Context, addr uint64) error {
	_, err := mod.readU32(ctx, addr)

	return err
}
