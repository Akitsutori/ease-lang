package desktop

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unsafe"
)

const (
	glCoreFramebuffer       = 0x8D40
	glCoreRenderbuffer      = 0x8D41
	glCoreColorAttachment0  = 0x8CE0
	glCoreDepthAttachment   = 0x8D00
	glCoreDepthComponent    = 0x1902
	glCoreDepthComponent24  = 0x81A6
	glCoreRGBA16F           = 0x881A
	glCoreNearest           = 0x2600
	glCoreFramebufferOK     = 0x8CD5
	glCoreDrawBufferNoneVal = 0
	glCoreBloomLevels       = 4
)

type world3dPrimMesh struct {
	vao   uint32
	vbo   uint32
	count int32
}

type world3dUniforms struct {
	lightVP, shadowMap, hasShadow                  uintptr
	tex, hasTex                                    uintptr
	roughMap, hasRoughMap                          uintptr
	metalMap, hasMetalMap                          uintptr
	normalMap, hasNormalMap                        uintptr
	detailNormal, hasDetailNormal                  uintptr
	detailRough, hasDetailRough                    uintptr
	heightMap, hasHeight                           uintptr
	alphaMode, detailScale, parallax               uintptr
	emissiveMap, hasEmissiveMap                    uintptr
	uvScale                                        uintptr
	objPos, objRot, objScale                       uintptr
	camPos, yaw, pitch, roll, scale, near, far     uintptr
	baseColor, emissive, glow, roughness           uintptr
	metalness, opacity, pattern, additive, isTorus uintptr
	sunDir, sunColor, sunIntensity                 uintptr
	skyColor, horizonColor, ambient, fog           uintptr
	exposure, tonemap, time                        uintptr
	lightCount, lightPosI, lightCol                uintptr
}

type world3dProgEntry struct {
	prog uint32
	u    world3dUniforms
}

type world3dPostState struct {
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
	bloomFBO    [glCoreBloomLevels]uint32
	bloomTex    [glCoreBloomLevels]uint32
	bloomW      [glCoreBloomLevels]int
	bloomH      [glCoreBloomLevels]int
}

// world3dCore is the single platform-neutral OpenGL 3.3 Core 3D renderer
// shared across Windows, Linux, and future headless GL hosts.
type world3dCore struct {
	p         *glCoreProcs
	prog      uint32
	u         world3dUniforms
	userProgs map[string]world3dProgEntry
	startTime time.Time
	prims     [10]world3dPrimMesh
	dynPrims  map[string]world3dPrimMesh
	post      world3dPostState
}

func initWorld3DUniforms(p *glCoreProcs, prog uint32) world3dUniforms {
	u := func(name string) uintptr { return p.uniformLoc(prog, name) }
	return world3dUniforms{
		lightVP:         u("uLightVP"),
		shadowMap:       u("uShadowMap"),
		hasShadow:       u("uHasShadow"),
		tex:             u("uTex"),
		hasTex:          u("uHasTex"),
		roughMap:        u("uRoughMap"),
		hasRoughMap:     u("uHasRoughMap"),
		metalMap:        u("uMetalMap"),
		hasMetalMap:     u("uHasMetalMap"),
		normalMap:       u("uNormalMap"),
		hasNormalMap:    u("uHasNormalMap"),
		detailNormal:    u("uDetailNormalMap"),
		hasDetailNormal: u("uHasDetailNormal"),
		detailRough:     u("uDetailRoughMap"),
		hasDetailRough:  u("uHasDetailRough"),
		heightMap:       u("uHeightMap"),
		hasHeight:       u("uHasHeight"),
		alphaMode:       u("uAlphaMode"),
		detailScale:     u("uDetailScale"),
		parallax:        u("uParallax"),
		emissiveMap:     u("uEmissiveMap"),
		hasEmissiveMap:  u("uHasEmissiveMap"),
		uvScale:         u("uUVScale"),
		objPos:          u("uObjPos"),
		objRot:          u("uObjRot"),
		objScale:        u("uObjScale"),
		camPos:          u("uCamPos"),
		yaw:             u("uYaw"),
		pitch:           u("uPitch"),
		roll:            u("uRoll"),
		scale:           u("uScale"),
		near:            u("uNear"),
		far:             u("uFar"),
		baseColor:       u("uBaseColor"),
		emissive:        u("uEmissive"),
		glow:            u("uGlow"),
		roughness:       u("uRoughness"),
		metalness:       u("uMetalness"),
		opacity:         u("uOpacity"),
		pattern:         u("uPattern"),
		additive:        u("uAdditive"),
		isTorus:         u("uIsTorus"),
		sunDir:          u("uSunDir"),
		sunColor:        u("uSunColor"),
		sunIntensity:    u("uSunIntensity"),
		skyColor:        u("uSkyColor"),
		horizonColor:    u("uHorizonColor"),
		ambient:         u("uAmbient"),
		fog:             u("uFog"),
		exposure:        u("uExposure"),
		tonemap:         u("uTonemap"),
		time:            u("uTime"),
		lightCount:      u("uLightCount"),
		lightPosI:       u("uLightPosI[0]"),
		lightCol:        u("uLightCol[0]"),
	}
}

func (c *world3dCore) init(p *glCoreProcs) {
	if p == nil {
		return
	}
	c.p = p
	c.prog = p.linkProgram(GLWorld3DVS, GLWorld3DFS)
	if c.prog == 0 {
		return
	}
	c.u = initWorld3DUniforms(p, c.prog)
	c.userProgs = make(map[string]world3dProgEntry)
	c.startTime = time.Now()
	c.prims[WorldPrimBox] = c.uploadPrimVerts(BuildUnitBoxVerts())
	c.prims[WorldPrimSphere] = c.uploadPrimVerts(BuildUnitSphereVerts(24, 14))
	c.prims[WorldPrimCylinder] = c.uploadPrimVerts(BuildUnitCylinderVerts(24))
	c.prims[WorldPrimCapsule] = c.uploadPrimVerts(BuildUnitCapsuleVerts(24, 8))
	c.prims[WorldPrimTorus] = c.uploadPrimVerts(BuildUnitTorusVerts(32, 16))
	c.initPost()
}

