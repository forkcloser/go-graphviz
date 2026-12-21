package wasm

import (
	"errors"
	"testing"
)

// A struct a field holds by value is copied from the object given. Given
// none, the bridge copied from the module's address 0, and the field held
// whatever is there. A pointer field holds NULL as it holds any address.
func TestAFieldIsNotWrittenFromNoObject(t *testing.T) {
	ctx := t.Context()

	box, err := NewBox(ctx)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = mod.free(ctx, box.getPtr()) }()

	corner, err := NewPoint(ctx)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = mod.free(ctx, corner.getPtr()) }()

	if err = corner.SetX(3); err != nil {
		t.Fatal(err)
	}

	if err = box.SetLl(corner); err != nil {
		t.Fatal(err)
	}

	for name, none := range map[string]*Point{"nil": nil, "an empty handle": {}} {
		if err = box.SetLl(none); !errors.Is(err, ErrNoObject) {
			t.Errorf("a corner set from %s: %v, want ErrNoObject", name, err)
		}
	}

	if x := box.GetLl().GetX(); x != 3 {
		t.Errorf("the corner is at %d after the refused writes, want the 3 it was set to", x)
	}

	graph, err := NewGraph(ctx)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = mod.free(ctx, graph.getPtr()) }()

	if err = graph.SetParent(nil); err != nil {
		t.Errorf("a pointer field set to no object: %v, want it NULL", err)
	}
}

// An object that is not there is a NULL in the array the module is handed,
// which Graphviz copies from or takes for the end of the array.
func TestAnArrayHoldingNoObjectIsRefused(t *testing.T) {
	list, err := NewSymList(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = mod.free(t.Context(), list.getPtr()) }()

	for name, none := range map[string]*SymList{"nil": nil, "an empty handle": {}} {
		context, err := GetContextWithPlugins(t.Context(), []*SymList{list, none}, 1)
		if !errors.Is(err, ErrNoObject) {
			t.Errorf("a list of plugins holding %s: context %v, %v, want ErrNoObject", name, context, err)
		}
	}
}
