//go:build windows

package main

import (
	"fmt"
	"math"
	"syscall"
	"unsafe"

	"ease-lang/internal/desktop"
)

const (
	glStaticDraw       = 0x88E4
	glFramebuffer      = 0x8D40
	glRenderbuffer     = 0x8D41
	glColorAttachment0 = 0x8CE0
	glDepthAttachment  = 0x8D00
	glDepthComponent   = 0x1902
	glDepthComponent24 = 0x81A6
	glRGBA16F          = 0x881A
	glTexture1         = 0x84C1
	glTexture2         = 0x84C2
	glFramebufferOK    = 0x8CD5

	wULightVP = iota
	wUShadowMap
	wUHasShadow
	wUTex
	wUHasTex
	wURoughMap
	wUHasRoughMap
	wUMetalMap
	wUHasMetalMap
	wUNormalMap
	wUHasNormalMap
	wUUVScale
	wUObjPos
	wUObjRot
	wUObjScale
	wUCamPos
	wUYaw
	wUPitch
	wURoll
	wUScale
	wUNear
	wUFar
	wUBaseColor
	wUEmissive
	wUGlow
	wURoughness
	wUMetalness
	wUOpacity
	wUPattern
	wUAdditive
	wUIsTorus
	wUSunDir
	wUSunColor
	wUSunIntensity
	wUSkyColor
	wUHorizonColor
	wUAmbient
	wUFog
	wUExposure
	wUTonemap
	wULightCount
	wULightPosI
	wULightCol
	wUCount
)

var hostWorldUniformNames = [wUCount]string{
	"uLightVP", "uShadowMap", "uHasShadow", "uTex", "uHasTex",
	"uRoughMap", "uHasRoughMap", "uMetalMap", "uHasMetalMap", "uNormalMap", "uHasNormalMap", "uUVScale",
	"uObjPos", "uObjRot", "uObjScale", "uCamPos", "uYaw", "uPitch", "uRoll", "uScale", "uNear", "uFar",
	"uBaseColor", "uEmissive", "uGlow", "uRoughness", "uMetalness", "uOpacity", "uPattern", "uAdditive", "uIsTorus",
	"uSunDir", "uSunColor", "uSunIntensity", "uSkyColor", "uHorizonColor", "uAmbient", "uFog",
	"uExposure", "uTonemap", "uLightCount", "uLightPosI[0]", "uLightCol[0]",
}

type hostWorldUniforms [wUCount]uintptr

type hostPrimMesh struct {
	vao, vbo uint32
	count    int32
}

type hostWorldPost struct {
	shProg, brProg, dnProg, upProg, coProg uint32
	shFBO, shTex, fsVAO                    uint32
	hdrFBO, hdrTex, hdrRBO, hdrW, hdrH     uint32
	blFBO, blTex                           [4]uint32
	blW, blH                               [4]int
	shU                                    [5]uintptr
	brT, dnT, dnS, upT, upS                uintptr
	coSc, coBl, coBs, coEx, coTm           uintptr
}

