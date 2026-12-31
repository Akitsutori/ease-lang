package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"ease-lang/internal/ease"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

const (
	easeMaxWasmMemoryPages = 4096 // 256 MiB linear memory limit
)

func runEaseInterp(src, filePath string, warmup, runs int, timeout time.Duration) benchResult {
	res := benchResult{Runtime: "ease-interp"}
	var output string

	runOnce := func() (float64, string, error) {
		type outcome struct {
			out string
			err error
		}
		ch := make(chan outcome, 1)
		t0 := time.Now()
		go func() {
			var buf bytes.Buffer
			_, err := ease.EvalProgramFromFile(src, filePath, &buf)
			ch <- outcome{out: strings.TrimSpace(buf.String()), err: err}
		}()
		select {
		case o := <-ch:
			return float64(time.Since(t0).Nanoseconds()) / 1e6, o.out, o.err
		case <-time.After(timeout):
			return 0, "", errTimeout
		}
	}

	var mBefore, mAfter runtime.MemStats
	for range warmup {
		_, out, err := runOnce()
		if errors.Is(err, errTimeout) {
			res.Status = "TIMEOUT"
			res.Note = fmt.Sprintf(">%ds", int(timeout.Seconds()))
			return res
		}
		if err != nil {
			res.Status = "ERROR"
			res.Note = err.Error()
			return res
		}
		output = out
	}

	runtime.GC()
	runtime.ReadMemStats(&mBefore)
	for range runs {
		ms, out, err := runOnce()
		if errors.Is(err, errTimeout) {
			res.Status = "TIMEOUT"
			res.Note = fmt.Sprintf(">%ds", int(timeout.Seconds()))
			return res
		}
		if err != nil {
			res.Status = "ERROR"
			res.Note = err.Error()
			return res
		}
		res.ExecSamplesMs = append(res.ExecSamplesMs, ms)
		res.TotalSamplesMs = append(res.TotalSamplesMs, ms)
		output = out
	}
	runtime.ReadMemStats(&mAfter)
	res.Status = "OK"
	res.Output = output
	res.MemNote = fmt.Sprintf("cumul alloc %.1f MB", float64(mAfter.TotalAlloc-mBefore.TotalAlloc)/(1024*1024))
	return res
}

type wazeroHost struct {
	prints []string
	mod    api.Module
}

func (h *wazeroHost) reset() {
	h.prints = h.prints[:0]
	h.mod = nil
}

func (h *wazeroHost) readStr(mem api.Memory, ptr, l uint32) string {
	if l == 0 {
		return ""
	}
	b, ok := mem.Read(ptr, l)
	if !ok {
		return ""
	}
	return string(b)
}

func (h *wazeroHost) allocBytes(ctx context.Context, mod api.Module, data []byte) (uint32, uint32) {
	if len(data) == 0 {
		return 0, 0
	}
	allocFn := mod.ExportedFunction("ease_alloc")
	res, err := allocFn.Call(ctx, uint64(len(data)))
	if err != nil || len(res) == 0 {
		panic("wasm ease_alloc failed")
	}
	ptr := uint32(res[0])
	if !mod.Memory().Write(ptr, data) {
		panic("wasm memory write out of bounds")
	}
	return ptr, uint32(len(data))
}

func (h *wazeroHost) allocPackedText(ctx context.Context, mod api.Module, s string) uint64 {
	ptr, l := h.allocBytes(ctx, mod, []byte(s))
	return (uint64(ptr) << 32) | uint64(l)
}

func (h *wazeroHost) buildWasmList(ctx context.Context, mod api.Module, raw []byte) uint32 {
	capN := max(len(raw), 4)
	listNewFn := mod.ExportedFunction("ease_list_new")
	res, err := listNewFn.Call(ctx, uint64(capN))
	if err != nil || len(res) == 0 {
		panic("wasm ease_list_new failed")
	}
	hdr := uint32(res[0])
	mem := mod.Memory()
	dataPtr, ok := mem.ReadUint32Le(hdr)
	if !ok {
		panic("wasm list header read failed")
	}
	for i, b := range raw {
		mem.WriteUint64Le(dataPtr+uint32(i)*8, math.Float64bits(float64(b)))
	}
	mem.WriteUint32Le(hdr+4, uint32(len(raw)))
	// Maintain 6B COW invariant: usedLen at dataPtr - 8.
	mem.WriteUint32Le(dataPtr-8, uint32(len(raw)))
	return hdr
}

