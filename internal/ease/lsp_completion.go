// CONTRACT: internal/ease/lsp_completion.go
// Purpose: Position-aware LSP completion candidates for modules, records, fields, and builtins.
// Forbidden: No duplicate doc extraction, no persistent caches, no AST mutation.
// Depends-On: doc.go (BuildModuleDocFromAST), lsp_scope.go, lsp_navigation.go, builtin_registry.go.
// Exports: none (called via CompletionItemsFor* in lsp.go).

package ease

import (
	"errors"
	"maps"
	"slices"
	"sort"
	"strings"
	"unicode/utf16"
)

const (
	lspKindFunction   = 3
	lspKindField      = 5
	lspKindVariable   = 6
	lspKindModule     = 9
	lspKindEnum       = 13
	lspKindKeyword    = 14
	lspKindEnumMember = 20
	lspKindConstant   = 21
	lspKindStruct     = 22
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

func computeContextualCompletionItems(liveSrc string, prog *Program, pos LSPPosition) []LSPCompletionItem {
	sl := sliceLineAtUTF16Pos(liveSrc, pos)
	sc := collectLSPScope(prog, sl.cursorLine)
	if !sl.outOfRange {
		enrichScopeFromLiveLines(sc, prog, sl.lines, sl.lineIdx)
	}

	if sl.outOfRange {
		return finalizeCompletionItems(generalFallbackItems(sc))
	}

	lex := scanCursorStringOrComment(sl.prefix, sl.suffix)
	if lex.suppress {
		return []LSPCompletionItem{}
	}

	// Inside a normal `"..."` string (outside `{...}`): only allow closed union literals when applicable.
	if lex.inOpenQuote {
		if items, ok := unionLiteralItems(lex.beforeQuote, sl.lines, sl.lineIdx, sc, true, lex.hasClosingQuote); ok {
			return finalizeCompletionItems(items)
		}
		return []LSPCompletionItem{}
	}

	ctxPrefix, _ := splitTrailingIdent(lex.effectiveLine)

	// 1. Colon context (`mod:`) -> only module `to` functions.
	if before, ok := strings.CutSuffix(ctxPrefix, ":"); ok {
		modAlias := extractReceiverBeforeDot(before)
		if modAlias != "" && !strings.ContainsAny(modAlias, ".:(") {
			if imp, ok := sc.imports[modAlias]; ok {
				return finalizeCompletionItems(moduleFunctionItems(modAlias, imp))
			}
		}
		return []LSPCompletionItem{}
	}

	// 2. Dot context (`<expr>.`) -> module defs/unions/consts OR record fields (incl. `it.index` only when indexed).
	if before, ok := strings.CutSuffix(ctxPrefix, "."); ok {
		recv := extractReceiverBeforeDot(before)
		if recv != "" {
			if items, handled := dotCompletionItems(recv, sc); handled {
				return finalizeCompletionItems(items)
			}
		}
		return []LSPCompletionItem{}
	}

	// 3. Type target context (`returns ...`, `sequence/set/bag/inbox of ...`, `... as ...`).
	if items, handled := typeTargetCompletionItems(ctxPrefix, sc); handled {
		return finalizeCompletionItems(items)
	}

	// 4. Closed union literal context (after `is `, `is not `, `field = ` in `with`, or 2nd arg of collection verbs).
	if items, handled := unionLiteralItems(ctxPrefix, sl.lines, sl.lineIdx, sc, false, false); handled {
		return finalizeCompletionItems(items)
	}

	// 5. `with`-field name context (`Rec with ...`, `update ... with ...`, multiline `with` / `sequence of Rec with`).
	if items, handled := withFieldCompletionItems(ctxPrefix, sl.lines, sl.lineIdx, sc); handled {
		return finalizeCompletionItems(items)
	}

	// 6. Verb 1st-arg context (`append `, `count `, `include `, `put `, ...).
	if items, handled := verbFirstArgCompletionItems(ctxPrefix, sc); handled {
		return finalizeCompletionItems(items)
	}

	// 7. General fallback (scope vars, params, consts, imports, fns, defs, unions, built-ins, keywords).
	return finalizeCompletionItems(generalFallbackItems(sc))
}

func formatFuncSignatureDetail(modPrefix string, fn *FuncDecl) string {
	sig := "to "
	if modPrefix != "" {
		sig += modPrefix + ":"
	}
	sig += fn.Name
	if len(fn.Params) > 0 {
		sig += " " + strings.Join(fn.Params, " ")
	}
	if fn.ReturnType != "" {
		sig += " returns " + formatReturnTypeDisplay(fn.ReturnType, fn.ReturnElemType, fn.ReturnKeyType)
	}
	return sig
}

func moduleFunctionItems(modAlias string, imp *ImportDecl) []LSPCompletionItem {
	if imp == nil || imp.ModuleProg == nil {
		return []LSPCompletionItem{}
	}
	modDoc := BuildModuleDocFromAST(modAlias, imp.ModuleSource, imp.ModuleProg)
	fnDocs := make(map[string]string, len(modDoc.Functions))
	for _, fd := range modDoc.Functions {
		if fd.Doc != "" {
			fnDocs[fd.Name] = fd.Doc
		}
	}
	items := make([]LSPCompletionItem, 0, len(imp.ModuleProg.Functions))
	for _, fn := range imp.ModuleProg.Functions {
		items = append(items, LSPCompletionItem{
			Label:         fn.Name,
			Kind:          lspKindFunction,
			Detail:        formatFuncSignatureDetail(modAlias, fn),
			Documentation: fnDocs[fn.Name],
			SortText:      "0_" + fn.Name,
		})
	}
	return items
}

func dotCompletionItems(recv string, sc *lspScopeInfo) ([]LSPCompletionItem, bool) {
	if sc == nil {
		return nil, false
	}
	// Module alias `.` -> ONLY module Defs, Unions, Consts (no `to` functions).
	if !strings.ContainsAny(recv, ".:() \t") {
		if imp, isImp := sc.imports[recv]; isImp {
			if imp.ModuleProg == nil {
				return []LSPCompletionItem{}, true
			}
			modDoc := BuildModuleDocFromAST(recv, imp.ModuleSource, imp.ModuleProg)
			recDocs := make(map[string]string, len(modDoc.Records))
			for _, r := range modDoc.Records {
				if r.Doc != "" {
					recDocs[r.Name] = r.Doc
				}
			}
			unionDocs := make(map[string]string, len(modDoc.Unions))
			for _, u := range modDoc.Unions {
				if u.Doc != "" {
					unionDocs[u.Name] = u.Doc
				}
			}
			constDocs := make(map[string]string, len(modDoc.Consts))
			for _, c := range modDoc.Consts {
				if c.Doc != "" {
					constDocs[c.Name] = c.Doc
				}
			}
			var items []LSPCompletionItem
			for _, d := range imp.ModuleProg.Defs {
				if d.Imported {
					continue
				}
				items = append(items, LSPCompletionItem{
					Label:         d.Name,
					Kind:          lspKindStruct,
					Detail:        "def " + recv + "." + d.Name,
					Documentation: recDocs[d.Name],
					SortText:      "0_" + d.Name,
				})
			}
			for _, u := range imp.ModuleProg.Unions {
				if u.Imported {
					continue
				}
				items = append(items, LSPCompletionItem{
					Label:         u.Name,
					Kind:          lspKindEnum,
					Detail:        "union " + recv + "." + u.Name,
					Documentation: unionDocs[u.Name],
					SortText:      "1_" + u.Name,
				})
			}
			modSc := sc.moduleScope(recv, imp)
			for _, st := range imp.ModuleProg.Body {
				if cs, ok := st.(*ConstDeclStmt); ok {
					detail := "const"
					if t := qualifyModuleTypeName(recv, imp, lspInferExprType(cs.Value, modSc)); t != "" {
						detail = t
					}
					items = append(items, LSPCompletionItem{
						Label:         cs.Name,
						Kind:          lspKindConstant,
						Detail:        detail,
						Documentation: constDocs[cs.Name],
						SortText:      "2_" + cs.Name,
					})
				}
			}
			return items, true
		}
	}

	recvExpr, ok := parseSnippetExpr(recv, sc)
	if !ok {
		return nil, false
	}
	var items []LSPCompletionItem
	if id, isID := recvExpr.(*IdentExpr); isID && id.Name == "it" {
		if sc.itMapKey != "" {
			items = append(items,
				LSPCompletionItem{
					Label:    "key",
					Kind:     lspKindField,
					Detail:   sc.itMapKey + " (map key)",
					SortText: "0_key",
				},
				LSPCompletionItem{
					Label:    "value",
					Kind:     lspKindField,
					Detail:   sc.itMapVal + " (map value)",
					SortText: "1_value",
				},
			)
			return items, true
		}
		gridCellElem := sc.itGridElem
		if gridCellElem == "" {
			if ce, isCell := unpackGridCellType(sc.varTypes["it"]); isCell {
				gridCellElem = ce
			}
		}
		if gridCellElem != "" {
			items = append(items,
				LSPCompletionItem{
					Label:    "x",
					Kind:     lspKindField,
					Detail:   "number (1-based column)",
					SortText: "0_x",
				},
				LSPCompletionItem{
					Label:    "y",
					Kind:     lspKindField,
					Detail:   "number (1-based row)",
					SortText: "0_y",
				},
				LSPCompletionItem{
					Label:    "value",
					Kind:     lspKindField,
					Detail:   gridCellElem + " (grid cell value)",
					SortText: "1_value",
				},
			)
			return items, true
		}
		elemT := sc.varTypes["it"]
		if kT, vT, isEntry := unpackMapEntryType(elemT); isEntry {
			items = append(items,
				LSPCompletionItem{Label: "key", Kind: lspKindField, Detail: kT + " (map key)", SortText: "0_key"},
				LSPCompletionItem{Label: "value", Kind: lspKindField, Detail: vT + " (map value)", SortText: "1_value"},
			)
		} else if d, _, imp := lookupDefDeclInScope(sc, elemT); d != nil {
			items = append(items, defFieldItems(d, elemT, imp, sc)...)
		}
		if sc.itHasIndex {
			items = append(items, LSPCompletionItem{
				Label:    "index",
				Kind:     lspKindField,
				Detail:   "number (1-based loop index)",
				SortText: "1_index",
			})
		}
		if len(items) > 0 || sc.itHasIndex || elemT != "" {
			return items, true
		}
		return nil, false
	}

	recType := lspInferExprType(recvExpr, sc)
	if recType == "" {
		return nil, false
	}
	if kind, _, ok := unpackContainerType(recType); ok && kind == "grid" {
		return []LSPCompletionItem{
			{Label: "x", Kind: lspKindField, Detail: "number (grid columns)", SortText: "0_x"},
			{Label: "y", Kind: lspKindField, Detail: "number (grid rows)", SortText: "0_y"},
		}, true
	}
	if cellElem, isCell := unpackGridCellType(recType); isCell {
		return []LSPCompletionItem{
			{Label: "x", Kind: lspKindField, Detail: "number (1-based column)", SortText: "0_x"},
			{Label: "y", Kind: lspKindField, Detail: "number (1-based row)", SortText: "0_y"},
			{Label: "value", Kind: lspKindField, Detail: cellElem + " (grid cell value)", SortText: "1_value"},
		}, true
	}
	if kT, vT, isEntry := unpackMapEntryType(recType); isEntry {
		return []LSPCompletionItem{
			{Label: "key", Kind: lspKindField, Detail: kT + " (map key)", SortText: "0_key"},
			{Label: "value", Kind: lspKindField, Detail: vT + " (map value)", SortText: "1_value"},
		}, true
	}
	if d, _, imp := lookupDefDeclInScope(sc, recType); d != nil {
		return defFieldItems(d, recType, imp, sc), true
	}
	return nil, false
}

func defFieldItems(d *DefDecl, recType string, imp *ImportDecl, sc *lspScopeInfo) []LSPCompletionItem {
	items := make([]LSPCompletionItem, 0, len(d.Fields))
	var modSc *lspScopeInfo
	modAlias := ""
	if dot := strings.IndexByte(recType, '.'); dot > 0 {
		modAlias = recType[:dot]
	}
	var fieldDocs map[string]string
	if imp != nil && imp.ModuleProg != nil {
		modSc = sc.moduleScope(modAlias, imp)
		modDoc := BuildModuleDocFromAST(modAlias, imp.ModuleSource, imp.ModuleProg)
		for _, r := range modDoc.Records {
			if r.Name != d.Name {
				continue
			}
			fieldDocs = make(map[string]string, len(r.Fields))
			for _, fd := range r.Fields {
				if fd.Doc != "" {
					fieldDocs[fd.Name] = fd.Doc
				}
			}
			break
		}
	}
	for _, f := range d.Fields {
		detail := "field of " + recType
		if ft := inferDefFieldDetail(f, modAlias, imp, modSc, sc); ft != "" {
			detail = ft
		}
		req := f.Required || isLSPFieldRequired(f, modSc, sc)
		sortPrefix := "1_"
		if req {
			sortPrefix = "0_"
			detail = "(required) " + detail
		}
		items = append(items, LSPCompletionItem{
			Label:         f.Name,
			Kind:          lspKindField,
			Detail:        detail,
			Documentation: fieldDocs[f.Name],
			SortText:      sortPrefix + f.Name,
		})
	}
	return items
}

func isLSPFieldRequired(f DefField, modSc, sc *lspScopeInfo) bool {
	targetSc := sc
	if modSc != nil {
		targetSc = modSc
	}
	checkExprReq := func(e Expr) bool {
		switch ex := e.(type) {
		case *NumberConstraintExpr, *TextPatternExpr:
			return true
		case *IdentExpr:
			if ex.Name == "number" || ex.Name == "text" {
				return true
			}
			if targetSc != nil {
				if u := targetSc.unions[ex.Name]; u != nil && len(u.Variants) > 0 {
					return true
				}
			}
		}
		return false
	}
	if len(f.Allowed) > 0 {
		return true
	}
	return checkExprReq(f.Default)
}

func inferDefFieldDetail(f DefField, modAlias string, imp *ImportDecl, modSc, sc *lspScopeInfo) string {
	if len(f.Allowed) > 0 {
		var parts []string
		for _, opt := range f.Allowed {
			parts = append(parts, formatExprStub(opt))
		}
		if len(parts) > 0 {
			return strings.Join(parts, " | ")
		}
	}
	if f.Default != nil {
		switch ex := f.Default.(type) {
		case *NumberConstraintExpr:
			return formatExprStub(ex)
		case *TextPatternExpr:
			return formatExprStub(ex)
		case *IdentExpr:
			if ex.Name == "number" || ex.Name == "text" {
				return ex.Name
			}
			if modSc != nil && (modSc.defs[ex.Name] != nil || modSc.unions[ex.Name] != nil) {
				return qualifyModuleTypeName(modAlias, imp, ex.Name)
			}
			if sc != nil && (sc.defs[ex.Name] != nil || sc.unions[ex.Name] != nil) {
				return ex.Name
			}
		}
		if modSc != nil {
			return qualifyModuleTypeName(modAlias, imp, lspInferExprType(f.Default, modSc))
		}
		return lspInferExprType(f.Default, sc)
	}
	return ""
}

func typeTargetCompletionItems(ctxPrefix string, sc *lspScopeInfo) ([]LSPCompletionItem, bool) {
	if !endsWithSpace(ctxPrefix) {
		return nil, false
	}
	trimmed := strings.TrimRight(ctxPrefix, " \t")
	words := strings.Fields(trimmed)
	if len(words) == 0 {
		return nil, false
	}
	// Do not confuse `import "..." as <alias>` with a type cast.
	if words[0] == "import" {
		return nil, false
	}

	collectDeclaredTypes := func() []LSPCompletionItem {
		var items []LSPCompletionItem
		for name := range sc.defs {
			items = append(items, LSPCompletionItem{
				Label:    name,
				Kind:     lspKindStruct,
				Detail:   "def " + name,
				SortText: "1_" + name,
			})
		}
		for name, u := range sc.unions {
			detail := "union " + name
			if u != nil && len(u.Variants) == 1 {
				switch u.Variants[0].(type) {
				case *NumberConstraintExpr, *TextPatternExpr:
					detail = formatExprStub(u.Variants[0])
				}
			}
			items = append(items, LSPCompletionItem{
				Label:    name,
				Kind:     lspKindEnum,
				Detail:   detail,
				SortText: "1_" + name,
			})
		}
		for alias, imp := range sc.imports {
			if imp == nil || imp.ModuleProg == nil {
				continue
			}
			for _, d := range imp.ModuleProg.Defs {
				if !d.Imported {
					q := alias + "." + d.Name
					items = append(items, LSPCompletionItem{
						Label:    q,
						Kind:     lspKindStruct,
						Detail:   "def " + q,
						SortText: "2_" + q,
					})
				}
			}
			for _, u := range imp.ModuleProg.Unions {
				if !u.Imported {
					q := alias + "." + u.Name
					items = append(items, LSPCompletionItem{
						Label:    q,
						Kind:     lspKindEnum,
						Detail:   "union " + q,
						SortText: "2_" + q,
					})
				}
			}
		}
		return items
	}

	n := len(words)
	// `returns sequence|set|bag|map|grid of `
	if n >= 3 && words[n-3] == "returns" && (words[n-2] == "sequence" || words[n-2] == "set" || words[n-2] == "bag" || words[n-2] == "map" || words[n-2] == "grid") && words[n-1] == "of" {
		items := []LSPCompletionItem{
			{Label: "number", Kind: lspKindKeyword, Detail: "type", SortText: "0_number"},
			{Label: "text", Kind: lspKindKeyword, Detail: "type", SortText: "0_text"},
		}
		if words[n-2] == "sequence" || words[n-2] == "set" || words[n-2] == "bag" {
			items = append(items, LSPCompletionItem{Label: "grid", Kind: lspKindKeyword, Detail: "grid of <type>", SortText: "0_grid"})
		}
		items = append(items, collectDeclaredTypes()...)
		return items, true
	}
	// `returns `
	if words[n-1] == "returns" {
		items := []LSPCompletionItem{
			{Label: "number", Kind: lspKindKeyword, Detail: "return type", SortText: "0_number"},
			{Label: "text", Kind: lspKindKeyword, Detail: "return type", SortText: "0_text"},
			{Label: "sequence", Kind: lspKindKeyword, Detail: "sequence of <type>", SortText: "0_sequence"},
			{Label: "set", Kind: lspKindKeyword, Detail: "set of <type>", SortText: "0_set"},
			{Label: "bag", Kind: lspKindKeyword, Detail: "bag of <type>", SortText: "0_bag"},
			{Label: "map", Kind: lspKindKeyword, Detail: "map of <Val> by <Key>", SortText: "0_map"},
			{Label: "grid", Kind: lspKindKeyword, Detail: "grid of <type>", SortText: "0_grid"},
		}
		items = append(items, collectDeclaredTypes()...)
		return items, true
	}
	// `... of <Val> by `
	if n >= 4 && words[n-3] == "of" && words[n-1] == "by" {
		items := []LSPCompletionItem{
			{Label: "text", Kind: lspKindKeyword, Detail: "key type", SortText: "0_text"},
			{Label: "number", Kind: lspKindKeyword, Detail: "key type", SortText: "0_number"},
		}
		items = append(items, collectDeclaredTypes()...)
		return items, true
	}
	// `sequence|set|bag|map|grid|inbox of ` and `grid <x> <y> of `
	if isTypeOfTargetContext(words) {
		items := []LSPCompletionItem{
			{Label: "number", Kind: lspKindKeyword, Detail: "element type", SortText: "0_number"},
			{Label: "text", Kind: lspKindKeyword, Detail: "element type", SortText: "0_text"},
		}
		if n >= 2 && (words[n-2] == "sequence" || words[n-2] == "set" || words[n-2] == "bag") {
			items = append(items, LSPCompletionItem{Label: "grid", Kind: lspKindKeyword, Detail: "grid of <type>", SortText: "0_grid"})
		}
		items = append(items, collectDeclaredTypes()...)
		return items, true
	}
	// `given <name> is `
	if len(words) == 3 && words[0] == "given" && words[2] == "is" {
		items := []LSPCompletionItem{
			{Label: "number", Kind: lspKindKeyword, Detail: "number or number >= a and <= b", SortText: "0_number"},
			{Label: "text", Kind: lspKindKeyword, Detail: "text domain", SortText: "0_text"},
			{Label: "sequence of", Kind: lspKindKeyword, Detail: "sequence of <Type>", SortText: "0_sequence"},
		}
		items = append(items, collectDeclaredTypes()...)
		return items, true
	}
	// `<expr> as `
	if words[n-1] == "as" {
		clause := extractTrailingClauseWords(trimmed)
		if strings.HasPrefix(clause, "system:load ") || strings.HasPrefix(clause, "system:save ") {
			return []LSPCompletionItem{
				{Label: "text", Kind: lspKindKeyword, Detail: "I/O format", SortText: "0_text"},
				{Label: "json", Kind: lspKindKeyword, Detail: "I/O format", SortText: "0_json"},
				{Label: "csv", Kind: lspKindKeyword, Detail: "I/O format", SortText: "0_csv"},
				{Label: "bytes", Kind: lspKindKeyword, Detail: "I/O format", SortText: "0_bytes"},
			}, true
		}
		items := []LSPCompletionItem{
			{Label: "number", Kind: lspKindKeyword, Detail: "target type", SortText: "0_number"},
			{Label: "text", Kind: lspKindKeyword, Detail: "target type", SortText: "0_text"},
			{Label: "sequence", Kind: lspKindKeyword, Detail: "container conversion", SortText: "0_sequence"},
			{Label: "grid", Kind: lspKindKeyword, Detail: "grid <x> <y> conversion", SortText: "0_grid"},
			{Label: "set", Kind: lspKindKeyword, Detail: "container conversion", SortText: "0_set"},
			{Label: "bag", Kind: lspKindKeyword, Detail: "container conversion", SortText: "0_bag"},
			{Label: "json", Kind: lspKindKeyword, Detail: "format conversion", SortText: "0_json"},
			{Label: "csv", Kind: lspKindKeyword, Detail: "format conversion", SortText: "0_csv"},
			{Label: "bytes", Kind: lspKindKeyword, Detail: "format conversion", SortText: "0_bytes"},
		}
		items = append(items, collectDeclaredTypes()...)
		return items, true
	}
	return nil, false
}

func isTypeOfTargetContext(words []string) bool {
	n := len(words)
	if n < 2 || words[n-1] != "of" {
		return false
	}
	switch words[n-2] {
	case "sequence", "set", "bag", "map", "grid", "inbox":
		return true
	}
	return slices.Contains(words[:n-1], "grid")
}

type unionLitCandidate struct {
	text     string
	isString bool
	detail   string
}

func resolveClosedUnionCandidatesForType(typeName string, sc *lspScopeInfo) []unionLitCandidate {
	if typeName == "" || sc == nil {
		return nil
	}
	u, modAlias := lookupUnionDeclInScope(sc, typeName)
	if u == nil {
		return nil
	}
	detailName := u.Name
	if modAlias != "" {
		detailName = modAlias + "." + u.Name
	}
	return collectUnionExprCandidates(u.Variants, detailName, modAlias, sc)
}

func collectUnionExprCandidates(variants []Expr, unionLabel, modAlias string, sc *lspScopeInfo) []unionLitCandidate {
	var out []unionLitCandidate
	seen := make(map[string]bool)
	var visit func(list []Expr, label, alias string)
	visit = func(list []Expr, label, alias string) {
		for _, vr := range list {
			switch ex := vr.(type) {
			case *StringExpr:
				if !seen["s:"+ex.Value] {
					seen["s:"+ex.Value] = true
					out = append(out, unionLitCandidate{text: ex.Value, isString: true, detail: label})
				}
			case *NumberExpr:
				if !seen["n:"+ex.Raw] {
					seen["n:"+ex.Raw] = true
					out = append(out, unionLitCandidate{text: ex.Raw, isString: false, detail: label})
				}
			case *UnaryExpr:
				if ex.Op == "-" {
					if num, ok := ex.Right.(*NumberExpr); ok {
						raw := "-" + num.Raw
						if !seen["n:"+raw] {
							seen["n:"+raw] = true
							out = append(out, unionLitCandidate{text: raw, isString: false, detail: label})
						}
					}
				}
			case *IdentExpr:
				target := ex.Name
				if alias != "" && !strings.Contains(target, ".") {
					if u2, _ := lookupUnionDeclInScope(sc, alias+"."+target); u2 != nil {
						visit(u2.Variants, label, alias)
						continue
					}
				}
				if u2, subAlias := lookupUnionDeclInScope(sc, target); u2 != nil {
					visit(u2.Variants, label, subAlias)
				}
			case *FieldExpr:
				if id, ok := ex.Target.(*IdentExpr); ok {
					q := id.Name + "." + ex.Field
					if u2, subAlias := lookupUnionDeclInScope(sc, q); u2 != nil {
						visit(u2.Variants, label, subAlias)
					}
				}
			}
		}
	}
	visit(variants, unionLabel, modAlias)
	return out
}

func resolveClosedUnionCandidatesForExpr(e Expr, sc *lspScopeInfo) []unionLitCandidate {
	if e == nil || sc == nil {
		return nil
	}
	if fe, ok := e.(*FieldExpr); ok {
		recType := lspInferExprType(fe.Target, sc)
		if d, modAlias, _ := lookupDefDeclInScope(sc, recType); d != nil {
			for _, f := range d.Fields {
				if f.Name == fe.Field {
					if len(f.Allowed) > 0 {
						label := d.Name + "." + f.Name
						return collectUnionExprCandidates(f.Allowed, label, modAlias, sc)
					}
					if f.Default != nil {
						if c, isCast := f.Default.(*CastExpr); isCast {
							t := c.TypeName
							if modAlias != "" && !strings.Contains(t, ".") {
								t = modAlias + "." + t
							}
							if cands := resolveClosedUnionCandidatesForType(t, sc); len(cands) > 0 {
								return cands
							}
						}
					}
				}
			}
		}
	}
	inferred := lspInferExprType(e, sc)
	if cands := resolveClosedUnionCandidatesForType(inferred, sc); len(cands) > 0 {
		return cands
	}
	return nil
}

func makeUnionLiteralItems(cands []unionLitCandidate, inOpenQuote, hasClosingQuoteRight bool) []LSPCompletionItem {
	items := make([]LSPCompletionItem, 0, len(cands))
	for _, c := range cands {
		if c.isString {
			insert := `"` + c.text + `"`
			if inOpenQuote {
				if hasClosingQuoteRight {
					insert = c.text
				} else {
					insert = c.text + `"`
				}
			}
			items = append(items, LSPCompletionItem{
				Label:      `"` + c.text + `"`,
				Kind:       lspKindEnumMember,
				Detail:     c.detail,
				SortText:   "0_" + c.text,
				InsertText: insert,
			})
		} else {
			if inOpenQuote {
				continue
			}
			items = append(items, LSPCompletionItem{
				Label:      c.text,
				Kind:       lspKindEnumMember,
				Detail:     c.detail,
				SortText:   "0_" + c.text,
				InsertText: c.text,
			})
		}
	}
	return items
}

func unionLiteralItems(ctxPrefix string, liveLines []string, lineIdx int, sc *lspScopeInfo, inOpenQuote, hasClosingQuoteRight bool) ([]LSPCompletionItem, bool) {
	if !inOpenQuote && !endsWithSpace(ctxPrefix) {
		return nil, false
	}
	trimmed := strings.TrimRight(ctxPrefix, " \t")
	if trimmed == "" {
		return nil, false
	}

	// 1. `<field> = ` inside a `with` expression or multiline `with` block.
	if before, ok := strings.CutSuffix(trimmed, "="); ok {
		beforeEq := strings.TrimRight(before, " \t")
		fieldName := extractTrailingWord(beforeEq)
		beforeField := strings.TrimSuffix(beforeEq, fieldName)
		if fieldName != "" && isIdentOnly(fieldName) {
			if d, modAlias, _, ok := findWithTargetRecord(beforeField, liveLines, lineIdx, sc); ok && d != nil {
				for _, f := range d.Fields {
					if f.Name != fieldName {
						continue
					}
					var cands []unionLitCandidate
					if len(f.Allowed) > 0 {
						cands = collectUnionExprCandidates(f.Allowed, d.Name+"."+f.Name, modAlias, sc)
					} else if c, isCast := f.Default.(*CastExpr); isCast {
						t := c.TypeName
						if modAlias != "" && !strings.Contains(t, ".") {
							t = modAlias + "." + t
						}
						cands = resolveClosedUnionCandidatesForType(t, sc)
					}
					if len(cands) > 0 {
						return makeUnionLiteralItems(cands, inOpenQuote, hasClosingQuoteRight), true
					}
				}
			}
		}
	}

	// 2. `<lhs> is ` or `<lhs> is not `.
	var lhsText string
	hasIsOp := false
	if before, ok := trimTrailingKeyword(trimmed, "is not"); ok {
		lhsText = before
		hasIsOp = true
	} else if before, ok := trimTrailingKeyword(trimmed, "is"); ok {
		lhsText = before
		hasIsOp = true
	}
	if hasIsOp {
		lhsClause := extractLHSBeforeComparison(lhsText)
		if lhsExpr, ok := parseSnippetExpr(lhsClause, sc); ok {
			if cands := resolveClosedUnionCandidatesForExpr(lhsExpr, sc); len(cands) > 0 {
				return makeUnionLiteralItems(cands, inOpenQuote, hasClosingQuoteRight), true
			}
		}
	}

	// 3. 2nd/3rd argument of `include`, `exclude`, `append`, `contains`, `count`, `get`, `insert`, `update`.
	clause := extractTrailingClauseWords(trimmed)
	for _, verb := range []string{"insert ", "update ", "upsert "} {
		if strings.HasPrefix(clause, verb) {
			rest := strings.TrimSpace(clause[len(verb):])
			parts := strings.Fields(rest)
			if len(parts) == 1 {
				if arg1Expr, ok := parseSnippetExprExact(parts[0], sc); ok {
					cType := lspInferExprType(arg1Expr, sc)
					if kT, _, isMap := unpackMapType(cType); isMap && kT != "" {
						if cands := resolveClosedUnionCandidatesForType(kT, sc); len(cands) > 0 {
							return makeUnionLiteralItems(cands, inOpenQuote, hasClosingQuoteRight), true
						}
					}
				}
			} else if len(parts) >= 2 {
				if arg1Expr, ok := parseSnippetExprExact(parts[0], sc); ok {
					cType := lspInferExprType(arg1Expr, sc)
					if _, vT, isMap := unpackMapType(cType); isMap && vT != "" {
						if cands := resolveClosedUnionCandidatesForType(vT, sc); len(cands) > 0 {
							return makeUnionLiteralItems(cands, inOpenQuote, hasClosingQuoteRight), true
						}
					} else if _, elem, isC := unpackContainerType(cType); isC && elem != "" {
						if cands := resolveClosedUnionCandidatesForType(elem, sc); len(cands) > 0 {
							return makeUnionLiteralItems(cands, inOpenQuote, hasClosingQuoteRight), true
						}
					}
				}
			}
			break
		}
	}
	for _, verb := range []string{"include ", "exclude ", "append ", "contains ", "count ", "get "} {
		if strings.HasPrefix(clause, verb) {
			arg1Text := strings.TrimSpace(clause[len(verb):])
			if arg1Expr, ok := parseSnippetExprExact(arg1Text, sc); ok {
				cType := lspInferExprType(arg1Expr, sc)
				if kT, _, isMap := unpackMapType(cType); isMap && kT != "" {
					if cands := resolveClosedUnionCandidatesForType(kT, sc); len(cands) > 0 {
						return makeUnionLiteralItems(cands, inOpenQuote, hasClosingQuoteRight), true
					}
				} else if _, elem, isC := unpackContainerType(cType); isC && elem != "" {
					if cands := resolveClosedUnionCandidatesForType(elem, sc); len(cands) > 0 {
						return makeUnionLiteralItems(cands, inOpenQuote, hasClosingQuoteRight), true
					}
				}
			}
			break
		}
	}

	return nil, false
}

func trimTrailingKeyword(s, kw string) (string, bool) {
	if !strings.HasSuffix(s, kw) {
		return "", false
	}
	before := s[:len(s)-len(kw)]
	if before == "" {
		return "", false
	}
	last := rune(before[len(before)-1])
	if isIdentRune(last) {
		return "", false
	}
	return strings.TrimRight(before, " \t"), true
}

func extractTrailingWord(s string) string {
	runes := []rune(s)
	end := len(runes)
	cut := end
	for cut > 0 && isIdentRune(runes[cut-1]) {
		cut--
	}
	return string(runes[cut:end])
}

func isIdentOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !isIdentRune(r) {
			return false
		}
	}
	return true
}

