package graphviz_test

import (
	"errors"
	"testing"

	graphviz "github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/cgraph"
	"github.com/forkcloser/go-graphviz/gvc"
)

const objectIDSource = `digraph { subgraph s { a } a -> b; a -> b }`

// unknownID is an ID no object of a test's graph has: every ID read from
// the graph is compared with it.
const unknownID = cgraph.ID(1<<62 + 1)

// A graph, a node and an edge say their ID, and the lookup by that ID finds
// them. Nothing gave an object's ID, so NodeByID, EdgeByID and SubGraphByID
// had nothing to be called with.
func TestAnObjectIsFoundByItsID(t *testing.T) {
	parsed := objectIDGraph(t)
	g, a, b, sub := parsed.root, parsed.a, parsed.b, parsed.sub

	aID, bID := idOf(t, a), idOf(t, b)
	if aID == bID {
		t.Fatalf("the two nodes have the ID %d", aID)
	}

	found, err := g.NodeByID(bID)
	if err != nil || found == nil {
		t.Fatalf("NodeByID of b's ID: %v, %v", found, err)
	}

	if name := nameOf(t, found); name != "b" {
		t.Errorf("NodeByID of b's ID is the node %q, want b", name)
	}

	inSub, err := sub.NodeByID(aID)
	if err != nil || inSub == nil {
		t.Fatalf("NodeByID of a's ID in its subgraph: %v, %v", inSub, err)
	}

	if id := idOf(t, inSub); id != aID {
		t.Errorf("a has the ID %d in its subgraph and %d in the root", id, aID)
	}

	first, err := g.FirstOut(a)
	if err != nil || first == nil {
		t.Fatalf("the first edge: %v, %v", first, err)
	}

	second, err := g.NextOut(first)
	if err != nil || second == nil {
		t.Fatalf("the second edge: %v, %v", second, err)
	}

	firstID, secondID := idOf(t, first), idOf(t, second)
	if firstID == secondID {
		t.Fatalf("the two edges have the ID %d", firstID)
	}

	edge, err := g.EdgeByID(secondID, a, b)
	if err != nil || edge == nil {
		t.Fatalf("EdgeByID of the second edge's ID: %v, %v", edge, err)
	}

	if id := idOf(t, edge); id != secondID {
		t.Errorf("EdgeByID of %d is the edge %d", secondID, id)
	}

	subAgain, err := g.SubGraphByID(idOf(t, sub))
	if err != nil || subAgain == nil {
		t.Fatalf("SubGraphByID of the subgraph's ID: %v, %v", subAgain, err)
	}

	if name := nameOf(t, subAgain); name != "s" {
		t.Errorf("SubGraphByID of the subgraph's ID is the graph %q, want s", name)
	}

	idOf(t, g)

	node, err := g.NodeByID(unknownID)
	if err != nil || node != nil {
		t.Errorf("NodeByID of an ID no node has: %v, %v, want none", node, err)
	}

	edge, err = g.EdgeByID(unknownID, a, b)
	if err != nil || edge != nil {
		t.Errorf("EdgeByID of an ID no edge has: %v, %v, want none", edge, err)
	}

	graph, err := g.SubGraphByID(unknownID)
	if err != nil || graph != nil {
		t.Errorf("SubGraphByID of an ID no subgraph has: %v, %v, want none", graph, err)
	}
}

// A subgraph takes in the node of its root that has the ID given, and
// nothing is made for an ID the root has no node of. The method was named
// CreateNodeByID, and returned no node and no error on a root, which is all
// Graphviz does there.
func TestASubgraphTakesInTheNodeOfAnID(t *testing.T) {
	parsed := objectIDGraph(t)
	g, b, sub := parsed.root, parsed.b, parsed.sub

	countsOf(t, "the subgraph as parsed", sub, 1, 0)

	taken, err := sub.CreateSubNodeByID(idOf(t, b))
	if err != nil || taken == nil {
		t.Fatalf("CreateSubNodeByID of b's ID: %v, %v", taken, err)
	}

	if name := nameOf(t, taken); name != "b" {
		t.Errorf("the subgraph took in the node %q, want b", name)
	}

	countsOf(t, "the subgraph, a node taken in", sub, 2, 0)

	for name, graph := range map[string]*cgraph.Graph{"the root": g, "the subgraph": sub} {
		taken, err = graph.CreateSubNodeByID(unknownID)
		if err != nil || taken != nil {
			t.Errorf("CreateSubNodeByID on %s of an ID no node has: %v, %v, want none", name, taken, err)
		}
	}

	countsOf(t, "the subgraph, after the ID nothing has", sub, 2, 0)
	countsOf(t, "the root", g, 2, 2)
}

