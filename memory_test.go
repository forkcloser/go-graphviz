package graphviz_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"io/fs"
	"os"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/gvc"
	"github.com/forkcloser/go-graphviz/internal/wasm"
)

// aloneEnv names, in the process a test runs in by itself, that test.
const aloneEnv = "GO_GRAPHVIZ_TEST_ALONE"

// aloneDeadline is what a test may take in its own process: thousands of
// renders, under the race detector, on the slowest runner.
const aloneDeadline = 8 * time.Minute

// alone runs the calling test in a process of its own, and reports whether
// this process is that one: a test that measures the module's memory begins
// with `if !alone(t) { return }`. The module is one for the process and its
// memory never shrinks, so after other tests it has room to spare, which
// takes what a call leaks: memoryGrowth then sees no growth, and the test
// passes over the leak it is there for.
func alone(t *testing.T) bool {
	t.Helper()

	if os.Getenv(aloneEnv) == t.Name() {
		return true
	}

	cmd := childWithin(t, aloneDeadline, os.Args[0], "-test.run=^"+regexp.QuoteMeta(t.Name())+"$", "-test.v")

	cmd.Env = append(os.Environ(), aloneEnv+"="+t.Name())

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("in a process of its own: %v\n%s", err, out)
	}

	return false
}

// memoryGrowth runs op n times after a warm-up and returns how far the
// module's memory grew. Memory grows in 64 KiB pages and never shrinks, so
// a leak of a few dozen bytes a call shows after a few thousand calls, in a
// module that has no room to spare: memoryGrowth is for a test that runs
// alone, and stops one that does not.
func memoryGrowth(n int, op func()) uint32 {
	if os.Getenv(aloneEnv) == "" {
		panic("memoryGrowth: the test does not begin with alone(t)")
	}

	op()

	before := wasm.MemorySize()

	for range n {
		op()
	}

	return wasm.MemorySize() - before
}

// Rendering, in PNG as in SVG, leaves nothing in the module: the output
// Graphviz allocates for the caller is freed, the device writes into it
// instead of replacing it, and a struct field read in a callback is the
// field, not a copy. A render used to leave about 4.5 KiB.
func TestRenderLeavesNoMemory(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	g, err := graphviz.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	for _, format := range []graphviz.Format{graphviz.PNG, graphviz.SVG} {
		growth := memoryGrowth(2000, func() {
			graph, err := graphviz.ParseBytes([]byte(`digraph { a -> b; b [shape=box label="text"] }`))
			if err != nil {
				t.Fatal(err)
			}

			var out bytes.Buffer
			if err := g.Render(ctx, graph, format, &out); err != nil {
				t.Fatal(err)
			}

			closeOrError(t, graph.Close)
		})

		if growth != 0 {
			t.Errorf("%s: memory grew %d KiB over 2000 renders", format, growth/1024)
		}
	}
}

// Making and closing an instance leaves nothing in the module, whatever
// plugins it is made with: the default plugins and the list Graphviz loads
// them from are built once and shared, and a context frees the list it was
// made from with itself. Each instance used to leave about 4 KiB, then the
// 48 bytes of its list; one made with no plugins about 130, and one with
// plugins of its own a few hundred, the list's symbol, library and names.
func TestNewLeavesNoMemory(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	render, err := graphviz.NewRenderPlugin(ctx, "count", new(graphviz.DefaultRenderEngine))
	if err != nil {
		t.Fatal(err)
	}

	device, err := graphviz.NewDevicePlugin(ctx, "count:count")
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		make func() (*graphviz.Graphviz, error)
	}{
		{"default plugins", func() (*graphviz.Graphviz, error) { return graphviz.New(ctx) }},
		{"no plugins", func() (*graphviz.Graphviz, error) { return graphviz.NewWithPlugins(ctx) }},
		{"own plugins", func() (*graphviz.Graphviz, error) { return graphviz.NewWithPlugins(ctx, render, device) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			growth := memoryGrowth(4000, func() {
				g, err := tc.make()
				if err != nil {
					t.Fatal(err)
				}

				closeOrError(t, g.Close)
			})

			if growth != 0 {
				t.Errorf("memory grew %d KiB over 4000 instances", growth/1024)
			}
		})
	}
}

