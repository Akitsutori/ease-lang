package ease

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"ease-lang/internal/desktop"
)

//go:embed assets/logo_128.png
var logo128PNG []byte

//go:embed assets/logo_48.png
var logo48PNG []byte

//go:embed assets/logo_32.png
var logo32PNG []byte

//go:embed assets/logo_16.png
var logo16PNG []byte

func loadWindowIcons() ([]image.Image, error) {
	raw := [][]byte{logo128PNG, logo48PNG, logo32PNG, logo16PNG}
	icons := make([]image.Image, 0, len(raw))
	for _, data := range raw {
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("decode window icon: %w", err)
		}
		icons = append(icons, img)
	}
	return icons, nil
}

// MainThreadDispatch schedules a blocking UI loop on the locked OS main thread when invoked from main.go.
var MainThreadDispatch func(fn func())

type screenConfig struct {
	width        int
	height       int
	title        string
	fps          int
	unlimitedFPS bool
	cursorLocked bool
}

type screenCircle struct {
	X      float64
	Y      float64
	Size   float64
	Color  string
	Filled bool
	Stroke float64
	Alpha  float64
	Add    bool
}

type screenBox struct {
	X      float64
	Y      float64
	Width  float64
	Height float64
	Color  string
	Filled bool
	Stroke float64
	Alpha  float64
	Add    bool
}

type screenLine struct {
	X1    float64
	Y1    float64
	X2    float64
	Y2    float64
	Width float64
	Color string
	Alpha float64
	Add   bool
}

type screenTriangle struct {
	X1     float64
	Y1     float64
	X2     float64
	Y2     float64
	X3     float64
	Y3     float64
	Color  string
	Filled bool
	Stroke float64
	Alpha  float64
	Add    bool
}

type screenLabel struct {
	X       float64
	Y       float64
	Content string
	Size    float64
	Color   string
	Font    uint8
}

type screenShape struct {
	kind     string
	circle   screenCircle
	box      screenBox
	line     screenLine
	triangle screenTriangle
	label    screenLabel
}

type screenBlit struct {
	Width  int
	Height int
	Pixels []byte
}

type screenScene struct {
	Background string
	Blit       *screenBlit
	World3D    *desktop.World3D
	Textures   []screenTextureUpload
	Circles    []screenCircle
	Boxes      []screenBox
	Lines      []screenLine
	Triangles  []screenTriangle
	Labels     []screenLabel
	Shapes     []screenShape
}

type screenFrameState struct {
	Status    string
	Key       string
	Keys      []string
	MouseX    int
	MouseY    int
	WheelX    float64
	WheelY    float64
	MouseDown int
}

func newScreenEventRecord(kind, key string, x, y int) *RecordValue {
	return &RecordValue{
		TypeName: "event",
		Fields: map[string]Value{
			"kind": kind,
			"key":  key,
			"x":    float64(x),
			"y":    float64(y),
		},
		Order: []string{"kind", "key", "x", "y"},
	}
}

const (
	maxScreenDim    = 8192
	maxCanvasPixels = 16_777_216
)

func clampScreenDims(w, h int) (int, int) {
	if w < 1 {
		w = 1
	} else if w > maxScreenDim {
		w = maxScreenDim
	}
	if h < 1 {
		h = 1
	} else if h > maxScreenDim {
		h = maxScreenDim
	}
	if w > maxCanvasPixels/h {
		h = max(1, maxCanvasPixels/w)
	}
	return w, h
}

func parseScreenConfig(winRec *RecordValue) screenConfig {
	cfg := screenConfig{
		width:  800,
		height: 600,
		title:  "Ease Window",
		fps:    60,
	}
	if winRec == nil {
		return cfg
	}
	if v, ok := winRec.Fields["width"].(float64); ok && v > 0 {
		cfg.width = int(min(v, float64(maxScreenDim)))
	}
	if v, ok := winRec.Fields["height"].(float64); ok && v > 0 {
		cfg.height = int(min(v, float64(maxScreenDim)))
	}
	cfg.width, cfg.height = clampScreenDims(cfg.width, cfg.height)
	if v, ok := winRec.Fields["title"].(string); ok && v != "" {
		cfg.title = v
	}
	switch fv := winRec.Fields["fps"].(type) {
	case string:
		if strings.EqualFold(strings.TrimSpace(fv), "unlimited") {
			cfg.unlimitedFPS = true
		}
	case float64:
		if fv > 0 {
			cfg.fps = int(fv)
		}
	}
	if cv, ok := winRec.Fields["cursor"].(string); ok {
		if strings.EqualFold(strings.TrimSpace(cv), "locked") {
			cfg.cursorLocked = true
		}
	}
	return cfg
}

func toDesktopRGBA(c color.RGBA) desktop.RGBA {
	return desktop.RGBA{R: c.R, G: c.G, B: c.B, A: c.A}
}

type sceneBatch2D struct {
	ov   []float32
	fv   []float32
	runs []desktop.OverlayRun
	uvs  map[rune]desktop.GlyphUV
}

