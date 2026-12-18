package ease

import (
	"fmt"
	"math"
	"unicode/utf8"
)

// extractEaseBytes validates that v is a sequence of integer numbers in 0..255
// and returns the corresponding byte slice.
func extractEaseBytes(v Value, fnLabel string, line, col int, source string) ([]byte, error) {
	seq, ok := v.(*SequenceValue)
	if !ok {
		return nil, newError(
			"TypeError",
			line,
			col,
			source,
			fmt.Sprintf("%s requires a sequence of numbers (0..255), got %s", fnLabel, TypeName(v)),
			fmt.Sprintf("Example: %s (load \"./file.bin\" as bytes)", fnLabel),
		)
	}
	out := make([]byte, seq.Len())
	for i := 0; i < seq.Len(); i++ {
		elem := seq.At(i)
		n, isNum := elem.(float64)
		if !isNum {
			return nil, newError(
				"TypeError",
				line,
				col,
				source,
				fmt.Sprintf("%s byte %d must be a number (0..255), got %s", fnLabel, i+1, TypeName(elem)),
				"Pass a sequence of integer bytes in 0..255.",
			)
		}
		if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || n < 0 || n > 255 {
			return nil, newError(
				"RuntimeError",
				line,
				col,
				source,
				fmt.Sprintf("%s byte %d must be an integer in 0..255, got %v", fnLabel, i+1, n),
				"Provide integer byte values in 0..255.",
			)
		}
		out[i] = byte(n)
	}
	return out, nil
}

// detectBytesEncoding performs deterministic, zero-heuristic BOM + UTF-8 detection.
func detectBytesEncoding(raw []byte) string {
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		if utf8.Valid(raw[3:]) {
			return "utf-8"
		}
		return "unknown"
	}
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		// Exclude UTF-32LE BOM (FF FE 00 00) from being misclassified as UTF-16LE.
		if len(raw) >= 4 && raw[2] == 0x00 && raw[3] == 0x00 {
			return "unknown"
		}
		return "utf-16le"
	}
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		return "utf-16be"
	}
	if utf8.Valid(raw) {
		return "utf-8"
	}
	return "unknown"
}

func (ev *Evaluator) execTextDetect(args []Value, line, col int) (Value, error) {
	raw, err := extractEaseBytes(args[0], "text:detect", line, col, ev.source)
	if err != nil {
		return nil, err
	}
	return detectBytesEncoding(raw), nil
}
