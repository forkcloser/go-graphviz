package graphviz_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"golang.org/x/image/font/opentype"

	"github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/cgraph"
	"github.com/forkcloser/go-graphviz/gvc"
)

const laidOutSource = `digraph { subgraph cluster_s { a; b } subgraph cluster_t { c } d; a -> c; b -> c; c -> d }`

// structuralChanges are the calls that add to a graph or take from it, each
// made on a graph parsed from laidOutSource.
func structuralChanges() map[string]func(g *cgraph.Graph) error {
	node := func(g *cgraph.Graph, name string) *cgraph.Node {
		n, err := g.NodeByName(name)
		if err != nil || n == nil {
			panic("no node " + name)
		}

		return n
	}

	sub := func(g *cgraph.Graph, name string) *cgraph.Graph {
		s, err := g.SubGraphByName(name)
		if err != nil || s == nil {
			panic("no subgraph " + name)
		}

		return s
	}

	return map[string]func(g *cgraph.Graph) error{
		"a node is made by name": func(g *cgraph.Graph) error {
			_, err := g.CreateNodeByName("new")

			return err
		},
		"a subgraph takes a node in": func(g *cgraph.Graph) error {
			_, err := sub(g, "cluster_t").CreateSubNode(node(g, "d"))

			return err
		},
		"an edge is made by name": func(g *cgraph.Graph) error {
			_, err := g.CreateEdgeByName("fresh", node(g, "d"), node(g, "a"))

			return err
		},
		"a subgraph takes a node in by ID": func(g *cgraph.Graph) error {
			id, err := node(g, "d").ID()
			if err != nil {
				panic(err)
			}

			_, err = sub(g, "cluster_t").CreateSubNodeByID(id)

			return err
		},
		"a subgraph takes an edge in": func(g *cgraph.Graph) error {
			edge, err := g.FirstOut(node(g, "c"))
			if err != nil || edge == nil {
				panic("no edge out of c")
			}

			_, err = sub(g, "cluster_t").CreateSubEdge(edge)

			return err
		},
		"a subgraph takes an edge in by ID": func(g *cgraph.Graph) error {
			edge, err := g.FirstOut(node(g, "c"))
			if err != nil || edge == nil {
				panic("no edge out of c")
			}

			id, err := edge.ID()
			if err != nil {
				panic(err)
			}

			_, err = sub(g, "cluster_t").CreateSubEdgeByID(id, node(g, "c"), node(g, "d"))

			return err
		},
		"a subgraph is made by name": func(g *cgraph.Graph) error {
			_, err := g.CreateSubGraphByName("cluster_new")

			return err
		},
		"a node is deleted": func(g *cgraph.Graph) error {
			_, err := g.DeleteNode(node(g, "b"))

			return err
		},
		"an edge is deleted": func(g *cgraph.Graph) error {
			edge, err := g.FirstOut(node(g, "a"))
			if err != nil || edge == nil {
				panic("no edge out of a")
			}

			_, err = g.DeleteEdge(edge)

			return err
		},
		"a node is deleted as an object": func(g *cgraph.Graph) error {
			return g.Delete(node(g, "d"))
		},
		"a subgraph is deleted as an object": func(g *cgraph.Graph) error {
			return g.Delete(sub(g, "cluster_s"))
		},
		"a subgraph is closed": func(g *cgraph.Graph) error {
			return sub(g, "cluster_t").Close()
		},
		"a node is deleted from a subgraph": func(g *cgraph.Graph) error {
			s := sub(g, "cluster_s")

			in, err := s.SubNode(node(g, "a"))
			if err != nil || in == nil {
				panic("a is not in cluster_s")
			}

			_, err = s.DeleteNode(in)

			return err
		},
	}
}

