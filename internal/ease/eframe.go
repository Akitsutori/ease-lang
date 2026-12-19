package ease

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type debugFrameSnapshot struct {
	Frame  int
	Scene  screenScene
	Width  int
	Height int
	Pixels []byte    // RGBA, len == Width*Height*4
	Depth  []float64 // optional Z-buffer, len == Width*Height
}

type eframeOptions struct {
	Mode      string // "exact", "q16", "depth", "diff"
	DiffMode  string // underlying quantization for diff: "exact", "q16", "depth"
	OutW      int    // optional target width (0 = native)
	OutH      int    // optional target height (0 = native)
	CropX     int
	CropY     int
	CropW     int
	CropH     int
	HasCrop   bool
	MaxColors int
}

const base62Alphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

func paletteID(idx int) string {
	if idx < len(base62Alphabet) {
		return string(base62Alphabet[idx])
	}
	hi := idx / len(base62Alphabet)
	lo := idx % len(base62Alphabet)
	if hi < len(base62Alphabet) {
		return string([]byte{base62Alphabet[hi], base62Alphabet[lo]})
	}
	return fmt.Sprintf("x%d", idx)
}

func quantizeByte(b byte, step byte) byte {
	if step <= 1 {
		return b
	}
	v := (int(b) + int(step)/2) / int(step) * int(step)
	if v > 255 {
		v = 255
	}
	return byte(v)
}

func pixelKeyColor(r, g, b byte, mode string) string {
	if mode == "q16" {
		r = quantizeByte(r, 16)
		g = quantizeByte(g, 16)
		b = quantizeByte(b, 16)
	}
	return fmt.Sprintf("#%02x%02x%02x", r, g, b)
}

func depthKey(z float64) string {
	if math.IsNaN(z) || math.IsInf(z, 0) || z >= 1e30 {
		return "inf"
	}
	if z < 0 {
		return "neg"
	}
	// Logarithmic buckets give high precision nearby and compact far distances.
	b := int(math.Round(math.Log2(1.0+z) * 6.0))
	if b < 0 {
		b = 0
	}
	if b > 99 {
		b = 99
	}
	return fmt.Sprintf("z%02d", b)
}

func cloneScreenBlit(b *screenBlit) *screenBlit {
	if b == nil {
		return nil
	}
	pix := make([]byte, len(b.Pixels))
	copy(pix, b.Pixels)
	var depth []float64
	if len(b.Depth) > 0 {
		depth = make([]float64, len(b.Depth))
		copy(depth, b.Depth)
	}
	return &screenBlit{
		Width:  b.Width,
		Height: b.Height,
		Pixels: pix,
		Depth:  depth,
	}
}

func cloneScreenScene(sc screenScene) screenScene {
	out := screenScene{
		Background: sc.Background,
		Blit:       cloneScreenBlit(sc.Blit),
	}
	if len(sc.Circles) > 0 {
		out.Circles = append([]screenCircle(nil), sc.Circles...)
	}
	if len(sc.Boxes) > 0 {
		out.Boxes = append([]screenBox(nil), sc.Boxes...)
	}
	if len(sc.Lines) > 0 {
		out.Lines = append([]screenLine(nil), sc.Lines...)
	}
	if len(sc.Triangles) > 0 {
		out.Triangles = append([]screenTriangle(nil), sc.Triangles...)
	}
	if len(sc.Labels) > 0 {
		out.Labels = append([]screenLabel(nil), sc.Labels...)
	}
	if len(sc.Shapes) > 0 {
		out.Shapes = append([]screenShape(nil), sc.Shapes...)
	}
	return out
}

func newFrameSnapshot(frame int, sc screenScene) *debugFrameSnapshot {
	cloned := cloneScreenScene(sc)
	snap := &debugFrameSnapshot{
		Frame: frame,
		Scene: cloned,
	}
	if cloned.Blit != nil && cloned.Blit.Width > 0 && cloned.Blit.Height > 0 &&
		len(cloned.Blit.Pixels) == cloned.Blit.Width*cloned.Blit.Height*4 {
		snap.Width = cloned.Blit.Width
		snap.Height = cloned.Blit.Height
		snap.Pixels = cloned.Blit.Pixels
		snap.Depth = cloned.Blit.Depth
	}
	return snap
}