func hostAutoFitLightVP(sd, cp [3]float64, props []hostPropEntry) [16]float32 {
	var mn, mx [3]float64
	hasOp := false
	for _, p := range props {
		if p.blend != 0 || p.opacity < 0.999 || p.kind == 0 {
			continue
		}
		rad := math.Max(math.Abs(p.size.X)*math.Abs(p.scale.X), math.Max(math.Abs(p.size.Y)*math.Abs(p.scale.Y), math.Abs(p.size.Z)*math.Abs(p.scale.Z)))
		for _, pt := range p.profile {
			rad = math.Max(rad, math.Max(math.Abs(pt.X), math.Abs(pt.Y))*math.Max(math.Abs(p.scale.X), math.Abs(p.scale.Y)))
		}
		if rad < 0.1 {
			rad = 0.5
		}
		c := [3]float64{p.pos.X, p.pos.Y, p.pos.Z}
		for k := range 3 {
			if !hasOp {
				mn[k], mx[k] = c[k]-rad, c[k]+rad
			} else {
				mn[k], mx[k] = math.Min(mn[k], c[k]-rad), math.Max(mx[k], c[k]+rad)
			}
		}
		hasOp = true
	}
	tgt, half, near, far := [3]float64{cp[0], 0, cp[2]}, 22.0, 1.0, 65.0
	if hasOp {
		tgt = [3]float64{0.5 * (mn[0] + mx[0]), 0.5 * (mn[1] + mx[1]), 0.5 * (mn[2] + mx[2])}
		rad := math.Max(2.0, math.Min(28.0, 0.5*math.Sqrt((mx[0]-mn[0])*(mx[0]-mn[0])+(mx[1]-mn[1])*(mx[1]-mn[1])+(mx[2]-mn[2])*(mx[2]-mn[2]))))
		half, near, far = rad*1.1, 0.5, rad*5.0
	}
	ln := math.Sqrt(sd[0]*sd[0] + sd[1]*sd[1] + sd[2]*sd[2])
	f := [3]float64{-0.45, -0.8, -0.35}
	if ln > 1e-6 {
		f = [3]float64{sd[0] / ln, sd[1] / ln, sd[2] / ln}
	}
	dist := 0.5 * (near + far)
	eye := [3]float64{tgt[0] - f[0]*dist, tgt[1] - f[1]*dist, tgt[2] - f[2]*dist}
	z := [3]float64{-f[0], -f[1], -f[2]}
	up := [3]float64{0, 1, 0}
	if math.Abs(f[1]) > 0.99 {
		up = [3]float64{0, 0, 1}
	}
	r := [3]float64{up[1]*z[2] - up[2]*z[1], up[2]*z[0] - up[0]*z[2], up[0]*z[1] - up[1]*z[0]}
	rl := math.Sqrt(r[0]*r[0] + r[1]*r[1] + r[2]*r[2])
	r = [3]float64{r[0] / rl, r[1] / rl, r[2] / rl}
	u := [3]float64{z[1]*r[2] - z[2]*r[1], z[2]*r[0] - z[0]*r[2], z[0]*r[1] - z[1]*r[0]}
	ih, inf := 1.0/half, 1.0/(far-near)
	dot := func(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
	tx, ty, tz := -dot(r, eye), -dot(u, eye), -dot(z, eye)
	return [16]float32{
		float32(r[0] * ih), float32(u[0] * ih), float32(-2 * z[0] * inf), 0,
		float32(r[1] * ih), float32(u[1] * ih), float32(-2 * z[1] * inf), 0,
		float32(r[2] * ih), float32(u[2] * ih), float32(-2 * z[2] * inf), 0,
		float32(tx * ih), float32(ty * ih), float32(-(2*tz + near + far) * inf), 1,
	}
}

func (g *glRenderer) makePostTex(w, h int, depth bool) uint32 {
	var tex uint32
	_, _, _ = syscall.SyscallN(g.p.glGenTextures, 1, uintptr(unsafe.Pointer(&tex)))
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(tex))
	if depth {
		_, _, _ = syscall.SyscallN(g.p.glTexImage2D, glTexture2D, 0, glDepthComponent24, uintptr(w), uintptr(h), 0, glDepthComponent, glFloat, 0)
		_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMinFilter, glNearest)
		_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMagFilter, glNearest)
	} else {
		_, _, _ = syscall.SyscallN(g.p.glTexImage2D, glTexture2D, 0, glRGBA16F, uintptr(w), uintptr(h), 0, glRGBA, glFloat, 0)
		_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMinFilter, glLinear)
		_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureMagFilter, glLinear)
	}
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapS, glClampToEdge)
	_, _, _ = syscall.SyscallN(g.p.glTexParameteri, glTexture2D, glTextureWrapT, glClampToEdge)
	return tex
}

