package graphviz_test

import (
	"errors"
	"slices"
	"testing"

	graphviz "github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/cgraph"
	"github.com/forkcloser/go-graphviz/internal/wasm"
)

// attributesOf returns the names of the attributes graph declares for a kind
// of object, in the order NextAttr gives them.
func attributesOf(t *testing.T, graph *cgraph.Graph, kind cgraph.ObjectTag) []string {
	t.Helper()

	var names []string

	for sym, err := graph.NextAttr(kind, nil); sym != nil; sym, err = graph.NextAttr(kind, sym) {
		if err != nil {
			t.Fatal(err)
		}

		names = append(names, sym.Name())
	}

	return names
}

// Attr and NextAttr take the kind of object by its name. They took an int,
// which the named kinds are not: a call with one did not compile, and
// nothing took an ObjectTag. An edge has one set of attributes: EDGE,
// OUTEDGE and INEDGE name it.
func TestAnAttributeIsDeclaredForANamedKind(t *testing.T) {
	graph, err := graphviz.ParseBytes([]byte("digraph { a -> b }"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, graph.Close) })

	for name, kind := range map[string]cgraph.ObjectTag{
		"graphs": cgraph.GRAPH, "nodes": cgraph.NODE, "edges": cgraph.EDGE,
		"out edges": cgraph.OUTEDGE, "in edges": cgraph.INEDGE,
	} {
		attribute := "declared for " + name

		declared, err := graph.Attr(kind, attribute, "its default")
		if err != nil || declared == nil {
			t.Fatalf("Attr for %s: %v, %v", name, declared, err)
		}

		if declared.Kind() != kind {
			t.Errorf("the attribute declared for %s says the kind %d, want %d", name, declared.Kind(), kind)
		}

		if !slices.Contains(attributesOf(t, graph, declared.Kind()), attribute) {
			t.Errorf("NextAttr for %s does not list %q, which Attr declared for them", name, attribute)
		}
	}

	edges := attributesOf(t, graph, cgraph.EDGE)
	for _, attribute := range []string{"declared for edges", "declared for out edges", "declared for in edges"} {
		if !slices.Contains(edges, attribute) {
			t.Errorf("the attributes of an edge are %q, without %q", edges, attribute)
		}
	}

	for name, kind := range map[string]cgraph.ObjectTag{"graphs": cgraph.GRAPH, "nodes": cgraph.NODE} {
		if attributes := attributesOf(t, graph, kind); slices.Contains(attributes, "declared for edges") {
			t.Errorf("the attributes of %s are %q, with one declared for edges", name, attributes)
		}
	}
}

// Graphviz reads the attributes of a kind it does not know through a null
// pointer: Attr given the int 7 trapped the module, which ends Graphviz for
// the process, and NextAttr listed nothing with no error. A kind that is
// none of the five is cgraph.ErrUnknownKind, and the module is not entered.
// A handle with no object is asked first: its methods are
// cgraph.ErrNotAnObject whatever they are given.
//
// The test runs in a process of its own: a call that traps the module would
// take every test after it in the package.
func TestAKindThatIsNoKindIsAnError(t *testing.T) {
	if !alone(t) {
		return
	}

	graph, err := graphviz.ParseBytes([]byte("digraph { a -> b }"))
	if err != nil {
		t.Fatal(err)
	}

	sub, err := graph.CreateSubGraphByName("s")
	if err != nil {
		t.Fatal(err)
	}

	for _, kind := range []cgraph.ObjectTag{-1, 4, 7} {
		if declared, err := graph.Attr(kind, "declared", "for nothing"); !errors.Is(err, cgraph.ErrUnknownKind) {
			t.Errorf("Attr for the kind %d: %v, %v, want ErrUnknownKind", kind, declared, err)
		}

		if first, err := graph.NextAttr(kind, nil); !errors.Is(err, cgraph.ErrUnknownKind) {
			t.Errorf("NextAttr for the kind %d: %v, %v, want ErrUnknownKind", kind, first, err)
		}

		if _, err := graph.NodeNum(); err != nil {
			t.Fatalf("after the kind %d the module no longer answers: %v", kind, err)
		}
	}

	if err := graph.Close(); err != nil {
		t.Error(err)
	}

	for name, gone := range map[string]*cgraph.Graph{
		"a closed graph": graph, "a subgraph of a closed graph": sub, "an empty handle": new(cgraph.Graph),
	} {
		if declared, err := gone.Attr(7, "declared", "for nothing"); !errors.Is(err, cgraph.ErrNotAnObject) {
			t.Errorf("Attr of %s for the kind 7: %v, %v, want ErrNotAnObject", name, declared, err)
		}

		if first, err := gone.NextAttr(7, nil); !errors.Is(err, cgraph.ErrNotAnObject) {
			t.Errorf("NextAttr of %s for the kind 7: %v, %v, want ErrNotAnObject", name, first, err)
		}
	}
}

// The kinds are constants here, and the module's own numbers there: they are
// the same numbers.
func TestTheKindsAreTheModules(t *testing.T) {
	for name, kinds := range map[string][2]int{
		"GRAPH":   {int(cgraph.GRAPH), int(wasm.GRAPH)},
		"NODE":    {int(cgraph.NODE), int(wasm.NODE)},
		"OUTEDGE": {int(cgraph.OUTEDGE), int(wasm.OUT_EDGE)},
		"INEDGE":  {int(cgraph.INEDGE), int(wasm.IN_EDGE)},
		"EDGE":    {int(cgraph.EDGE), int(wasm.EDGE)},
	} {
		if kinds[0] != kinds[1] {
			t.Errorf("cgraph.%s is %d, and the module's is %d", name, kinds[0], kinds[1])
		}
	}
}
