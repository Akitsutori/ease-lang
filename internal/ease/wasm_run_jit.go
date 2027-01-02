package ease

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"ease-lang/internal/desktop"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

const wasmRunMaxMemoryPages = 32768 // 2 GiB

// TryRunWasmGUI runs a screen-using Ease program via the in-process wazero JIT + internal/desktop OpenGL 3.3 backend.
// Returns handled=false if the program is not eligible so callers can fall back to the AST evaluator.
func TryRunWasmGUI(source, sourcePath string, out, errOut io.Writer, headlessFrames int) (bool, int, error) {
	return TryRunWasmGUIWithOptions(source, sourcePath, out, errOut, headlessFrames, GLBExportOptions{})
}

// TryRunWasmGUIWithOptions runs a screen-using Ease program via the wazero JIT with optional GLB export LOD settings.
func TryRunWasmGUIWithOptions(source, sourcePath string, out, errOut io.Writer, headlessFrames int, glbOpts GLBExportOptions) (bool, int, error) {
	if runtime.GOOS != "windows" && headlessFrames <= 0 {
		return false, 0, nil
	}
	prog, err := ParseProgramFromFile(source, sourcePath)
	if err != nil {
		return false, 0, nil
	}
	if !progUsesScreenParsed(prog) {
		return false, 0, nil
	}
	if ok, _ := canCompileToWasmExe(prog, headlessFrames > 0); !ok {
		return false, 0, nil
	}
	wasmBytes, err := compileParsedProgramToWasmForHost(prog, source, sourcePath)
	if err != nil {
		return false, 0, nil
	}

	if headlessFrames == 0 && MainThreadDispatch != nil {
		resCh := make(chan int, 1)
		errCh := make(chan error, 1)
		MainThreadDispatch(func() {
			code, runErr := runWasmBytesDesktopOpts(wasmBytes, out, errOut, 0, glbOpts)
			resCh <- code
			errCh <- runErr
		})
		return true, <-resCh, <-errCh
	}

	code, runErr := runWasmBytesDesktopOpts(wasmBytes, out, errOut, headlessFrames, glbOpts)
	return true, code, runErr
}

type wasmJITState struct {
	ctx            context.Context
	out            io.Writer
	errOut         io.Writer
	headlessFrames int
	frameCount     int
	win            *desktop.Window
	gl             *desktop.GLRenderer
	targetFPS      float64
	blitRGBA       []byte
	ovVerts        []float32
	ovRuns         []desktop.OverlayRun
	sprites        []desktop.SpriteQuad
	fontVertsArr   [3][]float32
	nextTexHandle  uint32
	texPixels      map[uint32]glbTexture
	glbOpts        GLBExportOptions
	rt             wazero.Runtime
	compiledMod    wazero.CompiledModule
	parWorkers     []api.Module
	dirty          bool
	events         []desktop.InputEvent
	startMono      time.Time
	exited         bool
	exitCode       int
	exitMsg        string
	bgmMu          sync.Mutex
	bgmPlayer      desktop.PCMPlayer
	bgmStop        chan struct{}
}

func (s *wasmJITState) closeAudio() {
	s.bgmMu.Lock()
	if s.bgmStop != nil {
		close(s.bgmStop)
		s.bgmStop = nil
	}
	if s.bgmPlayer != nil {
		_ = s.bgmPlayer.Close()
		s.bgmPlayer = nil
	}
	s.bgmMu.Unlock()
}

func jitReadStr(mod api.Module, ptr, length uint32) string {
	if length == 0 {
		return ""
	}
	mem := mod.Memory()
	if mem == nil {
		return ""
	}
	buf, ok := mem.Read(ptr, length)
	if !ok {
		return ""
	}
	return string(buf)
}

func jitAllocBytes(ctx context.Context, mod api.Module, data []byte) (uint32, uint32) {
	if len(data) == 0 {
		return 0, 0
	}
	allocFn := mod.ExportedFunction("ease_alloc")
	res, err := allocFn.Call(ctx, uint64(len(data)))
	if err != nil || len(res) == 0 {
		return 0, 0
	}
	ptr := uint32(res[0])
	_ = mod.Memory().Write(ptr, data)
	return ptr, uint32(len(data))
}

func jitReadF32(b []byte, off int) float64 {
	return float64(math.Float32frombits(binary.LittleEndian.Uint32(b[off : off+4])))
}

func jitReadF64(b []byte, off int) float64 {
	return math.Float64frombits(binary.LittleEndian.Uint64(b[off : off+8]))
}

func jitReadU32(b []byte, off int) uint32 {
	return binary.LittleEndian.Uint32(b[off : off+4])
}

func (s *wasmJITState) hostOpenScreen(_ context.Context, mod api.Module, w, h float64, titlePtr, titleLen uint32, fps float64, cursorLocked uint32) {
	s.targetFPS = fps
	if s.headlessFrames > 0 || s.win != nil {
		return
	}
	title := jitReadStr(mod, titlePtr, titleLen)
	s.win = desktop.OpenWindow(desktop.WindowConfig{
		Width:        max(1, int(math.Round(w))),
		Height:       max(1, int(math.Round(h))),
		Title:        title,
		TargetFPS:    fps,
		CursorLocked: cursorLocked != 0,
	})
	if s.win != nil {
		if icons, err := loadWindowIcons(); err == nil {
			s.win.SetIcons(icons)
		}
		s.gl = s.win.GL()
	}
}

func (s *wasmJITState) hostClearScreen(_ context.Context, mod api.Module, bgPtr, bgLen uint32) {
	if s.gl == nil {
		return
	}
	col := parseColor(jitReadStr(mod, bgPtr, bgLen))
	s.gl.Clear(toDesktopRGBA(col))
	s.ovVerts = s.ovVerts[:0]
	for i := range s.fontVertsArr {
		s.fontVertsArr[i] = s.fontVertsArr[i][:0]
	}
	s.dirty = true
}

