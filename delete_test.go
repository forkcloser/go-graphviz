package graphviz_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/cgraph"
)

const deleteSource = `digraph { subgraph s { subgraph inner { a } } b; c; a -> b; b -> c }`

// counts is the nodes, edges and subgraphs a graph has.
func counts(t *testing.T, g *cgraph.Graph) [3]int {
	t.Helper()

	nodes, err := g.NodeNum()
	if err != nil {
		t.Fatal(err)
	}

	edges, err := g.EdgeNum()
	if err != nil {
		t.Fatal(err)
	}

	subgraphs, err := g.SubGraphNum()
	if err != nil {
		t.Fatal(err)
	}

	return [3]int{nodes, edges, subgraphs}
}

// deleteGraph is a graph parsed from deleteSource, closed with the test.
func deleteGraph(t *testing.T) *cgraph.Graph {
	t.Helper()

	g, err := graphviz.ParseBytes([]byte(deleteSource))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	return g
}

func nodeNamed(t *testing.T, g *cgraph.Graph, name string) *cgraph.Node {
	t.Helper()

	n, err := g.NodeByName(name)
	if err != nil || n == nil {
		t.Fatalf("no node %s: %v", name, err)
	}

	return n
}

func subgraphNamed(t *testing.T, g *cgraph.Graph, name string) *cgraph.Graph {
	t.Helper()

	s, err := g.SubGraphByName(name)
	if err != nil || s == nil {
		t.Fatalf("no subgraph %s: %v", name, err)
	}

	return s
}

// Delete, and the three calls named after what they delete, take out of the
// graph what it has and say so. Delete handed the module nothing for a node,
// an edge or a subgraph of this package and deleted none; DeleteNode and
// DeleteEdge deleted and returned false; DeleteSubGraph took the subgraph
// out of its parent, returned an error and left it in the module.
func TestDeleteTakesOutWhatTheGraphHas(t *testing.T) {
	t.Parallel()

	t.Run("Delete of a node", func(t *testing.T) {
		t.Parallel()

		g := deleteGraph(t)

		if err := g.Delete(nodeNamed(t, g, "b")); err != nil {
			t.Fatalf("Delete: %v", err)
		}

		if got, want := counts(t, g), [3]int{2, 0, 1}; got != want {
			t.Errorf("nodes, edges, subgraphs: %v, want %v: b is gone with its two edges", got, want)
		}
	})

	t.Run("Delete of an edge", func(t *testing.T) {
		t.Parallel()

		g := deleteGraph(t)

		edge, err := g.FirstOut(nodeNamed(t, g, "a"))
		if err != nil || edge == nil {
			t.Fatalf("no edge out of a: %v", err)
		}

		if err := g.Delete(edge); err != nil {
			t.Fatalf("Delete: %v", err)
		}

		if got, want := counts(t, g), [3]int{3, 1, 1}; got != want {
			t.Errorf("nodes, edges, subgraphs: %v, want %v", got, want)
		}
	})

	t.Run("Delete of a subgraph", func(t *testing.T) {
		t.Parallel()

		g := deleteGraph(t)

		if err := g.Delete(subgraphNamed(t, g, "s")); err != nil {
			t.Fatalf("Delete: %v", err)
		}

		if got, want := counts(t, g), [3]int{3, 2, 0}; got != want {
			t.Errorf("nodes, edges, subgraphs: %v, want %v: the subgraph is gone and its node stays", got, want)
		}
	})

	t.Run("DeleteNode", func(t *testing.T) {
		t.Parallel()

		g := deleteGraph(t)

		if had, err := g.DeleteNode(nodeNamed(t, g, "c")); err != nil || !had {
			t.Fatalf("DeleteNode: %v, %v; want true and no error", had, err)
		}

		if got, want := counts(t, g), [3]int{2, 1, 1}; got != want {
			t.Errorf("nodes, edges, subgraphs: %v, want %v", got, want)
		}
	})

	t.Run("DeleteNode from a subgraph", func(t *testing.T) {
		t.Parallel()

		g := deleteGraph(t)
		s := subgraphNamed(t, g, "s")

		if had, err := s.DeleteNode(nodeNamed(t, g, "a")); err != nil || !had {
			t.Fatalf("DeleteNode: %v, %v; want true and no error", had, err)
		}

		if got, want := counts(t, s), [3]int{0, 0, 1}; got != want {
			t.Errorf("the subgraph's nodes, edges, subgraphs: %v, want %v", got, want)
		}

		if got, want := counts(t, g), [3]int{3, 2, 1}; got != want {
			t.Errorf("the root's nodes, edges, subgraphs: %v, want %v: the node left the subgraph alone", got, want)
		}
	})

	t.Run("DeleteEdge", func(t *testing.T) {
		t.Parallel()

		g := deleteGraph(t)

		edge, err := g.FirstOut(nodeNamed(t, g, "b"))
		if err != nil || edge == nil {
			t.Fatalf("no edge out of b: %v", err)
		}

		if had, err := g.DeleteEdge(edge); err != nil || !had {
			t.Fatalf("DeleteEdge: %v, %v; want true and no error", had, err)
		}

		if got, want := counts(t, g), [3]int{3, 1, 1}; got != want {
			t.Errorf("nodes, edges, subgraphs: %v, want %v", got, want)
		}
	})

	t.Run("DeleteSubGraph", func(t *testing.T) {
		t.Parallel()

		g := deleteGraph(t)

		if err := g.DeleteSubGraph(subgraphNamed(t, g, "s")); err != nil {
			t.Fatalf("DeleteSubGraph: %v", err)
		}

		if got, want := counts(t, g), [3]int{3, 2, 0}; got != want {
			t.Errorf("nodes, edges, subgraphs: %v, want %v", got, want)
		}
	})
}

