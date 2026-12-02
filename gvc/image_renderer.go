package gvc

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // node images: Graphviz recognizes GIF
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"math"
	"sync"

	_ "golang.org/x/image/bmp" // node images: Graphviz recognizes BMP
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	_ "golang.org/x/image/webp" // node images: Graphviz recognizes WebP

	"github.com/forkcloser/go-graphviz/internal/wasm"
)

const (
	// Pen styles, in points, Graphviz's Cairo renderer's: a dashed line is
	// six on, six off, and a dotted one two on, six off.
	dashLength = 6.0
	dotLength  = 2.0
	// half centres a span or an image on its anchor.
	half = 2.0
	// lanczosLobes is the support of the Lanczos kernel in pixels (three
	// lobes), the resampling filter node images have always used here.
	lanczosLobes = 3.0
	// landscape is the rotation, in degrees, of a page laid out with
	// rotate=90 or landscape=true.
	landscape = 90
)

// ErrImageTooLarge is returned by the raster renderer for a node image
// whose pixels, as its file declares them or at the size it is drawn,
// exceed MaxImagePixels.
var ErrImageTooLarge = errors.New("node image too large for the raster renderer")

// MaxImagePixels is how many pixels a node image may have, decoded or
// scaled: 64 megapixels, 256 MB as RGBA. The image file and the size it
// is drawn at both come from the graph.
const MaxImagePixels = 1 << 26

// ErrRotation is returned by the raster renderer for a page turned by an
// angle other than the two Graphviz uses, 0 and 90 degrees.
var ErrRotation = errors.New("page rotation not supported by the raster renderer")

// ErrPageTooLarge is returned by the raster renderer for a page over
// MaxPagePixels, or whose width or height does not fit the drawing
// context's int coordinates.
var ErrPageTooLarge = errors.New("page too large for the raster renderer")

// MaxPagePixels is how many pixels the raster renderer draws a page with:
// 256 megapixels, 16384 by 16384, 1 GiB as RGBA. A page's size comes from
// the graph, its size and dpi attributes included. A landscape page is
// drawn upright and copied turned, so it holds twice that at its end.
const MaxPagePixels = 1 << 28

type ImageRenderer struct {
	*DefaultRenderEngine

	ctx *canvas
	// scaleX and scaleY take a length in points along the canvas's axes to
	// pixels, and lineScale takes a pen width or a dash; BeginPage sets
	// them from the job. rotated says the canvas holds a landscape page
	// drawn upright, which EndPage turns a quarter turn.
	scaleX, scaleY float64
	lineScale      float64
	rotated        bool
	// decoded and drawn hold the node images of the page being drawn: as
	// their files decode, by file name, and at each size a node shows
	// them, by name and size. heldDecoded and heldDrawn are what they
	// take, together within maxImagesKept.
	decoded, drawn         map[string]image.Image
	heldDecoded, heldDrawn int
	// imageOnly skips encoding a page that only its image is wanted for,
	// and last keeps that image; Context.RenderImage sets the first and
	// reads the second while it holds the module, so no other render runs
	// on the renderer in between.
	imageOnly bool
	last      image.Image
}

// BeginPage sets the canvas up the way Graphviz's Cairo renderer sets its
// page: a point p of the graph lands at scale × rotate(-rotation) ×
// ((p.x, -p.y) + (tx, -ty)). Pen widths and dashes are lengths in that
// space too, so they shrink and grow with the page.
//
// The canvas does not turn glyphs, so a landscape page (rotation 90) is drawn upright
// on a canvas with the sides swapped and turned when it is finished: there
// a point lands at (height + sy × (p.x + tx), sx × (-p.y - ty)), and the
// finished page's pixel (X, Y) is the canvas's (height-1-Y, X).
func (r *ImageRenderer) BeginPage(_ context.Context, job *Job) error {
	width, height := job.Width(), job.Height()
	if width > math.MaxInt32 || height > math.MaxInt32 || (width > 0 && height > MaxPagePixels/width) {
		return fmt.Errorf("%w: %d by %d pixels", ErrPageTooLarge, width, height)
	}

	r.decoded, r.drawn = map[string]image.Image{}, map[string]image.Image{}
	r.heldDecoded, r.heldDrawn = 0, 0

	scale, translation := job.Scale(), job.Translation()
	r.lineScale = math.Sqrt(math.Abs(scale.X() * scale.Y()))

	switch rotation := job.Rotation(); rotation {
	case 0:
		r.rotated = false
		r.scaleX, r.scaleY = scale.X(), scale.Y()
		r.ctx = newCanvas(int(width), int(height))
		r.ctx.translate(r.scaleX*translation.X(), -r.scaleY*translation.Y())
	case landscape:
		r.rotated = true
		r.scaleX, r.scaleY = scale.Y(), scale.X()
		r.ctx = newCanvas(int(height), int(width))
		r.ctx.translate(float64(height)+r.scaleX*translation.X(), -r.scaleY*translation.Y())
	default:
		return fmt.Errorf("%w: %d degrees", ErrRotation, rotation)
	}

	return nil
}

