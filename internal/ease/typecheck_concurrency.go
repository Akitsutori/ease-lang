package ease

import (
	"fmt"
)

func (v *typeValidator) funcUsesSpawn(fnName string) bool {
	if cached, ok := v.spawnFuncCache[fnName]; ok {
		return cached
	}
	visited := make(map[string]bool)
	res := v.funcUsesSpawnVisited(fnName, visited)
	v.spawnFuncCache[fnName] = res
	return res
}

func (v *typeValidator) funcUsesSpawnVisited(fnName string, visited map[string]bool) bool {
	if visited[fnName] {
		return false
	}
	visited[fnName] = true
	fn := v.funcDecls[fnName]
	if fn == nil {
		return false
	}
	return v.stmtsContainSpawn(fn.Body, visited)
}

func (v *typeValidator) stmtsContainSpawn(stmts []Stmt, visited map[string]bool) bool {
	for _, s := range stmts {
		switch st := s.(type) {
		case *SpawnStmt:
			return true
		case *ConstDeclStmt:
			if v.exprContainsSpawn(st.Value, visited) {
				return true
			}
		case *AssignStmt:
			if v.exprContainsSpawn(st.Value, visited) {
				return true
			}
		case *SayStmt:
			if v.exprContainsSpawn(st.Value, visited) {
				return true
			}
		case *ExprStmt:
			if v.exprContainsSpawn(st.Expression, visited) {
				return true
			}
		case *ReturnStmt:
			if v.exprContainsSpawn(st.Value, visited) {
				return true
			}
		case *LoopStmt:
			if v.exprContainsSpawn(st.Iterable, visited) || v.stmtsContainSpawn(st.Body, visited) {
				return true
			}
		case *TakeStmt:
			if v.exprContainsSpawn(st.Inbox, visited) || v.stmtsContainSpawn(st.Body, visited) {
				return true
			}
		case *CheckGuardStmt:
			if v.exprContainsSpawn(st.Cond, visited) || v.stmtsContainSpawn(st.Body, visited) {
				return true
			}
			for _, r := range st.Rules {
				if v.exprContainsSpawn(r.Cond, visited) || (r.Action != nil && v.stmtsContainSpawn([]Stmt{r.Action}, visited)) {
					return true
				}
			}
			if v.stmtsContainSpawn(st.ElseBody, visited) {
				return true
			}
		case *MatchStmt:
			if v.exprContainsSpawn(st.Target, visited) {
				return true
			}
			for _, arm := range st.Arms {
				if (arm.Action != nil && v.stmtsContainSpawn([]Stmt{arm.Action}, visited)) || v.stmtsContainSpawn(arm.Body, visited) {
					return true
				}
			}
			if v.stmtsContainSpawn(st.ElseBody, visited) {
				return true
			}
		}
	}
	return false
}

