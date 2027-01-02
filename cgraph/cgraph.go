// Package cgraph mirrors libcgraph, Graphviz's graph library: graphs, nodes,
// edges, subgraphs, their attributes and the DOT reader and writer, as typed
// handles over the WebAssembly module's memory.
//
// A graph that has a layout (gvc.Context.Layout) keeps its nodes, edges and
// subgraphs until the layout is freed, and so do the other graphs of its
// root: a call that would add to one or take from one returns ErrLaidOut.
//
// A node, an edge, a subgraph or an attribute is used with the graphs of
// the root it was read through: given to a call on another root's graph,
// node or edge, it is ErrNotInGraph.
package cgraph

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"strings"

	"go.farcloser.world/xos"

	"github.com/forkcloser/go-graphviz/internal/wasm"
)

type Graph struct {
	wasm *wasm.Graph
}

func toGraph(v *wasm.Graph) *Graph {
	if v == nil {
		return nil
	}

	return &Graph{wasm: v}
}

func (g *Graph) Parent() *Graph {
	return toGraph(g.wasm.GetParent())
}

func (g *Graph) GraphRoot() *Graph {
	return toGraph(g.wasm.GetRoot())
}

func (g *Graph) CopyAttr(t *Graph) error {
	self, other := g.wasm, t.getWasm()

	return checked(func(ctx context.Context) (int, error) {
		return wasm.CopyAttr(ctx, self, other)
	})
}

// read is what a getter with no error to return makes of a read: the value,
// and "" for an attribute that is not there or a module that cannot be
// read. A handle with no object behind it panics, as a nil one does.
func read(value string, err error) string {
	if errors.Is(err, ErrNotAnObject) {
		panic(err)
	}

	return value
}

func (g *Graph) GetStr(name string) string {
	return read(wasm.GetStr(context.Background(), g.wasm, name))
}

func (g *Graph) SymbolName(sym *Symbol) (string, error) {
	return wasm.GetSymName(context.Background(), g.wasm, sym.getWasm())
}

func (g *Graph) Set(name, value string) error {
	self := g.wasm

	return checked(func(ctx context.Context) (int, error) {
		return wasm.SetStr(ctx, self, name, value)
	})
}

func (g *Graph) SetSymbolName(sym *Symbol, value string) error {
	self, symbol := g.wasm, sym.getWasm()

	return checked(func(ctx context.Context) (int, error) {
		return wasm.SetSymName(ctx, self, symbol, value)
	})
}

func (g *Graph) SafeSet(name, value, def string) error {
	self := g.wasm

	return checked(func(ctx context.Context) (int, error) {
		return wasm.SafeSetStr(ctx, self, name, value, def)
	})
}

// SafeSetHTML is SafeSet for an HTML-like value. Since Graphviz 13 a value
// set through SafeSet is plain text and an HTML label set that way renders
// as escaped markup; this is the call for a label such as <table>...</table>.
func (g *Graph) SafeSetHTML(name, value, def string) error {
	self := g.wasm

	return checked(func(ctx context.Context) (int, error) {
		return wasm.SafeSetStrHTML(ctx, self, name, value, def)
	})
}

// Close frees the graph: a root with everything in it, a subgraph out of
// its parent. A subgraph is not closed while a graph of its root has a
// layout: the error is ErrLaidOut. A root is, and its layouts are left in
// the module: free them first. A root is not closed from inside a layout or
// a render of one of its graphs, by a callback of it: the error is
// ErrInProgress.
//
// The handle Close was called on has no object from then on: every method
// of it is ErrNotAnObject, a second Close included. So is every method of
// what was read through a closed root: its subgraphs, nodes, edges and
// attributes.
//
// A closed subgraph takes with it the subgraphs inside it and the
// attributes declared through it, and no handle to those is reached, nor
// another handle to the subgraph itself, read before from its parent: they
// hold a freed address, their methods trap the module or read what is
// there now, and they are not used again. Nor is a goroutine stopped that
// was using the graph while another closed it.
func (g *Graph) Close() error {
	self := g.wasm
	if wasm.Absent(self) {
		return ErrNotAnObject
	}

	root := self.GetRoot()
	isRoot := wasm.WasmPtr(root) == wasm.WasmPtr(self)

	return checked(func(ctx context.Context) (int, error) {
		if !isRoot {
			laidOut, err := wasm.LaidOut(ctx, self)
			if err != nil {
				return 0, err
			}

			if laidOut {
				return 0, ErrLaidOut
			}
		} else {
			if wasm.BusyWith(wasm.WasmPtr(self)) {
				return 0, ErrInProgress
			}

			forgetSetterErrors(root)
		}

		res, err := self.Close(ctx)
		if isRoot {
			wasm.RootClosed(wasm.WasmPtr(self))
		}

		closed(self, isRoot, res, err)

		return res, err
	})
}

// closed is called with what Graphviz answered to the close of graph. A
// root that was closed takes with it every handle read through it; a
// subgraph, this handle of it.
func closed(graph *wasm.Graph, isRoot bool, res int, err error) {
	switch {
	case err != nil || res != 0:
	case isRoot:
		graph.EndLife()
	default:
		graph.Forget()
	}
}

func (g *Graph) IsSimple() (bool, error) {
	res, err := g.wasm.IsSimple(context.Background())
	if err != nil {
		return false, err
	}

	return res == 1, nil
}