func (s *wasmJITState) hostBlitGrid(_ context.Context, mod api.Module, dataPtr, width, height uint32) {
	if s.gl == nil || width == 0 || height == 0 {
		return
	}
	mem := mod.Memory()
	w, h := int(width), int(height)
	if mem == nil || w > maxCanvasPixels/h {
		return
	}
	raw, ok := mem.Read(dataPtr, uint32(w*h*8))
	if !ok {
		return
	}
	total := w * h
	if len(s.blitRGBA) != total*4 {
		s.blitRGBA = make([]byte, total*4)
	}
	desktop.UnpackBlitRGBA(raw, s.blitRGBA, total)
	s.gl.BlitRGBA(s.blitRGBA, w, h)
	s.dirty = true
}

func (s *wasmJITState) saveTexPixels(handle uint32, w, h int, rgba []byte) {
	if s.texPixels == nil {
		s.texPixels = make(map[uint32]glbTexture)
	}
	s.texPixels[handle] = glbTexture{Width: w, Height: h, RGBA: rgba}
}

func (s *wasmJITState) hostUploadTexture(_ context.Context, mod api.Module, dataPtr, width, height uint32) uint32 {
	if width == 0 || height == 0 {
		return 0
	}
	mem := mod.Memory()
	w, h := int(width), int(height)
	if mem == nil || w > maxCanvasPixels/h {
		return 0
	}
	raw, ok := mem.Read(dataPtr, uint32(w*h*8))
	if !ok {
		return 0
	}
	total := w * h
	rgba := make([]byte, total*4)
	desktop.UnpackBlitRGBA(raw, rgba, total)
	s.nextTexHandle++
	handle := s.nextTexHandle
	s.saveTexPixels(handle, w, h, rgba)
	if s.gl != nil {
		s.gl.UploadTexture(handle, rgba, w, h)
	}
	return handle
}

func (s *wasmJITState) hostUploadRGBA(_ context.Context, mod api.Module, dataPtr, width, height uint32) uint32 {
	if width == 0 || height == 0 {
		return 0
	}
	mem := mod.Memory()
	w, h := int(width), int(height)
	if mem == nil || w > maxCanvasPixels/h {
		return 0
	}
	raw, ok := mem.Read(dataPtr, uint32(w*h*4))
	if !ok {
		return 0
	}
	rgba := make([]byte, w*h*4)
	copy(rgba, raw)
	s.nextTexHandle++
	handle := s.nextTexHandle
	s.saveTexPixels(handle, w, h, rgba)
	if s.gl != nil {
		s.gl.UploadTexture(handle, rgba, w, h)
	}
	return handle
}

func (s *wasmJITState) hostUploadImageBytes(_ context.Context, mod api.Module, dataPtr, count uint32) uint32 {
	if count == 0 {
		return 0
	}
	mem := mod.Memory()
	if mem == nil {
		return 0
	}
	rawF64, ok := mem.Read(dataPtr, count*8)
	if !ok {
		return 0
	}
	raw := make([]byte, count)
	for i := range count {
		fv := math.Float64frombits(binary.LittleEndian.Uint64(rawF64[i*8 : i*8+8]))
		if math.IsNaN(fv) || math.IsInf(fv, 0) || fv < 0 || fv > 255 {
			return 0
		}
		raw[i] = byte(int(fv))
	}
	w, h, rgba, err := desktop.DecodeImageBytesRGBA(raw)
	if err != nil {
		return 0
	}
	s.nextTexHandle++
	handle := s.nextTexHandle
	s.saveTexPixels(handle, w, h, rgba)
	if s.gl != nil {
		s.gl.UploadTexture(handle, rgba, w, h)
	}
	return handle
}

func jitReadBlend(buf []byte, off int) (float64, bool) {
	return jitReadF32(buf, off), buf[off+4] == 1
}

func flattenGlbGroupsToProps(groups []glbGroup, parent desktop.Transform3D, out *[]desktop.Prop3D) {
	for _, g := range groups {
		worldX := desktop.ComposeTransform3D(parent, desktop.Transform3D{Pos: g.Pos, Rot: g.Rot, Scale: g.Scale})
		for _, p := range g.Props {
			px := desktop.ComposeTransform3D(worldX, desktop.Transform3D{Pos: p.Pos, Rot: p.Rot, Scale: p.Scale})
			p.Pos, p.Rot, p.Scale = px.Pos, px.Rot, px.Scale
			*out = append(*out, p)
		}
		if len(g.Groups) > 0 {
			flattenGlbGroupsToProps(g.Groups, worldX, out)
		}
	}
}

func jitDecodeWorld3D(mod api.Module, buf []byte) (desktop.World3D, glbScene, bool) {
	var w desktop.World3D
	var scene glbScene
	if len(buf) < 104 {
		return w, scene, false
	}
	fov := jitReadF32(buf, 24)
	if fov <= 1 || fov >= 179 {
		fov = 70
	}
	w.Cam = desktop.Camera3D{
		Pos:    desktop.Vec3{X: jitReadF32(buf, 0), Y: jitReadF32(buf, 4), Z: jitReadF32(buf, 8)},
		Yaw:    jitReadF32(buf, 12),
		Pitch:  jitReadF32(buf, 16),
		Roll:   jitReadF32(buf, 20),
		FOVDeg: fov,
	}
	w.Sun = desktop.Sun3D{
		Dir:       desktop.Vec3{X: jitReadF32(buf, 28), Y: jitReadF32(buf, 32), Z: jitReadF32(buf, 36)},
		Color:     toDesktopRGBA(parseColor(jitReadStr(mod, jitReadU32(buf, 40), jitReadU32(buf, 44)))),
		Intensity: jitReadF32(buf, 48),
		Shadows:   buf[52],
	}
	w.Env = desktop.Environment3D{
		Sky:      toDesktopRGBA(parseColor(jitReadStr(mod, jitReadU32(buf, 56), jitReadU32(buf, 60)))),
		Horizon:  toDesktopRGBA(parseColor(jitReadStr(mod, jitReadU32(buf, 64), jitReadU32(buf, 68)))),
		Ambient:  jitReadF32(buf, 72),
		Fog:      jitReadF32(buf, 76),
		Bloom:    jitReadF32(buf, 80),
		Exposure: jitReadF32(buf, 84),
		Tonemap:  buf[88],
	}
	propCount := int(jitReadU32(buf, 92))
	groupCount := int(jitReadU32(buf, 96))
	lightCount := int(jitReadU32(buf, 100))
	off := 104
	scene.Props = make([]desktop.Prop3D, 0, propCount)
	for range propCount {
		prop, keep, okProp := jitReadGlbProp(mod, buf, &off)
		if !okProp {
			return w, scene, false
		}
		if keep {
			scene.Props = append(scene.Props, prop)
		}
	}
	groups, okGrp := decodeGlbGroupsFromBuf(mod, buf, &off, groupCount)
	if !okGrp || off+lightCount*24 > len(buf) {
		return w, scene, false
	}
	scene.Groups = groups
	w.Lights = make([]desktop.Mesh3DLight, 0, lightCount)
	for range lightCount {
		c := parseColor(jitReadStr(mod, jitReadU32(buf, off+16), jitReadU32(buf, off+20)))
		w.Lights = append(w.Lights, desktop.Mesh3DLight{
			Pos:       desktop.Vec3{X: jitReadF32(buf, off), Y: jitReadF32(buf, off+4), Z: jitReadF32(buf, off+8)},
			R:         float64(c.R) / 255.0,
			G:         float64(c.G) / 255.0,
			B:         float64(c.B) / 255.0,
			Intensity: jitReadF32(buf, off+12),
		})
		off += 24
	}
	return w, scene, true
}

