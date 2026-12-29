package ease

import (
	"testing"
	"time"
)

func TestPaceFrameDeadlineNoDriftAndCatchupGuard(t *testing.T) {
	// 1. Unlimited (<= 0) returns zero deadline and never sleeps/yields.
	sleeps := 0
	yields := 0
	if got := paceFrameDeadlineWith(time.Time{}, 0, time.Now, func(time.Duration) { sleeps++ }, func() { yields++ }); !got.IsZero() {
		t.Fatalf("expected zero deadline for unlimited fps, got %v", got)
	}
	if sleeps != 0 || yields != 0 {
		t.Fatalf("expected no sleep/yield for unlimited fps, got sleeps=%d yields=%d", sleeps, yields)
	}

	// 2. Simulated 4ms sleep margin + 2.5ms oversleep must NOT accumulate drift.
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cur := t0
	nowFn := func() time.Time { return cur }
	sleepFn := func(d time.Duration) { cur = cur.Add(d + 2500*time.Microsecond) } // simulate late Windows wakeup
	yieldFn := func() { cur = cur.Add(200 * time.Microsecond) }

	frameDur := time.Second / 60
	var next time.Time
	for range 60 {
		next = paceFrameDeadlineWith(next, 60, nowFn, sleepFn, yieldFn)
	}
	totalElapsed := cur.Sub(t0)
	// Expected ~1000ms; allow tiny single-yield overshoot, never cumulative +50ms drift.
	if totalElapsed > 1005*time.Millisecond || totalElapsed < 995*time.Millisecond {
		t.Fatalf("expected 60 frames at 60 FPS to take ~1000ms without cumulative drift, got %v", totalElapsed)
	}

	// 3. Stall/catch-up guard resets deadline when behind by > 2*frameDur.
	cur = next.Add(5 * frameDur)
	reset := paceFrameDeadlineWith(next, 60, nowFn, sleepFn, yieldFn)
	if want := cur.Add(frameDur); !reset.Equal(want) {
		t.Fatalf("expected catch-up guard to reset deadline to %v, got %v", want, reset)
	}
}
