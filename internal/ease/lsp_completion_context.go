// CONTRACT: internal/ease/lsp_completion_context.go
// Purpose: Cursor lexing, live-line context scanners, and best-effort snippet parsing for completion.
// Forbidden: No completion ranking/rendering, no disk caching, no AST mutation.
// Depends-On: ast.go, lexer.go, parser.go, lsp_scope.go.
// Exports: none (package-internal LSP completion context helpers).

package ease

import (
	"errors"
	"maps"
	"strings"
	"unicode/utf16"
)

type completionLineSlice struct {
	lines      []string
	lineIdx    int
	cursorLine int
	prefix     string
	suffix     string
	outOfRange bool
}

func sliceLineAtUTF16Pos(src string, pos LSPPosition) completionLineSlice {
	lines := splitLinesNormalized(src)
	if pos.Line < 0 || pos.Line >= len(lines) {
		cursorLine := max(pos.Line+1, 1)
		return completionLineSlice{
			lines:      lines,
			lineIdx:    pos.Line,
			cursorLine: cursorLine,
			outOfRange: true,
		}
	}
	lineText := lines[pos.Line]
	targetU16 := max(pos.Character, 0)
	u16 := 0
	byteOff := len(lineText)
	for i, r := range lineText {
		if u16 >= targetU16 {
			byteOff = i
			break
		}
		step := max(utf16.RuneLen(r), 1)
		u16 += step
	}
	return completionLineSlice{
		lines:      lines,
		lineIdx:    pos.Line,
		cursorLine: pos.Line + 1,
		prefix:     lineText[:byteOff],
		suffix:     lineText[byteOff:],
	}
}

type cursorLexState struct {
	suppress        bool
	inOpenQuote     bool
	beforeQuote     string
	partialQuote    string
	effectiveLine   string
	hasClosingQuote bool
}

// scanCursorStringOrComment inspects `prefix` for `#` comments, `'...'` raw strings,
// `"..."` normal strings, and `{...}` interpolations so autocomplete is silenced inside
// regular string literals/comments and reactivated inside `{...}` interpolations.
func scanCursorStringOrComment(prefix, suffix string) cursorLexState {
	type ctxKind int
	const (
		ctxCode ctxKind = iota
		ctxDoubleQuote
		ctxSingleQuote
	)
	type frame struct {
		kind       ctxKind
		startIdx   int
		interpFrom int // for ctxCode inside `{...}`: index right after `{`
	}
	stack := []frame{{kind: ctxCode, interpFrom: 0}}
	escaped := false

	for i := 0; i < len(prefix); i++ {
		b := prefix[i]
		top := &stack[len(stack)-1]
		switch top.kind {
		case ctxSingleQuote:
			if b == '\'' {
				stack = stack[:len(stack)-1]
			}
		case ctxDoubleQuote:
			if escaped {
				escaped = false
				continue
			}
			if b == '\\' {
				escaped = true
				continue
			}
			if b == '{' {
				stack = append(stack, frame{kind: ctxCode, interpFrom: i + 1})
				continue
			}
			if b == '"' {
				stack = stack[:len(stack)-1]
			}
		case ctxCode:
			switch b {
			case '#':
				// Only treat '#' as comment if we are at top-level code outside any string interpolation.
				if len(stack) == 1 {
					return cursorLexState{suppress: true}
				}
			case '"':
				stack = append(stack, frame{kind: ctxDoubleQuote, startIdx: i})
			case '\'':
				stack = append(stack, frame{kind: ctxSingleQuote, startIdx: i})
			case '}':
				if len(stack) > 1 {
					stack = stack[:len(stack)-1]
				}
			}
		}
	}

	top := stack[len(stack)-1]
	switch top.kind {
	case ctxSingleQuote:
		return cursorLexState{suppress: true}
	case ctxDoubleQuote:
		baseOffset := 0
		if len(stack) >= 2 {
			baseOffset = stack[len(stack)-2].interpFrom
		}
		before := ""
		if top.startIdx >= baseOffset {
			before = prefix[baseOffset:top.startIdx]
		}
		partial := ""
		if top.startIdx+1 <= len(prefix) {
			partial = prefix[top.startIdx+1:]
		}
		return cursorLexState{
			inOpenQuote:     true,
			beforeQuote:     before,
			partialQuote:    partial,
			hasClosingQuote: strings.HasPrefix(suffix, "\""),
		}
	default:
		return cursorLexState{
			effectiveLine: prefix[top.interpFrom:],
		}
	}
}

