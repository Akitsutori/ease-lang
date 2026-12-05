package ease

import (
	"fmt"
	"sort"
	"strings"
)

type typeDefInfo struct {
	line     int
	imported bool
	isRecord bool
}

type modTypeInfo struct {
	alias    string
	origName string
	source   string
	prog     *Program
	defs     map[string]*DefDecl
	unions   map[string]*UnionDecl
	funcs    map[string]*FuncDecl
	consts   map[string]Expr
	modules  map[string]modTypeInfo
}

type fieldSchema struct {
	anyText      bool
	anyNumber    bool
	strLits      map[string]bool
	numLits      map[float64]bool
	numRanges    [][]resolvedBound
	textPatterns []*resolvedTextPattern
	records      map[string]bool
	isList       bool
	listElem     string
	isDynamic    bool
}

type varTypeState struct {
	unionName            string
	exactRecord          string
	exactNonRecord       bool
	exactBaseType        string
	containerKind        string // "", "sequence", "set", "bag", "map", "grid"
	listElemType         string // for map: value type
	mapKeyType           string // for map: key type
	listElemVariants     []resolvedUnionVariant
	inboxElemType        string
	isMapEntry           bool
	mapEntryKeyType      string
	mapEntryValType      string
	isGridCell           bool
	gridCellElemType     string
	isNumericOrVector    bool
	isParam              bool
	fromParam            bool
	excludedRecords      map[string]bool
	inlineUnionLabel     string
	inlineUnionVariants  []resolvedUnionVariant
	hasRemainingTracking bool
	remainingVariants    []resolvedUnionVariant
	knownVariants        []resolvedUnionVariant
}

func (s varTypeState) effectiveContainerKind() string {
	if s.listElemType == "" {
		return ""
	}
	if s.containerKind != "" {
		return s.containerKind
	}
	return "sequence"
}

func (s varTypeState) isSetOrBag() bool {
	k := s.effectiveContainerKind()
	return k == "set" || k == "bag"
}

func (s varTypeState) isMap() bool {
	return s.containerKind == "map" && s.mapKeyType != "" && s.listElemType != ""
}

func (s varTypeState) isGrid() bool {
	return s.containerKind == "grid" && s.listElemType != ""
}

func (s varTypeState) isUnorderedContainer() bool {
	k := s.effectiveContainerKind()
	return k == "set" || k == "bag" || k == "map"
}

func (s varTypeState) clone() varTypeState {
	out := s
	if len(s.excludedRecords) > 0 {
		out.excludedRecords = make(map[string]bool, len(s.excludedRecords))
		for k, v := range s.excludedRecords {
			out.excludedRecords[k] = v
		}
	}
	if len(s.remainingVariants) > 0 {
		out.remainingVariants = append([]resolvedUnionVariant(nil), s.remainingVariants...)
	}
	if len(s.knownVariants) > 0 {
		out.knownVariants = append([]resolvedUnionVariant(nil), s.knownVariants...)
	}
	if len(s.listElemVariants) > 0 {
		out.listElemVariants = append([]resolvedUnionVariant(nil), s.listElemVariants...)
	}
	return out
}

type typeScope struct {
	parent       *typeScope
	vars         map[string]varTypeState
	isWorkerRoot bool
	isTestRoot   bool
}

func newTypeScope(parent *typeScope) *typeScope {
	return &typeScope{
		parent: parent,
		vars:   make(map[string]varTypeState),
	}
}

// validateProgramTypes verifies type targets in `as`, union rules (4 building blocks
// and 3 guardrails), union type narrowing on field accesses, and check exhaustiveness.
func validateProgramTypes(prog *Program, source string) error {
	return validateProgramTypesWithMode(prog, source, false)
}

func validateProgramTypesWithMode(prog *Program, source string, allowInternalBuiltins bool) error {
	return validateProgramTypesWithOptions(prog, source, allowInternalBuiltins, false)
}

