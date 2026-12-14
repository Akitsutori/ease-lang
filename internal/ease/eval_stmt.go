package ease

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func (ev *Evaluator) ExecTopLevel(stmts []Stmt) (Value, error) {
	return ev.ExecStatements(stmts, ev.global)
}

// ExecStatements runs a sequence of statements in `env`.
func (ev *Evaluator) ExecStatements(stmts []Stmt, env *Env) (Value, error) {
	if ev.initErr != nil {
		return nil, ev.initErr
	}
	var last Value
	skipConsts := false
	if env == ev.global {
		if ev.stepTotal == 0 {
			for _, st := range stmts {
				if _, isStep := st.(*StepBlock); isStep {
					ev.stepTotal++
				}
			}
		}
		sortedConsts, err := toposortConsts(stmts, ev.source)
		if err != nil {
			return nil, err
		}
		for _, cs := range sortedConsts {
			val, _, err := ev.execStmt(cs, env)
			if err != nil {
				return nil, err
			}
			last = val
		}
		skipConsts = true
	}
	for _, st := range stmts {
		if skipConsts {
			if _, isConst := st.(*ConstDeclStmt); isConst {
				continue
			}
		}
		val, sig, err := ev.execStmt(st, env)
		if err != nil {
			return nil, err
		}
		if sig != nil {
			line, col := st.Pos()
			return nil, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				"Unexpected control-flow signal at top level",
				"Use 'say' to print values or 'check <cond> -> stop' inside a 'loop'.",
			)
		}
		last = val
	}
	return last, nil
}

func (ev *Evaluator) execBlock(stmts []Stmt, env *Env) (Value, *reportSignal, error) {
	var last Value
	for _, st := range stmts {
		val, sig, err := ev.execStmt(st, env)
		if err != nil || sig != nil {
			return val, sig, err
		}
		last = val
	}
	return last, nil, nil
}

func (ev *Evaluator) traceStmt(stmt Stmt, line int) {
	switch s := stmt.(type) {
	case *AssignStmt:
		ev.logTrace("line %d: %s = ...", line, s.Name)
	case *SayStmt:
		ev.logTrace("line %d: say ...", line)
	case *CheckGuardStmt:
		ev.logTrace("line %d: if guard (%d rule(s))", line, len(s.Rules))
	case *MatchStmt:
		ev.logTrace("line %d: match (%d arm(s))", line, len(s.Arms))
	case *LoopStmt:
		ev.logTrace("line %d: loop ...", line)
	case *TakeStmt:
		ev.logTrace("line %d: take ...", line)
	case *SpawnStmt:
		ev.logTrace("line %d: spawn ...", line)
	case *LoopStopStmt:
		ev.logTrace("line %d: -> stop", line)
	case *VoidReturnStmt:
		ev.logTrace("line %d: -> end", line)
	case *StepBlock:
		ev.logTrace("line %d: step %q", line, s.Title)
	}
}

