package graphviz_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"math"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/forkcloser/go-graphviz"
)

// goRegularAs has Go Regular answer for the font named face until the test
// ends, and returns the font.
func goRegularAs(t *testing.T, face string) *opentype.Font {
	t.Helper()

	parsed, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}

	graphviz.SetFontLoader(func(_ context.Context, textFont *graphviz.TextFont) (*opentype.Font, error) {
		if textFont.Name() == face { //nolint:contextcheck // a TextFont's getters read memory and take no context
			return parsed, nil
		}

		return nil, nil //nolint:nilnil // no font asks for the usual resolution
	})
	t.Cleanup(func() { graphviz.SetFontLoader(nil) })

	return parsed
}

// ems is how far text moves the pen in parsed, in ems: the advances the
// font gives its glyphs, which a size multiplies, a character it lacks
// having the advance of the glyph the font shows for one.
func ems(t *testing.T, parsed *sfnt.Font, text string) float64 {
	t.Helper()

	var buf sfnt.Buffer

	// At as many pixels to the em as the em has units, an advance is the
	// font's own number.
	em := fixed.I(int(parsed.UnitsPerEm()))
	units := 0

	for _, char := range text {
		index, err := parsed.GlyphIndex(&buf, char)
		if err != nil {
			t.Fatal(err)
		}

		advance, err := parsed.GlyphAdvance(&buf, index, em, 0)
		if err != nil {
			t.Fatal(err)
		}

		units += advance.Round()
	}

	return float64(units) / float64(parsed.UnitsPerEm())
}

// A label's width is its font's advances times its size, at every size.
// The advances were scaled in 32 bits, and the width of a glyph came back
// short by a multiple of 32,768 points from a size its advance times the
// size, in 64ths of a point, no longer fits: "ac" in Go Regular was measured
// -25,457.83 points wide at 99,999 points, its node laid out at the least
// width a node has, and 3,788.17 at 500,000. A million points is the
// largest size the library reads.
func TestALabelIsAsWideAsItsFontAtEverySize(t *testing.T) {
	const (
		face  = "Sized Face"
		label = "ac"
	)

	wide := ems(t, goRegularAs(t, face), label)

	for _, size := range []float64{14, 999, 9999, 99999, 300000, 500000, 900000, 1000000} {
		got := nodeWidth(t, fmt.Sprintf(
			`digraph { node [shape=box margin=0 width=0 height=0]; a [label=%q fontname=%q fontsize="%g"] }`,
			label, face, size,
		))

		// A glyph's advance is rounded to a 64th of a point, and the
		// drawing is written to a hundredth.
		if want := wide * size; math.Abs(got-want) > 0.05+want*1e-6 {
			t.Errorf("at %g points the label is laid out %.2f points wide, want %.2f", size, got, want)
		}
	}
}

// sides is where the ink of char starts and ends in parsed, in ems from
// the glyph's origin.
func sides(t *testing.T, parsed *sfnt.Font, char rune) (left, right float64) {
	t.Helper()

	var buf sfnt.Buffer

	index, err := parsed.GlyphIndex(&buf, char)
	if err != nil || index == 0 {
		t.Fatalf("no glyph for %q: %v", char, err)
	}

	segments, err := parsed.LoadGlyph(&buf, index, fixed.I(int(parsed.UnitsPerEm())), nil)
	if err != nil {
		t.Fatal(err)
	}

	bounds, units := segments.Bounds(), float64(parsed.UnitsPerEm())

	return float64(bounds.Min.X.Round()) / units, float64(bounds.Max.X.Round()) / units
}

