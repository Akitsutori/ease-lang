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
)

type glWorldPostState struct {
	shadowProg uint32
	shadowU    struct{ lightVP, objPos, objRot, objScale uintptr }
	shadowFBO  uint32
	shadowTex  uint32

	brightProg    uint32
	brightUTex    uintptr
	blurProg      uint32
	blurUTex      uintptr
	blurUStep     uintptr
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
	bloomFBO    [2]uint32
	bloomTex    [2]uint32
	bloomW      int
	bloomH      int
}

func (g *GLRenderer) initWorldPost() {
	ps := &g.worldPost
	ps.shadowProg = g.p.linkProgram(glWorldShadowVS, glWorldShadowFS)
	if ps.shadowProg != 0 {
		ps.shadowU.lightVP = g.p.uniformLoc(ps.shadowProg, "uLightVP")
		ps.shadowU.objPos = g.p.uniformLoc(ps.shadowProg, "uObjPos")
		ps.shadowU.objRot = g.p.uniformLoc(ps.shadowProg, "uObjRot")
		ps.shadowU.objScale = g.p.uniformLoc(ps.shadowProg, "uObjScale")
	}
	ps.brightProg = g.p.linkProgram(glFullscreenVS, glBloomBrightFS)
	if ps.brightProg != 0 {
		ps.brightUTex = g.p.uniformLoc(ps.brightProg, "uTex")
	}
	ps.blurProg = g.p.linkProgram(glFullscreenVS, glBloomBlurFS)
	if ps.blurProg != 0 {
		ps.blurUTex = g.p.uniformLoc(ps.blurProg, "uTex")
		ps.blurUStep = g.p.uniformLoc(ps.blurProg, "uStep")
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
	if g.p.glGenFramebuffers == 0 || ps.compProg == 0 || ps.brightProg == 0 || ps.blurProg == 0 {
		return false
	}
	w, h := max(1, g.width), max(1, g.height)
	bw, bh := max(1, w/2), max(1, h/2)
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
	for i := range 2 {
		_, _, _ = syscall.SyscallN(g.p.glGenFramebuffers, 1, uintptr(unsafe.Pointer(&ps.bloomFBO[i])))
		ps.bloomTex[i] = g.makeColorTex(bw, bh)
		_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.bloomFBO[i]))
		_, _, _ = syscall.SyscallN(g.p.glFramebufferTexture2D, glFramebuffer, glColorAttachment0, glTexture2D, uintptr(ps.bloomTex[i]), 0)
	}
	ps.hdrW, ps.hdrH = w, h
	ps.bloomW, ps.bloomH = bw, bh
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
	for i := range 2 {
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
		if prop.Material.Opacity < 0.999 || prop.MeshKind == 0 || int(prop.MeshKind) >= len(g.worldPrims) {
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
		_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(ps.bloomW), uintptr(ps.bloomH))
		_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.bloomFBO[0]))
		_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(ps.brightProg))
		_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
		_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(ps.hdrTex))
		_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.brightUTex, 0)
		_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, 3)

		_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(ps.blurProg))
		_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.blurUTex, 0)
		// Horizontal blur: A -> B
		_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.bloomFBO[1]))
		_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(ps.bloomTex[0]))
		g.p.uniform2f(ps.blurUStep, 1.0/float32(max(1, ps.bloomW)), 0)
		_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, 3)
		// Vertical blur: B -> A
		_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.bloomFBO[0]))
		_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(ps.bloomTex[1]))
		g.p.uniform2f(ps.blurUStep, 0, 1.0/float32(max(1, ps.bloomH)))
		_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, 3)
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
	for _, prog := range []*uint32{&ps.shadowProg, &ps.brightProg, &ps.blurProg, &ps.compProg} {
		if *prog != 0 {
			_, _, _ = syscall.SyscallN(g.p.glDeleteProgram, uintptr(*prog))
		}
	}
}