func validateProgramTypesWithOptions(prog *Program, source string, allowInternalBuiltins bool, allowTrailingValueExpr bool) error {
	known := make(map[string]typeDefInfo, len(prog.Defs)+len(prog.Unions))
	defs := make(map[string]*DefDecl, len(prog.Defs))
	unions := make(map[string]*UnionDecl, len(prog.Unions))

	for _, d := range prog.Defs {
		known[d.Name] = typeDefInfo{
			line:     d.Line,
			imported: d.Imported,
			isRecord: true,
		}
		defs[d.Name] = d
	}
	for _, u := range prog.Unions {
		known[u.Name] = typeDefInfo{
			line:     u.Line,
			imported: u.Imported,
			isRecord: false,
		}
		unions[u.Name] = u
	}

	consts := make(map[string]int)
	constExprs := make(map[string]Expr)
	for _, stmt := range prog.Body {
		if ls, ok := stmt.(*ConstDeclStmt); ok {
			consts[ls.Name] = ls.Line
			constExprs[ls.Name] = ls.Value
		}
	}

	funcNames := make(map[string]int, len(prog.Functions))
	funcDecls := make(map[string]*FuncDecl, len(prog.Functions))
	for _, fn := range prog.Functions {
		if _, isBuiltin := builtinArities[fn.Name]; isBuiltin {
			return newError(
				"TypeError",
				fn.Line,
				fn.Col,
				source,
				fmt.Sprintf("Cannot define function %q: it conflicts with a built-in function", fn.Name),
				"Choose a different function name.",
			)
		}
		if _, isType := known[fn.Name]; isType {
			return newError(
				"TypeError",
				fn.Line,
				fn.Col,
				source,
				fmt.Sprintf("Cannot define function %q: it conflicts with a 'def' type", fn.Name),
				"Choose a different function name.",
			)
		}
		if prevLine, dup := funcNames[fn.Name]; dup {
			return newError(
				"TypeError",
				fn.Line,
				fn.Col,
				source,
				fmt.Sprintf("Duplicate function %q (already defined at line %d)", fn.Name, prevLine),
				"Each function name must be unique across the program and imported modules.",
			)
		}
		funcNames[fn.Name] = fn.Line
		funcDecls[fn.Name] = fn
	}

	modules := make(map[string]modTypeInfo)
	for _, imp := range prog.Imports {
		if imp.ModuleProg == nil {
			continue
		}
		alias := imp.Alias
		if alias == "" {
			alias = imp.Name
		}
		if _, isBuiltin := builtinArities[alias]; isBuiltin {
			return newError(
				"TypeError",
				imp.Line,
				imp.Col,
				source,
				fmt.Sprintf("Cannot import module as %q: it conflicts with a built-in function", alias),
				"Choose a different module alias after 'as'.",
			)
		}
		if _, isType := known[alias]; isType {
			return newError(
				"TypeError",
				imp.Line,
				imp.Col,
				source,
				fmt.Sprintf("Cannot import module as %q: it conflicts with a 'def' type", alias),
				"Choose a different module alias after 'as'.",
			)
		}
		if _, isFunc := funcNames[alias]; isFunc {
			return newError(
				"TypeError",
				imp.Line,
				imp.Col,
				source,
				fmt.Sprintf("Cannot import module as %q: it conflicts with a 'to' function", alias),
				"Choose a different module alias after 'as'.",
			)
		}
		if _, dup := modules[alias]; dup {
			return newError(
				"TypeError",
				imp.Line,
				imp.Col,
				source,
				fmt.Sprintf("Duplicate module alias %q", alias),
				"Each imported module must have a unique alias.",
			)
		}
		if err := validateProgramTypesWithMode(imp.ModuleProg, imp.ModuleSource, !imp.IsFileImport); err != nil {
			return err
		}
		origName := ""
		if !imp.IsFileImport {
			origName = imp.Name
		}
		mi := modTypeInfo{
			alias:    alias,
			origName: origName,
			source:   imp.ModuleSource,
			prog:     imp.ModuleProg,
			defs:     make(map[string]*DefDecl, len(imp.ModuleProg.Defs)),
			unions:   make(map[string]*UnionDecl, len(imp.ModuleProg.Unions)),
			funcs:    make(map[string]*FuncDecl, len(imp.ModuleProg.Functions)),
			consts:   make(map[string]Expr),
			modules:  collectSubModules(imp.ModuleProg),
		}
		for _, d := range imp.ModuleProg.Defs {
			mi.defs[d.Name] = d
			qual := alias + "." + d.Name
			known[qual] = typeDefInfo{line: imp.Line, imported: true, isRecord: true}
			defs[qual] = d
		}
		for _, u := range imp.ModuleProg.Unions {
			mi.unions[u.Name] = u
			qual := alias + "." + u.Name
			known[qual] = typeDefInfo{line: imp.Line, imported: true, isRecord: false}
			unions[qual] = u
		}
		for _, fn := range imp.ModuleProg.Functions {
			mi.funcs[fn.Name] = fn
		}
		for _, s := range imp.ModuleProg.Body {
			if cs, ok := s.(*ConstDeclStmt); ok {
				mi.consts[cs.Name] = cs.Value
			}
		}
		modules[alias] = mi
	}

	rootScope := newTypeScope(nil)
	v := &typeValidator{
		source:                 source,
		known:                  known,
		defs:                   defs,
		unions:                 unions,
		consts:                 consts,
		constExprs:             constExprs,
		funcNames:              funcNames,
		funcDecls:              funcDecls,
		modules:                modules,
		resolvedUnions:         make(map[string][]resolvedUnionVariant, len(unions)),
		globalScope:            rootScope,
		scope:                  rootScope,
		allowInternalBuiltins:  allowInternalBuiltins,
		allowTrailingValueExpr: allowTrailingValueExpr,
		spawnFuncCache:         make(map[string]bool),
		activeCallSpecs:        make(map[string]bool),
		verifiedCallSpecs:      make(map[string]bool),
		activeReturnInfer:      make(map[string]bool),
	}

	if err := v.resolveAndValidateUnions(prog); err != nil {
		return err
	}

	if err := v.checkRecordCycles(prog); err != nil {
		return err
	}

	for _, d := range prog.Defs {
		if d.Imported {
			continue
		}
		if err := v.validateDefFields(d); err != nil {
			return err
		}
	}
	v.computeRequiredRecordFields(prog)

	sortedConsts, err := toposortConsts(prog.Body, source)
	if err != nil {
		return err
	}
	for _, cs := range sortedConsts {
		if err := v.checkNameNotCallable(cs.Name, cs.Line, cs.Col, "constant"); err != nil {
			return err
		}
		if _, isType := v.known[cs.Name]; isType {
			return newError(
				"TypeError",
				cs.Line,
				cs.Col,
				source,
				fmt.Sprintf("Cannot define constant %q: it conflicts with a 'def' type", cs.Name),
				"Choose a different constant name.",
			)
		}
		if err := v.checkExpr(cs.Value); err != nil {
			return err
		}
		if err := v.checkNotCondition(cs.Value); err != nil {
			return err
		}
		if err := v.checkNotVoidValue(cs.Value); err != nil {
			return err
		}
		if err := v.checkPureConstExpr(cs.Value); err != nil {
			return err
		}
		valSt := v.inferExprTypeState(cs.Value)
		valSt.isParam = false
		v.globalScope.vars[cs.Name] = valSt
	}

	v.isTopLevelBody = true
	if err := v.checkStmts(prog.Body, false); err != nil {
		return err
	}
	v.isTopLevelBody = false

	for _, fn := range prog.Functions {
		for _, p := range fn.Params {
			if err := v.checkNameNotCallable(p, fn.Line, fn.Col, "parameter"); err != nil {
				return err
			}
		}
		if fn.ReturnType != "" {
			if fn.ReturnElemType != "" {
				cKind := "sequence"
				if strings.HasPrefix(fn.ReturnType, "set<") {
					cKind = "set"
				} else if strings.HasPrefix(fn.ReturnType, "bag<") {
					cKind = "bag"
				}
				if err := v.validateTypeTarget(fn.ReturnElemType, fn.ReturnTypeLine, fn.ReturnTypeCol, "returns "+cKind+" of", false); err != nil {
					return err
				}
			} else {
				if err := v.validateTypeTarget(fn.ReturnType, fn.ReturnTypeLine, fn.ReturnTypeCol, "returns", false); err != nil {
					return err
				}
			}
		}
		if !stmtsHaveReturn(fn.Body) && len(fn.Body) == 0 {
			if fn.ReturnType != "" {
				return newError(
					"TypeError",
					fn.Line,
					fn.Col,
					v.source,
					fmt.Sprintf("Function '%s' declares return type '%s' but does not return a value", fn.Name, formatReturnTypeDisplay(fn.ReturnType, fn.ReturnElemType, fn.ReturnKeyType)),
					fmt.Sprintf("Return a value with '-> <expr>' or remove 'returns %s' from the function header.", formatReturnTypeDisplay(fn.ReturnType, fn.ReturnElemType, fn.ReturnKeyType)),
				)
			}
			return newError(
				"TypeError",
				fn.Line,
				fn.Col,
				v.source,
				fmt.Sprintf("Procedure '%s' has an empty body and no '->' return", fn.Name),
				fmt.Sprintf("Add statements with side effects (e.g. 'say', 'put', 'close') or return a value with '-> <expr>' in 'to %s'.", fn.Name),
			)
		}
		fnScope := v.pushScope()
		v.inferFuncUnionParams(fn, fnScope)
		for _, p := range fn.Params {
			st := fnScope.vars[p]
			st.isParam = true
			st.fromParam = !hasConcreteTypeInfo(st)
			fnScope.vars[p] = st
		}
		prevRetFn := v.currentReturnFunc
		v.currentReturnFunc = fn
		v.isFuncBodyTop = true
		err := v.checkStmts(fn.Body, true)
		v.isFuncBodyTop = false
		v.currentReturnFunc = prevRetFn
		if err != nil {
			v.popScope()
			return err
		}
		if err := v.checkUnusedLocals(fn.Body, fn.Params); err != nil {
			v.popScope()
			return err
		}
		if err := v.checkFuncReturnConsistency(fn, fnScope); err != nil {
			v.popScope()
			return err
		}
		v.popScope()
	}

	for _, chk := range prog.Checks {
		ts := v.pushScope()
		if !v.allowTrailingValueExpr {
			ts.isTestRoot = true
		}
		v.inTestBlock = true
		err := v.checkStmts(chk.Body, false)
		v.inTestBlock = false
		v.popScope()
		if err != nil {
			return err
		}
	}

	return nil
}

