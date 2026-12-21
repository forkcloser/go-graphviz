package wasm_test

import (
	"errors"
	"testing"

	"github.com/forkcloser/go-graphviz/internal/wasm"
)

// A blob that does not load comes back as an error, not a panic, and leaves
// a module whose every call returns ErrNotLoaded, and that error after it.
func TestLoadFailureIsAnError(t *testing.T) {
	m, err := wasm.LoadModule(t.Context(), []byte("not a WebAssembly module"))
	if err == nil {
		t.Fatal("loading garbage succeeded")
	}

	callErr := m.CallExport(t.Context(), "malloc")
	if !errors.Is(callErr, wasm.ErrNotLoaded) || !errors.Is(callErr, err) {
		t.Fatalf("a call into a module that did not load returned %v, want ErrNotLoaded and %v", callErr, err)
	}

	if readErr := m.ReadWord(t.Context(), 0); !errors.Is(readErr, wasm.ErrNotLoaded) || !errors.Is(readErr, err) {
		t.Fatalf("a read of a module that did not load returned %v, want ErrNotLoaded and %v", readErr, err)
	}
}

var errNoModule = errors.New("no module")

// Calls and memory reads on a module whose load failed return the load's
// error.
func TestFailedModuleReturnsItsError(t *testing.T) {
	m := wasm.FailedModule(errNoModule)

	if err := m.CallExport(t.Context(), "malloc"); !errors.Is(err, errNoModule) {
		t.Fatalf("CallExport returned %v, want %v", err, errNoModule)
	}

	if err := m.ReadWord(t.Context(), 0); !errors.Is(err, errNoModule) {
		t.Fatalf("ReadWord returned %v, want %v", err, errNoModule)
	}
}