// Graphviz's layout points at the nodes and edges it laid out, and knows no
// other. A node or an edge made under a layout trapped the module at the
// next render, with every engine; a node deleted under dot's trapped it when
// the layout was freed, once the node's memory had been used again. A trap
// ends Graphviz for the process. The graph is as it was until its layout is
// freed: each call that would change it returns cgraph.ErrLaidOut and
// changes nothing, the graph renders as before, and the same call goes
// through once the layout is freed.
func TestAGraphWithALayoutKeepsItsStructure(t *testing.T) {
	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	render := func(t *testing.T, g *cgraph.Graph) string {
		t.Helper()

		var out bytes.Buffer
		if err := c.RenderData(ctx, g, "svg", &out); err != nil {
			t.Fatalf("RenderData: %v", err)
		}

		return out.String()
	}

	for _, engine := range []string{"dot", "neato", "fdp", "sfdp", "circo", "twopi", "osage", "patchwork"} {
		for name, change := range structuralChanges() {
			t.Run(engine+"/"+name, func(t *testing.T) {
				// Not parallel: a graph is the one rendered until the next
				// layout of any graph.
				g, err := graphviz.ParseBytes([]byte(laidOutSource))
				if err != nil {
					t.Fatal(err)
				}

				defer closeOrError(t, g.Close)

				if err := c.Layout(ctx, g, engine); err != nil {
					t.Fatalf("Layout: %v", err)
				}

				before := render(t, g)

				if err := change(g); !errors.Is(err, cgraph.ErrLaidOut) {
					t.Fatalf("under a layout the call returned %v, want cgraph.ErrLaidOut", err)
				}

				if after := render(t, g); after != before {
					t.Error("the graph is drawn otherwise after the refused call")
				}

				if err := c.FreeLayout(ctx, g); err != nil {
					t.Fatalf("FreeLayout: %v", err)
				}

				if err := change(g); err != nil {
					t.Fatalf("once the layout is freed the call returned %v", err)
				}

				if err := c.Layout(ctx, g, engine); err != nil {
					t.Fatalf("Layout after the change: %v", err)
				}

				render(t, g)

				if err := c.FreeLayout(ctx, g); err != nil {
					t.Fatalf("FreeLayout after the change: %v", err)
				}
			})
		}
	}
}

// A call that makes what is not there returns what is: under a layout it
// still does, and makes nothing.
func TestWhatAGraphHasIsFoundUnderALayout(t *testing.T) {
	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	g, err := graphviz.ParseBytes([]byte(laidOutSource))
	if err != nil {
		t.Fatal(err)
	}

	defer closeOrError(t, g.Close)

	err = c.Layout(ctx, g, "dot")
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if freeErr := c.FreeLayout(ctx, g); freeErr != nil {
			t.Error(freeErr)
		}
	}()

	a, err := g.CreateNodeByName("a")
	if err != nil || a == nil {
		t.Fatalf("CreateNodeByName of a node the graph has: %v, %v", a, err)
	}

	cNode, err := g.CreateNodeByName("c")
	if err != nil || cNode == nil {
		t.Fatalf("CreateNodeByName of a node the graph has: %v, %v", cNode, err)
	}

	s, err := g.CreateSubGraphByName("cluster_s")
	if err != nil || s == nil {
		t.Fatalf("CreateSubGraphByName of a subgraph the graph has: %v, %v", s, err)
	}

	in, err := s.CreateSubNode(a)
	if err != nil || in == nil {
		t.Fatalf("CreateSubNode of a node the subgraph has: %v, %v", in, err)
	}

	_, err = s.CreateSubNode(cNode)
	if !errors.Is(err, cgraph.ErrLaidOut) {
		t.Fatalf("CreateSubNode of a node the subgraph has not returned %v, want cgraph.ErrLaidOut", err)
	}

	nodes, err := g.NodeNum()
	if err != nil || nodes != 4 {
		t.Errorf("the graph has %d nodes (%v), want the 4 it was parsed with", nodes, err)
	}
}

// The layout of one graph of a root holds the root's other graphs too: they
// share their nodes.
func TestALayoutHoldsEveryGraphOfItsRoot(t *testing.T) {
	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	g, err := graphviz.ParseBytes([]byte(laidOutSource))
	if err != nil {
		t.Fatal(err)
	}

	defer closeOrError(t, g.Close)

	s, err := g.SubGraphByName("cluster_s")
	if err != nil || s == nil {
		t.Fatal("no cluster_s")
	}

	other, err := g.SubGraphByName("cluster_t")
	if err != nil || other == nil {
		t.Fatal("no cluster_t")
	}

	if err := c.Layout(ctx, s, "dot"); err != nil {
		t.Fatal(err)
	}

	if _, err := g.CreateNodeByName("new"); !errors.Is(err, cgraph.ErrLaidOut) {
		t.Errorf("a node made in the root under a subgraph's layout returned %v, want cgraph.ErrLaidOut", err)
	}

	if _, err := other.CreateNodeByName("new"); !errors.Is(err, cgraph.ErrLaidOut) {
		t.Errorf("a node made in another subgraph under a subgraph's layout returned %v, want cgraph.ErrLaidOut", err)
	}

	if err := c.FreeLayout(ctx, s); err != nil {
		t.Fatal(err)
	}

	if _, err := other.CreateNodeByName("new"); err != nil {
		t.Errorf("a node made once the subgraph's layout is freed returned %v", err)
	}
}