func extractLHSBeforeComparison(s string) string {
	clause := extractTrailingClauseWords(s)
	return strings.TrimSpace(clause)
}

// findWithTargetRecord resolves whether `beforeField` / enclosing lines sit inside a `with` clause/block,
// returning the target `DefDecl`, optional module alias, whether it is a table block, and already-set fields.
func findWithTargetRecord(beforeCurrent string, liveLines []string, lineIdx int, sc *lspScopeInfo) (d *DefDecl, modAlias string, setFields map[string]bool, ok bool) {
	setFields = make(map[string]bool)
	trimmed := strings.TrimSpace(beforeCurrent)

	// Case A: Single-line `... with [f1 = v1, ...]` on the current line.
	if rec, mAlias, _, inlineSet, hit := parseWithHeaderOnClause(trimmed, sc); hit {
		return rec, mAlias, inlineSet, true
	}

	// Case B: Multiline `with` block above `lineIdx`.
	// First verify current line does NOT have an open `field = <val>` without a trailing `,`.
	curBefore := trimmed
	if hasUnclosedFieldAssign(curBefore) {
		return nil, "", nil, false
	}
	for name := range extractAssignedFieldsOnRow(curBefore) {
		setFields[name] = true
	}

	endDepth := 0
	var rowLines []string
	for i := lineIdx - 1; i >= 0; i-- {
		rawLine := strings.TrimSpace(stripLineComment(liveLines[i]))
		if rawLine == "" {
			continue
		}
		if rawLine == "end" {
			endDepth++
			continue
		}
		if endDepth > 0 {
			if isBlockOpeningHeader(rawLine) {
				endDepth--
			}
			continue
		}
		if rec, mAlias, tableFlag, hit := parseWithHeaderFromMultilineHeader(rawLine, sc); hit {
			if !tableFlag {
				for _, r := range rowLines {
					for name := range extractAssignedFieldsOnRow(r) {
						setFields[name] = true
					}
				}
			}
			return rec, mAlias, setFields, true
		}
		if isBlockOpeningHeader(rawLine) || strings.HasPrefix(rawLine, "to ") || strings.HasPrefix(rawLine, "def ") || strings.HasPrefix(rawLine, "test") {
			return nil, "", nil, false
		}
		rowLines = append(rowLines, rawLine)
	}
	return nil, "", nil, false
}

