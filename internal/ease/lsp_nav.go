package ease

import (
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

type lspBuiltinDoc struct {
	sig  string
	desc string
}

var builtinDocs = buildBuiltinDocs()

var stdModuleDocs = map[string]string{
	"network": "Standard `network` module: HTTP client (`network:request`, `network:fetch`, `network:send`) and `inbox`-driven HTTP/TCP servers (`network:serve_http`, `network:reply_text`, `network:reply_json`, `network:serve_tcp`, `network:tcp_send`).",
	"screen":  "Standard `screen` module: 2D window & event loop (`screen.Screen`, `screen.Scene`, `screen:open`, `screen:present`).",
	"random":  "Standard `random` module: goroutine-safe randomness (`random:roll`, `random:pick`, `random:shuffle`).",
	"synth":   "Standard `synth` module: retro chiptune waveform synthesizer (`synth.melody`, `synth.wave_kind`, `synth:play`).",
	"system":  "Standard `system` module: CLI arguments (`system.arguments`), environment (`system.environment`), subprocesses (`system:run`, `system.command`), file removal (`system:remove`), and termination (`system:exit`).",
	"testing": "Standard `testing` module: deterministic test doubles inside `test` blocks (`testing:now`, `testing:clock`, `testing:advance`, `testing:memfs`).",
	"text":    "Standard `text` module: deterministic byte-level encoding detection (`text.encoding_kind`, `text:detect`), strict decoding (`text:decode`), explicit recovery (`text:recover`), and linear extraction (`text:extract`).",
}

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
	for _, k := range []string{"sequence", "set", "bag", "grid", "inbox", "list"} {
		prefix := k + "<"
		if strings.HasPrefix(t, prefix) && strings.HasSuffix(t, ">") {
			if k == "list" {
				k = "sequence"
			}
			return k, t[len(prefix) : len(t)-1], true
		}
		if t == k {
			if k == "list" {
				k = "sequence"
			}
			return k, "", true
		}
	}
	return "", "", false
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
	case "size", "count", "sum", "avg", "abs", "floor", "round", "min", "max":
		return "number"
	case "range":
		return "sequence<number>"
	case "insert":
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
func HoverForURI(uri, source string, pos LSPPosition) *LSPHover {
	s := NewLSPServer(nil, nil)
	s.setDoc(uri, source)
	return s.hoverForURI(uri, pos)
}

func (s *LSPServer) hoverForURI(uri string, pos LSPPosition) *LSPHover {
	prog, src, lines, ok := s.resolveProgramWithFallback(uri)
	if !ok || prog == nil {
		return nil
	}
	tok, found := lspTokenAt(src, lines, pos)
	if !found || tok.isString {
		return nil
	}
	sc := collectLSPScope(prog, tok.line)
	tokRange := symbolRange(lines, tok.line, tok.col, utf16Len(tok.word))

	makeHover := func(md string) *LSPHover {
		return &LSPHover{
			Contents: LSPMarkupContent{Kind: "markdown", Value: md},
			Range:    &tokRange,
		}
	}

	// 1. Qualified `mod:fn` or `mod.Rec`.
	if tok.qualLeft != "" {
		if imp, isImp := sc.imports[tok.qualLeft]; isImp {
			if imp.ModuleProg != nil {
				if md := hoverFromProgram(imp.ModuleProg, tok.word, tok.qualLeft); md != "" {
					return makeHover(md)
				}
			}
		}
	}

	// 2. Stdlib module alias.
	if imp, isImp := sc.imports[tok.word]; isImp {
		if !imp.IsFileImport {
			if doc, ok := stdModuleDocs[imp.Name]; ok {
				return makeHover(fmt.Sprintf("**module `%s`**\n\n%s", imp.Name, doc))
			}
		} else {
			return makeHover(fmt.Sprintf("**module `%s`** (`%s`)", tok.word, imp.Path))
		}
	}

	// 3. Built-in verb.
	if doc, isBuiltin := builtinDocs[tok.word]; isBuiltin {
		return makeHover(fmt.Sprintf("```ease\n%s\n```\n%s", doc.sig, doc.desc))
	}

	// 4. Local/imported declaration (`to`, `def`, `union`).
	if md := hoverFromProgram(prog, tok.word, ""); md != "" {
		return makeHover(md)
	}

	// 5. Function parameter or variable.
	if _, isParam := sc.params[tok.word]; isParam {
		return makeHover(fmt.Sprintf("**parameter `%s`**", tok.word))
	}
	if _, isVar := sc.vars[tok.word]; isVar {
		t := sc.varTypes[tok.word]
		if t != "" {
			return makeHover(fmt.Sprintf("**variable `%s`**: `%s`", tok.word, t))
		}
		return makeHover(fmt.Sprintf("**variable `%s`**", tok.word))
	}
	if tok.word == "it" {
		if t := sc.varTypes["it"]; t != "" {
			return makeHover(fmt.Sprintf("**loop item `it`**: `%s`", t))
		}
	}

	return nil
}

func hoverFromProgram(prog *Program, name, modPrefix string) string {
	qual := name
	if modPrefix != "" {
		qual = modPrefix + ":" + name
	}
	for _, fn := range prog.Functions {
		if fn.Name == name {
			sig := "to " + qual
			if len(fn.Params) > 0 {
				sig += " " + strings.Join(fn.Params, " ")
			}
			if fn.ReturnType != "" {
				sig += " returns " + formatReturnTypeDisplay(fn.ReturnType, fn.ReturnElemType, fn.ReturnKeyType)
			}
			kind := "void procedure"
			if fn.ReturnType != "" || stmtsHaveReturn(fn.Body) {
				kind = "returns value (`->`)"
			}
			return fmt.Sprintf("```ease\n%s\n```\nFunction (%s)", sig, kind)
		}
	}
	for _, d := range prog.Defs {
		if d.Imported || d.Name != name {
			continue
		}
		var b strings.Builder
		b.WriteString("```ease\ndef ")
		if modPrefix != "" {
			b.WriteString(modPrefix)
			b.WriteByte('.')
			b.WriteString(d.Name)
		} else {
			b.WriteString(d.Name)
		}
		b.WriteString("\n")
		for _, f := range d.Fields {
			reqTag := ""
			if f.Required {
				reqTag = "  # required"
			}
			b.WriteString("    ")
			b.WriteString(f.Name)
			if len(f.Allowed) > 0 {
				opts := make([]string, len(f.Allowed))
				for i, opt := range f.Allowed {
					opts[i] = formatExprStub(opt)
				}
				b.WriteString(" = ")
				b.WriteString(strings.Join(opts, " | "))
			} else if f.Default != nil {
				b.WriteString(" = ")
				b.WriteString(formatExprStub(f.Default))
			}
			b.WriteString(reqTag)
			b.WriteByte('\n')
		}
		b.WriteString("end\n```")
		return b.String()
	}
	for _, u := range prog.Unions {
		if u.Imported || u.Name != name {
			continue
		}
		if len(u.Variants) > 0 && len(u.Variants) <= 6 {
			parts := make([]string, len(u.Variants))
			for i, vr := range u.Variants {
				parts[i] = formatExprStub(vr)
			}
			return fmt.Sprintf("```ease\ndef %s = %s\n```", u.Name, strings.Join(parts, " | "))
		}
		return fmt.Sprintf("```ease\ndef %s = ... (%d variants)\n```", u.Name, len(u.Variants))
	}
	for _, st := range prog.Body {
		if cs, ok := st.(*ConstDeclStmt); ok && cs.Name == name {
			return fmt.Sprintf("**constant `%s`**", cs.Name)
		}
	}
	return ""
}

// ReferencesForURI finds all references in a single source string (exported for tests).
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
