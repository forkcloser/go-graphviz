package wasm

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
)

// layouts is the graphs that have a layout, each with its root, by their
// addresses in the module. Graphviz's layout points at the nodes and edges
// it laid out: what adds to a graph or takes from it while one of its
// root's graphs has a layout asks here first.
//
// A caller that reads it and then acts holds the module across both
// (Exclusive), so that no layout is made between the two; the mutex only
// keeps the map whole.
//
// contextsOf is the context that made each of those layouts, by its
// address: a layout's texts are set in fonts its context keeps, so the
// context frees its layouts as it closes.
var layouts = struct { //nolint:gochecknoglobals // the module is one per process, and so are its layouts
	mu         sync.Mutex
	rootsOf    map[uint64]uint64
	contextsOf map[uint64]uint64
}{rootsOf: map[uint64]uint64{}, contextsOf: map[uint64]uint64{}}

// LayoutMade records that the graph, whose root is root, has a layout that
// the context at maker made. No graph, at address 0, has none.
func LayoutMade(graph, root, maker uint64) {
	if graph == 0 {
		return
	}

	layouts.mu.Lock()
	defer layouts.mu.Unlock()

	layouts.rootsOf[graph] = root
	layouts.contextsOf[graph] = maker
}

// LayoutFreed records that the graph has no layout.
func LayoutFreed(graph uint64) {
	layouts.mu.Lock()
	defer layouts.mu.Unlock()

	delete(layouts.rootsOf, graph)
	delete(layouts.contextsOf, graph)
}

// FreeLayoutsOf frees the layouts the context made, as it closes: read
// after it, their fonts are freed memory. ctx is the context of the
// caller's stay in the module, which holds it across the frees and the
// close.
func FreeLayoutsOf(ctx context.Context, maker *Context) error {
	layouts.mu.Lock()

	var made []uint64

	for graph, its := range layouts.contextsOf {
		if its == maker.getPtr() {
			made = append(made, graph)
		}
	}

	layouts.mu.Unlock()

	var failed error

	for _, graph := range made {
		if _, err := maker.FreeLayout(ctx, newGraph(graph)); err != nil {
			failed = errors.Join(failed, err)

			continue
		}

		LayoutFreed(graph)
	}

	return failed
}

// HasLayout says whether the graph has a layout of its own.
func HasLayout(graph uint64) bool {
	layouts.mu.Lock()
	defer layouts.mu.Unlock()

	_, has := layouts.rootsOf[graph]

	return has
}

// RootClosed forgets the layouts of root's graphs, when root is closed with
// them on: its address is the next graph's.
func RootClosed(root uint64) {
	layouts.mu.Lock()
	defer layouts.mu.Unlock()

	for graph, its := range layouts.rootsOf {
		if its == root {
			delete(layouts.rootsOf, graph)
			delete(layouts.contextsOf, graph)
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

// LayoutOverlaps says whether another graph that has a layout overlaps
// graph: one graph is inside, one it is inside, as it is inside its root, or
// one that has a node of its. Graphviz writes a layout on the nodes, and on
// the subgraphs it draws, and each has one. ctx is the context of the
// caller's stay in the module, as LaidOut's.
//
// When no other graph has a layout the module is not asked.
func LayoutOverlaps(ctx context.Context, graph *Graph) (bool, error) {
	if graph == nil {
		return false, nil
	}

	layouts.mu.Lock()
	count := len(layouts.rootsOf)
	_, own := layouts.rootsOf[graph.getPtr()]
	layouts.mu.Unlock()

	if count == 0 || count == 1 && own {
		return false, nil
	}

	root, err := graph.getRoot(ctx)
	if err != nil {
		return false, err
	}

	var others []uint64

	layouts.mu.Lock()

	for laidOut, its := range layouts.rootsOf {
		if its == root.getPtr() && laidOut != graph.getPtr() {
			others = append(others, laidOut)
		}
	}

	layouts.mu.Unlock()

	for _, other := range others {
		overlap, err := overlaps(ctx, graph, newGraph(other))
		if err != nil || overlap {
			return overlap, err
		}
	}

	return false, nil
}

// overlaps says whether one of two graphs of a root is inside the other, or
// they have a node in common.
func overlaps(ctx context.Context, one, other *Graph) (bool, error) {
	// A graph has the graphs inside it, itself included.
	for _, pair := range [2][2]*Graph{{one, other}, {other, one}} {
		has, err := pair[0].Contains(ctx, pair[1])
		if err != nil || has == 1 {
			return has == 1, err
		}
	}

	// The fewer nodes are walked.
	nodes, err := one.NodeNum(ctx)
	if err != nil {
		return false, err
	}

	otherNodes, err := other.NodeNum(ctx)
	if err != nil {
		return false, err
	}

	if otherNodes < nodes {
		one, other = other, one
	}

	node, err := one.FirstNode(ctx)
	for err == nil && node != nil {
		var shared *Node

		if shared, err = other.SubNode(ctx, node, 0); err != nil || shared != nil {
			return shared != nil, err
		}

		node, err = one.NextNode(ctx, node)
	}

	return false, err
}

// FreeLayout frees graph's layout and returns what Graphviz answered.
// gvFreeLayout takes a context and does not read it, and a layout is freed
// after its context is closed too: the bridge is called with none.
func FreeLayout(ctx context.Context, graph *Graph) (int, error) {
	if graph.getPtr() == 0 {
		return 0, ErrNoObject
	}

	res, err := mod.callWithRet(ctx, "Context_freeLayout", 0, graph.getPtr())
	if err != nil {
		return 0, err
	}

	return mod.toInt(res), nil
}

// life is what the handles of one root graph share: every handle read
// through the root, or through one read through it, holds the same one.
// When the root is closed its life is over, and no method of any of them
// enters the module with what is then a freed address.
//
// A goroutine that closes a graph while another is using it is not
// stopped by this: the other may have asked before the close.
type life struct{ over atomic.Bool }

// BeginLife gives a root graph, as it is opened or parsed, the life the
// handles read through it share.
func (v *Graph) BeginLife() {
	if v != nil {
		v.life = &life{}
	}
}

// EndLife is for a root graph that was closed: no handle read through it
// has an object any more.
func (v *Graph) EndLife() {
	if v != nil && v.life != nil {
		v.life.over.Store(true)
	}
}

// Forget is for a handle whose object was freed while its root lives on: a
// subgraph closed, an object deleted. The handle has no object from then
// on; another handle to the same object is not reached, and is the
// caller's to drop.
func (v *Graph) Forget() {
	if v != nil {
		v.ptr = 0
	}
}

// Forget is Graph.Forget for a node.
func (v *Node) Forget() {
	if v != nil {
		v.ptr = 0
	}
}

// Forget is Graph.Forget for an edge.
func (v *Edge) Forget() {
	if v != nil {
		v.ptr = 0
	}
}

// Root is graph's root. ctx is the context of the caller's stay in the
// module.
func Root(ctx context.Context, graph *Graph) (*Graph, error) {
	return graph.getRoot(ctx)
}

// IsRoot says whether graph is its own root. ctx is the context of the
// caller's stay in the module.
func IsRoot(ctx context.Context, graph *Graph) (bool, error) {
	root, err := graph.getRoot(ctx)
	if err != nil {
		return false, err
	}

	return root.getPtr() == graph.getPtr(), nil
}
