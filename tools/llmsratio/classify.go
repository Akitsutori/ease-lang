package main

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"ease-lang/internal/ease"
)

// maxGroupLines bounds the greedy search for multi-line constructs such as `def ... end`.
const maxGroupLines = 40

var placeholderRe = regexp.MustCompile(`<[A-Za-z_][A-Za-z0-9_]*>|<\.\.\.>`)

// substitutePlaceholders replaces `<Name>` notation with distinct valid identifiers so the
// parser sees ordinary Ease.
func substitutePlaceholders(src string) string {
	names := map[string]string{}
	return placeholderRe.ReplaceAllStringFunc(src, func(ph string) string {
		if _, ok := names[ph]; !ok {
			names[ph] = fmt.Sprintf("ph%d", len(names)+1)
		}
		return names[ph]
	})
}

func meaningfulTokens(src string) []ease.Token {
	toks, err := ease.NewLexer(src).Tokenize()
	if err != nil {
		return nil
	}
	var out []ease.Token
	for _, t := range toks {
		if t.Type != ease.TOK_EOF && t.Type != ease.TOK_NEWLINE {
			out = append(out, t)
		}
	}
	return out
}

// isBareIdentifier reports whether src is a single non-keyword identifier, e.g. a heading word.
func isBareIdentifier(src string) bool {
	toks := meaningfulTokens(src)
	return len(toks) == 1 && toks[0].Type == ease.TOK_IDENT
}

func isSingleToken(src string) bool {
	return len(meaningfulTokens(src)) == 1
}

// parsesAsCode reports whether the Ease parser (REPL mode, which also accepts statements)
// builds a complete AST from src.
func parsesAsCode(src string) bool {
	if strings.TrimSpace(src) == "" {
		return false
	}
	src = substitutePlaceholders(src)
	if isBareIdentifier(src) {
		return false
	}
	return syntaxOK(src + "\n")
}

// syntaxOK accepts a parse that fails only on name resolution (TypeError, ImportError):
// fragments legitimately mention types and modules they do not declare.
// Limitation: such an error may stop the parser early, so syntax after it stays unchecked.
func syntaxOK(src string) bool {
	_, err := ease.ParseProgramForRepl(src)
	if err == nil {
		return true
	}
	var easeErr *ease.EaseError
	return errors.As(err, &easeErr) && easeErr.Stage != "SyntaxError"
}
