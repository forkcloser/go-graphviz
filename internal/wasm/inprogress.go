package wasm

import "errors"

// ErrInProgress is returned by a call made from inside a layout or a
// render, by one of its callbacks, that would lay a graph out, render one,
// close a context, or free the layout of the graph the layout or the
// render is of or close it. Graphviz lays out and renders one graph at a
// time, from variables that are one set for the process, and reads the
// graph and its layout to the end of the call.
var ErrInProgress = errors.New("a layout or a render is in progress")

// inProgress is whether a layout or a render is running, and the root of
// its graph by its address in the module. It is read and written with the
// module held: who reads it set is a callback of that layout or render.
var inProgress struct { //nolint:gochecknoglobals // the module is one per process, and runs one layout or render
	on   bool
	root uint64
}

// Begin records that a layout or a render of a graph of root starts, and
// returns what records its end. The caller holds the module, and has seen
// that none is in progress (Busy).
func Begin(root uint64) (end func()) {
	inProgress.on, inProgress.root = true, root

	return func() { inProgress.on, inProgress.root = false, 0 }
}

// Busy says whether a layout or a render is in progress. The caller holds
// the module.
func Busy() bool {
	return inProgress.on
}

// BusyWith says whether a layout or a render of a graph of root is in
// progress. The caller holds the module.
func BusyWith(root uint64) bool {
	return inProgress.on && inProgress.root == root
}
