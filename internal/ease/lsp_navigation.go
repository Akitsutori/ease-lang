// CONTRACT: internal/ease/lsp_navigation.go
// Purpose: Go-to-Definition, Find-References, and AST walker helpers.
// Forbidden: No position/UTF-16 utilities, no hover formatting, no completion scoring.
// Depends-On: ast.go, lsp_scope.go, lsp_types.go.
// Exports: DefinitionForURI, ReferencesForURI.

package ease

import (
	"fmt"
	"strings"
)

func DefinitionForURI(uri, source string, pos LSPPosition) []LSPLocation {
	s := NewLSPServer(nil, nil)
	s.setDoc(uri, source)
	return s.definitionForURI(uri, pos)
}

func (s *LSPServer) definitionForURI(uri string, pos LSPPosition) []LSPLocation {
	prog, src, lines, ok := s.resolveProgramWithFallback(uri)
	if !ok || prog == nil {
		return []LSPLocation{}
	}
	tok, found := lspTokenAt(src, lines, pos)
	if !found {
		return []LSPLocation{}
	}
	sc := collectLSPScope(prog, tok.line)

	// 1. Clicking on an import path string `"./other.ease"`: jump to top of target file.
	if tok.isString {
		for _, imp := range prog.Imports {
			if imp.IsFileImport && imp.Line == tok.line && imp.Path == tok.word {
				if targetURI := s.resolveTargetURI(uri, imp.Path); targetURI != "" {
					return []LSPLocation{{
						URI:   targetURI,
						Range: LSPRange{Start: LSPPosition{0, 0}, End: LSPPosition{0, 0}},
					}}
				}
			}
		}
		return []LSPLocation{}
	}

	// 2. Qualified symbol: `mod:fn` or `mod.Rec` or `rec.field`.
	if tok.qualLeft != "" {
		if imp, isImp := sc.imports[tok.qualLeft]; isImp {
			if targetURI, tProg, tLines, ok := s.resolveImportedModule(uri, imp); ok {
				if loc, hit := findDeclLocation(targetURI, tProg, tLines, tok.word); hit {
					return []LSPLocation{loc}
				}
			}
			return []LSPLocation{}
		}
		if tok.qualSep == "." {
			if recType, ok := sc.varTypes[tok.qualLeft]; ok && recType != "" {
				if loc, hit := s.findFieldLocation(uri, lines, sc, recType, tok.word); hit {
					return []LSPLocation{loc}
				}
			}
			// Fallback: search matching field name in local defs if variable type was dynamic.
			for _, d := range prog.Defs {
				if d.Imported {
					continue
				}
				for _, f := range d.Fields {
					if f.Name == tok.word {
						return []LSPLocation{locationFromPos(uri, lines, f.Line, f.Col, len([]rune(f.Name)))}
					}
				}
			}
		}
	}

	// 3. Field inside `with` expression (`rec with field = ...`).
	if loc, hit := s.findWithFieldLocation(uri, lines, prog, sc, tok); hit {
		return []LSPLocation{loc}
	}

	// 4. Cursor on module alias `mod` in `mod:fn` or `mod.Rec`.
	if imp, isImp := sc.imports[tok.word]; isImp {
		return []LSPLocation{locationFromPos(uri, lines, imp.Line, imp.Col, len([]rune(tok.word)))}
	}

	// 5. Enclosing function parameter (shadows global variable of same name).
	if pPos, isParam := sc.params[tok.word]; isParam {
		return []LSPLocation{locationFromPos(uri, lines, pPos.Line, pPos.Col, len([]rune(tok.word)))}
	}

	// 6. Local/global variable or constant.
	if vPos, isVar := sc.vars[tok.word]; isVar {
		return []LSPLocation{locationFromPos(uri, lines, vPos.Line, vPos.Col, len([]rune(tok.word)))}
	}

	// 7. Top-level function, def record, or union.
	if loc, hit := findDeclLocation(uri, prog, lines, tok.word); hit {
		return []LSPLocation{loc}
	}
	return []LSPLocation{}
}

