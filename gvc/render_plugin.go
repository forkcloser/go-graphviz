package gvc

import (
	"context"

	"github.com/forkcloser/go-graphviz/cgraph"
	"github.com/forkcloser/go-graphviz/internal/wasm"
)

type RenderPlugin struct {
	plugin *wasm.PluginAPI
	typ    string // the format the plugin renders, as Graphviz names it
	engine RenderEngine
}

func NewRenderPlugin(
	ctx context.Context,
	typ string,
	engine RenderEngine,
	opts ...RenderPluginOption,
) (*RenderPlugin, error) {
	cfg := defaultRenderPluginConfig(typ, engine)
	for _, opt := range opts {
		opt(cfg)
	}

	return buildRenderPlugin(ctx, cfg)
}

func (p *RenderPlugin) RenderEngine() RenderEngine {
	return p.engine
}

func (p *RenderPlugin) raw() *wasm.PluginAPI {
	return p.plugin
}

func (*RenderPlugin) acquire() {}

func (*RenderPlugin) release() {}

// RenderEngine is Graphviz's render plugin interface, one method per
// callback gvrender_engine_t declares; a renderer that needs only some of
// them embeds DefaultRenderEngine.
//
//nolint:interfacebloat // the shape of Graphviz's own interface, not one to split
type RenderEngine interface {
	BeginJob(ctx context.Context, job *Job) error
	EndJob(ctx context.Context, job *Job) error
	BeginGraph(ctx context.Context, job *Job) error
	EndGraph(ctx context.Context, job *Job) error
	BeginLayer(ctx context.Context, job *Job, layerName string, layerNum, numLayers int) error
	EndLayer(ctx context.Context, job *Job) error
	BeginPage(ctx context.Context, job *Job) error
	EndPage(ctx context.Context, job *Job) error
	BeginCluster(ctx context.Context, job *Job) error
	EndCluster(ctx context.Context, job *Job) error
	BeginNodes(ctx context.Context, job *Job) error
	EndNodes(ctx context.Context, job *Job) error
	BeginEdges(ctx context.Context, job *Job) error
	EndEdges(ctx context.Context, job *Job) error
	BeginNode(ctx context.Context, job *Job) error
	EndNode(ctx context.Context, job *Job) error
	BeginEdge(ctx context.Context, job *Job) error
	EndEdge(ctx context.Context, job *Job) error
	BeginAnchor(ctx context.Context, job *Job, href, tooltip, target, id string) error
	EndAnchor(ctx context.Context, job *Job) error
	BeginLabel(ctx context.Context, job *Job, labelType LabelType) error
	EndLabel(ctx context.Context, job *Job) error
	TextSpan(ctx context.Context, job *Job, point *PointFloat, textSpan *TextSpan) error
	ResolveColor(ctx context.Context, job *Job, color *Color) error
	Ellipse(ctx context.Context, job *Job, points []*PointFloat, filled bool) error
	Polygon(ctx context.Context, job *Job, points []*PointFloat, filled bool) error
	BezierCurve(ctx context.Context, job *Job, points []*PointFloat, filled bool) error
	Polyline(ctx context.Context, job *Job, points []*PointFloat) error
	Comment(ctx context.Context, job *Job, comment string) error
	LibraryShape(ctx context.Context, job *Job, s string, points []*PointFloat, filled bool) error
	LoadImage(ctx context.Context, job *Job, shape *UserShape, box *BoxFloat, filled bool) error
}

type DefaultRenderEngine struct{}

func (*DefaultRenderEngine) BeginJob(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) EndJob(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) BeginGraph(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) EndGraph(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) BeginLayer(_ context.Context, _ *Job, _ string, _, _ int) error {
	return nil
}

func (*DefaultRenderEngine) EndLayer(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) BeginPage(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) EndPage(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) BeginCluster(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) EndCluster(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) BeginNodes(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) EndNodes(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) BeginEdges(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) EndEdges(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) BeginNode(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) EndNode(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) BeginEdge(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) EndEdge(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) BeginAnchor(_ context.Context, _ *Job, _, _, _, _ string) error {
	return nil
}

