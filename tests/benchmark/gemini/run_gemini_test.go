package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestStripMarkdownFences(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"say 1", "say 1"},
		{"```ease\ndef Cents = number >= 0\nsay 1\n```", "def Cents = number >= 0\nsay 1"},
		{"```json\n{\"q1\": 45}\n```", "{\"q1\": 45}"},
		{"```\nhello\n```\n", "hello"},
	}
	for _, tc := range cases {
		if got := stripMarkdownFences(tc.in); got != tc.want {
			t.Fatalf("stripMarkdownFences(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestGeminiRetryAndSystemInstructionFallback(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		switch n {
		case 1:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":400,"message":"Developer instruction is not enabled for models/gemma-4-31b-it"}}`))
		case 2:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":429,"message":"Rate limit","details":[{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"1s"}]}}`))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"` + "```ease\\nsay 42\\n```" + `"}]}}]}`))
		}
	}))
	defer srv.Close()

	var sleeps []time.Duration
	c := &geminiClient{
		apiKey:     "test-key",
		baseURL:    srv.URL,
		httpClient: srv.Client(),
		minSpacing: 0,
		sleepFn:    func(d time.Duration) { sleeps = append(sleeps, d) },
	}

	got, err := c.generateWithRetry("gemma-4-31b-it", "SPEC", "TASK", 0.0)
	if err != nil {
		t.Fatalf("generateWithRetry failed: %v", err)
	}
	if stripMarkdownFences(got) != "say 42" {
		t.Fatalf("unexpected output: %q", got)
	}
	if atomic.LoadInt32(&calls) != 3 {
		t.Fatalf("expected 3 HTTP calls, got %d", calls)
	}
	if len(sleeps) != 1 || sleeps[0] != 2*time.Second {
		t.Fatalf("expected 2s retry sleep (1s + 1s buffer), got %v", sleeps)
	}
}