func (g *glRenderer) initWorld3DPipeline() {
	g.worldProg = g.p.linkProgram(desktop.GLWorld3DVS, desktop.GLWorld3DFS)
	if g.worldProg == 0 {
		return
	}
	for i, name := range hostWorldUniformNames {
		g.worldU[i] = g.p.uniformLoc(g.worldProg, name)
	}
	prims := [5][]float32{
		desktop.BuildUnitBoxVerts(),
		desktop.BuildUnitSphereVerts(20, 12),
		desktop.BuildUnitCylinderVerts(20),
		desktop.BuildUnitCapsuleVerts(20, 6),
		desktop.BuildUnitTorusVerts(28, 12),
	}
	for i, verts := range prims {
		g.worldPrims[i+1] = g.uploadHostVerts(verts)
	}
	ps := &g.worldPost
	ps.shProg = g.p.linkProgram(desktop.GLWorldShadowVS, desktop.GLWorldShadowFS)
	for i, n := range [5]string{"uLightVP", "uObjPos", "uObjRot", "uObjScale", "uIsTorus"} {
		ps.shU[i] = g.p.uniformLoc(ps.shProg, n)
	}
	ps.brProg = g.p.linkProgram(desktop.GLFullscreenVS, desktop.GLBloomBrightFS)
	ps.brT = g.p.uniformLoc(ps.brProg, "uTex")
	ps.dnProg = g.p.linkProgram(desktop.GLFullscreenVS, desktop.GLBloomDownFS)
	ps.dnT, ps.dnS = g.p.uniformLoc(ps.dnProg, "uTex"), g.p.uniformLoc(ps.dnProg, "uStep")
	ps.upProg = g.p.linkProgram(desktop.GLFullscreenVS, desktop.GLBloomUpFS)
	ps.upT, ps.upS = g.p.uniformLoc(ps.upProg, "uTex"), g.p.uniformLoc(ps.upProg, "uStep")
	ps.coProg = g.p.linkProgram(desktop.GLFullscreenVS, desktop.GLWorldCompositeFS)
	ps.coSc, ps.coBl = g.p.uniformLoc(ps.coProg, "uSceneTex"), g.p.uniformLoc(ps.coProg, "uBloomTex")
	ps.coBs, ps.coEx, ps.coTm = g.p.uniformLoc(ps.coProg, "uBloomStrength"), g.p.uniformLoc(ps.coProg, "uExposure"), g.p.uniformLoc(ps.coProg, "uTonemap")
	_, _, _ = syscall.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&ps.fsVAO)))
	if g.p.glGenFramebuffers != 0 {
		_, _, _ = syscall.SyscallN(g.p.glGenFramebuffers, 1, uintptr(unsafe.Pointer(&ps.shFBO)))
		ps.shTex = g.makePostTex(desktop.ShadowMapSize, desktop.ShadowMapSize, true)
		_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.shFBO))
		_, _, _ = syscall.SyscallN(g.p.glFramebufferTexture2D, glFramebuffer, glDepthAttachment, glTexture2D, uintptr(ps.shTex), 0)
		_, _, _ = syscall.SyscallN(g.p.glDrawBuffer, 0)
		_, _, _ = syscall.SyscallN(g.p.glReadBuffer, 0)
		_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, 0)
	}
}

func (g *glRenderer) ensureHDRFBOs() bool {
	ps := &g.worldPost
	if g.p.glGenFramebuffers == 0 || ps.coProg == 0 || ps.brProg == 0 || ps.dnProg == 0 || ps.upProg == 0 {
		return false
	}
	w, h := uint32(max(1, g.width)), uint32(max(1, g.height))
	if ps.hdrFBO != 0 && ps.hdrW == w && ps.hdrH == h {
		return true
	}
	g.deleteHDRFBOs()
	_, _, _ = syscall.SyscallN(g.p.glGenFramebuffers, 1, uintptr(unsafe.Pointer(&ps.hdrFBO)))
	ps.hdrTex = g.makePostTex(int(w), int(h), false)
	_, _, _ = syscall.SyscallN(g.p.glGenRenderbuffers, 1, uintptr(unsafe.Pointer(&ps.hdrRBO)))
	_, _, _ = syscall.SyscallN(g.p.glBindRenderbuffer, glRenderbuffer, uintptr(ps.hdrRBO))
	_, _, _ = syscall.SyscallN(g.p.glRenderbufferStorage, glRenderbuffer, glDepthComponent24, uintptr(w), uintptr(h))
	_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.hdrFBO))
	_, _, _ = syscall.SyscallN(g.p.glFramebufferTexture2D, glFramebuffer, glColorAttachment0, glTexture2D, uintptr(ps.hdrTex), 0)
	_, _, _ = syscall.SyscallN(g.p.glFramebufferRenderbuffer, glFramebuffer, glDepthAttachment, glRenderbuffer, uintptr(ps.hdrRBO))
	if st, _, _ := syscall.SyscallN(g.p.glCheckFramebufferStatus, glFramebuffer); st != glFramebufferOK {
		g.deleteHDRFBOs()
		_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, 0)
		return false
	}
	lw, lh := int(w), int(h)
	for i := range 4 {
		lw, lh = max(1, lw/2), max(1, lh/2)
		ps.blW[i], ps.blH[i] = lw, lh
		_, _, _ = syscall.SyscallN(g.p.glGenFramebuffers, 1, uintptr(unsafe.Pointer(&ps.blFBO[i])))
		ps.blTex[i] = g.makePostTex(lw, lh, false)
		_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.blFBO[i]))
		_, _, _ = syscall.SyscallN(g.p.glFramebufferTexture2D, glFramebuffer, glColorAttachment0, glTexture2D, uintptr(ps.blTex[i]), 0)
	}
	ps.hdrW, ps.hdrH = w, h
	_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, 0)
	return true
}

