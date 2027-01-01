//go:build windows

package desktop

import (
	"fmt"
	"math"
	"syscall"
	"time"
	"unsafe"
)

var (
	opengl32 = syscall.NewLazyDLL("opengl32.dll")

	procChoosePixelFormat   = gdi32.NewProc("ChoosePixelFormat")
	procDescribePixelFormat = gdi32.NewProc("DescribePixelFormat")
	procSetPixelFormat      = gdi32.NewProc("SetPixelFormat")
	procSwapBuffers         = gdi32.NewProc("SwapBuffers")

	procWglCreateContext  = opengl32.NewProc("wglCreateContext")
	procWglDeleteContext  = opengl32.NewProc("wglDeleteContext")
	procWglMakeCurrent    = opengl32.NewProc("wglMakeCurrent")
	procWglGetProcAddress = opengl32.NewProc("wglGetProcAddress")
)

const (
	pfdDrawToWindow = 0x00000004
	pfdSupportGL    = 0x00000020
	pfdDoubleBuffer = 0x00000001
	pfdTypeRGBA     = 0
	pfdMainPlane    = 0

	wglCtxMajorARB      = 0x2091
	wglCtxMinorARB      = 0x2092
	wglCtxProfileARB    = 0x9126
	wglCtxCoreBitARB    = 0x00000001
	wglDrawToWindowARB  = 0x2001
	wglSupportOpenGLARB = 0x2010
	wglDoubleBufferARB  = 0x2011
	wglPixelTypeARB     = 0x2013
	wglColorBitsARB     = 0x2014
	wglDepthBitsARB     = 0x2022
	wglTypeRGBAARB      = 0x202B
	wglSampleBuffersARB = 0x2041
	wglSamplesARB       = 0x2042

	glDepthTest          = 0x0B71
	glBlend              = 0x0BE2
	glCullFace           = 0x0B44
	glMultisample        = 0x809D
	glLess               = 0x0201
	glOne                = 1
	glSrcAlpha           = 0x0302
	glOneMinusSrcAlpha   = 0x0303
	glDepthBufferBit     = 0x0100
	glColor              = 0x1800
	glTriangles          = 0x0004
	glTexture2D          = 0x0DE1
	glTexture0           = 0x84C0
	glTextureMagFilter   = 0x2800
	glTextureMinFilter   = 0x2801
	glTextureWrapS       = 0x2802
	glTextureWrapT       = 0x2803
	glLinear             = 0x2601
	glLinearMipmapLinear = 0x2703
	glClampToEdge        = 0x812F
	glRepeat             = 0x2901
	glRGBA               = 0x1908
	glRGBA8              = 0x8058
	glRed                = 0x1903
	glR8                 = 0x8229
	glUnsignedByte       = 0x1401
	glFloat              = 0x1406
	glArrayBuffer        = 0x8892
	glStreamDraw         = 0x88E0
	glStaticDraw         = 0x88E4
	glVertexShader       = 0x8B31
	glFragmentShader     = 0x8B30
	glCompileStatus      = 0x8B81
	glLinkStatus         = 0x8B82
	glUnpackAlignment    = 0x0CF5
)

type pixelFormatDescriptor struct {
	nSize           uint16
	nVersion        uint16
	dwFlags         uint32
	iPixelType      byte
	cColorBits      byte
	cRedBits        byte
	cRedShift       byte
	cGreenBits      byte
	cGreenShift     byte
	cBlueBits       byte
	cBlueShift      byte
	cAlphaBits      byte
	cAlphaShift     byte
	cAccumBits      byte
	cAccumRedBits   byte
	cAccumGreenBits byte
	cAccumBlueBits  byte
	cAccumAlphaBits byte
	cDepthBits      byte
	cStencilBits    byte
	cAuxBuffers     byte
	iLayerType      byte
	bReserved       byte
	dwLayerMask     uint32
	dwVisibleMask   uint32
	dwDamageMask    uint32
}

type glProcs struct {
	glClearBufferfv           uintptr
	glClear                   uintptr
	glViewport                uintptr
	glEnable                  uintptr
	glDisable                 uintptr
	glDepthFunc               uintptr
	glDepthMask               uintptr
	glBlendFunc               uintptr
	glDrawArrays              uintptr
	glReadPixels              uintptr
	glGetError                uintptr
	glPixelStorei             uintptr
	glGenTextures             uintptr
	glDeleteTextures          uintptr
	glBindTexture             uintptr
	glActiveTexture           uintptr
	glTexParameteri           uintptr
	glTexImage2D              uintptr
	glTexSubImage2D           uintptr
	glGenerateMipmap          uintptr
	glGenBuffers              uintptr
	glDeleteBuffers           uintptr
	glBindBuffer              uintptr
	glBufferData              uintptr
	glGenVertexArrays         uintptr
	glDeleteVertexArrays      uintptr
	glBindVertexArray         uintptr
	glEnableVertexAttrib      uintptr
	glVertexAttribPointer     uintptr
	glCreateShader            uintptr
	glDeleteShader            uintptr
	glShaderSource            uintptr
	glCompileShader           uintptr
	glGetShaderiv             uintptr
	glCreateProgram           uintptr
	glDeleteProgram           uintptr
	glAttachShader            uintptr
	glLinkProgram             uintptr
	glGetProgramiv            uintptr
	glUseProgram              uintptr
	glGetUniformLocation      uintptr
	glUniform1i               uintptr
	glUniform1fv              uintptr
	glUniform2fv              uintptr
	glUniform3fv              uintptr
	glUniform4fv              uintptr
	glUniformMatrix4fv        uintptr
	glGenFramebuffers         uintptr
	glDeleteFramebuffers      uintptr
	glBindFramebuffer         uintptr
	glFramebufferTexture2D    uintptr
	glCheckFramebufferStatus  uintptr
	glGenRenderbuffers        uintptr
	glDeleteRenderbuffers     uintptr
	glBindRenderbuffer        uintptr
	glRenderbufferStorage     uintptr
	glFramebufferRenderbuffer uintptr
	glDrawBuffer              uintptr
	glReadBuffer              uintptr
}

func loadGLProc(name string) uintptr {
	cstr := append([]byte(name), 0)
	addr, _, _ := procWglGetProcAddress.Call(uintptr(unsafe.Pointer(&cstr[0])))
	if addr == 0 || addr == 1 || addr == 2 || addr == 3 || addr == ^uintptr(0) {
		p := opengl32.NewProc(name)
		if p.Find() == nil {
			return p.Addr()
		}
		return 0
	}
	return addr
}

