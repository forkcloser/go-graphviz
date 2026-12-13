// Package gvc mirrors libgvc, Graphviz's layout and rendering context: the
// plugin registry, the render, device and image-loading plugins, and the
// raster renderer this module provides for PNG and JPEG output.
package gvc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // registers the decoder image.Decode needs
	_ "image/png"  // registers the decoder image.Decode needs
	"io"
	"strings"

	"go.farcloser.world/xos"

	"github.com/forkcloser/go-graphviz/cgraph"
	"github.com/forkcloser/go-graphviz/internal/wasm"
)

type Context struct {
	gvc     *wasm.Context
	plugins []Plugin
	// list is the entry the context's own plugins are listed under, freed
	// with the context; nil for a context on the shared default list.
	list *wasm.SymList
}

func New(ctx context.Context) (*Context, error) {
	plugins, err := DefaultPlugins(ctx)
	if err != nil {
		return nil, err
	}

	return NewWithPlugins(ctx, plugins...)
}

func NewWithPlugins(ctx context.Context, plugins ...Plugin) (*Context, error) {
	plgs, list, err := pluginLists(ctx, plugins)
	if err != nil {
		return nil, err
	}

	gvc, err := wasm.GetContextWithPlugins(ctx, plgs, 1)
	if err != nil {
		return nil, err
	}

	if gvc == nil {
		return nil, ErrNoContext
	}

	for _, plugin := range plugins {
		plugin.acquire()
	}

	return &Context{gvc: gvc, plugins: plugins, list: list}, nil
}

// Close frees the context, with the plugin list it was made from, which
// Graphviz keeps for the context's life and leaves. gvFreeContext returns
// the number of errors Graphviz has reported since the process started, not
// a status for this call, so that number is not an error here.
//
// Close frees once: a second Close does nothing, where it freed the
// context again in the module every instance shares and released the
// plugins a second time, the default ones the process's, and every PNG and
// JPEG rendered after it was empty. Layout and RenderData on a closed
// context return ErrClosed. From inside a layout or a render, by a callback
// of it, Close returns ErrInProgress and the context stays open.
//
// Close frees the layouts the context made: a graph it laid out has no
// layout after it, to render or to free, and is changed again. The texts
// of a layout are set in fonts its context keeps: left on the graph, the
// layout was drawn from freed memory by another context.
//
// The whole of it is one turn in the module, as the closed check of Layout
// and RenderData is part of theirs: a context may be closed from one
// goroutine while another renders with it, and the render is then whole or
// refused. Freed in several turns, a render waiting for the module got it
// between the free and the mark that says so, and laid out on the freed
// context, which trapped the module.
func (c *Context) Close() error {
	return wasm.Exclusive(context.Background(), func(ctx context.Context) error {
		if c.gvc == nil {
			return nil
		}

		if wasm.Busy() {
			return ErrInProgress
		}

		// Before the context: its layouts' texts are set in fonts it
		// keeps.
		err := wasm.FreeLayoutsOf(ctx, c.gvc)

		if _, freeErr := c.gvc.FreeContext(ctx); err == nil {
			err = freeErr
		}

		c.gvc = nil

		if c.list != nil {
			if freeErr := wasm.FreePluginList(ctx, c.list); err == nil {
				err = freeErr
			}

			c.list = nil
		}

		for _, plugin := range c.plugins {
			plugin.release()
		}

		return err
	})
}

// Exclusive runs calls with the module held, from before calls starts
// until it returns: no call of another goroutine into Graphviz, on any
// context or graph, runs between the calls it makes. The graphviz
// package's Render, RenderImage and RenderFilename hold the module the same
// way, from their layout to its free.
//
// It is for a caller that sequences Layout, RenderData and FreeLayout
// itself, to look at the layout's error before it renders, or to render
// one layout in several formats: Graphviz renders the graph it laid out
// last and no other (ErrNotLaidOutLast), and inside Exclusive no other
// goroutine's layout comes between a Layout and the renders after it.
// Each call made inside returns what it returns alone.
//
// calls runs on the goroutine that called Exclusive. The calls it makes
// from that goroutine are let in, with whatever context, another Exclusive
// among them. A call made from any other goroutine waits until calls has
// returned, one made from a goroutine that calls itself started included:
// calls must not wait for such a goroutine, which would wait for calls in
// turn, for good. While calls runs, nothing else in the process is parsed,
// laid out, rendered or freed: it is to do its calls and return. When it
// does not return, on a panic, the module is given back all the same.
//
// ctx is honoured until calls starts: when it is done before the module is
// free, Exclusive returns its error and calls does not run. Made from
// inside another Exclusive or a callback, calls runs whatever ctx says.
func Exclusive(ctx context.Context, calls func() error) error {
	return wasm.Hold(ctx, calls)
}