// A context with no plugins of its own is made from the built-in list,
// terminated: without the terminator Graphviz read past the end of the
// list, and making the context failed or not depending on what followed.
func TestNewWithNoPlugins(t *testing.T) {
	for range 100 {
		c, err := gvc.NewWithPlugins(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		closeOrError(t, c.Close)
	}
}

// trackingFS counts the files open on a file system, its root aside.
type trackingFS struct {
	fstest.MapFS

	mu   sync.Mutex
	open int
}

type trackedFile struct {
	fs.File

	owner *trackingFS
}

// Seek and ReadAt pass through: Graphviz rewinds and reads an image's
// header through them.
func (f *trackedFile) Seek(offset int64, whence int) (int64, error) {
	seeker, ok := f.File.(io.Seeker)
	if !ok {
		return 0, errors.ErrUnsupported
	}

	return seeker.Seek(offset, whence)
}

func (f *trackedFile) ReadAt(p []byte, offset int64) (int, error) {
	reader, ok := f.File.(io.ReaderAt)
	if !ok {
		return 0, errors.ErrUnsupported
	}

	return reader.ReadAt(p, offset)
}

func (f *trackedFile) Close() error {
	f.owner.mu.Lock()
	f.owner.open--
	f.owner.mu.Unlock()

	return f.File.Close()
}

func (t *trackingFS) Open(name string) (fs.File, error) {
	file, err := t.MapFS.Open(name)
	if err != nil || name == "." {
		// The root is the directory the module mounts, open for good.
		return file, err
	}

	t.mu.Lock()
	t.open++
	t.mu.Unlock()

	return &trackedFile{File: file, owner: t}, nil
}

// Graphviz closes a node image's file once it has sized it: it kept up to
// 50 open for the life of the process, which on Windows pins them.
func TestNodeImageFilesClosed(t *testing.T) {
	images := &trackingFS{MapFS: fstest.MapFS{}}
	for _, name := range []string{"a.png", "b.png", "c.png"} {
		images.MapFS[name] = &fstest.MapFile{Data: encodePNG(t, solidImage(4, 4, color.RGBA{R: 255, A: 255}))}
	}

	renderWithImages(t, images,
		`digraph { a [image="a.png" label=""]; b [image="b.png" label=""]; c [image="c.png" label=""] }`,
		graphviz.PNG)

	images.mu.Lock()
	defer images.mu.Unlock()

	if images.open != 0 {
		t.Errorf("%d image files left open after the render", images.open)
	}
}

// countingEngine counts the jobs it begins.
type countingEngine struct {
	*graphviz.DefaultRenderEngine

	jobs int
}

func (e *countingEngine) BeginJob(_ context.Context, _ *graphviz.Job) error {
	e.jobs++

	return nil
}

// A context built with plugins of its own renders with them, however many
// such contexts came and went before: a plugin list kept for collected
// plugins would be handed to new ones at the same addresses, and the
// render would run the old, unregistered engine without error.
func TestCustomPluginsAfterCollection(t *testing.T) {
	ctx := t.Context()

	graph, err := graphviz.ParseBytes([]byte(`digraph { a -> b }`))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, graph.Close) })

	for round := range 100 {
		engine := &countingEngine{DefaultRenderEngine: new(graphviz.DefaultRenderEngine)}

		render, err := graphviz.NewRenderPlugin(ctx, "count", engine)
		if err != nil {
			t.Fatal(err)
		}

		device, err := graphviz.NewDevicePlugin(ctx, "count:count")
		if err != nil {
			t.Fatal(err)
		}

		g, err := graphviz.NewWithPlugins(ctx, render, device)
		if err != nil {
			t.Fatal(err)
		}

		var out bytes.Buffer
		if err := g.Render(ctx, graph, "count", &out); err != nil {
			t.Fatal(err)
		}

		closeOrError(t, g.Close)
		// Collect the closed context's plugins, so the next round's can
		// take their addresses.
		debug.FreeOSMemory()

		if engine.jobs != 1 {
			t.Fatalf("round %d: the context's own engine began %d jobs, want 1", round, engine.jobs)
		}
	}
}

