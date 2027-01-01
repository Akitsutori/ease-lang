// CONTRACT: internal/ease/lsp_types.go
// Purpose: Expression type inference and container-type unpacking for LSP features.
// Forbidden: No I/O, no caching, no hover/navigation/completion rendering.
// Depends-On: ast.go, builtin_registry.go, parser_decl.go, lsp_scope.go.
// Exports: none (package-internal LSP type-inference helpers).

package ease

import "strings"

func unpackMapType(t string) (keyType, valType string, ok bool) {
	if strings.HasPrefix(t, "map<") && strings.HasSuffix(t, ">") {
		return splitMapTypeArgs(t[4 : len(t)-1])
	}
	return "", "", false
}

func unpackGridCellType(t string) (string, bool) {
	if strings.HasPrefix(t, "grid_cell<") && strings.HasSuffix(t, ">") {
		return t[10 : len(t)-1], true
	}
	return "", false
}

func unpackMapEntryType(t string) (keyType, valType string, ok bool) {
	if strings.HasPrefix(t, "map_entry<") && strings.HasSuffix(t, ">") {
		return splitMapTypeArgs(t[10 : len(t)-1])
	}
	return "", "", false
}

func unpackContainerType(t string) (kind, elem string, ok bool) {
	if _, valType, isMap := unpackMapType(t); isMap {
		return "map", valType, true
	}
	for _, k := range []string{"sequence", "set", "bag", "grid", "inbox"} {
		prefix := k + "<"
		if strings.HasPrefix(t, prefix) && strings.HasSuffix(t, ">") {
			return k, t[len(prefix) : len(t)-1], true
		}
		if t == k {
			return k, "", true
		}
	}
	return "", "", false
}

func lspGivenDomainType(domain Expr) string {
	switch ex := domain.(type) {
	case *NumberConstraintExpr:
		return "number"
	case *IdentExpr:
		return ex.Name
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok {
			return id.Name + "." + ex.Field
		}
	case *TypedSequenceExpr:
		return "sequence<" + ex.ElemType + ">"
	}
	return ""
}

func lspInferExprType(e Expr, sc *lspScopeInfo) string {
	if e == nil {
		return ""
	}
	switch ex := e.(type) {
	case *NumberExpr:
		return "number"
	case *StringExpr, *InterpStringExpr:
		return "text"
	case *BoolExpr:
		return "bool"
	case *IdentExpr:
		if sc.defs[ex.Name] != nil || sc.unions[ex.Name] != nil {
			return ex.Name
		}
		if t, ok := sc.varTypes[ex.Name]; ok {
			return t
		}
	case *SequenceExpr:
		cKind := ex.ContainerKind()
		if len(ex.Elements) == 0 {
			return cKind + "<any>"
		}
		elemT := lspInferExprType(ex.Elements[0], sc)
		if elemT == "" {
			elemT = "any"
		}
		return cKind + "<" + elemT + ">"
	case *WithExpr:
		return lspInferExprType(ex.Base, sc)
	case *WhereExpr:
		t := lspInferExprType(ex.Target, sc)
		if kind, elem, ok := unpackContainerType(t); ok && kind == "grid" {
			if elem == "" {
				elem = "any"
			}
			return "sequence<grid_cell<" + elem + ">>"
		}
		return t
	case *UpdateExpr:
		return lspInferExprType(ex.Target, sc)
	case *BinaryExpr:
		return lspInferBinaryExprType(ex, sc)
	case *SortByExpr:
		return lspInferSortByExprType(ex, sc)
	case *LookupExpr:
		return lspInferLookupExprType(ex, sc)
	case *SwarmLoopExpr:
		return lspInferLoopMapExprType(ex.Iterable, ex.Body, sc)
	case *ProjectExpr:
		return lspInferLoopMapExprType(ex.Source, ex.Body, sc)
	case *CastExpr:
		return lspInferCastExprType(ex, sc)
	case *TypedSequenceExpr:
		return ex.ContainerKind() + "<" + ex.ElemType + ">"
	case *MapExpr:
		return "map<" + ex.KeyType + "," + ex.ValType + ">"
	case *GridExpr:
		return "grid<" + ex.ElemType + ">"
	case *InboxExpr:
		return "inbox<" + ex.ElemType + ">"
	case *FieldExpr:
		return lspInferFieldExprType(ex, sc)
	case *CallExpr:
		return lspInferCallExprType(ex, sc)
	}
	return ""
}

