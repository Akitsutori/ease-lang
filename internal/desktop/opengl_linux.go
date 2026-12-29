//go:build linux

package desktop

import (
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	linuxGLDepthBufferBit   = 0x00000100
	linuxGLColorBufferBit   = 0x00004000
	linuxGLTriangles        = 0x0004
	linuxGLLess             = 0x0201
	linuxGLOne              = 1
	linuxGLSrcAlpha         = 0x0302
	linuxGLOneMinusSrcAlpha = 0x0303
	linuxGLCullFace         = 0x0B44
	linuxGLDepthTest        = 0x0B71
	linuxGLBlend            = 0x0BE2
	linuxGLUnpackAlignment  = 0x0CF5
	linuxGLTexture2D        = 0x0DE1
	linuxGLUnsignedByte     = 0x1401
	linuxGLFloat            = 0x1406
	linuxGLRed              = 0x1903
	linuxGLRGBA             = 0x1908
	linuxGLRendererStr      = 0x1F01
	linuxGLVersionStr       = 0x1F02
	linuxGLTextureMagFilter = 0x2800
	linuxGLTextureMinFilter = 0x2801
	linuxGLTextureWrapS     = 0x2802
	linuxGLTextureWrapT     = 0x2803
	linuxGLLinear           = 0x2601
	linuxGLClampToEdge      = 0x812F
	linuxGLR8               = 0x8229
	linuxGLRGBA8            = 0x8058
	linuxGLTexture0         = 0x84C0
	linuxGLArrayBuffer      = 0x8892
	linuxGLStreamDraw       = 0x88E0
	linuxGLFragmentShader   = 0x8B30
	linuxGLVertexShader     = 0x8B31
	linuxGLCompileStatus    = 0x8B81
	linuxGLLinkStatus       = 0x8B82
	linuxGLMultisample      = 0x809D

	glxXRenderable    = 0x8012
	glxDrawableType   = 0x8010
	glxRenderType     = 0x8011
	glxXVisualType    = 0x22
	glxTrueColor      = 0x8002
	glxWindowBit      = 0x00000001
	glxRGBABit        = 0x00000001
	glxRedSize        = 8
	glxGreenSize      = 9
	glxBlueSize       = 10
	glxAlphaSize      = 11
	glxDepthSize      = 12
	glxDoubleBuffer   = 5
	glxSampleBuffers  = 100000
	glxSamples        = 100001
	glxContextMajor   = 0x2091
	glxContextMinor   = 0x2092
	glxContextProfile = 0x9126
	glxCoreProfileBit = 0x00000001

	xlibCWColormap       = 1 << 13
	xlibCWEventMask      = 1 << 11
	xlibCWBorderPixel    = 1 << 3
	xlibInputOutput      = 1
	xlibAllocNone        = 0
	xlibPropModeReplace  = 0
	xlibAtomAtom         = 4
	xlibAtomString       = 31
	xlibKeyPress         = 2
	xlibKeyRelease       = 3
	xlibButtonPress      = 4
	xlibButtonRelease    = 5
	xlibMotionNotify     = 6
	xlibFocusOut         = 10
	xlibExpose           = 12
	xlibConfigureNotify  = 22
	xlibClientMessage    = 33
	xlibEventMaskDefault = (1 << 0) | (1 << 1) | (1 << 2) | (1 << 3) | (1 << 6) | (1 << 15) | (1 << 17) | (1 << 21)
)

type xVisualInfo struct {
	visual       uintptr
	visualID     uintptr
	screen       int32
	depth        int32
	class        int32
	_            int32
	redMask      uintptr
	greenMask    uintptr
	blueMask     uintptr
	colormapSize int32
	bitsPerRGB   int32
}

type xSetWindowAttributes struct {
	backgroundPixmap   uintptr
	backgroundPixel    uintptr
	borderPixmap       uintptr
	borderPixel        uintptr
	bitGravity         int32
	winGravity         int32
	backingStore       int32
	_                  int32
	backingPlanes      uintptr
	backingPixel       uintptr
	saveUnder          int32
	_                  int32
	eventMask          int64
	doNotPropagateMask int64
	overrideRedirect   int32
	_                  int32
	colormap           uintptr
	cursor             uintptr
}

type linuxGLProcs struct {
	glClearColor          uintptr
	glClear               uintptr
	glViewport            uintptr
	glEnable              uintptr
	glDisable             uintptr
	glDepthFunc           uintptr
	glBlendFunc           uintptr
	glPixelStorei         uintptr
	glReadPixels          uintptr
	glGetString           uintptr
	glCreateShader        uintptr
	glShaderSource        uintptr
	glCompileShader       uintptr
	glGetShaderiv         uintptr
	glDeleteShader        uintptr
	glCreateProgram       uintptr
	glAttachShader        uintptr
	glLinkProgram         uintptr
	glGetProgramiv        uintptr
	glUseProgram          uintptr
	glDeleteProgram       uintptr
	glGetUniformLocation  uintptr
	glUniform1i           uintptr
	glUniform1f           uintptr
	glUniform2f           uintptr
	glUniform3f           uintptr
	glGenVertexArrays     uintptr
	glBindVertexArray     uintptr
	glDeleteVertexArrays  uintptr
	glGenBuffers          uintptr
	glBindBuffer          uintptr
	glBufferData          uintptr
	glDeleteBuffers       uintptr
	glEnableVertexAttrib  uintptr
	glVertexAttribPointer uintptr
	glGenTextures         uintptr
	glBindTexture         uintptr
	glDeleteTextures      uintptr
	glTexParameteri       uintptr
	glTexImage2D          uintptr
	glTexSubImage2D       uintptr
	glActiveTexture       uintptr
	glDrawArrays          uintptr
}

func cStr(s string) *byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return &b[0]
}

