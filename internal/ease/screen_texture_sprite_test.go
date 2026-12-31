package ease

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"ease-lang/internal/desktop"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

func makeTwoFramePNGBytes(t *testing.T, left, right color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	for y := range 2 {
		for x := range 4 {
			if x < 2 {
				img.SetNRGBA(x, y, left)
			} else {
				img.SetNRGBA(x, y, right)
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode failed: %v", err)
	}
	return buf.Bytes()
}

func formatEaseByteSeq(data []byte) string {
	var b strings.Builder
	b.WriteString("sequence ")
	for i, v := range data {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "%d", v)
	}
	return b.String()
}

func TestScreenTexturePNGBytesViaMemFSAndSpriteDraw(t *testing.T) {
	pngBytes := makeTwoFramePNGBytes(t, color.NRGBA{R: 255, G: 0, B: 0, A: 255}, color.NRGBA{R: 0, G: 255, B: 0, A: 255})
	src := fmt.Sprintf(`import screen
import system
import testing

test "load png bytes via memfs and draw sprite"
    testing:memfs
    system:save "sprite.png" (%s) as bytes
    raw = system:load "sprite.png" as bytes

    win = screen.Screen with width = 128, height = 128, title = "Sprite Test", fps = 60
    tex = screen:texture win raw
    sp = screen.Sprite with x = 10, y = 10, width = 32, height = 32, texture = tex, frame = 2, frames = 2, alpha = 0.8, blend = "normal"
    screen:clear win "#000000"
    screen:draw win sp
    expect tex is 1
end
`, formatEaseByteSeq(pngBytes))

	rep, err := RunChecksFromFile(src, filepath.Join(t.TempDir(), "sprite_memfs_test.ease"))
	if err != nil {
		t.Fatalf("RunChecksFromFile failed: %v", err)
	}
	if rep.Failed != 0 || rep.Passed != 1 {
		t.Fatalf("expected 1 passing test, got %+v", rep)
	}
}

func TestScreenTextureInvalidBytesFails(t *testing.T) {
	src := `import screen

to main
    win = screen.Screen with width = 64, height = 64, fps = 60
    bad = sequence 1, 2, 3, 4
    tex = screen:texture win bad
    say tex
end

main
`
	var out bytes.Buffer
	_, err := EvalProgramHeadlessWithTrace(src, strings.NewReader(""), &out, nil)
	if err == nil {
		t.Fatal("expected RuntimeError for invalid PNG/JPEG bytes, got nil")
	}
	if !strings.Contains(err.Error(), "PNG/JPEG") {
		t.Fatalf("expected PNG/JPEG error message, got %v", err)
	}
}

func TestSpriteUVSliceMath(t *testing.T) {
	cases := []struct {
		frame, frames uint16
		u0, u1        float32
	}{
		{1, 2, 0.0, 0.5},
		{2, 2, 0.5, 1.0},
		{1, 6, 0.0, 1.0 / 6.0},
		{6, 6, 5.0 / 6.0, 1.0},
		{0, 0, 0.0, 1.0},
		{99, 4, 0.75, 1.0},
	}
	for _, tc := range cases {
		u0, u1 := desktop.SpriteUVSlice(tc.frame, tc.frames)
		if math.Abs(float64(u0-tc.u0)) > 1e-5 || math.Abs(float64(u1-tc.u1)) > 1e-5 {
			t.Errorf("SpriteUVSlice(%d, %d) = (%f, %f), want (%f, %f)", tc.frame, tc.frames, u0, u1, tc.u0, tc.u1)
		}
	}
}

func TestSpriteAndPNGTextureWASMParity(t *testing.T) {
	pngBytes := makeTwoFramePNGBytes(t, color.NRGBA{R: 255, G: 0, B: 0, A: 255}, color.NRGBA{R: 0, G: 255, B: 0, A: 255})
	src := fmt.Sprintf(`import screen

to main
    win = screen.Screen with width = 64, height = 64, title = "WASM Sprite", fps = 60
    raw = %s
    tex = screen:texture win raw
    sp = screen.Sprite with x = 4, y = 8, width = 16, height = 24, texture = tex, frame = 2, frames = 2, alpha = 0.5, blend = "add"
    screen:draw win sp
    say tex
end

main
`, formatEaseByteSeq(pngBytes))

	// Run Go evaluator baseline
	var goOut bytes.Buffer
	if _, err := EvalProgramHeadlessWithTrace(src, strings.NewReader(""), &goOut, nil); err != nil {
		t.Fatalf("Go eval failed: %v", err)
	}

	// Compile to WASM and verify upload_image_bytes + draw_shape opcode 6
	wasmBytes, err := CompileProgramToWasm(src, filepath.Join(t.TempDir(), "sprite.ease"))
	if err != nil {
		t.Fatalf("CompileProgramToWasm failed: %v", err)
	}

	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	defer func() { _ = rt.Close(ctx) }()

	var gotPNG []byte
	var gotSprite desktop.SpriteQuad
	var gotSpriteSeen bool
	var wasmOut bytes.Buffer

	_, err = rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, p, l uint32) {
		b, _ := m.Memory().Read(p, l)
		wasmOut.Write(b)
		wasmOut.WriteByte('\n')
	}).Export("log").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, p, l uint32) {}).Export("panic").
		NewFunctionBuilder().WithFunc(func(float64, float64, uint32, uint32, float64, uint32) {}).Export("open_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("clear_screen").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, p, l uint32) {
		buf, ok := m.Memory().Read(p, l)
		if !ok || len(buf) < 30 || buf[0] != 6 {
			return
		}
		gotSpriteSeen = true
		gotSprite = desktop.SpriteQuad{
			X:       math.Float32frombits(binary.LittleEndian.Uint32(buf[1:5])),
			Y:       math.Float32frombits(binary.LittleEndian.Uint32(buf[5:9])),
			Width:   math.Float32frombits(binary.LittleEndian.Uint32(buf[9:13])),
			Height:  math.Float32frombits(binary.LittleEndian.Uint32(buf[13:17])),
			Texture: binary.LittleEndian.Uint32(buf[17:21]),
			Frame:   binary.LittleEndian.Uint16(buf[21:23]),
			Frames:  binary.LittleEndian.Uint16(buf[23:25]),
			Alpha:   math.Float32frombits(binary.LittleEndian.Uint32(buf[25:29])),
			Add:     buf[29] == 1,
		}
	}).Export("draw_shape").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("blit_grid").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 0 }).Export("upload_texture").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 0 }).Export("upload_rgba").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, dataPtr, count uint32) uint32 {
		rawF64, ok := m.Memory().Read(dataPtr, count*8)
		if !ok {
			return 0
		}
		gotPNG = make([]byte, count)
		for i := range count {
			fv := math.Float64frombits(binary.LittleEndian.Uint64(rawF64[i*8 : i*8+8]))
			gotPNG[i] = byte(int(fv))
		}
		if _, _, _, decErr := desktop.DecodeImageBytesRGBA(gotPNG); decErr != nil {
			return 0
		}
		return 1
	}).Export("upload_image_bytes").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("render_world").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint64) uint32 { return 0 }).Export("export_glb").
		NewFunctionBuilder().WithFunc(func(uint32, uint64, uint64) uint32 { return 0 }).Export("export_png").
		NewFunctionBuilder().WithFunc(func(uint32) uint32 { return 0 }).Export("poll_event").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("poll_keys").
		NewFunctionBuilder().WithFunc(func(lo, _ int64) int64 { return lo }).Export("random_int").
		NewFunctionBuilder().WithFunc(func(uint32, float64, uint32, uint32, float64, uint32) {}).Export("play_melody").
		NewFunctionBuilder().WithFunc(func() {}).Export("stop_melody").
		NewFunctionBuilder().WithFunc(func(v float64, buf, capN uint32) uint32 { return 0 }).Export("f64_to_text").
		Instantiate(ctx)
	if err != nil {
		t.Fatalf("instantiate env failed: %v", err)
	}
	mod, err := rt.Instantiate(ctx, wasmBytes)
	if err != nil {
		t.Fatalf("instantiate wasm failed: %v", err)
	}
	if _, err := mod.ExportedFunction("ease_init").Call(ctx); err != nil {
		t.Fatalf("ease_init failed: %v", err)
	}

	if !bytes.Equal(gotPNG, pngBytes) {
		t.Fatalf("WASM upload_image_bytes received %d bytes, want %d bytes", len(gotPNG), len(pngBytes))
	}
	if !gotSpriteSeen {
		t.Fatal("expected draw_shape opcode 6 for screen.Sprite")
	}
	if gotSprite.Texture != 1 || gotSprite.Frame != 2 || gotSprite.Frames != 2 || !gotSprite.Add || gotSprite.X != 4 || gotSprite.Y != 8 || gotSprite.Width != 16 || gotSprite.Height != 24 || math.Abs(float64(gotSprite.Alpha-0.5)) > 1e-4 {
		t.Fatalf("unexpected decoded Sprite wire payload: %+v", gotSprite)
	}
}

