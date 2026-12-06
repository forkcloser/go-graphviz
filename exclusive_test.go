package graphviz_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/image/font/opentype"

	"github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/gvc"
)

var errCallsOwn = errors.New("the calls' own error")

// laidOutAndRendered is the sequence a caller of gvc makes itself, as the
// README has it: a layout of graph, then, after between has run, a render,
// and the layout's free whatever came of the two. A layout that returns an
// error, gvc.ErrReported among them, is not rendered. It returns the render
// and the errors.
func laidOutAndRendered(
	ctx context.Context,
	c *gvc.Context,
	graph *graphviz.Graph,
	between func(),
) (out string, err error) {
	// A layout that reported an error is on the graph, to free like any other.
	defer func() { err = errors.Join(err, c.FreeLayout(ctx, graph)) }()

	if err = c.Layout(ctx, graph, "dot"); err != nil {
		return "", err
	}

	between()

	var buf bytes.Buffer

	err = c.RenderData(ctx, graph, "svg", &buf)

	return buf.String(), err
}

// A caller that lays out and renders in two calls holds the module across
// them with gvc.Exclusive: another goroutine's layout waits for it to end.
// Without the hold that layout comes between the two, and the render is
// refused with gvc.ErrNotLaidOutLast. The same scene is played both ways:
// the hold is what removes the error.
func TestExclusiveKeepsAnotherGoroutinesLayoutOut(t *testing.T) {
	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	parsed := func(dot string) *graphviz.Graph {
		graph, parseErr := graphviz.ParseBytes([]byte(dot))
		if parseErr != nil {
			t.Fatal(parseErr)
		}

		t.Cleanup(func() { closeOrError(t, graph.Close) })

		return graph
	}

	first := parsed(`digraph { a -> b }`)
	other := parsed(`digraph { node [peripheries=2, style=filled, shape=box]; edge [color=red]; c -> d }`)

	// otherLaidOut lays the other graph out on a goroutine of its own, and
	// frees it; the channel it returns is closed when that is done.
	otherLaidOut := func() <-chan struct{} {
		done := make(chan struct{})

		go func() {
			defer close(done)

			if layoutErr := c.Layout(ctx, other, "dot"); layoutErr != nil {
				t.Errorf("the other goroutine's layout: %v", layoutErr)

				return
			}

			if freeErr := c.FreeLayout(ctx, other); freeErr != nil {
				t.Errorf("the other goroutine's free: %v", freeErr)
			}
		}()

		return done
	}

	// Not held: the other layout runs to its end between the two calls.
	_, err = laidOutAndRendered(ctx, c, first, func() { <-otherLaidOut() })
	if !errors.Is(err, gvc.ErrNotLaidOutLast) {
		t.Fatalf("with no hold, the render after another goroutine's layout returned %v, want %v",
			err, gvc.ErrNotLaidOutLast)
	}

	// Held: the other layout is asked for at the same place, and given the
	// time to run if it were let in. It is not: it ends after the hold.
	var waiting <-chan struct{}

	err = gvc.Exclusive(ctx, func() error {
		out, seqErr := laidOutAndRendered(ctx, c, first, func() {
			waiting = otherLaidOut()

			select {
			case <-waiting:
				t.Error("another goroutine's layout ran to its end inside the hold")
			case <-time.After(100 * time.Millisecond):
			}
		})
		if seqErr == nil && !strings.Contains(out, "<title>a</title>") {
			t.Errorf("the render inside the hold is not the first graph's: %d bytes", len(out))
		}

		return seqErr
	})
	if err != nil {
		t.Fatalf("inside the hold, the render returned %v", err)
	}

	<-waiting
}

// Layouts in parallel in one process, each goroutine laying out, rendering
// and freeing its own graph on its own context inside gvc.Exclusive, with
// Render running beside them: no render is refused, in any round, and each
// is its own graph's.
func TestExclusiveSequencesInParallel(t *testing.T) {
	ctx := t.Context()

	const (
		goroutines = 8
		rounds     = 40
	)

	g, err := graphviz.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	var wg sync.WaitGroup

	for i := range goroutines {
		wg.Go(func() {
			c, newErr := gvc.New(ctx)
			if newErr != nil {
				t.Error(newErr)

				return
			}

			defer closeOrError(t, c.Close)

			// Attributes of its own, which is what a render reading another
			// graph's layout trips on.
			name := fmt.Sprintf("n%d", i)
			dot := fmt.Sprintf(`digraph { node [peripheries=%d, shape=box]; %s -> z }`, i%3+1, name)

			for round := range rounds {
				graph, parseErr := graphviz.ParseBytes([]byte(dot))
				if parseErr != nil {
					t.Error(parseErr)

					return
				}

				var out string

				seqErr := gvc.Exclusive(ctx, func() (err error) {
					out, err = laidOutAndRendered(ctx, c, graph, func() {})

					return err
				})
				if seqErr != nil || !strings.Contains(out, "<title>"+name+"</title>") {
					t.Errorf("goroutine %d, round %d: %v, %d bytes", i, round, seqErr, len(out))
				}

				// A plain Render beside the held sequences, every other round.
				if round%2 == 0 {
					if renderErr := g.Render(ctx, graph, graphviz.SVG, io.Discard); renderErr != nil {
						t.Errorf("goroutine %d, round %d: Render: %v", i, round, renderErr)
					}
				}

				closeOrError(t, graph.Close)
			}
		})
	}

	wg.Wait()
}