type sampledFrame struct {
	w      int
	h      int
	pixels []byte
	depth  []float64
}

func sampleSnapshot(snap *debugFrameSnapshot, opts eframeOptions) sampledFrame {
	if snap == nil || snap.Width <= 0 || snap.Height <= 0 {
		return sampledFrame{}
	}
	sx0, sy0, sw, sh := 0, 0, snap.Width, snap.Height
	if opts.HasCrop {
		sx0 = max(0, min(opts.CropX, snap.Width-1))
		sy0 = max(0, min(opts.CropY, snap.Height-1))
		sw = max(1, min(opts.CropW, snap.Width-sx0))
		sh = max(1, min(opts.CropH, snap.Height-sy0))
	}
	ow, oh := sw, sh
	if opts.OutW > 0 && opts.OutH > 0 && !opts.HasCrop {
		ow = max(1, min(opts.OutW, snap.Width))
		oh = max(1, min(opts.OutH, snap.Height))
	} else if opts.OutW > 0 && !opts.HasCrop {
		ow = max(1, min(opts.OutW, snap.Width))
		oh = max(1, int(math.Round(float64(snap.Height)*float64(ow)/float64(snap.Width))))
	}
	pix := make([]byte, ow*oh*4)
	var depth []float64
	if len(snap.Depth) == snap.Width*snap.Height {
		depth = make([]float64, ow*oh)
	}
	for y := 0; y < oh; y++ {
		sy := sy0 + (y*sh)/oh
		for x := 0; x < ow; x++ {
			sx := sx0 + (x*sw)/ow
			srcIdx := sy*snap.Width + sx
			dstIdx := y*ow + x
			si := srcIdx * 4
			di := dstIdx * 4
			pix[di] = snap.Pixels[si]
			pix[di+1] = snap.Pixels[si+1]
			pix[di+2] = snap.Pixels[si+2]
			pix[di+3] = snap.Pixels[si+3]
			if depth != nil {
				depth[dstIdx] = snap.Depth[srcIdx]
			}
		}
	}
	return sampledFrame{w: ow, h: oh, pixels: pix, depth: depth}
}

func computeFrameMetrics(snap, prev *debugFrameSnapshot) (bgPct, diffPct float64, zMin, zMax float64, nanCount int, hasDepth bool) {
	if snap == nil || snap.Width <= 0 || snap.Height <= 0 {
		return 0, 0, 0, 0, 0, false
	}
	total := snap.Width * snap.Height
	bg := parseColor(snap.Scene.Background)
	bgCount := 0
	for i := 0; i < total; i++ {
		pi := i * 4
		if snap.Pixels[pi] == bg.R && snap.Pixels[pi+1] == bg.G && snap.Pixels[pi+2] == bg.B {
			bgCount++
		}
	}
	bgPct = float64(bgCount) * 100.0 / float64(total)

	if prev != nil && prev.Width == snap.Width && prev.Height == snap.Height && len(prev.Pixels) == len(snap.Pixels) {
		diffCount := 0
		for i := 0; i < total; i++ {
			pi := i * 4
			if snap.Pixels[pi] != prev.Pixels[pi] || snap.Pixels[pi+1] != prev.Pixels[pi+1] || snap.Pixels[pi+2] != prev.Pixels[pi+2] {
				diffCount++
			}
		}
		diffPct = float64(diffCount) * 100.0 / float64(total)
	}

	if len(snap.Depth) == total {
		hasDepth = true
		zMin = math.MaxFloat64
		zMax = 0
		for _, z := range snap.Depth {
			if math.IsNaN(z) || math.IsInf(z, 0) {
				nanCount++
				continue
			}
			if z >= 1e30 {
				continue
			}
			if z < zMin {
				zMin = z
			}
			if z > zMax {
				zMax = z
			}
		}
		if zMin == math.MaxFloat64 {
			zMin = 0
		}
	}
	return bgPct, diffPct, zMin, zMax, nanCount, hasDepth
}

