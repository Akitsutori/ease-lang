//go:build windows

package main

import (
	"encoding/binary"
	"math"
)

type overlayRun struct {
	start int
	end   int
}

func appendAddRun(runs []overlayRun, start, end int) []overlayRun {
	if end <= start {
		return runs
	}
	if n := len(runs); n > 0 && runs[n-1].end == start {
		runs[n-1].end = end
		return runs
	}
	return append(runs, overlayRun{start: start, end: end})
}

func readF32LE(b []byte, off int) float64 {
	return float64(math.Float32frombits(binary.LittleEndian.Uint32(b[off : off+4])))
}

func readU32LE(b []byte, off int) uint32 {
	return binary.LittleEndian.Uint32(b[off : off+4])
}