func (r *ImageRenderer) EndPage(ctx context.Context, job *Job) error {
	page := r.page()
	r.decoded, r.drawn = nil, nil
	r.heldDecoded, r.heldDrawn = 0, 0

	if r.imageOnly {
		r.last = page

		return nil
	}

	var buf bytes.Buffer

	switch {
	case r.isPNG(job):
		if err := png.Encode(&buf, page); err != nil {
			return fmt.Errorf("encoding the page as PNG: %w", err)
		}
	case r.isJPG(job):
		onWhite(page)

		if err := jpeg.Encode(&buf, page, &jpeg.Options{Quality: jpeg.DefaultQuality}); err != nil {
			return fmt.Errorf("encoding the page as JPEG: %w", err)
		}

		jfif(&buf, resolution(job.DPI()))
	}

	if err := wasm.WriteJobOutput(ctx, job.wasm, buf.Bytes()); err != nil {
		return fmt.Errorf("writing the page: %w", err)
	}

	return nil
}

func (r *ImageRenderer) TextSpan(ctx context.Context, job *Job, pos *PointFloat, span *TextSpan) error {
	col := nrgba(job.Object().PenColor())
	size, dpi := span.Font().Size()*job.Zoom(), resolution(job.DPI())

	primary, err := r.spanFace(ctx, span.Font(), size, dpi)
	if err != nil {
		return err
	}

	// A character the span's font lacks is drawn from a font that has it,
	// so the span is drawn run by run, and justified by the width drawn:
	// Graphviz's own renderers justify by the width their text layout
	// measured, which is the width they draw.
	runs := fonts.fallback().runs(span.Text(), primary, styleOf(span.Font()), size, dpi)
	width := advance(runs)

	penX := r.toX(job, pos.X())

	switch span.Just() {
	case 'r':
		penX -= width
	case 'l':
	default:
		penX -= width / half
	}

	// The baseline goes where Graphviz's own renderers put it: the span's
	// position raised by its centreline offset. yoffset_layout is the
	// ascent of a text-layout plugin's logical rectangle; Graphviz 16's
	// size estimate sets it to the font size (12 left it 0), and adding it
	// lifted every line by one font size, the first out of its box.
	y := r.toY(job, pos.Y()+span.YOffsetCenterLine())

	for _, run := range runs {
		r.ctx.drawString(run.face, run.text, penX, -y, col)
		penX += advance([]textRun{run})
	}

	return nil
}

func (r *ImageRenderer) Ellipse(_ context.Context, job *Job, points []*PointFloat, filled bool) error {
	radiusX := r.toX(job, points[1].X()-points[0].X())
	radiusY := r.toY(job, points[1].Y()-points[0].Y())
	r.ctx.ellipse(r.toX(job, points[0].X()), r.toY(job, -points[0].Y()), radiusX, radiusY)
	r.paint(job, filled)

	return nil
}

func (r *ImageRenderer) Polygon(_ context.Context, job *Job, points []*PointFloat, filled bool) error {
	r.ctx.moveTo(r.toX(job, points[0].X()), r.toY(job, -points[0].Y()))

	for i := 1; i < len(points); i++ {
		r.ctx.lineTo(r.toX(job, points[i].X()), r.toY(job, -points[i].Y()))
	}

	r.ctx.closePath()
	r.paint(job, filled)

	return nil
}

