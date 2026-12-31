// CONTRACT: internal/ease/lsp_completion_members.go
// Purpose: Module function (mod:), dot member (mod./rec./it.), and record field completion builders.
// Forbidden: No duplicate doc extraction, no cursor scanning, no fallback ranking.
// Depends-On: doc.go (BuildModuleDocFromAST), lsp_scope.go, lsp_types.go.
// Exports: none (package-internal LSP member completion builders).

package ease

import "strings"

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

func moduleMemberDocs(recv string, imp *ImportDecl) (recDocs, unionDocs, constDocs map[string]string) {
	modDoc := BuildModuleDocFromAST(recv, imp.ModuleSource, imp.ModuleProg)
	recDocs = make(map[string]string, len(modDoc.Records))
	for _, r := range modDoc.Records {
		if r.Doc != "" {
			recDocs[r.Name] = r.Doc
		}
	}
	unionDocs = make(map[string]string, len(modDoc.Unions))
	for _, u := range modDoc.Unions {
		if u.Doc != "" {
			unionDocs[u.Name] = u.Doc
		}
	}
	constDocs = make(map[string]string, len(modDoc.Consts))
	for _, c := range modDoc.Consts {
		if c.Doc != "" {
			constDocs[c.Name] = c.Doc
		}
	}
	return recDocs, unionDocs, constDocs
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
			recDocs, unionDocs, constDocs := moduleMemberDocs(recv, imp)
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
	if f.Domain != nil {
		return false
	}
	if len(f.Allowed) > 0 {
		return true
	}
	return checkExprReq(f.Default)
}

func inferDefFieldDetail(f DefField, modAlias string, imp *ImportDecl, modSc, sc *lspScopeInfo) string {
	if f.Domain != nil && f.Default != nil {
		domName := formatExprStub(f.Domain)
		if modAlias != "" && !strings.Contains(domName, ".") && domName != "number" && domName != "text" {
			domName = modAlias + "." + domName
		}
		return domName + " with " + formatExprStub(f.Default)
	}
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
