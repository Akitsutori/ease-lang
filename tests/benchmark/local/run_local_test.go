package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func serveFinishReason(t *testing.T, reason string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"choices":[{"message":{"content":"def f"},"finish_reason":%q}]}`, reason)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCutOffAnswerIsNotComplete(t *testing.T) {
	srv := serveFinishReason(t, "length")
	got, _, err := callCompletion(srv.Client(), srv.URL, "m", "llms", "task", 0, nil, 16, 1, true)
	if err != nil {
		t.Fatal(err)
	}
	if got.complete() {
		t.Fatalf("finish_reason length counted as complete: %+v", got)
	}
}

func TestAnswerEndingOnStopIsComplete(t *testing.T) {
	srv := serveFinishReason(t, "stop")
	got, _, err := callCompletion(srv.Client(), srv.URL, "m", "llms", "task", 0, nil, 16, 1, true)
	if err != nil {
		t.Fatal(err)
	}
	if !got.complete() || got.Content != "def f" {
		t.Fatalf("want complete answer %q, got %+v", "def f", got)
	}
}

func TestReasoningOffSendsNoBudget(t *testing.T) {
	args := reasoningArgs(true, 512)
	if !slices.Equal(args, []string{"--reasoning", "off"}) {
		t.Fatalf("reasoning off args = %v", args)
	}
	if on := reasoningArgs(false, 2048); !slices.Contains(on, "2048") {
		t.Fatalf("reasoning on must pass the budget, got %v", on)
	}
}

func TestReasoningOffHasOwnCacheKey(t *testing.T) {
	off := cacheKeyFor(cacheIdentity("m", true), "l", "p", 1, 0, 0)
	on := cacheKeyFor(cacheIdentity("m", false), "l", "p", 1, 0, 0)
	if off == on {
		t.Fatal("reasoning off and -budget 0 share a cache key")
	}
}

func TestUnknownReasoningModeIsRejected(t *testing.T) {
	if _, err := parseReasoningMode("auto"); err == nil {
		t.Fatal("want error for -reasoning auto")
	}
}
