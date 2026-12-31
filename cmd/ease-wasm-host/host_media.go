package main

import (
	"context"
	"ease-lang/internal/desktop"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"runtime"
	"strconv"
	"time"

	"github.com/tetratelabs/wazero/api"
)

func (s *hostState) hostLog(_ context.Context, mod api.Module, ptr, length uint32) {
	str := readWasmString(mod, ptr, length)
	s.ioMu.Lock()
	if s.stepOpen {
		fmt.Fprint(os.Stdout, "\n")
		s.stepInterrupted = true
		s.stepLastLen = 0
	}
	fmt.Fprintln(os.Stdout, str)
	s.ioMu.Unlock()
}

func (s *hostState) hostF64ToText(_ context.Context, mod api.Module, val float64, bufPtr, bufCap uint32) uint32 {
	var str string
	if math.IsNaN(val) || math.IsInf(val, 0) {
		str = fmt.Sprintf("%v", val)
	} else if val == 0 {
		str = "0"
	} else if val == math.Trunc(val) {
		str = strconv.FormatFloat(val, 'f', 0, 64)
	} else {
		str = strconv.FormatFloat(val, 'f', -1, 64)
	}
	b := []byte(str)
	if uint32(len(b)) > bufCap {
		b = b[:bufCap]
	}
	if mem := mod.Memory(); mem != nil {
		_ = mem.Write(bufPtr, b)
	}
	return uint32(len(b))
}

func (s *hostState) hostPanic(_ context.Context, mod api.Module, ptr, length uint32) {
	s.panicHost(readWasmString(mod, ptr, length))
}

func (s *hostState) hostOpenScreen(_ context.Context, mod api.Module, w, h float64, titlePtr, titleLen uint32, fps float64, cursorLocked uint32) {
	if err := s.policy.checkMedia("screen:open"); err != nil {
		s.panicHost(err.Error())
		return
	}
	s.host.OpenScreen(int(math.Round(w)), int(math.Round(h)), readWasmString(mod, titlePtr, titleLen), fps, cursorLocked != 0, s.canvas)
}

type gpuScreenHost interface {
	GPUClear(col rgba) bool
	GPUBlitGrid(raw []byte, w, h int) bool
	GPUDrawShape(buf []byte, readStr func(ptr, length uint32) string) bool
}

func (s *hostState) hostClearScreen(_ context.Context, mod api.Module, bgPtr, bgLen uint32) {
	col := resolveColor(readWasmString(mod, bgPtr, bgLen))
	if gpu, ok := s.host.(gpuScreenHost); ok && gpu.GPUClear(col) {
		return
	}
	s.canvas.Clear(col)
}

func (s *hostState) hostDrawShape(_ context.Context, mod api.Module, ptr, length uint32) {
	mem := mod.Memory()
	if mem == nil {
		return
	}
	buf, ok := mem.Read(ptr, length)
	if !ok {
		return
	}
	readStr := func(p, l uint32) string { return readWasmString(mod, p, l) }
	if gpu, ok := s.host.(gpuScreenHost); ok && gpu.GPUDrawShape(buf, readStr) {
		return
	}
	_ = s.canvas.DrawShape(buf, readStr)
}

func (s *hostState) hostBlitGrid(_ context.Context, mod api.Module, dataPtr, width, height uint32) {
	mem := mod.Memory()
	if mem == nil || width == 0 || height == 0 {
		return
	}
	w, h := int(width), int(height)
	if w > maxCanvasPixels/h {
		return
	}
	byteLen := uint32(w * h * 8)
	raw, ok := mem.Read(dataPtr, byteLen)
	if !ok {
		return
	}
	if gpu, ok := s.host.(gpuScreenHost); ok && gpu.GPUBlitGrid(raw, w, h) {
		return
	}
	s.canvas.BlitGrid(raw, w, h)
}

type gpuTextureHost interface {
	GPUUploadTexture(raw []byte, w, h int) uint32
}

type gpuTextureRGBAHost interface {
	GPUUploadTextureRGBA(rgbaBytes []byte, w, h int) uint32
}

