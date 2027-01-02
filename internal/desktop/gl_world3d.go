package desktop

import (
	"math"
	"strings"
)

// Unit primitive vertex format: pos(3) + normal(3) + uv(2) = 8 float32 per vertex.
const (
	WorldPrimBox          uint8 = 1
	WorldPrimSphere       uint8 = 2
	WorldPrimCylinder     uint8 = 3
	WorldPrimCapsule      uint8 = 4
	WorldPrimTorus        uint8 = 5
	WorldPrimBevel        uint8 = 6
	WorldPrimLathe        uint8 = 7
	WorldPrimExtrude      uint8 = 8
	WorldPrimSweep        uint8 = 9
	WorldPrimSweepProfile uint8 = 10
	WorldPrimLoft         uint8 = 11
	WorldPrimPatch        uint8 = 12
	WorldPrimSurface      uint8 = 13
)

const (
	ShadowMapSize = 2048

	GLWorld3DVS = "#version 330 core\n" +
		"layout(location=0)in vec3 aPos;layout(location=1)in vec3 aNorm;layout(location=2)in vec2 aUV;" +
		"uniform mat4 uLightVP;uniform vec3 uObjPos,uObjRot,uObjScale,uCamPos;uniform int uIsTorus;" +
		"uniform vec2 uYaw,uPitch,uRoll,uScale;uniform float uNear,uFar;" +
		"out vec3 vWorldPos,vWorldNorm;out vec2 vUV;out float vCamZ;out vec4 vLightPos;" +
		"vec3 rotateEuler(vec3 p,vec3 r){float cx=cos(r.x),sx=sin(r.x),cy=cos(r.y),sy=sin(r.y),cz=cos(r.z),sz=sin(r.z);" +
		"vec3 a=vec3(p.x*cz-p.y*sz,p.x*sz+p.y*cz,p.z);vec3 b=vec3(a.x,a.y*cx-a.z*sx,a.y*sx+a.z*cx);" +
		"return vec3(b.x*cy+b.z*sy,b.y,-b.x*sy+b.z*cy);}" +
		"void main(){vec3 scaled=(uIsTorus!=0)?(aPos*uObjScale.x+aNorm*uObjScale.y):(aPos*uObjScale);" +
		"vec3 worldP=rotateEuler(scaled,uObjRot)+uObjPos;vec3 invS=1.0/max(abs(uObjScale),vec3(0.0001));" +
		"vec3 worldN=(uIsTorus!=0)?normalize(rotateEuler(aNorm,uObjRot)):normalize(rotateEuler(aNorm*invS,uObjRot));" +
		"vec3 d=worldP-uCamPos;float x1=d.x*uYaw.x-d.z*uYaw.y,z1=d.x*uYaw.y+d.z*uYaw.x;" +
		"float y2=d.y*uPitch.x+z1*uPitch.y,z2=-d.y*uPitch.y+z1*uPitch.x;" +
		"float x3=x1*uRoll.x+y2*uRoll.y,y3=-x1*uRoll.y+y2*uRoll.x,depth=-z2;" +
		"float ndcZ=((uFar+uNear)*depth-2.0*uFar*uNear)/(uFar-uNear);" +
		"vWorldPos=worldP;vWorldNorm=worldN;vUV=aUV;vCamZ=depth;vLightPos=uLightVP*vec4(worldP,1.0);" +
		"gl_Position=vec4(x3*uScale.x,y3*uScale.y,ndcZ,depth);}\n\x00"

	glWorld3DVS = GLWorld3DVS
)

var (
	GLWorld3DFS = BuildWorld3DFragmentShader("") + "\x00"
	glWorld3DFS = GLWorld3DFS
)

