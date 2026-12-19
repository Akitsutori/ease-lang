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

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/gofont/gomono"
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

// MainThreadDispatch schedules a blocking UI loop (such as ebiten.RunGame)
// on the locked OS main thread when invoked from main.go.
var MainThreadDispatch func(fn func())

var (
	defaultLabelFace text.Face = text.NewGoXFace(basicfont.Face7x13)
	labelFontOnce    sync.Once
	labelFontSource  *text.GoTextFaceSource
	labelFaceMu      sync.Mutex
	labelFaceCache   = map[float64]text.Face{}
)

func getLabelFace(size float64) text.Face {
	if size <= 0 {
		size = 16
	}
	labelFontOnce.Do(func() {
		src, err := text.NewGoTextFaceSource(bytes.NewReader(gomono.TTF))
		if err == nil {
			labelFontSource = src
		}
	})
	if labelFontSource == nil {
		return defaultLabelFace
	}
	labelFaceMu.Lock()
	defer labelFaceMu.Unlock()
	if f, ok := labelFaceCache[size]; ok {
		return f
	}
	f := &text.GoTextFace{
		Source: labelFontSource,
		Size:   size,
	}
	labelFaceCache[size] = f
	return f
}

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
}

type screenBox struct {
	X      float64
	Y      float64
	Width  float64
	Height float64
	Color  string
	Filled bool
	Stroke float64
}

type screenLine struct {
	X1    float64
	Y1    float64
	X2    float64
	Y2    float64
	Width float64
	Color string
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
}

type screenLabel struct {
	X       float64
	Y       float64
	Content string
	Size    float64
	Color   string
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
	Depth  []float64
}