var internalStdlibBuiltins = map[string]string{
	"http_call":      "network:fetch / network:send",
	"net_serve_http": "network:serve_http",
	"net_reply_text": "network:reply_text",
	"net_reply_json": "network:reply_json",
	"net_serve_tcp":  "network:serve_tcp",
	"net_send":       "network:tcp_send",
	"screen_open":    "screen:open",
	"screen_present": "screen:present",
	"screen_clear":   "screen:clear",
	"screen_draw":    "screen:draw",
	"screen_show":    "screen:show",
	"rand_roll":      "random:roll",
	"rand_pick":      "random:pick",
	"rand_shuffle":   "random:shuffle",
	"synth_play":     "synth:play",
	"synth_stop":     "synth:stop",
	"sys_args":       "system.arguments",
	"sys_env":        "system.environment",
	"sys_exit":       "system:exit",
	"sys_remove":     "system:remove",
	"sys_run":        "system:run",
}

func (v *typeValidator) voidBuiltinCallName(e Expr) (string, bool) {
	if cast, ok := e.(*CastExpr); ok {
		if ce, isCall := cast.Target.(*CallExpr); isCall && ce.Module == "" && ce.Callee == "save" {
			return "save", true
		}
		return "", false
	}
	ce, ok := e.(*CallExpr)
	if !ok {
		return "", false
	}
	if ce.Module == "" {
		switch ce.Callee {
		case "close", "put", "save":
			return ce.Callee, true
		case "synth_play":
			return "synth:play", true
		case "synth_stop":
			return "synth:stop", true
		case "screen_open":
			return "screen:open", true
		case "screen_clear":
			return "screen:clear", true
		case "screen_draw":
			return "screen:draw", true
		case "net_reply_text":
			return "network:reply_text", true
		case "net_reply_json":
			return "network:reply_json", true
		case "net_send":
			return "network:tcp_send", true
		case "sys_exit":
			return "system:exit", true
		case "sys_remove":
			return "system:remove", true
		default:
			if fn, ok := v.funcDecls[ce.Callee]; ok && !stmtsHaveReturn(fn.Body) {
				return ce.Callee, true
			}
			return "", false
		}
	}
	if mod, ok := v.modules[ce.Module]; ok {
		switch mod.origName {
		case "synth":
			if ce.Callee == "play" || ce.Callee == "stop" {
				return "synth:" + ce.Callee, true
			}
		case "screen":
			if ce.Callee == "open" || ce.Callee == "clear" || ce.Callee == "draw" {
				return "screen:" + ce.Callee, true
			}
		case "network":
			switch ce.Callee {
			case "reply_text", "reply_json", "tcp_send":
				return "network:" + ce.Callee, true
			}
		case "system":
			if ce.Callee == "exit" {
				return "system:exit", true
			}
		}
		if fn, ok := mod.funcs[ce.Callee]; ok && !stmtsHaveReturn(fn.Body) {
			return ce.Module + ":" + ce.Callee, true
		}
	}
	return "", false
}

