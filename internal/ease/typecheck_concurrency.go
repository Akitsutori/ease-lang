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
	found := false
	walkStmts(stmts, func(st Stmt) bool {
		if _, ok := st.(*SpawnStmt); ok {
			found = true
			return false
		}
		return true
	}, func(e Expr) bool {
		if ex, ok := e.(*CallExpr); ok && ex.Module == "" && v.funcUsesSpawnVisited(ex.Callee, visited) {
			found = true
			return false
		}
		return true
	})
	return found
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
	forbidden := ""
	walkStmts(stmts, nil, func(e Expr) bool {
		ex, ok := e.(*CallExpr)
		if !ok {
			return true
		}
		if ex.Module == "" && ex.Callee == "ask" {
			forbidden = "ask"
			return false
		}
		if ex.Module == "" && ex.Callee == "sys_exit" {
			forbidden = "system:exit"
			return false
		}
		if ex.Module != "" {
			if mod, isMod := v.modules[ex.Module]; isMod && mod.origName == "system" && ex.Callee == "exit" {
				forbidden = "system:exit"
				return false
			}
		}
		if ex.Module == "" {
			if f := v.funcUsesSwarmForbiddenVisited(ex.Callee, visited); f != "" {
				forbidden = f
				return false
			}
		}
		return true
	})
	return forbidden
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
				fmt.Sprintf("'swarm over' requires a list or range, got number. Use 'swarm over range 1 %s' instead.", FormatValue(lit.Value)),
				fmt.Sprintf("Write: swarm over range 1 %s -> <expr>", FormatValue(lit.Value)),
			)
		case *StringExpr, *InterpStringExpr:
			line, col := ex.Iterable.Pos()
			return newError(
				"TypeError",
				line,
				col,
				v.source,
				"'swarm over' requires a list or range, got text",
				"Iterate over a list like 'swarm over xs -> <expr>' or a range like 'swarm over range 1 5 -> <expr>'.",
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