type screenScene struct {
	Background string
	Blit       *screenBlit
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

type screenGame struct {
	width     int
	height    int
	sceneCh   chan screenScene
	stateCh   chan screenFrameState
	doneCh    chan struct{}
	events    *InboxValue
	current   screenScene
	mu        sync.Mutex
	closed    bool
	hasCursor    bool
	cursorLocked bool
	lastMX       int
	lastMY       int
	wheelX       float64
	wheelY       float64
	blitImg      *ebiten.Image
	blitW        int
	blitH        int
}

func (g *screenGame) emitEvent(kind, key string, x, y int) {
	if g.events == nil {
		return
	}
	g.events.TryPut(newScreenEventRecord(kind, key, x, y))
}

func ebitenKeyName(k ebiten.Key) string {
	switch k {
	case ebiten.KeyArrowLeft:
		return "left"
	case ebiten.KeyArrowRight:
		return "right"
	case ebiten.KeyArrowUp:
		return "up"
	case ebiten.KeyArrowDown:
		return "down"
	case ebiten.KeyEscape:
		return "escape"
	case ebiten.KeySpace:
		return "space"
	case ebiten.KeyEnter, ebiten.KeyNumpadEnter:
		return "enter"
	case ebiten.KeyTab:
		return "tab"
	case ebiten.KeyBackspace:
		return "backspace"
	}
	if k >= ebiten.KeyA && k <= ebiten.KeyZ {
		return string(rune('a' + (k - ebiten.KeyA)))
	}
	if k >= ebiten.Key0 && k <= ebiten.Key9 {
		return string(rune('0' + (k - ebiten.Key0)))
	}
	return ""
}

func ebitenPressedKeys() []string {
	keys := []string{}
	fixed := []ebiten.Key{
		ebiten.KeyArrowRight,
		ebiten.KeyArrowLeft,
		ebiten.KeyArrowUp,
		ebiten.KeyArrowDown,
		ebiten.KeySpace,
		ebiten.KeyEnter,
		ebiten.KeyNumpadEnter,
		ebiten.KeyEscape,
		ebiten.KeyTab,
		ebiten.KeyBackspace,
	}
	seen := make(map[string]bool, 8)
	addKey := func(k ebiten.Key) {
		if ebiten.IsKeyPressed(k) {
			if name := ebitenKeyName(k); name != "" && !seen[name] {
				seen[name] = true
				keys = append(keys, name)
			}
		}
	}
	for _, k := range fixed {
		addKey(k)
	}
	for k := ebiten.KeyA; k <= ebiten.KeyZ; k++ {
		addKey(k)
	}
	for k := ebiten.Key0; k <= ebiten.Key9; k++ {
		addKey(k)
	}
	return keys
}

func (g *screenGame) Update() error {
	if ebiten.IsWindowBeingClosed() || (g.events != nil && g.events.IsClosed()) {
		mx, my := ebiten.CursorPosition()
		g.mu.Lock()
		alreadyClosed := g.closed
		g.closed = true
		g.mu.Unlock()
		if !alreadyClosed {
			select {
			case <-g.sceneCh:
			default:
			}
			if g.cursorLocked {
		if ebiten.IsFocused() {
			if ebiten.CursorMode() != ebiten.CursorModeCaptured {
				ebiten.SetCursorMode(ebiten.CursorModeCaptured)
			}
		} else {
			if ebiten.CursorMode() != ebiten.CursorModeVisible {
				ebiten.SetCursorMode(ebiten.CursorModeVisible)
			}
		}
	}

	wx, wy := ebiten.Wheel()
	g.wheelX += wx
	g.wheelY += wy

	if g.events != nil {
				g.emitEvent("close", "", mx, my)
				g.events.Close()
			}
			select {
			case g.stateCh <- screenFrameState{
				Status: "closed",
				Key:    "",
				Keys:   []string{},
				MouseX: mx,
				MouseY: my,
			}:
			default:
			}
		}
		return ebiten.Termination
	}

	select {
	case <-g.doneCh:
		g.mu.Lock()
		g.closed = true
		g.mu.Unlock()
		return ebiten.Termination
	default:
	}

	if g.cursorLocked {
		if ebiten.IsFocused() {
			if ebiten.CursorMode() != ebiten.CursorModeCaptured {
				ebiten.SetCursorMode(ebiten.CursorModeCaptured)
			}
		} else {
			if ebiten.CursorMode() != ebiten.CursorModeVisible {
				ebiten.SetCursorMode(ebiten.CursorModeVisible)
			}
		}
	}

	wx, wy := ebiten.Wheel()
	g.wheelX += wx
	g.wheelY += wy

	if g.events != nil {
		mx, my := ebiten.CursorPosition()
		for _, k := range inpututil.AppendJustPressedKeys(nil) {
			if name := ebitenKeyName(k); name != "" {
				g.emitEvent("key", name, mx, my)
				g.emitEvent("key_down", name, mx, my)
			}
		}
		for _, k := range inpututil.AppendJustReleasedKeys(nil) {
			if name := ebitenKeyName(k); name != "" {
				g.emitEvent("key_up", name, mx, my)
			}
		}
		mouseButtons := []struct {
			btn  ebiten.MouseButton
			name string
		}{
			{ebiten.MouseButtonLeft, "left"},
			{ebiten.MouseButtonRight, "right"},
			{ebiten.MouseButtonMiddle, "middle"},
		}
		for _, mb := range mouseButtons {
			if inpututil.IsMouseButtonJustPressed(mb.btn) {
				if mb.btn == ebiten.MouseButtonLeft {
					g.emitEvent("click", mb.name, mx, my)
				}
				g.emitEvent("mouse_down", mb.name, mx, my)
			}
			if inpututil.IsMouseButtonJustReleased(mb.btn) {
				g.emitEvent("mouse_up", mb.name, mx, my)
			}
		}
		if wx != 0 || wy != 0 {
			g.emitEvent("wheel", "", int(math.Round(wx)), int(math.Round(wy)))
		}
		if g.hasCursor && (mx != g.lastMX || my != g.lastMY) {
			g.emitEvent("move", "", mx, my)
		}
		g.hasCursor = true
		g.lastMX = mx
		g.lastMY = my
	}

	select {
	case <-g.doneCh:
		g.mu.Lock()
		g.closed = true
		g.mu.Unlock()
		return ebiten.Termination
	case sc, ok := <-g.sceneCh:
		if !ok {
			return ebiten.Termination
		}
		g.mu.Lock()
		g.current = sc
		g.mu.Unlock()

		heldKeys := ebitenPressedKeys()
		key := ""
		if len(heldKeys) > 0 {
			key = heldKeys[0]
		}
		mx, my := ebiten.CursorPosition()
		curWX, curWY := g.wheelX, g.wheelY
		g.wheelX = 0
		g.wheelY = 0
		md := 0
		if ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
			md = 1
		}
		select {
		case g.stateCh <- screenFrameState{
			Status:    "open",
			Key:       key,
			Keys:      heldKeys,
			MouseX:    mx,
			MouseY:    my,
			WheelX:    curWX,
			WheelY:    curWY,
			MouseDown: md,
		}:
		case <-g.doneCh:
			return ebiten.Termination
		}
	default:
	}
	return nil
}

