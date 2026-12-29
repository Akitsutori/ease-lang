//go:build windows

package main

import (
	"math"
	"syscall"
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

	glDepthTest        = 0x0B71
	glBlend            = 0x0BE2
	glCullFace         = 0x0B44
	glMultisample      = 0x809D
	glLess             = 0x0201
	glOne              = 1
	glSrcAlpha         = 0x0302
	glOneMinusSrcAlpha = 0x0303
	glColorBufferBit   = 0x4000
	glDepthBufferBit   = 0x0100
	glColor            = 0x1800
	glTriangles        = 0x0004
	glTexture2D        = 0x0DE1
	glTexture0         = 0x84C0
	glTextureMagFilter = 0x2800
	glTextureMinFilter = 0x2801
	glTextureWrapS     = 0x2802
	glTextureWrapT     = 0x2803
	glLinear           = 0x2601
	glNearest          = 0x2600
	glClampToEdge      = 0x812F
	glRGBA             = 0x1908
	glRGBA8            = 0x8058
	glRed              = 0x1903
	glR8               = 0x8229
	glUnsignedByte     = 0x1401
	glFloat            = 0x1406
	glArrayBuffer      = 0x8892
	glStreamDraw       = 0x88E0
	glVertexShader     = 0x8B31
	glFragmentShader   = 0x8B30
	glCompileStatus    = 0x8B81
	glLinkStatus       = 0x8B82
	glUnpackAlignment  = 0x0CF5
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
	glClearBufferfv       uintptr
	glClear               uintptr
	glViewport            uintptr
	glEnable              uintptr
	glDisable             uintptr
	glDepthFunc           uintptr
	glDepthMask           uintptr
	glBlendFunc           uintptr
	glDrawArrays          uintptr
	glGetError            uintptr
	glPixelStorei         uintptr
	glGenTextures         uintptr
	glDeleteTextures      uintptr
	glBindTexture         uintptr
	glActiveTexture       uintptr
	glTexParameteri       uintptr
	glTexImage2D          uintptr
	glTexSubImage2D       uintptr
	glGenBuffers          uintptr
	glDeleteBuffers       uintptr
	glBindBuffer          uintptr
	glBufferData          uintptr
	glGenVertexArrays     uintptr
	glDeleteVertexArrays  uintptr
	glBindVertexArray     uintptr
	glEnableVertexAttrib  uintptr
	glVertexAttribPointer uintptr
	glCreateShader        uintptr
	glDeleteShader        uintptr
	glShaderSource        uintptr
	glCompileShader       uintptr
	glGetShaderiv         uintptr
	glCreateProgram       uintptr
	glDeleteProgram       uintptr
	glAttachShader        uintptr
	glLinkProgram         uintptr
	glGetProgramiv        uintptr
	glUseProgram          uintptr
	glGetUniformLocation  uintptr
	glUniform1i           uintptr
	glUniform1fv          uintptr
	glUniform2fv          uintptr
	glUniform3fv          uintptr
	glUniform4fv          uintptr
}