func findDeclLocation(uri string, prog *Program, lines []string, name string) (LSPLocation, bool) {
	for _, fn := range prog.Functions {
		if fn.Name == name {
			return locationFromPos(uri, lines, fn.Line, fn.Col, len([]rune(fn.Name))+3), true
		}
	}
	for _, d := range prog.Defs {
		if !d.Imported && d.Name == name {
			return locationFromPos(uri, lines, d.Line, d.Col, len([]rune(d.Name))+4), true
		}
	}
	for _, u := range prog.Unions {
		if !u.Imported && u.Name == name {
			return locationFromPos(uri, lines, u.Line, u.Col, len([]rune(u.Name))+4), true
		}
	}
	for _, st := range prog.Body {
		if cs, ok := st.(*ConstDeclStmt); ok && cs.Name == name {
			return locationFromPos(uri, lines, cs.Line, cs.Col, len([]rune(cs.Name))+4), true
		}
	}
	return LSPLocation{}, false
}

func (s *LSPServer) resolveImportedModule(baseURI string, imp *ImportDecl) (targetURI string, tProg *Program, tLines []string, ok bool) {
	if imp == nil || !imp.IsFileImport {
		return "", nil, nil, false
	}
	targetURI = s.resolveTargetURI(baseURI, imp.Path)
	tProg, _, tLines, tOk := s.resolveProgramWithFallback(targetURI)
	if !tOk && imp.ModuleProg != nil {
		tProg = imp.ModuleProg
		tLines = splitLinesNormalized(imp.ModuleSource)
	}
	return targetURI, tProg, tLines, tProg != nil
}

func (s *LSPServer) findFieldLocation(uri string, lines []string, sc *lspScopeInfo, recType, fieldName string) (LSPLocation, bool) {
	if dot := strings.IndexByte(recType, '.'); dot > 0 {
		modAlias := recType[:dot]
		defName := recType[dot+1:]
		if imp, ok := sc.imports[modAlias]; ok {
			if targetURI, tProg, tLines, ok := s.resolveImportedModule(uri, imp); ok {
				for _, d := range tProg.Defs {
					if d.Name == defName {
						for _, f := range d.Fields {
							if f.Name == fieldName {
								return locationFromPos(targetURI, tLines, f.Line, f.Col, len([]rune(f.Name))), true
							}
						}
					}
				}
			}
		}
		return LSPLocation{}, false
	}
	if d := sc.defs[recType]; d != nil {
		for _, f := range d.Fields {
			if f.Name == fieldName {
				return locationFromPos(uri, lines, f.Line, f.Col, len([]rune(f.Name))), true
			}
		}
	}
	return LSPLocation{}, false
}

func (s *LSPServer) findWithFieldLocation(uri string, lines []string, prog *Program, sc *lspScopeInfo, tok lspCursorToken) (LSPLocation, bool) {
	var foundBase Expr
	walkAllExprs(prog, func(e Expr) {
		if foundBase != nil {
			return
		}
		if we, ok := e.(*WithExpr); ok {
			for _, u := range we.Updates {
				if u.Name == tok.word && u.Line == tok.line && u.Col == tok.col {
					foundBase = we.Base
					return
				}
			}
		}
	})
	if foundBase == nil {
		return LSPLocation{}, false
	}
	recType := lspInferExprType(foundBase, sc)
	if recType == "" {
		return LSPLocation{}, false
	}
	return s.findFieldLocation(uri, lines, sc, recType, tok.word)
}

// HoverForURI returns Markdown hover info for a single source string (exported for tests).
func ReferencesForURI(uri, source string, pos LSPPosition, includeDecl bool) []LSPLocation {
	s := NewLSPServer(nil, nil)
	s.setDoc(uri, source)
	return s.referencesForURI(uri, pos, includeDecl)
}

func (s *LSPServer) referencesForURI(uri string, pos LSPPosition, includeDecl bool) []LSPLocation {
	prog, src, lines, ok := s.resolveProgramWithFallback(uri)
	if !ok || prog == nil {
		return []LSPLocation{}
	}
	tok, found := lspTokenAt(src, lines, pos)
	if !found || tok.isString {
		return []LSPLocation{}
	}
	sc := collectLSPScope(prog, tok.line)
	target := tok.word

	var locs []LSPLocation
	// Cross-file reference case 1: `mod:sym` or `mod.sym` -> find references in target file and all open importers.
	if tok.qualLeft != "" {
		if imp, isImp := sc.imports[tok.qualLeft]; isImp && imp.IsFileImport {
			targetURI := s.resolveTargetURI(uri, imp.Path)
			targetPath := fileURIToPath(targetURI)
			if tProg, _, tLines, tOk := s.resolveProgramWithFallback(targetURI); tOk {
				locs = append(locs, collectLocalSymbolRefs(targetURI, tProg, tLines, target, nil, includeDecl)...)
			}
			locs = append(locs, s.collectImporterRefs(targetPath, target)...)
			return locs
		}
	}

	// Scope-aware local references in current file.
	var fnScope *FuncDecl
	if _, isParam := sc.params[target]; isParam {
		fnScope = sc.enclosingFn
	} else if vPos, isVar := sc.vars[target]; isVar && sc.enclosingFn != nil && vPos.Line >= sc.enclosingFn.Line {
		fnScope = sc.enclosingFn
	}

	locs = append(locs, collectLocalSymbolRefs(uri, prog, lines, target, fnScope, includeDecl)...)

	// Cross-file reference case 2: cursor on top-level `to fn` or `def Rec` -> also check open importers.
	if fnScope == nil {
		if _, isDecl := findDeclLocation(uri, prog, lines, target); isDecl {
			if curPath := fileURIToPath(uri); curPath != "" {
				locs = append(locs, s.collectImporterRefs(curPath, target)...)
			}
		}
	}
	return locs
}