func (s *hostState) hostUploadTexture(_ context.Context, mod api.Module, dataPtr, width, height uint32) uint32 {
	mem := mod.Memory()
	if mem == nil || width == 0 || height == 0 {
		return 0
	}
	w, h := int(width), int(height)
	if w > maxCanvasPixels/h {
		return 0
	}
	raw, ok := mem.Read(dataPtr, uint32(w*h*8))
	if !ok {
		return 0
	}
	if gpu, ok := s.host.(gpuTextureHost); ok {
		return gpu.GPUUploadTexture(raw, w, h)
	}
	return s.canvas.UploadGridTexture(raw, w, h)
}

func (s *hostState) hostUploadRGBA(_ context.Context, mod api.Module, dataPtr, width, height uint32) uint32 {
	mem := mod.Memory()
	if mem == nil || width == 0 || height == 0 {
		return 0
	}
	w, h := int(width), int(height)
	if w > maxCanvasPixels/h {
		return 0
	}
	raw, ok := mem.Read(dataPtr, uint32(w*h*4))
	if !ok {
		return 0
	}
	rgba := make([]byte, w*h*4)
	copy(rgba, raw)
	if gpu, ok := s.host.(gpuTextureRGBAHost); ok {
		if id := gpu.GPUUploadTextureRGBA(rgba, w, h); id > 0 {
			return id
		}
	}
	return s.canvas.UploadTextureRGBA(rgba, w, h)
}

func (s *hostState) hostExportGlb(_ context.Context, _ api.Module, _, _ uint32, _ uint64) uint32 {
	return 0
}

func (s *hostState) hostExportPng(_ context.Context, _ api.Module, _ uint32, _, _ uint64) uint32 {
	return 0
}

