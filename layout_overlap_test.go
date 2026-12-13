package graphviz_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/gvc"
)

const overlapSource = `digraph R {
  subgraph a { a1 -> a2; subgraph inner { a2 -> i1 } }
  subgraph b { b1 -> b2; a2 }
  subgraph c { c1 -> c2 }
  subgraph empty { }
  a2 -> b1;
}`

// overlapGraph is the graph of overlapSource at path, subgraph names from
// the root down: the root itself for "".
func overlapGraph(t *testing.T, root *graphviz.Graph, path string) *graphviz.Graph {
	t.Helper()

	graph := root

	for name := range strings.SplitSeq(path, "/") {
		if name == "" {
			continue
		}

		sub, err := graph.SubGraphByName(name)
		if err != nil || sub == nil {
			t.Fatalf("no subgraph %s: %v", path, err)
		}

		graph = sub
	}

	return graph
}

func overlapEngines() []string {
	return []string{"dot", "neato", "fdp", "sfdp", "circo", "twopi", "osage", "patchwork"}
}

// A graph is not laid out while one it overlaps has a layout, by the same
// context or another: the layout there is draws as it did, and both graphs
// are laid out and freed after it, one at a time. A second layout redrew
// the first graph, and freeing the two trapped the module.
func TestAGraphIsNotLaidOutOverALayoutItOverlaps(t *testing.T) {
	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	another, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, another.Close) })

	for _, pair := range []struct{ name, first, second string }{
		{"the root, then a subgraph", "", "a"},
		{"a subgraph, then the root", "a", ""},
		{"a subgraph, then one inside it", "a", "a/inner"},
		{"a subgraph, then the one it is inside", "a/inner", "a"},
		{"a subgraph, then one that has a node of its", "a", "b"},
		{"those two, the other first", "b", "a"},
		{"a subgraph inside one, then one that has a node of the outer", "a/inner", "b"},
		{"the root, then a subgraph that has no node", "", "empty"},
		{"a subgraph that has no node, then the root", "empty", ""},
	} {
		for _, engine := range overlapEngines() {
			t.Run(pair.name+", "+engine, func(t *testing.T) {
				root, err := graphviz.ParseBytes([]byte(overlapSource))
				if err != nil {
					t.Fatal(err)
				}

				defer closeOrError(t, root.Close)

				//nolint:contextcheck // SubGraphByName takes no context
				first, second := overlapGraph(t, root, pair.first), overlapGraph(t, root, pair.second)

				if err := c.Layout(ctx, first, engine); err != nil {
					t.Fatal(err)
				}

				before := atOnceRendered(ctx, t, c, first, "svg")

				if err := another.Layout(ctx, second, engine); !errors.Is(err, gvc.ErrOverlap) {
					t.Fatalf("Layout over a layout it overlaps returned %v, want gvc.ErrOverlap", err)
				}

				if after := atOnceRendered(ctx, t, c, first, "svg"); after != before {
					t.Errorf("the graph laid out is not drawn as before the layout refused (%d bytes, %d before)",
						len(after), len(before))
				}

				// Laid out again, as it may be: its own layout is not in its way.
				if err := c.Layout(ctx, first, engine); err != nil {
					t.Errorf("the graph laid out is not laid out again: %v", err)
				}

				if err := c.FreeLayout(ctx, first); err != nil {
					t.Fatal(err)
				}

				if err := another.Layout(ctx, second, engine); err != nil {
					t.Fatalf("Layout once the other layout is freed: %v", err)
				}

				atOnceRendered(ctx, t, another, second, "svg")

				if err := c.Layout(ctx, first, engine); !errors.Is(err, gvc.ErrOverlap) {
					t.Errorf("the other way, Layout returned %v, want gvc.ErrOverlap", err)
				}

				if err := another.FreeLayout(ctx, second); err != nil {
					t.Error(err)
				}
			})
		}
	}
}

// Graphs of one root that have no node in common, and none inside the
// other, are laid out side by side: each draws as it did alone, and they
// are freed in either order.
func TestGraphsThatDoNotOverlapAreLaidOutSideBySide(t *testing.T) {
	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	for _, pair := range []struct{ name, first, second string }{
		{"two subgraphs", "c", "b"},
		{"a subgraph inside one, and another", "a/inner", "c"},
		{"a subgraph that has no node, and another", "empty", "c"},
	} {
		for _, engine := range overlapEngines() {
			for _, firstFreed := range []bool{true, false} {
				order := ", the first freed first"
				if !firstFreed {
					order = ", the second freed first"
				}

				t.Run(pair.name+", "+engine+order, func(t *testing.T) {
					root, err := graphviz.ParseBytes([]byte(overlapSource))
					if err != nil {
						t.Fatal(err)
					}

					defer closeOrError(t, root.Close)

					//nolint:contextcheck // SubGraphByName takes no context
					first, second := overlapGraph(t, root, pair.first), overlapGraph(t, root, pair.second)

					if err := c.Layout(ctx, first, engine); err != nil {
						t.Fatal(err)
					}

					alone := atOnceRendered(ctx, t, c, first, "svg")

					if err := c.Layout(ctx, second, engine); err != nil {
						t.Fatalf("Layout beside a layout it does not overlap: %v", err)
					}

					if beside := atOnceRendered(ctx, t, c, first, "svg"); beside != alone {
						t.Errorf("the first graph is not drawn as it was alone (%d bytes, %d alone)",
							len(beside), len(alone))
					}

					atOnceRendered(ctx, t, c, second, "svg")

					// Its own layout is not in a graph's way, beside another's
					// as alone.
					if err := c.Layout(ctx, first, engine); err != nil {
						t.Errorf("the first graph is not laid out again beside the second: %v", err)
					}

					if again := atOnceRendered(ctx, t, c, first, "svg"); again != alone {
						t.Errorf("the first graph, laid out again, is not drawn as it was (%d bytes, %d before)",
							len(again), len(alone))
					}

					if !firstFreed {
						first, second = second, first
					}

					if err := c.FreeLayout(ctx, first); err != nil {
						t.Error(err)
					}

					if err := c.FreeLayout(ctx, second); err != nil {
						t.Error(err)
					}
				})
			}
		}
	}
}

