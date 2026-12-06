package graphviz_test

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"testing"

	"golang.org/x/image/font/opentype"

	"github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/cgraph"
	"github.com/forkcloser/go-graphviz/gvc"
)

const inProgressFont = "a font whose loader calls back in"

const inProgressSource = `digraph { a [fontname="` + inProgressFont + `"]; a -> b }`

// callsBackIn installs a font loader that runs inside, when it is set, at
// each of its calls for inProgressFont: from inside a layout, where the
// text is measured, and from inside a raster render, where it is drawn.
// A call made while inside runs does not run it again: a layout let in
// from inside would call the loader, and so on without end.
func callsBackIn(t *testing.T, inside *func()) {
	t.Helper()

	running := false

	graphviz.SetFontLoader(func(_ context.Context, textFont *graphviz.TextFont) (*opentype.Font, error) {
		//nolint:contextcheck // a TextFont's getters read memory and take no context
		if textFont.Name() == inProgressFont && *inside != nil && !running {
			running = true

			(*inside)()

			running = false
		}

		return nil, nil //nolint:nilnil // no font asks for the usual resolution
	})
	t.Cleanup(func() { graphviz.SetFontLoader(nil) })
}

// A callback of a layout or of a render is refused what would take the
// graph, its layout or Graphviz's one set of variables from under that
// call, and the call ends as it does alone. A layout started from inside a
// layout trapped the module; from inside a render, a layout or another
// render changed what was drawn or lost it.
func TestALayoutOrARenderIsNotBrokenFromItsCallbacks(t *testing.T) {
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

	graph := atOnceParsed(t, inProgressSource)
	other := atOnceParsed(t, `digraph { x -> y }`)

	var inside func()

	callsBackIn(t, &inside)

	// Alone first: what the layout and the render give with a loader that
	// stays out.
	if err = c.Layout(ctx, graph, "dot"); err != nil {
		t.Fatal(err)
	}

	alone := atOnceRendered(ctx, t, c, graph, "png")

	if err = c.FreeLayout(ctx, graph); err != nil {
		t.Fatal(err)
	}

	// Another root, laid out before: its layout is freed from inside the
	// layout, at the loader's first call.
	laidOut := atOnceParsed(t, `digraph { u -> v }`)

	if err = another.Layout(ctx, laidOut, "dot"); err != nil {
		t.Fatal(err)
	}

	var (
		phase   string
		calls   = map[string]int{}
		refused = map[string]error{}
		allowed = map[string]error{}
	)

	//nolint:contextcheck // the Close, NodeByName and CreateNodeByName of a graph take no context
	inside = func() {
		calls[phase]++

		var out bytes.Buffer

		refused[phase+": Layout of another graph on another context"] = another.Layout(ctx, other, "dot")
		refused[phase+": Layout of the graph"] = c.Layout(ctx, graph, "dot")
		refused[phase+": RenderData of the graph"] = c.RenderData(ctx, graph, "png", &out)
		_, refused[phase+": RenderImage of the graph"] = c.RenderImage(ctx, graph, "png")
		refused[phase+": RenderData of another graph"] = another.RenderData(ctx, other, "svg", &out)
		refused[phase+": FreeLayout of the graph"] = c.FreeLayout(ctx, graph)
		refused[phase+": Close of the context"] = c.Close()
		refused[phase+": Close of another context"] = another.Close()
		refused[phase+": Close of the graph"] = graph.Close()

		if out.Len() != 0 {
			t.Errorf("%s: a render refused wrote %d bytes", phase, out.Len())
		}

		// The rest of the API is the callback's: a graph of its own is
		// parsed, read, changed and closed.
		own, parseErr := graphviz.ParseBytes([]byte(`digraph { p -> q }`))
		if parseErr != nil {
			allowed[phase+": a graph parsed"] = parseErr

			return
		}

		_, allowed[phase+": a node made in a graph of its own"] = own.CreateNodeByName("r")
		// Another root's layout is not the one being made or drawn.
		allowed[phase+": FreeLayout of another root's layout"] = another.FreeLayout(ctx, laidOut)
		_, allowed[phase+": a node of the graph looked up"] = graph.NodeByName("a")
		allowed[phase+": Close of a graph of its own"] = own.Close()
	}

	phase = "in a layout"

	if err = c.Layout(ctx, graph, "dot"); err != nil {
		t.Fatalf("the layout called back into: %v", err)
	}

	phase = "in a render"

	if drawn := atOnceRendered(ctx, t, c, graph, "png"); drawn != alone {
		t.Errorf("the render called back into is not the render alone (%d bytes, %d alone)", len(drawn), len(alone))
	}

	inside = nil

	for _, phase := range []string{"in a layout", "in a render"} {
		if calls[phase] == 0 {
			t.Errorf("the font loader was not called %s: the test saw nothing of it", phase)
		}
	}

	for call, err := range refused {
		if !errors.Is(err, gvc.ErrInProgress) || !errors.Is(err, cgraph.ErrInProgress) {
			t.Errorf("%s returned %v, want gvc.ErrInProgress", call, err)
		}
	}

	for call, err := range allowed {
		if err != nil {
			t.Errorf("%s returned %v", call, err)
		}
	}

	// RenderImage takes the page the renderer drew, and the renderer is one
	// for the process: a RenderImage from inside leaves it to the outer one.
	imageAlone, err := c.RenderImage(ctx, graph, "png")
	if err != nil || imageAlone == nil {
		t.Fatalf("RenderImage alone: %v", err)
	}

	var fromInside []error

	inside = func() {
		_, refusal := another.RenderImage(ctx, other, "png")
		fromInside = append(fromInside, refusal)
	}

	imageDrawn, err := c.RenderImage(ctx, graph, "png")

	inside = nil

	if err != nil {
		t.Errorf("the RenderImage called back into: %v", err)
	}

	if len(fromInside) == 0 {
		t.Error("the font loader was not called during RenderImage: the test saw nothing of it")
	}

	for _, err := range fromInside {
		if !errors.Is(err, gvc.ErrInProgress) {
			t.Errorf("a RenderImage from inside a RenderImage returned %v, want gvc.ErrInProgress", err)
		}
	}

	if !reflect.DeepEqual(imageDrawn, imageAlone) {
		t.Error("the RenderImage called back into is not the image drawn alone")
	}

	// What was refused is done once the call has returned.
	if err := c.FreeLayout(ctx, graph); err != nil {
		t.Errorf("FreeLayout after the render: %v", err)
	}

	if err := another.Layout(ctx, other, "dot"); err != nil {
		t.Errorf("Layout of the other graph after the render: %v", err)
	}

	atOnceRendered(ctx, t, another, other, "svg")

	if err := another.FreeLayout(ctx, other); err != nil {
		t.Error(err)
	}
}

