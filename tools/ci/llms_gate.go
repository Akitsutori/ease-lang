package main

import (
	"fmt"
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"ease-lang/internal/ease"
)

const maxLlmsChars = 16000

var internalBuiltins = map[string]bool{
	"http_call": true, "net_serve_http": true, "net_reply_text": true, "net_reply_json": true,
	"net_serve_tcp": true, "net_send": true, "screen_open": true, "screen_present": true,
	"screen_clear": true, "screen_draw": true, "screen_show": true, "rand_roll": true,
	"rand_pick": true, "rand_shuffle": true, "synth_play": true, "synth_stop": true,
	"sys_args": true, "sys_env": true, "sys_exit": true, "sys_remove": true, "sys_run": true,
	"sys_now": true, "sys_clock": true,
}

func (c *ciContext) stepLlmsGate() error {
	llmsBytes, err := os.ReadFile("llms.txt")
	if err != nil {
		return fmt.Errorf("read llms.txt: %w", err)
	}
	llmsText := string(llmsBytes)
	if len(llmsText) >= maxLlmsChars {
		return fmt.Errorf("llms.txt exceeds character budget: %d chars (must be < %d)", len(llmsText), maxLlmsChars)
	}

	kwKeys, err := extractMapStringKeys(filepath.Join("internal", "ease", "token.go"), "keywords")
	if err != nil {
		return err
	}
	biKeys, err := extractMapStringKeys(filepath.Join("internal", "ease", "builtins.go"), "builtinArities")
	if err != nil {
		return err
	}

	var required []string
	required = append(required, kwKeys...)
	for _, b := range biKeys {
		if !internalBuiltins[b] {
			required = append(required, b)
		}
	}
	sort.Strings(required)

	if missing := missingLlmsSymbols(llmsText, required); len(missing) > 0 {
		return fmt.Errorf("llms.txt missing keywords/builtins: %s", strings.Join(missing, ", "))
	}

	exampleSrc, err := extractVerifiedExample(llmsText)
	if err != nil {
		return fmt.Errorf("llms.txt %w", err)
	}
	rep, err := ease.RunChecks(exampleSrc)
	if err != nil {
		return fmt.Errorf("llms.txt VERIFIED EXAMPLE failed: %w", err)
	}
	if rep.Failed > 0 {
		return fmt.Errorf("llms.txt VERIFIED EXAMPLE had %d failed checks", rep.Failed)
	}
	fmt.Printf("  %d/%d chars (< %d); %d/%d keywords/builtins covered; VERIFIED EXAMPLE passed (%d assertions)\n",
		len(llmsText), maxLlmsChars, maxLlmsChars, len(required), len(required), rep.Passed)
	return nil
}

func missingLlmsSymbols(llmsText string, required []string) []string {
	words := make(map[string]bool)
	reWord := regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
	for _, w := range reWord.FindAllString(llmsText, -1) {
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

func extractVerifiedExample(llmsText string) (string, error) {
	lines := strings.Split(strings.ReplaceAll(llmsText, "\r\n", "\n"), "\n")
	reSectionHdr := regexp.MustCompile(`^(#{1,4}\s|[0-9]+\.\s+[A-Z]|\[[A-Z][A-Z0-9 _&/-]+\]|===\s)`)
	startIdx := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.Contains(strings.ToUpper(trimmed), "VERIFIED EXAMPLE") &&
			(strings.EqualFold(trimmed, "VERIFIED EXAMPLE") || reSectionHdr.MatchString(trimmed)) {
			startIdx = i + 1
			break
		}
	}
	if startIdx < 0 {
		return "", fmt.Errorf("missing VERIFIED EXAMPLE section")
	}
	for startIdx < len(lines) && strings.TrimSpace(lines[startIdx]) == "" {
		startIdx++
	}
	if startIdx >= len(lines) {
		return "", fmt.Errorf("empty VERIFIED EXAMPLE section")
	}
	var collected []string
	if strings.HasPrefix(strings.TrimSpace(lines[startIdx]), "```") {
		closed := false
		for i := startIdx + 1; i < len(lines); i++ {
			if strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
				closed = true
				break
			}
			collected = append(collected, lines[i])
		}
		if !closed {
			return "", fmt.Errorf("unclosed code fence in VERIFIED EXAMPLE section")
		}
	} else {
		for i := startIdx; i < len(lines); i++ {
			trimmed := strings.TrimSpace(lines[i])
			if reSectionHdr.MatchString(trimmed) {
				break
			}
			collected = append(collected, lines[i])
		}
	}
	src := strings.TrimSpace(strings.Join(collected, "\n"))
	if src == "" {
		return "", fmt.Errorf("empty VERIFIED EXAMPLE section")
	}
	return src, nil
}

func extractMapStringKeys(goFile, varName string) ([]string, error) {
	fset := token.NewFileSet()
	f, err := goparser.ParseFile(fset, goFile, nil, 0)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", goFile, err)
	}
	var keys []string
	for _, decl := range f.Decls {
		gd, ok := decl.(*goast.GenDecl)
		if !ok {
			continue
		}
		for _, sp := range gd.Specs {
			vs, ok := sp.(*goast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if name.Name != varName || i >= len(vs.Values) {
					continue
				}
				cl, ok := vs.Values[i].(*goast.CompositeLit)
				if !ok {
					continue
				}
				for _, elt := range cl.Elts {
					kv, ok := elt.(*goast.KeyValueExpr)
					if !ok {
						continue
					}
					bl, ok := kv.Key.(*goast.BasicLit)
					if ok && bl.Kind == token.STRING {
						if unq, unqErr := strconv.Unquote(bl.Value); unqErr == nil {
							keys = append(keys, unq)
						}
					}
				}
			}
		}
	}
	return keys, nil
}
