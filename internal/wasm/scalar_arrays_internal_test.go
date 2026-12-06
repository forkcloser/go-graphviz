package wasm

import (
	"slices"
	"testing"
)

// The setters of a struct's arrays of scalars set what they are given, and
// no more than the array holds. They handed the bridge the bare words where
// it reads a slice of element addresses: an array of integers trapped the
// module or set nothing, by what its first element was.
func TestScalarArraySettersSetWhatTheyAreGiven(t *testing.T) {
	ctx := t.Context()

	color, err := NewColor(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := Free(ctx, WasmPtr(color)); err != nil {
			t.Error(err)
		}
	})

	// The four arrays are one union: each is set, then read, before the next.
	if err := color.SetRgbaDouble([]float64{0.25, 0.5, 0.75, 1}); err != nil {
		t.Fatal(err)
	}

	if got, want := color.GetRgbaDouble(), []float64{0.25, 0.5, 0.75, 1}; !slices.Equal(got, want) {
		t.Errorf("RgbaDouble is %v, want %v", got, want)
	}

	if err := color.SetHsva([]float64{0.125, 1, 0.0625, 0.5}); err != nil {
		t.Fatal(err)
	}

	if got, want := color.GetHsva(), []float64{0.125, 1, 0.0625, 0.5}; !slices.Equal(got, want) {
		t.Errorf("Hsva is %v, want %v", got, want)
	}

	// The integers that trapped the module, and a first one that read as a
	// length below zero.
	for _, want := range [][]int{{7, 2, 65535, 9}, {-1, 3, -70000, 0}} {
		if err := color.SetRgbaInt(want); err != nil {
			t.Fatal(err)
		}

		if got := color.GetRgbaInt(); !slices.Equal(got, want) {
			t.Errorf("RgbaInt is %v, want %v", got, want)
		}
	}

	// The array is of bytes: each element is one, and the bytes after the
	// four are not written.
	if err := color.SetRgbaInt([]int{0, 0x11223344, 0, 0}); err != nil {
		t.Fatal(err)
	}

	if err := color.SetRgbaUint([]uint{255, 128, 7, 0}); err != nil {
		t.Fatal(err)
	}

	if got, want := color.GetRgbaUint(), []uint{255, 128, 7, 0}; !slices.Equal(got, want) {
		t.Errorf("RgbaUint is %v, want %v", got, want)
	}

	if words := color.GetRgbaInt(); len(words) != 4 || words[1] != 0x11223344 {
		t.Errorf("setting the four bytes changed the word after them: %#x", words)
	}

	// Fewer elements than the array holds set the first ones; more are
	// left out, and what follows the array is as it was.
	if err := color.SetType(RGBA_DOUBLE); err != nil {
		t.Fatal(err)
	}

	if err := color.SetRgbaDouble([]float64{1, 2, 3, 4}); err != nil {
		t.Fatal(err)
	}

	if err := color.SetRgbaDouble([]float64{9}); err != nil {
		t.Fatal(err)
	}

	if got, want := color.GetRgbaDouble(), []float64{9, 2, 3, 4}; !slices.Equal(got, want) {
		t.Errorf("after one element set, RgbaDouble is %v, want %v", got, want)
	}

	if err := color.SetRgbaDouble([]float64{5, 6, 7, 8, 1e300, 1e300, 1e300}); err != nil {
		t.Fatal(err)
	}

	if got, want := color.GetRgbaDouble(), []float64{5, 6, 7, 8}; !slices.Equal(got, want) {
		t.Errorf("after seven elements given, RgbaDouble is %v, want %v", got, want)
	}

	if got := color.GetType(); got != RGBA_DOUBLE {
		t.Errorf("seven elements given to an array of four wrote over the type after it: %v", got)
	}

	if err := color.SetRgbaDouble(nil); err != nil {
		t.Errorf("no element set: %v", err)
	}
}
