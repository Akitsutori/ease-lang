package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const defaultModels = "unsloth/gemma-4-12b-it-GGUF:Q5_K_M,unsloth/gemma-4-E4B-it-GGUF:BF16,unsloth/gemma-4-26B-A4B-it-GGUF:UD-IQ4_XS,unsloth/Qwen3.8-27B-GGUF:UD-IQ4_XS,unsloth/Ministral-3-14B-Reasoning-2512-GGUF:Q5_K_M"

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
	MinP        *float64      `json:"min_p,omitempty"`
	MaxTokens   int           `json:"max_tokens"`
	Seed        int           `json:"seed"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// completion is one chat answer. FinishReason "stop" means the model ended on its own;
// "length" means max_tokens or the context ran out and Content is cut off.
type completion struct {
	Content      string
	FinishReason string
}

func (c completion) complete() bool { return c.FinishReason == "stop" }

func parseReasoningMode(mode string) (off bool, err error) {
	switch mode {
	case "on":
		return false, nil
	case "off":
		return true, nil
	}
	return false, fmt.Errorf("-reasoning must be on or off, got %q", mode)
}

// reasoningConfigOrExit returns whether reasoning is off and the effective thinking budget (0 when off).
func reasoningConfigOrExit(mode string, budget int) (off bool, effectiveBudget int) {
	off, err := parseReasoningMode(mode)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if off {
		return true, 0
	}
	return false, budget
}

func reasoningArgs(off bool, budget int) []string {
	if off {
		return []string{"--reasoning", "off"}
	}
	return []string{"--reasoning", "on", "--reasoning-format", "deepseek", "--reasoning-budget", strconv.Itoa(budget)}
}

// cacheIdentity keeps existing reasoning-on cache keys unchanged and separates reasoning-off answers,
// which would otherwise collide with "-budget 0" runs.
func cacheIdentity(model string, reasoningOff bool) string {
	if reasoningOff {
		return model + "|reasoning=off"
	}
	return model
}

func truncatedCell(arenas []string) string {
	if len(arenas) == 0 {
		return "0"
	}
	return fmt.Sprintf("%d: %s", len(arenas), strings.Join(arenas, ", "))
}

type modelSummary struct {
	Model       string
	Slug        string
	SummaryLine string
	Err         string
	Truncated   []string // arenas whose completion did not end with finish_reason "stop"
}

func main() {
	modelsFlag := flag.String("models", defaultModels, "comma-separated Hugging Face model specs")
	tagFlag := flag.String("tag", "iter0_baseline", "iteration tag for archiving results under tests/benchmark/results/<tag>_<ts>/")
	arenasFlag := flag.String("arenas", "", "optional comma-separated arena prefixes (e.g. 01,07)")
	trialsFlag := flag.Int("trials", 1, "number of trials per arena (1 -> temp 0.0, >1 -> temp 0.2)")
	reasoningFlag := flag.String("reasoning", "on", "llama-server --reasoning mode: on|off (off ignores -budget)")
	budgetFlag := flag.Int("budget", 512, "thinking token budget (--reasoning-budget)")
	ctxSizeFlag := flag.Int("ctx-size", 10240, "llama-server context size (-c)")
	maxTokensFlag := flag.Int("max-tokens", 2048, "max_tokens per chat completion")
	minPFlag := flag.Float64("min-p", -1, "min_p sampling parameter (-1 = server default, 0 recommended for Bonsai thinking)")
	mtpFlag := flag.Bool("mtp", false, "enable PrismML built-in MTP speculative decoding (-ngl 99 -fa on --spec-type draft-mtp --spec-draft-n-max 2)")
	kvQuantFlag := flag.String("kv-quant", "q8_0", "KV cache quantization (-ctk/-ctv)")
	portFlag := flag.Int("port", 9931, "loopback port for llama-server")
	llamaBinFlag := flag.String("llama-bin", "llama-server", "path to llama-server binary")
	hfHomeFlag := flag.String("hf-home", "", "optional HF_HOME cache directory (defaults to environment HF_HOME)")
	offlineFlag := flag.Bool("offline", true, "pass --offline to llama-server")
	noCacheFlag := flag.Bool("no-cache", false, "bypass on-disk response cache")
	gradeFlag := flag.Bool("grade", true, "run grade.go after each model")
	specFlag := flag.String("spec", "llms.txt", "spec file given to the model")
	flag.Parse()

	reasoningOff, budget := reasoningConfigOrExit(*reasoningFlag, *budgetFlag)

	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "getwd: %v\n", err)
		os.Exit(1)
	}

	llmsBytes := readSpecOrExit(root, *specFlag)
	llmsText := string(llmsBytes)
	llmsHash := sha256Hex(llmsText)

	promptsDir := filepath.Join(root, "tests", "benchmark", "prompts")
	subRoot := filepath.Join(root, "tests", "benchmark", "submissions")
	cacheDir := filepath.Join(subRoot, ".cache")
	if err = os.MkdirAll(cacheDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir cache: %v\n", err)
		os.Exit(1)
	}

	arenas, err := loadArenas(promptsDir, *arenasFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}

	trials := max(*trialsFlag, 1)
	temp := 0.0
	if trials > 1 {
		temp = 0.2
	}

	ts := time.Now().Format("20060102_150405")
	iterDir := filepath.Join(root, "tests", "benchmark", "results", fmt.Sprintf("%s_%s", slugify(*tagFlag), ts))
	if err = os.MkdirAll(iterDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir iterDir: %v\n", err)
		os.Exit(1)
	}
	_ = os.WriteFile(filepath.Join(iterDir, "llms_snapshot.txt"), llmsBytes, 0o644)

	models := splitNonEmpty(*modelsFlag)
	if len(models) == 0 {
		fmt.Fprintln(os.Stderr, "no models specified")
		os.Exit(1)
	}

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", *portFlag)
	client := &http.Client{Timeout: 300 * time.Second}
	var summaries []modelSummary

	var minP *float64
	if *minPFlag >= 0 {
		v := *minPFlag
		minP = &v
	}

	for _, model := range models {
		slug := slugify(model)
		cacheModel := cacheIdentity(model, reasoningOff)
		if minP != nil {
			cacheModel += fmt.Sprintf("|min_p=%g", *minP)
		}
		fmt.Printf("\n=== Model: %s (reasoning=%s, budget=%d, ctx=%d, offline=%v) ===\n", model, *reasoningFlag, budget, *ctxSizeFlag, *offlineFlag)

		allCached := !*noCacheFlag && areAllArenasCached(promptsDir, cacheDir, cacheModel, llmsHash, arenas, trials, budget, temp)

		var cmd *exec.Cmd
		var logFile *os.File
		if !allCached {
			logPath := filepath.Join(iterDir, slug+"_server.log")
			logFile, err = os.Create(logPath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "create server log: %v\n", err)
				summaries = append(summaries, modelSummary{Model: model, Slug: slug, Err: err.Error()})
				continue
			}

			modelFlag := "-hf"
			if strings.HasSuffix(strings.ToLower(model), ".gguf") {
				modelFlag = "-m"
			}
			serverArgs := []string{
				modelFlag, model,
				"--port", strconv.Itoa(*portFlag),
				"-c", strconv.Itoa(*ctxSizeFlag),
				"-ctk", *kvQuantFlag,
				"-ctv", *kvQuantFlag,
			}
			serverArgs = append(serverArgs, reasoningArgs(reasoningOff, budget)...)
			if *mtpFlag {
				serverArgs = append(serverArgs, "-ngl", "99", "-fa", "on", "--spec-type", "draft-mtp", "--spec-draft-n-max", "2")
			}
			if *offlineFlag {
				serverArgs = append(serverArgs, "--offline")
			}

			cmd = exec.Command(*llamaBinFlag, serverArgs...)
			cmd.Env = append(os.Environ(), "HF_HOME="+*hfHomeFlag)
			cmd.Stdout = logFile
			cmd.Stderr = logFile
			if err := cmd.Start(); err != nil {
				_ = logFile.Close()
				fmt.Fprintf(os.Stderr, "start llama-server: %v\n", err)
				summaries = append(summaries, modelSummary{Model: model, Slug: slug, Err: err.Error()})
				continue
			}

			if err := waitForHealth(cmd, baseURL, 180*time.Second); err != nil {
				stopProcess(cmd)
				_ = logFile.Close()
				fmt.Fprintf(os.Stderr, "llama-server failed for %s: %v\n", model, err)
				summaries = append(summaries, modelSummary{Model: model, Slug: slug, Err: err.Error()})
				continue
			}
		}

		truncated, modelErr := runModelArenas(client, baseURL, model, cacheModel, llmsText, llmsHash, promptsDir, subRoot, cacheDir, arenas, trials, *maxTokensFlag, budget, temp, minP, *noCacheFlag)
		if cmd != nil {
			stopProcess(cmd)
			_ = logFile.Close()
		}
		if modelErr != nil {
			fmt.Fprintf(os.Stderr, "model %s error: %v\n", model, modelErr)
			summaries = append(summaries, modelSummary{Model: model, Slug: slug, Err: modelErr.Error()})
			continue
		}

		if *gradeFlag {
			label := fmt.Sprintf("%s_%s", slugify(*tagFlag), slug)
			gradeArgs := []string{"run", "./tests/benchmark/grade.go", "-trials", strconv.Itoa(trials), "-label", label}
			if *arenasFlag != "" {
				gradeArgs = append(gradeArgs, "-arenas", *arenasFlag)
			}
			gCmd := exec.Command("go", gradeArgs...)
			gCmd.Dir = root
			gCmd.Stdout = os.Stdout
			gCmd.Stderr = os.Stderr
			if gErr := gCmd.Run(); gErr != nil {
				fmt.Fprintf(os.Stderr, "grade.go exited with %v (continuing)\n", gErr)
			}

			latestPath := filepath.Join(root, "tests", "benchmark", "results", "latest.md")
			if latestBytes, rErr := os.ReadFile(latestPath); rErr == nil {
				_ = os.WriteFile(filepath.Join(iterDir, slug+".md"), latestBytes, 0o644)
				summaries = append(summaries, modelSummary{
					Model:       model,
					Slug:        slug,
					SummaryLine: extractSummaryLine(string(latestBytes)),
					Truncated:   truncated,
				})
			} else {
				summaries = append(summaries, modelSummary{Model: model, Slug: slug, Err: "missing latest.md"})
			}
		}
	}

	writeSummaryMarkdown(iterDir, *tagFlag, llmsHash, len(llmsText), *reasoningFlag, budget, *ctxSizeFlag, trials, summaries)
	fmt.Printf("\nArchived benchmark iteration to: %s\n", iterDir)
}

func runModelArenas(
	client *http.Client,
	baseURL, model, cacheModel, llmsText, llmsHash, promptsDir, subRoot, cacheDir string,
	arenas []string,
	trials, maxTokens, budget int,
	temp float64,
	minP *float64,
	noCache bool,
) ([]string, error) {
	total := len(arenas) * trials
	idx := 0
	useSystem := true
	var truncated []string

	for t := 1; t <= trials; t++ {
		outDir := subRoot
		if trials > 1 {
			outDir = filepath.Join(subRoot, fmt.Sprintf("trial_%d", t))
		}
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return truncated, err
		}

		seed := 42 + t - 1
		for _, arena := range arenas {
			idx++
			promptBytes, err := os.ReadFile(filepath.Join(promptsDir, arena+".md"))
			if err != nil {
				return truncated, err
			}
			promptText := string(promptBytes)
			cKey := cacheKeyFor(cacheModel, llmsHash, sha256Hex(promptText), t, budget, temp)
			cPath := filepath.Join(cacheDir, "local_"+cKey+".txt")

			var rawOut string
			if !noCache {
				if cached, rErr := os.ReadFile(cPath); rErr == nil && len(cached) > 0 {
					rawOut = string(cached)
					fmt.Printf("[%d/%d] [trial %d/%d] %-30s CACHED\n", idx, total, t, trials, arena)
				}
			}

			if rawOut == "" {
				start := time.Now()
				resp, sysSupported, callErr := callCompletion(client, baseURL, model, llmsText, promptText, temp, minP, maxTokens+budget, seed, useSystem)
				if callErr != nil {
					return truncated, fmt.Errorf("%s: %w", arena, callErr)
				}
				useSystem = sysSupported
				rawOut = resp.Content
				elapsed := time.Since(start).Round(100 * time.Millisecond)
				if resp.complete() {
					_ = os.WriteFile(cPath, []byte(rawOut), 0o644)
					fmt.Printf("[%d/%d] [trial %d/%d] %-30s DONE (%s)\n", idx, total, t, trials, arena, elapsed)
				} else {
					// Not cached, so a rerun with more tokens retries it; still graded, but listed in summary.md.
					truncated = append(truncated, arena)
					fmt.Printf("[%d/%d] [trial %d/%d] %-30s TRUNCATED finish_reason=%q (%s)\n", idx, total, t, trials, arena, resp.FinishReason, elapsed)
				}
			}

			ext := ".ease"
			expectedLang := "ease"
			if arena == "05_reasoning_trace" {
				ext = ".json"
				expectedLang = "json"
			}
			cleaned := extractFencedOrRaw(rawOut, expectedLang)
			outPath := filepath.Join(outDir, arena+ext)
			if err := os.WriteFile(outPath, []byte(cleaned+"\n"), 0o644); err != nil {
				return truncated, err
			}
		}
	}
	return truncated, nil
}

func callCompletion(client *http.Client, baseURL, model, llmsText, promptText string, temp float64, minP *float64, maxTokens, seed int, useSystem bool) (completion, bool, error) {
	buildMessages := func(sys bool) []chatMessage {
		if sys {
			return []chatMessage{
				{Role: "system", Content: llmsText},
				{Role: "user", Content: promptText},
			}
		}
		combined := "=== EASE LANGUAGE SPECIFICATION (llms.txt) ===\n\n" + llmsText + "\n\n=== TASK ===\n\n" + promptText
		return []chatMessage{{Role: "user", Content: combined}}
	}

	for range 2 {
		payload := chatRequest{
			Model:       model,
			Messages:    buildMessages(useSystem),
			Temperature: temp,
			MinP:        minP,
			MaxTokens:   maxTokens,
			Seed:        seed,
		}
		rawReq, err := json.Marshal(payload)
		if err != nil {
			return completion{}, useSystem, err
		}
		resp, err := client.Post(baseURL+"/v1/chat/completions", "application/json", bytes.NewReader(rawReq))
		if err != nil {
			return completion{}, useSystem, err
		}
		body, rErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if rErr != nil {
			return completion{}, useSystem, rErr
		}
		if resp.StatusCode == http.StatusBadRequest && useSystem && strings.Contains(strings.ToLower(string(body)), "system") {
			useSystem = false
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return completion{}, useSystem, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		var parsed chatResponse
		if err := json.Unmarshal(body, &parsed); err != nil {
			return completion{}, useSystem, err
		}
		if parsed.Error != nil {
			return completion{}, useSystem, fmt.Errorf("API error: %s", parsed.Error.Message)
		}
		if len(parsed.Choices) == 0 {
			return completion{}, useSystem, fmt.Errorf("empty choices")
		}
		choice := parsed.Choices[0]
		return completion{Content: choice.Message.Content, FinishReason: choice.FinishReason}, useSystem, nil
	}
	return completion{}, useSystem, fmt.Errorf("completion failed after fallback")
}

func waitForHealth(cmd *exec.Cmd, baseURL string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 2 * time.Second}
	for time.Now().Before(deadline) {
		if cmd.ProcessState != nil && cmd.ProcessState.Exited() {
			return fmt.Errorf("llama-server exited early")
		}
		resp, err := client.Get(baseURL + "/health")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(1 * time.Second)
	}
	return fmt.Errorf("timed out waiting for %s/health after %s", baseURL, timeout)
}

func stopProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
}

func longestMatch(re *regexp.Regexp, raw string) string {
	best := ""
	for _, m := range re.FindAllStringSubmatch(raw, -1) {
		if len(m) == 2 {
			cand := strings.TrimSpace(m[1])
			if len(cand) > len(best) {
				best = cand
			}
		}
	}
	return best
}

func extractFencedOrRaw(raw, lang string) string {
	reLang := regexp.MustCompile(`(?is)` + "```" + regexp.QuoteMeta(lang) + `\s*\r?\n(.*?)` + "```")
	if best := longestMatch(reLang, raw); best != "" {
		return best
	}
	reAny := regexp.MustCompile(`(?s)` + "```" + `[a-zA-Z0-9_-]*\s*\r?\n(.*?)` + "```")
	if best := longestMatch(reAny, raw); best != "" {
		return best
	}
	trimmed := strings.TrimSpace(raw)
	if lang == "json" {
		start := strings.IndexByte(trimmed, '{')
		end := strings.LastIndexByte(trimmed, '}')
		if start >= 0 && end > start {
			return trimmed[start : end+1]
		}
	}
	return trimmed
}

func extractSummaryLine(md string) string {
	for line := range strings.SplitSeq(md, "\n") {
		if strings.HasPrefix(line, "- `Check@1`:") {
			return strings.TrimPrefix(line, "- ")
		}
	}
	return "-"
}

func writeSummaryMarkdown(iterDir, tag, llmsHash string, llmsChars int, reasoning string, budget, ctxSize, trials int, summaries []modelSummary) {
	var b strings.Builder
	fmt.Fprintf(&b, "# Ease `llms.txt` Local Benchmark Summary (`%s`)\n\n", tag)
	fmt.Fprintf(&b, "- `llms_sha=%s` | `chars=%d` | `reasoning=%s` | `budget=%d` | `ctx=%d` | `trials=%d`\n\n", llmsHash, llmsChars, reasoning, budget, ctxSize, trials)
	b.WriteString("| Model | Scorecard | Summary | Truncated |\n")
	b.WriteString("|---|---|---|---|\n")
	for _, s := range summaries {
		if s.Err != "" {
			fmt.Fprintf(&b, "| `%s` | - | ERROR: %s | - |\n", s.Model, strings.ReplaceAll(s.Err, "|", "/"))
			continue
		}
		fmt.Fprintf(&b, "| `%s` | [%s.md](%s.md) | %s | %s |\n", s.Model, s.Slug, s.Slug, s.SummaryLine, truncatedCell(s.Truncated))
	}
	_ = os.WriteFile(filepath.Join(iterDir, "summary.md"), []byte(b.String()), 0o644)
}

func loadArenas(promptsDir, arenasFlag string) ([]string, error) {
	entries, err := os.ReadDir(promptsDir)
	if err != nil {
		return nil, fmt.Errorf("readdir prompts: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	filter := parseArenaFilter(arenasFlag)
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
		return nil, fmt.Errorf("no arenas matched filter %q", arenasFlag)
	}
	return arenas, nil
}

func cacheKeyFor(model, llmsHash, promptHash string, trial, budget int, temp float64) string {
	base := fmt.Sprintf("%s|%s|%s|%d|%d|%.2f", model, llmsHash, promptHash, trial, budget, temp)
	return sha256Hex(base)
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func slugify(s string) string {
	re := regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
	return strings.Trim(re.ReplaceAllString(s, "_"), "_")
}

func splitNonEmpty(raw string) []string {
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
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

func areAllArenasCached(promptsDir, cacheDir, cacheModel, llmsHash string, arenas []string, trials, budget int, temp float64) bool {
	for t := 1; t <= trials; t++ {
		for _, arena := range arenas {
			pBytes, rErr := os.ReadFile(filepath.Join(promptsDir, arena+".md"))
			if rErr != nil {
				return false
			}
			cPath := filepath.Join(cacheDir, "local_"+cacheKeyFor(cacheModel, llmsHash, sha256Hex(string(pBytes)), t, budget, temp)+".txt")
			if info, sErr := os.Stat(cPath); sErr != nil || info.Size() == 0 {
				return false
			}
		}
	}
	return true
}

func readSpecOrExit(root, rawSpec string) []byte {
	specPath := rawSpec
	if !filepath.IsAbs(specPath) {
		specPath = filepath.Join(root, specPath)
	}
	b, err := os.ReadFile(specPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read spec %s: %v\n", specPath, err)
		os.Exit(1)
	}
	const maxSpecChars = 16000
	if len(b) >= maxSpecChars {
		fmt.Fprintf(os.Stderr, "spec %s exceeds character budget: %d chars (must be < %d)\n", specPath, len(b), maxSpecChars)
		os.Exit(1)
	}
	return b
}
