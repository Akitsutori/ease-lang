package ease

import (
	"maps"
	"math"
	"strings"

	"ease-lang/internal/desktop"
)

type screenTextureUpload struct {
	Handle uint32
	Width  int
	Height int
	Pixels []byte
}

func clampByte(v Value, fallback byte) byte {
	fv, ok := v.(float64)
	if !ok || math.IsNaN(fv) || math.IsInf(fv, 0) {
		return fallback
	}
	iv := int(math.Round(fv))
	if iv < 0 {
		return 0
	}
	if iv > 255 {
		return 255
	}
	return byte(iv)
}

func unpackGridRGBA(gv *GridValue) (int, int, []byte) {
	w, h := gv.Width, gv.Height
	pix := make([]byte, w*h*4)
	i := 0
	for y := 1; y <= h; y++ {
		for x := 1; x <= w; x++ {
			v, _ := gv.At(x, y)
			if rv, isRec := v.(*RecordValue); isRec && rv != nil {
				pix[i] = clampByte(rv.Fields["r"], 0)
				pix[i+1] = clampByte(rv.Fields["g"], 0)
				pix[i+2] = clampByte(rv.Fields["b"], 0)
				pix[i+3] = clampByte(rv.Fields["a"], 255)
				i += 4
				continue
			}
			rgb := 0
			if fv, isNum := v.(float64); isNum && !math.IsNaN(fv) {
				rgb = int(fv)
			}
			pix[i] = byte((rgb >> 16) & 0xff)
			pix[i+1] = byte((rgb >> 8) & 0xff)
			pix[i+2] = byte(rgb & 0xff)
			pix[i+3] = 255
			i += 4
		}
	}
	return w, h, pix
}

func unpackByteSequence(seq *SequenceValue) ([]byte, string) {
	if seq == nil || seq.Len() == 0 {
		return nil, "screen:texture requires a non-empty grid or PNG/JPEG byte sequence"
	}
	raw := make([]byte, seq.Len())
	for i := 0; i < seq.Len(); i++ {
		el := seq.At(i)
		n, ok := el.(float64)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || n < 0 || n > 255 {
			return nil, "screen:texture byte sequence elements must be integer numbers in 0..255"
		}
		raw[i] = byte(int(n))
	}
	return raw, ""
}

func (ev *Evaluator) execScreenTexture(args []Value, line, col int) (Value, error) {
	if _, ok := args[0].(*RecordValue); !ok {
		return nil, newError("RuntimeError", line, col, ev.source, "screen:texture requires a Screen record as first argument", "")
	}
	var w, h int
	var pix []byte
	switch src := args[1].(type) {
	case *GridValue:
		if src == nil || src.Width <= 0 || src.Height <= 0 {
			return nil, newError("RuntimeError", line, col, ev.source, "screen:texture requires a non-empty grid of packed RGB numbers", "")
		}
		w, h, pix = unpackGridRGBA(src)
	case *SequenceValue:
		raw, errMsg := unpackByteSequence(src)
		if errMsg != "" {
			return nil, newError("RuntimeError", line, col, ev.source, errMsg, "")
		}
		var err error
		w, h, pix, err = desktop.DecodeImageBytesRGBA(raw)
		if err != nil {
			return nil, newError("RuntimeError", line, col, ev.source, "screen:texture "+err.Error(), "Pass valid PNG or JPEG bytes loaded via system:load path as bytes.")
		}
	default:
		return nil, newError("RuntimeError", line, col, ev.source, "screen:texture requires a non-empty grid of packed RGB numbers or a PNG/JPEG byte sequence", "")
	}
	ev.rt.screenMu.Lock()
	ev.rt.nextTexHandle++
	handle := ev.rt.nextTexHandle
	if ev.rt.texPixels == nil {
		ev.rt.texPixels = make(map[uint32]glbTexture)
	}
	ev.rt.texPixels[handle] = glbTexture{Width: w, Height: h, RGBA: pix}
	if !ev.headlessScreen && ev.rt.runDebug == nil {
		ev.rt.pendingTextures = append(ev.rt.pendingTextures, screenTextureUpload{
			Handle: handle,
			Width:  w,
			Height: h,
			Pixels: pix,
		})
	}
	ev.rt.screenMu.Unlock()
	return float64(handle), nil
}

