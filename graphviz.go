// Package graphviz is the library for a program that reads or builds graphs
// and renders them: a Graphviz instance built from the embedded WebAssembly
// module, which lays a graph out, renders it and frees the layout in one
// call, and the graph itself.
//
// The graph is the cgraph package's, all of which is named here, so that a
// program imports this package alone. Of the gvc package, Graphviz's own
// sequence (a context, and a layout its caller makes, renders and frees) and
// the plugins a render is made of, this package names the errors its
// functions return and what a font loader is written with, and no more: a
// program that needs the rest imports gvc, and gives NewWithPlugins the
// plugins it made there.
//
// One WebAssembly module serves the whole process, and Graphviz is
// single-threaded, so calls are serialized: instances and graphs may be used
// from any goroutine, and a call waits for the one in progress. Render,
// RenderImage and RenderFilename hold the module from layout to the end of
// the render, so the same graph may be rendered from several goroutines.
//
// A caller sequencing gvc's Layout, RenderData and FreeLayout itself renders
// the graph the process laid out last and no other: a layout of any graph,
// on any context and from any goroutine, takes its place, and a render of
// the earlier one returns gvc.ErrNotLaidOutLast. Such a caller makes its
// calls inside gvc.Exclusive, which holds the module across them as Render
// does and keeps the layouts of other goroutines out. While a layout runs
// no graph can be rendered.
//
// A callback a layout or a render makes (a FontLoader, or a method of a
// plugin's gvc.RenderEngine) runs inside that call and may use the API on
// the same goroutine, but for what would take the graph, its layout or Graphviz
// itself from under the call. A layout, a render, the Close of an instance,
// and the FreeLayout and the Close of the graph being laid out or rendered
// return ErrInProgress from a callback and do nothing: they are made
// once the call has returned. Another goroutine's call waits until the
// render ends. The context and the handles
// a callback receives (a TextFont; for a render engine its gvc.Job, and the
// points, spans and colours of it) identify that call to the lock, so a
// callback must not hand them to another goroutine while it runs; the
// points, spans, boxes and colours are copies that are freed when the
// callback returns, so they are not to be kept past it either.
//
// Getters that return a value and no error (Symbol.Name, TextFont.Size,
// gvc's Job.Width, …) read the WebAssembly module's memory and panic if
// that read fails. A handle this API gives out always points into that
// memory, so the panic marks a bug in this library, not a misuse; inside a
// render's callback it comes back from the render as ErrCallbackPanic.
package graphviz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"iter"
	"sync/atomic"

	"github.com/forkcloser/go-xos"

	"github.com/forkcloser/go-graphviz/cgraph"
	"github.com/forkcloser/go-graphviz/gvc"
	"github.com/forkcloser/go-graphviz/internal/wasm"
)

type Graphviz struct {
	ctx  *gvc.Context
	name string
	dir  *GraphDescriptor
	// layout is read by a render and set by SetLayout, from any goroutine.
	layout atomic.Pointer[Layout]
}

type Layout string

const (
	CIRCO     Layout = "circo"
	DOT       Layout = "dot"
	FDP       Layout = "fdp"
	NEATO     Layout = "neato"
	NOP       Layout = "nop"
	NOP1      Layout = "nop1"
	NOP2      Layout = "nop2"
	OSAGE     Layout = "osage"
	PATCHWORK Layout = "patchwork"
	SFDP      Layout = "sfdp"
	TWOPI     Layout = "twopi"
)

type Format string

const (
	// GV is the graph written back as DOT, with the computed layout on it
	// (dot -Tgv, or -Tdot). As in Graphviz, the render writes the layout onto
	// the graph as attributes (pos, width, height, …), and they stay on it.
	GV Format = "gv"
	// XDOT is GV with Graphviz's drawing operations added (dot -Txdot). They
	// are written onto the graph too (_draw_, _ldraw_, …), so a later GV
	// render of the same graph carries them; parse the graph again for a
	// clean GV.
	XDOT Format = "xdot"
	SVG  Format = "svg"
	PNG  Format = "png"
	JPG  Format = "jpg"
)

func New(ctx context.Context) (*Graphviz, error) {
	gctx, err := gvc.New(ctx)
	if err != nil {
		return nil, err
	}

	return newGraphviz(gctx), nil
}