// CreateNodeByName returns the node of that name, made when the graph has
// none. While a graph of its root has a layout no node is made: the error is
// ErrLaidOut.
func (g *Graph) CreateNodeByName(name string) (*Node, error) {
	self := g.wasm

	res, err := findOrCreate(self, func(ctx context.Context, create int) (*wasm.Node, error) {
		return self.Node(ctx, name, create)
	})
	if err != nil {
		return nil, err
	}

	return toNode(res), nil
}

func (g *Graph) NodeByName(name string) (*Node, error) {
	res, err := g.wasm.Node(context.Background(), name, 0)
	if err != nil {
		return nil, err
	}

	return toNode(res), nil
}

// CreateSubNodeByID is CreateSubNode for a node known by its ID: it returns
// the node of that ID as a node of the subgraph, which takes it in from its
// root when it does not have it, and nil when the root has no such node.
// Graphviz makes no node by ID. While a graph of its root has a layout no
// node is taken in: the error is ErrLaidOut.
func (g *Graph) CreateSubNodeByID(id ID) (*Node, error) {
	want := uint64(id)

	res, err := takeInByID(g.wasm, func(ctx context.Context, in *wasm.Graph, create int) (*wasm.Node, error) {
		return in.IdNode(ctx, want, create)
	})
	if err != nil {
		return nil, err
	}

	return toNode(res), nil
}

// NodeByID returns the node of the graph that has that ID, the one its ID
// method returns, and nil when the graph has none.
func (g *Graph) NodeByID(id ID) (*Node, error) {
	res, err := g.wasm.IdNode(context.Background(), uint64(id), 0)
	if err != nil {
		return nil, err
	}

	return toNode(res), nil
}

// CreateSubNode returns n as a node of the subgraph, which takes it in when
// it does not have it. While a graph of its root has a layout no node is
// taken in: the error is ErrLaidOut.
func (g *Graph) CreateSubNode(n *Node) (*Node, error) {
	self, node := g.wasm, n.getWasm()

	res, err := findOrCreate(self, func(ctx context.Context, create int) (*wasm.Node, error) {
		return self.SubNode(ctx, node, create)
	})
	if err != nil {
		return nil, err
	}

	return toNode(res), nil
}

func (g *Graph) SubNode(n *Node) (*Node, error) {
	res, err := g.wasm.SubNode(context.Background(), n.getWasm(), 0)
	if err != nil {
		return nil, err
	}

	return toNode(res), nil
}

func (g *Graph) FirstNode() (*Node, error) {
	res, err := g.wasm.FirstNode(context.Background())
	if err != nil {
		return nil, err
	}

	return toNode(res), nil
}

func (g *Graph) NextNode(n *Node) (*Node, error) {
	res, err := g.wasm.NextNode(context.Background(), n.getWasm())
	if err != nil {
		return nil, err
	}

	return toNode(res), nil
}

func (g *Graph) LastNode() (*Node, error) {
	res, err := g.wasm.LastNode(context.Background())
	if err != nil {
		return nil, err
	}

	return toNode(res), nil
}

func (g *Graph) PreviousNode(n *Node) (*Node, error) {
	res, err := g.wasm.PrevNode(context.Background(), n.getWasm())
	if err != nil {
		return nil, err
	}

	return toNode(res), nil
}

// CreateEdgeByName returns the edge of that name between the two nodes, made
// when the graph has none. While a graph of its root has a layout no edge is
// made: the error is ErrLaidOut.
func (g *Graph) CreateEdgeByName(name string, start, end *Node) (*Edge, error) {
	self, tail, head := g.wasm, start.getWasm(), end.getWasm()

	res, err := findOrCreate(self, func(ctx context.Context, create int) (*wasm.Edge, error) {
		return self.Edge(ctx, tail, head, name, create)
	})
	if err != nil {
		return nil, err
	}

	return toEdge(res), nil
}

func (g *Graph) EdgeByName(name string, start, end *Node) (*Edge, error) {
	res, err := g.wasm.Edge(context.Background(), start.getWasm(), end.getWasm(), name, 0)
	if err != nil {
		return nil, err
	}

	return toEdge(res), nil
}

// EdgeByID returns the edge of the graph between the two nodes that has
// that ID, the one its ID method returns, and nil when the graph has none.
func (g *Graph) EdgeByID(id ID, start, end *Node) (*Edge, error) {
	res, err := g.wasm.IdEdge(context.Background(), start.getWasm(), end.getWasm(), uint64(id), 0)
	if err != nil {
		return nil, err
	}

	return toEdge(res), nil
}

// CreateSubEdge returns e as an edge of the subgraph, which takes it in when
// it does not have it. While a graph of its root has a layout no edge is
// taken in: the error is ErrLaidOut.
func (g *Graph) CreateSubEdge(e *Edge) (*Edge, error) {
	self, edge := g.wasm, e.getWasm()

	res, err := findOrCreate(self, func(ctx context.Context, create int) (*wasm.Edge, error) {
		return self.SubEdge(ctx, edge, create)
	})
	if err != nil {
		return nil, err
	}

	return toEdge(res), nil
}

// CreateSubEdgeByID is CreateSubEdge for an edge known by its ID: it returns
// the edge of that ID between the two nodes as an edge of the subgraph, which
// takes it in from its root, with its two nodes, when it does not have it,
// and nil when the root has no such edge. Graphviz makes no edge by ID. While
// a graph of its root has a layout no edge is taken in: the error is
// ErrLaidOut.
func (g *Graph) CreateSubEdgeByID(id ID, start, end *Node) (*Edge, error) {
	tail, head, want := start.getWasm(), end.getWasm(), uint64(id)

	res, err := takeInByID(g.wasm, func(ctx context.Context, in *wasm.Graph, create int) (*wasm.Edge, error) {
		return in.IdEdge(ctx, tail, head, want, create)
	})
	if err != nil {
		return nil, err
	}

	return toEdge(res), nil
}

