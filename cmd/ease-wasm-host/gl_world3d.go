//go:build windows

package main

import (
	"math"
	"syscall"
	"unsafe"
)

const (
	glStaticDraw = 0x88E4
	wUObjPos     = iota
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

const (
	hostWorld3DVS = "#version 330 core\nlayout(location=0)in vec3 aP;layout(location=1)in vec3 aN;layout(location=2)in vec2 aU;" +
		"uniform vec3 uObjPos,uObjRot,uObjScale,uCamPos;uniform vec2 uYaw,uPitch,uRoll,uScale;uniform float uNear,uFar;" +
		"out vec3 vW,vN;out vec2 vU;out float vZ;" +
		"vec3 re(vec3 p,vec3 r){float cx=cos(r.x),sx=sin(r.x),cy=cos(r.y),sy=sin(r.y),cz=cos(r.z),sz=sin(r.z);" +
		"vec3 a=vec3(p.x*cz-p.y*sz,p.x*sz+p.y*cz,p.z);vec3 b=vec3(a.x,a.y*cx-a.z*sx,a.y*sx+a.z*cx);" +
		"return vec3(b.x*cy+b.z*sy,b.y,-b.x*sy+b.z*cy);}" +
		"void main(){vec3 wp=re(aP*uObjScale,uObjRot)+uObjPos;vec3 wn=normalize(re(aN/max(abs(uObjScale),vec3(1e-4)),uObjRot));" +
		"vec3 d=wp-uCamPos;float x1=d.x*uYaw.x-d.z*uYaw.y,z1=d.x*uYaw.y+d.z*uYaw.x,y2=d.y*uPitch.x-z1*uPitch.y,z2=d.y*uPitch.y+z1*uPitch.x;" +
		"vW=wp;vN=wn;vU=aU;vZ=z2;gl_Position=vec4((x1*uRoll.x-y2*uRoll.y)*uScale.x,(x1*uRoll.y+y2*uRoll.x)*uScale.y,((uFar+uNear)*z2-2*uFar*uNear)/(uFar-uNear),z2);}"

	hostWorld3DFS = "#version 330 core\nin vec3 vW,vN;in vec2 vU;in float vZ;" +
		"uniform vec3 uCamPos,uBaseColor,uEmissive,uSunDir,uSunColor,uSkyColor,uHorizonColor;" +
		"uniform float uGlow,uRoughness,uMetalness,uOpacity,uSunIntensity,uAmbient,uFog,uExposure;" +
		"uniform int uPattern,uTonemap,uLightCount;uniform vec4 uLightPosI[16];uniform vec3 uLightCol[16];out vec4 frag;" +
		"float h2(vec2 p){p=fract(p*vec2(123.34,456.21));p+=dot(p,p+45.32);return fract(p.x*p.y);}" +
		"void main(){vec3 a=uBaseColor,em=uEmissive*uGlow;" +
		"if(uPattern==1){vec2 g=abs(fract(vW.xz*.5-.5)-.5)/max(fwidth(vW.xz*.5),vec2(1e-3));float l=1-min(min(g.x,g.y),1);a=mix(a*.55,a*1.45+vec3(.08,.28,.36),l);em+=l*(uEmissive*max(uGlow,.6)+vec3(.02,.16,.24));}" +
		"else if(uPattern==2)a*=mix(.62,1.18,mod(floor(vW.x*1.5)+floor(vW.z*1.5),2));" +
		"else if(uPattern==3)a*=mix(.82,1.18,h2(floor(vU*24+vW.xz*2)));" +
		"vec3 N=normalize(vN),V=normalize(uCamPos-vW);float r=clamp(uRoughness,.05,1),m=clamp(uMetalness,0,1),sh=mix(128,4,r*r);" +
		"vec3 F0=mix(vec3(.04),a,m),da=a*(1-m),lit=da*mix(uHorizonColor,uSkyColor,.5*N.y+.5)*uAmbient*2;" +
		"vec3 L=normalize(-uSunDir),H=normalize(L+V);lit+=(da*max(dot(N,L),0)+F0*pow(max(dot(N,H),0),sh)*(.25+.75*(1-r)))*uSunColor*uSunIntensity;" +
		"for(int i=0;i<16;i++){if(i>=uLightCount)break;vec3 ld=uLightPosI[i].xyz-vW;float d2=dot(ld,ld);vec3 pl=ld*inversesqrt(max(d2,1e-4));" +
		"lit+=(da*max(dot(N,pl),0)+F0*pow(max(dot(N,normalize(pl+V)),0),sh)*(.2+.8*(1-r)))*uLightCol[i]*(uLightPosI[i].w/(1+d2*.14));}" +
		"vec3 c=mix(lit+em,uHorizonColor,clamp(1-exp(-max(vZ,0)*max(uFog,0)),0,1))*max(uExposure,.05);" +
		"c=(uTonemap==1)?clamp((c*(2.51*c+.03))/(c*(2.43*c+.59)+.14),0,1):clamp(c,0,1);frag=vec4(c,clamp(uOpacity,0,1));}"
)

var hostWorldUniformNames = [wUCount]string{
	"uObjPos", "uObjRot", "uObjScale", "uCamPos", "uYaw", "uPitch", "uRoll", "uScale", "uNear", "uFar",
	"uBaseColor", "uEmissive", "uGlow", "uRoughness", "uMetalness", "uOpacity", "uPattern",
	"uSunDir", "uSunColor", "uSunIntensity", "uSkyColor", "uHorizonColor", "uAmbient", "uFog",
	"uExposure", "uTonemap", "uLightCount", "uLightPosI[0]", "uLightCol[0]",
}

type hostWorldUniforms [wUCount]uintptr

type hostPrimMesh struct {
	vao   uint32
	vbo   uint32
	count int32
}

func hostPNU(dst []float32, px, py, pz, nx, ny, nz, u, v float32) []float32 {
	return append(dst, px, py, pz, nx, ny, nz, u, v)
}

func hostBuildUnitBox() []float32 {
	faces := [6][5][3]float32{
		{{-0.5, -0.5, 0.5}, {0.5, -0.5, 0.5}, {0.5, 0.5, 0.5}, {-0.5, 0.5, 0.5}, {0, 0, 1}},
		{{0.5, -0.5, -0.5}, {-0.5, -0.5, -0.5}, {-0.5, 0.5, -0.5}, {0.5, 0.5, -0.5}, {0, 0, -1}},
		{{0.5, -0.5, 0.5}, {0.5, -0.5, -0.5}, {0.5, 0.5, -0.5}, {0.5, 0.5, 0.5}, {1, 0, 0}},
		{{-0.5, -0.5, -0.5}, {-0.5, -0.5, 0.5}, {-0.5, 0.5, 0.5}, {-0.5, 0.5, -0.5}, {-1, 0, 0}},
		{{-0.5, 0.5, 0.5}, {0.5, 0.5, 0.5}, {0.5, 0.5, -0.5}, {-0.5, 0.5, -0.5}, {0, 1, 0}},
		{{-0.5, -0.5, -0.5}, {0.5, -0.5, -0.5}, {0.5, -0.5, 0.5}, {-0.5, -0.5, 0.5}, {0, -1, 0}},
	}
	uvs := [6][2]float32{{0, 0}, {1, 0}, {1, 1}, {0, 0}, {1, 1}, {0, 1}}
	idx := [6]int{0, 1, 2, 0, 2, 3}
	var v []float32
	for _, f := range faces {
		n := f[4]
		for k, j := range idx {
			p := f[j]
			v = hostPNU(v, p[0], p[1], p[2], n[0], n[1], n[2], uvs[k][0], uvs[k][1])
		}
	}
	return v
}

func hostBuildRing(dst []float32, segs int, y0, sr0, y1, sr1, ny0, ny1, offY float32, flatSide bool) []float32 {
	for s := range segs {
		u0, u1 := float64(s)/float64(segs), float64(s+1)/float64(segs)
		c0, s0 := float32(math.Cos(u0*2*math.Pi)), float32(math.Sin(u0*2*math.Pi))
		c1, s1 := float32(math.Cos(u1*2*math.Pi)), float32(math.Sin(u1*2*math.Pi))
		n0x, n0y, n0z := sr0*c0, ny0, sr0*s0
		n1x, n1y, n1z := sr1*c1, ny1, sr1*s1
		if flatSide {
			n0x, n0y, n0z = c0, 0, s0
			n1x, n1y, n1z = c1, 0, s1
		}
		py0, py1 := offY+y0, offY+y1
		dst = hostPNU(dst, sr0*c0, py0, sr0*s0, n0x, n0y, n0z, float32(u0), 0)
		dst = hostPNU(dst, sr1*c1, py1, sr1*s1, n1x, n1y, n1z, float32(u1), 1)
		dst = hostPNU(dst, sr0*c1, py0, sr0*s1, sr0*c1, n0y, sr0*s1, float32(u1), 0)
		dst = hostPNU(dst, sr0*c0, py0, sr0*s0, n0x, n0y, n0z, float32(u0), 0)
		dst = hostPNU(dst, sr1*c0, py1, sr1*s0, sr1*c0, n1y, sr1*s0, float32(u0), 1)
		dst = hostPNU(dst, sr1*c1, py1, sr1*s1, n1x, n1y, n1z, float32(u1), 1)
	}
	return dst
}

func hostBuildUnitSphere(segs, rings int) []float32 {
	var v []float32
	for r := range rings {
		p0, p1 := float64(r)/float64(rings)*math.Pi, float64(r+1)/float64(rings)*math.Pi
		y0, sr0 := float32(math.Cos(p0)), float32(math.Sin(p0))
		y1, sr1 := float32(math.Cos(p1)), float32(math.Sin(p1))
		v = hostBuildRing(v, segs, y0, sr0, y1, sr1, y0, y1, 0, false)
	}
	return v
}

func hostBuildUnitCylinder(segs int) []float32 {
	v := hostBuildRing(nil, segs, -0.5, 1, 0.5, 1, 0, 0, 0, true)
	for _, sign := range []float32{1, -1} {
		v = hostBuildRing(v, segs, 0, 1, 0, 0, sign, sign, sign*0.5, false)
	}
	return v
}

func hostBuildUnitCapsule(segs, hemiRings int) []float32 {
	v := hostBuildRing(nil, segs, -0.5, 1, 0.5, 1, 0, 0, 0, true)
	for _, sign := range []float32{1, -1} {
		for r := range hemiRings {
			p0, p1 := float64(r)/float64(hemiRings)*math.Pi*0.5, float64(r+1)/float64(hemiRings)*math.Pi*0.5
			y0, sr0 := sign*float32(math.Sin(p0)), float32(math.Cos(p0))
			y1, sr1 := sign*float32(math.Sin(p1)), float32(math.Cos(p1))
			v = hostBuildRing(v, segs, y0, sr0, y1, sr1, y0, y1, sign*0.5, false)
		}
	}
	return v
}

func (g *glRenderer) initWorld3DPipeline() {
	g.worldProg = g.p.linkProgram(hostWorld3DVS, hostWorld3DFS)
	if g.worldProg == 0 {
		return
	}
	for i, name := range hostWorldUniformNames {
		g.worldU[i] = g.p.uniformLoc(g.worldProg, name)
	}
	prims := [4][]float32{hostBuildUnitBox(), hostBuildUnitSphere(20, 12), hostBuildUnitCylinder(20), hostBuildUnitCapsule(20, 6)}
	for i, verts := range prims {
		var pm hostPrimMesh
		pm.count = int32(len(verts) / 8)
		_, _, _ = syscall.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&pm.vao)))
		_, _, _ = syscall.SyscallN(g.p.glGenBuffers, 1, uintptr(unsafe.Pointer(&pm.vbo)))
		_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(pm.vao))
		_, _, _ = syscall.SyscallN(g.p.glBindBuffer, glArrayBuffer, uintptr(pm.vbo))
		_, _, _ = syscall.SyscallN(g.p.glBufferData, glArrayBuffer, uintptr(len(verts)*4), uintptr(unsafe.Pointer(&verts[0])), glStaticDraw)
		for a := range uint32(3) {
			n := uintptr(3)
			if a == 2 {
				n = 2
			}
			_, _, _ = syscall.SyscallN(g.p.glEnableVertexAttrib, uintptr(a))
			_, _, _ = syscall.SyscallN(g.p.glVertexAttribPointer, uintptr(a), n, glFloat, 0, 32, uintptr(a*12))
		}
		g.worldPrims[i+1] = pm
	}
}