// A layout refuses what would be taken in, and an ID no node has is nothing
// to take in: the answer is no node, as without a layout. It was ErrLaidOut,
// for a call that would have changed nothing.
func TestAnIDNoNodeHasIsNoNodeUnderALayoutToo(t *testing.T) {
	ctx := t.Context()

	parsed := objectIDGraph(t)
	g, b, sub := parsed.root, parsed.b, parsed.sub

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	if err = c.Layout(ctx, g, "dot"); err != nil {
		t.Fatalf("Layout: %v", err)
	}

	t.Cleanup(func() {
		closeOrError(t, func() error { return c.FreeLayout(ctx, g) })
	})

	for name, graph := range map[string]*cgraph.Graph{"the root": g, "the subgraph": sub} {
		var taken *cgraph.Node

		taken, err = graph.CreateSubNodeByID(unknownID)
		if err != nil || taken != nil {
			t.Errorf(
				"under a layout, CreateSubNodeByID on %s of an ID no node has: %v, %v, want none",
				name,
				taken,
				err,
			)
		}
	}

	if _, err = sub.CreateSubNodeByID(idOf(t, b)); !errors.Is(err, cgraph.ErrLaidOut) {
		t.Errorf("under a layout, CreateSubNodeByID of b's ID returned %v, want cgraph.ErrLaidOut", err)
	}

	countsOf(t, "the subgraph", sub, 1, 0)
	countsOf(t, "the root", g, 2, 2)
}

// A subgraph takes in the edge of its root that has the ID given, with the
// edge's two nodes, as CreateSubEdge does, and nothing is made for an ID the
// root has no edge of between the two. No method did it: Graphviz 16.1.2 took
// the edge in without the node the subgraph lacked.
func TestASubgraphTakesInTheEdgeOfAnID(t *testing.T) {
	ctx := t.Context()

	g, err := graphviz.ParseBytes([]byte(
		`digraph { subgraph cluster_s { a; b } subgraph cluster_t { c } subgraph cluster_u { } d; a -> c; b -> c; c -> d }`,
	))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	c, d := nodeNamed(t, g, "c"), nodeNamed(t, g, "d")

	edge, err := g.FirstOut(c)
	if err != nil || edge == nil {
		t.Fatalf("the edge out of c: %v, %v", edge, err)
	}

	id := idOf(t, edge)

	// One of the edge's nodes in the subgraph, then neither.
	for name, nodes := range map[string]int{"cluster_t": 1, "cluster_u": 0} {
		into := subgraphNamed(t, g, name)

		countsOf(t, name+" as parsed", into, nodes, 0)

		// The two nodes the other way round are no edge of a directed graph.
		var taken *cgraph.Edge

		taken, err = into.CreateSubEdgeByID(id, d, c)
		if err != nil || taken != nil {
			t.Errorf("CreateSubEdgeByID on %s from the head to the tail: %v, %v, want none", name, taken, err)
		}

		taken, err = into.CreateSubEdgeByID(unknownID, c, d)
		if err != nil || taken != nil {
			t.Errorf("CreateSubEdgeByID on %s of an ID no edge has: %v, %v, want none", name, taken, err)
		}

		countsOf(t, name+", nothing taken in", into, nodes, 0)

		for range 2 {
			taken, err = into.CreateSubEdgeByID(id, c, d)
			if err != nil || taken == nil {
				t.Fatalf("CreateSubEdgeByID on %s of the edge's ID: %v, %v", name, taken, err)
			}

			if got := idOf(t, taken); got != id {
				t.Errorf("%s took in the edge of ID %d, want %d", name, got, id)
			}

			countsOf(t, name+", the edge taken in", into, 2, 1)
		}
	}

	countsOf(t, "the root", g, 4, 3)

	// Under a layout nothing is taken in, and what is there is found.
	gv, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, gv.Close) })

	if err = gv.Layout(ctx, g, "dot"); err != nil {
		t.Fatalf("Layout: %v", err)
	}

	t.Cleanup(func() {
		closeOrError(t, func() error { return gv.FreeLayout(ctx, g) })
	})

	lacks, has := subgraphNamed(t, g, "cluster_s"), subgraphNamed(t, g, "cluster_t")

	if found, err := has.CreateSubEdgeByID(id, c, d); err != nil || found == nil {
		t.Errorf("under a layout, CreateSubEdgeByID of an edge the subgraph has: %v, %v", found, err)
	}

	if _, err := lacks.CreateSubEdgeByID(id, c, d); !errors.Is(err, cgraph.ErrLaidOut) {
		t.Errorf(
			"under a layout, CreateSubEdgeByID of an edge the subgraph lacks returned %v, want cgraph.ErrLaidOut",
			err,
		)
	}

	if none, err := lacks.CreateSubEdgeByID(unknownID, c, d); err != nil || none != nil {
		t.Errorf("under a layout, CreateSubEdgeByID of an ID no edge has: %v, %v, want none", none, err)
	}

	countsOf(t, "cluster_s", lacks, 2, 0)
}