func (g *Graph) SubEdge(e *Edge) (*Edge, error) {
	res, err := g.wasm.SubEdge(context.Background(), e.getWasm(), 0)
	if err != nil {
		return nil, err
	}

	return toEdge(res), nil
}

func (g *Graph) FirstIn(n *Node) (*Edge, error) {
	res, err := g.wasm.FirstIn(context.Background(), n.getWasm())
	if err != nil {
		return nil, err
	}

	return toEdge(res), nil
}

func (g *Graph) FirstOut(n *Node) (*Edge, error) {
	res, err := g.wasm.FirstOut(context.Background(), n.getWasm())
	if err != nil {
		return nil, err
	}

	return toEdge(res), nil
}

func (g *Graph) NextIn(e *Edge) (*Edge, error) {
	res, err := g.wasm.NextIn(context.Background(), e.getWasm())
	if err != nil {
		return nil, err
	}

	return toEdge(res), nil
}

func (g *Graph) NextOut(e *Edge) (*Edge, error) {
	res, err := g.wasm.NextOut(context.Background(), e.getWasm())
	if err != nil {
		return nil, err
	}

	return toEdge(res), nil
}

func (g *Graph) FirstEdge(n *Node) (*Edge, error) {
	res, err := g.wasm.FirstEdge(context.Background(), n.getWasm())
	if err != nil {
		return nil, err
	}

	return toEdge(res), nil
}

func (g *Graph) NextEdge(e *Edge, n *Node) (*Edge, error) {
	res, err := g.wasm.NextEdge(context.Background(), e.getWasm(), n.getWasm())
	if err != nil {
		return nil, err
	}

	return toEdge(res), nil
}

// Contains says whether the graph has obj: a node or an edge of it, or a
// graph inside it, itself included. An object of another root is not in it.
// obj is a *Graph, a *Node or a *Edge: anything else is ErrNotAnObject.
func (g *Graph) Contains(obj any) (bool, error) {
	self := g.wasm

	object, err := objectOf(obj)
	if err != nil {
		return false, err
	}

	res, err := self.Contains(context.Background(), object)
	if err != nil {
		return false, err
	}

	return res == 1, nil
}

func (g *Graph) Name() (string, error) {
	return wasm.GraphNameOf(context.Background(), g.wasm)
}

// ID returns the ID Graphviz gave the graph, which SubGraphByID of the graph
// it is a subgraph of finds it by.
func (g *Graph) ID() (ID, error) {
	return objectID(g.wasm)
}

// Delete takes obj out of the graph: a node with its edges, an edge, or a
// subgraph of the graph, which is closed. From a root, a node or an edge
// goes from every subgraph too and is freed; from a subgraph it leaves that
// subgraph and those inside it, and stays in the root. The handle of what
// is freed has no object from then on: its methods are ErrNotAnObject.
// That is the handle given here. Another handle to the same object, those
// of the edges a node took with it, and those of what a subgraph took with
// it (the subgraphs inside it, the attributes declared through it) are not
// reached: they hold a freed address, and are not used again.
//
// obj is a *Graph, a *Node or a *Edge: anything else is ErrNotAnObject. An
// object the graph does not have (Contains) is ErrNotInGraph, one of another
// root among them, and nothing is deleted. A subgraph is deleted from its
// parent: from any other graph it is in, Graphviz refuses, and the error is
// its report.
//
// While a graph of its root has a layout nothing is deleted: the error is
// ErrLaidOut.
func (g *Graph) Delete(obj any) error {
	self := g.wasm

	object, err := objectOf(obj)
	if err != nil {
		return err
	}

	deleted, err := deleteObject(self, object)
	if err == nil && !deleted {
		return ErrNotInGraph
	}

	return err
}

// DeleteSubGraph is Delete for a subgraph.
func (g *Graph) DeleteSubGraph(sub *Graph) error {
	return g.Delete(sub)
}

// DeleteNode is Delete for a node, and reports whether the graph had it: it
// returns false and no error for a node the graph does not have.
func (g *Graph) DeleteNode(n *Node) (bool, error) {
	self := g.wasm

	object, err := objectOf(n)
	if err != nil {
		return false, err
	}

	return deleteObject(self, object)
}

// DeleteEdge is Delete for an edge, and reports whether the graph had it: it
// returns false and no error for an edge the graph does not have.
func (g *Graph) DeleteEdge(e *Edge) (bool, error) {
	self := g.wasm

	object, err := objectOf(e)
	if err != nil {
		return false, err
	}

	return deleteObject(self, object)
}

// objectOf is the module's graph, node or edge behind obj, which the module
// is given in obj's place: handed a value of any other kind, or a handle
// with no object behind it, it reads its address 0 for an object.
func objectOf(obj any) (any, error) {
	switch object := obj.(type) {
	case *Graph:
		if object != nil && object.wasm != nil {
			return object.wasm, nil
		}
	case *Node:
		if object != nil && object.wasm != nil {
			return object.wasm, nil
		}
	case *Edge:
		if object != nil && object.wasm != nil {
			return object.wasm, nil
		}
	}

	return nil, ErrNotAnObject
}

