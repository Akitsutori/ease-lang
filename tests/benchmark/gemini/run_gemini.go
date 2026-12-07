package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const defaultGeminiBaseURL = "https://generativelanguage.googleapis.com/v1beta"

var errDailyQuotaExhausted = errors.New("daily quota (RPD) exhausted")

type geminiClient struct {
	apiKey     string
	baseURL    string
	httpClient *http.Client
	minSpacing time.Duration
	lastReqAt  time.Time
	sleepFn    func(time.Duration)
}

type geminiModelInfo struct {
	Name                       string   `json:"name"`
	DisplayName                string   `json:"displayName"`
	SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
}

type geminiListModelsResp struct {
	Models []geminiModelInfo `json:"models"`
}

type geminiPart struct {
	Text    string `json:"text"`
	Thought bool   `json:"thought,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiGenConfig struct {
	Temperature     *float64 `json:"temperature,omitempty"`
	MaxOutputTokens int      `json:"maxOutputTokens"`
}

type geminiReq struct {
	SystemInstruction *geminiContent  `json:"systemInstruction,omitempty"`
	Contents          []geminiContent `json:"contents"`
	GenerationConfig  geminiGenConfig `json:"generationConfig"`
}

type geminiResp struct {
	Candidates []struct {
		Content struct {
			Parts []geminiPart `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	Error *geminiAPIError `json:"error,omitempty"`
}

type geminiAPIError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Status  string `json:"status"`
	Details []struct {
		Type       string `json:"@type"`
		RetryDelay string `json:"retryDelay"`
		Violations []struct {
			QuotaMetric string `json:"quotaMetric"`
			QuotaId     string `json:"quotaId"`
		} `json:"violations"`
	} `json:"details"`
}

