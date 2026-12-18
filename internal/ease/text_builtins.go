package ease

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

type portableEncodingKind int

const (
	encInvalid portableEncodingKind = iota
	encUTF8
	encASCII
	encUTF16LE
	encUTF16BE
	encISO8859_1
	encISO8859_15
	encWin1252
	encWin1251
	encKOI8R
)

var win1252High = [128]rune{
	0x20AC, 0, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, 0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0, 0x017D, 0,
	0, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, 0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0, 0x017E, 0x0178,
	0x00A0, 0x00A1, 0x00A2, 0x00A3, 0x00A4, 0x00A5, 0x00A6, 0x00A7, 0x00A8, 0x00A9, 0x00AA, 0x00AB, 0x00AC, 0x00AD, 0x00AE, 0x00AF,
	0x00B0, 0x00B1, 0x00B2, 0x00B3, 0x00B4, 0x00B5, 0x00B6, 0x00B7, 0x00B8, 0x00B9, 0x00BA, 0x00BB, 0x00BC, 0x00BD, 0x00BE, 0x00BF,
	0x00C0, 0x00C1, 0x00C2, 0x00C3, 0x00C4, 0x00C5, 0x00C6, 0x00C7, 0x00C8, 0x00C9, 0x00CA, 0x00CB, 0x00CC, 0x00CD, 0x00CE, 0x00CF,
	0x00D0, 0x00D1, 0x00D2, 0x00D3, 0x00D4, 0x00D5, 0x00D6, 0x00D7, 0x00D8, 0x00D9, 0x00DA, 0x00DB, 0x00DC, 0x00DD, 0x00DE, 0x00DF,
	0x00E0, 0x00E1, 0x00E2, 0x00E3, 0x00E4, 0x00E5, 0x00E6, 0x00E7, 0x00E8, 0x00E9, 0x00EA, 0x00EB, 0x00EC, 0x00ED, 0x00EE, 0x00EF,
	0x00F0, 0x00F1, 0x00F2, 0x00F3, 0x00F4, 0x00F5, 0x00F6, 0x00F7, 0x00F8, 0x00F9, 0x00FA, 0x00FB, 0x00FC, 0x00FD, 0x00FE, 0x00FF,
}

var iso8859_15High = [128]rune{
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0x00A0, 0x00A1, 0x00A2, 0x00A3, 0x20AC, 0x00A5, 0x0160, 0x00A7, 0x0161, 0x00A9, 0x00AA, 0x00AB, 0x00AC, 0x00AD, 0x00AE, 0x00AF,
	0x00B0, 0x00B1, 0x00B2, 0x00B3, 0x017D, 0x00B5, 0x00B6, 0x00B7, 0x017E, 0x00B9, 0x00BA, 0x00BB, 0x0152, 0x0153, 0x0178, 0x00BF,
	0x00C0, 0x00C1, 0x00C2, 0x00C3, 0x00C4, 0x00C5, 0x00C6, 0x00C7, 0x00C8, 0x00C9, 0x00CA, 0x00CB, 0x00CC, 0x00CD, 0x00CE, 0x00CF,
	0x00D0, 0x00D1, 0x00D2, 0x00D3, 0x00D4, 0x00D5, 0x00D6, 0x00D7, 0x00D8, 0x00D9, 0x00DA, 0x00DB, 0x00DC, 0x00DD, 0x00DE, 0x00DF,
	0x00E0, 0x00E1, 0x00E2, 0x00E3, 0x00E4, 0x00E5, 0x00E6, 0x00E7, 0x00E8, 0x00E9, 0x00EA, 0x00EB, 0x00EC, 0x00ED, 0x00EE, 0x00EF,
	0x00F0, 0x00F1, 0x00F2, 0x00F3, 0x00F4, 0x00F5, 0x00F6, 0x00F7, 0x00F8, 0x00F9, 0x00FA, 0x00FB, 0x00FC, 0x00FD, 0x00FE, 0x00FF,
}