func (s *LSPServer) collectImporterRefs(targetPath, symName string) []LSPLocation {
	if targetPath == "" {
		return nil
	}
	s.docsMu.RLock()
	openURIs := make([]string, 0, len(s.docs))
	for u := range s.docs {
		openURIs = append(openURIs, u)
	}
	s.docsMu.RUnlock()

	var locs []LSPLocation
	for _, openURI := range openURIs {
		if pathsEqual(fileURIToPath(openURI), targetPath) {
			continue
		}
		oProg, _, oLines, oOk := s.resolveProgramWithFallback(openURI)
		if !oOk || oProg == nil {
			continue
		}
		var matchingAliases []string
		for _, imp := range oProg.Imports {
			if !imp.IsFileImport {
				continue
			}
			if pathsEqual(fileURIToPath(resolveImportTargetURI(openURI, imp.Path)), targetPath) {
				matchingAliases = append(matchingAliases, imp.Alias)
			}
		}
		if len(matchingAliases) == 0 {
			continue
		}
		aliasSet := make(map[string]bool, len(matchingAliases))
		for _, a := range matchingAliases {
			aliasSet[a] = true
		}
		walkAllExprs(oProg, func(e Expr) {
			switch ex := e.(type) {
			case *CallExpr:
				if aliasSet[ex.Module] && ex.Callee == symName {
					locs = append(locs, locationFromPos(openURI, oLines, ex.Line, ex.Col, len([]rune(ex.Module))+1+len([]rune(symName))))
				}
			case *FieldExpr:
				if id, ok := ex.Target.(*IdentExpr); ok && aliasSet[id.Name] && ex.Field == symName {
					locs = append(locs, locationFromPos(openURI, oLines, ex.Line, ex.Col, len([]rune(id.Name))+1+len([]rune(symName))))
				}
			}
		})
	}
	return locs
}

func collectLocalTypeRefExpr(e Expr, name string, nameLen int, add func(line, col, rLen int)) {
	switch ex := e.(type) {
	case *CastExpr:
		if ex.TypeName == name && ex.TypeLine > 0 {
			add(ex.TypeLine, ex.TypeCol, nameLen)
		}
	case *TypeCheckExpr:
		if ex.TypeName == name {
			add(ex.Line, ex.Col, nameLen)
		}
	case *TypedSequenceExpr:
		if ex.ElemType == name && ex.TypeLine > 0 {
			add(ex.TypeLine, ex.TypeCol, nameLen)
		}
	case *GridExpr:
		if ex.ElemType == name && ex.ElemTypeLine > 0 {
			add(ex.ElemTypeLine, ex.ElemTypeCol, nameLen)
		}
	case *InboxExpr:
		if ex.ElemType == name && ex.TypeLine > 0 {
			add(ex.TypeLine, ex.TypeCol, nameLen)
		}
	}
}