func (g *glRenderer) deleteHDRFBOs() {
	ps := &g.worldPost
	if ps.hdrTex != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDeleteTextures, 1, uintptr(unsafe.Pointer(&ps.hdrTex)))
		ps.hdrTex = 0
	}
	if ps.hdrRBO != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDeleteRenderbuffers, 1, uintptr(unsafe.Pointer(&ps.hdrRBO)))
		ps.hdrRBO = 0
	}
	if ps.hdrFBO != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDeleteFramebuffers, 1, uintptr(unsafe.Pointer(&ps.hdrFBO)))
		ps.hdrFBO = 0
	}
	for i := range 4 {
		if ps.blTex[i] != 0 {
			_, _, _ = syscall.SyscallN(g.p.glDeleteTextures, 1, uintptr(unsafe.Pointer(&ps.blTex[i])))
			ps.blTex[i] = 0
		}
		if ps.blFBO[i] != 0 {
			_, _, _ = syscall.SyscallN(g.p.glDeleteFramebuffers, 1, uintptr(unsafe.Pointer(&ps.blFBO[i])))
			ps.blFBO[i] = 0
		}
	}
	ps.hdrW, ps.hdrH = 0, 0
}

func (g *glRenderer) closeWorldPost() {
	ps := &g.worldPost
	g.deleteHDRFBOs()
	if ps.shTex != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDeleteTextures, 1, uintptr(unsafe.Pointer(&ps.shTex)))
	}
	if ps.shFBO != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDeleteFramebuffers, 1, uintptr(unsafe.Pointer(&ps.shFBO)))
	}
	if ps.fsVAO != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDeleteVertexArrays, 1, uintptr(unsafe.Pointer(&ps.fsVAO)))
	}
	for _, pr := range []*uint32{&ps.shProg, &ps.brProg, &ps.dnProg, &ps.upProg, &ps.coProg} {
		if *pr != 0 {
			_, _, _ = syscall.SyscallN(g.p.glDeleteProgram, uintptr(*pr))
		}
	}
}

func readF32(buf []byte, off int) float32 { return float32(readF32LE(buf, off)) }

func (g *glRenderer) u3c(idx int, col rgba) {
	g.p.uniform3f(g.worldU[idx], float32(col.R)/255, float32(col.G)/255, float32(col.B)/255)
}

type hostPropEntry struct {
	off       int
	pos       desktop.Vec3
	rot       desktop.Vec3
	scale     desktop.Vec3
	kind      uint8
	size      desktop.Vec3
	radius    float64
	segs      int
	profile   []desktop.Vec2
	holes     [][]desktop.Vec2
	blend     byte
	opacity   float32
	roughMap  uint32
	metalMap  uint32
	normalMap uint32
	uvScale   desktop.Vec2
}

func readHostPropEntry(buf []byte, off *int) (hostPropEntry, bool) {
	if *off+144 > len(buf) {
		return hostPropEntry{}, false
	}
	p := hostPropEntry{
		off:       *off,
		kind:      buf[*off],
		size:      desktop.Vec3{X: readF32LE(buf, *off+4), Y: readF32LE(buf, *off+8), Z: readF32LE(buf, *off+12)},
		pos:       desktop.Vec3{X: readF32LE(buf, *off+16), Y: readF32LE(buf, *off+20), Z: readF32LE(buf, *off+24)},
		rot:       desktop.Vec3{X: readF32LE(buf, *off+28), Y: readF32LE(buf, *off+32), Z: readF32LE(buf, *off+36)},
		scale:     desktop.Vec3{X: readF32LE(buf, *off+40), Y: readF32LE(buf, *off+44), Z: readF32LE(buf, *off+48)},
		blend:     buf[*off+85],
		opacity:   readF32(buf, *off+80),
		radius:    readF32LE(buf, *off+108),
		segs:      int(readU32LE(buf, *off+112)),
		roughMap:  readU32LE(buf, *off+124),
		metalMap:  readU32LE(buf, *off+128),
		normalMap: readU32LE(buf, *off+132),
		uvScale:   desktop.Vec2{X: readF32LE(buf, *off+136), Y: readF32LE(buf, *off+140)},
	}
	profLen := int(readU32LE(buf, *off+116))
	holeCount := int(readU32LE(buf, *off+120))
	*off += 144
	if profLen < 0 || holeCount < 0 || *off+profLen*8 > len(buf) {
		return hostPropEntry{}, false
	}
	if profLen > 0 {
		p.profile = make([]desktop.Vec2, profLen)
		for i := range profLen {
			p.profile[i] = desktop.Vec2{X: readF32LE(buf, *off), Y: readF32LE(buf, *off+4)}
			*off += 8
		}
	}
	if holeCount > 0 {
		p.holes = make([][]desktop.Vec2, holeCount)
		for hi := range holeCount {
			if *off+4 > len(buf) {
				return hostPropEntry{}, false
			}
			ringLen := int(readU32LE(buf, *off))
			*off += 4
			if ringLen < 0 || *off+ringLen*8 > len(buf) {
				return hostPropEntry{}, false
			}
			if ringLen > 0 {
				ring := make([]desktop.Vec2, ringLen)
				for i := range ringLen {
					ring[i] = desktop.Vec2{X: readF32LE(buf, *off), Y: readF32LE(buf, *off+4)}
					*off += 8
				}
				p.holes[hi] = ring
			}
		}
	}
	return p, true
}