func scaleInterleavedToMeshData(verts []float32, sx, sy, sz float64) MeshData3D {
	n := len(verts) / 8
	md := MeshData3D{
		Positions: make([]float32, n*3),
		Normals:   make([]float32, n*3),
		UVs:       make([]float32, n*2),
		Indices:   make([]uint32, n),
	}
	for i := range n {
		b := i * 8
		md.Positions[i*3] = verts[b] * float32(sx)
		md.Positions[i*3+1] = verts[b+1] * float32(sy)
		md.Positions[i*3+2] = verts[b+2] * float32(sz)
		md.Normals[i*3] = verts[b+3]
		md.Normals[i*3+1] = verts[b+4]
		md.Normals[i*3+2] = verts[b+5]
		md.UVs[i*2] = verts[b+6]
		md.UVs[i*2+1] = verts[b+7]
		md.Indices[i] = uint32(i)
	}
	md.MinPos, md.MaxPos = computeMeshBounds3D(md.Positions)
	return md
}

func (c *world3dCore) uploadPrimVerts(verts []float32) world3dPrimMesh {
	var pm world3dPrimMesh
	if len(verts) < 8 {
		return pm
	}
	p := c.p
	pm.count = int32(len(verts) / 8)
	glCall(p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&pm.vao)))
	glCall(p.glGenBuffers, 1, uintptr(unsafe.Pointer(&pm.vbo)))
	glCall(p.glBindVertexArray, uintptr(pm.vao))
	glCall(p.glBindBuffer, glCoreArrayBuffer, uintptr(pm.vbo))
	glCall(p.glBufferData, glCoreArrayBuffer, uintptr(len(verts)*4), uintptr(unsafe.Pointer(&verts[0])), glCoreStaticDraw)
	glCall(p.glEnableVertexAttrib, 0)
	glCall(p.glVertexAttribPointer, 0, 3, glCoreFloat, 0, 32, 0)
	glCall(p.glEnableVertexAttrib, 1)
	glCall(p.glVertexAttribPointer, 1, 3, glCoreFloat, 0, 32, 12)
	glCall(p.glEnableVertexAttrib, 2)
	glCall(p.glVertexAttribPointer, 2, 2, glCoreFloat, 0, 32, 24)
	return pm
}

