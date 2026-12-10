package ease

import (
	"fmt"
	"sort"
	"strings"
)

func (v *typeValidator) stmtAlwaysReturnsExpr(stmts []Stmt) bool {
	if len(stmts) == 0 {
		return false
	}
	for _, s := range stmts {
		switch st := s.(type) {
		case *ReturnStmt:
			return true
		case *LoopStmt:
			if st.Iterable == nil {
				return true
			}
		}
	}
	last := stmts[len(stmts)-1]
	switch st := last.(type) {
	case *MatchStmt:
		if len(st.ElseBody) == 0 || !v.stmtAlwaysReturnsExpr(st.ElseBody) {
			return false
		}
		for _, arm := range st.Arms {
			if arm.Action != nil {
				if !v.stmtAlwaysReturnsExpr([]Stmt{arm.Action}) {
					return false
				}
			} else if !v.stmtAlwaysReturnsExpr(arm.Body) {
				return false
			}
		}
		return true
	case *CheckGuardStmt:
		if st.IsEffectBlock {
			return len(st.ElseBody) > 0 && v.stmtAlwaysReturnsExpr(st.Body) && v.stmtAlwaysReturnsExpr(st.ElseBody)
		}
		if len(st.ElseBody) > 0 {
			if !v.stmtAlwaysReturnsExpr(st.ElseBody) {
				return false
			}
			for _, r := range st.Rules {
				if r.Action == nil || !v.stmtAlwaysReturnsExpr([]Stmt{r.Action}) {
					return false
				}
			}
			return true
		}
		if len(st.Rules) >= 2 {
			for _, r := range st.Rules {
				if r.Action == nil || !v.stmtAlwaysReturnsExpr([]Stmt{r.Action}) {
					return false
				}
			}
			return true
		}
		return false
	default:
		return false
	}
}

func (v *typeValidator) findFirstReturn(stmts []Stmt) (int, int, bool) {
	for _, s := range stmts {
		switch st := s.(type) {
		case *ReturnStmt:
			return st.Line, st.Col, true
		case *CheckGuardStmt:
			if line, col, ok := v.findFirstReturn(st.Body); ok {
				return line, col, true
			}
			for _, r := range st.Rules {
				if r.Action != nil {
					if line, col, ok := v.findFirstReturn([]Stmt{r.Action}); ok {
						return line, col, true
					}
				}
			}
			if line, col, ok := v.findFirstReturn(st.ElseBody); ok {
				return line, col, true
			}
		case *LoopStmt:
			if line, col, ok := v.findFirstReturn(st.Body); ok {
				return line, col, true
			}
		case *TakeStmt:
			if line, col, ok := v.findFirstReturn(st.Body); ok {
				return line, col, true
			}
		case *MatchStmt:
			for _, arm := range st.Arms {
				if arm.Action != nil {
					if line, col, ok := v.findFirstReturn([]Stmt{arm.Action}); ok {
						return line, col, true
					}
				}
				if line, col, ok := v.findFirstReturn(arm.Body); ok {
					return line, col, true
				}
			}
			if line, col, ok := v.findFirstReturn(st.ElseBody); ok {
				return line, col, true
			}
		}
	}
	return 0, 0, false
}

// checkFuncReturnConsistency ensures functions that return a value via `-> <expr>`
// return a value on every execution path (while functions without `->` are `void` procedures).
func (v *typeValidator) checkFuncReturnConsistency(fn *FuncDecl, fnScope *typeScope) error {
	if fn == nil {
		return nil
	}
	if !stmtsHaveReturn(fn.Body) {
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
		return nil
	}
	if fn.ReturnType == "" && !v.allowInternalBuiltins {
		line, col, hasRet := v.findFirstReturn(fn.Body)
		if !hasRet {
			line, col = fn.Pos()
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Procedure '%s' returns a value without declaring 'returns <type>'", fn.Name),
			fmt.Sprintf("Add 'returns <type>' to 'to %s' for a value function, or remove '-> <value>' for a void procedure.", fn.Name),
		)
	}
	if v.stmtAlwaysReturnsExpr(fn.Body) {
		return nil
	}
	if fnScope != nil {
		names := make([]string, 0, len(fnScope.vars))
		for name := range fnScope.vars {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			st := fnScope.vars[name]
			if st.hasRemainingTracking && len(st.remainingVariants) == 0 {
				return nil
			}
		}
		for _, name := range names {
			st := fnScope.vars[name]
			if st.hasRemainingTracking && len(st.remainingVariants) > 0 {
				label := st.unionName
				if label == "" {
					label = st.inlineUnionLabel
				}
				missingLabels := make([]string, len(st.remainingVariants))
				for i, mv := range st.remainingVariants {
					missingLabels[i] = mv.display()
				}
				missingText := strings.Join(missingLabels, ", ")
				caseWord := "Missing case"
				branchWord := "a branch"
				if len(missingLabels) > 1 {
					caseWord = "Missing cases"
					branchWord = "branches"
				}
				line, col, hasRet := v.findFirstReturn(fn.Body)
				if !hasRet {
					line, col = fn.Pos()
				}
				return newError(
					"TypeError",
					line,
					col,
					v.source,
					fmt.Sprintf("Non-exhaustive if on '%s' (%s: %s)", label, caseWord, missingText),
					fmt.Sprintf("Add %s for %s or add a final '-> ...' fallback.", branchWord, missingText),
				)
			}
		}
	}
	line, col, hasRet := v.findFirstReturn(fn.Body)
	if !hasRet {
		line, col = fn.Pos()
	}
	return newError(
		"TypeError",
		line,
		col,
		v.source,
		fmt.Sprintf("Function '%s' returns a value on some paths via '->' but can finish without returning a value", fn.Name),
		"Ensure every execution path in the function ends with '-> <value>'.",
	)
}