func decodeHostGroups(buf []byte, off *int, count int, parent desktop.Transform3D, out *[]hostPropEntry) bool {
	for range count {
		if *off+52 > len(buf) {
			return false
		}
		gx := desktop.ComposeTransform3D(parent, desktop.Transform3D{
			Pos:   desktop.Vec3{X: readF32LE(buf, *off), Y: readF32LE(buf, *off+4), Z: readF32LE(buf, *off+8)},
			Rot:   desktop.Vec3{X: readF32LE(buf, *off+12), Y: readF32LE(buf, *off+16), Z: readF32LE(buf, *off+20)},
			Scale: desktop.Vec3{X: readF32LE(buf, *off+24), Y: readF32LE(buf, *off+28), Z: readF32LE(buf, *off+32)},
		})
		propCnt, subCnt := int(readU32LE(buf, *off+36)), int(readU32LE(buf, *off+40))
		*off += 52
		for range propCnt {
			p, ok := readHostPropEntry(buf, off)
			if !ok {
				return false
			}
			if p.kind > 0 {
				px := desktop.ComposeTransform3D(gx, desktop.Transform3D{Pos: p.pos, Rot: p.rot, Scale: p.scale})
				p.pos, p.rot, p.scale = px.Pos, px.Rot, px.Scale
				*out = append(*out, p)
			}
		}
		if !decodeHostGroups(buf, off, subCnt, gx, out) {
			return false
		}
	}
	return true
}

func (g *glRenderer) uploadHostVerts(verts []float32) hostPrimMesh {
	var pm hostPrimMesh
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

func (g *glRenderer) resolveHostPropMesh(p hostPropEntry) (hostPrimMesh, desktop.Vec3) {
	if p.kind == desktop.WorldPrimBevel || p.kind == desktop.WorldPrimLathe || p.kind == desktop.WorldPrimExtrude || p.kind == desktop.WorldPrimSweep {
		var key string
		switch p.kind {
		case desktop.WorldPrimBevel:
			key = fmt.Sprintf("bevel:%.4f:%.4f:%.4f:%.4f", p.size.X, p.size.Y, p.size.Z, p.radius)
		case desktop.WorldPrimLathe:
			key = fmt.Sprintf("lathe:%d:%v", p.segs, p.profile)
		case desktop.WorldPrimSweep:
			key = fmt.Sprintf("sweep:%d:%v", p.segs, p.profile)
		default:
			key = fmt.Sprintf("extrude:%.4f:%v:%v", p.size.Z, p.profile, p.holes)
		}
		if g.dynPrims == nil {
			g.dynPrims = make(map[string]hostPrimMesh)
		}
		if pm, ok := g.dynPrims[key]; ok {
			return pm, p.scale
		}
		var md desktop.MeshData3D
		switch p.kind {
		case desktop.WorldPrimBevel:
			md = desktop.BuildBevelMeshData(p.size.X, p.size.Y, p.size.Z, p.radius)
		case desktop.WorldPrimLathe:
			md = desktop.BuildLatheMeshData(p.profile, p.segs)
		case desktop.WorldPrimSweep:
			md = desktop.BuildSweepMeshData(p.profile, p.segs)
		default:
			md = desktop.BuildExtrudeMeshData(p.profile, p.holes, p.size.Z)
		}
		pm := g.uploadHostVerts(desktop.InterleavedPNU(md))
		g.dynPrims[key] = pm
		return pm, p.scale
	}
	if p.kind == 0 || int(p.kind) >= len(g.worldPrims) {
		return hostPrimMesh{}, desktop.Vec3{}
	}
	sy := p.size.Y * p.scale.Y
	if p.kind == 4 {
		sy *= 0.5
	}
	return g.worldPrims[p.kind], desktop.Vec3{X: p.size.X * p.scale.X, Y: sy, Z: p.size.Z * p.scale.Z}
}

func (g *glRenderer) bindHostTextureSlot(handle uint32, unit int, texIdx, hasIdx int) {
	if handle > 0 {
		if tex, ok := g.userTex[handle]; ok && tex != 0 {
			_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0+uintptr(unit))
			_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(tex))
			_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU[texIdx], uintptr(unit))
			_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU[hasIdx], 1)
			return
		}
	}
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU[hasIdx], 0)
}

