package main

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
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

func (s *hostState) hostOpenScreen(_ context.Context, mod api.Module, w, h float64, titlePtr, titleLen uint32, fps float64) {
	if err := s.policy.checkMedia("screen:open"); err != nil {
		s.panicHost(err.Error())
		return
	}
	s.host.OpenScreen(int(math.Round(w)), int(math.Round(h)), readWasmString(mod, titlePtr, titleLen), fps, s.canvas)
}

func (s *hostState) hostPresentScene(_ context.Context, mod api.Module, ptr, length uint32) {
	mem := mod.Memory()
	if mem == nil {
		return
	}
	buf, ok := mem.Read(ptr, length)
	if !ok {
		return
	}
	_ = s.canvas.PresentScene(buf, func(p, l uint32) string {
		return readWasmString(mod, p, l)
	})
	s.host.PresentIfDirty(s.canvas)
}

func (s *hostState) hostClearScreen(_ context.Context, mod api.Module, bgPtr, bgLen uint32) {
	s.canvas.Clear(resolveColor(readWasmString(mod, bgPtr, bgLen)))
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
	_ = s.canvas.DrawShape(buf, func(p, l uint32) string {
		return readWasmString(mod, p, l)
	})
}

func (s *hostState) hostPollEvent(ctx context.Context, mod api.Module, outPtr uint32) uint32 {
	s.host.PresentIfDirty(s.canvas)
	s.host.PumpEvents()
	mem := mod.Memory()
	if mem == nil {
		return 0
	}
	ev, ok := s.host.PollEvent()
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

func (s *hostState) runStepLoop(mod api.Module) (int, string, bool) {
	stepFn := mod.ExportedFunction("ease_step")
	for stepFn != nil {
		frameStart := time.Now()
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
				frameDur := time.Duration(float64(time.Second) / fps)
				if elapsed := time.Since(frameStart); elapsed < frameDur {
					time.Sleep(frameDur - elapsed)
				}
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
