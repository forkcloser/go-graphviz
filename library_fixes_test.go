package graphviz_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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

// A layout neato or dot gives up is an error and no layout, as one dot gives
// up on a full rank is: nothing is left to render or to free, and the next
// graph is laid out. The first of these stopped the module on an assertion
// and the last made it exit; the second and the fourth did not end; the
// third was drawn, from places overlap=ortho had made numbers of.
func TestALayoutGraphvizGaveUpIsNoLayout(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	const farApart = `n0 [pos="778421,0!"]; n1 [pos="-5,-109152", shape=box]; n2 [pos="10,-3294!"];
  n3 [pos="-967637,-98968!", shape=record, label="{x|y}", width=1.5, height=3];
  n4 [pos="-967637,-98968!"]; n5 [pos="6,743754!", shape=box];
  n1 -- n4 [len=3]; n1 -- n3 [label="L"]; n4 -- n1 [label="L", taillabel="T"];`

	var star strings.Builder

	star.WriteString("digraph { edge [weight=1000000];")

	for k := range 2200 {
		fmt.Fprintf(&star, " n -> n%d;", k)
	}

	star.WriteString(" }")

	for _, tc := range []struct{ name, engine, text, says string }{
		{
			"a place that is no number", "neato",
			`graph { n1 [pos="7e5,-3e5!"]; n1 -- n5 [label="L"]; n1 -- n4 [len=1000000, label="L"]; n0 -- n1; }`,
			"a place that is no number",
		},
		{
			"such a place before overlaps are removed", "neato",
			`graph { overlap=prism; sep="+20,10"; ` + farApart + ` }`,
			"a place that is no number",
		},
		{
			"such a place under overlap=ortho", "neato",
			`graph { overlap=ortho; sep="+20,10"; ` + farApart + ` }`,
			"a place that is no number",
		},
		{
			"a component too large to pack", "neato",
			`graph { overlap=scale;
  a [pos="0,0!", shape=box, width=1000, height=1]; b [pos="1e-15,0!", shape=box, width=1000, height=1];
  c [pos="0,1000000!"]; a -- c; d; }`,
			"too large to pack",
		},
		{
			"edge weights that sum past an int", "dot", star.String(),
			"overflow when computing edge weight sum",
		},
	} {
		given, err := graphviz.ParseBytes([]byte(tc.text))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		err = c.Layout(ctx, given, tc.engine)
		if !errors.Is(err, cgraph.ErrGraphviz) || errors.Is(err, gvc.ErrReported) || errors.Is(err, gvc.ErrTrapped) ||
			!strings.Contains(err.Error(), tc.says) {
			t.Fatalf("%s: Layout returned %v, want Graphviz's error %q, and no gvc.ErrReported", tc.name, err, tc.says)
		}

		var out bytes.Buffer
		if err = c.RenderData(ctx, given, "plain", &out); !errors.Is(err, gvc.ErrNotLaidOutLast) || out.Len() != 0 {
			t.Errorf("%s: RenderData returned %v and wrote %d bytes, want gvc.ErrNotLaidOutLast and nothing",
				tc.name, err, out.Len())
		}

		if err = c.FreeLayout(ctx, given); err != nil {
			t.Errorf("%s: FreeLayout returned %v", tc.name, err)
		}

		closeOrError(t, given.Close)

		next, err := graphviz.ParseBytes([]byte(`graph { a -- b [label="L"] }`))
		if err != nil {
			t.Fatal(err)
		}

		if err = c.Layout(ctx, next, tc.engine); err != nil {
			t.Fatalf("%s: the layout after it returned %v", tc.name, err)
		}

		if err = c.RenderData(ctx, next, "plain", &out); err != nil || !strings.HasPrefix(out.String(), "graph ") {
			t.Errorf("%s: the render after it returned %v and %q", tc.name, err, out.String())
		}

		if err = c.FreeLayout(ctx, next); err != nil {
			t.Errorf("%s: FreeLayout returned %v", tc.name, err)
		}

		closeOrError(t, next.Close)
	}
}