// What a layout or a render is of is its graph's root, with every graph in
// it: from inside the layout of a subgraph, the root is not closed, and the
// layout of another of its subgraphs is not freed.
func TestTheRootOfTheGraphInProgressIsHeld(t *testing.T) {
	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	root := atOnceParsed(t, `digraph R {
  subgraph s { a [fontname="`+inProgressFont+`"]; a -> b }
  subgraph beside { p -> q }
}`)

	sub, err := root.SubGraphByName("s")
	if err != nil || sub == nil {
		t.Fatalf("no subgraph s: %v", err)
	}

	beside, err := root.SubGraphByName("beside")
	if err != nil || beside == nil {
		t.Fatalf("no subgraph beside: %v", err)
	}

	if err = c.Layout(ctx, beside, "dot"); err != nil {
		t.Fatal(err)
	}

	var (
		inside  func()
		phase   string
		refused = map[string]error{}
	)

	callsBackIn(t, &inside)

	//nolint:contextcheck // a graph's Close takes no context
	inside = func() {
		refused[phase+": Close of the root"] = root.Close()
		refused[phase+": FreeLayout of another subgraph of the root"] = c.FreeLayout(ctx, beside)
	}

	phase = "in a layout"

	if err = c.Layout(ctx, sub, "dot"); err != nil {
		t.Fatalf("the layout called back into: %v", err)
	}

	phase = "in a render"

	atOnceRendered(ctx, t, c, sub, "png")

	inside = nil

	if len(refused) != 4 {
		t.Errorf("the font loader was called in %d of the 2 phases: the test saw less than it is for", len(refused)/2)
	}

	for call, err := range refused {
		if !errors.Is(err, gvc.ErrInProgress) {
			t.Errorf("%s returned %v, want gvc.ErrInProgress", call, err)
		}
	}

	for _, graph := range []*graphviz.Graph{sub, beside} {
		if err = c.FreeLayout(ctx, graph); err != nil {
			t.Error(err)
		}
	}
}

