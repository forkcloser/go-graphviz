package graphviz_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/cgraph"
	"github.com/forkcloser/go-graphviz/gvc"
)

// What these tests hold is the library's doing, not the binding's: each
// failed with an earlier library and is here so that a library that loses
// the fix does not get in.

// walked is the names of a graph's nodes in the order FirstNode and NextNode
// give them.
func walked(t *testing.T, g *cgraph.Graph) string {
	t.Helper()

	var names []string

	n, err := g.FirstNode()
	for n != nil && err == nil {
		var name string

		if name, err = n.Name(); err != nil {
			break
		}

		names = append(names, name)
		n, err = g.NextNode(n)
	}

	if err != nil {
		t.Fatal(err)
	}

	return strings.Join(names, " ")
}

// counted is how many nodes and edges a graph says it has.
func counted(t *testing.T, g *cgraph.Graph) (nodes, edges int) {
	t.Helper()

	nodes, err := g.NodeNum()
	if err != nil {
		t.Fatal(err)
	}

	edges, err = g.EdgeNum()
	if err != nil {
		t.Fatal(err)
	}

	return nodes, edges
}

// subgraphsOf is the subgraphs of a graph, in the order FirstSubGraph and
// NextSubGraph give them.
func subgraphsOf(t *testing.T, g *cgraph.Graph) []*cgraph.Graph {
	t.Helper()

	var subs []*cgraph.Graph

	sub, err := g.FirstSubGraph()
	for sub != nil && err == nil {
		subs = append(subs, sub)
		sub, err = sub.NextSubGraph()
	}

	if err != nil {
		t.Fatal(err)
	}

	return subs
}

// A node a subgraph has is renamed in the subgraph as in the root, and the
// graph closes. Closing it trapped the module: the subgraph kept the node
// under the name it no longer had.
func TestRenamingANodeOfASubgraphKeepsTheGraphWhole(t *testing.T) {
	if !alone(t) {
		return
	}

	for text, subgraphs := range map[string]int{
		`digraph { subgraph s { a } }`:                                            1,
		`digraph { subgraph s { a; b } }`:                                         1,
		`digraph { subgraph s { a } a -> c }`:                                     1,
		`digraph { subgraph cluster_s { a } subgraph cluster_t { a; b } a -> b }`: 2,
	} {
		g, err := graphviz.ParseBytes([]byte(text))
		if err != nil {
			t.Fatal(err)
		}

		a, err := g.NodeByName("a")
		if err != nil || a == nil {
			t.Fatalf("%s: a is %v, %v", text, a, err)
		}

		before := walked(t, g)

		if err := a.ReLabel("renamed"); err != nil {
			t.Fatalf("%s: ReLabel returned %v", text, err)
		}

		if got, want := walked(t, g), strings.Replace(before, "a", "renamed", 1); got != want {
			t.Errorf("%s: the root walks %q, want %q", text, got, want)
		}

		subs := subgraphsOf(t, g)
		if len(subs) != subgraphs {
			t.Fatalf("%s has %d subgraphs, want %d", text, len(subs), subgraphs)
		}

		for _, sub := range subs {
			renamed, err := sub.NodeByName("renamed")
			if err != nil || renamed == nil {
				t.Errorf("%s: the subgraph finds the node by its new name as %v, %v", text, renamed, err)
			}

			if old, err := sub.NodeByName("a"); err != nil || old != nil {
				t.Errorf("%s: the subgraph finds a node by the old name: %v, %v", text, old, err)
			}
		}

		if err := g.Close(); err != nil {
			t.Fatalf("%s: Close returned %v", text, err)
		}
	}
}