func (r *ImageRenderer) Polyline(_ context.Context, job *Job, points []*PointFloat) error {
	r.ctx.moveTo(r.toX(job, points[0].X()), r.toY(job, -points[0].Y()))

	for i := 1; i < len(points); i++ {
		r.ctx.lineTo(r.toX(job, points[i].X()), r.toY(job, -points[i].Y()))
	}

	r.paint(job, false)

	return nil
}

func (r *ImageRenderer) BezierCurve(_ context.Context, job *Job, points []*PointFloat, filled bool) error {
	r.ctx.moveTo(r.toX(job, points[0].X()), r.toY(job, -points[0].Y()))

	for i := 1; i < len(points); i += 3 {
		r.ctx.cubicTo(
			r.toX(job, points[i].X()),
			r.toY(job, -points[i].Y()),
			r.toX(job, points[i+1].X()),
			r.toY(job, -points[i+1].Y()),
			r.toX(job, points[i+2].X()),
			r.toY(job, -points[i+2].Y()),
		)
	}

	r.paint(job, filled)

	return nil
}

// LoadImage draws a node's image into the box Graphviz computed for it,
// which already applies imagescale and imagepos: stretched to the box under
// the page's transform, as Graphviz's Cairo image loader draws it.
func (r *ImageRenderer) LoadImage(ctx context.Context, job *Job, shape *UserShape, box *BoxFloat, _ bool) error {
	left, top := r.toX(job, box.LL().X()), r.toY(job, -box.UR().Y())
	width := int(math.Round(r.toX(job, box.UR().X()-box.LL().X())))
	height := int(math.Round(r.toY(job, box.UR().Y()-box.LL().Y())))

	if width <= 0 || height <= 0 {
		return nil
	}

	if !withinImageBudget(width, height) {
		return fmt.Errorf("%w: %s drawn at %d by %d pixels", ErrImageTooLarge, shape.Name(), width, height)
	}

	// The file the layout sized: the name, or where the graph's imagepath
	// has it. Asked of Graphviz here, inside the render of that graph: the
	// imagepath it reads is the one of the graph laid out last.
	file, err := wasm.ImageFile(ctx, shape.Name())
	if err != nil {
		return err
	}

	if file == "" {
		return fmt.Errorf("opening image %s: %w", shape.Name(), fs.ErrNotExist)
	}

	img, err := r.nodeImage(file, width, height)
	if err != nil {
		return err
	}

	r.ctx.drawImage(img, left, top)

	return nil
}

// maxImagesKept is how many bytes of node images a page keeps between the
// nodes that show them: what one image of MaxImagePixels takes as RGBA. A
// graph names as many images as it likes, and kept without a bound they are
// all in memory at once.
const maxImagesKept = 4 * MaxImagePixels

// nodeImage is the image file name at width by height pixels, decoded and
// scaled once per page however many nodes show it, as long as the page
// keeps it.
func (r *ImageRenderer) nodeImage(name string, width, height int) (image.Image, error) {
	key := fmt.Sprintf("%s|%dx%d", name, width, height)
	if scaled, ok := r.drawn[key]; ok {
		return scaled, nil
	}

	decoded, ok := r.decoded[name]
	if !ok {
		var err error

		decoded, err = decodeImage(name)
		if err != nil {
			return nil, err
		}

		r.makeRoom(imageBytes(decoded))
		r.decoded[name] = decoded
		r.heldDecoded += imageBytes(decoded)
	}

	if bounds := decoded.Bounds(); bounds.Dx() == width && bounds.Dy() == height {
		return decoded, nil
	}

	scaled := resizeLanczos(decoded, width, height)

	r.makeRoom(imageBytes(scaled))
	r.drawn[key] = scaled
	r.heldDrawn += imageBytes(scaled)

	return scaled, nil
}

// makeRoom lets go of images until size more bytes fit within
// maxImagesKept. The decoded ones go first: what a node shows is the copy
// at its size, which is small and found before anything is decoded, so a
// few large images shown by many nodes are decoded once each. The copies go
// when they alone leave no room; an image over the bound is kept alone, and
// one that went is decoded again by the next node that shows it.
func (r *ImageRenderer) makeRoom(size int) {
	if r.heldDecoded+r.heldDrawn+size > maxImagesKept {
		clear(r.decoded)

		r.heldDecoded = 0
	}

	if r.heldDrawn+size > maxImagesKept {
		clear(r.drawn)

		r.heldDrawn = 0
	}
}

