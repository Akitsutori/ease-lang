package main

import (
	"math"
	"testing"
	"time"
)

func TestParseNoteToken(t *testing.T) {
	a4, ok := parseNoteToken("A4/4")
	if !ok || a4.rest || math.Abs(a4.freq-440.0) > 0.01 || a4.len != 4 {
		t.Fatalf("parseNoteToken(A4/4) = %+v, ok=%v", a4, ok)
	}
	rest, ok := parseNoteToken("REST/8")
	if !ok || !rest.rest || rest.len != 8 {
		t.Fatalf("parseNoteToken(REST/8) = %+v, ok=%v", rest, ok)
	}
	if _, ok := parseNoteToken("F#3/8"); !ok {
		t.Error("expected F#3/8 to parse")
	}
	if _, ok := parseNoteToken("Bb5/16"); !ok {
		t.Error("expected Bb5/16 to parse")
	}
	for _, bad := range []string{"", "H4/4", "C9/4", "C4/0", "C4/-1", "C4"} {
		if _, ok := parseNoteToken(bad); ok {
			t.Errorf("expected %q to fail parsing", bad)
		}
	}
}

func TestSynthAntiClickEnvelope(t *testing.T) {
	m := NewMixer()
	// Single quarter note at 120 BPM = 0.5s = 22050 samples.
	m.PlayMelody([]string{"A4/4"}, 120, "square", 100, false)

	// Render first 22050 stereo frames (44100 int16s).
	buf := make([]int16, 22050*2)
	m.RenderBlock(buf)

	if buf[0] != 0 || buf[1] != 0 {
		t.Errorf("expected first stereo frame to be 0 for anti-click start, got (%d,%d)", buf[0], buf[1])
	}
	lastL := buf[len(buf)-2]
	lastR := buf[len(buf)-1]
	if lastL != 0 || lastR != 0 {
		t.Errorf("expected last stereo frame to be 0 for anti-click end, got (%d,%d)", lastL, lastR)
	}

	// Middle of the note should have non-zero signal.
	mid := buf[len(buf)/2]
	if mid == 0 {
		t.Error("expected non-zero signal in middle of square wave note")
	}
	if m.HasOnceVoices() {
		t.Error("expected once voice to be removed after completing")
	}
}

func TestSynthBGMAndSFXPolyphonyAndStop(t *testing.T) {
	m := NewMixer()
	m.PlayMelody([]string{"C4/8", "E4/8"}, 240, "square", 50, true)

	// Stack multiple loud once-voices to verify soft-clipping prevents overflow.
	for i := 0; i < 8; i++ {
		m.PlayMelody([]string{"G4/16"}, 240, "sine", 100, false)
	}
	if !m.HasOnceVoices() {
		t.Fatal("expected active once voices")
	}

	// Render enough frames for the 1/16 note at 240 BPM (0.0625s ≈ 2756 frames) to finish.
	block := make([]int16, 4096*2)
	m.RenderBlock(block)

	if m.HasOnceVoices() {
		t.Error("expected once SFX voices to complete and self-remove")
	}

	// BGM must still be looping and producing audio.
	m.RenderBlock(block)
	nonZero := false
	for _, s := range block {
		if s != 0 {
			nonZero = true
			break
		}
	}
	if !nonZero {
		t.Error("expected forever BGM to continue playing after SFX finished")
	}

	// StopMelody silences BGM.
	m.StopMelody()
	m.RenderBlock(block)
	for i, s := range block {
		if s != 0 {
			t.Fatalf("expected silence after StopMelody at index %d, got %d", i, s)
		}
	}
}

func TestSynthWaitOnceVoices(t *testing.T) {
	m := NewMixer()
	m.PlayMelody([]string{"E5/16"}, 240, "triangle", 80, false)

	// Drain in background like winmm audio thread would.
	go func() {
		buf := make([]int16, 1024*2)
		for m.HasOnceVoices() {
			m.RenderBlock(buf)
			time.Sleep(2 * time.Millisecond)
		}
	}()

	if !m.WaitOnceVoices(500 * time.Millisecond) {
		t.Fatal("WaitOnceVoices timed out before once voice drained")
	}
}