func (s *wasmJITState) hostRenderWorld(_ context.Context, mod api.Module, ptr, length uint32) {
	if s.gl == nil || length < 104 {
		return
	}
	buf, ok := mod.Memory().Read(ptr, length)
	if !ok {
		return
	}
	w, scene, okDec := jitDecodeWorld3D(mod, buf)
	if !okDec {
		return
	}
	w.Props = append(w.Props, scene.Props...)
	flattenGlbGroupsToProps(scene.Groups, desktop.Transform3D{Scale: desktop.Vec3{X: 1, Y: 1, Z: 1}}, &w.Props)
	s.gl.RenderWorld(&w)
	s.dirty = true
}

func jitReadPackedProp3D(mod api.Module, buf []byte, off int) (desktop.Prop3D, bool) {
	kind := buf[off]
	if kind == 0 {
		return desktop.Prop3D{}, false
	}
	col := desktop.RGBA{R: 203, G: 213, B: 225, A: 255}
	if cs := jitReadStr(mod, jitReadU32(buf, off+52), jitReadU32(buf, off+56)); cs != "" {
		col = toDesktopRGBA(parseColor(cs))
	}
	return desktop.Prop3D{
		MeshKind:   kind,
		MeshUVMode: buf[off+1],
		MeshSize:   desktop.Vec3{X: jitReadF32(buf, off+4), Y: jitReadF32(buf, off+8), Z: jitReadF32(buf, off+12)},
		Pos:        desktop.Vec3{X: jitReadF32(buf, off+16), Y: jitReadF32(buf, off+20), Z: jitReadF32(buf, off+24)},
		Rot:        desktop.Vec3{X: jitReadF32(buf, off+28), Y: jitReadF32(buf, off+32), Z: jitReadF32(buf, off+36)},
		Scale:      desktop.Vec3{X: jitReadF32(buf, off+40), Y: jitReadF32(buf, off+44), Z: jitReadF32(buf, off+48)},
		Material: desktop.Material3D{
			Color:        col,
			Emissive:     toDesktopRGBA(parseColor(jitReadStr(mod, jitReadU32(buf, off+60), jitReadU32(buf, off+64)))),
			Roughness:    jitReadF32(buf, off+68),
			Metalness:    jitReadF32(buf, off+72),
			Glow:         jitReadF32(buf, off+76),
			Opacity:      jitReadF32(buf, off+80),
			Pattern:      buf[off+84],
			Blend:        buf[off+85],
			Texture:      jitReadU32(buf, off+88),
			RoughnessMap: jitReadU32(buf, off+124),
			MetalnessMap: jitReadU32(buf, off+128),
			NormalMap:    jitReadU32(buf, off+132),
			EmissiveMap:  jitReadU32(buf, off+144),
			DoubleSided:  buf[off+2],
			UVScale:      desktop.Vec2{X: jitReadF32(buf, off+136), Y: jitReadF32(buf, off+140)},
		},
	}, true
}

func jitReadGlbProp(mod api.Module, buf []byte, off *int) (desktop.Prop3D, bool, bool) {
	if *off+glbPropRecordBytes > len(buf) {
		return desktop.Prop3D{}, false, false
	}
	prop, keep := jitReadPackedProp3D(mod, buf, *off)
	nameLen := jitReadU32(buf, *off+92)
	namePtr := jitReadU32(buf, *off+96)
	if nameLen > 0 {
		prop.Name = jitReadStr(mod, namePtr, nameLen)
	}
	matNameLen := jitReadU32(buf, *off+100)
	matNamePtr := jitReadU32(buf, *off+104)
	if matNameLen > 0 {
		prop.Material.Name = jitReadStr(mod, matNamePtr, matNameLen)
	}
	prop.Material.AlphaMode = buf[*off+3]
	prop.Material.DetailNormalMap = jitReadU32(buf, *off+168)
	prop.Material.DetailRoughnessMap = jitReadU32(buf, *off+172)
	prop.Material.DetailScale = jitReadF32(buf, *off+176)
	prop.Material.HeightMap = jitReadU32(buf, *off+180)
	prop.Material.ParallaxDepth = jitReadF32(buf, *off+184)
	shLen := jitReadU32(buf, *off+188)
	shPtr := jitReadU32(buf, *off+192)
	if shLen > 0 {
		prop.Material.Shader = jitReadStr(mod, shPtr, shLen)
	}
	prop.MeshRadius = jitReadF32(buf, *off+108)
	prop.MeshSegments = int(jitReadU32(buf, *off+112))
	profLen := int(jitReadU32(buf, *off+116))
	holeCount := int(jitReadU32(buf, *off+120))
	prop.MeshDeform = [5]float64{
		jitReadF32(buf, *off+148),
		jitReadF32(buf, *off+152),
		jitReadF32(buf, *off+156),
		jitReadF32(buf, *off+160),
		jitReadF32(buf, *off+164),
	}
	*off += glbPropRecordBytes
	if profLen < 0 || holeCount < 0 || *off+profLen*8 > len(buf) {
		return desktop.Prop3D{}, false, false
	}
	if profLen > 0 {
		prop.MeshProfile = make([]desktop.Vec2, profLen)
		for i := range profLen {
			prop.MeshProfile[i] = desktop.Vec2{
				X: jitReadF32(buf, *off),
				Y: jitReadF32(buf, *off+4),
			}
			*off += 8
		}
	}
	if holeCount > 0 {
		prop.MeshHoles = make([][]desktop.Vec2, holeCount)
		for hi := range holeCount {
			if *off+4 > len(buf) {
				return desktop.Prop3D{}, false, false
			}
			ringLen := int(jitReadU32(buf, *off))
			*off += 4
			if ringLen < 0 || *off+ringLen*8 > len(buf) {
				return desktop.Prop3D{}, false, false
			}
			if ringLen > 0 {
				ring := make([]desktop.Vec2, ringLen)
				for i := range ringLen {
					ring[i] = desktop.Vec2{
						X: jitReadF32(buf, *off),
						Y: jitReadF32(buf, *off+4),
					}
					*off += 8
				}
				prop.MeshHoles[hi] = ring
			}
		}
	}
	return prop, keep, true
}