// BuildWorld3DFragmentShader builds the #version 330 core fragment shader for World3D,
// optionally injecting a compiled user shader (`evalUserShader(...)`).
func BuildWorld3DFragmentShader(userGLSL string) string {
	const baseFS = "#version 330 core\n" +
		"in vec3 vWorldPos,vWorldNorm;in vec2 vUV;in float vCamZ;in vec4 vLightPos;" +
		"uniform sampler2D uShadowMap,uTex,uRoughMap,uMetalMap,uNormalMap,uEmissiveMap;" +
		"uniform int uHasShadow,uHasTex,uHasRoughMap,uHasMetalMap,uHasNormalMap,uHasEmissiveMap;uniform vec2 uUVScale;" +
		"uniform sampler2D uDetailNormalMap,uDetailRoughMap,uHeightMap;uniform int uHasDetailNormal,uHasDetailRough,uHasHeight,uAlphaMode;uniform float uDetailScale,uParallax;" +
		"uniform vec3 uCamPos,uBaseColor,uEmissive,uSunDir,uSunColor,uSkyColor,uHorizonColor;" +
		"uniform float uGlow,uRoughness,uMetalness,uOpacity,uSunIntensity,uAmbient,uFog,uExposure,uTime;" +
		"uniform int uPattern,uAdditive,uTonemap,uLightCount;uniform vec4 uLightPosI[16];uniform vec3 uLightCol[16];out vec4 fragColor;" +
		"const float PI=3.14159265;" +
		"vec3 toLin(vec3 c){return pow(max(c,vec3(0.0)),vec3(2.2));}" +
		"float hash21(vec2 p){p=fract(p*vec2(123.34,456.21));p+=dot(p,p+45.32);return fract(p.x*p.y);}" +
		"float _easeNoise2(vec2 p){vec2 i=floor(p),f=fract(p);f=f*f*(3.0-2.0*f);float a=hash21(i),b=hash21(i+vec2(1.0,0.0)),c=hash21(i+vec2(0.0,1.0)),d=hash21(i+vec2(1.0,1.0));return mix(mix(a,b,f.x),mix(c,d,f.x),f.y);}" +
		"float _easeNoise3(vec3 p){vec3 i=floor(p),f=fract(p);f=f*f*(3.0-2.0*f);float n0=_easeNoise2(p.xy+i.z*17.0),n1=_easeNoise2(p.xy+(i.z+1.0)*17.0);return mix(n0,n1,f.z);}" +
		"float calcShadow(float ndl){if(uHasShadow==0)return 1.0;vec3 proj=vLightPos.xyz/max(vLightPos.w,0.0001);proj=proj*0.5+0.5;" +
		"if(proj.z>1.0||proj.x<0.0||proj.x>1.0||proj.y<0.0||proj.y>1.0)return 1.0;float bias=max(0.004*(1.0-ndl),0.0012);" +
		"vec2 texel=1.0/vec2(textureSize(uShadowMap,0));float lit=0.0;" +
		"for(int x=-1;x<=1;x++)for(int y=-1;y<=1;y++)lit+=(proj.z-bias<=texture(uShadowMap,proj.xy+vec2(x,y)*texel).r)?1.0:0.0;return lit/9.0;}" +
		"vec3 fresnelSchlick(float cosT,vec3 F0){return F0+(1.0-F0)*pow(clamp(1.0-cosT,0.0,1.0),5.0);}" +
		"vec3 fresnelSchlickRough(float cosT,vec3 F0,float rough){return F0+(max(vec3(1.0-rough),F0)-F0)*pow(clamp(1.0-cosT,0.0,1.0),5.0);}" +
		"vec3 pbrDirect(vec3 N,vec3 V,vec3 L,vec3 albedo,vec3 F0,float rough,float metal){" +
		"vec3 H=normalize(L+V);float ndl=max(dot(N,L),0.0),ndv=max(dot(N,V),0.001),ndh=max(dot(N,H),0.0),hdv=max(dot(H,V),0.0);" +
		"float a=rough*rough,a2=a*a,denom=ndh*ndh*(a2-1.0)+1.0;float D=a2/(PI*denom*denom+1e-5);" +
		"float k=((rough+1.0)*(rough+1.0))/8.0;float G=(ndv/(ndv*(1.0-k)+k))*(ndl/(ndl*(1.0-k)+k));" +
		"vec3 F=fresnelSchlick(hdv,F0),spec=(D*G*F)/(4.0*ndv*ndl+1e-4),kD=(vec3(1.0)-F)*(1.0-metal);" +
		"return (kD*albedo/PI+spec)*ndl;}" +
		"vec3 sampleEnv(vec3 dir,vec3 sky,vec3 hor,vec3 gnd,float rough){" +
		"float band=mix(0.12,0.75,rough);float up=smoothstep(0.0,band,dir.y),dn=smoothstep(0.0,-band,dir.y);" +
		"return mix(mix(hor,sky,up),gnd,dn);}\n" +
		"//__USER_SHADER_DECL__\n" +
		"void main(){vec2 uvScale=(uUVScale.x==0.0&&uUVScale.y==0.0)?vec2(1.0):uUVScale;vec2 uv=vUV*uvScale,d1=dFdx(uv),d2=dFdy(uv);" +
		"vec2 e1=dFdx(vUV)*uDetailScale,e2=dFdy(vUV)*uDetailScale,shift=vec2(0.0);" +
		"vec3 N=normalize(vWorldNorm),V=normalize(uCamPos-vWorldPos),dp1=dFdx(vWorldPos),dp2=dFdy(vWorldPos),p2=cross(dp2,N),p1=cross(N,dp1);" +
		"vec3 T=p2*d1.x+p1*d2.x,B=p2*d1.y+p1*d2.y;float det=dot(dp1,p2);" +
		"if(uHasHeight!=0&&uParallax>0.0&&abs(det)>1e-20){vec2 full=vec2(dot(T,-V),dot(B,-V))/det*(uParallax/max(abs(dot(V,N)),0.25));" +
		"float at=0.0,depth=1.0-textureGrad(uHeightMap,uv,d1,d2).r,prev=depth;" +
		"for(int i=0;i<8;i++){if(at>=depth)break;at+=0.125;prev=depth;depth=1.0-textureGrad(uHeightMap,uv+full*at,d1,d2).r;}" +
		"if(at>0.0){float after=depth-at,before=prev-(at-0.125);at-=0.125*clamp(after/min(after-before,-1e-5),0.0,1.0);}" +
		"shift=full*at;uv+=shift;shift/=uvScale;}" +
		"vec2 duv=(vUV+shift)*uDetailScale;" +
		"vec3 albL=toLin(uBaseColor);float alpha=clamp(uOpacity,0.0,1.0);if(uHasTex!=0){vec4 texS=textureGrad(uTex,uv,d1,d2);" +
		"if(uAlphaMode==0&&uOpacity>=0.999&&texS.a<0.5)discard;if(uAlphaMode==2&&texS.a*uOpacity<0.5)discard;if(uAlphaMode==3)alpha*=texS.a;albL*=toLin(texS.rgb);}" +
		"if(uAlphaMode==1||uAlphaMode==2)alpha=1.0;" +
		"vec3 emitTint=(uEmissive.r+uEmissive.g+uEmissive.b>0.001)?toLin(uEmissive):vec3(1.0);" +
		"vec3 emitL=(uHasEmissiveMap!=0)?toLin(textureGrad(uEmissiveMap,uv,d1,d2).rgb)*emitTint*max(uGlow,1.0):toLin(uEmissive)*uGlow;" +
		"if(uPattern==1){vec2 g=abs(fract(vWorldPos.xz*0.5-0.5)-0.5);float d=min(g.x,g.y),fw=max(fwidth(d),0.002);emitL=toLin(uEmissive)*uGlow*(1.0-smoothstep(0.012-fw,0.012+fw,d));}" +
		"else if(uPattern==2)albL*=mix(0.45,1.25,mod(floor(vWorldPos.x*1.5)+floor(vWorldPos.z*1.5),2.0));" +
		"else if(uPattern==3)albL*=mix(0.70,1.25,hash21(floor(vUV*24.0+vWorldPos.xz*2.0)));" +
		"else if(uPattern==4){float bd=min(min(vUV.x,1.0-vUV.x),min(vUV.y,1.0-vUV.y)),fw=max(fwidth(bd),0.0015),edge=1.0-smoothstep(0.018-fw,0.018+fw,bd);vec3 emCol=toLin(uEmissive);albL=mix(albL,emCol,edge*0.35);emitL=emCol*max(uGlow,1.2)*edge;}" +
		"float dw=uHasNormalMap!=0?textureGrad(uNormalMap,uv,d1,d2).a:1.0;if(uHasNormalMap!=0||uHasDetailNormal!=0){vec3 mapN=uHasNormalMap!=0?textureGrad(uNormalMap,uv,d1,d2).xyz*2.0-1.0:vec3(0.0,0.0,1.0);" +
		"if(uHasDetailNormal!=0)mapN=normalize(vec3(mapN.xy+(textureGrad(uDetailNormalMap,duv,e1,e2).xy*2.0-1.0)*dw,mapN.z));" +
		"mapN.y=-mapN.y;float maxTB=max(dot(T,T),dot(B,B));" +
		"if(maxTB>1e-24){float invmax=inversesqrt(maxTB);N=normalize(mat3(T*invmax,B*invmax,N)*mapN);}}" +
		"float rough=uHasRoughMap!=0?textureGrad(uRoughMap,uv,d1,d2).g:uRoughness,metal=clamp(uHasMetalMap!=0?textureGrad(uMetalMap,uv,d1,d2).b:uMetalness,0.0,1.0);" +
		"if(uHasDetailRough!=0)rough+=(textureGrad(uDetailRoughMap,duv,e1,e2).g-128.0/255.0)*(uHasNormalMap!=0?textureGrad(uNormalMap,uv,d1,d2).a:1.0);\n" +
		"//__USER_SHADER_CALL__\n" +
		"if(uAdditive!=0){__USER_SHADER_ADD__return;}" +
		"rough=clamp(rough,0.05,1.0);" +
		"vec3 skyL=toLin(uSkyColor),horL=toLin(uHorizonColor),gndL=horL*0.22,F0=mix(vec3(0.04),albL,metal);" +
		"float ndv=max(dot(N,V),0.001);vec3 R=reflect(-V,N),F_ibl=fresnelSchlickRough(ndv,F0,rough),kD_ibl=(vec3(1.0)-F_ibl)*(1.0-metal);" +
		"vec3 diffEnv=mix(gndL,mix(horL,skyL,0.5*N.y+0.5),smoothstep(-0.35,0.35,N.y));" +
		"vec3 specEnv=mix(sampleEnv(R,skyL,horL,gndL,rough),mix(horL,skyL,0.35),rough*rough*0.65);" +
		"vec3 lit=kD_ibl*albL*diffEnv*(uAmbient*2.2)+F_ibl*specEnv*(1.0-rough*0.55)*max(uAmbient*2.5,0.25);" +
		"vec3 L=normalize(-uSunDir);float ndl=max(dot(N,L),0.0);" +
		"lit+=pbrDirect(N,V,L,albL,F0,rough,metal)*toLin(uSunColor)*(uSunIntensity*2.6)*calcShadow(ndl);" +
		"for(int i=0;i<16;i++){if(i>=uLightCount)break;vec3 ld=uLightPosI[i].xyz-vWorldPos;float d2=dot(ld,ld);vec3 pl=ld*inversesqrt(max(d2,0.0001));" +
		"lit+=pbrDirect(N,V,pl,albL,F0,rough,metal)*toLin(uLightCol[i])*(uLightPosI[i].w*2.4/(1.0+d2*0.14));}" +
		"fragColor=vec4(mix(lit+emitL,horL,clamp(1.0-exp(-max(vCamZ,0.0)*max(uFog,0.0)),0.0,1.0)),alpha);}\n"

	if userGLSL == "" {
		s := strings.Replace(baseFS, "//__USER_SHADER_DECL__\n", "", 1)
		s = strings.Replace(s, "//__USER_SHADER_CALL__\n", "", 1)
		return strings.Replace(s, "__USER_SHADER_ADD__", "fragColor=vec4((toLin(uBaseColor)+toLin(uEmissive)*max(uGlow,1.0))*exp(-max(vCamZ,0.0)*max(uFog,0.0)),clamp(uOpacity,0.0,1.0)*pow(abs(dot(N,V)),1.5));", 1)
	}
	s := strings.Replace(baseFS, "//__USER_SHADER_DECL__", userGLSL, 1)
	call := "bool _uDisc=false;evalUserShader(uv,N,V,uTime,albL,emitL,rough,metal,alpha,_uDisc);if(_uDisc)discard;"
	s = strings.Replace(s, "//__USER_SHADER_CALL__", call, 1)
	return strings.Replace(s, "__USER_SHADER_ADD__", "fragColor=vec4((albL+emitL)*exp(-max(vCamZ,0.0)*max(uFog,0.0)),clamp(alpha,0.0,1.0));", 1)
}

