package desktop

import (
	"math"
	"unsafe"
)

// Shared OpenGL 3.3 Core constants used by the platform-neutral renderer core.
const (
	glCoreDepthBufferBit     = 0x0100
	glCoreColorBufferBit     = 0x4000
	glCoreTriangles          = 0x0004
	glCoreFloat              = 0x1406
	glCoreUnsignedByte       = 0x1401
	glCoreTexture2D          = 0x0DE1
	glCoreTexture0           = 0x84C0
	glCoreTexture1           = 0x84C1
	glCoreTexture2           = 0x84C2
	glCoreRGBA               = 0x1908
	glCoreRGBA8              = 0x8058
	glCoreUnpackAlignment    = 0x0CF5
	glCoreTextureWrapS       = 0x2802
	glCoreTextureWrapT       = 0x2803
	glCoreTextureMagFilter   = 0x2800
	glCoreTextureMinFilter   = 0x2801
	glCoreRepeat             = 0x2901
	glCoreClampToEdge        = 0x812F
	glCoreLinear             = 0x2601
	glCoreLinearMipmapLinear = 0x2703
	glCoreArrayBuffer        = 0x8892
	glCoreStaticDraw         = 0x88E4
	glCoreVertexShader       = 0x8B31
	glCoreFragmentShader     = 0x8B30
	glCoreCompileStatus      = 0x8B81
	glCoreLinkStatus         = 0x8B82
	glCoreDepthTest          = 0x0B71
	glCoreLess               = 0x0201
	glCoreCullFace           = 0x0B44
	glCoreBlend              = 0x0BE2
	glCoreSrcAlpha           = 0x0302
	glCoreOneMinusSrcAlpha   = 0x0303
	glCoreOne                = 1
	glCoreColor              = 0x1800
)

