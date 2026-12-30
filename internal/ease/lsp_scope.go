// CONTRACT: internal/ease/lsp_scope.go
// Purpose: Cursor token resolution, path/UTF-16 position helpers, and LSP scope tables.
// Forbidden: No expression type inference, no hover/completion rendering, no caching.
// Depends-On: ast.go, lexer.go.
// Exports: none (package-internal LSP scope and position helpers).

package ease

import (
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

func splitLinesNormalized(src string) []string {
	return strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
}

func normalizeFSPath(p string) string {
	if p == "" {
		return ""
	}
	return filepath.Clean(p)
}

func pathsEqual(a, b string) bool {
	na := normalizeFSPath(a)
	nb := normalizeFSPath(b)
	if na == "" || nb == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(na, nb)
	}
	return na == nb
}

func pathToFileURI(p string) string {
	if p == "" {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = filepath.Clean(p)
	}
	slash := filepath.ToSlash(abs)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	u := url.URL{Scheme: "file", Path: slash}
	return u.String()
}

func resolveImportTargetURI(baseURI, relPath string) string {
	basePath := fileURIToPath(baseURI)
	if basePath == "" || relPath == "" {
		return ""
	}
	joined := filepath.Join(filepath.Dir(basePath), filepath.FromSlash(relPath))
	return pathToFileURI(joined)
}

func (s *LSPServer) findOpenURIByPath(targetPath string) (string, bool) {
	s.docsMu.RLock()
	defer s.docsMu.RUnlock()
	for u := range s.docs {
		if pathsEqual(fileURIToPath(u), targetPath) {
			return u, true
		}
	}
	for u := range s.lastGood {
		if pathsEqual(fileURIToPath(u), targetPath) {
			return u, true
		}
	}
	return "", false
}

func (s *LSPServer) resolveTargetURI(baseURI, relPath string) string {
	resolved := resolveImportTargetURI(baseURI, relPath)
	if resolved == "" {
		return ""
	}
	targetPath := fileURIToPath(resolved)
	if openURI, ok := s.findOpenURIByPath(targetPath); ok {
		return openURI
	}
	return resolved
}

// utf16PosToLineCol converts a 0-based LSP Position (UTF-16 character offset) to 1-based Ease line and rune column.
func utf16PosToLineCol(lines []string, pos LSPPosition) (int, int) {
	if pos.Line < 0 || pos.Line >= len(lines) {
		return pos.Line + 1, pos.Character + 1
	}
	lineText := lines[pos.Line]
	u16 := 0
	runeCol := 1
	for _, r := range lineText {
		if u16 >= pos.Character {
			break
		}
		step := 1
		if r > 0xFFFF {
			step = 2
		}
		u16 += step
		runeCol++
	}
	return pos.Line + 1, runeCol
}

type lspCursorToken struct {
	word       string
	line       int
	col        int
	runeLen    int
	isString   bool
	qualLeft   string
	qualSep    string // ":" or "."
	isQualBase bool
	qualRight  string
}

func isIdentRune(r rune) bool {
	if r == '_' {
		return true
	}
	if r >= '0' && r <= '9' {
		return true
	}
	if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
		return true
	}
	return r > 127 && r != ' ' && r != '\t' && r != '\r' && r != '\n' && r != '.' && r != ':' && r != ',' && r != '(' && r != ')' && r != '"' && r != '\''
}