func decodeGlbGroupsFromBuf(mod api.Module, buf []byte, off *int, count int) ([]glbGroup, bool) {
	if count <= 0 {
		return nil, true
	}
	out := make([]glbGroup, 0, count)
	for range count {
		if *off+52 > len(buf) {
			return nil, false
		}
		g := glbGroup{
			Pos:   desktop.Vec3{X: jitReadF32(buf, *off), Y: jitReadF32(buf, *off+4), Z: jitReadF32(buf, *off+8)},
			Rot:   desktop.Vec3{X: jitReadF32(buf, *off+12), Y: jitReadF32(buf, *off+16), Z: jitReadF32(buf, *off+20)},
			Scale: desktop.Vec3{X: jitReadF32(buf, *off+24), Y: jitReadF32(buf, *off+28), Z: jitReadF32(buf, *off+32)},
		}
		propCnt := int(jitReadU32(buf, *off+36))
		subCnt := int(jitReadU32(buf, *off+40))
		nameLen := jitReadU32(buf, *off+44)
		namePtr := jitReadU32(buf, *off+48)
		if nameLen > 0 {
			g.Name = jitReadStr(mod, namePtr, nameLen)
		}
		*off += 52
		g.Props = make([]desktop.Prop3D, 0, propCnt)
		for range propCnt {
			prop, keep, ok := jitReadGlbProp(mod, buf, off)
			if !ok {
				return nil, false
			}
			if keep {
				g.Props = append(g.Props, prop)
			}
		}
		sub, ok := decodeGlbGroupsFromBuf(mod, buf, off, subCnt)
		if !ok {
			return nil, false
		}
		g.Groups = sub
		out = append(out, g)
	}
	return out, true
}

// exportSceneProbe lets tests inspect the scene decoded from WASM memory.
var exportSceneProbe func(glbScene)

func (s *wasmJITState) hostExportGlb(_ context.Context, mod api.Module, ptr, length uint32, pathText uint64) uint32 {
	pathPtr := uint32(pathText >> 32)
	pathLen := uint32(pathText)
	if length < 104 || pathLen == 0 {
		return 0
	}
	buf, ok := mod.Memory().Read(ptr, length)
	if !ok {
		return 0
	}
	pathStr := jitReadStr(mod, pathPtr, pathLen)
	if pathStr == "" {
		return 0
	}
	pathStr = applyGLBPathSuffix(pathStr, s.glbOpts.PathSuffix)
	_, scene, okDec := jitDecodeWorld3D(mod, buf)
	if !okDec {
		return 0
	}
	if exportSceneProbe != nil {
		exportSceneProbe(scene)
	}
	glbBytes, err := encodeWorld3DToGLBWithOptions(scene, s.texPixels, s.glbOpts)
	if err != nil {
		return 0
	}
	if err := os.WriteFile(pathStr, glbBytes, 0o644); err != nil {
		return 0
	}
	return uint32(len(glbBytes))
}

func (s *wasmJITState) hostExportPng(_ context.Context, mod api.Module, dataPtr uint32, wh, pathText uint64) uint32 {
	w := int(uint32(wh >> 32))
	h := int(uint32(wh))
	pathPtr := uint32(pathText >> 32)
	pathLen := uint32(pathText)
	if w <= 0 || h <= 0 || w > maxCanvasPixels/h || pathLen == 0 {
		return 0
	}
	pathStr := jitReadStr(mod, pathPtr, pathLen)
	if pathStr == "" {
		return 0
	}
	raw, ok := mod.Memory().Read(dataPtr, uint32(w*h*8))
	if !ok {
		return 0
	}
	pngBytes, err := encodeF64GridToGrayPNG(raw, w, h)
	if err != nil {
		return 0
	}
	if err := os.WriteFile(pathStr, pngBytes, 0o644); err != nil {
		return 0
	}
	return uint32(len(pngBytes))
}