func (ev *Evaluator) execStmt(stmt Stmt, env *Env) (Value, *reportSignal, error) {
	line, col := stmt.Pos()
	if ev.debug != nil && !ev.inSwarmWorker {
		if err := ev.debug.BeforeStmt(ev.filePath, line, col, env); err != nil {
			return nil, nil, err
		}
	}
	ev.traceStmt(stmt, line)

	switch s := stmt.(type) {
	case *StepBlock:
		return nil, nil, ev.execStepBlock(s, env)
	case *ConstDeclStmt:
		if env == ev.global {
			if val, ok := env.Lookup(s.Name); ok {
				return val, nil, nil
			}
		}
		val, err := ev.EvalExpr(s.Value, env)
		if err != nil {
			return nil, nil, err
		}
		if err := ev.checkNotConditionValue(val, s.Line, s.Col); err != nil {
			return nil, nil, err
		}
		env.Define(s.Name, val, false)
		return val, nil, nil

	case *AssignStmt:
		val, err := ev.EvalExpr(s.Value, env)
		if err != nil {
			return nil, nil, err
		}
		if err := ev.checkNotConditionValue(val, s.Line, s.Col); err != nil {
			return nil, nil, err
		}
		if ib, ok := val.(*InboxValue); ok && ib != nil {
			ib.SetNameIfEmpty(s.Name)
		}
		if err := env.DefineOrAssign(s.Name, val, s.Line, s.Col, ev.source); err != nil {
			return nil, nil, err
		}
		return val, nil, nil

	case *SayStmt:
		val, err := ev.EvalExpr(s.Value, env)
		if err != nil {
			return nil, nil, err
		}
		if err := ev.checkNotConditionValue(val, s.Line, s.Col); err != nil {
			return nil, nil, err
		}
		ev.writeOutString(FormatValue(val) + "\n")
		return val, nil, nil

	case *LoopStopStmt:
		return nil, &reportSignal{loopStop: true}, nil

	case *VoidReturnStmt:
		return nil, &reportSignal{voidReturn: true}, nil

	case *SpawnStmt:
		return ev.execSpawnStmt(s, env)

	case *TakeStmt:
		return ev.execTakeStmt(s, env)

	case *LoopStmt:
		return ev.execLoopStmt(s, env)

	case *ExprStmt:
		val, err := ev.EvalExpr(s.Expression, env)
		return val, nil, err

	case *ReturnStmt:
		val, err := ev.EvalExpr(s.Value, env)
		if err != nil {
			return nil, nil, err
		}
		if err := ev.checkNotConditionValue(val, s.Line, s.Col); err != nil {
			return nil, nil, err
		}
		return val, &reportSignal{val: val}, nil

	case *CheckGuardStmt:
		return ev.execCheckGuardStmt(s, env)

	case *MatchStmt:
		return ev.execMatchStmt(s, env)

	default:
		return nil, nil, newError("RuntimeError", line, col, ev.source, "Unsupported statement", "")
	}
}

func (ev *Evaluator) execOptionalBlock(stmts []Stmt, env *Env) (Value, *reportSignal, error) {
	if len(stmts) == 0 {
		return nil, nil, nil
	}
	val, sig, err := ev.execBlock(stmts, env)
	if err != nil || sig != nil {
		return val, sig, err
	}
	return nil, nil, nil
}

func (ev *Evaluator) execLoopStmt(s *LoopStmt, env *Env) (Value, *reportSignal, error) {
	if s.Iterable == nil {
		return ev.execInfiniteLoopStmt(s, env)
	}
	iterVal, err := ev.EvalExpr(s.Iterable, env)
	if err != nil {
		return nil, nil, err
	}
	iterItems, isSeq, err := ev.collectLoopItems(s.Iterable, iterVal)
	if err != nil {
		return nil, nil, err
	}
	var last Value
	for idx, item := range iterItems {
		loopEnv := NewEnv(env)
		loopEnv.Define("it", item, false)
		if isSeq {
			loopEnv.SetLoopIndex(float64(idx + 1))
		}
		val, sig, err := ev.execBlock(s.Body, loopEnv)
		if err != nil {
			return val, nil, err
		}
		if sig != nil {
			if sig.loopStop {
				break
			}
			return val, sig, nil
		}
		last = val
	}
	return last, nil, nil
}

func (ev *Evaluator) execInfiniteLoopStmt(s *LoopStmt, env *Env) (Value, *reportSignal, error) {
	var last Value
	for idx := 0; ; idx++ {
		loopEnv := NewEnv(env)
		loopEnv.SetLoopIndex(float64(idx + 1))
		val, sig, err := ev.execBlock(s.Body, loopEnv)
		if err != nil {
			return val, nil, err
		}
		if sig != nil {
			if sig.loopStop {
				break
			}
			return val, sig, nil
		}
		last = val
	}
	return last, nil, nil
}

func (ev *Evaluator) collectLoopItems(iterable Expr, iterVal Value) ([]Value, bool, error) {
	switch c := iterVal.(type) {
	case *SequenceValue:
		return c.ToSlice(), true, nil
	case *SetValue:
		return c.ToSortedSlice(), false, nil
	case *BagValue:
		return c.ToSortedSlice(), false, nil
	case *MapValue:
		entries := c.ToSortedEntries()
		items := make([]Value, len(entries))
		for i, ent := range entries {
			items[i] = &MapEntryValue{Key: ent.Key, Val: ent.Value}
		}
		return items, false, nil
	case *GridValue:
		items := make([]Value, 0, c.Len())
		c.ForEachRowMajor(func(x, y int, v Value) bool {
			items = append(items, &GridCellValue{X: float64(x), Y: float64(y), Val: v})
			return true
		})
		return items, false, nil
	default:
		line, col := iterable.Pos()
		if nFloat, isNum := iterVal.(float64); isNum {
			return nil, false, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("'for each in' requires a sequence or range, got number. Use 'for each in range 1 %s' instead.", FormatValue(nFloat)),
				fmt.Sprintf("Write: for each in range 1 %s ... end", FormatValue(nFloat)),
			)
		}
		return nil, false, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("'for each in' requires a sequence, set, bag, or range, got %s", TypeName(iterVal)),
			"Iterate over a container like 'for each in xs ... end' or a range like 'for each in range 1 5 ... end'.",
		)
	}
}

