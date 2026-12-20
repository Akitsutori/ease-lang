// Command microrun measures one local model + llama.cpp configuration + spec file on the
// micro tasks and writes a JSON result. With -reference it grades the reference solutions
// instead and needs no model.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"ease-lang/tests/benchmark/llama"
)

type options struct {
	server       llama.ServerConfig
	sampling     llama.Sampling
	specPath     string
	specAsSystem bool
	tasksDir     string
	filter       string
	trials       int
	outPath      string
	reference    bool
	regrade      string
	gradeTimeout time.Duration
}

func parseFlags() options {
	var o options
	var topP, minP float64
	var topK int
	var reasoning string
	flag.StringVar(&o.server.Model, "model", "unsloth/gemma-4-26B-A4B-it-GGUF:UD-IQ4_XS", "Hugging Face model spec")
	flag.StringVar(&o.server.Bin, "llama-bin", "llama-server", "llama-server executable")
	flag.StringVar(&o.server.HFHome, "hf-home", "", "optional HF_HOME model cache")
	flag.IntVar(&o.server.Port, "port", 9931, "loopback port")
	flag.IntVar(&o.server.CtxSize, "ctx-size", 32768, "context size (-c)")
	flag.StringVar(&o.server.KVQuant, "kv-quant", "q8_0", "KV cache quantization")
	flag.StringVar(&reasoning, "reasoning", "off", "on|off")
	flag.IntVar(&o.server.Budget, "budget", 512, "thinking budget when -reasoning on")
	flag.IntVar(&o.server.GPULayers, "ngl", -1, "GPU layers (-1 = llama-server default)")
	flag.BoolVar(&o.server.MTP, "mtp", false, "enable PrismML built-in MTP speculative decoding (-fa on --spec-type draft-mtp --spec-draft-n-max 2)")
	flag.BoolVar(&o.server.Offline, "offline", true, "pass --offline")
	flag.Float64Var(&o.sampling.Temperature, "temp", 0.2, "temperature")
	flag.Float64Var(&topP, "top-p", -1, "top-p (-1 = server default)")
	flag.IntVar(&topK, "top-k", -1, "top-k (-1 = server default)")
	flag.Float64Var(&minP, "min-p", -1, "min-p (-1 = server default)")
	flag.IntVar(&o.sampling.MaxTokens, "max-tokens", 4096, "max_tokens per answer")
	flag.StringVar(&o.specPath, "spec", "llms.txt", "spec file given to the model")
	flag.BoolVar(&o.specAsSystem, "spec-system", true, "spec as system message (false: in front of the task)")
	flag.StringVar(&o.tasksDir, "tasks", filepath.Join("tests", "benchmark", "micro", "tasks"), "task directory")
	flag.StringVar(&o.filter, "only", "", "comma-separated task id prefixes")
	flag.IntVar(&o.trials, "trials", 3, "answers per task (seed 1..n)")
	flag.StringVar(&o.outPath, "out", "", "JSON result path (default: tests/benchmark/results/micro_<ts>.json)")
	flag.BoolVar(&o.reference, "reference", false, "grade reference solutions, no model")
	flag.StringVar(&o.regrade, "regrade", "", "re-grade the answers stored in this result JSON, no model")
	flag.DurationVar(&o.gradeTimeout, "grade-timeout", 20*time.Second, "time limit per ease check/test")
	flag.Parse()

	o.server.ReasoningOff = reasoning == "off"
	if reasoning != "on" && reasoning != "off" {
		fail(fmt.Errorf("-reasoning must be on or off, got %q", reasoning))
	}
	o.sampling.TopP = optionalFloat(topP)
	o.sampling.MinP = optionalFloat(minP)
	if topK >= 0 {
		o.sampling.TopK = &topK
	}
	return o
}

func optionalFloat(v float64) *float64 {
	if v < 0 {
		return nil
	}
	return &v
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "microrun:", err)
	os.Exit(1)
}

func main() {
	o := parseFlags()
	root, err := os.Getwd()
	if err != nil {
		fail(err)
	}
	tasks, err := loadTasks(o.tasksDir, o.filter)
	if err != nil {
		fail(err)
	}
	workDir, err := os.MkdirTemp("", "microrun-")
	if err != nil {
		fail(err)
	}
	defer func() { _ = os.RemoveAll(workDir) }()
	easeExe, err := buildEase(root, workDir)
	if err != nil {
		fail(err)
	}
	g := grader{easeExe: easeExe, workDir: workDir, timeout: o.gradeTimeout}

	res, err := produce(o, tasks, g, workDir)
	if err != nil {
		fail(err)
	}
	writeResult(o, res)
}

func produce(o options, tasks []task, g grader, workDir string) (result, error) {
	switch {
	case o.reference:
		return gradeReferences(tasks, g), nil
	case o.regrade != "":
		return regrade(o.regrade, tasks, g)
	default:
		return runModel(o, tasks, g, workDir)
	}
}

func writeResult(o options, res result) {
	path := o.outPath
	if path == "" {
		path = filepath.Join("tests", "benchmark", "results", "micro_"+time.Now().Format("20060102_150405")+".json")
	}
	raw, _ := json.MarshalIndent(res, "", "  ")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("check %d/%d  pass %d/%d  truncated %d  -> %s\n",
		res.Summary.Check, res.Summary.Total, res.Summary.Pass, res.Summary.Total, res.Summary.Truncated, path)
}
