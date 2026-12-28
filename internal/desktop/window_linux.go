//go:build linux

package desktop

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	x11OpCreateWindow       = 1
	x11OpMapWindow          = 8
	x11OpInternAtom         = 16
	x11OpChangeProperty     = 18
	x11OpCreateGC           = 55
	x11OpPutImage           = 72
	x11OpGetKeyboardMapping = 101
	x11OpDestroyWindow      = 4
	x11OpFreeGC             = 60

	x11EventKeyPress        = 2
	x11EventKeyRelease      = 3
	x11EventButtonPress     = 4
	x11EventButtonRelease   = 5
	x11EventMotionNotify    = 6
	x11EventFocusOut        = 10
	x11EventExpose          = 12
	x11EventConfigureNotify = 22
	x11EventClientMessage   = 33

	x11PropModeReplace = 0
	x11AtomString      = 31
	x11AtomAtom        = 4
	x11AtomWMName      = 39

	x11EventMask = (1 << 0) | // KeyPress
		(1 << 1) | // KeyRelease
		(1 << 2) | // ButtonPress
		(1 << 3) | // ButtonRelease
		(1 << 6) | // PointerMotion
		(1 << 15) | // Exposure
		(1 << 17) | // StructureNotify
		(1 << 21) // FocusChange

	x11FormatZPixmap = 2
	x11ClassInputOut = 1
)

func x11Pad(n int) int {
	return (4 - (n % 4)) % 4
}

func x11WriteString(buf *bytes.Buffer, s string) {
	buf.WriteString(s)
	for range x11Pad(len(s)) {
		buf.WriteByte(0)
	}
}

func parseDisplayAddr(display string) (network, address string, displayNum string, err error) {
	if display == "" {
		return "", "", "", errors.New("DISPLAY is not set")
	}
	if strings.HasPrefix(display, "/") {
		return "unix", display, "0", nil
	}
	colon := strings.LastIndex(display, ":")
	if colon < 0 {
		return "", "", "", fmt.Errorf("invalid DISPLAY %q", display)
	}
	host := display[:colon]
	rest := display[colon+1:]
	if dot := strings.IndexByte(rest, '.'); dot >= 0 {
		rest = rest[:dot]
	}
	num, err := strconv.Atoi(rest)
	if err != nil || num < 0 {
		return "", "", "", fmt.Errorf("invalid DISPLAY number in %q", display)
	}
	numStr := strconv.Itoa(num)
	if host == "" || host == "unix" {
		return "unix", "/tmp/.X11-unix/X" + numStr, numStr, nil
	}
	return "tcp", net.JoinHostPort(host, strconv.Itoa(6000+num)), numStr, nil
}

func readXAuthority(displayNum string) (proto, cookie []byte) {
	path := os.Getenv("XAUTHORITY")
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, nil
		}
		path = filepath.Join(home, ".Xauthority")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil
	}
	hostname, _ := os.Hostname()
	r := bytes.NewReader(data)
	readField := func() ([]byte, bool) {
		var n uint16
		if err := binary.Read(r, binary.BigEndian, &n); err != nil {
			return nil, false
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return nil, false
		}
		return b, true
	}
	for r.Len() > 0 {
		var family uint16
		if err := binary.Read(r, binary.BigEndian, &family); err != nil {
			break
		}
		addr, ok1 := readField()
		num, ok2 := readField()
		name, ok3 := readField()
		val, ok4 := readField()
		if !ok1 || !ok2 || !ok3 || !ok4 {
			break
		}
		if len(num) > 0 && string(num) != displayNum {
			continue
		}
		// Match local (256), wildcard (65535), or matching hostname.
		if family == 256 || family == 65535 || string(addr) == hostname || len(addr) == 0 {
			return name, val
		}
		if proto == nil {
			proto, cookie = name, val
		}
	}
	return proto, cookie
}

type x11Conn struct {
	conn           net.Conn
	mu             sync.Mutex
	seq            uint16
	ridBase        uint32
	ridMask        uint32
	ridNext        uint32
	root           uint32
	rootVisual     uint32
	rootDepth      uint8
	maxReqBytes    int
	minKeycode     uint8
	maxKeycode     uint8
	keysymsPerCode int
	keysyms        []uint32
}