func (v *typeValidator) checkNotVoidValue(e Expr) error {
	if v.inErrorTestExpr || e == nil {
		return nil
	}
	name, isVoid := v.voidBuiltinCallName(e)
	if !isVoid {
		return nil
	}
	line, col := e.Pos()
	hint := fmt.Sprintf("Call '%s ...' as a statement instead of using it as a value.", name)
	if name == "synth:play" {
		hint = "Call 'synth:play <melody>' as a statement (or with 'spawn synth:play <melody>')."
	} else if ce, ok := e.(*CallExpr); ok {
		if ce.Module == "" {
			if _, isUser := v.funcDecls[ce.Callee]; isUser {
				return newError(
					"TypeError",
					line,
					col,
					v.source,
					fmt.Sprintf("'%s' is a procedure (void) and does not return a value", name),
					fmt.Sprintf("Call '%s ...' as a statement, or add '-> <value>' inside 'to %s' to return a value.", name, name),
				)
			}
		} else if mod, ok := v.modules[ce.Module]; ok && mod.origName == "" {
			return newError(
				"TypeError",
				line,
				col,
				v.source,
				fmt.Sprintf("'%s' is a procedure (void) and does not return a value", name),
				fmt.Sprintf("Call '%s ...' as a statement instead of using it as a value.", name),
			)
		}
	}
	return newError(
		"TypeError",
		line,
		col,
		v.source,
		fmt.Sprintf("'%s' does not return a value", name),
		hint,
	)
}

func (v *typeValidator) isVoidCallStmt(s Stmt) bool {
	es, ok := s.(*ExprStmt)
	if !ok {
		return false
	}
	_, isVoid := v.voidBuiltinCallName(es.Expression)
	return isVoid
}

func (v *typeValidator) checkNameNotCallable(name string, line, col int, kind string) error {
	if name == "stop" {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Cannot name %s %q: reserved for '-> %s' control flow", kind, name, name),
			fmt.Sprintf("Choose a different %s name so '-> %s' remains unambiguous.", kind, name),
		)
	}
	if _, isBuiltin := builtinArities[name]; isBuiltin {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Cannot name %s %q the same as a built-in function", kind, name),
			fmt.Sprintf("Choose a different %s name so calls to '%s' remain unambiguous.", kind, name),
		)
	}
	if _, isFunc := v.funcNames[name]; isFunc {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Cannot name %s %q the same as a 'to' function", kind, name),
			fmt.Sprintf("Choose a different %s name so calls to '%s' remain unambiguous.", kind, name),
		)
	}
	if _, isMod := v.modules[name]; isMod {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Cannot name %s %q the same as an imported module alias", kind, name),
			fmt.Sprintf("Choose a different %s name.", kind),
		)
	}
	if kind != "constant" {
		if _, isConst := v.consts[name]; isConst {
			return newError(
				"TypeError",
				line,
				col,
				v.source,
				fmt.Sprintf("Cannot reassign or shadow immutable 'def' constant %q", name),
				fmt.Sprintf("Use a different %s name; 'def %s = ...' constants are immutable.", kind, name),
			)
		}
	}
	return nil
}

func (v *typeValidator) pushScope() *typeScope {
	v.scope = newTypeScope(v.scope)
	return v.scope
}

func (v *typeValidator) popScope() {
	if v.scope != nil && v.scope.parent != nil {
		v.scope = v.scope.parent
	}
}

func (v *typeValidator) lookupVar(name string) (varTypeState, bool) {
	crossedTestRoot := false
	for cur := v.scope; cur != nil; cur = cur.parent {
		if cur == v.globalScope && crossedTestRoot && !v.allowTrailingValueExpr && v.consts[name] == 0 {
			return varTypeState{}, false
		}
		if st, ok := cur.vars[name]; ok {
			return st, true
		}
		if cur.isTestRoot {
			crossedTestRoot = true
		}
	}
	return varTypeState{}, false
}

