package graphviz_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/forkcloser/go-graphviz"
	"github.com/forkcloser/go-graphviz/gvc"
)

// recoloringEngine is a render engine whose ResolveColor replaces every
// color Graphviz resolved, in the form the plugin asked for, and that keeps
// the pen color it is then given to draw each ellipse with.
type recoloringEngine struct {
	*graphviz.DefaultRenderEngine

	set      func(*graphviz.Color)
	read     func(*graphviz.Color) any
	resolved []any
	drawn    []any
}

func (e *recoloringEngine) ResolveColor(_ context.Context, _ *graphviz.Job, color *graphviz.Color) error {
	e.resolved = append(e.resolved, e.read(color))
	e.set(color)

	return nil
}

func (e *recoloringEngine) Ellipse(_ context.Context, job *graphviz.Job, _ []*graphviz.PointFloat, _ bool) error {
	e.drawn = append(e.drawn, e.read(job.Object().PenColor())) //nolint:contextcheck // getters take no context

	return nil
}

// A render engine's ResolveColor sets the color it is given, in each of the
// four forms a plugin can ask for, and the drawing methods read what it set.
// A Color had getters for the four and a setter for none.
func TestResolveColorSetsTheColorDrawnWith(t *testing.T) {
	ctx := t.Context()

	for _, form := range []struct {
		name      string
		colorType graphviz.ColorType
		red       any
		want      any
		set       func(*graphviz.Color)
		read      func(*graphviz.Color) any
	}{
		{
			name:      "RGBADouble",
			colorType: gvc.RGBADouble,
			red:       [4]float64{1, 0, 0, 1},
			want:      [4]float64{0.25, 0.5, 0.75, 1},
			set:       func(c *graphviz.Color) { c.SetRGBADouble([4]float64{0.25, 0.5, 0.75, 1}) },
			read:      func(c *graphviz.Color) any { return c.RGBADouble() },
		},
		{
			name:      "RGBAByte",
			colorType: gvc.RGBAByte,
			red:       [4]uint{255, 0, 0, 255},
			want:      [4]uint{7, 2, 250, 9},
			set:       func(c *graphviz.Color) { c.SetRGBAUint([4]uint{7, 2, 250, 9}) },
			read:      func(c *graphviz.Color) any { return c.RGBAUint() },
		},
		{
			name:      "RGBAWord",
			colorType: gvc.RGBAWord,
			red:       [4]int{65535, 0, 0, 65535},
			want:      [4]int{7, 2, 65535, 9},
			set:       func(c *graphviz.Color) { c.SetRGBAInt([4]int{7, 2, 65535, 9}) },
			read:      func(c *graphviz.Color) any { return c.RGBAInt() },
		},
		{
			name:      "HSVADouble",
			colorType: gvc.HSVADouble,
			red:       [4]float64{0, 1, 1, 1},
			want:      [4]float64{0.125, 0.5, 0.0625, 1},
			set:       func(c *graphviz.Color) { c.SetHSVA([4]float64{0.125, 0.5, 0.0625, 1}) },
			read:      func(c *graphviz.Color) any { return c.HSVA() },
		},
	} {
		t.Run(form.name, func(t *testing.T) {
			engine := &recoloringEngine{
				DefaultRenderEngine: new(graphviz.DefaultRenderEngine),
				set:                 form.set,
				read:                form.read,
			}

			format := "recolor" + form.name

			render, err := graphviz.NewRenderPlugin(ctx, format, engine, graphviz.WithRenderColorType(form.colorType))
			if err != nil {
				t.Fatal(err)
			}

			device, err := graphviz.NewDevicePlugin(ctx, format+":"+format)
			if err != nil {
				t.Fatal(err)
			}

			gv, err := graphviz.NewWithPlugins(ctx, render, device)
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { closeOrError(t, gv.Close) })

			graph, err := graphviz.ParseBytes([]byte(`digraph { a [color=red] }`))
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { closeOrError(t, graph.Close) })

			var out bytes.Buffer
			if err := gv.Render(ctx, graph, graphviz.Format(format), &out); err != nil {
				t.Fatal(err)
			}

			// What Graphviz resolved red to, in the plugin's form: the getter
			// reads the form the setter writes.
			sawRed := false

			for _, resolved := range engine.resolved {
				sawRed = sawRed || resolved == form.red
			}

			if !sawRed {
				t.Errorf("ResolveColor was not given red as %v: it was given %v", form.red, engine.resolved)
			}

			if len(engine.drawn) != 1 || engine.drawn[0] != form.want {
				t.Errorf("the ellipse is drawn with %v, want the one color ResolveColor set, %v",
					engine.drawn, form.want)
			}
		})
	}
}
