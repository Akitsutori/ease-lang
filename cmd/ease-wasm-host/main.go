package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"golang.org/x/text/unicode/norm"
)

const (
	wasmExeMagic = "EASE_WASM_V1"
	maxFileSize  = 50 * 1024 * 1024
)

type screenEvent struct {
	kind uint8
	x, y float64
	key  string
}

type platformHost interface {
	OpenScreen(width, height int, title string, targetFps float64, canvas *Canvas)
	PresentIfDirty(canvas *Canvas)
	PumpEvents()
	PollEvent() (screenEvent, bool)
	PollKeys(maxKeys int) []string
	TargetFps() float64
	IsOpen() bool
	Close()

	PlayAudio(mixer *Mixer)
	StopAudio()
}

type headlessPlatformHost struct {
	maxFrames  int
	frameCount int
	closeSent  bool
	opened     bool
	targetFps  float64
	events     []screenEvent
	mixer      *Mixer
	peakAbs    int16
}

func newHeadlessPlatformHost(maxFrames int) *headlessPlatformHost {
	return &headlessPlatformHost{maxFrames: maxFrames}
}

func (h *headlessPlatformHost) OpenScreen(width, height int, title string, targetFps float64, canvas *Canvas) {
	if canvas != nil {
		canvas.Resize(width, height)
	}
	h.targetFps = targetFps
	h.opened = true
}

func (h *headlessPlatformHost) PresentIfDirty(canvas *Canvas) {
	if canvas != nil {
		canvas.ClearDirty()
	}
}

func (h *headlessPlatformHost) drainAudioBlock() {
	if h.mixer == nil {
		return
	}
	var buf [2048]int16
	h.mixer.RenderBlock(buf[:])
	for _, s := range buf {
		v := s
		if v < 0 {
			if v == -32768 {
				v = 32767
			} else {
				v = -v
			}
		}
		if v > h.peakAbs {
			h.peakAbs = v
		}
	}
}

func (h *headlessPlatformHost) PumpEvents() {
	h.frameCount++
	h.drainAudioBlock()
	if !h.closeSent && h.frameCount >= h.maxFrames {
		h.closeSent = true
		h.events = append(h.events, screenEvent{kind: 1})
	}
}

func (h *headlessPlatformHost) PollEvent() (screenEvent, bool) {
	if len(h.events) == 0 {
		return screenEvent{}, false
	}
	ev := h.events[0]
	h.events = h.events[1:]
	return ev, true
}

func (h *headlessPlatformHost) PollKeys(maxKeys int) []string { return nil }
func (h *headlessPlatformHost) TargetFps() float64            { return h.targetFps }
func (h *headlessPlatformHost) IsOpen() bool                  { return h.opened }
func (h *headlessPlatformHost) Close()                        { h.opened = false }
func (h *headlessPlatformHost) PlayAudio(mixer *Mixer)        { h.mixer = mixer }
func (h *headlessPlatformHost) StopAudio()                    {}

// Note: panicHost is defined inside run() once activeMod is created.

type rollingBuffer struct {
	mu       sync.Mutex
	maxBytes int
	buf      []byte
	pos      int
	wrapped  bool
}

func newRollingBuffer(maxBytes int) *rollingBuffer {
	if maxBytes < 64 {
		maxBytes = 64
	}
	return &rollingBuffer{maxBytes: maxBytes}
}