func (v *typeValidator) finiteVariantsOf(st varTypeState) []resolvedUnionVariant {
	if len(st.knownVariants) > 0 {
		return st.knownVariants
	}
	if st.unionName != "" {
		if vars, ok := v.resolveUnionVariantsByName(st.unionName); ok && len(vars) > 0 {
			return vars
		}
	}
	if len(st.inlineUnionVariants) > 0 {
		return st.inlineUnionVariants
	}
	if st.exactRecord != "" {
		return []resolvedUnionVariant{{kind: variantRecord, recordName: st.exactRecord}}
	}
	return nil
}

func mergeVariantSlices(a, b []resolvedUnionVariant) []resolvedUnionVariant {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]resolvedUnionVariant, 0, len(a)+len(b))
	for _, vr := range a {
		k := vr.key()
		if !seen[k] {
			seen[k] = true
			out = append(out, vr)
		}
	}
	for _, vr := range b {
		k := vr.key()
		if !seen[k] {
			seen[k] = true
			out = append(out, vr)
		}
	}
	return out
}

func (v *typeValidator) setVarInCurrentOrExisting(name string, st varTypeState) {
	for cur := v.scope; cur != nil; cur = cur.parent {
		if prev, ok := cur.vars[name]; ok {
			if cur != v.scope {
				prevVars := v.finiteVariantsOf(prev)
				stVars := v.finiteVariantsOf(st)
				merged := st.clone()
				if len(prevVars) > 0 && len(stVars) > 0 {
					merged.knownVariants = mergeVariantSlices(prevVars, stVars)
					if prev.unionName != "" && prev.unionName == st.unionName {
						merged.unionName = prev.unionName
					} else {
						merged.unionName = ""
					}
				} else {
					merged.knownVariants = nil
					if prev.unionName != st.unionName {
						merged.unionName = ""
					}
				}
				cur.vars[name] = merged
				return
			}
			cur.vars[name] = st
			return
		}
		if cur.isWorkerRoot || cur.isTestRoot {
			break
		}
	}
	v.scope.vars[name] = st
}

func (v *typeValidator) inferFuncUnionParams(fn *FuncDecl, fnScope *typeScope) {
	if len(fn.Params) == 0 || len(v.resolvedUnions) == 0 {
		return
	}
	paramSet := make(map[string]bool, len(fn.Params))
	for _, p := range fn.Params {
		paramSet[p] = true
	}

	testedByVar := make(map[string][]resolvedUnionVariant)
	var collectFromExpr func(e Expr)
	var collectFromStmts func(stmts []Stmt)

	collectFromExpr = func(e Expr) {
		if e == nil {
			return
		}
		switch ex := e.(type) {
		case *BinaryExpr:
			if ex.Op == "is" || ex.Op == "is not" || ex.Op == "is-not" {
				if id, ok := ex.Left.(*IdentExpr); ok && paramSet[id.Name] {
					if variants, ok := v.exprToPatternVariants(ex.Right); ok {
						testedByVar[id.Name] = append(testedByVar[id.Name], variants...)
					}
				}
			}
			collectFromExpr(ex.Left)
			collectFromExpr(ex.Right)
		case *TypeCheckExpr:
			if id, ok := ex.Target.(*IdentExpr); ok && paramSet[id.Name] {
				if ex.TypeName == "text" || ex.TypeName == "number" {
					testedByVar[id.Name] = append(testedByVar[id.Name], resolvedUnionVariant{
						kind:     variantBaseType,
						baseType: ex.TypeName,
					})
				}
			}
			collectFromExpr(ex.Target)
		case *UnaryExpr:
			collectFromExpr(ex.Right)
		}
	}

	collectFromStmts = func(stmts []Stmt) {
		for _, s := range stmts {
			switch st := s.(type) {
			case *CheckGuardStmt:
				if st.Cond != nil {
					collectFromExpr(st.Cond)
				}
				collectFromStmts(st.Body)
				for _, r := range st.Rules {
					collectFromExpr(r.Cond)
					if r.Action != nil {
						collectFromStmts([]Stmt{r.Action})
					}
				}
				collectFromStmts(st.ElseBody)
			case *ReturnStmt:
				collectFromExpr(st.Value)
			case *LoopStmt:
				collectFromStmts(st.Body)
			case *TakeStmt:
				collectFromStmts(st.Body)
			case *MatchStmt:
				for _, arm := range st.Arms {
					if arm.Action != nil {
						collectFromStmts([]Stmt{arm.Action})
					}
					collectFromStmts(arm.Body)
				}
				collectFromStmts(st.ElseBody)
			}
		}
	}
	collectFromStmts(fn.Body)

	for _, p := range fn.Params {
		tested := testedByVar[p]
		if len(tested) == 0 {
			continue
		}
		distinctKeys := make(map[string]bool, len(tested))
		hasRecord := false
		for _, tv := range tested {
			distinctKeys[tv.key()] = true
			if tv.kind == variantRecord {
				hasRecord = true
			}
		}
		if len(distinctKeys) < 2 && !hasRecord {
			continue
		}
		if uName, ok := v.findMatchingUnionForVariants(tested, hasRecord); ok {
			fnScope.vars[p] = varTypeState{unionName: uName}
		} else if len(distinctKeys) == 1 && hasRecord {
			fnScope.vars[p] = varTypeState{exactRecord: ""}
		}
	}
}