// imageBytes is what img is counted for among the images kept: four bytes
// a pixel, eight when it holds sixteen bits a channel. An image with fewer
// channels takes less than it is counted for.
func imageBytes(img image.Image) int {
	pixel := 4

	switch img.(type) {
	case *image.RGBA64, *image.NRGBA64:
		pixel = 8
	}

	return pixel * img.Bounds().Dx() * img.Bounds().Dy()
}

// decodeImage reads and decodes an image file through the file system
// Graphviz sees, once its header has shown it within MaxImagePixels: a
// small file can declare dimensions whose decoding would take gigabytes.
func decodeImage(name string) (image.Image, error) {
	data, err := readImageFile(name)
	if err != nil {
		return nil, err
	}

	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decoding image %s: %w", name, err)
	}

	if !withinImageBudget(config.Width, config.Height) {
		return nil, fmt.Errorf("%w: %s is %d by %d pixels", ErrImageTooLarge, name, config.Width, config.Height)
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decoding image %s: %w", name, err)
	}

	return img, nil
}

// maxImageFileBytes is the most an image file within MaxImagePixels takes:
// four bytes a pixel, an uncompressed 32-bit BMP, and room for headers.
const maxImageFileBytes = 4*MaxImagePixels + 1<<20

// readImageFile reads an image file through the file system Graphviz sees,
// no further than maxImageFileBytes: a larger file holds no image the
// renderer would draw.
func readImageFile(name string) ([]byte, error) {
	file, err := wasm.FileSystem().Open(name)
	if err != nil {
		return nil, fmt.Errorf("opening image %s: %w", name, err)
	}

	defer func() { _ = file.Close() }()

	data, err := readAtMost(file, maxImageFileBytes)
	if err != nil {
		return nil, fmt.Errorf("reading image %s: %w", name, err)
	}

	return data, nil
}

// readAtMost reads r to its end, failing with ErrImageTooLarge, after
// reading one byte more, when it holds more than limit bytes.
func readAtMost(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("reading: %w", err)
	}

	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: over %d bytes", ErrImageTooLarge, limit)
	}

	return data, nil
}

// withinImageBudget reports whether width by height pixels is at most
// MaxImagePixels, without overflowing.
func withinImageBudget(width, height int) bool {
	return width > 0 && height > 0 && width <= MaxImagePixels/height
}

// spanFace is the face a span is drawn with: its font (fontForSpan) at
// size points and dpi dots per inch.
func (*ImageRenderer) spanFace(ctx context.Context, textFont *TextFont, size, dpi float64) (font.Face, error) {
	loaded, err := fontForSpan(ctx, textFont)
	if err != nil {
		return nil, err
	}

	return loaded.face(size, dpi)
}

// resolution is the job's horizontal resolution, or the device default
// when Graphviz left it unset: a face built without one has x/image's
// scale size × DPI ÷ 72 of zero, and draws nothing.
func resolution(dpi *PointFloat) float64 {
	if dpi.X() <= 0 {
		return defaultDeviceDPI
	}

	return dpi.X()
}

// jfif puts the JFIF segment Graphviz's own renderers write after the JPEG's
// start-of-image marker, which Go's encoder leaves out: version 1.01 and the
// density in dots per inch, the job's. Native Graphviz through cairo writes
// units 0 and 72 by 72 whatever the job's resolution; ours says what the
// pixels are, a decision, not a defect.
func jfif(buf *bytes.Buffer, dpi float64) {
	encoded := buf.Bytes()
	if len(encoded) < 2 || encoded[0] != 0xFF || encoded[1] != 0xD8 {
		return
	}

	density := uint16(math.Round(min(max(dpi, 1), math.MaxUint16)))
	app0 := []byte{0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0x01, 0x01, 0, 0, 0, 0, 0x00, 0x00}
	binary.BigEndian.PutUint16(app0[12:], density)
	binary.BigEndian.PutUint16(app0[14:], density)

	out := make([]byte, 0, len(encoded)+len(app0))
	out = append(out, encoded[:2]...)
	out = append(out, app0...)
	out = append(out, encoded[2:]...)

	buf.Reset()
	buf.Write(out)
}