func loadGLProc(name string) uintptr {
	cstr := append([]byte(name), 0)
	addr, _, _ := procWglGetProcAddress.Call(uintptr(unsafe.Pointer(&cstr[0])))
	// wglGetProcAddress returns 0, 1, 2, 3, or -1 for GL 1.1 core symbols.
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
		glClearBufferfv:       loadGLProc("glClearBufferfv"),
		glClear:               loadGLProc("glClear"),
		glViewport:            loadGLProc("glViewport"),
		glEnable:              loadGLProc("glEnable"),
		glDisable:             loadGLProc("glDisable"),
		glDepthFunc:           loadGLProc("glDepthFunc"),
		glDepthMask:           loadGLProc("glDepthMask"),
		glBlendFunc:           loadGLProc("glBlendFunc"),
		glDrawArrays:          loadGLProc("glDrawArrays"),
		glGetError:            loadGLProc("glGetError"),
		glPixelStorei:         loadGLProc("glPixelStorei"),
		glGenTextures:         loadGLProc("glGenTextures"),
		glDeleteTextures:      loadGLProc("glDeleteTextures"),
		glBindTexture:         loadGLProc("glBindTexture"),
		glActiveTexture:       loadGLProc("glActiveTexture"),
		glTexParameteri:       loadGLProc("glTexParameteri"),
		glTexImage2D:          loadGLProc("glTexImage2D"),
		glTexSubImage2D:       loadGLProc("glTexSubImage2D"),
		glGenBuffers:          loadGLProc("glGenBuffers"),
		glDeleteBuffers:       loadGLProc("glDeleteBuffers"),
		glBindBuffer:          loadGLProc("glBindBuffer"),
		glBufferData:          loadGLProc("glBufferData"),
		glGenVertexArrays:     loadGLProc("glGenVertexArrays"),
		glDeleteVertexArrays:  loadGLProc("glDeleteVertexArrays"),
		glBindVertexArray:     loadGLProc("glBindVertexArray"),
		glEnableVertexAttrib:  loadGLProc("glEnableVertexAttribArray"),
		glVertexAttribPointer: loadGLProc("glVertexAttribPointer"),
		glCreateShader:        loadGLProc("glCreateShader"),
		glDeleteShader:        loadGLProc("glDeleteShader"),
		glShaderSource:        loadGLProc("glShaderSource"),
		glCompileShader:       loadGLProc("glCompileShader"),
		glGetShaderiv:         loadGLProc("glGetShaderiv"),
		glCreateProgram:       loadGLProc("glCreateProgram"),
		glDeleteProgram:       loadGLProc("glDeleteProgram"),
		glAttachShader:        loadGLProc("glAttachShader"),
		glLinkProgram:         loadGLProc("glLinkProgram"),
		glGetProgramiv:        loadGLProc("glGetProgramiv"),
		glUseProgram:          loadGLProc("glUseProgram"),
		glGetUniformLocation:  loadGLProc("glGetUniformLocation"),
		glUniform1i:           loadGLProc("glUniform1i"),
		glUniform1fv:          loadGLProc("glUniform1fv"),
		glUniform2fv:          loadGLProc("glUniform2fv"),
		glUniform3fv:          loadGLProc("glUniform3fv"),
		glUniform4fv:          loadGLProc("glUniform4fv"),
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
		uintptr(unsafe.Pointer(utf16Ptr("EaseWGLBootstrap"))),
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
	setOK, _, _ := procSetPixelFormat.Call(dummyHDC, pf, uintptr(unsafe.Pointer(&pfd)))
	if setOK == 0 {
		return 0, 0
	}
	legacyCtx, _, _ := procWglCreateContext.Call(dummyHDC)
	if legacyCtx == 0 {
		return 0, 0
	}
	defer func() { _, _, _ = procWglDeleteContext.Call(legacyCtx) }()
	mkOK, _, _ := procWglMakeCurrent.Call(dummyHDC, legacyCtx)
	if mkOK == 0 {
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
		setOK, _, _ := procSetPixelFormat.Call(hdc, pf, uintptr(unsafe.Pointer(&pfd)))
		if setOK == 0 {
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

	// Disable blocking VSync here because runStepLoop already paces frames cleanly via TargetFps.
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

type glRasterUniforms struct {
	camPos, yaw, pitch, roll, scale, near, far uintptr
}

type glRenderer struct {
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
	blitRGBA []byte

	rasterProg uint32
	rasterVAO  uint32
	rasterVBO  uint32
	rasterU    glRasterUniforms
	rasterVert []float32

	worldProg  uint32
	worldU     hostWorldUniforms
	worldPrims [5]hostPrimMesh

	ovProg    uint32
	ovVAO     uint32
	ovVBO     uint32
	ovUView   uintptr
	ovVerts   []float32
	ovAddRuns []overlayRun

	fontProg   uint32
	fontVAO    uint32
	fontVBO    uint32
	fontTex    uint32
	fontUView  uintptr
	fontUAtlas uintptr
	fontUVs    map[rune]glyphUV
	fontVerts  []float32
}

func newGLRenderer(hwnd uintptr, width, height int) *glRenderer {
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
	g := &glRenderer{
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

func (g *glRenderer) initPipelines() bool {
	g.blitProg = g.p.linkProgram(glBlitVS, glBlitFS)
	g.rasterProg = g.p.linkProgram(glRasterVS, glRasterFS)
	g.ovProg = g.p.linkProgram(glOverlay2DVS, glOverlay2DFS)
	g.fontProg = g.p.linkProgram(glFontVS, glFontFS)
	if g.blitProg == 0 || g.rasterProg == 0 || g.ovProg == 0 || g.fontProg == 0 {
		return false
	}

	// Blit pipeline (fullscreen triangle, GL_LINEAR texture)
	_, _, _ = syscall.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&g.blitVAO)))
	_, _, _ = syscall.SyscallN(g.p.glGenTextures, 1, uintptr(unsafe.Pointer(&g.blitTex)))
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(g.blitTex))
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMinFilter, glLinear)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMagFilter, glLinear)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapS, glClampToEdge)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapT, glClampToEdge)

	// Raster pipeline (stride 24: pos vec3 + col vec3)
	_, _, _ = syscall.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&g.rasterVAO)))
	_, _, _ = syscall.SyscallN(g.p.glGenBuffers, 1, uintptr(unsafe.Pointer(&g.rasterVBO)))
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(g.rasterVAO))
	_, _, _ = syscall.SyscallN(g.p.glBindBuffer, glArrayBuffer, uintptr(g.rasterVBO))
	_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, 0)
	_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, 0, 3, glFloat, 0, 24, 0)
	_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, 1)
	_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, 1, 3, glFloat, 0, 24, 12)
	g.rasterU = glRasterUniforms{
		camPos: g.p.uniformLoc(g.rasterProg, "uCamPos"),
		yaw:    g.p.uniformLoc(g.rasterProg, "uYaw"),
		pitch:  g.p.uniformLoc(g.rasterProg, "uPitch"),
		roll:   g.p.uniformLoc(g.rasterProg, "uRoll"),
		scale:  g.p.uniformLoc(g.rasterProg, "uScale"),
		near:   g.p.uniformLoc(g.rasterProg, "uNear"),
		far:    g.p.uniformLoc(g.rasterProg, "uFar"),
	}

	// Overlay 2D pipeline (stride 24: pos vec2 + col vec4)
	_, _, _ = syscall.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&g.ovVAO)))
	_, _, _ = syscall.SyscallN(g.p.glGenBuffers, 1, uintptr(unsafe.Pointer(&g.ovVBO)))
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(g.ovVAO))
	_, _, _ = syscall.SyscallN(g.p.glBindBuffer, glArrayBuffer, uintptr(g.ovVBO))
	_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, 0)
	_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, 0, 2, glFloat, 0, 24, 0)
	_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, 1)
	_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, 1, 4, glFloat, 0, 24, 8)
	g.ovUView = g.p.uniformLoc(g.ovProg, "uViewport")

	// Font atlas pipeline (1024x512 GL_R8 gomono TrueType @ 48px, GL_LINEAR, stride 32: pos vec2 + uv vec2 + col vec4)
	atlas, uvs := buildFontAtlas()
	g.fontUVs = uvs
	_, _, _ = syscall.SyscallN(g.p.glGenTextures, 1, uintptr(unsafe.Pointer(&g.fontTex)))
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(g.fontTex))
	_, _, _ = syscall.SyscallN(g.p.glPixelStorei, glUnpackAlignment, 1)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMinFilter, glLinear)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMagFilter, glLinear)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapS, glClampToEdge)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapT, glClampToEdge)
	_, _, _ = syscall.SyscallN(g.p.glTexImage2D, glTexture2D, 0, glR8, fontAtlasW, fontAtlasH, 0, glRed, glUnsignedByte, uintptr(unsafe.Pointer(&atlas[0])))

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
	g.initWorld3DPipeline()
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, 0)
	return true
}

