package ease

import (
	"fmt"
	"strings"
)

func collectSubModules(prog *Program) map[string]modTypeInfo {
	if prog == nil || len(prog.Imports) == 0 {
		return nil
	}
	out := make(map[string]modTypeInfo, len(prog.Imports))
	for _, imp := range prog.Imports {
		if imp.ModuleProg == nil {
			continue
		}
		alias := imp.Alias
		if alias == "" {
			alias = imp.Name
		}
		origName := ""
		if !imp.IsFileImport {
			origName = imp.Name
		}
		sub := modTypeInfo{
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
			sub.defs[d.Name] = d
		}
		for _, u := range imp.ModuleProg.Unions {
			sub.unions[u.Name] = u
		}
		for _, fn := range imp.ModuleProg.Functions {
			sub.funcs[fn.Name] = fn
		}
		for _, s := range imp.ModuleProg.Body {
			if cs, ok := s.(*ConstDeclStmt); ok {
				sub.consts[cs.Name] = cs.Value
			}
		}
		out[alias] = sub
	}
	return out
}

func (v *typeValidator) buildModuleValidator(mod modTypeInfo) *typeValidator {
	known := make(map[string]typeDefInfo, len(mod.defs)+len(mod.unions))
	defs := make(map[string]*DefDecl, len(mod.defs))
	unions := make(map[string]*UnionDecl, len(mod.unions))
	consts := make(map[string]int, len(mod.consts))
	constExprs := make(map[string]Expr, len(mod.consts))
	funcNames := make(map[string]int, len(mod.funcs))
	funcDecls := make(map[string]*FuncDecl, len(mod.funcs))
	modules := make(map[string]modTypeInfo, len(mod.modules))

	for name, d := range mod.defs {
		known[name] = typeDefInfo{line: d.Line, imported: d.Imported, isRecord: true}
		defs[name] = d
	}
	for name, u := range mod.unions {
		known[name] = typeDefInfo{line: u.Line, imported: u.Imported, isRecord: false}
		unions[name] = u
	}
	for name, fn := range mod.funcs {
		funcNames[name] = fn.Line
		funcDecls[name] = fn
	}
	for name, expr := range mod.consts {
		consts[name] = 0
		constExprs[name] = expr
	}
	for alias, sub := range mod.modules {
		modules[alias] = sub
		for dName, d := range sub.defs {
			qual := alias + "." + dName
			known[qual] = typeDefInfo{line: d.Line, imported: true, isRecord: true}
			defs[qual] = d
		}
		for uName, u := range sub.unions {
			qual := alias + "." + uName
			known[qual] = typeDefInfo{line: u.Line, imported: true, isRecord: false}
			unions[qual] = u
		}
	}

	rootScope := newTypeScope(nil)
	mv := &typeValidator{
		source:                mod.source,
		known:                 known,
		defs:                  defs,
		unions:                unions,
		consts:                consts,
		constExprs:            constExprs,
		funcNames:             funcNames,
		funcDecls:             funcDecls,
		modules:               modules,
		resolvedUnions:        make(map[string][]resolvedUnionVariant, len(unions)),
		globalScope:           rootScope,
		scope:                 rootScope,
		allowInternalBuiltins: mod.origName != "",
		spawnFuncCache:        make(map[string]bool),
		activeCallSpecs:       v.activeCallSpecs,
		verifiedCallSpecs:     v.verifiedCallSpecs,
		activeReturnInfer:     v.activeReturnInfer,
		callSpecDepth:         v.callSpecDepth,
	}
	for name, u := range unions {
		_, _ = mv.resolveUnion(name, u, make(map[string]bool))
	}
	if mod.prog != nil {
		for _, s := range mod.prog.Body {
			switch st := s.(type) {
			case *ConstDeclStmt:
				mv.consts[st.Name] = st.Line
				mv.constExprs[st.Name] = st.Value
				mv.globalScope.vars[st.Name] = mv.inferExprTypeState(st.Value)
			case *AssignStmt:
				mv.globalScope.vars[st.Name] = mv.inferExprTypeState(st.Value)
			}
		}
	}
	return mv
}