func drawBox(img *ebiten.Image, b screenBox) {
	clr := parseColor(b.Color)
	if b.Filled {
		vector.FillRect(img, float32(b.X), float32(b.Y), float32(b.Width), float32(b.Height), clr, false)
		return
	}
	sw := float32(b.Stroke)
	if sw <= 0 {
		sw = 2
	}
	vector.StrokeRect(img, float32(b.X), float32(b.Y), float32(b.Width), float32(b.Height), sw, clr, false)
}

func drawCircle(img *ebiten.Image, c screenCircle) {
	clr := parseColor(c.Color)
	if c.Filled {
		vector.FillCircle(img, float32(c.X), float32(c.Y), float32(c.Size), clr, true)
		return
	}
	sw := float32(c.Stroke)
	if sw <= 0 {
		sw = 2
	}
	vector.StrokeCircle(img, float32(c.X), float32(c.Y), float32(c.Size), sw, clr, true)
}

func drawLine(img *ebiten.Image, l screenLine) {
	w := float32(l.Width)
	if w <= 0 {
		w = 2
	}
	vector.StrokeLine(img, float32(l.X1), float32(l.Y1), float32(l.X2), float32(l.Y2), w, parseColor(l.Color), true)
}

func drawTriangle(img *ebiten.Image, tr screenTriangle) {
	var p vector.Path
	p.MoveTo(float32(tr.X1), float32(tr.Y1))
	p.LineTo(float32(tr.X2), float32(tr.Y2))
	p.LineTo(float32(tr.X3), float32(tr.Y3))
	p.Close()

	var dpo vector.DrawPathOptions
	dpo.AntiAlias = true
	dpo.ColorScale.ScaleWithColor(parseColor(tr.Color))

	if tr.Filled {
		vector.FillPath(img, &p, &vector.FillOptions{}, &dpo)
		return
	}
	sw := float32(tr.Stroke)
	if sw <= 0 {
		sw = 2
	}
	vector.StrokePath(img, &p, &vector.StrokeOptions{Width: sw, LineJoin: vector.LineJoinMiter}, &dpo)
}

func drawLabel(img *ebiten.Image, lb screenLabel) {
	if lb.Content == "" {
		return
	}
	size := lb.Size
	if size <= 0 {
		size = 16
	}
	op := &text.DrawOptions{}
	face := getLabelFace(size)
	if face == defaultLabelFace {
		scale := size / 13.0
		op.GeoM.Scale(scale, scale)
	}
	op.GeoM.Translate(lb.X, lb.Y)
	op.ColorScale.ScaleWithColor(parseColor(lb.Color))
	text.Draw(img, lb.Content, face, op)
}

func (g *screenGame) Draw(img *ebiten.Image) {
	g.mu.Lock()
	sc := g.current
	g.mu.Unlock()

	if sc.Blit != nil && sc.Blit.Width > 0 && sc.Blit.Height > 0 && len(sc.Blit.Pixels) == sc.Blit.Width*sc.Blit.Height*4 {
		if g.blitImg == nil || g.blitW != sc.Blit.Width || g.blitH != sc.Blit.Height {
			g.blitImg = ebiten.NewImage(sc.Blit.Width, sc.Blit.Height)
			g.blitW = sc.Blit.Width
			g.blitH = sc.Blit.Height
		}
		g.blitImg.WritePixels(sc.Blit.Pixels)
		sw := float64(img.Bounds().Dx()) / float64(sc.Blit.Width)
		sh := float64(img.Bounds().Dy()) / float64(sc.Blit.Height)
		op := &ebiten.DrawImageOptions{}
		op.GeoM.Scale(sw, sh)
		img.DrawImage(g.blitImg, op)
	} else {
		img.Fill(parseColor(sc.Background))
	}

	for _, b := range sc.Boxes {
		drawBox(img, b)
	}
	for _, tr := range sc.Triangles {
		drawTriangle(img, tr)
	}
	for _, l := range sc.Lines {
		drawLine(img, l)
	}
	for _, c := range sc.Circles {
		drawCircle(img, c)
	}
	for _, sh := range sc.Shapes {
		switch sh.kind {
		case "box":
			drawBox(img, sh.box)
		case "triangle":
			drawTriangle(img, sh.triangle)
		case "line":
			drawLine(img, sh.line)
		case "circle":
			drawCircle(img, sh.circle)
		case "label":
			drawLabel(img, sh.label)
		}
	}
	for _, lb := range sc.Labels {
		drawLabel(img, lb)
	}
}