func lspTokenAt(src string, lines []string, pos LSPPosition) (lspCursorToken, bool) {
	line1, col1 := utf16PosToLineCol(lines, pos)
	tokens, err := NewLexer(src).Tokenize()
	if err == nil {
		var lineToks []Token
		for _, t := range tokens {
			if t.Line == line1 && t.Type != TOK_NEWLINE && t.Type != TOK_EOF {
				lineToks = append(lineToks, t)
			}
		}
		for i, t := range lineToks {
			rLen := len([]rune(t.Lexeme))
			if t.Type == TOK_STRING {
				rLen += 2 // include surrounding quotes
			}
			if rLen < 1 {
				rLen = 1
			}
			if col1 >= t.Col && col1 < t.Col+rLen {
				ct := lspCursorToken{
					word:     t.Lexeme,
					line:     t.Line,
					col:      t.Col,
					runeLen:  rLen,
					isString: t.Type == TOK_STRING,
				}
				if i >= 2 && (lineToks[i-1].Type == TOK_COLON || lineToks[i-1].Type == TOK_DOT) {
					ct.qualLeft = lineToks[i-2].Lexeme
					ct.qualSep = lineToks[i-1].Lexeme
				}
				if i+2 < len(lineToks) && (lineToks[i+1].Type == TOK_COLON || lineToks[i+1].Type == TOK_DOT) {
					ct.isQualBase = true
					ct.qualSep = lineToks[i+1].Lexeme
					ct.qualRight = lineToks[i+2].Lexeme
				}
				return ct, true
			}
		}
	}

	// Fallback: simple rune scan on the current line when lexer fails on incomplete input.
	if pos.Line < 0 || pos.Line >= len(lines) {
		return lspCursorToken{}, false
	}
	runes := []rune(lines[pos.Line])
	idx := col1 - 1
	if idx < 0 || idx >= len(runes) {
		if idx == len(runes) && idx > 0 {
			idx--
		} else {
			return lspCursorToken{}, false
		}
	}
	if !isIdentRune(runes[idx]) {
		return lspCursorToken{}, false
	}
	start := idx
	for start > 0 && isIdentRune(runes[start-1]) {
		start--
	}
	end := idx + 1
	for end < len(runes) && isIdentRune(runes[end]) {
		end++
	}
	word := string(runes[start:end])
	ct := lspCursorToken{
		word:    word,
		line:    line1,
		col:     start + 1,
		runeLen: end - start,
	}
	if start >= 2 && (runes[start-1] == ':' || runes[start-1] == '.') && isIdentRune(runes[start-2]) {
		qEnd := start - 1
		qStart := qEnd - 1
		for qStart > 0 && isIdentRune(runes[qStart-1]) {
			qStart--
		}
		ct.qualLeft = string(runes[qStart:qEnd])
		ct.qualSep = string(runes[start-1])
	}
	return ct, true
}

func locationFromPos(uri string, lines []string, line, col, runeLen int) LSPLocation {
	if runeLen < 1 {
		runeLen = 1
	}
	u16Len := runeLen
	if l := line - 1; l >= 0 && l < len(lines) {
		runes := []rune(lines[l])
		start := col - 1
		if start >= 0 && start < len(runes) {
			end := min(len(runes), start+runeLen)
			u16Len = utf16Len(string(runes[start:end]))
		}
	}
	return LSPLocation{
		URI:   uri,
		Range: symbolRange(lines, line, col, u16Len),
	}
}

type lspScopeInfo struct {
	enclosingFn  *FuncDecl
	inTestBlock  bool
	params       map[string]posInfo
	vars         map[string]posInfo
	varTypes     map[string]string
	consts       map[string]bool
	itHasIndex   bool
	itMapKey     string
	itMapVal     string
	itGridElem   string
	defs         map[string]*DefDecl
	unions       map[string]*UnionDecl
	funcs        map[string]*FuncDecl
	imports      map[string]*ImportDecl
	moduleScopes map[string]*lspScopeInfo
}

func (sc *lspScopeInfo) moduleScope(alias string, imp *ImportDecl) *lspScopeInfo {
	if sc == nil || imp == nil || imp.ModuleProg == nil {
		return nil
	}
	if sc.moduleScopes == nil {
		sc.moduleScopes = make(map[string]*lspScopeInfo)
	}
	if cached, ok := sc.moduleScopes[alias]; ok {
		return cached
	}
	modSc := collectLSPScope(imp.ModuleProg, len(splitLinesNormalized(imp.ModuleSource))+1)
	sc.moduleScopes[alias] = modSc
	return modSc
}

func (sc *lspScopeInfo) bindItFromExpr(target Expr, forceIndexed bool) {
	if target == nil {
		return
	}
	if call, isCall := target.(*CallExpr); isCall && call.Module == "" && call.Callee == "range" {
		sc.varTypes["it"] = "number"
		sc.itHasIndex = true
		return
	}
	srcT := lspInferExprType(target, sc)
	if kT, vT, isMap := unpackMapType(srcT); isMap {
		sc.itMapKey = kT
		sc.itMapVal = vT
		sc.itGridElem = ""
		sc.itHasIndex = false
		delete(sc.varTypes, "it")
		return
	}
	sc.itMapKey = ""
	sc.itMapVal = ""
	sc.itGridElem = ""
	kind, elem, ok := unpackContainerType(srcT)
	if !ok {
		if forceIndexed {
			sc.itHasIndex = true
		}
		return
	}
	if kind == "grid" {
		if elem == "" {
			elem = "any"
		}
		sc.itGridElem = elem
		sc.itHasIndex = false
		delete(sc.varTypes, "it")
		return
	}
	if elem != "" && elem != "any" {
		sc.varTypes["it"] = elem
	}
	if forceIndexed {
		sc.itHasIndex = true
	} else {
		sc.itHasIndex = kind != "set" && kind != "bag"
	}
}

