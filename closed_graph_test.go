package graphviz_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	graphviz "github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/cgraph"
	"github.com/forkcloser/go-graphviz/gvc"
)

// A handle outlives its object: a graph is closed, a node deleted, and the
// program still holds what it read from them. Every method of such a
// handle used to hand the module the freed address. A second Close of a
// graph trapped the module, which ends Graphviz for the process, and so
// did NodeNum of a closed graph or of its subgraph; the name of a deleted
// node was read from memory that was another object's by then, and a
// setter wrote there.
//
// Closing a root ends every handle read through it: the root's, its
// subgraphs', its nodes' and its edges'. Closing a subgraph, or deleting an
// object, ends the handle that was closed or given to Delete. A handle
// that has ended is one with no object: a method that returns an error
// returns cgraph.ErrNotAnObject, one that has none to return panics with
// it, and the module is not entered. Each method is called here, read from
// the types, and the module asked after each whether it still answers.
//
// The test runs in a process of its own: a method that traps the module
// would take every test after it in the package.
func TestNoMethodOfAHandleWhoseObjectIsFreedEntersTheModule(t *testing.T) {
	if !alone(t) {
		return
	}

	live, err := graphviz.ParseBytes([]byte("digraph { a -> b }"))
	if err != nil {
		t.Fatal(err)
	}

	for name, ended := range endedHandles(t) {
		value := reflect.ValueOf(ended)

		for i := range value.NumMethod() {
			method := name + ": " + value.Type().Elem().Name() + "." + value.Type().Method(i).Name
			returnsError, panicked, returned := callWithZeroArguments(value.Method(i))

			if _, err := live.NodeNum(); err != nil {
				t.Fatalf("%s: the module no longer answers: %v", method, err)
			}

			switch {
			case returnsError && !errors.Is(returned, cgraph.ErrNotAnObject):
				t.Errorf("%s: error %v, panic %v, want the error ErrNotAnObject", method, returned, panicked)
			case !returnsError && !isNotAnObject(panicked):
				t.Errorf("%s: panic %v, want a panic with ErrNotAnObject", method, panicked)
			}
		}
	}

	if err := live.Close(); err != nil {
		t.Error(err)
	}
}

// endedHandles is handles whose object was freed, each by the way it ended.
func endedHandles(t *testing.T) map[string]any {
	t.Helper()

	const text = "digraph { a -> b; subgraph s { c -> d } }"

	parse := func() (*cgraph.Graph, *cgraph.Graph, *cgraph.Node, *cgraph.Edge) {
		root, err := graphviz.ParseBytes([]byte(text))
		if err != nil {
			t.Fatal(err)
		}

		sub, err := root.SubGraphByName("s")
		if err != nil || sub == nil {
			t.Fatalf("the subgraph: %v, %v", sub, err)
		}

		node, err := root.NodeByName("a")
		if err != nil || node == nil {
			t.Fatalf("the node: %v, %v", node, err)
		}

		edge, err := root.FirstOut(node)
		if err != nil || edge == nil {
			t.Fatalf("the edge: %v, %v", edge, err)
		}

		return root, sub, node, edge
	}

	closed := func(graph *cgraph.Graph) {
		if err := graph.Close(); err != nil {
			t.Fatal(err)
		}
	}

	deleted := func(graph *cgraph.Graph, object any) {
		if err := graph.Delete(object); err != nil {
			t.Fatal(err)
		}
	}

	ended := map[string]any{}

	// A root closed, and what was read through it before.
	root, sub, node, edge := parse()
	parent, another := sub.Parent(), node.Root()

	closed(root)

	ended["a closed root"] = root
	ended["the subgraph of a closed root"] = sub
	ended["the node of a closed root"] = node
	ended["the edge of a closed root"] = edge
	ended["a closed root read from its subgraph"] = parent
	ended["a closed root read from its node"] = another

	// A root that was opened, not parsed.
	opened, err := cgraph.Open("opened", cgraph.Directed)
	if err != nil {
		t.Fatal(err)
	}

	made, err := opened.CreateNodeByName("n")
	if err != nil {
		t.Fatal(err)
	}

	closed(opened)

	ended["a closed root that was opened"] = opened
	ended["the node of a closed root that was opened"] = made

	// A subgraph closed, an edge and a node deleted from the root, and a
	// subgraph deleted from its parent, in roots that live on.
	root, sub, _, _ = parse()
	closed(sub)

	ended["a closed subgraph"] = sub

	root2, sub2, node2, edge2 := parse()
	deleted(root2, edge2)
	deleted(root2, node2)
	deleted(root2, sub2)

	ended["a deleted edge"] = edge2
	ended["a deleted node"] = node2
	ended["a deleted subgraph"] = sub2

	t.Cleanup(func() {
		closed(root)
		closed(root2)
	})

	return ended
}