func lspInferBinaryExprType(ex *BinaryExpr, sc *lspScopeInfo) string {
	switch ex.Op {
	case "+", "-", "*", "/", "%":
		lt := lspInferExprType(ex.Left, sc)
		if k, _, ok := unpackContainerType(lt); ok && k == "grid" {
			return lt
		}
		rt := lspInferExprType(ex.Right, sc)
		if k, _, ok := unpackContainerType(rt); ok && k == "grid" {
			return rt
		}
	}
	return ""
}

func lspInferSortByExprType(ex *SortByExpr, sc *lspScopeInfo) string {
	t := lspInferExprType(ex.Target, sc)
	if kT, vT, isMap := unpackMapType(t); isMap {
		return "sequence<map_entry<" + kT + "," + vT + ">>"
	}
	if _, elem, ok := unpackContainerType(t); ok {
		if elem == "" {
			elem = "any"
		}
		return "sequence<" + elem + ">"
	}
	return t
}

func lspInferLookupExprType(ex *LookupExpr, sc *lspScopeInfo) string {
	targetT := lspInferExprType(ex.Target, sc)
	if _, elem, ok := unpackContainerType(targetT); ok && elem != "" && elem != "any" {
		return elem
	}
	if targetT == "text" {
		return "text"
	}
	if ex.Fallback != nil {
		return lspInferExprType(ex.Fallback, sc)
	}
	return ""
}

func lspInferLoopMapExprType(src, body Expr, sc *lspScopeInfo) string {
	srcT := lspInferExprType(src, sc)
	outKind, restore := lspPushLoopItScope(srcT, sc)
	defer restore()

	rt := lspInferExprType(body, sc)
	if rt != "" {
		return outKind + "<" + rt + ">"
	}
	return outKind + "<any>"
}

func lspPushLoopItScope(srcT string, sc *lspScopeInfo) (string, func()) {
	prevIt, hadIt := sc.varTypes["it"]
	prevIdx := sc.itHasIndex
	prevMapK, prevMapV := sc.itMapKey, sc.itMapVal
	prevGrid := sc.itGridElem

	outKind := "sequence"
	if kT, vT, isMap := unpackMapType(srcT); isMap {
		outKind = "bag"
		sc.itMapKey = kT
		sc.itMapVal = vT
		sc.itGridElem = ""
		sc.itHasIndex = false
		delete(sc.varTypes, "it")
	} else if kind, elem, ok := unpackContainerType(srcT); ok {
		sc.itMapKey, sc.itMapVal = "", ""
		if kind == "grid" {
			outKind = "grid"
			if elem == "" {
				elem = "any"
			}
			sc.itGridElem = elem
			sc.itHasIndex = false
			delete(sc.varTypes, "it")
		} else {
			sc.itGridElem = ""
			if elem != "" {
				sc.varTypes["it"] = elem
			}
			if kind == "set" || kind == "bag" {
				outKind = "bag"
				sc.itHasIndex = false
			} else {
				sc.itHasIndex = true
			}
		}
	}

	restore := func() {
		if hadIt {
			sc.varTypes["it"] = prevIt
		} else {
			delete(sc.varTypes, "it")
		}
		sc.itHasIndex = prevIdx
		sc.itMapKey, sc.itMapVal = prevMapK, prevMapV
		sc.itGridElem = prevGrid
	}
	return outKind, restore
}

func lspInferCastExprType(ex *CastExpr, sc *lspScopeInfo) string {
	if ex.MapKeyType != "" && ex.MapValType != "" {
		return "map<" + ex.MapKeyType + "," + ex.MapValType + ">"
	}
	switch ex.TypeName {
	case "json":
		return "json"
	case "csv":
		targetT := lspInferExprType(ex.Target, sc)
		if targetT == "text" {
			return "sequence<map>"
		}
		if _, _, ok := unpackContainerType(targetT); ok {
			return "text"
		}
		return "sequence<map>"
	case "bytes":
		return "sequence<number>"
	case "set", "bag", "sequence", "grid":
		t := lspInferExprType(ex.Target, sc)
		if ex.TypeName != "sequence" && ex.TypeName != "grid" {
			if _, vT, isMap := unpackMapType(t); isMap && vT != "" {
				return ex.TypeName + "<" + vT + ">"
			}
		}
		if _, elem, ok := unpackContainerType(t); ok && elem != "" {
			return ex.TypeName + "<" + elem + ">"
		}
		return ex.TypeName + "<any>"
	default:
		t := lspInferExprType(ex.Target, sc)
		if kind, _, ok := unpackContainerType(t); ok {
			return kind + "<" + ex.TypeName + ">"
		}
		return ex.TypeName
	}
}