func collectLSPScope(prog *Program, cursorLine int) *lspScopeInfo {
	sc := &lspScopeInfo{
		params:   make(map[string]posInfo),
		vars:     make(map[string]posInfo),
		varTypes: make(map[string]string),
		consts:   make(map[string]bool),
		defs:     make(map[string]*DefDecl),
		unions:   make(map[string]*UnionDecl),
		funcs:    make(map[string]*FuncDecl),
		imports:  make(map[string]*ImportDecl),
	}
	if prog == nil {
		return sc
	}
	for _, imp := range prog.Imports {
		alias := imp.Alias
		if alias == "" {
			alias = imp.Name
		}
		sc.imports[alias] = imp
	}
	for _, d := range prog.Defs {
		if !d.Imported {
			sc.defs[d.Name] = d
		}
	}
	for _, u := range prog.Unions {
		if !u.Imported {
			sc.unions[u.Name] = u
		}
	}
	for _, fn := range prog.Functions {
		sc.funcs[fn.Name] = fn
	}

	// Collect top-level constants (order-independent) and variables (outside hermetic `test` blocks).
	for _, st := range prog.Body {
		if cs, ok := st.(*ConstDeclStmt); ok {
			sc.vars[cs.Name] = posInfo{Line: cs.Line, Col: cs.Col}
			sc.consts[cs.Name] = true
			sc.varTypes[cs.Name] = lspInferExprType(cs.Value, sc)
		}
	}
	inTestBlock := false
	for _, chk := range prog.Checks {
		if checkBlockContainsLine(chk, cursorLine) {
			inTestBlock = true
			sc.inTestBlock = true
			break
		}
	}
	// Find enclosing function (highest fn.Line <= cursorLine whose body spans cursorLine).
	var bestFn *FuncDecl
	for _, fn := range prog.Functions {
		if fn.Line <= cursorLine && (bestFn == nil || fn.Line > bestFn.Line) {
			if cursorLine <= funcEndLine(fn) {
				bestFn = fn
			}
		}
	}
	if !inTestBlock && bestFn == nil {
		collectVarsFromStmts(prog.Body, sc, cursorLine, false)
	}
	if bestFn != nil {
		sc.enclosingFn = bestFn
		for _, p := range bestFn.Params {
			sc.params[p] = posInfo{Line: bestFn.Line, Col: bestFn.Col}
		}
		collectVarsFromStmts(bestFn.Body, sc, cursorLine, true)
	}
	for _, chk := range prog.Checks {
		if checkBlockContainsLine(chk, cursorLine) {
			collectGivenVarsIntoScope(chk.Givens, sc, cursorLine)
			collectVarsFromStmts(chk.Body, sc, cursorLine, true)
		}
	}
	collectItBindingsInStmts(prog.Body, cursorLine, sc.bindItFromExpr)
	if bestFn != nil {
		collectItBindingsInStmts(bestFn.Body, cursorLine, sc.bindItFromExpr)
	}
	for _, chk := range prog.Checks {
		if checkBlockContainsLine(chk, cursorLine) {
			collectItBindingsInStmts(chk.Body, cursorLine, sc.bindItFromExpr)
		}
	}
	return sc
}

func checkBlockContainsLine(chk *CheckBlock, cursorLine int) bool {
	base := chk.Line
	for _, g := range chk.Givens {
		if g.Line > base {
			base = g.Line
		}
	}
	return chk.Line <= cursorLine && cursorLine <= stmtsMaxLine(chk.Body, base)+1
}

func collectGivenVarsIntoScope(givens []GivenBinding, sc *lspScopeInfo, cursorLine int) {
	for _, g := range givens {
		if g.Line <= cursorLine {
			sc.vars[g.Name] = posInfo{Line: g.Line, Col: g.Col}
			sc.varTypes[g.Name] = lspGivenDomainType(g.Domain)
		}
	}
}

func collectItBindingsInStmts(stmts []Stmt, cursorLine int, setItFromContainer func(Expr, bool)) {
	walkStmtsAndExprs(stmts, func(s Stmt) {
		switch st := s.(type) {
		case *LoopStmt:
			if st.Line <= cursorLine && cursorLine <= stmtsMaxLine(st.Body, st.Line)+1 {
				if st.Iterable != nil {
					setItFromContainer(st.Iterable, false)
				} else {
					setItFromContainer(nil, true)
				}
			}
		}
	}, func(e Expr) {
		switch ex := e.(type) {
		case *SwarmLoopExpr:
			if ex.Line == cursorLine {
				setItFromContainer(ex.Iterable, false)
			}
		case *WhereExpr:
			maxLine := ex.Line
			for _, c := range ex.Conditions {
				cl, _ := c.Pos()
				if cl > maxLine {
					maxLine = cl
				}
			}
			if ex.Line <= cursorLine && cursorLine <= maxLine {
				setItFromContainer(ex.Target, false)
			}
		case *UpdateExpr:
			if ex.Line == cursorLine && ex.Index == nil {
				setItFromContainer(ex.Target, false)
			}
		case *SortByExpr:
			if ex.Line == cursorLine {
				setItFromContainer(ex.Target, false)
			}
		case *ProjectExpr:
			if ex.Line == cursorLine {
				setItFromContainer(ex.Source, false)
			}
		case *QuantifierExpr:
			if ex.Line == cursorLine {
				setItFromContainer(ex.Source, false)
			}
		}
	})
}

