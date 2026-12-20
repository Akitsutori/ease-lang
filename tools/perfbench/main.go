package main

import (
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

var errTimeout = errors.New("timeout")

type benchResult struct {
	Runtime        string
	Status         string // "OK", "TIMEOUT", "SKIP", "ERROR"
	CompileMs      float64
	ExecSamplesMs  []float64
	TotalSamplesMs []float64
	Output         string
	PeakRssMB      float64
	MemNote        string
	Note           string
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	cp := make([]float64, len(xs))
	copy(cp, xs)
	sort.Float64s(cp)
	m := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[m]
	}
	return (cp[m-1] + cp[m]) / 2
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexAny(s, "\r\n"); idx != -1 {
		return s[:idx]
	}
	return s
}

// generateSyntheticWAD writes a deterministic 4,196,020-byte synthetic WAD file:
// - 12-byte header ("IWAD", numLumps=100 LE, dirOffset=4194420 LE)
// - 4,194,408-byte body with deterministic byte pattern
// - 1,600-byte directory (100 entries x 16 bytes each) at offset 4,194,420
func generateSyntheticWAD(path string) error {
	const (
		totalSize = 4_196_020
		numLumps  = 100
		dirSize   = numLumps * 16
		dirOffset = totalSize - dirSize // 4,194,420
	)
	buf := make([]byte, totalSize)
	copy(buf[0:4], "IWAD")
	binary.LittleEndian.PutUint32(buf[4:8], numLumps)
	binary.LittleEndian.PutUint32(buf[8:12], dirOffset)
	for i := 12; i < dirOffset; i++ {
		buf[i] = byte((i*13 + 7) % 256)
	}
	for i := range numLumps {
		base := dirOffset + i*16
		filepos := uint32(12 + i*1024)
		lsize := uint32(256 + (i*37)%512)
		binary.LittleEndian.PutUint32(buf[base:base+4], filepos)
		binary.LittleEndian.PutUint32(buf[base+4:base+8], lsize)
		name := fmt.Sprintf("LUMP%04d", i)
		copy(buf[base+8:base+16], name)
	}
	return os.WriteFile(path, buf, 0o644)
}

func findPython3() string {
	for _, name := range []string{"python3", "python"} {
		if p, err := exec.LookPath(name); err == nil {
			out, oErr := exec.Command(p, "--version").CombinedOutput()
			if oErr == nil && strings.HasPrefix(string(out), "Python 3") {
				return p
			}
		}
	}
	return ""
}

func formatMs(v float64) string {
	if v < 1.0 {
		return fmt.Sprintf("%.3f", v)
	}
	if v < 10.0 {
		return fmt.Sprintf("%.2f", v)
	}
	if v < 100.0 {
		return fmt.Sprintf("%.1f", v)
	}
	return fmt.Sprintf("%.0f", v)
}

func formatRatio(val, base float64) string {
	if base <= 0 {
		return "-"
	}
	r := val / base
	if r < 10.0 {
		return fmt.Sprintf("%.2fx", r)
	}
	if r < 100.0 {
		return fmt.Sprintf("%.1fx", r)
	}
	return fmt.Sprintf("%.0fx", r)
}

func printWorkloadTable(id, desc, wantChecksum string, rGo benchResult, results []benchResult, easeNodeBaselineRssMB float64, haveEaseNodeBaseline bool) {
	fmt.Printf("## %s (checksum: `%s`)\n\n", id, wantChecksum)
	fmt.Printf("%s\n\n", desc)
	fmt.Printf("| Runtime | Status | Warm Exec (ms) | Compile/Init (ms) | Total Wall (ms) | vs go-native | Memory / Notes |\n")
	fmt.Printf("| :--- | :--- | ---: | ---: | ---: | ---: | :--- |\n")

	baseExec := median(rGo.ExecSamplesMs)
	for _, r := range results {
		if r.Status != "OK" {
			fmt.Printf("| `%s` | %s | - | - | - | - | %s |\n", r.Runtime, r.Status, r.Note)
			continue
		}
		execMed := median(r.ExecSamplesMs)
		totWall := execMed + r.CompileMs
		compileStr := "-"
		if r.CompileMs > 0 {
			compileStr = formatMs(r.CompileMs)
		}
		ratioStr := formatRatio(execMed, baseExec)
		if r.Runtime == "go-native" {
			ratioStr = "1.00x"
		}
		memNote := r.MemNote
		if r.Runtime == "ease-node" && haveEaseNodeBaseline && r.PeakRssMB > 0 {
			delta := r.PeakRssMB - easeNodeBaselineRssMB
			memNote = fmt.Sprintf("rss %.1f MB (%+.1f MB)", r.PeakRssMB, delta)
		}
		fmt.Printf("| `%s` | %s | %s | %s | %s | %s | %s |\n",
			r.Runtime, r.Status, formatMs(execMed), compileStr, formatMs(totWall), ratioStr, memNote)
	}
	fmt.Println()
}