func unprefixVarTypeState(st varTypeState, modAlias string) varTypeState {
	out := st.clone()
	prefix := modAlias + "."
	strip := func(s string) string {
		return strings.TrimPrefix(s, prefix)
	}
	out.exactRecord = strip(out.exactRecord)
	out.unionName = strip(out.unionName)
	out.listElemType = stripNestedTypePrefix(out.listElemType, prefix)
	out.mapKeyType = stripNestedTypePrefix(out.mapKeyType, prefix)
	out.mapEntryKeyType = stripNestedTypePrefix(out.mapEntryKeyType, prefix)
	out.mapEntryValType = stripNestedTypePrefix(out.mapEntryValType, prefix)
	out.gridCellElemType = stripNestedTypePrefix(out.gridCellElemType, prefix)
	out.inboxElemType = strip(out.inboxElemType)
	out.inlineUnionLabel = strip(out.inlineUnionLabel)
	if len(out.excludedRecords) > 0 {
		nextExcl := make(map[string]bool, len(out.excludedRecords))
		for k, val := range out.excludedRecords {
			nextExcl[strip(k)] = val
		}
		out.excludedRecords = nextExcl
	}
	if len(out.inlineUnionVariants) > 0 {
		nextVars := make([]resolvedUnionVariant, len(out.inlineUnionVariants))
		for i, vr := range out.inlineUnionVariants {
			if vr.kind == variantRecord {
				vr.recordName = strip(vr.recordName)
			}
			nextVars[i] = vr
		}
		out.inlineUnionVariants = nextVars
	}
	if len(out.remainingVariants) > 0 {
		nextVars := make([]resolvedUnionVariant, len(out.remainingVariants))
		for i, vr := range out.remainingVariants {
			if vr.kind == variantRecord {
				vr.recordName = strip(vr.recordName)
			}
			nextVars[i] = vr
		}
		out.remainingVariants = nextVars
	}
	if len(out.knownVariants) > 0 {
		nextVars := make([]resolvedUnionVariant, len(out.knownVariants))
		for i, vr := range out.knownVariants {
			if vr.kind == variantRecord {
				vr.recordName = strip(vr.recordName)
			}
			nextVars[i] = vr
		}
		out.knownVariants = nextVars
	}
	return out
}

func prefixVarTypeState(st varTypeState, modAlias string, modDefs map[string]*DefDecl, modUnions map[string]*UnionDecl) varTypeState {
	out := st.clone()
	prefix := modAlias + "."
	qualify := func(name string) string {
		if name == "" || strings.Contains(name, ".") {
			return name
		}
		if modDefs[name] != nil || modUnions[name] != nil {
			return prefix + name
		}
		return name
	}
	out.exactRecord = qualify(out.exactRecord)
	out.unionName = qualify(out.unionName)
	out.listElemType = qualifyNestedTypeName(out.listElemType, qualify)
	out.mapKeyType = qualifyNestedTypeName(out.mapKeyType, qualify)
	out.mapEntryKeyType = qualifyNestedTypeName(out.mapEntryKeyType, qualify)
	out.mapEntryValType = qualifyNestedTypeName(out.mapEntryValType, qualify)
	out.gridCellElemType = qualifyNestedTypeName(out.gridCellElemType, qualify)
	out.inboxElemType = qualify(out.inboxElemType)
	if out.inlineUnionLabel != "" && !strings.HasPrefix(out.inlineUnionLabel, prefix) {
		out.inlineUnionLabel = prefix + out.inlineUnionLabel
	}
	return out
}