func registerWazeroEnv(ctx context.Context, rt wazero.Runtime, h *wazeroHost) error {
	_, err := rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, ptr, l uint32) {
		h.prints = append(h.prints, h.readStr(m.Memory(), ptr, l))
	}).Export("log").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, ptr, l uint32) {
		panic("WASM panic: " + h.readStr(m.Memory(), ptr, l))
	}).Export("panic").
		NewFunctionBuilder().WithFunc(func(float64, float64, uint32, uint32, float64, uint32) {}).Export("open_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("clear_screen").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("draw_shape").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("blit_grid").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 1 }).Export("upload_texture").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) uint32 { return 1 }).Export("upload_rgba").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 1 }).Export("upload_image_bytes").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("render_world").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint64) uint32 { return 0 }).Export("export_glb").
		NewFunctionBuilder().WithFunc(func(uint32, uint64, uint64) uint32 { return 0 }).Export("export_png").
		NewFunctionBuilder().WithFunc(func(uint32) uint32 { return 0 }).Export("poll_event").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("poll_keys").
		NewFunctionBuilder().WithFunc(func(min, max int64) int64 { return (min + max) / 2 }).Export("random_int").
		NewFunctionBuilder().WithFunc(func(uint32, float64, uint32, uint32, float64, uint32) {}).Export("play_melody").
		NewFunctionBuilder().WithFunc(func() {}).Export("stop_melody").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, val float64, bufPtr, bufCap uint32) uint32 {
		s := strconv.FormatFloat(val, 'f', -1, 64)
		b := []byte(s)
		n := min(len(b), int(bufCap))
		if n > 0 {
			m.Memory().Write(bufPtr, b[:n])
		}
		return uint32(n)
	}).Export("f64_to_text").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint64 { return 0 }).Export("ask").
		NewFunctionBuilder().WithFunc(func(ctx context.Context, m api.Module, pathPtr, pathLen, mode, outStatusPtr uint32) uint64 {
		pathStr := h.readStr(m.Memory(), pathPtr, pathLen)
		raw, rErr := os.ReadFile(pathStr)
		if rErr != nil {
			m.Memory().WriteUint32Le(outStatusPtr, 1)
			m.Memory().WriteUint64Le(outStatusPtr+8, h.allocPackedText(ctx, m, rErr.Error()))
			return 0
		}
		if mode == 1 {
			listPtr := h.buildWasmList(ctx, m, raw)
			m.Memory().WriteUint32Le(outStatusPtr, 0)
			return uint64(listPtr)
		}
		text := strings.TrimPrefix(string(raw), "\uFEFF")
		packed := h.allocPackedText(ctx, m, text)
		m.Memory().WriteUint32Le(outStatusPtr, 0)
		return packed
	}).Export("load_file").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint64, uint32) {}).Export("save_file").
		NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_args").
		NewFunctionBuilder().WithFunc(func() uint32 { return 0 }).Export("sys_env").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_run").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_remove").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32) {}).Export("sys_stat").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) uint32 { return 0 }).Export("sys_list").
		NewFunctionBuilder().WithFunc(func(uint32, uint32) {}).Export("sys_mkdir").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_move").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_copy").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32) {}).Export("sys_append").
		NewFunctionBuilder().WithFunc(func() uint64 { return 0 }).Export("sys_cwd").
		NewFunctionBuilder().WithFunc(func(float64) {}).Export("sys_sleep").
		NewFunctionBuilder().WithFunc(func(code float64) { panic(fmt.Sprintf("sys_exit_code: %v", code)) }).Export("sys_exit_code").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, ptr, l uint32) {
		panic("sys_exit_msg: " + h.readStr(m.Memory(), ptr, l))
	}).Export("sys_exit_msg").
		NewFunctionBuilder().WithFunc(func(ctx context.Context, m api.Module) uint64 {
		return h.allocPackedText(ctx, m, time.Now().UTC().Format(time.RFC3339Nano))
	}).Export("sys_now").
		NewFunctionBuilder().WithFunc(func() float64 { return float64(time.Now().UnixNano()) / 1e6 }).Export("sys_clock").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32) {}).Export("step_begin").
		NewFunctionBuilder().WithFunc(func() {}).Export("step_end").
		NewFunctionBuilder().WithFunc(func(uint32, uint32, uint32, uint32, uint32, uint32, uint32) {}).Export("step_fail").
		Instantiate(ctx)
	return err
}

