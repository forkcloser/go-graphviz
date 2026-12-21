package graphviz_test

import (
	"errors"
	"reflect"
	"testing"

	graphviz "github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/cgraph"
	"github.com/forkcloser/go-graphviz/gvc"
)

// The two graphs declare the same attributes, which CopyAttr needs to copy
// from one to the other, bb among them in the second: dot's layout declares
// it in the first. Each has a subgraph s, a node a and an edge out of it,
// which liveObjects reads.
const (
	otherGraphSource = `digraph { label=x; node [color=red]; edge [weight=2]; subgraph s { a } a -> b }`
	otherGraphOther  = `digraph o { label=y; bb=""; node [color=blue]; edge [weight=3]; subgraph s { a; c } a -> c; c -> a }`
)

// Graphviz reads a node, an edge, a subgraph or an attribute it is given as
// belonging to the root of the graph the call is on, without asking. Given
// a node of another graph as its head, CreateEdgeByName made an edge the
// graph counted, to a node it does not have; as its tail, an edge neither
// graph counted, written through a null pointer. SymbolName and
// SetSymbolName of a node, given an attribute of another graph, trapped the
// module, which ends Graphviz for the process. The lookups and the
// iterations answered nothing, with no error.
//
// Each method of a graph, a subgraph, a node and an edge is called here once
// per object argument with the other graph's object in its place, with no
// layout and then under one, and both graphs are counted after each call.
// The error is cgraph.ErrNotInGraph, but for the calls that say what they do
// with such an object: DeleteNode and DeleteEdge answer that the graph did
// not have it, and CopyAttr copies from one root to another. The methods
// are read from the types, so one added later is held to the same.
//
// The test runs in a process of its own: a method that traps the module
// would take every test after it in the package.
func TestAnObjectOfAnotherGraphIsNotInTheGraph(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	live, err := graphviz.ParseBytes([]byte(otherGraphSource))
	if err != nil {
		t.Fatal(err)
	}

	other, err := graphviz.ParseBytes([]byte(otherGraphOther))
	if err != nil {
		t.Fatal(err)
	}

	present, handles := liveObjects(t, live)
	foreign, _ := liveObjects(t, other)

	layouts, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	for _, state := range []string{"no layout", "a layout"} {
		if state == "a layout" {
			if err = layouts.Layout(ctx, live, "dot"); err != nil {
				t.Fatalf("Layout: %v", err)
			}
		}

		for _, handle := range handles {
			for i := range handle.NumMethod() {
				name := handle.Type().Elem().Name() + "." + handle.Type().Method(i).Name
				method := handle.Method(i)

				for position := range method.Type().NumIn() {
					value, isObject := foreign[method.Type().In(position)]
					if !isObject {
						continue
					}

					returned := callWithout(method, position, value, present)

					countsOf(t, name+": the graph", live, 2, 1)
					countsOf(t, name+": the other graph", other, 2, 2)

					if want := errorForAnotherGraphs(name); !errors.Is(returned, want) {
						t.Errorf("%s, argument %d, %s: error %v, want %v", name, position, state, returned, want)
					}
				}
			}
		}

		notInTheGraph(t, state, live, foreign)
	}

	for _, closing := range []func() error{layouts.Close, other.Close, live.Close} {
		if err := closing(); err != nil {
			t.Error(err)
		}
	}
}

// errorForAnotherGraphs is the error of the method of that name given an
// object of another graph: cgraph.ErrNotInGraph, and nil for the calls
// whose answer for such an object is not an error.
func errorForAnotherGraphs(name string) error {
	switch name {
	case "Graph.DeleteNode", "Graph.DeleteEdge", "Graph.CopyAttr", "Node.CopyAttr", "Edge.CopyAttr":
		return nil
	default:
		return cgraph.ErrNotInGraph
	}
}

// notInTheGraph holds the calls that take any object to what they say of
// one of another graph, and an attribute declared in the other graph, which
// no iteration returned, to the error.
func notInTheGraph(t *testing.T, state string, live *cgraph.Graph, foreign map[reflect.Type]reflect.Value) {
	t.Helper()

	for kind, object := range foreign {
		if kind == reflect.TypeFor[*cgraph.Symbol]() {
			continue
		}

		if has, err := live.Contains(object.Interface()); err != nil || has {
			t.Errorf("Contains of the other graph's %s, %s: %v, %v, want false", kind, state, has, err)
		}

		if err := live.Delete(object.Interface()); !errors.Is(err, cgraph.ErrNotInGraph) {
			t.Errorf("Delete of the other graph's %s, %s: %v, want ErrNotInGraph", kind, state, err)
		}
	}

	other, isGraph := reflect.TypeAssert[*cgraph.Graph](foreign[reflect.TypeFor[*cgraph.Graph]()])
	if !isGraph {
		t.Fatal("no graph among the other graph's objects")
	}

	declared, err := other.Attr(int(cgraph.NODE), "shape", "box")
	if err != nil || declared == nil {
		t.Fatalf("declaring an attribute in the other graph: %v, %v", declared, err)
	}

	node, err := live.NodeByName("a")
	if err != nil || node == nil {
		t.Fatalf("the node: %v, %v", node, err)
	}

	if err := node.SetSymbolName(declared, "circle"); !errors.Is(err, cgraph.ErrNotInGraph) {
		t.Errorf("SetSymbolName of an attribute declared in the other graph, %s: %v, want ErrNotInGraph", state, err)
	}

	countsOf(t, "after Contains and Delete, the graph", live, 2, 1)
}