// cPtr converts a C-allocated address returned by X11/GLX into an unsafe.Pointer
// without triggering go vet's unsafeptr check on Go-heap uintptr conversions.
func cPtr(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

func goStr(p uintptr) string {
	if p == 0 {
		return ""
	}
	var b []byte
	for i := range uintptr(4096) {
		ch := *(*byte)(cPtr(p + i))
		if ch == 0 {
			break
		}
		b = append(b, ch)
	}
	return string(b)
}

func loadLinuxGLProcs(glxGetProcAddr func(string) uintptr) (linuxGLProcs, error) {
	var p linuxGLProcs
	req := []struct {
		name string
		dst  *uintptr
	}{
		{"glClearColor", &p.glClearColor},
		{"glClear", &p.glClear},
		{"glViewport", &p.glViewport},
		{"glEnable", &p.glEnable},
		{"glDisable", &p.glDisable},
		{"glDepthFunc", &p.glDepthFunc},
		{"glBlendFunc", &p.glBlendFunc},
		{"glPixelStorei", &p.glPixelStorei},
		{"glReadPixels", &p.glReadPixels},
		{"glGetString", &p.glGetString},
		{"glCreateShader", &p.glCreateShader},
		{"glShaderSource", &p.glShaderSource},
		{"glCompileShader", &p.glCompileShader},
		{"glGetShaderiv", &p.glGetShaderiv},
		{"glDeleteShader", &p.glDeleteShader},
		{"glCreateProgram", &p.glCreateProgram},
		{"glAttachShader", &p.glAttachShader},
		{"glLinkProgram", &p.glLinkProgram},
		{"glGetProgramiv", &p.glGetProgramiv},
		{"glUseProgram", &p.glUseProgram},
		{"glDeleteProgram", &p.glDeleteProgram},
		{"glGetUniformLocation", &p.glGetUniformLocation},
		{"glUniform1i", &p.glUniform1i},
		{"glUniform1f", &p.glUniform1f},
		{"glUniform2f", &p.glUniform2f},
		{"glUniform3f", &p.glUniform3f},
		{"glGenVertexArrays", &p.glGenVertexArrays},
		{"glBindVertexArray", &p.glBindVertexArray},
		{"glDeleteVertexArrays", &p.glDeleteVertexArrays},
		{"glGenBuffers", &p.glGenBuffers},
		{"glBindBuffer", &p.glBindBuffer},
		{"glBufferData", &p.glBufferData},
		{"glDeleteBuffers", &p.glDeleteBuffers},
		{"glEnableVertexAttribArray", &p.glEnableVertexAttrib},
		{"glVertexAttribPointer", &p.glVertexAttribPointer},
		{"glGenTextures", &p.glGenTextures},
		{"glBindTexture", &p.glBindTexture},
		{"glDeleteTextures", &p.glDeleteTextures},
		{"glTexParameteri", &p.glTexParameteri},
		{"glTexImage2D", &p.glTexImage2D},
		{"glTexSubImage2D", &p.glTexSubImage2D},
		{"glActiveTexture", &p.glActiveTexture},
		{"glDrawArrays", &p.glDrawArrays},
	}
	for _, r := range req {
		addr := glxGetProcAddr(r.name)
		if addr == 0 {
			return p, fmt.Errorf("missing OpenGL symbol %s", r.name)
		}
		*r.dst = addr
	}
	return p, nil
}

func (p *linuxGLProcs) compileShader(typ uintptr, src string) uint32 {
	sh, _, _ := purego.SyscallN(p.glCreateShader, typ)
	if sh == 0 {
		return 0
	}
	csrc := cStr(strings.TrimSuffix(src, "\x00"))
	_, _, _ = purego.SyscallN(p.glShaderSource, sh, 1, uintptr(unsafe.Pointer(&csrc)), 0)
	_, _, _ = purego.SyscallN(p.glCompileShader, sh)
	var ok int32
	_, _, _ = purego.SyscallN(p.glGetShaderiv, sh, linuxGLCompileStatus, uintptr(unsafe.Pointer(&ok)))
	if ok == 0 {
		_, _, _ = purego.SyscallN(p.glDeleteShader, sh)
		return 0
	}
	return uint32(sh)
}

func (p *linuxGLProcs) linkProgram(vsSrc, fsSrc string) uint32 {
	vs := p.compileShader(linuxGLVertexShader, vsSrc)
	fs := p.compileShader(linuxGLFragmentShader, fsSrc)
	if vs == 0 || fs == 0 {
		if vs != 0 {
			_, _, _ = purego.SyscallN(p.glDeleteShader, uintptr(vs))
		}
		if fs != 0 {
			_, _, _ = purego.SyscallN(p.glDeleteShader, uintptr(fs))
		}
		return 0
	}
	prog, _, _ := purego.SyscallN(p.glCreateProgram)
	_, _, _ = purego.SyscallN(p.glAttachShader, prog, uintptr(vs))
	_, _, _ = purego.SyscallN(p.glAttachShader, prog, uintptr(fs))
	_, _, _ = purego.SyscallN(p.glLinkProgram, prog)
	_, _, _ = purego.SyscallN(p.glDeleteShader, uintptr(vs))
	_, _, _ = purego.SyscallN(p.glDeleteShader, uintptr(fs))
	var ok int32
	_, _, _ = purego.SyscallN(p.glGetProgramiv, prog, linuxGLLinkStatus, uintptr(unsafe.Pointer(&ok)))
	if ok == 0 {
		_, _, _ = purego.SyscallN(p.glDeleteProgram, prog)
		return 0
	}
	return uint32(prog)
}

func (p *linuxGLProcs) uniformLoc(prog uint32, name string) uintptr {
	loc, _, _ := purego.SyscallN(p.glGetUniformLocation, uintptr(prog), uintptr(unsafe.Pointer(cStr(name))))
	return loc
}

func (p *linuxGLProcs) clearColor(r, g, b, a float32) {
	_, _, _ = purego.SyscallN(p.glClearColor, uintptr(math.Float32bits(r)), uintptr(math.Float32bits(g)), uintptr(math.Float32bits(b)), uintptr(math.Float32bits(a)))
}

func (p *linuxGLProcs) uniform1f(loc uintptr, v float32) {
	_, _, _ = purego.SyscallN(p.glUniform1f, loc, uintptr(math.Float32bits(v)))
}

func (p *linuxGLProcs) uniform2f(loc uintptr, x, y float32) {
	_, _, _ = purego.SyscallN(p.glUniform2f, loc, uintptr(math.Float32bits(x)), uintptr(math.Float32bits(y)))
}

func (p *linuxGLProcs) uniform3f(loc uintptr, x, y, z float32) {
	_, _, _ = purego.SyscallN(p.glUniform3f, loc, uintptr(math.Float32bits(x)), uintptr(math.Float32bits(y)), uintptr(math.Float32bits(z)))
}

type glRasterUniforms struct {
	camPos uintptr
	yaw    uintptr
	pitch  uintptr
	roll   uintptr
	scale  uintptr
	near   uintptr
	far    uintptr
}

type linuxGLRenderer struct {
	dpy      uintptr
	win      uintptr
	ctx      uintptr
	glxSwap  uintptr
	glxMake  uintptr
	glxDest  uintptr
	p        linuxGLProcs
	width    int
	height   int
	msaa     bool
	renderer string
	version  string

	blitProg uint32
	blitVAO  uint32
	blitTex  uint32
	blitW    int
	blitH    int

	rasterProg uint32
	rasterVAO  uint32
	rasterVBO  uint32
	rasterU    glRasterUniforms
	rasterVert []float32

	ovProg    uint32
	ovVAO     uint32
	ovVBO     uint32
	ovUView   uintptr
	ovVerts   []float32
	ovAddRuns []OverlayRun

	fontProg   uint32
	fontVAO    uint32
	fontVBO    uint32
	fontTex    uint32
	fontUView  uintptr
	fontUAtlas uintptr
	fontUVs    map[rune]GlyphUV
	fontVerts  []float32

	frameStart time.Time
	curDraws   int
	curRasterV int
	telemetry  FrameTelemetry
}

func (g *linuxGLRenderer) initPipelines() bool {
	g.blitProg = g.p.linkProgram(glBlitVS, glBlitFS)
	g.rasterProg = g.p.linkProgram(glRasterVS, glRasterFS)
	g.ovProg = g.p.linkProgram(glOverlay2DVS, glOverlay2DFS)
	g.fontProg = g.p.linkProgram(glFontVS, glFontFS)
	if g.blitProg == 0 || g.rasterProg == 0 || g.ovProg == 0 || g.fontProg == 0 {
		return false
	}

	_, _, _ = purego.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&g.blitVAO)))
	_, _, _ = purego.SyscallN(g.p.glGenTextures, 1, uintptr(unsafe.Pointer(&g.blitTex)))
	_, _, _ = purego.SyscallN(g.p.glBindTexture, linuxGLTexture2D, uintptr(g.blitTex))
	_, _, _ = purego.SyscallN(g.p.glTexParameteri, linuxGLTexture2D, linuxGLTextureMinFilter, linuxGLLinear)
	_, _, _ = purego.SyscallN(g.p.glTexParameteri, linuxGLTexture2D, linuxGLTextureMagFilter, linuxGLLinear)
	_, _, _ = purego.SyscallN(g.p.glTexParameteri, linuxGLTexture2D, linuxGLTextureWrapS, linuxGLClampToEdge)
	_, _, _ = purego.SyscallN(g.p.glTexParameteri, linuxGLTexture2D, linuxGLTextureWrapT, linuxGLClampToEdge)

	_, _, _ = purego.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&g.rasterVAO)))
	_, _, _ = purego.SyscallN(g.p.glGenBuffers, 1, uintptr(unsafe.Pointer(&g.rasterVBO)))
	_, _, _ = purego.SyscallN(g.p.glBindVertexArray, uintptr(g.rasterVAO))
	_, _, _ = purego.SyscallN(g.p.glBindBuffer, linuxGLArrayBuffer, uintptr(g.rasterVBO))
	_, _, _ = purego.SyscallN(g.p.glEnableVertexAttrib, 0)
	_, _, _ = purego.SyscallN(g.p.glVertexAttribPointer, 0, 3, linuxGLFloat, 0, 24, 0)
	_, _, _ = purego.SyscallN(g.p.glEnableVertexAttrib, 1)
	_, _, _ = purego.SyscallN(g.p.glVertexAttribPointer, 1, 3, linuxGLFloat, 0, 24, 12)
	g.rasterU = glRasterUniforms{
		camPos: g.p.uniformLoc(g.rasterProg, "uCamPos"),
		yaw:    g.p.uniformLoc(g.rasterProg, "uYaw"),
		pitch:  g.p.uniformLoc(g.rasterProg, "uPitch"),
		roll:   g.p.uniformLoc(g.rasterProg, "uRoll"),
		scale:  g.p.uniformLoc(g.rasterProg, "uScale"),
		near:   g.p.uniformLoc(g.rasterProg, "uNear"),
		far:    g.p.uniformLoc(g.rasterProg, "uFar"),
	}

	_, _, _ = purego.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&g.ovVAO)))
	_, _, _ = purego.SyscallN(g.p.glGenBuffers, 1, uintptr(unsafe.Pointer(&g.ovVBO)))
	_, _, _ = purego.SyscallN(g.p.glBindVertexArray, uintptr(g.ovVAO))
	_, _, _ = purego.SyscallN(g.p.glBindBuffer, linuxGLArrayBuffer, uintptr(g.ovVBO))
	_, _, _ = purego.SyscallN(g.p.glEnableVertexAttrib, 0)
	_, _, _ = purego.SyscallN(g.p.glVertexAttribPointer, 0, 2, linuxGLFloat, 0, 24, 0)
	_, _, _ = purego.SyscallN(g.p.glEnableVertexAttrib, 1)
	_, _, _ = purego.SyscallN(g.p.glVertexAttribPointer, 1, 4, linuxGLFloat, 0, 24, 8)
	g.ovUView = g.p.uniformLoc(g.ovProg, "uViewport")

	atlas, uvs := BuildFontAtlas()
	g.fontUVs = uvs
	_, _, _ = purego.SyscallN(g.p.glGenTextures, 1, uintptr(unsafe.Pointer(&g.fontTex)))
	_, _, _ = purego.SyscallN(g.p.glBindTexture, linuxGLTexture2D, uintptr(g.fontTex))
	_, _, _ = purego.SyscallN(g.p.glPixelStorei, linuxGLUnpackAlignment, 1)
	_, _, _ = purego.SyscallN(g.p.glTexParameteri, linuxGLTexture2D, linuxGLTextureMinFilter, linuxGLLinear)
	_, _, _ = purego.SyscallN(g.p.glTexParameteri, linuxGLTexture2D, linuxGLTextureMagFilter, linuxGLLinear)
	_, _, _ = purego.SyscallN(g.p.glTexParameteri, linuxGLTexture2D, linuxGLTextureWrapS, linuxGLClampToEdge)
	_, _, _ = purego.SyscallN(g.p.glTexParameteri, linuxGLTexture2D, linuxGLTextureWrapT, linuxGLClampToEdge)
	_, _, _ = purego.SyscallN(g.p.glTexImage2D, linuxGLTexture2D, 0, linuxGLR8, FontAtlasW, FontAtlasH, 0, linuxGLRed, linuxGLUnsignedByte, uintptr(unsafe.Pointer(&atlas[0])))

	_, _, _ = purego.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&g.fontVAO)))
	_, _, _ = purego.SyscallN(g.p.glGenBuffers, 1, uintptr(unsafe.Pointer(&g.fontVBO)))
	_, _, _ = purego.SyscallN(g.p.glBindVertexArray, uintptr(g.fontVAO))
	_, _, _ = purego.SyscallN(g.p.glBindBuffer, linuxGLArrayBuffer, uintptr(g.fontVBO))
	_, _, _ = purego.SyscallN(g.p.glEnableVertexAttrib, 0)
	_, _, _ = purego.SyscallN(g.p.glVertexAttribPointer, 0, 2, linuxGLFloat, 0, 32, 0)
	_, _, _ = purego.SyscallN(g.p.glEnableVertexAttrib, 1)
	_, _, _ = purego.SyscallN(g.p.glVertexAttribPointer, 1, 2, linuxGLFloat, 0, 32, 8)
	_, _, _ = purego.SyscallN(g.p.glEnableVertexAttrib, 2)
	_, _, _ = purego.SyscallN(g.p.glVertexAttribPointer, 2, 4, linuxGLFloat, 0, 32, 16)
	g.fontUView = g.p.uniformLoc(g.fontProg, "uViewport")
	g.fontUAtlas = g.p.uniformLoc(g.fontProg, "uAtlas")
	_, _, _ = purego.SyscallN(g.p.glBindVertexArray, 0)
	return true
}