// Windows x64 ABI passes float32 value args in XMM registers, which syscall.SyscallN does not populate.
// Use pointer-based GL calls (glClearBufferfv, glUniform*fv) so all arguments are integer/pointer registers.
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

func (g *glRenderer) Clear(col rgba) {
	_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	g.p.clearColor(float32(col.R)/255, float32(col.G)/255, float32(col.B)/255, 1.0)
	_, _, _ = syscall.SyscallN(g.p.glClear, glDepthBufferBit)
	g.ovVerts = g.ovVerts[:0]
	g.ovAddRuns = g.ovAddRuns[:0]
	g.fontVerts = g.fontVerts[:0]
}

func (g *glRenderer) BlitGrid(raw []byte, srcW, srcH int) {
	if srcW < 1 || srcH < 1 || srcW > len(raw)/8 || len(raw) < srcW*srcH*8 {
		return
	}
	total := srcW * srcH
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(g.blitTex))
	if g.blitRGBA == nil || g.blitW != srcW || g.blitH != srcH {
		g.blitRGBA = make([]byte, total*4)
		g.blitW = srcW
		g.blitH = srcH
		_, _, _ = syscall.SyscallN(g.p.glTexImage2D, glTexture2D, 0, glRGBA8, uintptr(srcW), uintptr(srcH), 0, glRGBA, glUnsignedByte, 0)
	}
	unpackBlitRGBA(raw, g.blitRGBA, total)
	_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	_, _, _ = syscall.SyscallN(g.p.glDisable, glDepthTest)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glCullFace)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glBlend)
	_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(g.blitProg))
	_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(g.blitTex))
	_, _, _ = syscall.SyscallN(g.p.glTexSubImage2D, glTexture2D, 0, 0, 0, uintptr(srcW), uintptr(srcH), glRGBA, glUnsignedByte, uintptr(unsafe.Pointer(&g.blitRGBA[0])))
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(g.blitVAO))
	_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, 3)
}