func (ev *Evaluator) execCheckGuardStmt(s *CheckGuardStmt, env *Env) (Value, *reportSignal, error) {
	if s.IsEffectBlock {
		condVal, err := ev.EvalExpr(s.Cond, env)
		if err != nil {
			return nil, nil, err
		}
		condBool, ok := condVal.(bool)
		if !ok {
			return nil, nil, newError("RuntimeError", s.Line, s.Col, ev.source, fmt.Sprintf("Check condition must be a condition, got %s", TypeName(condVal)), "")
		}
		if condBool {
			return ev.execOptionalBlock(s.Body, NewEnv(env))
		}
		return ev.execOptionalBlock(s.ElseBody, NewEnv(env))
	}

	for _, rule := range s.Rules {
		condVal, err := ev.EvalExpr(rule.Cond, env)
		if err != nil {
			return nil, nil, err
		}
		condBool, ok := condVal.(bool)
		if !ok {
			return nil, nil, newError("RuntimeError", rule.Line, rule.Col, ev.source, fmt.Sprintf("Check condition must be a condition, got %s", TypeName(condVal)), "")
		}
		if condBool {
			return ev.execStmt(rule.Action, NewEnv(env))
		}
	}
	return ev.execOptionalBlock(s.ElseBody, NewEnv(env))
}

func (ev *Evaluator) execMatchStmt(s *MatchStmt, env *Env) (Value, *reportSignal, error) {
	targetVal, err := ev.EvalExpr(s.Target, env)
	if err != nil {
		return nil, nil, err
	}
	if err := ev.checkNotConditionValue(targetVal, s.Line, s.Col); err != nil {
		return nil, nil, err
	}
	tv, ok := targetVal.(string)
	if !ok {
		if _, isList := targetVal.(*SequenceValue); isList {
			return nil, nil, newError(
				"RuntimeError",
				s.Line,
				s.Col,
				ev.source,
				"List 'match' is a transformation expression and cannot be used as a standalone statement",
				"Return or assign the result (e.g. '-> match items ... end' or 'result = match items ... end').",
			)
		}
		return nil, nil, newError("RuntimeError", s.Line, s.Col, ev.source, fmt.Sprintf("'match' requires text target, got %s", TypeName(targetVal)), "")
	}

	for _, arm := range s.Arms {
		bindings, matched, err := matchPatternRunes(tv, arm.Pattern, env, ev.source)
		if err != nil {
			return nil, nil, err
		}
		if !matched {
			continue
		}
		armEnv := NewEnv(env)
		for k, v := range bindings {
			armEnv.Define(k, v, false)
		}
		if len(arm.Body) > 0 {
			return ev.execOptionalBlock(arm.Body, armEnv)
		}
		return ev.execStmt(arm.Action, armEnv)
	}
	return ev.execOptionalBlock(s.ElseBody, NewEnv(env))
}

// EvalExpr evaluates a single expression node inside `env`.

func (ev *Evaluator) callModuleFunction(name string, args []Value, line, col int) (Value, error) {
	fn, ok := ev.global.LookupFunc(name)
	if !ok {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Unknown module function %q", name),
			fmt.Sprintf("Define it with 'to %s [...] ... end' in the module.", name),
		)
	}
	val, err := ev.callUserFunction(fn, args, line, col)
	if err != nil {
		if ee, isEase := errors.AsType[*EaseError](err); isEase && ee.File == "" {
			ee.File = ev.errorFileLabel()
		}
		return nil, err
	}
	return val, nil
}