func (c *world3dCore) resolvePropMesh(prop Prop3D) (world3dPrimMesh, Vec3) {
	if prop.CustomMesh != nil && len(prop.CustomMesh.Positions) > 0 && len(prop.CustomMesh.Indices) > 0 {
		if c.dynPrims == nil {
			c.dynPrims = make(map[string]world3dPrimMesh)
		}
		key := prop.CustomKey
		if key == "" {
			key = fmt.Sprintf("custom:%p", prop.CustomMesh)
		}
		if pm, ok := c.dynPrims[key]; ok {
			return pm, prop.Scale
		}
		pm := c.uploadPrimVerts(InterleavedPNU(*prop.CustomMesh))
		c.dynPrims[key] = pm
		return pm, prop.Scale
	}
	if prop.MeshKind == WorldPrimBevel || prop.MeshKind == WorldPrimLathe || prop.MeshKind == WorldPrimExtrude || prop.MeshKind == WorldPrimSweep || prop.MeshKind == WorldPrimSweepProfile || prop.MeshKind == WorldPrimLoft || prop.MeshKind == WorldPrimPatch || prop.MeshKind == WorldPrimSurface || HasMeshDeform(prop.MeshDeform) {
		var key string
		defKey := ""
		if HasMeshDeform(prop.MeshDeform) {
			defKey = fmt.Sprintf(":d%.4f:%.4f:%.4f:%.4f", prop.MeshDeform[0], prop.MeshDeform[1], prop.MeshDeform[2], prop.MeshDeform[3])
		}
		switch prop.MeshKind {
		case WorldPrimBevel:
			key = fmt.Sprintf("bevel:%.4f:%.4f:%.4f:%.4f%s", prop.MeshSize.X, prop.MeshSize.Y, prop.MeshSize.Z, prop.MeshRadius, defKey)
		case WorldPrimLathe:
			key = fmt.Sprintf("lathe:%d:%v%s", prop.MeshSegments, prop.MeshProfile, defKey)
		case WorldPrimSweep:
			key = fmt.Sprintf("sweep:%d:%v%s", prop.MeshSegments, prop.MeshProfile, defKey)
		case WorldPrimSweepProfile:
			key = fmt.Sprintf("sweep_prof:%v:%v%s", prop.MeshProfile, prop.MeshHoles, defKey)
		case WorldPrimLoft:
			key = fmt.Sprintf("loft:%v:%v%s", prop.MeshProfile, prop.MeshHoles, defKey)
		case WorldPrimPatch:
			key = fmt.Sprintf("patch:%.4f:%.4f:%d:%v%s", prop.MeshSize.X, prop.MeshSize.Y, prop.MeshSegments, prop.MeshProfile, defKey)
		case WorldPrimSurface:
			key = fmt.Sprintf("surface:%v%s", prop.MeshHoles, defKey)
		case WorldPrimExtrude:
			key = fmt.Sprintf("extrude:%.4f:%d:%v:%v%s", prop.MeshSize.Z, prop.MeshUVMode, prop.MeshProfile, prop.MeshHoles, defKey)
		default:
			key = fmt.Sprintf("prim:%d:%.4f:%.4f:%.4f%s", prop.MeshKind, prop.MeshSize.X, prop.MeshSize.Y, prop.MeshSize.Z, defKey)
		}
		if c.dynPrims == nil {
			c.dynPrims = make(map[string]world3dPrimMesh)
		}
		if pm, ok := c.dynPrims[key]; ok {
			return pm, prop.Scale
		}
		var md MeshData3D
		switch prop.MeshKind {
		case WorldPrimBox:
			md = BuildBoxMeshData(prop.MeshSize.X, prop.MeshSize.Y, prop.MeshSize.Z)
		case WorldPrimSphere:
			md = scaleInterleavedToMeshData(BuildUnitSphereVerts(24, 16), prop.MeshSize.X, prop.MeshSize.Y, prop.MeshSize.Z)
		case WorldPrimCylinder:
			md = scaleInterleavedToMeshData(BuildUnitCylinderVerts(24), prop.MeshSize.X, prop.MeshSize.Y, prop.MeshSize.Z)
		case WorldPrimCapsule:
			md = scaleInterleavedToMeshData(BuildUnitCapsuleVerts(24, 8), prop.MeshSize.X, prop.MeshSize.Y*0.5, prop.MeshSize.Z)
		case WorldPrimTorus:
			md = scaleInterleavedToMeshData(BuildUnitTorusVerts(32, 16), prop.MeshSize.X, prop.MeshSize.Y, prop.MeshSize.Z)
		case WorldPrimBevel:
			md = BuildBevelMeshData(prop.MeshSize.X, prop.MeshSize.Y, prop.MeshSize.Z, prop.MeshRadius)
		case WorldPrimLathe:
			md = BuildLatheMeshData(prop.MeshProfile, prop.MeshSegments)
		case WorldPrimSweep:
			md = BuildSweepMeshData(prop.MeshProfile, prop.MeshSegments)
		case WorldPrimSweepProfile:
			md = BuildSweepProfileMeshData(prop.MeshProfile, prop.MeshHoles)
		case WorldPrimLoft:
			md = BuildLoftMeshData(prop.MeshHoles, prop.MeshProfile)
		case WorldPrimPatch:
			md = BuildPatchMeshData(prop.MeshSize.X, prop.MeshSize.Y, prop.MeshSegments, prop.MeshProfile)
		case WorldPrimSurface:
			md = BuildSurfaceMeshData(prop.MeshHoles)
		default:
			md = BuildExtrudeMeshDataWithUV(prop.MeshProfile, prop.MeshHoles, prop.MeshSize.Z, prop.MeshUVMode == 1)
		}
		md = ApplyMeshDeform(md, prop.MeshDeform)
		pm := c.uploadPrimVerts(InterleavedPNU(md))
		c.dynPrims[key] = pm
		return pm, prop.Scale
	}
	if prop.MeshKind == 0 || int(prop.MeshKind) >= len(c.prims) {
		return world3dPrimMesh{}, Vec3{}
	}
	sy := prop.MeshSize.Y * prop.Scale.Y
	if prop.MeshKind == WorldPrimCapsule {
		sy *= 0.5
	}
	return c.prims[prop.MeshKind], Vec3{X: prop.MeshSize.X * prop.Scale.X, Y: sy, Z: prop.MeshSize.Z * prop.Scale.Z}
}

func (c *world3dCore) bindTextureSlot(userTex map[uint32]uint32, handle uint32, unit int, texLoc, hasLoc uintptr) {
	p := c.p
	if handle > 0 {
		if tex, ok := userTex[handle]; ok && tex != 0 {
			glCall(p.glActiveTexture, glCoreTexture0+uintptr(unit))
			glCall(p.glBindTexture, glCoreTexture2D, uintptr(tex))
			glCall(p.glUniform1i, texLoc, uintptr(unit))
			glCall(p.glUniform1i, hasLoc, 1)
			return
		}
	}
	glCall(p.glUniform1i, hasLoc, 0)
}

func (c *world3dCore) resolveProg(shaderCode string) (uint32, world3dUniforms) {
	if shaderCode == "" || strings.HasPrefix(shaderCode, "__EASE_SHADER_ERROR__:") {
		return c.prog, c.u
	}
	if c.userProgs == nil {
		c.userProgs = make(map[string]world3dProgEntry)
	}
	if entry, ok := c.userProgs[shaderCode]; ok {
		return entry.prog, entry.u
	}
	fs := BuildWorld3DFragmentShader(shaderCode) + "\x00"
	prog := c.p.linkProgram(GLWorld3DVS, fs)
	if prog == 0 {
		c.userProgs[shaderCode] = world3dProgEntry{prog: c.prog, u: c.u}
		return c.prog, c.u
	}
	entry := world3dProgEntry{prog: prog, u: initWorld3DUniforms(c.p, prog)}
	c.userProgs[shaderCode] = entry
	return entry.prog, entry.u
}

type world3dFrameCtx struct {
	lightVP        [16]float32
	hasShadow      bool
	scaleX, scaleY float32
	elapsed        float32
}