func loadGLProcs() (glProcs, bool) {
	p := glProcs{
		glClearBufferfv:           loadGLProc("glClearBufferfv"),
		glClear:                   loadGLProc("glClear"),
		glViewport:                loadGLProc("glViewport"),
		glEnable:                  loadGLProc("glEnable"),
		glDisable:                 loadGLProc("glDisable"),
		glDepthFunc:               loadGLProc("glDepthFunc"),
		glDepthMask:               loadGLProc("glDepthMask"),
		glBlendFunc:               loadGLProc("glBlendFunc"),
		glDrawArrays:              loadGLProc("glDrawArrays"),
		glReadPixels:              loadGLProc("glReadPixels"),
		glGetError:                loadGLProc("glGetError"),
		glPixelStorei:             loadGLProc("glPixelStorei"),
		glGenTextures:             loadGLProc("glGenTextures"),
		glDeleteTextures:          loadGLProc("glDeleteTextures"),
		glBindTexture:             loadGLProc("glBindTexture"),
		glActiveTexture:           loadGLProc("glActiveTexture"),
		glTexParameteri:           loadGLProc("glTexParameteri"),
		glTexImage2D:              loadGLProc("glTexImage2D"),
		glTexSubImage2D:           loadGLProc("glTexSubImage2D"),
		glGenerateMipmap:          loadGLProc("glGenerateMipmap"),
		glGenBuffers:              loadGLProc("glGenBuffers"),
		glDeleteBuffers:           loadGLProc("glDeleteBuffers"),
		glBindBuffer:              loadGLProc("glBindBuffer"),
		glBufferData:              loadGLProc("glBufferData"),
		glGenVertexArrays:         loadGLProc("glGenVertexArrays"),
		glDeleteVertexArrays:      loadGLProc("glDeleteVertexArrays"),
		glBindVertexArray:         loadGLProc("glBindVertexArray"),
		glEnableVertexAttrib:      loadGLProc("glEnableVertexAttribArray"),
		glVertexAttribPointer:     loadGLProc("glVertexAttribPointer"),
		glCreateShader:            loadGLProc("glCreateShader"),
		glDeleteShader:            loadGLProc("glDeleteShader"),
		glShaderSource:            loadGLProc("glShaderSource"),
		glCompileShader:           loadGLProc("glCompileShader"),
		glGetShaderiv:             loadGLProc("glGetShaderiv"),
		glCreateProgram:           loadGLProc("glCreateProgram"),
		glDeleteProgram:           loadGLProc("glDeleteProgram"),
		glAttachShader:            loadGLProc("glAttachShader"),
		glLinkProgram:             loadGLProc("glLinkProgram"),
		glGetProgramiv:            loadGLProc("glGetProgramiv"),
		glUseProgram:              loadGLProc("glUseProgram"),
		glGetUniformLocation:      loadGLProc("glGetUniformLocation"),
		glUniform1i:               loadGLProc("glUniform1i"),
		glUniform1fv:              loadGLProc("glUniform1fv"),
		glUniform2fv:              loadGLProc("glUniform2fv"),
		glUniform3fv:              loadGLProc("glUniform3fv"),
		glUniform4fv:              loadGLProc("glUniform4fv"),
		glUniformMatrix4fv:        loadGLProc("glUniformMatrix4fv"),
		glGenFramebuffers:         loadGLProc("glGenFramebuffers"),
		glDeleteFramebuffers:      loadGLProc("glDeleteFramebuffers"),
		glBindFramebuffer:         loadGLProc("glBindFramebuffer"),
		glFramebufferTexture2D:    loadGLProc("glFramebufferTexture2D"),
		glCheckFramebufferStatus:  loadGLProc("glCheckFramebufferStatus"),
		glGenRenderbuffers:        loadGLProc("glGenRenderbuffers"),
		glDeleteRenderbuffers:     loadGLProc("glDeleteRenderbuffers"),
		glBindRenderbuffer:        loadGLProc("glBindRenderbuffer"),
		glRenderbufferStorage:     loadGLProc("glRenderbufferStorage"),
		glFramebufferRenderbuffer: loadGLProc("glFramebufferRenderbuffer"),
		glDrawBuffer:              loadGLProc("glDrawBuffer"),
		glReadBuffer:              loadGLProc("glReadBuffer"),
	}
	ok := p.glCreateShader != 0 && p.glCreateProgram != 0 && p.glGenVertexArrays != 0 &&
		p.glGenBuffers != 0 && p.glTexSubImage2D != 0 && p.glUseProgram != 0 &&
		p.glClearBufferfv != 0 && p.glUniform1fv != 0 && p.glUniform2fv != 0 && p.glUniform3fv != 0
	return p, ok
}

func loadWGLBootstrapProcs() (choosePF, createCtx uintptr) {
	if ensureWinClass() != nil {
		return 0, 0
	}
	hInst, _, _ := procGetModuleHandleW.Call(0)
	dummyHwnd, _, _ := procCreateWindowExW.Call(
		0,
		winClassAtom,
		uintptr(unsafe.Pointer(utf16Ptr("EaseDesktopWGLBootstrap"))),
		wsOverlapped,
		0, 0, 1, 1,
		0, 0, hInst, 0,
	)
	if dummyHwnd == 0 {
		return 0, 0
	}
	defer func() { _, _, _ = procDestroyWindow.Call(dummyHwnd) }()

	dummyHDC, _, _ := procGetDC.Call(dummyHwnd)
	if dummyHDC == 0 {
		return 0, 0
	}
	defer func() { _, _, _ = procReleaseDC.Call(dummyHwnd, dummyHDC) }()

	pfd := pixelFormatDescriptor{
		nSize:      uint16(unsafe.Sizeof(pixelFormatDescriptor{})),
		nVersion:   1,
		dwFlags:    pfdDrawToWindow | pfdSupportGL | pfdDoubleBuffer,
		iPixelType: pfdTypeRGBA,
		cColorBits: 32,
		cDepthBits: 24,
		iLayerType: pfdMainPlane,
	}
	pf, _, _ := procChoosePixelFormat.Call(dummyHDC, uintptr(unsafe.Pointer(&pfd)))
	if pf == 0 {
		return 0, 0
	}
	if setOK, _, _ := procSetPixelFormat.Call(dummyHDC, pf, uintptr(unsafe.Pointer(&pfd))); setOK == 0 {
		return 0, 0
	}
	legacyCtx, _, _ := procWglCreateContext.Call(dummyHDC)
	if legacyCtx == 0 {
		return 0, 0
	}
	defer func() { _, _, _ = procWglDeleteContext.Call(legacyCtx) }()
	if mkOK, _, _ := procWglMakeCurrent.Call(dummyHDC, legacyCtx); mkOK == 0 {
		return 0, 0
	}
	defer func() { _, _, _ = procWglMakeCurrent.Call(0, 0) }()

	return loadGLProc("wglChoosePixelFormatARB"), loadGLProc("wglCreateContextAttribsARB")
}

