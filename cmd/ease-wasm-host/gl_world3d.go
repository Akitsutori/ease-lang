//go:build windows

package main

import (
	"ease-lang/internal/desktop"
)

func toDesktopRGBA(c rgba) desktop.RGBA {
	return desktop.RGBA(c)
}

func readHostProp3D(buf []byte, off *int, readStr func(ptr, length uint32) string) (desktop.Prop3D, bool) {
	if *off+196 > len(buf) {
		return desktop.Prop3D{}, false
	}
	base := *off
	p := desktop.Prop3D{
		MeshKind:     buf[base],
		MeshUVMode:   buf[base+1],
		MeshSize:     desktop.Vec3{X: readF32LE(buf, base+4), Y: readF32LE(buf, base+8), Z: readF32LE(buf, base+12)},
		Pos:          desktop.Vec3{X: readF32LE(buf, base+16), Y: readF32LE(buf, base+20), Z: readF32LE(buf, base+24)},
		Rot:          desktop.Vec3{X: readF32LE(buf, base+28), Y: readF32LE(buf, base+32), Z: readF32LE(buf, base+36)},
		Scale:        desktop.Vec3{X: readF32LE(buf, base+40), Y: readF32LE(buf, base+44), Z: readF32LE(buf, base+48)},
		MeshRadius:   readF32LE(buf, base+108),
		MeshSegments: int(readU32LE(buf, base+112)),
		Material: desktop.Material3D{
			Color:              toDesktopRGBA(resolveColor(readStr(readU32LE(buf, base+52), readU32LE(buf, base+56)))),
			Emissive:           toDesktopRGBA(resolveColor(readStr(readU32LE(buf, base+60), readU32LE(buf, base+64)))),
			Roughness:          readF32LE(buf, base+68),
			Metalness:          readF32LE(buf, base+72),
			Glow:               readF32LE(buf, base+76),
			Opacity:            readF32LE(buf, base+80),
			Pattern:            buf[base+84],
			Blend:              buf[base+85],
			Texture:            readU32LE(buf, base+88),
			RoughnessMap:       readU32LE(buf, base+124),
			MetalnessMap:       readU32LE(buf, base+128),
			NormalMap:          readU32LE(buf, base+132),
			EmissiveMap:        readU32LE(buf, base+144),
			DoubleSided:        buf[base+2],
			AlphaMode:          buf[base+3],
			UVScale:            desktop.Vec2{X: readF32LE(buf, base+136), Y: readF32LE(buf, base+140)},
			DetailNormalMap:    readU32LE(buf, base+168),
			DetailRoughnessMap: readU32LE(buf, base+172),
			DetailScale:        readF32LE(buf, base+176),
			HeightMap:          readU32LE(buf, base+180),
			ParallaxDepth:      readF32LE(buf, base+184),
			Shader:             readStr(readU32LE(buf, base+188), readU32LE(buf, base+192)),
		},
	}
	profLen := int(readU32LE(buf, base+116))
	holeCount := int(readU32LE(buf, base+120))
	p.MeshDeform = [5]float64{
		readF32LE(buf, base+148),
		readF32LE(buf, base+152),
		readF32LE(buf, base+156),
		readF32LE(buf, base+160),
		readF32LE(buf, base+164),
	}
	*off += 196
	if profLen < 0 || holeCount < 0 || *off+profLen*8 > len(buf) {
		return desktop.Prop3D{}, false
	}
	if profLen > 0 {
		p.MeshProfile = make([]desktop.Vec2, profLen)
		for i := range profLen {
			p.MeshProfile[i] = desktop.Vec2{X: readF32LE(buf, *off), Y: readF32LE(buf, *off+4)}
			*off += 8
		}
	}
	if holeCount > 0 {
		p.MeshHoles = make([][]desktop.Vec2, holeCount)
		for hi := range holeCount {
			if *off+4 > len(buf) {
				return desktop.Prop3D{}, false
			}
			ringLen := int(readU32LE(buf, *off))
			*off += 4
			if ringLen < 0 || *off+ringLen*8 > len(buf) {
				return desktop.Prop3D{}, false
			}
			if ringLen > 0 {
				ring := make([]desktop.Vec2, ringLen)
				for i := range ringLen {
					ring[i] = desktop.Vec2{X: readF32LE(buf, *off), Y: readF32LE(buf, *off+4)}
					*off += 8
				}
				p.MeshHoles[hi] = ring
			}
		}
	}
	return p, true
}

