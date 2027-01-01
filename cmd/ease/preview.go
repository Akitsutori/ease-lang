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

func cmdPreview(args []string) int {
	var filePath string
	var outPath string
	tileSize := 384
	zoom := 1.0

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-out" || a == "--out" || a == "-o":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "preview: missing path after "+a)
				return 2
			}
			i++
			outPath = args[i]
		case strings.HasPrefix(a, "--out=") || strings.HasPrefix(a, "-out="):
			outPath = strings.SplitN(a, "=", 2)[1]
		case a == "-size" || a == "--size":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "preview: missing pixel size after "+a)
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil {
				fmt.Fprintf(os.Stderr, "preview: invalid -size %q\n", args[i])
				return 2
			}
			tileSize = n
		case strings.HasPrefix(a, "--size=") || strings.HasPrefix(a, "-size="):
			n, err := strconv.Atoi(strings.SplitN(a, "=", 2)[1])
			if err != nil {
				fmt.Fprintf(os.Stderr, "preview: invalid -size\n")
				return 2
			}
			tileSize = n
		case a == "-zoom" || a == "--zoom":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "preview: missing factor after "+a)
				return 2
			}
			i++
			z, err := strconv.ParseFloat(args[i], 64)
			if err != nil || !(z > 0) {
				fmt.Fprintf(os.Stderr, "preview: invalid -zoom %q\n", args[i])
				return 2
			}
			zoom = z
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(os.Stderr, "preview: unknown flag %q\n", a)
			return 2
		default:
			if filePath != "" {
				fmt.Fprintln(os.Stderr, "preview: expected a single .ease file path")
				return 2
			}
			filePath = a
		}
	}

	if filePath == "" {
		fmt.Fprintln(os.Stderr, "Usage: ease preview <file.ease> [-out <preview.png>] [-size <tile_px>] [-zoom <factor>]")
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
	if tileSize < 128 {
		tileSize = 128
	} else if tileSize > 1024 {
		tileSize = 1024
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
		img, rErr := desktop.RenderWorldPreviewSheet(capturedWorld, capturedTextures, tileSize, zoom)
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
	fmt.Printf("rendered %s (%dx%d, %d props)\n", outPath, tileSize*2, tileSize*2, len(capturedWorld.Props))
	return 0
}
