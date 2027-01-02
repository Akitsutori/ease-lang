package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ease-lang/internal/desktop"
	"ease-lang/internal/ease"
)

func parseVec3Flag(s string) (desktop.Vec3, error) {
	parts := strings.Split(s, ",")
	if len(parts) != 3 {
		return desktop.Vec3{}, fmt.Errorf("expected x,y,z, got %q", s)
	}
	vals := [3]float64{}
	for i, part := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil {
			return desktop.Vec3{}, fmt.Errorf("invalid coordinate %q in %q", part, s)
		}
		vals[i] = v
	}
	return desktop.Vec3{X: vals[0], Y: vals[1], Z: vals[2]}, nil
}

type previewArgs struct {
	filePath string
	outPath  string
	opts     desktop.PreviewOptions
}

func splitFlagToken(a string) (key, val string, hasEq bool) {
	if strings.HasPrefix(a, "-") && strings.Contains(a, "=") {
		parts := strings.SplitN(a, "=", 2)
		return parts[0], parts[1], true
	}
	return a, "", false
}

func consumeFlagVal(args []string, idx *int, key, eqVal string, hasEq bool) (string, bool) {
	if hasEq {
		return eqVal, true
	}
	if *idx+1 >= len(args) {
		fmt.Fprintln(os.Stderr, "preview: missing value after "+key)
		return "", false
	}
	*idx++
	return args[*idx], true
}

func applyPreviewFloatFlag(key, v string, opts *desktop.PreviewOptions) bool {
	switch key {
	case "-zoom", "--zoom":
		z, err := strconv.ParseFloat(v, 64)
		if err != nil || !(z > 0) {
			fmt.Fprintf(os.Stderr, "preview: invalid -zoom %q\n", v)
			return false
		}
		opts.Zoom = z
	case "-yaw", "--yaw":
		deg, err := strconv.ParseFloat(v, 64)
		if err != nil {
			fmt.Fprintf(os.Stderr, "preview: invalid -yaw %q\n", v)
			return false
		}
		opts.HasYaw, opts.YawDeg = true, deg
	case "-pitch", "--pitch":
		deg, err := strconv.ParseFloat(v, 64)
		if err != nil {
			fmt.Fprintf(os.Stderr, "preview: invalid -pitch %q\n", v)
			return false
		}
		opts.HasPitch, opts.PitchDeg = true, deg
	case "-dist", "--dist":
		d, err := strconv.ParseFloat(v, 64)
		if err != nil || !(d > 0) {
			fmt.Fprintf(os.Stderr, "preview: invalid -dist %q\n", v)
			return false
		}
		opts.HasDist, opts.Dist = true, d
	}
	return true
}

func applyPreviewValueFlag(key, v string, pa *previewArgs) bool {
	switch key {
	case "-out", "--out", "-o":
		pa.outPath = v
	case "-size", "--size":
		n, err := strconv.Atoi(v)
		if err != nil {
			fmt.Fprintf(os.Stderr, "preview: invalid -size %q\n", v)
			return false
		}
		pa.opts.TileSize = n
	case "-target", "--target":
		vec, err := parseVec3Flag(v)
		if err != nil {
			fmt.Fprintf(os.Stderr, "preview: invalid -target: %v\n", err)
			return false
		}
		pa.opts.HasTarget, pa.opts.Target = true, vec
	default:
		return applyPreviewFloatFlag(key, v, &pa.opts)
	}
	return true
}

func isPreviewValueFlag(key string) bool {
	switch key {
	case "-out", "--out", "-o", "-size", "--size", "-zoom", "--zoom",
		"-yaw", "--yaw", "-pitch", "--pitch", "-dist", "--dist", "-target", "--target":
		return true
	}
	return false
}