// A layout of a graph that has one frees the earlier one. Graphviz lays out
// over it: the earlier one stayed in the module, about 1.6 KiB for two
// nodes at each layout, and what one engine left on the graph trapped the
// module under the next ("out of bounds memory access" in dot_position).
func TestLayoutOverALayoutLeavesNoMemory(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	graph, err := graphviz.ParseBytes([]byte(`digraph { a -> b; b [shape=box label="text"] }`))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, graph.Close) })

	engines := []string{"dot", "neato", "circo"}
	round := 0

	growth := memoryGrowth(3000, func() {
		round++

		if layoutErr := c.Layout(ctx, graph, engines[round%len(engines)]); layoutErr != nil {
			t.Fatal(layoutErr)
		}
	})
	if growth != 0 {
		t.Errorf("3000 layouts of one graph, none freed, grew the module by %d bytes", growth)
	}

	var out bytes.Buffer
	if err = c.RenderData(ctx, graph, "svg", &out); err != nil || out.Len() == 0 {
		t.Errorf("the graph laid out last of them renders %d bytes, %v", out.Len(), err)
	}

	if err = c.FreeLayout(ctx, graph); err != nil {
		t.Error(err)
	}
}

// The images a graph names leave nothing in the module once another graph
// is laid out, whatever their names: Graphviz keeps every image it has
// sized, by name, for as long as the process lives, and a process whose
// graphs name ever new files (one a request, a temporary name) grew by
// about 134 bytes a name, without end. With an imagepath on the graph
// Graphviz drops them at each layout and keeps their names, which grew it
// the same way.
func TestImageNamesLeaveNoMemory(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	const names = 3000

	// Every name is a file there is: one the file system does not have is
	// not sized, and kept nowhere.
	data := encodePNG(t, solidImage(8, 8, color.RGBA{R: 255, A: 255}))
	files := fstest.MapFS{}

	for i := range 2 * (names + 1) {
		files["pics/"+imageName(i)] = &fstest.MapFile{Data: data}
	}

	graphviz.SetFileSystem(files)
	t.Cleanup(func() { graphviz.SetFileSystem(nil) })

	g, err := graphviz.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	next := 0

	for name, dot := range map[string]string{
		"a name with its directory": `digraph { a [shape=box label="" image="pics/%s"] }`,
		"a name on the imagepath":   `digraph { imagepath="pics"; a [shape=box label="" image="%s"] }`,
	} {
		growth := memoryGrowth(names, func() {
			graph, err := graphviz.ParseBytes(fmt.Appendf(nil, dot, imageName(next)))
			if err != nil {
				t.Fatal(err)
			}

			next++

			var out bytes.Buffer
			if err := g.Render(ctx, graph, graphviz.SVG, &out); err != nil {
				t.Fatal(err)
			}

			if !bytes.Contains(out.Bytes(), []byte("<image")) {
				t.Fatalf("%s: the image is not drawn: the test saw nothing", name)
			}

			closeOrError(t, graph.Close)
		})

		if growth != 0 {
			t.Errorf("%s: memory grew %d KiB over %d graphs, each with an image of a new name",
				name, growth/1024, names)
		}
	}
}

// imageName is the name of the i-th image file of a test.
func imageName(i int) string {
	return fmt.Sprintf("image-%06d.png", i)
}

// The fonts a graph's texts are set in leave nothing in the module once
// its layout is freed and no other is left: a context keeps every font it
// has met, by name, colour, style and size together, until it is closed,
// and an instance that lives as long as its process grew by an entry for
// every new one: about 87 bytes for a new name or a new size, twice that
// from an HTML label.
func TestFontsLeaveNoMemory(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	const fonts = 3000

	g, err := graphviz.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	next := 0

	for name, dot := range map[string]string{
		"a font name":                    `digraph { a [fontname="Font %d"] }`,
		"a font size":                    `digraph { a [fontsize="%d.5"] }`,
		"a font name in an HTML label":   `digraph { a [label=<<font face="Face %d">x</font>>] }`,
		"a font colour in an HTML label": `digraph { a [label=<<font color="#%06x">x</font>>] }`,
	} {
		growth := memoryGrowth(fonts, func() {
			next++

			graph, err := graphviz.ParseBytes(fmt.Appendf(nil, dot, next))
			if err != nil {
				t.Fatal(err)
			}

			if err := g.Render(ctx, graph, graphviz.SVG, io.Discard); err != nil {
				t.Fatalf("%s: %v", name, err)
			}

			closeOrError(t, graph.Close)
		})

		if growth != 0 {
			t.Errorf("%s: memory grew %d KiB over %d graphs, each with a new one", name, growth/1024, fonts)
		}
	}
}

