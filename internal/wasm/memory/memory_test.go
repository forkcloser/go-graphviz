package memory_test

import (
	"math"
	"testing"
	"unsafe"

	"github.com/forkcloser/go-graphviz/internal/wasm/memory"
)

const page = 1 << 16

// A memory grows where it is: the bytes it had are at the address they were
// at, the new ones read as zero and take a write, and a GiB of them nothing
// wrote to is no GiB the test waits for. Past its maximum it does not grow.
func TestAMemoryGrowsWhereItIs(t *testing.T) {
	const limit uint64 = 1<<32 - page

	if uint64(math.MaxInt) < limit {
		t.Skip("no address space for a module's maximum where an int is 32 bits")
	}

	linear := memory.Allocator().Allocate(0, limit)
	defer linear.Free()

	first := linear.Reallocate(page)
	if len(first) != page {
		t.Fatalf("a memory of one page is %d bytes", len(first))
	}

	first[0], first[page-1] = 1, 2

	grown := linear.Reallocate(1 << 30)
	if len(grown) != 1<<30 {
		t.Fatalf("a memory grown to a GiB is %d bytes", len(grown))
	}

	if unsafe.SliceData(grown) != unsafe.SliceData(first) {
		t.Error("the memory moved when it grew")
	}

	if grown[0] != 1 || grown[page-1] != 2 {
		t.Errorf("the first page reads %d and %d after the growth, want 1 and 2", grown[0], grown[page-1])
	}

	if grown[page] != 0 || grown[1<<30-1] != 0 {
		t.Errorf("the new bytes read %d and %d, want zeros", grown[page], grown[1<<30-1])
	}

	grown[1<<30-1] = 3

	if whole := linear.Reallocate(limit); uint64(len(whole)) != limit || whole[1<<30-1] != 3 {
		t.Errorf("a memory grown to its maximum is %d bytes", len(whole))
	}

	if past := linear.Reallocate(limit + page); past != nil {
		t.Errorf("a memory grew past its maximum, to %d bytes", len(past))
	}
}

// A maximum that cannot be reserved leaves a memory that grows as a slice
// does: it keeps what it held. No system has 2^62 bytes of address space
// to reserve.
func TestAMaximumThatCannotBeReservedIsASlice(t *testing.T) {
	linear := memory.Allocator().Allocate(0, 1<<62)
	defer linear.Free()

	first := linear.Reallocate(page)
	if len(first) != page {
		t.Fatalf("a memory of one page is %d bytes", len(first))
	}

	first[0], first[page-1] = 1, 2

	grown := linear.Reallocate(64 * page)
	if len(grown) != 64*page {
		t.Fatalf("a memory grown to 64 pages is %d bytes", len(grown))
	}

	if grown[0] != 1 || grown[page-1] != 2 || grown[page] != 0 || grown[64*page-1] != 0 {
		t.Error("the memory did not keep its first page, or its new bytes are not zeros")
	}
}