func (v *typeValidator) checkCallSiteSpecialization(ex *CallExpr) error {
	var fn *FuncDecl
	var callName string
	var modInfo modTypeInfo
	isModCall := false
	if ex.Module == "" {
		fn = v.funcDecls[ex.Callee]
		callName = ex.Callee
	} else {
		mod, ok := v.modules[ex.Module]
		if !ok || mod.origName != "" {
			return nil
		}
		modInfo = mod
		isModCall = true
		fn = mod.funcs[ex.Callee]
		callName = ex.Module + ":" + ex.Callee
	}
	if fn == nil || len(fn.Params) == 0 || len(ex.Args) != len(fn.Params) {
		return nil
	}

	argStates := make([]varTypeState, len(ex.Args))
	hasAnyConcrete := false
	sig := callName + "("
	for i, arg := range ex.Args {
		argStates[i] = v.inferExprTypeState(arg)
		if hasConcreteTypeInfo(argStates[i]) {
			hasAnyConcrete = true
		}
		if i > 0 {
			sig += ","
		}
		sig += varTypeStateSig(argStates[i])
	}
	sig += ")"
	if v.swarmDepth > 0 {
		sig = "swarm:" + sig
	}
	if !hasAnyConcrete {
		return nil
	}
	if v.activeCallSpecs[sig] || v.verifiedCallSpecs[sig] || v.callSpecDepth >= 16 {
		return nil
	}

	v.activeCallSpecs[sig] = true
	v.callSpecDepth++

	var err error
	if isModCall {
		targetV := v.buildModuleValidator(modInfo)
		fnScope := targetV.pushScope()
		targetV.inferFuncUnionParams(fn, fnScope)
		for i, p := range fn.Params {
			st := fnScope.vars[p]
			if hasConcreteTypeInfo(argStates[i]) {
				st = unprefixVarTypeState(argStates[i], ex.Module)
			}
			st.isParam = true
			st.fromParam = !hasConcreteTypeInfo(st)
			fnScope.vars[p] = st
		}
		targetV.swarmDepth = v.swarmDepth
		targetV.currentReturnFunc = fn
		targetV.inSpecializedCall = true
		err = targetV.checkStmts(fn.Body, true)
	} else {
		// Save validator state so specialized check runs in an isolated scope.
		savedScope := v.scope
		savedLoopDepth := v.loopDepth
		savedSwarmDepth := v.swarmDepth
		savedDirectInSwarm := v.directInSwarm
		savedWorkerAssigned := v.workerAssigned
		savedWorkerOuter := v.workerOuterScope
		savedInErrorBlock := v.inErrorBlock
		savedRetFn := v.currentReturnFunc
		savedInSpec := v.inSpecializedCall

		v.scope = newTypeScope(v.globalScope)
		v.loopDepth = 0
		v.directInSwarm = false
		v.workerAssigned = nil
		v.workerOuterScope = nil
		v.inErrorBlock = false
		v.currentReturnFunc = fn
		v.inSpecializedCall = true

		fnScope := v.pushScope()
		v.inferFuncUnionParams(fn, fnScope)
		for i, p := range fn.Params {
			st := fnScope.vars[p]
			if hasConcreteTypeInfo(argStates[i]) {
				st = argStates[i].clone()
			}
			st.isParam = true
			st.fromParam = !hasConcreteTypeInfo(st)
			fnScope.vars[p] = st
		}

		err = v.checkStmts(fn.Body, true)

		v.scope = savedScope
		v.loopDepth = savedLoopDepth
		v.swarmDepth = savedSwarmDepth
		v.directInSwarm = savedDirectInSwarm
		v.workerAssigned = savedWorkerAssigned
		v.workerOuterScope = savedWorkerOuter
		v.inErrorBlock = savedInErrorBlock
		v.currentReturnFunc = savedRetFn
		v.inSpecializedCall = savedInSpec
	}

	delete(v.activeCallSpecs, sig)
	v.callSpecDepth--

	if err != nil {
		if ee, ok := err.(*EaseError); ok {
			return newError(
				ee.Stage,
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("In call to '%s': %s (in '%s' at line %d)", callName, ee.Message, fn.Name, ee.Line),
				ee.Hint,
			)
		}
		return err
	}
	v.verifiedCallSpecs[sig] = true
	return nil
}