func (b *sceneBatch2D) addShapeColor(col string, alpha float64) desktop.RGBA {
	return desktop.ApplyAlpha(toDesktopRGBA(parseColor(col)), alpha)
}

func (b *sceneBatch2D) finishRun(start int, add bool) {
	if add {
		b.runs = desktop.AppendAddRun(b.runs, start, len(b.ov)/6)
	}
}

func (b *sceneBatch2D) addBox(bx screenBox) {
	start := len(b.ov) / 6
	b.ov = desktop.AppendOverlayBox(b.ov, float32(bx.X), float32(bx.Y), float32(bx.Width), float32(bx.Height), bx.Filled, float32(bx.Stroke), b.addShapeColor(bx.Color, bx.Alpha))
	b.finishRun(start, bx.Add)
}

func (b *sceneBatch2D) addTriangle(tr screenTriangle) {
	start := len(b.ov) / 6
	b.ov = desktop.AppendOverlayTriangle(b.ov, float32(tr.X1), float32(tr.Y1), float32(tr.X2), float32(tr.Y2), float32(tr.X3), float32(tr.Y3), tr.Filled, float32(tr.Stroke), b.addShapeColor(tr.Color, tr.Alpha))
	b.finishRun(start, tr.Add)
}

func (b *sceneBatch2D) addLine(l screenLine) {
	start := len(b.ov) / 6
	b.ov = desktop.AppendOverlayLine(b.ov, float32(l.X1), float32(l.Y1), float32(l.X2), float32(l.Y2), float32(l.Width), b.addShapeColor(l.Color, l.Alpha))
	b.finishRun(start, l.Add)
}

func (b *sceneBatch2D) addCircle(c screenCircle) {
	start := len(b.ov) / 6
	b.ov = desktop.AppendOverlayCircle(b.ov, float32(c.X), float32(c.Y), float32(c.Size), c.Filled, float32(c.Stroke), b.addShapeColor(c.Color, c.Alpha))
	b.finishRun(start, c.Add)
}

func (b *sceneBatch2D) addShape(sh screenShape) {
	switch sh.kind {
	case "box":
		b.addBox(sh.box)
	case "triangle":
		b.addTriangle(sh.triangle)
	case "line":
		b.addLine(sh.line)
	case "circle":
		b.addCircle(sh.circle)
	case "label":
		lb := sh.label
		b.fv = desktop.AppendFontLabel(b.fv, b.uvs, lb.X, lb.Y, lb.Size, lb.Content, toDesktopRGBA(parseColor(lb.Color)))
	}
}

func appendSceneOverlay2D(ov []float32, sc screenScene) ([]float32, []desktop.OverlayRun) {
	b := sceneBatch2D{ov: ov}
	for _, bx := range sc.Boxes {
		b.addBox(bx)
	}
	for _, tr := range sc.Triangles {
		b.addTriangle(tr)
	}
	for _, l := range sc.Lines {
		b.addLine(l)
	}
	for _, c := range sc.Circles {
		b.addCircle(c)
	}
	for _, sh := range sc.Shapes {
		b.addShape(sh)
	}
	return b.ov, b.runs
}

func emitWindowEvents(events *InboxValue, drained []desktop.InputEvent) {
	if events == nil {
		return
	}
	for _, ev := range drained {
		events.TryPut(newScreenEventRecord(ev.Kind, ev.Key, ev.X, ev.Y))
		if ev.Kind == "close" {
			events.Close()
		}
	}
}

type screenSession struct {
	sceneCh   chan screenScene
	stateCh   chan screenFrameState
	doneCh    chan struct{}
	exited    chan struct{}
	openReady chan struct{}
	openOnce  sync.Once
	openErr   error
	closeOnce sync.Once
}

func (s *screenSession) setOpenResult(err error) {
	s.openOnce.Do(func() {
		s.openErr = err
		close(s.openReady)
	})
}

func (s *screenSession) waitOpen() error {
	<-s.openReady
	return s.openErr
}

func renderSessionScene(gl *desktop.GLRenderer, sc screenScene, ovVerts []float32, fontVerts [3][]float32) ([]float32, [3][]float32) {
	if gl == nil {
		return ovVerts, fontVerts
	}
	gl.Clear(toDesktopRGBA(parseColor(sc.Background)))
	if sc.Blit != nil && sc.Blit.Width > 0 && sc.Blit.Height > 0 && len(sc.Blit.Pixels) == sc.Blit.Width*sc.Blit.Height*4 {
		gl.BlitRGBA(sc.Blit.Pixels, sc.Blit.Width, sc.Blit.Height)
	}
	for _, tex := range sc.Textures {
		gl.UploadTexture(tex.Handle, tex.Pixels, tex.Width, tex.Height)
	}
	if sc.World3D != nil {
		gl.RenderWorld(sc.World3D)
	}
	var runs []desktop.OverlayRun
	ovVerts, runs = appendSceneOverlay2D(ovVerts[:0], sc)
	for i := range fontVerts {
		fontVerts[i] = fontVerts[i][:0]
	}
	for _, lb := range sc.Labels {
		fam := lb.Font
		if fam > desktop.FontSerif {
			fam = desktop.FontMono
		}
		fontVerts[fam] = desktop.AppendFontLabel(fontVerts[fam], gl.FontUVsFor(fam), lb.X, lb.Y, lb.Size, lb.Content, toDesktopRGBA(parseColor(lb.Color)))
	}
	gl.SetOverlayVerts(ovVerts)
	gl.SetOverlayAddRuns(runs)
	for fam := range uint8(3) {
		gl.SetFontVertsFor(fam, fontVerts[fam])
	}
	gl.FlushAndSwap()
	return ovVerts, fontVerts
}