func (s *hostState) hostUploadImageBytes(_ context.Context, mod api.Module, dataPtr, count uint32) uint32 {
	mem := mod.Memory()
	if mem == nil || count == 0 {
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
	w, h, rgbaBytes, err := desktop.DecodeImageBytesRGBA(raw)
	if err != nil {
		return 0
	}
	if gpu, ok := s.host.(gpuTextureRGBAHost); ok {
		if id := gpu.GPUUploadTextureRGBA(rgbaBytes, w, h); id > 0 {
			return id
		}
	}
	return s.canvas.UploadTextureRGBA(rgbaBytes, w, h)
}

type gpuWorldHost interface {
	GPURenderWorld(buf []byte, readStr func(ptr, length uint32) string) bool
}

func (s *hostState) hostRenderWorld(_ context.Context, mod api.Module, ptr, length uint32) {
	mem := mod.Memory()
	if mem == nil || length < 104 {
		return
	}
	buf, ok := mem.Read(ptr, length)
	if !ok {
		return
	}
	readStr := func(p, l uint32) string { return readWasmString(mod, p, l) }
	if gpu, ok := s.host.(gpuWorldHost); ok && gpu.GPURenderWorld(buf, readStr) {
		return
	}
	// Graceful CPU fallback: no-op without panicking.
}

type mouseStateHost interface {
	MouseState() (x, y float64, down bool)
}

func (s *hostState) hostPollEvent(ctx context.Context, mod api.Module, outPtr uint32) uint32 {
	s.host.PresentIfDirty(s.canvas)
	s.host.PumpEvents()
	mem := mod.Memory()
	if mem == nil {
		return 0
	}
	var mx, my float64
	var mDown byte
	if ms, ok := s.host.(mouseStateHost); ok {
		var down bool
		mx, my, down = ms.MouseState()
		if down {
			mDown = 1
		}
	}
	ev, ok := s.host.PollEvent()
	if !ok {
		_ = mem.WriteByte(outPtr, 0)
		_ = mem.WriteByte(outPtr+1, mDown)
		mem.WriteUint64Le(outPtr+8, math.Float64bits(mx))
		mem.WriteUint64Le(outPtr+16, math.Float64bits(my))
		return 0
	}
	_ = mem.WriteByte(outPtr, ev.kind)
	_ = mem.WriteByte(outPtr+1, mDown)
	if ev.kind == 3 || ev.kind == 4 {
		mx, my = ev.x, ev.y
	}
	mem.WriteUint64Le(outPtr+8, math.Float64bits(mx))
	mem.WriteUint64Le(outPtr+16, math.Float64bits(my))
	if ev.key != "" {
		kPtr, kLen := allocBytes(ctx, mod, []byte(ev.key))
		mem.WriteUint32Le(outPtr+24, kPtr)
		mem.WriteUint32Le(outPtr+28, kLen)
	} else {
		mem.WriteUint32Le(outPtr+24, 0)
		mem.WriteUint32Le(outPtr+28, 0)
	}
	return 1
}

func (s *hostState) hostPollKeys(ctx context.Context, mod api.Module, outPtr, maxKeys uint32) uint32 {
	mem := mod.Memory()
	if mem == nil {
		return 0
	}
	keys := s.host.PollKeys(int(maxKeys))
	for i, k := range keys {
		kPtr, kLen := allocBytes(ctx, mod, []byte(k))
		base := outPtr + uint32(i)*8
		mem.WriteUint32Le(base, kPtr)
		mem.WriteUint32Le(base+4, kLen)
	}
	return uint32(len(keys))
}

func (s *hostState) hostRandomInt(low, high int64) int64 {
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
}

func (s *hostState) hostPlayMelody(_ context.Context, mod api.Module, notesListPtr uint32, bpm float64, wavePtr, waveLen uint32, volume float64, isForever uint32) {
	if err := s.policy.checkMedia("synth:play"); err != nil {
		s.panicHost(err.Error())
		return
	}
	if notesListPtr == 0 {
		return
	}
	elems := readWasmList(mod, notesListPtr)
	notes := make([]string, len(elems))
	for i, el := range elems {
		notes[i] = readWasmPackedText(mod, el)
	}
	wave := readWasmString(mod, wavePtr, waveLen)
	s.mixer.PlayMelody(notes, bpm, wave, volume, isForever != 0)
	s.host.PlayAudio(s.mixer)
}

func (s *hostState) hostStopMelody() {
	s.mixer.StopMelody()
}

func paceFrameDeadline(nextFrame time.Time, fps float64) time.Time {
	if fps <= 0 {
		return time.Time{}
	}
	frameDur := time.Duration(float64(time.Second) / fps)
	if nextFrame.IsZero() {
		nextFrame = time.Now().Add(frameDur)
	}
	for {
		rem := time.Until(nextFrame)
		if rem <= 0 {
			break
		}
		if rem > 4*time.Millisecond {
			time.Sleep(rem - 4*time.Millisecond)
		} else {
			runtime.Gosched()
		}
	}
	nextFrame = nextFrame.Add(frameDur)
	if time.Since(nextFrame) > 2*frameDur {
		nextFrame = time.Now().Add(frameDur)
	}
	return nextFrame
}

func (s *hostState) runStepLoop(mod api.Module) (int, string, bool) {
	stepFn := mod.ExportedFunction("ease_step")
	var nextFrame time.Time
	for stepFn != nil {
		s.host.PumpEvents()
		sRes, sErr := stepFn.Call(s.ctx)
		if sErr != nil {
			if s.hostExited {
				return s.hostExitCode, s.lastErrMsg, true
			}
			s.lastErrMsg = fmt.Sprintf("Execution failed: %v", sErr)
			fmt.Fprintln(os.Stderr, s.lastErrMsg)
			return 1, s.lastErrMsg, true
		}
		if s.hostExited {
			return s.hostExitCode, s.lastErrMsg, true
		}
		s.host.PresentIfDirty(s.canvas)
		if len(sRes) == 0 || sRes[0] == 0 {
			break
		}
		if s.headlessFrames == 0 {
			if fps := s.host.TargetFps(); fps > 0 {
				nextFrame = paceFrameDeadline(nextFrame, fps)
			} else {
				nextFrame = time.Time{}
			}
		}
	}
	return 0, "", false
}

func (s *hostState) drainAudio() {
	if s.hostExited || s.host.IsOpen() || !s.mixer.HasOnceVoices() {
		return
	}
	if hh, ok := s.host.(*headlessPlatformHost); ok {
		for s.mixer.HasOnceVoices() {
			hh.drainAudioBlock()
		}
		return
	}
	if s.headlessFrames > 0 {
		var drainBuf [4096]int16
		for s.mixer.HasOnceVoices() {
			s.mixer.RenderBlock(drainBuf[:])
		}
		return
	}
	s.mixer.WaitOnceVoices(30 * time.Second)
}