func (g *linuxGLRenderer) FontUVs() map[rune]GlyphUV { return g.fontUVs }

func (g *linuxGLRenderer) Resize(w, h int) {
	g.width = max(1, w)
	g.height = max(1, h)
}

func (g *linuxGLRenderer) Clear(col RGBA) {
	g.frameStart = time.Now()
	g.curDraws = 0
	g.curRasterV = 0
	_, _, _ = purego.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	g.p.clearColor(float32(col.R)/255, float32(col.G)/255, float32(col.B)/255, 1.0)
	_, _, _ = purego.SyscallN(g.p.glClear, linuxGLColorBufferBit|linuxGLDepthBufferBit)
	g.ovVerts = g.ovVerts[:0]
	g.fontVerts = g.fontVerts[:0]
}

func (g *linuxGLRenderer) BlitRGBA(rgbaBytes []byte, srcW, srcH int) {
	if srcW < 1 || srcH < 1 || len(rgbaBytes) < srcW*srcH*4 {
		return
	}
	_, _, _ = purego.SyscallN(g.p.glBindTexture, linuxGLTexture2D, uintptr(g.blitTex))
	_, _, _ = purego.SyscallN(g.p.glPixelStorei, linuxGLUnpackAlignment, 4)
	if g.blitW != srcW || g.blitH != srcH {
		g.blitW = srcW
		g.blitH = srcH
		_, _, _ = purego.SyscallN(g.p.glTexImage2D, linuxGLTexture2D, 0, linuxGLRGBA8, uintptr(srcW), uintptr(srcH), 0, linuxGLRGBA, linuxGLUnsignedByte, 0)
	}
	_, _, _ = purego.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	_, _, _ = purego.SyscallN(g.p.glDisable, linuxGLDepthTest)
	_, _, _ = purego.SyscallN(g.p.glDisable, linuxGLCullFace)
	_, _, _ = purego.SyscallN(g.p.glDisable, linuxGLBlend)
	_, _, _ = purego.SyscallN(g.p.glUseProgram, uintptr(g.blitProg))
	_, _, _ = purego.SyscallN(g.p.glActiveTexture, linuxGLTexture0)
	_, _, _ = purego.SyscallN(g.p.glBindTexture, linuxGLTexture2D, uintptr(g.blitTex))
	_, _, _ = purego.SyscallN(g.p.glTexSubImage2D, linuxGLTexture2D, 0, 0, 0, uintptr(srcW), uintptr(srcH), linuxGLRGBA, linuxGLUnsignedByte, uintptr(unsafe.Pointer(&rgbaBytes[0])))
	_, _, _ = purego.SyscallN(g.p.glBindVertexArray, uintptr(g.blitVAO))
	_, _, _ = purego.SyscallN(g.p.glDrawArrays, linuxGLTriangles, 0, 3)
	g.curDraws++
}