func printBottleneckSummary(workloadOrder []string, allResults map[string][]benchResult) {
	fmt.Printf("## Objective Bottleneck Summary\n\n")
	for _, id := range workloadOrder {
		results := allResults[id]
		var goMed, wazeroMed, nodeWasmMed, interpMed float64
		var interpStatus string
		for _, r := range results {
			switch r.Runtime {
			case "go-native":
				goMed = median(r.ExecSamplesMs)
			case "ease-wazero":
				if r.Status == "OK" {
					wazeroMed = median(r.ExecSamplesMs)
				}
			case "ease-node":
				if r.Status == "OK" {
					nodeWasmMed = median(r.ExecSamplesMs)
				}
			case "ease-interp":
				interpStatus = r.Status
				if r.Status == "OK" {
					interpMed = median(r.ExecSamplesMs)
				}
			}
		}
		if goMed <= 0 {
			continue
		}
		parts := []string{}
		if nodeWasmMed > 0 {
			parts = append(parts, fmt.Sprintf("`ease-node` %s (%s ms)", formatRatio(nodeWasmMed, goMed), formatMs(nodeWasmMed)))
		}
		if wazeroMed > 0 {
			parts = append(parts, fmt.Sprintf("`ease-wazero` %s (%s ms)", formatRatio(wazeroMed, goMed), formatMs(wazeroMed)))
		}
		if interpStatus == "TIMEOUT" {
			parts = append(parts, "`ease-interp` TIMEOUT")
		} else if interpMed > 0 {
			parts = append(parts, fmt.Sprintf("`ease-interp` %s (%s ms)", formatRatio(interpMed, goMed), formatMs(interpMed)))
		}
		fmt.Printf("- **`%s`**: `go-native` %s ms; %s\n", id, formatMs(goMed), strings.Join(parts, ", "))
	}
}

func printBenchHeader(warmup, runs, timeoutSec int, nodePath, pythonPath string) {
	fmt.Printf("# Ease Multi-Runtime WASM Performance Benchmark\n\n")
	fmt.Printf("- **Host**: `%s/%s`, %d CPUs, Go `%s`\n", runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), runtime.Version())
	fmt.Printf("- **Methodology**: %d warmup + %d timed iterations per runtime/workload, timeout %ds\n", warmup, runs, timeoutSec)
	if nodePath != "" {
		if out, nErr := exec.Command(nodePath, "--version").Output(); nErr == nil {
			fmt.Printf("- **Node.js**: `%s` (%s)\n", strings.TrimSpace(string(out)), nodePath)
		}
	} else {
		fmt.Printf("- **Node.js**: not installed (ease-node, node-js skipped)\n")
	}
	if pythonPath != "" {
		if out, pErr := exec.Command(pythonPath, "--version").CombinedOutput(); pErr == nil {
			fmt.Printf("- **Python**: `%s` (%s)\n", strings.TrimSpace(string(out)), pythonPath)
		}
	} else {
		fmt.Printf("- **Python**: not installed (python3 skipped)\n")
	}
	fmt.Println()
}