func hasUnclosedFieldAssign(s string) bool {
	if s == "" {
		return false
	}
	lastEq, lastComma := -1, -1
	scanLineOutsideQuotes(s, false, func(i int, b byte, _ int) bool {
		switch b {
		case '=':
			lastEq = i
		case ',':
			lastComma = i
		}
		return true
	})
	return lastEq > lastComma
}

func extractAssignedFieldsOnRow(row string) map[string]bool {
	out := make(map[string]bool)
	start := 0
	scanSegment := func(seg string) {
		if eq := strings.IndexByte(seg, '='); eq > 0 {
			lhs := strings.TrimSpace(seg[:eq])
			if isIdentOnly(lhs) {
				out[lhs] = true
			}
		}
	}
	scanLineOutsideQuotes(row, true, func(i int, b byte, depth int) bool {
		if b == ',' && depth == 0 {
			scanSegment(row[start:i])
			start = i + 1
		}
		return true
	})
	if start < len(row) {
		scanSegment(row[start:])
	}
	return out
}

func findLastTopLevelWithIndex(s string) int {
	lastWith := -1
	scanLineOutsideQuotes(s, true, func(i int, _ byte, depth int) bool {
		if depth == 0 && i+4 <= len(s) && s[i:i+4] == "with" {
			leftOK := i == 0 || !isIdentRune(rune(s[i-1]))
			rightOK := i+4 == len(s) || s[i+4] == ' ' || s[i+4] == '\t'
			if leftOK && rightOK {
				lastWith = i
			}
		}
		return true
	})
	return lastWith
}