func parseMeshKindByte(s string) uint8 {
	switch s {
	case "box":
		return desktop.WorldPrimBox
	case "sphere":
		return desktop.WorldPrimSphere
	case "cylinder":
		return desktop.WorldPrimCylinder
	case "capsule":
		return desktop.WorldPrimCapsule
	case "torus":
		return desktop.WorldPrimTorus
	case "bevel":
		return desktop.WorldPrimBevel
	case "lathe":
		return desktop.WorldPrimLathe
	case "extrude":
		return desktop.WorldPrimExtrude
	case "sweep":
		return desktop.WorldPrimSweep
	case "sweep_profile":
		return desktop.WorldPrimSweepProfile
	case "loft":
		return desktop.WorldPrimLoft
	case "patch":
		return desktop.WorldPrimPatch
	case "surface":
		return desktop.WorldPrimSurface
	default:
		return 0
	}
}

func parsePatternByte(s string) uint8 {
	switch s {
	case "grid":
		return 1
	case "checker":
		return 2
	case "noise":
		return 3
	case "edge":
		return 4
	default:
		return 0
	}
}

func readWorldVec2Seq(val Value) []desktop.Vec2 {
	seq, ok := val.(*SequenceValue)
	if !ok || seq == nil || seq.Len() == 0 {
		return nil
	}
	out := make([]desktop.Vec2, 0, seq.Len())
	seq.ForEach(func(_ int, item Value) bool {
		if p2, ok := item.(*RecordValue); ok && p2 != nil {
			x, _ := p2.Fields["x"].(float64)
			y, _ := p2.Fields["y"].(float64)
			out = append(out, desktop.Vec2{X: x, Y: y})
		}
		return true
	})
	return out
}

func readWorldHoles(val Value) [][]desktop.Vec2 {
	seq, ok := val.(*SequenceValue)
	if !ok || seq == nil || seq.Len() == 0 {
		return nil
	}
	out := make([][]desktop.Vec2, 0, seq.Len())
	seq.ForEach(func(_ int, item Value) bool {
		if ringRec, ok := item.(*RecordValue); ok && ringRec != nil {
			if ring := readWorldVec2Seq(ringRec.Fields["points"]); len(ring) > 0 {
				out = append(out, ring)
			}
		}
		return true
	})
	return out
}

func readWorldVec3(rec *RecordValue, key string) desktop.Vec3 {
	if rec == nil {
		return desktop.Vec3{}
	}
	pr, ok := rec.Fields[key].(*RecordValue)
	if !ok || pr == nil {
		return desktop.Vec3{}
	}
	x, _ := pr.Fields["x"].(float64)
	y, _ := pr.Fields["y"].(float64)
	z, _ := pr.Fields["z"].(float64)
	return desktop.Vec3{X: x, Y: y, Z: z}
}

func readWorldRGBA(rec *RecordValue, key string, fallback desktop.RGBA) desktop.RGBA {
	if rec == nil {
		return fallback
	}
	if cs, ok := rec.Fields[key].(string); ok && cs != "" {
		return toDesktopRGBA(parseColor(cs))
	}
	return fallback
}

func readWorldFloat(rec *RecordValue, key string, fallback float64) float64 {
	if rec == nil {
		return fallback
	}
	if v, ok := rec.Fields[key].(float64); ok {
		return v
	}
	return fallback
}

