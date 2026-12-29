//go:build windows

package main

import (
	"testing"
	"time"
	"unsafe"
)

var procWaveOutGetNumDevs = winmm.NewProc("waveOutGetNumDevs")

func TestWinMMWaveOutOpensAndWritesBuffer(t *testing.T) {
	numDevs, _, _ := procWaveOutGetNumDevs.Call()
	t.Logf("waveOutGetNumDevs = %d", numDevs)
	if numDevs == 0 {
		t.Skip("no WinMM audio output devices available on this machine")
	}

	wfx := waveFormatEx{
		wFormatTag:      waveFmtPCM,
		nChannels:       2,
		nSamplesPerSec:  SynthSampleRate,
		wBitsPerSample:  16,
		nBlockAlign:     4,
		nAvgBytesPerSec: SynthSampleRate * 4,
	}
	var hwo uintptr
	rOpen, _, _ := procWaveOutOpen.Call(
		uintptr(unsafe.Pointer(&hwo)),
		waveMapper,
		uintptr(unsafe.Pointer(&wfx)),
		0, 0, 0,
	)
	t.Logf("waveOutOpen MMRESULT = %d, hwo = 0x%x", rOpen, hwo)
	if rOpen != 0 || hwo == 0 {
		t.Fatalf("waveOutOpen failed: MMRESULT=%d", rOpen)
	}
	defer func() { _, _, _ = procWaveOutClose.Call(hwo) }()
	defer func() { _, _, _ = procWaveOutReset.Call(hwo) }()

	m := NewMixer()
	m.PlayMelody([]string{"A4/8"}, 120, "square", 50, false)

	pcm := make([]int16, audioSamples)
	m.RenderBlock(pcm)
	hdr := waveHdr{
		lpData:         uintptr(unsafe.Pointer(&pcm[0])),
		dwBufferLength: uint32(len(pcm) * 2),
	}

	rPrep, _, _ := procWaveOutPrepareHeader.Call(hwo, uintptr(unsafe.Pointer(&hdr)), unsafe.Sizeof(hdr))
	t.Logf("waveOutPrepareHeader MMRESULT = %d, dwFlags = 0x%x", rPrep, hdr.dwFlags)
	if rPrep != 0 {
		t.Fatalf("waveOutPrepareHeader failed: MMRESULT=%d", rPrep)
	}
	defer func() {
		_, _, _ = procWaveOutUnprepareHeader.Call(hwo, uintptr(unsafe.Pointer(&hdr)), unsafe.Sizeof(hdr))
	}()

	rWrite, _, _ := procWaveOutWrite.Call(hwo, uintptr(unsafe.Pointer(&hdr)), unsafe.Sizeof(hdr))
	t.Logf("waveOutWrite MMRESULT = %d, dwFlags = 0x%x", rWrite, hdr.dwFlags)
	if rWrite != 0 {
		t.Fatalf("waveOutWrite failed: MMRESULT=%d", rWrite)
	}

	deadline := time.Now().Add(2 * time.Second)
	for (hdr.dwFlags & whdrDone) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for WHDR_DONE (dwFlags=0x%x)", hdr.dwFlags)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Logf("buffer completed playback: WHDR_DONE set (dwFlags=0x%x)", hdr.dwFlags)

	// Also verify rotating 4-buffer streaming via windowsPlatformHost.PlayAudio
	host := newNativePlatformHost().(*windowsPlatformHost)
	m2 := NewMixer()
	m2.PlayMelody([]string{"E5/8", "B4/8", "C5/8", "D5/8"}, 148, "square", 18, true)
	host.PlayAudio(m2)
	time.Sleep(200 * time.Millisecond)
	host.StopAudio()
	if host.audioFailed {
		t.Fatal("windowsPlatformHost.PlayAudio set audioFailed=true")
	}
	t.Logf("windowsPlatformHost rotating audioWrites = %d", host.audioWrites)
	if host.audioWrites <= audioBufs {
		t.Fatalf("expected rotating refills (> %d writes), got %d", audioBufs, host.audioWrites)
	}
}

func TestLockedMouseDeltaIgnoresRecenterAndAccumulates720(t *testing.T) {
	const cx, cy = 640, 360
	// Synthetic WM_MOUSEMOVE at center must be ignored so SetCursorPos doesn't cancel deltas.
	if dx, dy, moved := lockedMouseDelta(cx, cy, cx, cy); moved || dx != 0 || dy != 0 {
		t.Fatalf("expected recenter event to be ignored, got dx=%v dy=%v moved=%v", dx, dy, moved)
	}

	// Simulate continuous 720-degree+ rotation (many consecutive right/up moves) from virtual origin 1e6.
	mx, my := 1_000_000.0, 1_000_000.0
	for range 200 {
		dx, dy, moved := lockedMouseDelta(cx+18, cy-7, cx, cy)
		if !moved || dx != 18 || dy != -7 {
			t.Fatalf("unexpected delta: dx=%v dy=%v moved=%v", dx, dy, moved)
		}
		mx += dx
		my += dy
		// Followed immediately by synthetic recenter at (cx, cy):
		if rdx, rdy, rmoved := lockedMouseDelta(cx, cy, cx, cy); rmoved || rdx != 0 || rdy != 0 {
			t.Fatalf("recenter after move should be ignored, got %v %v %v", rdx, rdy, rmoved)
		}
	}
	if mx != 1_003_600.0 || my != 998_600.0 {
		t.Fatalf("unexpected accumulated virtual coords: (%v, %v)", mx, my)
	}
	// Rotating far left must also stay >= 0 (required by 19_arena3d.ease `st.last_mx >= 0` guard).
	for range 500 {
		dx, dy, moved := lockedMouseDelta(cx-25, cy+10, cx, cy)
		if !moved {
			t.Fatal("expected left move to report moved=true")
		}
		mx += dx
		my += dy
	}
	if mx < 0 || my < 0 {
		t.Fatalf("expected virtual coords to remain non-negative, got (%v, %v)", mx, my)
	}
}

func TestMoveEventCoalescing(t *testing.T) {
	h := &windowsPlatformHost{}
	for i := 1; i <= 100; i++ {
		h.appendMoveEventLocked(float64(i*10), float64(i*5))
	}
	if len(h.events) != 1 {
		t.Fatalf("expected 1 coalesced move event, got %d", len(h.events))
	}
	if h.events[0].kind != 4 || h.events[0].x != 1000 || h.events[0].y != 500 {
		t.Fatalf("unexpected coalesced move event: %+v", h.events[0])
	}
	// Non-move events must remain ordered between separate move bursts.
	h.events = append(h.events, screenEvent{kind: 3, key: "left", x: 1000, y: 500})
	h.appendMoveEventLocked(1200, 600)
	h.appendMoveEventLocked(1350, 650)
	if len(h.events) != 3 {
		t.Fatalf("expected 3 events (move, click, move), got %d", len(h.events))
	}
	if h.events[2].x != 1350 || h.events[2].y != 650 {
		t.Fatalf("unexpected trailing coalesced move event: %+v", h.events[2])
	}
}
