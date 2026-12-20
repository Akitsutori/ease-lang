// Command llmsratio measures how much of llms.txt is Ease syntax versus free text.
// A fragment counts as code only if the Ease parser accepts it; see classify.go.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
)

type sectionStats struct {
	Title string `json:"title"`
	Line  int    `json:"line"`
	Code  int    `json:"code"`
	Prose int    `json:"prose"`
}

type report struct {
	Code         int            `json:"code"`
	Prose        int            `json:"prose"`
	CodeShare    float64        `json:"code_share"`
	Sections     []sectionStats `json:"sections"`
	BrokenFenced []int          `json:"broken_fenced_lines"`
}

func main() {
	path := flag.String("file", "llms.txt", "file to measure")
	asJSON := flag.Bool("json", false, "print JSON instead of a table")
	verbose := flag.Bool("v", false, "list every line with its verdict")
	flag.Parse()

	src, err := os.ReadFile(*path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	lines := classifyLines(string(src))
	rep := buildReport(lines)
	if *verbose {
		printLines(lines)
	}
	if *asJSON {
		out, _ := json.MarshalIndent(rep, "", "  ")
		fmt.Println(string(out))
		return
	}
	printTable(rep)
}

func buildReport(lines []lineClass) report {
	var rep report
	cur := sectionStats{Title: "(start)", Line: 1}
	for _, l := range lines {
		if isHeading(lines, l.Line-1) {
			rep.Sections = appendSection(rep.Sections, cur)
			cur = sectionStats{Title: strings.TrimSpace(l.Text), Line: l.Line}
		}
		cur.Code += l.Code
		cur.Prose += l.Prose
		rep.Code += l.Code
		rep.Prose += l.Prose
		if l.FenceFail {
			rep.BrokenFenced = append(rep.BrokenFenced, l.Line)
		}
	}
	rep.Sections = appendSection(rep.Sections, cur)
	if total := rep.Code + rep.Prose; total > 0 {
		rep.CodeShare = float64(rep.Code) / float64(total)
	}
	return rep
}

func appendSection(list []sectionStats, s sectionStats) []sectionStats {
	if s.Code+s.Prose == 0 {
		return list
	}
	return append(list, s)
}

// isHeading: a short prose line without closing punctuation, standing alone between blank lines.
func isHeading(lines []lineClass, i int) bool {
	l := lines[i]
	text := strings.TrimSpace(l.Text)
	if text == "" || l.Code > 0 || l.InFence || l.Fence || len(strings.Fields(text)) > 6 {
		return false
	}
	if strings.ContainsAny(text[len(text)-1:], ".:;,)`") {
		return false
	}
	return blankAt(lines, i-1) && blankAt(lines, i+1)
}

func blankAt(lines []lineClass, i int) bool {
	return i < 0 || i >= len(lines) || strings.TrimSpace(lines[i].Text) == ""
}

func printTable(rep report) {
	fmt.Printf("%-40s %6s %6s %6s\n", "section", "code", "prose", "code%")
	for _, s := range rep.Sections {
		fmt.Printf("%-40.40s %6d %6d %5.0f%%\n", s.Title, s.Code, s.Prose, share(s.Code, s.Prose))
	}
	fmt.Printf("%-40s %6d %6d %5.0f%%\n", "TOTAL", rep.Code, rep.Prose, share(rep.Code, rep.Prose))
	if len(rep.BrokenFenced) > 0 {
		fmt.Printf("fenced lines that do not parse as Ease: %v\n", rep.BrokenFenced)
	}
}

func share(code, prose int) float64 {
	if code+prose == 0 {
		return 0
	}
	return 100 * float64(code) / float64(code+prose)
}

func printLines(lines []lineClass) {
	for _, l := range lines {
		mark := "P"
		switch {
		case l.FenceFail:
			mark = "!"
		case l.Code > 0 && l.Prose == 0:
			mark = "C"
		case l.Code > 0:
			mark = "c"
		}
		fmt.Printf("%4d %s %s\n", l.Line, mark, l.Text)
	}
}