func readWorldProp(pr *RecordValue) (desktop.Prop3D, bool) {
	if pr == nil {
		return desktop.Prop3D{}, false
	}
	prop := desktop.Prop3D{
		Pos:   readWorldVec3(pr, "position"),
		Rot:   readWorldVec3(pr, "rotation"),
		Scale: desktop.Vec3{X: 1, Y: 1, Z: 1},
		Material: desktop.Material3D{
			Color:     desktop.RGBA{R: 203, G: 213, B: 225, A: 255},
			Emissive:  desktop.RGBA{R: 0, G: 0, B: 0, A: 255},
			Roughness: 0.5,
			Opacity:   1.0,
		},
	}
	prop.Material.DetailScale, prop.Material.ParallaxDepth = 1, 0.0015
	if ns, ok := pr.Fields["name"].(string); ok {
		prop.Name = ns
	}
	if _, hasScale := pr.Fields["scale"].(*RecordValue); hasScale {
		prop.Scale = readWorldVec3(pr, "scale")
	}
	if mr, ok := pr.Fields["mesh"].(*RecordValue); ok && mr != nil {
		if ks, ok := mr.Fields["kind"].(string); ok {
			prop.MeshKind = parseMeshKindByte(ks)
		}
		prop.MeshSize = readWorldVec3(mr, "size")
		prop.MeshRadius = readWorldFloat(mr, "radius", 0)
		prop.MeshSegments = int(readWorldFloat(mr, "segments", 24))
		prop.MeshProfile = readWorldVec2Seq(mr.Fields["profile"])
		prop.MeshHoles = readWorldHoles(mr.Fields["holes"])
		if um, ok := mr.Fields["uv_mode"].(string); ok && um == "normalized" {
			prop.MeshUVMode = 1
		}
		if dr, ok := mr.Fields["deform"].(*RecordValue); ok && dr != nil {
			prop.MeshDeform = [5]float64{
				float64(float32(readWorldFloat(dr, "arch", 0))),
				float64(float32(readWorldFloat(dr, "cup", 0))),
				float64(float32(readWorldFloat(dr, "twist", 0))),
				float64(float32(readWorldFloat(dr, "wave", 0))),
				float64(float32(readWorldFloat(dr, "noise", 0))),
			}
		}
	}
	if mat, ok := pr.Fields["material"].(*RecordValue); ok && mat != nil {
		readWorldMaterial(mat, &prop.Material)
	}
	return prop, prop.MeshKind > 0
}

func readWorldMaterial(mat *RecordValue, dst *desktop.Material3D) {
	if ns, ok := mat.Fields["name"].(string); ok {
		dst.Name = ns
	}
	dst.Color = readWorldRGBA(mat, "color", dst.Color)
	dst.Emissive = readWorldRGBA(mat, "emissive", dst.Emissive)
	dst.Roughness = readWorldFloat(mat, "roughness", 0.5)
	dst.Metalness = readWorldFloat(mat, "metalness", 0)
	dst.Glow = readWorldFloat(mat, "glow", 0)
	dst.Opacity = readWorldFloat(mat, "opacity", 1.0)
	if ps, ok := mat.Fields["pattern"].(string); ok {
		dst.Pattern = parsePatternByte(ps)
	}
	if bs, ok := mat.Fields["blend"].(string); ok && bs == "add" {
		dst.Blend = 1
	}
	if tv, ok := mat.Fields["texture"].(float64); ok && tv > 0 {
		dst.Texture = uint32(tv)
	}
	if rv, ok := mat.Fields["roughness_map"].(float64); ok && rv > 0 {
		dst.RoughnessMap = uint32(rv)
	}
	if mv, ok := mat.Fields["metalness_map"].(float64); ok && mv > 0 {
		dst.MetalnessMap = uint32(mv)
	}
	if nv, ok := mat.Fields["normal_map"].(float64); ok && nv > 0 {
		dst.NormalMap = uint32(nv)
	}
	if evMap, ok := mat.Fields["emissive_map"].(float64); ok && evMap > 0 {
		dst.EmissiveMap = uint32(evMap)
	}
	if am, ok := mat.Fields["alpha_mode"].(string); ok {
		dst.AlphaMode = parseAlphaModeByte(am)
	}
	for field, dst := range map[string]*uint32{
		"detail_normal_map":    &dst.DetailNormalMap,
		"detail_roughness_map": &dst.DetailRoughnessMap,
		"height_map":           &dst.HeightMap,
	} {
		if v, ok := mat.Fields[field].(float64); ok && v > 0 {
			*dst = uint32(v)
		}
	}
	dst.DetailScale = readWorldFloat(mat, "detail_scale", 1)
	dst.ParallaxDepth = readWorldFloat(mat, "parallax_depth", 0.0015)
	if sh, ok := mat.Fields["shader"].(string); ok {
		dst.Shader = sh
	}
	if sd, ok := mat.Fields["sided"].(string); ok && sd == "double" {
		dst.DoubleSided = 1
	}
	dst.UVScale = desktop.Vec2{X: 1, Y: 1}
	if uvRec, ok := mat.Fields["uv_scale"].(*RecordValue); ok && uvRec != nil {
		if ux, ok := uvRec.Fields["x"].(float64); ok {
			dst.UVScale.X = ux
		}
		if uy, ok := uvRec.Fields["y"].(float64); ok {
			dst.UVScale.Y = uy
		}
	}
}