func readF32(buf []byte, off int) float32 { return float32(readF32LE(buf, off)) }

func (g *glRenderer) u3c(idx int, col rgba) {
	g.p.uniform3f(g.worldU[idx], float32(col.R)/255, float32(col.G)/255, float32(col.B)/255)
}

func (g *glRenderer) drawWorldPropBuf(buf []byte, off int, readStr func(ptr, length uint32) string) {
	kind := buf[off]
	if kind == 0 || int(kind) >= len(g.worldPrims) || g.worldPrims[kind].count <= 0 {
		return
	}
	pm := g.worldPrims[kind]
	sy := readF32(buf, off+8) * readF32(buf, off+44)
	if kind == 4 {
		sy *= 0.5
	}
	g.p.uniform3f(g.worldU[wUObjPos], readF32(buf, off+16), readF32(buf, off+20), readF32(buf, off+24))
	g.p.uniform3f(g.worldU[wUObjRot], readF32(buf, off+28), readF32(buf, off+32), readF32(buf, off+36))
	g.p.uniform3f(g.worldU[wUObjScale], readF32(buf, off+4)*readF32(buf, off+40), sy, readF32(buf, off+12)*readF32(buf, off+48))
	g.u3c(wUBaseColor, resolveColor(readStr(readU32LE(buf, off+52), readU32LE(buf, off+56))))
	g.u3c(wUEmissive, resolveColor(readStr(readU32LE(buf, off+60), readU32LE(buf, off+64))))
	g.p.uniform1f(g.worldU[wURoughness], readF32(buf, off+68))
	g.p.uniform1f(g.worldU[wUMetalness], readF32(buf, off+72))
	g.p.uniform1f(g.worldU[wUGlow], readF32(buf, off+76))
	g.p.uniform1f(g.worldU[wUOpacity], readF32(buf, off+80))
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU[wUPattern], uintptr(buf[off+84]))
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, uintptr(pm.vao))
	_, _, _ = syscall.SyscallN(g.p.glDrawArrays, glTriangles, 0, uintptr(pm.count))
}