func dialX11() (*x11Conn, error) {
	display := os.Getenv("DISPLAY")
	network, addr, dispNum, err := parseDisplayAddr(display)
	if err != nil {
		if wayland := os.Getenv("WAYLAND_DISPLAY"); wayland != "" {
			return nil, fmt.Errorf("no X11 DISPLAY set (WAYLAND_DISPLAY=%s found; enable XWayland/DISPLAY or build for the browser with --target web)", wayland)
		}
		return nil, fmt.Errorf("no graphical display available: %w (set DISPLAY or build for the browser with --target web)", err)
	}
	conn, err := net.DialTimeout(network, addr, 3*time.Second)
	if err != nil {
		return nil, fmt.Errorf("cannot connect to X11 display %q (%s): %w", display, addr, err)
	}

	authName, authData := readXAuthority(dispNum)
	var hs bytes.Buffer
	hs.WriteByte('l') // little-endian
	hs.WriteByte(0)
	_ = binary.Write(&hs, binary.LittleEndian, uint16(11))
	_ = binary.Write(&hs, binary.LittleEndian, uint16(0))
	_ = binary.Write(&hs, binary.LittleEndian, uint16(len(authName)))
	_ = binary.Write(&hs, binary.LittleEndian, uint16(len(authData)))
	_ = binary.Write(&hs, binary.LittleEndian, uint16(0))
	x11WriteString(&hs, string(authName))
	hs.Write(authData)
	for range x11Pad(len(authData)) {
		hs.WriteByte(0)
	}
	if _, err := conn.Write(hs.Bytes()); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("X11 handshake write failed: %w", err)
	}

	var hdr [8]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("X11 handshake read failed: %w", err)
	}
	addLen := int(binary.LittleEndian.Uint16(hdr[6:8])) * 4
	body := make([]byte, addLen)
	if _, err := io.ReadFull(conn, body); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("X11 handshake body failed: %w", err)
	}
	if hdr[0] != 1 {
		_ = conn.Close()
		reasonLen := int(hdr[1])
		if reasonLen > len(body) {
			reasonLen = len(body)
		}
		return nil, fmt.Errorf("X11 connection refused: %s", string(body[:reasonLen]))
	}
	if len(body) < 32 {
		_ = conn.Close()
		return nil, errors.New("X11 handshake response truncated")
	}

	ridBase := binary.LittleEndian.Uint32(body[4:8])
	ridMask := binary.LittleEndian.Uint32(body[8:12])
	maxReq := int(binary.LittleEndian.Uint16(body[18:20])) * 4
	if maxReq <= 0 {
		maxReq = 65536
	}
	vendorLen := int(binary.LittleEndian.Uint16(body[16:18]))
	numFormats := int(body[21])
	minKeycode := body[26]
	maxKeycode := body[27]

	screenOff := 32 + vendorLen + x11Pad(vendorLen) + numFormats*8
	if len(body) < screenOff+40 {
		_ = conn.Close()
		return nil, errors.New("X11 screen info truncated")
	}
	root := binary.LittleEndian.Uint32(body[screenOff : screenOff+4])
	rootVisual := binary.LittleEndian.Uint32(body[screenOff+32 : screenOff+36])
	rootDepth := body[screenOff+38]

	xc := &x11Conn{
		conn:        conn,
		ridBase:     ridBase,
		ridMask:     ridMask,
		root:        root,
		rootVisual:  rootVisual,
		rootDepth:   rootDepth,
		maxReqBytes: maxReq,
		minKeycode:  minKeycode,
		maxKeycode:  maxKeycode,
	}
	xc.loadKeyboardMapping()
	return xc, nil
}

func (x *x11Conn) allocID() uint32 {
	x.mu.Lock()
	defer x.mu.Unlock()
	id := x.ridBase | (x.ridNext & x.ridMask)
	x.ridNext++
	return id
}

func (x *x11Conn) writeReq(b []byte) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.seq++
	_, err := x.conn.Write(b)
	return err
}

func (x *x11Conn) readReplyFor(seq uint16, pendingEvents *[][]byte) ([]byte, error) {
	_ = x.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	defer func() { _ = x.conn.SetReadDeadline(time.Time{}) }()
	for {
		var msg [32]byte
		if _, err := io.ReadFull(x.conn, msg[:]); err != nil {
			return nil, err
		}
		typ := msg[0]
		if typ == 0 {
			return nil, fmt.Errorf("X11 error code=%d req=%d", msg[1], msg[10])
		}
		if typ == 1 {
			extraLen := int(binary.LittleEndian.Uint32(msg[4:8])) * 4
			extra := make([]byte, extraLen)
			if extraLen > 0 {
				if _, err := io.ReadFull(x.conn, extra); err != nil {
					return nil, err
				}
			}
			rseq := binary.LittleEndian.Uint16(msg[2:4])
			if rseq == seq {
				out := make([]byte, 32+extraLen)
				copy(out, msg[:])
				copy(out[32:], extra)
				return out, nil
			}
			continue
		}
		if pendingEvents != nil {
			ev := make([]byte, 32)
			copy(ev, msg[:])
			*pendingEvents = append(*pendingEvents, ev)
		}
	}
}

func (x *x11Conn) internAtom(name string, pending *[][]byte) (uint32, error) {
	var buf bytes.Buffer
	total := 8 + len(name) + x11Pad(len(name))
	buf.WriteByte(x11OpInternAtom)
	buf.WriteByte(0) // only-if-exists = false
	_ = binary.Write(&buf, binary.LittleEndian, uint16(total/4))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(name)))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	x11WriteString(&buf, name)

	x.mu.Lock()
	x.seq++
	seq := x.seq
	_, err := x.conn.Write(buf.Bytes())
	x.mu.Unlock()
	if err != nil {
		return 0, err
	}
	rep, err := x.readReplyFor(seq, pending)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(rep[8:12]), nil
}

func (x *x11Conn) loadKeyboardMapping() {
	count := int(x.maxKeycode) - int(x.minKeycode) + 1
	if count <= 0 || count > 256 {
		return
	}
	var buf [8]byte
	buf[0] = x11OpGetKeyboardMapping
	buf[1] = 0
	binary.LittleEndian.PutUint16(buf[2:4], 2)
	buf[4] = x.minKeycode
	buf[5] = uint8(count)

	x.mu.Lock()
	x.seq++
	seq := x.seq
	_, err := x.conn.Write(buf[:])
	x.mu.Unlock()
	if err != nil {
		return
	}
	rep, err := x.readReplyFor(seq, nil)
	if err != nil || len(rep) < 32 {
		return
	}
	perCode := int(rep[1])
	if perCode <= 0 {
		return
	}
	numSyms := (len(rep) - 32) / 4
	syms := make([]uint32, numSyms)
	for i := range numSyms {
		syms[i] = binary.LittleEndian.Uint32(rep[32+i*4 : 36+i*4])
	}
	x.keysymsPerCode = perCode
	x.keysyms = syms
}