func readWorldLights(lv *SequenceValue) []desktop.Mesh3DLight {
	if lv == nil {
		return nil
	}
	var lights []desktop.Mesh3DLight
	lv.ForEach(func(_ int, item Value) bool {
		lr, ok := item.(*RecordValue)
		if !ok || lr == nil {
			return true
		}
		c := readWorldRGBA(lr, "color", desktop.RGBA{R: 255, G: 255, B: 255, A: 255})
		lights = append(lights, desktop.Mesh3DLight{
			Pos:       readWorldVec3(lr, "position"),
			R:         float64(c.R) / 255.0,
			G:         float64(c.G) / 255.0,
			B:         float64(c.B) / 255.0,
			Intensity: readWorldFloat(lr, "intensity", 1.0),
		})
		return true
	})
	return lights
}

func readWorld3D(worldRec *RecordValue) *desktop.World3D {
	if worldRec == nil {
		return nil
	}
	w := &desktop.World3D{
		Cam: desktop.Camera3D{FOVDeg: 70},
		Sun: desktop.Sun3D{
			Dir:       desktop.Vec3{X: -0.45, Y: -0.80, Z: -0.35},
			Color:     desktop.RGBA{R: 255, G: 247, B: 237, A: 255},
			Intensity: 1.4,
			Shadows:   1,
		},
		Env: desktop.Environment3D{
			Sky:      desktop.RGBA{R: 15, G: 23, B: 42, A: 255},
			Horizon:  desktop.RGBA{R: 30, G: 41, B: 59, A: 255},
			Ambient:  0.25,
			Fog:      0.02,
			Bloom:    0.35,
			Exposure: 1.0,
			Tonemap:  1,
		},
	}
	if camRec, ok := worldRec.Fields["camera"].(*RecordValue); ok && camRec != nil {
		w.Cam.Pos = readWorldVec3(camRec, "position")
		w.Cam.Yaw = readWorldFloat(camRec, "yaw", 0)
		w.Cam.Pitch = readWorldFloat(camRec, "pitch", 0)
		w.Cam.Roll = readWorldFloat(camRec, "roll", 0)
		w.Cam.FOVDeg = readWorldFloat(camRec, "fov", 70)
	}
	if sunRec, ok := worldRec.Fields["sun"].(*RecordValue); ok && sunRec != nil {
		w.Sun.Dir = readWorldVec3(sunRec, "direction")
		w.Sun.Color = readWorldRGBA(sunRec, "color", w.Sun.Color)
		w.Sun.Intensity = readWorldFloat(sunRec, "intensity", 1.4)
		if sh, ok := sunRec.Fields["shadows"].(string); ok && sh == "none" {
			w.Sun.Shadows = 0
		}
	}
	if envRec, ok := worldRec.Fields["environment"].(*RecordValue); ok && envRec != nil {
		w.Env.Sky = readWorldRGBA(envRec, "sky", w.Env.Sky)
		w.Env.Horizon = readWorldRGBA(envRec, "horizon", w.Env.Horizon)
		w.Env.Ambient = readWorldFloat(envRec, "ambient", 0.25)
		w.Env.Fog = readWorldFloat(envRec, "fog", 0.02)
		w.Env.Bloom = readWorldFloat(envRec, "bloom", 0.35)
		w.Env.Exposure = readWorldFloat(envRec, "exposure", 1.0)
		if tm, ok := envRec.Fields["tonemap"].(string); ok && tm == "neutral" {
			w.Env.Tonemap = 0
		}
	}
	if propsSeq, ok := worldRec.Fields["props"].(*SequenceValue); ok && propsSeq != nil {
		propsSeq.ForEach(func(_ int, item Value) bool {
			if pr, ok := item.(*RecordValue); ok {
				if prop, keep := readWorldProp(pr); keep {
					w.Props = append(w.Props, prop)
				}
			}
			return true
		})
	}
	if groupsSeq, ok := worldRec.Fields["groups"].(*SequenceValue); ok && groupsSeq != nil {
		flattenWorldGroups(groupsSeq, desktop.Vec3{}, desktop.Vec3{}, desktop.Vec3{X: 1, Y: 1, Z: 1}, &w.Props)
	}
	if lv, ok := worldRec.Fields["lights"].(*SequenceValue); ok {
		w.Lights = readWorldLights(lv)
	}
	return w
}