func wglCreateCore33Context(hdc uintptr) (uintptr, bool, bool) {
	chooseARB, arbFn := loadWGLBootstrapProcs()
	if arbFn == 0 {
		return 0, false, false
	}

	var pfd pixelFormatDescriptor
	pfdSize := unsafe.Sizeof(pixelFormatDescriptor{})
	msaa := false
	setDone := false

	if chooseARB != 0 {
		for _, samples := range [2]int32{4, 2} {
			iAttribs := [...]int32{
				wglDrawToWindowARB, 1,
				wglSupportOpenGLARB, 1,
				wglDoubleBufferARB, 1,
				wglPixelTypeARB, wglTypeRGBAARB,
				wglColorBitsARB, 32,
				wglDepthBitsARB, 24,
				wglSampleBuffersARB, 1,
				wglSamplesARB, samples,
				0,
			}
			var pf int32
			var numFormats uint32
			ok, _, _ := syscall.SyscallN(
				chooseARB,
				hdc,
				uintptr(unsafe.Pointer(&iAttribs[0])),
				0,
				1,
				uintptr(unsafe.Pointer(&pf)),
				uintptr(unsafe.Pointer(&numFormats)),
			)
			if ok != 0 && numFormats > 0 && pf != 0 {
				descOK, _, _ := procDescribePixelFormat.Call(hdc, uintptr(pf), pfdSize, uintptr(unsafe.Pointer(&pfd)))
				if descOK != 0 {
					if setOK, _, _ := procSetPixelFormat.Call(hdc, uintptr(pf), uintptr(unsafe.Pointer(&pfd))); setOK != 0 {
						msaa = true
						setDone = true
						break
					}
				}
			}
		}
	}

	if !setDone {
		pfd = pixelFormatDescriptor{
			nSize:      uint16(pfdSize),
			nVersion:   1,
			dwFlags:    pfdDrawToWindow | pfdSupportGL | pfdDoubleBuffer,
			iPixelType: pfdTypeRGBA,
			cColorBits: 32,
			cDepthBits: 24,
			iLayerType: pfdMainPlane,
		}
		pf, _, _ := procChoosePixelFormat.Call(hdc, uintptr(unsafe.Pointer(&pfd)))
		if pf == 0 {
			return 0, false, false
		}
		if setOK, _, _ := procSetPixelFormat.Call(hdc, pf, uintptr(unsafe.Pointer(&pfd))); setOK == 0 {
			return 0, false, false
		}
	}

	attribs := [7]int32{
		wglCtxMajorARB, 3,
		wglCtxMinorARB, 3,
		wglCtxProfileARB, wglCtxCoreBitARB,
		0,
	}
	coreCtx, _, _ := syscall.SyscallN(arbFn, hdc, 0, uintptr(unsafe.Pointer(&attribs[0])))
	if coreCtx == 0 {
		return 0, false, false
	}
	if mkOK, _, _ := procWglMakeCurrent.Call(hdc, coreCtx); mkOK == 0 {
		_, _, _ = procWglDeleteContext.Call(coreCtx)
		return 0, false, false
	}
	if swapFn := loadGLProc("wglSwapIntervalEXT"); swapFn != 0 {
		_, _, _ = syscall.SyscallN(swapFn, 0)
	}
	return coreCtx, msaa, true
}

func (p *glProcs) compileShader(shType uintptr, src string) uint32 {
	sh, _, _ := syscall.SyscallN(p.glCreateShader, shType)
	if sh == 0 {
		return 0
	}
	b := []byte(src)
	ptr := &b[0]
	_, _, _ = syscall.SyscallN(p.glShaderSource, sh, 1, uintptr(unsafe.Pointer(&ptr)), 0)
	_, _, _ = syscall.SyscallN(p.glCompileShader, sh)
	var status int32
	_, _, _ = syscall.SyscallN(p.glGetShaderiv, sh, glCompileStatus, uintptr(unsafe.Pointer(&status)))
	if status == 0 {
		_, _, _ = syscall.SyscallN(p.glDeleteShader, sh)
		return 0
	}
	return uint32(sh)
}

func (p *glProcs) linkProgram(vsSrc, fsSrc string) uint32 {
	vs := p.compileShader(glVertexShader, vsSrc)
	fs := p.compileShader(glFragmentShader, fsSrc)
	if vs == 0 || fs == 0 {
		if vs != 0 {
			_, _, _ = syscall.SyscallN(p.glDeleteShader, uintptr(vs))
		}
		if fs != 0 {
			_, _, _ = syscall.SyscallN(p.glDeleteShader, uintptr(fs))
		}
		return 0
	}
	prog, _, _ := syscall.SyscallN(p.glCreateProgram)
	_, _, _ = syscall.SyscallN(p.glAttachShader, prog, uintptr(vs))
	_, _, _ = syscall.SyscallN(p.glAttachShader, prog, uintptr(fs))
	_, _, _ = syscall.SyscallN(p.glLinkProgram, prog)
	_, _, _ = syscall.SyscallN(p.glDeleteShader, uintptr(vs))
	_, _, _ = syscall.SyscallN(p.glDeleteShader, uintptr(fs))
	var status int32
	_, _, _ = syscall.SyscallN(p.glGetProgramiv, prog, glLinkStatus, uintptr(unsafe.Pointer(&status)))
	if status == 0 {
		_, _, _ = syscall.SyscallN(p.glDeleteProgram, prog)
		return 0
	}
	return uint32(prog)
}

func (p *glProcs) uniformLoc(prog uint32, name string) uintptr {
	cstr := append([]byte(name), 0)
	loc, _, _ := syscall.SyscallN(p.glGetUniformLocation, uintptr(prog), uintptr(unsafe.Pointer(&cstr[0])))
	return loc
}

func (p *glProcs) clearColor(r, g, b, a float32) {
	col := [4]float32{r, g, b, a}
	_, _, _ = syscall.SyscallN(p.glClearBufferfv, glColor, 0, uintptr(unsafe.Pointer(&col[0])))
}

func (p *glProcs) uniform1f(loc uintptr, v float32) {
	_, _, _ = syscall.SyscallN(p.glUniform1fv, loc, 1, uintptr(unsafe.Pointer(&v)))
}

func (p *glProcs) uniform2f(loc uintptr, x, y float32) {
	v := [2]float32{x, y}
	_, _, _ = syscall.SyscallN(p.glUniform2fv, loc, 1, uintptr(unsafe.Pointer(&v[0])))
}

func (p *glProcs) uniform3f(loc uintptr, x, y, z float32) {
	v := [3]float32{x, y, z}
	_, _, _ = syscall.SyscallN(p.glUniform3fv, loc, 1, uintptr(unsafe.Pointer(&v[0])))
}

type glWorldUniforms struct {
	lightVP, shadowMap, hasShadow                  uintptr
	tex, hasTex                                    uintptr
	roughMap, hasRoughMap                          uintptr
	metalMap, hasMetalMap                          uintptr
	normalMap, hasNormalMap, uvScale               uintptr
	objPos, objRot, objScale                       uintptr
	camPos, yaw, pitch, roll, scale, near, far     uintptr
	baseColor, emissive, glow, roughness           uintptr
	metalness, opacity, pattern, additive, isTorus uintptr
	sunDir, sunColor, sunIntensity                 uintptr
	skyColor, horizonColor, ambient, fog           uintptr
	exposure, tonemap, lightCount                  uintptr
	lightPosI, lightCol                            uintptr
}

type glPrimMesh struct {
	vao   uint32
	vbo   uint32
	count int32
}