func resolveWithTargetFromBeforeWith(beforeWith string, sc *lspScopeInfo) (*DefDecl, string, bool, bool) {
	clause := strings.TrimSpace(extractTrailingClauseWords(beforeWith))
	if clause == "" {
		return nil, "", false, false
	}
	// 1. `update <container> [where <cond>]`
	if strings.HasPrefix(clause, "update ") {
		rest := strings.TrimSpace(clause[len("update "):])
		if wIdx := strings.Index(rest, " where "); wIdx > 0 {
			rest = strings.TrimSpace(rest[:wIdx])
		}
		if e, ok := parseSnippetExpr(rest, sc); ok {
			t := lspInferExprType(e, sc)
			if _, elem, isC := unpackContainerType(t); isC && elem != "" {
				if d, mAlias, _ := lookupDefDeclInScope(sc, elem); d != nil {
					return d, mAlias, false, true
				}
			}
		}
		return nil, "", false, false
	}
	// 2. `(sequence|set|bag) of <Def>`
	for _, kw := range []string{"sequence of ", "set of ", "bag of "} {
		if strings.HasPrefix(clause, kw) {
			typeName := strings.TrimSpace(clause[len(kw):])
			if d, mAlias, _ := lookupDefDeclInScope(sc, typeName); d != nil {
				return d, mAlias, true, true
			}
			return nil, "", false, false
		}
	}
	// 3. `<recExpr>` (e.g. `User`, `m.Point`, `player`)
	if e, ok := parseSnippetExpr(clause, sc); ok {
		t := lspInferExprType(e, sc)
		if d, mAlias, _ := lookupDefDeclInScope(sc, t); d != nil {
			return d, mAlias, false, true
		}
	}
	return nil, "", false, false
}