func (x *x11Conn) mapKeycode(code uint8) string {
	if x.keysymsPerCode <= 0 || code < x.minKeycode || code > x.maxKeycode {
		return ""
	}
	idx := int(code-x.minKeycode) * x.keysymsPerCode
	if idx >= len(x.keysyms) {
		return ""
	}
	sym := x.keysyms[idx]
	switch sym {
	case 0xff51:
		return "left"
	case 0xff52:
		return "up"
	case 0xff53:
		return "right"
	case 0xff54:
		return "down"
	case 0x0020:
		return "space"
	case 0xff0d:
		return "enter"
	case 0xff1b:
		return "escape"
	case 0xff08:
		return "backspace"
	case 0xff09:
		return "tab"
	case 0xffe1, 0xffe2:
		return "shift"
	case 0xffe3, 0xffe4:
		return "ctrl"
	case 0xffe9, 0xffea:
		return "alt"
	}
	if sym >= 'a' && sym <= 'z' {
		return string(rune(sym))
	}
	if sym >= 'A' && sym <= 'Z' {
		return string(rune(sym - 'A' + 'a'))
	}
	if sym >= '0' && sym <= '9' {
		return string(rune(sym))
	}
	return ""
}

func (x *x11Conn) createWindow(wid uint32, w, h int) error {
	var buf bytes.Buffer
	buf.WriteByte(x11OpCreateWindow)
	buf.WriteByte(x.rootDepth)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(9)) // 36 bytes / 4
	_ = binary.Write(&buf, binary.LittleEndian, wid)
	_ = binary.Write(&buf, binary.LittleEndian, x.root)
	_ = binary.Write(&buf, binary.LittleEndian, int16(0))
	_ = binary.Write(&buf, binary.LittleEndian, int16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(max(1, w)))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(max(1, h)))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // border width
	_ = binary.Write(&buf, binary.LittleEndian, uint16(x11ClassInputOut))
	_ = binary.Write(&buf, binary.LittleEndian, x.rootVisual)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1<<11)) // CWEventMask
	_ = binary.Write(&buf, binary.LittleEndian, uint32(x11EventMask))
	return x.writeReq(buf.Bytes())
}

func (x *x11Conn) createGC(gc, drawable uint32) error {
	var buf [16]byte
	buf[0] = x11OpCreateGC
	binary.LittleEndian.PutUint16(buf[2:4], 4)
	binary.LittleEndian.PutUint32(buf[4:8], gc)
	binary.LittleEndian.PutUint32(buf[8:12], drawable)
	return x.writeReq(buf[:])
}

func (x *x11Conn) changeProperty(wid, prop, typ uint32, format uint8, data []byte) error {
	numItems := len(data) / int(format/8)
	total := 24 + len(data) + x11Pad(len(data))
	var buf bytes.Buffer
	buf.WriteByte(x11OpChangeProperty)
	buf.WriteByte(x11PropModeReplace)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(total/4))
	_ = binary.Write(&buf, binary.LittleEndian, wid)
	_ = binary.Write(&buf, binary.LittleEndian, prop)
	_ = binary.Write(&buf, binary.LittleEndian, typ)
	buf.WriteByte(format)
	buf.Write([]byte{0, 0, 0})
	_ = binary.Write(&buf, binary.LittleEndian, uint32(numItems))
	buf.Write(data)
	for range x11Pad(len(data)) {
		buf.WriteByte(0)
	}
	return x.writeReq(buf.Bytes())
}

func (x *x11Conn) mapWindow(wid uint32) error {
	var buf [8]byte
	buf[0] = x11OpMapWindow
	binary.LittleEndian.PutUint16(buf[2:4], 2)
	binary.LittleEndian.PutUint32(buf[4:8], wid)
	return x.writeReq(buf[:])
}

func (x *x11Conn) destroyWindow(wid uint32) {
	var buf [8]byte
	buf[0] = x11OpDestroyWindow
	binary.LittleEndian.PutUint16(buf[2:4], 2)
	binary.LittleEndian.PutUint32(buf[4:8], wid)
	_ = x.writeReq(buf[:])
}

func (x *x11Conn) freeGC(gc uint32) {
	var buf [8]byte
	buf[0] = x11OpFreeGC
	binary.LittleEndian.PutUint16(buf[2:4], 2)
	binary.LittleEndian.PutUint32(buf[4:8], gc)
	_ = x.writeReq(buf[:])
}