func (v *typeValidator) inferFuncReturnState(modName string, fn *FuncDecl, argStates []varTypeState) varTypeState {
	if fn == nil {
		return varTypeState{}
	}
	if fn.ReturnType != "" {
		targetV := v
		var modInfo modTypeInfo
		isMod := false
		if modName != "" {
			if mod, ok := v.modules[modName]; ok && mod.origName == "" {
				modInfo = mod
				isMod = true
				targetV = v.buildModuleValidator(mod)
			}
		}
		out := targetV.returnTypeState(fn)
		if isMod {
			return prefixVarTypeState(out, modName, modInfo.defs, modInfo.unions)
		}
		return out
	}
	if !stmtsHaveReturn(fn.Body) {
		return varTypeState{}
	}
	var key strings.Builder
	key.WriteString(modName)
	key.WriteByte(':')
	key.WriteString(fn.Name)
	key.WriteByte('(')
	for i, st := range argStates {
		if i > 0 {
			key.WriteString(",")
		}
		key.WriteString(varTypeStateSig(st))
	}
	key.WriteString(")")
	if v.activeReturnInfer[key.String()] || len(v.activeReturnInfer) >= 16 {
		return varTypeState{}
	}
	v.activeReturnInfer[key.String()] = true
	defer delete(v.activeReturnInfer, key.String())

	targetV := v
	var modInfo modTypeInfo
	isMod := false
	if modName != "" {
		if mod, ok := v.modules[modName]; ok && mod.origName == "" {
			modInfo = mod
			isMod = true
			targetV = v.buildModuleValidator(mod)
		}
	}

	savedScope := targetV.scope
	targetV.scope = newTypeScope(targetV.globalScope)
	fnScope := targetV.pushScope()
	targetV.inferFuncUnionParams(fn, fnScope)
	for i, p := range fn.Params {
		if i < len(argStates) && hasConcreteTypeInfo(argStates[i]) {
			if isMod {
				fnScope.vars[p] = unprefixVarTypeState(argStates[i], modName)
			} else {
				fnScope.vars[p] = argStates[i].clone()
			}
		}
	}

	var retStates []varTypeState
	var walkStmts func(stmts []Stmt)
	walkStmts = func(stmts []Stmt) {
		for _, s := range stmts {
			switch st := s.(type) {
			case *AssignStmt:
				targetV.setVarInCurrentOrExisting(st.Name, targetV.inferExprTypeState(st.Value))
			case *ConstDeclStmt:
				targetV.scope.vars[st.Name] = targetV.inferExprTypeState(st.Value)
			case *ReturnStmt:
				retStates = append(retStates, targetV.inferExprTypeState(st.Value))
			case *CheckGuardStmt:
				if st.IsEffectBlock {
					bScope := targetV.pushScope()
					targetV.applyCondNarrowing(bScope, st.Cond, true)
					walkStmts(st.Body)
					targetV.popScope()
					if len(st.ElseBody) > 0 {
						eScope := targetV.pushScope()
						targetV.applyCondNarrowing(eScope, st.Cond, false)
						walkStmts(st.ElseBody)
						targetV.popScope()
					} else if targetV.stmtAlwaysReturnsExpr(st.Body) {
						targetV.applyCondNarrowing(targetV.scope, st.Cond, false)
					}
				} else {
					for _, r := range st.Rules {
						if r.Action != nil {
							aScope := targetV.pushScope()
							targetV.applyCondNarrowing(aScope, r.Cond, true)
							walkStmts([]Stmt{r.Action})
							targetV.popScope()
						}
						targetV.applyCondNarrowing(targetV.scope, r.Cond, false)
					}
					if len(st.ElseBody) > 0 {
						walkStmts(st.ElseBody)
					}
				}
			case *MatchStmt:
				for _, arm := range st.Arms {
					targetV.pushScope()
					if arm.Action != nil {
						walkStmts([]Stmt{arm.Action})
					} else {
						walkStmts(arm.Body)
					}
					targetV.popScope()
				}
				if len(st.ElseBody) > 0 {
					targetV.pushScope()
					walkStmts(st.ElseBody)
					targetV.popScope()
				}
			}
		}
	}
	walkStmts(fn.Body)
	targetV.scope = savedScope

	if len(retStates) == 0 {
		return varTypeState{}
	}
	var out varTypeState
	first := retStates[0]
	if first.isMap() {
		allMatch := true
		for _, rs := range retStates[1:] {
			if !rs.isMap() || rs.mapKeyType != first.mapKeyType || rs.listElemType != first.listElemType {
				allMatch = false
				break
			}
		}
		if allMatch {
			out = varTypeState{containerKind: "map", mapKeyType: first.mapKeyType, listElemType: first.listElemType}
		}
	}
	if !hasConcreteTypeInfo(out) && first.listElemType != "" {
		allMatch := true
		for _, rs := range retStates[1:] {
			if rs.listElemType != first.listElemType {
				allMatch = false
				break
			}
		}
		if allMatch {
			out = varTypeState{listElemType: first.listElemType}
		}
	}
	if !hasConcreteTypeInfo(out) && first.exactRecord != "" {
		allMatch := true
		for _, rs := range retStates[1:] {
			if rs.exactRecord != first.exactRecord {
				allMatch = false
				break
			}
		}
		if allMatch {
			out = varTypeState{exactRecord: first.exactRecord}
		}
	}
	if !hasConcreteTypeInfo(out) && first.unionName != "" {
		allMatch := true
		for _, rs := range retStates[1:] {
			if rs.unionName != first.unionName {
				allMatch = false
				break
			}
		}
		if allMatch {
			out = varTypeState{unionName: first.unionName}
		}
	}
	if !hasConcreteTypeInfo(out) && first.inboxElemType != "" {
		allMatch := true
		for _, rs := range retStates[1:] {
			if rs.inboxElemType != first.inboxElemType {
				allMatch = false
				break
			}
		}
		if allMatch {
			out = varTypeState{inboxElemType: first.inboxElemType}
		}
	}
	if !hasConcreteTypeInfo(out) {
		out = targetV.unifyScalarTypeStates(retStates)
	}
	if isMod {
		return prefixVarTypeState(out, modName, modInfo.defs, modInfo.unions)
	}
	return out
}