type typeValidator struct {
	source                 string
	known                  map[string]typeDefInfo
	defs                   map[string]*DefDecl
	unions                 map[string]*UnionDecl
	consts                 map[string]int
	constExprs             map[string]Expr
	funcNames              map[string]int
	funcDecls              map[string]*FuncDecl
	modules                map[string]modTypeInfo
	resolvedUnions         map[string][]resolvedUnionVariant
	globalScope            *typeScope
	scope                  *typeScope
	allowInternalBuiltins  bool
	allowTrailingValueExpr bool
	isTopLevelBody         bool
	inTopLevelStmt         bool
	inTrailingReplExpr     bool
	isFuncBodyTop          bool
	inFinalFuncStmt        bool
	spawnFuncCache         map[string]bool
	activeCallSpecs        map[string]bool
	verifiedCallSpecs      map[string]bool
	activeReturnInfer      map[string]bool
	callSpecDepth          int
	currentReturnFunc      *FuncDecl
	inSpecializedCall      bool
	inErrorTestExpr        bool
	inErrorBlock           bool
	inTestBlock            bool
	inStepBlock            bool
	currentStepTitle       string
	stepBoundVars          map[string]string
	stepCurrentVars        map[string]bool
	loopDepth              int
	unorderedIterDepth     int
	swarmDepth             int
	directInSwarm          bool
	workerAssigned         map[string]bool
	workerOuterScope       *typeScope
}

func (v *typeValidator) checkStmts(stmts []Stmt, inFunction bool) error {
	wasTop := v.isTopLevelBody
	wasFuncTop := v.isFuncBodyTop
	v.isTopLevelBody = false
	v.isFuncBodyTop = false
	for i, s := range stmts {
		prevInTopStmt := v.inTopLevelStmt
		prevTrailing := v.inTrailingReplExpr
		prevFinalFunc := v.inFinalFuncStmt
		v.inTopLevelStmt = wasTop && !inFunction && !v.inTestBlock && !v.inStepBlock
		v.inTrailingReplExpr = wasTop && v.allowTrailingValueExpr && i == len(stmts)-1
		v.inFinalFuncStmt = wasFuncTop && i == len(stmts)-1
		var err error
		switch st := s.(type) {
		case *CheckGuardStmt:
			err = v.checkCheckGuardStmt(st, inFunction)
			if err == nil && v.callSpecDepth > 0 && v.checkGuardAlwaysExitsStatically(st, inFunction) {
				v.inTopLevelStmt = prevInTopStmt
				return nil
			}
		default:
			err = v.checkStmt(s, inFunction)
		}
		v.inTrailingReplExpr = prevTrailing
		v.inFinalFuncStmt = prevFinalFunc
		v.inTopLevelStmt = prevInTopStmt
		if err != nil {
			return err
		}
	}
	return nil
}

func hasLoopExit(stmts []Stmt, inFunction, directLoop bool) bool {
	for _, s := range stmts {
		switch st := s.(type) {
		case *LoopStopStmt:
			if directLoop {
				return true
			}
		case *VoidReturnStmt:
			if inFunction {
				return true
			}
		case *ReturnStmt:
			if inFunction {
				return true
			}
		case *CheckGuardStmt:
			if hasLoopExit(st.Body, inFunction, directLoop) {
				return true
			}
			for _, r := range st.Rules {
				if r.Action == nil {
					continue
				}
				if hasLoopExit([]Stmt{r.Action}, inFunction, directLoop) {
					return true
				}
			}
			if hasLoopExit(st.ElseBody, inFunction, directLoop) {
				return true
			}
		case *LoopStmt:
			if inFunction && hasLoopExit(st.Body, inFunction, false) {
				return true
			}
		case *TakeStmt:
			if inFunction && hasLoopExit(st.Body, inFunction, false) {
				return true
			}
		case *MatchStmt:
			for _, arm := range st.Arms {
				if arm.Action == nil {
					continue
				}
				if _, isStop := arm.Action.(*LoopStopStmt); isStop && directLoop {
					return true
				}
				if _, isVoidRet := arm.Action.(*VoidReturnStmt); isVoidRet && inFunction {
					return true
				}
				if _, isExpr := arm.Action.(*ExprStmt); isExpr && inFunction {
					return true
				}
				if hasLoopExit([]Stmt{arm.Action}, inFunction, directLoop) {
					return true
				}
			}
			if hasLoopExit(st.ElseBody, inFunction, directLoop) {
				return true
			}
		}
	}
	return false
}