func (ev *Evaluator) callFunction(name string, args []Value, line, col int) (Value, error) {
	if val, handled, err := ev.callBuiltin(name, args, line, col); handled {
		return val, err
	}

	fn, ok := ev.global.LookupFunc(name)
	if !ok {
		fnHint := fmt.Sprintf("Define it with 'to %s [...] ... end' or check the spelling.", name)
		if suggestion := closestTypeName(name, ev.collectCallableNames()); suggestion != "" {
			fnHint = fmt.Sprintf("Did you mean %q? %s", suggestion, fnHint)
		}
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Unknown function %q", name),
			fnHint,
		)
	}
	val, err := ev.callUserFunction(fn, args, line, col)
	if err != nil {
		if ee, isEase := errors.AsType[*EaseError](err); isEase && ee.File == "" {
			ee.File = ev.errorFileLabel()
		}
		return nil, err
	}
	return val, nil
}

func (ev *Evaluator) callUserFunction(fn *FuncDecl, args []Value, line, col int) (Value, error) {
	name := fn.Name
	if len(args) != len(fn.Params) {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Function %q expects %d argument(s), got %d", name, len(fn.Params), len(args)),
			fmt.Sprintf("Signature: to %s [%s]", name, strings.Join(fn.Params, " ")),
		)
	}
	if ev.callDepth >= maxCallDepth {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Maximum recursion depth (%d) exceeded", maxCallDepth),
			"Add a base case to stop recursion, or use a 'loop' over 'range' for deep iterations.",
		)
	}

	ev.callDepth++
	defer func() { ev.callDepth-- }()

	assigned := collectAssignedNames(fn.Body)
	for _, param := range fn.Params {
		delete(assigned, param)
	}
	fnEnv := NewFuncEnv(ev.global, assigned)
	for i, param := range fn.Params {
		fnEnv.DefineParam(param, args[i])
	}
	if ev.debug != nil && !ev.inSwarmWorker {
		ev.debug.PushFrame(fn.Name, ev.filePath, fn.Line, fn.Col, fnEnv)
		defer ev.debug.PopFrame()
	}

	_, sig, err := ev.execBlock(fn.Body, fnEnv)
	if err != nil {
		return nil, err
	}
	if sig != nil {
		if sig.voidReturn {
			return nil, nil
		}
		if err := ev.checkNotConditionValue(sig.val, line, col); err != nil {
			return nil, err
		}
		if fn.ReturnType != "" {
			if err := ev.checkReturnContractRuntime(fn, sig.val, line, col); err != nil {
				return nil, err
			}
		}
		return sig.val, nil
	}
	if fn.ReturnType != "" {
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Function '%s' declares return type '%s' but finished without returning a value", fn.Name, formatReturnTypeDisplay(fn.ReturnType, fn.ReturnElemType, fn.ReturnKeyType)),
			"Ensure every execution path in the function ends with '-> <value>'.",
		)
	}
	if !stmtsHaveReturn(fn.Body) {
		return nil, nil
	}
	return nil, newError(
		"RuntimeError",
		line,
		col,
		ev.source,
		fmt.Sprintf("Function %q finished without returning a value via '->'", name),
		"Ensure every execution path ends with '-> <value>'.",
	)
}

