package llama

import (
	"regexp"
	"strings"
)

var (
	easeFenceRe = regexp.MustCompile("(?is)```ease\\s*\\r?\\n(.*?)```")
	anyFenceRe  = regexp.MustCompile("(?s)```[a-zA-Z0-9_-]*\\s*\\r?\\n(.*?)```")
)

// ExtractCode returns the longest ```ease block, else the longest fenced block, else the raw text.
func ExtractCode(raw string) string {
	if best := longestGroup(easeFenceRe, raw); best != "" {
		return best
	}
	if best := longestGroup(anyFenceRe, raw); best != "" {
		return best
	}
	return strings.TrimSpace(raw)
}

func longestGroup(re *regexp.Regexp, raw string) string {
	best := ""
	for _, m := range re.FindAllStringSubmatch(raw, -1) {
		if cand := strings.TrimSpace(m[1]); len(cand) > len(best) {
			best = cand
		}
	}
	return best
}