func (v *typeValidator) returnTypeState(fn *FuncDecl) varTypeState {
	if fn == nil || fn.ReturnType == "" {
		return varTypeState{}
	}
	if fn.ReturnKeyType != "" && fn.ReturnElemType != "" {
		return varTypeState{containerKind: "map", mapKeyType: fn.ReturnKeyType, listElemType: fn.ReturnElemType}
	}
	if fn.ReturnElemType != "" {
		if st := v.typeStateFromName(fn.ReturnType); hasConcreteTypeInfo(st) {
			return st
		}
		return varTypeState{listElemType: fn.ReturnElemType}
	}
	if st := v.typeStateFromName(fn.ReturnType); hasConcreteTypeInfo(st) {
		return st
	}
	if modName, memberName, ok := strings.Cut(fn.ReturnType, "."); ok {
		if mod, exists := v.modules[modName]; exists {
			if mod.defs[memberName] != nil {
				return varTypeState{exactRecord: fn.ReturnType}
			}
			if mod.unions[memberName] != nil {
				return varTypeState{unionName: fn.ReturnType}
			}
		}
	}
	return varTypeState{}
}

func (v *typeValidator) isKnownRecordName(name string) bool {
	if v.defs[name] != nil {
		return true
	}
	if modName, memberName, ok := strings.Cut(name, "."); ok {
		if mod, exists := v.modules[modName]; exists {
			return mod.defs[memberName] != nil
		}
	}
	return false
}

func (v *typeValidator) resolveUnionVariantsByName(name string) ([]resolvedUnionVariant, bool) {
	if variants, ok := v.resolvedUnions[name]; ok {
		return variants, true
	}
	if modName, memberName, ok := strings.Cut(name, "."); ok {
		if mod, exists := v.modules[modName]; exists && mod.unions[memberName] != nil {
			modV := v.buildModuleValidator(mod)
			if variants, ok := modV.resolvedUnions[memberName]; ok {
				prefixed := make([]resolvedUnionVariant, len(variants))
				for i, vr := range variants {
					prefixed[i] = vr
					if vr.kind == variantRecord && !strings.Contains(vr.recordName, ".") {
						prefixed[i].recordName = modName + "." + vr.recordName
					}
				}
				return prefixed, true
			}
		}
	}
	return nil, false
}

func (v *typeValidator) returnMismatchLabel(valSt varTypeState, numericAsNumber bool) string {
	gotLabel := v.staticConcreteType(valSt)
	if gotLabel == "" && numericAsNumber && valSt.isNumericOrVector {
		return "number"
	}
	if gotLabel == "" {
		return "incompatible value"
	}
	return gotLabel
}