func splitTrailingIdent(s string) (ctxPrefix, ident string) {
	runes := []rune(s)
	cut := len(runes)
	for cut > 0 && isIdentRune(runes[cut-1]) {
		cut--
	}
	return string(runes[:cut]), string(runes[cut:])
}

func endsWithSpace(s string) bool {
	if s == "" {
		return false
	}
	last := s[len(s)-1]
	return last == ' ' || last == '\t'
}

func extractReceiverBeforeDot(beforeDot string) string {
	runes := []rune(beforeDot)
	end := len(runes)
	for end > 0 && (runes[end-1] == ' ' || runes[end-1] == '\t') {
		end--
	}
	if end == 0 {
		return ""
	}
	i := end
	parenDepth := 0
	for i > 0 {
		r := runes[i-1]
		if parenDepth > 0 {
			switch r {
			case ')':
				parenDepth++
			case '(':
				parenDepth--
			}
			i--
			continue
		}
		if r == ')' {
			parenDepth++
			i--
			continue
		}
		if isIdentRune(r) || r == '.' || r == ':' {
			i--
			continue
		}
		break
	}
	return strings.TrimSpace(string(runes[i:end]))
}

func scanLineOutsideQuotes(s string, trackParens bool, onChar func(i int, b byte, depth int) bool) {
	inDQ, inSQ, esc := false, false, false
	depth := 0
	for i := 0; i < len(s); i++ {
		b := s[i]
		if inSQ {
			if b == '\'' {
				inSQ = false
			}
			continue
		}
		if inDQ {
			if esc {
				esc = false
				continue
			}
			if b == '\\' {
				esc = true
				continue
			}
			if b == '"' {
				inDQ = false
			}
			continue
		}
		if b == '"' {
			inDQ = true
			continue
		}
		if b == '\'' {
			inSQ = true
			continue
		}
		if trackParens {
			if b == '(' {
				depth++
				continue
			}
			if b == ')' {
				if depth > 0 {
					depth--
				}
				continue
			}
		}
		if !onChar(i, b, depth) {
			return
		}
	}
}

func extractTrailingClauseWords(prefix string) string {
	// Split on unambiguous clause/expression boundaries outside quotes so
	// `if contains `, `x = append `, `say (size ` all isolate `contains `, `append `, `size `.
	lastSplit := 0
	scanLineOutsideQuotes(prefix, false, func(i int, b byte, _ int) bool {
		if b == '(' || b == '=' || b == ',' || (b == '>' && i > 0 && prefix[i-1] == '-') {
			lastSplit = i + 1
		}
		return true
	})
	clause := prefix[lastSplit:]
	// Strip leading statement/guard keywords if followed by whitespace.
	for {
		trimmed := strings.TrimLeft(clause, " \t")
		changed := false
		for _, kw := range []string{"if ", "expect ", "say ", "where ", "and ", "or "} {
			if strings.HasPrefix(trimmed, kw) {
				clause = trimmed[len(kw):]
				changed = true
				break
			}
		}
		if !changed {
			clause = trimmed
			break
		}
	}
	return clause
}

func parseSnippetExprExact(snippet string, sc *lspScopeInfo) (Expr, bool) {
	trimmed := strings.TrimSpace(snippet)
	if trimmed == "" || sc == nil {
		return nil, false
	}
	toks, err := NewLexer(trimmed).Tokenize()
	if err != nil || len(toks) == 0 {
		return nil, false
	}
	funcArities := make(map[string]int, len(builtinArities)+len(sc.funcs))
	maps.Copy(funcArities, builtinArities)
	for name, fn := range sc.funcs {
		funcArities[name] = len(fn.Params)
	}
	modArities := make(map[string]map[string]int, len(sc.imports))
	for alias, imp := range sc.imports {
		if imp != nil && imp.ModuleProg != nil {
			m := make(map[string]int, len(imp.ModuleProg.Functions))
			for _, fn := range imp.ModuleProg.Functions {
				m[fn.Name] = len(fn.Params)
			}
			modArities[alias] = m
		}
	}
	p := &Parser{
		tokens:        toks,
		source:        trimmed,
		funcArities:   funcArities,
		moduleArities: modArities,
	}
	e, pErr := p.parseExpr()
	if pErr != nil || e == nil || !p.check(TOK_EOF) {
		return nil, false
	}
	return e, true
}