func (x *x11Conn) putImageBGRA(wid, gc uint32, w, h int, bgrx []byte) error {
	if w <= 0 || h <= 0 || len(bgrx) < w*h*4 {
		return nil
	}
	rowBytes := w * 4
	maxPayload := x.maxReqBytes - 64
	if maxPayload < rowBytes {
		maxPayload = rowBytes
	}
	rowsPerChunk := maxPayload / rowBytes
	if rowsPerChunk < 1 {
		rowsPerChunk = 1
	}
	for y := 0; y < h; y += rowsPerChunk {
		ch := rowsPerChunk
		if y+ch > h {
			ch = h - y
		}
		chunk := bgrx[y*rowBytes : (y+ch)*rowBytes]
		total := 24 + len(chunk)
		var buf bytes.Buffer
		buf.Grow(total)
		buf.WriteByte(x11OpPutImage)
		buf.WriteByte(x11FormatZPixmap)
		_ = binary.Write(&buf, binary.LittleEndian, uint16(total/4))
		_ = binary.Write(&buf, binary.LittleEndian, wid)
		_ = binary.Write(&buf, binary.LittleEndian, gc)
		_ = binary.Write(&buf, binary.LittleEndian, uint16(w))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(ch))
		_ = binary.Write(&buf, binary.LittleEndian, int16(0))
		_ = binary.Write(&buf, binary.LittleEndian, int16(y))
		buf.WriteByte(0) // left-pad
		buf.WriteByte(x.rootDepth)
		buf.Write([]byte{0, 0})
		buf.Write(chunk)
		if err := x.writeReq(buf.Bytes()); err != nil {
			return err
		}
	}
	return nil
}

// GLRenderer dispatches to the GPU OpenGL 3.3 Core renderer (GLX) or,
// only when GPU initialization fails, the software X11 framebuffer fallback.
type GLRenderer struct {
	gpu         *linuxGLRenderer
	x           *x11Conn
	wid         uint32
	gc          uint32
	width       int
	height      int
	fb          []byte // BGRX byte order for X11 ZPixmap
	depth       []float32
	atlas       []byte
	fontUVs     map[rune]GlyphUV
	overlay     []float32
	fontVerts   []float32
	rasterVerts []float32
	telemetry   FrameTelemetry
}

// NewGLRenderer returns nil on Linux without an existing X11 Window.
func NewGLRenderer(_ uintptr, _, _ int) *GLRenderer { return nil }

func newLinuxRenderer(x *x11Conn, wid, gc uint32, w, h int) *GLRenderer {
	atlas, uvs := BuildFontAtlas()
	r := &GLRenderer{
		x:       x,
		wid:     wid,
		gc:      gc,
		atlas:   atlas,
		fontUVs: uvs,
	}
	r.Resize(w, h)
	return r
}

// FontUVs returns normalized glyph metrics for the shared font atlas.
func (g *GLRenderer) FontUVs() map[rune]GlyphUV {
	if g == nil {
		return nil
	}
	if g.gpu != nil {
		return g.gpu.FontUVs()
	}
	return g.fontUVs
}

// Resize reallocates the software framebuffer or updates the GPU viewport.
func (g *GLRenderer) Resize(w, h int) {
	if g == nil {
		return
	}
	if g.gpu != nil {
		g.gpu.Resize(w, h)
		return
	}
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	if g.width == w && g.height == h && len(g.fb) == w*h*4 {
		return
	}
	g.width = w
	g.height = h
	g.fb = make([]byte, w*h*4)
	g.depth = make([]float32, w*h)
}

// Clear fills the framebuffer with a solid color and resets depth.
func (g *GLRenderer) Clear(c RGBA) {
	if g == nil {
		return
	}
	if g.gpu != nil {
		g.gpu.Clear(c)
		return
	}
	if g.width <= 0 || g.height <= 0 {
		return
	}
	fb := g.fb
	for i := 0; i < len(fb); i += 4 {
		fb[i] = c.B
		fb[i+1] = c.G
		fb[i+2] = c.R
		fb[i+3] = 255
	}
	for i := range g.depth {
		g.depth[i] = math.MaxFloat32
	}
}

func (g *GLRenderer) blendPixel(x, y int, r, gr, b, a float32) {
	if x < 0 || y < 0 || x >= g.width || y >= g.height || a <= 0 {
		return
	}
	i := (y*g.width + x) * 4
	if a >= 0.999 {
		g.fb[i] = uint8(max(0, min(255, int(b*255))))
		g.fb[i+1] = uint8(max(0, min(255, int(gr*255))))
		g.fb[i+2] = uint8(max(0, min(255, int(r*255))))
		g.fb[i+3] = 255
		return
	}
	inv := 1 - a
	g.fb[i] = uint8(max(0, min(255, int(float32(g.fb[i])*inv+b*255*a))))
	g.fb[i+1] = uint8(max(0, min(255, int(float32(g.fb[i+1])*inv+gr*255*a))))
	g.fb[i+2] = uint8(max(0, min(255, int(float32(g.fb[i+2])*inv+r*255*a))))
	g.fb[i+3] = 255
}

// BlitRGBA scales and copies an RGBA byte buffer into the framebuffer.
func (g *GLRenderer) BlitRGBA(pixels []byte, w, h int) {
	if g == nil {
		return
	}
	if g.gpu != nil {
		g.gpu.BlitRGBA(pixels, w, h)
		return
	}
	if w <= 0 || h <= 0 || len(pixels) < w*h*4 {
		return
	}
	for dy := range g.height {
		sy := dy * h / g.height
		for dx := range g.width {
			sx := dx * w / g.width
			si := (sy*w + sx) * 4
			di := (dy*g.width + dx) * 4
			g.fb[di] = pixels[si+2]
			g.fb[di+1] = pixels[si+1]
			g.fb[di+2] = pixels[si]
			g.fb[di+3] = 255
		}
	}
}

func edgeFn(ax, ay, bx, by, px, py float32) float32 {
	return (px-ax)*(by-ay) - (py-ay)*(bx-ax)
}