// TestASubgraphTakesInAnUndirectedEdgeFromEitherEnd gives the two nodes of an
// undirected graph's edge the other way round from the way the edge was made:
// it is the same edge.
func TestASubgraphTakesInAnUndirectedEdgeFromEitherEnd(t *testing.T) {
	ctx := t.Context()

	g, err := graphviz.ParseBytes([]byte(`graph { subgraph s { x } subgraph t { y } a -- b }`))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	a, b := nodeNamed(t, g, "a"), nodeNamed(t, g, "b")

	edge, err := g.FirstOut(a)
	if err != nil || edge == nil {
		t.Fatalf("the edge out of a: %v, %v", edge, err)
	}

	id := idOf(t, edge)
	first, second := subgraphNamed(t, g, "s"), subgraphNamed(t, g, "t")

	taken, err := first.CreateSubEdgeByID(unknownID, b, a)
	if err != nil || taken != nil {
		t.Errorf("CreateSubEdgeByID of an ID no edge has: %v, %v, want none", taken, err)
	}

	taken, err = first.CreateSubEdgeByID(id, b, a)
	if err != nil || taken == nil {
		t.Fatalf("CreateSubEdgeByID of the edge's ID, its nodes exchanged: %v, %v", taken, err)
	}

	if got := idOf(t, taken); got != id {
		t.Errorf("s took in the edge of ID %d, want %d", got, id)
	}

	countsOf(t, "s, the edge taken in", first, 3, 1)

	// Under a layout the edge is refused, and taken in once the layout is freed.
	gv, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, gv.Close) })

	if err = gv.Layout(ctx, g, "dot"); err != nil {
		t.Fatalf("Layout: %v", err)
	}

	if _, err = second.CreateSubEdgeByID(id, b, a); !errors.Is(err, cgraph.ErrLaidOut) {
		t.Errorf("under a layout, CreateSubEdgeByID with the nodes exchanged returned %v, want cgraph.ErrLaidOut", err)
	}

	if err = gv.FreeLayout(ctx, g); err != nil {
		t.Fatalf("FreeLayout: %v", err)
	}

	taken, err = second.CreateSubEdgeByID(id, b, a)
	if err != nil || taken == nil {
		t.Fatalf("the layout freed, CreateSubEdgeByID with the nodes exchanged: %v, %v", taken, err)
	}

	countsOf(t, "t, the edge taken in", second, 3, 1)
}

// objectIDParsed is objectIDSource parsed: the graph, its nodes a and b, and
// its subgraph.
type objectIDParsed struct {
	root, sub *cgraph.Graph
	a, b      *cgraph.Node
}

func objectIDGraph(t *testing.T) objectIDParsed {
	t.Helper()

	root, err := graphviz.ParseBytes([]byte(objectIDSource))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, root.Close) })

	a, err := root.NodeByName("a")
	if err != nil || a == nil {
		t.Fatalf("the node a: %v, %v", a, err)
	}

	b, err := root.NodeByName("b")
	if err != nil || b == nil {
		t.Fatalf("the node b: %v, %v", b, err)
	}

	sub, err := root.SubGraphByName("s")
	if err != nil || sub == nil {
		t.Fatalf("the subgraph: %v, %v", sub, err)
	}

	return objectIDParsed{root: root, sub: sub, a: a, b: b}
}

// nameOf returns the name of a graph or a node.
func nameOf(t *testing.T, object interface{ Name() (string, error) }) string {
	t.Helper()

	name, err := object.Name()
	if err != nil {
		t.Fatal(err)
	}

	return name
}

// idOf returns the ID of a graph, a node or an edge, which is not the one no
// object has.
func idOf(t *testing.T, object interface{ ID() (cgraph.ID, error) }) cgraph.ID {
	t.Helper()

	id, err := object.ID()
	if err != nil {
		t.Fatal(err)
	}

	if id == unknownID {
		t.Fatalf("an object has the ID %d, which the test takes for unknown", id)
	}

	return id
}

// countsOf holds a graph to its numbers of nodes and edges.
func countsOf(t *testing.T, what string, graph *cgraph.Graph, nodes, edges int) {
	t.Helper()

	if got, err := graph.NodeNum(); err != nil || got != nodes {
		t.Errorf("%s has %d nodes (%v), want %d", what, got, err, nodes)
	}

	if got, err := graph.EdgeNum(); err != nil || got != edges {
		t.Errorf("%s has %d edges (%v), want %d", what, got, err, edges)
	}
}
