//go:build windows

package desktop

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	winmm = syscall.NewLazyDLL("winmm.dll")

	procWaveOutOpen          = winmm.NewProc("waveOutOpen")
	procWaveOutPrepareHeader = winmm.NewProc("waveOutPrepareHeader")
	procWaveOutWrite         = winmm.NewProc("waveOutWrite")
	procWaveOutReset         = winmm.NewProc("waveOutReset")
	procWaveOutClose         = winmm.NewProc("waveOutClose")
)

const (
	waveMapper = 0xFFFFFFFF
	waveFmtPCM = 1
	whdrDone   = 0x00000001
	audioBufs  = 4
)

type waveFormatEx struct {
	wFormatTag      uint16
	nChannels       uint16
	nSamplesPerSec  uint32
	nAvgBytesPerSec uint32
	nBlockAlign     uint16
	wBitsPerSample  uint16
	cbSize          uint16
}

type waveHdr struct {
	lpData          uintptr
	dwBufferLength  uint32
	dwBytesRecorded uint32
	dwUser          uintptr
	dwFlags         uint32
	dwLoops         uint32
	lpNext          uintptr
	reserved        uintptr
}

var (
	winAudioMu   sync.Mutex
	winAudioInit bool
	winAudioErr  error
)

func initSharedAudioDevice(m *PCMMixer) error {
	winAudioMu.Lock()
	defer winAudioMu.Unlock()
	if winAudioInit {
		return winAudioErr
	}
	winAudioInit = true

	wfx := waveFormatEx{
		wFormatTag:      waveFmtPCM,
		nChannels:       2,
		nSamplesPerSec:  AudioSampleRate,
		wBitsPerSample:  16,
		nBlockAlign:     4,
		nAvgBytesPerSec: AudioSampleRate * 4,
	}
	var hwo uintptr
	r, _, _ := procWaveOutOpen.Call(
		uintptr(unsafe.Pointer(&hwo)),
		waveMapper,
		uintptr(unsafe.Pointer(&wfx)),
		0, 0, 0,
	)
	if r != 0 || hwo == 0 {
		winAudioErr = fmt.Errorf("winmm waveOutOpen failed: MMRESULT=%d", r)
		return winAudioErr
	}
	go streamWinMM(hwo, m)
	return nil
}

func ensureAudioDevice(m *PCMMixer) {
	_ = initSharedAudioDevice(m)
}

func streamWinMM(hwo uintptr, mixer *PCMMixer) {
	var pinner runtime.Pinner
	defer pinner.Unpin()

	pcmBufs := make([][]int16, audioBufs)
	hdrs := make([]waveHdr, audioBufs)
	pinner.Pin(&hdrs[0])
	byteLen := uint32(audioSamples * 2)

	for i := range audioBufs {
		pcmBufs[i] = make([]int16, audioSamples)
		pinner.Pin(&pcmBufs[i][0])
		hdrs[i] = waveHdr{
			lpData:         uintptr(unsafe.Pointer(&pcmBufs[i][0])),
			dwBufferLength: byteLen,
		}
		if rPrep, _, _ := procWaveOutPrepareHeader.Call(hwo, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i])); rPrep != 0 {
			_, _, _ = procWaveOutReset.Call(hwo)
			_, _, _ = procWaveOutClose.Call(hwo)
			return
		}
		mixer.RenderBlock(pcmBufs[i])
		_, _, _ = procWaveOutWrite.Call(hwo, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
	}

	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()

	for range ticker.C {
		for i := range audioBufs {
			if (hdrs[i].dwFlags & whdrDone) != 0 {
				mixer.RenderBlock(pcmBufs[i])
				hdrs[i].dwFlags &^= whdrDone
				_, _, _ = procWaveOutWrite.Call(hwo, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
			}
		}
	}
}