func (s *wasmJITState) enqueueShapeOp(mod api.Module, buf []byte, off int) int {
	if off >= len(buf) {
		return len(buf)
	}
	op := buf[off]
	off++
	startV := len(s.ovVerts) / 6
	switch op {
	case 1: // circle
		if off+46 > len(buf) {
			return len(buf)
		}
		alpha, add := jitReadBlend(buf, off+41)
		col := desktop.ApplyAlpha(toDesktopRGBA(parseColor(jitReadStr(mod, jitReadU32(buf, off+33), jitReadU32(buf, off+37)))), alpha)
		s.ovVerts = desktop.AppendOverlayCircle(s.ovVerts, float32(jitReadF64(buf, off)), float32(jitReadF64(buf, off+8)), float32(jitReadF64(buf, off+16)), buf[off+32] != 0, float32(jitReadF64(buf, off+24)), col)
		if add {
			s.ovRuns = desktop.AppendAddRun(s.ovRuns, startV, len(s.ovVerts)/6)
		}
		return off + 46
	case 2: // box
		if off+54 > len(buf) {
			return len(buf)
		}
		alpha, add := jitReadBlend(buf, off+49)
		col := desktop.ApplyAlpha(toDesktopRGBA(parseColor(jitReadStr(mod, jitReadU32(buf, off+41), jitReadU32(buf, off+45)))), alpha)
		s.ovVerts = desktop.AppendOverlayBox(s.ovVerts, float32(jitReadF64(buf, off)), float32(jitReadF64(buf, off+8)), float32(jitReadF64(buf, off+16)), float32(jitReadF64(buf, off+24)), buf[off+40] != 0, float32(jitReadF64(buf, off+32)), col)
		if add {
			s.ovRuns = desktop.AppendAddRun(s.ovRuns, startV, len(s.ovVerts)/6)
		}
		return off + 54
	case 3: // line
		if off+53 > len(buf) {
			return len(buf)
		}
		alpha, add := jitReadBlend(buf, off+48)
		col := desktop.ApplyAlpha(toDesktopRGBA(parseColor(jitReadStr(mod, jitReadU32(buf, off+40), jitReadU32(buf, off+44)))), alpha)
		s.ovVerts = desktop.AppendOverlayLine(s.ovVerts, float32(jitReadF64(buf, off)), float32(jitReadF64(buf, off+8)), float32(jitReadF64(buf, off+16)), float32(jitReadF64(buf, off+24)), float32(jitReadF64(buf, off+32)), col)
		if add {
			s.ovRuns = desktop.AppendAddRun(s.ovRuns, startV, len(s.ovVerts)/6)
		}
		return off + 53
	case 4: // triangle
		if off+70 > len(buf) {
			return len(buf)
		}
		alpha, add := jitReadBlend(buf, off+65)
		col := desktop.ApplyAlpha(toDesktopRGBA(parseColor(jitReadStr(mod, jitReadU32(buf, off+57), jitReadU32(buf, off+61)))), alpha)
		s.ovVerts = desktop.AppendOverlayTriangle(s.ovVerts, float32(jitReadF64(buf, off)), float32(jitReadF64(buf, off+8)), float32(jitReadF64(buf, off+16)), float32(jitReadF64(buf, off+24)), float32(jitReadF64(buf, off+32)), float32(jitReadF64(buf, off+40)), buf[off+56] != 0, float32(jitReadF64(buf, off+48)), col)
		if add {
			s.ovRuns = desktop.AppendAddRun(s.ovRuns, startV, len(s.ovVerts)/6)
		}
		return off + 70
	case 5: // label
		if off+41 > len(buf) {
			return len(buf)
		}
		text := jitReadStr(mod, jitReadU32(buf, off+24), jitReadU32(buf, off+28))
		col := toDesktopRGBA(parseColor(jitReadStr(mod, jitReadU32(buf, off+32), jitReadU32(buf, off+36))))
		font := buf[off+40]
		if font > desktop.FontSerif {
			font = desktop.FontMono
		}
		s.fontVertsArr[font] = desktop.AppendFontLabel(s.fontVertsArr[font], s.gl.FontUVsFor(font), jitReadF64(buf, off), jitReadF64(buf, off+8), jitReadF64(buf, off+16), text, col)
		return off + 41
	case 6: // sprite: x,y,w,h (4xf32) + tex(u32) + frame,frames(2xu16) + alpha(f32) + blend(u8) = 29 bytes
		if off+29 > len(buf) {
			return len(buf)
		}
		s.sprites = append(s.sprites, desktop.SpriteQuad{
			X:       float32(jitReadF32(buf, off)),
			Y:       float32(jitReadF32(buf, off+4)),
			Width:   float32(jitReadF32(buf, off+8)),
			Height:  float32(jitReadF32(buf, off+12)),
			Texture: jitReadU32(buf, off+16),
			Frame:   binary.LittleEndian.Uint16(buf[off+20 : off+22]),
			Frames:  binary.LittleEndian.Uint16(buf[off+22 : off+24]),
			Alpha:   float32(jitReadF32(buf, off+24)),
			Add:     buf[off+28] == 1,
		})
		return off + 29
	case 7: // polygon: stroke(f64) + style(u8) + color(2xu32) + alpha(f32) + blend(u8) + count(u32) + count*(f64,f64)
		if off+26 > len(buf) {
			return len(buf)
		}
		stroke := jitReadF64(buf, off)
		filled := buf[off+8] != 0
		alpha, add := jitReadBlend(buf, off+17)
		col := desktop.ApplyAlpha(toDesktopRGBA(parseColor(jitReadStr(mod, jitReadU32(buf, off+9), jitReadU32(buf, off+13)))), alpha)
		cnt := int(jitReadU32(buf, off+22))
		off += 26
		if cnt < 0 || off+cnt*16 > len(buf) {
			return len(buf)
		}
		pts := make([]desktop.Vec2, cnt)
		for i := range cnt {
			pts[i] = desktop.Vec2{X: jitReadF64(buf, off), Y: jitReadF64(buf, off+8)}
			off += 16
		}
		s.ovVerts = desktop.AppendOverlayPolygon(s.ovVerts, pts, filled, float32(stroke), col)
		if add {
			s.ovRuns = desktop.AppendAddRun(s.ovRuns, startV, len(s.ovVerts)/6)
		}
		return off
	default:
		return len(buf)
	}
}

func (s *wasmJITState) hostDrawShape(_ context.Context, mod api.Module, ptr, length uint32) {
	if s.gl == nil {
		return
	}
	buf, ok := mod.Memory().Read(ptr, length)
	if !ok {
		return
	}
	s.enqueueShapeOp(mod, buf, 0)
	s.dirty = true
}

func (s *wasmJITState) flushIfDirty() {
	if s.gl != nil && s.dirty {
		s.gl.SetSprites(s.sprites)
		s.gl.SetOverlayVerts(s.ovVerts)
		s.gl.SetOverlayAddRuns(s.ovRuns)
		for fam := range uint8(3) {
			s.gl.SetFontVertsFor(fam, s.fontVertsArr[fam])
		}
		s.gl.FlushAndSwap()
		s.sprites = s.sprites[:0]
		s.ovVerts = s.ovVerts[:0]
		s.ovRuns = s.ovRuns[:0]
		for i := range s.fontVertsArr {
			s.fontVertsArr[i] = s.fontVertsArr[i][:0]
		}
		s.dirty = false
	}
}