func (c *world3dCore) bindFrameUniforms(w *World3D, u world3dUniforms, f world3dFrameCtx) {
	p := c.p
	if p.glUniformMatrix4fv != 0 {
		glCall(p.glUniformMatrix4fv, u.lightVP, 1, 0, uintptr(unsafe.Pointer(&f.lightVP[0])))
	}
	var shFlag uintptr
	if f.hasShadow {
		shFlag = 1
		glCall(p.glActiveTexture, glCoreTexture2)
		glCall(p.glBindTexture, glCoreTexture2D, uintptr(c.post.shadowTex))
		glCall(p.glUniform1i, u.shadowMap, 2)
		glCall(p.glActiveTexture, glCoreTexture0)
	}
	glCall(p.glUniform1i, u.hasShadow, shFlag)
	p.uniform3f(u.camPos, float32(w.Cam.Pos.X), float32(w.Cam.Pos.Y), float32(w.Cam.Pos.Z))
	p.uniform2f(u.yaw, float32(math.Cos(w.Cam.Yaw)), float32(math.Sin(w.Cam.Yaw)))
	p.uniform2f(u.pitch, float32(math.Cos(w.Cam.Pitch)), float32(math.Sin(w.Cam.Pitch)))
	p.uniform2f(u.roll, float32(math.Cos(w.Cam.Roll)), float32(math.Sin(w.Cam.Roll)))
	p.uniform2f(u.scale, f.scaleX, f.scaleY)
	p.uniform1f(u.near, 0.15)
	p.uniform1f(u.far, 1000.0)
	p.uniform3f(u.sunDir, float32(w.Sun.Dir.X), float32(w.Sun.Dir.Y), float32(w.Sun.Dir.Z))
	p.uniform3f(u.sunColor, float32(w.Sun.Color.R)/255, float32(w.Sun.Color.G)/255, float32(w.Sun.Color.B)/255)
	p.uniform1f(u.sunIntensity, float32(w.Sun.Intensity))
	p.uniform3f(u.skyColor, float32(w.Env.Sky.R)/255, float32(w.Env.Sky.G)/255, float32(w.Env.Sky.B)/255)
	p.uniform3f(u.horizonColor, float32(w.Env.Horizon.R)/255, float32(w.Env.Horizon.G)/255, float32(w.Env.Horizon.B)/255)
	p.uniform1f(u.ambient, float32(w.Env.Ambient))
	p.uniform1f(u.fog, float32(w.Env.Fog))
	p.uniform1f(u.exposure, float32(w.Env.Exposure))
	glCall(p.glUniform1i, u.tonemap, uintptr(w.Env.Tonemap))
	p.uniform1f(u.time, f.elapsed)

	lc := min(len(w.Lights), 16)
	glCall(p.glUniform1i, u.lightCount, uintptr(lc))
	if lc > 0 && p.glUniform4fv != 0 {
		var lPos [16 * 4]float32
		var lCol [16 * 3]float32
		for i := range lc {
			l := w.Lights[i]
			lPos[i*4], lPos[i*4+1], lPos[i*4+2], lPos[i*4+3] = float32(l.Pos.X), float32(l.Pos.Y), float32(l.Pos.Z), float32(l.Intensity)
			lCol[i*3], lCol[i*3+1], lCol[i*3+2] = float32(l.R), float32(l.G), float32(l.B)
		}
		glCall(p.glUniform4fv, u.lightPosI, uintptr(lc), uintptr(unsafe.Pointer(&lPos[0])))
		glCall(p.glUniform3fv, u.lightCol, uintptr(lc), uintptr(unsafe.Pointer(&lCol[0])))
	}
}

func (c *world3dCore) drawProp(prop Prop3D, userTex map[uint32]uint32, u world3dUniforms) (int, int) {
	pm, objScale := c.resolvePropMesh(prop)
	if pm.vao == 0 || pm.count <= 0 {
		return 0, 0
	}
	p := c.p
	p.uniform3f(u.objPos, float32(prop.Pos.X), float32(prop.Pos.Y), float32(prop.Pos.Z))
	p.uniform3f(u.objRot, float32(prop.Rot.X), float32(prop.Rot.Y), float32(prop.Rot.Z))
	p.uniform3f(u.objScale, float32(objScale.X), float32(objScale.Y), float32(objScale.Z))
	p.uniform3f(u.baseColor, float32(prop.Material.Color.R)/255, float32(prop.Material.Color.G)/255, float32(prop.Material.Color.B)/255)
	p.uniform3f(u.emissive, float32(prop.Material.Emissive.R)/255, float32(prop.Material.Emissive.G)/255, float32(prop.Material.Emissive.B)/255)
	p.uniform1f(u.glow, float32(prop.Material.Glow))
	p.uniform1f(u.roughness, float32(prop.Material.Roughness))
	p.uniform1f(u.metalness, float32(prop.Material.Metalness))
	p.uniform1f(u.opacity, float32(prop.Material.Opacity))
	glCall(p.glUniform1i, u.pattern, uintptr(prop.Material.Pattern))
	glCall(p.glUniform1i, u.additive, uintptr(prop.Material.Blend))
	var isT uintptr
	if prop.MeshKind == WorldPrimTorus {
		isT = 1
	}
	glCall(p.glUniform1i, u.isTorus, isT)
	ux, uy := float32(prop.Material.UVScale.X), float32(prop.Material.UVScale.Y)
	if ux == 0 && uy == 0 {
		ux, uy = 1, 1
	}
	p.uniform2f(u.uvScale, ux, uy)
	c.bindTextureSlot(userTex, prop.Material.Texture, 0, u.tex, u.hasTex)
	c.bindTextureSlot(userTex, prop.Material.RoughnessMap, 3, u.roughMap, u.hasRoughMap)
	c.bindTextureSlot(userTex, prop.Material.MetalnessMap, 4, u.metalMap, u.hasMetalMap)
	c.bindTextureSlot(userTex, prop.Material.NormalMap, 5, u.normalMap, u.hasNormalMap)
	c.bindTextureSlot(userTex, prop.Material.EmissiveMap, 6, u.emissiveMap, u.hasEmissiveMap)
	c.bindTextureSlot(userTex, prop.Material.DetailNormalMap, 7, u.detailNormal, u.hasDetailNormal)
	c.bindTextureSlot(userTex, prop.Material.DetailRoughnessMap, 8, u.detailRough, u.hasDetailRough)
	c.bindTextureSlot(userTex, prop.Material.HeightMap, 9, u.heightMap, u.hasHeight)
	glCall(p.glUniform1i, u.alphaMode, uintptr(prop.Material.AlphaMode))
	p.uniform1f(u.detailScale, float32(prop.Material.DetailScale))
	p.uniform1f(u.parallax, float32(prop.Material.ParallaxDepth))
	glCall(p.glActiveTexture, glCoreTexture0)
	glCall(p.glBindVertexArray, uintptr(pm.vao))
	glCall(p.glDrawArrays, glCoreTriangles, 0, uintptr(pm.count))
	return 1, int(pm.count)
}

