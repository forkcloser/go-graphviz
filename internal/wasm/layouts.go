package wasm

import (
	"context"
	"sync"
)

// layouts is the graphs that have a layout, each with its root, by their
// addresses in the module. Graphviz's layout points at the nodes and edges
// it laid out: what adds to a graph or takes from it while one of its
// root's graphs has a layout asks here first.
//
// A caller that reads it and then acts holds the module across both
// (Exclusive), so that no layout is made between the two; the mutex only
// keeps the map whole.
var layouts = struct { //nolint:gochecknoglobals // the module is one per process, and so are its layouts
	mu      sync.Mutex
	rootsOf map[uint64]uint64
}{rootsOf: map[uint64]uint64{}}

// LayoutMade records that the graph, whose root is root, has a layout. No
// graph, at address 0, has none.
func LayoutMade(graph, root uint64) {
	if graph == 0 {
		return
	}

	layouts.mu.Lock()
	defer layouts.mu.Unlock()

	layouts.rootsOf[graph] = root
}

// LayoutFreed records that the graph has no layout.
func LayoutFreed(graph uint64) {
	layouts.mu.Lock()
	defer layouts.mu.Unlock()

	delete(layouts.rootsOf, graph)
}

// RootClosed forgets the layouts of root's graphs, when root is closed with
// them on: its address is the next graph's.
func RootClosed(root uint64) {
	layouts.mu.Lock()
	defer layouts.mu.Unlock()

	for graph, its := range layouts.rootsOf {
		if its == root {
			delete(layouts.rootsOf, graph)
		}
	}
}

// LaidOut says whether a graph of graph's root has a layout. ctx is the
// context of the caller's stay in the module, which holds it across the
// answer and what it does with it.
//
// When no graph has a layout, which is while a program builds its graphs,
// the module is not asked for the root.
func LaidOut(ctx context.Context, graph *Graph) (bool, error) {
	layouts.mu.Lock()
	none := len(layouts.rootsOf) == 0
	layouts.mu.Unlock()

	if none {
		return false, nil
	}

	root, err := graph.getRoot(ctx)
	if err != nil {
		return false, err
	}

	layouts.mu.Lock()
	defer layouts.mu.Unlock()

	for _, its := range layouts.rootsOf {
		if its == root.getPtr() {
			return true, nil
		}
	}

	return false, nil
}