// neato's mode=sgd lays out a graph in more than one piece that has a pinned
// node, and one whose every node is pinned. The first stopped the module on
// an assertion.
func TestNeatoSgdDrawsAGraphInPieces(t *testing.T) {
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
		`graph { mode=sgd; a [pos="0,1!"]; b; c [pos="2,0!"]; b -- a; }`,
		`graph { mode=sgd; a [pos="0,1!"]; b [pos="1,0!"]; c [pos="2,0!"]; b -- a; }`,
	} {
		graph, err := graphviz.ParseBytes([]byte(text))
		if err != nil {
			t.Fatal(err)
		}

		if err := c.Layout(ctx, graph, "neato"); err != nil {
			t.Fatalf("%s: Layout returned %v", text, err)
		}

		var out bytes.Buffer
		if err := c.RenderData(ctx, graph, "plain", &out); err != nil {
			t.Fatalf("%s: RenderData returned %v", text, err)
		}

		if nodes, edges := strings.Count(out.String(), "\nnode "), strings.Count(out.String(), "\nedge "); nodes != 3 ||
			edges != 1 || !strings.HasSuffix(out.String(), "stop\n") {
			t.Errorf("%s: the drawing has %d nodes of 3 and %d edges of 1, in:\n%s", text, nodes, edges, out.String())
		}

		if err := c.FreeLayout(ctx, graph); err != nil {
			t.Errorf("%s: FreeLayout returned %v", text, err)
		}

		closeOrError(t, graph.Close)
	}
}

// A neato layout that is freed leaves nothing in the module under mode=sgd
// or mode=KK with packing on. Each left its node list, and under KK four
// tables: 14 blocks a layout for two nodes.
func TestANeatoLayoutFreedLeavesNothingWithPackingOn(t *testing.T) {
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
		`graph { mode=sgd; a -- b; b -- c }`,
		`graph { mode=KK; pack=10; a -- b }`,
	} {
		g, err := graphviz.ParseBytes([]byte(text))
		if err != nil {
			t.Fatal(err)
		}

		growth := memoryGrowth(2000, func() {
			if err := c.Layout(ctx, g, "neato"); err != nil {
				t.Fatal(err)
			}

			if err := c.FreeLayout(ctx, g); err != nil {
				t.Fatal(err)
			}
		})
		if growth != 0 {
			t.Errorf("%s: the module's memory grew by %d bytes over 2000 layouts freed", text, growth)
		}

		closeOrError(t, g.Close)
	}
}

// fdp draws a graph the same way the first time as every time after it. The
// first layout of a process was another drawing than the next ones, for a
// graph with a cluster and a self loop.
func TestFdpDrawsOneGraphOneWay(t *testing.T) {
	if !alone(t) {
		return
	}

	drawnOneWay(t, "fdp", `digraph G105 {
  n0; n1; n2; n3 [shape=box];
  n0 -> n2;
  { rank=same; n2 -> n2 [label="flat"]; }
  subgraph cluster_0_3 { n0; n3; }
  n2 -> n3;
  n1 -> n2;
  n0 -> n1;
  n3 -> n1;
}`)
}

// neato draws a graph the same way the first time as every time after it.
// Under a dim above 2 a place given with two coordinates took its third
// from what the last layout left of the random numbers, and the first
// layout of a process was another drawing than the next ones.
func TestNeatoDrawsOneGraphOneWay(t *testing.T) {
	if !alone(t) {
		return
	}

	drawnOneWay(t, "neato", `digraph {
  dim=3;
  n0; n1; n2 [pos="0.5,-2"]; n3; n4; n5 [pos="1,0.5!"]; n6; n7;
  n0 -> n1; n0 -> n2; n1 -> n3; n2 -> n4; n3 -> n5; n3 -> n6; n5 -> n7;
}`)
}