// newGraphviz is an instance on gctx with the defaults: directed graphs,
// the dot layout.
func newGraphviz(gctx *gvc.Context) *Graphviz {
	g := &Graphviz{ctx: gctx, dir: Directed}

	layout := DOT
	g.layout.Store(&layout)

	return g
}

// NewWithPlugins is New with the plugins given, and no other, in place of
// gvc.DefaultPlugins: the render, device, image-loading and text-layout
// plugins the gvc package makes.
func NewWithPlugins(ctx context.Context, plugins ...gvc.Plugin) (*Graphviz, error) {
	gctx, err := gvc.NewWithPlugins(ctx, plugins...)
	if err != nil {
		return nil, err
	}

	return newGraphviz(gctx), nil
}

// Close frees the instance. It may be called while another goroutine
// renders with the instance: that render is whole, or it returns
// ErrClosed, as every render after it does. A second Close does nothing.
// From a callback of a layout or a render it returns ErrInProgress and
// the instance stays open.
func (g *Graphviz) Close() error {
	return g.ctx.Close()
}

// SetLayout names the layout engine the instance's next renders use. A
// render that has started keeps the engine it started with.
func (g *Graphviz) SetLayout(layout Layout) *Graphviz {
	g.layout.Store(&layout)

	return g
}

// Render lays graph out with the instance's layout engine, renders it in
// format and writes the result to w.
//
// An error that is ErrReported comes after the write: the render is
// whole, and Graphviz reported an error on the way, during the layout (a
// label it could not read, for one) or during the render. RenderImage
// returns its image with such an error, and RenderFilename has written its
// file.
//
// Graphviz's dot, from 16.1.2, renders nothing for a graph whose layout
// reported an error. A caller that wants the same calls gvc's Layout,
// RenderData and FreeLayout itself, inside gvc.Exclusive, and does not
// render after a Layout that returns gvc.ErrReported.
//
// One render runs at a time in the process, and ctx is honoured until this
// one starts: when ctx is done before its turn comes, Render returns ctx's
// error and nothing is laid out or written. A layout or a render that is
// running is not interrupted, whatever ctx does: the engine cannot be
// stopped without ending it for the whole process. RenderImage and
// RenderFilename take their context the same way.
func (g *Graphviz) Render(ctx context.Context, graph *Graph, format Format, w io.Writer) error {
	var buf bytes.Buffer

	reported, err := g.laidOut(ctx, graph, func(ctx context.Context) error {
		return g.ctx.RenderData(ctx, graph, string(format), &buf)
	})
	if err != nil {
		return err
	}

	// Written after the module is released: a slow writer must not hold up
	// every other render in the process.
	if _, err := w.Write(buf.Bytes()); err != nil {
		return fmt.Errorf("writing the rendered %s: %w", format, err)
	}

	return reported
}

// RenderImage lays graph out with the instance's layout engine and returns
// it drawn as an image.
func (g *Graphviz) RenderImage(ctx context.Context, graph *Graph) (image.Image, error) {
	var img image.Image

	reported, err := g.laidOut(ctx, graph, func(ctx context.Context) error {
		var err error

		img, err = g.ctx.RenderImage(ctx, graph, string(PNG))

		return err
	})
	if err != nil {
		return nil, err
	}

	return img, reported
}

// RenderFilename lays graph out with the instance's layout engine and writes
// it, rendered in format, to the file at path.
func (g *Graphviz) RenderFilename(ctx context.Context, graph *Graph, format Format, path string) error {
	var buf bytes.Buffer

	reported := g.Render(ctx, graph, format, &buf)
	if reported != nil && !errors.Is(reported, gvc.ErrReported) {
		return reported
	}

	// Written once the render has returned: a renderer's error is known
	// only then, and a render that failed leaves the file as it was.
	// #nosec G306 -- the caller names its own output file, readable like the dot command's
	if err := xos.WriteFile(path, buf.Bytes(), outputFileMode); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}

	return reported
}

// outputFileMode is the mode RenderFilename creates a file with: readable
// by all, as the dot command's output is.
const outputFileMode = 0o644

// Graph opens a new root graph, named and typed by the options given; the
// options apply to this graph only, and the next call starts again from the
// defaults the instance was created with (unnamed, directed).
func (g *Graphviz) Graph(option ...GraphOption) (*Graph, error) {
	// A fresh value for the options to write on, with the instance's
	// defaults: the instance itself is not theirs to change.
	call := Graphviz{name: g.name, dir: g.dir}
	for _, opt := range option {
		opt(&call)
	}

	graph, err := cgraph.Open(call.name, call.dir)
	if err != nil {
		return nil, err
	}

	return graph, nil
}