func (v *typeValidator) checkStmt(s Stmt, inFunction bool) error {
	switch st := s.(type) {
	case *ConstDeclStmt:
		if !inFunction && !v.inErrorTestExpr && v.consts[st.Name] != 0 {
			return nil
		}
		if err := v.checkNameNotCallable(st.Name, st.Line, st.Col, "constant"); err != nil {
			return err
		}
		if err := v.checkExpr(st.Value); err != nil {
			return err
		}
		if err := v.checkNotCondition(st.Value); err != nil {
			return err
		}
		if err := v.checkNotBareMapEntry(st.Value); err != nil {
			return err
		}
		if err := v.checkNotVoidValue(st.Value); err != nil {
			if ee, ok := err.(*EaseError); ok && !strings.Contains(ee.Hint, "multi-line") {
				ee.Hint += " Use a multi-line 'if <cond> ... end' block without '->' for void side effects."
			}
			return err
		}
		valSt := v.inferExprTypeState(st.Value)
		valSt.isParam = false
		if !hasConcreteTypeInfo(valSt) && v.exprDependsOnUnspecializedParam(st.Value) {
			valSt.fromParam = true
		}
		v.setVarInCurrentOrExisting(st.Name, valSt)
		return nil

	case *AssignStmt:
		if v.inStepBlock {
			if prevStep, boundEarlier := v.stepBoundVars[st.Name]; boundEarlier {
				return newError(
					"TypeError",
					st.Line,
					st.Col,
					v.source,
					fmt.Sprintf("Cannot reassign variable %q bound in earlier step %q", st.Name, prevStep),
					"Each step must bind unique names so steps stay self-contained and safe to reorder (e.g. 'go_rep', 'git_rep').",
				)
			}
			if v.scope == v.globalScope && v.stepCurrentVars != nil {
				v.stepCurrentVars[st.Name] = true
			}
		}
		if err := v.checkNameNotCallable(st.Name, st.Line, st.Col, "variable"); err != nil {
			return err
		}
		if !v.inErrorTestExpr {
			if cur, ok := v.lookupVar(st.Name); ok && cur.isParam {
				return newError(
					"TypeError",
					st.Line,
					st.Col,
					v.source,
					fmt.Sprintf("Cannot reassign function parameter %q", st.Name),
					fmt.Sprintf("Parameters are read-only inputs; bind a new local variable name (e.g. 'next_%s = ...') instead.", st.Name),
				)
			}
		}
		if err := v.checkExpr(st.Value); err != nil {
			return err
		}
		if err := v.checkNotCondition(st.Value); err != nil {
			return err
		}
		if err := v.checkNotBareMapEntry(st.Value); err != nil {
			return err
		}
		if err := v.checkNotVoidValue(st.Value); err != nil {
			if ee, ok := err.(*EaseError); ok && !strings.Contains(ee.Hint, "multi-line") {
				ee.Hint += " Use a multi-line 'if <cond> ... end' block without '->' for void side effects."
			}
			return err
		}
		valSt := v.inferExprTypeState(st.Value)
		valSt.isParam = false
		if !hasConcreteTypeInfo(valSt) && v.exprDependsOnUnspecializedParam(st.Value) {
			valSt.fromParam = true
		}
		v.setVarInCurrentOrExisting(st.Name, valSt)
		return nil

	case *SayStmt:
		if err := v.checkExpr(st.Value); err != nil {
			return err
		}
		if err := v.checkNotCondition(st.Value); err != nil {
			return err
		}
		if err := v.checkNotBareMapEntry(st.Value); err != nil {
			return err
		}
		if err := v.checkNotVoidValue(st.Value); err != nil {
			if ee, ok := err.(*EaseError); ok && !strings.Contains(ee.Hint, "multi-line") {
				ee.Hint += " Use a multi-line 'if <cond> ... end' block without '->' for void side effects."
			}
			return err
		}
		return nil

	case *ExprStmt:
		if err := v.checkExpr(st.Expression); err != nil {
			return err
		}
		if v.inErrorTestExpr {
			return nil
		}
		if err := v.checkNotStandaloneCondition(st.Expression); err != nil {
			return err
		}
		if v.isEffectfulExprStmt(st.Expression) {
			if v.inTopLevelStmt && !v.allowTrailingValueExpr {
				if name, isVoid := v.voidBuiltinCallName(st.Expression); isVoid && (name == "save" || name == "put" || name == "close") {
					line, col := st.Pos()
					return newError(
						"TypeError",
						line,
						col,
						v.source,
						fmt.Sprintf("Top-level '%s' statement is not allowed", name),
						fmt.Sprintf("Move '%s' inside a 'to ... end' procedure or 'step \"...\" ... end' runbook.", name),
					)
				}
			}
			return nil
		}
		if v.inTrailingReplExpr {
			return nil
		}
		return v.unusedExprStmtError(st.Expression)

	case *LoopStopStmt:
		if v.directInSwarm {
			return newError(
				"TypeError",
				st.Line,
				st.Col,
				v.source,
				"'-> stop' cannot be used inside 'swarm for each in'",
				"Use 'if <cond> -> <value>' to return early from a 'swarm for each in' iteration.",
			)
		}
		if v.loopDepth == 0 {
			return newError(
				"TypeError",
				st.Line,
				st.Col,
				v.source,
				"'-> stop' can only be used inside a 'loop', 'for each in', or 'take' block",
				"Use 'if <cond> -> stop' inside a loop, or 'if <cond> -> end' to exit a void 'to' procedure.",
			)
		}
		return nil

	case *VoidReturnStmt:
		if v.swarmDepth > 0 {
			return newError(
				"TypeError",
				st.Line,
				st.Col,
				v.source,
				"'-> end' cannot be used inside 'swarm for each in'",
				"Use 'if <cond> -> <value>' to return early from a 'swarm for each in' iteration.",
			)
		}
		if !inFunction {
			return newError(
				"TypeError",
				st.Line,
				st.Col,
				v.source,
				"'-> end' can only be used inside a void 'to' procedure",
				"Use 'if <cond> -> end' inside a void 'to' procedure, or '-> stop' inside a loop.",
			)
		}
		if v.currentReturnFunc != nil && (v.currentReturnFunc.ReturnType != "" || stmtsHaveReturn(v.currentReturnFunc.Body)) {
			return newError(
				"TypeError",
				st.Line,
				st.Col,
				v.source,
				fmt.Sprintf("Cannot use '-> end' inside value-returning function '%s'", v.currentReturnFunc.Name),
				"Value-returning functions must exit with '-> <expr>' on all paths.",
			)
		}
		return nil

	case *ReturnStmt:
		if !inFunction && !v.inErrorTestExpr {
			hint := "Return values with '-> <value>' only inside 'to' functions or 'swarm loop'."
			if v.inStepBlock {
				hint = "'step' blocks export top-level assignments directly without '->'."
			}
			return newError(
				"TypeError",
				st.Line,
				st.Col,
				v.source,
				"Cannot use '-> <value>' at top level",
				hint,
			)
		}
		if err := v.checkExpr(st.Value); err != nil {
			return err
		}
		if err := v.checkNotCondition(st.Value); err != nil {
			return err
		}
		if err := v.checkNotBareMapEntry(st.Value); err != nil {
			return err
		}
		if err := v.checkNotVoidValue(st.Value); err != nil {
			if ee, ok := err.(*EaseError); ok && !strings.Contains(ee.Hint, "multi-line") {
				ee.Hint += " Use a multi-line 'if <cond> ... end' block without '->' for void side effects."
			}
			return err
		}
		if v.currentReturnFunc != nil && v.currentReturnFunc.ReturnType != "" && !v.inErrorTestExpr {
			return v.checkReturnValueConforms(v.currentReturnFunc, st.Value, st.Line, st.Col)
		}
		return nil

	case *LoopStmt:
		if st.Iterable != nil {
			if err := v.checkExpr(st.Iterable); err != nil {
				return err
			}
			if err := v.checkNotCondition(st.Iterable); err != nil {
				return err
			}
			if !v.inErrorTestExpr {
				switch lit := st.Iterable.(type) {
				case *NumberExpr:
					return newError(
						"TypeError",
						lit.Line,
						lit.Col,
						v.source,
						fmt.Sprintf("'loop' requires a list or range, got number. Use 'loop range 1 %s' instead.", FormatValue(lit.Value)),
						fmt.Sprintf("Write: loop range 1 %s ... end", FormatValue(lit.Value)),
					)
				case *StringExpr, *InterpStringExpr:
					line, col := st.Iterable.Pos()
					return newError(
						"TypeError",
						line,
						col,
						v.source,
						"'loop' requires a list or range, got text",
						"Iterate over a list like 'loop xs ... end' or a range like 'loop range 1 5 ... end'.",
					)
				}
			}
		} else if !v.inErrorTestExpr && !hasLoopExit(st.Body, inFunction, true) {
			return newError(
				"TypeError",
				st.Line,
				st.Col,
				v.source,
				"Infinite 'loop' has no exit condition",
				"Add an 'if <condition> -> stop' guard inside the loop to exit cleanly.",
			)
		}
		loopScope := v.pushScope()
		prevUnordered := v.unorderedIterDepth
		if st.Iterable != nil {
			iterSt := v.inferExprTypeState(st.Iterable)
			loopScope.vars["it"] = v.inferIterableElemState(st.Iterable)
			if iterSt.isUnorderedContainer() {
				v.unorderedIterDepth++
			} else {
				v.unorderedIterDepth = 0
			}
		} else {
			v.unorderedIterDepth = 0
		}
		prevDirectInSwarm := v.directInSwarm
		v.directInSwarm = false
		v.loopDepth++
		err := v.checkStmts(st.Body, inFunction)
		v.loopDepth--
		v.unorderedIterDepth = prevUnordered
		v.directInSwarm = prevDirectInSwarm
		v.popScope()
		return err

	case *CheckGuardStmt:
		return v.checkCheckGuardStmt(st, inFunction)

	case *MatchStmt:
		return v.checkMatchStmt(st, inFunction)

	case *SpawnStmt:
		if v.swarmDepth > 0 && !v.inErrorTestExpr {
			return newError(
				"TypeError",
				st.Line,
				st.Col,
				v.source,
				"'spawn' cannot be used inside 'swarm loop'; 'swarm loop' already runs iterations in parallel",
				"Move 'spawn' outside 'swarm loop' or use top-level inbox pipelines.",
			)
		}
		return v.checkExpr(st.Call)

	case *TakeStmt:
		if err := v.checkExpr(st.Inbox); err != nil {
			return err
		}
		if err := v.checkNotCondition(st.Inbox); err != nil {
			return err
		}
		inSt := v.inferExprTypeState(st.Inbox)
		if !v.inErrorTestExpr && inSt.inboxElemType == "" {
			if inSt.exactRecord != "" || inSt.exactNonRecord || inSt.unionName != "" || inSt.listElemType != "" || inSt.exactBaseType != "" {
				return newError(
					"TypeError",
					st.Line,
					st.Col,
					v.source,
					"'take' requires an inbox",
					"Create an inbox with 'ch = inbox of <type>' and pass it to 'take ch ... end'.",
				)
			}
		}
		takeScope := v.pushScope()
		if inSt.inboxElemType != "" {
			takeScope.vars["it"] = v.typeStateFromName(inSt.inboxElemType)
		}
		prevDirectInSwarm := v.directInSwarm
		v.directInSwarm = false
		v.loopDepth++
		err := v.checkStmts(st.Body, inFunction)
		v.loopDepth--
		v.directInSwarm = prevDirectInSwarm
		v.popScope()
		return err

	case *CheckIsStmt:
		if err := v.checkExpr(st.Actual); err != nil {
			return err
		}
		if err := v.checkExpr(st.Expected); err != nil {
			return err
		}
		v.applyCondNarrowing(v.scope, &BinaryExpr{
			Line: st.Line, Col: st.Col,
			Left:  st.Actual,
			Op:    "is",
			Right: st.Expected,
		}, true)
		return nil

	case *CheckIsNotStmt:
		if err := v.checkExpr(st.Actual); err != nil {
			return err
		}
		return v.checkExpr(st.Unexpected)

	case *CheckCondStmt:
		if err := v.checkExpr(st.Condition); err != nil {
			return err
		}
		return v.checkMustBeCondition(st.Condition, "expect")

	case *CheckIsErrorStmt:
		if v.inStepBlock {
			return newError(
				"TypeError",
				st.Line,
				st.Col,
				v.source,
				"'expect ... is [not] error' cannot be used inside a 'step' block",
				"'expect ... is [not] error' is only for 'test' blocks; in 'step' blocks, handle expected failures explicitly via domain values (e.g. 'rep.code', 'load ... or \"\"') or let unexpected runtime errors fail fast.",
			)
		}
		prevErrTest := v.inErrorTestExpr
		v.inErrorTestExpr = true
		err := v.checkExpr(st.Expression)
		v.inErrorTestExpr = prevErrTest
		return err

	case *StepBlock:
		if inFunction || v.inTestBlock || v.inStepBlock {
			return newError(
				"TypeError",
				st.Line,
				st.Col,
				v.source,
				"Nested 'step' blocks are not allowed inside functions or other blocks",
				"Place 'step ... end' blocks only at the top level of the script.",
			)
		}
		if len(st.Body) == 0 {
			return newError(
				"TypeError",
				st.Line,
				st.Col,
				v.source,
				fmt.Sprintf("Step %q has an empty body", st.Title),
				"Add statements or 'expect' checks inside the 'step' block.",
			)
		}
		if v.stepBoundVars == nil {
			v.stepBoundVars = make(map[string]string)
		}
		prevInStep := v.inStepBlock
		prevTitle := v.currentStepTitle
		prevCurVars := v.stepCurrentVars
		v.inStepBlock = true
		v.currentStepTitle = st.Title
		v.stepCurrentVars = make(map[string]bool)
		err := v.checkStmts(st.Body, false)
		if err == nil {
			for name := range v.stepCurrentVars {
				v.stepBoundVars[name] = st.Title
			}
		}
		v.inStepBlock = prevInStep
		v.currentStepTitle = prevTitle
		v.stepCurrentVars = prevCurVars
		return err
	}
	return nil
}

