package graphviz_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/cgraph"
	"github.com/forkcloser/go-graphviz/gvc"
)

// Close frees the layouts its context made. A layout's texts are set in
// fonts its context keeps: left on the graph, the layout was drawn by
// another context from freed memory, the first time by luck and the second
// with a trap. After the close the graph has no layout: it is not rendered,
// there is nothing to free, and it is laid out again and drawn as it was.
func TestCloseFreesTheLayoutsItsContextMade(t *testing.T) {
	ctx := t.Context()

	const source = `digraph { a -> b; subgraph cluster_x { label="x"; c } }`

	for _, format := range []string{"svg", "png"} {
		for round := range 20 {
			made, err := gvc.New(ctx)
			if err != nil {
				t.Fatal(err)
			}

			other, err := gvc.New(ctx)
			if err != nil {
				t.Fatal(err)
			}

			graph, err := graphviz.ParseBytes([]byte(source))
			if err != nil {
				t.Fatal(err)
			}

			if err = made.Layout(ctx, graph, "dot"); err != nil {
				t.Fatal(err)
			}

			// While its context is open, another context draws it.
			var before bytes.Buffer
			if err = other.RenderData(ctx, graph, format, &before); err != nil || before.Len() == 0 {
				t.Fatalf("%s, round %d: the layout drawn by another context: %v, %d bytes",
					format, round, err, before.Len())
			}

			if err = made.Close(); err != nil {
				t.Fatal(err)
			}

			var out bytes.Buffer

			err = other.RenderData(ctx, graph, format, &out)
			if !errors.Is(err, gvc.ErrNotLaidOutLast) || out.Len() != 0 {
				t.Fatalf("%s, round %d: RenderData of a graph whose layout's context is closed returned %v"+
					" and %d bytes, want gvc.ErrNotLaidOutLast and none", format, round, err, out.Len())
			}

			// The frees a caller had after the close free nothing, on the
			// closed context and on another.
			for _, c := range []*gvc.Context{made, other} {
				if err = c.FreeLayout(ctx, graph); err != nil {
					t.Errorf("%s, round %d: FreeLayout after the close: %v", format, round, err)
				}
			}

			if err = other.Layout(ctx, graph, "dot"); err != nil {
				t.Fatalf("%s, round %d: Layout after its first context closed: %v", format, round, err)
			}

			var after bytes.Buffer
			if err = other.RenderData(ctx, graph, format, &after); err != nil {
				t.Fatalf("%s, round %d: RenderData once laid out again: %v", format, round, err)
			}

			if !bytes.Equal(after.Bytes(), before.Bytes()) {
				t.Errorf("%s, round %d: laid out again, the graph is not drawn as it was (%d bytes, %d before)",
					format, round, after.Len(), before.Len())
			}

			closeOrError(t, func() error { return other.FreeLayout(ctx, graph) })
			closeOrError(t, graph.Close)
			closeOrError(t, other.Close)
		}
	}
}

// A graph whose layout went with its context is changed again: no layout
// holds its structure.
func TestAGraphIsChangedOnceItsLayoutsContextIsClosed(t *testing.T) {
	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	graph := atOnceParsed(t, `digraph { a -> b; subgraph s { c } }`)

	sub, err := graph.SubGraphByName("s")
	if err != nil || sub == nil {
		t.Fatalf("no subgraph s: %v", err)
	}

	// The root's layout and, beside nothing of it, none of the subgraph's:
	// one layout, the context's.
	if err = c.Layout(ctx, graph, "dot"); err != nil {
		t.Fatal(err)
	}

	if _, err = graph.CreateNodeByName("new"); !errors.Is(err, cgraph.ErrLaidOut) {
		t.Fatalf("a node made under the layout returned %v, want ErrLaidOut: the test saw nothing", err)
	}

	// Another context's layout, of another graph, made after: the close
	// leaves it.
	kept, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, kept.Close) })

	another := atOnceParsed(t, `digraph { x -> y }`)

	if err = kept.Layout(ctx, another, "dot"); err != nil {
		t.Fatal(err)
	}

	closeOrError(t, c.Close)

	if _, err = graph.CreateNodeByName("new"); err != nil {
		t.Errorf("a node made once the layout's context is closed returned %v", err)
	}

	atOnceRendered(ctx, t, kept, another, "svg")

	if _, err = another.CreateNodeByName("new"); !errors.Is(err, cgraph.ErrLaidOut) {
		t.Errorf("a node made under another context's layout, after the close, returned %v, want ErrLaidOut", err)
	}

	if err = kept.FreeLayout(ctx, another); err != nil {
		t.Error(err)
	}
}