func main() {
	listModels := flag.Bool("list-models", false, "list available Gemini/Gemma models supporting generateContent and exit")
	modelFlag := flag.String("model", "gemini-3.5-flash-lite", "model ID (e.g. gemini-3.5-flash-lite, gemini-3.1-flash-lite, gemma-4-31b-it)")
	arenasFlag := flag.String("arenas", "", "optional comma-separated arena prefixes (e.g. 01,07)")
	trialsFlag := flag.Int("trials", 1, "number of trials per arena (1 -> submissions/, >1 -> submissions/trial_k/)")
	rpmFlag := flag.Float64("rpm", 8.0, "max requests per minute (sequential pacing; default 8 = 7.5s spacing)")
	noCacheFlag := flag.Bool("no-cache", false, "bypass on-disk response cache")
	labelFlag := flag.String("label", "", "optional label for grade.go (defaults to model ID)")
	gradeFlag := flag.Bool("grade", true, "run grade.go automatically after collecting submissions")
	flag.Parse()

	apiKey := strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	if apiKey == "" {
		fmt.Fprintln(os.Stderr, "GEMINI_API_KEY is not set. Export GEMINI_API_KEY from Google AI Studio and retry.")
		os.Exit(1)
	}

	var spacing time.Duration
	if *rpmFlag > 0 {
		spacing = time.Duration(float64(time.Minute) / *rpmFlag)
	}
	client := &geminiClient{
		apiKey:     apiKey,
		baseURL:    defaultGeminiBaseURL,
		httpClient: &http.Client{Timeout: 120 * time.Second},
		minSpacing: spacing,
		sleepFn:    time.Sleep,
	}

	if *listModels {
		models, err := client.listGenerateModels()
		if err != nil {
			fmt.Fprintf(os.Stderr, "list-models failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Available generateContent models (%d):\n", len(models))
		for _, m := range models {
			id := strings.TrimPrefix(m.Name, "models/")
			if m.DisplayName != "" {
				fmt.Printf("  %-34s %s\n", id, m.DisplayName)
			} else {
				fmt.Printf("  %s\n", id)
			}
		}
		return
	}

	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "getwd: %v\n", err)
		os.Exit(1)
	}

	trials := max(*trialsFlag, 1)
	temp := 0.0
	if trials > 1 {
		temp = 0.2
	}

	llmsBytes, err := os.ReadFile(filepath.Join(root, "llms.txt"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "read llms.txt: %v\n", err)
		os.Exit(1)
	}
	llmsText := string(llmsBytes)
	llmsHash := sha256Hex(llmsText)

	promptsDir := filepath.Join(root, "tests", "benchmark", "prompts")
	subRoot := filepath.Join(root, "tests", "benchmark", "submissions")
	cacheDir := filepath.Join(subRoot, ".cache")
	if mkErr := os.MkdirAll(cacheDir, 0o755); mkErr != nil {
		fmt.Fprintf(os.Stderr, "mkdir cache: %v\n", mkErr)
		os.Exit(1)
	}

	entries, err := os.ReadDir(promptsDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "readdir prompts: %v\n", err)
		os.Exit(1)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

	filter := parseArenaFilter(*arenasFlag)
	var arenas []string
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".md") {
			continue
		}
		name := strings.TrimSuffix(ent.Name(), ".md")
		if matchesArenaFilter(name, filter) {
			arenas = append(arenas, name)
		}
	}
	if len(arenas) == 0 {
		fmt.Fprintf(os.Stderr, "no arenas matched filter %q\n", *arenasFlag)
		os.Exit(1)
	}

	modelID := strings.TrimPrefix(strings.TrimSpace(*modelFlag), "models/")
	cacheHits, apiCalls := 0, 0
	totalItems := len(arenas) * trials
	itemIdx := 0
	isTTY := isTerminal(os.Stdout)

	for t := 1; t <= trials; t++ {
		outDir := subRoot
		if trials > 1 {
			outDir = filepath.Join(subRoot, fmt.Sprintf("trial_%d", t))
		}
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "mkdir %s: %v\n", outDir, err)
			os.Exit(1)
		}

		for _, arena := range arenas {
			itemIdx++
			prefix := fmt.Sprintf("[%d/%d] [trial %d/%d] %-30s", itemIdx, totalItems, t, trials, arena)

			promptBytes, err := os.ReadFile(filepath.Join(promptsDir, arena+".md"))
			if err != nil {
				fmt.Fprintf(os.Stderr, "read prompt %s: %v\n", arena, err)
				os.Exit(1)
			}
			promptText := string(promptBytes)
			cacheKey := sha256Hex(fmt.Sprintf("%s|%s|%s|%d|%.2f", modelID, llmsHash, sha256Hex(promptText), t, temp))
			cachePath := filepath.Join(cacheDir, cacheKey+".txt")

			var rawOut string
			if !*noCacheFlag {
				if cached, readErr := os.ReadFile(cachePath); readErr == nil && len(cached) > 0 {
					rawOut = string(cached)
					cacheHits++
					fmt.Printf("%s PASS (cached, 0s)\n", prefix)
				}
			}

			if rawOut == "" {
				tracker := newStatusTracker(os.Stdout, isTTY, prefix)
				tracker.setMessage("calling " + modelID)
				tracker.start()

				respText, callErr := client.generateWithRetryProgress(modelID, llmsText, promptText, temp, tracker)
				if callErr != nil {
					tracker.finish(fmt.Sprintf("FAIL: %v", callErr))
					if errors.Is(callErr, errDailyQuotaExhausted) {
						fmt.Fprintf(os.Stderr, "\nStopped cleanly due to daily quota limit (completed: %d cached, %d API calls).\n", cacheHits, apiCalls)
						os.Exit(2)
					}
					os.Exit(1)
				}
				apiCalls++
				rawOut = respText
				_ = os.WriteFile(cachePath, []byte(rawOut), 0o644)
				tracker.finish("PASS")
			}

			ext := ".ease"
			if arena == "05_reasoning_trace" {
				ext = ".json"
			}
			cleaned := stripMarkdownFences(rawOut)
			outPath := filepath.Join(outDir, arena+ext)
			if err := os.WriteFile(outPath, []byte(cleaned+"\n"), 0o644); err != nil {
				fmt.Fprintf(os.Stderr, "write %s: %v\n", outPath, err)
				os.Exit(1)
			}
		}
	}

	fmt.Printf("\nCollected %d arena submissions (%d cache hits, %d API calls).\n", len(arenas)*trials, cacheHits, apiCalls)

	if *gradeFlag {
		label := strings.TrimSpace(*labelFlag)
		if label == "" {
			label = modelID
		}
		fmt.Printf("\nRunning evaluation (grade.go)...\n")
		gradeStart := time.Now()
		args := []string{"run", "./tests/benchmark/grade.go", "-trials", strconv.Itoa(trials), "-label", label}
		if *arenasFlag != "" {
			args = append(args, "-arenas", *arenasFlag)
		}
		cmd := exec.Command("go", args...)
		cmd.Dir = root
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Printf("Evaluation FAIL (%s)\n", time.Since(gradeStart).Round(100*time.Millisecond))
			os.Exit(1)
		}
		fmt.Printf("Evaluation PASS (%s)\n", time.Since(gradeStart).Round(100*time.Millisecond))
	}
}