func (v *typeValidator) exprContainsSpawn(e Expr, visited map[string]bool) bool {
	if e == nil {
		return false
	}
	switch ex := e.(type) {
	case *CallExpr:
		if ex.Module == "" && v.funcUsesSpawnVisited(ex.Callee, visited) {
			return true
		}
		for _, arg := range ex.Args {
			if v.exprContainsSpawn(arg, visited) {
				return true
			}
		}
	case *BinaryExpr:
		return v.exprContainsSpawn(ex.Left, visited) || v.exprContainsSpawn(ex.Right, visited)
	case *UnaryExpr:
		return v.exprContainsSpawn(ex.Right, visited)
	case *CastExpr:
		return v.exprContainsSpawn(ex.Target, visited) || v.exprContainsSpawn(ex.Fallback, visited)
	case *FieldExpr:
		return v.exprContainsSpawn(ex.Target, visited)
	case *LookupExpr:
		return v.exprContainsSpawn(ex.Target, visited) || v.exprContainsSpawn(ex.Index, visited) || v.exprContainsSpawn(ex.Index2, visited) || v.exprContainsSpawn(ex.Fallback, visited)
	case *SequenceExpr:
		for _, el := range ex.Elements {
			if v.exprContainsSpawn(el, visited) {
				return true
			}
		}
	case *GridExpr:
		if v.exprContainsSpawn(ex.WidthExpr, visited) || v.exprContainsSpawn(ex.HeightExpr, visited) || v.exprContainsSpawn(ex.FillExpr, visited) {
			return true
		}
		for _, row := range ex.Rows {
			for _, cell := range row {
				if v.exprContainsSpawn(cell, visited) {
					return true
				}
			}
		}
	case *MapExpr:
		for _, ent := range ex.Entries {
			if v.exprContainsSpawn(ent.Key, visited) || v.exprContainsSpawn(ent.Value, visited) {
				return true
			}
		}
	case *WithExpr:
		if v.exprContainsSpawn(ex.Base, visited) {
			return true
		}
		for _, u := range ex.Updates {
			if v.exprContainsSpawn(u.Value, visited) {
				return true
			}
		}
	case *WhereExpr:
		if v.exprContainsSpawn(ex.Target, visited) {
			return true
		}
		for _, c := range ex.Conditions {
			if v.exprContainsSpawn(c, visited) {
				return true
			}
		}
	case *ProjectExpr:
		if v.exprContainsSpawn(ex.Source, visited) || v.exprContainsSpawn(ex.Body, visited) {
			return true
		}
	case *QuantifierExpr:
		if v.exprContainsSpawn(ex.Source, visited) || v.exprContainsSpawn(ex.Cond, visited) {
			return true
		}
	case *UpdateExpr:
		if v.exprContainsSpawn(ex.Target, visited) || v.exprContainsSpawn(ex.Where, visited) || v.exprContainsSpawn(ex.Index, visited) || v.exprContainsSpawn(ex.Index2, visited) || v.exprContainsSpawn(ex.Val, visited) {
			return true
		}
		for _, u := range ex.Updates {
			if v.exprContainsSpawn(u.Value, visited) {
				return true
			}
		}
	case *SortByExpr:
		if v.exprContainsSpawn(ex.Target, visited) {
			return true
		}
		for _, k := range ex.Keys {
			if v.exprContainsSpawn(k, visited) {
				return true
			}
		}
	case *MatchExpr:
		if v.exprContainsSpawn(ex.Target, visited) || v.stmtsContainSpawn(ex.ElseBody, visited) {
			return true
		}
		for _, arm := range ex.Arms {
			if v.exprContainsSpawn(arm.Value, visited) {
				return true
			}
		}
	}
	return false
}

func (v *typeValidator) funcUsesSwarmForbidden(fnName string) string {
	visited := make(map[string]bool)
	return v.funcUsesSwarmForbiddenVisited(fnName, visited)
}

func (v *typeValidator) funcUsesSwarmForbiddenVisited(fnName string, visited map[string]bool) string {
	if visited[fnName] {
		return ""
	}
	visited[fnName] = true
	fn := v.funcDecls[fnName]
	if fn == nil {
		return ""
	}
	return v.stmtsContainSwarmForbidden(fn.Body, visited)
}

func (v *typeValidator) stmtsContainSwarmForbidden(stmts []Stmt, visited map[string]bool) string {
	for _, s := range stmts {
		switch st := s.(type) {
		case *ConstDeclStmt:
			if f := v.exprContainsSwarmForbidden(st.Value, visited); f != "" {
				return f
			}
		case *AssignStmt:
			if f := v.exprContainsSwarmForbidden(st.Value, visited); f != "" {
				return f
			}
		case *SayStmt:
			if f := v.exprContainsSwarmForbidden(st.Value, visited); f != "" {
				return f
			}
		case *ExprStmt:
			if f := v.exprContainsSwarmForbidden(st.Expression, visited); f != "" {
				return f
			}
		case *ReturnStmt:
			if f := v.exprContainsSwarmForbidden(st.Value, visited); f != "" {
				return f
			}
		case *LoopStmt:
			if f := v.exprContainsSwarmForbidden(st.Iterable, visited); f != "" {
				return f
			}
			if f := v.stmtsContainSwarmForbidden(st.Body, visited); f != "" {
				return f
			}
		case *TakeStmt:
			if f := v.exprContainsSwarmForbidden(st.Inbox, visited); f != "" {
				return f
			}
			if f := v.stmtsContainSwarmForbidden(st.Body, visited); f != "" {
				return f
			}
		case *CheckGuardStmt:
			if f := v.exprContainsSwarmForbidden(st.Cond, visited); f != "" {
				return f
			}
			if f := v.stmtsContainSwarmForbidden(st.Body, visited); f != "" {
				return f
			}
			for _, r := range st.Rules {
				if f := v.exprContainsSwarmForbidden(r.Cond, visited); f != "" {
					return f
				}
				if r.Action != nil {
					if f := v.stmtsContainSwarmForbidden([]Stmt{r.Action}, visited); f != "" {
						return f
					}
				}
			}
			if f := v.stmtsContainSwarmForbidden(st.ElseBody, visited); f != "" {
				return f
			}
		case *MatchStmt:
			if f := v.exprContainsSwarmForbidden(st.Target, visited); f != "" {
				return f
			}
			for _, arm := range st.Arms {
				if arm.Action != nil {
					if f := v.stmtsContainSwarmForbidden([]Stmt{arm.Action}, visited); f != "" {
						return f
					}
				}
				if f := v.stmtsContainSwarmForbidden(arm.Body, visited); f != "" {
					return f
				}
			}
			if f := v.stmtsContainSwarmForbidden(st.ElseBody, visited); f != "" {
				return f
			}
		}
	}
	return ""
}