func (g *linuxGLRenderer) RasterTriangles(tris []Mesh3DTri, lights []Mesh3DLight, cam Camera3D) {
	if len(tris) == 0 {
		return
	}
	g.rasterVert = BuildRasterVertices(tris, lights, g.rasterVert)
	fov := cam.FOVDeg
	if fov <= 1 || fov >= 179 {
		fov = 70
	}
	tanHalf := math.Tan((fov * math.Pi / 180.0) * 0.5)
	scaleY := float32(1.0 / tanHalf)
	scaleX := scaleY * float32(g.height) / float32(max(1, g.width))

	_, _, _ = purego.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	_, _, _ = purego.SyscallN(g.p.glEnable, linuxGLDepthTest)
	_, _, _ = purego.SyscallN(g.p.glDepthFunc, linuxGLLess)
	_, _, _ = purego.SyscallN(g.p.glDisable, linuxGLCullFace)
	_, _, _ = purego.SyscallN(g.p.glDisable, linuxGLBlend)
	if g.msaa {
		_, _, _ = purego.SyscallN(g.p.glEnable, linuxGLMultisample)
	}
	_, _, _ = purego.SyscallN(g.p.glUseProgram, uintptr(g.rasterProg))
	g.p.uniform3f(g.rasterU.camPos, float32(cam.Pos.X), float32(cam.Pos.Y), float32(cam.Pos.Z))
	g.p.uniform2f(g.rasterU.yaw, float32(math.Cos(cam.Yaw)), float32(math.Sin(cam.Yaw)))
	g.p.uniform2f(g.rasterU.pitch, float32(math.Cos(cam.Pitch)), float32(math.Sin(cam.Pitch)))
	g.p.uniform2f(g.rasterU.roll, float32(math.Cos(cam.Roll)), float32(math.Sin(cam.Roll)))
	g.p.uniform2f(g.rasterU.scale, scaleX, scaleY)
	g.p.uniform1f(g.rasterU.near, 0.15)
	g.p.uniform1f(g.rasterU.far, 1000.0)

	_, _, _ = purego.SyscallN(g.p.glBindVertexArray, uintptr(g.rasterVAO))
	_, _, _ = purego.SyscallN(g.p.glBindBuffer, linuxGLArrayBuffer, uintptr(g.rasterVBO))
	_, _, _ = purego.SyscallN(g.p.glBufferData, linuxGLArrayBuffer, uintptr(len(g.rasterVert)*4), uintptr(unsafe.Pointer(&g.rasterVert[0])), linuxGLStreamDraw)
	vertCount := len(tris) * 3
	_, _, _ = purego.SyscallN(g.p.glDrawArrays, linuxGLTriangles, 0, uintptr(vertCount))
	g.curDraws++
	g.curRasterV += vertCount
}