// CreateEdgeByName on a subgraph, for an edge its root has under that name,
// takes the edge in with its two nodes, as CreateSubEdge does. The subgraph
// was left with an edge whose head it did not have.
func TestAnEdgeTakenIntoASubgraphByNameBringsItsNodes(t *testing.T) {
	g, err := graphviz.ParseBytes([]byte(`digraph { subgraph cluster_t { c } d; c -> d [key=k] }`))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	sub, err := g.SubGraphByName("cluster_t")
	if err != nil {
		t.Fatal(err)
	}

	c, err := g.NodeByName("c")
	if err != nil {
		t.Fatal(err)
	}

	d, err := g.NodeByName("d")
	if err != nil {
		t.Fatal(err)
	}

	if taken, err := sub.CreateEdgeByName("k", c, d); err != nil || taken == nil {
		t.Fatalf("CreateEdgeByName returned %v, %v", taken, err)
	}

	if nodes, edges := counted(t, sub); nodes != 2 || edges != 1 {
		t.Errorf("the subgraph has %d nodes and %d edges, want 2 and 1", nodes, edges)
	}

	if got := walked(t, sub); got != "c d" {
		t.Errorf("the subgraph walks %q, want %q", got, "c d")
	}

	if nodes, edges := counted(t, g); nodes != 2 || edges != 1 {
		t.Errorf("the root has %d nodes and %d edges, want 2 and 1: nothing is made", nodes, edges)
	}
}

// Before loses no node: after each call the root and every subgraph walk the
// nodes they count, and a node put before itself moves nothing. The second
// of two calls took a node out of the walk and out of the render, and the
// count still had it. Which of the two nodes Before moves is not held here.
func TestBeforeKeepsEveryNode(t *testing.T) {
	g, err := graphviz.ParseBytes([]byte(`digraph G { a; b; c; subgraph s { a; c; subgraph t { a } } }`))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	a, b, c := nodeNamed(t, g, "a"), nodeNamed(t, g, "b"), nodeNamed(t, g, "c")
	s := subgraphNamed(t, g, "s")
	inner := subgraphNamed(t, s, "t")

	// whole holds a graph to the nodes it has, in whatever order.
	whole := func(after, what string, graph *cgraph.Graph, want ...string) {
		t.Helper()

		got := strings.Fields(walked(t, graph))
		slices.Sort(got)

		if nodes, _ := counted(t, graph); !slices.Equal(got, want) || nodes != len(want) {
			t.Errorf("after %s %s walks %q and counts %d nodes, want %q", after, what, got, nodes, want)
		}
	}

	for _, step := range []struct {
		name string
		move func() error
	}{
		{"a.Before(b)", func() error { return a.Before(b) }},
		{"b.Before(a)", func() error { return b.Before(a) }},
		{"a.Before(b) again", func() error { return a.Before(b) }},
		{"c.Before(a)", func() error { return c.Before(a) }},
		{"a.Before(c)", func() error { return a.Before(c) }},
		{"b.Before(c)", func() error { return b.Before(c) }},
	} {
		if err := step.move(); err != nil {
			t.Fatalf("%s returned %v", step.name, err)
		}

		whole(step.name, "the root", g, "a", "b", "c")
		whole(step.name, "the subgraph", s, "a", "c")
		whole(step.name, "the subgraph's subgraph", inner, "a")
	}

	before := walked(t, g)

	if err := a.Before(a); err != nil {
		t.Fatalf("a.Before(a) returned %v", err)
	}

	if got := walked(t, g); got != before {
		t.Errorf("after a.Before(a) the root walks %q, want %q as before", got, before)
	}
}

// CopyAttr between two objects of a kind that declares no attribute copies
// nothing and is no error. It returned Graphviz's failure, with no message.
func TestCopyAttrWithNothingToCopyIsNoError(t *testing.T) {
	for _, text := range []string{
		`digraph { a -> b }`,
		`digraph L { node [color=red]; edge [style=bold]; subgraph s { a; subgraph t { a } } a -> b; b -> c; subgraph u { c } }`,
	} {
		g, err := graphviz.ParseBytes([]byte(text))
		if err != nil {
			t.Fatal(err)
		}

		if err := g.CopyAttr(g); err != nil {
			t.Errorf("%s: CopyAttr of the graph onto itself returned %v", text, err)
		}

		closeOrError(t, g.Close)
	}
}