func (*DefaultRenderEngine) EndAnchor(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) BeginLabel(_ context.Context, _ *Job, _ LabelType) error {
	return nil
}

func (*DefaultRenderEngine) EndLabel(_ context.Context, _ *Job) error {
	return nil
}

func (*DefaultRenderEngine) TextSpan(_ context.Context, _ *Job, _ *PointFloat, _ *TextSpan) error {
	return nil
}

func (*DefaultRenderEngine) ResolveColor(_ context.Context, _ *Job, _ *Color) error {
	return nil
}

func (*DefaultRenderEngine) Ellipse(_ context.Context, _ *Job, _ []*PointFloat, _ bool) error {
	return nil
}

func (*DefaultRenderEngine) Polygon(_ context.Context, _ *Job, _ []*PointFloat, _ bool) error {
	return nil
}

func (*DefaultRenderEngine) BezierCurve(_ context.Context, _ *Job, _ []*PointFloat, _ bool) error {
	return nil
}

func (*DefaultRenderEngine) Polyline(_ context.Context, _ *Job, _ []*PointFloat) error {
	return nil
}

func (*DefaultRenderEngine) Comment(_ context.Context, _ *Job, _ string) error {
	return nil
}

func (*DefaultRenderEngine) LibraryShape(_ context.Context, _ *Job, _ string, _ []*PointFloat, _ bool) error {
	return nil
}

func (*DefaultRenderEngine) LoadImage(_ context.Context, _ *Job, _ *UserShape, _ *BoxFloat, _ bool) error {
	return nil
}

type RenderFeature int64

var (
	RenderYGoesDown        RenderFeature = RenderFeature(wasm.RENDER_Y_GOES_DOWN)
	RenderDoesTransform    RenderFeature = RenderFeature(wasm.RENDER_DOES_TRANSFORM)
	RenderDoesLabels       RenderFeature = RenderFeature(wasm.RENDER_DOES_LABELS)
	RenderDoesMaps         RenderFeature = RenderFeature(wasm.RENDER_DOES_MAPS)
	RenderDoesMapRectangle RenderFeature = RenderFeature(wasm.RENDER_DOES_MAP_RECTANGLE)
	RenderDoesMapCircle    RenderFeature = RenderFeature(wasm.RENDER_DOES_MAP_CIRCLE)
	RenderDoesMapPolygon   RenderFeature = RenderFeature(wasm.RENDER_DOES_MAP_POLYGON)
	RenderDoesMapEllipse   RenderFeature = RenderFeature(wasm.RENDER_DOES_MAP_ELLIPSE)
	RenderDoesMapBspline   RenderFeature = RenderFeature(wasm.RENDER_DOES_MAP_BSPLINE)
	RenderDoesTooltips     RenderFeature = RenderFeature(wasm.RENDER_DOES_TOOLTIPS)
	RenderDoesTargets      RenderFeature = RenderFeature(wasm.RENDER_DOES_TARGETS)
	RenderDoesZ            RenderFeature = RenderFeature(wasm.RENDER_DOES_Z)
	RenderNoWhiteBg        RenderFeature = RenderFeature(wasm.RENDER_NO_WHITE_BG)
)

type ColorType int64

var (
	HSVADouble  ColorType = ColorType(wasm.HSVA_DOUBLE)
	RGBAByte    ColorType = ColorType(wasm.RGBA_BYTE)
	RGBAWord    ColorType = ColorType(wasm.RGBA_WORD)
	RGBADouble  ColorType = ColorType(wasm.RGBA_DOUBLE)
	ColorString ColorType = ColorType(wasm.COLOR_STRING)
	ColorIndex  ColorType = ColorType(wasm.COLOR_INDEX)
)

type RenderPluginOption func(*renderConfig)

func WithRenderQuality(quality int) RenderPluginOption {
	return func(cfg *renderConfig) {
		cfg.Quality = int64(quality)
	}
}

func WithRenderFeatures(features ...RenderFeature) RenderPluginOption {
	return func(cfg *renderConfig) {
		cfg.Features = features
	}
}

func WithRenderColorType(typ ColorType) RenderPluginOption {
	return func(cfg *renderConfig) {
		cfg.ColorType = typ
	}
}

