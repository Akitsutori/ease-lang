// Command llmturn sends one chat turn (system/user/messages JSON) to a running llama-server
// OpenAI-compatible endpoint, logs full metrics + raw reply, and optionally extracts ```ease
// code to an output file.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"ease-lang/tests/benchmark/llama"
)

type turnRequest struct {
	Messages []llama.Message `json:"messages"`
}

type chatReq struct {
	Messages    []llama.Message `json:"messages"`
	Temperature float64         `json:"temperature"`
	MaxTokens   int             `json:"max_tokens"`
	Seed        int             `json:"seed"`
}

type chatResp struct {
	Choices []struct {
		Message struct {
			Role             string `json:"role"`
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

type turnLog struct {
	Turn             string  `json:"turn"`
	URL              string  `json:"url"`
	FinishReason     string  `json:"finish_reason"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	Seconds          float64 `json:"seconds"`
	TokensPerSec     float64 `json:"tokens_per_sec"`
	Reasoning        string  `json:"reasoning,omitempty"`
	Content          string  `json:"content"`
	ExtractedPath    string  `json:"extracted_path,omitempty"`
}

func main() {
	url := flag.String("url", "http://127.0.0.1:9931", "llama-server base URL")
	reqPath := flag.String("req", "", "JSON file with {\"messages\": [...]}")
	outCode := flag.String("out", "", "optional path to write extracted ```ease code")
	logPath := flag.String("log", "", "optional path to write turn JSON log")
	temp := flag.Float64("temp", 0.2, "temperature")
	maxTokens := flag.Int("max-tokens", 6144, "max completion tokens")
	seed := flag.Int("seed", 42, "seed")
	timeoutSec := flag.Int("timeout", 300, "HTTP timeout in seconds")
	flag.Parse()

	if *reqPath == "" {
		fmt.Fprintln(os.Stderr, "usage: llmturn -req messages.json [-out file.ease] [-log turn.json]")
		os.Exit(2)
	}
	rawReq, err := os.ReadFile(*reqPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read req: %v\n", err)
		os.Exit(1)
	}
	var tr turnRequest
	if err := json.Unmarshal(rawReq, &tr); err != nil {
		fmt.Fprintf(os.Stderr, "parse req: %v\n", err)
		os.Exit(1)
	}
	body, err := json.Marshal(chatReq{
		Messages:    tr.Messages,
		Temperature: *temp,
		MaxTokens:   *maxTokens,
		Seed:        *seed,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "marshal body: %v\n", err)
		os.Exit(1)
	}

	client := &http.Client{Timeout: time.Duration(*timeoutSec) * time.Second}
	start := time.Now()
	resp, err := client.Post(*url+"/v1/chat/completions", "application/json", bytes.NewReader(body))
	if err != nil {
		fmt.Fprintf(os.Stderr, "POST chat/completions: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read resp: %v\n", err)
		os.Exit(1)
	}
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(os.Stderr, "HTTP %d: %s\n", resp.StatusCode, string(respBody))
		os.Exit(1)
	}
	var parsed chatResp
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		fmt.Fprintf(os.Stderr, "parse resp: %v\n", err)
		os.Exit(1)
	}
	if len(parsed.Choices) == 0 {
		fmt.Fprintln(os.Stderr, "empty choices")
		os.Exit(1)
	}
	ch := parsed.Choices[0]
	secs := time.Since(start).Seconds()
	tps := 0.0
	if secs > 0 {
		tps = float64(parsed.Usage.CompletionTokens) / secs
	}
	if *outCode != "" {
		code := llama.ExtractCode(ch.Message.Content)
		if err := os.MkdirAll(filepath.Dir(*outCode), 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "mkdir out: %v\n", err)
			os.Exit(1)
		}
		if err := os.WriteFile(*outCode, []byte(code+"\n"), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write out: %v\n", err)
			os.Exit(1)
		}
	}
	if *logPath != "" {
		if err := os.MkdirAll(filepath.Dir(*logPath), 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "mkdir log: %v\n", err)
			os.Exit(1)
		}
		entry := turnLog{
			Turn:             filepath.Base(*logPath),
			URL:              *url,
			FinishReason:     ch.FinishReason,
			PromptTokens:     parsed.Usage.PromptTokens,
			CompletionTokens: parsed.Usage.CompletionTokens,
			Seconds:          secs,
			TokensPerSec:     tps,
			Reasoning:        ch.Message.ReasoningContent,
			Content:          ch.Message.Content,
			ExtractedPath:    *outCode,
		}
		rawLog, _ := json.MarshalIndent(entry, "", "  ")
		_ = os.WriteFile(*logPath, rawLog, 0o644)
	}
	fmt.Printf("finish=%s prompt_tok=%d comp_tok=%d secs=%.2f tps=%.1f out=%s\n",
		ch.FinishReason, parsed.Usage.PromptTokens, parsed.Usage.CompletionTokens, secs, tps, *outCode)
	if *outCode == "" {
		fmt.Println("--- CONTENT ---")
		fmt.Println(ch.Message.Content)
	}
}