func (v *typeValidator) checkMustBeCondition(cond Expr, ctx string) error {
	if v.inErrorTestExpr || cond == nil || isConditionExpr(cond) {
		return nil
	}
	line, col := cond.Pos()
	gotLabel := v.staticConcreteType(v.inferExprTypeState(cond))
	if gotLabel == "" {
		gotLabel = "value"
	}
	hint := "Ease has no truthiness; write an explicit comparison using 'is', 'is not', '<', '>', or 'contains'."
	if _, isCast := cond.(*CastExpr); isCast {
		hint = "Ease has no truthiness and 'as' returns a converted value, not a condition. Write e.g. 'n = raw as number or 0' and check 'n > 0'."
	}
	return newError(
		"TypeError",
		line,
		col,
		v.source,
		fmt.Sprintf("'%s' requires a condition (e.g. 'x > 0' or 'x is ...'), got %s", ctx, gotLabel),
		hint,
	)
}

func (v *typeValidator) evalStaticTypeCheckCond(cond Expr) (bool, bool) {
	if cond == nil {
		return false, false
	}
	switch c := cond.(type) {
	case *UnaryExpr:
		if c.Op == "not" {
			if known, res := v.evalStaticTypeCheckCond(c.Right); known {
				return true, !res
			}
		}
	case *TypeCheckExpr:
		targetSt := v.inferExprTypeState(c.Target)
		if !hasConcreteTypeInfo(targetSt) {
			return false, false
		}
		var matched bool
		var decided bool
		switch c.TypeName {
		case "grid", "sequence", "set", "bag", "map":
			if targetSt.listElemType != "" || targetSt.isMap() {
				matched = targetSt.effectiveContainerKind() == c.TypeName
				decided = true
			} else if targetSt.exactBaseType != "" || targetSt.exactRecord != "" || targetSt.inboxElemType != "" {
				matched = false
				decided = true
			}
		case "text", "number":
			if targetSt.exactBaseType != "" {
				matched = targetSt.exactBaseType == c.TypeName
				decided = true
			} else if targetSt.exactRecord != "" || targetSt.listElemType != "" || targetSt.isMap() || targetSt.inboxElemType != "" {
				matched = false
				decided = true
			}
		case "list":
			if targetSt.listElemType != "" {
				matched = true
				decided = true
			} else if targetSt.exactBaseType != "" || targetSt.exactRecord != "" || targetSt.isMap() || targetSt.inboxElemType != "" {
				matched = false
				decided = true
			}
		}
		if decided {
			if c.Negated {
				matched = !matched
			}
			return true, matched
		}
	}
	return false, false
}