func runDesktopSessionLoop(sess *screenSession, cfg screenConfig, events *InboxValue) {
	defer close(sess.exited)
	defer func() {
		if r := recover(); r != nil {
			sess.setOpenResult(fmt.Errorf("screen session panic: %v", r))
		}
	}()

	win, err := desktop.OpenWindowErr(desktop.WindowConfig{
		Width:        cfg.width,
		Height:       cfg.height,
		Title:        cfg.title,
		TargetFPS:    float64(cfg.fps),
		UnlimitedFPS: cfg.unlimitedFPS,
		CursorLocked: cfg.cursorLocked,
	})
	if err != nil || win == nil {
		if err == nil {
			err = fmt.Errorf("failed to open desktop window")
		}
		sess.setOpenResult(err)
		select {
		case sess.stateCh <- screenFrameState{Status: "closed", Keys: []string{}}:
		default:
		}
		return
	}
	sess.setOpenResult(nil)
	defer win.Close()

	if icons, err := loadWindowIcons(); err == nil {
		win.SetIcons(icons)
	}

	gl := win.GL()
	var ovVerts []float32
	var fontVerts [3][]float32
	for {
		frameStart := time.Now()
		win.PumpEvents()
		emitWindowEvents(events, win.DrainEvents())
		snap := win.Snapshot()
		if snap.Status == "closed" || (events != nil && events.IsClosed()) {
			select {
			case sess.stateCh <- screenFrameState{Status: "closed", Keys: []string{}, MouseX: snap.MouseX, MouseY: snap.MouseY}:
			default:
			}
			return
		}

		var sc screenScene
		select {
		case <-sess.doneCh:
			return
		case s, ok := <-sess.sceneCh:
			if !ok {
				return
			}
			sc = s
		}

		ovVerts, fontVerts = renderSessionScene(gl, sc, ovVerts, fontVerts)
		win.PumpEvents()
		emitWindowEvents(events, win.DrainEvents())
		snap = win.Snapshot()
		select {
		case sess.stateCh <- screenFrameState{
			Status:    snap.Status,
			Key:       snap.Key,
			Keys:      snap.Keys,
			MouseX:    snap.MouseX,
			MouseY:    snap.MouseY,
			WheelX:    snap.WheelX,
			WheelY:    snap.WheelY,
			MouseDown: snap.MouseDown,
		}:
		case <-sess.doneCh:
			return
		}

		if !cfg.unlimitedFPS && cfg.fps > 0 {
			if elapsed := time.Since(frameStart); elapsed < time.Second/time.Duration(cfg.fps) {
				time.Sleep(time.Second/time.Duration(cfg.fps) - elapsed)
			}
		}
	}
}

func startScreenSession(cfg screenConfig, events *InboxValue) *screenSession {
	sess := &screenSession{
		sceneCh:   make(chan screenScene, 1),
		stateCh:   make(chan screenFrameState, 1),
		doneCh:    make(chan struct{}),
		exited:    make(chan struct{}),
		openReady: make(chan struct{}),
	}
	if events != nil {
		events.AddOnClose(sess.closeAsync)
	}
	run := func() {
		runDesktopSessionLoop(sess, cfg, events)
	}
	if MainThreadDispatch != nil {
		MainThreadDispatch(run)
	} else {
		go run()
	}
	return sess
}

func (s *screenSession) present(sc screenScene) screenFrameState {
	select {
	case <-s.exited:
		return screenFrameState{Status: "closed", Keys: []string{}}
	case s.sceneCh <- sc:
	}
	select {
	case state := <-s.stateCh:
		return state
	case <-s.exited:
		return screenFrameState{Status: "closed", Keys: []string{}}
	}
}

func (s *screenSession) closeAsync() {
	s.closeOnce.Do(func() {
		close(s.doneCh)
	})
}

func (s *screenSession) close() {
	s.closeAsync()
	select {
	case <-s.exited:
	case <-time.After(2 * time.Second):
	}
}

func parseHexColor(s string) (color.RGBA, bool) {
	hex := strings.TrimPrefix(strings.TrimSpace(s), "#")
	switch len(hex) {
	case 3:
		r, err1 := strconv.ParseUint(strings.Repeat(hex[0:1], 2), 16, 8)
		g, err2 := strconv.ParseUint(strings.Repeat(hex[1:2], 2), 16, 8)
		b, err3 := strconv.ParseUint(strings.Repeat(hex[2:3], 2), 16, 8)
		if err1 == nil && err2 == nil && err3 == nil {
			return color.RGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255}, true
		}
	case 6:
		v, err := strconv.ParseUint(hex, 16, 32)
		if err == nil {
			return color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}, true
		}
	case 8:
		v, err := strconv.ParseUint(hex, 16, 32)
		if err == nil {
			return color.RGBA{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: uint8(v)}, true
		}
	}
	return color.RGBA{}, false
}