// Layout lays the graph out with the named engine. It first returns the
// error a typed setter met on the graph (cgraph.Graph.Err), if one did: the
// graph does not hold what the program set.
//
// An error that is ErrReported is a layout that is done: Graphviz reported
// an error and laid the graph out all the same. The layout is on the graph,
// to render and to free as after nil: a caller that returns on it without
// FreeLayout leaves the layout in the module. After any other error there
// is nothing to free: what the layout left on the graph, Layout has freed.
//
// A layout the graph already has is freed first: laying a graph out again
// needs no FreeLayout between the two.
//
// No graph, a nil one or a handle with no object behind it, is
// cgraph.ErrNotAnObject, from Layout and from the renders.
//
// Until its layout is freed, the graph is not added to nor taken from, nor
// are the other graphs of its root, which share its nodes: the calls that
// would return cgraph.ErrLaidOut. Graphviz's layout points at what it laid
// out and knows no other.
//
// A graph is not laid out while a graph it overlaps has a layout, on
// whatever context: the error is ErrOverlap, and nothing is laid out.
//
// Nor is one laid out from inside a layout or a render, by a callback of
// it: the error is ErrInProgress.
//
// The graph a Layout lays out is the one the process can render, until the
// next Layout of any graph on any context: see ErrNotLaidOutLast, and
// Exclusive, which keeps the layouts of other goroutines out.
//
// ctx is honoured until the layout starts: when it is done before the
// module is free for this call, Layout returns its error and lays nothing
// out. A layout that is running is not interrupted, whatever ctx does.
//
//nolint:gocognit // one turn in the module, read from top to bottom: split, its steps are in two places
func (c *Context) Layout(ctx context.Context, graph *cgraph.Graph, engine string) error {
	if err := given(graph); err != nil {
		return err
	}

	if err := graph.Err(); err != nil {
		return fmt.Errorf("setting an attribute of the graph: %w", err)
	}

	ran := false

	err := wasm.Exclusive(ctx, func(ctx context.Context) error {
		// Read in the turn that uses it: see Close.
		if c.gvc == nil {
			return ErrClosed
		}

		// Before the graph's own layout is freed: refused, the graph is as
		// it was.
		if wasm.Busy() {
			return ErrInProgress
		}

		if err := overlap(ctx, graph); err != nil {
			return err
		}

		// A layout the graph already has is freed first. Graphviz lays out
		// over it: the earlier one stays in the module for good, and what
		// one engine left on the graph traps the module under another's.
		if _, err := c.gvc.FreeLayout(ctx, toGraphWasm(graph)); err != nil {
			return err
		}

		mark := wasm.ErrorMark()
		ran = true

		// From here the graph has what the layout left on it, whatever the
		// layout returns, until it is freed.
		wasm.LayoutMade(wasm.WasmPtr(toGraphWasm(graph)), rootOf(graph), wasm.WasmPtr(c.gvc))

		// A layout that fails leaves Graphviz's state neither the last
		// graph's nor this one's: nothing is to be rendered from it.
		laidOutLast = 0

		defer wasm.Begin(rootOf(graph))()

		res, err := c.gvc.Layout(ctx, toGraphWasm(graph), engine)
		if err != nil {
			return err
		}

		err = outcome(res, mark)
		if err == nil || errors.Is(err, ErrReported) {
			laidOutLast = rootOf(graph)
		}

		return err
	})

	// A callback's error reaches here and not the calls above: Graphviz went
	// on to the layout's end past it, and the layout is on the graph. A trap
	// leaves nothing that can be freed.
	if ran && err != nil && !errors.Is(err, ErrReported) && !errors.Is(err, ErrTrapped) {
		if freeErr := c.FreeLayout(ctx, graph); freeErr != nil {
			err = errors.Join(err, freeErr)
		}
	}

	return err
}