func (v *typeValidator) checkGuardAlwaysExitsStatically(st *CheckGuardStmt, inFunction bool) bool {
	if st.IsEffectBlock {
		if known, res := v.evalStaticTypeCheckCond(st.Cond); known {
			if res {
				return v.stmtAlwaysExitsBlock(st.Body, inFunction)
			}
			return len(st.ElseBody) > 0 && v.stmtAlwaysExitsBlock(st.ElseBody, inFunction)
		}
		return false
	}
	for _, r := range st.Rules {
		if known, res := v.evalStaticTypeCheckCond(r.Cond); known && res {
			return v.stmtAlwaysExitsStmt(r.Action, inFunction)
		}
	}
	return false
}

func (v *typeValidator) checkCheckGuardStmt(st *CheckGuardStmt, inFunction bool) error {
	if st.IsEffectBlock {
		if err := v.checkExpr(st.Cond); err != nil {
			return err
		}
		if err := v.checkMustBeCondition(st.Cond, "if"); err != nil {
			return err
		}
		if v.callSpecDepth > 0 {
			if known, res := v.evalStaticTypeCheckCond(st.Cond); known {
				if res {
					bodyScope := v.pushScope()
					v.applyCondNarrowing(bodyScope, st.Cond, true)
					err := v.checkStmts(st.Body, inFunction)
					v.popScope()
					return err
				}
				if len(st.ElseBody) > 0 {
					elseScope := v.pushScope()
					v.applyCondNarrowing(elseScope, st.Cond, false)
					err := v.checkStmts(st.ElseBody, inFunction)
					v.popScope()
					return err
				}
				return nil
			}
		}
		bodyScope := v.pushScope()
		v.applyCondNarrowing(bodyScope, st.Cond, true)
		err := v.checkStmts(st.Body, inFunction)
		v.popScope()
		if err != nil {
			return err
		}
		if len(st.ElseBody) > 0 {
			elseScope := v.pushScope()
			v.applyCondNarrowing(elseScope, st.Cond, false)
			err := v.checkStmts(st.ElseBody, inFunction)
			v.popScope()
			if err != nil {
				return err
			}
		} else if v.stmtAlwaysExitsBlock(st.Body, inFunction) {
			v.applyCondNarrowing(v.scope, st.Cond, false)
		}
		return nil
	}

	inCheckScope := v.pushScope()
	for _, r := range st.Rules {
		if err := v.checkExpr(r.Cond); err != nil {
			v.popScope()
			return err
		}
		if err := v.checkMustBeCondition(r.Cond, "if"); err != nil {
			v.popScope()
			return err
		}
		if r.Action != nil {
			if v.callSpecDepth > 0 {
				if known, res := v.evalStaticTypeCheckCond(r.Cond); known && !res {
					continue
				}
			}
			actionScope := v.pushScope()
			v.applyCondNarrowing(actionScope, r.Cond, true)
			err := v.checkStmt(r.Action, inFunction)
			v.popScope()
			if err != nil {
				v.popScope()
				return err
			}
			if v.callSpecDepth > 0 {
				if known, res := v.evalStaticTypeCheckCond(r.Cond); known && res && v.stmtAlwaysExitsStmt(r.Action, inFunction) {
					v.popScope()
					return nil
				}
			}
			v.applyCondNarrowing(inCheckScope, r.Cond, false)
		}
	}

	if len(st.ElseBody) > 0 {
		if err := v.checkStmts(st.ElseBody, inFunction); err != nil {
			v.popScope()
			return err
		}
	}
	v.popScope()

	// Narrow post-check outer scope when early-exiting guards rule out cases.
	if len(st.ElseBody) == 0 {
		for _, r := range st.Rules {
			if v.stmtAlwaysExitsStmt(r.Action, inFunction) {
				v.applyCondNarrowing(v.scope, r.Cond, false)
			}
		}
	}

	return nil
}