func parseWithHeaderOnClause(trimmed string, sc *lspScopeInfo) (*DefDecl, string, bool, map[string]bool, bool) {
	idx := findLastTopLevelWithIndex(trimmed)
	if idx < 0 {
		return nil, "", false, nil, false
	}
	beforeWith := trimmed[:idx]
	afterWith := strings.TrimSpace(trimmed[idx+4:])
	if hasUnclosedFieldAssign(afterWith) {
		return nil, "", false, nil, false
	}
	d, mAlias, tableFlag, ok := resolveWithTargetFromBeforeWith(beforeWith, sc)
	if !ok {
		return nil, "", false, nil, false
	}
	return d, mAlias, tableFlag, extractAssignedFieldsOnRow(afterWith), true
}

func parseWithHeaderFromMultilineHeader(rawLine string, sc *lspScopeInfo) (*DefDecl, string, bool, bool) {
	if !strings.HasSuffix(rawLine, " with") && rawLine != "with" {
		return nil, "", false, false
	}
	beforeWith := strings.TrimSpace(strings.TrimSuffix(rawLine, "with"))
	d, mAlias, tableFlag, ok := resolveWithTargetFromBeforeWith(beforeWith, sc)
	if !ok {
		return nil, "", false, false
	}
	return d, mAlias, tableFlag, true
}

