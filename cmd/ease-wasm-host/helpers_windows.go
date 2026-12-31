//go:build windows

package main

import (
	"ease-lang/internal/desktop"
	"encoding/binary"
	"math"
)

type overlayRun = desktop.OverlayRun

var appendAddRun = desktop.AppendAddRun

func readF32LE(b []byte, off int) float64 {
	return float64(math.Float32frombits(binary.LittleEndian.Uint32(b[off : off+4])))
}

func readU32LE(b []byte, off int) uint32 {
	return binary.LittleEndian.Uint32(b[off : off+4])
}