func (c *world3dCore) renderWorld(w *World3D, width, height int, userTex map[uint32]uint32) (int, int) {
	if c == nil || c.p == nil || w == nil || c.prog == 0 || len(w.Props) == 0 {
		return 0, 0
	}
	if c.startTime.IsZero() {
		c.startTime = time.Now()
	}
	elapsed := float32(time.Since(c.startTime).Seconds())
	p := c.p
	fovDeg := w.Cam.FOVDeg
	if fovDeg <= 1 || fovDeg >= 179 {
		fovDeg = 70
	}
	tanHalf := math.Tan((fovDeg * math.Pi / 180.0) * 0.5)
	scaleY := float32(1.0 / tanHalf)
	scaleX := scaleY * (float32(height) / float32(max(1, width)))

	lightVP := BuildAutoFitLightVPMatrix(w.Sun.Dir, w.Cam.Pos, w.Props)
	hasShadow := c.renderShadowPass(w, &lightVP)
	useHDR := c.ensureHDRFBOs(width, height)
	if useHDR {
		glCall(p.glBindFramebuffer, glCoreFramebuffer, uintptr(c.post.hdrFBO))
		p.clearColor(
			float32(math.Pow(float64(w.Env.Horizon.R)/255.0, 2.2)),
			float32(math.Pow(float64(w.Env.Horizon.G)/255.0, 2.2)),
			float32(math.Pow(float64(w.Env.Horizon.B)/255.0, 2.2)),
			1.0,
		)
		glCall(p.glClear, glCoreDepthBufferBit)
	}

	glCall(p.glViewport, 0, 0, uintptr(width), uintptr(height))
	glCall(p.glEnable, glCoreDepthTest)
	glCall(p.glDepthFunc, glCoreLess)
	glCall(p.glDisable, glCoreCullFace)

	frameCtx := world3dFrameCtx{lightVP: lightVP, hasShadow: hasShadow, scaleX: scaleX, scaleY: scaleY, elapsed: elapsed}
	var activeProg uint32
	boundFrame := make(map[uint32]world3dUniforms)
	drawWithProg := func(prop Prop3D) (int, int) {
		if w.CullBackfaces && prop.Material.DoubleSided == 0 {
			glCall(p.glEnable, glCoreCullFace)
		} else {
			glCall(p.glDisable, glCoreCullFace)
		}
		prog, u := c.resolveProg(prop.Material.Shader)
		if prog != activeProg {
			glCall(p.glUseProgram, uintptr(prog))
			activeProg = prog
		}
		if _, ok := boundFrame[prog]; !ok {
			c.bindFrameUniforms(w, u, frameCtx)
			boundFrame[prog] = u
		}
		return c.drawProp(prop, userTex, u)
	}

	draws, verts := 0, 0
	// Pass 1: opaque props
	glCall(p.glDisable, glCoreBlend)
	for _, prop := range w.Props {
		if prop.Material.Blend == 0 && !prop.Material.Blended() {
			d, v := drawWithProg(prop)
			draws += d
			verts += v
		}
	}
	// Pass 2: alpha-blended props, in scene order
	glCall(p.glEnable, glCoreBlend)
	glCall(p.glBlendFunc, glCoreSrcAlpha, glCoreOneMinusSrcAlpha)
	if p.glDepthMask != 0 {
		glCall(p.glDepthMask, 0)
	}
	for _, prop := range w.Props {
		if prop.Material.Blended() && prop.Material.Opacity > 0.001 {
			d, v := drawWithProg(prop)
			draws += d
			verts += v
		}
	}
	// Pass 3: additive volumetric Fresnel props
	glCall(p.glBlendFunc, glCoreSrcAlpha, glCoreOne)
	for _, prop := range w.Props {
		if prop.Material.Blend != 0 && prop.Material.Opacity > 0.001 {
			d, v := drawWithProg(prop)
			draws += d
			verts += v
		}
	}
	if p.glDepthMask != 0 {
		glCall(p.glDepthMask, 1)
	}
	if useHDR {
		c.runBloomAndComposite(w, width, height)
	}
	glCall(p.glBindVertexArray, 0)
	return draws, verts
}

