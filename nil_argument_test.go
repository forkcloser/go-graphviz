package graphviz_test

import (
	"errors"
	"reflect"
	"testing"

	graphviz "github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/cgraph"
)

// A method of a live graph, node or edge that is given a node, an edge, a
// symbol or a graph reads it without asking whether it is there. Given nil,
// an empty handle or one whose object is freed, NextEdge, NextIn,
// CreateSubEdge and the symbol methods of a graph trapped the module, which
// ends Graphviz for the process; CreateEdgeByName made an edge between two
// nodes that do not exist; the others answered from whatever sits at the
// module's address 0.
//
// Each method is called here once per object argument and per way of not
// being an object, the other arguments being live objects, and the module
// asked after each call whether it still answers. The error is
// cgraph.ErrNotAnObject. NextAttr alone takes no symbol, which is where an
// iteration starts. The methods are read from the types, so one added later
// is held to the same.
//
// The test runs in a process of its own: a method that traps the module
// would take every test after it in the package.
func TestAnArgumentThatIsNotAnObjectIsAnError(t *testing.T) {
	if !alone(t) {
		return
	}

	live, err := graphviz.ParseBytes([]byte("digraph { node [color=red]; subgraph s { a } a -> b }"))
	if err != nil {
		t.Fatal(err)
	}

	present, handles := liveObjects(t, live)
	absent := objectsThatAreNot(t)

	for _, handle := range handles {
		for i := range handle.NumMethod() {
			name := handle.Type().Elem().Name() + "." + handle.Type().Method(i).Name
			method := handle.Method(i)

			for position := range method.Type().NumIn() {
				for form, value := range absent[method.Type().In(position)] {
					returned := callWithout(method, position, value, present)

					if _, err := live.NodeNum(); err != nil {
						t.Fatalf("%s, argument %d %s: the module no longer answers: %v", name, position, form, err)
					}

					if name == "Graph.NextAttr" && form != "freed" {
						if returned != nil {
							t.Errorf("%s, argument %d %s: %v, want the first attribute", name, position, form, returned)
						}

						continue
					}

					if !errors.Is(returned, cgraph.ErrNotAnObject) {
						t.Errorf("%s, argument %d %s: error %v, want ErrNotAnObject", name, position, form, returned)
					}
				}
			}
		}
	}

	if graph, err := cgraph.Open("described by nothing", nil); !errors.Is(err, cgraph.ErrNotAnObject) {
		t.Errorf("Open with no description: %v, %v, want ErrNotAnObject", graph, err)
	}

	if nodes, err := live.NodeNum(); err != nil || nodes != 2 {
		t.Errorf("the graph has %d nodes (%v) after the calls, want the 2 it was parsed with", nodes, err)
	}

	if err := live.Close(); err != nil {
		t.Error(err)
	}
}

// liveObjects returns one live object of each type a method takes, by type,
// and the handles whose methods are called: the graph, a subgraph, a node
// and an edge.
func liveObjects(t *testing.T, graph *cgraph.Graph) (present map[reflect.Type]reflect.Value, handles []reflect.Value) {
	t.Helper()

	sub, err := graph.SubGraphByName("s")
	if err != nil || sub == nil {
		t.Fatalf("the subgraph: %v, %v", sub, err)
	}

	node, err := graph.NodeByName("a")
	if err != nil || node == nil {
		t.Fatalf("the node: %v, %v", node, err)
	}

	edge, err := graph.FirstOut(node)
	if err != nil || edge == nil {
		t.Fatalf("the edge: %v, %v", edge, err)
	}

	symbol, err := graph.NextAttr(int(cgraph.NODE), nil)
	if err != nil || symbol == nil {
		t.Fatalf("the symbol: %v, %v", symbol, err)
	}

	present = map[reflect.Type]reflect.Value{}
	for _, object := range []any{sub, node, edge, symbol} {
		present[reflect.TypeOf(object)] = reflect.ValueOf(object)
	}

	return present, []reflect.Value{
		reflect.ValueOf(graph), reflect.ValueOf(sub), reflect.ValueOf(node), reflect.ValueOf(edge),
	}
}

// objectsThatAreNot returns, by type, the ways a handle has of not being an
// object: nil, a handle a program made itself, and one whose graph is closed.
func objectsThatAreNot(t *testing.T) map[reflect.Type]map[string]reflect.Value {
	t.Helper()

	closed, err := graphviz.ParseBytes([]byte("digraph { node [color=red]; subgraph s { a } a -> b }"))
	if err != nil {
		t.Fatal(err)
	}

	freed, _ := liveObjects(t, closed)

	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}

	absent := map[reflect.Type]map[string]reflect.Value{}
	for kind, object := range freed {
		absent[kind] = map[string]reflect.Value{
			"nil":   reflect.Zero(kind),
			"empty": reflect.New(kind.Elem()),
			"freed": object,
		}
	}

	return absent
}

// callWithout calls method with value at position, a live object for every
// other object argument and the zero value of the rest, and returns its
// error.
func callWithout(
	method reflect.Value,
	position int,
	value reflect.Value,
	present map[reflect.Type]reflect.Value,
) error {
	signature := method.Type()

	arguments := make([]reflect.Value, signature.NumIn())
	for i := range arguments {
		switch object, isObject := present[signature.In(i)]; {
		case i == position:
			arguments[i] = value
		case isObject:
			arguments[i] = object
		default:
			arguments[i] = reflect.Zero(signature.In(i))
		}
	}

	results := method.Call(arguments)

	returned, _ := reflect.TypeAssert[error](results[len(results)-1])

	return returned
}
