// CONTRACT: internal/ease/lsp_completion_types.go
// Purpose: with-block field, closed union literal, and type-target completion builders.
// Forbidden: No module/dot member rendering, no disk caching, no AST mutation.
// Depends-On: ast.go, lsp_scope.go, lsp_types.go, lsp_completion_context.go.
// Exports: none (package-internal LSP type completion builders).

package ease

import (
	"slices"
	"strings"
)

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

func resolveDefFieldUnionCandidates(f DefField, recName, modAlias string, sc *lspScopeInfo) []unionLitCandidate {
	if cands := collectDefFieldUnionCandidates(f, recName, modAlias, sc); len(cands) > 0 {
		return cands
	}
	if c, isCast := f.Default.(*CastExpr); isCast {
		t := c.TypeName
		if modAlias != "" && !strings.Contains(t, ".") {
			t = modAlias + "." + t
		}
		return resolveClosedUnionCandidatesForType(t, sc)
	}
	return nil
}

func collectDefFieldUnionCandidates(f DefField, recName, modAlias string, sc *lspScopeInfo) []unionLitCandidate {
	if len(f.Allowed) > 0 {
		return collectUnionExprCandidates(f.Allowed, recName+"."+f.Name, modAlias, sc)
	}
	if f.Domain != nil {
		return collectUnionExprCandidates([]Expr{f.Domain}, recName+"."+f.Name, modAlias, sc)
	}
	return nil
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
					if cands := collectDefFieldUnionCandidates(f, d.Name, modAlias, sc); len(cands) > 0 {
						return cands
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
					cands := resolveDefFieldUnionCandidates(f, d.Name, modAlias, sc)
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
