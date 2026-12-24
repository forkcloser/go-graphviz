package graphviz_test

import (
	"strings"
	"testing"

	"github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/cgraph"
)

// n.Before(v) moves n to just before v, in the root's walk and in the walk
// of a subgraph that has both, and a node that comes before v already stays
// where it is. It moved v before n: the receiver was given to Graphviz's
// agnodebefore first, which moves its second node.
func TestBeforeMovesTheNodeBeforeTheOther(t *testing.T) {
	g, err := graphviz.ParseBytes([]byte(`digraph G { a; b; c; d; subgraph s { a; c; d } }`))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	s := subgraphNamed(t, g, "s")

	walk := func(graph *cgraph.Graph) string {
		var names strings.Builder

		n, err := graph.FirstNode()
		for n != nil && err == nil {
			names.WriteString(nameOf(t, n))
			n, err = graph.NextNode(n)
		}

		if err != nil {
			t.Fatal(err)
		}

		return names.String()
	}

	if root, sub := walk(g), walk(s); root != "abcd" || sub != "acd" {
		t.Fatalf("as parsed the root walks %q and the subgraph %q, want abcd and acd", root, sub)
	}

	for _, step := range []struct {
		moved, before string
		root, sub     string
	}{
		{"d", "b", "adbc", "adc"},
		{"a", "c", "adbc", "adc"}, // a comes before c already
		{"c", "a", "cadb", "cad"},
		{"b", "d", "cabd", "cad"},
		{"a", "a", "cabd", "cad"},
		{"d", "c", "dcab", "dca"},
	} {
		if err := nodeNamed(t, g, step.moved).Before(nodeNamed(t, g, step.before)); err != nil {
			t.Fatalf("%s.Before(%s) returned %v", step.moved, step.before, err)
		}

		if root, sub := walk(g), walk(s); root != step.root || sub != step.sub {
			t.Errorf("after %s.Before(%s) the root walks %q and the subgraph %q, want %q and %q",
				step.moved, step.before, root, sub, step.root, step.sub)
		}
	}
}
