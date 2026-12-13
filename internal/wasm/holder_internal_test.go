package wasm

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"
)

// warned is a text Graphviz warns of as it reads it: the scanner splits
// "2a" in two.
const warned = "digraph { a -> 2a }"

// writerFunc is a warning writer made of a function.
type writerFunc func(p []byte) (int, error)

func (w writerFunc) Write(p []byte) (int, error) { return w(p) }

// deeper calls call from that many frames further down the stack.
//
//go:noinline
func deeper(depth int, call func()) {
	if depth == 0 {
		call()

		return
	}

	deeper(depth-1, call)
}

// A call made on its own does not ask which goroutine it is on. A callback
// of it that calls back in without the call's context, here the writer of
// Graphviz's warnings, is still let in as the holder it is: it would wait
// for itself for good. However deep in its own calls the callback is: the
// module's frame is looked for down the whole stack, a batch of frames at
// a time.
func TestACallbackOfACallAloneCallsBackInWithoutItsContext(t *testing.T) {
	ctx := t.Context()

	for _, frames := range []int{0, 60, 64, 65, 128, 1000, 50000} {
		var (
			calledBack int
			failed     error
		)

		SetWarningWriter(writerFunc(func(p []byte) (int, error) {
			calledBack++

			deeper(frames, func() {
				// With no token: the test's context, not the one the
				// call runs its callbacks with.
				ptr, err := mod.malloc(ctx, 8)
				if err == nil {
					err = mod.free(ctx, ptr)
				}

				if err == nil {
					// A stay, as a caller of the public API makes one.
					err = Exclusive(ctx, func(inside context.Context) error {
						_, readErr := mod.readU64(inside, ptr)

						return readErr
					})
				}

				if err != nil && failed == nil {
					failed = err
				}
			})

			return len(p), nil
		}))

		done := make(chan error, 1)

		go func() {
			graph, err := MemRead(ctx, warned)
			if err == nil {
				_, err = graph.Close(ctx)
			}

			done <- err
		}()

		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(30 * time.Second):
			// The writer is left as it is: naming another waits for the
			// message in progress, which is the call that does not return.
			t.Fatalf("%d frames down: the call did not return: its callback waits for the lock the call holds", frames)
		}

		SetWarningWriter(io.Discard)

		if calledBack == 0 {
			t.Fatal("Graphviz did not warn: the test saw nothing")
		}

		if failed != nil {
			t.Errorf("%d frames down: a call from the callback: %v", frames, failed)
		}
	}
}

// Another goroutine is not taken for the holder: its call waits until the
// call that holds the module, alone and with no goroutine named, is over.
func TestAnotherGoroutineWaitsForACallAlone(t *testing.T) {
	ctx := t.Context()

	var (
		inside   = make(chan struct{})
		release  = make(chan struct{})
		entered  atomic.Bool
		finished = make(chan error, 1)
		once     bool
	)

	SetWarningWriter(writerFunc(func(p []byte) (int, error) {
		if !once {
			once = true

			close(inside)
			<-release
		}

		return len(p), nil
	}))
	t.Cleanup(func() { SetWarningWriter(io.Discard) })

	holder := make(chan error, 1)

	go func() {
		graph, err := MemRead(ctx, warned)
		if err == nil {
			_, err = graph.Close(ctx)
		}

		holder <- err
	}()

	select {
	case <-inside:
	case <-time.After(30 * time.Second):
		t.Fatal("Graphviz did not warn: the test saw nothing")
	}

	go func() {
		ptr, err := mod.malloc(ctx, 8)

		entered.Store(true)

		if err == nil {
			err = mod.free(ctx, ptr)
		}

		finished <- err
	}()

	// Long enough for a call that is let in to have run.
	time.Sleep(200 * time.Millisecond)

	if entered.Load() {
		t.Error("another goroutine's call ran while the module was held by a call in progress")
	}

	close(release)

	for _, result := range []chan error{holder, finished} {
		select {
		case err := <-result:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("a call did not return once the module was free")
		}
	}
}
