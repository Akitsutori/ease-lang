package desktop

import "math"

// Unit primitive vertex format: pos(3) + normal(3) + uv(2) = 8 float32 per vertex.
const (
	WorldPrimBox      uint8 = 1
	WorldPrimSphere   uint8 = 2
	WorldPrimCylinder uint8 = 3
	WorldPrimCapsule  uint8 = 4
	WorldPrimTorus    uint8 = 5
)

const (
	ShadowMapSize = 1024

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

	glWorld3DVS = "#version 330 core\n" +
		"layout(location=0) in vec3 aPos;\n" +
		"layout(location=1) in vec3 aNorm;\n" +
		"layout(location=2) in vec2 aUV;\n" +
		"uniform mat4 uLightVP;\n" +
		"uniform vec3 uObjPos;\n" +
		"uniform vec3 uObjRot;\n" +
		"uniform vec3 uObjScale;\n" +
		"uniform int uIsTorus;\n" +
		"uniform vec3 uCamPos;\n" +
		"uniform vec2 uYaw;\n" +
		"uniform vec2 uPitch;\n" +
		"uniform vec2 uRoll;\n" +
		"uniform vec2 uScale;\n" +
		"uniform float uNear;\n" +
		"uniform float uFar;\n" +
		"out vec3 vWorldPos;\n" +
		"out vec3 vWorldNorm;\n" +
		"out vec2 vUV;\n" +
		"out float vCamZ;\n" +
		"out vec4 vLightPos;\n" +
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
		"  vec3 invS = 1.0 / max(abs(uObjScale), vec3(0.0001));\n" +
		"  vec3 worldN = (uIsTorus != 0) ? normalize(rotateEuler(aNorm, uObjRot)) : normalize(rotateEuler(aNorm * invS, uObjRot));\n" +
		"  vec3 d = worldP - uCamPos;\n" +
		"  float x1 = d.x * uYaw.x - d.z * uYaw.y;\n" +
		"  float z1 = d.x * uYaw.y + d.z * uYaw.x;\n" +
		"  float y2 = d.y * uPitch.x - z1 * uPitch.y;\n" +
		"  float z2 = d.y * uPitch.y + z1 * uPitch.x;\n" +
		"  float x3 = x1 * uRoll.x - y2 * uRoll.y;\n" +
		"  float y3 = x1 * uRoll.y + y2 * uRoll.x;\n" +
		"  float ndcZ = ((uFar + uNear) * z2 - 2.0 * uFar * uNear) / (uFar - uNear);\n" +
		"  vWorldPos = worldP;\n" +
		"  vWorldNorm = worldN;\n" +
		"  vUV = aUV;\n" +
		"  vCamZ = z2;\n" +
		"  vLightPos = uLightVP * vec4(worldP, 1.0);\n" +
		"  gl_Position = vec4(x3 * uScale.x, y3 * uScale.y, ndcZ, z2);\n" +
		"}\n\x00"

	glWorld3DFS = "#version 330 core\n" +
		"in vec3 vWorldPos;\n" +
		"in vec3 vWorldNorm;\n" +
		"in vec2 vUV;\n" +
		"in float vCamZ;\n" +
		"in vec4 vLightPos;\n" +
		"uniform sampler2D uShadowMap;\n" +
		"uniform int uHasShadow;\n" +
		"uniform sampler2D uTex;\n" +
		"uniform int uHasTex;\n" +
		"uniform vec3 uCamPos;\n" +
		"uniform vec3 uBaseColor;\n" +
		"uniform vec3 uEmissive;\n" +
		"uniform float uGlow;\n" +
		"uniform float uRoughness;\n" +
		"uniform float uMetalness;\n" +
		"uniform float uOpacity;\n" +
		"uniform int uPattern;\n" +
		"uniform int uAdditive;\n" +
		"uniform vec3 uSunDir;\n" +
		"uniform vec3 uSunColor;\n" +
		"uniform float uSunIntensity;\n" +
		"uniform vec3 uSkyColor;\n" +
		"uniform vec3 uHorizonColor;\n" +
		"uniform float uAmbient;\n" +
		"uniform float uFog;\n" +
		"uniform float uExposure;\n" +
		"uniform int uTonemap;\n" +
		"uniform int uLightCount;\n" +
		"uniform vec4 uLightPosI[16];\n" +
		"uniform vec3 uLightCol[16];\n" +
		"out vec4 fragColor;\n" +
		"float hash21(vec2 p) {\n" +
		"  p = fract(p * vec2(123.34, 456.21));\n" +
		"  p += dot(p, p + 45.32);\n" +
		"  return fract(p.x * p.y);\n" +
		"}\n" +
		"float calcShadow(float ndl) {\n" +
		"  if (uHasShadow == 0) return 1.0;\n" +
		"  vec3 proj = vLightPos.xyz / max(vLightPos.w, 0.0001);\n" +
		"  proj = proj * 0.5 + 0.5;\n" +
		"  if (proj.z > 1.0 || proj.x < 0.0 || proj.x > 1.0 || proj.y < 0.0 || proj.y > 1.0) return 1.0;\n" +
		"  float bias = max(0.004 * (1.0 - ndl), 0.0012);\n" +
		"  vec2 texel = 1.0 / vec2(textureSize(uShadowMap, 0));\n" +
		"  float lit = 0.0;\n" +
		"  for (int x = -1; x <= 1; x++) {\n" +
		"    for (int y = -1; y <= 1; y++) {\n" +
		"      float d = texture(uShadowMap, proj.xy + vec2(x, y) * texel).r;\n" +
		"      lit += (proj.z - bias <= d) ? 1.0 : 0.0;\n" +
		"    }\n" +
		"  }\n" +
		"  return lit / 9.0;\n" +
		"}\n" +
		"void main() {\n" +
		"  vec3 albedo = uBaseColor;\n" +
		"  if (uHasTex != 0) {\n" +
		"    albedo *= texture(uTex, vUV).rgb;\n" +
		"  }\n" +
		"  vec3 emit = uEmissive * uGlow;\n" +
		"  if (uPattern == 1) {\n" +
		"    vec2 g = abs(fract(vWorldPos.xz * 0.5 - 0.5) - 0.5);\n" +
		"    float d = min(g.x, g.y);\n" +
		"    float fw = max(fwidth(d), 0.002);\n" +
		"    float line = 1.0 - smoothstep(0.012 - fw, 0.012 + fw, d);\n" +
		"    emit = uEmissive * uGlow * line;\n" +
		"  } else if (uPattern == 2) {\n" +
		"    float c = mod(floor(vWorldPos.x * 1.5) + floor(vWorldPos.z * 1.5), 2.0);\n" +
		"    albedo *= mix(0.62, 1.18, c);\n" +
		"  } else if (uPattern == 3) {\n" +
		"    float n = hash21(floor(vUV * 24.0 + vWorldPos.xz * 2.0));\n" +
		"    albedo *= mix(0.82, 1.18, n);\n" +
		"  } else if (uPattern == 4) {\n" +
		"    float bd = min(min(vUV.x, 1.0 - vUV.x), min(vUV.y, 1.0 - vUV.y));\n" +
		"    float fw = max(fwidth(bd), 0.0015);\n" +
		"    float edge = 1.0 - smoothstep(0.018 - fw, 0.018 + fw, bd);\n" +
		"    albedo = mix(albedo, uEmissive, edge * 0.35);\n" +
		"    emit = uEmissive * max(uGlow, 1.2) * edge;\n" +
		"  }\n" +
		"  vec3 N = normalize(vWorldNorm);\n" +
		"  vec3 V = normalize(uCamPos - vWorldPos);\n" +
		"  if (uAdditive != 0) {\n" +
		"    float fres = pow(abs(dot(N, V)), 1.5);\n" +
		"    float fogA = exp(-max(vCamZ, 0.0) * max(uFog, 0.0));\n" +
		"    vec3 beam = uBaseColor + uEmissive * max(uGlow, 1.0);\n" +
		"    fragColor = vec4(beam * fogA, clamp(uOpacity, 0.0, 1.0) * fres);\n" +
		"    return;\n" +
		"  }\n" +
		"  float rough = clamp(uRoughness, 0.05, 1.0);\n" +
		"  float metal = clamp(uMetalness, 0.0, 1.0);\n" +
		"  float shin = mix(128.0, 4.0, rough * rough);\n" +
		"  vec3 F0 = mix(vec3(0.04), albedo, metal);\n" +
		"  vec3 diffAlb = albedo * (1.0 - metal);\n" +
		"  float hemi = 0.5 * N.y + 0.5;\n" +
		"  vec3 lit = diffAlb * mix(uHorizonColor, uSkyColor, hemi) * (uAmbient * 2.0);\n" +
		"  vec3 L = normalize(-uSunDir);\n" +
		"  float ndl = max(dot(N, L), 0.0);\n" +
		"  vec3 H = normalize(L + V);\n" +
		"  float specPow = pow(max(dot(N, H), 0.0), shin) * (0.25 + 0.75 * (1.0 - rough));\n" +
		"  float sh = calcShadow(ndl);\n" +
		"  lit += (diffAlb * ndl + F0 * specPow) * uSunColor * uSunIntensity * sh;\n" +
		"  for (int i = 0; i < 16; i++) {\n" +
		"    if (i >= uLightCount) break;\n" +
		"    vec3 ld = uLightPosI[i].xyz - vWorldPos;\n" +
		"    float d2 = dot(ld, ld);\n" +
		"    float att = uLightPosI[i].w / (1.0 + d2 * 0.14);\n" +
		"    vec3 pl = ld * inversesqrt(max(d2, 0.0001));\n" +
		"    float pndl = max(dot(N, pl), 0.0);\n" +
		"    vec3 ph = normalize(pl + V);\n" +
		"    float ps = pow(max(dot(N, ph), 0.0), shin) * (0.2 + 0.8 * (1.0 - rough));\n" +
		"    lit += (diffAlb * pndl + F0 * ps) * uLightCol[i] * att;\n" +
		"  }\n" +
		"  vec3 col = lit + emit;\n" +
		"  float fogF = 1.0 - exp(-max(vCamZ, 0.0) * max(uFog, 0.0));\n" +
		"  col = mix(col, uHorizonColor, clamp(fogF, 0.0, 1.0));\n" +
		"  fragColor = vec4(col, clamp(uOpacity, 0.0, 1.0));\n" +
		"}\n\x00"
)

