package wasm_test

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/forkcloser/go-graphviz/internal/wasm"
)

// churnAlone marks the process TestChurnDoesNotGrowMemory measures in.
const churnAlone = "GO_GRAPHVIZ_CHURN_ALONE"

// The module's memory does not grow under churn: every string or slot the
// Go side allocates for a call, and every header the bridge allocates for
// a result, is freed once read. Memory grows in pages, so a leak of a few
// bytes a call shows after the first thousands.
//
// It is measured in a process of its own. The module is one for the process
// and its memory never shrinks, so after other tests it may have room to
// spare, which takes what a call leaks, and the test passes over the leak.
func TestChurnDoesNotGrowMemory(t *testing.T) {
	if os.Getenv(churnAlone) == "" {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()

		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestChurnDoesNotGrowMemory$", "-test.v")

		cmd.Env = append(os.Environ(), churnAlone+"=1")
		cmd.WaitDelay = time.Second

		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("in a process of its own: %v\n%s", err, out)
		}

		return
	}

	ctx := t.Context()

	size := wasm.MemorySize

	graph, err := wasm.MemRead(ctx, "digraph { a -> b }")
	if err != nil {
		t.Fatal(err)
	}

	churn := func(name string, rounds int, step func() error) {
		t.Helper()

		for range rounds / 10 { // warm the allocator's free lists
			if err := step(); err != nil {
				t.Fatal(err)
			}
		}

		before := size()

		for range rounds {
			if err := step(); err != nil {
				t.Fatal(err)
			}
		}

		if after := size(); after != before {
			t.Errorf("%s: memory grew from %d to %d bytes over %d rounds", name, before, after, rounds)
		}
	}

	churn("GetStr", 20000, func() error {
		_, err := wasm.GetStr(ctx, graph, "label")

		return err
	})
	churn("SetStr", 20000, func() error {
		_, err := wasm.SetStr(ctx, graph, "label", "x")

		return err
	})

	if _, err := graph.Close(ctx); err != nil {
		t.Fatal(err)
	}

	// The slice a setter of an array builds for the call is freed with it.
	color, colorErr := wasm.NewColor(ctx)
	if colorErr != nil {
		t.Fatal(colorErr)
	}

	churn("Color.SetRgbaDouble", 20000, func() error {
		return color.SetRgbaDouble([]float64{0.25, 0.5, 0.75, 1})
	})
	churn("Color.SetRgbaInt", 20000, func() error {
		return color.SetRgbaInt([]int{7, 2, 65535, 9})
	})
	churn("Color.SetRgbaUint, of no element", 20000, func() error {
		return color.SetRgbaUint([]uint{})
	})

	if freeErr := wasm.Free(ctx, wasm.WasmPtr(color)); freeErr != nil {
		t.Fatal(freeErr)
	}

	churn("parse and close", 2000, func() error {
		g, err := wasm.MemRead(ctx, "digraph { a -> b -> c; d -> a }")
		if err != nil {
			return err
		}

		_, err = g.Close(ctx)

		return err
	})
}