// GLRenderer renders 2D/3D Ease scenes via pure-Go OpenGL 3.3 Core.
type GLRenderer struct {
	hwnd   uintptr
	hdc    uintptr
	hglrc  uintptr
	width  int
	height int
	msaa   bool
	p      glProcs

	blitProg uint32
	blitVAO  uint32
	blitTex  uint32
	blitW    int
	blitH    int

	worldProg  uint32
	worldU     glWorldUniforms
	worldPrims [6]glPrimMesh // indexed by WorldPrim* (1..5)
	dynPrims   map[string]glPrimMesh
	worldPost  glWorldPostState
	userTex    map[uint32]uint32

	ovProg    uint32
	ovVAO     uint32
	ovVBO     uint32
	ovUView   uintptr
	ovVerts   []float32
	ovAddRuns []OverlayRun

	spriteProg  uint32
	spriteVAO   uint32
	spriteVBO   uint32
	spriteUView uintptr
	spriteUTex  uintptr
	spriteQuads []SpriteQuad
	spriteBuf   []float32

	fontProg     uint32
	fontVAO      uint32
	fontVBO      uint32
	fontTexs     [3]uint32
	fontUView    uintptr
	fontUAtlas   uintptr
	fontUVsArr   [3]map[rune]GlyphUV
	fontVertsArr [3][]float32

	frameStart time.Time
	telemetry  FrameTelemetry
	curDraws   int
	curRasterV int
}

// NewGLRenderer initializes an OpenGL 3.3 Core renderer for the given Win32 HWND.
func NewGLRenderer(hwnd uintptr, width, height int) *GLRenderer {
	if hwnd == 0 {
		return nil
	}
	hdc, _, _ := procGetDC.Call(hwnd)
	if hdc == 0 {
		return nil
	}
	hglrc, msaa, ok := wglCreateCore33Context(hdc)
	if !ok {
		_, _, _ = procReleaseDC.Call(hwnd, hdc)
		return nil
	}
	procs, ok := loadGLProcs()
	if !ok {
		_, _, _ = procWglMakeCurrent.Call(0, 0)
		_, _, _ = procWglDeleteContext.Call(hglrc)
		_, _, _ = procReleaseDC.Call(hwnd, hdc)
		return nil
	}
	g := &GLRenderer{
		hwnd:   hwnd,
		hdc:    hdc,
		hglrc:  hglrc,
		width:  max(1, width),
		height: max(1, height),
		msaa:   msaa,
		p:      procs,
	}
	if !g.initPipelines() {
		g.Close()
		return nil
	}
	return g
}

func (g *GLRenderer) initPipelines() bool {
	g.blitProg = g.p.linkProgram(glBlitVS, glBlitFS)
	g.ovProg = g.p.linkProgram(glOverlay2DVS, glOverlay2DFS)
	g.fontProg = g.p.linkProgram(glFontVS, glFontFS)
	g.spriteProg = g.p.linkProgram(glSpriteVS, glSpriteFS)
	if g.blitProg == 0 || g.ovProg == 0 || g.fontProg == 0 || g.spriteProg == 0 {
		return false
	}

	_, _, _ = syscall.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&g.blitVAO)))
	_, _, _ = syscall.SyscallN(g.p.glGenTextures, 1, uintptr(unsafe.Pointer(&g.blitTex)))
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(g.blitTex))
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMinFilter, glLinear)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMagFilter, glLinear)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapS, glClampToEdge)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapT, glClampToEdge)

	_, _, _ = syscall.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&g.ovVAO)))
	_, _, _ = syscall.SyscallN(g.p.glGenBuffers, 1, uintptr(unsafe.Pointer(&g.ovVBO)))
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(g.ovVAO))
	_, _, _ = syscall.SyscallN(g.p.glBindBuffer, glArrayBuffer, uintptr(g.ovVBO))
	_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, 0)
	_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, 0, 2, glFloat, 0, 24, 0)
	_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, 1)
	_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, 1, 4, glFloat, 0, 24, 8)
	g.ovUView = g.p.uniformLoc(g.ovProg, "uViewport")

	g.ensureFontFamily(FontMono)

	_, _, _ = syscall.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&g.fontVAO)))
	_, _, _ = syscall.SyscallN(g.p.glGenBuffers, 1, uintptr(unsafe.Pointer(&g.fontVBO)))
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(g.fontVAO))
	_, _, _ = syscall.SyscallN(g.p.glBindBuffer, glArrayBuffer, uintptr(g.fontVBO))
	_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, 0)
	_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, 0, 2, glFloat, 0, 32, 0)
	_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, 1)
	_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, 1, 2, glFloat, 0, 32, 8)
	_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, 2)
	_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, 2, 4, glFloat, 0, 32, 16)
	g.fontUView = g.p.uniformLoc(g.fontProg, "uViewport")
	g.fontUAtlas = g.p.uniformLoc(g.fontProg, "uAtlas")

	_, _, _ = syscall.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&g.spriteVAO)))
	_, _, _ = syscall.SyscallN(g.p.glGenBuffers, 1, uintptr(unsafe.Pointer(&g.spriteVBO)))
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(g.spriteVAO))
	_, _, _ = syscall.SyscallN(g.p.glBindBuffer, glArrayBuffer, uintptr(g.spriteVBO))
	_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, 0)
	_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, 0, 2, glFloat, 0, 32, 0)
	_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, 1)
	_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, 1, 2, glFloat, 0, 32, 8)
	_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, 2)
	_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, 2, 4, glFloat, 0, 32, 16)
	g.spriteUView = g.p.uniformLoc(g.spriteProg, "uViewport")
	g.spriteUTex = g.p.uniformLoc(g.spriteProg, "uTex")
	g.initWorld3DPipeline()
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, 0)
	return true
}

func (g *GLRenderer) ensureFontFamily(family uint8) {
	if family > FontSerif {
		family = FontMono
	}
	if g.fontTexs[family] != 0 {
		return
	}
	atlas, uvs := BuildFontAtlasFamily(family)
	g.fontUVsArr[family] = uvs
	var tex uint32
	_, _, _ = syscall.SyscallN(g.p.glGenTextures, 1, uintptr(unsafe.Pointer(&tex)))
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(tex))
	_, _, _ = syscall.SyscallN(g.p.glPixelStorei, glUnpackAlignment, 1)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMinFilter, glLinear)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMagFilter, glLinear)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapS, glClampToEdge)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapT, glClampToEdge)
	_, _, _ = syscall.SyscallN(g.p.glTexImage2D, glTexture2D, 0, glR8, FontAtlasW, FontAtlasH, 0, glRed, glUnsignedByte, uintptr(unsafe.Pointer(&atlas[0])))
	g.fontTexs[family] = tex
}