// deleteObject deletes object from graph when graph has it, and reports
// whether it had. Graphviz answers the deletion of a node or an edge the
// graph has not with a failure and no message, which a caller cannot tell
// from any other: the graph is asked first, in one turn in the module with
// the deletion, so that the answer still holds when the object is deleted.
func deleteObject(graph *wasm.Graph, object any) (bool, error) {
	had := false

	err := checked(func(ctx context.Context) (int, error) {
		// What the graph does not have is not deleted, and that is not what
		// a layout refuses.
		has, err := graph.Contains(ctx, object)
		if err != nil || has != 1 {
			return 0, err
		}

		had = true

		laidOut, err := wasm.LaidOut(ctx, graph)
		if err != nil {
			return 0, err
		}

		if laidOut {
			return 0, ErrLaidOut
		}

		freed, err := frees(ctx, graph, object)
		if err != nil {
			return 0, err
		}

		res, err := graph.Delete(ctx, object)
		if freed && err == nil && res == 0 {
			forget(object)
		}

		return res, err
	})

	return had && err == nil, err
}

// frees says whether deleting object from graph frees it. A node or an edge
// deleted from a subgraph stays in the root; from the root it is freed, and
// a subgraph is closed wherever it is deleted from.
func frees(ctx context.Context, graph *wasm.Graph, object any) (bool, error) {
	if _, isGraph := object.(*wasm.Graph); isGraph {
		return true, nil
	}

	return wasm.IsRoot(ctx, graph)
}

// forget leaves the handle of a freed object with no object: its methods
// are ErrNotAnObject from then on.
func forget(object any) {
	switch handle := object.(type) {
	case *wasm.Graph:
		handle.Forget()
	case *wasm.Node:
		handle.Forget()
	case *wasm.Edge:
		handle.Forget()
	}
}

// Attr declares the attribute of that name for that kind of object, with
// value as its default, and returns it; one that is declared already takes
// value as its default. A kind that is none of the five is ErrUnknownKind.
func (g *Graph) Attr(kind ObjectTag, name, value string) (*Symbol, error) {
	self := g.wasm
	if wasm.Absent(self) {
		return nil, ErrNotAnObject
	}

	if !kind.known() {
		return nil, fmt.Errorf("%w: %d", ErrUnknownKind, int(kind))
	}

	res, err := self.Attr(context.Background(), int(kind), name, value)
	if err != nil {
		return nil, err
	}

	return toSymbol(res), nil
}

// NextAttr returns the attribute declared after attr for that kind of
// object, the first one for a nil attr, and nil after the last. A kind that
// is none of the five is ErrUnknownKind.
func (g *Graph) NextAttr(kind ObjectTag, attr *Symbol) (*Symbol, error) {
	self := g.wasm
	if wasm.Absent(self) {
		return nil, ErrNotAnObject
	}

	if !kind.known() {
		return nil, fmt.Errorf("%w: %d", ErrUnknownKind, int(kind))
	}

	res, err := self.NextAttr(context.Background(), int(kind), attr.getWasm())
	if err != nil {
		return nil, err
	}

	return toSymbol(res), nil
}

// CreateSubGraphByName returns the subgraph of that name, made when the
// graph has none. While a graph of its root has a layout no subgraph is
// made: the error is ErrLaidOut.
func (g *Graph) CreateSubGraphByName(name string) (*Graph, error) {
	self := g.wasm

	res, err := findOrCreate(self, func(ctx context.Context, create int) (*wasm.Graph, error) {
		return self.SubGraph(ctx, name, create)
	})
	if err != nil {
		return nil, err
	}

	return toGraph(res), nil
}

func (g *Graph) SubGraphByName(name string) (*Graph, error) {
	res, err := g.wasm.SubGraph(context.Background(), name, 0)
	if err != nil {
		return nil, err
	}

	return toGraph(res), nil
}

// SubGraphByID returns the subgraph of the graph that has that ID, the one
// its ID method returns, and nil when the graph has none. Graphviz makes no
// subgraph by ID: CreateSubGraphByName makes one.
func (g *Graph) SubGraphByID(id ID) (*Graph, error) {
	res, err := g.wasm.IdSubGraph(context.Background(), uint64(id))
	if err != nil {
		return nil, err
	}

	return toGraph(res), nil
}

func (g *Graph) FirstSubGraph() (*Graph, error) {
	res, err := g.wasm.FirstSubGraph(context.Background())
	if err != nil {
		return nil, err
	}

	return toGraph(res), nil
}

func (g *Graph) NextSubGraph() (*Graph, error) {
	res, err := g.wasm.NextSubGraph(context.Background())
	if err != nil {
		return nil, err
	}

	return toGraph(res), nil
}

func (g *Graph) NodeNum() (int, error) {
	return g.wasm.NodeNum(context.Background())
}

func (g *Graph) EdgeNum() (int, error) {
	return g.wasm.EdgeNum(context.Background())
}

func (g *Graph) SubGraphNum() (int, error) {
	return g.wasm.SubGraphNum(context.Background())
}

// Degree returns the degree of the given node in the graph, where arguments "in" and
// "out" are C-like booleans that select which edge sets to query.
//
// g.Degree(node, 0, 0) // always returns 0
// g.Degree(node, 0, 1) // returns the node's outdegree
// g.Degree(node, 1, 0) // returns the node's indegree
// g.Degree(node, 1, 1) // returns the node's total degree (indegree + outdegree).
func (g *Graph) Degree(n *Node, in, out int) (int, error) {
	return g.wasm.Degree(context.Background(), n.getWasm(), in, out)
}