// A layout or a render of a graph that was closed is cgraph.ErrNotAnObject,
// from gvc as from this package, nothing is written, and FreeLayout of it
// frees nothing and returns nil: a function that defers its FreeLayout
// before its Close returns as it did. Render, RenderImage and
// RenderFilename of this package trapped the module on a closed graph, as
// gvc's Layout did.
//
// The test runs in a process of its own, for that trap.
func TestALayoutOrARenderOfAClosedGraphIsAnError(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	g, err := graphviz.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	for name, graph := range closedGraphs(t, c) {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer

			file := filepath.Join(t.TempDir(), "out.svg")

			for call, do := range layoutAndRendersOf(ctx, c, g, graph, &out, file) {
				if got := do(); !errors.Is(got, cgraph.ErrNotAnObject) {
					t.Errorf("%s: %v, want %v", call, got, cgraph.ErrNotAnObject)
				}
			}

			if out.Len() != 0 {
				t.Errorf("%d bytes were written for a closed graph", out.Len())
			}

			if _, statErr := os.Stat(file); !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("a file was written for a closed graph: %v", statErr)
			}

			if freeErr := c.FreeLayout(ctx, graph); freeErr != nil {
				t.Errorf("gvc FreeLayout: %v, want nil", freeErr)
			}
		})
	}

	// The instance renders after them.
	graph, err := graphviz.ParseBytes([]byte("digraph { a -> b }"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, graph.Close) })

	var out bytes.Buffer
	if err := g.Render(ctx, graph, graphviz.SVG, &out); err != nil || out.Len() == 0 {
		t.Errorf("a render after them: %d bytes, %v", out.Len(), err)
	}
}

// closedGraphs is graphs that were closed, each by what came before.
func closedGraphs(t *testing.T, c *gvc.Context) map[string]*cgraph.Graph {
	t.Helper()

	ctx := t.Context()

	parse := func() *cgraph.Graph {
		graph, err := graphviz.ParseBytes([]byte("digraph { a -> b; subgraph s { c -> d } }"))
		if err != nil {
			t.Fatal(err)
		}

		return graph
	}

	closed := map[string]*cgraph.Graph{}

	root := parse()
	closeOrError(t, root.Close)

	closed["a closed root"] = root

	// A root may be closed with its layout on.
	laidOut := parse()
	if err := c.Layout(ctx, laidOut, "dot"); err != nil {
		t.Fatal(err)
	}

	closeOrError(t, laidOut.Close)

	closed["a root laid out, then closed"] = laidOut

	// Another graph is the one laid out last.
	before, other := parse(), parse()
	closeOrError(t, before.Close)

	if err := c.Layout(ctx, other, "dot"); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := c.FreeLayout(ctx, other); err != nil {
			t.Error(err)
		}

		closeOrError(t, other.Close)
	})

	closed["a closed root, another graph laid out since"] = before

	parent := parse()

	sub, err := parent.SubGraphByName("s")
	if err != nil || sub == nil {
		t.Fatalf("the subgraph: %v, %v", sub, err)
	}

	closeOrError(t, sub.Close)
	t.Cleanup(func() { closeOrError(t, parent.Close) })

	closed["a closed subgraph"] = sub

	return closed
}

// A node deleted from a subgraph stays in the root, and its handle with it.
func TestANodeDeletedFromASubgraphKeepsItsHandle(t *testing.T) {
	root, err := graphviz.ParseBytes([]byte("digraph { subgraph s { c } }"))
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()

	sub, err := root.SubGraphByName("s")
	if err != nil {
		t.Fatal(err)
	}

	node, err := root.NodeByName("c")
	if err != nil {
		t.Fatal(err)
	}

	if err := sub.Delete(node); err != nil {
		t.Fatal(err)
	}

	if name, err := node.Name(); err != nil || name != "c" {
		t.Errorf("the node after it left the subgraph: %q, %v, want c", name, err)
	}
}