func lspInferFieldExprType(ex *FieldExpr, sc *lspScopeInfo) string {
	if id, ok := ex.Target.(*IdentExpr); ok {
		if id.Name == "it" {
			if t, handled := lspInferItFieldType(ex.Field, sc); handled {
				return t
			}
		}
		if imp, isImp := sc.imports[id.Name]; isImp && imp.ModuleProg != nil {
			return lspInferModuleFieldType(id.Name, imp, ex.Field, sc)
		}
	}
	recT := lspInferExprType(ex.Target, sc)
	if kind, _, ok := unpackContainerType(recT); ok && kind == "grid" {
		if ex.Field == "x" || ex.Field == "y" {
			return "number"
		}
		return ""
	}
	if cellElem, isCell := unpackGridCellType(recT); isCell {
		if ex.Field == "x" || ex.Field == "y" {
			return "number"
		}
		if ex.Field == "value" && cellElem != "any" {
			return cellElem
		}
		return ""
	}
	if kT, vT, isEntry := unpackMapEntryType(recT); isEntry {
		if ex.Field == "key" && kT != "any" {
			return kT
		}
		if ex.Field == "value" && vT != "any" {
			return vT
		}
		return ""
	}
	return lspInferRecordFieldType(recT, ex.Field, sc)
}

func lspInferItFieldType(field string, sc *lspScopeInfo) (string, bool) {
	if sc.itMapKey != "" {
		switch field {
		case "key":
			return sc.itMapKey, true
		case "value":
			return sc.itMapVal, true
		default:
			return "", true
		}
	}
	if sc.itGridElem != "" {
		if field == "x" || field == "y" {
			return "number", true
		}
		if field == "value" && sc.itGridElem != "any" {
			return sc.itGridElem, true
		}
		return "", true
	}
	if field == "index" && sc.itHasIndex {
		return "number", true
	}
	return "", false
}

func lspInferModuleFieldType(modName string, imp *ImportDecl, field string, sc *lspScopeInfo) string {
	for _, d := range imp.ModuleProg.Defs {
		if d.Name == field {
			return modName + "." + field
		}
	}
	for _, u := range imp.ModuleProg.Unions {
		if u.Name == field {
			return modName + "." + field
		}
	}
	for _, st := range imp.ModuleProg.Body {
		if cs, isConst := st.(*ConstDeclStmt); isConst && cs.Name == field {
			modSc := sc.moduleScope(modName, imp)
			return qualifyModuleTypeName(modName, imp, lspInferExprType(cs.Value, modSc))
		}
	}
	return ""
}

func lspInferRecordFieldType(recT, field string, sc *lspScopeInfo) string {
	d, modAlias, imp := lookupDefDeclInScope(sc, recT)
	if d == nil {
		return ""
	}
	for _, f := range d.Fields {
		if f.Name != field {
			continue
		}
		if f.Default != nil {
			var ft string
			if imp != nil && imp.ModuleProg != nil {
				modSc := sc.moduleScope(modAlias, imp)
				ft = qualifyModuleTypeName(modAlias, imp, lspInferExprType(f.Default, modSc))
			} else {
				ft = lspInferExprType(f.Default, sc)
			}
			if ft != "" {
				return ft
			}
		}
		if len(f.Allowed) > 0 {
			return lspInferExprType(f.Allowed[0], sc)
		}
	}
	return ""
}

func lspInferCallExprType(ex *CallExpr, sc *lspScopeInfo) string {
	if ex.Module != "" {
		return lspInferModuleCallType(ex, sc)
	}
	return lspInferBuiltinCallType(ex, sc)
}

func lspInferModuleCallType(ex *CallExpr, sc *lspScopeInfo) string {
	imp, isImp := sc.imports[ex.Module]
	if !isImp {
		return ""
	}
	if imp.Name == "screen" && (ex.Callee == "show" || ex.Callee == "present") {
		return ex.Module + ".FrameState"
	}
	if imp.Name == "system" && ex.Callee == "run" {
		return ex.Module + ".process_report"
	}
	if imp.Name == "network" && ex.Callee == "request" {
		return ex.Module + ".http_response"
	}
	if imp.Name == "random" {
		if t := lspInferRandomCallType(ex, sc); t != "" {
			return t
		}
	}
	if imp.Name == "text" {
		if ex.Callee == "detect" {
			return ex.Module + ".encoding_kind"
		}
		if ex.Callee == "decode" || ex.Callee == "recover" {
			return "text"
		}
		if ex.Callee == "extract" {
			return "sequence<text>"
		}
	}
	if imp.ModuleProg == nil {
		return ""
	}
	for _, fn := range imp.ModuleProg.Functions {
		if fn.Name != ex.Callee || fn.ReturnType == "" {
			continue
		}
		if fn.ReturnElemType != "" {
			cKind := "sequence"
			if k, _, ok := unpackContainerType(fn.ReturnType); ok {
				cKind = k
			}
			return cKind + "<" + qualifyModuleTypeName(ex.Module, imp, fn.ReturnElemType) + ">"
		}
		return qualifyModuleTypeName(ex.Module, imp, fn.ReturnType)
	}
	return ""
}

