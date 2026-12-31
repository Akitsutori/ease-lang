//go:build windows

package main

import (
	"ease-lang/internal/desktop"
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

	glDepthTest          = 0x0B71
	glBlend              = 0x0BE2
	glCullFace           = 0x0B44
	glMultisample        = 0x809D
	glLess               = 0x0201
	glOne                = 1
	glSrcAlpha           = 0x0302
	glOneMinusSrcAlpha   = 0x0303
	glColorBufferBit     = 0x4000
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
	glNearest            = 0x2600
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
		glClearBufferfv:           loadGLProc("glClearBufferfv"),
		glClear:                   loadGLProc("glClear"),
		glViewport:                loadGLProc("glViewport"),
		glEnable:                  loadGLProc("glEnable"),
		glDisable:                 loadGLProc("glDisable"),
		glDepthFunc:               loadGLProc("glDepthFunc"),
		glDepthMask:               loadGLProc("glDepthMask"),
		glBlendFunc:               loadGLProc("glBlendFunc"),
		glDrawArrays:              loadGLProc("glDrawArrays"),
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

	worldProg  uint32
	worldU     hostWorldUniforms
	worldPrims [6]hostPrimMesh
	dynPrims   map[string]hostPrimMesh
	worldPost  hostWorldPost
	userTex    map[uint32]uint32
	nextTexID  uint32

	ovProg    uint32
	ovVAO     uint32
	ovVBO     uint32
	ovUView   uintptr
	ovVerts   []float32
	ovAddRuns []overlayRun

	spriteProg  uint32
	spriteVAO   uint32
	spriteVBO   uint32
	spriteUView uintptr
	spriteUTex  uintptr
	spriteQuads []spriteQuad
	spriteBuf   []float32

	fontProg     uint32
	fontVAO      uint32
	fontVBO      uint32
	fontTexs     [3]uint32
	fontUView    uintptr
	fontUAtlas   uintptr
	fontUVsArr   [3]map[rune]glyphUV
	fontVertsArr [3][]float32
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
	g.ovProg = g.p.linkProgram(glOverlay2DVS, glOverlay2DFS)
	g.fontProg = g.p.linkProgram(glFontVS, glFontFS)
	g.spriteProg = g.p.linkProgram(glSpriteVS, glSpriteFS)
	if g.blitProg == 0 || g.ovProg == 0 || g.fontProg == 0 || g.spriteProg == 0 {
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

	g.ensureFontFamily(fontMono)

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

func (g *glRenderer) ensureFontFamily(family uint8) {
	if family > fontSerif {
		family = fontMono
	}
	if g.fontTexs[family] != 0 {
		return
	}
	atlas, uvs := buildFontAtlasFamily(family)
	g.fontUVsArr[family] = uvs
	var tex uint32
	_, _, _ = syscall.SyscallN(g.p.glGenTextures, 1, uintptr(unsafe.Pointer(&tex)))
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(tex))
	_, _, _ = syscall.SyscallN(g.p.glPixelStorei, glUnpackAlignment, 1)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMinFilter, glLinear)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMagFilter, glLinear)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapS, glClampToEdge)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapT, glClampToEdge)
	_, _, _ = syscall.SyscallN(g.p.glTexImage2D, glTexture2D, 0, glR8, fontAtlasW, fontAtlasH, 0, glRed, glUnsignedByte, uintptr(unsafe.Pointer(&atlas[0])))
	g.fontTexs[family] = tex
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
	g.spriteQuads = g.spriteQuads[:0]
	for i := range g.fontVertsArr {
		g.fontVertsArr[i] = g.fontVertsArr[i][:0]
	}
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

func (g *glRenderer) UploadTexture(raw []byte, w, h int) uint32 {
	if w < 1 || h < 1 || w > len(raw)/8 || len(raw) < w*h*8 {
		return 0
	}
	total := w * h
	rgba := make([]byte, total*4)
	unpackBlitRGBA(raw, rgba, total)
	return g.UploadTextureRGBA(rgba, w, h)
}