func (b *rollingBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if n == 0 {
		return 0, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	if n >= b.maxBytes {
		if len(b.buf)+n > b.maxBytes {
			b.wrapped = true
		}
		if len(b.buf) != b.maxBytes {
			b.buf = make([]byte, b.maxBytes)
		}
		copy(b.buf, p[n-b.maxBytes:])
		b.pos = 0
		return n, nil
	}

	if !b.wrapped {
		if len(b.buf)+n <= b.maxBytes {
			b.buf = append(b.buf, p...)
			return n, nil
		}
		b.wrapped = true
		drop := len(b.buf) + n - b.maxBytes
		ring := make([]byte, b.maxBytes)
		copied := copy(ring, b.buf[drop:])
		copy(ring[copied:], p)
		b.buf = ring
		b.pos = 0
		return n, nil
	}

	first := copy(b.buf[b.pos:], p)
	if first < n {
		copy(b.buf[0:], p[first:])
	}
	b.pos = (b.pos + n) % b.maxBytes
	return n, nil
}

func (b *rollingBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !b.wrapped {
		out := make([]byte, len(b.buf))
		copy(out, b.buf)
		return out
	}

	out := make([]byte, b.maxBytes)
	n := copy(out, b.buf[b.pos:])
	copy(out[n:], b.buf[:b.pos])

	skip := 0
	for skip < 3 && skip < len(out) && (out[skip]&0xC0) == 0x80 {
		skip++
	}
	return out[skip:]
}

var hostHasStderr = true

func shouldShowErrorDialog(hasStderr bool, exitCode int, errMsg string, getenv func(string) string) bool {
	if exitCode == 0 || strings.TrimSpace(errMsg) == "" {
		return false
	}
	if hasStderr {
		return false
	}
	if getenv != nil {
		if strings.TrimSpace(getenv("EASE_WASM_HEADLESS_FRAMES")) != "" {
			return false
		}
		if strings.TrimSpace(getenv("EASE_NO_ERROR_DIALOG")) == "1" {
			return false
		}
	}
	return true
}

func maybeShowErrorDialog(hasStderr bool, exitCode int, errMsg string, getenv func(string) string, showFn func(title, msg string)) {
	if !shouldShowErrorDialog(hasStderr, exitCode, errMsg, getenv) {
		return
	}
	if showFn != nil {
		showFn("Ease Runtime Error", errMsg)
	}
}

func panicRuntimeError(msg string) {
	full := "RuntimeError: " + msg
	fmt.Fprintln(os.Stderr, full)
	maybeShowErrorDialog(hostHasStderr, 1, full, os.Getenv, showPlatformErrorDialog)
	os.Exit(1)
}

func extractEmbeddedWasm(exePath string) ([]byte, bool) {
	data, err := os.ReadFile(exePath)
	if err != nil {
		return nil, false
	}
	trailerSize := 8 + len(wasmExeMagic)
	if len(data) < trailerSize {
		return nil, false
	}
	magicStart := len(data) - len(wasmExeMagic)
	if string(data[magicStart:]) != wasmExeMagic {
		return nil, false
	}
	lenStart := magicStart - 8
	wasmLen := binary.LittleEndian.Uint64(data[lenStart:magicStart])
	if wasmLen > uint64(lenStart) {
		return nil, false
	}
	wasmStart := lenStart - int(wasmLen)
	return data[wasmStart:lenStart], true
}

func readWasmString(mod api.Module, ptr, length uint32) string {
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

func readWasmPackedText(mod api.Module, packed uint64) string {
	return readWasmString(mod, uint32(packed>>32), uint32(packed))
}

func allocBytes(ctx context.Context, mod api.Module, data []byte) (uint32, uint32) {
	if len(data) == 0 {
		return 0, 0
	}
	allocFn := mod.ExportedFunction("ease_alloc")
	res, err := allocFn.Call(ctx, uint64(len(data)))
	if err != nil || len(res) == 0 {
		panicRuntimeError("wasm memory allocation failed")
	}
	ptr := uint32(res[0])
	if !mod.Memory().Write(ptr, data) {
		panicRuntimeError("wasm memory write out of bounds")
	}
	return ptr, uint32(len(data))
}

func allocPackedText(ctx context.Context, mod api.Module, s string) uint64 {
	ptr, l := allocBytes(ctx, mod, []byte(s))
	return (uint64(ptr) << 32) | uint64(l)
}

func buildWasmList(ctx context.Context, mod api.Module, elems []uint64) uint32 {
	capN := max(len(elems), 4)
	listNewFn := mod.ExportedFunction("ease_list_new")
	res, err := listNewFn.Call(ctx, uint64(capN))
	if err != nil || len(res) == 0 {
		panicRuntimeError("wasm list allocation failed")
	}
	hdr := uint32(res[0])
	mem := mod.Memory()
	dataPtr, ok := mem.ReadUint32Le(hdr)
	if !ok {
		panicRuntimeError("wasm list header read failed")
	}
	for i, el := range elems {
		mem.WriteUint64Le(dataPtr+uint32(i)*8, el)
	}
	mem.WriteUint32Le(hdr+4, uint32(len(elems)))
	// Maintain 6B COW invariant: usedLen at dataPtr - 8.
	mem.WriteUint32Le(dataPtr-8, uint32(len(elems)))
	return hdr
}

func buildWasmMap(ctx context.Context, mod api.Module, keys, vals []uint64) uint32 {
	kList := buildWasmList(ctx, mod, keys)
	vList := buildWasmList(ctx, mod, vals)
	allocFn := mod.ExportedFunction("ease_alloc")
	res, err := allocFn.Call(ctx, 8)
	if err != nil || len(res) == 0 {
		panicRuntimeError("wasm map allocation failed")
	}
	mapPtr := uint32(res[0])
	mem := mod.Memory()
	mem.WriteUint32Le(mapPtr, kList)
	mem.WriteUint32Le(mapPtr+4, vList)
	return mapPtr
}

func readWasmList(mod api.Module, listPtr uint32) []uint64 {
	mem := mod.Memory()
	dataPtr, ok1 := mem.ReadUint32Le(listPtr)
	length, ok2 := mem.ReadUint32Le(listPtr + 4)
	if !ok1 || !ok2 {
		panicRuntimeError("wasm list read failed")
	}
	out := make([]uint64, length)
	for i := range length {
		v, ok := mem.ReadUint64Le(dataPtr + i*8)
		if !ok {
			panicRuntimeError("wasm list element read failed")
		}
		out[i] = v
	}
	return out
}

func run(wasmBytes []byte) (exitCode int, lastErrMsg string) {
	ctx := context.Background()
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfigCompiler())
	defer func() { _ = rt.Close(ctx) }()

	var (
		hostExited   bool
		hostExitCode int
		activeMod    api.Module
		ioMu         sync.Mutex
		startMono    = time.Now()
	)
	isStdoutTTY := func() bool {
		fi, err := os.Stdout.Stat()
		if err != nil {
			return false
		}
		return fi.Mode()&os.ModeCharDevice != 0
	}()
	progLabel := "runbook"
	if exePath, exeErr := os.Executable(); exeErr == nil {
		progLabel = filepath.Base(exePath)
	}
	var (
		stepOpen        bool
		stepInterrupted bool
		stepIdx         uint32
		stepTotal       uint32
		stepTitle       string
		stepStartLine   uint32
		stepStartTime   time.Time
		stepLastLen     int
		stepPrefix      string
		stepStopCh      chan struct{}
		stepTickWg      sync.WaitGroup
	)
	stopStepTicker := func() {
		if stepStopCh != nil {
			close(stepStopCh)
			stepTickWg.Wait()
			stepStopCh = nil
		}
	}
	finishStepLine := func(status string) {
		stopStepTicker()
		elapsedMs := max(int64(math.Round(float64(time.Since(stepStartTime).Microseconds())/1000.0)), 0)
		ioMu.Lock()
		if stepOpen {
			stepOpen = false
			finalLine := fmt.Sprintf("%s%s (%dms)", stepPrefix, status, elapsedMs)
			if isStdoutTTY {
				if stepInterrupted {
					fmt.Fprintf(os.Stdout, "%s\n", finalLine)
				} else {
					pad := ""
					if len(finalLine) < stepLastLen {
						pad = strings.Repeat(" ", stepLastLen-len(finalLine))
					}
					fmt.Fprintf(os.Stdout, "\r%s%s\n", finalLine, pad)
				}
			} else {
				fmt.Fprintf(os.Stdout, "%s\n", finalLine)
			}
			stepLastLen = 0
			stepInterrupted = false
		}
		ioMu.Unlock()
	}
	formatStepFailure := func(title string, startLine, failLine uint32, stepLineText, failLineText, detail string) string {
		var b strings.Builder
		locLine := failLine
		if locLine == 0 {
			locLine = startLine
		}
		fmt.Fprintf(&b, "FAIL  step %q (%s:%d)\n", title, progLabel, locLine)
		if stepLineText != "" {
			maxLine := max(startLine, locLine)
			width := max(2, len(strconv.Itoa(int(maxLine))))
			fmt.Fprintf(&b, "  %*d | %s\n", width, startLine, stepLineText)
			indent := "    "
			if locLine != startLine && failLineText != "" {
				if locLine-startLine > 1 {
					fmt.Fprintf(&b, "  %*s | %s...\n", width, ".", indent)
				}
				fmt.Fprintf(&b, "  %*d | %s\n", width, locLine, failLineText)
			}
			if detail != "" {
				fmt.Fprintf(&b, "  %*s | %s-> %s\n", width, "", indent, detail)
			}
		} else if detail != "" {
			fmt.Fprintf(&b, "      -> %s\n", detail)
		}
		return strings.TrimRight(b.String(), "\n")
	}

	exitHost := func(code int) {
		hostExited = true
		hostExitCode = code
		if activeMod != nil {
			_ = activeMod.CloseWithExitCode(ctx, uint32(code))
		}
	}
	panicHost := func(msg string) {
		if stepOpen {
			title := stepTitle
			sLine := stepStartLine
			finishStepLine("FAILED")
			full := formatStepFailure(title, sLine, sLine, "", "", msg)
			lastErrMsg = full
			fmt.Fprintln(os.Stderr, full)
			exitHost(1)
			return
		}
		full := "RuntimeError: " + msg
		lastErrMsg = full
		fmt.Fprintln(os.Stderr, full)
		exitHost(1)
	}

	stdinReader := bufio.NewReader(os.Stdin)
	canvas := NewCanvas(800, 600)
	mixer := NewMixer()
	defer mixer.StopAll()

	headlessFrames := 0
	if rawHF := strings.TrimSpace(os.Getenv("EASE_WASM_HEADLESS_FRAMES")); rawHF != "" {
		if n, convErr := strconv.Atoi(rawHF); convErr == nil && n > 0 {
			headlessFrames = n
		}
	}
	var host platformHost
	if headlessFrames > 0 {
		host = newHeadlessPlatformHost(headlessFrames)
	} else {
		host = newNativePlatformHost()
	}
	defer host.Close()

	_, err := rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, ptr, length uint32) {
			s := readWasmString(mod, ptr, length)
			ioMu.Lock()
			if stepOpen {
				fmt.Fprint(os.Stdout, "\n")
				stepInterrupted = true
				stepLastLen = 0
			}
			fmt.Fprintln(os.Stdout, s)
			ioMu.Unlock()
		}).
		Export("log").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, val float64, bufPtr, bufCap uint32) uint32 {
			var s string
			if math.IsNaN(val) || math.IsInf(val, 0) {
				s = fmt.Sprintf("%v", val)
			} else if val == 0 {
				s = "0"
			} else if val == math.Trunc(val) {
				s = strconv.FormatFloat(val, 'f', 0, 64)
			} else {
				s = strconv.FormatFloat(val, 'f', -1, 64)
			}
			b := []byte(s)
			if uint32(len(b)) > bufCap {
				b = b[:bufCap]
			}
			if mem := mod.Memory(); mem != nil {
				_ = mem.Write(bufPtr, b)
			}
			return uint32(len(b))
		}).
		Export("f64_to_text").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, ptr, length uint32) {
			panicHost(readWasmString(mod, ptr, length))
		}).
		Export("panic").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, w, h float64, titlePtr, titleLen uint32, fps float64) {
			host.OpenScreen(int(math.Round(w)), int(math.Round(h)), readWasmString(mod, titlePtr, titleLen), fps, canvas)
		}).
		Export("open_screen").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, ptr, length uint32) {
			mem := mod.Memory()
			if mem == nil {
				return
			}
			buf, ok := mem.Read(ptr, length)
			if !ok {
				return
			}
			_ = canvas.PresentScene(buf, func(p, l uint32) string {
				return readWasmString(mod, p, l)
			})
			host.PresentIfDirty(canvas)
		}).
		Export("present_scene").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, bgPtr, bgLen uint32) {
			canvas.Clear(resolveColor(readWasmString(mod, bgPtr, bgLen)))
		}).
		Export("clear_screen").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, ptr, length uint32) {
			mem := mod.Memory()
			if mem == nil {
				return
			}
			buf, ok := mem.Read(ptr, length)
			if !ok {
				return
			}
			_ = canvas.DrawShape(buf, func(p, l uint32) string {
				return readWasmString(mod, p, l)
			})
		}).
		Export("draw_shape").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, outPtr uint32) uint32 {
			host.PresentIfDirty(canvas)
			host.PumpEvents()
			mem := mod.Memory()
			if mem == nil {
				return 0
			}
			ev, ok := host.PollEvent()
			if !ok {
				_ = mem.WriteByte(outPtr, 0)
				return 0
			}
			_ = mem.WriteByte(outPtr, ev.kind)
			mem.WriteUint64Le(outPtr+8, math.Float64bits(ev.x))
			mem.WriteUint64Le(outPtr+16, math.Float64bits(ev.y))
			if ev.key != "" {
				kPtr, kLen := allocBytes(ctx, mod, []byte(ev.key))
				mem.WriteUint32Le(outPtr+24, kPtr)
				mem.WriteUint32Le(outPtr+28, kLen)
			} else {
				mem.WriteUint32Le(outPtr+24, 0)
				mem.WriteUint32Le(outPtr+28, 0)
			}
			return 1
		}).
		Export("poll_event").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, outPtr, maxKeys uint32) uint32 {
			mem := mod.Memory()
			if mem == nil {
				return 0
			}
			keys := host.PollKeys(int(maxKeys))
			for i, k := range keys {
				kPtr, kLen := allocBytes(ctx, mod, []byte(k))
				base := outPtr + uint32(i)*8
				mem.WriteUint32Le(base, kPtr)
				mem.WriteUint32Le(base+4, kLen)
			}
			return uint32(len(keys))
		}).
		Export("poll_keys").
		NewFunctionBuilder().
		WithFunc(func(low, high int64) int64 {
			if high < low {
				low, high = high, low
			}
			if low == high {
				return low
			}
			span := uint64(high-low) + 1
			if span == 0 {
				return int64(rand.Uint64())
			}
			return low + int64(rand.Uint64N(span))
		}).
		Export("random_int").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, notesListPtr uint32, bpm float64, wavePtr, waveLen uint32, volume float64, isForever uint32) {
			if notesListPtr == 0 {
				return
			}
			elems := readWasmList(mod, notesListPtr)
			notes := make([]string, len(elems))
			for i, el := range elems {
				notes[i] = readWasmPackedText(mod, el)
			}
			wave := readWasmString(mod, wavePtr, waveLen)
			mixer.PlayMelody(notes, bpm, wave, volume, isForever != 0)
			host.PlayAudio(mixer)
		}).
		Export("play_melody").
		NewFunctionBuilder().
		WithFunc(func() {
			mixer.StopMelody()
		}).
		Export("stop_melody").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, promptPtr, promptLen uint32) uint64 {
			promptText := readWasmString(mod, promptPtr, promptLen)
			if promptText != "" {
				if !strings.HasSuffix(promptText, " ") {
					promptText += " "
				}
				_, _ = os.Stdout.WriteString(promptText)
			}
			inputLine, err := stdinReader.ReadString('\n')
			if err != nil && err != io.EOF {
				panicHost("Failed to read input: " + err.Error())
				return 0
			}
			if err == io.EOF && inputLine == "" {
				panicHost("Unexpected end of input (EOF) in 'ask'")
				return 0
			}
			if !utf8.ValidString(inputLine) {
				panicHost("Input from stdin contains invalid UTF-8 bytes")
				return 0
			}
			res := norm.NFC.String(strings.TrimRight(inputLine, "\r\n"))
			return allocPackedText(ctx, mod, res)
		}).
		Export("ask").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, pathPtr, pathLen, mode, outStatusPtr uint32) uint64 {
			mem := mod.Memory()
			setErr := func(status uint32, msg string) uint64 {
				mem.WriteUint32Le(outStatusPtr, status)
				mem.WriteUint64Le(outStatusPtr+8, allocPackedText(ctx, mod, msg))
				return 0
			}
			pathStr := readWasmString(mod, pathPtr, pathLen)
			if strings.TrimSpace(pathStr) == "" {
				return setErr(2, "load requires a non-empty file path")
			}
			f, err := os.Open(pathStr)
			if err != nil {
				return setErr(1, fmt.Sprintf("Failed to read file %q: %v", pathStr, err))
			}
			defer func() { _ = f.Close() }()
			if info, sErr := f.Stat(); sErr == nil {
				if info.IsDir() {
					return setErr(1, fmt.Sprintf("Cannot load %q: path is a directory", pathStr))
				}
				if info.Size() > maxFileSize {
					return setErr(2, fmt.Sprintf("File %q exceeds %d MB limit", pathStr, maxFileSize/(1024*1024)))
				}
			}
			raw, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
			if err != nil {
				return setErr(1, fmt.Sprintf("Failed to read file %q: %v", pathStr, err))
			}
			if len(raw) > maxFileSize {
				return setErr(2, fmt.Sprintf("File %q exceeds %d MB limit", pathStr, maxFileSize/(1024*1024)))
			}
			if mode == 1 {
				elems := make([]uint64, len(raw))
				for i, b := range raw {
					elems[i] = math.Float64bits(float64(b))
				}
				listPtr := buildWasmList(ctx, mod, elems)
				mem.WriteUint32Le(outStatusPtr, 0)
				return uint64(listPtr)
			}
			if !utf8.Valid(raw) {
				return setErr(2, fmt.Sprintf("File %q contains invalid UTF-8 bytes", pathStr))
			}
			text := norm.NFC.String(strings.TrimPrefix(string(raw), "\uFEFF"))
			mem.WriteUint32Le(outStatusPtr, 0)
			return allocPackedText(ctx, mod, text)
		}).
		Export("load_file").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, pathPtr, pathLen uint32, payload uint64, mode uint32) {
			pathStr := readWasmString(mod, pathPtr, pathLen)
			if strings.TrimSpace(pathStr) == "" {
				panicRuntimeError("save requires a non-empty text file path as first argument")
			}
			if mode == 1 {
				elems := readWasmList(mod, uint32(payload))
				buf := make([]byte, len(elems))
				for i, el := range elems {
					n := math.Float64frombits(el)
					if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || n < 0 || n > 255 {
						panicRuntimeError(fmt.Sprintf("save ... as bytes element %d must be an integer byte in 0..255", i+1))
					}
					buf[i] = byte(n)
				}
				if err := os.WriteFile(pathStr, buf, 0o644); err != nil {
					panicRuntimeError(fmt.Sprintf("Failed to save file %q: %v", pathStr, err))
				}
				return
			}
			str := readWasmPackedText(mod, payload)
			if !utf8.ValidString(str) {
				panicRuntimeError("Text passed to save contains invalid UTF-8 bytes")
			}
			if err := os.WriteFile(pathStr, []byte(str), 0o644); err != nil {
				panicRuntimeError(fmt.Sprintf("Failed to save file %q: %v", pathStr, err))
			}
		}).
		Export("save_file").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module) uint32 {
			rawArgs := os.Args[1:]
			elems := make([]uint64, len(rawArgs))
			for i, a := range rawArgs {
				if !utf8.ValidString(a) {
					panicRuntimeError("Command-line argument is not valid UTF-8")
				}
				elems[i] = allocPackedText(ctx, mod, norm.NFC.String(a))
			}
			return buildWasmList(ctx, mod, elems)
		}).
		Export("sys_args").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module) uint32 {
			envMap := make(map[string]string)
			for _, entry := range os.Environ() {
				k, val, ok := strings.Cut(entry, "=")
				if !ok || k == "" || !utf8.ValidString(k) || !utf8.ValidString(val) {
					continue
				}
				envMap[norm.NFC.String(k)] = norm.NFC.String(val)
			}
			sortedKeys := make([]string, 0, len(envMap))
			for k := range envMap {
				sortedKeys = append(sortedKeys, k)
			}
			sort.Strings(sortedKeys)
			keys := make([]uint64, len(sortedKeys))
			vals := make([]uint64, len(sortedKeys))
			for i, k := range sortedKeys {
				keys[i] = allocPackedText(ctx, mod, k)
				vals[i] = allocPackedText(ctx, mod, envMap[k])
			}
			return buildWasmMap(ctx, mod, keys, vals)
		}).
		Export("sys_env").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, cmdRecPtr, outRepPtr uint32) {
			mem := mod.Memory()
			readU64 := func(off uint32) uint64 {
				v, ok := mem.ReadUint64Le(cmdRecPtr + off)
				if !ok {
					panicRuntimeError("system:run command read failed")
				}
				return v
			}
			readU32 := func(off uint32) uint32 {
				v, ok := mem.ReadUint32Le(cmdRecPtr + off)
				if !ok {
					panicRuntimeError("system:run command read failed")
				}
				return v
			}
			program := readWasmPackedText(mod, readU64(0))
			if strings.TrimSpace(program) == "" {
				panicRuntimeError("system:run requires a non-empty command.program")
			}
			argPtrs := readWasmList(mod, readU32(8))
			cmdArgs := make([]string, len(argPtrs))
			for i, ap := range argPtrs {
				cmdArgs[i] = readWasmPackedText(mod, ap)
			}
			dir := readWasmPackedText(mod, readU64(16))
			stdinText := readWasmPackedText(mod, readU64(24))
			if !utf8.ValidString(stdinText) {
				panicRuntimeError("system:run command.stdin is not valid UTF-8")
			}
			envMapPtr := readU32(32)
			var mergedEnv []string
			if envMapPtr != 0 {
				kListPtr, ok1 := mem.ReadUint32Le(envMapPtr)
				vListPtr, ok2 := mem.ReadUint32Le(envMapPtr + 4)
				if !ok1 || !ok2 {
					panicRuntimeError("system:run command.env read failed")
				}
				kElems := readWasmList(mod, kListPtr)
				vElems := readWasmList(mod, vListPtr)
				if len(kElems) > 0 {
					baseEnv := os.Environ()
					mergedEnv = make([]string, len(baseEnv))
					copy(mergedEnv, baseEnv)
					for i := range kElems {
						kStr := readWasmPackedText(mod, kElems[i])
						vStr := readWasmPackedText(mod, vElems[i])
						if kStr == "" || strings.ContainsRune(kStr, '=') || strings.ContainsRune(kStr, 0) {
							panicRuntimeError(fmt.Sprintf("Invalid environment variable name %q in command.env", kStr))
						}
						if strings.ContainsRune(vStr, 0) {
							panicRuntimeError(fmt.Sprintf("Environment variable %q value contains NUL byte", kStr))
						}
						entry := kStr + "=" + vStr
						replaced := false
						for j, existing := range mergedEnv {
							exKey, _, hasEq := strings.Cut(existing, "=")
							if !hasEq {
								continue
							}
							match := exKey == kStr
							if runtime.GOOS == "windows" {
								match = strings.EqualFold(exKey, kStr)
							}
							if match {
								mergedEnv[j] = entry
								replaced = true
								break
							}
						}
						if !replaced {
							mergedEnv = append(mergedEnv, entry)
						}
					}
				}
			}
			timeoutSec := math.Float64frombits(readU64(40))
			if math.IsNaN(timeoutSec) || math.IsInf(timeoutSec, 0) || timeoutSec <= 0 {
				panicRuntimeError("system:run requires command.timeout > 0")
			}
			maxMB := math.Float64frombits(readU64(48))
			if math.IsNaN(maxMB) || math.IsInf(maxMB, 0) || maxMB <= 0 || maxMB > 512 {
				panicRuntimeError("system:run requires command.max_mb in (0..512]")
			}
			maxBytes := max(int(math.Round(maxMB*1024*1024)), 64)
			stdoutBuf := newRollingBuffer(maxBytes)
			stderrBuf := newRollingBuffer(maxBytes)

			timeoutDur := time.Duration(timeoutSec * float64(time.Second))
			if timeoutDur <= 0 {
				timeoutDur = time.Millisecond
			}
			runCtx, cancel := context.WithTimeout(ctx, timeoutDur)
			defer cancel()

			execCmd := exec.CommandContext(runCtx, program, cmdArgs...)
			if dir != "" {
				execCmd.Dir = dir
			}
			if len(mergedEnv) > 0 {
				execCmd.Env = mergedEnv
			}
			execCmd.Stdin = strings.NewReader(stdinText)
			execCmd.Stdout = stdoutBuf
			execCmd.Stderr = stderrBuf

			err := execCmd.Run()
			code := 0
			if err != nil {
				if runCtx.Err() == context.DeadlineExceeded {
					panicRuntimeError(fmt.Sprintf("system:run timed out after %gs running %q", timeoutSec, program))
				}
				var exitErr *exec.ExitError
				if errors.As(err, &exitErr) && exitErr.ExitCode() >= 0 {
					code = exitErr.ExitCode()
				} else {
					panicRuntimeError(fmt.Sprintf("system:run failed to execute %q: %v", program, err))
				}
			}
			outBytes := stdoutBuf.Bytes()
			if !utf8.Valid(outBytes) {
				panicRuntimeError(fmt.Sprintf("system:run stdout from %q is not valid UTF-8", program))
			}
			errBytes := stderrBuf.Bytes()
			if !utf8.Valid(errBytes) {
				panicRuntimeError(fmt.Sprintf("system:run stderr from %q is not valid UTF-8", program))
			}
			mem.WriteUint64Le(outRepPtr, math.Float64bits(float64(code)))
			mem.WriteUint64Le(outRepPtr+8, allocPackedText(ctx, mod, norm.NFC.String(string(outBytes))))
			mem.WriteUint64Le(outRepPtr+16, allocPackedText(ctx, mod, norm.NFC.String(string(errBytes))))
		}).
		Export("sys_run").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, pathPtr, pathLen uint32) {
			pathStr := readWasmString(mod, pathPtr, pathLen)
			trimmed := strings.TrimSpace(pathStr)
			if trimmed == "" {
				panicRuntimeError("system:remove requires a non-empty path")
			}
			cleaned := filepath.Clean(pathStr)
			if pathStr == "." || pathStr == ".." || cleaned == "." || cleaned == ".." {
				panicRuntimeError(fmt.Sprintf("system:remove refuses unsafe relative path %q", pathStr))
			}
			if pathStr == "/" || pathStr == "\\" || (len(trimmed) == 2 && trimmed[1] == ':') {
				panicRuntimeError(fmt.Sprintf("system:remove refuses root path %q", pathStr))
			}
			abs, err := filepath.Abs(pathStr)
			if err == nil {
				if filepath.Dir(abs) == abs {
					panicRuntimeError(fmt.Sprintf("system:remove refuses root path %q", pathStr))
				}
				if wd, wdErr := os.Getwd(); wdErr == nil && strings.EqualFold(abs, filepath.Clean(wd)) {
					panicRuntimeError(fmt.Sprintf("system:remove refuses current working directory %q", pathStr))
				}
			}
			if err := os.RemoveAll(pathStr); err != nil {
				panicRuntimeError(fmt.Sprintf("system:remove failed for %q: %v", pathStr, err))
			}
		}).
		Export("sys_remove").
		NewFunctionBuilder().
		WithFunc(func(code float64) {
			if math.IsNaN(code) || math.IsInf(code, 0) || math.Trunc(code) != code || code < 0 || code > 255 {
				panicHost("'system:exit' code must be an integer in 0..255")
				return
			}
			exitHost(int(code))
		}).
		Export("sys_exit_code").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, ptr, length uint32) {
			msg := readWasmString(mod, ptr, length)
			if strings.TrimSpace(msg) == "" {
				panicHost("Exit message cannot be empty; pass a message or 'system:exit system.ok'")
				return
			}
			lastErrMsg = msg
			fmt.Fprintln(os.Stderr, msg)
			exitHost(1)
		}).
		Export("sys_exit_msg").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module) uint64 {
			return allocPackedText(ctx, mod, time.Now().UTC().Format(time.RFC3339))
		}).
		Export("sys_now").
		NewFunctionBuilder().
		WithFunc(func() float64 {
			return float64(time.Since(startMono).Microseconds()) / 1000.0
		}).
		Export("sys_clock").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, idx, total, titlePtr, titleLen, startLine uint32) {
			title := readWasmString(mod, titlePtr, titleLen)
			stepIdx = idx
			stepTotal = total
			stepTitle = title
			stepStartLine = startLine
			stepStartTime = time.Now()
			stepPrefix = fmt.Sprintf("==> [%d/%d] %s ... ", stepIdx, stepTotal, stepTitle)
			ioMu.Lock()
			stepOpen = true
			stepInterrupted = false
			stepLastLen = 0
			if isStdoutTTY {
				fmt.Fprint(os.Stdout, stepPrefix)
				stepLastLen = len(stepPrefix)
			}
			ioMu.Unlock()
			if isStdoutTTY {
				stepStopCh = make(chan struct{})
				stopCh := stepStopCh
				stepTickWg.Go(func() {
					ticker := time.NewTicker(100 * time.Millisecond)
					defer ticker.Stop()
					for {
						select {
						case <-stopCh:
							return
						case <-ticker.C:
							ioMu.Lock()
							if stepOpen {
								ms := max(int64(math.Round(float64(time.Since(stepStartTime).Microseconds())/1000.0)), 0)
								line := fmt.Sprintf("%s(%dms)", stepPrefix, ms)
								if stepInterrupted {
									fmt.Fprint(os.Stdout, line)
									stepInterrupted = false
									stepLastLen = len(line)
								} else {
									pad := ""
									if len(line) < stepLastLen {
										pad = strings.Repeat(" ", stepLastLen-len(line))
									}
									fmt.Fprintf(os.Stdout, "\r%s%s", line, pad)
									stepLastLen = len(line)
								}
							}
							ioMu.Unlock()
						}
					}
				})
			}
		}).
		Export("step_begin").
		NewFunctionBuilder().
		WithFunc(func() {
			finishStepLine("ok")
		}).
		Export("step_end").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, failLine, detailPtr, detailLen, stepLinePtr, stepLineLen, failLinePtr, failLineLen uint32) {
			detail := readWasmString(mod, detailPtr, detailLen)
			stepLineText := readWasmString(mod, stepLinePtr, stepLineLen)
			failLineText := readWasmString(mod, failLinePtr, failLineLen)
			title := stepTitle
			sLine := stepStartLine
			finishStepLine("FAILED")
			full := formatStepFailure(title, sLine, failLine, stepLineText, failLineText, detail)
			lastErrMsg = full
			fmt.Fprintln(os.Stderr, full)
			exitHost(1)
		}).
		Export("step_fail").
		Instantiate(ctx)
	if err != nil {
		lastErrMsg = fmt.Sprintf("Failed to instantiate env host module: %v", err)
		fmt.Fprintln(os.Stderr, lastErrMsg)
		return 1, lastErrMsg
	}

	mod, err := rt.Instantiate(ctx, wasmBytes)
	if err != nil {
		if hostExited {
			return hostExitCode, lastErrMsg
		}
		lastErrMsg = fmt.Sprintf("Failed to instantiate embedded wasm module: %v", err)
		fmt.Fprintln(os.Stderr, lastErrMsg)
		return 1, lastErrMsg
	}
	activeMod = mod

	initFn := mod.ExportedFunction("ease_init")
	if initFn == nil {
		lastErrMsg = "Embedded wasm module missing 'ease_init' export"
		fmt.Fprintln(os.Stderr, lastErrMsg)
		return 1, lastErrMsg
	}
	res, err := initFn.Call(ctx)
	if err != nil {
		if hostExited {
			return hostExitCode, lastErrMsg
		}
		lastErrMsg = fmt.Sprintf("Execution failed: %v", err)
		fmt.Fprintln(os.Stderr, lastErrMsg)
		return 1, lastErrMsg
	}
	if hostExited {
		return hostExitCode, lastErrMsg
	}
	if len(res) > 0 && res[0] != 0 {
		stepFn := mod.ExportedFunction("ease_step")
		for stepFn != nil {
			frameStart := time.Now()
			host.PumpEvents()
			sRes, sErr := stepFn.Call(ctx)
			if sErr != nil {
				if hostExited {
					return hostExitCode, lastErrMsg
				}
				lastErrMsg = fmt.Sprintf("Execution failed: %v", sErr)
				fmt.Fprintln(os.Stderr, lastErrMsg)
				return 1, lastErrMsg
			}
			if hostExited {
				return hostExitCode, lastErrMsg
			}
			host.PresentIfDirty(canvas)
			if len(sRes) == 0 || sRes[0] == 0 {
				break
			}
			if headlessFrames == 0 {
				if fps := host.TargetFps(); fps > 0 {
					frameDur := time.Duration(float64(time.Second) / fps)
					if elapsed := time.Since(frameStart); elapsed < frameDur {
						time.Sleep(frameDur - elapsed)
					}
				}
			}
		}
	} else if !hostExited && !host.IsOpen() && mixer.HasOnceVoices() {
		if hh, ok := host.(*headlessPlatformHost); ok {
			for mixer.HasOnceVoices() {
				hh.drainAudioBlock()
			}
		} else if headlessFrames > 0 {
			var drainBuf [4096]int16
			for mixer.HasOnceVoices() {
				mixer.RenderBlock(drainBuf[:])
			}
		} else {
			mixer.WaitOnceVoices(30 * time.Second)
		}
	}
	if hh, ok := host.(*headlessPlatformHost); ok && os.Getenv("EASE_WASM_AUDIO_PEAK") == "1" {
		hh.drainAudioBlock()
		fmt.Fprintf(os.Stderr, "EASE_AUDIO_PEAK=%d\n", hh.peakAbs)
	}
	return 0, ""
}

func main() {
	hostHasStderr = initPlatformConsole()

	exePath, err := os.Executable()
	if err != nil {
		msg := fmt.Sprintf("Failed to locate executable: %v", err)
		fmt.Fprintln(os.Stderr, msg)
		maybeShowErrorDialog(hostHasStderr, 2, msg, os.Getenv, showPlatformErrorDialog)
		os.Exit(2)
	}
	wasmBytes, ok := extractEmbeddedWasm(exePath)
	if !ok {
		msg := "No embedded Ease Wasm payload found (missing EASE_WASM_V1 trailer)"
		fmt.Fprintln(os.Stderr, msg)
		maybeShowErrorDialog(hostHasStderr, 2, msg, os.Getenv, showPlatformErrorDialog)
		os.Exit(2)
	}
	exitCode, errMsg := run(wasmBytes)
	maybeShowErrorDialog(hostHasStderr, exitCode, errMsg, os.Getenv, showPlatformErrorDialog)
	os.Exit(exitCode)
}