func composeTransform3D(pPos, pRot, pScale, cPos, cRot, cScale desktop.Vec3) (desktop.Vec3, desktop.Vec3, desktop.Vec3) {
	out := desktop.ComposeTransform3D(
		desktop.Transform3D{Pos: pPos, Rot: pRot, Scale: pScale},
		desktop.Transform3D{Pos: cPos, Rot: cRot, Scale: cScale},
	)
	return out.Pos, out.Rot, out.Scale
}

func flattenWorldGroups(groupsSeq *SequenceValue, pPos, pRot, pScale desktop.Vec3, out *[]desktop.Prop3D) {
	if groupsSeq == nil {
		return
	}
	groupsSeq.ForEach(func(_ int, item Value) bool {
		gr, ok := item.(*RecordValue)
		if !ok || gr == nil {
			return true
		}
		gPos := readWorldVec3(gr, "position")
		gRot := readWorldVec3(gr, "rotation")
		gScale := desktop.Vec3{X: 1, Y: 1, Z: 1}
		if _, hasScale := gr.Fields["scale"].(*RecordValue); hasScale {
			gScale = readWorldVec3(gr, "scale")
		}
		wPos, wRot, wScale := composeTransform3D(pPos, pRot, pScale, gPos, gRot, gScale)
		if propsSeq, ok := gr.Fields["props"].(*SequenceValue); ok && propsSeq != nil {
			propsSeq.ForEach(func(_ int, pItem Value) bool {
				if pr, ok := pItem.(*RecordValue); ok {
					if prop, keep := readWorldProp(pr); keep {
						prop.Pos, prop.Rot, prop.Scale = composeTransform3D(wPos, wRot, wScale, prop.Pos, prop.Rot, prop.Scale)
						*out = append(*out, prop)
					}
				}
				return true
			})
		}
		if subGroups, ok := gr.Fields["groups"].(*SequenceValue); ok && subGroups != nil {
			flattenWorldGroups(subGroups, wPos, wRot, wScale, out)
		}
		return true
	})
}

func (ev *Evaluator) notifyWorldCapture(worldRec *RecordValue) {
	if ev == nil || ev.rt == nil || ev.rt.captureWorld3D == nil || worldRec == nil {
		return
	}
	w := readWorld3D(worldRec)
	ev.rt.screenMu.Lock()
	texCopy := make(map[uint32]desktop.PreviewTexture, len(ev.rt.texPixels))
	for id, tex := range ev.rt.texPixels {
		buf := make([]byte, len(tex.RGBA))
		copy(buf, tex.RGBA)
		texCopy[id] = desktop.PreviewTexture{Width: tex.Width, Height: tex.Height, RGBA: buf}
	}
	ev.rt.screenMu.Unlock()
	ev.rt.captureWorld3D(w, texCopy)
}

func findShaderError(w *desktop.World3D) string {
	if w == nil {
		return ""
	}
	for _, p := range w.Props {
		if msg, ok := strings.CutPrefix(p.Material.Shader, "__EASE_SHADER_ERROR__:"); ok {
			return msg
		}
	}
	return ""
}

func (ev *Evaluator) execScreenRender(args []Value, line, col int) error {
	winRec, ok1 := args[0].(*RecordValue)
	worldRec, ok2 := args[1].(*RecordValue)
	if !ok1 || !ok2 {
		return newError("RuntimeError", line, col, ev.source, "screen_render expects (Screen, World3D) records", "")
	}
	w := readWorld3D(worldRec)
	if shErr := findShaderError(w); shErr != "" {
		return newError("RuntimeError", line, col, ev.source, shErr, "Fix the shader node graph passed to shader:compile.")
	}
	ev.notifyWorldCapture(worldRec)
	if ev.headlessScreen && ev.rt.runDebug == nil {
		return nil
	}
	if !ev.headlessScreen && ev.rt.runDebug == nil {
		ev.rt.screenMu.Lock()
		if !ev.rt.hasPendingScene {
			ev.rt.pendingScene = screenScene{Background: "#0a0e18"}
			ev.rt.hasPendingScene = true
		}
		ev.rt.pendingScene.World3D = w
		if ev.rt.activeScreen == nil {
			ev.rt.activeScreen = startScreenSession(parseScreenConfig(winRec), ev.rt.screenEvents)
		}
		ev.rt.screenMu.Unlock()
	}
	return nil
}