const (
	_ = 0
	// Keep remaining constants in their own const block below.

	GLWorldShadowVS = "#version 330 core\n" +
		"layout(location=0)in vec3 aPos;layout(location=1)in vec3 aNorm;uniform mat4 uLightVP;uniform vec3 uObjPos,uObjRot,uObjScale;uniform int uIsTorus;" +
		"vec3 rotateEuler(vec3 p,vec3 r){float cx=cos(r.x),sx=sin(r.x),cy=cos(r.y),sy=sin(r.y),cz=cos(r.z),sz=sin(r.z);" +
		"vec3 a=vec3(p.x*cz-p.y*sz,p.x*sz+p.y*cz,p.z);vec3 b=vec3(a.x,a.y*cx-a.z*sx,a.y*sx+a.z*cx);" +
		"return vec3(b.x*cy+b.z*sy,b.y,-b.x*sy+b.z*cy);}" +
		"void main(){vec3 scaled=(uIsTorus!=0)?(aPos*uObjScale.x+aNorm*uObjScale.y):(aPos*uObjScale);gl_Position=uLightVP*vec4(rotateEuler(scaled,uObjRot)+uObjPos,1.0);}\n\x00"

	GLWorldShadowFS = "#version 330 core\nvoid main(){}\n\x00"

	GLFullscreenVS = "#version 330 core\nout vec2 vUV;void main(){vec2 p=vec2((gl_VertexID==1)?3.0:-1.0,(gl_VertexID==2)?3.0:-1.0);vUV=p*0.5+0.5;gl_Position=vec4(p,0.0,1.0);}\n\x00"

	GLBloomBrightFS = "#version 330 core\nin vec2 vUV;uniform sampler2D uTex;out vec4 fragColor;" +
		"void main(){vec3 c=texture(uTex,vUV).rgb;float lum=max(c.r,max(c.g,c.b));fragColor=vec4((lum>0.0001)?c*(max(lum-0.85,0.0)/lum):vec3(0.0),1.0);}\n\x00"

	GLBloomDownFS = "#version 330 core\nin vec2 vUV;uniform sampler2D uTex;uniform vec2 uStep;out vec4 fragColor;" +
		"void main(){vec3 c=texture(uTex,vUV).rgb*0.25;" +
		"c+=(texture(uTex,vUV+vec2(-uStep.x,-uStep.y)).rgb+texture(uTex,vUV+vec2(uStep.x,-uStep.y)).rgb+texture(uTex,vUV+vec2(-uStep.x,uStep.y)).rgb+texture(uTex,vUV+vec2(uStep.x,uStep.y)).rgb)*0.1875;" +
		"fragColor=vec4(c,1.0);}\n\x00"

	GLBloomUpFS = "#version 330 core\nin vec2 vUV;uniform sampler2D uTex;uniform vec2 uStep;out vec4 fragColor;" +
		"void main(){vec3 c=texture(uTex,vUV).rgb*4.0;" +
		"c+=(texture(uTex,vUV+vec2(-uStep.x,0.0)).rgb+texture(uTex,vUV+vec2(uStep.x,0.0)).rgb+texture(uTex,vUV+vec2(0.0,-uStep.y)).rgb+texture(uTex,vUV+vec2(0.0,uStep.y)).rgb)*2.0;" +
		"c+=texture(uTex,vUV+vec2(-uStep.x,-uStep.y)).rgb+texture(uTex,vUV+vec2(uStep.x,-uStep.y)).rgb+texture(uTex,vUV+vec2(-uStep.x,uStep.y)).rgb+texture(uTex,vUV+vec2(uStep.x,uStep.y)).rgb;" +
		"fragColor=vec4(c/16.0,1.0);}\n\x00"

	GLWorldCompositeFS = "#version 330 core\n" +
		"in vec2 vUV;uniform sampler2D uSceneTex,uBloomTex;uniform float uBloomStrength,uExposure;uniform int uTonemap;out vec4 fragColor;" +
		"void main(){vec3 hdr=texture(uSceneTex,vUV).rgb+texture(uBloomTex,vUV).rgb*max(uBloomStrength,0.0);hdr*=max(uExposure,0.05);" +
		"vec3 mapped=(uTonemap==1)?clamp((hdr*(2.51*hdr+0.03))/(hdr*(2.43*hdr+0.59)+0.14),0.0,1.0):clamp(hdr,0.0,1.0);" +
		"fragColor=vec4(pow(max(mapped,vec3(0.0)),vec3(1.0/2.2)),1.0);}\n\x00"
)