// drawnOneWay lays out and renders text four times with engine, and fails
// the test when a run is not the first one's drawing.
func drawnOneWay(t *testing.T, engine, text string) {
	t.Helper()

	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	var first []byte

	for run := range 4 {
		g, err := graphviz.ParseBytes([]byte(text))
		if err != nil {
			t.Fatal(err)
		}

		var out bytes.Buffer

		if err := c.Layout(ctx, g, engine); err != nil {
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
// enters a cluster, a node of a min rank set among its ends or not. Each such
// edge left about 190 bytes a layout, and the one turned round for the rank
// set 280.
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

	for _, text := range []string{
		`digraph { subgraph cluster_x { d } subgraph cluster_y { e } b -> d; c -> d; b -> e }`,
		`digraph { subgraph cluster_1 { label="C1"; n5; n3; } { rank=min; n2; n5; } n4 -> n3; n3 -> n2 [tailport=c]; }`,
	} {
		g, err := graphviz.ParseBytes([]byte(text))
		if err != nil {
			t.Fatal(err)
		}

		growth := memoryGrowth(2000, func() {
			if err := c.Layout(ctx, g, "dot"); err != nil {
				t.Fatal(err)
			}

			if err := c.FreeLayout(ctx, g); err != nil {
				t.Fatal(err)
			}
		})

		if growth != 0 {
			t.Errorf("%s: memory grew %d KiB over 2000 layouts made and freed", text, growth/1024)
		}

		closeOrError(t, g.Close)
	}
}

// A dot layout that fails with ordering set leaves nothing in the module.
// The edges that held the order of a node dot had put in no rank yet stayed,
// 280 bytes each.
func TestADotLayoutThatFailsLeavesNothingWithOrdering(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	text := []byte(`digraph P3191 {
  ordering=out; concentrate=true;
  subgraph cluster_1 {
    label="C1"; n4; n1;
    n2 -> n0 [label="L1", tailport=s, headport=s];
    subgraph cluster_2 { n3; n3 -> n2; }
  }
  { rank=source; n2; n1; }
  { rank=same; n0; n4; }
  { n3; }
  n0 -> n0 [label="L3", weight=2];
  n3 -> n2;
  n2 -> n1 [tailport=s];
  n0 -> n1;
}`)

	// The graph is read anew each time: a second layout of one that failed
	// is not the first.
	growth := memoryGrowth(2000, func() {
		g, err := graphviz.ParseBytes(text)
		if err != nil {
			t.Fatal(err)
		}

		err = c.Layout(ctx, g, "dot")
		if !errors.Is(err, cgraph.ErrGraphviz) || !strings.Contains(err.Error(), "not in rank range") {
			t.Fatalf("Layout returned %v, want Graphviz's error for a node out of the rank range", err)
		}

		if err := c.FreeLayout(ctx, g); err != nil {
			t.Fatal(err)
		}

		closeOrError(t, g.Close)
	})

	if growth != 0 {
		t.Errorf("memory grew %d KiB over 2000 layouts that failed", growth/1024)
	}
}

// plainOf lays text out with engine and returns the drawing in the plain
// format.
func plainOf(ctx context.Context, t *testing.T, c *gvc.Context, engine, text string) string {
	t.Helper()

	g, err := graphviz.ParseBytes([]byte(text))
	if err != nil {
		t.Fatal(err)
	}

	defer closeOrError(t, g.Close)

	if err := c.Layout(ctx, g, engine); err != nil {
		t.Fatalf("%s: Layout returned %v", text, err)
	}

	var out bytes.Buffer
	if err := c.RenderData(ctx, g, "plain", &out); err != nil {
		t.Fatalf("%s: RenderData returned %v", text, err)
	}

	if err := c.FreeLayout(ctx, g); err != nil {
		t.Errorf("%s: FreeLayout returned %v", text, err)
	}

	return out.String()
}

// With concentrate, dot draws a graph the same way whatever else the process
// holds. The arrowhead of an edge drawn for edges both ways came from an edge
// found by the address of its nodes' names, and the drawing was another
// beside a graph that was only open.
func TestDotDrawsAConcentratedGraphOneWay(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	const text = `digraph P2240 {
  ordering=out; concentrate=true;
  n0 -> n0 [label="L2", sametail=t1];
  n1 -> n0 [weight=1, dir=none, headlabel="h"];
  n0 -> n1 [minlen=0, headlabel="h"];
  n0 -> n1 [label="L5", weight=5, constraint=false];
  n1 -> n0;
  n2 -> n3 [headport=n];
  n0 -> n0 [dir=none, headlabel="h"];
}`

	first := plainOf(ctx, t, c, "dot", text)

	other, err := graphviz.ParseBytes([]byte(`digraph { q -> x }`))
	if err != nil {
		t.Fatal(err)
	}

	beside := plainOf(ctx, t, c, "dot", text)

	closeOrError(t, other.Close)

	if beside != first {
		t.Errorf("beside an open graph the drawing is:\n%s\nand alone:\n%s", beside, first)
	}
}

// neato's mode=hier counts a len below 1 as 1: the two ends of such an edge
// stand apart, and the drawing keeps its proportions under levelsgap. They
// stood at one place, and with a levelsgap the drawing was 724 inches wide.
func TestNeatoHierCountsAShortLenAsOne(t *testing.T) {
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
		`digraph { mode=hier; a -> b [len=3]; a -> c [len=0.5]; }`,
		`digraph { mode=hier; levelsgap=0.5; a -> b [len=3]; a -> c [len=0.5]; }`,
	} {
		plain := plainOf(ctx, t, c, "neato", text)

		var width, ax, ay, cx, cy float64

		for line := range strings.Lines(plain) {
			// Sscanf fails on every line but the one it is for, which is what is wanted of it.
			_, _ = fmt.Sscanf(line, "graph 1 %g", &width)
			_, _ = fmt.Sscanf(line, "node a %g %g", &ax, &ay)
			_, _ = fmt.Sscanf(line, "node c %g %g", &cx, &cy)
		}

		if width == 0 || width > 10 || (ax == cx && ay == cy) {
			t.Errorf("%s: %g inches wide, a at %g,%g and c at %g,%g, in:\n%s", text, width, ax, ay, cx, cy, plain)
		}
	}
}

// dot draws every edge between two nodes of rank 1 when another edge has a
// label. It read the rank above from before the first rank: the router
// failed, and three of the four edges between n0 and n2 were not drawn.
func TestDotDrawsEveryEdgeBetweenTwoNodesOfRankOne(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	plain := plainOf(ctx, t, c, "dot", `digraph P10595 {
  concentrate=true;
  subgraph cluster_1 { n1; n3; n0 -> n5 [dir=back]; { rank=same; n2; n0; } }
  { rank=sink; n6; }
  n6 -> n1 [tailport=c, weight=5];
  n1 -> n4 [minlen=2];
  n4 -> n1 [minlen=0];
  n4 -> n6 [label="L8"];
  n0 -> n2;
  n2 -> n0 [tailport=s, headport=n, weight=100];
  n2 -> n4 [headport=w, constraint=false];
  n4 -> n2;
  n0 -> n2 [minlen=3];
  n2 -> n0 [tailport=ne, samehead=h1];
}`)
	if edges := strings.Count(plain, "\nedge "); edges != 11 {
		t.Errorf("the drawing has %d edges of the graph's 11, in:\n%s", edges, plain)
	}
}

// dot places an xlabel in a graph that has a label with a height and no
// width, a line break alone here. The module stopped on an assertion.
func TestDotPlacesAnXlabelBesideALabelWithNoWidth(t *testing.T) {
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
		`digraph { a -> b [label="\n"]; c -> d [xlabel="x"]; }`,
		`digraph { a -> b [label="\l\r"]; c -> d [xlabel="x"]; }`,
	} {
		g, err := graphviz.ParseBytes([]byte(text))
		if err != nil {
			t.Fatal(err)
		}

		if err := c.Layout(ctx, g, "dot"); err != nil {
			t.Fatalf("%s: Layout returned %v", text, err)
		}

		var out bytes.Buffer
		if err := c.RenderData(ctx, g, "dot", &out); err != nil {
			t.Fatalf("%s: RenderData returned %v", text, err)
		}

		if !strings.Contains(out.String(), "xlp=") {
			t.Errorf("%s: the xlabel has no place in:\n%s", text, out.String())
		}

		if err := c.FreeLayout(ctx, g); err != nil {
			t.Errorf("%s: FreeLayout returned %v", text, err)
		}

		closeOrError(t, g.Close)
	}
}