// laidOut lays graph out, runs render, and frees the layout, holding the
// module from the layout to the free: the layout lives on the graph, so a
// render of the same graph from another goroutine must not lay it out again
// or free it in between.
//
// What Graphviz reported while each step went on to its end
// (gvc.ErrReported) comes back as reported, apart from err: a layout that
// reported is rendered all the same. When a step fails, what was reported
// before it is told in the failure and is no gvc.ErrReported any more.
func (g *Graphviz) laidOut(
	ctx context.Context,
	graph *Graph,
	render func(context.Context) error,
) (reported, err error) {
	// went sorts a step's error: one that is reported is kept and the step
	// counts as done.
	went := func(step error) error {
		if errors.Is(step, gvc.ErrReported) {
			reported = errors.Join(reported, step)

			return nil
		}

		return step
	}

	err = wasm.Exclusive(ctx, func(ctx context.Context) (err error) {
		// A Layout that returns an error has left nothing to free, and one
		// that did not start has freed nothing of the caller's.
		if err = went(g.ctx.Layout(ctx, graph, string(*g.layout.Load()))); err != nil {
			return err
		}

		defer func() {
			err = errors.Join(err, went(g.ctx.FreeLayout(ctx, graph)))
		}()

		return went(render(ctx))
	})
	if err != nil && reported != nil {
		// The text alone: in the chain it would say the output is there.
		return nil, fmt.Errorf("%w (before it: %s)", err, reported.Error())
	}

	return reported, err
}

// SetFileSystem names the file system every file a graph names is read from:
// the files Graphviz opens, node images among them, the images the renderer
// draws, and a font named by the path of its file. The fonts installed on
// the machine, which a graph names by family, are read from the machine.
// nil restores the default, the host's. It is process-wide,
// for every instance, and takes effect on the next file opened, renders in
// progress included.
//
// A name is read as an fs.FS name with any leading slash removed, so
// image="/a/b.png" opens a/b.png. On the host, a name is tried from the
// working directory and then from the root.
func SetFileSystem(fsys fs.FS) {
	wasm.SetWasmFileSystem(fsys)
}

// ParseBytes reads the first graph of the DOT text given: see
// cgraph.ParseBytes. An error that is ErrNoGraph is a text with no graph in
// it.
func ParseBytes(text []byte) (*Graph, error) {
	return cgraph.ParseBytes(text)
}

// ParseFile is ParseBytes of the file at path.
func ParseFile(path string) (*Graph, error) {
	return cgraph.ParseFile(path)
}

// ParseAll reads every graph of the DOT text given, in turn: see
// cgraph.ParseAll. ParseBytes reads the first alone.
func ParseAll(text []byte) iter.Seq2[*Graph, error] {
	return cgraph.ParseAll(text)
}

// Canon returns s as the DOT writer would print it, quoted and escaped as
// needed, or between angle brackets when html is not zero: see cgraph.Canon.
func Canon(s string, html int) (string, error) {
	return cgraph.Canon(s, html)
}

// CanonStr returns s quoted and escaped as the DOT writer would print it:
// see cgraph.CanonStr.
func CanonStr(s string) (string, error) {
	return cgraph.CanonStr(s)
}

// SetFontLoader names the function that supplies the font a text is set in,
// for every instance: see FontLoader. nil removes it.
func SetFontLoader(loader FontLoader) {
	gvc.SetFontLoader(loader)
}

// Version is the Graphviz release the embedded WebAssembly module was built
// from, its numbers alone (major.minor.patch), as the module itself answers:
// it is read from the module at every call and held nowhere in this package,
// so it cannot differ from the engine that lays out and renders.
func Version() (string, error) {
	return wasm.Version(context.Background())
}

// SetWarningWriter names where Graphviz's warnings go, as the lines Graphviz
// prints them; nil drops them, which is the default. Errors are not written
// there: the call that caused one returns it.
//
// The writer is called from inside the call that Graphviz warns during, a
// fragment of the line at a time, and may use the API there as a render's
// callback does: what its own calls report is theirs.
//
// SetWarningWriter does not wait for a write in progress: the writer it
// replaces may still be written the fragment it was being written when
// SetWarningWriter returns.
func SetWarningWriter(w io.Writer) {
	wasm.SetWarningWriter(w)
}