func parseColor(name string) color.RGBA {
	trimmed := strings.TrimSpace(name)
	if strings.HasPrefix(trimmed, "#") {
		if c, ok := parseHexColor(trimmed); ok {
			return c
		}
	}
	switch strings.ToLower(trimmed) {
	case "black":
		return color.RGBA{R: 0, G: 0, B: 0, A: 255}
	case "white", "cream":
		if strings.ToLower(trimmed) == "cream" {
			return color.RGBA{R: 254, G: 243, B: 199, A: 255}
		}
		return color.RGBA{R: 255, G: 255, B: 255, A: 255}
	case "red", "crimson":
		return color.RGBA{R: 239, G: 68, B: 68, A: 255}
	case "blue":
		return color.RGBA{R: 59, G: 130, B: 246, A: 255}
	case "amber", "gold":
		return color.RGBA{R: 245, G: 158, B: 11, A: 255}
	case "emerald":
		return color.RGBA{R: 16, G: 185, B: 129, A: 255}
	case "slate":
		return color.RGBA{R: 30, G: 41, B: 59, A: 255}
	case "midnight", "navy":
		return color.RGBA{R: 15, G: 23, B: 42, A: 255}
	case "indigo":
		return color.RGBA{R: 49, G: 46, B: 129, A: 255}
	case "violet", "purple":
		return color.RGBA{R: 168, G: 85, B: 247, A: 255}
	case "green":
		return color.RGBA{R: 34, G: 197, B: 94, A: 255}
	case "yellow":
		return color.RGBA{R: 234, G: 179, B: 8, A: 255}
	case "cyan":
		return color.RGBA{R: 6, G: 182, B: 212, A: 255}
	case "orange":
		return color.RGBA{R: 249, G: 115, B: 22, A: 255}
	case "gray", "grey":
		return color.RGBA{R: 107, G: 114, B: 128, A: 255}
	case "silver":
		return color.RGBA{R: 203, G: 213, B: 225, A: 255}
	default:
		return color.RGBA{R: 0, G: 0, B: 0, A: 255}
	}
}

func isFilledField(fields map[string]Value) bool {
	if s, ok := fields["style"].(string); ok && strings.EqualFold(strings.TrimSpace(s), "outline") {
		return false
	}
	return true
}

func readBlendFields(fields map[string]Value) (float64, bool) {
	alpha := 1.0
	if a, ok := fields["alpha"].(float64); ok {
		alpha = a
	}
	add := false
	if b, ok := fields["blend"].(string); ok && b == "add" {
		add = true
	}
	return alpha, add
}

func recordToCircle(cr *RecordValue) screenCircle {
	alpha, add := readBlendFields(cr.Fields)
	c := screenCircle{Size: 20, Color: "red", Filled: isFilledField(cr.Fields), Stroke: 2, Alpha: alpha, Add: add}
	if v, ok := cr.Fields["x"].(float64); ok {
		c.X = v
	}
	if v, ok := cr.Fields["y"].(float64); ok {
		c.Y = v
	}
	if v, ok := cr.Fields["size"].(float64); ok {
		c.Size = v
	}
	if v, ok := cr.Fields["color"].(string); ok && v != "" {
		c.Color = v
	}
	if v, ok := cr.Fields["stroke"].(float64); ok && v > 0 {
		c.Stroke = v
	}
	return c
}

func recordToBox(br *RecordValue) screenBox {
	alpha, add := readBlendFields(br.Fields)
	b := screenBox{Width: 40, Height: 40, Color: "blue", Filled: isFilledField(br.Fields), Stroke: 2, Alpha: alpha, Add: add}
	if v, ok := br.Fields["x"].(float64); ok {
		b.X = v
	}
	if v, ok := br.Fields["y"].(float64); ok {
		b.Y = v
	}
	if v, ok := br.Fields["width"].(float64); ok {
		b.Width = v
	}
	if v, ok := br.Fields["height"].(float64); ok {
		b.Height = v
	}
	if v, ok := br.Fields["color"].(string); ok && v != "" {
		b.Color = v
	}
	if v, ok := br.Fields["stroke"].(float64); ok && v > 0 {
		b.Stroke = v
	}
	return b
}

func recordPoint2D(fields map[string]Value, key string) (float64, float64, bool) {
	if pr, ok := fields[key].(*RecordValue); ok && pr != nil {
		x, okX := pr.Fields["x"].(float64)
		y, okY := pr.Fields["y"].(float64)
		return x, y, okX || okY
	}
	return 0, 0, false
}