var spinnerFrames = []string{"|", "/", "-", "\\"}

type statusTracker struct {
	out            io.Writer
	isTTY          bool
	prefix         string
	started        time.Time
	mu             sync.Mutex
	message        string
	countdownFmt   string
	countdownUntil time.Time
	frameIdx       int
	lastLen        int
	stopCh         chan struct{}
	doneCh         chan struct{}
}

func isTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func newStatusTracker(out io.Writer, isTTY bool, prefix string) *statusTracker {
	return &statusTracker{
		out:     out,
		isTTY:   isTTY,
		prefix:  prefix,
		started: time.Now(),
	}
}

func (s *statusTracker) start() {
	if !s.isTTY {
		return
	}
	s.mu.Lock()
	if s.stopCh != nil {
		s.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	s.stopCh = stopCh
	s.doneCh = doneCh
	s.renderLocked()
	s.mu.Unlock()

	go func(stopCh, doneCh chan struct{}) {
		defer close(doneCh)
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				s.mu.Lock()
				s.frameIdx = (s.frameIdx + 1) % len(spinnerFrames)
				s.renderLocked()
				s.mu.Unlock()
			}
		}
	}(stopCh, doneCh)
}

func (s *statusTracker) setMessage(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.message == msg && s.countdownFmt == "" {
		return
	}
	s.message = msg
	s.countdownFmt = ""
	s.countdownUntil = time.Time{}
	if !s.isTTY {
		_, _ = fmt.Fprintf(s.out, "%s %s\n", s.prefix, msg)
		return
	}
	if s.stopCh != nil {
		s.renderLocked()
	}
}

func (s *statusTracker) setCountdown(d time.Duration, tmpl string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.message = ""
	secs := max(int(d.Round(time.Second).Seconds()), 1)
	if !s.isTTY {
		_, _ = fmt.Fprintf(s.out, "%s "+tmpl+"\n", s.prefix, secs)
		return
	}
	s.countdownFmt = tmpl
	s.countdownUntil = time.Now().Add(d)
	if s.stopCh != nil {
		s.renderLocked()
	}
}

func (s *statusTracker) clearCountdown() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.countdownFmt = ""
	s.countdownUntil = time.Time{}
}

func (s *statusTracker) renderLocked() {
	spin := spinnerFrames[s.frameIdx%len(spinnerFrames)]
	var detail string
	if s.countdownFmt != "" {
		rem := max(int(time.Until(s.countdownUntil).Round(time.Second).Seconds()), 0)
		detail = fmt.Sprintf(s.countdownFmt, rem)
	} else {
		elapsed := int(time.Since(s.started).Seconds())
		detail = fmt.Sprintf("%s (%ds elapsed)", s.message, elapsed)
	}
	line := fmt.Sprintf("%s %s %s", s.prefix, spin, detail)
	pad := ""
	if len(line) < s.lastLen {
		pad = strings.Repeat(" ", s.lastLen-len(line))
	}
	s.lastLen = len(line)
	_, _ = fmt.Fprintf(s.out, "\r%s%s", line, pad)
}

func (s *statusTracker) finish(status string) {
	s.mu.Lock()
	stopCh := s.stopCh
	doneCh := s.doneCh
	s.stopCh = nil
	s.mu.Unlock()

	if stopCh != nil {
		close(stopCh)
		<-doneCh
	}

	elapsed := time.Since(s.started).Round(100 * time.Millisecond)
	final := fmt.Sprintf("%s %s (%s)", s.prefix, status, elapsed)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isTTY {
		pad := ""
		if len(final) < s.lastLen {
			pad = strings.Repeat(" ", s.lastLen-len(final))
		}
		s.lastLen = 0
		_, _ = fmt.Fprintf(s.out, "\r%s%s\n", final, pad)
		return
	}
	_, _ = fmt.Fprintf(s.out, "%s\n", final)
}