// Two subgraphs that have a label, each laid out with dot as the graph given
// to Layout, and freed, leave the module whole: round after round returns no
// error. The label of each was freed twice, and the second round trapped.
func TestLabelledSubgraphsLaidOutAloneAreFreedOnce(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	for _, text := range []string{
		`digraph R { subgraph a { label="the a"; a1 -> a2 } subgraph b { label="the b"; b1 -> b2 } }`,
		`digraph R { subgraph cluster_a { label="the a"; a1 -> a2 } subgraph cluster_b { label="the b"; b1 -> b2 } }`,
	} {
		for round := range 8 {
			root, err := graphviz.ParseBytes([]byte(text))
			if err != nil {
				t.Fatalf("round %d: %v", round, err)
			}

			subs := subgraphsOf(t, root)
			if len(subs) != 2 {
				t.Fatalf("%s has %d subgraphs, want 2", text, len(subs))
			}

			for _, sub := range subs {
				if err := c.Layout(ctx, sub, "dot"); err != nil {
					t.Fatalf("%s, round %d: Layout returned %v", text, round, err)
				}
			}

			for _, sub := range subs {
				if err := c.FreeLayout(ctx, sub); err != nil {
					t.Fatalf("%s, round %d: FreeLayout returned %v", text, round, err)
				}
			}

			if err := root.Close(); err != nil {
				t.Fatalf("%s, round %d: Close returned %v", text, round, err)
			}
		}
	}
}

// dot gives up the layout of a graph whose overlapping clusters fill a rank,
// and that is an error and no layout: nothing is left to render or to free,
// the graph can be added to, and the next graph is laid out. The layout
// trapped the module, on an assertion; then Graphviz answered that it was
// done, and what dot had left of another such graph stopped the render.
func TestALayoutDotGaveUpIsNoLayout(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	full, err := graphviz.ParseBytes([]byte(`digraph G274 {
  n0 [shape="box" label="n0"];
  n1 [shape="record" label="{a1|b|{c|d}}"];
  n2 [label="n2"];
  n3 [shape="ellipse" label="n3"];
  n4 [label="n4"];
  n5 [shape="box" label="n5"];
  n2 -> n0;
  subgraph cluster_4_5 { n4; n5; }
  subgraph cluster_0_2 { n0; n2; }
  subgraph cluster_0_1 { n0; n1; }
  n4 -> n5;
  n1 -> n4;
  subgraph cluster_4_3 { n4; n3; }
  n3 -> n5;
  { rank=same; n0 -> n5 [label="flat"]; }
  n3 -> n4;
}`))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, full.Close) })

	err = c.Layout(ctx, full, "dot")
	if !errors.Is(err, cgraph.ErrGraphviz) || errors.Is(err, gvc.ErrReported) || errors.Is(err, gvc.ErrTrapped) ||
		!strings.Contains(err.Error(), "is full") {
		t.Fatalf("Layout returned %v, want Graphviz's error for a full rank, and no gvc.ErrReported", err)
	}

	var out bytes.Buffer
	if err = c.RenderData(ctx, full, "plain", &out); !errors.Is(err, gvc.ErrNotLaidOutLast) || out.Len() != 0 {
		t.Errorf("RenderData returned %v and wrote %d bytes, want gvc.ErrNotLaidOutLast and nothing", err, out.Len())
	}

	if _, err = full.CreateNodeByName("after"); err != nil {
		t.Errorf("a node added after it: %v", err)
	}

	if err = c.FreeLayout(ctx, full); err != nil {
		t.Errorf("FreeLayout returned %v", err)
	}

	next, err := graphviz.ParseBytes([]byte(`digraph { a -> b }`))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, next.Close) })

	if err := c.Layout(ctx, next, "dot"); err != nil {
		t.Fatalf("the layout after it returned %v", err)
	}

	out.Reset()

	if err := c.RenderData(ctx, next, "plain", &out); err != nil || !strings.HasPrefix(out.String(), "graph ") {
		t.Errorf("the render after it returned %v and %q", err, out.String())
	}

	if err := c.FreeLayout(ctx, next); err != nil {
		t.Errorf("FreeLayout returned %v", err)
	}
}