// onWhite lays the page over white, as Graphviz's JPEG renderers do: JPEG
// has no transparency, and its encoder takes the colours as they are, which
// for what the drawing left transparent is black.
func onWhite(page *image.RGBA) {
	const opaque = 0xff

	bounds := page.Bounds()

	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		row := page.Pix[page.PixOffset(bounds.Min.X, y):page.PixOffset(bounds.Max.X, y)]

		for i := 0; i < len(row); i += 4 {
			// The colours are multiplied by alpha already: over white, each
			// gains what alpha leaves of it.
			under := opaque - row[i+3]
			row[i], row[i+1], row[i+2], row[i+3] = row[i]+under, row[i+1]+under, row[i+2]+under, opaque
		}
	}
}

// page is the finished page: the canvas, turned back for a landscape page.
func (r *ImageRenderer) page() *image.RGBA {
	canvas := r.ctx.img
	if !r.rotated {
		return canvas
	}

	bounds := canvas.Bounds()
	width, height := bounds.Dy(), bounds.Dx()
	turned := image.NewRGBA(image.Rect(0, 0, width, height))

	for y := range height {
		for x := range width {
			from := canvas.PixOffset(bounds.Min.X+height-1-y, bounds.Min.Y+x)
			to := turned.PixOffset(x, y)
			copy(turned.Pix[to:to+4], canvas.Pix[from:from+4])
		}
	}

	return turned
}

// paint finishes the current path the way Graphviz's renderers do: the fill
// colour inside when the shape is filled, then the pen along the edge in
// the pen colour, width and style, unless the pen is none. Both colours
// carry their alpha.
func (r *ImageRenderer) paint(job *Job, filled bool) {
	object := job.Object()

	defer r.ctx.clearPath()

	if filled {
		r.ctx.fill(nrgba(object.FillColor()))
	}

	if object.Pen() == PenNone {
		return
	}

	r.ctx.stroke(nrgba(object.PenColor()), object.PenWidth()*r.lineScale, r.dashes(object))
}

// toX and toY take a length in points along the canvas's axes to pixels.
func (r *ImageRenderer) toX(_ *Job, x float64) float64 {
	return r.scaleX * x
}

func (r *ImageRenderer) toY(_ *Job, y float64) float64 {
	return r.scaleY * y
}

// nrgba is a Graphviz colour from its 8-bit channels, alpha included.
func nrgba(c *Color) color.NRGBA {
	rgba := c.RGBAUint()

	return color.NRGBA{R: channel(rgba[0]), G: channel(rgba[1]), B: channel(rgba[2]), A: channel(rgba[3])}
}

// channel is an 8-bit colour channel, which Graphviz hands over widened.
func channel(v uint) uint8 {
	if v > math.MaxUint8 {
		return math.MaxUint8
	}

	return uint8(v)
}

func (*ImageRenderer) isPNG(job *Job) bool {
	return job.OutputLangName() == pngFormat
}

func (*ImageRenderer) isJPG(job *Job) bool {
	return job.OutputLangName() == "jpg"
}

// dashes is the dash pattern of the object's pen, in pixels: none for a
// solid pen.
func (r *ImageRenderer) dashes(object *ObjectState) []float64 {
	switch object.Pen() {
	case PenDashed:
		return []float64{dashLength * r.lineScale}
	case PenDotted:
		return []float64{dotLength * r.lineScale, dashLength * r.lineScale}
	case PenSolid, PenNone:
	}

	return nil
}

// FontLoader supplies the font a text is set in: the parsed font for
// textFont (its name, PostScript alias and flags), or nil to resolve it from
// the installed and embedded fonts. The same font measures the text while
// Graphviz lays the graph out and draws it when the graph is rendered, sized
// for each, so a node's box fits its label as drawn. It is called inside
// those calls, on their goroutine, and may be called often for one font. A
// loader should return the same *opentype.Font for the same font: the faces
// made from it are kept by that pointer, a few at a time, so a font parsed
// afresh on every call is sized afresh too.
type FontLoader func(ctx context.Context, textFont *TextFont) (*opentype.Font, error)

var (
	fontLoaderMu sync.RWMutex
	fontLoader   FontLoader
)

// SetFontLoader sets the font loader for every instance; nil removes it.
func SetFontLoader(loader FontLoader) {
	fontLoaderMu.Lock()
	defer fontLoaderMu.Unlock()

	fontLoader = loader
}