// BuildLightVPMatrix computes a column-major orthographic view-projection matrix
// centered around the camera XZ position along sunDir for directional shadow mapping.
func BuildLightVPMatrix(sunDir, camPos Vec3) [16]float32 {
	return buildLightVPOrtho(sunDir, Vec3{camPos.X, 0, camPos.Z}, 22.0, 1.0, 65.0)
}

func buildLightVPOrtho(sunDir, target Vec3, half, near, far float64) [16]float32 {
	f := vecNorm(sunDir)
	if f.X == 0 && f.Y == 0 && f.Z == 0 {
		f = vecNorm(Vec3{-0.45, -0.80, -0.35})
	}
	dist := (near + far) * 0.5
	eye := Vec3{target.X - f.X*dist, target.Y - f.Y*dist, target.Z - f.Z*dist}
	zAxis := Vec3{-f.X, -f.Y, -f.Z}
	upRef := Vec3{0, 1, 0}
	if math.Abs(f.Y) > 0.99 {
		upRef = Vec3{0, 0, 1}
	}
	rAxis := vecNorm(vecCross(upRef, zAxis))
	uAxis := vecCross(zAxis, rAxis)
	invHalf := 1.0 / half
	invNF := 1.0 / (far - near)
	tx := -vecDot(rAxis, eye)
	ty := -vecDot(uAxis, eye)
	tz := -vecDot(zAxis, eye)
	return [16]float32{
		float32(rAxis.X * invHalf), float32(uAxis.X * invHalf), float32(-2.0 * zAxis.X * invNF), 0,
		float32(rAxis.Y * invHalf), float32(uAxis.Y * invHalf), float32(-2.0 * zAxis.Y * invNF), 0,
		float32(rAxis.Z * invHalf), float32(uAxis.Z * invHalf), float32(-2.0 * zAxis.Z * invNF), 0,
		float32(tx * invHalf), float32(ty * invHalf), float32(-(2.0*tz + far + near) * invNF), 1,
	}
}

