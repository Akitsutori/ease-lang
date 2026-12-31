package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

const (
	wasmExeMagic       = "EASE_WASM_V1"
	maxFileSize        = 50 * 1024 * 1024
	maxWasmMemoryPages = 32768 // 2 GiB linear memory limit
)

type screenEvent struct {
	kind uint8
	x, y float64
	key  string
}

type platformHost interface {
	OpenScreen(width, height int, title string, targetFps float64, cursorLocked bool, canvas *Canvas)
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

func (h *headlessPlatformHost) OpenScreen(width, height int, title string, targetFps float64, _ bool, canvas *Canvas) {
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
	res, err := allocFn.Call(ctx, 16)
	if err != nil || len(res) == 0 {
		panicRuntimeError("wasm map allocation failed")
	}
	mapPtr := uint32(res[0])
	mem := mod.Memory()
	mem.WriteUint32Le(mapPtr, kList)
	mem.WriteUint32Le(mapPtr+4, vList)
	mem.WriteUint32Le(mapPtr+8, 0)  // htPtr (lazily built on insert)
	mem.WriteUint32Le(mapPtr+12, 0) // htCap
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

type hostState struct {
	ctx            context.Context
	activeMod      api.Module
	hostExited     bool
	hostExitCode   int
	lastErrMsg     string
	canvas         *Canvas
	mixer          *Mixer
	host           platformHost
	headlessFrames int
	policy         hostCapPolicy
	stdinReader    *bufio.Reader
	startMono      time.Time
	ioMu           sync.Mutex
	isStdoutTTY    bool
	progLabel      string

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

	rt          wazero.Runtime
	compiledMod wazero.CompiledModule
	parWorkers  []api.Module
}

func newHostState(ctx context.Context, canvas *Canvas, mixer *Mixer, host platformHost, headlessFrames int) *hostState {
	isTTY := false
	if fi, err := os.Stdout.Stat(); err == nil {
		isTTY = fi.Mode()&os.ModeCharDevice != 0
	}
	progLabel := "runbook"
	if exePath, err := os.Executable(); err == nil {
		progLabel = filepath.Base(exePath)
	}
	policy, _ := loadHostCapPolicyFromEnv(os.Getenv)
	return &hostState{
		ctx:            ctx,
		canvas:         canvas,
		mixer:          mixer,
		host:           host,
		headlessFrames: headlessFrames,
		policy:         policy,
		stdinReader:    bufio.NewReader(os.Stdin),
		startMono:      time.Now(),
		isStdoutTTY:    isTTY,
		progLabel:      progLabel,
	}
}

func (s *hostState) registerEnvModule(rt wazero.Runtime) error {
	_, err := rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(s.hostLog).Export("log").
		NewFunctionBuilder().WithFunc(s.hostF64ToText).Export("f64_to_text").
		NewFunctionBuilder().WithFunc(s.hostPanic).Export("panic").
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
		NewFunctionBuilder().WithFunc(s.hostRandomInt).Export("random_int").
		NewFunctionBuilder().WithFunc(s.hostPlayMelody).Export("play_melody").
		NewFunctionBuilder().WithFunc(s.hostStopMelody).Export("stop_melody").
		NewFunctionBuilder().WithFunc(s.hostAsk).Export("ask").
		NewFunctionBuilder().WithFunc(s.hostLoadFile).Export("load_file").
		NewFunctionBuilder().WithFunc(s.hostSaveFile).Export("save_file").
		NewFunctionBuilder().WithFunc(s.hostSysArgs).Export("sys_args").
		NewFunctionBuilder().WithFunc(s.hostSysEnv).Export("sys_env").
		NewFunctionBuilder().WithFunc(s.hostSysRun).Export("sys_run").
		NewFunctionBuilder().WithFunc(s.hostSysRemove).Export("sys_remove").
		NewFunctionBuilder().WithFunc(s.hostSysStat).Export("sys_stat").
		NewFunctionBuilder().WithFunc(s.hostSysList).Export("sys_list").
		NewFunctionBuilder().WithFunc(s.hostSysMkdir).Export("sys_mkdir").
		NewFunctionBuilder().WithFunc(s.hostSysMove).Export("sys_move").
		NewFunctionBuilder().WithFunc(s.hostSysCopy).Export("sys_copy").
		NewFunctionBuilder().WithFunc(s.hostSysAppend).Export("sys_append").
		NewFunctionBuilder().WithFunc(s.hostSysCwd).Export("sys_cwd").
		NewFunctionBuilder().WithFunc(s.hostSysSleep).Export("sys_sleep").
		NewFunctionBuilder().WithFunc(s.hostSysExitCode).Export("sys_exit_code").
		NewFunctionBuilder().WithFunc(s.hostSysExitMsg).Export("sys_exit_msg").
		NewFunctionBuilder().WithFunc(s.hostSysNow).Export("sys_now").
		NewFunctionBuilder().WithFunc(s.hostSysClock).Export("sys_clock").
		NewFunctionBuilder().WithFunc(s.hostStepBegin).Export("step_begin").
		NewFunctionBuilder().WithFunc(s.hostStepEnd).Export("step_end").
		NewFunctionBuilder().WithFunc(s.hostStepFail).Export("step_fail").
		NewFunctionBuilder().WithFunc(s.hostGridProjDispatch).Export("grid_proj_dispatch").
		Instantiate(s.ctx)
	return err
}

func (s *hostState) ensureParWorkers(count int) []api.Module {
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

func (s *hostState) hostGridProjDispatch(ctx context.Context, mod api.Module, kernelIdx, outData, w, h, srcData, argsBuf, _ uint32) {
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
	type sliceCopy struct {
		wMem     api.Memory
		sliceOff uint32
		sliceLen uint32
	}
	var wg sync.WaitGroup
	nW := len(workers)
	rowsPer := int(h) / nW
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

func run(wasmBytes []byte) (exitCode int, lastErrMsg string) {
	ctx := context.Background()
	rtCfg := wazero.NewRuntimeConfigCompiler().WithMemoryLimitPages(maxWasmMemoryPages)
	rt := wazero.NewRuntimeWithConfig(ctx, rtCfg)
	defer func() { _ = rt.Close(ctx) }()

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

	s := newHostState(ctx, canvas, mixer, host, headlessFrames)
	defer s.stopStepTicker()

	s.rt = rt
	if err := s.registerEnvModule(rt); err != nil {
		msg := fmt.Sprintf("Failed to instantiate env host module: %v", err)
		fmt.Fprintln(os.Stderr, msg)
		return 1, msg
	}

	compiled, err := rt.CompileModule(ctx, wasmBytes)
	if err != nil {
		msg := fmt.Sprintf("Failed to compile embedded wasm module: %v", err)
		fmt.Fprintln(os.Stderr, msg)
		return 1, msg
	}
	s.compiledMod = compiled
	mod, err := rt.InstantiateModule(ctx, compiled, wazero.NewModuleConfig())
	if err != nil {
		if s.hostExited {
			return s.hostExitCode, s.lastErrMsg
		}
		msg := fmt.Sprintf("Failed to instantiate embedded wasm module: %v", err)
		fmt.Fprintln(os.Stderr, msg)
		return 1, msg
	}
	s.activeMod = mod

	initFn := mod.ExportedFunction("ease_init")
	if initFn == nil {
		msg := "Embedded wasm module missing 'ease_init' export"
		fmt.Fprintln(os.Stderr, msg)
		return 1, msg
	}
	res, err := initFn.Call(ctx)
	if err != nil {
		if s.hostExited {
			return s.hostExitCode, s.lastErrMsg
		}
		msg := fmt.Sprintf("Execution failed: %v", err)
		fmt.Fprintln(os.Stderr, msg)
		return 1, msg
	}
	if s.hostExited {
		return s.hostExitCode, s.lastErrMsg
	}
	if len(res) > 0 && res[0] != 0 {
		if code, msg, done := s.runStepLoop(mod); done {
			return code, msg
		}
	} else {
		s.drainAudio()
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