func main() {
	warmup := flag.Int("warmup", 1, "warmup iterations per runtime/workload")
	runs := flag.Int("runs", 5, "timed iterations per runtime/workload")
	timeoutSec := flag.Int("timeout", 60, "per-run timeout in seconds")
	filterWorkload := flag.String("workload", "", "optional single workload ID to run")
	flag.Parse()

	timeout := time.Duration(*timeoutSec) * time.Second
	benchDir := filepath.Join("tools", "perfbench")

	tmpDir, err := os.MkdirTemp("", "ease-perfbench-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create temp dir: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	wadPath := filepath.Join(tmpDir, "synthetic.wad")
	if wErr := generateSyntheticWAD(wadPath); wErr != nil {
		fmt.Fprintf(os.Stderr, "failed to generate synthetic WAD: %v\n", wErr)
		os.Exit(1)
	}

	nodePath, _ := exec.LookPath("node")
	pythonPath := findPython3()
	harnessPath := filepath.Join(benchDir, "node_wasm_harness.js")
	refJSPath := filepath.Join(benchDir, "ref_workloads.js")
	refPyPath := filepath.Join(benchDir, "ref_workloads.py")

	goExeName := "ref_go"
	if runtime.GOOS == "windows" {
		goExeName += ".exe"
	}
	goBinPath := filepath.Join(tmpDir, goExeName)
	goBuild := exec.Command("go", "build", `-ldflags=-s -w`, "-o", goBinPath, "./tools/perfbench/ref_go")
	if out, bErr := goBuild.CombinedOutput(); bErr != nil {
		fmt.Fprintf(os.Stderr, "failed to build go-native reference: %v\n%s\n", bErr, string(out))
		os.Exit(1)
	}

	printBenchHeader(*warmup, *runs, *timeoutSec, nodePath, pythonPath)

	allResults := make(map[string][]benchResult)
	var workloadOrder []string
	var easeNodeBaselineRssMB float64
	haveEaseNodeBaseline := false

	for _, wl := range benchWorkloads {
		if *filterWorkload != "" && wl.ID != *filterWorkload {
			continue
		}
		workloadOrder = append(workloadOrder, wl.ID)
		fmt.Fprintf(os.Stderr, "Running workload: %s ...\n", wl.ID)

		src := wl.EaseSource(wadPath)
		easePath := filepath.Join(tmpDir, wl.ID+".ease")
		if eErr := os.WriteFile(easePath, []byte(src), 0o644); eErr != nil {
			fmt.Fprintf(os.Stderr, "failed to write %s: %v\n", easePath, eErr)
			os.Exit(1)
		}

		wasmBytes, wasmPath, cErr := compileEaseToWasmFile(src, easePath, tmpDir, wl.ID)
		if cErr != nil {
			fmt.Fprintf(os.Stderr, "FATAL: failed to compile Ease workload %s to WASM: %v\n", wl.ID, cErr)
			os.Exit(1)
		}

		rGo := runGoNative(goBinPath, wl.ID, wadPath, *warmup, *runs, timeout)
		if rGo.Status != "OK" {
			fmt.Fprintf(os.Stderr, "FATAL: go-native failed on %s: %s (%s)\n", wl.ID, rGo.Status, rGo.Note)
			os.Exit(1)
		}
		wantChecksum := rGo.Output

		rNodeJS := runNodeJS(nodePath, refJSPath, wl.ID, wadPath, *warmup, *runs, timeout)
		rPy := runPython3(pythonPath, refPyPath, wl.ID, wadPath, *warmup, *runs, timeout)
		rEaseNode := runEaseNode(nodePath, harnessPath, wasmPath, *warmup, *runs, timeout)
		rEaseWazero := runEaseWazero(wasmBytes, *warmup, *runs, timeout)
		rEaseInterp := runEaseInterp(src, easePath, *warmup, *runs, timeout)

		results := []benchResult{rGo, rNodeJS, rPy, rEaseNode, rEaseWazero, rEaseInterp}
		for _, r := range results {
			if r.Status == "OK" && r.Output != wantChecksum {
				fmt.Fprintf(os.Stderr, "CHECKSUM MISMATCH on %s: runtime %s produced %q, expected %q (from go-native)\n",
					wl.ID, r.Runtime, r.Output, wantChecksum)
				os.Exit(1)
			}
		}

		allResults[wl.ID] = results
		if rEaseNode.Status == "OK" && rEaseNode.PeakRssMB > 0 && (wl.ID == "fib35" || !haveEaseNodeBaseline) {
			easeNodeBaselineRssMB = rEaseNode.PeakRssMB
			haveEaseNodeBaseline = true
		}
		printWorkloadTable(wl.ID, wl.Description, wantChecksum, rGo, results, easeNodeBaselineRssMB, haveEaseNodeBaseline)
	}

	printBottleneckSummary(workloadOrder, allResults)
}