// RenderData renders graph, which a Layout has laid out, in format and
// writes the result to w. An error that is ErrReported comes after the
// write: the render is whole, and Graphviz reported an error during it.
// A graph that is not the one laid out last is not rendered: the error is
// ErrNotLaidOutLast, and nothing is written. Nor is one rendered from
// inside a layout or a render, by a callback of it: ErrInProgress.
//
// The graph rendered is one a Layout was given: the root of a subgraph
// that was laid out, or a subgraph of a root that was, has no layout of its
// own, and the error is ErrNotLaidOutLast. So has a graph whose layout's
// context is closed, which freed it. A layout is rendered by the context
// that made it or by another. No graph is cgraph.ErrNotAnObject.
//
// ctx is honoured until the render starts, as Layout's is; a render that is
// running is not interrupted.
func (c *Context) RenderData(ctx context.Context, graph *cgraph.Graph, format string, w io.Writer) error {
	if err := given(graph); err != nil {
		return err
	}

	var (
		rendered string
		reported error
	)

	err := wasm.Exclusive(ctx, func(ctx context.Context) error {
		// Read in the turn that uses it: see Close.
		if c.gvc == nil {
			return ErrClosed
		}

		if err := wasm.Trapped(); err != nil {
			return err
		}

		if err := renderable(graph); err != nil {
			return err
		}

		defer c.releasePages()
		defer wasm.Begin(rootOf(graph))()

		mark := wasm.ErrorMark()

		out, res, err := c.gvc.RenderOutput(ctx, toGraphWasm(graph), format)
		if err != nil {
			return err
		}

		rendered = out

		if err = outcome(res, mark); errors.Is(err, ErrReported) {
			reported = err

			return nil
		}

		return err
	})
	if err != nil {
		return err
	}

	if _, err := w.Write([]byte(rendered)); err != nil {
		return fmt.Errorf("writing the rendered %s: %w", format, err)
	}

	return reported
}

// renderable is why graph is not rendered now, if it is not. The caller is
// in its turn in the module.
func renderable(graph *cgraph.Graph) error {
	if wasm.Busy() {
		return ErrInProgress
	}

	if rootOf(graph) != laidOutLast {
		return ErrNotLaidOutLast
	}

	// A layout puts its drawing on the graph's root too, which Graphviz
	// then takes for laid out: drawn, the root of a subgraph laid out
	// trapped the module.
	if !wasm.HasLayout(wasm.WasmPtr(toGraphWasm(graph))) {
		return ErrNotLaidOutLast
	}

	return nil
}

// RenderImage renders g in format and returns the image. For PNG with the
// module's own raster renderer, the page the renderer drew is returned as
// is; any other format or renderer is rendered to bytes and decoded.
func (c *Context) RenderImage(ctx context.Context, graph *cgraph.Graph, format string) (image.Image, error) {
	if renderer := c.imageRenderer(format); renderer != nil && format == pngFormat {
		return c.renderImageDirect(ctx, graph, format, renderer)
	}

	var buf bytes.Buffer

	reported := c.RenderData(ctx, graph, format, &buf)
	if reported != nil && !errors.Is(reported, ErrReported) {
		return nil, reported
	}

	img, _, err := image.Decode(&buf)
	if err != nil {
		return nil, fmt.Errorf("decoding the rendered %s: %w", format, err)
	}

	return img, reported
}

// RenderFilename renders graph in format into the file at filename: a
// RenderData into memory, then one write. Graphviz's own gvRenderFilename
// opens the file inside the module, where the file system is read-only, so
// it wrote nothing for any format and returned success.
func (c *Context) RenderFilename(ctx context.Context, graph *cgraph.Graph, format, filename string) error {
	var buf bytes.Buffer

	reported := c.RenderData(ctx, graph, format, &buf)
	if reported != nil && !errors.Is(reported, ErrReported) {
		return reported
	}

	// #nosec G306 -- the caller names its own output file, readable like the dot command's
	if err := xos.WriteFile(filename, buf.Bytes(), outputFileMode); err != nil {
		return fmt.Errorf("writing %s: %w", filename, err)
	}

	return reported
}