func (g *screenGame) Layout(outsideWidth, outsideHeight int) (int, int) {
	return g.width, g.height
}

type screenSession struct {
	game      *screenGame
	exited    chan struct{}
	closeOnce sync.Once
}

func startScreenSession(cfg screenConfig, events *InboxValue) *screenSession {
	g := &screenGame{
		width:        cfg.width,
		height:       cfg.height,
		cursorLocked: cfg.cursorLocked,
		sceneCh:      make(chan screenScene, 1),
		stateCh:      make(chan screenFrameState, 1),
		doneCh:       make(chan struct{}),
		events:       events,
		current:      screenScene{Background: "black"},
	}
	sess := &screenSession{
		game:   g,
		exited: make(chan struct{}),
	}
	if events != nil {
		events.AddOnClose(sess.closeAsync)
	}

	run := func() {
		defer close(sess.exited)
		defer func() {
			_ = recover()
		}()
		ebiten.SetWindowSize(cfg.width, cfg.height)
		ebiten.SetWindowTitle(cfg.title)
		if icons, err := loadWindowIcons(); err == nil {
			ebiten.SetWindowIcon(icons)
		}
		ebiten.SetWindowClosingHandled(true)
		if cfg.unlimitedFPS {
			ebiten.SetVsyncEnabled(false)
			ebiten.SetTPS(ebiten.SyncWithFPS)
		} else {
			ebiten.SetVsyncEnabled(true)
			ebiten.SetTPS(cfg.fps)
		}
		if cfg.cursorLocked {
			ebiten.SetCursorMode(ebiten.CursorModeCaptured)
			defer ebiten.SetCursorMode(ebiten.CursorModeVisible)
		}
		_ = ebiten.RunGame(g)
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
	case s.game.sceneCh <- sc:
	}
	select {
	case state := <-s.game.stateCh:
		return state
	case <-s.exited:
		return screenFrameState{Status: "closed", Keys: []string{}}
	}
}

func (s *screenSession) closeAsync() {
	s.closeOnce.Do(func() {
		close(s.game.doneCh)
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

func recordToCircle(cr *RecordValue) screenCircle {
	c := screenCircle{Size: 20, Color: "red", Filled: isFilledField(cr.Fields), Stroke: 2}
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
	b := screenBox{Width: 40, Height: 40, Color: "blue", Filled: isFilledField(br.Fields), Stroke: 2}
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
	l := screenLine{X2: 100, Y2: 100, Width: 2, Color: "#ffffff"}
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
	t := screenTriangle{X2: 50, Y2: 100, X3: 100, Color: "#ffffff", Filled: isFilledField(tr.Fields), Stroke: 2}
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
	if sess == nil {
		sess = startScreenSession(cfg, ev.rt.screenEvents)
		ev.rt.activeScreen = sess
	}
	dbg := ev.rt.runDebug
	ev.rt.screenMu.Unlock()

	sc := recordToScreenScene(sceneRec)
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

func (ev *Evaluator) ensureScreenSession(winRec *RecordValue) *screenSession {
	cfg := parseScreenConfig(winRec)
	ev.rt.screenMu.Lock()
	sess := ev.rt.activeScreen
	if sess == nil {
		sess = startScreenSession(cfg, ev.rt.screenEvents)
		ev.rt.activeScreen = sess
	}
	ev.rt.screenMu.Unlock()
	return sess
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
		ev.ensureScreenSession(winRec)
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
		ev.ensureScreenSession(winRec)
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

	sess := ev.ensureScreenSession(winRec)
	ev.rt.screenMu.Lock()
	sc := ev.rt.pendingScene
	if !ev.rt.hasPendingScene {
		sc = screenScene{Background: "#000000"}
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