func (s *wasmJITState) hostPollEvent(ctx context.Context, mod api.Module, outPtr uint32) uint32 {
	s.flushIfDirty()
	mem := mod.Memory()
	if mem == nil {
		return 0
	}
	if s.headlessFrames > 0 {
		s.frameCount++
		kind := byte(0)
		if s.frameCount >= s.headlessFrames {
			kind = 1
		}
		_ = mem.WriteByte(outPtr, kind)
		_ = mem.WriteByte(outPtr+1, 0)
		mem.WriteUint64Le(outPtr+8, 0)
		mem.WriteUint64Le(outPtr+16, 0)
		mem.WriteUint32Le(outPtr+24, 0)
		mem.WriteUint32Le(outPtr+28, 0)
		if kind == 1 {
			return 1
		}
		return 0
	}

	if s.win == nil {
		_ = mem.WriteByte(outPtr, 1)
		return 1
	}
	s.win.PumpEvents()
	for _, drained := range s.win.DrainEvents() {
		if drained.Kind == "move" {
			if n := len(s.events); n > 0 && s.events[n-1].Kind == "move" {
				s.events[n-1] = drained
				continue
			}
		}
		s.events = append(s.events, drained)
	}
	snap := s.win.Snapshot()
	mx, my := float64(snap.MouseX), float64(snap.MouseY)
	md := byte(snap.MouseDown)

	if len(s.events) == 0 {
		kind := byte(0)
		if snap.Status == "closed" {
			kind = 1
		}
		_ = mem.WriteByte(outPtr, kind)
		_ = mem.WriteByte(outPtr+1, md)
		mem.WriteUint64Le(outPtr+8, math.Float64bits(mx))
		mem.WriteUint64Le(outPtr+16, math.Float64bits(my))
		return 0
	}

	ev := s.events[0]
	s.events = s.events[1:]
	var k byte
	switch ev.Kind {
	case "close":
		k = 1
	case "key", "key_down":
		k = 2
	case "click", "mouse_down":
		k = 3
		mx, my = float64(ev.X), float64(ev.Y)
	case "move":
		k = 4
		mx, my = float64(ev.X), float64(ev.Y)
	case "wheel":
		k = 5
	}
	_ = mem.WriteByte(outPtr, k)
	_ = mem.WriteByte(outPtr+1, md)
	mem.WriteUint64Le(outPtr+8, math.Float64bits(mx))
	mem.WriteUint64Le(outPtr+16, math.Float64bits(my))
	if ev.Key != "" {
		kp, kl := jitAllocBytes(ctx, mod, []byte(ev.Key))
		mem.WriteUint32Le(outPtr+24, kp)
		mem.WriteUint32Le(outPtr+28, kl)
	} else {
		mem.WriteUint32Le(outPtr+24, 0)
		mem.WriteUint32Le(outPtr+28, 0)
	}
	return 1
}

func (s *wasmJITState) hostPollKeys(ctx context.Context, mod api.Module, outPtr, maxKeys uint32) uint32 {
	if s.win == nil || s.headlessFrames > 0 {
		return 0
	}
	snap := s.win.Snapshot()
	keys := snap.Keys
	if maxKeys > 0 && len(keys) > int(maxKeys) {
		keys = keys[:maxKeys]
	}
	mem := mod.Memory()
	for i, k := range keys {
		kp, kl := jitAllocBytes(ctx, mod, []byte(k))
		base := outPtr + uint32(i)*8
		mem.WriteUint32Le(base, kp)
		mem.WriteUint32Le(base+4, kl)
	}
	return uint32(len(keys))
}

func (s *wasmJITState) startBGMPlayback(p desktop.PCMPlayer, pcm []byte) {
	s.closeAudio()
	stopCh := make(chan struct{})
	s.bgmMu.Lock()
	s.bgmPlayer = p
	s.bgmStop = stopCh
	s.bgmMu.Unlock()
	p.Play()
	go func() {
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				if p.IsPlaying() {
					continue
				}
				nextP, nErr := desktop.NewPCMPlayer(pcm)
				if nErr != nil {
					return
				}
				_ = p.Close()
				p = nextP
				s.bgmMu.Lock()
				s.bgmPlayer = p
				s.bgmMu.Unlock()
				p.Play()
			}
		}
	}()
}

func (s *wasmJITState) hostPlayMelody(_ context.Context, mod api.Module, notesListPtr uint32, bpm float64, wavePtr, waveLen uint32, volume float64, isForever uint32) {
	if s.headlessFrames > 0 || notesListPtr == 0 {
		return
	}
	mem := mod.Memory()
	dataPtr, ok1 := mem.ReadUint32Le(notesListPtr)
	length, ok2 := mem.ReadUint32Le(notesListPtr + 4)
	if !ok1 || !ok2 {
		return
	}
	notes := make([]synthNote, 0, length)
	for i := range length {
		packed, ok := mem.ReadUint64Le(dataPtr + i*8)
		if !ok {
			continue
		}
		tok := jitReadStr(mod, uint32(packed>>32), uint32(packed))
		if n, err := parseNoteToken(tok); err == nil {
			notes = append(notes, n)
		}
	}
	if len(notes) == 0 || bpm <= 0 {
		return
	}
	wave := jitReadStr(mod, wavePtr, waveLen)
	if wave == "" {
		wave = "triangle"
	}
	pcm := renderMelodyPCM(&synthMelody{
		Notes:  notes,
		BPM:    bpm,
		Wave:   wave,
		Volume: max(0, min(100, volume)),
	})
	if len(pcm) == 0 {
		return
	}
	p, err := desktop.NewPCMPlayer(pcm)
	if err != nil {
		return
	}
	if isForever != 0 {
		s.startBGMPlayback(p, pcm)
		return
	}
	p.Play()
	go func() {
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			if !p.IsPlaying() {
				_ = p.Close()
				return
			}
		}
	}()
}