func (g *glRenderer) RasterMesh(buf []byte, readStr func(ptr, length uint32) string) {
	hdr := decodeRasterHeader(buf)
	if !hdr.valid || hdr.triCount == 0 {
		return
	}
	g.rasterVert = buildRasterVertexData(buf, hdr, g.rasterVert, readStr)
	tanHalf := math.Tan((hdr.fovDeg * math.Pi / 180.0) * 0.5)
	scaleY := float32(1.0 / tanHalf)
	scaleX := scaleY * float32(g.height) / float32(max(1, g.width))

	_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	_, _, _ = syscall.SyscallN(g.p.glEnable, glDepthTest)
	_, _, _ = syscall.SyscallN(g.p.glDepthFunc, glLess)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glCullFace)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glBlend)
	if g.msaa {
		_, _, _ = syscall.SyscallN(g.p.glEnable, glMultisample)
	}
	_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(g.rasterProg))
	g.p.uniform3f(g.rasterU.camPos, float32(hdr.camPos.x), float32(hdr.camPos.y), float32(hdr.camPos.z))
	g.p.uniform2f(g.rasterU.yaw, float32(math.Cos(hdr.yaw)), float32(math.Sin(hdr.yaw)))
	g.p.uniform2f(g.rasterU.pitch, float32(math.Cos(hdr.pitch)), float32(math.Sin(hdr.pitch)))
	g.p.uniform2f(g.rasterU.roll, float32(math.Cos(hdr.roll)), float32(math.Sin(hdr.roll)))
	g.p.uniform2f(g.rasterU.scale, scaleX, scaleY)
	g.p.uniform1f(g.rasterU.near, 0.15)
	g.p.uniform1f(g.rasterU.far, 1000.0)

	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(g.rasterVAO))
	_, _, _ = syscall.SyscallN(g.p.glBindBuffer, glArrayBuffer, uintptr(g.rasterVBO))
	_, _, _ = syscall.SyscallN(g.p.glBufferData, glArrayBuffer, uintptr(len(g.rasterVert)*4), uintptr(unsafe.Pointer(&g.rasterVert[0])), glStreamDraw)
	_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, uintptr(hdr.triCount*3))
}

