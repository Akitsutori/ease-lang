package llama

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Sampling holds the per-request generation settings.
type Sampling struct {
	Temperature float64  `json:"temperature"`
	TopP        *float64 `json:"top_p,omitempty"`
	TopK        *int     `json:"top_k,omitempty"`
	MinP        *float64 `json:"min_p,omitempty"`
	MaxTokens   int      `json:"max_tokens"`
	Seed        int      `json:"seed"`
}

// Completion is one chat answer. FinishReason "stop" means the model ended on its own.
type Completion struct {
	Content          string
	FinishReason     string
	PromptTokens     int
	CompletionTokens int
	Seconds          float64
}

// Complete reports whether the model ended on its own rather than hitting a limit.
func (c Completion) Complete() bool { return c.FinishReason == "stop" }

// Client calls one llama-server.
type Client struct {
	URL  string
	HTTP *http.Client
}

// Message is one chat turn.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Messages places the spec as system message, or in front of the task in the user message.
func Messages(spec, task string, specAsSystem bool) []Message {
	if specAsSystem {
		return []Message{{Role: "system", Content: spec}, {Role: "user", Content: task}}
	}
	return []Message{{Role: "user", Content: spec + "\n\n" + task}}
}

type chatResponse struct {
	Choices []struct {
		Message      Message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// Chat sends one chat completion.
func (c Client) Chat(msgs []Message, s Sampling) (Completion, error) {
	body := struct {
		Messages []Message `json:"messages"`
		Sampling
	}{msgs, s}
	start := time.Now()
	var parsed chatResponse
	if err := c.postJSON("/v1/chat/completions", body, &parsed); err != nil {
		return Completion{}, err
	}
	if len(parsed.Choices) == 0 {
		return Completion{}, fmt.Errorf("empty choices")
	}
	ch := parsed.Choices[0]
	return Completion{
		Content:          ch.Message.Content,
		FinishReason:     ch.FinishReason,
		PromptTokens:     parsed.Usage.PromptTokens,
		CompletionTokens: parsed.Usage.CompletionTokens,
		Seconds:          time.Since(start).Seconds(),
	}, nil
}

// CountTokens returns the token count of text in the loaded model's tokenizer.
func (c Client) CountTokens(text string) (int, error) {
	var parsed struct {
		Tokens []json.RawMessage `json:"tokens"`
	}
	if err := c.postJSON("/tokenize", map[string]string{"content": text}, &parsed); err != nil {
		return 0, err
	}
	return len(parsed.Tokens), nil
}

func (c Client) postJSON(path string, payload, out any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Post(c.URL+path, "application/json", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.Unmarshal(body, out)
}