// fdp gives a layout up when a node is in two clusters, neither inside the
// other, and reports it. What it had built by then went nowhere: about
// 14 KiB a layout for three nodes, more when the node is found inside a
// cluster, where the levels above had built theirs too. The layout given up
// leaves nothing once it is freed, and the next graph is laid out as ever.
func TestFdpLayoutGivenUpLeavesNoMemory(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	const layouts = 300

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	for name, dot := range map[string]string{
		"at the root": `digraph {
  subgraph cluster_a { n0; n1 }
  subgraph cluster_b { n0; n2 }
  n0 -> n1 -> n2
}`,
		"inside a cluster": `digraph {
  subgraph cluster_o {
    subgraph cluster_a { n0; n1 }
    subgraph cluster_b { n0; n2 }
    n3
  }
  subgraph cluster_p { n4; n5 }
  n0 -> n1 -> n2 -> n3 -> n4 -> n5
}`,
	} {
		growth := memoryGrowth(layouts, func() {
			graph, parseErr := graphviz.ParseBytes([]byte(dot))
			if parseErr != nil {
				t.Fatal(parseErr)
			}

			layoutErr := c.Layout(ctx, graph, "fdp")
			if !errors.Is(layoutErr, gvc.ErrReported) ||
				!strings.Contains(layoutErr.Error(), "is contained in two non-comparable clusters") {
				t.Fatalf("%s: the layout returned %v, want the two clusters reported", name, layoutErr)
			}

			if freeErr := c.FreeLayout(ctx, graph); freeErr != nil {
				t.Fatal(freeErr)
			}

			closeOrError(t, graph.Close)
		})
		if growth != 0 {
			t.Errorf("%s: memory grew %d KiB over %d layouts fdp gave up", name, growth/1024, layouts)
		}
	}

	// The layout given up leaves Graphviz's scale of input positions as it
	// found it: left as the graph given up had it, it was the scale of
	// every graph laid out after, whatever that graph's own.
	pinned := func() string {
		graph, parseErr := graphviz.ParseBytes(
			[]byte(`graph { a [pos="72,72!"]; b [pos="216,72!"]; c [pos="72,216!"]; a -- b -- c }`),
		)
		if parseErr != nil {
			t.Fatal(parseErr)
		}

		t.Cleanup(func() { closeOrError(t, graph.Close) })

		if layoutErr := c.Layout(ctx, graph, "neato"); layoutErr != nil {
			t.Fatal(layoutErr)
		}

		var out bytes.Buffer
		if renderErr := c.RenderData(ctx, graph, "svg", &out); renderErr != nil {
			t.Fatal(renderErr)
		}

		if freeErr := c.FreeLayout(ctx, graph); freeErr != nil {
			t.Fatal(freeErr)
		}

		return out.String()
	}

	before := pinned()

	scaled, err := graphviz.ParseBytes([]byte(`digraph {
  inputscale=36
  subgraph cluster_a { n0; n1 }
  subgraph cluster_b { n0; n2 }
  n0 -> n1 -> n2
}`))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, scaled.Close) })

	if err = c.Layout(ctx, scaled, "fdp"); !errors.Is(err, gvc.ErrReported) {
		t.Fatalf("the layout returned %v, want the two clusters reported", err)
	}

	if err = c.FreeLayout(ctx, scaled); err != nil {
		t.Fatal(err)
	}

	if after := pinned(); after != before {
		t.Error("a graph with pinned nodes is laid out by neato at another scale after a layout fdp gave up")
	}
}