func WithRenderPAD(pad float64) RenderPluginOption {
	return func(cfg *renderConfig) {
		cfg.PAD = pad
	}
}

func PNGRenderPlugin(ctx context.Context) (*RenderPlugin, error) {
	return buildRenderPlugin(ctx, defaultRenderPluginConfig("png", newPNGRenderEngine()))
}

func JPGRenderPlugin(ctx context.Context) (*RenderPlugin, error) {
	return buildRenderPlugin(ctx, defaultRenderPluginConfig("jpg", newJPGRenderEngine()))
}

func defaultRenderPluginConfig(typ string, engine RenderEngine) *renderConfig {
	return &renderConfig{
		Type:    typ,
		Quality: 1,
		Features: []RenderFeature{
			RenderYGoesDown,
			RenderDoesTransform,
		},
		ColorType:    RGBAByte,
		PAD:          4,
		RenderEngine: engine,
	}
}

func newPNGRenderEngine() *ImageRenderer {
	return &ImageRenderer{DefaultRenderEngine: new(DefaultRenderEngine)}
}

func newJPGRenderEngine() *ImageRenderer {
	return &ImageRenderer{DefaultRenderEngine: new(DefaultRenderEngine)}
}

type renderConfig struct {
	Type         string
	Quality      int64
	PAD          float64
	Features     []RenderFeature
	ColorType    ColorType
	RenderEngine RenderEngine
}

func buildRenderPlugin(ctx context.Context, cfg *renderConfig) (*RenderPlugin, error) {
	plg, err := wasm.NewPluginAPI(ctx)
	if err != nil {
		return nil, err
	}

	if err = plg.SetApi(wasm.API_RENDER); err != nil {
		return nil, err
	}

	types, err := wasm.NewPluginInstalled(ctx)
	if err != nil {
		return nil, err
	}

	if err = types.SetType(cfg.Type); err != nil {
		return nil, err
	}

	if err = types.SetQuality(cfg.Quality); err != nil {
		return nil, err
	}

	features, err := wasm.NewRenderFeatures(ctx)
	if err != nil {
		return nil, err
	}

	var flags int64
	for _, feature := range cfg.Features {
		flags |= int64(feature)
	}

	if err = features.SetFlags(flags); err != nil {
		return nil, err
	}

	if err = features.SetDefaultPad(cfg.PAD); err != nil {
		return nil, err
	}

	if err = features.SetColorType(wasm.ColorType(cfg.ColorType)); err != nil {
		return nil, err
	}

	if err = types.SetFeatures(features); err != nil {
		return nil, err
	}

	engine, err := newRenderEngine(ctx, cfg.RenderEngine)
	if err != nil {
		return nil, err
	}

	if err = types.SetEngine(engine); err != nil {
		return nil, err
	}

	if err := setType(ctx, plg, types); err != nil {
		return nil, err
	}

	plugin := &RenderPlugin{
		plugin: plg,
		typ:    cfg.Type,
		engine: cfg.RenderEngine,
	}
	dropWith(plugin, plg, wasm.WasmPtr(engine))

	return plugin, nil
}

// jobCallback is the shape most render callbacks share: Graphviz hands the
// job and nothing else.
type jobCallback = func(ctx context.Context, job *wasm.Job) error

func toPoints(p []*wasm.PointFloat) []*PointFloat {
	points := make([]*PointFloat, len(p))
	for i := range p {
		points[i] = toPointFloat(p[i])
	}

	return points
}

