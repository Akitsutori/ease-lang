package main

import "testing"

func codeAndProse(t *testing.T, src string) (code, prose int) {
	t.Helper()
	for _, l := range classifyLines(src) {
		code += l.Code
		prose += l.Prose
	}
	return code, prose
}

func TestUnionIsCodeButMarkdownTableIsProse(t *testing.T) {
	if code, prose := codeAndProse(t, `def Color = "red" | "blue"`); code == 0 || prose != 0 {
		t.Fatalf("union: code=%d prose=%d, want all code", code, prose)
	}
	if code, _ := codeAndProse(t, "| Field | Type |\n|---|---|"); code != 0 {
		t.Fatalf("markdown table counted %d code chars", code)
	}
}

func TestHeadingWordIsProseAndStartsSection(t *testing.T) {
	src := "Blocks\n\ndef Color = \"red\" | \"blue\"\n"
	if code, _ := codeAndProse(t, "Blocks"); code != 0 {
		t.Fatalf("heading word counted as code")
	}
	rep := buildReport(classifyLines(src))
	if len(rep.Sections) != 1 || rep.Sections[0].Title != "Blocks" {
		t.Fatalf("want one section named Blocks, got %+v", rep.Sections)
	}
}

func TestSentenceOfValidIdentifiersIsProse(t *testing.T) {
	if code, _ := codeAndProse(t, "Every block closes with end on its own line."); code != 0 {
		t.Fatalf("sentence counted %d code chars", code)
	}
}

func TestPlaceholdersParseAsCode(t *testing.T) {
	src := "to <verb_fn> <p1> returns <Type> -> <expr>"
	if code, prose := codeAndProse(t, src); code == 0 || prose != 0 {
		t.Fatalf("placeholder line: code=%d prose=%d", code, prose)
	}
}

func TestMultiLineBlockIsCodeAsAWhole(t *testing.T) {
	src := "to start\n  x = 1\n  say x\nend"
	if code, prose := codeAndProse(t, src); prose != 0 || code != nonSpace(src) {
		t.Fatalf("block: code=%d prose=%d", code, prose)
	}
}

func TestOnlyBacktickContentCountsAsCode(t *testing.T) {
	src := "Use `x = 1` here."
	code, prose := codeAndProse(t, src)
	if code != nonSpace("x = 1") || prose != nonSpace(src)-code {
		t.Fatalf("inline: code=%d prose=%d", code, prose)
	}
}

func TestFencedBlockWithBlankLineStaysOneUnit(t *testing.T) {
	src := "```ease\nimport network\n\nto h reqs\n  req = take reqs\n  network:reply_text req 200 \"ok\"\nend\n```"
	for _, l := range classifyLines(src) {
		if l.FenceFail {
			t.Fatalf("line %d %q reported broken", l.Line, l.Text)
		}
	}
}

func TestBrokenFencedLineIsReported(t *testing.T) {
	src := "```ease\nget <xs> <pos> [or <fb>]\n```"
	rep := buildReport(classifyLines(src))
	if len(rep.BrokenFenced) != 1 || rep.BrokenFenced[0] != 2 {
		t.Fatalf("want line 2 reported, got %v", rep.BrokenFenced)
	}
}

func TestTypePlaceholderStaysPascalCase(t *testing.T) {
	src := "def <Rec>\n  n = 0\nend"
	if code, prose := codeAndProse(t, src); prose != 0 || code != nonSpace(src) {
		t.Fatalf("record with placeholder name: code=%d prose=%d", code, prose)
	}
}

func TestStatementLegalOnlyInBodiesIsCode(t *testing.T) {
	src := "loop over xs\n  say it\nend"
	if code, prose := codeAndProse(t, src); prose != 0 || code != nonSpace(src) {
		t.Fatalf("loop fragment: code=%d prose=%d", code, prose)
	}
}