func (v *typeValidator) exprToPatternVariants(e Expr) ([]resolvedUnionVariant, bool) {
	switch ex := e.(type) {
	case *StringExpr:
		return []resolvedUnionVariant{{kind: variantStringLit, strVal: ex.Value}}, true
	case *NumberExpr:
		return []resolvedUnionVariant{{kind: variantNumberLit, numVal: ex.Value, rawNum: ex.Raw}}, true
	case *UnaryExpr:
		if ex.Op == "-" {
			if n, ok := ex.Right.(*NumberExpr); ok {
				return []resolvedUnionVariant{{kind: variantNumberLit, numVal: -n.Value, rawNum: "-" + n.Raw}}, true
			}
		}
	case *IdentExpr:
		if ex.Name == "text" || ex.Name == "number" {
			return []resolvedUnionVariant{{kind: variantBaseType, baseType: ex.Name}}, true
		}
		if v.defs[ex.Name] != nil {
			return []resolvedUnionVariant{{kind: variantRecord, recordName: ex.Name}}, true
		}
		if sub, ok := v.resolvedUnions[ex.Name]; ok {
			return sub, true
		}
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok {
			if _, isMod := v.modules[id.Name]; isMod {
				qual := id.Name + "." + ex.Field
				if v.defs[qual] != nil {
					return []resolvedUnionVariant{{kind: variantRecord, recordName: qual}}, true
				}
				if sub, ok := v.resolvedUnions[qual]; ok {
					return sub, true
				}
			}
		}
	}
	return nil, false
}

func splitMapTypeArgs(inner string) (string, string, bool) {
	depth := 0
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				k := strings.TrimSpace(inner[:i])
				v := strings.TrimSpace(inner[i+1:])
				if k != "" && v != "" {
					return k, v, true
				}
				return "", "", false
			}
		}
	}
	return "", "", false
}

func (v *typeValidator) typeStateFromName(name string) varTypeState {
	if strings.HasPrefix(name, "map<") && strings.HasSuffix(name, ">") {
		if k, val, ok := splitMapTypeArgs(name[4 : len(name)-1]); ok {
			return varTypeState{containerKind: "map", mapKeyType: k, listElemType: val}
		}
	}
	if strings.HasPrefix(name, "sequence<") && strings.HasSuffix(name, ">") {
		return varTypeState{containerKind: "sequence", listElemType: name[9 : len(name)-1]}
	}
	if strings.HasPrefix(name, "set<") && strings.HasSuffix(name, ">") {
		return varTypeState{containerKind: "set", listElemType: name[4 : len(name)-1]}
	}
	if strings.HasPrefix(name, "bag<") && strings.HasSuffix(name, ">") {
		return varTypeState{containerKind: "bag", listElemType: name[4 : len(name)-1]}
	}
	if strings.HasPrefix(name, "grid<") && strings.HasSuffix(name, ">") {
		return varTypeState{containerKind: "grid", listElemType: name[5 : len(name)-1]}
	}
	if strings.HasPrefix(name, "grid_cell<") && strings.HasSuffix(name, ">") {
		return varTypeState{isGridCell: true, gridCellElemType: name[10 : len(name)-1]}
	}
	if strings.HasPrefix(name, "map_entry<") && strings.HasSuffix(name, ">") {
		if k, val, ok := splitMapTypeArgs(name[10 : len(name)-1]); ok {
			return varTypeState{isMapEntry: true, mapEntryKeyType: k, mapEntryValType: val}
		}
	}
	if strings.HasPrefix(name, "list<") && strings.HasSuffix(name, ">") {
		return varTypeState{containerKind: "sequence", listElemType: name[5 : len(name)-1]}
	}
	if v.unions[name] != nil {
		return varTypeState{unionName: name}
	}
	if v.defs[name] != nil {
		return varTypeState{exactRecord: name}
	}
	if name == "text" || name == "number" {
		return varTypeState{exactNonRecord: true, exactBaseType: name}
	}
	return varTypeState{}
}

func (v *typeValidator) staticAddOperandType(st varTypeState) string {
	return v.staticTypeKind(st, true)
}

func (v *typeValidator) staticTypeKind(st varTypeState, genericRecordLabel bool) string {
	if st.exactBaseType != "" {
		return st.exactBaseType
	}
	if st.exactRecord != "" {
		return st.exactRecord
	}
	if st.listElemType != "" {
		return st.effectiveContainerKind()
	}
	if st.inboxElemType != "" {
		return "inbox"
	}
	var variants []resolvedUnionVariant
	if st.inlineUnionLabel != "" && len(st.inlineUnionVariants) > 0 {
		variants = st.inlineUnionVariants
	} else if st.unionName != "" {
		variants = v.resolvedUnions[st.unionName]
	}
	if len(variants) == 0 {
		return ""
	}
	kind := ""
	for _, vr := range variants {
		cur := ""
		switch vr.kind {
		case variantStringLit:
			cur = "text"
		case variantNumberLit:
			cur = "number"
		case variantBaseType:
			cur = vr.baseType
		case variantNumberRange:
			cur = "number"
		case variantTextPattern:
			cur = "text"
		case variantRecord:
			if genericRecordLabel {
				cur = "record"
			} else {
				cur = vr.recordName
			}
		}
		if cur == "" {
			return ""
		}
		if kind == "" {
			kind = cur
		} else if kind != cur {
			return ""
		}
	}
	return kind
}

func hasConcreteTypeInfo(st varTypeState) bool {
	return st.exactBaseType != "" ||
		st.exactRecord != "" ||
		st.unionName != "" ||
		st.listElemType != "" ||
		st.mapKeyType != "" ||
		st.inboxElemType != "" ||
		st.inlineUnionLabel != "" ||
		st.isMapEntry ||
		st.isGridCell
}

