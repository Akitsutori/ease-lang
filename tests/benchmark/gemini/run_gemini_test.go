package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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
