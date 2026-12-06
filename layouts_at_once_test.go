package graphviz_test

import (
	"bytes"
	"context"
	"fmt"
	"image/color"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/gvc"
)

// More than one layout can be alive, and each is drawn from what Graphviz
// keeps for it: the images it sized, the fonts its texts are set in. What
// is kept goes when the last layout is freed and not when another begins.
// The tests here lay a graph out while another's layout is alive and still
// to be drawn.

// atOnceFiles gives the module the images the graphs of these tests name.
func atOnceFiles(t *testing.T, names ...string) {
	t.Helper()

	files := fstest.MapFS{}
	for _, name := range names {
		files["pics/"+name] = &fstest.MapFile{Data: encodePNG(t, solidImage(8, 8, color.RGBA{R: 255, A: 255}))}
	}

	graphviz.SetFileSystem(files)
	t.Cleanup(func() { graphviz.SetFileSystem(nil) })
}

// atOnceParsed parses a graph the test closes at its end.
func atOnceParsed(t *testing.T, dot string) *graphviz.Graph {
	t.Helper()

	graph, err := graphviz.ParseBytes([]byte(dot))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, graph.Close) })

	return graph
}

// atOnceRendered renders graph, which has a layout, in format.
func atOnceRendered(ctx context.Context, t *testing.T, c *gvc.Context, graph *graphviz.Graph, format string) string {
	t.Helper()

	var out bytes.Buffer

	if err := c.RenderData(ctx, graph, format, &out); err != nil {
		t.Fatalf("rendering in %s: %v", format, err)
	}

	return out.String()
}

// Two subgraphs of one root are laid out one after the other, and the first
// is rendered after the second's layout: it is what it was before that
// layout, its image and its fonts with it.
func TestSubgraphIsDrawnAfterAnotherOfItsRootIsLaidOut(t *testing.T) {
	ctx := t.Context()

	atOnceFiles(t, "one.png", "two.png")

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	const root = `digraph R {
  subgraph a {
    a1 [fontname="Courier" fontsize=30 label="alpha one"];
    a2 [shape=box label="" image="pics/one.png"];
    a3 [label=<<font face="Georgia" point-size="19">alpha html</font>>];
    a1 -> a2 -> a3;
  }
  subgraph b {
    b1 [fontname="Arial" fontsize=22 label="beta one"];
    b2 [shape=box label="" image="pics/two.png"];
    b3 [label=<<font face="Verdana" point-size="13">beta html</font>>];
    b1 -> b2 -> b3;
  }
}`

	for _, format := range []string{"svg", "png"} {
		graph := atOnceParsed(t, root)

		first, err := graph.SubGraphByName("a")
		if err != nil || first == nil {
			t.Fatalf("subgraph a: %v", err)
		}

		second, err := graph.SubGraphByName("b")
		if err != nil || second == nil {
			t.Fatalf("subgraph b: %v", err)
		}

		if err = c.Layout(ctx, first, "dot"); err != nil {
			t.Fatal(err)
		}

		alone := atOnceRendered(ctx, t, c, first, format)

		if format == "svg" && !strings.Contains(alone, "<image") {
			t.Fatal("the first subgraph's image is not drawn: the test saw nothing")
		}

		if err = c.Layout(ctx, second, "dot"); err != nil {
			t.Fatal(err)
		}

		if after := atOnceRendered(ctx, t, c, first, format); after != alone {
			t.Errorf("%s: the first subgraph, drawn after the second's layout, is not what it was before it"+
				" (%d bytes, %d before)", format, len(after), len(alone))
		}

		atOnceRendered(ctx, t, c, second, format)

		if err = c.FreeLayout(ctx, first); err != nil {
			t.Error(err)
		}

		if err = c.FreeLayout(ctx, second); err != nil {
			t.Error(err)
		}
	}
}