func readGlbGroups(groupsSeq *SequenceValue) []glbGroup {
	if groupsSeq == nil || groupsSeq.Len() == 0 {
		return nil
	}
	out := make([]glbGroup, 0, groupsSeq.Len())
	groupsSeq.ForEach(func(_ int, item Value) bool {
		gr, ok := item.(*RecordValue)
		if !ok || gr == nil {
			return true
		}
		g := glbGroup{
			Pos:   readWorldVec3(gr, "position"),
			Rot:   readWorldVec3(gr, "rotation"),
			Scale: desktop.Vec3{X: 1, Y: 1, Z: 1},
		}
		if ns, ok := gr.Fields["name"].(string); ok {
			g.Name = ns
		}
		if _, hasScale := gr.Fields["scale"].(*RecordValue); hasScale {
			g.Scale = readWorldVec3(gr, "scale")
		}
		if propsSeq, ok := gr.Fields["props"].(*SequenceValue); ok && propsSeq != nil {
			g.Props = make([]desktop.Prop3D, 0, propsSeq.Len())
			propsSeq.ForEach(func(_ int, pItem Value) bool {
				if pr, ok := pItem.(*RecordValue); ok {
					if prop, keep := readWorldProp(pr); keep {
						g.Props = append(g.Props, prop)
					}
				}
				return true
			})
		}
		if subGroups, ok := gr.Fields["groups"].(*SequenceValue); ok && subGroups != nil {
			g.Groups = readGlbGroups(subGroups)
		}
		out = append(out, g)
		return true
	})
	return out
}

func readGlbScene(worldRec *RecordValue) glbScene {
	var sc glbScene
	if worldRec == nil {
		return sc
	}
	if pv, ok := worldRec.Fields["props"].(*SequenceValue); ok && pv != nil {
		sc.Props = make([]desktop.Prop3D, 0, pv.Len())
		pv.ForEach(func(_ int, item Value) bool {
			if pr, ok := item.(*RecordValue); ok {
				if prop, keep := readWorldProp(pr); keep {
					sc.Props = append(sc.Props, prop)
				}
			}
			return true
		})
	}
	if gv, ok := worldRec.Fields["groups"].(*SequenceValue); ok && gv != nil {
		sc.Groups = readGlbGroups(gv)
	}
	return sc
}

func (ev *Evaluator) execScreenExportGlb(args []Value, line, col int) (Value, error) {
	worldRec, ok1 := args[0].(*RecordValue)
	pathStr, ok2 := args[1].(string)
	if !ok1 || !ok2 {
		return nil, newError("RuntimeError", line, col, ev.source, "screen:exportGlb expects (World3D, text)", "")
	}
	if strings.TrimSpace(pathStr) == "" {
		return nil, newError("RuntimeError", line, col, ev.source, "screen:exportGlb requires a non-empty output file path", "Example: screen:exportGlb world \"cabinet.glb\"")
	}
	pathStr = applyGLBPathSuffix(pathStr, ev.rt.glbPathSuffix)
	if ev.activeMemFS() == nil {
		if capErr := ev.policy.CheckPath(CapFSWrite, pathStr); capErr != nil {
			return nil, newError("RuntimeError", line, col, ev.source, capErr.Error(), "Pass '--allow-write=<dir>' to permit writing this path.")
		}
	}
	ev.notifyWorldCapture(worldRec)
	scene := readGlbScene(worldRec)
	ev.rt.screenMu.Lock()
	texCopy := make(map[uint32]glbTexture, len(ev.rt.texPixels))
	maps.Copy(texCopy, ev.rt.texPixels)
	ev.rt.screenMu.Unlock()
	glbBytes, err := encodeWorld3DToGLBWithOptions(scene, texCopy, GLBExportOptions{
		MaxError:    ev.rt.glbMaxError,
		MaxRelError: ev.rt.glbMaxRelError,
		ThinRadius:  ev.rt.glbThinRadius,
	})
	if err != nil {
		return nil, newError("RuntimeError", line, col, ev.source, "screen:exportGlb failed: "+err.Error(), "")
	}
	if err := ev.writeFileBytes(pathStr, glbBytes, line, col); err != nil {
		return nil, err
	}
	return float64(len(glbBytes)), nil
}

