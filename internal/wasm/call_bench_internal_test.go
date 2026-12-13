package wasm

import (
	"context"
	"testing"
)

// The cost of a call into the module made on its own, which takes the
// module for itself, beside the same call made inside a stay.

func benchmarkGraph(b *testing.B) *Graph {
	b.Helper()

	graph, err := MemRead(b.Context(), "digraph { a -> b }")
	if err != nil || graph == nil {
		b.Fatal(err)
	}

	b.Cleanup(func() {
		if _, err := graph.Close(context.WithoutCancel(b.Context())); err != nil {
			b.Error(err)
		}
	})

	return graph
}

// each runs call alone, then inside one Exclusive.
func each(b *testing.B, call func(ctx context.Context) error) {
	b.Helper()

	b.Run("alone", func(b *testing.B) {
		ctx := b.Context()

		for b.Loop() {
			if err := call(ctx); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("in a stay", func(b *testing.B) {
		err := Exclusive(b.Context(), func(ctx context.Context) error {
			for b.Loop() {
				if err := call(ctx); err != nil {
					return err
				}
			}

			return nil
		})
		if err != nil {
			b.Fatal(err)
		}
	})
}

// A call that returns a number.
func BenchmarkSmallCall(b *testing.B) {
	graph := benchmarkGraph(b)

	each(b, func(ctx context.Context) error {
		_, err := graph.NodeNum(ctx)

		return err
	})
}

// A getter of a struct's field.
func BenchmarkGetter(b *testing.B) {
	graph := benchmarkGraph(b)

	each(b, func(ctx context.Context) error {
		_, err := graph.getRoot(ctx)

		return err
	})
}

// A call with a string argument.
func BenchmarkCallWithString(b *testing.B) {
	graph := benchmarkGraph(b)

	each(b, func(ctx context.Context) error {
		_, err := graph.Node(ctx, "a", 0)

		return err
	})
}
