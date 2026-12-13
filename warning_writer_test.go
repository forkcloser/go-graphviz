package graphviz_test

import (
	"strings"
	"testing"
	"time"

	"github.com/forkcloser/go-graphviz"
)

// reparsing is a warning writer that parses two texts each time it is
// written to, one a graph and one not, and keeps what it was written.
type reparsing struct {
	written strings.Builder
	good    []error
	bad     []error
}

func (w *reparsing) Write(p []byte) (int, error) {
	w.written.Write(p)

	graph, err := graphviz.ParseBytes([]byte(`digraph { x -> y }`))
	if err == nil {
		err = graph.Close()
	}

	w.good = append(w.good, err)

	_, err = graphviz.ParseBytes([]byte(`digraph { a -> }`))
	w.bad = append(w.bad, err)

	return len(p), nil
}

// The writer of Graphviz's warnings may use the API, parses among it: it
// is called with nothing of the message stream held, where a parse from
// inside it waited for good. What its parses report is theirs: the warning
// is written whole, and the call that warned returns what it returns alone.
func TestTheWarningWriterParses(t *testing.T) {
	writer := &reparsing{}

	graphviz.SetWarningWriter(writer)

	type parsed struct {
		graph *graphviz.Graph
		err   error
	}

	done := make(chan parsed, 1)

	go func() {
		// The scanner warns of "2a", which it splits in two.
		graph, err := graphviz.ParseBytes([]byte(`digraph { a -> 2a }`))
		done <- parsed{graph, err}
	}()

	var outer parsed

	select {
	case outer = <-done:
	case <-time.After(30 * time.Second):
		// The writer is left as it is: naming another waits for the same
		// lock.
		t.Fatal("the parse did not return: the writer's own parse waits for the message in progress")
	}

	graphviz.SetWarningWriter(nil)

	if outer.err != nil || outer.graph == nil {
		t.Fatalf("the parse that warned returned %v, want its graph and no error", outer.err)
	}

	t.Cleanup(func() { closeOrError(t, outer.graph.Close) })

	if len(writer.good) == 0 {
		t.Fatal("Graphviz did not warn: the test saw nothing")
	}

	for _, err := range writer.good {
		if err != nil {
			t.Errorf("a graph parsed from inside the writer returned %v", err)
		}
	}

	for _, err := range writer.bad {
		if err == nil || !strings.Contains(err.Error(), "syntax error") || strings.Contains(err.Error(), "2a") {
			t.Errorf("a text that is no graph, parsed from inside the writer, returned %v,"+
				" want its own syntax error and that alone", err)
		}
	}

	written := writer.written.String()
	if !strings.HasPrefix(written, "Warning: ") || !strings.Contains(written, "2a") ||
		strings.Contains(written, "syntax error") {
		t.Errorf("the warning is written as %q, want the scanner's warning of 2a and nothing of the writer's parses",
			written)
	}

	if nodes, err := outer.graph.NodeNum(); err != nil || nodes < 2 {
		t.Errorf("the graph parsed has %d nodes (%v)", nodes, err)
	}

	// Nothing of the writer's parses is left for the next call to read.
	if graph, err := graphviz.ParseBytes([]byte(`digraph { p -> q }`)); err != nil {
		t.Errorf("a parse after it returned %v", err)
	} else {
		closeOrError(t, graph.Close)
	}
}
