//go:build windows

package desktop

import (
	"syscall"
	"unsafe"
)

const (
	glFramebuffer       = 0x8D40
	glRenderbuffer      = 0x8D41
	glColorAttachment0  = 0x8CE0
	glDepthAttachment   = 0x8D00
	glDepthComponent    = 0x1902
	glDepthComponent24  = 0x81A6
	glRGBA16F           = 0x881A
	glNearest           = 0x2600
	glTexture1          = 0x84C1
	glTexture2          = 0x84C2
	glColorBufferBit    = 0x4000
	glFramebufferOK     = 0x8CD5
	glDrawBufferNoneVal = 0
	bloomLevels         = 4

	glWorldShadowVS = "#version 330 core\n" +
		"layout(location=0) in vec3 aPos;\n" +
		"layout(location=1) in vec3 aNorm;\n" +
		"uniform mat4 uLightVP;\n" +
		"uniform vec3 uObjPos;\n" +
		"uniform vec3 uObjRot;\n" +
		"uniform vec3 uObjScale;\n" +
		"uniform int uIsTorus;\n" +
		"vec3 rotateEuler(vec3 p, vec3 r) {\n" +
		"  float cx = cos(r.x), sx = sin(r.x);\n" +
		"  float cy = cos(r.y), sy = sin(r.y);\n" +
		"  float cz = cos(r.z), sz = sin(r.z);\n" +
		"  vec3 a = vec3(p.x*cz - p.y*sz, p.x*sz + p.y*cz, p.z);\n" +
		"  vec3 b = vec3(a.x, a.y*cx - a.z*sx, a.y*sx + a.z*cx);\n" +
		"  return vec3(b.x*cy + b.z*sy, b.y, -b.x*sy + b.z*cy);\n" +
		"}\n" +
		"void main() {\n" +
		"  vec3 scaled = (uIsTorus != 0) ? (aPos * uObjScale.x + aNorm * uObjScale.y) : (aPos * uObjScale);\n" +
		"  vec3 worldP = rotateEuler(scaled, uObjRot) + uObjPos;\n" +
		"  gl_Position = uLightVP * vec4(worldP, 1.0);\n" +
		"}\n"

	glWorldShadowFS = "#version 330 core\nvoid main() {}\n"

	glFullscreenVS = "#version 330 core\n" +
		"out vec2 vUV;\n" +
		"void main() {\n" +
		"  vec2 p = vec2((gl_VertexID == 1) ? 3.0 : -1.0, (gl_VertexID == 2) ? 3.0 : -1.0);\n" +
		"  vUV = p * 0.5 + 0.5;\n" +
		"  gl_Position = vec4(p, 0.0, 1.0);\n" +
		"}\n"

	glBloomBrightFS = "#version 330 core\n" +
		"in vec2 vUV;\n" +
		"uniform sampler2D uTex;\n" +
		"out vec4 fragColor;\n" +
		"void main() {\n" +
		"  vec3 c = texture(uTex, vUV).rgb;\n" +
		"  float lum = max(c.r, max(c.g, c.b));\n" +
		"  float knee = max(lum - 0.85, 0.0);\n" +
		"  vec3 bright = (lum > 0.0001) ? c * (knee / lum) : vec3(0.0);\n" +
		"  fragColor = vec4(bright, 1.0);\n" +
		"}\n"

	glBloomDownFS = "#version 330 core\n" +
		"in vec2 vUV;\n" +
		"uniform sampler2D uTex;\n" +
		"uniform vec2 uStep;\n" +
		"out vec4 fragColor;\n" +
		"void main() {\n" +
		"  vec3 c = texture(uTex, vUV).rgb * 0.25;\n" +
		"  c += texture(uTex, vUV + vec2(-uStep.x, -uStep.y)).rgb * 0.1875;\n" +
		"  c += texture(uTex, vUV + vec2( uStep.x, -uStep.y)).rgb * 0.1875;\n" +
		"  c += texture(uTex, vUV + vec2(-uStep.x,  uStep.y)).rgb * 0.1875;\n" +
		"  c += texture(uTex, vUV + vec2( uStep.x,  uStep.y)).rgb * 0.1875;\n" +
		"  fragColor = vec4(c, 1.0);\n" +
		"}\n"

	glBloomUpFS = "#version 330 core\n" +
		"in vec2 vUV;\n" +
		"uniform sampler2D uTex;\n" +
		"uniform vec2 uStep;\n" +
		"out vec4 fragColor;\n" +
		"void main() {\n" +
		"  vec3 c = texture(uTex, vUV).rgb * 4.0;\n" +
		"  c += (texture(uTex, vUV + vec2(-uStep.x, 0.0)).rgb + texture(uTex, vUV + vec2(uStep.x, 0.0)).rgb) * 2.0;\n" +
		"  c += (texture(uTex, vUV + vec2(0.0, -uStep.y)).rgb + texture(uTex, vUV + vec2(0.0, uStep.y)).rgb) * 2.0;\n" +
		"  c += texture(uTex, vUV + vec2(-uStep.x, -uStep.y)).rgb;\n" +
		"  c += texture(uTex, vUV + vec2( uStep.x, -uStep.y)).rgb;\n" +
		"  c += texture(uTex, vUV + vec2(-uStep.x,  uStep.y)).rgb;\n" +
		"  c += texture(uTex, vUV + vec2( uStep.x,  uStep.y)).rgb;\n" +
		"  fragColor = vec4(c / 16.0, 1.0);\n" +
		"}\n"

	glWorldCompositeFS = "#version 330 core\n" +
		"in vec2 vUV;\n" +
		"uniform sampler2D uSceneTex;\n" +
		"uniform sampler2D uBloomTex;\n" +
		"uniform float uBloomStrength;\n" +
		"uniform float uExposure;\n" +
		"uniform int uTonemap;\n" +
		"out vec4 fragColor;\n" +
		"vec3 acesTone(vec3 x) {\n" +
		"  return clamp((x * (2.51 * x + 0.03)) / (x * (2.43 * x + 0.59) + 0.14), 0.0, 1.0);\n" +
		"}\n" +
		"void main() {\n" +
		"  vec3 hdr = texture(uSceneTex, vUV).rgb;\n" +
		"  if (uBloomStrength > 0.0) {\n" +
		"    hdr += texture(uBloomTex, vUV).rgb * uBloomStrength;\n" +
		"  }\n" +
		"  hdr *= max(uExposure, 0.05);\n" +
		"  vec3 col = (uTonemap == 1) ? acesTone(hdr) : clamp(hdr, 0.0, 1.0);\n" +
		"  fragColor = vec4(col, 1.0);\n" +
		"}\n"
)

