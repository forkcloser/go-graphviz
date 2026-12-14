//go:build unix

package graphviz_test

import (
	"errors"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	graphviz "github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/cgraph"
)

// The module's addresses are 32 bits: a value it has no room for is
// graphviz.ErrOutOfMemory, which a caller can match, the graph is as it
// was and the module has kept nothing of the call.
//
// The value is 4 GiB of address space mapped with no access: a read or a
// write of it faults. A slice of Go's own memory would not do: the runtime
// clears one whole when it makes it of address space it has used before.
func TestAValuePastTheModulesMemoryIsOutOfMemory(t *testing.T) {
	if !alone(t) {
		return
	}

	size := uint64(1)<<32 - 1
	if uint64(int(size)) != size {
		t.Skip("no value is that large where an int is 32 bits")
	}

	graph, err := graphviz.ParseBytes([]byte("digraph { a -> b }"))
	if err != nil {
		t.Fatal(err)
	}

	backing, err := syscall.Mmap(-1, 0, int(size), syscall.PROT_NONE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		t.Fatal(err)
	}

	value := unsafe.String(unsafe.SliceData(backing), len(backing))

	declared, err := graph.Attr(graphviz.NODE, "tooltip", value)
	if !errors.Is(err, graphviz.ErrOutOfMemory) || !errors.Is(err, cgraph.ErrOutOfMemory) || declared != nil {
		t.Fatalf("Attr with a value of %d bytes: %v, %v, want ErrOutOfMemory", size, declared, err)
	}

	if _, err = graph.CreateNodeByName(value); !errors.Is(err, graphviz.ErrOutOfMemory) {
		t.Errorf("CreateNodeByName with a name of %d bytes: %v, want ErrOutOfMemory", size, err)
	}

	if nodes, err := graph.NodeNum(); err != nil || nodes != 2 {
		t.Errorf("after them the graph has %d nodes, %v, want its 2", nodes, err)
	}

	// The name is copied into the module before the value is refused, and
	// long enough that 2000 copies left there would not fit in its spare room.
	name := strings.Repeat("n", 1<<12)

	if grown := memoryGrowth(2000, func() { _, _ = graph.Attr(graphviz.NODE, name, value) }); grown != 0 {
		t.Errorf("the module's memory grew by %d bytes over 2000 calls it refused", grown)
	}

	if err := syscall.Munmap(backing); err != nil {
		t.Error(err)
	}

	if err := graph.Close(); err != nil {
		t.Error(err)
	}
}