func TestScreenColorGridTextureGoAndWasmParity(t *testing.T) {
	t.Setenv("EASE_STD", "")
	src := `import screen

to make_tex returns grid of screen.Color
    g = grid 2 2 of screen.Color
    g = update g 1 1 (screen.Color with r = 200, g = 100, b = 50)
    g = update g 2 1 (screen.Color with r = 10, g = 20, b = 30, a = 128)
    g = update g 1 2 (screen.Color with r = 255, g = 255, b = 255, a = 0)
    g = update g 2 2 (screen.Color with r = 40, g = 80, b = 120, a = 200)
    -> g
end

to main
    win = screen.Screen with width = 64, height = 64, title = "color_tex", fps = 60
    tex = screen:texture win (make_tex)
    sp = screen.Sprite with x = 0, y = 0, width = 16, height = 16, texture = tex
    screen:clear win "#000000"
    screen:draw win sp
    st = screen:show win
    say "{st.status}"
end

main
`
	// 1. Verify Go unpackGridRGBA directly
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	ev := NewEvaluator(src, prog, &bytes.Buffer{})
	if regErr := ev.RegisterDeclarations(prog); regErr != nil {
		t.Fatalf("RegisterDeclarations failed: %v", regErr)
	}
	if _, ok := ev.global.LookupFunc("make_tex"); !ok {
		t.Fatal("missing make_tex")
	}
	gvVal, err := ev.callFunction("make_tex", nil, 0, 0)
	if err != nil {
		t.Fatalf("make_tex failed: %v", err)
	}
	gv, ok := gvVal.(*GridValue)
	if !ok {
		t.Fatalf("expected *GridValue, got %T", gvVal)
	}
	w, h, goRGBA := unpackGridRGBA(gv)
	wantRGBA := []byte{
		200, 100, 50, 255,
		10, 20, 30, 128,
		255, 255, 255, 0,
		40, 80, 120, 200,
	}
	if w != 2 || h != 2 || !bytes.Equal(goRGBA, wantRGBA) {
		t.Fatalf("Go unpackGridRGBA mismatch: (%d,%d) %v != %v", w, h, goRGBA, wantRGBA)
	}

	// 2. Verify WASM upload_rgba receives exact same RGBA8 bytes
	wasmBytes, err := CompileProgramToWasmForHost(src, "")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost failed: %v", err)
	}
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	defer func() { _ = rt.Close(ctx) }()

	var wasmRGBA []byte
	var wasmW, wasmH uint32
	_, err = rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("log").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, p, l uint32) {
		b, _ := m.Memory().Read(p, l)
		t.Fatalf("wasm panic: %s", string(b))
	}).Export("panic").
		NewFunctionBuilder().WithFunc(func(float64, float64, uint32, uint32, float64, uint32) {}).Export("open_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("clear_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("draw_shape").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("blit_grid").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 0 }).Export("upload_texture").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, dataPtr, width, height uint32) uint32 {
		wasmW, wasmH = width, height
		b, ok := m.Memory().Read(dataPtr, width*height*4)
		if !ok {
			return 0
		}
		wasmRGBA = append([]byte(nil), b...)
		return 1
	}).Export("upload_rgba").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("upload_image_bytes").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("render_world").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint64) uint32 { return 0 }).Export("export_glb").
		NewFunctionBuilder().WithFunc(func(uint32, uint64, uint64) uint32 { return 0 }).Export("export_png").
		NewFunctionBuilder().WithFunc(func(uint32) uint32 { return 0 }).Export("poll_event").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("poll_keys").
		NewFunctionBuilder().WithFunc(func(lo, _ int64) int64 { return lo }).Export("random_int").
		NewFunctionBuilder().WithFunc(func(uint32, float64, uint32, uint32, float64, uint32) {}).Export("play_melody").
		NewFunctionBuilder().WithFunc(func() {}).Export("stop_melody").
		NewFunctionBuilder().WithFunc(func(float64, uint32, uint32) uint32 { return 0 }).Export("f64_to_text").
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
		NewFunctionBuilder().WithFunc(func(float64) {}).Export("sys_sleep").
		NewFunctionBuilder().WithFunc(func(float64) {}).Export("sys_exit_code").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_exit_msg").
		NewFunctionBuilder().WithFunc(func() int64 { return 0 }).Export("sys_now").
		NewFunctionBuilder().WithFunc(func() float64 { return 0 }).Export("sys_clock").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32) {}).Export("step_begin").
		NewFunctionBuilder().WithFunc(func() {}).Export("step_end").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("step_fail").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("grid_proj_dispatch").
		Instantiate(ctx)
	if err != nil {
		t.Fatalf("instantiate env failed: %v", err)
	}
	mod, err := rt.Instantiate(ctx, wasmBytes)
	if err != nil {
		t.Fatalf("instantiate wasm failed: %v", err)
	}
	if _, err := mod.ExportedFunction("ease_init").Call(ctx); err != nil {
		t.Fatalf("ease_init failed: %v", err)
	}
	if wasmW != 2 || wasmH != 2 || !bytes.Equal(wasmRGBA, wantRGBA) {
		t.Fatalf("WASM upload_rgba mismatch: (%d,%d) %v != %v", wasmW, wasmH, wasmRGBA, wantRGBA)
	}
}

func TestScreenColorChannelDomainNegative(t *testing.T) {
	t.Setenv("EASE_STD", "")
	src := `import screen
to main
    c = screen.Color with r = 300
    say "{c.r}"
end
main
`
	if _, err := ParseProgram(src); err == nil || !strings.Contains(err.Error(), "Channel") {
		t.Fatalf("expected Channel domain TypeError for r = 300, got %v", err)
	}
}