func (g *glRenderer) bindHostMaterialTextures(buf []byte, p hostPropEntry) {
	g.bindHostTextureSlot(readU32LE(buf, p.off+88), 0, wUTex, wUHasTex)
	g.bindHostTextureSlot(p.roughMap, 3, wURoughMap, wUHasRoughMap)
	g.bindHostTextureSlot(p.metalMap, 4, wUMetalMap, wUHasMetalMap)
	g.bindHostTextureSlot(p.normalMap, 5, wUNormalMap, wUHasNormalMap)
	_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
}

func (g *glRenderer) drawWorldPropBuf(buf []byte, p hostPropEntry, readStr func(ptr, length uint32) string) {
	pm, objScale := g.resolveHostPropMesh(p)
	if pm.vao == 0 || pm.count <= 0 {
		return
	}
	off := p.off
	g.p.uniform3f(g.worldU[wUObjPos], float32(p.pos.X), float32(p.pos.Y), float32(p.pos.Z))
	g.p.uniform3f(g.worldU[wUObjRot], float32(p.rot.X), float32(p.rot.Y), float32(p.rot.Z))
	g.p.uniform3f(g.worldU[wUObjScale], float32(objScale.X), float32(objScale.Y), float32(objScale.Z))
	g.u3c(wUBaseColor, resolveColor(readStr(readU32LE(buf, off+52), readU32LE(buf, off+56))))
	g.u3c(wUEmissive, resolveColor(readStr(readU32LE(buf, off+60), readU32LE(buf, off+64))))
	g.p.uniform1f(g.worldU[wURoughness], readF32(buf, off+68))
	g.p.uniform1f(g.worldU[wUMetalness], readF32(buf, off+72))
	g.p.uniform1f(g.worldU[wUGlow], readF32(buf, off+76))
	g.p.uniform1f(g.worldU[wUOpacity], p.opacity)
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU[wUPattern], uintptr(buf[off+84]))
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU[wUAdditive], uintptr(p.blend))
	var isT uintptr
	if p.kind == 5 {
		isT = 1
	}
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU[wUIsTorus], isT)
	ux, uy := float32(p.uvScale.X), float32(p.uvScale.Y)
	if ux == 0 && uy == 0 {
		ux, uy = 1, 1
	}
	g.p.uniform2f(g.worldU[wUUVScale], ux, uy)
	g.bindHostMaterialTextures(buf, p)
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(pm.vao))
	_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, uintptr(pm.count))
}

func (g *glRenderer) renderShadowPassBuf(buf []byte, props []hostPropEntry, lvp *[16]float32) bool {
	ps := &g.worldPost
	if buf[52] == 0 || readF32(buf, 48) <= 0 || ps.shFBO == 0 || ps.shProg == 0 {
		return false
	}
	_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.shFBO))
	_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, desktop.ShadowMapSize, desktop.ShadowMapSize)
	_, _, _ = syscall.SyscallN(g.p.glEnable, glDepthTest)
	_, _, _ = syscall.SyscallN(g.p.glDepthFunc, glLess)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glBlend)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glCullFace)
	_, _, _ = syscall.SyscallN(g.p.glClear, glDepthBufferBit)
	_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(ps.shProg))
	_, _, _ = syscall.SyscallN(g.p.glUniformMatrix4fv, ps.shU[0], 1, 0, uintptr(unsafe.Pointer(&lvp[0])))
	for _, p := range props {
		if p.blend != 0 || p.opacity < 0.999 {
			continue
		}
		pm, objScale := g.resolveHostPropMesh(p)
		if pm.vao == 0 || pm.count <= 0 {
			continue
		}
		g.p.uniform3f(ps.shU[1], float32(p.pos.X), float32(p.pos.Y), float32(p.pos.Z))
		g.p.uniform3f(ps.shU[2], float32(p.rot.X), float32(p.rot.Y), float32(p.rot.Z))
		g.p.uniform3f(ps.shU[3], float32(objScale.X), float32(objScale.Y), float32(objScale.Z))
		var isT uintptr
		if p.kind == 5 {
			isT = 1
		}
		_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.shU[4], isT)
		_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(pm.vao))
		_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, uintptr(pm.count))
	}
	_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, 0)
	return true
}