// What the graph does not have is not deleted, and the answer says that it
// has it not: Graphviz's own is a failure with no message.
func TestDeleteLeavesWhatTheGraphHasNot(t *testing.T) {
	t.Parallel()

	g := deleteGraph(t)
	other := deleteGraph(t)
	before, otherBefore := counts(t, g), counts(t, other)

	stranger := nodeNamed(t, other, "b")

	if err := g.Delete(stranger); !errors.Is(err, cgraph.ErrNotInGraph) {
		t.Errorf("Delete of another graph's node returned %v, want cgraph.ErrNotInGraph", err)
	}

	if had, err := g.DeleteNode(stranger); err != nil || had {
		t.Errorf("DeleteNode of another graph's node: %v, %v; want false and no error", had, err)
	}

	strangerEdge, err := other.FirstOut(stranger)
	if err != nil || strangerEdge == nil {
		t.Fatalf("no edge out of the other graph's b: %v", err)
	}

	if had, err := g.DeleteEdge(strangerEdge); err != nil || had {
		t.Errorf("DeleteEdge of another graph's edge: %v, %v; want false and no error", had, err)
	}

	if err := g.DeleteSubGraph(subgraphNamed(t, other, "s")); !errors.Is(err, cgraph.ErrNotInGraph) {
		t.Errorf("DeleteSubGraph of another graph's subgraph returned %v, want cgraph.ErrNotInGraph", err)
	}

	// A node of the root that the subgraph does not have.
	if had, err := subgraphNamed(t, g, "s").DeleteNode(nodeNamed(t, g, "c")); err != nil || had {
		t.Errorf("DeleteNode from a subgraph that has not the node: %v, %v; want false and no error", had, err)
	}

	// A subgraph is deleted from its parent, and Graphviz says so from
	// any other graph it is in.
	inner := subgraphNamed(t, subgraphNamed(t, g, "s"), "inner")
	if err := g.Delete(inner); err == nil || !strings.Contains(err.Error(), "agdelete on wrong graph") {
		t.Errorf("Delete of a subgraph's subgraph returned %v, want Graphviz's report", err)
	}

	// The last three are handles with no object behind them.
	for _, value := range []any{
		nil, "b", 3,
		(*cgraph.Node)(nil), (*cgraph.Edge)(nil), (*cgraph.Graph)(nil),
		&cgraph.Node{}, &cgraph.Edge{}, &cgraph.Graph{},
	} {
		if err := g.Delete(value); !errors.Is(err, cgraph.ErrNotAnObject) {
			t.Errorf("Delete(%#v) returned %v, want cgraph.ErrNotAnObject", value, err)
		}

		if has, err := g.Contains(value); !errors.Is(err, cgraph.ErrNotAnObject) || has {
			t.Errorf("Contains(%#v): %v, %v; want false and cgraph.ErrNotAnObject", value, has, err)
		}
	}

	if _, err := g.DeleteNode(nil); !errors.Is(err, cgraph.ErrNotAnObject) {
		t.Errorf("DeleteNode(nil) returned %v, want cgraph.ErrNotAnObject", err)
	}

	if _, err := g.DeleteEdge(nil); !errors.Is(err, cgraph.ErrNotAnObject) {
		t.Errorf("DeleteEdge(nil) returned %v, want cgraph.ErrNotAnObject", err)
	}

	if err := g.DeleteSubGraph(nil); !errors.Is(err, cgraph.ErrNotAnObject) {
		t.Errorf("DeleteSubGraph(nil) returned %v, want cgraph.ErrNotAnObject", err)
	}

	if _, err := g.DeleteNode(&cgraph.Node{}); !errors.Is(err, cgraph.ErrNotAnObject) {
		t.Errorf("DeleteNode of a handle with no node returned %v, want cgraph.ErrNotAnObject", err)
	}

	if _, err := g.DeleteEdge(&cgraph.Edge{}); !errors.Is(err, cgraph.ErrNotAnObject) {
		t.Errorf("DeleteEdge of a handle with no edge returned %v, want cgraph.ErrNotAnObject", err)
	}

	if got := counts(t, g); got != before {
		t.Errorf("the graph has %v nodes, edges, subgraphs, want %v as before", got, before)
	}

	if got := counts(t, other); got != otherBefore {
		t.Errorf("the other graph has %v nodes, edges, subgraphs, want %v as before", got, otherBefore)
	}
}