func buildRowTokens(sf sampledFrame, y int, mode string) []string {
	tokens := make([]string, sf.w)
	for x := 0; x < sf.w; x++ {
		idx := y*sf.w + x
		if mode == "depth" {
			if sf.depth != nil {
				tokens[x] = depthKey(sf.depth[idx])
			} else {
				tokens[x] = "inf"
			}
			continue
		}
		pi := idx * 4
		tokens[x] = pixelKeyColor(sf.pixels[pi], sf.pixels[pi+1], sf.pixels[pi+2], mode)
	}
	return tokens
}

func encodeRLE(tokens []string, pal map[string]string) string {
	if len(tokens) == 0 {
		return ""
	}
	var b strings.Builder
	cur := pal[tokens[0]]
	run := 1
	for i := 1; i < len(tokens); i++ {
		id := pal[tokens[i]]
		if id == cur {
			run++
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		if run == 1 {
			b.WriteString(cur)
		} else {
			b.WriteString(cur)
			b.WriteByte('*')
			b.WriteString(strconv.Itoa(run))
		}
		cur = id
		run = 1
	}
	if b.Len() > 0 {
		b.WriteByte(' ')
	}
	if run == 1 {
		b.WriteString(cur)
	} else {
		b.WriteString(cur)
		b.WriteByte('*')
		b.WriteString(strconv.Itoa(run))
	}
	return b.String()
}

func assignPalette(counts map[string]int) ([]string, map[string]string) {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if counts[keys[i]] != counts[keys[j]] {
			return counts[keys[i]] > counts[keys[j]]
		}
		return keys[i] < keys[j]
	})
	pal := make(map[string]string, len(keys))
	entries := make([]string, 0, len(keys))
	for i, k := range keys {
		id := paletteID(i)
		pal[k] = id
		entries = append(entries, id+":"+k)
	}
	return entries, pal
}

func encodeEFrame(snap, prev *debugFrameSnapshot, opts eframeOptions) string {
	if snap == nil {
		return "EFRAME none\nEND"
	}
	mode := opts.Mode
	if mode == "" {
		mode = "q16"
	}
	tokenMode := mode
	if mode == "diff" {
		tokenMode = opts.DiffMode
		if tokenMode == "" {
			tokenMode = "q16"
		}
	}

	var out strings.Builder
	bgPct, diffPct, zMin, zMax, nanCount, hasDepth := computeFrameMetrics(snap, prev)

	if snap.Width <= 0 || snap.Height <= 0 {
		fmt.Fprintf(&out, "EFRAME 0x0 frame=%d mode=%s (no pixel buffer)\n", snap.Frame, mode)
		out.WriteString(formatSceneSummary(&snap.Scene))
		out.WriteString("\nEND")
		return out.String()
	}

	sf := sampleSnapshot(snap, opts)
	if opts.HasCrop {
		fmt.Fprintf(&out, "EFRAME %dx%d frame=%d mode=%s crop=%d,%d+%dx%d\n",
			sf.w, sf.h, snap.Frame, mode, max(0, opts.CropX), max(0, opts.CropY), sf.w, sf.h)
	} else {
		fmt.Fprintf(&out, "EFRAME %dx%d frame=%d mode=%s src=%dx%d\n",
			sf.w, sf.h, snap.Frame, mode, snap.Width, snap.Height)
	}
	if hasDepth {
		fmt.Fprintf(&out, "M bg=%.1f%% diff=%.1f%% zmin=%.2f zmax=%.2f nan=%d\n", bgPct, diffPct, zMin, zMax, nanCount)
	} else {
		fmt.Fprintf(&out, "M bg=%.1f%% diff=%.1f%% depth=none\n", bgPct, diffPct)
	}

	if mode == "diff" && prev != nil && prev.Width == snap.Width && prev.Height == snap.Height {
		pf := sampleSnapshot(prev, opts)
		counts := make(map[string]int)
		changedRows := make([]struct {
			y   int
			cur []string
		}, 0)
		for y := 0; y < sf.h; y++ {
			curTok := buildRowTokens(sf, y, tokenMode)
			prevTok := buildRowTokens(pf, y, tokenMode)
			same := true
			for x := 0; x < len(curTok); x++ {
				if curTok[x] != prevTok[x] {
					same = false
					break
				}
			}
			if same {
				continue
			}
			for _, tk := range curTok {
				counts[tk]++
			}
			changedRows = append(changedRows, struct {
				y   int
				cur []string
			}{y: y, cur: curTok})
		}
		fmt.Fprintf(&out, "DIFF base=%d cur=%d changed_rows=%d/%d\n", prev.Frame, snap.Frame, len(changedRows), sf.h)
		if len(changedRows) > 0 {
			entries, pal := assignPalette(counts)
			out.WriteString("P ")
			out.WriteString(strings.Join(entries, " "))
			out.WriteByte('\n')
			for _, r := range changedRows {
				fmt.Fprintf(&out, "y%d: %s\n", r.y, encodeRLE(r.cur, pal))
			}
		}
		out.WriteString("END")
		return out.String()
	}

	counts := make(map[string]int)
	rows := make([][]string, sf.h)
	for y := 0; y < sf.h; y++ {
		rt := buildRowTokens(sf, y, tokenMode)
		rows[y] = rt
		for _, tk := range rt {
			counts[tk]++
		}
	}
	entries, pal := assignPalette(counts)
	out.WriteString("P ")
	out.WriteString(strings.Join(entries, " "))
	out.WriteByte('\n')

	prevEnc := ""
	repeat := 0
	flushRepeat := func() {
		if repeat > 0 {
			fmt.Fprintf(&out, "\"=%d\n", repeat)
			repeat = 0
		}
	}
	for y := 0; y < sf.h; y++ {
		enc := encodeRLE(rows[y], pal)
		if y > 0 && enc == prevEnc {
			repeat++
			continue
		}
		flushRepeat()
		fmt.Fprintf(&out, "y%d: %s\n", y, enc)
		prevEnc = enc
	}
	flushRepeat()
	out.WriteString("END")
	return out.String()
}

