package wasm_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tetratelabs/wazero/sys"

	"github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/gvc"
	"github.com/forkcloser/go-graphviz/internal/wasm"
)

// fullChild marks the process a test of a full module fills the module in.
const fullChild = "GO_GRAPHVIZ_FULL_MODULE_CHILD"

// inAFullChild runs the calling test in a process of its own, and reports
// whether this process is that one: the module is the process's, and the
// test fills it or ends it.
func inAFullChild(t *testing.T) bool {
	t.Helper()

	if strconv.IntSize < 64 {
		t.Skip("where an int is 32 bits the module's memory is a slice, which no test fills")
	}

	if os.Getenv(fullChild) != "" {
		return true
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")

	cmd.Env = append(os.Environ(), fullChild+"=1")
	cmd.WaitDelay = time.Second

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the child: %v\n%s", err, out)
	}

	return false
}

// An allocation the C half of the bridge cannot make stops the module, and
// nothing is written at address 0, where a header written through malloc's
// NULL would land. A node's name is a string whose header the C half
// allocates; the module has room for the slot of the result, which the Go
// half allocates first, and for nothing after it.
func TestAnAllocationTheBridgeCannotMakeStopsTheModule(t *testing.T) {
	if !inAFullChild(t) {
		return
	}

	ctx := t.Context()

	graph, err := graphviz.ParseBytes([]byte(`digraph { a }`))
	if err != nil {
		t.Fatal(err)
	}

	node, err := graph.NodeByName("a")
	if err != nil || node == nil {
		t.Fatalf("node a: %v", err)
	}

	spares, err := wasm.Fill(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}

	if err = wasm.Free(ctx, spares[0]); err != nil {
		t.Fatal(err)
	}

	before := wasm.NullPage()

	name, err := node.Name()
	if !errors.Is(err, gvc.ErrTrapped) || !strings.Contains(err.Error(), "unreachable") {
		t.Errorf("the name of a node in a full module is %q, %v; want ErrTrapped on an unreachable", name, err)
	}

	if after := wasm.NullPage(); !bytes.Equal(before, after) {
		t.Errorf("address 0 held % x and holds % x", before, after)
	}
}

// exitInAFullModule fills the module and makes Graphviz allocate in it: a
// node takes more than the spare blocks leave, and Graphviz exits on the
// allocation it cannot make. The spare blocks are freed one at a time until
// the Go half has room for what it copies in.
func exitInAFullModule(ctx context.Context, graph *graphviz.Graph) error {
	spares, err := wasm.Fill(ctx, 16)
	if err != nil {
		return err
	}

	for _, spare := range spares {
		if err = wasm.Free(ctx, spare); err != nil {
			return err
		}

		if _, err = graph.CreateNodeByName("x"); !errors.Is(err, graphviz.ErrOutOfMemory) {
			return err
		}
	}

	return err
}

// isExit reports whether err is the trap of a module that Graphviz ended
// with exit(1), as it does on an allocation of its own that fails.
func isExit(err error) bool {
	var exit *sys.ExitError

	return errors.Is(err, gvc.ErrTrapped) && errors.As(err, &exit) && exit.ExitCode() == 1
}

// A module that exits keeps its memory, which the Go half reads after it as
// before it. A module that is closed has none: wazero's own exit closes the
// module, the memory is unmapped then, and the read ended the process.
func TestAModuleThatExitsKeepsItsMemory(t *testing.T) {
	if !inAFullChild(t) {
		return
	}

	ctx := t.Context()

	graph, err := graphviz.ParseBytes([]byte(`digraph { a }`))
	if err != nil {
		t.Fatal(err)
	}

	exit := exitInAFullModule(ctx, graph)
	if !isExit(exit) {
		t.Fatalf("a node made in a full module: %v, want ErrTrapped on an exit", exit)
	}

	if err := wasm.ReadWord(ctx, 0); err != nil {
		t.Errorf("a read of the memory after the exit: %v", err)
	}

	if _, err := graph.NodeNum(); !errors.Is(err, gvc.ErrTrapped) {
		t.Errorf("a call after the exit: %v, want ErrTrapped", err)
	}
}

// exitingEngine is a render engine whose BeginPage makes a call the module
// exits in.
type exitingEngine struct {
	*gvc.DefaultRenderEngine

	side *graphviz.Graph
	exit error
}

func (e *exitingEngine) BeginPage(ctx context.Context, _ *gvc.Job) error {
	e.exit = exitInAFullModule(ctx, e.side)

	return nil
}

// A module that exits in a call a callback made has its memory until the
// call the callback was made in ends: Graphviz's frames of that call go on
// after the callback returns. On memory that was unmapped at the exit they
// ended the process; the render returns the exit.
func TestAnExitInACallACallbackMadeLeavesTheMemory(t *testing.T) {
	if !inAFullChild(t) {
		return
	}

	ctx := t.Context()

	side, err := graphviz.ParseBytes([]byte(`digraph { s }`))
	if err != nil {
		t.Fatal(err)
	}

	engine := &exitingEngine{DefaultRenderEngine: new(gvc.DefaultRenderEngine), side: side}

	render, err := gvc.NewRenderPlugin(ctx, "exiting", engine)
	if err != nil {
		t.Fatal(err)
	}

	device, err := gvc.NewDevicePlugin(ctx, "exiting:exiting")
	if err != nil {
		t.Fatal(err)
	}

	g, err := graphviz.NewWithPlugins(ctx, render, device)
	if err != nil {
		t.Fatal(err)
	}

	graph, err := graphviz.ParseBytes([]byte(`digraph { a -> b }`))
	if err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer

	err = g.Render(ctx, graph, "exiting", &out)

	if !isExit(engine.exit) {
		t.Fatalf("the call the callback made: %v, want ErrTrapped on an exit", engine.exit)
	}

	if !isExit(err) {
		t.Errorf("the render the module exited under: %v, want the exit", err)
	}
}