// Indegree returns the indegree of the given node in the graph.
//
// Note: While undirected graphs don't normally have a
// notion of indegrees, calling this method on an
// undirected graph will treat it as if it's directed.
// As a result, it's best to avoid calling this method
// on an undirected graph.
func (g *Graph) Indegree(n *Node) (int, error) {
	return g.wasm.Degree(context.Background(), n.getWasm(), 1, 0)
}

// Outdegree returns the outdegree of the given node in the graph.
//
// Note: While undirected graphs don't normally have a
// notion of outdegrees, calling this method on an
// undirected graph will treat it as if it's directed.
// As a result, it's best to avoid calling this method
// on an undirected graph.
func (g *Graph) Outdegree(n *Node) (int, error) {
	return g.wasm.Degree(context.Background(), n.getWasm(), 0, 1)
}

// TotalDegree returns the total degree of the given node in the graph.
// This can be thought of as the total number of edges coming
// in and out of a node.
func (g *Graph) TotalDegree(n *Node) (int, error) {
	return g.wasm.Degree(context.Background(), n.getWasm(), 1, 1)
}

func (g *Graph) CountUniqueEdges(n *Node, in, out int) (int, error) {
	return g.wasm.CountUniqueEdges(context.Background(), n.getWasm(), in, out)
}

func (g *Graph) getWasm() *wasm.Graph {
	if g == nil {
		return nil
	}

	return g.wasm
}

type Node struct {
	wasm *wasm.Node
}

func toNode(v *wasm.Node) *Node {
	if v == nil {
		return nil
	}

	return &Node{wasm: v}
}

func (n *Node) Root() *Graph {
	return toGraph(n.wasm.GetRoot())
}

func (n *Node) Name() (string, error) {
	return wasm.GraphNameOf(context.Background(), n.wasm)
}

// ID returns the ID Graphviz gave the node, which NodeByID finds it by. It
// is the node's in every graph of its root.
func (n *Node) ID() (ID, error) {
	return objectID(n.wasm)
}

func (n *Node) CopyAttr(t *Node) error {
	self, other := n.wasm, t.getWasm()

	return checked(func(ctx context.Context) (int, error) {
		return wasm.CopyAttr(ctx, self, other)
	})
}

func (n *Node) GetStr(name string) string {
	return read(wasm.GetStr(context.Background(), n.wasm, name))
}

func (n *Node) SymbolName(sym *Symbol) (string, error) {
	return wasm.GetSymName(context.Background(), n.wasm, sym.getWasm())
}

func (n *Node) Set(name, value string) error {
	self := n.wasm

	return checked(func(ctx context.Context) (int, error) {
		return wasm.SetStr(ctx, self, name, value)
	})
}

func (n *Node) SetSymbolName(sym *Symbol, value string) error {
	self, symbol := n.wasm, sym.getWasm()

	return checked(func(ctx context.Context) (int, error) {
		return wasm.SetSymName(ctx, self, symbol, value)
	})
}

func (n *Node) SafeSet(name, value, def string) error {
	self := n.wasm

	return checked(func(ctx context.Context) (int, error) {
		return wasm.SafeSetStr(ctx, self, name, value, def)
	})
}

// SafeSetHTML is SafeSet for an HTML-like value. Since Graphviz 13 a value
// set through SafeSet is plain text and an HTML label set that way renders
// as escaped markup; this is the call for a label such as <table>...</table>.
func (n *Node) SafeSetHTML(name, value, def string) error {
	self := n.wasm

	return checked(func(ctx context.Context) (int, error) {
		return wasm.SafeSetStrHTML(ctx, self, name, value, def)
	})
}

func (n *Node) ReLabel(newname string) error {
	self := n.wasm

	return checked(func(ctx context.Context) (int, error) {
		return self.ReLabel(ctx, newname)
	})
}

// Before moves the node to just before v in the order their graph's nodes
// are walked in, which is the order of its subgraphs too. A node that comes
// before v already stays where it is.
func (n *Node) Before(v *Node) error {
	moved, mark := n.wasm, v.getWasm()

	return checked(func(ctx context.Context) (int, error) {
		// Graphviz's agnodebefore moves its second node before its first.
		return mark.Before(ctx, moved)
	})
}

func (n *Node) getWasm() *wasm.Node {
	if n == nil {
		return nil
	}

	return n.wasm
}

type Edge struct {
	wasm *wasm.Edge
}

func toEdge(v *wasm.Edge) *Edge {
	if v == nil {
		return nil
	}

	return &Edge{wasm: v}
}

func (e *Edge) Head() (*Node, error) {
	n, err := e.wasm.Head(context.Background())
	if err != nil {
		return nil, err
	}

	return toNode(n), nil
}

func (e *Edge) Tail() (*Node, error) {
	n, err := e.wasm.Tail(context.Background())
	if err != nil {
		return nil, err
	}

	return toNode(n), nil
}

func (e *Edge) Name() (string, error) {
	return wasm.GraphNameOf(context.Background(), e.wasm)
}

// ID returns the ID Graphviz gave the edge, which EdgeByID finds it by,
// between its two nodes.
func (e *Edge) ID() (ID, error) {
	return objectID(e.wasm)
}

func (e *Edge) CopyAttr(t *Edge) error {
	self, other := e.wasm, t.getWasm()

	return checked(func(ctx context.Context) (int, error) {
		return wasm.CopyAttr(ctx, self, other)
	})
}

func (e *Edge) GetStr(name string) string {
	return read(wasm.GetStr(context.Background(), e.wasm, name))
}