func (v *typeValidator) exprContainsSwarmForbidden(e Expr, visited map[string]bool) string {
	if e == nil {
		return ""
	}
	switch ex := e.(type) {
	case *CallExpr:
		if ex.Module == "" && ex.Callee == "ask" {
			return "ask"
		}
		if ex.Module == "" && ex.Callee == "sys_exit" {
			return "system:exit"
		}
		if ex.Module != "" {
			if mod, isMod := v.modules[ex.Module]; isMod && mod.origName == "system" && ex.Callee == "exit" {
				return "system:exit"
			}
		}
		for _, a := range ex.Args {
			if f := v.exprContainsSwarmForbidden(a, visited); f != "" {
				return f
			}
		}
		if ex.Module == "" {
			if f := v.funcUsesSwarmForbiddenVisited(ex.Callee, visited); f != "" {
				return f
			}
		}
	case *UnaryExpr:
		return v.exprContainsSwarmForbidden(ex.Right, visited)
	case *BinaryExpr:
		if f := v.exprContainsSwarmForbidden(ex.Left, visited); f != "" {
			return f
		}
		return v.exprContainsSwarmForbidden(ex.Right, visited)
	case *CastExpr:
		if f := v.exprContainsSwarmForbidden(ex.Target, visited); f != "" {
			return f
		}
		return v.exprContainsSwarmForbidden(ex.Fallback, visited)
	case *TypeCheckExpr:
		return v.exprContainsSwarmForbidden(ex.Target, visited)
	case *FieldExpr:
		return v.exprContainsSwarmForbidden(ex.Target, visited)
	case *LookupExpr:
		if f := v.exprContainsSwarmForbidden(ex.Target, visited); f != "" {
			return f
		}
		if f := v.exprContainsSwarmForbidden(ex.Index, visited); f != "" {
			return f
		}
		if f := v.exprContainsSwarmForbidden(ex.Index2, visited); f != "" {
			return f
		}
		return v.exprContainsSwarmForbidden(ex.Fallback, visited)
	case *InterpStringExpr:
		for _, p := range ex.Parts {
			if p.IsExpr {
				if f := v.exprContainsSwarmForbidden(p.Expr, visited); f != "" {
					return f
				}
			}
		}
	case *SequenceExpr:
		for _, el := range ex.Elements {
			if f := v.exprContainsSwarmForbidden(el, visited); f != "" {
				return f
			}
		}
	case *GridExpr:
		if f := v.exprContainsSwarmForbidden(ex.WidthExpr, visited); f != "" {
			return f
		}
		if f := v.exprContainsSwarmForbidden(ex.HeightExpr, visited); f != "" {
			return f
		}
		if f := v.exprContainsSwarmForbidden(ex.FillExpr, visited); f != "" {
			return f
		}
		for _, row := range ex.Rows {
			for _, cell := range row {
				if f := v.exprContainsSwarmForbidden(cell, visited); f != "" {
					return f
				}
			}
		}
	case *MapExpr:
		for _, ent := range ex.Entries {
			if f := v.exprContainsSwarmForbidden(ent.Key, visited); f != "" {
				return f
			}
			if f := v.exprContainsSwarmForbidden(ent.Value, visited); f != "" {
				return f
			}
		}
	case *WithExpr:
		if f := v.exprContainsSwarmForbidden(ex.Base, visited); f != "" {
			return f
		}
		for _, u := range ex.Updates {
			if f := v.exprContainsSwarmForbidden(u.Value, visited); f != "" {
				return f
			}
		}
	case *WhereExpr:
		if f := v.exprContainsSwarmForbidden(ex.Target, visited); f != "" {
			return f
		}
		for _, c := range ex.Conditions {
			if f := v.exprContainsSwarmForbidden(c, visited); f != "" {
				return f
			}
		}
	case *ProjectExpr:
		if f := v.exprContainsSwarmForbidden(ex.Source, visited); f != "" {
			return f
		}
		return v.exprContainsSwarmForbidden(ex.Body, visited)
	case *QuantifierExpr:
		if f := v.exprContainsSwarmForbidden(ex.Source, visited); f != "" {
			return f
		}
		return v.exprContainsSwarmForbidden(ex.Cond, visited)
	case *UpdateExpr:
		if f := v.exprContainsSwarmForbidden(ex.Target, visited); f != "" {
			return f
		}
		if f := v.exprContainsSwarmForbidden(ex.Where, visited); f != "" {
			return f
		}
		if f := v.exprContainsSwarmForbidden(ex.Index, visited); f != "" {
			return f
		}
		if f := v.exprContainsSwarmForbidden(ex.Index2, visited); f != "" {
			return f
		}
		if f := v.exprContainsSwarmForbidden(ex.Val, visited); f != "" {
			return f
		}
		for _, u := range ex.Updates {
			if f := v.exprContainsSwarmForbidden(u.Value, visited); f != "" {
				return f
			}
		}
	case *SortByExpr:
		if f := v.exprContainsSwarmForbidden(ex.Target, visited); f != "" {
			return f
		}
		for _, k := range ex.Keys {
			if f := v.exprContainsSwarmForbidden(k, visited); f != "" {
				return f
			}
		}
	case *MatchExpr:
		if f := v.exprContainsSwarmForbidden(ex.Target, visited); f != "" {
			return f
		}
		for _, arm := range ex.Arms {
			if f := v.exprContainsSwarmForbidden(arm.Value, visited); f != "" {
				return f
			}
		}
		if f := v.stmtsContainSwarmForbidden(ex.ElseBody, visited); f != "" {
			return f
		}
		return v.exprContainsSwarmForbidden(ex.ElseValue, visited)
	case *SwarmLoopExpr:
		if f := v.exprContainsSwarmForbidden(ex.Iterable, visited); f != "" {
			return f
		}
		return v.exprContainsSwarmForbidden(ex.Body, visited)
	}
	return ""
}