func (c *world3dCore) initPost() {
	p := c.p
	ps := &c.post
	ps.shadowProg = p.linkProgram(GLWorldShadowVS, GLWorldShadowFS)
	if ps.shadowProg != 0 {
		ps.shadowU.lightVP = p.uniformLoc(ps.shadowProg, "uLightVP")
		ps.shadowU.objPos = p.uniformLoc(ps.shadowProg, "uObjPos")
		ps.shadowU.objRot = p.uniformLoc(ps.shadowProg, "uObjRot")
		ps.shadowU.objScale = p.uniformLoc(ps.shadowProg, "uObjScale")
		ps.shadowU.isTorus = p.uniformLoc(ps.shadowProg, "uIsTorus")
	}
	ps.brightProg = p.linkProgram(GLFullscreenVS, GLBloomBrightFS)
	if ps.brightProg != 0 {
		ps.brightUTex = p.uniformLoc(ps.brightProg, "uTex")
	}
	ps.downProg = p.linkProgram(GLFullscreenVS, GLBloomDownFS)
	if ps.downProg != 0 {
		ps.downUTex = p.uniformLoc(ps.downProg, "uTex")
		ps.downUStep = p.uniformLoc(ps.downProg, "uStep")
	}
	ps.upProg = p.linkProgram(GLFullscreenVS, GLBloomUpFS)
	if ps.upProg != 0 {
		ps.upUTex = p.uniformLoc(ps.upProg, "uTex")
		ps.upUStep = p.uniformLoc(ps.upProg, "uStep")
	}
	ps.compProg = p.linkProgram(GLFullscreenVS, GLWorldCompositeFS)
	if ps.compProg != 0 {
		ps.compUScene = p.uniformLoc(ps.compProg, "uSceneTex")
		ps.compUBloom = p.uniformLoc(ps.compProg, "uBloomTex")
		ps.compUStrength = p.uniformLoc(ps.compProg, "uBloomStrength")
		ps.compUExp = p.uniformLoc(ps.compProg, "uExposure")
		ps.compUTone = p.uniformLoc(ps.compProg, "uTonemap")
	}
	glCall(p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&ps.fsVAO)))
	if p.glGenFramebuffers == 0 {
		return
	}
	glCall(p.glGenFramebuffers, 1, uintptr(unsafe.Pointer(&ps.shadowFBO)))
	glCall(p.glGenTextures, 1, uintptr(unsafe.Pointer(&ps.shadowTex)))
	glCall(p.glBindTexture, glCoreTexture2D, uintptr(ps.shadowTex))
	glCall(p.glTexImage2D, glCoreTexture2D, 0, glCoreDepthComponent24, ShadowMapSize, ShadowMapSize, 0, glCoreDepthComponent, glCoreFloat, 0)
	glCall(p.glTexParameteri, glCoreTexture2D, glCoreTextureMinFilter, glCoreNearest)
	glCall(p.glTexParameteri, glCoreTexture2D, glCoreTextureMagFilter, glCoreNearest)
	glCall(p.glTexParameteri, glCoreTexture2D, glCoreTextureWrapS, glCoreClampToEdge)
	glCall(p.glTexParameteri, glCoreTexture2D, glCoreTextureWrapT, glCoreClampToEdge)
	glCall(p.glBindFramebuffer, glCoreFramebuffer, uintptr(ps.shadowFBO))
	glCall(p.glFramebufferTexture2D, glCoreFramebuffer, glCoreDepthAttachment, glCoreTexture2D, uintptr(ps.shadowTex), 0)
	glCall(p.glDrawBuffer, glCoreDrawBufferNoneVal)
	glCall(p.glReadBuffer, glCoreDrawBufferNoneVal)
	glCall(p.glBindFramebuffer, glCoreFramebuffer, 0)
}

func (c *world3dCore) makeColorTex(w, h int) uint32 {
	p := c.p
	var tex uint32
	glCall(p.glGenTextures, 1, uintptr(unsafe.Pointer(&tex)))
	glCall(p.glBindTexture, glCoreTexture2D, uintptr(tex))
	glCall(p.glTexImage2D, glCoreTexture2D, 0, glCoreRGBA16F, uintptr(w), uintptr(h), 0, glCoreRGBA, glCoreFloat, 0)
	glCall(p.glTexParameteri, glCoreTexture2D, glCoreTextureMinFilter, glCoreLinear)
	glCall(p.glTexParameteri, glCoreTexture2D, glCoreTextureMagFilter, glCoreLinear)
	glCall(p.glTexParameteri, glCoreTexture2D, glCoreTextureWrapS, glCoreClampToEdge)
	glCall(p.glTexParameteri, glCoreTexture2D, glCoreTextureWrapT, glCoreClampToEdge)
	return tex
}

func (c *world3dCore) ensureHDRFBOs(width, height int) bool {
	p := c.p
	ps := &c.post
	if p.glGenFramebuffers == 0 || ps.compProg == 0 || ps.brightProg == 0 || ps.downProg == 0 || ps.upProg == 0 {
		return false
	}
	w, h := max(1, width), max(1, height)
	if ps.hdrFBO != 0 && ps.hdrW == w && ps.hdrH == h {
		return true
	}
	c.deleteHDRFBOs()

	glCall(p.glGenFramebuffers, 1, uintptr(unsafe.Pointer(&ps.hdrFBO)))
	ps.hdrTex = c.makeColorTex(w, h)
	glCall(p.glGenRenderbuffers, 1, uintptr(unsafe.Pointer(&ps.hdrDepthRBO)))
	glCall(p.glBindRenderbuffer, glCoreRenderbuffer, uintptr(ps.hdrDepthRBO))
	glCall(p.glRenderbufferStorage, glCoreRenderbuffer, glCoreDepthComponent24, uintptr(w), uintptr(h))
	glCall(p.glBindFramebuffer, glCoreFramebuffer, uintptr(ps.hdrFBO))
	glCall(p.glFramebufferTexture2D, glCoreFramebuffer, glCoreColorAttachment0, glCoreTexture2D, uintptr(ps.hdrTex), 0)
	glCall(p.glFramebufferRenderbuffer, glCoreFramebuffer, glCoreDepthAttachment, glCoreRenderbuffer, uintptr(ps.hdrDepthRBO))
	if glCall(p.glCheckFramebufferStatus, glCoreFramebuffer) != glCoreFramebufferOK {
		c.deleteHDRFBOs()
		glCall(p.glBindFramebuffer, glCoreFramebuffer, 0)
		return false
	}
	lw, lh := w, h
	for i := range glCoreBloomLevels {
		lw = max(1, lw/2)
		lh = max(1, lh/2)
		ps.bloomW[i], ps.bloomH[i] = lw, lh
		glCall(p.glGenFramebuffers, 1, uintptr(unsafe.Pointer(&ps.bloomFBO[i])))
		ps.bloomTex[i] = c.makeColorTex(lw, lh)
		glCall(p.glBindFramebuffer, glCoreFramebuffer, uintptr(ps.bloomFBO[i]))
		glCall(p.glFramebufferTexture2D, glCoreFramebuffer, glCoreColorAttachment0, glCoreTexture2D, uintptr(ps.bloomTex[i]), 0)
	}
	ps.hdrW, ps.hdrH = w, h
	glCall(p.glBindFramebuffer, glCoreFramebuffer, 0)
	return true
}