func (g *GLRenderer) rasterTri2D(x0, y0, x1, y1, x2, y2, r, gr, b, a float32) {
	area := edgeFn(x0, y0, x1, y1, x2, y2)
	if math.Abs(float64(area)) < 1e-4 {
		return
	}
	minX := max(0, int(math.Floor(float64(min(x0, min(x1, x2))))))
	maxX := min(g.width-1, int(math.Ceil(float64(max(x0, max(x1, x2))))))
	minY := max(0, int(math.Floor(float64(min(y0, min(y1, y2))))))
	maxY := min(g.height-1, int(math.Ceil(float64(max(y0, max(y1, y2))))))
	invArea := 1 / area
	for y := minY; y <= maxY; y++ {
		py := float32(y) + 0.5
		for x := minX; x <= maxX; x++ {
			px := float32(x) + 0.5
			w0 := edgeFn(x1, y1, x2, y2, px, py) * invArea
			w1 := edgeFn(x2, y2, x0, y0, px, py) * invArea
			w2 := 1 - w0 - w1
			if w0 >= 0 && w1 >= 0 && w2 >= 0 {
				g.blendPixel(x, y, r, gr, b, a)
			}
		}
	}
}

// RasterTriangles renders flat-shaded 3D triangles with perspective projection and Z-buffering.
func (g *GLRenderer) RasterTriangles(tris []Mesh3DTri, lights []Mesh3DLight, cam Camera3D) {
	if g == nil {
		return
	}
	if g.gpu != nil {
		g.gpu.RasterTriangles(tris, lights, cam)
		return
	}
	if len(tris) == 0 || g.width <= 0 || g.height <= 0 {
		return
	}
	g.rasterVerts = BuildRasterVertices(tris, lights, g.rasterVerts[:0])
	fov := cam.FOVDeg
	if fov <= 0 {
		fov = 60
	}
	f := 1.0 / math.Tan(fov*math.Pi/360.0)
	aspect := float64(g.width) / float64(g.height)
	cy, sy := math.Cos(cam.Yaw), math.Sin(cam.Yaw)
	cp, sp := math.Cos(cam.Pitch), math.Sin(cam.Pitch)

	project := func(px, py, pz float32) (sx, syOut, zOut float32, ok bool) {
		dx := float64(px) - cam.Pos.X
		dy := float64(py) - cam.Pos.Y
		dz := float64(pz) - cam.Pos.Z
		rx := dx*cy - dz*sy
		rz := dx*sy + dz*cy
		ry := dy*cp - rz*sp
		rz = dy*sp + rz*cp
		if rz <= 0.1 {
			return 0, 0, 0, false
		}
		ndcX := (rx * f / aspect) / rz
		ndcY := (ry * f) / rz
		sx = float32((ndcX*0.5 + 0.5) * float64(g.width))
		syOut = float32((0.5 - ndcY*0.5) * float64(g.height))
		return sx, syOut, float32(rz), true
	}

	const stride = 6 // x, y, z, r, g, b
	for i := 0; i+stride*3 <= len(g.rasterVerts); i += stride * 3 {
		v0 := g.rasterVerts[i : i+stride]
		v1 := g.rasterVerts[i+stride : i+stride*2]
		v2 := g.rasterVerts[i+stride*2 : i+stride*3]
		x0, y0, z0, ok0 := project(v0[0], v0[1], v0[2])
		x1, y1, z1, ok1 := project(v1[0], v1[1], v1[2])
		x2, y2, z2, ok2 := project(v2[0], v2[1], v2[2])
		if !ok0 || !ok1 || !ok2 {
			continue
		}
		area := edgeFn(x0, y0, x1, y1, x2, y2)
		if math.Abs(float64(area)) < 1e-4 {
			continue
		}
		minX := max(0, int(math.Floor(float64(min(x0, min(x1, x2))))))
		maxX := min(g.width-1, int(math.Ceil(float64(max(x0, max(x1, x2))))))
		minY := max(0, int(math.Floor(float64(min(y0, min(y1, y2))))))
		maxY := min(g.height-1, int(math.Ceil(float64(max(y0, max(y1, y2))))))
		invArea := 1 / area
		r, gr, b := v0[3], v0[4], v0[5]
		for y := minY; y <= maxY; y++ {
			py := float32(y) + 0.5
			for x := minX; x <= maxX; x++ {
				px := float32(x) + 0.5
				w0 := edgeFn(x1, y1, x2, y2, px, py) * invArea
				w1 := edgeFn(x2, y2, x0, y0, px, py) * invArea
				w2 := 1 - w0 - w1
				if w0 >= 0 && w1 >= 0 && w2 >= 0 {
					z := w0*z0 + w1*z1 + w2*z2
					di := y*g.width + x
					if z < g.depth[di] {
						g.depth[di] = z
						g.blendPixel(x, y, r, gr, b, 1)
					}
				}
			}
		}
	}
}

// SetOverlayVerts stores 2D colored triangle vertices to composite during FlushAndSwap.
func (g *GLRenderer) SetOverlayVerts(verts []float32) {
	if g == nil {
		return
	}
	if g.gpu != nil {
		g.gpu.SetOverlayVerts(verts)
		return
	}
	g.overlay = append(g.overlay[:0], verts...)
}

// SetFontVerts stores textured glyph quad vertices to composite during FlushAndSwap.
func (g *GLRenderer) SetFontVerts(verts []float32) {
	if g == nil {
		return
	}
	if g.gpu != nil {
		g.gpu.SetFontVerts(verts)
		return
	}
	g.fontVerts = append(g.fontVerts[:0], verts...)
}