// glCoreProcs holds OpenGL 3.3 Core function pointers loaded from any OS GLContext.
type glCoreProcs struct {
	glClearBufferfv           uintptr
	glClearColor              uintptr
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

func loadGLCoreProcs(load func(name string) uintptr) (glCoreProcs, bool) {
	p := glCoreProcs{
		glClearBufferfv:           load("glClearBufferfv"),
		glClearColor:              load("glClearColor"),
		glClear:                   load("glClear"),
		glViewport:                load("glViewport"),
		glEnable:                  load("glEnable"),
		glDisable:                 load("glDisable"),
		glDepthFunc:               load("glDepthFunc"),
		glDepthMask:               load("glDepthMask"),
		glBlendFunc:               load("glBlendFunc"),
		glDrawArrays:              load("glDrawArrays"),
		glReadPixels:              load("glReadPixels"),
		glGetError:                load("glGetError"),
		glPixelStorei:             load("glPixelStorei"),
		glGenTextures:             load("glGenTextures"),
		glDeleteTextures:          load("glDeleteTextures"),
		glBindTexture:             load("glBindTexture"),
		glActiveTexture:           load("glActiveTexture"),
		glTexParameteri:           load("glTexParameteri"),
		glTexImage2D:              load("glTexImage2D"),
		glTexSubImage2D:           load("glTexSubImage2D"),
		glGenerateMipmap:          load("glGenerateMipmap"),
		glGenBuffers:              load("glGenBuffers"),
		glDeleteBuffers:           load("glDeleteBuffers"),
		glBindBuffer:              load("glBindBuffer"),
		glBufferData:              load("glBufferData"),
		glGenVertexArrays:         load("glGenVertexArrays"),
		glDeleteVertexArrays:      load("glDeleteVertexArrays"),
		glBindVertexArray:         load("glBindVertexArray"),
		glEnableVertexAttrib:      load("glEnableVertexAttribArray"),
		glVertexAttribPointer:     load("glVertexAttribPointer"),
		glCreateShader:            load("glCreateShader"),
		glDeleteShader:            load("glDeleteShader"),
		glShaderSource:            load("glShaderSource"),
		glCompileShader:           load("glCompileShader"),
		glGetShaderiv:             load("glGetShaderiv"),
		glCreateProgram:           load("glCreateProgram"),
		glDeleteProgram:           load("glDeleteProgram"),
		glAttachShader:            load("glAttachShader"),
		glLinkProgram:             load("glLinkProgram"),
		glGetProgramiv:            load("glGetProgramiv"),
		glUseProgram:              load("glUseProgram"),
		glGetUniformLocation:      load("glGetUniformLocation"),
		glUniform1i:               load("glUniform1i"),
		glUniform1fv:              load("glUniform1fv"),
		glUniform2fv:              load("glUniform2fv"),
		glUniform3fv:              load("glUniform3fv"),
		glUniform4fv:              load("glUniform4fv"),
		glUniformMatrix4fv:        load("glUniformMatrix4fv"),
		glGenFramebuffers:         load("glGenFramebuffers"),
		glDeleteFramebuffers:      load("glDeleteFramebuffers"),
		glBindFramebuffer:         load("glBindFramebuffer"),
		glFramebufferTexture2D:    load("glFramebufferTexture2D"),
		glCheckFramebufferStatus:  load("glCheckFramebufferStatus"),
		glGenRenderbuffers:        load("glGenRenderbuffers"),
		glDeleteRenderbuffers:     load("glDeleteRenderbuffers"),
		glBindRenderbuffer:        load("glBindRenderbuffer"),
		glRenderbufferStorage:     load("glRenderbufferStorage"),
		glFramebufferRenderbuffer: load("glFramebufferRenderbuffer"),
		glDrawBuffer:              load("glDrawBuffer"),
		glReadBuffer:              load("glReadBuffer"),
	}
	ok := p.glCreateShader != 0 && p.glCreateProgram != 0 && p.glGenVertexArrays != 0 &&
		p.glGenBuffers != 0 && p.glTexSubImage2D != 0 && p.glUseProgram != 0 &&
		p.glGenTextures != 0 && p.glBindTexture != 0 && p.glDrawArrays != 0 &&
		p.glViewport != 0 && (p.glClearBufferfv != 0 || p.glClearColor != 0) &&
		p.glUniform1fv != 0 && p.glUniform2fv != 0 && p.glUniform3fv != 0 &&
		p.glUniform4fv != 0 && p.glUniform1i != 0
	return p, ok
}

func glCString(s string) *byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return &b[0]
}

func (p *glCoreProcs) clearColor(r, g, b, a float32) {
	if p.glClearBufferfv != 0 {
		col := [4]float32{r, g, b, a}
		glCall(p.glClearBufferfv, glCoreColor, 0, uintptr(unsafe.Pointer(&col[0])))
		return
	}
	if p.glClearColor != 0 {
		glCall(p.glClearColor, uintptr(math.Float32bits(r)), uintptr(math.Float32bits(g)), uintptr(math.Float32bits(b)), uintptr(math.Float32bits(a)))
		glCall(p.glClear, glCoreColorBufferBit)
	}
}

func (p *glCoreProcs) compileShader(typ uintptr, src string) uint32 {
	sh := glCall(p.glCreateShader, typ)
	if sh == 0 {
		return 0
	}
	csrc := glCString(src)
	glCall(p.glShaderSource, sh, 1, uintptr(unsafe.Pointer(&csrc)), 0)
	glCall(p.glCompileShader, sh)
	var status int32
	glCall(p.glGetShaderiv, sh, glCoreCompileStatus, uintptr(unsafe.Pointer(&status)))
	if status == 0 {
		glCall(p.glDeleteShader, sh)
		return 0
	}
	return uint32(sh)
}

