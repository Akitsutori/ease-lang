package ease

import (
	"bytes"
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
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

func TestTextDecodeTablesMatchXText(t *testing.T) {
	checks := []struct {
		name string
		tbl  *[128]rune
		cm   *charmap.Charmap
	}{
		{"windows-1252", &win1252High, charmap.Windows1252},
		{"windows-1251", &win1251High, charmap.Windows1251},
		{"iso-8859-15", &iso8859_15High, charmap.ISO8859_15},
		{"koi8-r", &koi8rHigh, charmap.KOI8R},
	}
	for _, ch := range checks {
		dec := ch.cm.NewDecoder()
		for b := 0x80; b <= 0xFF; b++ {
			out, err := dec.Bytes([]byte{byte(b)})
			if err != nil {
				t.Fatalf("%s byte 0x%02X decode err: %v", ch.name, b, err)
			}
			r, _ := utf8.DecodeRune(out)
			want := r
			if r == utf8.RuneError {
				want = 0
			}
			if got := ch.tbl[b-0x80]; got != want {
				t.Fatalf("%s[0x%02X] = %U, want %U", ch.name, b, got, want)
			}
		}
	}
}

func TestTextDecodeAndRecoverBVAAndMarkusKuhn(t *testing.T) {
	// 1. Valid decoding across all 9 portable encodings + BOM stripping
	okCases := []struct {
		name string
		raw  []byte
		enc  string
		want string
	}{
		{"empty_utf8", []byte{}, "utf-8", ""},
		{"empty_utf16le", []byte{}, "utf-16le", ""},
		{"bom_only_utf8", []byte{0xEF, 0xBB, 0xBF}, "utf-8", ""},
		{"bom_only_utf16le", []byte{0xFF, 0xFE}, "utf-16le", ""},
		{"bom_only_utf16be", []byte{0xFE, 0xFF}, "utf-16be", ""},
		{"ascii_00_7f", []byte{0x00, 0x41, 0x7F}, "us-ascii", "\x00A\x7F"},
		{"utf8_nfd_preserved", []byte{0x65, 0xCC, 0x81}, "utf-8", "e\u0301"},
		{"utf16le_supplementary", []byte{0xFF, 0xFE, 0x3D, 0xD8, 0x00, 0xDE}, "utf-16le", "😀"},
		{"utf16be_supplementary", []byte{0xFE, 0xFF, 0xD8, 0x3D, 0xDE, 0x00}, "utf-16be", "😀"},
		{"iso8859_1_a4", []byte{0xA4, 0xE4}, "latin1", "¤ä"},
		{"iso8859_15_a4", []byte{0xA4, 0xE4}, "latin9", "€ä"},
		{"win1252_euro", []byte{0x80, 0x20, 0xE4}, "cp1252", "€ ä"},
		{"win1251_privet", []byte{0xEF, 0xF0, 0xE8, 0xE2, 0xE5, 0xF2}, "cp1251", "привет"},
		{"koi8r_privet", []byte{0xF0, 0xD2, 0xC9, 0xD7, 0xC5, 0xD4}, "koi8r", "Привет"},
	}
	for _, tc := range okCases {
		t.Run("ok_"+tc.name, func(t *testing.T) {
			got, err := decodePortableBytes(tc.raw, tc.enc, "text:decode", true, "", 1, 1, "")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}

	// 2. Pedagogical RuntimeError diagnostics on invalid sequences
	errCases := []struct {
		name       string
		raw        []byte
		enc        string
		wantSubstr []string
		recoverX   string
	}{
		{
			name:       "utf8_overlong_C0_AF",
			raw:        []byte{0x41, 0xC0, 0xAF, 0x42},
			enc:        "utf-8",
			wantSubstr: []string{`"utf-8"`, "byte 2", "[C0]", "Hint:", "text:recover"},
			recoverX:   "AXXB",
		},
		{
			name:       "utf8_surrogate_ED_A0_80",
			raw:        []byte{0xED, 0xA0, 0x80, 0x21},
			enc:        "utf-8",
			wantSubstr: []string{`"utf-8"`, "byte 1", "[ED]", "Hint:"},
			recoverX:   "XXX!",
		},
		{
			name:       "utf8_truncated_4byte",
			raw:        []byte{0x41, 0xF0, 0x90, 0x42},
			enc:        "utf-8",
			wantSubstr: []string{`"utf-8"`, "byte 2", "[F0 90]"},
			recoverX:   "AXB",
		},
		{
			name:       "ascii_0x80",
			raw:        []byte{0x41, 0x80, 0x42},
			enc:        "us-ascii",
			wantSubstr: []string{`"us-ascii"`, "byte 2", "[80]"},
			recoverX:   "AXB",
		},
		{
			name:       "utf16le_odd_trailing_after_bom",
			raw:        []byte{0xFF, 0xFE, 0x41},
			enc:        "utf-16le",
			wantSubstr: []string{`"utf-16le"`, "byte 3", "[41]"},
			recoverX:   "X",
		},
		{
			name:       "utf16le_unpaired_high_surrogate",
			raw:        []byte{0x00, 0xD8, 0x41, 0x00},
			enc:        "utf-16le",
			wantSubstr: []string{`"utf-16le"`, "byte 1", "[00 D8]"},
			recoverX:   "XA",
		},
		{
			name:       "utf16be_unpaired_low_surrogate",
			raw:        []byte{0xDC, 0x00, 0x00, 0x41},
			enc:        "utf-16be",
			wantSubstr: []string{`"utf-16be"`, "byte 1", "[DC 00]"},
			recoverX:   "XA",
		},
		{
			name:       "win1252_gap_0x81",
			raw:        []byte{0x41, 0x81, 0x8D, 0x8F, 0x90, 0x9D, 0x42},
			enc:        "windows-1252",
			wantSubstr: []string{`"windows-1252"`, "byte 2", "[81]"},
			recoverX:   "AXXXXXB",
		},
		{
			name:       "win1251_gap_0x98",
			raw:        []byte{0x41, 0x98, 0x42},
			enc:        "windows-1251",
			wantSubstr: []string{`"windows-1251"`, "byte 2", "[98]"},
			recoverX:   "AXB",
		},
	}
	for _, tc := range errCases {
		t.Run("err_"+tc.name, func(t *testing.T) {
			_, err := decodePortableBytes(tc.raw, tc.enc, "text:decode", true, "", 1, 1, "")
			if err == nil {
				t.Fatalf("expected RuntimeError, got nil")
			}
			for _, sub := range tc.wantSubstr {
				if !strings.Contains(err.Error(), sub) {
					t.Fatalf("expected %q in error %q", sub, err.Error())
				}
			}
			rec, recErr := decodePortableBytes(tc.raw, tc.enc, "text:recover", false, "X", 1, 1, "")
			if recErr != nil {
				t.Fatalf("unexpected recover error: %v", recErr)
			}
			if rec != tc.recoverX {
				t.Fatalf("recover = %q, want %q", rec, tc.recoverX)
			}
		})
	}

	// 3. Unsupported encoding fails for both decode and recover
	if _, err := decodePortableBytes([]byte{65}, "ebcdic", "text:decode", true, "", 1, 1, ""); err == nil || !strings.Contains(err.Error(), "unsupported encoding") {
		t.Fatalf("expected unsupported encoding error for decode, got %v", err)
	}
	if _, err := decodePortableBytes([]byte{65}, "ebcdic", "text:recover", false, "X", 1, 1, ""); err == nil || !strings.Contains(err.Error(), "unsupported encoding") {
		t.Fatalf("expected unsupported encoding error for recover, got %v", err)
	}
}

func FuzzTextDecodeRecover(f *testing.F) {
	seeds := [][]byte{
		{},
		{0x41},
		{0xEF, 0xBB, 0xBF, 0xC3, 0xA4},
		{0xFF, 0xFE, 0x41, 0x00},
		{0xFF, 0xFE, 0x41},
		{0xFE, 0xFF, 0xD8, 0x3D, 0xDE, 0x00},
		{0x81, 0x98, 0xC0, 0xAF, 0xED, 0xA0, 0x80},
	}
	for _, s := range seeds {
		f.Add(s)
	}
	encs := []string{"utf-8", "us-ascii", "utf-16le", "utf-16be", "iso-8859-1", "iso-8859-15", "windows-1252", "windows-1251", "koi8-r"}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if detectBytesEncoding(raw) == "utf-8" {
			dec, err := decodePortableBytes(raw, "utf-8", "text:decode", true, "", 1, 1, "")
			if err != nil {
				t.Fatalf("decode failed for valid utf-8 %x: %v", raw, err)
			}
			rec, recErr := decodePortableBytes(raw, "utf-8", "text:recover", false, "X", 1, 1, "")
			if recErr != nil {
				t.Fatalf("recover failed for valid utf-8 %x: %v", raw, recErr)
			}
			if dec != rec {
				t.Fatalf("decode != recover for valid utf-8 %x: %q vs %q", raw, dec, rec)
			}
		}
		for _, enc := range encs {
			rec, err := decodePortableBytes(raw, enc, "text:recover", false, "?", 1, 1, "")
			if err != nil {
				t.Fatalf("recover(%s) failed: %v", enc, err)
			}
			if !utf8.ValidString(rec) {
				t.Fatalf("recover(%s) produced invalid UTF-8: %x", enc, rec)
			}
		}
	})
}