func propLocalHalfExtents(p Prop3D) (Vec3, Vec3) {
	if p.CustomMesh != nil {
		return Vec3{float64(p.CustomMesh.MinPos[0]), float64(p.CustomMesh.MinPos[1]), float64(p.CustomMesh.MinPos[2])},
			Vec3{float64(p.CustomMesh.MaxPos[0]), float64(p.CustomMesh.MaxPos[1]), float64(p.CustomMesh.MaxPos[2])}
	}
	sx, sy, sz := math.Abs(p.Scale.X), math.Abs(p.Scale.Y), math.Abs(p.Scale.Z)
	switch p.MeshKind {
	case WorldPrimBox, WorldPrimBevel:
		h := Vec3{0.5 * math.Abs(p.MeshSize.X) * sx, 0.5 * math.Abs(p.MeshSize.Y) * sy, 0.5 * math.Abs(p.MeshSize.Z) * sz}
		return Vec3{-h.X, -h.Y, -h.Z}, h
	case WorldPrimSphere, WorldPrimCylinder, WorldPrimCapsule:
		hy := math.Abs(p.MeshSize.Y) * sy
		switch p.MeshKind {
		case WorldPrimCylinder:
			hy *= 0.5
		case WorldPrimCapsule:
			hy = 0.5*hy + math.Abs(p.MeshSize.X)*sy
		}
		hx, hz := math.Abs(p.MeshSize.X)*sx, math.Abs(p.MeshSize.Z)*sz
		return Vec3{-hx, -hy, -hz}, Vec3{hx, hy, hz}
	case WorldPrimTorus:
		r := (math.Abs(p.MeshSize.X) + math.Abs(p.MeshSize.Y)) * math.Max(sx, sz)
		hy := math.Abs(p.MeshSize.Y) * sy
		return Vec3{-r, -hy, -r}, Vec3{r, hy, r}
	case WorldPrimLathe:
		if len(p.MeshProfile) == 0 {
			return Vec3{-0.5, -0.5, -0.5}, Vec3{0.5, 0.5, 0.5}
		}
		maxR, minY, maxY := 0.0, p.MeshProfile[0].Y, p.MeshProfile[0].Y
		for _, pt := range p.MeshProfile {
			if r := math.Abs(pt.X); r > maxR {
				maxR = r
			}
			minY, maxY = math.Min(minY, pt.Y), math.Max(maxY, pt.Y)
		}
		return Vec3{-maxR * sx, minY * sy, -maxR * sz}, Vec3{maxR * sx, maxY * sy, maxR * sz}
	case WorldPrimExtrude:
		if len(p.MeshProfile) == 0 {
			return Vec3{-0.5, -0.5, -0.5}, Vec3{0.5, 0.5, 0.5}
		}
		minX, maxX, minY, maxY := p.MeshProfile[0].X, p.MeshProfile[0].X, p.MeshProfile[0].Y, p.MeshProfile[0].Y
		for _, pt := range p.MeshProfile[1:] {
			minX, maxX = math.Min(minX, pt.X), math.Max(maxX, pt.X)
			minY, maxY = math.Min(minY, pt.Y), math.Max(maxY, pt.Y)
		}
		hz := 0.5 * math.Max(0.001, math.Abs(p.MeshSize.Z)) * sz
		return Vec3{minX * sx, minY * sy, -hz}, Vec3{maxX * sx, maxY * sy, hz}
	case WorldPrimSweep:
		if len(p.MeshProfile) < 4 {
			return Vec3{-0.5, -0.5, -0.5}, Vec3{0.5, 0.5, 0.5}
		}
		minX, maxX := p.MeshProfile[0].X, p.MeshProfile[0].X
		minY, maxY := p.MeshProfile[0].Y, p.MeshProfile[0].Y
		minZ, maxZ := p.MeshProfile[1].X, p.MeshProfile[1].X
		maxR := math.Abs(p.MeshProfile[1].Y)
		for i := 2; i+1 < len(p.MeshProfile); i += 2 {
			px, py, pz, r := p.MeshProfile[i].X, p.MeshProfile[i].Y, p.MeshProfile[i+1].X, math.Abs(p.MeshProfile[i+1].Y)
			minX, maxX = math.Min(minX, px), math.Max(maxX, px)
			minY, maxY = math.Min(minY, py), math.Max(maxY, py)
			minZ, maxZ = math.Min(minZ, pz), math.Max(maxZ, pz)
			maxR = math.Max(maxR, r)
		}
		return Vec3{(minX - maxR) * sx, (minY - maxR) * sy, (minZ - maxR) * sz}, Vec3{(maxX + maxR) * sx, (maxY + maxR) * sy, (maxZ + maxR) * sz}
	default:
		return Vec3{-0.5, -0.5, -0.5}, Vec3{0.5, 0.5, 0.5}
	}
}