func (v *typeValidator) checkSwarmLoopExpr(ex *SwarmLoopExpr) error {
	if err := v.checkExpr(ex.Iterable); err != nil {
		return err
	}
	if err := v.checkNotCondition(ex.Iterable); err != nil {
		return err
	}
	if !v.inErrorTestExpr {
		switch lit := ex.Iterable.(type) {
		case *NumberExpr:
			return newError(
				"TypeError",
				lit.Line,
				lit.Col,
				v.source,
				fmt.Sprintf("'swarm loop' requires a list or range, got number. Use 'swarm loop range 1 %s' instead.", FormatValue(lit.Value)),
				fmt.Sprintf("Write: swarm loop range 1 %s ... end", FormatValue(lit.Value)),
			)
		case *StringExpr, *InterpStringExpr:
			line, col := ex.Iterable.Pos()
			return newError(
				"TypeError",
				line,
				col,
				v.source,
				"'swarm loop' requires a list or range, got text",
				"Iterate over a list like 'swarm loop xs ... end' or a range like 'swarm loop range 1 5 ... end'.",
			)
		}
	}

	outerScope := v.scope
	workerScope := v.pushScope()
	workerScope.isWorkerRoot = true
	workerScope.vars["it"] = v.inferIterableElemState(ex.Iterable)

	prevLoopDepth := v.loopDepth
	prevUnordered := v.unorderedIterDepth
	prevSwarmDepth := v.swarmDepth
	prevDirectInSwarm := v.directInSwarm
	prevWorkerAssigned := v.workerAssigned
	prevWorkerOuterScope := v.workerOuterScope
	prevReturnFunc := v.currentReturnFunc

	v.loopDepth++
	if v.inferExprTypeState(ex.Iterable).isUnorderedContainer() {
		v.unorderedIterDepth++
	} else {
		v.unorderedIterDepth = 0
	}
	v.swarmDepth++
	v.directInSwarm = true
	v.workerAssigned = nil
	v.workerOuterScope = outerScope
	v.currentReturnFunc = nil

	defer func() {
		v.loopDepth = prevLoopDepth
		v.unorderedIterDepth = prevUnordered
		v.swarmDepth = prevSwarmDepth
		v.directInSwarm = prevDirectInSwarm
		v.workerAssigned = prevWorkerAssigned
		v.workerOuterScope = prevWorkerOuterScope
		v.currentReturnFunc = prevReturnFunc
		v.popScope()
	}()

	if err := v.checkExpr(ex.Body); err != nil {
		return err
	}
	if err := v.checkNotCondition(ex.Body); err != nil {
		return err
	}
	if err := v.checkNotBareMapEntry(ex.Body); err != nil {
		return err
	}
	return nil
}