func (g *GLRenderer) drawFontTris() {
	if len(g.fontVerts) == 0 || len(g.atlas) == 0 {
		return
	}
	atlasW := float32(FontAtlasW)
	atlasH := float32(FontAtlasH)
	const stride = 8
	for i := 0; i+stride*3 <= len(g.fontVerts); i += stride * 3 {
		v0 := g.fontVerts[i : i+stride]
		v1 := g.fontVerts[i+stride : i+stride*2]
		v2 := g.fontVerts[i+stride*2 : i+stride*3]
		area := edgeFn(v0[0], v0[1], v1[0], v1[1], v2[0], v2[1])
		if math.Abs(float64(area)) < 1e-4 {
			continue
		}
		minX := max(0, int(math.Floor(float64(min(v0[0], min(v1[0], v2[0]))))))
		maxX := min(g.width-1, int(math.Ceil(float64(max(v0[0], max(v1[0], v2[0]))))))
		minY := max(0, int(math.Floor(float64(min(v0[1], min(v1[1], v2[1]))))))
		maxY := min(g.height-1, int(math.Ceil(float64(max(v0[1], max(v1[1], v2[1]))))))
		invArea := 1 / area
		for y := minY; y <= maxY; y++ {
			py := float32(y) + 0.5
			for x := minX; x <= maxX; x++ {
				px := float32(x) + 0.5
				w0 := edgeFn(v1[0], v1[1], v2[0], v2[1], px, py) * invArea
				w1 := edgeFn(v2[0], v2[1], v0[0], v0[1], px, py) * invArea
				w2 := 1 - w0 - w1
				if w0 >= 0 && w1 >= 0 && w2 >= 0 {
					u := w0*v0[2] + w1*v1[2] + w2*v2[2]
					v := w0*v0[3] + w1*v1[3] + w2*v2[3]
					ax := max(0, min(FontAtlasW-1, int(u*atlasW)))
					ay := max(0, min(FontAtlasH-1, int(v*atlasH)))
					cov := float32(g.atlas[ay*FontAtlasW+ax]) / 255.0
					if cov > 0 {
						g.blendPixel(x, y, v0[4], v0[5], v0[6], v0[7]*cov)
					}
				}
			}
		}
	}
}

// FlushAndSwap composites overlays/text and presents the frame.
func (g *GLRenderer) FlushAndSwap() {
	if g == nil {
		return
	}
	if g.gpu != nil {
		g.gpu.FlushAndSwap()
		return
	}
	start := time.Now()
	const stride = 6
	for i := 0; i+stride*3 <= len(g.overlay); i += stride * 3 {
		v0 := g.overlay[i : i+stride]
		v1 := g.overlay[i+stride : i+stride*2]
		v2 := g.overlay[i+stride*2 : i+stride*3]
		g.rasterTri2D(v0[0], v0[1], v1[0], v1[1], v2[0], v2[1], v0[2], v0[3], v0[4], v0[5])
	}
	g.drawFontTris()
	_ = g.x.putImageBGRA(g.wid, g.gc, g.width, g.height, g.fb)
	g.telemetry = FrameTelemetry{
		DrawCalls:    1,
		OverlayVerts: len(g.overlay) / 6,
		FontVerts:    len(g.fontVerts) / 8,
		RasterVerts:  len(g.rasterVerts) / 6,
		LastFrameNs:  time.Since(start).Nanoseconds(),
	}
}

// ReadPixelsRGBA returns RGBA bytes from the active framebuffer.
func (g *GLRenderer) ReadPixelsRGBA(x, y, w, h int) ([]byte, uint32) {
	if g == nil {
		return nil, 0
	}
	if g.gpu != nil {
		return g.gpu.ReadPixelsRGBA(x, y, w, h)
	}
	if w <= 0 || h <= 0 {
		return nil, 0
	}
	out := make([]byte, w*h*4)
	for dy := range h {
		sy := y + dy
		if sy < 0 || sy >= g.height {
			continue
		}
		for dx := range w {
			sx := x + dx
			if sx < 0 || sx >= g.width {
				continue
			}
			si := (sy*g.width + sx) * 4
			di := (dy*w + dx) * 4
			out[di] = g.fb[si+2]
			out[di+1] = g.fb[si+1]
			out[di+2] = g.fb[si]
			out[di+3] = 255
		}
	}
	return out, 0
}

// LastTelemetry returns frame statistics for the latest FlushAndSwap.
func (g *GLRenderer) LastTelemetry() FrameTelemetry {
	if g == nil {
		return FrameTelemetry{}
	}
	if g.gpu != nil {
		return g.gpu.LastTelemetry()
	}
	return g.telemetry
}

// Close releases renderer references.
func (g *GLRenderer) Close() {
	if g != nil && g.gpu != nil {
		g.gpu.Close()
		g.gpu = nil
	}
}

// Window represents a native Linux window backed by GLX OpenGL 3.3 Core (auto-detected)
// or pure-Go X11 software rendering as an explicit fallback.
type Window struct {
	gpu            *glxWindowBackend
	osLocked       bool
	x              *x11Conn
	wid            uint32
	gc             uint32
	wmDeleteWindow uint32
	gl             *GLRenderer

	mu         sync.Mutex
	closed     bool
	events     []InputEvent
	heldKeys   map[string]struct{}
	heldOrder  []string
	lastMouseX float64
	lastMouseY float64
	mouseDown  int
	wheelX     float64
	wheelY     float64
}