func (g *GLRenderer) initWorld3DPipeline() {
	g.worldProg = g.p.linkProgram(glWorld3DVS, glWorld3DFS)
	if g.worldProg == 0 {
		return
	}
	u := func(name string) uintptr { return g.p.uniformLoc(g.worldProg, name) }
	g.worldU = glWorldUniforms{
		lightVP:      u("uLightVP"),
		shadowMap:    u("uShadowMap"),
		hasShadow:    u("uHasShadow"),
		tex:          u("uTex"),
		hasTex:       u("uHasTex"),
		roughMap:     u("uRoughMap"),
		hasRoughMap:  u("uHasRoughMap"),
		metalMap:     u("uMetalMap"),
		hasMetalMap:  u("uHasMetalMap"),
		normalMap:    u("uNormalMap"),
		hasNormalMap: u("uHasNormalMap"),
		uvScale:      u("uUVScale"),
		objPos:       u("uObjPos"),
		objRot:       u("uObjRot"),
		objScale:     u("uObjScale"),
		camPos:       u("uCamPos"),
		yaw:          u("uYaw"),
		pitch:        u("uPitch"),
		roll:         u("uRoll"),
		scale:        u("uScale"),
		near:         u("uNear"),
		far:          u("uFar"),
		baseColor:    u("uBaseColor"),
		emissive:     u("uEmissive"),
		glow:         u("uGlow"),
		roughness:    u("uRoughness"),
		metalness:    u("uMetalness"),
		opacity:      u("uOpacity"),
		pattern:      u("uPattern"),
		additive:     u("uAdditive"),
		isTorus:      u("uIsTorus"),
		sunDir:       u("uSunDir"),
		sunColor:     u("uSunColor"),
		sunIntensity: u("uSunIntensity"),
		skyColor:     u("uSkyColor"),
		horizonColor: u("uHorizonColor"),
		ambient:      u("uAmbient"),
		fog:          u("uFog"),
		exposure:     u("uExposure"),
		tonemap:      u("uTonemap"),
		lightCount:   u("uLightCount"),
		lightPosI:    u("uLightPosI[0]"),
		lightCol:     u("uLightCol[0]"),
	}
	upload := func(kind uint8, verts []float32) {
		g.worldPrims[kind] = g.uploadPrimVerts(verts)
	}
	upload(WorldPrimBox, BuildUnitBoxVerts())
	upload(WorldPrimSphere, BuildUnitSphereVerts(24, 14))
	upload(WorldPrimCylinder, BuildUnitCylinderVerts(24))
	upload(WorldPrimCapsule, BuildUnitCapsuleVerts(24, 8))
	upload(WorldPrimTorus, BuildUnitTorusVerts(32, 16))
	g.initWorldPost()
}

func (g *GLRenderer) uploadPrimVerts(verts []float32) glPrimMesh {
	var pm glPrimMesh
	if len(verts) < 8 {
		return pm
	}
	pm.count = int32(len(verts) / 8)
	_, _, _ = syscall.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&pm.vao)))
	_, _, _ = syscall.SyscallN(g.p.glGenBuffers, 1, uintptr(unsafe.Pointer(&pm.vbo)))
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(pm.vao))
	_, _, _ = syscall.SyscallN(g.p.glBindBuffer, glArrayBuffer, uintptr(pm.vbo))
	_, _, _ = syscall.SyscallN(g.p.glBufferData, glArrayBuffer, uintptr(len(verts)*4), uintptr(unsafe.Pointer(&verts[0])), glStaticDraw)
	_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, 0)
	_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, 0, 3, glFloat, 0, 32, 0)
	_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, 1)
	_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, 1, 3, glFloat, 0, 32, 12)
	_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, 2)
	_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, 2, 2, glFloat, 0, 32, 24)
	return pm
}

func (g *GLRenderer) resolvePropMesh(prop Prop3D) (glPrimMesh, Vec3) {
	if prop.MeshKind == WorldPrimBevel || prop.MeshKind == WorldPrimLathe || prop.MeshKind == WorldPrimExtrude || prop.MeshKind == WorldPrimSweep {
		var key string
		switch prop.MeshKind {
		case WorldPrimBevel:
			key = fmt.Sprintf("bevel:%.4f:%.4f:%.4f:%.4f", prop.MeshSize.X, prop.MeshSize.Y, prop.MeshSize.Z, prop.MeshRadius)
		case WorldPrimLathe:
			key = fmt.Sprintf("lathe:%d:%v", prop.MeshSegments, prop.MeshProfile)
		case WorldPrimSweep:
			key = fmt.Sprintf("sweep:%d:%v", prop.MeshSegments, prop.MeshProfile)
		default:
			key = fmt.Sprintf("extrude:%.4f:%d:%v:%v", prop.MeshSize.Z, prop.MeshUVMode, prop.MeshProfile, prop.MeshHoles)
		}
		if g.dynPrims == nil {
			g.dynPrims = make(map[string]glPrimMesh)
		}
		if pm, ok := g.dynPrims[key]; ok {
			return pm, prop.Scale
		}
		var md MeshData3D
		switch prop.MeshKind {
		case WorldPrimBevel:
			md = BuildBevelMeshData(prop.MeshSize.X, prop.MeshSize.Y, prop.MeshSize.Z, prop.MeshRadius)
		case WorldPrimLathe:
			md = BuildLatheMeshData(prop.MeshProfile, prop.MeshSegments)
		case WorldPrimSweep:
			md = BuildSweepMeshData(prop.MeshProfile, prop.MeshSegments)
		default:
			md = BuildExtrudeMeshDataWithUV(prop.MeshProfile, prop.MeshHoles, prop.MeshSize.Z, prop.MeshUVMode == 1)
		}
		pm := g.uploadPrimVerts(InterleavedPNU(md))
		g.dynPrims[key] = pm
		return pm, prop.Scale
	}
	if prop.MeshKind == 0 || int(prop.MeshKind) >= len(g.worldPrims) {
		return glPrimMesh{}, Vec3{}
	}
	sy := prop.MeshSize.Y * prop.Scale.Y
	if prop.MeshKind == WorldPrimCapsule {
		sy *= 0.5
	}
	return g.worldPrims[prop.MeshKind], Vec3{X: prop.MeshSize.X * prop.Scale.X, Y: sy, Z: prop.MeshSize.Z * prop.Scale.Z}
}

func (g *GLRenderer) bindTextureSlot(handle uint32, unit int, texLoc, hasLoc uintptr) {
	if handle > 0 {
		if tex, ok := g.userTex[handle]; ok && tex != 0 {
			_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0+uintptr(unit))
			_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(tex))
			_, _, _ = syscall.SyscallN(g.p.glUniform1i, texLoc, uintptr(unit))
			_, _, _ = syscall.SyscallN(g.p.glUniform1i, hasLoc, 1)
			return
		}
	}
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, hasLoc, 0)
}

func (g *GLRenderer) bindMaterialTextures(mat Material3D) {
	g.bindTextureSlot(mat.Texture, 0, g.worldU.tex, g.worldU.hasTex)
	g.bindTextureSlot(mat.RoughnessMap, 3, g.worldU.roughMap, g.worldU.hasRoughMap)
	g.bindTextureSlot(mat.MetalnessMap, 4, g.worldU.metalMap, g.worldU.hasMetalMap)
	g.bindTextureSlot(mat.NormalMap, 5, g.worldU.normalMap, g.worldU.hasNormalMap)
	_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
}

func (g *GLRenderer) drawWorldProp(prop Prop3D) {
	pm, objScale := g.resolvePropMesh(prop)
	if pm.vao == 0 || pm.count <= 0 {
		return
	}
	g.p.uniform3f(g.worldU.objPos, float32(prop.Pos.X), float32(prop.Pos.Y), float32(prop.Pos.Z))
	g.p.uniform3f(g.worldU.objRot, float32(prop.Rot.X), float32(prop.Rot.Y), float32(prop.Rot.Z))
	g.p.uniform3f(g.worldU.objScale, float32(objScale.X), float32(objScale.Y), float32(objScale.Z))
	g.p.uniform3f(g.worldU.baseColor, float32(prop.Material.Color.R)/255, float32(prop.Material.Color.G)/255, float32(prop.Material.Color.B)/255)
	g.p.uniform3f(g.worldU.emissive, float32(prop.Material.Emissive.R)/255, float32(prop.Material.Emissive.G)/255, float32(prop.Material.Emissive.B)/255)
	g.p.uniform1f(g.worldU.glow, float32(prop.Material.Glow))
	g.p.uniform1f(g.worldU.roughness, float32(prop.Material.Roughness))
	g.p.uniform1f(g.worldU.metalness, float32(prop.Material.Metalness))
	g.p.uniform1f(g.worldU.opacity, float32(prop.Material.Opacity))
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU.pattern, uintptr(prop.Material.Pattern))
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU.additive, uintptr(prop.Material.Blend))
	var isT uintptr
	if prop.MeshKind == WorldPrimTorus {
		isT = 1
	}
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU.isTorus, isT)
	ux, uy := float32(prop.Material.UVScale.X), float32(prop.Material.UVScale.Y)
	if ux == 0 && uy == 0 {
		ux, uy = 1, 1
	}
	g.p.uniform2f(g.worldU.uvScale, ux, uy)
	g.bindMaterialTextures(prop.Material)
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(pm.vao))
	_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, uintptr(pm.count))
	g.curDraws++
	g.curRasterV += int(pm.count)
}