func withFieldCompletionItems(ctxPrefix string, liveLines []string, lineIdx int, sc *lspScopeInfo) ([]LSPCompletionItem, bool) {
	trimmedRight := strings.TrimRight(ctxPrefix, " \t")
	// Trigger on single-line `with ` / `, `, or start of a line inside a multiline `with` block.
	isStartOfLine := strings.TrimSpace(ctxPrefix) == ""
	hasTrailingWithOrComma := strings.HasSuffix(trimmedRight, "with") || strings.HasSuffix(trimmedRight, ",")
	if !isStartOfLine && !hasTrailingWithOrComma {
		return nil, false
	}
	// If single-line `... with` without space yet (e.g. `User with`), wait for space!
	if hasTrailingWithOrComma && !endsWithSpace(ctxPrefix) {
		return nil, false
	}

	d, modAlias, setFields, ok := findWithTargetRecord(ctxPrefix, liveLines, lineIdx, sc)
	if !ok || d == nil {
		return nil, false
	}
	recType := d.Name
	if modAlias != "" {
		recType = modAlias + "." + d.Name
	}
	var imp *ImportDecl
	if modAlias != "" {
		imp = sc.imports[modAlias]
	}
	var modSc *lspScopeInfo
	if imp != nil && imp.ModuleProg != nil {
		modSc = sc.moduleScope(modAlias, imp)
	}
	items := make([]LSPCompletionItem, 0, len(d.Fields))
	for _, f := range d.Fields {
		if setFields[f.Name] {
			continue
		}
		detail := "field of " + recType
		if ft := inferDefFieldDetail(f, modAlias, imp, modSc, sc); ft != "" {
			detail = ft
		}
		items = append(items, LSPCompletionItem{
			Label:    f.Name,
			Kind:     lspKindField,
			Detail:   detail,
			SortText: "0_" + f.Name,
		})
	}
	return items, true
}