func (s *wasmJITState) registerEnv(rt wazero.Runtime) error {
	_, err := rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, p, l uint32) {
		fmt.Fprintln(s.out, jitReadStr(m, p, l))
	}).Export("log").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, p, l uint32) {
		s.exited = true
		s.exitCode = 1
		s.exitMsg = jitReadStr(m, p, l)
		_ = m.CloseWithExitCode(s.ctx, 1)
	}).Export("panic").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, v float64, buf, capN uint32) uint32 {
		str := strconv.FormatFloat(v, 'f', -1, 64)
		if v == 0 {
			str = "0"
		}
		b := []byte(str)
		if uint32(len(b)) > capN {
			b = b[:capN]
		}
		_ = m.Memory().Write(buf, b)
		return uint32(len(b))
	}).Export("f64_to_text").
		NewFunctionBuilder().WithFunc(s.hostOpenScreen).Export("open_screen").
		NewFunctionBuilder().WithFunc(s.hostClearScreen).Export("clear_screen").
		NewFunctionBuilder().WithFunc(s.hostDrawShape).Export("draw_shape").
		NewFunctionBuilder().WithFunc(s.hostBlitGrid).Export("blit_grid").
		NewFunctionBuilder().WithFunc(s.hostUploadTexture).Export("upload_texture").
		NewFunctionBuilder().WithFunc(s.hostUploadRGBA).Export("upload_rgba").
		NewFunctionBuilder().WithFunc(s.hostUploadImageBytes).Export("upload_image_bytes").
		NewFunctionBuilder().WithFunc(s.hostRenderWorld).Export("render_world").
		NewFunctionBuilder().WithFunc(s.hostExportGlb).Export("export_glb").
		NewFunctionBuilder().WithFunc(s.hostExportPng).Export("export_png").
		NewFunctionBuilder().WithFunc(s.hostPollEvent).Export("poll_event").
		NewFunctionBuilder().WithFunc(s.hostPollKeys).Export("poll_keys").
		NewFunctionBuilder().WithFunc(func(lo, hi int64) int64 {
		if hi < lo {
			lo, hi = hi, lo
		}
		if lo == hi {
			return lo
		}
		return lo + int64(rand.Uint64N(uint64(hi-lo)+1))
	}).Export("random_int").
		NewFunctionBuilder().WithFunc(s.hostPlayMelody).Export("play_melody").
		NewFunctionBuilder().WithFunc(s.closeAudio).Export("stop_melody").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint64 { return 0 }).Export("ask").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) uint64 { return 0 }).Export("load_file").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint64, uint32) {}).Export("save_file").
		NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_args").
		NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_env").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_run").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_remove").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("sys_stat").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("sys_list").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_mkdir").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_move").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_copy").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_append").
		NewFunctionBuilder().WithFunc(func() uint64 { return 0 }).Export("sys_cwd").
		NewFunctionBuilder().WithFunc(func(ms float64) { time.Sleep(time.Duration(ms * float64(time.Millisecond))) }).Export("sys_sleep").
		NewFunctionBuilder().WithFunc(func(c float64) { s.exited = true; s.exitCode = int(c) }).Export("sys_exit_code").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, p, l uint32) {
		s.exited = true
		s.exitMsg = strings.TrimSpace(jitReadStr(m, p, l))
	}).Export("sys_exit_msg").
		NewFunctionBuilder().WithFunc(func() int64 { return time.Now().UnixMilli() }).Export("sys_now").
		NewFunctionBuilder().WithFunc(func() float64 { return float64(time.Since(s.startMono).Microseconds()) / 1000.0 }).Export("sys_clock").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32) {}).Export("step_begin").
		NewFunctionBuilder().WithFunc(func() {}).Export("step_end").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("step_fail").
		NewFunctionBuilder().WithFunc(s.hostGridProjDispatch).Export("grid_proj_dispatch").
		Instantiate(s.ctx)
	return err
}

func (s *wasmJITState) ensureParWorkers(count int) []api.Module {
	if s.compiledMod == nil || s.rt == nil {
		return nil
	}
	for len(s.parWorkers) < count {
		idx := len(s.parWorkers)
		wMod, err := s.rt.InstantiateModule(s.ctx, s.compiledMod, wazero.NewModuleConfig().WithName(fmt.Sprintf("gp_w%d", idx)))
		if err != nil {
			return s.parWorkers
		}
		s.parWorkers = append(s.parWorkers, wMod)
	}
	return s.parWorkers[:count]
}

type parMemRange struct{ off, len uint32 }

func readParSyncRanges(mainMem api.Memory, outData, outEnd, heapEnd uint32) ([2]parMemRange, [2][]byte, int, bool) {
	var ranges [2]parMemRange
	n := 0
	if outData < heapEnd {
		if outData > 0 {
			ranges[n] = parMemRange{0, outData}
			n++
		}
		if outEnd < heapEnd {
			ranges[n] = parMemRange{outEnd, heapEnd - outEnd}
			n++
		}
	} else {
		ranges[n] = parMemRange{0, heapEnd}
		n++
	}
	var slices [2][]byte
	for i := range n {
		b, ok := mainMem.Read(ranges[i].off, ranges[i].len)
		if !ok {
			return ranges, slices, 0, false
		}
		slices[i] = b
	}
	return ranges, slices, n, true
}