func (e *Edge) SymbolName(sym *Symbol) (string, error) {
	return wasm.GetSymName(context.Background(), e.wasm, sym.getWasm())
}

func (e *Edge) Set(name, value string) error {
	self := e.wasm

	return checked(func(ctx context.Context) (int, error) {
		return wasm.SetStr(ctx, self, name, value)
	})
}

func (e *Edge) SetSymbolName(sym *Symbol, value string) error {
	self, symbol := e.wasm, sym.getWasm()

	return checked(func(ctx context.Context) (int, error) {
		return wasm.SetSymName(ctx, self, symbol, value)
	})
}

func (e *Edge) SafeSet(name, value, def string) error {
	self := e.wasm

	return checked(func(ctx context.Context) (int, error) {
		return wasm.SafeSetStr(ctx, self, name, value, def)
	})
}

// SafeSetHTML is SafeSet for an HTML-like value. Since Graphviz 13 a value
// set through SafeSet is plain text and an HTML label set that way renders
// as escaped markup; this is the call for a label such as <table>...</table>.
func (e *Edge) SafeSetHTML(name, value, def string) error {
	self := e.wasm

	return checked(func(ctx context.Context) (int, error) {
		return wasm.SafeSetStrHTML(ctx, self, name, value, def)
	})
}

func (e *Edge) getWasm() *wasm.Edge {
	if e == nil {
		return nil
	}

	return e.wasm
}

type Desc struct {
	wasm *wasm.GraphDescriptor
}

func toDesc(v *wasm.GraphDescriptor) *Desc {
	if v == nil {
		return nil
	}

	return &Desc{wasm: v}
}

func (d *Desc) getWasm() *wasm.GraphDescriptor {
	if d == nil {
		return nil
	}

	return d.wasm
}

// Symbol symbol in one of the above dictionaries.
type Symbol struct {
	wasm *wasm.Sym
}

func toSymbol(v *wasm.Sym) *Symbol {
	if v == nil {
		return nil
	}

	return &Symbol{wasm: v}
}

func (s *Symbol) Name() string {
	return s.wasm.GetName()
}

func (s *Symbol) DefaultValue() string {
	return s.wasm.GetDefval()
}

func (s *Symbol) ID() int {
	return int(s.wasm.GetId())
}

// Kind is the kind the attribute was declared for: one declared for INEDGE
// says INEDGE, and is an attribute of every edge as one declared for EDGE.
func (s *Symbol) Kind() ObjectTag {
	return ObjectTag(s.wasm.GetKind())
}

func (s *Symbol) getWasm() *wasm.Sym {
	if s == nil {
		return nil
	}

	return s.wasm
}

// ID is what Graphviz tells an object from the others of its kind by, in a
// root graph and its subgraphs: what the ID method of a graph, a node or an
// edge returns. It is Graphviz's to choose.
type ID uint64

func objectID(object any) (ID, error) {
	id, err := wasm.ObjectID(context.Background(), object)

	return ID(id), err
}

// ParseBytes reads the first graph of the DOT text given, and nothing of
// what follows it: a text may hold several graphs, which ParseAll reads in
// turn.
//
// An error that is ErrNoGraph is a text that ends before a graph begins,
// with nothing Graphviz reports as wrong: empty, blank, comments alone, and
// also a comment or a quote that is never closed. The text ends at its
// first NUL byte, as a C string does. Any other error is a text Graphviz
// could not read, with what it reported.
func ParseBytes(bytes []byte) (*Graph, error) {
	if errInit != nil {
		return nil, errInit
	}

	return readGraph(func(ctx context.Context) (*wasm.Graph, error) {
		return wasm.MemRead(ctx, string(bytes))
	})
}

// ParseAll reads every graph of the DOT text given, in the order the text
// has them: the sequence yields each graph once it is read, the caller's to
// close, and reads the next when asked for it.
//
// A graph that starts on the line another ends on is read, where Graphviz's
// dot loses it with the rest of that line, and so is one that follows the
// semicolon some write after a graph's brace. Anything else that follows a
// graph on its line (a brace too many, a word, a semicolon with no graph
// after it) is dropped to the end of the line, as Graphviz's dot drops it.
//
// A text with no graph in it (empty, blank, comments alone) yields nothing.
// A part Graphviz cannot read ends the sequence: it yields the error, after
// the graphs that came before, and nothing of what follows is read, as with
// Graphviz's dot. The text ends at its first NUL byte, as a C string does.
//
// The line an error names is the line of the text, counted from its start:
// a "# N" line directive in the text renumbers the lines of the graph it
// precedes and of no graph after that one.
func ParseAll(text []byte) iter.Seq2[*Graph, error] {
	return func(yield func(*Graph, error) bool) {
		reader, err := openReader(text)
		if err != nil {
			yield(nil, err)

			return
		}

		// Whatever ends the sequence frees the reader: its end, an error, a
		// caller that stops, a loop body that panics. A close fails only
		// once the module has, which the read before it has then said.
		defer func() { _ = reader.Close(context.Background()) }()

		for {
			graph, err := readGraph(reader.Next)
			if err != nil {
				// ErrNoGraph is the end of the text.
				if !errors.Is(err, ErrNoGraph) {
					yield(nil, err)
				}

				return
			}

			if !yield(graph, nil) {
				return
			}
		}
	}
}