func funcEndLine(fn *FuncDecl) int {
	maxLine := stmtsMaxLine(fn.Body, fn.Line)
	if len(fn.Body) > 0 && maxLine == fn.Line {
		return fn.Line
	}
	return maxLine + 1
}

func stmtsMaxLine(stmts []Stmt, base int) int {
	m := base
	for _, st := range stmts {
		l, _ := st.Pos()
		if l > m {
			m = l
		}
		switch s := st.(type) {
		case *LoopStmt:
			if sub := stmtsMaxLine(s.Body, m); sub > m {
				m = sub
			}
		case *CheckGuardStmt:
			if sub := stmtsMaxLine(s.Body, m); sub > m {
				m = sub
			}
			if sub := stmtsMaxLine(s.ElseBody, m); sub > m {
				m = sub
			}
		}
	}
	return m
}

func collectVarsFromStmts(stmts []Stmt, sc *lspScopeInfo, cursorLine int, allowShadow bool) {
	for _, st := range stmts {
		switch s := st.(type) {
		case *ConstDeclStmt:
			if allowShadow || s.Line <= cursorLine {
				sc.vars[s.Name] = posInfo{Line: s.Line, Col: s.Col}
				sc.consts[s.Name] = true
				sc.varTypes[s.Name] = lspInferExprType(s.Value, sc)
			}
		case *AssignStmt:
			if _, exists := sc.vars[s.Name]; !exists || allowShadow {
				if s.Line <= cursorLine {
					if !exists {
						sc.vars[s.Name] = posInfo{Line: s.Line, Col: s.Col}
					}
					if t := lspInferExprType(s.Value, sc); t != "" {
						sc.varTypes[s.Name] = t
					}
				}
			}
		case *LoopStmt:
			collectVarsFromStmts(s.Body, sc, cursorLine, allowShadow)
		case *CheckGuardStmt:
			collectVarsFromStmts(s.Body, sc, cursorLine, allowShadow)
			collectVarsFromStmts(s.ElseBody, sc, cursorLine, allowShadow)
		case *StepBlock:
			collectVarsFromStmts(s.Body, sc, cursorLine, allowShadow)
		}
	}
}

func qualifyModuleTypeName(modAlias string, imp *ImportDecl, typeName string) string {
	if modAlias == "" || typeName == "" || strings.Contains(typeName, ".") || typeName == "number" || typeName == "text" || typeName == "any" || typeName == "map" || typeName == "json" {
		return typeName
	}
	if kind, elem, ok := unpackContainerType(typeName); ok {
		if elem == "" {
			return kind
		}
		return kind + "<" + qualifyModuleTypeName(modAlias, imp, elem) + ">"
	}
	if imp != nil && imp.ModuleProg != nil {
		for _, d := range imp.ModuleProg.Defs {
			if d.Name == typeName {
				return modAlias + "." + typeName
			}
		}
		for _, u := range imp.ModuleProg.Unions {
			if u.Name == typeName {
				return modAlias + "." + typeName
			}
		}
	}
	return typeName
}

func lookupDefDeclInScope(sc *lspScopeInfo, typeName string) (*DefDecl, string, *ImportDecl) {
	if sc == nil || typeName == "" {
		return nil, "", nil
	}
	if dot := strings.IndexByte(typeName, '.'); dot > 0 {
		modAlias := typeName[:dot]
		defName := typeName[dot+1:]
		if imp, ok := sc.imports[modAlias]; ok && imp.ModuleProg != nil {
			for _, d := range imp.ModuleProg.Defs {
				if d.Name == defName {
					return d, modAlias, imp
				}
			}
		}
		return nil, "", nil
	}
	if d := sc.defs[typeName]; d != nil {
		return d, "", nil
	}
	return nil, "", nil
}

func lookupUnionDeclInScope(sc *lspScopeInfo, typeName string) (*UnionDecl, string) {
	if sc == nil || typeName == "" {
		return nil, ""
	}
	if dot := strings.IndexByte(typeName, '.'); dot > 0 {
		modAlias := typeName[:dot]
		unionName := typeName[dot+1:]
		if imp, ok := sc.imports[modAlias]; ok && imp.ModuleProg != nil {
			for _, u := range imp.ModuleProg.Unions {
				if u.Name == unionName {
					return u, modAlias
				}
			}
		}
		return nil, ""
	}
	if u := sc.unions[typeName]; u != nil {
		return u, ""
	}
	return nil, ""
}