func (g *glRenderer) UploadTextureRGBA(rgba []byte, w, h int) uint32 {
	if w < 1 || h < 1 || len(rgba) < w*h*4 {
		return 0
	}
	if g.userTex == nil {
		g.userTex = make(map[uint32]uint32)
	}
	var tex uint32
	_, _, _ = syscall.SyscallN(g.p.glGenTextures, 1, uintptr(unsafe.Pointer(&tex)))
	if tex == 0 {
		return 0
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
	_, _, _ = syscall.SyscallN(g.p.glTexImage2D, glTexture2D, 0, glRGBA8, uintptr(w), uintptr(h), 0, glRGBA, glUnsignedByte, uintptr(unsafe.Pointer(&rgba[0])))
	if g.p.glGenerateMipmap != 0 {
		_, _, _ = syscall.SyscallN(g.p.glGenerateMipmap, glTexture2D)
	}
	g.nextTexID++
	handle := g.nextTexID
	g.userTex[handle] = tex
	return handle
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
		if off+41 > len(buf) {
			return len(buf)
		}
		x, y, sz := readF64LE(buf, off), readF64LE(buf, off+8), readF64LE(buf, off+16)
		text := readStr(readU32LE(buf, off+24), readU32LE(buf, off+28))
		col := resolveColor(readStr(readU32LE(buf, off+32), readU32LE(buf, off+36)))
		font := buf[off+40]
		if font > fontSerif {
			font = fontMono
		}
		g.ensureFontFamily(font)
		g.fontVertsArr[font] = appendFontLabel(g.fontVertsArr[font], g.fontUVsArr[font], x, y, sz, text, col)
		return off + 41
	case 6: // sprite: 4xf32 + u32 + 2xu16 + f32 + u8 = 29 bytes
		if off+29 > len(buf) {
			return len(buf)
		}
		g.spriteQuads = append(g.spriteQuads, spriteQuad{
			x:       float32(readF32LE(buf, off)),
			y:       float32(readF32LE(buf, off+4)),
			w:       float32(readF32LE(buf, off+8)),
			h:       float32(readF32LE(buf, off+12)),
			texture: readU32LE(buf, off+16),
			frame:   uint16(buf[off+20]) | uint16(buf[off+21])<<8,
			frames:  uint16(buf[off+22]) | uint16(buf[off+23])<<8,
			alpha:   float32(readF32LE(buf, off+24)),
			add:     buf[off+28] == 1,
		})
		return off + 29
	case 7: // polygon
		pts, stroke, filled, col, add, nextOff, ok := decodePolygonOp(buf, off, readStr)
		if !ok {
			return len(buf)
		}
		if filled && len(pts) >= 3 {
			poly, tris := desktop.TriangulatePolygon2D(pts)
			for _, t := range tris {
				a, b, c := poly[t[0]], poly[t[1]], poly[t[2]]
				g.ovVerts = appendOverlayTri(g.ovVerts, float32(a.X), float32(a.Y), float32(b.X), float32(b.Y), float32(c.X), float32(c.Y), col)
			}
		} else if !filled && len(pts) >= 2 {
			fs := float32(stroke)
			for i := range pts {
				a, b := pts[i], pts[(i+1)%len(pts)]
				g.ovVerts = appendOverlayLine(g.ovVerts, float32(a.X), float32(a.Y), float32(b.X), float32(b.Y), fs, col)
			}
		}
		if add {
			g.ovAddRuns = appendAddRun(g.ovAddRuns, startV, len(g.ovVerts)/6)
		}
		return nextOff
	default:
		return len(buf)
	}
}

func (g *glRenderer) DrawShape(buf []byte, readStr func(ptr, length uint32) string) {
	g.enqueueShapeOp(buf, 0, readStr)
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

func appendSpriteQuad(dst []float32, sp spriteQuad) []float32 {
	if sp.w <= 0 || sp.h <= 0 {
		return dst
	}
	a := sp.alpha
	if !(a > 0) {
		a = 0
	} else if a > 1 {
		a = 1
	}
	u0, u1 := spriteUVSlice(sp.frame, sp.frames)
	x0, y0 := sp.x, sp.y
	x1, y1 := sp.x+sp.w, sp.y+sp.h
	return append(dst,
		x0, y0, u0, 0, 1, 1, 1, a,
		x1, y0, u1, 0, 1, 1, 1, a,
		x1, y1, u1, 1, 1, 1, 1, a,
		x0, y0, u0, 0, 1, 1, 1, a,
		x1, y1, u1, 1, 1, 1, 1, a,
		x0, y1, u0, 1, 1, 1, 1, a,
	)
}

func (g *glRenderer) drawSprites() {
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
		tex := g.userTex[sp.texture]
		if tex == 0 {
			continue
		}
		g.spriteBuf = appendSpriteQuad(g.spriteBuf[:0], sp)
		if len(g.spriteBuf) == 0 {
			continue
		}
		if sp.add {
			_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOne)
		} else {
			_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)
		}
		_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(tex))
		_, _, _ = syscall.SyscallN(g.p.glBufferData, glArrayBuffer, uintptr(len(g.spriteBuf)*4), uintptr(unsafe.Pointer(&g.spriteBuf[0])), glStreamDraw)
		_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, 6)
	}
	_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)
}

func (g *glRenderer) FlushAndSwap() {
	_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	_, _, _ = syscall.SyscallN(g.p.glDisable, glDepthTest)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glCullFace)
	_, _, _ = syscall.SyscallN(g.p.glEnable, glBlend)
	_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)

	g.drawSprites()
	g.drawOverlaySpans(len(g.ovVerts) / 6)
	for fam := range uint8(3) {
		fv := g.fontVertsArr[fam]
		if len(fv) == 0 {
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
		_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, uintptr(len(fv)/8))
	}
	g.ovVerts = g.ovVerts[:0]
	g.ovAddRuns = g.ovAddRuns[:0]
	g.spriteQuads = g.spriteQuads[:0]
	for i := range g.fontVertsArr {
		g.fontVertsArr[i] = g.fontVertsArr[i][:0]
	}
	_, _, _ = procSwapBuffers.Call(g.hdc)
}

func (g *glRenderer) Close() {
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
