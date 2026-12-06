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
