package main

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	SynthSampleRate = 44100
	synthHeadroom   = 0.25
	synthFadeSec    = 0.008
)

var noteSemitones = [7]int{
	9,  // A
	11, // B
	0,  // C
	2,  // D
	4,  // E
	5,  // F
	7,  // G
}

type synthNote struct {
	rest bool
	freq float64
	len  float64
}

func parseNoteToken(tok string) (synthNote, bool) {
	slash := strings.IndexByte(tok, '/')
	if slash <= 0 || slash >= len(tok)-1 {
		return synthNote{}, false
	}
	pitch := tok[:slash]
	length, err := strconv.ParseFloat(tok[slash+1:], 64)
	if err != nil || math.IsNaN(length) || math.IsInf(length, 0) || length <= 0 {
		return synthNote{}, false
	}
	if pitch == "REST" {
		return synthNote{rest: true, len: length}, true
	}
	if len(pitch) != 2 && len(pitch) != 3 {
		return synthNote{}, false
	}
	letter := pitch[0]
	if letter < 'A' || letter > 'G' {
		return synthNote{}, false
	}
	base := noteSemitones[letter-'A']
	acc := 0
	octCh := pitch[1]
	if len(pitch) == 3 {
		switch pitch[1] {
		case '#':
			acc = 1
		case 'b':
			acc = -1
		default:
			return synthNote{}, false
		}
		octCh = pitch[2]
	}
	if octCh < '0' || octCh > '8' {
		return synthNote{}, false
	}
	oct := int(octCh - '0')
	midi := (oct+1)*12 + base + acc
	freq := 440.0 * math.Pow(2.0, float64(midi-69)/12.0)
	return synthNote{freq: freq, len: length}, true
}

func sampleWaveform(wave string, phase float64) float64 {
	switch wave {
	case "sine":
		return math.Sin(2.0 * math.Pi * phase)
	case "square":
		if phase < 0.5 {
			return 1.0
		}
		return -1.0
	default: // "triangle"
		if phase < 0.25 {
			return 4.0 * phase
		}
		if phase < 0.75 {
			return 2.0 - 4.0*phase
		}
		return 4.0*phase - 4.0
	}
}

type renderedNote struct {
	rest        bool
	freq        float64
	durSamples  int
	fadeSamples int
}

type synthVoice struct {
	notes   []renderedNote
	wave    string
	gain    float64
	forever bool

	noteIdx   int
	samplePos int
	phase     float64
}

func newSynthVoice(rawNotes []string, bpm float64, wave string, volume float64, forever bool) *synthVoice {
	if bpm <= 0 || math.IsNaN(bpm) || math.IsInf(bpm, 0) {
		bpm = 120
	}
	if volume < 0 {
		volume = 0
	} else if volume > 100 {
		volume = 100
	}
	if wave != "sine" && wave != "square" && wave != "triangle" {
		wave = "triangle"
	}

	beatSec := 60.0 / bpm
	maxFade := int(math.Round(synthFadeSec * SynthSampleRate))
	notes := make([]renderedNote, 0, len(rawNotes))
	for _, tok := range rawNotes {
		n, ok := parseNoteToken(tok)
		if !ok {
			continue
		}
		durSec := beatSec * (4.0 / n.len)
		durSamples := int(math.Round(durSec * SynthSampleRate))
		if durSamples < 1 {
			durSamples = 1
		}
		fadeSamples := maxFade
		limit := (durSamples * 2) / 5
		if fadeSamples > limit {
			fadeSamples = limit
		}
		notes = append(notes, renderedNote{
			rest:        n.rest,
			freq:        n.freq,
			durSamples:  durSamples,
			fadeSamples: fadeSamples,
		})
	}
	if len(notes) == 0 {
		return nil
	}
	return &synthVoice{
		notes:   notes,
		wave:    wave,
		gain:    synthHeadroom * (volume / 100.0),
		forever: forever,
	}
}

// nextSample advances the voice by 1 sample and returns (value, alive).
func (v *synthVoice) nextSample() (float64, bool) {
	if v.noteIdx >= len(v.notes) {
		if !v.forever {
			return 0, false
		}
		v.noteIdx = 0
		v.samplePos = 0
		v.phase = 0
	}

	n := v.notes[v.noteIdx]
	var out float64
	if !n.rest && v.gain > 0 {
		env := 1.0
		if n.fadeSamples > 0 {
			if v.samplePos < n.fadeSamples {
				env = float64(v.samplePos) / float64(n.fadeSamples)
			} else if rem := n.durSamples - 1 - v.samplePos; rem < n.fadeSamples {
				env = float64(rem) / float64(n.fadeSamples)
			}
		}
		out = sampleWaveform(v.wave, v.phase) * v.gain * env
		v.phase += n.freq / SynthSampleRate
		if v.phase >= 1.0 {
			v.phase -= math.Floor(v.phase)
		}
	}

	v.samplePos++
	if v.samplePos >= n.durSamples {
		v.samplePos = 0
		v.noteIdx++
		v.phase = 0
		if v.noteIdx >= len(v.notes) {
			if v.forever {
				v.noteIdx = 0
			} else {
				return out, false
			}
		}
	}
	return out, true
}

// Mixer is a thread-safe polyphonic chiptune audio mixer producing 44.1kHz stereo int16 PCM.
type Mixer struct {
	mu   sync.Mutex
	bgm  *synthVoice
	once []*synthVoice
}

func NewMixer() *Mixer {
	return &Mixer{}
}

func (m *Mixer) PlayMelody(notes []string, bpm float64, wave string, volume float64, isForever bool) {
	v := newSynthVoice(notes, bpm, wave, volume, isForever)
	if v == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if isForever {
		m.bgm = v
	} else {
		m.once = append(m.once, v)
	}
}

func (m *Mixer) StopMelody() {
	m.mu.Lock()
	m.bgm = nil
	m.mu.Unlock()
}

func (m *Mixer) StopAll() {
	m.mu.Lock()
	m.bgm = nil
	m.once = nil
	m.mu.Unlock()
}

func (m *Mixer) HasOnceVoices() bool {
	m.mu.Lock()
	n := len(m.once)
	m.mu.Unlock()
	return n > 0
}

// WaitOnceVoices blocks until all non-looping voices finish or timeout elapses.
func (m *Mixer) WaitOnceVoices(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for m.HasOnceVoices() {
		if timeout > 0 && time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return true
}

// RenderBlock fills dst with interleaved stereo int16 PCM frames (len(dst) must be even).
func (m *Mixer) RenderBlock(dst []int16) {
	frames := len(dst) / 2
	if frames <= 0 {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	for i := 0; i < frames; i++ {
		var mix float64
		if m.bgm != nil {
			s, alive := m.bgm.nextSample()
			mix += s
			if !alive {
				m.bgm = nil
			}
		}
		if len(m.once) > 0 {
			nAlive := 0
			for _, v := range m.once {
				s, alive := v.nextSample()
				mix += s
				if alive {
					m.once[nAlive] = v
					nAlive++
				}
			}
			for j := nAlive; j < len(m.once); j++ {
				m.once[j] = nil
			}
			m.once = m.once[:nAlive]
		}

		if mix > 1.0 || mix < -1.0 {
			mix = math.Tanh(mix)
		}
		pcm := int32(math.Round(mix * 32767.0))
		if pcm > 32767 {
			pcm = 32767
		} else if pcm < -32768 {
			pcm = -32768
		}
		s16 := int16(pcm)
		dst[i*2] = s16
		dst[i*2+1] = s16
	}
}
