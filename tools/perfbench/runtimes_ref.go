package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func runSubprocessJSON(runtimeName, bin string, args []string, timeout time.Duration) benchResult {
	res := benchResult{Runtime: runtimeName}
	if bin == "" {
		res.Status = "SKIP"
		res.Note = "not found on PATH"
		return res
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		res.Status = "TIMEOUT"
		res.Note = fmt.Sprintf(">%ds", int(timeout.Seconds()))
		return res
	}
	if err != nil {
		res.Status = "ERROR"
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		res.Note = firstLine(msg)
		return res
	}
	var parsed nodeJSONOutput
	if jErr := json.Unmarshal(stdout.Bytes(), &parsed); jErr != nil {
		res.Status = "ERROR"
		res.Note = "bad JSON: " + jErr.Error()
		return res
	}
	res.Status = "OK"
	res.CompileMs = parsed.CompileMs
	res.ExecSamplesMs = parsed.ExecSamplesMs
	res.TotalSamplesMs = parsed.TotalSamplesMs
	res.Output = strings.TrimSpace(parsed.Output)
	if parsed.PeakRssMB > 0 {
		res.MemNote = fmt.Sprintf("rss %.1f MB", parsed.PeakRssMB)
	}
	return res
}

func runNodeJS(nodePath, scriptPath, workloadID, wadPath string, warmup, runs int, timeout time.Duration) benchResult {
	args := []string{scriptPath, workloadID, wadPath, strconv.Itoa(warmup), strconv.Itoa(runs)}
	return runSubprocessJSON("node-js", nodePath, args, timeout)
}

func runPython3(pythonPath, scriptPath, workloadID, wadPath string, warmup, runs int, timeout time.Duration) benchResult {
	args := []string{scriptPath, workloadID, wadPath, strconv.Itoa(warmup), strconv.Itoa(runs)}
	return runSubprocessJSON("python3", pythonPath, args, timeout)
}

func runGoNative(goBinPath, workloadID, wadPath string, warmup, runs int, timeout time.Duration) benchResult {
	args := []string{workloadID, wadPath, strconv.Itoa(warmup), strconv.Itoa(runs)}
	res := runSubprocessJSON("go-native", goBinPath, args, timeout)
	if res.Status == "OK" && res.MemNote != "" {
		res.MemNote = strings.Replace(res.MemNote, "rss ", "sys ", 1)
	}
	return res
}