func (g *linuxGLRenderer) SetOverlayVerts(v []float32) {
	g.ovVerts = append(g.ovVerts[:0], v...)
}

func (g *linuxGLRenderer) RenderWorld(_ *World3D) {}

func (g *linuxGLRenderer) SetOverlayAddRuns(runs []OverlayRun) {
	g.ovAddRuns = append(g.ovAddRuns[:0], runs...)
}

func (g *linuxGLRenderer) SetFontVerts(v []float32) {
	g.fontVerts = append(g.fontVerts[:0], v...)
}

func (g *linuxGLRenderer) drawOverlaySpans(ovCount int) {
	if ovCount <= 0 {
		return
	}
	_, _, _ = purego.SyscallN(g.p.glUseProgram, uintptr(g.ovProg))
	g.p.uniform2f(g.ovUView, float32(g.width), float32(g.height))
	_, _, _ = purego.SyscallN(g.p.glBindVertexArray, uintptr(g.ovVAO))
	_, _, _ = purego.SyscallN(g.p.glBindBuffer, linuxGLArrayBuffer, uintptr(g.ovVBO))
	_, _, _ = purego.SyscallN(g.p.glBufferData, linuxGLArrayBuffer, uintptr(len(g.ovVerts)*4), uintptr(unsafe.Pointer(&g.ovVerts[0])), linuxGLStreamDraw)
	cursor := 0
	for _, run := range g.ovAddRuns {
		s := max(cursor, min(run.Start, ovCount))
		e := max(s, min(run.End, ovCount))
		if s > cursor {
			_, _, _ = purego.SyscallN(g.p.glBlendFunc, linuxGLSrcAlpha, linuxGLOneMinusSrcAlpha)
			_, _, _ = purego.SyscallN(g.p.glDrawArrays, linuxGLTriangles, uintptr(cursor), uintptr(s-cursor))
			g.curDraws++
		}
		if e > s {
			_, _, _ = purego.SyscallN(g.p.glBlendFunc, linuxGLSrcAlpha, linuxGLOne)
			_, _, _ = purego.SyscallN(g.p.glDrawArrays, linuxGLTriangles, uintptr(s), uintptr(e-s))
			g.curDraws++
		}
		cursor = e
	}
	if cursor < ovCount {
		_, _, _ = purego.SyscallN(g.p.glBlendFunc, linuxGLSrcAlpha, linuxGLOneMinusSrcAlpha)
		_, _, _ = purego.SyscallN(g.p.glDrawArrays, linuxGLTriangles, uintptr(cursor), uintptr(ovCount-cursor))
		g.curDraws++
	}
	_, _, _ = purego.SyscallN(g.p.glBlendFunc, linuxGLSrcAlpha, linuxGLOneMinusSrcAlpha)
}

func (g *linuxGLRenderer) FlushAndSwap() {
	_, _, _ = purego.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	_, _, _ = purego.SyscallN(g.p.glDisable, linuxGLDepthTest)
	_, _, _ = purego.SyscallN(g.p.glDisable, linuxGLCullFace)
	_, _, _ = purego.SyscallN(g.p.glEnable, linuxGLBlend)
	_, _, _ = purego.SyscallN(g.p.glBlendFunc, linuxGLSrcAlpha, linuxGLOneMinusSrcAlpha)

	ovCount := len(g.ovVerts) / 6
	g.drawOverlaySpans(ovCount)
	g.ovAddRuns = g.ovAddRuns[:0]

	fontCount := len(g.fontVerts) / 8
	if fontCount > 0 {
		_, _, _ = purego.SyscallN(g.p.glUseProgram, uintptr(g.fontProg))
		g.p.uniform2f(g.fontUView, float32(g.width), float32(g.height))
		_, _, _ = purego.SyscallN(g.p.glUniform1i, g.fontUAtlas, 0)
		_, _, _ = purego.SyscallN(g.p.glActiveTexture, linuxGLTexture0)
		_, _, _ = purego.SyscallN(g.p.glBindTexture, linuxGLTexture2D, uintptr(g.fontTex))
		_, _, _ = purego.SyscallN(g.p.glBindVertexArray, uintptr(g.fontVAO))
		_, _, _ = purego.SyscallN(g.p.glBindBuffer, linuxGLArrayBuffer, uintptr(g.fontVBO))
		_, _, _ = purego.SyscallN(g.p.glBufferData, linuxGLArrayBuffer, uintptr(len(g.fontVerts)*4), uintptr(unsafe.Pointer(&g.fontVerts[0])), linuxGLStreamDraw)
		_, _, _ = purego.SyscallN(g.p.glDrawArrays, linuxGLTriangles, 0, uintptr(fontCount))
		g.curDraws++
	}

	_, _, _ = purego.SyscallN(g.glxSwap, g.dpy, g.win)
	g.telemetry = FrameTelemetry{
		DrawCalls:    g.curDraws,
		OverlayVerts: ovCount,
		FontVerts:    fontCount,
		RasterVerts:  g.curRasterV,
		MSAA:         g.msaa,
		LastFrameNs:  time.Since(g.frameStart).Nanoseconds(),
	}
}

func (g *linuxGLRenderer) ReadPixelsRGBA(x, y, w, h int) ([]byte, uint32) {
	if w <= 0 || h <= 0 {
		return nil, 0
	}
	out := make([]byte, w*h*4)
	_, _, _ = purego.SyscallN(g.p.glPixelStorei, linuxGLUnpackAlignment, 1)
	_, _, _ = purego.SyscallN(g.p.glReadPixels, uintptr(x), uintptr(y), uintptr(w), uintptr(h), linuxGLRGBA, linuxGLUnsignedByte, uintptr(unsafe.Pointer(&out[0])))
	return out, 0
}

func (g *linuxGLRenderer) LastTelemetry() FrameTelemetry { return g.telemetry }

func (g *linuxGLRenderer) Close() {
	if g.ctx != 0 && g.glxDest != 0 {
		_, _, _ = purego.SyscallN(g.glxMake, g.dpy, 0, 0)
		_, _, _ = purego.SyscallN(g.glxDest, g.dpy, g.ctx)
		g.ctx = 0
	}
}