func (g *glRenderer) runPostBuf(bloom, exposure float32, tonemap byte) {
	ps := &g.worldPost
	_, _, _ = syscall.SyscallN(g.p.glDisable, glDepthTest)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glBlend)
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(ps.fsVAO))
	if bloom > 0 {
		_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(ps.blW[0]), uintptr(ps.blH[0]))
		_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.blFBO[0]))
		_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(ps.brProg))
		_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
		_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(ps.hdrTex))
		_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.brT, 0)
		_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, 3)
		_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(ps.dnProg))
		_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.dnT, 0)
		for i := 1; i < 4; i++ {
			_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(ps.blW[i]), uintptr(ps.blH[i]))
			_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.blFBO[i]))
			_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(ps.blTex[i-1]))
			g.p.uniform2f(ps.dnS, 0.5/float32(max(1, ps.blW[i-1])), 0.5/float32(max(1, ps.blH[i-1])))
			_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, 3)
		}
		_, _, _ = syscall.SyscallN(g.p.glEnable, glBlend)
		_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glOne, glOne)
		_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(ps.upProg))
		_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.upT, 0)
		for i := 2; i >= 0; i-- {
			_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(ps.blW[i]), uintptr(ps.blH[i]))
			_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(ps.blFBO[i]))
			_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(ps.blTex[i+1]))
			g.p.uniform2f(ps.upS, 1.0/float32(max(1, ps.blW[i+1])), 1.0/float32(max(1, ps.blH[i+1])))
			_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, 3)
		}
		_, _, _ = syscall.SyscallN(g.p.glDisable, glBlend)
	}
	_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, 0)
	_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(ps.coProg))
	_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(ps.hdrTex))
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.coSc, 0)
	_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture1)
	_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(ps.blTex[0]))
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.coBl, 1)
	g.p.uniform1f(ps.coBs, max(bloom, 0))
	g.p.uniform1f(ps.coEx, exposure)
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, ps.coTm, uintptr(tonemap))
	_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, 3)
	_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, 0)
}