func (v *typeValidator) inferSwarmLoopTypeState(ex *SwarmLoopExpr) varTypeState {
	iterSt := v.inferExprTypeState(ex.Iterable)
	workerScope := v.pushScope()
	workerScope.isWorkerRoot = true
	workerScope.vars["it"] = v.inferIterableElemState(ex.Iterable)
	prevLoopDepth := v.loopDepth
	v.loopDepth++
	defer func() {
		v.loopDepth = prevLoopDepth
		v.popScope()
	}()

	bodySt := v.inferExprTypeState(ex.Body)

	outKind := "sequence"
	iterFromParam := false
	if !hasConcreteTypeInfo(iterSt) && v.exprDependsOnUnspecializedParam(ex.Iterable) {
		outKind = ""
		iterFromParam = true
	} else if iterSt.isGrid() {
		outKind = "grid"
	} else if iterSt.isUnorderedContainer() {
		outKind = "bag"
	}
	switch {
	case bodySt.exactRecord != "":
		return varTypeState{containerKind: outKind, listElemType: bodySt.exactRecord, fromParam: iterFromParam}
	case bodySt.unionName != "":
		return varTypeState{containerKind: outKind, listElemType: bodySt.unionName, fromParam: iterFromParam}
	case bodySt.exactBaseType != "":
		return varTypeState{containerKind: outKind, listElemType: bodySt.exactBaseType, listElemVariants: bodySt.knownVariants, fromParam: iterFromParam}
	default:
		return varTypeState{containerKind: outKind, listElemType: "any", fromParam: iterFromParam}
	}
}

func (v *typeValidator) checkInboxElementType(elemType string, valExpr Expr) error {
	return v.checkTypedElementValue(elemType, valExpr, "'put'", "inbox")
}