type glxWindowBackend struct {
	dpy            uintptr
	win            uintptr
	colormap       uintptr
	wmDeleteWindow uintptr
	xFree          uintptr
	xPending       uintptr
	xNextEvent     uintptr
	xDestroyWin    uintptr
	xFreeColormap  uintptr
	xCloseDisplay  uintptr
	xLookupKeysym  uintptr
	gl             *linuxGLRenderer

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

type glxSyms struct {
	xOpenDisplay             uintptr
	xDefaultScreen           uintptr
	xRootWindow              uintptr
	xCreateColormap          uintptr
	xCreateWindow            uintptr
	xStoreName               uintptr
	xInternAtom              uintptr
	xSetWMProtocols          uintptr
	xChangeProperty          uintptr
	xMapWindow               uintptr
	xPending                 uintptr
	xNextEvent               uintptr
	xFree                    uintptr
	xDestroyWin              uintptr
	xFreeColormap            uintptr
	xCloseDisplay            uintptr
	xLookupKeysym            uintptr
	glxChooseFBConfig        uintptr
	glxGetVisualFromFBConfig uintptr
	glxGetProcAddrSym        uintptr
	glxMakeCurrent           uintptr
	glxSwapBuffers           uintptr
	glxDestroyContext        uintptr
	glxCreateNewContext      uintptr
}

func loadGLXSyms() (glxSyms, error) {
	var s glxSyms
	x11Lib, err := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return s, fmt.Errorf("dlopen libX11.so.6: %w", err)
	}
	glLib, err := purego.Dlopen("libGL.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return s, fmt.Errorf("dlopen libGL.so.1: %w", err)
	}
	type entry struct {
		lib  uintptr
		name string
		dst  *uintptr
		req  bool
	}
	entries := []entry{
		{x11Lib, "XOpenDisplay", &s.xOpenDisplay, true},
		{x11Lib, "XDefaultScreen", &s.xDefaultScreen, true},
		{x11Lib, "XRootWindow", &s.xRootWindow, true},
		{x11Lib, "XCreateColormap", &s.xCreateColormap, true},
		{x11Lib, "XCreateWindow", &s.xCreateWindow, true},
		{x11Lib, "XStoreName", &s.xStoreName, false},
		{x11Lib, "XInternAtom", &s.xInternAtom, true},
		{x11Lib, "XSetWMProtocols", &s.xSetWMProtocols, false},
		{x11Lib, "XChangeProperty", &s.xChangeProperty, false},
		{x11Lib, "XMapWindow", &s.xMapWindow, true},
		{x11Lib, "XPending", &s.xPending, true},
		{x11Lib, "XNextEvent", &s.xNextEvent, true},
		{x11Lib, "XFree", &s.xFree, true},
		{x11Lib, "XDestroyWindow", &s.xDestroyWin, false},
		{x11Lib, "XFreeColormap", &s.xFreeColormap, false},
		{x11Lib, "XCloseDisplay", &s.xCloseDisplay, false},
		{x11Lib, "XLookupKeysym", &s.xLookupKeysym, false},
		{glLib, "glXChooseFBConfig", &s.glxChooseFBConfig, true},
		{glLib, "glXGetVisualFromFBConfig", &s.glxGetVisualFromFBConfig, true},
		{glLib, "glXMakeCurrent", &s.glxMakeCurrent, true},
		{glLib, "glXSwapBuffers", &s.glxSwapBuffers, true},
		{glLib, "glXDestroyContext", &s.glxDestroyContext, false},
		{glLib, "glXCreateNewContext", &s.glxCreateNewContext, false},
	}
	for _, e := range entries {
		addr, symErr := purego.Dlsym(e.lib, e.name)
		if (symErr != nil || addr == 0) && e.req {
			return s, fmt.Errorf("dlsym %s: %v", e.name, symErr)
		}
		*e.dst = addr
	}
	addr, symErr := purego.Dlsym(glLib, "glXGetProcAddressARB")
	if symErr != nil || addr == 0 {
		addr, symErr = purego.Dlsym(glLib, "glXGetProcAddress")
		if symErr != nil || addr == 0 {
			return s, fmt.Errorf("dlsym glXGetProcAddress: %v", symErr)
		}
	}
	s.glxGetProcAddrSym = addr
	return s, nil
}

func chooseGLXFBConfig(s glxSyms, dpy, screen uintptr) (fbc uintptr, msaa bool, err error) {
	pick := func(samples int32) (uintptr, int32) {
		attribs := []int32{
			glxXRenderable, 1,
			glxDrawableType, glxWindowBit,
			glxRenderType, glxRGBABit,
			glxXVisualType, glxTrueColor,
			glxRedSize, 8,
			glxGreenSize, 8,
			glxBlueSize, 8,
			glxAlphaSize, 8,
			glxDepthSize, 24,
			glxDoubleBuffer, 1,
		}
		if samples > 0 {
			attribs = append(attribs, glxSampleBuffers, 1, glxSamples, samples)
		}
		attribs = append(attribs, 0)
		var count int32
		fbcs, _, _ := purego.SyscallN(s.glxChooseFBConfig, dpy, screen, uintptr(unsafe.Pointer(&attribs[0])), uintptr(unsafe.Pointer(&count)))
		return fbcs, count
	}
	msaa = true
	fbcs, count := pick(4)
	if fbcs == 0 || count <= 0 {
		msaa = false
		fbcs, count = pick(0)
		if fbcs == 0 || count <= 0 {
			return 0, false, errors.New("glXChooseFBConfig found no matching RGBA double-buffered visual")
		}
	}
	fbc = *(*uintptr)(cPtr(fbcs))
	_, _, _ = purego.SyscallN(s.xFree, fbcs)
	return fbc, msaa, nil
}

func setX11WindowMeta(s glxSyms, dpy, win uintptr, title string) uintptr {
	if s.xStoreName != 0 {
		_, _, _ = purego.SyscallN(s.xStoreName, dpy, win, uintptr(unsafe.Pointer(cStr(title))))
	}
	if s.xChangeProperty != 0 {
		netWMName, _, _ := purego.SyscallN(s.xInternAtom, dpy, uintptr(unsafe.Pointer(cStr("_NET_WM_NAME"))), 0)
		utf8Str, _, _ := purego.SyscallN(s.xInternAtom, dpy, uintptr(unsafe.Pointer(cStr("UTF8_STRING"))), 0)
		if netWMName != 0 && utf8Str != 0 {
			tb := []byte(title)
			_, _, _ = purego.SyscallN(s.xChangeProperty, dpy, win, netWMName, utf8Str, 8, xlibPropModeReplace, uintptr(unsafe.Pointer(&tb[0])), uintptr(len(tb)))
		}
	}
	wmDelete, _, _ := purego.SyscallN(s.xInternAtom, dpy, uintptr(unsafe.Pointer(cStr("WM_DELETE_WINDOW"))), 0)
	if s.xSetWMProtocols != 0 && wmDelete != 0 {
		_, _, _ = purego.SyscallN(s.xSetWMProtocols, dpy, win, uintptr(unsafe.Pointer(&wmDelete)), 1)
	}
	return wmDelete
}