func collectLocalSymbolRefs(uri string, prog *Program, lines []string, name string, onlyInFn *FuncDecl, includeDecl bool) []LSPLocation {
	var locs []LSPLocation
	seen := make(map[string]bool)
	add := func(line, col, rLen int) {
		if line <= 0 || col <= 0 {
			return
		}
		key := fmt.Sprintf("%d:%d", line, col)
		if seen[key] {
			return
		}
		seen[key] = true
		locs = append(locs, locationFromPos(uri, lines, line, col, rLen))
	}
	nameLen := len([]rune(name))

	if includeDecl && onlyInFn == nil {
		if loc, ok := findDeclLocation(uri, prog, lines, name); ok {
			add(loc.Range.Start.Line+1, loc.Range.Start.Character+1, nameLen)
		}
	}
	if includeDecl && onlyInFn != nil {
		add(onlyInFn.Line, onlyInFn.Col, len([]rune(onlyInFn.Name))+3)
	}

	visitExpr := func(e Expr) {
		switch ex := e.(type) {
		case *IdentExpr:
			if ex.Name == name {
				add(ex.Line, ex.Col, nameLen)
			}
		case *CallExpr:
			if ex.Module == "" && ex.Callee == name {
				add(ex.Line, ex.Col, nameLen)
			}
		case *FieldExpr:
			if ex.Field == name {
				add(ex.Line, ex.Col, nameLen)
			}
		case *WithExpr:
			for _, u := range ex.Updates {
				if u.Name == name {
					add(u.Line, u.Col, nameLen)
				}
			}
		case *UpdateExpr:
			for _, u := range ex.Updates {
				if u.Name == name {
					add(u.Line, u.Col, nameLen)
				}
			}
		case *CastExpr, *TypeCheckExpr, *TypedSequenceExpr, *GridExpr, *InboxExpr:
			collectLocalTypeRefExpr(ex, name, nameLen, add)
		}
	}

	visitStmt := func(s Stmt) {
		switch st := s.(type) {
		case *AssignStmt:
			if st.Name == name && (includeDecl || onlyInFn == nil) {
				add(st.Line, st.Col, nameLen)
			}
		case *ConstDeclStmt:
			if st.Name == name && includeDecl {
				add(st.Line, st.Col, nameLen)
			}
		}
	}

	if onlyInFn != nil {
		walkStmtsAndExprs(onlyInFn.Body, visitStmt, visitExpr)
		return locs
	}
	for _, d := range prog.Defs {
		if d.Imported {
			continue
		}
		for _, f := range d.Fields {
			if f.Name == name && includeDecl {
				add(f.Line, f.Col, nameLen)
			}
			walkExprTree(f.Default, visitExpr)
			for _, opt := range f.Allowed {
				walkExprTree(opt, visitExpr)
			}
		}
	}
	for _, u := range prog.Unions {
		if u.Imported {
			continue
		}
		for _, v := range u.Variants {
			walkExprTree(v, visitExpr)
		}
	}
	walkStmtsAndExprs(prog.Body, visitStmt, visitExpr)
	for _, fn := range prog.Functions {
		walkStmtsAndExprs(fn.Body, visitStmt, visitExpr)
	}
	walkCheckBlocksRefs(prog.Checks, visitStmt, visitExpr)
	return locs
}

func walkCheckBlocksRefs(checks []*CheckBlock, visitStmt func(Stmt), visitExpr func(Expr)) {
	for _, chk := range checks {
		for _, g := range chk.Givens {
			walkExprTree(g.Domain, visitExpr)
		}
		walkStmtsAndExprs(chk.Body, visitStmt, visitExpr)
	}
}

func walkAllExprs(prog *Program, fn func(Expr)) {
	for _, d := range prog.Defs {
		for _, f := range d.Fields {
			walkExprTree(f.Default, fn)
			for _, opt := range f.Allowed {
				walkExprTree(opt, fn)
			}
		}
	}
	for _, u := range prog.Unions {
		for _, v := range u.Variants {
			walkExprTree(v, fn)
		}
	}
	walkStmtsAndExprs(prog.Body, nil, fn)
	for _, f := range prog.Functions {
		walkStmtsAndExprs(f.Body, nil, fn)
	}
	for _, c := range prog.Checks {
		for _, g := range c.Givens {
			walkExprTree(g.Domain, fn)
		}
		walkStmtsAndExprs(c.Body, nil, fn)
	}
}

func walkStmtsAndExprs(stmts []Stmt, onStmt func(Stmt), onExpr func(Expr)) {
	var stmtCB func(Stmt) bool
	if onStmt != nil {
		stmtCB = func(st Stmt) bool {
			onStmt(st)
			return true
		}
	}
	var exprCB func(Expr) bool
	if onExpr != nil {
		exprCB = func(e Expr) bool {
			onExpr(e)
			return true
		}
	}
	walkStmts(stmts, stmtCB, exprCB)
}

func walkExprTree(e Expr, onExpr func(Expr)) {
	if e == nil || onExpr == nil {
		return
	}
	walkExpr(e, nil, func(ex Expr) bool {
		onExpr(ex)
		return true
	})
}