// The graphviz package's Render, from a font loader inside another
// instance's Render, is refused with the one error, and the outer picture
// is the one drawn alone.
func TestARenderFromInsideARenderIsRefused(t *testing.T) {
	ctx := t.Context()

	outer, err := graphviz.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, outer.Close) })

	inner, err := graphviz.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, inner.Close) })

	graph := atOnceParsed(t, inProgressSource)
	other := atOnceParsed(t, `digraph { x -> y }`)

	var inside func()

	callsBackIn(t, &inside)

	var alone bytes.Buffer
	if err := outer.Render(ctx, graph, graphviz.PNG, &alone); err != nil {
		t.Fatal(err)
	}

	var answers []error

	inside = func() {
		var out bytes.Buffer

		// Another graph, by another instance and by the one rendering, and
		// the graph being rendered itself.
		answers = append(answers,
			inner.Render(ctx, other, graphviz.PNG, &out),
			outer.Render(ctx, other, graphviz.SVG, &out),
			inner.Render(ctx, graph, graphviz.SVG, &out),
		)

		_, err := inner.RenderImage(ctx, other)
		answers = append(answers, err)

		if out.Len() != 0 {
			t.Errorf("a render refused wrote %d bytes", out.Len())
		}
	}

	var drawn bytes.Buffer
	if err := outer.Render(ctx, graph, graphviz.PNG, &drawn); err != nil {
		t.Fatalf("the render called back into: %v", err)
	}

	inside = nil

	if len(answers) == 0 {
		t.Fatal("the font loader was not called: the test saw nothing")
	}

	for _, err := range answers {
		if !errors.Is(err, gvc.ErrInProgress) {
			t.Errorf("a render from inside a render returned %v, want gvc.ErrInProgress", err)
		}

		if err != nil && err.Error() != gvc.ErrInProgress.Error() {
			t.Errorf("the refusal reads %q, want the error once: %q", err, gvc.ErrInProgress)
		}
	}

	if !bytes.Equal(drawn.Bytes(), alone.Bytes()) {
		t.Errorf("the render called back into is not the render alone (%d bytes, %d alone)", drawn.Len(), alone.Len())
	}

	var after bytes.Buffer
	if err := inner.Render(ctx, other, graphviz.PNG, &after); err != nil || after.Len() == 0 {
		t.Errorf("the render refused, made after the outer one: %v, %d bytes", err, after.Len())
	}
}

// layingOutEngine is a render engine that asks for a layout at the end of
// each node it draws.
type layingOutEngine struct {
	*graphviz.DefaultRenderEngine

	ask     func() error
	answers []error
}

func (e *layingOutEngine) EndNode(_ context.Context, _ *graphviz.Job) error {
	e.answers = append(e.answers, e.ask())

	return nil
}

// A render engine's method is a callback as a font loader is.
func TestARenderEnginesMethodIsRefusedALayout(t *testing.T) {
	ctx := t.Context()

	engine := &layingOutEngine{DefaultRenderEngine: new(graphviz.DefaultRenderEngine)}

	render, err := graphviz.NewRenderPlugin(ctx, "asking", engine)
	if err != nil {
		t.Fatal(err)
	}

	device, err := graphviz.NewDevicePlugin(ctx, "asking:asking")
	if err != nil {
		t.Fatal(err)
	}

	gv, err := graphviz.NewWithPlugins(ctx, render, device)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, gv.Close) })

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	graph := atOnceParsed(t, `digraph { a -> b }`)
	other := atOnceParsed(t, `digraph { x -> y }`)

	engine.ask = func() error { return c.Layout(ctx, other, "dot") }

	var out bytes.Buffer
	if err := gv.Render(ctx, graph, "asking", &out); err != nil {
		t.Fatalf("the render whose engine asks for a layout: %v", err)
	}

	if len(engine.answers) != 2 {
		t.Fatalf("the engine ended %d nodes, want 2", len(engine.answers))
	}

	for _, err := range engine.answers {
		if !errors.Is(err, gvc.ErrInProgress) {
			t.Errorf("Layout from a render engine's method returned %v, want gvc.ErrInProgress", err)
		}
	}
}
