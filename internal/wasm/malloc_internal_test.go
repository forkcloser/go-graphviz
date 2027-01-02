package wasm

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"
)

// An allocation the module cannot make is ErrOutOfMemory, never the null
// pointer: the bridge would write a string there and overwrite low memory.
// Past 32 bits the size cannot be asked for; just under it, the module's
// malloc refuses and returns null.
func TestMallocOutOfMemory(t *testing.T) {
	for _, size := range []uint64{1 << 33, maxAllocation} {
		p, err := mod.malloc(t.Context(), size)
		if !errors.Is(err, ErrOutOfMemory) {
			t.Errorf("malloc(%d) = %d, %v; want ErrOutOfMemory", size, p, err)
		}
	}

	p, err := mod.malloc(t.Context(), 16)
	if err != nil || p == 0 {
		t.Fatalf("malloc(16) after a refusal = %d, %v", p, err)
	}

	if err := mod.free(t.Context(), p); err != nil {
		t.Fatal(err)
	}
}

// The module's memory stops a page short of 2^32 bytes. At 2^32 the address
// past its last byte is 0, and malloc went outside the memory where it had
// an allocation to refuse.
func TestMemoryStopsAPageShortOfItsAddresses(t *testing.T) {
	const want = 1<<16 - 1

	if pages, declared := mod.mod.Memory().Definition().Max(); !declared || pages != want {
		t.Errorf("the module's memory has a maximum of %d pages (declared: %t), want %d", pages, declared, want)
	}
}

// fullChild marks the process TestMallocRefusesInAFullModule fills the
// module in.
const fullChild = "GO_GRAPHVIZ_FULL_CHILD"

// A module with no memory left refuses an allocation, down to eight bytes,
// and takes one again once a block is freed. With no maximum its memory grew
// to 2^32 bytes, and malloc went outside it.
func TestMallocRefusesInAFullModule(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("where an int is 32 bits the module's memory is a slice, which no test fills")
	}

	if os.Getenv(fullChild) == "" {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()

		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMallocRefusesInAFullModule$", "-test.v")

		cmd.Env = append(os.Environ(), fullChild+"=1")
		cmd.WaitDelay = time.Second

		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("the child: %v\n%s", err, out)
		}

		return
	}

	ctx := t.Context()

	spares, err := Fill(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}

	const want = 1<<16 - 1

	if pages := Pages(); pages != want {
		t.Errorf("the full module has %d pages, want %d", pages, want)
	}

	if p, err := mod.malloc(ctx, 8); !errors.Is(err, ErrOutOfMemory) {
		t.Errorf("malloc(8) in the full module = %d, %v; want ErrOutOfMemory", p, err)
	}

	if err := mod.free(ctx, spares[0]); err != nil {
		t.Fatal(err)
	}

	if p, err := mod.malloc(ctx, 8); err != nil || p == 0 {
		t.Errorf("malloc(8) after a block was freed = %d, %v", p, err)
	}
}