func recordToLine(lr *RecordValue) screenLine {
	alpha, add := readBlendFields(lr.Fields)
	l := screenLine{X2: 100, Y2: 100, Width: 2, Color: "#ffffff", Alpha: alpha, Add: add}
	if x, y, ok := recordPoint2D(lr.Fields, "start"); ok {
		l.X1, l.Y1 = x, y
	}
	if x, y, ok := recordPoint2D(lr.Fields, "finish"); ok {
		l.X2, l.Y2 = x, y
	}
	if v, ok := lr.Fields["width"].(float64); ok && v > 0 {
		l.Width = v
	}
	if v, ok := lr.Fields["color"].(string); ok && v != "" {
		l.Color = v
	}
	return l
}

func recordToTriangle(tr *RecordValue) screenTriangle {
	alpha, add := readBlendFields(tr.Fields)
	t := screenTriangle{X2: 50, Y2: 100, X3: 100, Color: "#ffffff", Filled: isFilledField(tr.Fields), Stroke: 2, Alpha: alpha, Add: add}
	if x, y, ok := recordPoint2D(tr.Fields, "start"); ok {
		t.X1, t.Y1 = x, y
	}
	if x, y, ok := recordPoint2D(tr.Fields, "middle"); ok {
		t.X2, t.Y2 = x, y
	}
	if x, y, ok := recordPoint2D(tr.Fields, "finish"); ok {
		t.X3, t.Y3 = x, y
	}
	if v, ok := tr.Fields["color"].(string); ok && v != "" {
		t.Color = v
	}
	if v, ok := tr.Fields["stroke"].(float64); ok && v > 0 {
		t.Stroke = v
	}
	return t
}

func parseFontFamilyByte(s string) uint8 {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "sans":
		return 1
	case "serif":
		return 2
	default:
		return 0
	}
}

func recordToLabel(lb *RecordValue) screenLabel {
	out := screenLabel{Size: 16, Color: "#ffffff"}
	if v, ok := lb.Fields["x"].(float64); ok {
		out.X = v
	}
	if v, ok := lb.Fields["y"].(float64); ok {
		out.Y = v
	}
	if v, ok := lb.Fields["content"].(string); ok {
		out.Content = v
	}
	if v, ok := lb.Fields["size"].(float64); ok && v > 0 {
		out.Size = v
	}
	if v, ok := lb.Fields["color"].(string); ok && v != "" {
		out.Color = v
	}
	if v, ok := lb.Fields["font"].(string); ok {
		out.Font = parseFontFamilyByte(v)
	}
	return out
}

func recordToScreenScene(rec *RecordValue) screenScene {
	sc := screenScene{Background: "black"}
	if rec == nil {
		return sc
	}
	if bg, ok := rec.Fields["background"].(string); ok && bg != "" {
		sc.Background = bg
	}
	if lv, isList := rec.Fields["circles"].(*SequenceValue); isList {
		lv.ForEach(func(_ int, item Value) bool {
			if cr, ok := item.(*RecordValue); ok {
				sc.Circles = append(sc.Circles, recordToCircle(cr))
			}
			return true
		})
	}
	if lv, isList := rec.Fields["boxes"].(*SequenceValue); isList {
		lv.ForEach(func(_ int, item Value) bool {
			if br, ok := item.(*RecordValue); ok {
				sc.Boxes = append(sc.Boxes, recordToBox(br))
			}
			return true
		})
	}
	if lv, isList := rec.Fields["lines"].(*SequenceValue); isList {
		lv.ForEach(func(_ int, item Value) bool {
			if lr, ok := item.(*RecordValue); ok {
				sc.Lines = append(sc.Lines, recordToLine(lr))
			}
			return true
		})
	}
	if lv, isList := rec.Fields["triangles"].(*SequenceValue); isList {
		lv.ForEach(func(_ int, item Value) bool {
			if tr, ok := item.(*RecordValue); ok {
				sc.Triangles = append(sc.Triangles, recordToTriangle(tr))
			}
			return true
		})
	}
	if lv, isList := rec.Fields["labels"].(*SequenceValue); isList {
		lv.ForEach(func(_ int, item Value) bool {
			if lb, ok := item.(*RecordValue); ok {
				sc.Labels = append(sc.Labels, recordToLabel(lb))
			}
			return true
		})
	}
	if lv, isList := rec.Fields["shapes"].(*SequenceValue); isList {
		lv.ForEach(func(_ int, item Value) bool {
			sr, ok := item.(*RecordValue)
			if !ok {
				return true
			}
			switch sr.TypeName {
			case "Circle":
				sc.Shapes = append(sc.Shapes, screenShape{kind: "circle", circle: recordToCircle(sr)})
			case "Box":
				sc.Shapes = append(sc.Shapes, screenShape{kind: "box", box: recordToBox(sr)})
			case "Line":
				sc.Shapes = append(sc.Shapes, screenShape{kind: "line", line: recordToLine(sr)})
			case "Triangle":
				sc.Shapes = append(sc.Shapes, screenShape{kind: "triangle", triangle: recordToTriangle(sr)})
			case "Label":
				sc.Shapes = append(sc.Shapes, screenShape{kind: "label", label: recordToLabel(sr)})
			}
			return true
		})
	}
	return sc
}