// BuildAutoFitLightVPMatrix fits the directional Sun3D orthographic frustum tightly to all opaque props.
func BuildAutoFitLightVPMatrix(sunDir, camPos Vec3, props []Prop3D) [16]float32 {
	var minW, maxW Vec3
	hasOpaque := false
	for _, p := range props {
		if p.Material.Blend != 0 || p.Material.Blended() || (p.MeshKind == 0 && p.CustomMesh == nil) {
			continue
		}
		lMin, lMax := propLocalHalfExtents(p)
		for cx := range 2 {
			x := lMin.X
			if cx == 1 {
				x = lMax.X
			}
			for cy := range 2 {
				y := lMin.Y
				if cy == 1 {
					y = lMax.Y
				}
				for cz := range 2 {
					z := lMin.Z
					if cz == 1 {
						z = lMax.Z
					}
					rp := rotateEulerVec3(Vec3{x, y, z}, p.Rot)
					wp := Vec3{p.Pos.X + rp.X, p.Pos.Y + rp.Y, p.Pos.Z + rp.Z}
					if !hasOpaque {
						minW, maxW, hasOpaque = wp, wp, true
					} else {
						minW.X, minW.Y, minW.Z = math.Min(minW.X, wp.X), math.Min(minW.Y, wp.Y), math.Min(minW.Z, wp.Z)
						maxW.X, maxW.Y, maxW.Z = math.Max(maxW.X, wp.X), math.Max(maxW.Y, wp.Y), math.Max(maxW.Z, wp.Z)
					}
				}
			}
		}
	}
	if !hasOpaque {
		return BuildLightVPMatrix(sunDir, camPos)
	}
	center := Vec3{0.5 * (minW.X + maxW.X), 0.5 * (minW.Y + maxW.Y), 0.5 * (minW.Z + maxW.Z)}
	rad := 0.5 * math.Sqrt((maxW.X-minW.X)*(maxW.X-minW.X)+(maxW.Y-minW.Y)*(maxW.Y-minW.Y)+(maxW.Z-minW.Z)*(maxW.Z-minW.Z))
	if rad < 2.0 {
		rad = 2.0
	} else if rad > 28.0 {
		rad = 28.0
	}
	return buildLightVPOrtho(sunDir, center, rad*1.1, 0.5, rad*5.0)
}