// FreeLayout frees the layout a Layout left on the graph, whatever ctx
// says, and whichever context made it, this one closed or not: the layout
// is the graph's. A graph that has no layout of its own is left as it is,
// one whose layout went with its context among them: freed all the same,
// a cluster lost what the layout of the graph it is inside had put on it.
//
// From inside a layout or a render of a graph of the same root, by a
// callback of it, FreeLayout frees nothing and returns ErrInProgress. No
// graph has no layout: FreeLayout returns nil for it.
func (*Context) FreeLayout(ctx context.Context, graph *cgraph.Graph) error {
	// No graph has no layout, and a closed one took its layout with it.
	if wasm.Absent(toGraphWasm(graph)) {
		return nil
	}

	// The call and the reading of what Graphviz reported are one turn in
	// the module: read after it, the report of a layout another goroutine
	// is in the middle of would be taken for this call's. A free runs
	// whatever ctx says, as every free does: a layout kept because its
	// context was done would stay in the module for good.
	return wasm.Exclusive(context.WithoutCancel(ctx), func(ctx context.Context) error {
		if wasm.BusyWith(rootOf(graph)) {
			return ErrInProgress
		}

		// Graphviz frees what it finds on the graph, and a graph inside
		// one that has a layout carries part of that layout: a cluster's
		// label and box are its root's.
		if !wasm.HasLayout(wasm.WasmPtr(toGraphWasm(graph))) {
			return nil
		}

		mark := wasm.ErrorMark()

		res, err := wasm.FreeLayout(ctx, toGraphWasm(graph))
		if err != nil {
			return err
		}

		wasm.LayoutFreed(wasm.WasmPtr(toGraphWasm(graph)))

		return outcome(res, mark)
	})
}

// pngFormat is the format RenderImage takes the drawn page for directly;
// JPEG keeps its lossy round trip, which is what a JPEG caller asked for.
const pngFormat = "png"

// renderImageDirect renders g with renderer told to keep its page instead
// of encoding it, holding the module so no other render runs on the
// renderer before the page is read back.
func (c *Context) renderImageDirect(
	ctx context.Context,
	graph *cgraph.Graph,
	format string,
	renderer *ImageRenderer,
) (image.Image, error) {
	var (
		img      image.Image
		reported error
	)

	err := wasm.Exclusive(ctx, func(ctx context.Context) error {
		// Before the renderer is told anything: it may be the one a render
		// in progress draws with.
		if wasm.Busy() {
			return ErrInProgress
		}

		renderer.imageOnly = true
		renderer.last = nil

		defer func() {
			renderer.imageOnly = false
			renderer.last = nil
		}()

		reported = c.RenderData(ctx, graph, format, io.Discard)
		if reported != nil && !errors.Is(reported, ErrReported) {
			return reported
		}

		img = renderer.last

		return nil
	})
	if err != nil {
		return nil, err
	}

	if img == nil {
		return nil, fmt.Errorf("%w: the %s renderer drew no page", cgraph.ErrGraphviz, format)
	}

	return img, reported
}

// releasePages drops what c's raster renderers hold of the page they last
// drew, the canvas and the node images. A renderer is its plugin's for as
// long as the plugin is installed, the default ones for the life of the
// process, and a page that fails is left before its end.
func (c *Context) releasePages() {
	for _, plugin := range c.plugins {
		render, ok := plugin.(*RenderPlugin)
		if !ok {
			continue
		}

		if renderer, ok := render.engine.(*ImageRenderer); ok {
			renderer.ctx, renderer.decoded, renderer.drawn = nil, nil, nil
			renderer.heldDecoded, renderer.heldDrawn = 0, 0
		}
	}
}

