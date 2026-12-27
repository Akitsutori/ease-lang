package desktop

import (
	"encoding/binary"
	"sync"
)

const (
	// AudioSampleRate is the native output sample rate (44.1 kHz stereo 16-bit LE).
	AudioSampleRate = 44100
	audioFrames     = 1024
	audioSamples    = audioFrames * 2
)

// PCMStream is a single playable PCM buffer managed by a PCMMixer.
type PCMStream struct {
	mixer   *PCMMixer
	pcm     []byte
	pos     int // byte offset (multiple of 4)
	playing bool
	closed  bool
}

// Play starts or resumes playback of this stream.
func (s *PCMStream) Play() {
	s.mixer.mu.Lock()
	if !s.closed && s.pos+4 <= len(s.pcm) {
		s.playing = true
	}
	s.mixer.mu.Unlock()
	if s.mixer == sharedMixer {
		ensureAudioDevice(s.mixer)
	}
}

// Pause pauses playback of this stream.
func (s *PCMStream) Pause() {
	s.mixer.mu.Lock()
	s.playing = false
	s.mixer.mu.Unlock()
}

// IsPlaying reports whether this stream is actively playing and has remaining samples.
func (s *PCMStream) IsPlaying() bool {
	s.mixer.mu.Lock()
	defer s.mixer.mu.Unlock()
	return !s.closed && s.playing && s.pos+4 <= len(s.pcm)
}

// Close stops playback and detaches the stream from its mixer.
func (s *PCMStream) Close() error {
	s.mixer.mu.Lock()
	s.playing = false
	s.closed = true
	s.mixer.removeStreamLocked(s)
	s.mixer.mu.Unlock()
	return nil
}

// PCMMixer mixes multiple concurrent PCMStreams into 16-bit stereo PCM blocks.
type PCMMixer struct {
	mu      sync.Mutex
	streams []*PCMStream
}

// NewPCMMixer creates an empty polyphonic PCM mixer.
func NewPCMMixer() *PCMMixer {
	return &PCMMixer{}
}

// NewStream registers a 16-bit stereo 44.1 kHz PCM buffer with the mixer.
func (m *PCMMixer) NewStream(pcm []byte) *PCMStream {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := &PCMStream{
		mixer: m,
		pcm:   pcm,
	}
	m.streams = append(m.streams, s)
	return s
}

func (m *PCMMixer) removeStreamLocked(target *PCMStream) {
	for i, s := range m.streams {
		if s == target {
			m.streams = append(m.streams[:i], m.streams[i+1:]...)
			return
		}
	}
}

func (m *PCMMixer) rewindAllForBench() {
	m.mu.Lock()
	for _, s := range m.streams {
		s.pos = 0
		s.playing = true
	}
	m.mu.Unlock()
}

// RenderBlock mixes active streams into out (interleaved L, R int16 samples) with zero heap allocations.
func (m *PCMMixer) RenderBlock(out []int16) {
	clear(out)
	nFrames := len(out) / 2
	if nFrames == 0 {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	for _, s := range m.streams {
		if !s.playing || s.closed {
			continue
		}
		pcm := s.pcm
		pos := s.pos
		for f := range nFrames {
			if pos+4 > len(pcm) {
				s.playing = false
				break
			}
			l := int32(int16(binary.LittleEndian.Uint16(pcm[pos : pos+2])))
			r := int32(int16(binary.LittleEndian.Uint16(pcm[pos+2 : pos+4])))
			pos += 4

			idx := f * 2
			sumL := int32(out[idx]) + l
			if sumL > 32767 {
				sumL = 32767
			} else if sumL < -32768 {
				sumL = -32768
			}
			sumR := int32(out[idx+1]) + r
			if sumR > 32767 {
				sumR = 32767
			} else if sumR < -32768 {
				sumR = -32768
			}
			out[idx] = int16(sumL)
			out[idx+1] = int16(sumR)
		}
		s.pos = pos
		if s.pos+4 > len(pcm) {
			s.playing = false
		}
	}
}

var (
	sharedMixerOnce sync.Once
	sharedMixer     *PCMMixer
)

func getSharedMixer() *PCMMixer {
	sharedMixerOnce.Do(func() {
		sharedMixer = NewPCMMixer()
	})
	return sharedMixer
}

// NewPCMPlayer creates a playable PCMPlayer backed by the shared pure-Go mixer and OS audio device.
func NewPCMPlayer(pcm []byte) (PCMPlayer, error) {
	m := getSharedMixer()
	if err := initSharedAudioDevice(m); err != nil {
		return nil, err
	}
	return m.NewStream(pcm), nil
}