// openReader is a reader at the start of text, which it has copied.
func openReader(text []byte) (*wasm.Reader, error) {
	if errInit != nil {
		return nil, errInit
	}

	reader, err := wasm.ReaderOpen(context.Background(), string(text))
	if err != nil {
		return nil, err
	}

	if reader == nil {
		return nil, fmt.Errorf("%w: a reader for %d bytes of DOT", ErrOutOfMemory, len(text))
	}

	return reader, nil
}

// readGraph is the graph read returns, or the error of a read that returned
// none: ErrNoGraph when Graphviz reported nothing, what it reported
// otherwise.
func readGraph(read func(context.Context) (*wasm.Graph, error)) (*Graph, error) {
	var (
		graph    *wasm.Graph
		reported error
	)

	// The parse and the read of what Graphviz reported during it are one
	// stay in the module, so that the errors are this parse's, as in
	// checked.
	err := wasm.Exclusive(context.Background(), func(ctx context.Context) error {
		mark := wasm.ErrorMark()

		var err error

		graph, err = read(ctx)
		reported = errorSince(mark)

		return err
	})
	if err != nil {
		return nil, err
	}

	if graph == nil {
		if reported != nil {
			return nil, reported
		}

		return nil, fmt.Errorf("%w: %w", ErrGraphviz, ErrNoGraph)
	}

	// A parse that reported an error is a failed parse, graph or no graph.
	// Graphviz's parser closes the graph on a syntax error and returns
	// none; when it gives up for want of stack ("memory exhausted") it
	// returns what it had built, and the caller drew that.
	if reported != nil {
		if closeErr := toGraph(graph).Close(); closeErr != nil {
			return nil, errors.Join(reported, closeErr)
		}

		return nil, reported
	}

	graph.BeginLife()

	return toGraph(graph), nil
}

func ParseFile(path string) (*Graph, error) {
	// #nosec G304 -- reading the file the caller names is this function's purpose
	file, err := xos.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	return ParseBytes(file)
}

// Open makes a new, empty graph of the given name and kind (Directed,
// StrictDirected, UnDirected or StrictUnDirected). A nil kind is
// ErrNotAnObject.
func Open(name string, desc *Desc) (*Graph, error) {
	if errInit != nil {
		return nil, errInit
	}

	var (
		graph   *wasm.Graph
		failure error
	)

	// One stay in the module for the call and for what Graphviz reported
	// during it, and that alone, as in checked.
	err := wasm.Exclusive(context.Background(), func(ctx context.Context) error {
		mark := wasm.ErrorMark()

		var err error

		graph, err = wasm.Open(ctx, name, desc.getWasm(), nil)
		reported := errorSince(mark)

		if err == nil && graph == nil {
			if failure = reported; failure == nil {
				failure = fmt.Errorf("%w: no graph was produced", ErrGraphviz)
			}
		}

		return err
	})
	if err != nil {
		return nil, err
	}

	if failure != nil {
		return nil, failure
	}

	graph.BeginLife()

	return toGraph(graph), nil
}

// ObjectTag is a kind of object: what Attr declares an attribute for, and
// NextAttr lists them for.
type ObjectTag int

// The kinds of object, numbered as Graphviz numbers them. An edge has one
// set of attributes whichever end it is read from: EDGE is OUTEDGE, and
// INEDGE names the same attributes.
const (
	GRAPH   ObjectTag = 0
	NODE    ObjectTag = 1
	OUTEDGE ObjectTag = 2
	INEDGE  ObjectTag = 3
	EDGE              = OUTEDGE
)

// known says that the kind is one of Graphviz's, which reads a dictionary
// for any other without asking whether there is one.
func (k ObjectTag) known() bool {
	return k >= GRAPH && k <= INEDGE
}

// ErrUnknownKind is returned by Attr and NextAttr for a kind of object that
// is none of GRAPH, NODE, EDGE, OUTEDGE and INEDGE.
var ErrUnknownKind = errors.New("no such kind of object")

// Canon returns s in the form the DOT writer would print it: quoted and
// escaped as needed, or wrapped in angle brackets when html is non-zero.
// Graphviz 13 removed agcanon; this is what it did, over agstrcanon.
func Canon(s string, html int) (string, error) {
	if html != 0 {
		return "<" + s + ">", nil
	}

	return CanonStr(s)
}

// CanonStr returns s quoted and escaped as the DOT writer would print it.
// Graphviz 14 removed agcanonStr in favour of agstrcanon with a caller-owned
// buffer; the buffer is sized here.
func CanonStr(s string) (string, error) {
	// Not 2n+3, the size Graphviz gives its own: a character is two bytes
	// at most and a line break, two more, can follow each.
	return wasm.StrCanon(context.Background(), s, string(make([]byte, 4*len(s)+3)))
}

// checked makes one Graphviz call that returns a result code, and its
// error: zero is success, anything else a failure, with the message
// Graphviz reported when it reported one.
//
// The call and the reading of that message are one stay in the module.
// Read after it, the message could be one another goroutine's call
// reported in between, and this call's own could be taken by that one.
//
// What Graphviz had reported before the call is not the call's, and is left
// where it is: the call may be made from a callback of a layout or a
// render, inside that one's stay, and what was reported so far is that
// one's to read at its end. What is reported during the call is taken
// whatever the result, so that none of it stays for another call to find.
//
// A caller reads its handles before it calls: a nil one then panics in the
// caller, not in the module's turn.
func checked(call func(context.Context) (int, error)) error {
	var failure error

	err := wasm.Exclusive(context.Background(), func(ctx context.Context) error {
		mark := wasm.ErrorMark()

		result, err := call(ctx)
		reported := errorSince(mark)

		if err != nil || result == 0 {
			return err
		}

		if failure = reported; failure == nil {
			failure = fmt.Errorf("%w: call failed with code %d and no message", ErrGraphviz, result)
		}

		return nil
	})
	if err != nil {
		return err
	}

	return failure
}