// RenderWorld renders a declarative World3D scene using cached GPU primitives and PBR-lite materials.
func (g *GLRenderer) RenderWorld(w *World3D) {
	if g == nil || w == nil || g.worldProg == 0 || len(w.Props) == 0 {
		return
	}
	fovDeg := w.Cam.FOVDeg
	if fovDeg <= 1 || fovDeg >= 179 {
		fovDeg = 70
	}
	tanHalf := math.Tan((fovDeg * math.Pi / 180.0) * 0.5)
	scaleY := float32(1.0 / tanHalf)
	scaleX := scaleY * (float32(g.height) / float32(max(1, g.width)))

	lightVP := BuildAutoFitLightVPMatrix(w.Sun.Dir, w.Cam.Pos, w.Props)
	hasShadow := g.renderShadowPass(w, &lightVP)
	useHDR := g.ensureHDRFBOs()
	if useHDR {
		_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(g.worldPost.hdrFBO))
		g.p.clearColor(
			float32(math.Pow(float64(w.Env.Horizon.R)/255.0, 2.2)),
			float32(math.Pow(float64(w.Env.Horizon.G)/255.0, 2.2)),
			float32(math.Pow(float64(w.Env.Horizon.B)/255.0, 2.2)),
			1.0,
		)
		_, _, _ = syscall.SyscallN(g.p.glClear, glDepthBufferBit)
	}

	_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	_, _, _ = syscall.SyscallN(g.p.glEnable, glDepthTest)
	_, _, _ = syscall.SyscallN(g.p.glDepthFunc, glLess)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glCullFace)
	_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(g.worldProg))

	if g.p.glUniformMatrix4fv != 0 {
		_, _, _ = syscall.SyscallN(g.p.glUniformMatrix4fv, g.worldU.lightVP, 1, 0, uintptr(unsafe.Pointer(&lightVP[0])))
	}
	var shFlag uintptr
	if hasShadow {
		shFlag = 1
		_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture2)
		_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(g.worldPost.shadowTex))
		_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU.shadowMap, 2)
		_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
	}
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU.hasShadow, shFlag)

	g.p.uniform3f(g.worldU.camPos, float32(w.Cam.Pos.X), float32(w.Cam.Pos.Y), float32(w.Cam.Pos.Z))
	g.p.uniform2f(g.worldU.yaw, float32(math.Cos(w.Cam.Yaw)), float32(math.Sin(w.Cam.Yaw)))
	g.p.uniform2f(g.worldU.pitch, float32(math.Cos(w.Cam.Pitch)), float32(math.Sin(w.Cam.Pitch)))
	g.p.uniform2f(g.worldU.roll, float32(math.Cos(w.Cam.Roll)), float32(math.Sin(w.Cam.Roll)))
	g.p.uniform2f(g.worldU.scale, scaleX, scaleY)
	g.p.uniform1f(g.worldU.near, 0.15)
	g.p.uniform1f(g.worldU.far, 1000.0)

	g.p.uniform3f(g.worldU.sunDir, float32(w.Sun.Dir.X), float32(w.Sun.Dir.Y), float32(w.Sun.Dir.Z))
	g.p.uniform3f(g.worldU.sunColor, float32(w.Sun.Color.R)/255, float32(w.Sun.Color.G)/255, float32(w.Sun.Color.B)/255)
	g.p.uniform1f(g.worldU.sunIntensity, float32(w.Sun.Intensity))
	g.p.uniform3f(g.worldU.skyColor, float32(w.Env.Sky.R)/255, float32(w.Env.Sky.G)/255, float32(w.Env.Sky.B)/255)
	g.p.uniform3f(g.worldU.horizonColor, float32(w.Env.Horizon.R)/255, float32(w.Env.Horizon.G)/255, float32(w.Env.Horizon.B)/255)
	g.p.uniform1f(g.worldU.ambient, float32(w.Env.Ambient))
	g.p.uniform1f(g.worldU.fog, float32(w.Env.Fog))
	g.p.uniform1f(g.worldU.exposure, float32(w.Env.Exposure))
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU.tonemap, uintptr(w.Env.Tonemap))

	lc := min(len(w.Lights), 16)
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU.lightCount, uintptr(lc))
	if lc > 0 && g.p.glUniform4fv != 0 {
		var lPos [16 * 4]float32
		var lCol [16 * 3]float32
		for i := range lc {
			l := w.Lights[i]
			lPos[i*4], lPos[i*4+1], lPos[i*4+2], lPos[i*4+3] = float32(l.Pos.X), float32(l.Pos.Y), float32(l.Pos.Z), float32(l.Intensity)
			lCol[i*3], lCol[i*3+1], lCol[i*3+2] = float32(l.R), float32(l.G), float32(l.B)
		}
		_, _, _ = syscall.SyscallN(g.p.glUniform4fv, g.worldU.lightPosI, uintptr(lc), uintptr(unsafe.Pointer(&lPos[0])))
		_, _, _ = syscall.SyscallN(g.p.glUniform3fv, g.worldU.lightCol, uintptr(lc), uintptr(unsafe.Pointer(&lCol[0])))
	}

	// Pass 1: opaque props (blend == normal, opacity >= 0.999)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glBlend)
	for _, prop := range w.Props {
		if prop.Material.Blend == 0 && prop.Material.Opacity >= 0.999 {
			g.drawWorldProp(prop)
		}
	}
	// Pass 2: alpha-blended props (blend == normal, opacity < 0.999)
	_, _, _ = syscall.SyscallN(g.p.glEnable, glBlend)
	_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)
	if g.p.glDepthMask != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDepthMask, 0)
	}
	for _, prop := range w.Props {
		if prop.Material.Blend == 0 && prop.Material.Opacity < 0.999 && prop.Material.Opacity > 0.001 {
			g.drawWorldProp(prop)
		}
	}
	// Pass 3: additive volumetric Fresnel props (blend == add)
	_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOne)
	for _, prop := range w.Props {
		if prop.Material.Blend != 0 && prop.Material.Opacity > 0.001 {
			g.drawWorldProp(prop)
		}
	}
	if g.p.glDepthMask != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDepthMask, 1)
	}
	if useHDR {
		g.runBloomAndComposite(w)
	}
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, 0)
}