// The graph keeps its structure from the layout's start, not from its end:
// a call made from inside the layout, a font loader's here, changes it no
// more than one made after.
func TestAGraphBeingLaidOutKeepsItsStructure(t *testing.T) {
	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	const asking = "a font whose loader asks for a node"

	g, err := graphviz.ParseBytes([]byte(`digraph { a [fontname="` + asking + `"]; a -> b }`))
	if err != nil {
		t.Fatal(err)
	}

	defer closeOrError(t, g.Close)

	var answers []error

	graphviz.SetFontLoader(func(_ context.Context, textFont *graphviz.TextFont) (*opentype.Font, error) {
		if textFont.Name() == asking { //nolint:contextcheck // a TextFont's getters read memory and take no context
			//nolint:contextcheck // CreateNodeByName takes no context
			_, err := g.CreateNodeByName("new")
			answers = append(answers, err)
		}

		return nil, nil //nolint:nilnil // no font asks for the usual resolution
	})
	t.Cleanup(func() { graphviz.SetFontLoader(nil) })

	if err := c.Layout(ctx, g, "dot"); err != nil {
		t.Fatal(err)
	}

	if len(answers) == 0 {
		t.Fatal("the font loader was not asked during the layout: the test saw nothing")
	}

	for _, err := range answers {
		if !errors.Is(err, cgraph.ErrLaidOut) {
			t.Errorf("a node made from inside the layout returned %v, want cgraph.ErrLaidOut", err)
		}
	}

	if nodes, err := g.NodeNum(); err != nil || nodes != 2 {
		t.Errorf("the graph has %d nodes (%v), want the 2 it was parsed with", nodes, err)
	}

	if err := c.FreeLayout(ctx, g); err != nil {
		t.Error(err)
	}
}

// What frees a layout gives the graph back: Layout itself after a layout
// that failed, and the graphviz package's Render.
func TestAGraphWhoseLayoutIsGoneChangesAgain(t *testing.T) {
	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	t.Run("a layout that failed", func(t *testing.T) {
		const refused = "a font the loader refuses, for the structure test"

		graphviz.SetFontLoader(func(_ context.Context, textFont *graphviz.TextFont) (*opentype.Font, error) {
			if textFont.Name() == refused { //nolint:contextcheck // a TextFont's getters read memory and take no context
				return nil, errFontRefused
			}

			return nil, nil //nolint:nilnil // no font asks for the usual resolution
		})
		defer graphviz.SetFontLoader(nil)

		g, err := graphviz.ParseBytes([]byte(`digraph { a [fontname="` + refused + `"] }`))
		if err != nil {
			t.Fatal(err)
		}

		defer closeOrError(t, g.Close)

		if err := c.Layout(ctx, g, "dot"); !errors.Is(err, errFontRefused) {
			t.Fatalf("Layout returned %v, want the font loader's error", err)
		}

		//nolint:contextcheck // CreateNodeByName takes no context
		if _, err := g.CreateNodeByName("new"); err != nil {
			t.Errorf("a node made after a layout that failed returned %v", err)
		}
	})

	t.Run("Render", func(t *testing.T) {
		gv, err := graphviz.New(ctx)
		if err != nil {
			t.Fatal(err)
		}

		defer closeOrError(t, gv.Close)

		g, err := graphviz.ParseBytes([]byte(laidOutSource))
		if err != nil {
			t.Fatal(err)
		}

		defer closeOrError(t, g.Close)

		var out bytes.Buffer
		if err := gv.Render(ctx, g, graphviz.SVG, &out); err != nil {
			t.Fatal(err)
		}

		//nolint:contextcheck // CreateNodeByName takes no context
		if _, err := g.CreateNodeByName("new"); err != nil {
			t.Errorf("a node made after Render returned %v", err)
		}
	})
}

// A root closed with a layout on, its own or a subgraph's, leaves the layout
// in the module, and its address to a later graph: that graph is not taken
// for one that has a layout. In a process of its own: the layouts it leaves
// are the module's for good.
func TestAGraphParsedWhereOneWasClosedWithItsLayoutChanges(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	for _, laidOut := range []string{"the root", "its subgraph"} {
		for round := range 200 {
			g, err := graphviz.ParseBytes([]byte(`digraph { subgraph s { a -> b } }`))
			if err != nil {
				t.Fatal(err)
			}

			if _, err = g.CreateNodeByName("new"); err != nil {
				t.Fatalf("%s laid out, round %d: a node made in a graph just parsed returned %v", laidOut, round, err)
			}

			of := g

			if laidOut == "its subgraph" {
				if of, err = g.SubGraphByName("s"); err != nil || of == nil {
					t.Fatalf("no subgraph s: %v", err)
				}
			}

			if err := c.Layout(ctx, of, "dot"); err != nil {
				t.Fatal(err)
			}

			if err := g.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}