func typeMatchesVerb(verb, inferredType string) bool {
	if inferredType == "" {
		return false
	}
	kind, elem, isC := unpackContainerType(inferredType)
	switch verb {
	case "append", "concat":
		return isC && kind == "sequence"
	case "first", "last", "slice":
		return (isC && kind == "sequence") || inferredType == "text"
	case "get":
		return (isC && (kind == "sequence" || kind == "map" || kind == "grid")) || inferredType == "text" || inferredType == "json" || inferredType == "map" || (isC && elem == "map")
	case "insert", "upsert", "keys":
		return isC && kind == "map"
	case "include":
		return isC && (kind == "set" || kind == "bag")
	case "exclude", "merge":
		return isC && (kind == "set" || kind == "bag" || kind == "map")
	case "count":
		// Strictly exclude `set` and `map`: 2-arg `count <bag_or_seq_or_grid> <item>`.
		return isC && (kind == "bag" || kind == "sequence" || kind == "grid")
	case "size", "contains":
		return (isC && (kind == "sequence" || kind == "set" || kind == "bag" || kind == "map" || kind == "grid")) || inferredType == "text"
	case "filter", "update":
		return isC && (kind == "sequence" || kind == "set" || kind == "bag" || kind == "map" || kind == "grid")
	case "sort":
		return isC && (kind == "sequence" || kind == "set" || kind == "bag")
	case "sum", "avg":
		return isC && (kind == "sequence" || kind == "set" || kind == "bag" || kind == "grid") && elem == "number"
	case "join":
		return isC && kind == "sequence" && elem == "text"
	case "put", "close", "take":
		return isC && kind == "inbox"
	}
	return false
}

var containerVerbs = map[string]bool{
	"size": true, "first": true, "last": true, "get": true,
	"count": true, "contains": true, "append": true, "concat": true,
	"include": true, "exclude": true, "merge": true, "insert": true,
	"upsert": true, "keys": true, "filter": true,
	"sort": true, "update": true, "sum": true, "avg": true,
	"slice": true, "join": true, "put": true, "close": true, "take": true,
}