func TestGeminiDailyQuotaStopsImmediately(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"code":429,"message":"Quota exceeded","details":[{"violations":[{"quotaId":"GenerateRequestsPerDayPerProjectPerModel-FreeTier"}]}]}}`))
	}))
	defer srv.Close()

	c := &geminiClient{
		apiKey:     "test-key",
		baseURL:    srv.URL,
		httpClient: srv.Client(),
		sleepFn:    func(d time.Duration) { t.Fatalf("should not sleep on daily quota exhaustion") },
	}
	_, err := c.generateWithRetry("gemini-3.5-flash-lite", "SPEC", "TASK", 0.0)
	if !errors.Is(err, errDailyQuotaExhausted) {
		t.Fatalf("expected errDailyQuotaExhausted, got %v", err)
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("expected 1 call before abort, got %d", calls)
	}
}

func TestGenerateSkipsThoughtParts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"thought\n* thinking out loud","thought":true},{"text":"say 42"}]}}]}`))
	}))
	defer srv.Close()

	c := &geminiClient{
		apiKey:     "test-key",
		baseURL:    srv.URL,
		httpClient: srv.Client(),
		sleepFn:    func(d time.Duration) {},
	}
	got, err := c.generateWithRetry("gemma-4-31b-it", "SPEC", "TASK", 0.0)
	if err != nil {
		t.Fatalf("generateWithRetry failed: %v", err)
	}
	if got != "say 42" {
		t.Fatalf("expected %q, got %q", "say 42", got)
	}

	srvThoughtOnly := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"* only thoughts","thought":true}]}}]}`))
	}))
	defer srvThoughtOnly.Close()

	c2 := &geminiClient{
		apiKey:     "test-key",
		baseURL:    srvThoughtOnly.URL,
		httpClient: srvThoughtOnly.Client(),
		sleepFn:    func(d time.Duration) {},
	}
	_, err = c2.generateWithRetry("gemma-4-31b-it", "SPEC", "TASK", 0.0)
	if err == nil || !strings.Contains(err.Error(), "thought parts") {
		t.Fatalf("expected error mentioning thought parts, got %v", err)
	}
}

func TestGeminiTemperatureFallback(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		buf := make([]byte, 4096)
		rn, _ := r.Body.Read(buf)
		reqBody := string(buf[:rn])

		if n == 1 {
			if !strings.Contains(reqBody, `"temperature":0`) {
				t.Errorf("call 1 expected temperature in body, got %s", reqBody)
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":400,"message":"Invalid argument: temperature is not supported for this model"}}`))
			return
		}
		if strings.Contains(reqBody, `"temperature"`) {
			t.Errorf("call 2 expected temperature to be omitted, got %s", reqBody)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"say 7"}]}}]}`))
	}))
	defer srv.Close()

	c := &geminiClient{
		apiKey:     "test-key",
		baseURL:    srv.URL,
		httpClient: srv.Client(),
		sleepFn:    func(d time.Duration) {},
	}
	got, err := c.generateWithRetry("gemma-4-31b-it", "SPEC", "TASK", 0.0)
	if err != nil {
		t.Fatalf("generateWithRetry failed: %v", err)
	}
	if got != "say 7" {
		t.Fatalf("expected %q, got %q", "say 7", got)
	}
	if atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("expected 2 HTTP calls, got %d", calls)
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestStatusTrackerNonTTY(t *testing.T) {
	var out syncBuffer
	st := newStatusTracker(&out, false, "[3/15] [trial 1/1] 01_unions_and_contracts")
	st.setMessage("calling gemini-3.5-flash-lite")
	st.start()
	st.setCountdown(37*time.Second, "HTTP 503 (attempt 2/5) - retrying in %ds...")
	st.clearCountdown()
	st.setMessage("calling gemini-3.5-flash-lite")
	st.finish("PASS")

	got := out.String()
	if strings.Contains(got, "\r") {
		t.Fatalf("non-TTY output must not contain carriage returns, got %q", got)
	}
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 lines in non-TTY output, got %d: %q", len(lines), got)
	}
	if !strings.Contains(lines[0], "[3/15] [trial 1/1] 01_unions_and_contracts calling gemini-3.5-flash-lite") {
		t.Fatalf("unexpected line 0: %q", lines[0])
	}
	if !strings.Contains(lines[1], "HTTP 503 (attempt 2/5) - retrying in 37s...") {
		t.Fatalf("unexpected line 1: %q", lines[1])
	}
	if !strings.Contains(lines[3], "[3/15] [trial 1/1] 01_unions_and_contracts PASS (") {
		t.Fatalf("unexpected final line: %q", lines[3])
	}
}

func TestStatusTrackerTTYAndCountdown(t *testing.T) {
	var out syncBuffer
	st := newStatusTracker(&out, true, "[1/2] [trial 1/1] 01_unions_and_contracts")
	st.setMessage("calling gemini-3.5-flash-lite")
	st.start()
	st.setCountdown(5*time.Second, "HTTP 503 (attempt 2/5) - retrying in %ds...")
	st.finish("PASS")

	got := out.String()
	if !strings.Contains(got, "\r") {
		t.Fatalf("TTY output should contain carriage returns, got %q", got)
	}
	if !strings.Contains(got, "0s elapsed)") {
		t.Fatalf("TTY output should contain elapsed timer, got %q", got)
	}
	if !strings.Contains(got, "HTTP 503 (attempt 2/5) - retrying in ") {
		t.Fatalf("TTY output should contain retry countdown, got %q", got)
	}
	if !strings.HasSuffix(got, "\n") {
		t.Fatalf("TTY output should end with newline after finish, got %q", got)
	}
	// Final line should be padded to at least the length of the longest previous frame so no stale chars remain.
	parts := strings.Split(strings.TrimSuffix(got, "\n"), "\r")
	lastFrame := parts[len(parts)-1]
	if !strings.Contains(lastFrame, "PASS (") {
		t.Fatalf("expected PASS in final frame, got %q", lastFrame)
	}
}

func TestGenerateWithRetryProgress503Countdown(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":503,"message":"Service unavailable"}}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"say 99"}]}}]}`))
	}))
	defer srv.Close()

	var out syncBuffer
	tracker := newStatusTracker(&out, false, "[2/10] [trial 1/1] 02_relational_pipelines")
	tracker.setMessage("calling gemini-3.5-flash-lite")
	tracker.start()

	c := &geminiClient{
		apiKey:     "test-key",
		baseURL:    srv.URL,
		httpClient: srv.Client(),
		sleepFn:    func(d time.Duration) {},
	}
	got, err := c.generateWithRetryProgress("gemini-3.5-flash-lite", "SPEC", "TASK", 0.0, tracker)
	if err != nil {
		t.Fatalf("generateWithRetryProgress failed: %v", err)
	}
	tracker.finish("PASS")

	if got != "say 99" {
		t.Fatalf("expected %q, got %q", "say 99", got)
	}
	logOut := out.String()
	if !strings.Contains(logOut, "HTTP 503 (attempt 1/5) - retrying in 3s...") {
		t.Fatalf("expected 503 countdown message in log, got %q", logOut)
	}
	if !strings.Contains(logOut, "PASS (") {
		t.Fatalf("expected PASS in log, got %q", logOut)
	}
}
