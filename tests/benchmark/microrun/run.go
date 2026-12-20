package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"ease-lang/tests/benchmark/llama"
)

type attempt struct {
	Task             string  `json:"task"`
	Trial            int     `json:"trial"`
	FinishReason     string  `json:"finish_reason,omitempty"`
	Truncated        bool    `json:"truncated"`
	CompletionTokens int     `json:"completion_tokens,omitempty"`
	Seconds          float64 `json:"seconds,omitempty"`
	gradeResult
	Code string `json:"code"`
}

type summary struct {
	Total     int `json:"total"`
	Check     int `json:"check"`
	Pass      int `json:"pass"`
	Truncated int `json:"truncated"`
}

type result struct {
	Model        string    `json:"model,omitempty"`
	ServerArgs   []string  `json:"server_args,omitempty"`
	Sampling     any       `json:"sampling,omitempty"`
	Spec         string    `json:"spec,omitempty"`
	SpecBytes    int       `json:"spec_bytes,omitempty"`
	SpecTokens   int       `json:"spec_tokens,omitempty"`
	SpecAsSystem bool      `json:"spec_as_system"`
	VRAMMiB      int       `json:"vram_mib,omitempty"`
	Attempts     []attempt `json:"attempts"`
	Summary      summary   `json:"summary"`
}

func (r *result) add(a attempt) {
	r.Attempts = append(r.Attempts, a)
	r.Summary.Total++
	if a.Check {
		r.Summary.Check++
	}
	if a.Pass {
		r.Summary.Pass++
	}
	if a.Truncated {
		r.Summary.Truncated++
	}
}

func gradeReferences(tasks []task, g grader) result {
	var res result
	for _, t := range tasks {
		res.add(attempt{Task: t.ID, Trial: 1, gradeResult: g.grade(t.ID, t.Reference, t.HiddenTest), Code: t.Reference})
	}
	return res
}

// regrade re-scores stored answers with the current grader and tasks.
func regrade(path string, tasks []task, g grader) (result, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return result{}, err
	}
	var old result
	if err := json.Unmarshal(raw, &old); err != nil {
		return result{}, err
	}
	byID := map[string]task{}
	for _, t := range tasks {
		byID[t.ID] = t
	}
	res := old
	res.Attempts, res.Summary = nil, summary{}
	for _, a := range old.Attempts {
		t, ok := byID[a.Task]
		if !ok {
			return res, fmt.Errorf("task %s not found", a.Task)
		}
		a.gradeResult = g.grade(fmt.Sprintf("%s_t%d", a.Task, a.Trial), a.Code, t.HiddenTest)
		res.add(a)
	}
	return res, nil
}

func runModel(o options, tasks []task, g grader, workDir string) (result, error) {
	spec, err := os.ReadFile(o.specPath)
	if err != nil {
		return result{}, err
	}
	o.server.LogPath = filepath.Join(workDir, "llama-server.log")
	srv, err := llama.Start(o.server, 300*time.Second)
	if err != nil {
		return result{}, err
	}
	defer srv.Stop()

	client := llama.Client{URL: srv.URL, HTTP: &http.Client{Timeout: 10 * time.Minute}}
	res := result{Model: o.server.Model, ServerArgs: o.server.Args(), Sampling: o.sampling,
		Spec: o.specPath, SpecBytes: len(spec), SpecAsSystem: o.specAsSystem}
	if res.SpecTokens, err = client.CountTokens(string(spec)); err != nil {
		return res, err
	}
	res.VRAMMiB, _ = llama.UsedVRAMMiB()
	for _, t := range tasks {
		for trial := 1; trial <= o.trials; trial++ {
			a, err := ask(client, o, string(spec), t, trial, g)
			if err != nil {
				return res, fmt.Errorf("%s trial %d: %w", t.ID, trial, err)
			}
			res.add(a)
			fmt.Printf("%-28s t%d check=%-5v pass=%-5v %s %.1fs\n", t.ID, trial, a.Check, a.Pass, a.FinishReason, a.Seconds)
		}
	}
	return res, nil
}

func ask(client llama.Client, o options, spec string, t task, trial int, g grader) (attempt, error) {
	s := o.sampling
	s.Seed = trial
	c, err := client.Chat(llama.Messages(spec, t.Prompt, o.specAsSystem), s)
	if err != nil {
		return attempt{}, err
	}
	code := llama.ExtractCode(c.Content)
	return attempt{
		Task: t.ID, Trial: trial, FinishReason: c.FinishReason, Truncated: !c.Complete(),
		CompletionTokens: c.CompletionTokens, Seconds: c.Seconds,
		gradeResult: g.grade(fmt.Sprintf("%s_t%d", t.ID, trial), code, t.HiddenTest), Code: code,
	}, nil
}