func (v *typeValidator) checkTypedElementValue(elemType string, valExpr Expr, actionLabel, containerLabel string) error {
	valSt := v.inferExprTypeState(valExpr)
	vLine, vCol := valExpr.Pos()
	if valSt.inboxElemType != "" {
		return newError("TypeError", vLine, vCol, v.source, fmt.Sprintf("Cannot %s inbox into %s of %s", actionLabel, containerLabel, elemType), fmt.Sprintf("Provide a value of type %q.", elemType))
	}
	if valSt.isMap() {
		want := "map<" + valSt.mapKeyType + "," + valSt.listElemType + ">"
		if elemType != want && elemType != "map" {
			return newError("TypeError", vLine, vCol, v.source, fmt.Sprintf("Cannot %s map of %s by %s into %s of %s", actionLabel, valSt.listElemType, valSt.mapKeyType, containerLabel, elemType), fmt.Sprintf("Provide a value of type %q.", elemType))
		}
		return nil
	}
	if valSt.listElemType != "" {
		wantNested := valSt.effectiveContainerKind() + "<" + valSt.listElemType + ">"
		if elemType != valSt.effectiveContainerKind() && elemType != wantNested {
			return newError("TypeError", vLine, vCol, v.source, fmt.Sprintf("Cannot %s %s of %s into %s of %s", actionLabel, valSt.effectiveContainerKind(), valSt.listElemType, containerLabel, elemType), fmt.Sprintf("Provide a value of type %q.", elemType))
		}
		return nil
	}
	if elemType == "number" || elemType == "text" {
		if valSt.exactRecord != "" {
			return newError("TypeError", vLine, vCol, v.source, fmt.Sprintf("Cannot %s %s into %s of %s", actionLabel, valSt.exactRecord, containerLabel, elemType), fmt.Sprintf("Provide a %s value.", elemType))
		}
		if valSt.exactBaseType != "" && valSt.exactBaseType != elemType {
			return newError("TypeError", vLine, vCol, v.source, fmt.Sprintf("Cannot %s %s into %s of %s", actionLabel, valSt.exactBaseType, containerLabel, elemType), fmt.Sprintf("Provide a %s value.", elemType))
		}
		if uVars := v.unionVariantsForTypeState(valSt); len(uVars) > 0 && !v.unionContainsOnlyBaseType(uVars, elemType) {
			return newError("TypeError", vLine, vCol, v.source, fmt.Sprintf("Cannot %s union value into %s of %s", actionLabel, containerLabel, elemType), fmt.Sprintf("Provide a %s value.", elemType))
		}
		return nil
	}
	if v.defs[elemType] != nil {
		if valSt.exactBaseType != "" || valSt.exactNonRecord || valSt.unionName != "" || (valSt.exactRecord != "" && valSt.exactRecord != elemType) {
			got := v.staticConcreteType(valSt)
			if got == "" {
				got = "incompatible value"
			}
			return newError("TypeError", vLine, vCol, v.source, fmt.Sprintf("Cannot %s %s into %s of %s", actionLabel, got, containerLabel, elemType), fmt.Sprintf("Pass a %s record instance created with '%s with ...'.", elemType, elemType))
		}
		return nil
	}
	if uVariants, isUnion := v.resolvedUnions[elemType]; isUnion {
		if litVar, isLit := v.resolveFallbackLiteralVariant(valExpr); isLit {
			if !v.variantCoveredByUnion(litVar, uVariants) {
				return newError("TypeError", vLine, vCol, v.source, fmt.Sprintf("Value %s is not valid for %s union %q", litVar.display(), containerLabel, elemType), fmt.Sprintf("Provide a valid member of union %s.", elemType))
			}
			return nil
		}
		if valSt.exactRecord != "" {
			recVar := resolvedUnionVariant{kind: variantRecord, recordName: valSt.exactRecord}
			if !v.variantCoveredByUnion(recVar, uVariants) {
				return newError("TypeError", vLine, vCol, v.source, fmt.Sprintf("Record %q is not a member of %s union %q", valSt.exactRecord, containerLabel, elemType), fmt.Sprintf("Provide a valid member of union %s.", elemType))
			}
			return nil
		}
		if len(valSt.knownVariants) > 0 {
			for _, kv := range valSt.knownVariants {
				if !v.variantCoveredByUnion(kv, uVariants) {
					return newError("TypeError", vLine, vCol, v.source, fmt.Sprintf("Value %s is not valid for %s union %q", kv.display(), containerLabel, elemType), fmt.Sprintf("Provide a valid member of union %s.", elemType))
				}
			}
			return nil
		}
		if valUnion := v.unionVariantsForTypeState(valSt); len(valUnion) > 0 {
			for _, vr := range valUnion {
				if !v.variantCoveredByUnion(vr, uVariants) {
					return newError("TypeError", vLine, vCol, v.source, fmt.Sprintf("Variant %s is not covered by %s union %q", vr.display(), containerLabel, elemType), fmt.Sprintf("Provide a valid member of union %s.", elemType))
				}
			}
			return nil
		}
		if valSt.exactBaseType != "" {
			baseVar := resolvedUnionVariant{kind: variantBaseType, baseType: valSt.exactBaseType}
			if !v.variantCoveredByUnion(baseVar, uVariants) {
				return newError("TypeError", vLine, vCol, v.source, fmt.Sprintf("Value of type %s is not guaranteed to belong to %s union %q", valSt.exactBaseType, containerLabel, elemType), fmt.Sprintf("Provide a valid member of union %s.", elemType))
			}
			return nil
		}
	}
	return nil
}