func (g *glRenderer) enqueueShapeOp(buf []byte, off int, readStr func(ptr, length uint32) string) int {
	if off >= len(buf) {
		return len(buf)
	}
	op := buf[off]
	off++
	startV := len(g.ovVerts) / 6
	switch op {
	case 1: // circle
		if off+46 > len(buf) {
			return len(buf)
		}
		x, y, sz, stroke := readF64LE(buf, off), readF64LE(buf, off+8), readF64LE(buf, off+16), readF64LE(buf, off+24)
		filled := buf[off+32] != 0
		alpha, add := readShapeBlend(buf, off+41)
		col := applyAlpha(resolveColor(readStr(readU32LE(buf, off+33), readU32LE(buf, off+37))), alpha)
		g.ovVerts = appendOverlayCircle(g.ovVerts, float32(x), float32(y), float32(sz), filled, float32(stroke), col)
		if add {
			g.ovAddRuns = appendAddRun(g.ovAddRuns, startV, len(g.ovVerts)/6)
		}
		return off + 46
	case 2: // box
		if off+54 > len(buf) {
			return len(buf)
		}
		x, y, w, h, stroke := readF64LE(buf, off), readF64LE(buf, off+8), readF64LE(buf, off+16), readF64LE(buf, off+24), readF64LE(buf, off+32)
		filled := buf[off+40] != 0
		alpha, add := readShapeBlend(buf, off+49)
		col := applyAlpha(resolveColor(readStr(readU32LE(buf, off+41), readU32LE(buf, off+45))), alpha)
		if filled {
			g.ovVerts = appendOverlayQuad(g.ovVerts, float32(x), float32(y), float32(w), float32(h), col)
		} else {
			fx, fy, fw, fh, fs := float32(x), float32(y), float32(w), float32(h), float32(stroke)
			g.ovVerts = appendOverlayLine(g.ovVerts, fx, fy, fx+fw, fy, fs, col)
			g.ovVerts = appendOverlayLine(g.ovVerts, fx+fw, fy, fx+fw, fy+fh, fs, col)
			g.ovVerts = appendOverlayLine(g.ovVerts, fx+fw, fy+fh, fx, fy+fh, fs, col)
			g.ovVerts = appendOverlayLine(g.ovVerts, fx, fy+fh, fx, fy, fs, col)
		}
		if add {
			g.ovAddRuns = appendAddRun(g.ovAddRuns, startV, len(g.ovVerts)/6)
		}
		return off + 54
	case 3: // line
		if off+53 > len(buf) {
			return len(buf)
		}
		x1, y1, x2, y2, w := readF64LE(buf, off), readF64LE(buf, off+8), readF64LE(buf, off+16), readF64LE(buf, off+24), readF64LE(buf, off+32)
		alpha, add := readShapeBlend(buf, off+48)
		col := applyAlpha(resolveColor(readStr(readU32LE(buf, off+40), readU32LE(buf, off+44))), alpha)
		g.ovVerts = appendOverlayLine(g.ovVerts, float32(x1), float32(y1), float32(x2), float32(y2), float32(w), col)
		if add {
			g.ovAddRuns = appendAddRun(g.ovAddRuns, startV, len(g.ovVerts)/6)
		}
		return off + 53
	case 4: // triangle
		if off+70 > len(buf) {
			return len(buf)
		}
		x1, y1 := readF64LE(buf, off), readF64LE(buf, off+8)
		x2, y2 := readF64LE(buf, off+16), readF64LE(buf, off+24)
		x3, y3 := readF64LE(buf, off+32), readF64LE(buf, off+40)
		stroke := readF64LE(buf, off+48)
		filled := buf[off+56] != 0
		alpha, add := readShapeBlend(buf, off+65)
		col := applyAlpha(resolveColor(readStr(readU32LE(buf, off+57), readU32LE(buf, off+61))), alpha)
		if filled {
			g.ovVerts = appendOverlayTri(g.ovVerts, float32(x1), float32(y1), float32(x2), float32(y2), float32(x3), float32(y3), col)
		} else {
			fs := float32(stroke)
			g.ovVerts = appendOverlayLine(g.ovVerts, float32(x1), float32(y1), float32(x2), float32(y2), fs, col)
			g.ovVerts = appendOverlayLine(g.ovVerts, float32(x2), float32(y2), float32(x3), float32(y3), fs, col)
			g.ovVerts = appendOverlayLine(g.ovVerts, float32(x3), float32(y3), float32(x1), float32(y1), fs, col)
		}
		if add {
			g.ovAddRuns = appendAddRun(g.ovAddRuns, startV, len(g.ovVerts)/6)
		}
		return off + 70
	case 5: // label
		if off+40 > len(buf) {
			return len(buf)
		}
		x, y, sz := readF64LE(buf, off), readF64LE(buf, off+8), readF64LE(buf, off+16)
		text := readStr(readU32LE(buf, off+24), readU32LE(buf, off+28))
		col := resolveColor(readStr(readU32LE(buf, off+32), readU32LE(buf, off+36)))
		g.fontVerts = appendFontLabel(g.fontVerts, g.fontUVs, x, y, sz, text, col)
		return off + 40
	default:
		return len(buf)
	}
}