func (ev *Evaluator) checkReturnContractRuntime(fn *FuncDecl, val Value, line, col int) error {
	if fn == nil || fn.ReturnType == "" {
		return nil
	}
	retDisplay := formatReturnTypeDisplay(fn.ReturnType, fn.ReturnElemType, fn.ReturnKeyType)
	if fn.ReturnKeyType != "" && fn.ReturnElemType != "" {
		mv, ok := val.(*MapValue)
		if !ok {
			return newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Function '%s' declares return type '%s', got %s", fn.Name, retDisplay, TypeName(val)),
				fmt.Sprintf("Return a %s.", retDisplay),
			)
		}
		if mv.KeyType != fn.ReturnKeyType || mv.ValType != fn.ReturnElemType {
			return newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Function '%s' declares return type '%s', got 'map of %s by %s'", fn.Name, retDisplay, mv.ValType, mv.KeyType),
				fmt.Sprintf("Return a %s.", retDisplay),
			)
		}
		return nil
	}
	if fn.ReturnElemType != "" {
		wantKind := "sequence"
		for _, k := range []string{"set", "bag", "sequence", "grid"} {
			if strings.HasPrefix(fn.ReturnType, k+"<") {
				wantKind = k
				break
			}
		}
		var elems []Value
		switch wantKind {
		case "grid":
			gv, ok := val.(*GridValue)
			if !ok {
				return newError(
					"TypeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Function '%s' declares return type '%s', got %s", fn.Name, retDisplay, TypeName(val)),
					fmt.Sprintf("Return a grid of %s.", fn.ReturnElemType),
				)
			}
			elems = gv.Cells.ToSlice()
		case "set":
			sv, ok := val.(*SetValue)
			if !ok {
				return newError(
					"TypeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Function '%s' declares return type '%s', got %s", fn.Name, retDisplay, TypeName(val)),
					fmt.Sprintf("Return a set of %s.", fn.ReturnElemType),
				)
			}
			elems = sv.ToSortedSlice()
		case "bag":
			bv, ok := val.(*BagValue)
			if !ok {
				return newError(
					"TypeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Function '%s' declares return type '%s', got %s", fn.Name, retDisplay, TypeName(val)),
					fmt.Sprintf("Return a bag of %s.", fn.ReturnElemType),
				)
			}
			elems = bv.ToSortedSlice()
		default:
			lv, ok := val.(*SequenceValue)
			if !ok {
				return newError(
					"TypeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Function '%s' declares return type '%s', got %s", fn.Name, retDisplay, TypeName(val)),
					fmt.Sprintf("Return a sequence of %s.", fn.ReturnElemType),
				)
			}
			elems = lv.ToSlice()
		}
		for idx, el := range elems {
			if !matchesListElemType(el, fn.ReturnElemType, ev.global) {
				return newError(
					"TypeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Function '%s' declares return type '%s', but element %d has %s", fn.Name, retDisplay, idx+1, TypeName(el)),
					fmt.Sprintf("Ensure all elements match '%s'.", fn.ReturnElemType),
				)
			}
		}
		return nil
	}
	if matchesListElemType(val, fn.ReturnType, ev.global) {
		return nil
	}
	return newError(
		"TypeError",
		line,
		col,
		ev.source,
		fmt.Sprintf("Function '%s' declares return type '%s', got %s", fn.Name, retDisplay, TypeName(val)),
		fmt.Sprintf("Return a value matching '%s'.", retDisplay),
	)
}

// buildDeclValues evaluates `prog`'s function, def blueprint, and union declarations
// in an isolated staging evaluator so hot-reload never mutates live state on error.

func (ev *Evaluator) currentClockMs() float64 {
	if ev.clockFunc != nil {
		return ev.clockFunc()
	}
	return float64(time.Since(ev.startMono).Microseconds()) / 1000.0
}