func verbFirstArgCompletionItems(ctxPrefix string, sc *lspScopeInfo) ([]LSPCompletionItem, bool) {
	if !endsWithSpace(ctxPrefix) || sc == nil {
		return nil, false
	}
	clause := strings.TrimSpace(extractTrailingClauseWords(ctxPrefix))
	if !containerVerbs[clause] {
		return nil, false
	}
	verb := clause
	var items []LSPCompletionItem

	for name := range sc.vars {
		t := sc.varTypes[name]
		if !typeMatchesVerb(verb, t) {
			continue
		}
		kind := lspKindVariable
		tier := "0_"
		if sc.consts[name] {
			kind = lspKindConstant
			tier = "1_"
		}
		items = append(items, LSPCompletionItem{
			Label:    name,
			Kind:     kind,
			Detail:   t,
			SortText: tier + name,
		})
	}
	if itType, hasIt := sc.varTypes["it"]; hasIt && typeMatchesVerb(verb, itType) {
		items = append(items, LSPCompletionItem{
			Label:    "it",
			Kind:     lspKindVariable,
			Detail:   itType,
			SortText: "0_it",
		})
	}
	for param := range sc.params {
		if _, isVar := sc.vars[param]; isVar {
			continue
		}
		if t := sc.varTypes[param]; t != "" {
			if typeMatchesVerb(verb, t) {
				items = append(items, LSPCompletionItem{
					Label:    param,
					Kind:     lspKindVariable,
					Detail:   t,
					SortText: "0_" + param,
				})
			}
			continue
		}
		// Untyped function parameter may hold a valid container for this verb.
		items = append(items, LSPCompletionItem{
			Label:    param,
			Kind:     lspKindVariable,
			Detail:   "parameter",
			SortText: "2_" + param,
		})
	}
	for _, fn := range sc.funcs {
		if fn.ReturnType != "" && typeMatchesVerb(verb, fn.ReturnType) {
			items = append(items, LSPCompletionItem{
				Label:    fn.Name,
				Kind:     lspKindFunction,
				Detail:   formatFuncSignatureDetail("", fn),
				SortText: "3_" + fn.Name,
			})
		}
	}
	if typeMatchesVerb(verb, "sequence<number>") {
		items = append(items, LSPCompletionItem{
			Label:    "range",
			Kind:     lspKindFunction,
			Detail:   builtinDocs["range"].sig,
			SortText: "4_range",
		})
	}
	if typeMatchesVerb(verb, "sequence<text>") {
		for _, b := range []string{"split", "fields"} {
			items = append(items, LSPCompletionItem{
				Label:    b,
				Kind:     lspKindFunction,
				Detail:   builtinDocs[b].sig,
				SortText: "4_" + b,
			})
		}
	}
	if typeMatchesVerb(verb, "text") {
		for _, b := range []string{"ask", "trim", "upper", "lower", "replace", "join", "type"} {
			items = append(items, LSPCompletionItem{
				Label:    b,
				Kind:     lspKindFunction,
				Detail:   builtinDocs[b].sig,
				SortText: "4_" + b,
			})
		}
	}
	return items, true
}

func generalFallbackItems(sc *lspScopeInfo) []LSPCompletionItem {
	capHint := len(keywords) + len(builtinDocs) + 16
	if sc != nil {
		capHint += len(sc.vars) + len(sc.params) + len(sc.imports) + len(sc.funcs) + len(sc.defs) + len(sc.unions)
	}
	items := make([]LSPCompletionItem, 0, capHint)
	if sc != nil {
		for name := range sc.vars {
			if sc.consts[name] {
				detail := "const"
				if t := sc.varTypes[name]; t != "" {
					detail = t
				}
				items = append(items, LSPCompletionItem{
					Label:    name,
					Kind:     lspKindConstant,
					Detail:   detail,
					SortText: "1_" + name,
				})
				continue
			}
			detail := "variable"
			if t := sc.varTypes[name]; t != "" {
				detail = t
			}
			items = append(items, LSPCompletionItem{
				Label:    name,
				Kind:     lspKindVariable,
				Detail:   detail,
				SortText: "0_" + name,
			})
		}
		for param := range sc.params {
			detail := "parameter"
			if t := sc.varTypes[param]; t != "" {
				detail = t
			}
			items = append(items, LSPCompletionItem{
				Label:    param,
				Kind:     lspKindVariable,
				Detail:   detail,
				SortText: "0_" + param,
			})
		}
		if t, hasIt := sc.varTypes["it"]; hasIt {
			items = append(items, LSPCompletionItem{
				Label:    "it",
				Kind:     lspKindVariable,
				Detail:   t,
				SortText: "0_it",
			})
		}
		for alias, imp := range sc.imports {
			detail := "module " + imp.Name
			if imp.IsFileImport {
				detail = "module " + imp.Path
			}
			items = append(items, LSPCompletionItem{
				Label:    alias,
				Kind:     lspKindModule,
				Detail:   detail,
				SortText: "2_" + alias,
			})
		}
		for _, fn := range sc.funcs {
			items = append(items, LSPCompletionItem{
				Label:    fn.Name,
				Kind:     lspKindFunction,
				Detail:   formatFuncSignatureDetail("", fn),
				SortText: "3_" + fn.Name,
			})
		}
		for _, d := range sc.defs {
			items = append(items, LSPCompletionItem{
				Label:    d.Name,
				Kind:     lspKindStruct,
				Detail:   "def " + d.Name,
				SortText: "4_" + d.Name,
			})
		}
		for _, u := range sc.unions {
			items = append(items, LSPCompletionItem{
				Label:    u.Name,
				Kind:     lspKindEnum,
				Detail:   "union " + u.Name,
				SortText: "4_" + u.Name,
			})
		}
	}
	if sc != nil && sc.inTestBlock {
		items = append(items, LSPCompletionItem{
			Label:    "given",
			Kind:     lspKindKeyword,
			Detail:   "property test binding (given <name> is <Type>)",
			SortText: "4_given",
		})
	}
	return appendBuiltinAndKeywordItems(items, true)
}

func appendBuiltinAndKeywordItems(items []LSPCompletionItem, withSort bool) []LSPCompletionItem {
	for name, doc := range builtinDocs {
		item := LSPCompletionItem{
			Label:  name,
			Kind:   lspKindFunction,
			Detail: doc.sig,
		}
		if withSort {
			item.SortText = "5_" + name
		}
		items = append(items, item)
	}
	for kw := range keywords {
		item := LSPCompletionItem{
			Label:  kw,
			Kind:   lspKindKeyword,
			Detail: "keyword",
		}
		if withSort {
			item.SortText = "6_" + kw
		}
		items = append(items, item)
	}
	return items
}

func finalizeCompletionItems(items []LSPCompletionItem) []LSPCompletionItem {
	if len(items) == 0 {
		return []LSPCompletionItem{}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].SortText != items[j].SortText {
			return items[i].SortText < items[j].SortText
		}
		if items[i].Label != items[j].Label {
			return items[i].Label < items[j].Label
		}
		return items[i].Kind < items[j].Kind
	})
	seen := make(map[string]bool, len(items))
	out := make([]LSPCompletionItem, 0, len(items))
	for _, it := range items {
		key := it.Label
		if it.Kind == lspKindEnumMember {
			key = "enum:" + it.Label
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, it)
	}
	return out
}