// imageRenderer is the module's raster renderer installed for format in c,
// or nil when c renders format with something else.
func (c *Context) imageRenderer(format string) *ImageRenderer {
	for _, plugin := range c.plugins {
		render, ok := plugin.(*RenderPlugin)
		if !ok || render.typ != format {
			continue
		}

		if renderer, ok := render.engine.(*ImageRenderer); ok {
			return renderer
		}
	}

	return nil
}

// newPlugins builds the symbol list Graphviz loads plugins from: the
// context's own plugins, when it has any, under one entry, then the
// built-in libraries. The second result is that entry, for the context to
// free with itself; nil when there is none.
func newPlugins(ctx context.Context, plugins ...Plugin) ([]*wasm.SymList, *wasm.SymList, error) {
	defaults, err := wasm.DefaultSymList(ctx)
	if err != nil {
		return nil, nil, err
	}

	symTerm, err := wasm.SymListZero(ctx)
	if err != nil {
		return nil, nil, err
	}

	// Graphviz reads the list up to an entry with no name; without the
	// terminator, a context with no plugins of its own read past the end
	// of the built-in list.
	if len(plugins) == 0 {
		return append(defaults, symTerm), nil, nil
	}

	sym, err := wasm.NewSymList(ctx)
	if err != nil {
		return nil, nil, err
	}

	if err = sym.SetName("gvplugin_go_LTX_library"); err != nil {
		return nil, nil, err
	}

	lib, err := wasm.NewPluginLibrary(ctx)
	if err != nil {
		return nil, nil, err
	}

	if err = lib.SetPackageName("go"); err != nil {
		return nil, nil, err
	}

	var apis []*wasm.PluginAPI
	for _, plg := range plugins {
		apis = append(apis, plg.raw())
	}

	term, err := wasm.PluginAPIZero(ctx)
	if err != nil {
		return nil, nil, err
	}

	apis = append(apis, term)

	if err = lib.SetApis(apis); err != nil {
		return nil, nil, err
	}

	if err = sym.SetAddress(lib); err != nil {
		return nil, nil, err
	}

	return append(append([]*wasm.SymList{sym}, defaults...), symTerm), sym, nil
}

// outcome is the error of a call Graphviz returned result from, read with
// what Graphviz reported at its error level since mark, taken at the call's
// start in the same stay in the module: the call may be made inside
// another's, whose report so far stays that one's. A result other than zero
// is a failure, with that message when there is one. Zero with a message is
// a call that went on to its end past an error: the message is returned
// with ErrReported.
func outcome(result, mark int) error {
	text := strings.Trim(wasm.TakeErrorsSince(mark), "\n")

	switch {
	case result != 0 && text != "":
		return fmt.Errorf("%w: %s", cgraph.ErrGraphviz, text)
	case result != 0:
		return fmt.Errorf("%w: call failed with code %d and no message", cgraph.ErrGraphviz, result)
	case text != "":
		return fmt.Errorf("%w: %s (%w)", cgraph.ErrGraphviz, text, ErrReported)
	default:
		return nil
	}
}

// outputFileMode is the mode RenderFilename creates a file with: readable
// by everyone, as the dot command's output is.
const outputFileMode = 0o644

// ErrClosed is returned by a call on a Context that has been closed.
var ErrClosed = errors.New("graphviz context is closed")

// ErrReported marks the error of a call that did all it was asked while
// Graphviz reported an error on the way, a label it could not read for one:
// the layout is on the graph, the render is written, the image is returned,
// the file is there. The error is a cgraph.ErrGraphviz too, with the message
// Graphviz reported.
//
// Graphviz's library goes on in the same way, and what to do with the
// result is its caller's. Its dot command writes a rendering it reported an
// error during, and, from 16.1.2, renders nothing for a graph whose layout
// reported one; its status is 1 for both.
var ErrReported = errors.New("reported, and the call went on to its end")