func decodeHostGroups(buf []byte, off *int, count int, parent desktop.Transform3D, readStr func(ptr, length uint32) string, out *[]desktop.Prop3D) bool {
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
			p, ok := readHostProp3D(buf, off, readStr)
			if !ok {
				return false
			}
			if p.MeshKind > 0 {
				px := desktop.ComposeTransform3D(gx, desktop.Transform3D{Pos: p.Pos, Rot: p.Rot, Scale: p.Scale})
				p.Pos, p.Rot, p.Scale = px.Pos, px.Rot, px.Scale
				*out = append(*out, p)
			}
		}
		if !decodeHostGroups(buf, off, subCnt, gx, readStr, out) {
			return false
		}
	}
	return true
}

// RenderWorld decodes the wire-encoded World3D buffer and delegates rendering
// to the shared desktop.SharedWorld3D OpenGL 3.3 Core pipeline.
func (g *glRenderer) RenderWorld(buf []byte, readStr func(ptr, length uint32) string) {
	if g.sharedWorld == nil || len(buf) < 104 {
		return
	}
	propCount, groupCount, lightCount := int(readU32LE(buf, 92)), int(readU32LE(buf, 96)), int(readU32LE(buf, 100))
	off := 104
	props := make([]desktop.Prop3D, 0, propCount)
	for range propCount {
		p, ok := readHostProp3D(buf, &off, readStr)
		if !ok {
			return
		}
		if p.MeshKind > 0 {
			props = append(props, p)
		}
	}
	if !decodeHostGroups(buf, &off, groupCount, desktop.Transform3D{Scale: desktop.Vec3{X: 1, Y: 1, Z: 1}}, readStr, &props) {
		return
	}
	if len(buf) < off+lightCount*24 || len(props) == 0 {
		return
	}
	lights := make([]desktop.Mesh3DLight, 0, min(lightCount, 16))
	loff := off
	for range min(lightCount, 16) {
		c := resolveColor(readStr(readU32LE(buf, loff+16), readU32LE(buf, loff+20)))
		lights = append(lights, desktop.Mesh3DLight{
			Pos:       desktop.Vec3{X: readF32LE(buf, loff), Y: readF32LE(buf, loff+4), Z: readF32LE(buf, loff+8)},
			Intensity: readF32LE(buf, loff+12),
			R:         float64(c.R) / 255.0,
			G:         float64(c.G) / 255.0,
			B:         float64(c.B) / 255.0,
		})
		loff += 24
	}
	w := desktop.World3D{
		Cam: desktop.Camera3D{
			Pos:    desktop.Vec3{X: readF32LE(buf, 0), Y: readF32LE(buf, 4), Z: readF32LE(buf, 8)},
			Yaw:    readF32LE(buf, 12),
			Pitch:  readF32LE(buf, 16),
			Roll:   readF32LE(buf, 20),
			FOVDeg: readF32LE(buf, 24),
		},
		Sun: desktop.Sun3D{
			Dir:       desktop.Vec3{X: readF32LE(buf, 28), Y: readF32LE(buf, 32), Z: readF32LE(buf, 36)},
			Color:     toDesktopRGBA(resolveColor(readStr(readU32LE(buf, 40), readU32LE(buf, 44)))),
			Intensity: readF32LE(buf, 48),
			Shadows:   buf[52],
		},
		Env: desktop.Environment3D{
			Sky:      toDesktopRGBA(resolveColor(readStr(readU32LE(buf, 56), readU32LE(buf, 60)))),
			Horizon:  toDesktopRGBA(resolveColor(readStr(readU32LE(buf, 64), readU32LE(buf, 68)))),
			Ambient:  readF32LE(buf, 72),
			Fog:      readF32LE(buf, 76),
			Bloom:    readF32LE(buf, 80),
			Exposure: readF32LE(buf, 84),
			Tonemap:  buf[88],
		},
		Props:  props,
		Lights: lights,
	}
	g.sharedWorld.Render(&w, g.width, g.height, g.userTex)
}
