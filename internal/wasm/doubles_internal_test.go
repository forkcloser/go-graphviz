package wasm

import (
	"math"
	"testing"
)

// A double read from the module is the double that is there, bit for bit.
// A getter read it through a decimal string of six places: 1/3 came back
// as 0.333333, the smallest doubles as 0, the largest as another number.
func TestADoubleIsReadAsItIs(t *testing.T) {
	ctx := t.Context()

	values := []float64{
		1.0 / 3,
		0.1,
		123456.789012345678,
		5e-324,
		1e-310,
		math.MaxFloat64,
		-math.MaxFloat64,
		math.Inf(1),
		math.Inf(-1),
		math.Copysign(0, -1),
		math.NaN(),
	}

	same := func(got, want float64) bool {
		return math.Float64bits(got) == math.Float64bits(want)
	}

	point, err := NewPointFloat(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if freeErr := Free(ctx, WasmPtr(point)); freeErr != nil {
			t.Error(freeErr)
		}
	})

	color, err := NewColor(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if freeErr := Free(ctx, WasmPtr(color)); freeErr != nil {
			t.Error(freeErr)
		}
	})

	for _, want := range values {
		// A field of its own.
		if err := point.SetX(want); err != nil {
			t.Fatal(err)
		}

		if got := point.GetX(); !same(got, want) {
			t.Errorf("a double set to %v (%#x) reads %v (%#x)",
				want, math.Float64bits(want), got, math.Float64bits(got))
		}

		// An element of an array: each of the four places.
		for at := range 4 {
			set := []float64{0.5, 0.5, 0.5, 0.5}
			set[at] = want

			if err := color.SetRgbaDouble(set); err != nil {
				t.Fatal(err)
			}

			got := color.GetRgbaDouble()
			if len(got) != len(set) {
				t.Fatalf("the array reads %d elements, want %d", len(got), len(set))
			}

			for i := range set {
				if !same(got[i], set[i]) {
					t.Errorf("element %d of an array set to %v reads %v", i, set, got)
				}
			}
		}
	}
}