func (v *typeValidator) stmtAlwaysExitsStmt(s Stmt, inFunction bool) bool {
	if s == nil {
		return false
	}
	switch s.(type) {
	case *ReturnStmt:
		return inFunction
	case *VoidReturnStmt:
		return inFunction
	case *LoopStopStmt:
		return v.loopDepth > 0
	default:
		return false
	}
}

func (v *typeValidator) stmtAlwaysExitsBlock(stmts []Stmt, inFunction bool) bool {
	if inFunction && v.stmtAlwaysReturnsExpr(stmts) {
		return true
	}
	if v.loopDepth > 0 {
		for _, s := range stmts {
			if _, isStop := s.(*LoopStopStmt); isStop {
				return true
			}
			if _, isVoidRet := s.(*VoidReturnStmt); isVoidRet && inFunction {
				return true
			}
		}
	}
	return false
}

func (v *typeValidator) subtractRemainingVariants(next *varTypeState, removed []resolvedUnionVariant) bool {
	if len(removed) == 0 {
		return false
	}
	if !next.hasRemainingTracking {
		var base []resolvedUnionVariant
		if next.unionName != "" {
			base = v.resolvedUnions[next.unionName]
		} else if len(next.inlineUnionVariants) > 0 {
			base = next.inlineUnionVariants
		}
		if len(base) == 0 {
			return false
		}
		next.remainingVariants = append([]resolvedUnionVariant(nil), base...)
		next.hasRemainingTracking = true
	}

	coveredKeys := make(map[string]bool, len(removed))
	coveredText := false
	coveredNumber := false
	for _, rv := range removed {
		coveredKeys[rv.key()] = true
		if rv.kind == variantBaseType {
			switch rv.baseType {
			case "text":
				coveredText = true
			case "number":
				coveredNumber = true
			}
		}
	}

	var kept []resolvedUnionVariant
	for _, vr := range next.remainingVariants {
		if coveredKeys[vr.key()] {
			continue
		}
		if vr.kind == variantStringLit && coveredText {
			continue
		}
		if vr.kind == variantNumberLit && coveredNumber {
			continue
		}
		kept = append(kept, vr)
	}
	next.remainingVariants = kept

	// Rest-narrowing when remaining variants uniquely determine a record or base scalar type.
	if len(kept) == 1 && kept[0].kind == variantRecord {
		next.exactRecord = kept[0].recordName
		next.exactNonRecord = false
		next.exactBaseType = ""
	} else if len(kept) > 0 {
		allText := true
		allNumber := true
		for _, vr := range kept {
			if (vr.kind != variantBaseType || vr.baseType != "text") && vr.kind != variantStringLit {
				allText = false
			}
			if (vr.kind != variantBaseType || vr.baseType != "number") && vr.kind != variantNumberLit {
				allNumber = false
			}
		}
		if allText {
			next.exactRecord = ""
			next.exactNonRecord = true
			next.exactBaseType = "text"
		} else if allNumber {
			next.exactRecord = ""
			next.exactNonRecord = true
			next.exactBaseType = "number"
		}
	}
	return true
}

