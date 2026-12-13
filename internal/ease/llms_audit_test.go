package ease

import (
	"slices"
	"strings"
	"testing"
)

func TestExtractVerifiedExample(t *testing.T) {
	t.Run("fenced markdown section", func(t *testing.T) {
		doc := "# Spec\n\n## VERIFIED EXAMPLE\n\n```ease\nx = 1\nassert x == 1\n```\n\n## Next\n"
		got, err := ExtractVerifiedExample(doc)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "x = 1\nassert x == 1"
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("plain section with CRLF", func(t *testing.T) {
		doc := "INTRO\r\nVERIFIED EXAMPLE\r\n\r\nx = 2\r\nassert x == 2\r\n## END\r\n"
		got, err := ExtractVerifiedExample(doc)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "x = 2\nassert x == 2"
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("missing section", func(t *testing.T) {
		if _, err := ExtractVerifiedExample("# Only Intro\n"); err == nil {
			t.Fatal("expected error for missing VERIFIED EXAMPLE")
		}
	})

	t.Run("empty section", func(t *testing.T) {
		if _, err := ExtractVerifiedExample("## VERIFIED EXAMPLE\n\n   \n"); err == nil {
			t.Fatal("expected error for empty VERIFIED EXAMPLE")
		}
	})

	t.Run("unclosed code fence", func(t *testing.T) {
		if _, err := ExtractVerifiedExample("## VERIFIED EXAMPLE\n```ease\nx = 1\n"); err == nil {
			t.Fatal("expected error for unclosed code fence")
		}
	})
}

func TestMissingLlmsSymbols(t *testing.T) {
	text := "Ease supports `let`, `if`, and `print_line`."
	required := []string{"let", "if", "print", "print_line", "while"}
	got := missingLlmsSymbols(text, required)
	want := []string{"print", "while"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestAuditLlmsTxt(t *testing.T) {
	t.Run("valid snippet with missing symbols", func(t *testing.T) {
		doc := "## VERIFIED EXAMPLE\n```ease\ntest \"ok\"\n    expect 1 + 1 is 2\nend\n```\n"
		res := AuditLlmsTxt(doc)
		if res.Chars != len(doc) {
			t.Fatalf("Chars=%d, want %d", res.Chars, len(doc))
		}
		if res.Lines != strings.Count(doc, "\n")+1 {
			t.Fatalf("Lines=%d, want %d", res.Lines, strings.Count(doc, "\n")+1)
		}
		if len(res.SHA256Short) != 8 {
			t.Fatalf("SHA256Short=%q, want 8 hex chars", res.SHA256Short)
		}
		if res.RequiredCount == 0 || len(res.MissingSymbols) == 0 {
			t.Fatalf("expected non-empty required (%d) and missing (%d)", res.RequiredCount, len(res.MissingSymbols))
		}
		if res.CoveredCount+len(res.MissingSymbols) != res.RequiredCount {
			t.Fatalf("coverage mismatch: covered=%d missing=%d required=%d",
				res.CoveredCount, len(res.MissingSymbols), res.RequiredCount)
		}
		if res.ExampleErr != nil {
			t.Fatalf("unexpected ExampleErr: %v", res.ExampleErr)
		}
		if res.Assertions != 1 {
			t.Fatalf("Assertions=%d, want 1", res.Assertions)
		}
	})

	t.Run("failing verified example", func(t *testing.T) {
		doc := "## VERIFIED EXAMPLE\n```ease\ntest \"fail\"\n    expect 1 is 2\nend\n```\n"
		res := AuditLlmsTxt(doc)
		if res.ExampleErr == nil {
			t.Fatal("expected ExampleErr for failing assertion")
		}
	})
}
