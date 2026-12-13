package graphviz_test

import (
	"errors"
	"reflect"
	"testing"

	graphviz "github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/cgraph"
)

// A graph, a node or an edge a program makes itself (new(cgraph.Graph), a
// zero value) has no object behind it. Every method of one used to hand the
// module a null pointer, and most of them trapped it, which ends Graphviz
// for the process: NodeNum, FirstNode, CreateNodeByName, and every setter,
// which trapped it without a word.
//
// Each method is called here, with zero arguments, and the module asked
// after each whether it still answers. A method that returns an error
// returns cgraph.ErrNotAnObject; one that has none to return panics with
// it, as a method of a nil handle panics. The methods are read from the
// types, so one added later is held to the same.
//
// The test runs in a process of its own: a method that traps the module
// would take every test after it in the package.
func TestNoMethodOfAnEmptyHandleEntersTheModule(t *testing.T) {
	if !alone(t) {
		return
	}

	live, err := graphviz.ParseBytes([]byte("digraph { a -> b }"))
	if err != nil {
		t.Fatal(err)
	}

	for _, handle := range []any{new(cgraph.Graph), new(cgraph.Node), new(cgraph.Edge)} {
		value := reflect.ValueOf(handle)

		for i := range value.NumMethod() {
			name := value.Type().Elem().Name() + "." + value.Type().Method(i).Name
			returnsError, panicked, returned := callWithZeroArguments(value.Method(i))

			if _, err := live.NodeNum(); err != nil {
				t.Fatalf("%s of an empty handle: the module no longer answers: %v", name, err)
			}

			switch {
			case returnsError && !errors.Is(returned, cgraph.ErrNotAnObject):
				t.Errorf("%s of an empty handle: error %v, panic %v, want the error ErrNotAnObject",
					name, returned, panicked)
			case !returnsError && !isNotAnObject(panicked):
				t.Errorf("%s of an empty handle: panic %v, want a panic with ErrNotAnObject", name, panicked)
			}
		}
	}

	if err := live.Close(); err != nil {
		t.Error(err)
	}
}

// callWithZeroArguments calls method with the zero value of each of its
// arguments. It returns whether the method has an error to return, what it
// panicked with, and the error it returned.
func callWithZeroArguments(method reflect.Value) (returnsError bool, panicked any, returned error) {
	signature := method.Type()

	arguments := make([]reflect.Value, 0, signature.NumIn())
	for i := range signature.NumIn() {
		if signature.IsVariadic() && i == signature.NumIn()-1 {
			break
		}

		arguments = append(arguments, reflect.Zero(signature.In(i)))
	}

	last := signature.NumOut() - 1
	returnsError = last >= 0 && signature.Out(last) == reflect.TypeFor[error]()

	defer func() { panicked = recover() }()

	results := method.Call(arguments)
	if returnsError {
		returned, _ = reflect.TypeAssert[error](results[last])
	}

	return returnsError, nil, returned
}

// isNotAnObject says whether a method panicked with cgraph.ErrNotAnObject.
func isNotAnObject(panicked any) bool {
	err, isError := panicked.(error)

	return isError && errors.Is(err, cgraph.ErrNotAnObject)
}