func (v *typeValidator) applyCondNarrowing(scope *typeScope, cond Expr, truthy bool) {
	if cond == nil {
		return
	}
	switch c := cond.(type) {
	case *UnaryExpr:
		if c.Op == "not" {
			v.applyCondNarrowing(scope, c.Right, !truthy)
		}
	case *BinaryExpr:
		switch c.Op {
		case "and":
			if truthy {
				v.applyCondNarrowing(scope, c.Left, true)
				v.applyCondNarrowing(scope, c.Right, true)
			}
		case "or":
			if !truthy {
				v.applyCondNarrowing(scope, c.Left, false)
				v.applyCondNarrowing(scope, c.Right, false)
			}
		case "is", "is not", "is-not":
			effective := truthy
			if c.Op == "is not" || c.Op == "is-not" {
				effective = !truthy
			}
			id, ok := c.Left.(*IdentExpr)
			if !ok {
				return
			}
			cur, _ := v.lookupVar(id.Name)
			next := cur.clone()
			updated := false

			switch rhs := c.Right.(type) {
			case *IdentExpr:
				if v.defs[rhs.Name] != nil {
					if effective {
						next.exactRecord = rhs.Name
						next.exactNonRecord = false
					} else {
						if next.exactRecord == rhs.Name {
							next.exactRecord = ""
						}
						if next.excludedRecords == nil {
							next.excludedRecords = make(map[string]bool)
						}
						next.excludedRecords[rhs.Name] = true
					}
					updated = true
				} else if uVars, isU := v.resolvedUnions[rhs.Name]; isU {
					if effective {
						next.unionName = rhs.Name
						hasRec := false
						for _, uv := range uVars {
							if uv.kind == variantRecord {
								hasRec = true
								break
							}
						}
						if !hasRec {
							next.exactRecord = ""
							next.exactNonRecord = true
						}
						updated = true
					}
				}
			case *FieldExpr:
				if modId, ok := rhs.Target.(*IdentExpr); ok {
					if _, isMod := v.modules[modId.Name]; isMod {
						qual := modId.Name + "." + rhs.Field
						if v.defs[qual] != nil {
							if effective {
								next.exactRecord = qual
								next.exactNonRecord = false
							} else {
								if next.exactRecord == qual {
									next.exactRecord = ""
								}
								if next.excludedRecords == nil {
									next.excludedRecords = make(map[string]bool)
								}
								next.excludedRecords[qual] = true
							}
							updated = true
						} else if uVars, isU := v.resolvedUnions[qual]; isU {
							if effective {
								next.unionName = qual
								hasRec := false
								for _, uv := range uVars {
									if uv.kind == variantRecord {
										hasRec = true
										break
									}
								}
								if !hasRec {
									next.exactRecord = ""
									next.exactNonRecord = true
								}
								updated = true
							}
						}
					}
				}
			case *StringExpr, *NumberExpr, *UnaryExpr:
				if effective {
					if matched, ok := v.exprToPatternVariants(c.Right); ok && len(matched) > 0 {
						next.exactRecord = ""
						next.exactNonRecord = true
						next.knownVariants = matched
						switch matched[0].kind {
						case variantStringLit:
							next.exactBaseType = "text"
						case variantNumberLit:
							next.exactBaseType = "number"
						}
						updated = true
					}
				}
			}

			if !effective {
				if removed, ok := v.exprToPatternVariants(c.Right); ok {
					if v.subtractRemainingVariants(&next, removed) {
						updated = true
					}
				}
			}
			if updated {
				scope.vars[id.Name] = next
			}
		}
	case *TypeCheckExpr:
		effective := truthy
		if c.Negated {
			effective = !truthy
		}
		if id, ok := c.Target.(*IdentExpr); ok {
			cur, _ := v.lookupVar(id.Name)
			next := cur.clone()
			if effective && (c.TypeName == "text" || c.TypeName == "number" || c.TypeName == "list" || c.TypeName == "grid" || c.TypeName == "sequence" || c.TypeName == "set" || c.TypeName == "bag" || c.TypeName == "map") {
				next.exactRecord = ""
				next.exactNonRecord = true
				next.unionName = ""
				if c.TypeName == "text" || c.TypeName == "number" {
					next.exactBaseType = c.TypeName
					next.listElemType = ""
					next.containerKind = ""
				} else {
					next.exactBaseType = ""
					if c.TypeName != "list" {
						next.containerKind = c.TypeName
						if next.listElemType == "" {
							next.listElemType = "any"
						}
						if c.TypeName == "map" && next.mapKeyType == "" {
							next.mapKeyType = "any"
						}
					}
				}
				scope.vars[id.Name] = next
			} else if !effective && (c.TypeName == "text" || c.TypeName == "number") {
				if v.subtractRemainingVariants(&next, []resolvedUnionVariant{{kind: variantBaseType, baseType: c.TypeName}}) {
					scope.vars[id.Name] = next
				}
			}
		}
	}
}

func (v *typeValidator) isEffectfulExprStmt(e Expr) bool {
	_, isVoid := v.voidBuiltinCallName(e)
	return isVoid
}

func (v *typeValidator) unusedExprStmtError(e Expr) error {
	line, col := e.Pos()
	if ce, ok := e.(*CallExpr); ok {
		callee := ce.Callee
		if ce.Module != "" {
			callee = ce.Module + ":" + ce.Callee
		}
		hint := fmt.Sprintf("Assign the result to a variable (e.g. 'res = %s ...') or return it with '->'.", callee)
		if v.inTestBlock {
			hint = "Prefix test assertions with 'expect', e.g. 'expect x is 5'."
		} else if v.inFinalFuncStmt {
			hint = fmt.Sprintf("To return this value from the function, prefix the final line with '-> %s ...', or assign it to a variable (e.g. 'res = %s ...').", callee, callee)
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Return value of '%s' is unused", callee),
			hint,
		)
	}
	hint := "Use '-> <expr>' to return this value, or assign it to a variable with 'name = <expr>'."
	if v.inTestBlock {
		hint = "Prefix test assertions with 'expect', e.g. 'expect x is 5'."
	} else if v.inFinalFuncStmt {
		hint = "Ease functions have no implicit return; prefix the final expression with '-> <expr>' to return it, or assign it to a variable with 'name = <expr>'."
	}
	return newError(
		"TypeError",
		line,
		col,
		v.source,
		"Unused value expression has no effect",
		hint,
	)
}