// ErrGraphviz is the error every failed Graphviz call wraps; the message
// Graphviz reported follows it, so errors.Is tells a Graphviz failure from
// any other and the text is still there to read.
var ErrGraphviz = errors.New("graphviz")

// ErrNotAnObject is returned by a call that takes a graph, a node or an edge
// as any value, for a value that is none of them: a nil one, and a handle
// with no object behind it, included. The gvc package returns it for such a
// graph given to its Layout or to a render. It is also what every method of
// a handle with no object behind it returns, one a program made with new, or
// one whose object is gone, closed or deleted: the module is not asked. A
// method with no error to return (a getter, a setter that chains) panics
// with it, as a method of a nil handle panics. A method given such a graph,
// node, edge or symbol to work on returns it too; NextAttr alone takes no
// symbol, to start from the first.
var ErrNotAnObject = wasm.ErrNoObject

// ErrNotInGraph is returned by Delete for an object the graph does not
// have, and by every call that is given a node, an edge, a subgraph or an
// attribute of another root graph than the one it is made on: Graphviz
// would read it as belonging to that root. Contains, DeleteNode and
// DeleteEdge answer false for one, and CopyAttr copies from one root to
// another.
var ErrNotInGraph = wasm.ErrNotInGraph

// ErrOutOfMemory is returned by a call given more than the Graphviz
// WebAssembly module's memory can take, which ends a page short of 4 GiB: a
// text, a name or a value too large for what is left of it. The size asked
// for follows it. The gvc package returns it too.
var ErrOutOfMemory = wasm.ErrOutOfMemory

// ErrNotLoaded is returned by every function that reaches Graphviz, of this
// package and of gvc, when the Graphviz WebAssembly module could not be
// loaded, which is tried once, when the package is imported. Why it could
// not follows it.
var ErrNotLoaded = wasm.ErrNotLoaded

// ErrInProgress is returned by the Close of a root graph called from inside
// a layout or a render of one of its graphs, by one of its callbacks:
// Graphviz reads the graph to the end of that call. The gvc package returns
// it for the calls of its own that a layout or a render does not take.
var ErrInProgress = wasm.ErrInProgress

// ErrLaidOut is returned by a call that would add to a graph or take from
// it while that graph, or another of its root, has a layout. Graphviz's
// layout points at the nodes and edges it laid out and knows no other: a
// render or a free after such a change reads what is gone, or what was never
// laid out, and ends Graphviz for the process. The layout is freed first
// (gvc.Context.FreeLayout), and made again after the change.
var ErrLaidOut = errors.New("the graph has a layout")

// findOrCreate is foundOrCreated in a stay of its own in the module.
func findOrCreate[T any](
	graph *wasm.Graph,
	find func(ctx context.Context, create int) (*T, error),
) (*T, error) {
	var res *T

	err := wasm.Exclusive(context.Background(), func(ctx context.Context) error {
		var err error

		res, err = foundOrCreated(ctx, graph, find)

		return err
	})

	return res, err
}

// takeInByID returns what find gives on graph when told to create: the
// object of an ID, which a subgraph takes in from its root. Under a layout,
// which refuses what graph does not have, an ID its root has no object of is
// nothing to take in, and the answer is nil as without a layout.
func takeInByID[T any](
	graph *wasm.Graph,
	find func(ctx context.Context, in *wasm.Graph, create int) (*T, error),
) (*T, error) {
	var res *T

	err := wasm.Exclusive(context.Background(), func(ctx context.Context) error {
		var err error

		res, err = foundOrCreated(ctx, graph, func(ctx context.Context, create int) (*T, error) {
			return find(ctx, graph, create)
		})
		if !errors.Is(err, ErrLaidOut) {
			return err
		}

		root, err := wasm.Root(ctx, graph)
		if err != nil {
			return err
		}

		known, err := find(ctx, root, 0)
		if err != nil || known == nil {
			return err
		}

		return ErrLaidOut
	})

	return res, err
}

// foundOrCreated returns what find makes when told to create. While a graph
// of graph's root has a layout it tells find not to, and returns what graph
// already has, or ErrLaidOut when it has none. ctx is the context of the
// caller's stay in the module.
func foundOrCreated[T any](
	ctx context.Context,
	graph *wasm.Graph,
	find func(ctx context.Context, create int) (*T, error),
) (*T, error) {
	laidOut, err := wasm.LaidOut(ctx, graph)
	if err != nil {
		return nil, err
	}

	create := 1
	if laidOut {
		create = 0
	}

	res, err := find(ctx, create)
	if err == nil && res == nil && create == 0 {
		return nil, ErrLaidOut
	}

	return res, err
}

// ErrNoGraph is the error of a DOT text that holds no graph and nothing
// Graphviz reports as wrong: the end of the text came before a graph did.
// Graphviz's dot renders nothing for such an input, and succeeds.
var ErrNoGraph = errors.New("no graph was produced")

// errorSince is what Graphviz reported as an error since mark, as an error,
// or nil when it reported nothing; what it had reported before stays.
func errorSince(mark int) error {
	if text := strings.Trim(wasm.TakeErrorsSince(mark), "\n"); text != "" {
		return fmt.Errorf("%w: %s", ErrGraphviz, text)
	}

	return nil
}
