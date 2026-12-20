package main

import (
	"regexp"
	"strings"
	"unicode"
)

// lineClass is the verdict for one source line.
type lineClass struct {
	Line      int
	Text      string
	Code      int  // non-space runes counted as Ease syntax
	Prose     int  // non-space runes counted as free text or markup
	Fence     bool // line is a ``` marker
	InFence   bool // line sits inside a fenced block
	FenceFail bool // inside a fence but not parseable as Ease
}

var inlineCodeRe = regexp.MustCompile("`([^`]+)`")

func nonSpace(s string) int {
	n := 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

// classifyLines assigns every line of src to code or prose.
func classifyLines(src string) []lineClass {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	out := make([]lineClass, len(lines))
	for i, text := range lines {
		out[i] = lineClass{Line: i + 1, Text: text}
	}
	markFences(out)
	for _, run := range runsOf(out) {
		classifyRun(out[run[0]:run[1]])
	}
	return out
}

// markFences flags ``` marker lines and the lines between them.
func markFences(lines []lineClass) {
	inside := false
	for i := range lines {
		if strings.HasPrefix(strings.TrimSpace(lines[i].Text), "```") {
			lines[i].Fence = true
			lines[i].Prose = nonSpace(lines[i].Text)
			inside = !inside
			continue
		}
		lines[i].InFence = inside
	}
}

// runsOf returns [start,end) ranges of consecutive non-blank, non-marker lines that share
// the same fence state. Multi-line constructs are only searched within one run.
func runsOf(lines []lineClass) [][2]int {
	var runs [][2]int
	start := -1
	for i := 0; i <= len(lines); i++ {
		if i < len(lines) && start >= 0 && lines[i].InFence != lines[start].InFence {
			runs = append(runs, [2]int{start, i})
			start = -1
		}
		// Blank lines end a prose run but not a fenced block: examples contain blank lines.
		blank := i < len(lines) && !lines[i].InFence && strings.TrimSpace(lines[i].Text) == ""
		breaks := i == len(lines) || lines[i].Fence || blank
		if breaks && start >= 0 {
			runs = append(runs, [2]int{start, i})
			start = -1
		}
		if !breaks && start < 0 {
			start = i
		}
	}
	return runs
}

// classifyRun greedily takes the longest prefix of lines that parses as Ease; lines that
// start no parseable group fall back to inline classification.
func classifyRun(lines []lineClass) {
	for i := 0; i < len(lines); {
		n := longestParseable(lines[i:])
		if n == 0 {
			classifyInline(&lines[i])
			i++
			continue
		}
		for k := i; k < i+n; k++ {
			lines[k].Code = nonSpace(lines[k].Text)
		}
		i += n
	}
}

// longestParseable searches a whole fenced block (examples import and declare what later
// lines use), but caps prose runs, where long parseable groups do not occur.
func longestParseable(lines []lineClass) int {
	limit := len(lines)
	if !lines[0].InFence {
		limit = min(limit, maxGroupLines)
	}
	for n := limit; n >= 1; n-- {
		if parsesAsCode(joinText(lines[:n])) {
			return n
		}
	}
	return 0
}

func joinText(lines []lineClass) string {
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = l.Text
	}
	return strings.Join(parts, "\n")
}

// classifyInline counts parseable backtick fragments as code; backticks and the rest are prose.
// Inside a fence there is no inline markup, so an unparseable line is a broken example.
func classifyInline(l *lineClass) {
	if l.InFence {
		l.Prose = nonSpace(l.Text)
		l.FenceFail = true
		return
	}
	code := 0
	for _, m := range inlineCodeRe.FindAllStringSubmatch(l.Text, -1) {
		if inlineIsCode(m[1]) {
			code += nonSpace(m[1])
		}
	}
	l.Code = code
	l.Prose = nonSpace(l.Text) - code
}

// inlineIsCode: backticks already mark intent, so a lone identifier or keyword counts too.
func inlineIsCode(frag string) bool {
	return parsesAsCode(frag) || isSingleToken(substitutePlaceholders(frag))
}