func (v *typeValidator) checkReturnValueConforms(fn *FuncDecl, valExpr Expr, line, col int) error {
	valSt := v.inferExprTypeState(valExpr)
	retDisplay := formatReturnTypeDisplay(fn.ReturnType, fn.ReturnElemType, fn.ReturnKeyType)

	if fn.ReturnKeyType != "" && fn.ReturnElemType != "" {
		return v.checkReturnMapConforms(fn, valExpr, valSt, retDisplay, line, col)
	}
	if fn.ReturnElemType != "" {
		return v.checkReturnContainerConforms(fn, valExpr, valSt, retDisplay, line, col)
	}
	if fn.ReturnType == "number" || fn.ReturnType == "text" {
		return v.checkReturnScalarConforms(fn, valExpr, valSt, line, col)
	}
	if v.isKnownRecordName(fn.ReturnType) {
		return v.checkReturnRecordConforms(fn, valExpr, valSt, line, col)
	}
	if variants, isUnion := v.resolveUnionVariantsByName(fn.ReturnType); isUnion {
		return v.checkReturnUnionConforms(fn, valExpr, valSt, variants, line, col)
	}
	return nil
}

func (v *typeValidator) checkReturnMapConforms(fn *FuncDecl, valExpr Expr, valSt varTypeState, retDisplay string, line, col int) error {
	if !valSt.isMap() {
		if !hasConcreteTypeInfo(valSt) && !valSt.isNumericOrVector && v.exprDependsOnUnspecializedParam(valExpr) {
			return nil
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Function '%s' declares return type '%s', got %s", fn.Name, retDisplay, v.returnMismatchLabel(valSt, true)),
			fmt.Sprintf("Return a value of type '%s'.", retDisplay),
		)
	}
	if valSt.mapKeyType != fn.ReturnKeyType || valSt.listElemType != fn.ReturnElemType {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Function '%s' declares return type '%s', got 'map of %s by %s'", fn.Name, retDisplay, valSt.listElemType, valSt.mapKeyType),
			fmt.Sprintf("Return a '%s'.", retDisplay),
		)
	}
	return nil
}

func (v *typeValidator) checkReturnContainerConforms(fn *FuncDecl, valExpr Expr, valSt varTypeState, retDisplay string, line, col int) error {
	wantKind := "sequence"
	for _, k := range []string{"set", "bag", "sequence", "grid"} {
		if strings.HasPrefix(fn.ReturnType, k+"<") {
			wantKind = k
			break
		}
	}
	if le, isList := valExpr.(*SequenceExpr); isList && len(le.Elements) == 0 || valSt.listElemType == "any" {
		if (!isList || len(le.Elements) != 0) && v.exprDependsOnUnspecializedParam(valExpr) {
			return nil
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Function '%s' declares return type '%s', but returned an untyped empty %s", fn.Name, retDisplay, wantKind),
			fmt.Sprintf("Write '%s as %s' for an empty typed %s.", wantKind, fn.ReturnElemType, wantKind),
		)
	}
	if valSt.listElemType != "" && valSt.listElemType != "any" {
		if valSt.containerKind != "" || !valSt.fromParam || !v.exprDependsOnUnspecializedParam(valExpr) {
			gotKind := valSt.effectiveContainerKind()
			if gotKind != wantKind {
				return newError(
					"TypeError",
					line,
					col,
					v.source,
					fmt.Sprintf("Function '%s' declares return type '%s', got '%s of %s'", fn.Name, retDisplay, gotKind, valSt.listElemType),
					fmt.Sprintf("Return a %s.", retDisplay),
				)
			}
		}
		if valSt.listElemType == fn.ReturnElemType {
			return nil
		}
		if matched, err := v.checkReturnContainerUnionElem(fn, valExpr, valSt, line, col); err != nil {
			return err
		} else if matched {
			return nil
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Function '%s' declares return type '%s', got 'list of %s'", fn.Name, retDisplay, valSt.listElemType),
			fmt.Sprintf("Return a list of %s.", fn.ReturnElemType),
		)
	}
	if !hasConcreteTypeInfo(valSt) {
		if valSt.isNumericOrVector {
			if (wantKind == "sequence" || wantKind == "grid") && fn.ReturnElemType == "number" {
				return nil
			}
			return newError(
				"TypeError",
				line,
				col,
				v.source,
				fmt.Sprintf("Function '%s' declares return type '%s', got number", fn.Name, retDisplay),
				fmt.Sprintf("Return a value of type '%s'.", retDisplay),
			)
		}
		if v.exprDependsOnUnspecializedParam(valExpr) {
			return nil
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Cannot verify return value matches declared type '%s' in function '%s'", retDisplay, fn.Name),
			fmt.Sprintf("Return a typed 'list as %s' or pass typed arguments.", fn.ReturnElemType),
		)
	}
	return newError(
		"TypeError",
		line,
		col,
		v.source,
		fmt.Sprintf("Function '%s' declares return type '%s', got %s", fn.Name, retDisplay, v.returnMismatchLabel(valSt, false)),
		fmt.Sprintf("Return a value of type '%s'.", retDisplay),
	)
}