func parsePreviewArgs(args []string) (previewArgs, int) {
	pa := previewArgs{opts: desktop.PreviewOptions{TileSize: 384, Zoom: 1.0}}
	for i := 0; i < len(args); i++ {
		key, eqVal, hasEq := splitFlagToken(args[i])
		if isPreviewValueFlag(key) {
			v, ok := consumeFlagVal(args, &i, key, eqVal, hasEq)
			if !ok || !applyPreviewValueFlag(key, v, &pa) {
				return pa, 2
			}
			continue
		}
		switch key {
		case "-cull", "--cull":
			pa.opts.Cull = true
		case "-single", "--single":
			pa.opts.Single = true
		default:
			if strings.HasPrefix(args[i], "-") {
				fmt.Fprintf(os.Stderr, "preview: unknown flag %q\n", args[i])
				return pa, 2
			}
			if pa.filePath != "" {
				fmt.Fprintln(os.Stderr, "preview: expected a single .ease or .glb file path")
				return pa, 2
			}
			pa.filePath = args[i]
		}
	}
	if pa.filePath == "" {
		fmt.Fprintln(os.Stderr, "Usage: ease preview <file.ease|file.glb> [-out <preview.png>] [-size <px>] [-zoom <f>] [-cull] [-single] [-yaw <deg>] [-pitch <deg>] [-dist <m>] [-target <x,y,z>]")
		return pa, 2
	}
	return pa, 0
}

func loadPreviewWorld(filePath string, srcBytes []byte) (*desktop.World3D, map[uint32]desktop.PreviewTexture, bool) {
	isGLB := strings.EqualFold(filepath.Ext(filePath), ".glb") || (len(srcBytes) >= 4 && string(srcBytes[:4]) == "glTF")
	if isGLB {
		w, tex, gErr := desktop.LoadGLBToWorld3D(srcBytes)
		if gErr != nil {
			fmt.Fprintf(os.Stderr, "preview: %v\n", gErr)
			return nil, nil, false
		}
		return w, tex, true
	}
	var capturedWorld *desktop.World3D
	var capturedTextures map[uint32]desktop.PreviewTexture
	_, evalErr := ease.EvalProgramWithOptions(string(srcBytes), filePath, ease.EvalOptions{
		In:       os.Stdin,
		Out:      os.Stdout,
		Headless: true,
		Args:     []string{},
		Env:      os.Environ(),
		CaptureWorld3D: func(world *desktop.World3D, textures map[uint32]desktop.PreviewTexture) {
			capturedWorld = world
			capturedTextures = textures
		},
	})
	if evalErr != nil {
		fmt.Fprintln(os.Stderr, evalErr)
		return nil, nil, false
	}
	return capturedWorld, capturedTextures, true
}

func writePreviewPNG(outPath string, img *image.NRGBA) error {
	if dir := filepath.Dir(outPath); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	if encErr := png.Encode(f, img); encErr != nil {
		_ = f.Close()
		return encErr
	}
	return f.Close()
}

func cmdPreview(args []string) int {
	pa, code := parsePreviewArgs(args)
	if code != 0 {
		return code
	}
	srcBytes, err := os.ReadFile(pa.filePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "preview: %v\n", err)
		return 1
	}
	if pa.outPath == "" {
		ext := filepath.Ext(pa.filePath)
		pa.outPath = strings.TrimSuffix(pa.filePath, ext) + "_preview.png"
	}
	if pa.opts.TileSize < 128 {
		pa.opts.TileSize = 128
	} else if pa.opts.TileSize > 1024 {
		pa.opts.TileSize = 1024
	}

	capturedWorld, capturedTextures, ok := loadPreviewWorld(pa.filePath, srcBytes)
	if !ok {
		return 1
	}
	if capturedWorld == nil || len(capturedWorld.Props) == 0 {
		fmt.Fprintln(os.Stderr, "preview: program did not build/export any 3D World3D props")
		return 1
	}

	type renderRes struct {
		img *image.NRGBA
		err error
	}
	ch := make(chan renderRes, 1)
	ease.MainThreadDispatch(func() {
		img, rErr := desktop.RenderWorldPreview(capturedWorld, capturedTextures, pa.opts)
		ch <- renderRes{img: img, err: rErr}
	})
	res := <-ch
	if res.err != nil {
		fmt.Fprintf(os.Stderr, "preview: %v\n", res.err)
		return 1
	}
	if err := writePreviewPNG(pa.outPath, res.img); err != nil {
		fmt.Fprintf(os.Stderr, "preview: %v\n", err)
		return 1
	}
	fmt.Printf("rendered %s (%dx%d, %d props, cull=%v)\n", pa.outPath, res.img.Bounds().Dx(), res.img.Bounds().Dy(), len(capturedWorld.Props), pa.opts.Cull)
	return 0
}
