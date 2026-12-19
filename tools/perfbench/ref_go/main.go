package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"runtime"
	"strconv"
	"time"
)

type benchOutput struct {
	CompileMs      float64   `json:"compileMs"`
	ExecSamplesMs  []float64 `json:"execSamplesMs"`
	TotalSamplesMs []float64 `json:"totalSamplesMs"`
	Output         string    `json:"output"`
	PeakRssMB      float64   `json:"peakRssMB"`
}

func fib(n float64) float64 {
	if n < 2 {
		return n
	}
	return fib(n-1) + fib(n-2)
}

func runFib35(_ string) string {
	return strconv.FormatInt(int64(fib(35)), 10)
}

func runGridSIMDProject(_ string) string {
	const size = 200 * 200
	g := make([]float64, size)
	other := make([]float64, size)
	tmp := make([]float64, size)
	nxt := make([]float64, size)
	for i := range size {
		g[i] = 1
		other[i] = 2
	}
	for range 100 {
		for i := range size {
			tmp[i] = g[i]*2 + other[i]
		}
		for i := range size {
			nxt[i] = math.Mod(tmp[i], 97) + 1
		}
		g, nxt = nxt, g
	}
	var sum float64
	for _, v := range g {
		sum += v
	}
	return strconv.FormatInt(int64(sum), 10)
}

func runGridPointUpdates(_ string) string {
	g := make([]float64, 100*100)
	for i := range 2000 {
		x := (i * 37) % 100
		y := (i * 73) % 100
		val := ((i * 17) % 997) + 1
		nxt := make([]float64, len(g))
		copy(nxt, g)
		nxt[y*100+x] = float64(val)
		g = nxt
	}
	var sum float64
	for _, v := range g {
		sum += v
	}
	return strconv.FormatInt(int64(sum), 10)
}

func runMapLookups(_ string) string {
	m := make(map[string]float64, 5000)
	for i := 1; i <= 5000; i++ {
		m["k_"+strconv.Itoa(i)] = float64((i * 31) % 1000)
	}
	var acc float64
	for j := 1; j <= 20000; j++ {
		idx := ((j * 97) % 6500) + 1
		if v, ok := m["k_"+strconv.Itoa(idx)]; ok {
			acc += v
		}
	}
	return strconv.FormatInt(int64(acc), 10)
}

func u32le(buf []byte, off int) int64 {
	return int64(buf[off]) +
		int64(buf[off+1])*256 +
		int64(buf[off+2])*65536 +
		int64(buf[off+3])*16777216
}

func runBinaryLoad4MB(wadPath string) string {
	buf, err := os.ReadFile(wadPath)
	if err != nil {
		panic(err)
	}
	magicSum := int64(buf[0]) + int64(buf[1]) + int64(buf[2]) + int64(buf[3])
	numLumps := u32le(buf, 4)
	dirOffset := u32le(buf, 8)
	acc := magicSum + numLumps + dirOffset
	for i := range numLumps {
		base := int(dirOffset + i*16)
		filepos := u32le(buf, base)
		lsize := u32le(buf, base+4)
		name0 := int64(buf[base+8])
		acc += filepos + lsize + name0
	}
	return strconv.FormatInt(acc, 10)
}

func main() {
	if len(os.Args) < 5 {
		fmt.Fprintln(os.Stderr, "usage: ref_go <workload> <wadPath> <warmup> <runs>")
		os.Exit(2)
	}
	workload := os.Args[1]
	wadPath := os.Args[2]
	warmup, _ := strconv.Atoi(os.Args[3])
	runs, _ := strconv.Atoi(os.Args[4])

	var fn func(string) string
	switch workload {
	case "fib35":
		fn = runFib35
	case "grid_simd_project":
		fn = runGridSIMDProject
	case "grid_point_updates":
		fn = runGridPointUpdates
	case "map_lookups":
		fn = runMapLookups
	case "binary_load_4mb":
		fn = runBinaryLoad4MB
	default:
		fmt.Fprintf(os.Stderr, "unknown workload: %s\n", workload)
		os.Exit(2)
	}

	var out string
	for range warmup {
		out = fn(wadPath)
	}
	samples := make([]float64, 0, runs)
	for range runs {
		t0 := time.Now()
		out = fn(wadPath)
		samples = append(samples, float64(time.Since(t0).Nanoseconds())/1e6)
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	_ = json.NewEncoder(os.Stdout).Encode(benchOutput{
		CompileMs:      0,
		ExecSamplesMs:  samples,
		TotalSamplesMs: samples,
		Output:         out,
		PeakRssMB:      float64(ms.Sys) / (1024 * 1024),
	})
}
