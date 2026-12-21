package graphviz_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/cgraph"
	"github.com/forkcloser/go-graphviz/gvc"
)

// A layout or a render given no graph, a nil one or a handle with no object
// behind it, returns cgraph.ErrNotAnObject and writes nothing, from gvc as
// from this package, and a free of it frees nothing. Layout dereferenced a
// nil graph before it entered the module, and so did every one of these
// calls a handle a program had made with new: a panic in the caller's
// goroutine, for an argument every other call refuses with an error.
func TestNoGraphIsAnErrorNotAPanic(t *testing.T) {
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

	for name, graph := range map[string]*cgraph.Graph{"nil": nil, "a handle with no object": new(cgraph.Graph)} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer

			file := filepath.Join(t.TempDir(), "out.svg")

			calls := layoutAndRendersOf(ctx, c, g, graph, &out, file)

			for call, do := range calls {
				if got := do(); !errors.Is(got, graphviz.ErrNotAnObject) {
					t.Errorf("%s: %v, want %v", call, got, graphviz.ErrNotAnObject)
				}
			}

			if out.Len() != 0 {
				t.Errorf("%d bytes were written for no graph", out.Len())
			}

			if _, statErr := os.Stat(file); !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("a file was written for no graph: %v", statErr)
			}

			if freeErr := c.FreeLayout(ctx, graph); freeErr != nil {
				t.Errorf("gvc FreeLayout: %v, want nil", freeErr)
			}
		})
	}

	// The instance and the context render after them.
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

// layoutAndRendersOf is every call that lays a graph out or renders it, of
// gvc and of this package, on graph: what each returns is asked by name.
func layoutAndRendersOf(
	ctx context.Context,
	c *gvc.Context,
	g *graphviz.Graphviz,
	graph *cgraph.Graph,
	out *bytes.Buffer,
	file string,
) map[string]func() error {
	return map[string]func() error{
		"gvc Layout":     func() error { return c.Layout(ctx, graph, "dot") },
		"gvc RenderData": func() error { return c.RenderData(ctx, graph, "svg", out) },
		"gvc RenderImage, png": func() error {
			_, imageErr := c.RenderImage(ctx, graph, "png")

			return imageErr
		},
		"gvc RenderImage, svg": func() error {
			_, imageErr := c.RenderImage(ctx, graph, "svg")

			return imageErr
		},
		"gvc RenderFilename": func() error { return c.RenderFilename(ctx, graph, "svg", file) },
		"Render":             func() error { return g.Render(ctx, graph, graphviz.SVG, out) },
		"RenderImage": func() error {
			_, imageErr := g.RenderImage(ctx, graph)

			return imageErr
		},
		"RenderFilename": func() error { return g.RenderFilename(ctx, graph, graphviz.SVG, file) },
	}
}