func parseSnippetExpr(snippet string, sc *lspScopeInfo) (Expr, bool) {
	if e, ok := parseSnippetExprExact(snippet, sc); ok {
		return e, true
	}
	// Fallback for simple `a.b.c` chains when parser context is incomplete.
	trimmed := strings.TrimSpace(snippet)
	if strings.HasPrefix(trimmed, "(") && strings.HasSuffix(trimmed, ")") && len(trimmed) > 2 {
		if e, ok := parseSnippetExprExact(trimmed[1:len(trimmed)-1], sc); ok {
			return e, true
		}
	}
	parts := strings.Split(trimmed, ".")
	if len(parts) > 0 && parts[0] != "" {
		var cur Expr = &IdentExpr{Name: strings.TrimSpace(parts[0])}
		for _, part := range parts[1:] {
			field := strings.TrimSpace(part)
			if field == "" {
				return nil, false
			}
			cur = &FieldExpr{Target: cur, Field: field}
		}
		return cur, true
	}
	return nil, false
}

func enrichScopeFromLiveLines(sc *lspScopeInfo, prog *Program, liveLines []string, lineIdx int) {
	if sc == nil || prog == nil || lineIdx < 0 || lineIdx >= len(liveLines) {
		return
	}
	// 1. If cursor is inside an unclosed `to <fn>` in liveLines even if lastGood ended earlier, collect its params/vars.
	if sc.enclosingFn == nil {
		endDepth := 0
		for i := lineIdx - 1; i >= 0; i-- {
			trimmed := strings.TrimSpace(stripLineComment(liveLines[i]))
			if trimmed == "" {
				continue
			}
			if trimmed == "end" {
				endDepth++
				continue
			}
			if isBlockOpeningHeader(trimmed) {
				if endDepth > 0 {
					endDepth--
					continue
				}
				if strings.HasPrefix(trimmed, "to ") {
					fields := strings.Fields(trimmed)
					if len(fields) >= 2 {
						if fn := sc.funcs[fields[1]]; fn != nil {
							sc.enclosingFn = fn
							for _, p := range fn.Params {
								sc.params[p] = posInfo{Line: fn.Line, Col: fn.Col}
							}
							collectVarsFromStmts(fn.Body, sc, lineIdx+1, true)
						}
					}
					break
				}
			}
		}
	}

	// 2. If cursor is on an incomplete line (e.g. `filter users where it.` or inside an unclosed `loop users` / `take ch`),
	// infer `it` directly from the live line or enclosing live block header.
	setLiveIt := func(targetSnippet string, forceIndexed bool) {
		if e, ok := parseSnippetExpr(targetSnippet, sc); ok {
			sc.bindItFromExpr(e, forceIndexed)
		}
	}

	// Check current live line for inline `it`-binding forms (without splitting on `->`!).
	curLine := strings.TrimSpace(stripLineComment(liveLines[lineIdx]))
	if eq := strings.IndexByte(curLine, '='); eq > 0 && isIdentOnly(strings.TrimSpace(curLine[:eq])) {
		curLine = strings.TrimSpace(curLine[eq+1:])
	}
	for _, pat := range []struct {
		verb string
		sep  string
	}{
		{"swarm over ", " -> "},
		{"loop over ", " -> "},
		{"filter ", " where "},
		{"update ", " where "},
		{"any ", " where "},
		{"none ", " where "},
		{"sort ", " by "},
	} {
		if idxVerb := strings.Index(curLine, pat.verb); idxVerb >= 0 {
			rest := curLine[idxVerb+len(pat.verb):]
			if idxSep := strings.Index(rest, pat.sep); idxSep > 0 {
				setLiveIt(rest[:idxSep], false)
				return
			}
		}
	}

	// Scan backwards for innermost enclosing `loop <expr>`, `swarm loop <expr>`, `take <expr>`, or `filter <expr> where`.
	endDepth := 0
	for i := lineIdx - 1; i >= 0; i-- {
		trimmed := strings.TrimSpace(stripLineComment(liveLines[i]))
		if eq := strings.IndexByte(trimmed, '='); eq > 0 && isIdentOnly(strings.TrimSpace(trimmed[:eq])) {
			trimmed = strings.TrimSpace(trimmed[eq+1:])
		}
		if trimmed == "" {
			continue
		}
		if trimmed == "end" {
			endDepth++
			continue
		}
		if !isBlockOpeningHeader(trimmed) {
			continue
		}
		if endDepth > 0 {
			endDepth--
			continue
		}
		switch {
		case strings.HasPrefix(trimmed, "loop over "):
			setLiveIt(strings.TrimSpace(trimmed[len("loop over "):]), false)
			return
		case trimmed == "loop":
			sc.itHasIndex = true
			return
		case strings.HasPrefix(trimmed, "filter ") && strings.HasSuffix(trimmed, " where"):
			target := strings.TrimSpace(trimmed[len("filter ") : len(trimmed)-len(" where")])
			setLiveIt(target, false)
			return
		case strings.HasPrefix(trimmed, "to ") || strings.HasPrefix(trimmed, "def ") || strings.HasPrefix(trimmed, "test"):
			return
		}
	}
}