func (c *geminiClient) sleepWithStatus(d time.Duration, tracker *statusTracker, tmpl string) {
	if d <= 0 {
		return
	}
	if tracker != nil && tmpl != "" {
		tracker.setCountdown(d, tmpl)
		defer tracker.clearCountdown()
	}
	if c.sleepFn != nil {
		c.sleepFn(d)
		return
	}
	time.Sleep(d)
}

func (c *geminiClient) waitForSlot(tracker *statusTracker) {
	if c.minSpacing <= 0 || c.lastReqAt.IsZero() {
		return
	}
	elapsed := time.Since(c.lastReqAt)
	if elapsed < c.minSpacing {
		rem := c.minSpacing - elapsed
		c.sleepWithStatus(rem, tracker, "rate-limit pacing (%ds)...")
	}
}

func (c *geminiClient) listGenerateModels() ([]geminiModelInfo, error) {
	url := fmt.Sprintf("%s/models?key=%s", strings.TrimRight(c.baseURL, "/"), c.apiKey)
	resp, err := c.httpClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed geminiListModelsResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	var out []geminiModelInfo
	for _, m := range parsed.Models {
		if slices.Contains(m.SupportedGenerationMethods, "generateContent") {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (c *geminiClient) generateWithRetry(modelID, sysPrompt, userPrompt string, temp float64) (string, error) {
	return c.generateWithRetryProgress(modelID, sysPrompt, userPrompt, temp, nil)
}

func (c *geminiClient) generateWithRetryProgress(modelID, sysPrompt, userPrompt string, temp float64, tracker *statusTracker) (string, error) {
	useSysInst := true
	sendTemp := true
	backoffs := []time.Duration{10 * time.Second, 20 * time.Second, 40 * time.Second, 60 * time.Second}
	const maxAttempts = 5

	for attempt := 0; attempt < maxAttempts; attempt++ {
		c.waitForSlot(tracker)
		if tracker != nil {
			tracker.setMessage("calling " + modelID)
		}
		c.lastReqAt = time.Now()

		reqPayload := buildGeminiRequest(sysPrompt, userPrompt, temp, useSysInst, sendTemp)
		reqBytes, err := json.Marshal(reqPayload)
		if err != nil {
			return "", err
		}

		url := fmt.Sprintf("%s/models/%s:generateContent?key=%s", strings.TrimRight(c.baseURL, "/"), modelID, c.apiKey)
		resp, err := c.httpClient.Post(url, "application/json", bytes.NewReader(reqBytes))
		if err != nil {
			if attempt < len(backoffs) {
				c.sleepWithStatus(backoffs[attempt], tracker, fmt.Sprintf("request error (attempt %d/%d) - retrying in %%ds...", attempt+1, maxAttempts))
				continue
			}
			return "", err
		}

		body, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			return "", readErr
		}

		if resp.StatusCode == http.StatusBadRequest && useSysInst && isSystemInstructionRejected(body) {
			// Gemma models may reject systemInstruction; fall back to prepending llms.txt into user content.
			useSysInst = false
			attempt--
			continue
		}
		if resp.StatusCode == http.StatusBadRequest && sendTemp && isTemperatureRejected(body) {
			// Some models reject explicit temperature; fall back to omitting it.
			sendTemp = false
			attempt--
			continue
		}

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
			if isDailyQuotaError(body) {
				return "", fmt.Errorf("%w: %s", errDailyQuotaExhausted, extractAPIErrorMessage(body))
			}
			if attempt >= len(backoffs) {
				return "", fmt.Errorf("HTTP %d after retries: %s", resp.StatusCode, extractAPIErrorMessage(body))
			}
			delay := parseRetryDelay(resp.Header.Get("Retry-After"), body, backoffs[attempt])
			c.sleepWithStatus(delay, tracker, fmt.Sprintf("HTTP %d (attempt %d/%d) - retrying in %%ds...", resp.StatusCode, attempt+1, maxAttempts))
			continue
		}

		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, extractAPIErrorMessage(body))
		}

		var parsed geminiResp
		if err := json.Unmarshal(body, &parsed); err != nil {
			return "", fmt.Errorf("decode response: %w", err)
		}
		if parsed.Error != nil {
			return "", fmt.Errorf("API error %d: %s", parsed.Error.Code, parsed.Error.Message)
		}
		if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
			return "", fmt.Errorf("empty candidates in response (finishReason=%q)", finishReasonOf(parsed))
		}
		var sb strings.Builder
		for _, p := range parsed.Candidates[0].Content.Parts {
			if p.Thought {
				continue
			}
			sb.WriteString(p.Text)
		}
		if sb.Len() == 0 {
			return "", fmt.Errorf("response contained only thought parts (finishReason=%q)", finishReasonOf(parsed))
		}
		return sb.String(), nil
	}
	return "", fmt.Errorf("exhausted retries")
}