func (ev *Evaluator) execScreenOpen(args []Value, line, col int) error {
	winRec, ok := args[0].(*RecordValue)
	if !ok {
		return newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("screen_open requires a screen record as first argument, got %s", TypeName(args[0])), "")
	}
	events, ok := args[1].(*InboxValue)
	if !ok {
		return newError("TypeError", line, col, ev.source,
			fmt.Sprintf("screen_open requires an inbox as second argument, got %s", TypeName(args[1])),
			"Create an inbox with 'events = inbox of screen.event' first.")
	}

	cfg := parseScreenConfig(winRec)

	ev.rt.screenMu.Lock()
	oldSess := ev.rt.activeScreen
	ev.rt.activeScreen = nil
	ev.rt.screenEvents = events
	ev.rt.screenFrameCount = 0
	ev.rt.screenMu.Unlock()

	if oldSess != nil {
		oldSess.close()
	}

	if events.IsClosed() || ev.rt.isAborted() {
		return nil
	}

	if ev.headlessScreen {
		return nil
	}

	sess := startScreenSession(cfg, events)
	if err := sess.waitOpen(); err != nil {
		return newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("screen:open failed: %v", err),
			"Ensure a desktop display is available (DISPLAY/WAYLAND_DISPLAY on Linux) or build for the browser with 'ease build <file.ease> --target web'.")
	}
	ev.rt.screenMu.Lock()
	ev.rt.activeScreen = sess
	ev.rt.screenMu.Unlock()
	return nil
}

func (ev *Evaluator) execScreenPresent(args []Value, line, col int) (Value, error) {
	winRec, ok1 := args[0].(*RecordValue)
	sceneRec, ok2 := args[1].(*RecordValue)
	if !ok1 || !ok2 {
		return nil, newError("RuntimeError", line, col, ev.source, "screen_present requires (screen, scene) records", "")
	}

	if ev.headlessScreen {
		ev.rt.screenMu.Lock()
		ev.rt.screenFrameCount++
		frame := ev.rt.screenFrameCount
		events := ev.rt.screenEvents
		dbg := ev.rt.runDebug
		ev.rt.screenMu.Unlock()

		if dbg != nil {
			sc := recordToScreenScene(sceneRec)
			dbg.RecordAndWaitFrame(sc)
			return frameStateToRecordValue(dbg.NextHeadlessFrameState(events)), nil
		}

		if events == nil {
			// Legacy headless simulation for scenes without an event inbox.
			st := screenFrameState{Status: "open", Keys: []string{}}
			if frame == 1 {
				st.Key = "right"
				st.Keys = []string{"right"}
			} else {
				st.Status = "closed"
			}
			return frameStateToRecordValue(st), nil
		}

		if events.IsClosed() || ev.rt.isAborted() {
			return frameStateToRecordValue(screenFrameState{Status: "closed", Keys: []string{}}), nil
		}

		st := screenFrameState{Status: "open", Keys: []string{}}
		switch frame {
		case 1:
			st.Key = "right"
			st.Keys = []string{"right"}
			events.TryPut(newScreenEventRecord("key", "right", 0, 0))
		case 2:
			st.MouseX = 320
			st.MouseY = 240
			events.TryPut(newScreenEventRecord("click", "left", 320, 240))
		default:
			st.Status = "closed"
			events.TryPut(newScreenEventRecord("close", "", 0, 0))
			events.Close()
		}
		return frameStateToRecordValue(st), nil
	}

	cfg := parseScreenConfig(winRec)
	ev.rt.screenMu.Lock()
	sess := ev.rt.activeScreen
	dbg := ev.rt.runDebug
	ev.rt.screenMu.Unlock()
	if sess == nil {
		sess = startScreenSession(cfg, ev.rt.screenEvents)
		if err := sess.waitOpen(); err != nil {
			return nil, newError("RuntimeError", line, col, ev.source,
				fmt.Sprintf("screen:present failed: %v", err),
				"Ensure a desktop display is available (DISPLAY/WAYLAND_DISPLAY on Linux) or build for the browser with 'ease build <file.ease> --target web'.")
		}
		ev.rt.screenMu.Lock()
		ev.rt.activeScreen = sess
		ev.rt.screenMu.Unlock()
	}

	sc := recordToScreenScene(sceneRec)
	ev.rt.screenMu.Lock()
	if len(ev.rt.pendingTextures) > 0 {
		sc.Textures = append(sc.Textures, ev.rt.pendingTextures...)
		ev.rt.pendingTextures = nil
	}
	ev.rt.screenMu.Unlock()
	st := sess.present(sc)
	if dbg != nil {
		dbg.RecordAndWaitFrame(sc)
		st = dbg.OverlayInput(st)
	}
	if st.Keys == nil {
		st.Keys = []string{}
	}
	return frameStateToRecordValue(st), nil
}