var win1251High = [128]rune{
	0x0402, 0x0403, 0x201A, 0x0453, 0x201E, 0x2026, 0x2020, 0x2021, 0x20AC, 0x2030, 0x0409, 0x2039, 0x040A, 0x040C, 0x040B, 0x040F,
	0x0452, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, 0, 0x2122, 0x0459, 0x203A, 0x045A, 0x045C, 0x045B, 0x045F,
	0x00A0, 0x040E, 0x045E, 0x0408, 0x00A4, 0x0490, 0x00A6, 0x00A7, 0x0401, 0x00A9, 0x0404, 0x00AB, 0x00AC, 0x00AD, 0x00AE, 0x0407,
	0x00B0, 0x00B1, 0x0406, 0x0456, 0x0491, 0x00B5, 0x00B6, 0x00B7, 0x0451, 0x2116, 0x0454, 0x00BB, 0x0458, 0x0405, 0x0455, 0x0457,
	0x0410, 0x0411, 0x0412, 0x0413, 0x0414, 0x0415, 0x0416, 0x0417, 0x0418, 0x0419, 0x041A, 0x041B, 0x041C, 0x041D, 0x041E, 0x041F,
	0x0420, 0x0421, 0x0422, 0x0423, 0x0424, 0x0425, 0x0426, 0x0427, 0x0428, 0x0429, 0x042A, 0x042B, 0x042C, 0x042D, 0x042E, 0x042F,
	0x0430, 0x0431, 0x0432, 0x0433, 0x0434, 0x0435, 0x0436, 0x0437, 0x0438, 0x0439, 0x043A, 0x043B, 0x043C, 0x043D, 0x043E, 0x043F,
	0x0440, 0x0441, 0x0442, 0x0443, 0x0444, 0x0445, 0x0446, 0x0447, 0x0448, 0x0449, 0x044A, 0x044B, 0x044C, 0x044D, 0x044E, 0x044F,
}

var koi8rHigh = [128]rune{
	0x2500, 0x2502, 0x250C, 0x2510, 0x2514, 0x2518, 0x251C, 0x2524, 0x252C, 0x2534, 0x253C, 0x2580, 0x2584, 0x2588, 0x258C, 0x2590,
	0x2591, 0x2592, 0x2593, 0x2320, 0x25A0, 0x2219, 0x221A, 0x2248, 0x2264, 0x2265, 0x00A0, 0x2321, 0x00B0, 0x00B2, 0x00B7, 0x00F7,
	0x2550, 0x2551, 0x2552, 0x0451, 0x2553, 0x2554, 0x2555, 0x2556, 0x2557, 0x2558, 0x2559, 0x255A, 0x255B, 0x255C, 0x255D, 0x255E,
	0x255F, 0x2560, 0x2561, 0x0401, 0x2562, 0x2563, 0x2564, 0x2565, 0x2566, 0x2567, 0x2568, 0x2569, 0x256A, 0x256B, 0x256C, 0x00A9,
	0x044E, 0x0430, 0x0431, 0x0446, 0x0434, 0x0435, 0x0444, 0x0433, 0x0445, 0x0438, 0x0439, 0x043A, 0x043B, 0x043C, 0x043D, 0x043E,
	0x043F, 0x044F, 0x0440, 0x0441, 0x0442, 0x0443, 0x0436, 0x0432, 0x044C, 0x044B, 0x0437, 0x0448, 0x044D, 0x0449, 0x0447, 0x044A,
	0x042E, 0x0410, 0x0411, 0x0426, 0x0414, 0x0415, 0x0424, 0x0413, 0x0425, 0x0418, 0x0419, 0x041A, 0x041B, 0x041C, 0x041D, 0x041E,
	0x041F, 0x042F, 0x0420, 0x0421, 0x0422, 0x0423, 0x0416, 0x0412, 0x042C, 0x042B, 0x0417, 0x0428, 0x042D, 0x0429, 0x0427, 0x042A,
}