type glWorldPostState struct {
	shadowProg uint32
	shadowU    struct{ lightVP, objPos, objRot, objScale, isTorus uintptr }
	shadowFBO  uint32
	shadowTex  uint32

	brightProg    uint32
	brightUTex    uintptr
	downProg      uint32
	downUTex      uintptr
	downUStep     uintptr
	upProg        uint32
	upUTex        uintptr
	upUStep       uintptr
	compProg      uint32
	compUScene    uintptr
	compUBloom    uintptr
	compUStrength uintptr
	compUExp      uintptr
	compUTone     uintptr

	fsVAO       uint32
	hdrFBO      uint32
	hdrTex      uint32
	hdrDepthRBO uint32
	hdrW, hdrH  int
	bloomFBO    [bloomLevels]uint32
	bloomTex    [bloomLevels]uint32
	bloomW      [bloomLevels]int
	bloomH      [bloomLevels]int
}

func (g *GLRenderer) initWorldPost() {
	ps := &g.worldPost
	ps.shadowProg = g.p.linkProgram(glWorldShadowVS, glWorldShadowFS)
	if ps.shadowProg != 0 {
		ps.shadowU.lightVP = g.p.uniformLoc(ps.shadowProg, "uLightVP")
		ps.shadowU.objPos = g.p.uniformLoc(ps.shadowProg, "uObjPos")
		ps.shadowU.objRot = g.p.uniformLoc(ps.shadowProg, "uObjRot")
		ps.shadowU.objScale = g.p.uniformLoc(ps.shadowProg, "uObjScale")
		ps.shadowU.isTorus = g.p.uniformLoc(ps.shadowProg, "uIsTorus")
	}
	ps.brightProg = g.p.linkProgram(glFullscreenVS, glBloomBrightFS)
	if ps.brightProg != 0 {
		ps.brightUTex = g.p.uniformLoc(ps.brightProg, "uTex")
	}
	ps.downProg = g.p.linkProgram(glFullscreenVS, glBloomDownFS)
	if ps.downProg != 0 {
		ps.downUTex = g.p.uniformLoc(ps.downProg, "uTex")
		ps.downUStep = g.p.uniformLoc(ps.downProg, "uStep")
	}
	ps.upProg = g.p.linkProgram(glFullscreenVS, glBloomUpFS)
	if ps.upProg != 0 {
		ps.upUTex = g.p.uniformLoc(ps.upProg, "uTex")
		ps.upUStep = g.p.uniformLoc(ps.upProg, "uStep")
	}
	ps.compProg = g.p.linkProgram(glFullscreenVS, glWorldCompositeFS)
	if ps.compProg != 0 {
		ps.compUScene = g.p.uniformLoc(ps.compProg, "uSceneTex")
		ps.compUBloom = g.p.uniformLoc(ps.compProg, "uBloomTex")
		ps.compUStrength = g.p.uniformLoc(ps.compProg, "uBloomStrength")
		ps.compUExp = g.p.uniformLoc(ps.compProg, "uExposure")
		ps.compUTone = g.p.uniformLoc(ps.compProg, "uTonemap")
	}
	_, _, _ = syscall.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&ps.fsVAO)))
	g.initShadowFBO()
}