func appendRecordToScene(sc *screenScene, sr *RecordValue, line, col int, src string) error {
	if sr == nil {
		return nil
	}
	switch sr.TypeName {
	case "Circle":
		sc.Shapes = append(sc.Shapes, screenShape{kind: "circle", circle: recordToCircle(sr)})
	case "Box":
		sc.Shapes = append(sc.Shapes, screenShape{kind: "box", box: recordToBox(sr)})
	case "Line":
		sc.Shapes = append(sc.Shapes, screenShape{kind: "line", line: recordToLine(sr)})
	case "Triangle":
		sc.Shapes = append(sc.Shapes, screenShape{kind: "triangle", triangle: recordToTriangle(sr)})
	case "Label":
		sc.Shapes = append(sc.Shapes, screenShape{kind: "label", label: recordToLabel(sr)})
	default:
		return newError(
			"RuntimeError",
			line,
			col,
			src,
			fmt.Sprintf("screen:draw cannot draw %s", sr.TypeName),
			"Pass a screen.box, circle, line, triangle, label, or a list of them.",
		)
	}
	return nil
}

func frameStateToRecordValue(st screenFrameState) *RecordValue {
	keyElems := make([]Value, len(st.Keys))
	for i, k := range st.Keys {
		keyElems[i] = k
	}
	return &RecordValue{
		TypeName: "FrameState",
		Fields: map[string]Value{
			"status":     st.Status,
			"key":        st.Key,
			"keys":       NewSequence("text", keyElems...),
			"mouse_x":    float64(st.MouseX),
			"mouse_y":    float64(st.MouseY),
			"wheel_x":    st.WheelX,
			"wheel_y":    st.WheelY,
			"mouse_down": float64(st.MouseDown),
		},
		Order: []string{"status", "key", "keys", "mouse_x", "mouse_y", "wheel_x", "wheel_y", "mouse_down"},
		Allowed: map[string][]Value{
			"status": {"open", "closed"},
		},
	}
}

func (ev *Evaluator) ensureScreenSession(winRec *RecordValue) (*screenSession, error) {
	cfg := parseScreenConfig(winRec)
	ev.rt.screenMu.Lock()
	sess := ev.rt.activeScreen
	ev.rt.screenMu.Unlock()
	if sess == nil {
		sess = startScreenSession(cfg, ev.rt.screenEvents)
		if err := sess.waitOpen(); err != nil {
			return nil, err
		}
		ev.rt.screenMu.Lock()
		ev.rt.activeScreen = sess
		ev.rt.screenMu.Unlock()
	}
	return sess, nil
}

func (ev *Evaluator) execScreenClear(args []Value, line, col int) error {
	winRec, ok := args[0].(*RecordValue)
	if !ok {
		return newError("RuntimeError", line, col, ev.source, "screen:clear requires a screen record as first argument", "")
	}
	bgColor, ok := args[1].(string)
	if !ok {
		return newError("RuntimeError", line, col, ev.source, "screen:clear requires a text color as second argument", "")
	}
	if !ev.headlessScreen {
		if _, err := ev.ensureScreenSession(winRec); err != nil {
			return newError("RuntimeError", line, col, ev.source,
				fmt.Sprintf("screen:clear failed: %v", err),
				"Ensure a desktop display is available (DISPLAY/WAYLAND_DISPLAY on Linux) or build for the browser with 'ease build <file.ease> --target web'.")
		}
	}
	ev.rt.screenMu.Lock()
	ev.rt.pendingScene = screenScene{Background: bgColor}
	ev.rt.hasPendingScene = true
	ev.rt.screenMu.Unlock()
	return nil
}

func (ev *Evaluator) execScreenDraw(args []Value, line, col int) error {
	winRec, ok := args[0].(*RecordValue)
	if !ok {
		return newError("RuntimeError", line, col, ev.source, "screen:draw requires a screen record as first argument", "")
	}
	if !ev.headlessScreen {
		if _, err := ev.ensureScreenSession(winRec); err != nil {
			return newError("RuntimeError", line, col, ev.source,
				fmt.Sprintf("screen:draw failed: %v", err),
				"Ensure a desktop display is available (DISPLAY/WAYLAND_DISPLAY on Linux) or build for the browser with 'ease build <file.ease> --target web'.")
		}
	}
	ev.rt.screenMu.Lock()
	if !ev.rt.hasPendingScene {
		ev.rt.pendingScene = screenScene{Background: "#000000"}
		ev.rt.hasPendingScene = true
	}
	switch item := args[1].(type) {
	case *RecordValue:
		if err := appendRecordToScene(&ev.rt.pendingScene, item, line, col, ev.source); err != nil {
			ev.rt.screenMu.Unlock()
			return err
		}
	case *SequenceValue:
		for i := 0; i < item.Len(); i++ {
			el := item.At(i)
			sr, ok := el.(*RecordValue)
			if !ok {
				ev.rt.screenMu.Unlock()
				return newError("RuntimeError", line, col, ev.source, fmt.Sprintf("screen:draw sequence contains non-drawable %s", TypeName(el)), "")
			}
			if err := appendRecordToScene(&ev.rt.pendingScene, sr, line, col, ev.source); err != nil {
				ev.rt.screenMu.Unlock()
				return err
			}
		}
	default:
		ev.rt.screenMu.Unlock()
		return newError("RuntimeError", line, col, ev.source, fmt.Sprintf("screen:draw requires a drawable record or list, got %s", TypeName(args[1])), "")
	}
	ev.rt.screenMu.Unlock()
	return nil
}