func resolvePortableEncoding(name string) (portableEncodingKind, string, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "utf-8", "utf8":
		return encUTF8, "utf-8", true
	case "us-ascii", "ascii":
		return encASCII, "us-ascii", true
	case "utf-16le":
		return encUTF16LE, "utf-16le", true
	case "utf-16be":
		return encUTF16BE, "utf-16be", true
	case "iso-8859-1", "latin1", "latin-1":
		return encISO8859_1, "iso-8859-1", true
	case "iso-8859-15", "latin9", "latin-9":
		return encISO8859_15, "iso-8859-15", true
	case "windows-1252", "cp1252":
		return encWin1252, "windows-1252", true
	case "windows-1251", "cp1251":
		return encWin1251, "windows-1251", true
	case "koi8-r", "koi8r":
		return encKOI8R, "koi8-r", true
	default:
		return encInvalid, "", false
	}
}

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

func stripMatchingBOM(raw []byte, kind portableEncodingKind) ([]byte, int) {
	switch kind {
	case encUTF8:
		if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
			return raw[3:], 3
		}
	case encUTF16LE:
		if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
			return raw[2:], 2
		}
	case encUTF16BE:
		if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
			return raw[2:], 2
		}
	}
	return raw, 0
}

func formatHexBytes(bs []byte) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, v := range bs {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%02X", v)
	}
	b.WriteByte(']')
	return b.String()
}

func decodeFailureError(canonical string, offset1 int, bad []byte, line, col int, source string) error {
	return newError(
		"RuntimeError",
		line,
		col,
		source,
		fmt.Sprintf("text:decode failed for encoding %q at byte %d: invalid byte sequence %s", canonical, offset1, formatHexBytes(bad)),
		fmt.Sprintf("Verify that the bytes match %q (e.g. try \"windows-1252\", \"windows-1251\", \"iso-8859-1\", or \"utf-16le\"), or use text:recover raw %q \"?\" to replace invalid bytes.", canonical, canonical),
	)
}

func appendCheckedString(b *strings.Builder, s string, line, col int, source string) error {
	if int64(b.Len())+int64(len(s)) > maxStringBytes {
		return newError(
			"RuntimeError",
			line,
			col,
			source,
			fmt.Sprintf("Text length exceeds %d MB limit", maxStringBytes/(1024*1024)),
			"Use a shorter marker or smaller input.",
		)
	}
	b.WriteString(s)
	return nil
}

func appendCheckedRune(b *strings.Builder, r rune, line, col int, source string) error {
	n := utf8.RuneLen(r)
	if n < 0 {
		n = 3
	}
	if int64(b.Len())+int64(n) > maxStringBytes {
		return newError(
			"RuntimeError",
			line,
			col,
			source,
			fmt.Sprintf("Text length exceeds %d MB limit", maxStringBytes/(1024*1024)),
			"Use a smaller input.",
		)
	}
	b.WriteRune(r)
	return nil
}

func isUTF8Cont(b byte) bool {
	return b >= 0x80 && b <= 0xBF
}