func (g *GLRenderer) initShadowFBO() {
	ps := &g.worldPost
	if g.p.glGenFramebuffers == 0 {
		return
	}
	_, _, _ = syscall.SyscallN(g.p.glGenFramebuffers, 1, uintptr(unsafe.Pointer(&ps.shadowFBO)))
	_, _, _ = syscall.SyscallN(g.p.glGenTextures, 1, uintptr(unsafe.Pointer(&ps.shadowTex)))
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(ps.shadowTex))
	_, _, _ = syscall.SyscallN(g.p.glTexImage2D, glTexture2D, 0, glDepthComponent24, ShadowMapSize, ShadowMapSize, 0, glDepthComponent, glFloat, 0)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMinFilter, glNearest)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMagFilter, glNearest)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapS, glClampToEdge)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapT, glClampToEdge)
	_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.shadowFBO))
	_, _, _ = syscall.SyscallN(g.p.glFramebufferTexture2D, glFramebuffer, glDepthAttachment, glTexture2D, uintptr(ps.shadowTex), 0)
	_, _, _ = syscall.SyscallN(g.p.glDrawBuffer, glDrawBufferNoneVal)
	_, _, _ = syscall.SyscallN(g.p.glReadBuffer, glDrawBufferNoneVal)
	_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, 0)
}

func (g *GLRenderer) makeColorTex(w, h int) uint32 {
	var tex uint32
	_, _, _ = syscall.SyscallN(g.p.glGenTextures, 1, uintptr(unsafe.Pointer(&tex)))
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(tex))
	_, _, _ = syscall.SyscallN(g.p.glTexImage2D, glTexture2D, 0, glRGBA16F, uintptr(w), uintptr(h), 0, glRGBA, glFloat, 0)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMinFilter, glLinear)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMagFilter, glLinear)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapS, glClampToEdge)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapT, glClampToEdge)
	return tex
}