func newRenderEngine(ctx context.Context, engine RenderEngine) (*wasm.RenderEngine, error) {
	renderEngine, err := wasm.NewRenderEngine(ctx)
	if err != nil {
		return nil, err
	}

	ptr := wasm.WasmPtr(renderEngine)

	// The begin/end pairs all take the job alone; the table keeps one
	// registration per line and one error path for all of them.
	jobCallbacks := []struct {
		set  func(context.Context, *wasm.CallbackFunc[jobCallback]) error
		call func(context.Context, *Job) error
	}{
		{renderEngine.SetBeginJob, engine.BeginJob},
		{renderEngine.SetEndJob, engine.EndJob},
		{renderEngine.SetBeginGraph, engine.BeginGraph},
		{renderEngine.SetEndGraph, engine.EndGraph},
		{renderEngine.SetEndLayer, engine.EndLayer},
		{renderEngine.SetBeginPage, engine.BeginPage},
		{renderEngine.SetEndPage, engine.EndPage},
		{renderEngine.SetBeginCluster, engine.BeginCluster},
		{renderEngine.SetEndCluster, engine.EndCluster},
		{renderEngine.SetBeginNodes, engine.BeginNodes},
		{renderEngine.SetEndNodes, engine.EndNodes},
		{renderEngine.SetBeginEdges, engine.BeginEdges},
		{renderEngine.SetEndEdges, engine.EndEdges},
		{renderEngine.SetBeginNode, engine.BeginNode},
		{renderEngine.SetEndNode, engine.EndNode},
		{renderEngine.SetBeginEdge, engine.BeginEdge},
		{renderEngine.SetEndEdge, engine.EndEdge},
		{renderEngine.SetEndAnchor, engine.EndAnchor},
		{renderEngine.SetEndLabel, engine.EndLabel},
	}
	for _, cb := range jobCallbacks {
		call := cb.call
		if err := cb.set(ctx, wasm.CreateCallbackFunc(func(ctx context.Context, job *wasm.Job) error {
			return call(ctx, toJob(job))
		}, ptr)); err != nil {
			return nil, err
		}
	}

	if err := setRenderEngineShapes(ctx, renderEngine, engine, ptr); err != nil {
		return nil, err
	}

	return renderEngine, setRenderEngineText(ctx, renderEngine, engine, ptr)
}

// setRenderEngineShapes registers the geometry callbacks, each with its own
// argument shape.
func setRenderEngineShapes(
	ctx context.Context,
	renderEngine *wasm.RenderEngine,
	engine RenderEngine,
	ptr uint64,
) error {
	if err := renderEngine.SetEllipse(
		ctx,
		wasm.CreateCallbackFunc(func(ctx context.Context, job *wasm.Job, p []*wasm.PointFloat, filled int) error {
			return engine.Ellipse(ctx, toJob(job), toPoints(p), filled > 0)
		}, ptr),
	); err != nil {
		return err
	}

	if err := renderEngine.SetPolygon(
		ctx,
		wasm.CreateCallbackFunc(
			func(ctx context.Context, job *wasm.Job, p []*wasm.PointFloat, _ uint32, filled int) error {
				return engine.Polygon(ctx, toJob(job), toPoints(p), filled > 0)
			},
			ptr,
		),
	); err != nil {
		return err
	}

	if err := renderEngine.SetBeziercurve(
		ctx,
		wasm.CreateCallbackFunc(
			func(ctx context.Context, job *wasm.Job, p []*wasm.PointFloat, _ uint32, filled int) error {
				return engine.BezierCurve(ctx, toJob(job), toPoints(p), filled > 0)
			},
			ptr,
		),
	); err != nil {
		return err
	}

	if err := renderEngine.SetPolyline(
		ctx,
		wasm.CreateCallbackFunc(func(ctx context.Context, job *wasm.Job, p []*wasm.PointFloat, _ uint32) error {
			return engine.Polyline(ctx, toJob(job), toPoints(p))
		}, ptr),
	); err != nil {
		return err
	}

	return renderEngine.SetLibraryShape(
		ctx,
		wasm.CreateCallbackFunc(
			func(ctx context.Context, job *wasm.Job, shapeName string, p []*wasm.PointFloat, _ uint32, filled int) error {
				return engine.LibraryShape(ctx, toJob(job), shapeName, toPoints(p), filled > 0)
			},
			ptr,
		),
	)
}