func (g *glRenderer) RenderWorld(buf []byte, readStr func(ptr, length uint32) string) {
	if g.worldProg == 0 || len(buf) < 104 {
		return
	}
	propCount, groupCount, lightCount := int(readU32LE(buf, 92)), int(readU32LE(buf, 96)), int(readU32LE(buf, 100))
	off := 104
	props := make([]hostPropEntry, 0, propCount)
	for range propCount {
		p, ok := readHostPropEntry(buf, &off)
		if !ok {
			return
		}
		if p.kind > 0 {
			props = append(props, p)
		}
	}
	if !decodeHostGroups(buf, &off, groupCount, desktop.Transform3D{Scale: desktop.Vec3{X: 1, Y: 1, Z: 1}}, &props) {
		return
	}
	if len(buf) < off+lightCount*24 || len(props) == 0 {
		return
	}
	lvp := hostAutoFitLightVP([3]float64{readF32LE(buf, 28), readF32LE(buf, 32), readF32LE(buf, 36)}, [3]float64{readF32LE(buf, 0), readF32LE(buf, 4), readF32LE(buf, 8)}, props)
	hasSh := g.renderShadowPassBuf(buf, props, &lvp)
	useHDR := g.ensureHDRFBOs()
	hor := resolveColor(readStr(readU32LE(buf, 64), readU32LE(buf, 68)))
	if useHDR {
		_, _, _ = syscall.SyscallN(g.p.glBindFramebuffer, glFramebuffer, uintptr(g.worldPost.hdrFBO))
		g.p.clearColor(
			float32(math.Pow(float64(hor.R)/255.0, 2.2)),
			float32(math.Pow(float64(hor.G)/255.0, 2.2)),
			float32(math.Pow(float64(hor.B)/255.0, 2.2)),
			1,
		)
		_, _, _ = syscall.SyscallN(g.p.glClear, glDepthBufferBit)
	}
	fov := readF32LE(buf, 24)
	if fov <= 1 || fov >= 179 {
		fov = 70
	}
	scaleY := float32(1.0 / math.Tan((fov*math.Pi/180.0)*0.5))
	_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, uintptr(g.width), uintptr(g.height))
	_, _, _ = syscall.SyscallN(g.p.glEnable, glDepthTest)
	_, _, _ = syscall.SyscallN(g.p.glDepthFunc, glLess)
	_, _, _ = syscall.SyscallN(g.p.glDisable, glCullFace)
	_, _, _ = syscall.SyscallN(g.p.glUseProgram, uintptr(g.worldProg))
	if g.p.glUniformMatrix4fv != 0 {
		_, _, _ = syscall.SyscallN(g.p.glUniformMatrix4fv, g.worldU[wULightVP], 1, 0, uintptr(unsafe.Pointer(&lvp[0])))
	}
	var shF uintptr
	if hasSh {
		shF = 1
		_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture2)
		_, _, _ = syscall.SyscallN(g.p.glBindTexture, glTexture2D, uintptr(g.worldPost.shTex))
		_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU[wUShadowMap], 2)
		_, _, _ = syscall.SyscallN(g.p.glActiveTexture, glTexture0)
	}
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU[wUHasShadow], shF)
	yaw, pitch, roll := readF32LE(buf, 12), readF32LE(buf, 16), readF32LE(buf, 20)
	g.p.uniform3f(g.worldU[wUCamPos], readF32(buf, 0), readF32(buf, 4), readF32(buf, 8))
	g.p.uniform2f(g.worldU[wUYaw], float32(math.Cos(yaw)), float32(math.Sin(yaw)))
	g.p.uniform2f(g.worldU[wUPitch], float32(math.Cos(pitch)), float32(math.Sin(pitch)))
	g.p.uniform2f(g.worldU[wURoll], float32(math.Cos(roll)), float32(math.Sin(roll)))
	g.p.uniform2f(g.worldU[wUScale], scaleY*(float32(g.height)/float32(max(1, g.width))), scaleY)
	g.p.uniform1f(g.worldU[wUNear], 0.15)
	g.p.uniform1f(g.worldU[wUFar], 1000.0)
	g.p.uniform3f(g.worldU[wUSunDir], readF32(buf, 28), readF32(buf, 32), readF32(buf, 36))
	g.u3c(wUSunColor, resolveColor(readStr(readU32LE(buf, 40), readU32LE(buf, 44))))
	g.p.uniform1f(g.worldU[wUSunIntensity], readF32(buf, 48))
	g.u3c(wUSkyColor, resolveColor(readStr(readU32LE(buf, 56), readU32LE(buf, 60))))
	g.u3c(wUHorizonColor, hor)
	g.p.uniform1f(g.worldU[wUAmbient], readF32(buf, 72))
	g.p.uniform1f(g.worldU[wUFog], readF32(buf, 76))
	g.p.uniform1f(g.worldU[wUExposure], readF32(buf, 84))
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU[wUTonemap], uintptr(buf[88]))
	lc := min(lightCount, 16)
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU[wULightCount], uintptr(lc))
	if lc > 0 && g.p.glUniform4fv != 0 {
		var lPos [16 * 4]float32
		var lCol [16 * 3]float32
		loff := off
		for i := range lc {
			c := resolveColor(readStr(readU32LE(buf, loff+16), readU32LE(buf, loff+20)))
			lPos[i*4], lPos[i*4+1], lPos[i*4+2], lPos[i*4+3] = readF32(buf, loff), readF32(buf, loff+4), readF32(buf, loff+8), readF32(buf, loff+12)
			lCol[i*3], lCol[i*3+1], lCol[i*3+2] = float32(c.R)/255, float32(c.G)/255, float32(c.B)/255
			loff += 24
		}
		_, _, _ = syscall.SyscallN(g.p.glUniform4fv, g.worldU[wULightPosI], uintptr(lc), uintptr(unsafe.Pointer(&lPos[0])))
		_, _, _ = syscall.SyscallN(g.p.glUniform3fv, g.worldU[wULightCol], uintptr(lc), uintptr(unsafe.Pointer(&lCol[0])))
	}
	_, _, _ = syscall.SyscallN(g.p.glDisable, glBlend)
	for _, p := range props {
		if p.blend == 0 && p.opacity >= 0.999 {
			g.drawWorldPropBuf(buf, p, readStr)
		}
	}
	_, _, _ = syscall.SyscallN(g.p.glEnable, glBlend)
	_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)
	if g.p.glDepthMask != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDepthMask, 0)
	}
	for _, p := range props {
		if p.blend == 0 && p.opacity < 0.999 && p.opacity > 0.001 {
			g.drawWorldPropBuf(buf, p, readStr)
		}
	}
	_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOne)
	for _, p := range props {
		if p.blend != 0 && p.opacity > 0.001 {
			g.drawWorldPropBuf(buf, p, readStr)
		}
	}
	if g.p.glDepthMask != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDepthMask, 1)
	}
	if useHDR {
		g.runPostBuf(readF32(buf, 80), readF32(buf, 84), buf[88])
	}
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, 0)
}