func utf8StepMaxSubpart(data []byte, i int) (r rune, step int, ok bool) {
	b0 := data[i]
	if b0 < 0x80 {
		return rune(b0), 1, true
	}
	if b0 >= 0xC2 && b0 <= 0xDF {
		if i+1 >= len(data) || !isUTF8Cont(data[i+1]) {
			return 0, 1, false
		}
		return rune(b0&0x1F)<<6 | rune(data[i+1]&0x3F), 2, true
	}
	if b0 >= 0xE0 && b0 <= 0xEF {
		if i+1 >= len(data) || !isUTF8Cont(data[i+1]) || (b0 == 0xE0 && data[i+1] < 0xA0) || (b0 == 0xED && data[i+1] > 0x9F) {
			return 0, 1, false
		}
		if i+2 >= len(data) || !isUTF8Cont(data[i+2]) {
			return 0, 2, false
		}
		return rune(b0&0x0F)<<12 | rune(data[i+1]&0x3F)<<6 | rune(data[i+2]&0x3F), 3, true
	}
	if b0 >= 0xF0 && b0 <= 0xF4 {
		if i+1 >= len(data) || !isUTF8Cont(data[i+1]) || (b0 == 0xF0 && data[i+1] < 0x90) || (b0 == 0xF4 && data[i+1] > 0x8F) {
			return 0, 1, false
		}
		if i+2 >= len(data) || !isUTF8Cont(data[i+2]) {
			return 0, 2, false
		}
		if i+3 >= len(data) || !isUTF8Cont(data[i+3]) {
			return 0, 3, false
		}
		return rune(b0&0x07)<<18 | rune(data[i+1]&0x3F)<<12 | rune(data[i+2]&0x3F)<<6 | rune(data[i+3]&0x3F), 4, true
	}
	return 0, 1, false
}

func decodeUTF8StrictOrRecover(data []byte, baseOffset int, strict bool, marker string, line, col int, source string) (string, error) {
	var b strings.Builder
	b.Grow(len(data))
	for i := 0; i < len(data); {
		r, step, ok := utf8StepMaxSubpart(data, i)
		if !ok {
			if strict {
				return "", decodeFailureError("utf-8", baseOffset+i+1, data[i:i+step], line, col, source)
			}
			if err := appendCheckedString(&b, marker, line, col, source); err != nil {
				return "", err
			}
			i += step
			continue
		}
		if err := appendCheckedRune(&b, r, line, col, source); err != nil {
			return "", err
		}
		i += step
	}
	return b.String(), nil
}