// setRenderEngineText registers the callbacks that carry text, labels,
// layers, anchors and colours.
func setRenderEngineText(ctx context.Context, renderEngine *wasm.RenderEngine, engine RenderEngine, ptr uint64) error {
	if err := renderEngine.SetBeginLayer(
		ctx,
		wasm.CreateCallbackFunc(
			func(ctx context.Context, job *wasm.Job, layerName string, layerNum, numLayers int) error {
				return engine.BeginLayer(ctx, toJob(job), layerName, layerNum, numLayers)
			},
			ptr,
		),
	); err != nil {
		return err
	}

	if err := renderEngine.SetBeginAnchor(
		ctx,
		wasm.CreateCallbackFunc(func(ctx context.Context, job *wasm.Job, href, tooltip, target, id string) error {
			return engine.BeginAnchor(ctx, toJob(job), href, tooltip, target, id)
		}, ptr),
	); err != nil {
		return err
	}

	if err := renderEngine.SetBeginLabel(
		ctx,
		wasm.CreateCallbackFunc(func(ctx context.Context, job *wasm.Job, typ wasm.LabelType) error {
			return engine.BeginLabel(ctx, toJob(job), LabelType(typ))
		}, ptr),
	); err != nil {
		return err
	}

	if err := renderEngine.SetTextspan(
		ctx,
		wasm.CreateCallbackFunc(
			func(ctx context.Context, job *wasm.Job, p *wasm.PointFloat, span *wasm.Textspan) error {
				return engine.TextSpan(ctx, toJob(job), toPointFloat(p), toTextSpan(span))
			},
			ptr,
		),
	); err != nil {
		return err
	}

	if err := renderEngine.SetResolveColor(
		ctx,
		wasm.CreateCallbackFunc(func(ctx context.Context, job *wasm.Job, c *wasm.Color) error {
			return engine.ResolveColor(ctx, toJob(job), toColor(c))
		}, ptr),
	); err != nil {
		return err
	}

	return renderEngine.SetComment(
		ctx,
		wasm.CreateCallbackFunc(func(ctx context.Context, job *wasm.Job, comment string) error {
			return engine.Comment(ctx, toJob(job), comment)
		}, ptr),
	)
}

type LabelType int

var (
	LabelPlain LabelType = LabelType(wasm.LABEL_PLAIN)
	LabelHTML  LabelType = LabelType(wasm.LABEL_HTML)
)

type Job struct {
	wasm *wasm.Job
}

func toJob(v *wasm.Job) *Job {
	if v == nil {
		return nil
	}

	return &Job{wasm: v}
}

type Point struct {
	wasm *wasm.Point
}

func toPoint(v *wasm.Point) *Point {
	if v == nil {
		return nil
	}

	return &Point{wasm: v}
}

func (p *Point) X() int {
	return int(p.wasm.GetX())
}

func (p *Point) Y() int {
	return int(p.wasm.GetY())
}

type PointFloat struct {
	wasm *wasm.PointFloat
}

func toPointFloat(v *wasm.PointFloat) *PointFloat {
	if v == nil {
		return nil
	}

	return &PointFloat{wasm: v}
}

func (p *PointFloat) X() float64 {
	return p.wasm.GetX()
}

func (p *PointFloat) Y() float64 {
	return p.wasm.GetY()
}

type TextSpan struct {
	wasm *wasm.Textspan
}

func toTextSpan(v *wasm.Textspan) *TextSpan {
	if v == nil {
		return nil
	}

	return &TextSpan{wasm: v}
}

func (s *TextSpan) Text() string {
	return s.wasm.GetStr()
}

func (s *TextSpan) Font() *TextFont {
	return toTextFont(s.wasm.GetFont())
}

func (s *TextSpan) YOffsetLayout() float64 {
	return s.wasm.GetYOffsetLayout()
}

func (s *TextSpan) YOffsetCenterLine() float64 {
	return s.wasm.GetYOffsetCenterLine()
}

func (s *TextSpan) Size() *PointFloat {
	return toPointFloat(s.wasm.GetSize())
}

func (s *TextSpan) Just() int {
	return int(s.wasm.GetJust())
}

type TextFont struct {
	wasm *wasm.TextFont
}

func toTextFont(v *wasm.TextFont) *TextFont {
	if v == nil {
		return nil
	}

	return &TextFont{wasm: v}
}

func (f *TextFont) Name() string {
	return f.wasm.GetName()
}