func buildGeminiRequest(sysPrompt, userPrompt string, temp float64, useSysInst, sendTemp bool) geminiReq {
	cfg := geminiGenConfig{
		MaxOutputTokens: 16384,
	}
	if sendTemp {
		t := temp
		cfg.Temperature = &t
	}
	if useSysInst {
		return geminiReq{
			SystemInstruction: &geminiContent{Parts: []geminiPart{{Text: sysPrompt}}},
			Contents:          []geminiContent{{Role: "user", Parts: []geminiPart{{Text: userPrompt}}}},
			GenerationConfig:  cfg,
		}
	}
	combined := "=== EASE LANGUAGE SPECIFICATION (llms.txt) ===\n\n" + sysPrompt + "\n\n=== TASK ===\n\n" + userPrompt
	return geminiReq{
		Contents:         []geminiContent{{Role: "user", Parts: []geminiPart{{Text: combined}}}},
		GenerationConfig: cfg,
	}
}

func finishReasonOf(r geminiResp) string {
	if len(r.Candidates) > 0 {
		return r.Candidates[0].FinishReason
	}
	return ""
}

func isSystemInstructionRejected(body []byte) bool {
	s := strings.ToLower(string(body))
	return strings.Contains(s, "systeminstruction") || strings.Contains(s, "developer instruction is not enabled") || strings.Contains(s, "system instruction")
}

func isTemperatureRejected(body []byte) bool {
	s := strings.ToLower(string(body))
	return strings.Contains(s, "temperature")
}

func isDailyQuotaError(body []byte) bool {
	var parsed struct {
		Error *geminiAPIError `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Error != nil {
		for _, d := range parsed.Error.Details {
			for _, v := range d.Violations {
				if strings.Contains(v.QuotaId, "PerDay") || strings.Contains(v.QuotaMetric, "PerDay") {
					return true
				}
			}
		}
		msg := strings.ToLower(parsed.Error.Message)
		if strings.Contains(msg, "per day") || strings.Contains(msg, "rpd") || strings.Contains(msg, "daily") {
			return true
		}
	}
	return false
}

func parseRetryDelay(retryAfterHeader string, body []byte, fallback time.Duration) time.Duration {
	if h := strings.TrimSpace(retryAfterHeader); h != "" {
		if secs, err := strconv.Atoi(h); err == nil && secs > 0 {
			return time.Duration(secs) * time.Second
		}
	}
	var parsed struct {
		Error *geminiAPIError `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Error != nil {
		for _, d := range parsed.Error.Details {
			if d.RetryDelay != "" {
				if dur, err := time.ParseDuration(d.RetryDelay); err == nil && dur > 0 {
					return dur + time.Second
				}
			}
		}
	}
	return fallback
}

func extractAPIErrorMessage(body []byte) string {
	var parsed struct {
		Error *geminiAPIError `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Error != nil && parsed.Error.Message != "" {
		return parsed.Error.Message
	}
	s := strings.TrimSpace(string(body))
	if len(s) > 240 {
		return s[:240] + "..."
	}
	return s
}

func stripMarkdownFences(raw string) string {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	if nl := strings.IndexByte(s, '\n'); nl >= 0 {
		s = s[nl+1:]
	} else {
		return ""
	}
	if idx := strings.LastIndex(s, "```"); idx >= 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(s)
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func parseArenaFilter(raw string) map[string]bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	out := make(map[string]bool)
	for p := range strings.SplitSeq(raw, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out[p] = true
		}
	}
	return out
}

func matchesArenaFilter(name string, filter map[string]bool) bool {
	if len(filter) == 0 {
		return true
	}
	for p := range filter {
		if name == p || strings.HasPrefix(name, p+"_") || strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}