// What gvc.Exclusive's doc says of its context and of the calls made
// inside it: a context that is done lets nothing start; inside, a call with
// any context is let in, one that is done and another Exclusive among them;
// and one layout is rendered in several formats.
func TestExclusiveContract(t *testing.T) {
	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	graph, err := graphviz.ParseBytes([]byte(`digraph { a -> b }`))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, graph.Close) })

	done, cancel := context.WithCancel(ctx)
	cancel()

	ran := false

	err = gvc.Exclusive(done, func() error {
		ran = true

		return nil
	})
	if !errors.Is(err, context.Canceled) || ran {
		t.Errorf("under a context that is done: %v, calls ran: %t; want %v and no run", err, ran, context.Canceled)
	}

	err = gvc.Exclusive(ctx, func() error {
		// Under a context that is done, and inside another Exclusive under
		// one: let in all the same.
		if layoutErr := c.Layout(done, graph, "dot"); layoutErr != nil {
			return layoutErr
		}

		for _, format := range []string{"svg", "plain", "png"} {
			var out bytes.Buffer

			inner := gvc.Exclusive(done, func() error {
				return c.RenderData(ctx, graph, format, &out)
			})
			if inner != nil || out.Len() == 0 {
				t.Errorf("the one layout rendered as %s inside the hold: %v, %d bytes", format, inner, out.Len())
			}
		}

		return errors.Join(errCallsOwn, c.FreeLayout(ctx, graph))
	})
	if !errors.Is(err, errCallsOwn) {
		t.Errorf("Exclusive returned %v, want what its calls returned", err)
	}
}

// The sequence of Graphviz's dot, which renders nothing for a graph whose
// layout reported an error: Layout inside gvc.Exclusive returns
// gvc.ErrReported, nothing is rendered, the layout is freed, and two
// thousand such graphs leave nothing in the module.
func TestExclusiveStopsAtALayoutThatReported(t *testing.T) {
	if !alone(t) {
		return
	}

	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	growth := memoryGrowth(2000, func() {
		graph, parseErr := graphviz.ParseBytes([]byte(`digraph { a [shape=record, label="{a|"] }`))
		if parseErr != nil {
			t.Fatal(parseErr)
		}

		rendered := false

		seqErr := gvc.Exclusive(ctx, func() error {
			_, err := laidOutAndRendered(ctx, c, graph, func() { rendered = true })

			return err
		})
		if !errors.Is(seqErr, gvc.ErrReported) || !strings.Contains(seqErr.Error(), "bad label format") || rendered {
			t.Fatalf("the sequence returned %v, rendered: %t; want the layout's report and no render", seqErr, rendered)
		}

		closeOrError(t, graph.Close)
	})

	if growth != 0 {
		t.Errorf("memory grew %d KiB over 2000 layouts that reported and were not rendered", growth/1024)
	}
}

// refusingLoader names a font loader that refuses the one font named, and
// counts what it is asked; the loader is the process's until the test ends.
func refusingLoader(t *testing.T, refused string) *int {
	t.Helper()

	asked := new(int)

	graphviz.SetFontLoader(func(_ context.Context, textFont *graphviz.TextFont) (*opentype.Font, error) {
		*asked++

		if textFont.Name() == refused { //nolint:contextcheck // a TextFont's getters read memory and take no context
			return nil, errFontRefused
		}

		return nil, nil //nolint:nilnil // no font asks for the usual resolution
	})
	t.Cleanup(func() { graphviz.SetFontLoader(nil) })

	return asked
}