func (f *TextFont) Color() string {
	return f.wasm.GetColor()
}

func (f *TextFont) PostScriptAlias() *PostScriptAlias {
	return toPostScriptAlias(f.wasm.GetPostscriptAlias())
}

func (f *TextFont) Size() float64 {
	return f.wasm.GetSize()
}

func (f *TextFont) Flags() uint {
	return uint(f.wasm.GetFlags())
}

func (f *TextFont) Count() uint {
	return uint(f.wasm.GetCount())
}

type PostScriptAlias struct {
	wasm *wasm.PostscriptAlias
}

func toPostScriptAlias(v *wasm.PostscriptAlias) *PostScriptAlias {
	if v == nil {
		return nil
	}

	return &PostScriptAlias{wasm: v}
}

func (a *PostScriptAlias) Name() string {
	return a.wasm.GetName()
}

func (a *PostScriptAlias) Family() string {
	return a.wasm.GetFamily()
}

func (a *PostScriptAlias) Weight() string {
	return a.wasm.GetWeight()
}

func (a *PostScriptAlias) Stretch() string {
	return a.wasm.GetStretch()
}

func (a *PostScriptAlias) Style() string {
	return a.wasm.GetStyle()
}

func (a *PostScriptAlias) XFigCode() int {
	return int(a.wasm.GetXfigCode())
}

func (a *PostScriptAlias) SVGFontFamily() string {
	return a.wasm.GetSvgFontFamily()
}

func (a *PostScriptAlias) SVGFontWeight() string {
	return a.wasm.GetSvgFontWeight()
}

func (a *PostScriptAlias) SVGFontStyle() string {
	return a.wasm.GetSvgFontStyle()
}

type Scale = PointFloat

func (j *Job) Zoom() float64 {
	return j.wasm.GetZoom()
}

func (j *Job) Scale() *Scale {
	return toPointFloat(j.wasm.GetScale())
}

func (j *Job) Width() uint64 {
	return j.wasm.GetWidth()
}

func (j *Job) Height() uint64 {
	return j.wasm.GetHeight()
}

// Rotation is how far the page is turned, in degrees: 90 for a graph laid
// out with rotate=90 or landscape=true, otherwise 0. A render engine that
// transforms coordinates itself applies it between the scale and the
// translation.
func (j *Job) Rotation() int {
	return int(j.wasm.GetRotation())
}

type Translation = PointFloat

func (j *Job) Translation() *Translation {
	return toPointFloat(j.wasm.GetTranslation())
}

func (j *Job) OutputData() []byte {
	return []byte(j.wasm.GetOutputData())
}

func (j *Job) ExternalContext() bool {
	return j.wasm.GetExternalContext()
}

func (j *Job) OutputLangName() string {
	return j.wasm.GetOutputLangname()
}

func (j *Job) OutputDataPosition() uint {
	return j.wasm.GetOutputDataPosition()
}

func (j *Job) OutputFileName() string {
	return j.wasm.GetOutputFilename()
}

func (j *Job) Object() *ObjectState {
	return toObjectState(j.wasm.GetObj())
}

func (j *Job) DPI() *PointFloat {
	return toPointFloat(j.wasm.GetDpi())
}

type ObjectState struct {
	wasm *wasm.ObjectState
}

func toObjectState(v *wasm.ObjectState) *ObjectState {
	if v == nil {
		return nil
	}

	return &ObjectState{wasm: v}
}

type FillType int64

var (
	FillNone   FillType = FillType(wasm.FILL_NONE)
	FillSolid  FillType = FillType(wasm.FILL_SOLID)
	FillLinear FillType = FillType(wasm.FILL_LINEAR)
	FillRadial FillType = FillType(wasm.FILL_RADIAL)
)

type PenType int64

var (
	PenNone   PenType = PenType(wasm.PEN_NONE)
	PenDashed PenType = PenType(wasm.PEN_DASHED)
	PenDotted PenType = PenType(wasm.PEN_DOTTED)
	PenSolid  PenType = PenType(wasm.PEN_SOLID)
)

func (s *ObjectState) Pen() PenType {
	return PenType(s.wasm.GetPen())
}