func collectExprReads(e Expr, reads map[string]bool) {
	if e == nil {
		return
	}
	switch ex := e.(type) {
	case *IdentExpr:
		reads[ex.Name] = true
	case *InterpStringExpr:
		for _, part := range ex.Parts {
			if part.IsExpr {
				collectExprReads(part.Expr, reads)
			}
		}
	case *FieldExpr:
		collectExprReads(ex.Target, reads)
	case *LookupExpr:
		collectExprReads(ex.Target, reads)
		collectExprReads(ex.Index, reads)
		collectExprReads(ex.Index2, reads)
		collectExprReads(ex.Fallback, reads)
	case *UnaryExpr:
		collectExprReads(ex.Right, reads)
	case *BinaryExpr:
		collectExprReads(ex.Left, reads)
		collectExprReads(ex.Right, reads)
	case *TypeCheckExpr:
		collectExprReads(ex.Target, reads)
	case *CastExpr:
		collectExprReads(ex.Target, reads)
		collectExprReads(ex.Fallback, reads)
	case *CallExpr:
		for _, arg := range ex.Args {
			collectExprReads(arg, reads)
		}
	case *SequenceExpr:
		for _, el := range ex.Elements {
			collectExprReads(el, reads)
		}
	case *GridExpr:
		collectExprReads(ex.WidthExpr, reads)
		collectExprReads(ex.HeightExpr, reads)
		collectExprReads(ex.FillExpr, reads)
		for _, row := range ex.Rows {
			for _, cell := range row {
				collectExprReads(cell, reads)
			}
		}
	case *MapExpr:
		for _, ent := range ex.Entries {
			collectExprReads(ent.Key, reads)
			collectExprReads(ent.Value, reads)
		}
	case *TypedSequenceExpr:
		for _, row := range ex.Rows {
			for _, u := range row {
				collectExprReads(u.Value, reads)
			}
		}
	case *WithExpr:
		collectExprReads(ex.Base, reads)
		for _, u := range ex.Updates {
			collectExprReads(u.Value, reads)
		}
	case *WhereExpr:
		collectExprReads(ex.Target, reads)
		for _, c := range ex.Conditions {
			collectExprReads(c, reads)
		}
	case *ProjectExpr:
		collectExprReads(ex.Source, reads)
		collectExprReads(ex.Body, reads)
	case *QuantifierExpr:
		collectExprReads(ex.Source, reads)
		collectExprReads(ex.Cond, reads)
	case *UpdateExpr:
		collectExprReads(ex.Target, reads)
		collectExprReads(ex.Where, reads)
		collectExprReads(ex.Index, reads)
		collectExprReads(ex.Index2, reads)
		collectExprReads(ex.Val, reads)
		for _, u := range ex.Updates {
			collectExprReads(u.Value, reads)
		}
	case *SortByExpr:
		collectExprReads(ex.Target, reads)
		for _, k := range ex.Keys {
			collectExprReads(k, reads)
		}
	case *MatchExpr:
		collectExprReads(ex.Target, reads)
		for _, arm := range ex.Arms {
			collectExprReads(arm.Value, reads)
		}
		collectStmtReads(ex.ElseBody, reads)
		collectExprReads(ex.ElseValue, reads)
	case *SwarmLoopExpr:
		collectExprReads(ex.Iterable, reads)
		collectExprReads(ex.Body, reads)
	}
}

func collectStmtReads(list []Stmt, reads map[string]bool) {
	for _, s := range list {
		switch st := s.(type) {
		case *AssignStmt:
			collectExprReads(st.Value, reads)
		case *ConstDeclStmt:
			collectExprReads(st.Value, reads)
		case *SayStmt:
			collectExprReads(st.Value, reads)
		case *ExprStmt:
			collectExprReads(st.Expression, reads)
		case *ReturnStmt:
			collectExprReads(st.Value, reads)
		case *SpawnStmt:
			if st.Call != nil {
				collectExprReads(st.Call, reads)
			}
		case *LoopStmt:
			collectExprReads(st.Iterable, reads)
			collectStmtReads(st.Body, reads)
		case *TakeStmt:
			collectExprReads(st.Inbox, reads)
			collectStmtReads(st.Body, reads)
		case *CheckGuardStmt:
			collectExprReads(st.Cond, reads)
			collectStmtReads(st.Body, reads)
			for _, r := range st.Rules {
				collectExprReads(r.Cond, reads)
				if r.Action != nil {
					collectStmtReads([]Stmt{r.Action}, reads)
				}
			}
			collectStmtReads(st.ElseBody, reads)
		case *MatchStmt:
			collectExprReads(st.Target, reads)
			for _, arm := range st.Arms {
				if arm.Action != nil {
					collectStmtReads([]Stmt{arm.Action}, reads)
				}
				collectStmtReads(arm.Body, reads)
			}
			collectStmtReads(st.ElseBody, reads)
		}
	}
}

func (v *typeValidator) checkUnusedLocals(stmts []Stmt, params []string) error {
	paramSet := make(map[string]bool, len(params))
	for _, p := range params {
		paramSet[p] = true
	}
	reads := make(map[string]bool)
	collectStmtReads(stmts, reads)

	unusedHint := func(name string, inChildBlock bool) string {
		h := fmt.Sprintf("Use '%s' in a subsequent expression, return it with '-> %s', or remove the unused assignment.", name, name)
		if inChildBlock {
			h += fmt.Sprintf(" Variables first assigned inside an 'if'/'for'/'loop' block stay local to that block; initialize '%s' before the block if you want to read it afterwards.", name)
		}
		return h
	}

	var checkDecls func(list []Stmt, inChildBlock bool) error
	checkDecls = func(list []Stmt, inChildBlock bool) error {
		for _, s := range list {
			switch st := s.(type) {
			case *AssignStmt:
				if !paramSet[st.Name] && !reads[st.Name] {
					return newError(
						"TypeError",
						st.Line,
						st.Col,
						v.source,
						fmt.Sprintf("Local variable %q is assigned but never used", st.Name),
						unusedHint(st.Name, inChildBlock),
					)
				}
			case *ConstDeclStmt:
				if !paramSet[st.Name] && !reads[st.Name] {
					return newError(
						"TypeError",
						st.Line,
						st.Col,
						v.source,
						fmt.Sprintf("Local variable %q is assigned but never used", st.Name),
						unusedHint(st.Name, inChildBlock),
					)
				}
			case *LoopStmt:
				if err := checkDecls(st.Body, true); err != nil {
					return err
				}
			case *TakeStmt:
				if err := checkDecls(st.Body, true); err != nil {
					return err
				}
			case *CheckGuardStmt:
				if err := checkDecls(st.Body, true); err != nil {
					return err
				}
				for _, r := range st.Rules {
					if r.Action != nil {
						if err := checkDecls([]Stmt{r.Action}, true); err != nil {
							return err
						}
					}
				}
				if err := checkDecls(st.ElseBody, true); err != nil {
					return err
				}
			case *MatchStmt:
				for _, arm := range st.Arms {
					if arm.Action != nil {
						if err := checkDecls([]Stmt{arm.Action}, true); err != nil {
							return err
						}
					}
					if err := checkDecls(arm.Body, true); err != nil {
						return err
					}
				}
				if err := checkDecls(st.ElseBody, true); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return checkDecls(stmts, false)
}