// With more than two layouts at once, a graph is held against each: one it
// overlaps among several it does not is enough to refuse it.
func TestAGraphIsHeldAgainstEveryLayoutThereIs(t *testing.T) {
	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	for _, engine := range overlapEngines() {
		t.Run(engine, func(t *testing.T) {
			root, err := graphviz.ParseBytes([]byte(overlapSource))
			if err != nil {
				t.Fatal(err)
			}

			defer closeOrError(t, root.Close)

			//nolint:contextcheck // SubGraphByName takes no context
			a, b, alone := overlapGraph(t, root, "a"), overlapGraph(t, root, "b"), overlapGraph(t, root, "c")

			//nolint:contextcheck // SubGraphByName takes no context
			empty := overlapGraph(t, root, "empty")

			// c, then b and the subgraph with no node beside it: no two of
			// the three have a node in common.
			for _, graph := range []*graphviz.Graph{alone, b, empty} {
				if err := c.Layout(ctx, graph, engine); err != nil {
					t.Fatal(err)
				}
			}

			// a has a node of b and none of c; the root has them all inside.
			for name, graph := range map[string]*graphviz.Graph{"a": a, "the root": root} {
				if err := c.Layout(ctx, graph, engine); !errors.Is(err, gvc.ErrOverlap) {
					t.Errorf("Layout of %s beside three layouts returned %v, want gvc.ErrOverlap", name, err)
				}
			}

			if err := c.FreeLayout(ctx, b); err != nil {
				t.Fatal(err)
			}

			if err := c.Layout(ctx, a, engine); err != nil {
				t.Errorf("Layout of a beside c, once b is freed: %v", err)
			}

			if err := c.Layout(ctx, root, engine); !errors.Is(err, gvc.ErrOverlap) {
				t.Errorf("Layout of the root beside three layouts returned %v, want gvc.ErrOverlap", err)
			}

			for _, graph := range []*graphviz.Graph{a, alone, empty} {
				if err := c.FreeLayout(ctx, graph); err != nil {
					t.Error(err)
				}
			}

			if err := c.Layout(ctx, root, engine); err != nil {
				t.Errorf("Layout of the root once every layout is freed: %v", err)
			}

			if err := c.FreeLayout(ctx, root); err != nil {
				t.Error(err)
			}
		})
	}
}

// A graph that has no layout of its own is not freed of one: a cluster
// carries what the layout of the graph it is inside put on it, its label
// and its box, and the root was drawn without them after the free. The
// graphviz package's Render of such a graph, which is refused, frees
// nothing either.
func TestAGraphWithNoLayoutIsNotFreedOfOne(t *testing.T) {
	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	gv, err := graphviz.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, gv.Close) })

	const source = `digraph R {
  subgraph cluster_a { label="the cluster"; a1 -> a2 }
  subgraph b { b1 -> b2 }
  a2 -> b1
}`

	for _, format := range []string{"svg", "png"} {
		root := atOnceParsed(t, source)

		cluster, err := root.SubGraphByName("cluster_a")
		if err != nil || cluster == nil {
			t.Fatalf("no cluster_a: %v", err)
		}

		if err = c.Layout(ctx, root, "dot"); err != nil {
			t.Fatal(err)
		}

		before := atOnceRendered(ctx, t, c, root, format)

		if !strings.Contains(atOnceRendered(ctx, t, c, root, "svg"), "the cluster") {
			t.Fatal("the cluster's label is not drawn: the test saw nothing")
		}

		if err = c.FreeLayout(ctx, cluster); err != nil {
			t.Errorf("FreeLayout of a graph that has no layout: %v", err)
		}

		if after := atOnceRendered(ctx, t, c, root, format); after != before {
			t.Errorf("%s: after FreeLayout of its cluster, which has no layout, the root is not drawn as before"+
				" (%d bytes, %d before)", format, len(after), len(before))
		}

		var out bytes.Buffer

		err = gv.Render(ctx, cluster, graphviz.Format(format), &out)
		if !errors.Is(err, gvc.ErrOverlap) || out.Len() != 0 {
			t.Errorf("%s: Render of a cluster of a graph that has a layout returned %v and %d bytes,"+
				" want gvc.ErrOverlap and none", format, err, out.Len())
		}

		if after := atOnceRendered(ctx, t, c, root, format); after != before {
			t.Errorf("%s: after the Render refused, the root is not drawn as before (%d bytes, %d before)",
				format, len(after), len(before))
		}

		if err = c.FreeLayout(ctx, root); err != nil {
			t.Error(err)
		}
	}
}
