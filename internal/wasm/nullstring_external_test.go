package wasm_test

import (
	"testing"

	"github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/internal/wasm"
)

// A string Graphviz answers with NULL is read as empty, whatever lies at
// address 0: the bridge took its length from address 0 on, which held zero
// by luck, and handed out what lay there. The value of an attribute that is
// not there is such a string.
func TestNullStringResult(t *testing.T) {
	graph, err := graphviz.ParseBytes([]byte(`digraph { a -> b }`))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = graph.Close() })

	node, err := graph.NodeByName("a")
	if err != nil {
		t.Fatal(err)
	}

	restore := wasm.PoisonNullPage()
	defer restore()

	if got := graph.GetStr("nosuch"); got != "" {
		t.Errorf("a graph's attribute that is not there reads %q with ones at address 0", got)
	}

	if got := node.GetStr("nosuch"); got != "" {
		t.Errorf("a node's attribute that is not there reads %q with ones at address 0", got)
	}
}