func (ev *Evaluator) isStepTTY() bool {
	if ev.suppressStepOut {
		return false
	}
	if ev.stepTTY != nil {
		return *ev.stepTTY
	}
	f, ok := ev.out.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

func (ev *Evaluator) stepFileLabel() string {
	if ev.filePath == "" {
		return "<runbook>"
	}
	return filepath.Base(ev.filePath)
}

func (ev *Evaluator) errorFileLabel() string {
	if ev.filePath == "" {
		return ""
	}
	slash := filepath.ToSlash(ev.filePath)
	if strings.HasPrefix(slash, "std/") {
		return slash
	}
	return filepath.Base(ev.filePath)
}

func (ev *Evaluator) execStepBlock(s *StepBlock, env *Env) error {
	ev.stepIndex++
	idx := ev.stepIndex
	total := max(ev.stepTotal, idx)
	startMs := ev.currentClockMs()
	tty := ev.isStepTTY()
	prefix := fmt.Sprintf("==> [%d/%d] %s ... ", idx, total, s.Title)

	var stopCh chan struct{}
	var tickWg sync.WaitGroup
	if tty {
		if ev.ioMu != nil {
			ev.ioMu.Lock()
		}
		fmt.Fprint(ev.out, prefix)
		ev.activeStepOpen = true
		ev.activeStepInterrupted = false
		ev.activeStepLastLen = len(prefix)
		ev.activeStepPrefix = prefix
		if ev.ioMu != nil {
			ev.ioMu.Unlock()
		}

		interval := ev.stepTickInterval
		if interval <= 0 {
			interval = 100 * time.Millisecond
		}
		stopCh = make(chan struct{})
		tickWg.Go(func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-stopCh:
					return
				case <-ticker.C:
					if ev.ioMu != nil {
						ev.ioMu.Lock()
					}
					if ev.activeStepOpen {
						ms := max(int64(math.Round(ev.currentClockMs()-startMs)), 0)
						line := fmt.Sprintf("%s(%dms)", prefix, ms)
						if ev.activeStepInterrupted {
							fmt.Fprint(ev.out, line)
							ev.activeStepInterrupted = false
							ev.activeStepLastLen = len(line)
						} else {
							pad := ""
							if len(line) < ev.activeStepLastLen {
								pad = strings.Repeat(" ", ev.activeStepLastLen-len(line))
							}
							fmt.Fprintf(ev.out, "\r%s%s", line, pad)
							ev.activeStepLastLen = len(line)
						}
					}
					if ev.ioMu != nil {
						ev.ioMu.Unlock()
					}
				}
			}
		})
	}

	var failErr error
	var failLine int
	var failDetail string
	var causeFile string
	var causeLine int
	var causeSource string

	for _, st := range s.Body {
		switch st.(type) {
		case *CheckIsStmt, *CheckIsNotStmt, *CheckCondStmt, *CheckIsErrorStmt:
			res := evalExpectStmt(ev, st, env)
			if !res.passed {
				failLine = res.line
				failDetail = res.varsDetail
				if failDetail == "" {
					failDetail = res.failMsg
				}
			}
		default:
			if _, _, err := ev.execStmt(st, env); err != nil {
				failErr = err
				failLine, _ = st.Pos()
				if ee, ok := errors.AsType[*EaseError](err); ok && ee.Line > 0 {
					if ee.File != "" || (ee.Source != "" && ee.Source != ev.source) {
						causeFile = ee.File
						causeLine = ee.Line
						causeSource = ee.Source
					} else {
						failLine = ee.Line
					}
				}
				failDetail = errMessage(err)
			}
		}
		if failErr != nil || failLine != 0 {
			break
		}
	}

	if stopCh != nil {
		close(stopCh)
		tickWg.Wait()
	}

	elapsedMs := max(int64(math.Round(ev.currentClockMs()-startMs)), 0)
	failed := failErr != nil || failLine != 0
	status := "ok"
	if failed {
		status = "FAILED"
	}

	if !ev.suppressStepOut {
		if ev.ioMu != nil {
			ev.ioMu.Lock()
		}
		if tty {
			ev.activeStepOpen = false
			finalLine := fmt.Sprintf("%s%s (%dms)", prefix, status, elapsedMs)
			if ev.activeStepInterrupted {
				fmt.Fprintf(ev.out, "%s\n", finalLine)
			} else {
				pad := ""
				if len(finalLine) < ev.activeStepLastLen {
					pad = strings.Repeat(" ", ev.activeStepLastLen-len(finalLine))
				}
				fmt.Fprintf(ev.out, "\r%s%s\n", finalLine, pad)
			}
			ev.activeStepLastLen = 0
			ev.activeStepInterrupted = false
		} else {
			fmt.Fprintf(ev.out, "%s%s (%dms)\n", prefix, status, elapsedMs)
		}
		if ev.ioMu != nil {
			ev.ioMu.Unlock()
		}
	}

	if failed {
		if exitErr, ok := errors.AsType[*ExitError](failErr); ok {
			if ev.stepResults != nil {
				*ev.stepResults = append(*ev.stepResults, StepOutcome{
					Index:      idx,
					Total:      total,
					Title:      s.Title,
					OK:         false,
					DurationMs: elapsedMs,
					Error:      exitErr.Error(),
				})
			}
			return exitErr
		}
		ctxLines := []int{s.Line}
		if failLine > 0 && failLine != s.Line {
			ctxLines = append(ctxLines, failLine)
		}
		outcome := CheckOutcome{
			Scope:        "step",
			TestTitle:    s.Title,
			Line:         failLine,
			ContextLines: ctxLines,
			VarsDetail:   failDetail,
			CauseFile:    causeFile,
			CauseLine:    causeLine,
			CauseSource:  causeSource,
			Passed:       false,
		}
		formatted := strings.TrimRight(FormatFailure(outcome, ev.stepFileLabel(), ev.source), "\n")
		if ev.stepResults != nil {
			*ev.stepResults = append(*ev.stepResults, StepOutcome{
				Index:      idx,
				Total:      total,
				Title:      s.Title,
				OK:         false,
				DurationMs: elapsedMs,
				Error:      formatted,
			})
		}
		return &ExitError{Code: 1, Message: formatted}
	}

	if ev.stepResults != nil {
		*ev.stepResults = append(*ev.stepResults, StepOutcome{
			Index:      idx,
			Total:      total,
			Title:      s.Title,
			OK:         true,
			DurationMs: elapsedMs,
		})
	}
	return nil
}
