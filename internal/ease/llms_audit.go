package ease

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// MaxLlmsChars is the strict character budget (< 16000) enforced for llms.txt.
const MaxLlmsChars = 16000

var (
	reLlmsWord       = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
	reLlmsSectionHdr = regexp.MustCompile(`^(#{1,4}\s|[0-9]+\.\s+[A-Z]|\[[A-Z][A-Z0-9 _&/-]+\]|===\s)`)
)

// LlmsAuditResult summarizes the size, keyword/builtin coverage, and VERIFIED EXAMPLE status of llms.txt.
type LlmsAuditResult struct {
	Chars          int
	Lines          int
	SHA256Short    string
	RequiredCount  int
	CoveredCount   int
	MissingSymbols []string
	Assertions     int
	ExampleErr     error
}

// AuditLlmsTxt evaluates llmsText against the character budget, keyword/builtin coverage, and VERIFIED EXAMPLE checks.
func AuditLlmsTxt(llmsText string) LlmsAuditResult {
	sum := sha256.Sum256([]byte(llmsText))
	required := requiredLlmsSymbols()
	missing := missingLlmsSymbols(llmsText, required)

	res := LlmsAuditResult{
		Chars:          len(llmsText),
		Lines:          strings.Count(llmsText, "\n") + 1,
		SHA256Short:    hex.EncodeToString(sum[:])[:8],
		RequiredCount:  len(required),
		CoveredCount:   len(required) - len(missing),
		MissingSymbols: missing,
	}

	exampleSrc, err := ExtractVerifiedExample(llmsText)
	if err != nil {
		res.ExampleErr = err
		return res
	}
	rep, err := RunChecks(exampleSrc)
	if err != nil {
		res.ExampleErr = err
		return res
	}
	if rep.Failed > 0 {
		res.ExampleErr = fmt.Errorf("%d failed checks in VERIFIED EXAMPLE", rep.Failed)
		return res
	}
	res.Assertions = rep.Passed
	return res
}

func requiredLlmsSymbols() []string {
	required := make([]string, 0, len(keywords)+len(builtinArities))
	for kw := range keywords {
		required = append(required, kw)
	}
	for bi := range builtinArities {
		if _, isInternal := internalStdlibBuiltins[bi]; !isInternal {
			required = append(required, bi)
		}
	}
	sort.Strings(required)
	return required
}

func missingLlmsSymbols(llmsText string, required []string) []string {
	words := make(map[string]bool)
	for _, w := range reLlmsWord.FindAllString(llmsText, -1) {
		words[w] = true
	}
	var missing []string
	for _, r := range required {
		if !words[r] {
			missing = append(missing, r)
		}
	}
	return missing
}

// ExtractVerifiedExample locates and extracts the Ease snippet inside the VERIFIED EXAMPLE section.
func ExtractVerifiedExample(llmsText string) (string, error) {
	lines := strings.Split(strings.ReplaceAll(llmsText, "\r\n", "\n"), "\n")
	startIdx := findVerifiedExampleStart(lines)
	if startIdx < 0 {
		return "", fmt.Errorf("missing VERIFIED EXAMPLE section")
	}
	for startIdx < len(lines) && strings.TrimSpace(lines[startIdx]) == "" {
		startIdx++
	}
	if startIdx >= len(lines) {
		return "", fmt.Errorf("empty VERIFIED EXAMPLE section")
	}

	collected, err := collectVerifiedExampleLines(lines, startIdx)
	if err != nil {
		return "", err
	}
	src := strings.TrimSpace(strings.Join(collected, "\n"))
	if src == "" {
		return "", fmt.Errorf("empty VERIFIED EXAMPLE section")
	}
	return src, nil
}

func findVerifiedExampleStart(lines []string) int {
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.Contains(strings.ToUpper(trimmed), "VERIFIED EXAMPLE") &&
			(strings.EqualFold(trimmed, "VERIFIED EXAMPLE") || reLlmsSectionHdr.MatchString(trimmed)) {
			return i + 1
		}
	}
	return -1
}

func collectVerifiedExampleLines(lines []string, startIdx int) ([]string, error) {
	var collected []string
	if strings.HasPrefix(strings.TrimSpace(lines[startIdx]), "```") {
		for i := startIdx + 1; i < len(lines); i++ {
			if strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
				return collected, nil
			}
			collected = append(collected, lines[i])
		}
		return nil, fmt.Errorf("unclosed code fence in VERIFIED EXAMPLE section")
	}

	for i := startIdx; i < len(lines); i++ {
		if reLlmsSectionHdr.MatchString(strings.TrimSpace(lines[i])) {
			break
		}
		collected = append(collected, lines[i])
	}
	return collected, nil
}