func (s *wasmJITState) hostGridProjDispatch(ctx context.Context, mod api.Module, kernelIdx, outData, w, h, srcData, argsBuf, argsBytes uint32) {
	fnName := fmt.Sprintf("__ease_gp_%d", kernelIdx)
	total := uint64(w) * uint64(h)
	numWorkers := min(runtime.GOMAXPROCS(0), 8)
	if total < 4096 || h < uint32(numWorkers) || numWorkers <= 1 || s.compiledMod == nil {
		if fn := mod.ExportedFunction(fnName); fn != nil {
			_, _ = fn.Call(ctx, uint64(outData), uint64(w), uint64(h), 0, uint64(h), uint64(srcData), uint64(argsBuf))
		}
		return
	}
	workers := s.ensureParWorkers(numWorkers)
	if len(workers) < 2 {
		if fn := mod.ExportedFunction(fnName); fn != nil {
			_, _ = fn.Call(ctx, uint64(outData), uint64(w), uint64(h), 0, uint64(h), uint64(srcData), uint64(argsBuf))
		}
		return
	}

	mainMem := mod.Memory()
	mainSize := mainMem.Size()
	heapEnd := mainSize
	if hpFn := mod.ExportedFunction("ease_heap_ptr"); hpFn != nil {
		if res, err := hpFn.Call(ctx); err == nil && len(res) > 0 && uint32(res[0]) > 0 && uint32(res[0]) <= mainSize {
			heapEnd = uint32(res[0])
		}
	}
	rowBytes := uint64(w) * 8
	gridBytes := uint64(h) * rowBytes
	outEnd := uint32(min(uint64(outData)+gridBytes, uint64(mainSize)))
	growLen := max(heapEnd, outEnd)

	// Skip copying the write-only [outData, outEnd) grid buffer into workers.
	syncRanges, srcSlices, nRanges, ok := readParSyncRanges(mainMem, outData, outEnd, heapEnd)
	if !ok {
		if fn := mod.ExportedFunction(fnName); fn != nil {
			_, _ = fn.Call(ctx, uint64(outData), uint64(w), uint64(h), 0, uint64(h), uint64(srcData), uint64(argsBuf))
		}
		return
	}
	_ = argsBytes

	var wg sync.WaitGroup
	nW := len(workers)
	rowsPer := int(h) / nW
	type sliceCopy struct {
		wMem     api.Memory
		sliceOff uint32
		sliceLen uint32
	}
	results := make([]sliceCopy, nW)
	for wi := range nW {
		y0 := uint32(wi * rowsPer)
		y1 := uint32((wi + 1) * rowsPer)
		if wi == nW-1 {
			y1 = h
		}
		wMod := workers[wi]
		wg.Go(func() {
			wMem := wMod.Memory()
			if wMem.Size() < growLen {
				deltaPages := (growLen - wMem.Size() + 65535) / 65536
				if _, ok := wMem.Grow(deltaPages); !ok {
					return
				}
			}
			for i := range nRanges {
				_ = wMem.Write(syncRanges[i].off, srcSlices[i])
			}
			wFn := wMod.ExportedFunction(fnName)
			if wFn == nil {
				return
			}
			if _, err := wFn.Call(ctx, uint64(outData), uint64(w), uint64(h), uint64(y0), uint64(y1), uint64(srcData), uint64(argsBuf)); err != nil {
				return
			}
			results[wi] = sliceCopy{
				wMem:     wMem,
				sliceOff: outData + uint32(uint64(y0)*rowBytes),
				sliceLen: uint32(uint64(y1-y0) * rowBytes),
			}
		})
	}
	wg.Wait()
	for _, r := range results {
		if r.wMem == nil || r.sliceLen == 0 {
			continue
		}
		if outBytes, ok := r.wMem.Read(r.sliceOff, r.sliceLen); ok {
			_ = mainMem.Write(r.sliceOff, outBytes)
		}
	}
}

func runWasmBytesDesktop(wasmBytes []byte, out, errOut io.Writer, headlessFrames int) (int, error) {
	return runWasmBytesDesktopOpts(wasmBytes, out, errOut, headlessFrames, GLBExportOptions{})
}

func runWasmBytesDesktopOpts(wasmBytes []byte, out, errOut io.Writer, headlessFrames int, glbOpts GLBExportOptions) (int, error) {
	ctx := context.Background()
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfigCompiler().WithMemoryLimitPages(wasmRunMaxMemoryPages))
	defer func() { _ = rt.Close(ctx) }()

	s := &wasmJITState{
		ctx:            ctx,
		out:            out,
		errOut:         errOut,
		headlessFrames: headlessFrames,
		glbOpts:        glbOpts,
		startMono:      time.Now(),
	}
	defer func() {
		s.closeAudio()
		if s.win != nil {
			s.win.Close()
		}
	}()

	s.rt = rt
	if err := s.registerEnv(rt); err != nil {
		return 1, err
	}
	compiled, err := rt.CompileModule(ctx, wasmBytes)
	if err != nil {
		return 1, err
	}
	s.compiledMod = compiled
	mod, err := rt.InstantiateModule(ctx, compiled, wazero.NewModuleConfig())
	if err != nil {
		if s.exited {
			return s.exitCode, nil
		}
		return 1, err
	}
	initFn := mod.ExportedFunction("ease_init")
	if initFn == nil {
		return 1, fmt.Errorf("compiled wasm module missing ease_init")
	}
	res, err := initFn.Call(ctx)
	if err != nil {
		if s.exited {
			if s.exitMsg != "" {
				fmt.Fprintln(errOut, s.exitMsg)
			}
			return s.exitCode, nil
		}
		return 1, err
	}
	if len(res) == 0 || res[0] == 0 {
		return 0, nil
	}
	stepFn := mod.ExportedFunction("ease_step")
	var nextFrame time.Time
	for stepFn != nil {
		if s.win != nil {
			s.win.PumpEvents()
		}
		sRes, sErr := stepFn.Call(ctx)
		if sErr != nil {
			if s.exited {
				return s.exitCode, nil
			}
			return 1, sErr
		}
		if s.exited {
			return s.exitCode, nil
		}
		s.flushIfDirty()
		if len(sRes) == 0 || sRes[0] == 0 {
			break
		}
		if s.headlessFrames == 0 && s.targetFPS > 0 {
			nextFrame = paceFrameDeadline(nextFrame, s.targetFPS)
		} else {
			nextFrame = time.Time{}
		}
	}
	return 0, nil
}

// paceFrameDeadline waits until the absolute deadline nextFrame using a 4ms
// Windows scheduler sleep margin plus runtime.Gosched() spin-yield tail, then
// advances the deadline by frameDur (resetting if behind by > 2*frameDur).
func paceFrameDeadline(nextFrame time.Time, fps float64) time.Time {
	return paceFrameDeadlineWith(nextFrame, fps, time.Now, time.Sleep, runtime.Gosched)
}

func paceFrameDeadlineWith(nextFrame time.Time, fps float64, now func() time.Time, sleep func(time.Duration), yield func()) time.Time {
	if fps <= 0 {
		return time.Time{}
	}
	frameDur := time.Duration(float64(time.Second) / fps)
	if nextFrame.IsZero() {
		nextFrame = now().Add(frameDur)
	}
	for {
		rem := nextFrame.Sub(now())
		if rem <= 0 {
			break
		}
		if rem > 4*time.Millisecond {
			sleep(rem - 4*time.Millisecond)
		} else {
			yield()
		}
	}
	nextFrame = nextFrame.Add(frameDur)
	if cur := now(); cur.Sub(nextFrame) > 2*frameDur {
		nextFrame = cur.Add(frameDur)
	}
	return nextFrame
}