func (s *ObjectState) PenWidth() float64 {
	return s.wasm.GetPenwidth()
}

func (s *ObjectState) Fill() FillType {
	return FillType(s.wasm.GetFill())
}

func (s *ObjectState) PenColor() *Color {
	return toColor(s.wasm.GetPencolor())
}

func (s *ObjectState) FillColor() *Color {
	return toColor(s.wasm.GetFillcolor())
}

func (s *ObjectState) StopColor() *Color {
	return toColor(s.wasm.GetStopcolor())
}

func (s *ObjectState) RawStyle() []string {
	return s.wasm.GetRawstyle()
}

func (s *ObjectState) Type() ObjectType {
	return ObjectType(s.wasm.GetType())
}

func (s *ObjectState) Graph() *cgraph.Graph {
	return toGraph(s.wasm.GetG())
}

func (s *ObjectState) Node() *cgraph.Node {
	return toNode(s.wasm.GetN())
}

func (s *ObjectState) Edge() *cgraph.Edge {
	return toEdge(s.wasm.GetE())
}

type ObjectType int

var (
	RootGraphObjectType ObjectType = ObjectType(wasm.ROOTGRAPH_OBJTYPE)
	ClusterObjectType   ObjectType = ObjectType(wasm.CLUSTER_OBJTYPE)
	NodeObjectType      ObjectType = ObjectType(wasm.NODE_OBJTYPE)
	EdgeObjectType      ObjectType = ObjectType(wasm.EDGE_OBJTYPE)
)

// Color is a Graphviz color in the module's memory: a type, and the value
// in the one form the type names (Graphviz's gvcolor_t is a union). The
// forms share their memory: a setter writes its form over the others, and
// does not change the type, which SetType sets. Its setters panic when the
// module fails, as its getters do.
//
// The color a RenderEngine's ResolveColor is given is the job's own: what
// the method sets is what the drawing methods then read from the object.
type Color struct {
	wasm *wasm.Color
}

func toColor(v *wasm.Color) *Color {
	if v == nil {
		return nil
	}

	return &Color{wasm: v}
}

func (c *Color) RGBADouble() [4]float64 {
	res := c.wasm.GetRgbaDouble()
	return [4]float64{res[0], res[1], res[2], res[3]}
}

// SetRGBADouble sets the red, green, blue and alpha of an RGBADouble color,
// each from 0 to 1.
func (c *Color) SetRGBADouble(v [4]float64) {
	if err := c.wasm.SetRgbaDouble(v[:]); err != nil {
		panic(err)
	}
}

func (c *Color) RGBAUint() [4]uint {
	res := c.wasm.GetRgbaUint()
	return [4]uint{res[0], res[1], res[2], res[3]}
}

// SetRGBAUint sets the red, green, blue and alpha of an RGBAByte color.
// Each is a byte in Graphviz, from 0 to 255: of a larger value the low
// eight bits are kept.
func (c *Color) SetRGBAUint(v [4]uint) {
	if err := c.wasm.SetRgbaUint(v[:]); err != nil {
		panic(err)
	}
}

func (c *Color) RGBAInt() [4]int {
	res := c.wasm.GetRgbaInt()
	return [4]int{res[0], res[1], res[2], res[3]}
}

// SetRGBAInt sets the red, green, blue and alpha of an RGBAWord color, each
// from 0 to 65535. Each is a 32-bit integer in Graphviz: of a larger value
// the low 32 bits are kept.
func (c *Color) SetRGBAInt(v [4]int) {
	if err := c.wasm.SetRgbaInt(v[:]); err != nil {
		panic(err)
	}
}

func (c *Color) HSVA() [4]float64 {
	res := c.wasm.GetHsva()
	return [4]float64{res[0], res[1], res[2], res[3]}
}

// SetHSVA sets the hue, saturation, value and alpha of an HSVADouble color,
// each from 0 to 1.
func (c *Color) SetHSVA(v [4]float64) {
	if err := c.wasm.SetHsva(v[:]); err != nil {
		panic(err)
	}
}

func (c *Color) String() string {
	return c.wasm.GetString()
}

