package desktop

// PreviewTexture holds an uploaded RGBA8 texture snapshot for headless preview rendering.
type PreviewTexture struct {
	Width  int
	Height int
	RGBA   []byte
}

// RGBA represents an 8-bit sRGB color with alpha.
type RGBA struct {
	R, G, B, A uint8
}

// Vec3 is a 3D vector in world or camera space.
type Vec3 struct {
	X, Y, Z float64
}

func vecCross(a, b Vec3) Vec3 {
	return Vec3{
		a.Y*b.Z - a.Z*b.Y,
		a.Z*b.X - a.X*b.Z,
		a.X*b.Y - a.Y*b.X,
	}
}

func vecDot(a, b Vec3) float64 {
	return a.X*b.X + a.Y*b.Y + a.Z*b.Z
}

// GlyphUV stores normalized texture coordinates and em-normalized layout metrics.
type GlyphUV struct {
	U0, V0, U1, V1 float32
	OffX, OffY     float32
	W, H, Adv      float32
}

// Mesh3DLight is a point light source for 3D scenes.
type Mesh3DLight struct {
	Pos       Vec3
	R, G, B   float64
	Intensity float64
}

// Camera3D describes a perspective 3D camera with Euler yaw/pitch/roll.
type Camera3D struct {
	Pos              Vec3
	Yaw, Pitch, Roll float64
	FOVDeg           float64
}

// Sun3D describes the directional key light in a World3D scene.
type Sun3D struct {
	Dir       Vec3
	Color     RGBA
	Intensity float64
	Shadows   uint8
}

// Environment3D describes sky, horizon, ambient, fog, bloom, exposure, and tonemapping.
type Environment3D struct {
	Sky      RGBA
	Horizon  RGBA
	Ambient  float64
	Fog      float64
	Bloom    float64
	Exposure float64
	Tonemap  uint8
}

// Material3D describes PBR-lite surface properties and optional procedural pattern.
type Material3D struct {
	Name         string
	Color        RGBA
	Emissive     RGBA
	Roughness    float64
	Metalness    float64
	Glow         float64
	Opacity      float64
	Pattern      uint8
	Blend        uint8 // 0=normal, 1=add (volumetric Fresnel)
	Texture      uint32
	RoughnessMap uint32
	MetalnessMap uint32
	NormalMap    uint32
	EmissiveMap  uint32
	DoubleSided  uint8
	UVScale      Vec2
	AlphaMode    uint8 // AlphaAuto, AlphaOpaque, AlphaMask or AlphaBlend

	// Renderer-only: glTF has no counterpart, so the GLB export drops these.
	DetailNormalMap    uint32
	DetailRoughnessMap uint32
	DetailScale        float64
	HeightMap          uint32
	ParallaxDepth      float64
	Shader             string
}

const (
	AlphaAuto   uint8 = iota // opacity < 1 blends, transparent texels are cut out
	AlphaOpaque              // opacity and texture alpha are ignored
	AlphaMask                // cut out below 0.5
	AlphaBlend               // texture alpha times opacity, no depth write
)

// Blended reports whether the material is drawn in the alpha pass, which keeps
// scene order, writes no depth and casts no shadow.
func (m Material3D) Blended() bool {
	return m.Blend == 0 && (m.AlphaMode == AlphaBlend || (m.AlphaMode == AlphaAuto && m.Opacity < 0.999))
}

// Vec2 is a 2D point in pixel or profile space.
type Vec2 struct {
	X, Y float64
}

// Prop3D is a single cached-primitive instance inside a World3D scene.
type Prop3D struct {
	Name         string
	MeshKind     uint8 // 1=box, 2=sphere, 3=cylinder, 4=capsule, 5=torus, 6=bevel, 7=lathe, 8=extrude
	MeshSize     Vec3
	MeshRadius   float64
	MeshSegments int
	MeshProfile  []Vec2
	MeshHoles    [][]Vec2
	MeshUVMode   uint8       // 0=meters, 1=normalized
	MeshDeform   [5]float64  // arch, cup, twist, wave, noise
	CustomMesh   *MeshData3D // optional prebuilt triangle mesh (used by GLB preview)
	CustomKey    string      // cache key for CustomMesh
	Pos          Vec3
	Rot          Vec3
	Scale        Vec3
	Material     Material3D
}

// World3D is a complete declarative 3D scene rendered via RenderWorld.
type World3D struct {
	Cam           Camera3D
	Sun           Sun3D
	Env           Environment3D
	Props         []Prop3D
	Lights        []Mesh3DLight
	CullBackfaces bool // when true, enables GL_CULL_FACE on single-sided props for glTF parity
}

// FrameTelemetry captures per-frame GPU draw statistics for runtime verification.
type FrameTelemetry struct {
	DrawCalls    int
	OverlayVerts int
	FontVerts    int
	RasterVerts  int
	MSAA         bool
	LastFrameNs  int64
}

// InputEvent represents a live window, keyboard, or pointer event.
type InputEvent struct {
	Kind string
	Key  string
	X, Y int
}

// WindowConfig configures native desktop window creation.
type WindowConfig struct {
	Width        int
	Height       int
	Title        string
	TargetFPS    float64
	UnlimitedFPS bool
	CursorLocked bool
}

// FrameSnapshot captures the current frame input state after pumping events.
type FrameSnapshot struct {
	Status    string
	Key       string
	Keys      []string
	MouseX    int
	MouseY    int
	WheelX    float64
	WheelY    float64
	MouseDown int
}

// PCMPlayer controls playback of a single synthesized PCM stream.
type PCMPlayer interface {
	Play()
	Pause()
	IsPlaying() bool
	Close() error
}

// LockedMouseDelta computes relative pointer motion from client center, ignoring synthetic recenter events.
func LockedMouseDelta(ix, iy, cx, cy int32) (dx, dy float64, moved bool) {
	if ix == cx && iy == cy {
		return 0, 0, false
	}
	return float64(ix - cx), float64(iy - cy), true
}