func pushPNU(dst []float32, px, py, pz, nx, ny, nz, u, v float32) []float32 {
	return append(dst, px, py, pz, nx, ny, nz, u, v)
}

func pushQuadPNU(dst []float32, p0, p1, p2, p3 [3]float32, n [3]float32) []float32 {
	dst = pushPNU(dst, p0[0], p0[1], p0[2], n[0], n[1], n[2], 0, 0)
	dst = pushPNU(dst, p1[0], p1[1], p1[2], n[0], n[1], n[2], 1, 0)
	dst = pushPNU(dst, p2[0], p2[1], p2[2], n[0], n[1], n[2], 1, 1)
	dst = pushPNU(dst, p0[0], p0[1], p0[2], n[0], n[1], n[2], 0, 0)
	dst = pushPNU(dst, p2[0], p2[1], p2[2], n[0], n[1], n[2], 1, 1)
	return pushPNU(dst, p3[0], p3[1], p3[2], n[0], n[1], n[2], 0, 1)
}

// BuildUnitBoxVerts generates a unit cube [-0.5, 0.5]^3 with face normals and UVs.
func BuildUnitBoxVerts() []float32 {
	var v []float32
	v = pushQuadPNU(v, [3]float32{-0.5, -0.5, 0.5}, [3]float32{0.5, -0.5, 0.5}, [3]float32{0.5, 0.5, 0.5}, [3]float32{-0.5, 0.5, 0.5}, [3]float32{0, 0, 1})
	v = pushQuadPNU(v, [3]float32{0.5, -0.5, -0.5}, [3]float32{-0.5, -0.5, -0.5}, [3]float32{-0.5, 0.5, -0.5}, [3]float32{0.5, 0.5, -0.5}, [3]float32{0, 0, -1})
	v = pushQuadPNU(v, [3]float32{0.5, -0.5, 0.5}, [3]float32{0.5, -0.5, -0.5}, [3]float32{0.5, 0.5, -0.5}, [3]float32{0.5, 0.5, 0.5}, [3]float32{1, 0, 0})
	v = pushQuadPNU(v, [3]float32{-0.5, -0.5, -0.5}, [3]float32{-0.5, -0.5, 0.5}, [3]float32{-0.5, 0.5, 0.5}, [3]float32{-0.5, 0.5, -0.5}, [3]float32{-1, 0, 0})
	v = pushQuadPNU(v, [3]float32{-0.5, 0.5, 0.5}, [3]float32{0.5, 0.5, 0.5}, [3]float32{0.5, 0.5, -0.5}, [3]float32{-0.5, 0.5, -0.5}, [3]float32{0, 1, 0})
	return pushQuadPNU(v, [3]float32{-0.5, -0.5, -0.5}, [3]float32{0.5, -0.5, -0.5}, [3]float32{0.5, -0.5, 0.5}, [3]float32{-0.5, -0.5, 0.5}, [3]float32{0, -1, 0})
}

func pushRingPNU(dst []float32, segs int, y0, sr0, y1, sr1, ny0, ny1, offY, v0, v1 float32) []float32 {
	for s := range segs {
		u0 := float64(s) / float64(segs)
		u1 := float64(s+1) / float64(segs)
		th0, th1 := u0*2*math.Pi, u1*2*math.Pi
		c0, s0 := float32(math.Cos(th0)), float32(math.Sin(th0))
		c1, s1 := float32(math.Cos(th1)), float32(math.Sin(th1))
		py0, py1 := offY+y0, offY+y1
		dst = pushPNU(dst, sr0*c0, py0, sr0*s0, sr0*c0, ny0, sr0*s0, float32(u0), v0)
		dst = pushPNU(dst, sr1*c1, py1, sr1*s1, sr1*c1, ny1, sr1*s1, float32(u1), v1)
		dst = pushPNU(dst, sr0*c1, py0, sr0*s1, sr0*c1, ny0, sr0*s1, float32(u1), v0)
		dst = pushPNU(dst, sr0*c0, py0, sr0*s0, sr0*c0, ny0, sr0*s0, float32(u0), v0)
		dst = pushPNU(dst, sr1*c0, py1, sr1*s0, sr1*c0, ny1, sr1*s0, float32(u0), v1)
		dst = pushPNU(dst, sr1*c1, py1, sr1*s1, sr1*c1, ny1, sr1*s1, float32(u1), v1)
	}
	return dst
}