func (c *world3dCore) deleteHDRFBOs() {
	p := c.p
	ps := &c.post
	if ps.hdrTex != 0 {
		glCall(p.glDeleteTextures, 1, uintptr(unsafe.Pointer(&ps.hdrTex)))
		ps.hdrTex = 0
	}
	if ps.hdrDepthRBO != 0 {
		glCall(p.glDeleteRenderbuffers, 1, uintptr(unsafe.Pointer(&ps.hdrDepthRBO)))
		ps.hdrDepthRBO = 0
	}
	if ps.hdrFBO != 0 {
		glCall(p.glDeleteFramebuffers, 1, uintptr(unsafe.Pointer(&ps.hdrFBO)))
		ps.hdrFBO = 0
	}
	for i := range glCoreBloomLevels {
		if ps.bloomTex[i] != 0 {
			glCall(p.glDeleteTextures, 1, uintptr(unsafe.Pointer(&ps.bloomTex[i])))
			ps.bloomTex[i] = 0
		}
		if ps.bloomFBO[i] != 0 {
			glCall(p.glDeleteFramebuffers, 1, uintptr(unsafe.Pointer(&ps.bloomFBO[i])))
			ps.bloomFBO[i] = 0
		}
	}
	ps.hdrW, ps.hdrH = 0, 0
}

func (c *world3dCore) renderShadowPass(w *World3D, lightVP *[16]float32) bool {
	p := c.p
	ps := &c.post
	if w.Sun.Shadows == 0 || w.Sun.Intensity <= 0 || ps.shadowFBO == 0 || ps.shadowProg == 0 {
		return false
	}
	glCall(p.glBindFramebuffer, glCoreFramebuffer, uintptr(ps.shadowFBO))
	glCall(p.glViewport, 0, 0, ShadowMapSize, ShadowMapSize)
	glCall(p.glEnable, glCoreDepthTest)
	glCall(p.glDepthFunc, glCoreLess)
	glCall(p.glDisable, glCoreBlend)
	glCall(p.glDisable, glCoreCullFace)
	glCall(p.glClear, glCoreDepthBufferBit)
	glCall(p.glUseProgram, uintptr(ps.shadowProg))
	glCall(p.glUniformMatrix4fv, ps.shadowU.lightVP, 1, 0, uintptr(unsafe.Pointer(&lightVP[0])))

	for _, prop := range w.Props {
		if prop.Material.Blend != 0 || prop.Material.Blended() {
			continue
		}
		pm, objScale := c.resolvePropMesh(prop)
		if pm.vao == 0 || pm.count <= 0 {
			continue
		}
		p.uniform3f(ps.shadowU.objPos, float32(prop.Pos.X), float32(prop.Pos.Y), float32(prop.Pos.Z))
		p.uniform3f(ps.shadowU.objRot, float32(prop.Rot.X), float32(prop.Rot.Y), float32(prop.Rot.Z))
		p.uniform3f(ps.shadowU.objScale, float32(objScale.X), float32(objScale.Y), float32(objScale.Z))
		var isT uintptr
		if prop.MeshKind == WorldPrimTorus {
			isT = 1
		}
		glCall(p.glUniform1i, ps.shadowU.isTorus, isT)
		glCall(p.glBindVertexArray, uintptr(pm.vao))
		glCall(p.glDrawArrays, glCoreTriangles, 0, uintptr(pm.count))
	}
	glCall(p.glBindFramebuffer, glCoreFramebuffer, 0)
	return true
}

