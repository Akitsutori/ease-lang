// CONTRACT: internal/ease/lsp_completion.go
// Purpose: Completion orchestration, verb-argument filtering, fallback candidates, and finalization.
// Forbidden: No duplicate doc extraction, no cursor scanning, no persistent caches.
// Depends-On: lsp_completion_context.go, lsp_completion_members.go, lsp_completion_types.go, builtin_registry.go.
// Exports: none (called via CompletionItemsFor* in lsp.go).

package ease

import (
	"sort"
	"strings"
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