// UploadTexture uploads an RGBA8 procedural texture keyed by a 1-based handle.
func (g *GLRenderer) UploadTexture(handle uint32, rgba []byte, width, height int) {
	if g == nil || handle == 0 || width < 1 || height < 1 || len(rgba) < width*height*4 {
		return
	}
	if g.userTex == nil {
		g.userTex = make(map[uint32]uint32)
	}
	tex := g.userTex[handle]
	if tex == 0 {
		_, _, _ = syscall.SyscallN(g.p.glGenTextures, 1, uintptr(unsafe.Pointer(&tex)))
		if tex == 0 {
			return
		}
		g.userTex[handle] = tex
	}
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(tex))
	_, _, _ = syscall.SyscallN(g.p.glPixelStorei, glUnpackAlignment, 4)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapS, glRepeat)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapT, glRepeat)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMagFilter, glLinear)
	if g.p.glGenerateMipmap != 0 {
		_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMinFilter, glLinearMipmapLinear)
	} else {
		_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMinFilter, glLinear)
	}
	_, _, _ = syscall.SyscallN(g.p.glTexImage2D, glTexture2D, 0, glRGBA8, uintptr(width), uintptr(height), 0, glRGBA, glUnsignedByte, uintptr(unsafe.Pointer(&rgba[0])))
	if g.p.glGenerateMipmap != 0 {
		_, _, _ = syscall.SyscallN(g.p.glGenerateMipmap, glTexture2D)
	}
}

// FontUVsFor returns the packed glyph UV map for the requested font family.
func (g *GLRenderer) FontUVsFor(family uint8) map[rune]GlyphUV {
	if family > FontSerif {
		family = FontMono
	}
	g.ensureFontFamily(family)
	return g.fontUVsArr[family]
}

// Resize updates the renderer viewport dimensions.
func (g *GLRenderer) Resize(width, height int) {
	g.width = max(1, width)
	g.height = max(1, height)
}

// Clear clears the color and depth buffers and resets per-frame vertex batches.
func (g *GLRenderer) Clear(col RGBA) {
	g.frameStart = time.Now()
	g.curDraws = 0
	g.curRasterV = 0
	_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	g.p.clearColor(float32(col.R)/255, float32(col.G)/255, float32(col.B)/255, 1.0)
	_, _, _ = syscall.SyscallN(g.p.glClear, glDepthBufferBit)
	g.ovVerts = g.ovVerts[:0]
	g.ovAddRuns = g.ovAddRuns[:0]
	g.spriteQuads = g.spriteQuads[:0]
	for i := range g.fontVertsArr {
		g.fontVertsArr[i] = g.fontVertsArr[i][:0]
	}
}

// BlitRGBA uploads an RGBA8 pixel buffer and draws it across the viewport.
func (g *GLRenderer) BlitRGBA(rgbaBytes []byte, srcW, srcH int) {
	if srcW < 1 || srcH < 1 || len(rgbaBytes) < srcW*srcH*4 {
		return
	}
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(g.blitTex))
	_, _, _ = syscall.SyscallN(g.p.glPixelStorei, glUnpackAlignment, 4)
	if g.blitW != srcW || g.blitH != srcH {
		g.blitW = srcW
		g.blitH = srcH
		_, _, _ = syscall.SyscallN(g.p.glTexImage2D, glTexture2D, 0, glRGBA8, uintptr(srcW), uintptr(srcH), 0, glRGBA, glUnsignedByte, 0)
	}
	_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	_, _, _ = syscall.SyscallN(g.p.glDisable, glDepthTest)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glCullFace)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glBlend)
	_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(g.blitProg))
	_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(g.blitTex))
	_, _, _ = syscall.SyscallN(g.p.glTexSubImage2D, glTexture2D, 0, 0, 0, uintptr(srcW), uintptr(srcH), glRGBA, glUnsignedByte, uintptr(unsafe.Pointer(&rgbaBytes[0])))
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(g.blitVAO))
	_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, 3)
	g.curDraws++
}

// SetOverlayVerts sets the 2D overlay vertex buffer for the current frame.
func (g *GLRenderer) SetOverlayVerts(v []float32) {
	g.ovVerts = append(g.ovVerts[:0], v...)
}

// SetOverlayAddRuns sets the additive-blend vertex spans for the current frame.
func (g *GLRenderer) SetOverlayAddRuns(runs []OverlayRun) {
	g.ovAddRuns = append(g.ovAddRuns[:0], runs...)
}

// SetSprites sets the textured 2D sprite quads for the current frame.
func (g *GLRenderer) SetSprites(sprites []SpriteQuad) {
	g.spriteQuads = append(g.spriteQuads[:0], sprites...)
}

const (
	glSpriteVS = "#version 330 core\n" +
		"layout(location=0) in vec2 aPos;\n" +
		"layout(location=1) in vec2 aUV;\n" +
		"layout(location=2) in vec4 aCol;\n" +
		"uniform vec2 uViewport;\n" +
		"out vec2 vUV;\n" +
		"out vec4 vCol;\n" +
		"void main() {\n" +
		"  float nx = (aPos.x / uViewport.x) * 2.0 - 1.0;\n" +
		"  float ny = 1.0 - (aPos.y / uViewport.y) * 2.0;\n" +
		"  gl_Position = vec4(nx, ny, 0.0, 1.0);\n" +
		"  vUV = aUV;\n" +
		"  vCol = aCol;\n" +
		"}\n\x00"

	glSpriteFS = "#version 330 core\n" +
		"in vec2 vUV;\n" +
		"in vec4 vCol;\n" +
		"uniform sampler2D uTex;\n" +
		"out vec4 outColor;\n" +
		"void main() {\n" +
		"  outColor = texture(uTex, vUV) * vCol;\n" +
		"}\n\x00"
)

// drawSprites renders queued textured 2D sprites in submission order.
func (g *GLRenderer) drawSprites() {
	if len(g.spriteQuads) == 0 || g.spriteProg == 0 || len(g.userTex) == 0 {
		return
	}
	if g.msaa {
		_, _, _ = syscall.SyscallN(g.p.glDisable, glMultisample)
	}
	_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(g.spriteProg))
	g.p.uniform2f(g.spriteUView, float32(g.width), float32(g.height))
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.spriteUTex, 0)
	_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(g.spriteVAO))
	_, _, _ = syscall.SyscallN(g.p.glBindBuffer, glArrayBuffer, uintptr(g.spriteVBO))
	for _, sp := range g.spriteQuads {
		tex := g.userTex[sp.Texture]
		if tex == 0 {
			continue
		}
		g.spriteBuf = AppendSpriteQuad(g.spriteBuf[:0], sp)
		if len(g.spriteBuf) == 0 {
			continue
		}
		if sp.Add {
			_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOne)
		} else {
			_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)
		}
		_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(tex))
		_, _, _ = syscall.SyscallN(g.p.glBufferData, glArrayBuffer, uintptr(len(g.spriteBuf)*4), uintptr(unsafe.Pointer(&g.spriteBuf[0])), glStreamDraw)
		_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, 6)
		g.curDraws++
	}
	_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)
}

// SetFontVertsFor sets the font vertex buffer for the requested font family.
func (g *GLRenderer) SetFontVertsFor(family uint8, v []float32) {
	if family > FontSerif {
		family = FontMono
	}
	g.fontVertsArr[family] = append(g.fontVertsArr[family][:0], v...)
}