func (v *typeValidator) checkReturnContainerUnionElem(fn *FuncDecl, valExpr Expr, valSt varTypeState, line, col int) (bool, error) {
	variants, isUnion := v.resolveUnionVariantsByName(fn.ReturnElemType)
	if !isUnion {
		return false, nil
	}
	if le, isList := valExpr.(*SequenceExpr); isList {
		for _, el := range le.Elements {
			elSt := v.inferExprTypeState(el)
			if err := v.checkValueAgainstUnionVariants(el, elSt, variants, fn.ReturnElemType, line, col); err != nil {
				return false, err
			}
			if err := v.checkNonLiteralMatchesUnion(el, elSt, variants, fn.ReturnElemType, line, col); err != nil {
				return false, err
			}
		}
		return true, nil
	}
	if v.isKnownRecordName(valSt.listElemType) {
		for _, vr := range variants {
			if vr.kind == variantRecord && vr.recordName == valSt.listElemType {
				return true, nil
			}
		}
	}
	if len(valSt.listElemVariants) > 0 && unionVariantsSubset(valSt.listElemVariants, variants) {
		return true, nil
	}
	if valSt.listElemType == "number" || valSt.listElemType == "text" {
		for _, vr := range variants {
			if (vr.kind == variantNumberRange && valSt.listElemType == "number") ||
				(vr.kind == variantTextPattern && valSt.listElemType == "text") {
				return true, nil
			}
		}
	}
	return false, nil
}

func (v *typeValidator) checkReturnScalarConforms(fn *FuncDecl, valExpr Expr, valSt varTypeState, line, col int) error {
	if !hasConcreteTypeInfo(valSt) {
		if valSt.isNumericOrVector {
			if fn.ReturnType == "number" {
				return nil
			}
			return newError(
				"TypeError",
				line,
				col,
				v.source,
				fmt.Sprintf("Function '%s' declares return type '%s', got number", fn.Name, fn.ReturnType),
				fmt.Sprintf("Return a %s value from '%s'.", fn.ReturnType, fn.Name),
			)
		}
		if v.exprDependsOnUnspecializedParam(valExpr) {
			return nil
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Cannot verify return value matches declared type '%s' in function '%s'", fn.ReturnType, fn.Name),
			fmt.Sprintf("Add an explicit 'as %s' cast or return a statically typed %s.", fn.ReturnType, fn.ReturnType),
		)
	}
	gotKind := v.staticTypeKind(valSt, false)
	if gotKind == fn.ReturnType {
		return nil
	}
	if gotKind == "" {
		gotKind = v.returnMismatchLabel(valSt, false)
	}
	return newError(
		"TypeError",
		line,
		col,
		v.source,
		fmt.Sprintf("Function '%s' declares return type '%s', got %s", fn.Name, fn.ReturnType, gotKind),
		fmt.Sprintf("Return a %s value from '%s'.", fn.ReturnType, fn.Name),
	)
}

func (v *typeValidator) checkReturnRecordConforms(fn *FuncDecl, valExpr Expr, valSt varTypeState, line, col int) error {
	if !hasConcreteTypeInfo(valSt) {
		if valSt.isNumericOrVector {
			return newError(
				"TypeError",
				line,
				col,
				v.source,
				fmt.Sprintf("Function '%s' declares return type '%s', got number", fn.Name, fn.ReturnType),
				fmt.Sprintf("Return a '%s' record from '%s'.", fn.ReturnType, fn.Name),
			)
		}
		if v.exprDependsOnUnspecializedParam(valExpr) {
			return nil
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Cannot verify return value matches declared record type '%s' in function '%s'", fn.ReturnType, fn.Name),
			fmt.Sprintf("Add an explicit 'as %s' cast or return a '%s' record.", fn.ReturnType, fn.ReturnType),
		)
	}
	if valSt.exactRecord == fn.ReturnType {
		return nil
	}
	return newError(
		"TypeError",
		line,
		col,
		v.source,
		fmt.Sprintf("Function '%s' declares return type '%s', got %s", fn.Name, fn.ReturnType, v.returnMismatchLabel(valSt, false)),
		fmt.Sprintf("Return a '%s' record from '%s'.", fn.ReturnType, fn.Name),
	)
}