func clampChannelByte(v float64) float64 {
	r := math.Floor(v + 0.5)
	if r < 0 {
		return 0
	}
	if r > 255 {
		return 255
	}
	return r
}

func (ev *Evaluator) execScreenNormals(args []Value, line, col int) (Value, error) {
	gv, ok1 := args[0].(*GridValue)
	strength, ok2 := args[1].(float64)
	if !ok1 || !ok2 {
		return nil, newError("TypeError", line, col, ev.source, "screen:normals expects (grid of number, number)", "")
	}
	w, h := gv.Width, gv.Height
	if w <= 0 || h <= 0 {
		return &GridValue{ElemType: "Color", Width: 0, Height: 0, Cells: NewSequence("Color")}, nil
	}
	heights := make([]float64, w*h)
	for i := range w * h {
		if v, ok := gv.Cells.At(i).(float64); ok {
			heights[i] = v
		}
	}
	out := make([]Value, w*h)
	for y := range h {
		ym := (y - 1 + h) % h
		yp := (y + 1) % h
		for x := range w {
			xm := (x - 1 + w) % w
			xp := (x + 1) % w
			hL := heights[y*w+xm]
			hR := heights[y*w+xp]
			// PNG row 0 is top (+Y down), so ym is above and yp is below in glTF/OpenGL tangent space.
			hU := heights[ym*w+x]
			hD := heights[yp*w+x]
			nx := (hL - hR) * 0.5 * strength
			ny := (hD - hU) * 0.5 * strength
			invLen := 1.0 / math.Sqrt(nx*nx+ny*ny+1.0)
			r := clampChannelByte((nx*invLen*0.5 + 0.5) * 255.0)
			g := clampChannelByte((ny*invLen*0.5 + 0.5) * 255.0)
			b := clampChannelByte((invLen*0.5 + 0.5) * 255.0)
			out[y*w+x] = &RecordValue{
				TypeName: "Color",
				Fields:   map[string]Value{"r": r, "g": g, "b": b, "a": 255.0},
				Order:    []string{"r", "g", "b", "a"},
			}
		}
	}
	return &GridValue{ElemType: "Color", Width: w, Height: h, Cells: NewSequence("Color", out...)}, nil
}

func (ev *Evaluator) execScreenExportPng(args []Value, line, col int) (Value, error) {
	g, ok1 := args[0].(*GridValue)
	pathStr, ok2 := args[1].(string)
	if !ok1 || !ok2 || g == nil || g.Width <= 0 || g.Height <= 0 {
		return nil, newError("RuntimeError", line, col, ev.source, "screen:exportPng expects (non-empty grid, text)", "")
	}
	if strings.TrimSpace(pathStr) == "" {
		return nil, newError("RuntimeError", line, col, ev.source, "screen:exportPng requires a non-empty output file path", "Example: screen:exportPng g \"out.png\"")
	}
	if ev.activeMemFS() == nil {
		if capErr := ev.policy.CheckPath(CapFSWrite, pathStr); capErr != nil {
			return nil, newError("RuntimeError", line, col, ev.source, capErr.Error(), "Pass '--allow-write=<dir>' to permit writing this path.")
		}
	}
	pngBytes, err := encodeGridToPNG(g)
	if err != nil {
		return nil, newError("RuntimeError", line, col, ev.source, "screen:exportPng failed: "+err.Error(), "")
	}
	if err := ev.writeFileBytes(pathStr, pngBytes, line, col); err != nil {
		return nil, err
	}
	return float64(len(pngBytes)), nil
}

func parseAlphaModeByte(s string) uint8 {
	switch s {
	case "opaque":
		return desktop.AlphaOpaque
	case "mask":
		return desktop.AlphaMask
	case "blend":
		return desktop.AlphaBlend
	}
	return desktop.AlphaAuto
}