// A label with a character its font lacks is laid out as wide as it is
// drawn. The font's glyph for a character it lacks has an advance, which
// moves the pen when the label is drawn: the label is measured with it, a
// space no fallback font is asked for included, or what follows the
// character is drawn past the label's box.
func TestALabelWithACharacterItsFontLacksIsAsWideAsItIsDrawn(t *testing.T) {
	const (
		face          = "Sized Face"
		lacked        = '\u3000'
		size          = 100.0
		dpi           = 96.0
		pointsPerInch = 72.0
	)

	parsed := goRegularAs(t, face)

	var buf sfnt.Buffer

	if index, err := parsed.GlyphIndex(&buf, lacked); err != nil || index != 0 {
		t.Fatalf("the font has %U (glyph %d, %v)", lacked, index, err)
	}

	// The label is written as it is: DOT reads no escape for a character.
	label := "a" + string(lacked) + "b"
	dot := func(shape string) string {
		return `digraph { node [shape=` + shape + ` margin=0 width=0 height=0]; a [label="` + label +
			`" fontname="` + face + `" fontsize=100] }`
	}

	if got, want := nodeWidth(t, dot("box")), ems(t, parsed, label)*size; math.Abs(got-want) > 0.05 {
		t.Errorf("the label is laid out %.2f points wide, want %.2f", got, want)
	}

	g, err := graphviz.New(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	graph, err := graphviz.ParseBytes([]byte(dot("plaintext")))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, graph.Close) })

	img, err := g.RenderImage(t.Context(), graph)
	if err != nil || img == nil {
		t.Fatalf("RenderImage returned %v and %v", img, err)
	}

	// The ink runs from the a's left side to the b's right side, which is
	// the a's advance and the lacked character's from the a's origin.
	left, _ := sides(t, parsed, 'a')
	_, right := sides(t, parsed, 'b')
	want := (ems(t, parsed, "a"+string(lacked)) + right - left) * size * dpi / pointsPerInch

	if got := float64(inkWidth(img)); math.Abs(got-want) > 2 {
		t.Errorf("the label's ink is %.0f pixels wide, want %.1f", got, want)
	}
}

// bar is the vertical bar of parsed, in ems from its origin: its advance,
// and its left and right sides. The glyph is a rectangle, so a row through
// it is ink from the one side to the other.
func bar(t *testing.T, parsed *sfnt.Font) (advance, left, right float64) {
	t.Helper()

	var buf sfnt.Buffer

	em := fixed.I(int(parsed.UnitsPerEm()))

	index, err := parsed.GlyphIndex(&buf, '|')
	if err != nil || index == 0 {
		t.Fatalf("no vertical bar: %v", err)
	}

	moved, err := parsed.GlyphAdvance(&buf, index, em, 0)
	if err != nil {
		t.Fatal(err)
	}

	segments, err := parsed.LoadGlyph(&buf, index, em, nil)
	if err != nil {
		t.Fatal(err)
	}

	bounds := segments.Bounds()

	for _, segment := range segments {
		if segment.Op != sfnt.SegmentOpMoveTo && segment.Op != sfnt.SegmentOpLineTo {
			t.Fatal("the vertical bar has a curve")
		}

		if at := segment.Args[0]; (at.X != bounds.Min.X && at.X != bounds.Max.X) ||
			(at.Y != bounds.Min.Y && at.Y != bounds.Max.Y) {
			t.Fatalf("the vertical bar has a point at %v, inside its bounds", at)
		}
	}

	units := float64(parsed.UnitsPerEm())

	return float64(moved.Round()) / units, float64(bounds.Min.X.Round()) / units, float64(bounds.Max.X.Round()) / units
}

// inkedColumns is the columns of img's middle row that are darker than the
// page: how many, and the first and the last.
func inkedColumns(img image.Image) (count, first, last int) {
	bounds := img.Bounds()
	row := (bounds.Min.Y + bounds.Max.Y) / 2
	first, last = bounds.Max.X, bounds.Min.X-1

	for x := bounds.Min.X; x < bounds.Max.X; x++ {
		if r, g, b, _ := img.At(x, row).RGBA(); r+g+b < 3*0x8000 {
			count++
			first, last = min(first, x), max(last, x)
		}
	}

	return count, first, last
}

