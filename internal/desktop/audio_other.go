//go:build !windows

package desktop

import (
	"sync"
	"time"
)

var nonWinAudioOnce sync.Once

func initSharedAudioDevice(m *PCMMixer) error {
	ensureAudioDevice(m)
	return nil
}

func ensureAudioDevice(m *PCMMixer) {
	if m == nil {
		return
	}
	nonWinAudioOnce.Do(func() {
		go func() {
			var buf [audioSamples]int16
			ticker := time.NewTicker(time.Duration(audioFrames) * time.Second / AudioSampleRate)
			defer ticker.Stop()
			for range ticker.C {
				m.RenderBlock(buf[:])
			}
		}()
	})
}