// A context closed with its layouts on leaves nothing of them in the
// module. They stayed until a FreeLayout the caller owed, which a deferred
// Close before a deferred FreeLayout made, and a caller with the Close
// alone did not.
func TestAContextClosedWithItsLayoutsLeavesNothing(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	growth := memoryGrowth(2000, func() {
		c, err := gvc.New(ctx)
		if err != nil {
			t.Fatal(err)
		}

		graph, err := graphviz.ParseBytes([]byte(`digraph R { subgraph a { a1 -> a2 } b1 -> b2 -> b3 }`))
		if err != nil {
			t.Fatal(err)
		}

		sub, err := graph.SubGraphByName("a") //nolint:contextcheck // SubGraphByName takes no context
		if err != nil || sub == nil {
			t.Fatalf("no subgraph a: %v", err)
		}

		// Two layouts of the context, on two graphs of two roots.
		other, err := graphviz.ParseBytes([]byte(`digraph { x -> y }`))
		if err != nil {
			t.Fatal(err)
		}

		if err := c.Layout(ctx, sub, "dot"); err != nil {
			t.Fatal(err)
		}

		if err := c.Layout(ctx, other, "dot"); err != nil {
			t.Fatal(err)
		}

		closeOrError(t, c.Close)
		closeOrError(t, other.Close)
		closeOrError(t, graph.Close)
	})

	if growth != 0 {
		t.Errorf("memory grew %d KiB over 2000 contexts closed with two layouts on", growth/1024)
	}
}

// The graph rendered is one a Layout was given. A layout puts its drawing
// on the graph's root too, which Graphviz then takes for laid out: the root
// of a subgraph laid out, rendered, trapped the module. A subgraph of a
// root laid out has no layout of its own either.
func TestAGraphWithNoLayoutOfItsOwnIsNotRendered(t *testing.T) {
	ctx := t.Context()

	one, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, one.Close) })

	two, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, two.Close) })

	refused := func(t *testing.T, c *gvc.Context, graph *graphviz.Graph, what string) {
		t.Helper()

		for _, format := range []string{"svg", "png"} {
			var out bytes.Buffer

			err := c.RenderData(ctx, graph, format, &out)
			if !errors.Is(err, gvc.ErrNotLaidOutLast) || out.Len() != 0 {
				t.Errorf("RenderData of %s in %s returned %v and %d bytes, want gvc.ErrNotLaidOutLast and none",
					what, format, err, out.Len())
			}
		}
	}

	for _, source := range []string{
		`digraph R { subgraph a { a1 -> a2 } b1 -> b2; a2 -> b1 }`,
		`digraph R { subgraph a { a1 [fontname="First" label="one"]; a2 [fontname="Second" label="two"]; a1 -> a2 [label="edge"] } }`,
	} {
		for range 5 {
			root := atOnceParsed(t, source)

			sub, err := root.SubGraphByName("a")
			if err != nil || sub == nil {
				t.Fatalf("no subgraph a: %v", err)
			}

			// The subgraph laid out: its root is not rendered, by the
			// context that laid out or another, and the subgraph is.
			if err = one.Layout(ctx, sub, "dot"); err != nil {
				t.Fatal(err)
			}

			refused(t, one, root, "the root of a subgraph laid out")
			refused(t, two, root, "the root of a subgraph laid out, on another context")

			drawn := atOnceRendered(ctx, t, two, sub, "svg")

			if err = one.FreeLayout(ctx, sub); err != nil {
				t.Fatal(err)
			}

			// The root laid out: its subgraph is not rendered, and the
			// root is.
			if err = one.Layout(ctx, root, "dot"); err != nil {
				t.Fatal(err)
			}

			refused(t, one, sub, "a subgraph of a root laid out")

			if whole := atOnceRendered(ctx, t, one, root, "svg"); whole == "" || drawn == "" {
				t.Error("a graph that has its own layout is not drawn")
			}

			if err = one.FreeLayout(ctx, root); err != nil {
				t.Fatal(err)
			}
		}
	}
}