// dot lays out a packed graph that has a node in two clusters, under
// concentrate, and the drawing is written whole, every edge in it. The
// layout reported an error and left an edge with a piece of no points, which
// stopped the render.
func TestDotDrawsAPackedGraphWithANodeInTwoClusters(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	graph, err := graphviz.ParseBytes([]byte(`digraph G942 {
  pack=1; concentrate=true;
  subgraph cluster_0 { n4; }
  subgraph cluster_1 { n3; n2; n3 -> n6; }
  subgraph cluster_2 { n3; label="C2"; }
  { rank=same; n1; n2; }
  n0 -> n0 [label="L", headport=n, samehead=h1];
  n2 -> n1 [headport=w];
  n5 -> n3;
  n6 -> n7;
  n1 -> n5 [label="L"];
  n2 -> n3 [label="L", tailport=s];
}`))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, graph.Close) })

	if err := c.Layout(ctx, graph, "dot"); err != nil {
		t.Fatalf("Layout returned %v", err)
	}

	var out bytes.Buffer
	if err := c.RenderData(ctx, graph, "plain", &out); err != nil {
		t.Fatalf("RenderData returned %v", err)
	}

	if edges := strings.Count(out.String(), "\nedge "); edges != 7 || !strings.HasSuffix(out.String(), "stop\n") {
		t.Errorf("the drawing has %d edges of the graph's 7, in:\n%s", edges, out.String())
	}

	if err := c.FreeLayout(ctx, graph); err != nil {
		t.Errorf("FreeLayout returned %v", err)
	}
}

// fdp draws a graph the same way the first time as every time after it. The
// first layout of a process was another drawing than the next ones, for a
// graph with a cluster and a self loop.
func TestFdpDrawsOneGraphOneWay(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	const text = `digraph G105 {
  n0; n1; n2; n3 [shape=box];
  n0 -> n2;
  { rank=same; n2 -> n2 [label="flat"]; }
  subgraph cluster_0_3 { n0; n3; }
  n2 -> n3;
  n1 -> n2;
  n0 -> n1;
  n3 -> n1;
}`

	var first []byte

	for run := range 4 {
		g, err := graphviz.ParseBytes([]byte(text))
		if err != nil {
			t.Fatal(err)
		}

		var out bytes.Buffer

		if err := c.Layout(ctx, g, "fdp"); err != nil {
			t.Fatalf("run %d: Layout returned %v", run, err)
		}

		if err := c.RenderData(ctx, g, "svg", &out); err != nil {
			t.Fatalf("run %d: RenderData returned %v", run, err)
		}

		if err := c.FreeLayout(ctx, g); err != nil {
			t.Fatalf("run %d: FreeLayout returned %v", run, err)
		}

		closeOrError(t, g.Close)

		if run == 0 {
			first = out.Bytes()

			continue
		}

		if !bytes.Equal(out.Bytes(), first) {
			t.Errorf("run %d is %d bytes and not the first run's %d", run, out.Len(), len(first))
		}
	}
}

// A dot layout that is freed leaves nothing in the module for an edge that
// enters a cluster. Each such edge left about 190 bytes a layout.
func TestADotLayoutFreedLeavesNothingForAnEdgeIntoACluster(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	g, err := graphviz.ParseBytes(
		[]byte(`digraph { subgraph cluster_x { d } subgraph cluster_y { e } b -> d; c -> d; b -> e }`),
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	growth := memoryGrowth(2000, func() {
		if err := c.Layout(ctx, g, "dot"); err != nil {
			t.Fatal(err)
		}

		if err := c.FreeLayout(ctx, g); err != nil {
			t.Fatal(err)
		}
	})

	if growth != 0 {
		t.Errorf("memory grew %d KiB over 2000 layouts made and freed", growth/1024)
	}
}