func (g *GLRenderer) drawOverlaySpans(ovVertCount int) {
	if ovVertCount <= 0 {
		return
	}
	if g.msaa {
		_, _, _ = syscall.SyscallN(g.p.glEnable, glMultisample)
	}
	_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(g.ovProg))
	g.p.uniform2f(g.ovUView, float32(g.width), float32(g.height))
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(g.ovVAO))
	_, _, _ = syscall.SyscallN(g.p.glBindBuffer, glArrayBuffer, uintptr(g.ovVBO))
	_, _, _ = syscall.SyscallN(g.p.glBufferData, glArrayBuffer, uintptr(len(g.ovVerts)*4), uintptr(unsafe.Pointer(&g.ovVerts[0])), glStreamDraw)

	cursor := 0
	for _, run := range g.ovAddRuns {
		s := max(cursor, min(run.Start, ovVertCount))
		e := max(s, min(run.End, ovVertCount))
		if s > cursor {
			_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)
			_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, uintptr(cursor), uintptr(s-cursor))
			g.curDraws++
		}
		if e > s {
			_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOne)
			_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, uintptr(s), uintptr(e-s))
			g.curDraws++
		}
		cursor = e
	}
	if cursor < ovVertCount {
		_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)
		_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, uintptr(cursor), uintptr(ovVertCount-cursor))
		g.curDraws++
	}
	_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)
}

// FlushAndSwap draws batched 2D overlay & font passes and swaps the backbuffer.
func (g *GLRenderer) FlushAndSwap() {
	_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	_, _, _ = syscall.SyscallN(g.p.glDisable, glDepthTest)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glCullFace)
	_, _, _ = syscall.SyscallN(g.p.glEnable, glBlend)
	_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)

	g.drawSprites()
	ovVertCount := len(g.ovVerts) / 6
	g.drawOverlaySpans(ovVertCount)

	fontVertCount := 0
	for fam := range uint8(3) {
		fv := g.fontVertsArr[fam]
		vc := len(fv) / 8
		if vc == 0 {
			continue
		}
		g.ensureFontFamily(fam)
		if g.fontTexs[fam] == 0 {
			continue
		}
		if g.msaa {
			_, _, _ = syscall.SyscallN(g.p.glDisable, glMultisample)
		}
		_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(g.fontProg))
		g.p.uniform2f(g.fontUView, float32(g.width), float32(g.height))
		_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.fontUAtlas, 0)
		_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
		_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(g.fontTexs[fam]))
		_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(g.fontVAO))
		_, _, _ = syscall.SyscallN(g.p.glBindBuffer, glArrayBuffer, uintptr(g.fontVBO))
		_, _, _ = syscall.SyscallN(g.p.glBufferData, glArrayBuffer, uintptr(len(fv)*4), uintptr(unsafe.Pointer(&fv[0])), glStreamDraw)
		_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, uintptr(vc))
		fontVertCount += vc
		g.curDraws++
	}

	g.ovVerts = g.ovVerts[:0]
	g.ovAddRuns = g.ovAddRuns[:0]
	g.spriteQuads = g.spriteQuads[:0]
	for i := range g.fontVertsArr {
		g.fontVertsArr[i] = g.fontVertsArr[i][:0]
	}
	_, _, _ = procSwapBuffers.Call(g.hdc)

	ns := time.Since(g.frameStart).Nanoseconds()
	if ns <= 0 {
		ns = 1
	}
	g.telemetry = FrameTelemetry{
		DrawCalls:    g.curDraws,
		OverlayVerts: ovVertCount,
		FontVerts:    fontVertCount,
		RasterVerts:  g.curRasterV,
		MSAA:         g.msaa,
		LastFrameNs:  ns,
	}
}

// ReadPixelsRGBA reads RGBA8 pixels from the active framebuffer and returns any GL error code.
func (g *GLRenderer) ReadPixelsRGBA(x, y, w, h int) ([]byte, uint32) {
	if w <= 0 || h <= 0 || g.p.glReadPixels == 0 {
		return nil, 0
	}
	buf := make([]byte, w*h*4)
	_, _, _ = syscall.SyscallN(g.p.glReadPixels, uintptr(x), uintptr(y), uintptr(w), uintptr(h), glRGBA, glUnsignedByte, uintptr(unsafe.Pointer(&buf[0])))
	errCode, _, _ := syscall.SyscallN(g.p.glGetError)
	return buf, uint32(errCode)
}

// LastTelemetry returns the telemetry recorded on the most recent FlushAndSwap.
func (g *GLRenderer) LastTelemetry() FrameTelemetry {
	return g.telemetry
}

// Close releases OpenGL resources and destroys the WGL context.
func (g *GLRenderer) Close() {
	if g == nil {
		return
	}
	if g.blitTex != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDeleteTextures, 1, uintptr(unsafe.Pointer(&g.blitTex)))
	}
	for i := range g.fontTexs {
		if g.fontTexs[i] != 0 {
			_, _, _ = syscall.SyscallN(g.p.glDeleteTextures, 1, uintptr(unsafe.Pointer(&g.fontTexs[i])))
		}
	}
	for _, tex := range g.userTex {
		if tex != 0 {
			t := tex
			_, _, _ = syscall.SyscallN(g.p.glDeleteTextures, 1, uintptr(unsafe.Pointer(&t)))
		}
	}
	for _, buf := range []*uint32{&g.ovVBO, &g.fontVBO, &g.spriteVBO} {
		if *buf != 0 {
			_, _, _ = syscall.SyscallN(g.p.glDeleteBuffers, 1, uintptr(unsafe.Pointer(buf)))
		}
	}
	for i := range g.worldPrims {
		if g.worldPrims[i].vbo != 0 {
			_, _, _ = syscall.SyscallN(g.p.glDeleteBuffers, 1, uintptr(unsafe.Pointer(&g.worldPrims[i].vbo)))
		}
		if g.worldPrims[i].vao != 0 {
			_, _, _ = syscall.SyscallN(g.p.glDeleteVertexArrays, 1, uintptr(unsafe.Pointer(&g.worldPrims[i].vao)))
		}
	}
	for _, vao := range []*uint32{&g.blitVAO, &g.ovVAO, &g.fontVAO, &g.spriteVAO} {
		if *vao != 0 {
			_, _, _ = syscall.SyscallN(g.p.glDeleteVertexArrays, 1, uintptr(unsafe.Pointer(vao)))
		}
	}
	for _, prog := range []*uint32{&g.blitProg, &g.worldProg, &g.ovProg, &g.fontProg, &g.spriteProg} {
		if *prog != 0 {
			_, _, _ = syscall.SyscallN(g.p.glDeleteProgram, uintptr(*prog))
		}
	}
	g.closeWorldPost()
	if g.hglrc != 0 {
		_, _, _ = procWglMakeCurrent.Call(0, 0)
		_, _, _ = procWglDeleteContext.Call(g.hglrc)
		g.hglrc = 0
	}
	if g.hdc != 0 && g.hwnd != 0 {
		_, _, _ = procReleaseDC.Call(g.hwnd, g.hdc)
		g.hdc = 0
	}
}