func createGLXContext(s glxSyms, dpy, fbc uintptr, getProcAddr func(string) uintptr) uintptr {
	var ctx uintptr
	if createCtxARB := getProcAddr("glXCreateContextAttribsARB"); createCtxARB != 0 {
		ctxAttribs := []int32{glxContextMajor, 3, glxContextMinor, 3, glxContextProfile, glxCoreProfileBit, 0}
		ctx, _, _ = purego.SyscallN(createCtxARB, dpy, fbc, 0, 1, uintptr(unsafe.Pointer(&ctxAttribs[0])))
	}
	if ctx == 0 && s.glxCreateNewContext != 0 {
		ctx, _, _ = purego.SyscallN(s.glxCreateNewContext, dpy, fbc, glxRGBABit, 0, 1)
	}
	return ctx
}

func openGLXWindow(cfg WindowConfig) (*glxWindowBackend, *linuxGLRenderer, error) {
	if os.Getenv("DISPLAY") == "" {
		if wayland := os.Getenv("WAYLAND_DISPLAY"); wayland != "" {
			return nil, nil, fmt.Errorf("WAYLAND_DISPLAY=%s is set without XWayland DISPLAY", wayland)
		}
		return nil, nil, errors.New("DISPLAY is not set")
	}

	s, err := loadGLXSyms()
	if err != nil {
		return nil, nil, err
	}
	getProcAddr := func(name string) uintptr {
		addr, _, _ := purego.SyscallN(s.glxGetProcAddrSym, uintptr(unsafe.Pointer(cStr(name))))
		return addr
	}

	dpy, _, _ := purego.SyscallN(s.xOpenDisplay, 0)
	if dpy == 0 {
		return nil, nil, fmt.Errorf("XOpenDisplay(%q) failed", os.Getenv("DISPLAY"))
	}
	screen, _, _ := purego.SyscallN(s.xDefaultScreen, dpy)
	root, _, _ := purego.SyscallN(s.xRootWindow, dpy, screen)

	fbc, msaa, err := chooseGLXFBConfig(s, dpy, screen)
	if err != nil {
		_, _, _ = purego.SyscallN(s.xCloseDisplay, dpy)
		return nil, nil, err
	}
	viPtr, _, _ := purego.SyscallN(s.glxGetVisualFromFBConfig, dpy, fbc)
	if viPtr == 0 {
		_, _, _ = purego.SyscallN(s.xCloseDisplay, dpy)
		return nil, nil, errors.New("glXGetVisualFromFBConfig returned nil")
	}
	vi := *(*xVisualInfo)(cPtr(viPtr))

	cmap, _, _ := purego.SyscallN(s.xCreateColormap, dpy, root, vi.visual, xlibAllocNone)
	swa := xSetWindowAttributes{borderPixel: 0, colormap: cmap, eventMask: xlibEventMaskDefault}
	w, h := max(1, cfg.Width), max(1, cfg.Height)
	title := cfg.Title
	if title == "" {
		title = "Ease Window"
	}

	win, _, _ := purego.SyscallN(
		s.xCreateWindow, dpy, root, 0, 0, uintptr(w), uintptr(h),
		0, uintptr(vi.depth), xlibInputOutput, vi.visual,
		xlibCWBorderPixel|xlibCWColormap|xlibCWEventMask, uintptr(unsafe.Pointer(&swa)),
	)
	_, _, _ = purego.SyscallN(s.xFree, viPtr)
	cleanup := func() {
		if win != 0 {
			_, _, _ = purego.SyscallN(s.xDestroyWin, dpy, win)
		}
		_, _, _ = purego.SyscallN(s.xFreeColormap, dpy, cmap)
		_, _, _ = purego.SyscallN(s.xCloseDisplay, dpy)
	}
	if win == 0 {
		cleanup()
		return nil, nil, errors.New("XCreateWindow failed")
	}

	wmDelete := setX11WindowMeta(s, dpy, win, title)
	_, _, _ = purego.SyscallN(s.xMapWindow, dpy, win)

	ctx := createGLXContext(s, dpy, fbc, getProcAddr)
	if ctx == 0 {
		cleanup()
		return nil, nil, errors.New("failed to create OpenGL 3.3 Core GLX context")
	}
	if ok, _, _ := purego.SyscallN(s.glxMakeCurrent, dpy, win, ctx); ok == 0 {
		_, _, _ = purego.SyscallN(s.glxDestroyContext, dpy, ctx)
		cleanup()
		return nil, nil, errors.New("glXMakeCurrent failed")
	}

	procs, err := loadLinuxGLProcs(getProcAddr)
	if err != nil {
		_, _, _ = purego.SyscallN(s.glxMakeCurrent, dpy, 0, 0)
		_, _, _ = purego.SyscallN(s.glxDestroyContext, dpy, ctx)
		cleanup()
		return nil, nil, err
	}

	rPtr, _, _ := purego.SyscallN(procs.glGetString, linuxGLRendererStr)
	vPtr, _, _ := purego.SyscallN(procs.glGetString, linuxGLVersionStr)
	gl := &linuxGLRenderer{
		dpy:      dpy,
		win:      win,
		ctx:      ctx,
		glxSwap:  s.glxSwapBuffers,
		glxMake:  s.glxMakeCurrent,
		glxDest:  s.glxDestroyContext,
		p:        procs,
		width:    w,
		height:   h,
		msaa:     msaa,
		renderer: goStr(rPtr),
		version:  goStr(vPtr),
	}
	if !gl.initPipelines() {
		gl.Close()
		cleanup()
		return nil, nil, errors.New("failed to compile OpenGL 3.3 Core shaders")
	}
	if os.Getenv("EASE_DEBUG_GPU") == "1" {
		fmt.Fprintf(os.Stderr, "[ease-gpu] GLX OpenGL %s | Renderer: %s | MSAA=%v\n", gl.version, gl.renderer, gl.msaa)
	}

	be := &glxWindowBackend{
		dpy:            dpy,
		win:            win,
		colormap:       cmap,
		wmDeleteWindow: wmDelete,
		xFree:          s.xFree,
		xPending:       s.xPending,
		xNextEvent:     s.xNextEvent,
		xDestroyWin:    s.xDestroyWin,
		xFreeColormap:  s.xFreeColormap,
		xCloseDisplay:  s.xCloseDisplay,
		xLookupKeysym:  s.xLookupKeysym,
		gl:             gl,
		heldKeys:       make(map[string]struct{}),
	}
	return be, gl, nil
}