func (g *glRenderer) RenderWorld(buf []byte, readStr func(ptr, length uint32) string) {
	if g.worldProg == 0 || len(buf) < 100 {
		return
	}
	propCount, lightCount := int(readU32LE(buf, 92)), int(readU32LE(buf, 96))
	if len(buf) < 100+propCount*92+lightCount*24 || propCount == 0 {
		return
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
	g.u3c(wUHorizonColor, resolveColor(readStr(readU32LE(buf, 64), readU32LE(buf, 68))))
	g.p.uniform1f(g.worldU[wUAmbient], readF32(buf, 72))
	g.p.uniform1f(g.worldU[wUFog], readF32(buf, 76))
	g.p.uniform1f(g.worldU[wUExposure], readF32(buf, 84))
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU[wUTonemap], uintptr(buf[88]))

	lc := min(lightCount, 16)
	_, _, _ = syscall.SyscallN(g.p.glUniform1i, g.worldU[wULightCount], uintptr(lc))
	if lc > 0 && g.p.glUniform4fv != 0 {
		var lPos [16 * 4]float32
		var lCol [16 * 3]float32
		loff := 100 + propCount*92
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
	for i := range propCount {
		if poff := 100 + i*92; readF32(buf, poff+80) >= 0.999 {
			g.drawWorldPropBuf(buf, poff, readStr)
		}
	}
	_, _, _ = syscall.SyscallN(g.p.glEnable, glBlend)
	_, _, _ = syscall.SyscallN(g.p.glBlendFunc, glSrcAlpha, glOneMinusSrcAlpha)
	if g.p.glDepthMask != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDepthMask, 0)
	}
	for i := range propCount {
		if poff := 100 + i*92; readF32(buf, poff+80) < 0.999 && readF32(buf, poff+80) > 0.001 {
			g.drawWorldPropBuf(buf, poff, readStr)
		}
	}
	if g.p.glDepthMask != 0 {
		_, _, _ = syscall.SyscallN(g.p.glDepthMask, 1)
	}
	_, _, _ = syscall.SyscallN(g.p.glBindVertexArray, 0)
}