func formatSceneSummary(sc *screenScene) string {
	if sc == nil {
		return "SCENE none"
	}
	var out strings.Builder
	blitInfo := "none"
	if sc.Blit != nil {
		blitInfo = fmt.Sprintf("%dx%d", sc.Blit.Width, sc.Blit.Height)
	}
	boxes := len(sc.Boxes)
	circles := len(sc.Circles)
	lines := len(sc.Lines)
	tris := len(sc.Triangles)
	labels := make([]screenLabel, 0, len(sc.Labels))
	labels = append(labels, sc.Labels...)
	for _, sh := range sc.Shapes {
		switch sh.kind {
		case "box":
			boxes++
		case "circle":
			circles++
		case "line":
			lines++
		case "triangle":
			tris++
		case "label":
			labels = append(labels, sh.label)
		}
	}
	fmt.Fprintf(&out, "SCENE bg=%s blit=%s boxes=%d circles=%d lines=%d tris=%d labels=%d",
		sc.Background, blitInfo, boxes, circles, lines, tris, len(labels))
	for _, lb := range labels {
		fmt.Fprintf(&out, "\n  L(%g,%g %gpx %s): %q", lb.X, lb.Y, lb.Size, lb.Color, lb.Content)
	}
	return out.String()
}

func saveFramePNG(snap *debugFrameSnapshot, path string) error {
	if snap == nil || snap.Width <= 0 || snap.Height <= 0 {
		return fmt.Errorf("no pixel buffer captured yet")
	}
	img := image.NewNRGBA(image.Rect(0, 0, snap.Width, snap.Height))
	for y := 0; y < snap.Height; y++ {
		for x := 0; x < snap.Width; x++ {
			pi := (y*snap.Width + x) * 4
			img.SetNRGBA(x, y, color.NRGBA{
				R: snap.Pixels[pi],
				G: snap.Pixels[pi+1],
				B: snap.Pixels[pi+2],
				A: snap.Pixels[pi+3],
			})
		}
	}
	clean := filepath.Clean(path)
	if err := os.MkdirAll(filepath.Dir(clean), 0o755); err != nil {
		return err
	}
	f, err := os.Create(clean)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return png.Encode(f, img)
}