// OpenWindow creates and displays a Linux window, returning nil on failure.
func OpenWindow(cfg WindowConfig) *Window {
	win, _ := OpenWindowErr(cfg)
	return win
}

// OpenWindowErr auto-detects the best available Linux display/GPU backend:
//  1. GLX OpenGL 3.3 Core via libX11.so.6 + libGL.so.1 (hardware-accelerated)
//  2. Pure-Go X11 software framebuffer fallback (with an explicit stderr warning)
func OpenWindowErr(cfg WindowConfig) (*Window, error) {
	if os.Getenv("DISPLAY") != "" && os.Getenv("EASE_BACKEND") != "software" {
		runtime.LockOSThread()
		gpuWin, gpuGL, err := openGLXWindow(cfg)
		if err == nil {
			return &Window{
				gpu:      gpuWin,
				osLocked: true,
				gl:       &GLRenderer{gpu: gpuGL},
			}, nil
		}
		runtime.UnlockOSThread()
		fmt.Fprintf(os.Stderr, "Warning: GPU OpenGL 3.3 backend unavailable (%v); falling back to software X11 renderer.\n", err)
	}

	w := max(1, cfg.Width)
	h := max(1, cfg.Height)
	title := cfg.Title
	if title == "" {
		title = "Ease Window"
	}

	xc, err := dialX11()
	if err != nil {
		return nil, err
	}

	wid := xc.allocID()
	gc := xc.allocID()
	if err := xc.createWindow(wid, w, h); err != nil {
		_ = xc.conn.Close()
		return nil, fmt.Errorf("X11 CreateWindow failed: %w", err)
	}
	if err := xc.createGC(gc, wid); err != nil {
		xc.destroyWindow(wid)
		_ = xc.conn.Close()
		return nil, fmt.Errorf("X11 CreateGC failed: %w", err)
	}

	var pending [][]byte
	wmProtocols, _ := xc.internAtom("WM_PROTOCOLS", &pending)
	wmDelete, _ := xc.internAtom("WM_DELETE_WINDOW", &pending)
	netWMName, _ := xc.internAtom("_NET_WM_NAME", &pending)
	utf8String, _ := xc.internAtom("UTF8_STRING", &pending)

	_ = xc.changeProperty(wid, x11AtomWMName, x11AtomString, 8, []byte(title))
	if netWMName != 0 && utf8String != 0 {
		_ = xc.changeProperty(wid, netWMName, utf8String, 8, []byte(title))
	}
	if wmProtocols != 0 && wmDelete != 0 {
		var protoData [4]byte
		binary.LittleEndian.PutUint32(protoData[:], wmDelete)
		_ = xc.changeProperty(wid, wmProtocols, x11AtomAtom, 32, protoData[:])
	}

	if err := xc.mapWindow(wid); err != nil {
		xc.freeGC(gc)
		xc.destroyWindow(wid)
		_ = xc.conn.Close()
		return nil, fmt.Errorf("X11 MapWindow failed: %w", err)
	}

	win := &Window{
		x:              xc,
		wid:            wid,
		gc:             gc,
		wmDeleteWindow: wmDelete,
		gl:             newLinuxRenderer(xc, wid, gc, w, h),
		heldKeys:       make(map[string]struct{}),
	}
	for _, ev := range pending {
		win.handleEvent(ev)
	}
	return win, nil
}

// SetIcons is currently a no-op on Linux X11.
func (w *Window) SetIcons(_ []image.Image) {}

// GL returns the window's software renderer.
func (w *Window) GL() *GLRenderer {
	if w == nil {
		return nil
	}
	return w.gl
}

func (w *Window) addHeldKey(k string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, exists := w.heldKeys[k]; !exists {
		w.heldKeys[k] = struct{}{}
		w.heldOrder = append(w.heldOrder, k)
	}
}

func (w *Window) removeHeldKey(k string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, exists := w.heldKeys[k]; !exists {
		return
	}
	delete(w.heldKeys, k)
	for i, hk := range w.heldOrder {
		if hk == k {
			w.heldOrder = append(w.heldOrder[:i], w.heldOrder[i+1:]...)
			break
		}
	}
}