// ErrNotLaidOutLast is returned by a render of a graph that is not the one
// laid out last in the process, on whatever context: Graphviz keeps what a
// layout found of a graph's attributes, and how far it got, in variables of
// its own, one set for the process, which the next layout replaces and a
// render reads. Rendering another graph from them traps the module.
//
// Such a graph keeps its layout, to free. Laid out again, which frees that
// layout first, it is the one to render. After a layout that failed there
// is no graph to render. Inside Exclusive, no other goroutine's layout
// takes a graph's place.
//
// It is returned too for a graph that has no layout of its own, the one
// laid out last or not: the root of a subgraph that was laid out, a
// subgraph of a root that was, and a graph whose layout went with the
// context that made it, at its Close. There is no layout of that graph to
// free. It is laid out, and then rendered; in the first two cases the
// layout that is there, the subgraph's or the root's, is freed before, or
// Layout returns ErrOverlap.
var ErrNotLaidOutLast = errors.New("the graph is not the one laid out last")

// ErrInProgress is returned by a call made from inside a layout or a
// render, by one of its callbacks (a RenderEngine method, a font loader, an
// image loader), that would take Graphviz, the graph or its layout from
// under that call:
//
//   - Layout and the renders, of any graph: Graphviz lays out and renders
//     one graph at a time, from variables that are one set for the process.
//     A layout started from inside a layout trapped the module, and one
//     started from inside a render changed what the render drew.
//   - FreeLayout of a graph of the root being laid out or rendered, and
//     cgraph.Graph.Close of that root: they are read to the end of the call.
//     Another root's layout is freed, and another root closed.
//   - Close of a context, of any: a layout is read with the context that
//     made it, and which one that was is not kept. A context made inside a
//     callback is closed after it.
//
// Nothing is done: the callback returns, and the call is made once the
// layout or the render has.
var ErrInProgress = wasm.ErrInProgress

// ErrOverlap is returned by a Layout of a graph that overlaps one that has a
// layout. Two graphs overlap when one is inside the other, as every
// subgraph is inside its root, or when they have a node in common.
// Graphviz writes a graph's layout on its nodes and on the subgraphs it
// draws, and each has one: a second layout over them redrew the first
// graph, and freeing the two trapped the module.
//
// The other graph's layout is freed first, with FreeLayout. Graphs of one
// root that have no node in common, and none inside the other, are laid out
// side by side.
var ErrOverlap = errors.New("the graph overlaps one that has a layout")

// overlap is ErrOverlap when graph overlaps another that has a layout. ctx
// is that of the caller's turn in the module.
func overlap(ctx context.Context, graph *cgraph.Graph) error {
	overlaps, err := wasm.LayoutOverlaps(ctx, toGraphWasm(graph))
	if err == nil && overlaps {
		return ErrOverlap
	}

	return err
}

// laidOutLast is the root, by its address in the module, of the graph laid
// out last, or 0 after a layout that failed. It is read and written in a
// turn in the module alone.
//
//nolint:gochecknoglobals // the module is one for the process, and so is the graph it laid out last
var laidOutLast uint64

// rootOf is the address in the module of graph's root.
func rootOf(graph *cgraph.Graph) uint64 {
	return wasm.WasmPtr(toGraphWasm(graph).GetRoot())
}

// given is cgraph.ErrNotAnObject for no graph: a nil one, or a handle with
// no object behind it, one a program made with new or one whose graph was
// closed. Every call here that takes a graph asks it first: the module is
// handed the graph's address, and read the address 0, or a freed one, for
// a graph.
func given(graph *cgraph.Graph) error {
	if wasm.Absent(toGraphWasm(graph)) {
		return fmt.Errorf("%w: no graph", cgraph.ErrNotAnObject)
	}

	return nil
}

// ErrNoContext is returned when Graphviz cannot allocate a rendering context.
var ErrNoContext = errors.New("graphviz context could not be created")

// ErrCallbackPanic is returned by a render, or any call Graphviz makes Go
// callbacks during, when one of them panicked; the panic's value follows
// it. The call finishes as when a callback returns an error, and the
// Context stays usable.
var ErrCallbackPanic = wasm.ErrCallbackPanic

// ErrTrapped is returned by the call Graphviz trapped in, a stack it
// overflowed or memory it reached outside its own, and by every call after
// it, on any context or graph: the process has to be restarted to render
// again. A getter, which has no error to return, returns its zero value. A trap leaves Graphviz's state half-updated,
// so no call is let in
// to draw from it; and the module is one for the process, holding every
// graph and context of every caller, so none is made anew in its place.
var ErrTrapped = wasm.ErrTrapped