func varTypeStateSig(st varTypeState) string {
	gridCell := ""
	if st.isGridCell {
		gridCell = "cell:" + st.gridCellElemType
	}
	knownSig := ""
	if len(st.knownVariants) > 0 {
		parts := make([]string, len(st.knownVariants))
		for i, kv := range st.knownVariants {
			parts[i] = kv.key()
		}
		knownSig = strings.Join(parts, ",")
	}
	return st.exactBaseType + "|" + st.exactRecord + "|" + st.unionName + "|" + st.containerKind + "|" + st.mapKeyType + "|" + st.listElemType + "|" + st.inboxElemType + "|" + st.inlineUnionLabel + "|" + gridCell + "|" + knownSig
}

func isConditionExpr(e Expr) bool {
	switch ex := e.(type) {
	case *BoolExpr:
		return true
	case *QuantifierExpr:
		return true
	case *TypeCheckExpr:
		return true
	case *CallExpr:
		return ex.Callee == "contains"
	case *UnaryExpr:
		return ex.Op == "not"
	case *BinaryExpr:
		switch ex.Op {
		case ">", "<", ">=", "<=", "is", "is not", "is-not", "and", "or":
			return true
		}
	}
	return false
}

func (v *typeValidator) checkNotCondition(e Expr) error {
	if v.inErrorTestExpr || e == nil || !isConditionExpr(e) {
		return nil
	}
	line, col := e.Pos()
	return newError(
		"TypeError",
		line,
		col,
		v.source,
		"Conditions cannot be stored or printed. Use a domain union instead, e.g.: def state = \"free\" | \"occupied\"",
		"Evaluate conditions directly inside 'if', 'where', or 'expect', and return/store explicit union variants instead.",
	)
}

func (v *typeValidator) checkNotStandaloneCondition(e Expr) error {
	if v.inErrorTestExpr || e == nil || !isConditionExpr(e) {
		return nil
	}
	line, col := e.Pos()
	return newError(
		"TypeError",
		line,
		col,
		v.source,
		"Standalone condition has no effect; conditions can only be used in 'if', 'where', or 'expect'",
		"Write 'if <cond> ... end' to branch, 'xs where <cond>' to filter, or 'expect <cond>' inside 'test ... end'.",
	)
}

func (v *typeValidator) staticConcreteType(st varTypeState) string {
	return v.staticTypeKind(st, false)
}