func (c *world3dCore) runBloomAndComposite(w *World3D, width, height int) {
	p := c.p
	ps := &c.post
	glCall(p.glDisable, glCoreDepthTest)
	glCall(p.glDisable, glCoreBlend)
	glCall(p.glBindVertexArray, uintptr(ps.fsVAO))

	bloomAmt := float32(w.Env.Bloom)
	if bloomAmt > 0 {
		glCall(p.glViewport, 0, 0, uintptr(ps.bloomW[0]), uintptr(ps.bloomH[0]))
		glCall(p.glBindFramebuffer, glCoreFramebuffer, uintptr(ps.bloomFBO[0]))
		glCall(p.glUseProgram, uintptr(ps.brightProg))
		glCall(p.glActiveTexture, glCoreTexture0)
		glCall(p.glBindTexture, glCoreTexture2D, uintptr(ps.hdrTex))
		glCall(p.glUniform1i, ps.brightUTex, 0)
		glCall(p.glDrawArrays, glCoreTriangles, 0, 3)

		glCall(p.glUseProgram, uintptr(ps.downProg))
		glCall(p.glUniform1i, ps.downUTex, 0)
		for i := 1; i < glCoreBloomLevels; i++ {
			glCall(p.glViewport, 0, 0, uintptr(ps.bloomW[i]), uintptr(ps.bloomH[i]))
			glCall(p.glBindFramebuffer, glCoreFramebuffer, uintptr(ps.bloomFBO[i]))
			glCall(p.glBindTexture, glCoreTexture2D, uintptr(ps.bloomTex[i-1]))
			p.uniform2f(ps.downUStep, 0.5/float32(max(1, ps.bloomW[i-1])), 0.5/float32(max(1, ps.bloomH[i-1])))
			glCall(p.glDrawArrays, glCoreTriangles, 0, 3)
		}

		glCall(p.glEnable, glCoreBlend)
		glCall(p.glBlendFunc, glCoreOne, glCoreOne)
		glCall(p.glUseProgram, uintptr(ps.upProg))
		glCall(p.glUniform1i, ps.upUTex, 0)
		for i := glCoreBloomLevels - 2; i >= 0; i-- {
			glCall(p.glViewport, 0, 0, uintptr(ps.bloomW[i]), uintptr(ps.bloomH[i]))
			glCall(p.glBindFramebuffer, glCoreFramebuffer, uintptr(ps.bloomFBO[i]))
			glCall(p.glBindTexture, glCoreTexture2D, uintptr(ps.bloomTex[i+1]))
			p.uniform2f(ps.upUStep, 1.0/float32(max(1, ps.bloomW[i+1])), 1.0/float32(max(1, ps.bloomH[i+1])))
			glCall(p.glDrawArrays, glCoreTriangles, 0, 3)
		}
		glCall(p.glDisable, glCoreBlend)
	}

	glCall(p.glBindFramebuffer, glCoreFramebuffer, 0)
	glCall(p.glViewport, 0, 0, uintptr(width), uintptr(height))
	glCall(p.glUseProgram, uintptr(ps.compProg))
	glCall(p.glActiveTexture, glCoreTexture0)
	glCall(p.glBindTexture, glCoreTexture2D, uintptr(ps.hdrTex))
	glCall(p.glUniform1i, ps.compUScene, 0)
	glCall(p.glActiveTexture, glCoreTexture1)
	glCall(p.glBindTexture, glCoreTexture2D, uintptr(ps.bloomTex[0]))
	glCall(p.glUniform1i, ps.compUBloom, 1)
	p.uniform1f(ps.compUStrength, max(bloomAmt, 0))
	p.uniform1f(ps.compUExp, float32(w.Env.Exposure))
	glCall(p.glUniform1i, ps.compUTone, uintptr(w.Env.Tonemap))
	glCall(p.glDrawArrays, glCoreTriangles, 0, 3)
	glCall(p.glActiveTexture, glCoreTexture0)
	glCall(p.glBindVertexArray, 0)
}

func (c *world3dCore) close() {
	if c == nil || c.p == nil {
		return
	}
	p := c.p
	c.deleteHDRFBOs()
	ps := &c.post
	if ps.shadowTex != 0 {
		glCall(p.glDeleteTextures, 1, uintptr(unsafe.Pointer(&ps.shadowTex)))
		ps.shadowTex = 0
	}
	if ps.shadowFBO != 0 {
		glCall(p.glDeleteFramebuffers, 1, uintptr(unsafe.Pointer(&ps.shadowFBO)))
		ps.shadowFBO = 0
	}
	if ps.fsVAO != 0 {
		glCall(p.glDeleteVertexArrays, 1, uintptr(unsafe.Pointer(&ps.fsVAO)))
		ps.fsVAO = 0
	}
	for _, prog := range []*uint32{&ps.shadowProg, &ps.brightProg, &ps.downProg, &ps.upProg, &ps.compProg, &c.prog} {
		if *prog != 0 {
			glCall(p.glDeleteProgram, uintptr(*prog))
			*prog = 0
		}
	}
	for i := range c.prims {
		if c.prims[i].vbo != 0 {
			glCall(p.glDeleteBuffers, 1, uintptr(unsafe.Pointer(&c.prims[i].vbo)))
		}
		if c.prims[i].vao != 0 {
			glCall(p.glDeleteVertexArrays, 1, uintptr(unsafe.Pointer(&c.prims[i].vao)))
		}
		c.prims[i] = world3dPrimMesh{}
	}
	for k, pm := range c.dynPrims {
		if pm.vbo != 0 {
			glCall(p.glDeleteBuffers, 1, uintptr(unsafe.Pointer(&pm.vbo)))
		}
		if pm.vao != 0 {
			glCall(p.glDeleteVertexArrays, 1, uintptr(unsafe.Pointer(&pm.vao)))
		}
		delete(c.dynPrims, k)
	}
}

// SharedWorld3D exposes the platform-neutral OpenGL 3.3 Core 3D renderer
// to external hosts (such as cmd/ease-wasm-host) without duplicating shaders,
// mesh caches, shadow mapping, HDR/bloom, or PBR uniform logic.
type SharedWorld3D struct {
	core glCoreProcs
	w3d  world3dCore
}

// NewSharedWorld3D initializes a SharedWorld3D using the caller's OpenGL proc loader.
func NewSharedWorld3D(loadProc func(name string) uintptr) *SharedWorld3D {
	core, ok := loadGLCoreProcs(loadProc)
	if !ok {
		return nil
	}
	s := &SharedWorld3D{core: core}
	s.w3d.init(&s.core)
	return s
}

// Render draws w using the shared OpenGL 3.3 Core 3D pipeline.
func (s *SharedWorld3D) Render(w *World3D, width, height int, userTex map[uint32]uint32) {
	if s == nil {
		return
	}
	s.w3d.renderWorld(w, width, height, userTex)
}

// UploadTexture uploads an RGBA8 procedural texture using the shared gl_core helper.
func (s *SharedWorld3D) UploadTexture(tex *uint32, rgba []byte, width, height int) {
	if s == nil {
		return
	}
	s.core.uploadTextureRGBA(tex, rgba, width, height)
}

// Close releases all OpenGL resources owned by this SharedWorld3D.
func (s *SharedWorld3D) Close() {
	if s == nil {
		return
	}
	s.w3d.close()
}