func (c *Color) SetString(v string) {
	if err := c.wasm.SetString(v); err != nil {
		panic(err)
	}
}

func (c *Color) Index() int {
	return int(c.wasm.GetIndex())
}

func (c *Color) SetIndex(v int) {
	if err := c.wasm.SetIndex(int64(v)); err != nil {
		panic(err)
	}
}

func (c *Color) Type() ColorType {
	return ColorType(c.wasm.GetType())
}

func (c *Color) SetType(v ColorType) {
	if err := c.wasm.SetType(wasm.ColorType(v)); err != nil {
		panic(err)
	}
}

type UserShape struct {
	wasm *wasm.UserShape
}

func toUserShape(v *wasm.UserShape) *UserShape {
	if v == nil {
		return nil
	}

	return &UserShape{wasm: v}
}

func (s *UserShape) Name() string {
	return s.wasm.GetName()
}

func (s *UserShape) MacroID() int {
	return int(s.wasm.GetMacroId())
}

func (s *UserShape) MustInline() bool {
	return s.wasm.GetMustInline()
}

func (s *UserShape) NoCache() bool {
	return s.wasm.GetNocache()
}

func (s *UserShape) ImageType() ImageType {
	return ImageType(s.wasm.GetType())
}

func (s *UserShape) StringType() string {
	return s.wasm.GetStringtype()
}

func (s *UserShape) X() int {
	return int(s.wasm.GetX())
}

func (s *UserShape) Y() int {
	return int(s.wasm.GetY())
}

func (s *UserShape) Width() int {
	return int(s.wasm.GetW())
}

func (s *UserShape) Height() int {
	return int(s.wasm.GetH())
}

func (s *UserShape) DPI() int {
	return int(s.wasm.GetDpi())
}

func (s *UserShape) Data() []byte {
	data, ok := s.wasm.GetData().([]byte)
	if !ok {
		return nil
	}

	return data
}

func (s *UserShape) DataSize() uint {
	return uint(s.wasm.GetDatasize())
}

type ImageType int

var (
	ImageTypeNull ImageType = ImageType(wasm.IMAGE_TYPE_NULL)
	ImageTypeBMP  ImageType = ImageType(wasm.IMAGE_TYPE_BMP)
	ImageTypeGIF  ImageType = ImageType(wasm.IMAGE_TYPE_GIF)
	ImageTypePNG  ImageType = ImageType(wasm.IMAGE_TYPE_PNG)
	ImageTypeJPEG ImageType = ImageType(wasm.IMAGE_TYPE_JPEG)
	ImageTypePDF  ImageType = ImageType(wasm.IMAGE_TYPE_PDF)
	ImageTypePS   ImageType = ImageType(wasm.IMAGE_TYPE_PS)
	ImageTypeEPS  ImageType = ImageType(wasm.IMAGE_TYPE_EPS)
	ImageTypeSVG  ImageType = ImageType(wasm.IMAGE_TYPE_SVG)
	ImageTypeXML  ImageType = ImageType(wasm.IMAGE_TYPE_XML)
	ImageTypeRIFF ImageType = ImageType(wasm.IMAGE_TYPE_RIFF)
	ImageTypeWEBP ImageType = ImageType(wasm.IMAGE_TYPE_WEBP)
	ImageTypeICO  ImageType = ImageType(wasm.IMAGE_TYPE_ICO)
	ImageTypeTIFF ImageType = ImageType(wasm.IMAGE_TYPE_TIFF)
)

type Box struct {
	wasm *wasm.Box
}

func (b *Box) LL() *Point {
	return toPoint(b.wasm.GetLl())
}

func (b *Box) UR() *Point {
	return toPoint(b.wasm.GetUr())
}

type BoxFloat struct {
	wasm *wasm.BoxFloat
}

func toBoxFloat(v *wasm.BoxFloat) *BoxFloat {
	if v == nil {
		return nil
	}

	return &BoxFloat{wasm: v}
}

func (f *BoxFloat) LL() *PointFloat {
	return toPointFloat(f.wasm.GetLl())
}

func (f *BoxFloat) UR() *PointFloat {
	return toPointFloat(f.wasm.GetUr())
}