func (b *glxWindowBackend) addHeldKey(k string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, exists := b.heldKeys[k]; !exists {
		b.heldKeys[k] = struct{}{}
		b.heldOrder = append(b.heldOrder, k)
	}
}

func (b *glxWindowBackend) removeHeldKey(k string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, exists := b.heldKeys[k]; !exists {
		return
	}
	delete(b.heldKeys, k)
	for i, hk := range b.heldOrder {
		if hk == k {
			b.heldOrder = append(b.heldOrder[:i], b.heldOrder[i+1:]...)
			break
		}
	}
}

func (b *glxWindowBackend) PumpEvents() {
	var ev [192]byte // XEvent union on 64-bit Linux is 192 bytes
	for range 256 {
		n, _, _ := purego.SyscallN(b.xPending, b.dpy)
		if int32(n) <= 0 {
			return
		}
		_, _, _ = purego.SyscallN(b.xNextEvent, b.dpy, uintptr(unsafe.Pointer(&ev[0])))
		typ := *(*int32)(unsafe.Pointer(&ev[0]))
		switch typ {
		case xlibConfigureNotify:
			nw := int(*(*int32)(unsafe.Pointer(&ev[56])))
			nh := int(*(*int32)(unsafe.Pointer(&ev[60])))
			if b.gl != nil && nw > 0 && nh > 0 {
				b.gl.Resize(nw, nh)
			}
		case xlibClientMessage:
			atom := *(*uintptr)(unsafe.Pointer(&ev[56]))
			if b.wmDeleteWindow != 0 && atom == b.wmDeleteWindow {
				b.mu.Lock()
				b.closed = true
				mx, my := int(math.Round(b.lastMouseX)), int(math.Round(b.lastMouseY))
				b.events = append(b.events, InputEvent{Kind: "close", X: mx, Y: my})
				b.mu.Unlock()
			}
		case xlibKeyPress:
			if b.xLookupKeysym != 0 {
				sym, _, _ := purego.SyscallN(b.xLookupKeysym, uintptr(unsafe.Pointer(&ev[0])), 0)
				if key := mapX11Keysym(sym); key != "" {
					b.addHeldKey(key)
					b.mu.Lock()
					mx, my := int(math.Round(b.lastMouseX)), int(math.Round(b.lastMouseY))
					b.events = append(b.events, InputEvent{Kind: "key", Key: key, X: mx, Y: my}, InputEvent{Kind: "key_down", Key: key, X: mx, Y: my})
					b.mu.Unlock()
				}
			}
		case xlibKeyRelease:
			if b.xLookupKeysym != 0 {
				sym, _, _ := purego.SyscallN(b.xLookupKeysym, uintptr(unsafe.Pointer(&ev[0])), 0)
				if key := mapX11Keysym(sym); key != "" {
					b.removeHeldKey(key)
					b.mu.Lock()
					mx, my := int(math.Round(b.lastMouseX)), int(math.Round(b.lastMouseY))
					b.events = append(b.events, InputEvent{Kind: "key_up", Key: key, X: mx, Y: my})
					b.mu.Unlock()
				}
			}
		case xlibButtonPress:
			mx := int(*(*int32)(unsafe.Pointer(&ev[64])))
			my := int(*(*int32)(unsafe.Pointer(&ev[68])))
			btn := *(*uint32)(unsafe.Pointer(&ev[84]))
			b.mu.Lock()
			b.lastMouseX, b.lastMouseY = float64(mx), float64(my)
			switch btn {
			case 1:
				b.mouseDown = 1
				b.events = append(b.events, InputEvent{Kind: "click", Key: "left", X: mx, Y: my})
			case 2:
				b.events = append(b.events, InputEvent{Kind: "click", Key: "middle", X: mx, Y: my})
			case 3:
				b.events = append(b.events, InputEvent{Kind: "click", Key: "right", X: mx, Y: my})
			case 4:
				b.wheelY += 1
				b.events = append(b.events, InputEvent{Kind: "wheel", Y: 1})
			case 5:
				b.wheelY -= 1
				b.events = append(b.events, InputEvent{Kind: "wheel", Y: -1})
			}
			b.mu.Unlock()
		case xlibButtonRelease:
			btn := *(*uint32)(unsafe.Pointer(&ev[84]))
			if btn == 1 {
				b.mu.Lock()
				b.mouseDown = 0
				b.mu.Unlock()
			}
		case xlibMotionNotify:
			mx := int(*(*int32)(unsafe.Pointer(&ev[64])))
			my := int(*(*int32)(unsafe.Pointer(&ev[68])))
			b.mu.Lock()
			b.lastMouseX, b.lastMouseY = float64(mx), float64(my)
			b.mu.Unlock()
		case xlibFocusOut:
			b.mu.Lock()
			clear(b.heldKeys)
			b.heldOrder = b.heldOrder[:0]
			b.mouseDown = 0
			b.mu.Unlock()
		}
	}
}

func (b *glxWindowBackend) DrainEvents() []InputEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.events) == 0 {
		return nil
	}
	out := b.events
	b.events = nil
	return out
}

func (b *glxWindowBackend) Snapshot() FrameSnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	status := "open"
	if b.closed {
		status = "closed"
	}
	keys := make([]string, len(b.heldOrder))
	copy(keys, b.heldOrder)
	lastKey := ""
	if len(keys) > 0 {
		lastKey = keys[len(keys)-1]
	}
	wx, wy := b.wheelX, b.wheelY
	b.wheelX, b.wheelY = 0, 0
	return FrameSnapshot{
		Status:    status,
		Key:       lastKey,
		Keys:      keys,
		MouseX:    int(math.Round(b.lastMouseX)),
		MouseY:    int(math.Round(b.lastMouseY)),
		WheelX:    wx,
		WheelY:    wy,
		MouseDown: b.mouseDown,
	}
}

func (b *glxWindowBackend) Close() {
	if b.gl != nil {
		b.gl.Close()
		b.gl = nil
	}
	if b.dpy != 0 {
		if b.win != 0 && b.xDestroyWin != 0 {
			_, _, _ = purego.SyscallN(b.xDestroyWin, b.dpy, b.win)
			b.win = 0
		}
		if b.colormap != 0 && b.xFreeColormap != 0 {
			_, _, _ = purego.SyscallN(b.xFreeColormap, b.dpy, b.colormap)
			b.colormap = 0
		}
		if b.xCloseDisplay != 0 {
			_, _, _ = purego.SyscallN(b.xCloseDisplay, b.dpy)
			b.dpy = 0
		}
	}
}