func toposortConsts(stmts []Stmt, source string) ([]*ConstDeclStmt, error) {
	byName := make(map[string]*ConstDeclStmt)
	var order []string
	for _, s := range stmts {
		cs, ok := s.(*ConstDeclStmt)
		if !ok {
			continue
		}
		if prev, dup := byName[cs.Name]; dup {
			return nil, newError(
				"TypeError",
				cs.Line,
				cs.Col,
				source,
				fmt.Sprintf("Duplicate 'def' constant %q (already defined at line %d)", cs.Name, prev.Line),
				"Each 'def' constant must have a unique name.",
			)
		}
		byName[cs.Name] = cs
		order = append(order, cs.Name)
	}
	if len(order) == 0 {
		return nil, nil
	}

	var collectDeps func(e Expr, deps map[string]bool)
	collectDeps = func(e Expr, deps map[string]bool) {
		if e == nil {
			return
		}
		switch ex := e.(type) {
		case *IdentExpr:
			if byName[ex.Name] != nil {
				deps[ex.Name] = true
			}
		case *UnaryExpr:
			collectDeps(ex.Right, deps)
		case *BinaryExpr:
			collectDeps(ex.Left, deps)
			collectDeps(ex.Right, deps)
		case *SequenceExpr:
			for _, el := range ex.Elements {
				collectDeps(el, deps)
			}
		case *MapExpr:
			for _, ent := range ex.Entries {
				collectDeps(ent.Key, deps)
				collectDeps(ent.Value, deps)
			}
		case *GridExpr:
			collectDeps(ex.WidthExpr, deps)
			collectDeps(ex.HeightExpr, deps)
			collectDeps(ex.FillExpr, deps)
			for _, row := range ex.Rows {
				for _, cell := range row {
					collectDeps(cell, deps)
				}
			}
		case *TypedSequenceExpr:
			for _, row := range ex.Rows {
				for _, upd := range row {
					collectDeps(upd.Value, deps)
				}
			}
		case *WithExpr:
			collectDeps(ex.Base, deps)
			for _, u := range ex.Updates {
				collectDeps(u.Value, deps)
			}
		case *UpdateExpr:
			collectDeps(ex.Target, deps)
			collectDeps(ex.Where, deps)
			collectDeps(ex.Index, deps)
			collectDeps(ex.Index2, deps)
			collectDeps(ex.Val, deps)
			for _, u := range ex.Updates {
				collectDeps(u.Value, deps)
			}
		case *CallExpr:
			for _, a := range ex.Args {
				collectDeps(a, deps)
			}
		case *LookupExpr:
			collectDeps(ex.Target, deps)
			collectDeps(ex.Index, deps)
			collectDeps(ex.Index2, deps)
			collectDeps(ex.Fallback, deps)
		case *FieldExpr:
			collectDeps(ex.Target, deps)
		case *InterpStringExpr:
			for _, seg := range ex.Parts {
				if seg.IsExpr && seg.Expr != nil {
					collectDeps(seg.Expr, deps)
				}
			}
		}
	}

	state := make(map[string]int, len(order)) // 0=unvisited, 1=visiting, 2=done
	var sorted []*ConstDeclStmt
	var stack []string

	var visit func(name string) error
	visit = func(name string) error {
		switch state[name] {
		case 2:
			return nil
		case 1:
			cs := byName[name]
			cycle := append(append([]string(nil), stack...), name)
			return newError(
				"TypeError",
				cs.Line,
				cs.Col,
				source,
				fmt.Sprintf("Cyclic 'def' constant dependency: %s", strings.Join(cycle, " -> ")),
				"Remove the circular reference between 'def' constants.",
			)
		}
		state[name] = 1
		stack = append(stack, name)
		cs := byName[name]
		deps := make(map[string]bool)
		collectDeps(cs.Value, deps)
		depNames := make([]string, 0, len(deps))
		for d := range deps {
			depNames = append(depNames, d)
		}
		sort.Strings(depNames)
		for _, d := range depNames {
			if err := visit(d); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		state[name] = 2
		sorted = append(sorted, cs)
		return nil
	}

	for _, name := range order {
		if err := visit(name); err != nil {
			return nil, err
		}
	}
	return sorted, nil
}

func (v *typeValidator) checkPureConstExpr(e Expr) error {
	if e == nil {
		return nil
	}
	switch ex := e.(type) {
	case *NumberExpr, *StringExpr:
		return nil
	case *InterpStringExpr:
		for _, seg := range ex.Parts {
			if seg.IsExpr && seg.Expr != nil {
				if err := v.checkPureConstExpr(seg.Expr); err != nil {
					return err
				}
			}
		}
		return nil
	case *IdentExpr:
		if v.consts[ex.Name] != 0 || v.defs[ex.Name] != nil || v.unions[ex.Name] != nil {
			return nil
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("'def' constant cannot reference mutable variable %q", ex.Name),
			"Use only literals, other 'def' constants, or pure data constructors inside 'def name = ...'.",
		)
	case *UnaryExpr:
		return v.checkPureConstExpr(ex.Right)
	case *BinaryExpr:
		if err := v.checkPureConstExpr(ex.Left); err != nil {
			return err
		}
		return v.checkPureConstExpr(ex.Right)
	case *SequenceExpr:
		for _, el := range ex.Elements {
			if err := v.checkPureConstExpr(el); err != nil {
				return err
			}
		}
		return nil
	case *TypedSequenceExpr:
		for _, row := range ex.Rows {
			for _, upd := range row {
				if err := v.checkPureConstExpr(upd.Value); err != nil {
					return err
				}
			}
		}
		return nil
	case *MapExpr:
		for _, ent := range ex.Entries {
			if err := v.checkPureConstExpr(ent.Key); err != nil {
				return err
			}
			if err := v.checkPureConstExpr(ent.Value); err != nil {
				return err
			}
		}
		return nil
	case *GridExpr:
		if ex.WidthExpr != nil {
			if err := v.checkPureConstExpr(ex.WidthExpr); err != nil {
				return err
			}
		}
		if ex.HeightExpr != nil {
			if err := v.checkPureConstExpr(ex.HeightExpr); err != nil {
				return err
			}
		}
		if ex.FillExpr != nil {
			if err := v.checkPureConstExpr(ex.FillExpr); err != nil {
				return err
			}
		}
		for _, row := range ex.Rows {
			for _, cell := range row {
				if err := v.checkPureConstExpr(cell); err != nil {
					return err
				}
			}
		}
		return nil
	case *WithExpr:
		if err := v.checkPureConstExpr(ex.Base); err != nil {
			return err
		}
		for _, u := range ex.Updates {
			if err := v.checkPureConstExpr(u.Value); err != nil {
				return err
			}
		}
		return nil
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok {
			if mod, isMod := v.modules[id.Name]; isMod {
				if mod.consts[ex.Field] != nil || mod.defs[ex.Field] != nil || mod.unions[ex.Field] != nil {
					return nil
				}
			}
		}
		return v.checkPureConstExpr(ex.Target)
	case *LookupExpr:
		if err := v.checkPureConstExpr(ex.Target); err != nil {
			return err
		}
		if ex.Index != nil {
			if err := v.checkPureConstExpr(ex.Index); err != nil {
				return err
			}
		}
		if ex.Index2 != nil {
			if err := v.checkPureConstExpr(ex.Index2); err != nil {
				return err
			}
		}
		if ex.Fallback != nil {
			if err := v.checkPureConstExpr(ex.Fallback); err != nil {
				return err
			}
		}
		return nil
	case *CallExpr:
		if ex.Module == "" {
			switch ex.Callee {
			case "range", "split", "join", "trim", "upper", "lower", "replace", "floor", "round", "abs", "min", "max", "slice", "size", "count", "append", "concat":
				for _, a := range ex.Args {
					if err := v.checkPureConstExpr(a); err != nil {
						return err
					}
				}
				return nil
			case "sys_args", "sys_env":
				if v.allowInternalBuiltins {
					return nil
				}
			}
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("'def' constant cannot call impure or user function %q", ex.Callee),
			"Keep 'def' constants 100% pure (literals, records, typed lists, or pure built-in transforms like 'split' and 'range').",
		)
	default:
		line, col := e.Pos()
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			"Unsupported expression in 'def' constant",
			"Use literals, other 'def' constants, records ('with'), or typed lists ('list as ...').",
		)
	}
}