func (ev *Evaluator) execScreenBlit(args []Value, line, col int) error {
	winRec, ok := args[0].(*RecordValue)
	if !ok {
		return newError("RuntimeError", line, col, ev.source, "screen:blit requires a screen record as first argument", "")
	}
	gv, ok := args[1].(*GridValue)
	if !ok || gv == nil {
		return newError("RuntimeError", line, col, ev.source, "screen:blit requires a grid of packed RGB numbers as second argument", "")
	}
	if ev.headlessScreen && ev.rt.runDebug == nil {
		return nil
	}
	w, h := gv.Width, gv.Height
	pix := make([]byte, w*h*4)
	i := 0
	for y := 1; y <= h; y++ {
		for x := 1; x <= w; x++ {
			v, _ := gv.At(x, y)
			rgb := 0
			if fv, isNum := v.(float64); isNum && !math.IsNaN(fv) {
				rgb = int(fv)
			}
			pix[i] = byte((rgb >> 16) & 0xff)
			pix[i+1] = byte((rgb >> 8) & 0xff)
			pix[i+2] = byte(rgb & 0xff)
			pix[i+3] = 255
			i += 4
		}
	}
	ev.rt.screenMu.Lock()
	if !ev.rt.hasPendingScene {
		ev.rt.pendingScene = screenScene{Background: "#000000"}
		ev.rt.hasPendingScene = true
	}
	ev.rt.pendingScene.Blit = &screenBlit{Width: w, Height: h, Pixels: pix}
	if !ev.headlessScreen && ev.rt.activeScreen == nil {
		ev.rt.activeScreen = startScreenSession(parseScreenConfig(winRec), ev.rt.screenEvents)
	}
	ev.rt.screenMu.Unlock()
	return nil
}

func (ev *Evaluator) execScreenShow(args []Value, line, col int) (Value, error) {
	winRec, ok := args[0].(*RecordValue)
	if !ok {
		return nil, newError("RuntimeError", line, col, ev.source, "screen:show requires a screen record as argument", "")
	}

	if ev.headlessScreen {
		ev.rt.screenMu.Lock()
		ev.rt.screenFrameCount++
		frame := ev.rt.screenFrameCount
		events := ev.rt.screenEvents
		sc := ev.rt.pendingScene
		if !ev.rt.hasPendingScene {
			sc = screenScene{Background: "#000000"}
		}
		dbg := ev.rt.runDebug
		ev.rt.pendingScene = screenScene{Background: "#000000"}
		ev.rt.hasPendingScene = false
		ev.rt.screenMu.Unlock()

		if dbg != nil {
			dbg.RecordAndWaitFrame(sc)
			return frameStateToRecordValue(dbg.NextHeadlessFrameState(events)), nil
		}

		if events != nil && (events.IsClosed() || ev.rt.isAborted()) {
			return frameStateToRecordValue(screenFrameState{Status: "closed", Keys: []string{}}), nil
		}
		st := screenFrameState{Status: "open", Keys: []string{}}
		switch frame {
		case 1:
			st.Key = "right"
			st.Keys = []string{"right"}
			if events != nil {
				events.TryPut(newScreenEventRecord("key", "right", 0, 0))
			}
		case 2:
			st.MouseX = 320
			st.MouseY = 240
			if events != nil {
				events.TryPut(newScreenEventRecord("click", "left", 320, 240))
			}
		default:
			st.Status = "closed"
			if events != nil {
				events.TryPut(newScreenEventRecord("close", "", 0, 0))
				events.Close()
			}
		}
		return frameStateToRecordValue(st), nil
	}

	sess, err := ev.ensureScreenSession(winRec)
	if err != nil {
		return nil, newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("screen:show failed: %v", err),
			"Ensure a desktop display is available (DISPLAY/WAYLAND_DISPLAY on Linux) or build for the browser with 'ease build <file.ease> --target web'.")
	}
	ev.rt.screenMu.Lock()
	sc := ev.rt.pendingScene
	if !ev.rt.hasPendingScene {
		sc = screenScene{Background: "#000000"}
	}
	if len(ev.rt.pendingTextures) > 0 {
		sc.Textures = append(sc.Textures, ev.rt.pendingTextures...)
		ev.rt.pendingTextures = nil
	}
	dbg := ev.rt.runDebug
	ev.rt.pendingScene = screenScene{Background: "#000000"}
	ev.rt.hasPendingScene = false
	ev.rt.screenMu.Unlock()

	st := sess.present(sc)
	if dbg != nil {
		dbg.RecordAndWaitFrame(sc)
		st = dbg.OverlayInput(st)
	}
	if st.Keys == nil {
		st.Keys = []string{}
	}
	return frameStateToRecordValue(st), nil
}