func (g *GLRenderer) ensureHDRFBOs() bool {
	ps := &g.worldPost
	if g.p.glGenFramebuffers == 0 || ps.compProg == 0 || ps.brightProg == 0 || ps.downProg == 0 || ps.upProg == 0 {
		return false
	}
	w, h := max(1, g.width), max(1, g.height)
	if ps.hdrFBO != 0 && ps.hdrW == w && ps.hdrH == h {
		return true
	}
	g.deleteHDRFBOs()

	_, _, _ = syscall.SyscallN(g.p.glGenFramebuffers, 1, uintptr(unsafe.Pointer(&ps.hdrFBO)))
	ps.hdrTex = g.makeColorTex(w, h)
	_, _, _ = syscall.SyscallN(g.p.glGenRenderbuffers, 1, uintptr(unsafe.Pointer(&ps.hdrDepthRBO)))
	_, _, _ = syscall.SyscallN(g.p.glBindRenderbuffer, glRenderbuffer, uintptr(ps.hdrDepthRBO))
	_, _, _ = syscall.SyscallN(g.p.glRenderbufferStorage, glRenderbuffer, glDepthComponent24, uintptr(w), uintptr(h))
	_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.hdrFBO))
	_, _, _ = syscall.SyscallN(g.p.glFramebufferTexture2D, glFramebuffer, glColorAttachment0, glTexture2D, uintptr(ps.hdrTex), 0)
	_, _, _ = syscall.SyscallN(g.p.glFramebufferRenderbuffer, glFramebuffer, glDepthAttachment, glRenderbuffer, uintptr(ps.hdrDepthRBO))
	st, _, _ := syscall.SyscallN(g.p.glCheckFramebufferStatus, glFramebuffer)
	if st != glFramebufferOK {
		g.deleteHDRFBOs()
		_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, 0)
		return false
	}
	lw, lh := w, h
	for i := range bloomLevels {
		lw = max(1, lw/2)
		lh = max(1, lh/2)
		ps.bloomW[i], ps.bloomH[i] = lw, lh
		_, _, _ = syscall.SyscallN(g.p.glGenFramebuffers, 1, uintptr(unsafe.Pointer(&ps.bloomFBO[i])))
		ps.bloomTex[i] = g.makeColorTex(lw, lh)
		_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.bloomFBO[i]))
		_, _, _ = syscall.SyscallN(g.p.glFramebufferTexture2D, glFramebuffer, glColorAttachment0, glTexture2D, uintptr(ps.bloomTex[i]), 0)
	}
	ps.hdrW, ps.hdrH = w, h
	_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, 0)
	return true
}

func (g *GLRenderer) deleteHDRFBOs() {
	ps := &g.worldPost
	if ps.hdrTex != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDeleteTextures, 1, uintptr(unsafe.Pointer(&ps.hdrTex)))
		ps.hdrTex = 0
	}
	if ps.hdrDepthRBO != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDeleteRenderbuffers, 1, uintptr(unsafe.Pointer(&ps.hdrDepthRBO)))
		ps.hdrDepthRBO = 0
	}
	if ps.hdrFBO != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDeleteFramebuffers, 1, uintptr(unsafe.Pointer(&ps.hdrFBO)))
		ps.hdrFBO = 0
	}
	for i := range bloomLevels {
		if ps.bloomTex[i] != 0 {
			_, _, _ = syscall.SyscallN(g.p.glDeleteTextures, 1, uintptr(unsafe.Pointer(&ps.bloomTex[i])))
			ps.bloomTex[i] = 0
		}
		if ps.bloomFBO[i] != 0 {
			_, _, _ = syscall.SyscallN(g.p.glDeleteFramebuffers, 1, uintptr(unsafe.Pointer(&ps.bloomFBO[i])))
			ps.bloomFBO[i] = 0
		}
	}
	ps.hdrW, ps.hdrH = 0, 0
}

func (g *GLRenderer) renderShadowPass(w *World3D, lightVP *[16]float32) bool {
	ps := &g.worldPost
	if w.Sun.Shadows == 0 || w.Sun.Intensity <= 0 || ps.shadowFBO == 0 || ps.shadowProg == 0 {
		return false
	}
	_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.shadowFBO))
	_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, ShadowMapSize, ShadowMapSize)
	_, _, _ = syscall.SyscallN(g.p.glEnable, glDepthTest)
	_, _, _ = syscall.SyscallN(g.p.glDepthFunc, glLess)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glBlend)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glCullFace)
	_, _, _ = syscall.SyscallN(g.p.glClear, glDepthBufferBit)
	_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(ps.shadowProg))
	_, _, _ = syscall.SyscallN(g.p.glUniformMatrix4fv, ps.shadowU.lightVP, 1, 0, uintptr(unsafe.Pointer(&lightVP[0])))

	for _, prop := range w.Props {
		if prop.Material.Blend != 0 || prop.Material.Opacity < 0.999 || prop.MeshKind == 0 || int(prop.MeshKind) >= len(g.worldPrims) {
			continue
		}
		pm := g.worldPrims[prop.MeshKind]
		if pm.vao == 0 || pm.count <= 0 {
			continue
		}
		sy := prop.MeshSize.Y * prop.Scale.Y
		if prop.MeshKind == WorldPrimCapsule {
			sy *= 0.5
		}
		g.p.uniform3f(ps.shadowU.objPos, float32(prop.Pos.X), float32(prop.Pos.Y), float32(prop.Pos.Z))
		g.p.uniform3f(ps.shadowU.objRot, float32(prop.Rot.X), float32(prop.Rot.Y), float32(prop.Rot.Z))
		g.p.uniform3f(ps.shadowU.objScale, float32(prop.MeshSize.X*prop.Scale.X), float32(sy), float32(prop.MeshSize.Z*prop.Scale.Z))
		var isT uintptr
		if prop.MeshKind == WorldPrimTorus {
			isT = 1
		}
		_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.shadowU.isTorus, isT)
		_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(pm.vao))
		_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, uintptr(pm.count))
	}
	_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, 0)
	return true
}