// A call made inside gvc.Exclusive returns what it returns alone, and the
// calls after it are whole, whatever came of it. A layout whose font the
// loader refuses returns the loader's error; the layout after it, of a
// graph with a label Graphviz cannot read, returns gvc.ErrReported; and the
// graph after that asks the loader as often as it does alone, and renders.
// A callback's error belongs to the call it was made during: kept for the
// hold, it skipped every callback of the calls after it, what Graphviz
// reports among them, so that the layout that reported returned nil.
func TestExclusiveCallsReturnWhatTheyReturnAlone(t *testing.T) {
	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	const refused = "a font the loader refuses inside a hold"

	asked := refusingLoader(t, refused)

	parsed := func(dot string) *graphviz.Graph {
		graph, parseErr := graphviz.ParseBytes([]byte(dot))
		if parseErr != nil {
			t.Fatal(parseErr)
		}

		t.Cleanup(func() { closeOrError(t, graph.Close) })

		return graph
	}

	refusing := parsed(`digraph { a [fontname="` + refused + `"] }`)
	reporting := parsed(`digraph { b [shape=record, label="{a|"] }`)
	plain := parsed(`digraph { p -> q [label="an edge"] }`)

	// sequence is the three graphs in turn: what the first two layouts
	// return, how often the third asks the loader, and its render.
	sequence := func() (refusedErr, reportedErr error, loads int, out string, err error) {
		refusedErr = c.Layout(ctx, refusing, "dot")
		reportedErr = errors.Join(c.Layout(ctx, reporting, "dot"), c.FreeLayout(ctx, reporting))

		before := *asked
		out, err = laidOutAndRendered(ctx, c, plain, func() {})

		return refusedErr, reportedErr, *asked - before, out, err
	}

	_, _, alone, whole, err := sequence()
	if err != nil || alone == 0 || !strings.HasSuffix(strings.TrimSpace(whole), "</svg>") {
		t.Fatalf("alone, the plain graph: %v, the loader asked %d times, %d bytes", err, alone, len(whole))
	}

	err = gvc.Exclusive(ctx, func() error {
		refusedErr, reportedErr, loads, out, plainErr := sequence()

		if !errors.Is(refusedErr, errFontRefused) {
			t.Errorf("the layout whose font is refused returned %v, want the loader's error", refusedErr)
		}

		if !errors.Is(reportedErr, gvc.ErrReported) || errors.Is(reportedErr, errFontRefused) {
			t.Errorf("the layout after it returned %v, want gvc.ErrReported and that alone", reportedErr)
		}

		if plainErr != nil || loads != alone || out != whole {
			t.Errorf("the plain graph after them: %v, the loader asked %d times, %d bytes; alone: %d times, %d bytes",
				plainErr, loads, len(out), alone, len(whole))
		}

		return errCallsOwn
	})
	if !errors.Is(err, errCallsOwn) || errors.Is(err, errFontRefused) {
		t.Errorf("Exclusive returned %v, want what its calls returned and no more", err)
	}
}

// When the calls of gvc.Exclusive do not return, on a panic or on
// runtime.Goexit, as t.FailNow does it, the module is given back and
// nothing of the hold is left for the next call: a callback's error kept
// for the hold stayed behind, and the next layout of any goroutine panicked
// with it.
func TestExclusiveThatDoesNotReturnLeavesNothing(t *testing.T) {
	ctx := t.Context()

	c, err := gvc.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, c.Close) })

	const refused = "a font the loader refuses before a panic"

	refusingLoader(t, refused)

	refusing, err := graphviz.ParseBytes([]byte(`digraph { a [fontname="` + refused + `"] }`))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, refusing.Close) })

	plain, err := graphviz.ParseBytes([]byte(`digraph { p -> q }`))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, plain.Close) })

	for name, leave := range map[string]func(){
		"a panic":        func() { panic("the calls' own panic") },
		"runtime.Goexit": runtime.Goexit,
	} {
		left := make(chan any, 1)

		go func() {
			defer func() { left <- recover() }()

			_ = gvc.Exclusive(ctx, func() error {
				if layoutErr := c.Layout(ctx, refusing, "dot"); !errors.Is(layoutErr, errFontRefused) {
					t.Errorf("%s: the layout whose font is refused returned %v", name, layoutErr)
				}

				leave()

				return nil
			})
		}()

		<-left

		// On another goroutine than the one that held: the test's.
		done := make(chan error, 1)

		go func() {
			_, seqErr := laidOutAndRendered(ctx, c, plain, func() {})
			done <- seqErr
		}()

		select {
		case seqErr := <-done:
			if seqErr != nil {
				t.Errorf("after %s inside Exclusive, the next layout and render returned %v", name, seqErr)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("after %s inside Exclusive, the next layout still waits: the module is held", name)
		}
	}
}
