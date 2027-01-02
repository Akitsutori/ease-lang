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

func cmdPreview(args []string) int {
	var filePath string
	var outPath string
	opts := desktop.PreviewOptions{TileSize: 384, Zoom: 1.0}

	nextVal := func(i *int, flag string) (string, bool) {
		if *i+1 >= len(args) {
			fmt.Fprintln(os.Stderr, "preview: missing value after "+flag)
			return "", false
		}
		*i++
		return args[*i], true
	}

	for i := 0; i < len(args); i++ {
		a := args[i]
		val := ""
		hasEq := false
		key := a
		if strings.HasPrefix(a, "-") && strings.Contains(a, "=") {
			parts := strings.SplitN(a, "=", 2)
			key, val, hasEq = parts[0], parts[1], true
		}
		getArg := func() (string, bool) {
			if hasEq {
				return val, true
			}
			return nextVal(&i, key)
		}
		switch key {
		case "-out", "--out", "-o":
			v, ok := getArg()
			if !ok {
				return 2
			}
			outPath = v
		case "-size", "--size":
			v, ok := getArg()
			if !ok {
				return 2
			}
			n, err := strconv.Atoi(v)
			if err != nil {
				fmt.Fprintf(os.Stderr, "preview: invalid -size %q\n", v)
				return 2
			}
			opts.TileSize = n
		case "-zoom", "--zoom":
			v, ok := getArg()
			if !ok {
				return 2
			}
			z, err := strconv.ParseFloat(v, 64)
			if err != nil || !(z > 0) {
				fmt.Fprintf(os.Stderr, "preview: invalid -zoom %q\n", v)
				return 2
			}
			opts.Zoom = z
		case "-cull", "--cull":
			opts.Cull = true
		case "-single", "--single":
			opts.Single = true
		case "-yaw", "--yaw":
			v, ok := getArg()
			if !ok {
				return 2
			}
			deg, err := strconv.ParseFloat(v, 64)
			if err != nil {
				fmt.Fprintf(os.Stderr, "preview: invalid -yaw %q\n", v)
				return 2
			}
			opts.HasYaw, opts.YawDeg = true, deg
		case "-pitch", "--pitch":
			v, ok := getArg()
			if !ok {
				return 2
			}
			deg, err := strconv.ParseFloat(v, 64)
			if err != nil {
				fmt.Fprintf(os.Stderr, "preview: invalid -pitch %q\n", v)
				return 2
			}
			opts.HasPitch, opts.PitchDeg = true, deg
		case "-dist", "--dist":
			v, ok := getArg()
			if !ok {
				return 2
			}
			d, err := strconv.ParseFloat(v, 64)
			if err != nil || !(d > 0) {
				fmt.Fprintf(os.Stderr, "preview: invalid -dist %q\n", v)
				return 2
			}
			opts.HasDist, opts.Dist = true, d
		case "-target", "--target":
			v, ok := getArg()
			if !ok {
				return 2
			}
			vec, err := parseVec3Flag(v)
			if err != nil {
				fmt.Fprintf(os.Stderr, "preview: invalid -target: %v\n", err)
				return 2
			}
			opts.HasTarget, opts.Target = true, vec
		default:
			if strings.HasPrefix(a, "-") {
				fmt.Fprintf(os.Stderr, "preview: unknown flag %q\n", a)
				return 2
			}
			if filePath != "" {
				fmt.Fprintln(os.Stderr, "preview: expected a single .ease or .glb file path")
				return 2
			}
			filePath = a
		}
	}

	if filePath == "" {
		fmt.Fprintln(os.Stderr, "Usage: ease preview <file.ease|file.glb> [-out <preview.png>] [-size <px>] [-zoom <f>] [-cull] [-single] [-yaw <deg>] [-pitch <deg>] [-dist <m>] [-target <x,y,z>]")
		return 2
	}
	srcBytes, err := os.ReadFile(filePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "preview: %v\n", err)
		return 1
	}
	if outPath == "" {
		ext := filepath.Ext(filePath)
		stem := strings.TrimSuffix(filePath, ext)
		outPath = stem + "_preview.png"
	}
	if opts.TileSize < 128 {
		opts.TileSize = 128
	} else if opts.TileSize > 1024 {
		opts.TileSize = 1024
	}

	var capturedWorld *desktop.World3D
	var capturedTextures map[uint32]desktop.PreviewTexture
	isGLB := strings.EqualFold(filepath.Ext(filePath), ".glb") || (len(srcBytes) >= 4 && string(srcBytes[:4]) == "glTF")
	if isGLB {
		w, tex, gErr := desktop.LoadGLBToWorld3D(srcBytes)
		if gErr != nil {
			fmt.Fprintf(os.Stderr, "preview: %v\n", gErr)
			return 1
		}
		capturedWorld, capturedTextures = w, tex
	} else {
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
			return 1
		}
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
		img, rErr := desktop.RenderWorldPreview(capturedWorld, capturedTextures, opts)
		ch <- renderRes{img: img, err: rErr}
	})
	res := <-ch
	if res.err != nil {
		fmt.Fprintf(os.Stderr, "preview: %v\n", res.err)
		return 1
	}

	if dir := filepath.Dir(outPath); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	f, err := os.Create(outPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "preview: %v\n", err)
		return 1
	}
	if encErr := png.Encode(f, res.img); encErr != nil {
		_ = f.Close()
		fmt.Fprintf(os.Stderr, "preview: %v\n", encErr)
		return 1
	}
	if closeErr := f.Close(); closeErr != nil {
		fmt.Fprintf(os.Stderr, "preview: %v\n", closeErr)
		return 1
	}
	fmt.Printf("rendered %s (%dx%d, %d props, cull=%v)\n", outPath, res.img.Bounds().Dx(), res.img.Bounds().Dy(), len(capturedWorld.Props), opts.Cull)
	return 0
}