func (p *glCoreProcs) linkProgram(vsSrc, fsSrc string) uint32 {
	vs := p.compileShader(glCoreVertexShader, vsSrc)
	fs := p.compileShader(glCoreFragmentShader, fsSrc)
	if vs == 0 || fs == 0 {
		if vs != 0 {
			glCall(p.glDeleteShader, uintptr(vs))
		}
		if fs != 0 {
			glCall(p.glDeleteShader, uintptr(fs))
		}
		return 0
	}
	prog := glCall(p.glCreateProgram)
	glCall(p.glAttachShader, prog, uintptr(vs))
	glCall(p.glAttachShader, prog, uintptr(fs))
	glCall(p.glLinkProgram, prog)
	glCall(p.glDeleteShader, uintptr(vs))
	glCall(p.glDeleteShader, uintptr(fs))
	var status int32
	glCall(p.glGetProgramiv, prog, glCoreLinkStatus, uintptr(unsafe.Pointer(&status)))
	if status == 0 {
		glCall(p.glDeleteProgram, prog)
		return 0
	}
	return uint32(prog)
}

func (p *glCoreProcs) uniformLoc(prog uint32, name string) uintptr {
	return glCall(p.glGetUniformLocation, uintptr(prog), uintptr(unsafe.Pointer(glCString(name))))
}

func (p *glCoreProcs) uniform1f(loc uintptr, v float32) {
	glCall(p.glUniform1fv, loc, 1, uintptr(unsafe.Pointer(&v)))
}

func (p *glCoreProcs) uniform2f(loc uintptr, x, y float32) {
	v := [2]float32{x, y}
	glCall(p.glUniform2fv, loc, 1, uintptr(unsafe.Pointer(&v[0])))
}

func (p *glCoreProcs) uniform3f(loc uintptr, x, y, z float32) {
	v := [3]float32{x, y, z}
	glCall(p.glUniform3fv, loc, 1, uintptr(unsafe.Pointer(&v[0])))
}

func (p *glCoreProcs) uploadTextureRGBA(tex *uint32, rgba []byte, width, height int) {
	if tex == nil || width < 1 || height < 1 || len(rgba) < width*height*4 {
		return
	}
	if *tex == 0 {
		glCall(p.glGenTextures, 1, uintptr(unsafe.Pointer(tex)))
		if *tex == 0 {
			return
		}
	}
	glCall(p.glBindTexture, glCoreTexture2D, uintptr(*tex))
	glCall(p.glPixelStorei, glCoreUnpackAlignment, 4)
	glCall(p.glTexParameteri, glCoreTexture2D, glCoreTextureWrapS, glCoreRepeat)
	glCall(p.glTexParameteri, glCoreTexture2D, glCoreTextureWrapT, glCoreRepeat)
	glCall(p.glTexParameteri, glCoreTexture2D, glCoreTextureMagFilter, glCoreLinear)
	if p.glGenerateMipmap != 0 {
		glCall(p.glTexParameteri, glCoreTexture2D, glCoreTextureMinFilter, glCoreLinearMipmapLinear)
	} else {
		glCall(p.glTexParameteri, glCoreTexture2D, glCoreTextureMinFilter, glCoreLinear)
	}
	glCall(p.glTexImage2D, glCoreTexture2D, 0, glCoreRGBA8, uintptr(width), uintptr(height), 0, glCoreRGBA, glCoreUnsignedByte, uintptr(unsafe.Pointer(&rgba[0])))
	if p.glGenerateMipmap != 0 {
		glCall(p.glGenerateMipmap, glCoreTexture2D)
	}
}

func (p *glCoreProcs) readPixelsRGBA(x, y, w, h int) ([]byte, uint32) {
	if w <= 0 || h <= 0 || p.glReadPixels == 0 {
		return nil, 0
	}
	buf := make([]byte, w*h*4)
	glCall(p.glReadPixels, uintptr(x), uintptr(y), uintptr(w), uintptr(h), glCoreRGBA, glCoreUnsignedByte, uintptr(unsafe.Pointer(&buf[0])))
	var errCode uint32
	if p.glGetError != 0 {
		errCode = uint32(glCall(p.glGetError))
	}
	return buf, errCode
}
