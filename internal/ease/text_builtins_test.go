package ease

import (
	"bytes"
	"math"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTextDetectBVAAndMarkusKuhn(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
		want string
	}{
		// Boundary Value Analysis (BVA)
		{name: "empty", raw: []byte{}, want: "utf-8"},
		{name: "single_0x00", raw: []byte{0x00}, want: "utf-8"},
		{name: "single_0x7F", raw: []byte{0x7F}, want: "utf-8"},
		{name: "single_0x80_lone_cont", raw: []byte{0x80}, want: "unknown"},
		{name: "single_0xFE_impossible", raw: []byte{0xFE}, want: "unknown"},
		{name: "single_0xFF_impossible", raw: []byte{0xFF}, want: "unknown"},
		{name: "pure_utf8_bom", raw: []byte{0xEF, 0xBB, 0xBF}, want: "utf-8"},
		{name: "pure_utf16le_bom", raw: []byte{0xFF, 0xFE}, want: "utf-16le"},
		{name: "pure_utf16be_bom", raw: []byte{0xFE, 0xFF}, want: "utf-16be"},
		{name: "utf32le_bom_not_utf16le", raw: []byte{0xFF, 0xFE, 0x00, 0x00}, want: "unknown"},
		{name: "utf32le_bom_with_payload", raw: []byte{0xFF, 0xFE, 0x00, 0x00, 0x41, 0x00, 0x00, 0x00}, want: "unknown"},
		{name: "utf16le_odd_length_with_bom", raw: []byte{0xFF, 0xFE, 0x41}, want: "utf-16le"},
		{name: "utf16be_odd_length_with_bom", raw: []byte{0xFE, 0xFF, 0x41}, want: "utf-16be"},
		{name: "utf8_bom_valid_payload", raw: []byte{0xEF, 0xBB, 0xBF, 0xC3, 0xA4}, want: "utf-8"},
		{name: "utf8_bom_invalid_payload", raw: []byte{0xEF, 0xBB, 0xBF, 0xFF}, want: "unknown"},

		// UTF-8 Codepoint Boundaries (U+0000 .. U+10FFFF)
		{name: "cp_U+0080", raw: []byte{0xC2, 0x80}, want: "utf-8"},
		{name: "cp_U+07FF", raw: []byte{0xDF, 0xBF}, want: "utf-8"},
		{name: "cp_U+0800", raw: []byte{0xE0, 0xA0, 0x80}, want: "utf-8"},
		{name: "cp_U+D7FF", raw: []byte{0xED, 0x9F, 0xBF}, want: "utf-8"},
		{name: "cp_U+E000", raw: []byte{0xEE, 0x80, 0x80}, want: "utf-8"},
		{name: "cp_U+FFFF", raw: []byte{0xEF, 0xBF, 0xBF}, want: "utf-8"},
		{name: "cp_U+10000", raw: []byte{0xF0, 0x90, 0x80, 0x80}, want: "utf-8"},
		{name: "cp_U+10FFFF", raw: []byte{0xF4, 0x8F, 0xBF, 0xBF}, want: "utf-8"},
		{name: "cp_U+110000_oob", raw: []byte{0xF4, 0x90, 0x80, 0x80}, want: "unknown"},

		// Markus Kuhn UTF-8-test.txt (Sections 3-5)
		{name: "mk_cont_0x80", raw: []byte{0x80}, want: "unknown"},
		{name: "mk_cont_0xBF", raw: []byte{0xBF}, want: "unknown"},
		{name: "mk_lonely_2byte_0xC2", raw: []byte{0xC2, 0x20}, want: "unknown"},
		{name: "mk_lonely_3byte_0xE0", raw: []byte{0xE0, 0x20}, want: "unknown"},
		{name: "mk_lonely_4byte_0xF0", raw: []byte{0xF0, 0x20}, want: "unknown"},
		{name: "mk_truncated_2byte", raw: []byte{0xC2}, want: "unknown"},
		{name: "mk_truncated_3byte", raw: []byte{0xE0, 0xA0}, want: "unknown"},
		{name: "mk_truncated_4byte", raw: []byte{0xF0, 0x90, 0x80}, want: "unknown"},
		{name: "mk_overlong_C0_AF", raw: []byte{0xC0, 0xAF}, want: "unknown"},
		{name: "mk_overlong_C0_80", raw: []byte{0xC0, 0x80}, want: "unknown"},
		{name: "mk_overlong_E0_80_AF", raw: []byte{0xE0, 0x80, 0xAF}, want: "unknown"},
		{name: "mk_overlong_F0_80_80_AF", raw: []byte{0xF0, 0x80, 0x80, 0xAF}, want: "unknown"},
		{name: "mk_surrogate_U+D800", raw: []byte{0xED, 0xA0, 0x80}, want: "unknown"},
		{name: "mk_surrogate_U+DFFF", raw: []byte{0xED, 0xBF, 0xBF}, want: "unknown"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := detectBytesEncoding(tc.raw)
			if got != tc.want {
				t.Fatalf("detectBytesEncoding(%x) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestExtractEaseBytesValidation(t *testing.T) {
	badRuntime := []struct {
		name string
		val  Value
	}{
		{"negative", NewSequence("number", float64(-1))},
		{"over_255", NewSequence("number", float64(256))},
		{"fractional", NewSequence("number", 1.5)},
		{"nan", NewSequence("number", math.NaN())},
		{"pos_inf", NewSequence("number", math.Inf(1))},
		{"neg_inf", NewSequence("number", math.Inf(-1))},
	}
	for _, tc := range badRuntime {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := extractEaseBytes(tc.val, "text:detect", 1, 1, ""); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}

	if _, err := extractEaseBytes("abc", "text:detect", 1, 1, ""); err == nil || !strings.Contains(err.Error(), "TypeError") {
		t.Fatalf("expected TypeError for text input, got %v", err)
	}
	if _, err := extractEaseBytes(NewSequence("text", "a"), "text:detect", 1, 1, ""); err == nil || !strings.Contains(err.Error(), "TypeError") {
		t.Fatalf("expected TypeError for sequence of text, got %v", err)
	}
}

func TestTextModuleLanguageIntegration(t *testing.T) {
	src := `
import text
import text as txt

to classify raw returns text.encoding_kind
	-> txt:detect raw
end

test "text:detect integration and contextual text token"
	empty_b = sequence of number
	expect text:detect empty_b is "utf-8"
	expect classify (sequence 239, 187, 191, 195, 164) is "utf-8"
	expect classify (sequence 255, 254, 65, 0) is "utf-16le"
	expect classify (sequence 254, 255, 0, 65) is "utf-16be"
	expect classify (sequence 255, 254, 0, 0) is "unknown"
	expect classify (sequence 228) is "unknown"

	enc = text:detect (sequence 65)
	expect enc is text.encoding_kind
	label = match enc
		"utf-8"    -> "u8"
		"utf-16le" -> "u16le"
		"utf-16be" -> "u16be"
		"unknown"  -> "unk"
		else       -> "other"
	end
	expect label is "u8"
end
`
	runEaseTestSource(t, src)
}

func TestTextModuleStaticNegative(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "import_as_text_shadowing",
			src:  "import \"./foo.ease\" as text\n",
			want: "SyntaxError",
		},
		{
			name: "import_std_as_text_shadowing",
			src:  "import random as text\n",
			want: "SyntaxError",
		},
		{
			name: "detect_text_arg",
			src:  "import text\nto start\n  say text:detect \"abc\"\nend\nstart\n",
			want: "TypeError",
		},
		{
			name: "detect_text_seq_arg",
			src:  "import text\nto start\n  xs = sequence \"a\", \"b\"\n  say text:detect xs\nend\nstart\n",
			want: "TypeError",
		},
		{
			name: "internal_text_detect",
			src:  "to start\n  say text_detect (sequence 65)\nend\nstart\n",
			want: "TypeError",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseProgram(tc.src)
			if err == nil {
				t.Fatalf("expected %s, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func FuzzTextDetect(f *testing.F) {
	seeds := [][]byte{
		{},
		{0x00},
		{0xEF, 0xBB, 0xBF},
		{0xEF, 0xBB, 0xBF, 0xC3, 0xA4},
		{0xEF, 0xBB, 0xBF, 0xFF},
		{0xFF, 0xFE},
		{0xFF, 0xFE, 0x41, 0x00},
		{0xFF, 0xFE, 0x00, 0x00},
		{0xFE, 0xFF, 0x00, 0x41},
		{0xC0, 0xAF},
		{0xED, 0xA0, 0x80},
		{0xF4, 0x90, 0x80, 0x80},
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		got := detectBytesEncoding(raw)
		switch got {
		case "utf-8":
			if bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
				if !utf8.Valid(raw[3:]) {
					t.Fatalf("returned utf-8 for invalid UTF-8 after BOM: %x", raw)
				}
			} else if !utf8.Valid(raw) {
				t.Fatalf("returned utf-8 for invalid UTF-8: %x", raw)
			}
		case "utf-16le":
			if !bytes.HasPrefix(raw, []byte{0xFF, 0xFE}) || bytes.HasPrefix(raw, []byte{0xFF, 0xFE, 0x00, 0x00}) {
				t.Fatalf("returned utf-16le without valid UTF-16LE BOM: %x", raw)
			}
		case "utf-16be":
			if !bytes.HasPrefix(raw, []byte{0xFE, 0xFF}) {
				t.Fatalf("returned utf-16be without UTF-16BE BOM: %x", raw)
			}
		case "unknown":
			// valid fallback
		default:
			t.Fatalf("unexpected encoding_kind %q", got)
		}
	})
}