func (w *Window) handleEvent(ev []byte) {
	if len(ev) < 32 {
		return
	}
	typ := ev[0] & 0x7f
	switch typ {
	case x11EventExpose:
		if w.gl != nil {
			_ = w.x.putImageBGRA(w.wid, w.gc, w.gl.width, w.gl.height, w.gl.fb)
		}
	case x11EventConfigureNotify:
		nw := int(binary.LittleEndian.Uint16(ev[20:22]))
		nh := int(binary.LittleEndian.Uint16(ev[22:24]))
		if w.gl != nil && nw > 0 && nh > 0 {
			w.gl.Resize(nw, nh)
		}
	case x11EventClientMessage:
		atom := binary.LittleEndian.Uint32(ev[12:16])
		if w.wmDeleteWindow != 0 && atom == w.wmDeleteWindow {
			w.mu.Lock()
			w.closed = true
			mx, my := int(math.Round(w.lastMouseX)), int(math.Round(w.lastMouseY))
			w.events = append(w.events, InputEvent{Kind: "close", X: mx, Y: my})
			w.mu.Unlock()
		}
	case x11EventKeyPress:
		if key := w.x.mapKeycode(ev[1]); key != "" {
			w.addHeldKey(key)
			w.mu.Lock()
			mx, my := int(math.Round(w.lastMouseX)), int(math.Round(w.lastMouseY))
			w.events = append(w.events, InputEvent{Kind: "key", Key: key, X: mx, Y: my}, InputEvent{Kind: "key_down", Key: key, X: mx, Y: my})
			w.mu.Unlock()
		}
	case x11EventKeyRelease:
		if key := w.x.mapKeycode(ev[1]); key != "" {
			w.removeHeldKey(key)
			w.mu.Lock()
			mx, my := int(math.Round(w.lastMouseX)), int(math.Round(w.lastMouseY))
			w.events = append(w.events, InputEvent{Kind: "key_up", Key: key, X: mx, Y: my})
			w.mu.Unlock()
		}
	case x11EventButtonPress:
		btn := ev[1]
		mx := int(int16(binary.LittleEndian.Uint16(ev[24:26])))
		my := int(int16(binary.LittleEndian.Uint16(ev[26:28])))
		w.mu.Lock()
		w.lastMouseX, w.lastMouseY = float64(mx), float64(my)
		switch btn {
		case 1:
			w.mouseDown = 1
			w.events = append(w.events, InputEvent{Kind: "click", Key: "left", X: mx, Y: my})
		case 2:
			w.events = append(w.events, InputEvent{Kind: "click", Key: "middle", X: mx, Y: my})
		case 3:
			w.events = append(w.events, InputEvent{Kind: "click", Key: "right", X: mx, Y: my})
		case 4:
			w.wheelY += 1
			w.events = append(w.events, InputEvent{Kind: "wheel", Y: 1})
		case 5:
			w.wheelY -= 1
			w.events = append(w.events, InputEvent{Kind: "wheel", Y: -1})
		}
		w.mu.Unlock()
	case x11EventButtonRelease:
		if ev[1] == 1 {
			w.mu.Lock()
			w.mouseDown = 0
			w.mu.Unlock()
		}
	case x11EventMotionNotify:
		mx := int(int16(binary.LittleEndian.Uint16(ev[24:26])))
		my := int(int16(binary.LittleEndian.Uint16(ev[26:28])))
		w.mu.Lock()
		w.lastMouseX, w.lastMouseY = float64(mx), float64(my)
		w.mu.Unlock()
	case x11EventFocusOut:
		w.mu.Lock()
		clear(w.heldKeys)
		w.heldOrder = w.heldOrder[:0]
		w.mouseDown = 0
		w.mu.Unlock()
	}
}

// PumpEvents drains pending window events without blocking.
func (w *Window) PumpEvents() {
	if w == nil {
		return
	}
	if w.gpu != nil {
		w.gpu.PumpEvents()
		return
	}
	if w.x == nil {
		return
	}
	_ = w.x.conn.SetReadDeadline(time.Now().Add(200 * time.Microsecond))
	defer func() { _ = w.x.conn.SetReadDeadline(time.Time{}) }()
	var msg [32]byte
	for range 256 {
		_, err := io.ReadFull(w.x.conn, msg[:])
		if err != nil {
			if errors.Is(err, io.EOF) {
				w.mu.Lock()
				w.closed = true
				w.events = append(w.events, InputEvent{Kind: "close"})
				w.mu.Unlock()
			}
			return
		}
		if msg[0] == 1 {
			extra := int(binary.LittleEndian.Uint32(msg[4:8])) * 4
			if extra > 0 {
				_, _ = io.CopyN(io.Discard, w.x.conn, int64(extra))
			}
			continue
		}
		w.handleEvent(msg[:])
	}
}

// DrainEvents returns and clears queued input events.
func (w *Window) DrainEvents() []InputEvent {
	if w == nil {
		return nil
	}
	if w.gpu != nil {
		return w.gpu.DrainEvents()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.events) == 0 {
		return nil
	}
	out := w.events
	w.events = nil
	return out
}

// Snapshot returns the current frame input state.
func (w *Window) Snapshot() FrameSnapshot {
	if w == nil {
		return FrameSnapshot{Status: "closed", Keys: []string{}}
	}
	if w.gpu != nil {
		return w.gpu.Snapshot()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	status := "open"
	if w.closed {
		status = "closed"
	}
	keys := make([]string, len(w.heldOrder))
	copy(keys, w.heldOrder)
	lastKey := ""
	if len(keys) > 0 {
		lastKey = keys[len(keys)-1]
	}
	wx, wy := w.wheelX, w.wheelY
	w.wheelX, w.wheelY = 0, 0
	return FrameSnapshot{
		Status:    status,
		Key:       lastKey,
		Keys:      keys,
		MouseX:    int(math.Round(w.lastMouseX)),
		MouseY:    int(math.Round(w.lastMouseY)),
		WheelX:    wx,
		WheelY:    wy,
		MouseDown: w.mouseDown,
	}
}

// Close destroys the window and releases the active backend.
func (w *Window) Close() {
	if w == nil {
		return
	}
	if w.gpu != nil {
		w.gpu.Close()
		w.gpu = nil
		if w.osLocked {
			runtime.UnlockOSThread()
			w.osLocked = false
		}
		return
	}
	if w.x == nil {
		return
	}
	w.x.freeGC(w.gc)
	w.x.destroyWindow(w.wid)
	_ = w.x.conn.Close()
	w.x = nil
}