// A glyph is drawn where its font puts it at every size: a vertical bar
// seventy inches tall and more, seen through a viewport of 200 points at
// its middle, off its left side and across each side, is ink from the one
// side to the other and nothing else. Its outline was scaled in 32 bits
// too: at 99,999 points the page at the bar's middle was blank.
func TestAGlyphIsDrawnWhereItIsAtEverySize(t *testing.T) {
	const (
		face = "Sized Face"
		view = 200.0 // points
	)

	advance, left, right := bar(t, goRegularAs(t, face))

	ctx := t.Context()

	g, err := graphviz.New(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	g.SetLayout(graphviz.NEATO)

	// page is the viewport centred at points right of the label's middle.
	page := func(size, at float64) image.Image {
		graph, err := graphviz.ParseBytes(fmt.Appendf(nil, `graph {
			inputscale=72; viewport="%g,%g,1,'c'"
			a [shape=plaintext label="|" fontname=%q fontsize="%g" pos="0,0!"]
			c [shape=point style=invis pos="%.4f,0!"] }`, view, view, face, size, at))
		if err != nil {
			t.Fatal(err)
		}

		defer closeOrError(t, graph.Close)

		drawn, err := g.RenderImage(ctx, graph)
		if err != nil {
			t.Fatal(err)
		}

		return drawn
	}

	// At 5,000 points the bar is wider than the viewport, and 32 bits hold
	// its outline.
	for _, size := range []float64{5000, 99999, 1000000} {
		// The bar's sides, in points from the middle of the label, which is
		// as wide as the bar's advance.
		leftSide, rightSide := (left-advance/2)*size, (right-advance/2)*size
		if rightSide-leftSide < 1.5*view {
			t.Fatalf("at %g points the bar is %.0f points wide, not past the viewport", size, rightSide-leftSide)
		}

		width := page(size, 0).Bounds().Dx()
		middle := float64(width) / 2

		if count, _, _ := inkedColumns(page(size, (leftSide+rightSide)/2)); count != width {
			t.Errorf("at %g points, %d of the %d columns at the bar's middle are ink", size, count, width)
		}

		if count, _, _ := inkedColumns(page(size, leftSide-2*view)); count != 0 {
			t.Errorf("at %g points, %d columns left of the bar are ink", size, count)
		}

		if count, first, last := inkedColumns(page(size, leftSide)); math.Abs(float64(first)-middle) > 2 ||
			last != width-1 || count != last-first+1 {
			t.Errorf("at %g points, across the bar's left side columns %d to %d are ink (%d of them), want %.0f to %d",
				size, first, last, count, middle, width-1)
		}

		if count, first, last := inkedColumns(page(size, rightSide)); math.Abs(float64(last)-middle) > 2 ||
			first != 0 || count != last-first+1 {
			t.Errorf("at %g points, across the bar's right side columns %d to %d are ink (%d of them), want 0 to %.0f",
				size, first, last, count, middle)
		}
	}
}

// A font whose em has more units than OpenType allows is refused, by the
// layout that measures text in it: a number of such a font times its em is
// past the 32 bits the font is read in.
func TestAFontWithAnEmPastOpenTypesIsRefused(t *testing.T) {
	const (
		face = "Wide Em Face"
		// Where a font's table directory starts, the size of a record of
		// it, and where the head table keeps the units per em.
		directory, record, unitsPerEm = 12, 16, 18
	)

	ttf := bytes.Clone(goregular.TTF)
	patched := false

	for i := range int(binary.BigEndian.Uint16(ttf[4:])) {
		entry := ttf[directory+record*i:]
		if string(entry[:4]) == "head" {
			binary.BigEndian.PutUint16(ttf[int(binary.BigEndian.Uint32(entry[8:]))+unitsPerEm:], 40000)

			patched = true
		}
	}

	if !patched {
		t.Fatal("no head table")
	}

	parsed, err := opentype.Parse(ttf)
	if err != nil {
		t.Fatal(err)
	}

	graphviz.SetFontLoader(func(_ context.Context, textFont *graphviz.TextFont) (*opentype.Font, error) {
		if textFont.Name() == face { //nolint:contextcheck // a TextFont's getters read memory and take no context
			return parsed, nil
		}

		return nil, nil //nolint:nilnil // no font asks for the usual resolution
	})
	t.Cleanup(func() { graphviz.SetFontLoader(nil) })

	g, err := graphviz.New(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { closeOrError(t, g.Close) })

	render := func(text string) (int, error) {
		graph, parseErr := graphviz.ParseBytes([]byte(text))
		if parseErr != nil {
			t.Fatal(parseErr)
		}

		defer closeOrError(t, graph.Close)

		var out bytes.Buffer

		renderErr := g.Render(t.Context(), graph, graphviz.SVG, &out)

		return out.Len(), renderErr
	}

	written, err := render(`digraph { a [label="ac" fontname="` + face + `"] }`)
	if !errors.Is(err, graphviz.ErrFontUnits) || written != 0 {
		t.Errorf("a label in the font: %d bytes and %v, want none and graphviz.ErrFontUnits", written, err)
	}

	if written, err := render(`digraph { a [label="ac"] }`); err != nil || written == 0 {
		t.Errorf("the next graph: %d bytes and %v, want a drawing", written, err)
	}
}