func (g *GLRenderer) runBloomAndComposite(w *World3D) {
	ps := &g.worldPost
	_, _, _ = syscall.SyscallN(g.p.glDisable, glDepthTest)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glBlend)
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(ps.fsVAO))

	bloomAmt := float32(w.Env.Bloom)
	if bloomAmt > 0 {
		// Bright extract -> level 0 (1/2 res)
		_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(ps.bloomW[0]), uintptr(ps.bloomH[0]))
		_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.bloomFBO[0]))
		_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(ps.brightProg))
		_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
		_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(ps.hdrTex))
		_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.brightUTex, 0)
		_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, 3)

		// Downsample chain: 1/2 -> 1/4 -> 1/8 -> 1/16
		_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(ps.downProg))
		_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.downUTex, 0)
		for i := 1; i < bloomLevels; i++ {
			_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(ps.bloomW[i]), uintptr(ps.bloomH[i]))
			_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.bloomFBO[i]))
			_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(ps.bloomTex[i-1]))
			g.p.uniform2f(ps.downUStep, 0.5/float32(max(1, ps.bloomW[i-1])), 0.5/float32(max(1, ps.bloomH[i-1])))
			_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, 3)
		}

		// Additive 3x3 tent upsample chain: 1/16 -> 1/8 -> 1/4 -> 1/2
		_, _, _ = syscall.SyscallN(g.p.glEnable, glBlend)
		_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glOne, glOne)
		_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(ps.upProg))
		_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.upUTex, 0)
		for i := bloomLevels - 2; i >= 0; i-- {
			_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(ps.bloomW[i]), uintptr(ps.bloomH[i]))
			_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.bloomFBO[i]))
			_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(ps.bloomTex[i+1]))
			g.p.uniform2f(ps.upUStep, 1.0/float32(max(1, ps.bloomW[i+1])), 1.0/float32(max(1, ps.bloomH[i+1])))
			_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, 3)
		}
		_, _, _ = syscall.SyscallN(g.p.glDisable, glBlend)
	}

	_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, 0)
	_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(ps.compProg))
	_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(ps.hdrTex))
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.compUScene, 0)
	_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture1)
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(ps.bloomTex[0]))
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.compUBloom, 1)
	g.p.uniform1f(ps.compUStrength, max(bloomAmt, 0))
	g.p.uniform1f(ps.compUExp, float32(w.Env.Exposure))
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.compUTone, uintptr(w.Env.Tonemap))
	_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, 3)
	_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, 0)
}

func (g *GLRenderer) closeWorldPost() {
	ps := &g.worldPost
	g.deleteHDRFBOs()
	if ps.shadowTex != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDeleteTextures, 1, uintptr(unsafe.Pointer(&ps.shadowTex)))
	}
	if ps.shadowFBO != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDeleteFramebuffers, 1, uintptr(unsafe.Pointer(&ps.shadowFBO)))
	}
	if ps.fsVAO != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDeleteVertexArrays, 1, uintptr(unsafe.Pointer(&ps.fsVAO)))
	}
	for _, prog := range []*uint32{&ps.shadowProg, &ps.brightProg, &ps.downProg, &ps.upProg, &ps.compProg} {
		if *prog != 0 {
			_, _, _ = syscall.SyscallN(g.p.glDeleteProgram, uintptr(*prog))
		}
	}
}