func isBlockOpeningHeader(trimmed string) bool {
	if trimmed == "loop" || trimmed == "test" {
		return true
	}
	if (strings.HasPrefix(trimmed, "loop ") || strings.HasPrefix(trimmed, "to ") || strings.HasPrefix(trimmed, "if ")) && !strings.Contains(trimmed, "->") {
		return true
	}
	for _, prefix := range []string{"def ", "test "} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	if strings.Contains(trimmed, " = match ") {
		return true
	}
	if strings.HasSuffix(trimmed, " with") || trimmed == "with" {
		return true
	}
	if strings.HasPrefix(trimmed, "filter ") && strings.HasSuffix(trimmed, " where") {
		return true
	}
	return false
}

func stripLineComment(line string) string {
	cut := len(line)
	scanLineOutsideQuotes(line, false, func(i int, b byte, _ int) bool {
		if b == '#' {
			cut = i
			return false
		}
		return true
	})
	return line[:cut]
}

func parseBestEffortProgramForURI(uri, src string, cursorLineIdx int) *Program {
	lines := splitLinesNormalized(src)
	if len(lines) == 0 {
		return nil
	}
	// Fast path: often only the line currently being typed has a syntax error.
	if cursorLineIdx >= 0 && cursorLineIdx < len(lines) {
		tryLines := append([]string(nil), lines...)
		tryLines[cursorLineIdx] = ""
		if prog, err := parseProgramForURI(uri, strings.Join(tryLines, "\n")); err == nil && prog != nil {
			return prog
		}
	}

	work := append([]string(nil), lines...)
	addedEnds := 0
	for range 32 {
		prog, err := parseProgramForURI(uri, strings.Join(work, "\n"))
		if err == nil && prog != nil {
			return prog
		}
		var easeErr *EaseError
		if !errors.As(err, &easeErr) {
			break
		}
		msg := easeErr.Message
		if (strings.Contains(msg, "missing 'end'") || strings.Contains(msg, "Expected 'end'") || strings.Contains(msg, "still open")) && addedEnds < 6 {
			work = append(work, "end")
			addedEnds++
			continue
		}
		idx := easeErr.Line - 1
		if idx < 0 || idx >= len(work) {
			break
		}
		if strings.TrimSpace(work[idx]) == "" {
			// If the error points at a blank line or EOF after an open header, stop to avoid looping.
			break
		}
		work[idx] = ""
	}
	return nil
}