// BuildUnitSphereVerts generates a unit-radius sphere with smooth normals and UVs.
func BuildUnitSphereVerts(segs, rings int) []float32 {
	var v []float32
	for r := range rings {
		t0, t1 := float64(r)/float64(rings), float64(r+1)/float64(rings)
		phi0, phi1 := t0*math.Pi, t1*math.Pi
		y0, y1 := float32(math.Cos(phi0)), float32(math.Cos(phi1))
		v = pushRingPNU(v, segs, y0, float32(math.Sin(phi0)), y1, float32(math.Sin(phi1)), y0, y1, 0, float32(t0), float32(t1))
	}
	return v
}

// BuildUnitCylinderVerts generates a radius-1, height-1 cylinder centered at the origin.
// Side walls wrap cylindrically in [0..1]; top and bottom caps use planar [0..1]x[0..1] UVs
// matching buildGLTFCylinderMesh so circular decals, lids, and dials map without polar distortion.
func BuildUnitCylinderVerts(segs int) []float32 {
	v := pushRingPNU(nil, segs, -0.5, 1, 0.5, 1, 0, 0, 0, 0, 1)
	for _, sign := range []float32{1, -1} {
		py := sign * 0.5
		for s := range segs {
			th0 := float64(s) / float64(segs) * 2 * math.Pi
			th1 := float64(s+1) / float64(segs) * 2 * math.Pi
			c0, s0 := float32(math.Cos(th0)), float32(math.Sin(th0))
			c1, s1 := float32(math.Cos(th1)), float32(math.Sin(th1))
			if sign > 0 {
				// Top cap (+Y outward winding: center, (c1,s1), (c0,s0)).
				v = pushPNU(v, 0, py, 0, 0, 1, 0, 0.5, 0.5)
				v = pushPNU(v, c1, py, s1, 0, 1, 0, c1*0.5+0.5, s1*0.5+0.5)
				v = pushPNU(v, c0, py, s0, 0, 1, 0, c0*0.5+0.5, s0*0.5+0.5)
			} else {
				// Bottom cap (-Y outward winding: center, (c0,s0), (c1,s1)).
				v = pushPNU(v, 0, py, 0, 0, -1, 0, 0.5, 0.5)
				v = pushPNU(v, c0, py, s0, 0, -1, 0, c0*0.5+0.5, s0*0.5+0.5)
				v = pushPNU(v, c1, py, s1, 0, -1, 0, c1*0.5+0.5, s1*0.5+0.5)
			}
		}
	}
	return v
}

// BuildUnitCapsuleVerts generates a radius-1 capsule with cylinder body [-0.5, 0.5] and unit hemispheres.
func BuildUnitCapsuleVerts(segs, hemiRings int) []float32 {
	const bodyHalf = float32(0.5)
	v := pushRingPNU(nil, segs, -bodyHalf, 1, bodyHalf, 1, 0, 0, 0, 0.25, 0.75)
	for _, sign := range []float32{1, -1} {
		for r := range hemiRings {
			t0, t1 := float64(r)/float64(hemiRings), float64(r+1)/float64(hemiRings)
			phi0, phi1 := t0*(math.Pi*0.5), t1*(math.Pi*0.5)
			y0, y1 := sign*float32(math.Sin(phi0)), sign*float32(math.Sin(phi1))
			v = pushRingPNU(v, segs, y0, float32(math.Cos(phi0)), y1, float32(math.Cos(phi1)), y0, y1, sign*bodyHalf, float32(t0), float32(t1))
		}
	}
	return v
}

// BuildUnitTorusVerts encodes a unit ring where aPos is the major-circle center
// (cos u, 0, sin u) and aNorm is the tube normal so the vertex shader computes
// aPos * major + aNorm * minor for exact circular rings at any radius ratio.
func BuildUnitTorusVerts(radialSegs, tubularSegs int) []float32 {
	var v []float32
	for i := range radialSegs {
		u0 := float64(i) / float64(radialSegs)
		u1 := float64(i+1) / float64(radialSegs)
		cu0, su0 := float32(math.Cos(u0*2*math.Pi)), float32(math.Sin(u0*2*math.Pi))
		cu1, su1 := float32(math.Cos(u1*2*math.Pi)), float32(math.Sin(u1*2*math.Pi))
		for j := range tubularSegs {
			t0 := float64(j) / float64(tubularSegs)
			t1 := float64(j+1) / float64(tubularSegs)
			cv0, sv0 := float32(math.Cos(t0*2*math.Pi)), float32(math.Sin(t0*2*math.Pi))
			cv1, sv1 := float32(math.Cos(t1*2*math.Pi)), float32(math.Sin(t1*2*math.Pi))
			emit := func(cu, su, cv, sv float32, u, t float64) {
				v = pushPNU(v, cu, 0, su, cu*cv, sv, su*cv, float32(u), float32(t))
			}
			emit(cu0, su0, cv0, sv0, u0, t0)
			emit(cu1, su1, cv1, sv1, u1, t1)
			emit(cu1, su1, cv0, sv0, u1, t0)
			emit(cu0, su0, cv0, sv0, u0, t0)
			emit(cu0, su0, cv1, sv1, u0, t1)
			emit(cu1, su1, cv1, sv1, u1, t1)
		}
	}
	return v
}