// BuildLightVPMatrix computes a column-major orthographic view-projection matrix
// centered around the camera XZ position along sunDir for directional shadow mapping.
func BuildLightVPMatrix(sunDir, camPos Vec3) [16]float32 {
	f := vecNorm(sunDir)
	if f.X == 0 && f.Y == 0 && f.Z == 0 {
		f = vecNorm(Vec3{-0.45, -0.80, -0.35})
	}
	target := Vec3{camPos.X, 0, camPos.Z}
	eye := Vec3{target.X - f.X*25, target.Y - f.Y*25, target.Z - f.Z*25}
	zAxis := Vec3{-f.X, -f.Y, -f.Z}
	upRef := Vec3{0, 1, 0}
	if math.Abs(f.Y) > 0.99 {
		upRef = Vec3{0, 0, 1}
	}
	rAxis := vecNorm(vecCross(upRef, zAxis))
	uAxis := vecCross(zAxis, rAxis)

	const half = 22.0
	const near = 1.0
	const far = 65.0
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

// BuildUnitSphereVerts generates a unit-radius sphere with smooth normals and UVs.
func BuildUnitSphereVerts(segs, rings int) []float32 {
	var v []float32
	for r := range rings {
		t0 := float64(r) / float64(rings)
		t1 := float64(r+1) / float64(rings)
		phi0 := t0 * math.Pi
		phi1 := t1 * math.Pi
		y0, sr0 := float32(math.Cos(phi0)), float32(math.Sin(phi0))
		y1, sr1 := float32(math.Cos(phi1)), float32(math.Sin(phi1))
		for s := range segs {
			u0 := float64(s) / float64(segs)
			u1 := float64(s+1) / float64(segs)
			th0 := u0 * 2 * math.Pi
			th1 := u1 * 2 * math.Pi
			c0, sn0 := float32(math.Cos(th0)), float32(math.Sin(th0))
			c1, sn1 := float32(math.Cos(th1)), float32(math.Sin(th1))
			a := [3]float32{sr0 * c0, y0, sr0 * sn0}
			b := [3]float32{sr0 * c1, y0, sr0 * sn1}
			c := [3]float32{sr1 * c1, y1, sr1 * sn1}
			d := [3]float32{sr1 * c0, y1, sr1 * sn0}
			v = pushPNU(v, a[0], a[1], a[2], a[0], a[1], a[2], float32(u0), float32(t0))
			v = pushPNU(v, c[0], c[1], c[2], c[0], c[1], c[2], float32(u1), float32(t1))
			v = pushPNU(v, b[0], b[1], b[2], b[0], b[1], b[2], float32(u1), float32(t0))
			v = pushPNU(v, a[0], a[1], a[2], a[0], a[1], a[2], float32(u0), float32(t0))
			v = pushPNU(v, d[0], d[1], d[2], d[0], d[1], d[2], float32(u0), float32(t1))
			v = pushPNU(v, c[0], c[1], c[2], c[0], c[1], c[2], float32(u1), float32(t1))
		}
	}
	return v
}

// BuildUnitCylinderVerts generates a radius-1, height-1 cylinder centered at the origin.
func BuildUnitCylinderVerts(segs int) []float32 {
	var v []float32
	for s := range segs {
		u0 := float64(s) / float64(segs)
		u1 := float64(s+1) / float64(segs)
		th0, th1 := u0*2*math.Pi, u1*2*math.Pi
		c0, s0 := float32(math.Cos(th0)), float32(math.Sin(th0))
		c1, s1 := float32(math.Cos(th1)), float32(math.Sin(th1))
		// Side quad
		v = pushPNU(v, c0, -0.5, s0, c0, 0, s0, float32(u0), 0)
		v = pushPNU(v, c1, 0.5, s1, c1, 0, s1, float32(u1), 1)
		v = pushPNU(v, c1, -0.5, s1, c1, 0, s1, float32(u1), 0)
		v = pushPNU(v, c0, -0.5, s0, c0, 0, s0, float32(u0), 0)
		v = pushPNU(v, c0, 0.5, s0, c0, 0, s0, float32(u0), 1)
		v = pushPNU(v, c1, 0.5, s1, c1, 0, s1, float32(u1), 1)
		// Top cap
		v = pushPNU(v, 0, 0.5, 0, 0, 1, 0, 0.5, 0.5)
		v = pushPNU(v, c0, 0.5, s0, 0, 1, 0, 0.5+0.5*c0, 0.5+0.5*s0)
		v = pushPNU(v, c1, 0.5, s1, 0, 1, 0, 0.5+0.5*c1, 0.5+0.5*s1)
		// Bottom cap
		v = pushPNU(v, 0, -0.5, 0, 0, -1, 0, 0.5, 0.5)
		v = pushPNU(v, c1, -0.5, s1, 0, -1, 0, 0.5+0.5*c1, 0.5+0.5*s1)
		v = pushPNU(v, c0, -0.5, s0, 0, -1, 0, 0.5+0.5*c0, 0.5+0.5*s0)
	}
	return v
}

// BuildUnitCapsuleVerts generates a radius-1 capsule with total height 2 (half-cyl 0.5 + hemi 0.5? actually body [-0.5,0.5] radius 1).
// For clean uniform scaling by (r, h/2, r), the capsule has radius 0.5 and total height 1 (hemispheres r=0.5, body=0)?
// No: standard unit capsule uses radius 0.5, cylinder body 0.5 (y in [-0.25, 0.25]), hemispheres r=0.5 -> total height 1.5;
// better: radius 1, cylinder body 1 (y in [-0.5, 0.5]), scaled nicely as a pill for Prop3D(radius=r, height=h).
func BuildUnitCapsuleVerts(segs, hemiRings int) []float32 {
	var v []float32
	const bodyHalf = float32(0.5)
	for s := range segs {
		u0 := float64(s) / float64(segs)
		u1 := float64(s+1) / float64(segs)
		th0, th1 := u0*2*math.Pi, u1*2*math.Pi
		c0, s0 := float32(math.Cos(th0)), float32(math.Sin(th0))
		c1, s1 := float32(math.Cos(th1)), float32(math.Sin(th1))
		// Middle cylinder body
		v = pushPNU(v, c0, -bodyHalf, s0, c0, 0, s0, float32(u0), 0.25)
		v = pushPNU(v, c1, bodyHalf, s1, c1, 0, s1, float32(u1), 0.75)
		v = pushPNU(v, c1, -bodyHalf, s1, c1, 0, s1, float32(u1), 0.25)
		v = pushPNU(v, c0, -bodyHalf, s0, c0, 0, s0, float32(u0), 0.25)
		v = pushPNU(v, c0, bodyHalf, s0, c0, 0, s0, float32(u0), 0.75)
		v = pushPNU(v, c1, bodyHalf, s1, c1, 0, s1, float32(u1), 0.75)
	}
	// Top and bottom hemispheres
	for _, sign := range []float32{1, -1} {
		for r := range hemiRings {
			t0 := float64(r) / float64(hemiRings)
			t1 := float64(r+1) / float64(hemiRings)
			phi0 := t0 * (math.Pi * 0.5)
			phi1 := t1 * (math.Pi * 0.5)
			y0, sr0 := sign*float32(math.Sin(phi0)), float32(math.Cos(phi0))
			y1, sr1 := sign*float32(math.Sin(phi1)), float32(math.Cos(phi1))
			for s := range segs {
				u0 := float64(s) / float64(segs)
				u1 := float64(s+1) / float64(segs)
				th0, th1 := u0*2*math.Pi, u1*2*math.Pi
				c0, s0 := float32(math.Cos(th0)), float32(math.Sin(th0))
				c1, s1 := float32(math.Cos(th1)), float32(math.Sin(th1))
				ny0, ny1 := y0, y1
				py0, py1 := sign*bodyHalf+y0, sign*bodyHalf+y1
				v = pushPNU(v, sr0*c0, py0, sr0*s0, sr0*c0, ny0, sr0*s0, float32(u0), float32(t0))
				v = pushPNU(v, sr1*c1, py1, sr1*s1, sr1*c1, ny1, sr1*s1, float32(u1), float32(t1))
				v = pushPNU(v, sr0*c1, py0, sr0*s1, sr0*c1, ny0, sr0*s1, float32(u1), float32(t0))
				v = pushPNU(v, sr0*c0, py0, sr0*s0, sr0*c0, ny0, sr0*s0, float32(u0), float32(t0))
				v = pushPNU(v, sr1*c0, py1, sr1*s0, sr1*c0, ny1, sr1*s0, float32(u0), float32(t1))
				v = pushPNU(v, sr1*c1, py1, sr1*s1, sr1*c1, ny1, sr1*s1, float32(u1), float32(t1))
			}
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