// Contains says what the graph has: it said false of everything, the
// module having been handed nothing to look for.
func TestContainsSaysWhatTheGraphHas(t *testing.T) {
	t.Parallel()

	g := deleteGraph(t)
	other := deleteGraph(t)
	s := subgraphNamed(t, g, "s")
	inner := subgraphNamed(t, s, "inner")

	edge, err := g.FirstOut(nodeNamed(t, g, "b"))
	if err != nil || edge == nil {
		t.Fatalf("no edge out of b: %v", err)
	}

	for _, c := range []struct {
		name string
		in   *cgraph.Graph
		obj  any
		want bool
	}{
		{"a node of the graph", g, nodeNamed(t, g, "b"), true},
		{"an edge of the graph", g, edge, true},
		{"a subgraph of the graph", g, s, true},
		{"a subgraph of a subgraph", g, inner, true},
		{"the graph itself", g, g, true},
		{"a node of the subgraph", s, nodeNamed(t, g, "a"), true},
		{"a node the subgraph has not", s, nodeNamed(t, g, "b"), false},
		{"an edge the subgraph has not", s, edge, false},
		{"the graph a subgraph is in", s, g, false},
		{"another graph's node", g, nodeNamed(t, other, "b"), false},
		{"another graph's subgraph", g, subgraphNamed(t, other, "s"), false},
		{"another graph", g, other, false},
	} {
		if has, err := c.in.Contains(c.obj); err != nil || has != c.want {
			t.Errorf("%s: Contains returned %v, %v; want %v", c.name, has, err, c.want)
		}
	}
}

// A subgraph that is deleted leaves nothing in the module. DeleteSubGraph
// took it out of its parent and freed none of it.
func TestADeletedSubgraphLeavesNoMemory(t *testing.T) {
	if !alone(t) {
		return
	}

	g, err := graphviz.ParseBytes([]byte(`digraph { a -> b }`))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	growth := memoryGrowth(20000, func() {
		s, err := g.CreateSubGraphByName("cluster_s")
		if err != nil || s == nil {
			t.Fatalf("no subgraph: %v", err)
		}

		if err := g.DeleteSubGraph(s); err != nil {
			t.Fatal(err)
		}
	})

	if growth != 0 {
		t.Errorf("memory grew %d KiB over 20000 subgraphs made and deleted", growth/1024)
	}
}