func lspInferRandomCallType(ex *CallExpr, sc *lspScopeInfo) string {
	switch ex.Callee {
	case "roll":
		return "number"
	case "pick":
		if len(ex.Args) >= 1 {
			t := lspInferExprType(ex.Args[0], sc)
			if _, elem, ok := unpackContainerType(t); ok && elem != "" && elem != "any" {
				return elem
			}
		}
	case "shuffle":
		if len(ex.Args) >= 1 {
			t := lspInferExprType(ex.Args[0], sc)
			if _, elem, ok := unpackContainerType(t); ok {
				if elem == "" {
					elem = "any"
				}
				return "sequence<" + elem + ">"
			}
		}
	}
	return ""
}

func lspInferBuiltinCallType(ex *CallExpr, sc *lspScopeInfo) string {
	if fn := sc.funcs[ex.Callee]; fn != nil && fn.ReturnType != "" {
		return fn.ReturnType
	}
	switch ex.Callee {
	case "ask", "trim", "upper", "lower", "replace", "join", "type":
		return "text"
	case "sys_args", "split", "fields":
		return "sequence<text>"
	case "sys_env":
		return "map<text,text>"
	case "size", "count", "sum", "avg", "abs", "floor", "round", "min", "max", "math_sin", "math_cos", "math_tan", "math_atan2", "math_sqrt", "math_pow", "math_exp", "math_log", "math_noise", "math_pnoise", "math_fbm":
		return "number"
	case "range":
		return "sequence<number>"
	case "insert", "upsert":
		if len(ex.Args) >= 1 {
			return lspInferExprType(ex.Args[0], sc)
		}
	case "keys":
		if len(ex.Args) >= 1 {
			if kT, _, isMap := unpackMapType(lspInferExprType(ex.Args[0], sc)); isMap {
				return "set<" + kT + ">"
			}
		}
	case "slice":
		if len(ex.Args) >= 1 {
			t := lspInferExprType(ex.Args[0], sc)
			if t == "text" {
				return "text"
			}
			if _, elem, ok := unpackContainerType(t); ok {
				if elem == "" {
					elem = "any"
				}
				return "sequence<" + elem + ">"
			}
		}
		return "sequence<any>"
	case "sort":
		if len(ex.Args) >= 1 {
			t := lspInferExprType(ex.Args[0], sc)
			if _, elem, ok := unpackContainerType(t); ok {
				if elem == "" {
					elem = "any"
				}
				return "sequence<" + elem + ">"
			}
		}
		return "sequence<any>"
	case "append", "concat":
		return lspInferContainerAppendType(ex, sc)
	case "include", "exclude", "merge":
		return lspInferContainerSetBagType(ex, sc)
	}
	return ""
}

func lspInferContainerAppendType(ex *CallExpr, sc *lspScopeInfo) string {
	if len(ex.Args) >= 1 {
		t := lspInferExprType(ex.Args[0], sc)
		if _, elem, ok := unpackContainerType(t); ok && elem != "" && elem != "any" {
			return "sequence<" + elem + ">"
		}
		if len(ex.Args) >= 2 {
			el := lspInferExprType(ex.Args[1], sc)
			if ex.Callee == "concat" {
				if _, elem2, ok2 := unpackContainerType(el); ok2 && elem2 != "" {
					return "sequence<" + elem2 + ">"
				}
			} else if el != "" {
				return "sequence<" + el + ">"
			}
		}
	}
	return "sequence<any>"
}

func lspInferContainerSetBagType(ex *CallExpr, sc *lspScopeInfo) string {
	if len(ex.Args) < 1 {
		return ""
	}
	t := lspInferExprType(ex.Args[0], sc)
	kind, elem, ok := unpackContainerType(t)
	if !ok {
		return ""
	}
	if elem != "" && elem != "any" {
		return kind + "<" + elem + ">"
	}
	if (kind == "set" || kind == "bag") && len(ex.Args) >= 2 {
		el := lspInferExprType(ex.Args[1], sc)
		if ex.Callee == "merge" {
			if _, elem2, ok2 := unpackContainerType(el); ok2 && elem2 != "" {
				return kind + "<" + elem2 + ">"
			}
		} else if el != "" {
			return kind + "<" + el + ">"
		}
	}
	return kind + "<any>"
}

// DefinitionForURI resolves Go-to-Definition locations for a single source string (exported for tests).
