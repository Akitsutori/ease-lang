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
	shadowMapSize      = 2048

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

const (
	hostShadowVS = "#version 330 core\nlayout(location=0)in vec3 aP;layout(location=1)in vec3 aN;uniform mat4 uLightVP;uniform vec3 uObjPos,uObjRot,uObjScale;uniform int uIsTorus;" +
		"vec3 re(vec3 p,vec3 r){float cx=cos(r.x),sx=sin(r.x),cy=cos(r.y),sy=sin(r.y),cz=cos(r.z),sz=sin(r.z);" +
		"vec3 a=vec3(p.x*cz-p.y*sz,p.x*sz+p.y*cz,p.z);vec3 b=vec3(a.x,a.y*cx-a.z*sx,a.y*sx+a.z*cx);" +
		"return vec3(b.x*cy+b.z*sy,b.y,-b.x*sy+b.z*cy);}" +
		"void main(){vec3 sp=uIsTorus!=0?aP*uObjScale.x+aN*uObjScale.y:aP*uObjScale;gl_Position=uLightVP*vec4(re(sp,uObjRot)+uObjPos,1);}"
	hostShadowFS = "#version 330 core\nvoid main(){}"
	hostFullVS   = "#version 330 core\nout vec2 vU;void main(){vec2 p=vec2(gl_VertexID==1?3:-1,gl_VertexID==2?3:-1);vU=p*.5+.5;gl_Position=vec4(p,0,1);}"
	hostBrightFS = "#version 330 core\nin vec2 vU;uniform sampler2D uT;out vec4 f;void main(){vec3 c=texture(uT,vU).rgb;float l=max(c.r,max(c.g,c.b));f=vec4(l>1e-4?c*(max(l-.85,0)/l):vec3(0),1);}"
	hostDownFS   = "#version 330 core\nin vec2 vU;uniform sampler2D uT;uniform vec2 uS;out vec4 f;void main(){vec3 c=texture(uT,vU).rgb*.25;" +
		"c+=(texture(uT,vU+vec2(-uS.x,-uS.y)).rgb+texture(uT,vU+vec2(uS.x,-uS.y)).rgb+texture(uT,vU+vec2(-uS.x,uS.y)).rgb+texture(uT,vU+vec2(uS.x,uS.y)).rgb)*.1875;f=vec4(c,1);}"
	hostUpFS = "#version 330 core\nin vec2 vU;uniform sampler2D uT;uniform vec2 uS;out vec4 f;void main(){vec3 c=texture(uT,vU).rgb*4;" +
		"c+=(texture(uT,vU+vec2(-uS.x,0)).rgb+texture(uT,vU+vec2(uS.x,0)).rgb+texture(uT,vU+vec2(0,-uS.y)).rgb+texture(uT,vU+vec2(0,uS.y)).rgb)*2;" +
		"c+=texture(uT,vU+vec2(-uS.x,-uS.y)).rgb+texture(uT,vU+vec2(uS.x,-uS.y)).rgb+texture(uT,vU+vec2(-uS.x,uS.y)).rgb+texture(uT,vU+vec2(uS.x,uS.y)).rgb;f=vec4(c/16,1);}"
	hostCompFS = "#version 330 core\nin vec2 vU;uniform sampler2D uSc,uBl;uniform float uBs,uEx;uniform int uTm;out vec4 f;" +
		"void main(){vec3 c=texture(uSc,vU).rgb+texture(uBl,vU).rgb*max(uBs,0);c*=max(uEx,.05);" +
		"f=vec4(uTm==1?clamp((c*(2.51*c+.03))/(c*(2.43*c+.59)+.14),0,1):clamp(c,0,1),1);}"

	hostWorld3DVS = "#version 330 core\nlayout(location=0)in vec3 aP;layout(location=1)in vec3 aN;layout(location=2)in vec2 aU;" +
		"uniform mat4 uLightVP;uniform vec3 uObjPos,uObjRot,uObjScale,uCamPos;uniform int uIsTorus;uniform vec2 uYaw,uPitch,uRoll,uScale;uniform float uNear,uFar;" +
		"out vec3 vW,vN;out vec2 vU;out float vZ;out vec4 vL;" +
		"vec3 re(vec3 p,vec3 r){float cx=cos(r.x),sx=sin(r.x),cy=cos(r.y),sy=sin(r.y),cz=cos(r.z),sz=sin(r.z);" +
		"vec3 a=vec3(p.x*cz-p.y*sz,p.x*sz+p.y*cz,p.z);vec3 b=vec3(a.x,a.y*cx-a.z*sx,a.y*sx+a.z*cx);" +
		"return vec3(b.x*cy+b.z*sy,b.y,-b.x*sy+b.z*cy);}" +
		"void main(){vec3 sp=uIsTorus!=0?aP*uObjScale.x+aN*uObjScale.y:aP*uObjScale;vec3 wp=re(sp,uObjRot)+uObjPos;" +
		"vec3 wn=uIsTorus!=0?normalize(re(aN,uObjRot)):normalize(re(aN/max(abs(uObjScale),vec3(1e-4)),uObjRot));" +
		"vec3 d=wp-uCamPos;float x1=d.x*uYaw.x-d.z*uYaw.y,z1=d.x*uYaw.y+d.z*uYaw.x,y2=d.y*uPitch.x+z1*uPitch.y,z2=-d.y*uPitch.y+z1*uPitch.x,depth=-z2;" +
		"vW=wp;vN=wn;vU=aU;vZ=depth;vL=uLightVP*vec4(wp,1);gl_Position=vec4((x1*uRoll.x+y2*uRoll.y)*uScale.x,(-x1*uRoll.y+y2*uRoll.x)*uScale.y,((uFar+uNear)*depth-2*uFar*uNear)/(uFar-uNear),depth);}"

	hostWorld3DFS = "#version 330 core\nin vec3 vW,vN;in vec2 vU;in float vZ;in vec4 vL;" +
		"uniform sampler2D uShadowMap,uTex,uRoughMap,uMetalMap,uNormalMap;uniform int uHasShadow,uHasTex,uHasRoughMap,uHasMetalMap,uHasNormalMap;uniform vec2 uUVScale;" +
		"uniform vec3 uCamPos,uBaseColor,uEmissive,uSunDir,uSunColor,uSkyColor,uHorizonColor;" +
		"uniform float uGlow,uRoughness,uMetalness,uOpacity,uSunIntensity,uAmbient,uFog,uExposure;" +
		"uniform int uPattern,uAdditive,uTonemap,uLightCount;uniform vec4 uLightPosI[16];uniform vec3 uLightCol[16];out vec4 frag;" +
		"float h2(vec2 p){p=fract(p*vec2(123.34,456.21));p+=dot(p,p+45.32);return fract(p.x*p.y);}" +
		"float csh(float n){if(uHasShadow==0)return 1;vec3 p=(vL.xyz/max(vL.w,1e-4))*.5+.5;if(p.z>1||p.x<0||p.x>1||p.y<0||p.y>1)return 1;" +
		"float b=max(.004*(1-n),.0012);vec2 t=1/vec2(textureSize(uShadowMap,0));float s=0;for(int x=-1;x<=1;x++)for(int y=-1;y<=1;y++)s+=p.z-b<=texture(uShadowMap,p.xy+vec2(x,y)*t).r?1:0;return s/9;}" +
		"void main(){vec2 uv=vU*((uUVScale.x==0&&uUVScale.y==0)?vec2(1):uUVScale);vec3 a=uBaseColor,em=uEmissive*uGlow;if(uHasTex!=0)a*=texture(uTex,uv).rgb;" +
		"if(uPattern==1){vec2 g=abs(fract(vW.xz*.5-.5)-.5);float d=min(g.x,g.y),fw=max(fwidth(d),.002);em=uEmissive*uGlow*(1-smoothstep(.012-fw,.012+fw,d));}" +
		"else if(uPattern==2)a*=mix(.62,1.18,mod(floor(vW.x*1.5)+floor(vW.z*1.5),2));" +
		"else if(uPattern==3)a*=mix(.82,1.18,h2(floor(vU*24+vW.xz*2)));" +
		"else if(uPattern==4){float bd=min(min(vU.x,1-vU.x),min(vU.y,1-vU.y)),fw=max(fwidth(bd),.0015),e=1-smoothstep(.018-fw,.018+fw,bd);a=mix(a,uEmissive,e*.35);em=uEmissive*max(uGlow,1.2)*e;}" +
		"vec3 N=normalize(vN);" +
		"if(uHasNormalMap!=0){vec3 mN=texture(uNormalMap,uv).xyz*2-1,dp1=dFdx(vW),dp2=dFdy(vW);vec2 d1=dFdx(uv),d2=dFdy(uv);" +
		"vec3 T=cross(dp2,N)*d1.x+cross(N,dp1)*d2.x,B=cross(dp2,N)*d1.y+cross(N,dp1)*d2.y;float mTB=max(dot(T,T),dot(B,B));" +
		"if(mTB>1e-8){float iv=inversesqrt(mTB);N=normalize(mat3(T*iv,B*iv,N)*mN);}}" +
		"vec3 V=normalize(uCamPos-vW);" +
		"if(uAdditive!=0){frag=vec4((uBaseColor+uEmissive*max(uGlow,1))*exp(-max(vZ,0)*max(uFog,0)),clamp(uOpacity,0,1)*pow(abs(dot(N,V)),1.5));return;}" +
		"float r=clamp(uHasRoughMap!=0?texture(uRoughMap,uv).g:uRoughness,.05,1),m=clamp(uHasMetalMap!=0?texture(uMetalMap,uv).b:uMetalness,0,1),sh=mix(128,4,r*r);" +
		"vec3 F0=mix(vec3(.04),a,m),da=a*(1-m),lit=da*mix(uHorizonColor,uSkyColor,.5*N.y+.5)*uAmbient*2;" +
		"vec3 L=normalize(-uSunDir),H=normalize(L+V);float ndl=max(dot(N,L),0);" +
		"lit+=(da*ndl+F0*pow(max(dot(N,H),0),sh)*(.25+.75*(1-r)))*uSunColor*uSunIntensity*csh(ndl);" +
		"for(int i=0;i<16;i++){if(i>=uLightCount)break;vec3 ld=uLightPosI[i].xyz-vW;float d2=dot(ld,ld);vec3 pl=ld*inversesqrt(max(d2,1e-4));" +
		"lit+=(da*max(dot(N,pl),0)+F0*pow(max(dot(N,normalize(pl+V)),0),sh)*(.2+.8*(1-r)))*uLightCol[i]*(uLightPosI[i].w/(1+d2*.14));}" +
		"frag=vec4(mix(lit+em,uHorizonColor,clamp(1-exp(-max(vZ,0)*max(uFog,0)),0,1)),clamp(uOpacity,0,1));}"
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
	uvs, idx := [6][2]float32{{0, 0}, {1, 0}, {1, 1}, {0, 0}, {1, 1}, {0, 1}}, [6]int{0, 1, 2, 0, 2, 3}
	var v []float32
	for _, f := range faces {
		for k, j := range idx {
			p, n := f[j], f[4]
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
		n0x, n0y, n0z, n1x, n1y, n1z := sr0*c0, ny0, sr0*s0, sr1*c1, ny1, sr1*s1
		if flatSide {
			n0x, n0y, n0z, n1x, n1y, n1z = c0, 0, s0, c1, 0, s1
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
		v = hostBuildRing(v, segs, float32(math.Cos(p0)), float32(math.Sin(p0)), float32(math.Cos(p1)), float32(math.Sin(p1)), float32(math.Cos(p0)), float32(math.Cos(p1)), 0, false)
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
			y0, y1 := sign*float32(math.Sin(p0)), sign*float32(math.Sin(p1))
			v = hostBuildRing(v, segs, y0, float32(math.Cos(p0)), y1, float32(math.Cos(p1)), y0, y1, sign*0.5, false)
		}
	}
	return v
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

func hostBuildUnitTorus(radialSegs, tubularSegs int) []float32 {
	var v []float32
	for i := range radialSegs {
		u0, u1 := float64(i)/float64(radialSegs), float64(i+1)/float64(radialSegs)
		cu0, su0 := float32(math.Cos(u0*2*math.Pi)), float32(math.Sin(u0*2*math.Pi))
		cu1, su1 := float32(math.Cos(u1*2*math.Pi)), float32(math.Sin(u1*2*math.Pi))
		for j := range tubularSegs {
			t0, t1 := float64(j)/float64(tubularSegs), float64(j+1)/float64(tubularSegs)
			cv0, sv0 := float32(math.Cos(t0*2*math.Pi)), float32(math.Sin(t0*2*math.Pi))
			cv1, sv1 := float32(math.Cos(t1*2*math.Pi)), float32(math.Sin(t1*2*math.Pi))
			em := func(cu, su, cv, sv float32, u, t float64) {
				v = hostPNU(v, cu, 0, su, cu*cv, sv, su*cv, float32(u), float32(t))
			}
			em(cu0, su0, cv0, sv0, u0, t0)
			em(cu1, su1, cv1, sv1, u1, t1)
			em(cu1, su1, cv0, sv0, u1, t0)
			em(cu0, su0, cv0, sv0, u0, t0)
			em(cu0, su0, cv1, sv1, u0, t1)
			em(cu1, su1, cv1, sv1, u1, t1)
		}
	}
	return v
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
	g.worldProg = g.p.linkProgram(hostWorld3DVS, hostWorld3DFS)
	if g.worldProg == 0 {
		return
	}
	for i, name := range hostWorldUniformNames {
		g.worldU[i] = g.p.uniformLoc(g.worldProg, name)
	}
	prims := [5][]float32{hostBuildUnitBox(), hostBuildUnitSphere(20, 12), hostBuildUnitCylinder(20), hostBuildUnitCapsule(20, 6), hostBuildUnitTorus(28, 12)}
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
	ps := &g.worldPost
	ps.shProg = g.p.linkProgram(hostShadowVS, hostShadowFS)
	for i, n := range [5]string{"uLightVP", "uObjPos", "uObjRot", "uObjScale", "uIsTorus"} {
		ps.shU[i] = g.p.uniformLoc(ps.shProg, n)
	}
	ps.brProg = g.p.linkProgram(hostFullVS, hostBrightFS)
	ps.brT = g.p.uniformLoc(ps.brProg, "uT")
	ps.dnProg = g.p.linkProgram(hostFullVS, hostDownFS)
	ps.dnT, ps.dnS = g.p.uniformLoc(ps.dnProg, "uT"), g.p.uniformLoc(ps.dnProg, "uS")
	ps.upProg = g.p.linkProgram(hostFullVS, hostUpFS)
	ps.upT, ps.upS = g.p.uniformLoc(ps.upProg, "uT"), g.p.uniformLoc(ps.upProg, "uS")
	ps.coProg = g.p.linkProgram(hostFullVS, hostCompFS)
	ps.coSc, ps.coBl = g.p.uniformLoc(ps.coProg, "uSc"), g.p.uniformLoc(ps.coProg, "uBl")
	ps.coBs, ps.coEx, ps.coTm = g.p.uniformLoc(ps.coProg, "uBs"), g.p.uniformLoc(ps.coProg, "uEx"), g.p.uniformLoc(ps.coProg, "uTm")
	_, _, _ = syscall.SyscallN(g.p.glGenVertexArrays, 1, uintptr(unsafe.Pointer(&ps.fsVAO)))
	if g.p.glGenFramebuffers != 0 {
		_, _, _ = syscall.SyscallN(g.p.glGenFramebuffers, 1, uintptr(unsafe.Pointer(&ps.shFBO)))
		ps.shTex = g.makePostTex(shadowMapSize, shadowMapSize, true)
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
	if p.kind == desktop.WorldPrimBevel || p.kind == desktop.WorldPrimLathe || p.kind == desktop.WorldPrimExtrude {
		var key string
		switch p.kind {
		case desktop.WorldPrimBevel:
			key = fmt.Sprintf("bevel:%.4f:%.4f:%.4f:%.4f", p.size.X, p.size.Y, p.size.Z, p.radius)
		case desktop.WorldPrimLathe:
			key = fmt.Sprintf("lathe:%d:%v", p.segs, p.profile)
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
	_, _, _ = syscall.SyscallN(g.p.glViewport, 0, 0, shadowMapSize, shadowMapSize)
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
		g.p.clearColor(float32(hor.R)/255, float32(hor.G)/255, float32(hor.B)/255, 1)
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
