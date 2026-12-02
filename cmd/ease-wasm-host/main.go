package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"os"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

const wasmExeMagic = "EASE_WASM_V1"

type easePanicExit struct {
	code int
}

func extractEmbeddedWasm(exePath string) ([]byte, bool) {
	data, err := os.ReadFile(exePath)
	if err != nil {
		return nil, false
	}
	trailerSize := 8 + len(wasmExeMagic)
	if len(data) < trailerSize {
		return nil, false
	}
	magicStart := len(data) - len(wasmExeMagic)
	if string(data[magicStart:]) != wasmExeMagic {
		return nil, false
	}
	lenStart := magicStart - 8
	wasmLen := binary.LittleEndian.Uint64(data[lenStart:magicStart])
	if wasmLen > uint64(lenStart) {
		return nil, false
	}
	wasmStart := lenStart - int(wasmLen)
	return data[wasmStart:lenStart], true
}

func readWasmString(mod api.Module, ptr, length uint32) string {
	if length == 0 {
		return ""
	}
	mem := mod.Memory()
	if mem == nil {
		return ""
	}
	buf, ok := mem.Read(ptr, length)
	if !ok {
		return ""
	}
	return string(buf)
}

func run(wasmBytes []byte) (exitCode int) {
	ctx := context.Background()
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfigCompiler())
	defer func() {
		if r := recover(); r != nil {
			if pe, ok := r.(easePanicExit); ok {
				exitCode = pe.code
				return
			}
			panic(r)
		}
	}()
	defer rt.Close(ctx)

	_, err := rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, ptr, length uint32) {
			fmt.Fprintln(os.Stdout, readWasmString(mod, ptr, length))
		}).
		Export("log").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, mod api.Module, ptr, length uint32) {
			fmt.Fprintf(os.Stderr, "RuntimeError: %s\n", readWasmString(mod, ptr, length))
			panic(easePanicExit{code: 1})
		}).
		Export("panic").
		NewFunctionBuilder().
		WithFunc(func(float64, float64, uint32, uint32, float64) {}).
		Export("open_screen").
		NewFunctionBuilder().
		WithFunc(func(uint32, uint32) {}).
		Export("present_scene").
		NewFunctionBuilder().
		WithFunc(func(uint32, uint32) {}).
		Export("clear_screen").
		NewFunctionBuilder().
		WithFunc(func(uint32, uint32) {}).
		Export("draw_shape").
		NewFunctionBuilder().
		WithFunc(func(uint32) uint32 { return 0 }).
		Export("poll_event").
		NewFunctionBuilder().
		WithFunc(func(uint32, uint32) uint32 { return 0 }).
		Export("poll_keys").
		NewFunctionBuilder().
		WithFunc(func(low, high int64) int64 {
			if high < low {
				low, high = high, low
			}
			if low == high {
				return low
			}
			span := uint64(high-low) + 1
			if span == 0 {
				return int64(rand.Uint64())
			}
			return low + int64(rand.Uint64N(span))
		}).
		Export("random_int").
		NewFunctionBuilder().
		WithFunc(func(uint32, float64, uint32, uint32, float64, uint32) {}).
		Export("play_melody").
		NewFunctionBuilder().
		WithFunc(func() {}).
		Export("stop_melody").
		Instantiate(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to instantiate env host module: %v\n", err)
		return 1
	}

	mod, err := rt.Instantiate(ctx, wasmBytes)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to instantiate embedded wasm module: %v\n", err)
		return 1
	}

	initFn := mod.ExportedFunction("ease_init")
	if initFn == nil {
		fmt.Fprintln(os.Stderr, "Embedded wasm module missing 'ease_init' export")
		return 1
	}
	res, err := initFn.Call(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Execution failed: %v\n", err)
		return 1
	}
	if len(res) > 0 && res[0] != 0 {
		stepFn := mod.ExportedFunction("ease_step")
		for stepFn != nil {
			sRes, sErr := stepFn.Call(ctx)
			if sErr != nil {
				fmt.Fprintf(os.Stderr, "Execution failed: %v\n", sErr)
				return 1
			}
			if len(sRes) == 0 || sRes[0] == 0 {
				break
			}
		}
	}
	return 0
}

func main() {
	exePath, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to locate executable: %v\n", err)
		os.Exit(2)
	}
	wasmBytes, ok := extractEmbeddedWasm(exePath)
	if !ok {
		fmt.Fprintln(os.Stderr, "No embedded Ease Wasm payload found (missing EASE_WASM_V1 trailer)")
		os.Exit(2)
	}
	os.Exit(run(wasmBytes))
}