func decodeASCIIStrictOrRecover(data []byte, baseOffset int, strict bool, marker string, line, col int, source string) (string, error) {
	var b strings.Builder
	b.Grow(len(data))
	for i, by := range data {
		if by > 0x7F {
			if strict {
				return "", decodeFailureError("us-ascii", baseOffset+i+1, []byte{by}, line, col, source)
			}
			if err := appendCheckedString(&b, marker, line, col, source); err != nil {
				return "", err
			}
			continue
		}
		if err := appendCheckedRune(&b, rune(by), line, col, source); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

func readUTF16Unit(data []byte, i int, littleEndian bool) uint16 {
	if littleEndian {
		return uint16(data[i]) | uint16(data[i+1])<<8
	}
	return uint16(data[i])<<8 | uint16(data[i+1])
}

func decodeUTF16StrictOrRecover(data []byte, baseOffset int, littleEndian bool, canonical string, strict bool, marker string, line, col int, source string) (string, error) {
	var b strings.Builder
	b.Grow(len(data))
	for i := 0; i < len(data); {
		if i+1 >= len(data) {
			if strict {
				return "", decodeFailureError(canonical, baseOffset+i+1, data[i:i+1], line, col, source)
			}
			if err := appendCheckedString(&b, marker, line, col, source); err != nil {
				return "", err
			}
			break
		}
		u1 := readUTF16Unit(data, i, littleEndian)
		if u1 < 0xD800 || u1 > 0xDFFF {
			if err := appendCheckedRune(&b, rune(u1), line, col, source); err != nil {
				return "", err
			}
			i += 2
			continue
		}
		if u1 >= 0xDC00 {
			if strict {
				return "", decodeFailureError(canonical, baseOffset+i+1, data[i:i+2], line, col, source)
			}
			if err := appendCheckedString(&b, marker, line, col, source); err != nil {
				return "", err
			}
			i += 2
			continue
		}
		// High surrogate 0xD800..0xDBFF: must be followed by low surrogate 0xDC00..0xDFFF.
		if i+3 < len(data) {
			u2 := readUTF16Unit(data, i+2, littleEndian)
			if u2 >= 0xDC00 && u2 <= 0xDFFF {
				cp := 0x10000 + ((rune(u1) - 0xD800) << 10) + (rune(u2) - 0xDC00)
				if err := appendCheckedRune(&b, cp, line, col, source); err != nil {
					return "", err
				}
				i += 4
				continue
			}
		}
		if strict {
			return "", decodeFailureError(canonical, baseOffset+i+1, data[i:i+2], line, col, source)
		}
		if err := appendCheckedString(&b, marker, line, col, source); err != nil {
			return "", err
		}
		i += 2
	}
	return b.String(), nil
}

func singleByteTable(kind portableEncodingKind) *[128]rune {
	switch kind {
	case encISO8859_15:
		return &iso8859_15High
	case encWin1252:
		return &win1252High
	case encWin1251:
		return &win1251High
	case encKOI8R:
		return &koi8rHigh
	default:
		return nil
	}
}

func decodeSingleByteStrictOrRecover(data []byte, baseOffset int, kind portableEncodingKind, canonical string, strict bool, marker string, line, col int, source string) (string, error) {
	tbl := singleByteTable(kind)
	var b strings.Builder
	b.Grow(len(data) * 2)
	for i, by := range data {
		var r rune
		if by < 0x80 {
			r = rune(by)
		} else if tbl == nil {
			r = rune(by) // iso-8859-1 maps 0x80..0xFF 1:1 to U+0080..U+00FF
		} else {
			r = tbl[by-0x80]
		}
		if r == 0 && by >= 0x80 {
			if strict {
				return "", decodeFailureError(canonical, baseOffset+i+1, []byte{by}, line, col, source)
			}
			if err := appendCheckedString(&b, marker, line, col, source); err != nil {
				return "", err
			}
			continue
		}
		if err := appendCheckedRune(&b, r, line, col, source); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

func decodePortableBytes(raw []byte, encName, fnLabel string, strict bool, marker string, line, col int, source string) (string, error) {
	kind, canonical, ok := resolvePortableEncoding(encName)
	if !ok {
		return "", newError(
			"RuntimeError",
			line,
			col,
			source,
			fmt.Sprintf("%s: unsupported encoding %q", fnLabel, encName),
			"Supported encodings: utf-8, us-ascii, utf-16le, utf-16be, iso-8859-1, iso-8859-15, windows-1252, windows-1251, koi8-r.",
		)
	}
	data, baseOffset := stripMatchingBOM(raw, kind)
	switch kind {
	case encUTF8:
		return decodeUTF8StrictOrRecover(data, baseOffset, strict, marker, line, col, source)
	case encASCII:
		return decodeASCIIStrictOrRecover(data, baseOffset, strict, marker, line, col, source)
	case encUTF16LE:
		return decodeUTF16StrictOrRecover(data, baseOffset, true, canonical, strict, marker, line, col, source)
	case encUTF16BE:
		return decodeUTF16StrictOrRecover(data, baseOffset, false, canonical, strict, marker, line, col, source)
	default:
		return decodeSingleByteStrictOrRecover(data, baseOffset, kind, canonical, strict, marker, line, col, source)
	}
}

func (ev *Evaluator) execTextDetect(args []Value, line, col int) (Value, error) {
	raw, err := extractEaseBytes(args[0], "text:detect", line, col, ev.source)
	if err != nil {
		return nil, err
	}
	return detectBytesEncoding(raw), nil
}

func (ev *Evaluator) execTextDecode(args []Value, line, col int) (Value, error) {
	raw, err := extractEaseBytes(args[0], "text:decode", line, col, ev.source)
	if err != nil {
		return nil, err
	}
	encName, isStr := args[1].(string)
	if !isStr {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("text:decode encoding must be text, got %s", TypeName(args[1])), "Example: text:decode raw \"utf-8\"")
	}
	return decodePortableBytes(raw, encName, "text:decode", true, "", line, col, ev.source)
}

func (ev *Evaluator) execTextRecover(args []Value, line, col int) (Value, error) {
	raw, err := extractEaseBytes(args[0], "text:recover", line, col, ev.source)
	if err != nil {
		return nil, err
	}
	encName, isStr := args[1].(string)
	if !isStr {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("text:recover encoding must be text, got %s", TypeName(args[1])), "Example: text:recover raw \"utf-8\" \"?\"")
	}
	marker, isMarkerStr := args[2].(string)
	if !isMarkerStr {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("text:recover marker must be text, got %s", TypeName(args[2])), "Example: text:recover raw \"utf-8\" \"?\"")
	}
	return decodePortableBytes(raw, encName, "text:recover", false, marker, line, col, ev.source)
}

func matchTextPatternPrefix(s string, pos int, pat *resolvedTextPattern) (int, bool) {
	if pat == nil {
		return 0, false
	}
	endPos := -1
	matched := matchPatternThenContinue(s, pos, pat.segs, func(nextPos int) bool {
		endPos = nextPos
		return true
	})
	if !matched {
		return 0, false
	}
	return endPos, true
}

func extractTextByPattern(src string, pat *resolvedTextPattern, line, col int, easeSrc string) (*SequenceValue, error) {
	var hits []Value
	for pos := 0; pos < len(src); {
		if endPos, ok := matchTextPatternPrefix(src, pos, pat); ok {
			if endPos <= pos {
				return nil, newError(
					"RuntimeError",
					line,
					col,
					easeSrc,
					"text:extract pattern matched empty text \"\"",
					"Ensure every branch of the def pattern matches at least 1 character.",
				)
			}
			if len(hits) >= maxListSize {
				return nil, newError(
					"RuntimeError",
					line,
					col,
					easeSrc,
					fmt.Sprintf("text:extract result exceeds sequence limit (%d elements)", maxListSize),
					fmt.Sprintf("Keep extract results within %d elements.", maxListSize),
				)
			}
			hits = append(hits, src[pos:endPos])
			pos = endPos
			continue
		}
		_, w := utf8.DecodeRuneInString(src[pos:])
		if w <= 0 {
			w = 1
		}
		pos += w
	}
	return NewSequence("text", hits...), nil
}

func extractTextByLiteral(src, needle string, line, col int, easeSrc string) (*SequenceValue, error) {
	if needle == "" {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			easeSrc,
			"text:extract pattern cannot be empty \"\"",
			"Provide a non-empty search text or def-pattern.",
		)
	}
	var hits []Value
	for pos := 0; pos < len(src); {
		idx := strings.Index(src[pos:], needle)
		if idx < 0 {
			break
		}
		if len(hits) >= maxListSize {
			return nil, newError(
				"RuntimeError",
				line,
				col,
				easeSrc,
				fmt.Sprintf("text:extract result exceeds sequence limit (%d elements)", maxListSize),
				fmt.Sprintf("Keep extract results within %d elements.", maxListSize),
			)
		}
		hits = append(hits, needle)
		pos += idx + len(needle)
	}
	return NewSequence("text", hits...), nil
}

func (ev *Evaluator) execTextExtract(args []Value, line, col int) (Value, error) {
	src, isSrcStr := args[0].(string)
	if !isSrcStr {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("text:extract source must be text, got %s", TypeName(args[0])), "Pass a text value as the first argument to text:extract.")
	}
	if tp, isTP := args[1].(*TextPatternValue); isTP && tp != nil {
		return extractTextByPattern(src, tp.Pattern, line, col, ev.source)
	}
	needle, isNeedleStr := args[1].(string)
	if !isNeedleStr {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("text:extract pattern must be text, got %s", TypeName(args[1])), "Example: text:extract prose \"abc{Digit: 1}efg\" or text:extract prose \"needle\"")
	}
	return extractTextByLiteral(src, needle, line, col, ev.source)
}