func (g *glRenderer) DrawShape(buf []byte, readStr func(ptr, length uint32) string) {
	g.enqueueShapeOp(buf, 0, readStr)
}

func (g *glRenderer) PresentScene(buf []byte, readStr func(ptr, length uint32) string) {
	if len(buf) < 12 {
		return
	}
	bg := resolveColor(readStr(readU32LE(buf, 0), readU32LE(buf, 4)))
	count := int(readU32LE(buf, 8))
	g.Clear(bg)
	off := 12
	for range count {
		off = g.enqueueShapeOp(buf, off, readStr)
	}
	g.FlushAndSwap()
}

func (g *glRenderer) drawOverlaySpans(ovVertCount int) {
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
		s := max(cursor, min(run.start, ovVertCount))
		e := max(s, min(run.end, ovVertCount))
		if s > cursor {
			_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)
			_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, uintptr(cursor), uintptr(s-cursor))
		}
		if e > s {
			_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOne)
			_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, uintptr(s), uintptr(e-s))
		}
		cursor = e
	}
	if cursor < ovVertCount {
		_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)
		_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, uintptr(cursor), uintptr(ovVertCount-cursor))
	}
	_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)
}

func (g *glRenderer) FlushAndSwap() {
	_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	_, _, _ = syscall.SyscallN(g.p.glDisable, glDepthTest)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glCullFace)
	_, _, _ = syscall.SyscallN(g.p.glEnable, glBlend)
	_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)

	g.drawOverlaySpans(len(g.ovVerts) / 6)
	if len(g.fontVerts) > 0 {
		if g.msaa {
			_, _, _ = syscall.SyscallN(g.p.glDisable, glMultisample)
		}
		_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(g.fontProg))
		g.p.uniform2f(g.fontUView, float32(g.width), float32(g.height))
		_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.fontUAtlas, 0)
		_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
		_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(g.fontTex))
		_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(g.fontVAO))
		_, _, _ = syscall.SyscallN(g.p.glBindBuffer, glArrayBuffer, uintptr(g.fontVBO))
		_, _, _ = syscall.SyscallN(g.p.glBufferData, glArrayBuffer, uintptr(len(g.fontVerts)*4), uintptr(unsafe.Pointer(&g.fontVerts[0])), glStreamDraw)
		_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, uintptr(len(g.fontVerts)/8))
	}
	g.ovVerts = g.ovVerts[:0]
	g.ovAddRuns = g.ovAddRuns[:0]
	g.fontVerts = g.fontVerts[:0]
	_, _, _ = procSwapBuffers.Call(g.hdc)
}

func (g *glRenderer) Close() {
	if g == nil {
		return
	}
	if g.blitTex != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDeleteTextures, 1, uintptr(unsafe.Pointer(&g.blitTex)))
	}
	if g.fontTex != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDeleteTextures, 1, uintptr(unsafe.Pointer(&g.fontTex)))
	}
	for _, buf := range []*uint32{&g.rasterVBO, &g.ovVBO, &g.fontVBO} {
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
	for _, vao := range []*uint32{&g.blitVAO, &g.rasterVAO, &g.ovVAO, &g.fontVAO} {
		if *vao != 0 {
			_, _, _ = syscall.SyscallN(g.p.glDeleteVertexArrays, 1, uintptr(unsafe.Pointer(vao)))
		}
	}
	for _, prog := range []*uint32{&g.blitProg, &g.rasterProg, &g.worldProg, &g.ovProg, &g.fontProg} {
		if *prog != 0 {
			_, _, _ = syscall.SyscallN(g.p.glDeleteProgram, uintptr(*prog))
		}
	}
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