func runEaseWazero(wasmBytes []byte, warmup, runs int, timeout time.Duration) benchResult {
	res := benchResult{Runtime: "ease-wazero"}
	ctx, cancel := context.WithTimeout(context.Background(), timeout*time.Duration(warmup+runs+1))
	defer cancel()

	cfg := wazero.NewRuntimeConfig().WithMemoryLimitPages(easeMaxWasmMemoryPages)
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	defer func() { _ = rt.Close(ctx) }()

	host := &wazeroHost{}
	if err := registerWazeroEnv(ctx, rt, host); err != nil {
		res.Status = "ERROR"
		res.Note = "host init: " + err.Error()
		return res
	}

	compileT0 := time.Now()
	compiled, err := rt.CompileModule(ctx, wasmBytes)
	compileMs := float64(time.Since(compileT0).Nanoseconds()) / 1e6
	if err != nil {
		res.Status = "ERROR"
		res.Note = "compile: " + err.Error()
		return res
	}

	var firstInstMs float64
	var peakMemBytes uint32
	var output string

	runOnce := func(idx int) (float64, float64, string, error) {
		host.reset()
		runCtx, runCancel := context.WithTimeout(ctx, timeout)
		defer runCancel()

		instT0 := time.Now()
		mod, instErr := rt.InstantiateModule(runCtx, compiled, wazero.NewModuleConfig().WithName("ease_"+strconv.Itoa(idx)))
		instMs := float64(time.Since(instT0).Nanoseconds()) / 1e6
		if instErr != nil {
			return 0, 0, "", instErr
		}
		defer func() { _ = mod.Close(runCtx) }()
		host.mod = mod

		initFn := mod.ExportedFunction("ease_init")
		if initFn == nil {
			return 0, 0, "", errors.New("missing ease_init export")
		}
		execT0 := time.Now()
		initRes, callErr := initFn.Call(runCtx)
		if callErr != nil {
			if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
				return 0, 0, "", errTimeout
			}
			return 0, 0, "", callErr
		}
		if len(initRes) > 0 && initRes[0] != 0 {
			stepFn := mod.ExportedFunction("ease_step")
			for range 1_000_000 {
				sr, sErr := stepFn.Call(runCtx)
				if sErr != nil {
					if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
						return 0, 0, "", errTimeout
					}
					return 0, 0, "", sErr
				}
				if len(sr) == 0 || sr[0] == 0 {
					break
				}
			}
		}
		execMs := float64(time.Since(execT0).Nanoseconds()) / 1e6
		if mod.Memory() != nil && mod.Memory().Size() > peakMemBytes {
			peakMemBytes = mod.Memory().Size()
		}
		return instMs, execMs, strings.TrimSpace(strings.Join(host.prints, "\n")), nil
	}

	var mBefore, mAfter runtime.MemStats
	for i := range warmup {
		instMs, _, out, rErr := runOnce(i)
		if errors.Is(rErr, errTimeout) {
			res.Status = "TIMEOUT"
			res.Note = fmt.Sprintf(">%ds", int(timeout.Seconds()))
			return res
		}
		if rErr != nil {
			res.Status = "ERROR"
			res.Note = rErr.Error()
			return res
		}
		if i == 0 {
			firstInstMs = instMs
		}
		output = out
	}

	runtime.GC()
	runtime.ReadMemStats(&mBefore)
	for i := range runs {
		instMs, execMs, out, rErr := runOnce(warmup + i)
		if errors.Is(rErr, errTimeout) {
			res.Status = "TIMEOUT"
			res.Note = fmt.Sprintf(">%ds", int(timeout.Seconds()))
			return res
		}
		if rErr != nil {
			res.Status = "ERROR"
			res.Note = rErr.Error()
			return res
		}
		res.ExecSamplesMs = append(res.ExecSamplesMs, execMs)
		res.TotalSamplesMs = append(res.TotalSamplesMs, instMs+execMs)
		output = out
	}
	runtime.ReadMemStats(&mAfter)
	res.Status = "OK"
	res.CompileMs = compileMs + firstInstMs
	res.Output = output
	res.MemNote = fmt.Sprintf("wasm %.1f MB", float64(peakMemBytes)/(1024*1024))
	return res
}

type nodeJSONOutput struct {
	CompileMs      float64   `json:"compileMs"`
	ExecSamplesMs  []float64 `json:"execSamplesMs"`
	TotalSamplesMs []float64 `json:"totalSamplesMs"`
	Output         string    `json:"output"`
	PeakRssMB      float64   `json:"peakRssMB"`
}

func runEaseNode(nodePath, harnessPath, wasmPath string, warmup, runs int, timeout time.Duration) benchResult {
	res := benchResult{Runtime: "ease-node"}
	if nodePath == "" {
		res.Status = "SKIP"
		res.Note = "node not found on PATH"
		return res
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout*time.Duration(warmup+runs+1))
	defer cancel()

	cmd := exec.CommandContext(ctx, nodePath, harnessPath, wasmPath, strconv.Itoa(warmup), strconv.Itoa(runs))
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
	res.PeakRssMB = parsed.PeakRssMB
	res.MemNote = fmt.Sprintf("rss %.1f MB", parsed.PeakRssMB)
	return res
}

func compileEaseToWasmFile(src, easePath, wasmDir, id string) ([]byte, string, error) {
	wasmBytes, err := ease.CompileProgramToWasmForHost(src, easePath)
	if err != nil {
		return nil, "", err
	}
	wasmPath := filepath.Join(wasmDir, id+".wasm")
	if wErr := os.WriteFile(wasmPath, wasmBytes, 0o644); wErr != nil {
		return nil, "", wErr
	}
	return wasmBytes, wasmPath, nil
}