// A subgraph's layout is freed, and then its root's, which never had one:
// Graphviz leaves the subgraph's drawing on the root, and the root's free
// is not the free of a layout. Another graph, laid out meanwhile, is drawn
// after the two frees as it was before them, its image and its fonts with
// it.
func TestAnotherGraphIsDrawnAfterASubgraphAndItsRootAreFreed(t *testing.T) {
	ctx := t.Context()

	atOnceFiles(t, "one.png", "two.png")

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	const (
		rooted = `digraph R {
  subgraph a {
    a1 [fontname="Courier" fontsize=30 label="alpha one"];
    a2 [shape=box label="" image="pics/one.png"];
    a1 -> a2;
  }
  c1 -> a1
}`
		another = `digraph X {
  x1 [fontname="Arial" fontsize=22 label="another one"];
  x2 [shape=box label="" image="pics/two.png"];
  x3 [label=<<font face="Verdana" point-size="13">another html</font>>];
  x1 -> x2 -> x3;
}`
	)

	for _, format := range []string{"svg", "png"} {
		// The subgraph's layout is freed after the other graph's is made,
		// and before it.
		for _, freedFirst := range []bool{false, true} {
			root := atOnceParsed(t, rooted)
			other := atOnceParsed(t, another)

			sub, err := root.SubGraphByName("a")
			if err != nil || sub == nil {
				t.Fatalf("subgraph a: %v", err)
			}

			steps := []func() error{
				func() error { return c.Layout(ctx, sub, "dot") },
				func() error { return c.Layout(ctx, other, "dot") },
				func() error { return c.FreeLayout(ctx, sub) },
			}
			if freedFirst {
				steps[1], steps[2] = steps[2], steps[1]
			}

			for _, step := range steps {
				if err = step(); err != nil {
					t.Fatal(err)
				}
			}

			before := atOnceRendered(ctx, t, c, other, format)

			if format == "svg" && !strings.Contains(before, "<image") {
				t.Fatal("the other graph's image is not drawn: the test saw nothing")
			}

			if err = c.FreeLayout(ctx, root); err != nil {
				t.Fatal(err)
			}

			if after := atOnceRendered(ctx, t, c, other, format); after != before {
				t.Errorf("%s, the subgraph freed first %v: the other graph, drawn after the root is freed,"+
					" is not what it was before (%d bytes, %d before)", format, freedFirst, len(after), len(before))
			}

			if err = c.FreeLayout(ctx, other); err != nil {
				t.Error(err)
			}
		}
	}
}

// What is kept for the layouts there are goes with the last of them, when
// they overlap too: two graphs laid out, the second drawn, both freed, each
// with an image of a new name, or a text in a font of a new name, and the
// module is no larger for it.
func TestLayoutsAtOnceLeaveNoMemory(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	const rounds = 3000

	data := encodePNG(t, solidImage(8, 8, color.RGBA{R: 255, A: 255}))
	files := fstest.MapFS{}

	for i := range 2 * (rounds + 1) {
		files["pics/"+imageName(i)] = &fstest.MapFile{Data: data}
	}

	graphviz.SetFileSystem(files)
	t.Cleanup(func() { graphviz.SetFileSystem(nil) })

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	for _, kept := range []struct {
		what, dot, drawn string
	}{
		{"an image of a new name", `digraph { a [shape=box label="" image="pics/%s"] }`, "<image"},
		{"a font of a new name", `digraph { a [fontname="Font %s" label="x"] }`, "<text"},
	} {
		next := 0

		growth := memoryGrowth(rounds, func() {
			var graphs [2]*graphviz.Graph

			for i := range graphs {
				graph, parseErr := graphviz.ParseBytes(fmt.Appendf(nil, kept.dot, imageName(next)))
				if parseErr != nil {
					t.Fatal(parseErr)
				}

				next++
				graphs[i] = graph

				if layoutErr := c.Layout(ctx, graph, "dot"); layoutErr != nil {
					t.Fatal(layoutErr)
				}
			}

			var out bytes.Buffer
			if renderErr := c.RenderData(ctx, graphs[1], "svg", &out); renderErr != nil {
				t.Fatal(renderErr)
			}

			if !bytes.Contains(out.Bytes(), []byte(kept.drawn)) {
				t.Fatalf("%s is not drawn: the test saw nothing", kept.what)
			}

			for _, graph := range graphs {
				if freeErr := c.FreeLayout(ctx, graph); freeErr != nil {
					t.Fatal(freeErr)
				}

				closeOrError(t, graph.Close)
			}
		})
		if growth != 0 {
			t.Errorf("memory grew %d KiB over %d rounds of two layouts at once, each with %s",
				growth/1024, rounds, kept.what)
		}
	}
}

// A context's fonts go with the last layout that context made, whichever
// context frees it and whatever layouts other contexts still have: two
// contexts, a layout on each at once, a font of a new name on the first at
// each round, and the second's layout always the last to be freed.
func TestAContextsFontsGoWithItsOwnLastLayout(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	const rounds = 3000

	var contexts [2]*gvc.Context

	for i := range contexts {
		c, err := gvc.New(ctx)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { closeOrError(t, c.Close) })

		contexts[i] = c
	}

	next := 0

	growth := memoryGrowth(rounds, func() {
		next++

		var graphs [2]*graphviz.Graph

		for i, dot := range []string{
			fmt.Sprintf(`digraph { a [fontname="Font %d" label="x"] }`, next),
			`digraph { b [label="y"] }`,
		} {
			graph, err := graphviz.ParseBytes([]byte(dot))
			if err != nil {
				t.Fatal(err)
			}

			graphs[i] = graph

			if err = contexts[i].Layout(ctx, graph, "dot"); err != nil {
				t.Fatal(err)
			}
		}

		for i, graph := range graphs {
			if err := contexts[i].FreeLayout(ctx, graph); err != nil {
				t.Fatal(err)
			}

			closeOrError(t, graph.Close)
		}
	})
	if growth != 0 {
		t.Errorf("memory grew %d KiB over %d rounds, each with a font of a new name on the first of two contexts",
			growth/1024, rounds)
	}
}