func (v *typeValidator) checkReturnUnionConforms(fn *FuncDecl, valExpr Expr, valSt varTypeState, variants []resolvedUnionVariant, line, col int) error {
	if valSt.unionName == fn.ReturnType {
		return nil
	}
	if !hasConcreteTypeInfo(valSt) {
		if valSt.isNumericOrVector {
			hasNum := false
			for _, vr := range variants {
				if vr.kind == variantNumberLit || vr.kind == variantNumberRange || (vr.kind == variantBaseType && vr.baseType == "number") {
					hasNum = true
					break
				}
			}
			if !hasNum {
				return newError(
					"TypeError",
					line,
					col,
					v.source,
					fmt.Sprintf("Function '%s' declares return type '%s', got number", fn.Name, fn.ReturnType),
					fmt.Sprintf("Return a valid '%s' variant.", fn.ReturnType),
				)
			}
		}
		if v.exprDependsOnUnspecializedParam(valExpr) {
			return nil
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Cannot verify return value matches declared union '%s' in function '%s'", fn.ReturnType, fn.Name),
			fmt.Sprintf("Add an explicit 'as %s' cast or return a valid '%s' variant.", fn.ReturnType, fn.ReturnType),
		)
	}
	if err := v.checkValueAgainstUnionVariants(valExpr, valSt, variants, fn.ReturnType, line, col); err != nil {
		return err
	}
	return v.checkNonLiteralMatchesUnion(valExpr, valSt, variants, fn.ReturnType, line, col)
}

func stripNestedTypePrefix(name, prefix string) string {
	if name == "" || prefix == "" {
		return name
	}
	if strings.HasPrefix(name, "map<") && strings.HasSuffix(name, ">") {
		if k, val, ok := splitMapTypeArgs(name[4 : len(name)-1]); ok {
			return "map<" + stripNestedTypePrefix(k, prefix) + "," + stripNestedTypePrefix(val, prefix) + ">"
		}
	}
	if strings.HasPrefix(name, "map_entry<") && strings.HasSuffix(name, ">") {
		if k, val, ok := splitMapTypeArgs(name[10 : len(name)-1]); ok {
			return "map_entry<" + stripNestedTypePrefix(k, prefix) + "," + stripNestedTypePrefix(val, prefix) + ">"
		}
	}
	for _, k := range []string{"sequence<", "set<", "bag<", "inbox<", "grid<", "grid_cell<"} {
		if strings.HasPrefix(name, k) && strings.HasSuffix(name, ">") {
			return k + stripNestedTypePrefix(name[len(k):len(name)-1], prefix) + ">"
		}
	}
	return strings.TrimPrefix(name, prefix)
}

func qualifyNestedTypeName(name string, qualify func(string) string) string {
	if name == "" {
		return name
	}
	if strings.HasPrefix(name, "map<") && strings.HasSuffix(name, ">") {
		if k, val, ok := splitMapTypeArgs(name[4 : len(name)-1]); ok {
			return "map<" + qualifyNestedTypeName(k, qualify) + "," + qualifyNestedTypeName(val, qualify) + ">"
		}
	}
	if strings.HasPrefix(name, "map_entry<") && strings.HasSuffix(name, ">") {
		if k, val, ok := splitMapTypeArgs(name[10 : len(name)-1]); ok {
			return "map_entry<" + qualifyNestedTypeName(k, qualify) + "," + qualifyNestedTypeName(val, qualify) + ">"
		}
	}
	for _, k := range []string{"sequence<", "set<", "bag<", "inbox<", "grid<", "grid_cell<"} {
		if strings.HasPrefix(name, k) && strings.HasSuffix(name, ">") {
			return k + qualifyNestedTypeName(name[len(k):len(name)-1], qualify) + ">"
		}
	}
	return qualify(name)
}
