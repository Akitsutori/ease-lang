package ease

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// CheckOutcome records the result of one soft assertion inside a `test` block.
type CheckOutcome struct {
	Scope        string
	TestTitle    string
	Line         int
	ContextLines []int
	VarsDetail   string
	Given        map[string]string
	CasesRun     int
	CauseFile    string
	CauseLine    int
	CauseSource  string
	Passed       bool
	Message      string
}

// CheckReport summarizes all `test` blocks and assertions in a file.
type CheckReport struct {
	Total      int
	Passed     int
	Failed     int
	TestBlocks int
	Results    []CheckOutcome
}

// RunChecks executes all `test` blocks in `source`.
func RunChecks(source string) (*CheckReport, error) {
	return runChecksWithOptions(source, "", nil)
}

// RunChecksFromFile executes all `test` blocks in `source` resolved relative to `filePath`.
func RunChecksFromFile(source string, filePath string) (*CheckReport, error) {
	return runChecksWithOptions(source, filePath, nil)
}

// RunChecksWithTrace executes all `test` blocks, writing optional trace logs to `trace`.
func RunChecksWithTrace(source string, trace io.Writer) (*CheckReport, error) {
	return runChecksWithOptions(source, "", trace)
}

// RunChecksWithTraceFromFile executes all `test` blocks resolved relative to `filePath`, writing optional trace logs to `trace`.
func RunChecksWithTraceFromFile(source string, filePath string, trace io.Writer) (*CheckReport, error) {
	return runChecksWithOptions(source, filePath, trace)
}

func runChecksWithOptions(source string, filePath string, trace io.Writer) (*CheckReport, error) {
	var prog *Program
	var err error
	if filePath != "" {
		prog, err = ParseProgramFromFile(source, filePath)
	} else {
		prog, err = ParseProgram(source)
	}
	if err != nil {
		return nil, err
	}

	// Hermetic test execution: RegisterDeclarations already evaluated `def` constants;
	// top-level script statements (`prog.Body` non-const statements) are not executed.
	ev := newEvaluatorWithOptions(source, prog, strings.NewReader(""), io.Discard, nil, nil, filePath, nil)
	defer ev.Close()
	if ev.initErr != nil {
		return nil, ev.initErr
	}
	ev.SetHeadlessScreen(true)
	ev.SetHeadlessNet(true)
	ev.SetHeadlessAudio(true)
	ev.SetTrace(trace)
	ev.logTrace("parsed %d def(s), %d function(s), %d test block(s), %d top-level statement(s)",
		len(prog.Defs), len(prog.Functions), len(prog.Checks), len(prog.Body))
	ev.SetHeadlessNet(false)

	report := &CheckReport{TestBlocks: len(prog.Checks)}
	srcLines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")

	for _, blk := range prog.Checks {
		ev.runSingleCheckBlock(blk, prog, srcLines, report)
	}

	if err := ev.WaitWorkers(); err != nil {
		return nil, err
	}

	return report, nil
}

// RunCheckBlocks executes the given `test ... end` blocks against a child scope of ev.global
// using headless screen/audio/net safety, returning a CheckReport without exiting on failures.
func (ev *Evaluator) RunCheckBlocks(checks []*CheckBlock, source string) (*CheckReport, error) {
	prevScreen, prevAudio, prevNet := ev.headlessScreen, ev.headlessAudio, ev.headlessNet
	ev.SetHeadlessScreen(true)
	ev.SetHeadlessNet(true)
	ev.SetHeadlessAudio(true)
	defer func() {
		ev.SetHeadlessScreen(prevScreen)
		ev.SetHeadlessAudio(prevAudio)
		ev.SetHeadlessNet(prevNet)
	}()

	report := &CheckReport{TestBlocks: len(checks)}
	srcLines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")

	for _, blk := range checks {
		ev.runSingleCheckBlock(blk, nil, srcLines, report)
	}

	if err := ev.WaitWorkers(); err != nil {
		return nil, err
	}
	return report, nil
}

func (ev *Evaluator) runSingleCheckBlock(blk *CheckBlock, prog *Program, srcLines []string, report *CheckReport) {
	ev.testState.reset()
	defer ev.testState.reset()

	scopeName := fmt.Sprintf("test %q", blk.Title)
	if len(blk.Givens) > 0 {
		ev.runPropertyCheckBlock(blk, prog, srcLines, report)
		return
	}
	ev.logTrace("running %s (%d statement(s))", scopeName, len(blk.Body))
	runner := &testRunner{
		ev:           ev,
		srcLines:     srcLines,
		report:       report,
		testTitle:    blk.Title,
		scope:        scopeName,
		contextLines: []int{blk.Line},
	}
	scopeEnv := NewEnv(ev.global)
	runner.runStmts(blk.Body, scopeEnv)
}

func (ev *Evaluator) runPropertyCheckBlock(blk *CheckBlock, prog *Program, srcLines []string, report *CheckReport) {
	scopeName := fmt.Sprintf("test %q", blk.Title)
	harvest := harvestTestConstants(blk, prog, ev)
	if ev.trace != nil && (len(harvest.Nums) > 0 || len(harvest.Strings) > 0) {
		ev.logTrace("%s: harvested %d numeric and %d string constant(s)", scopeName, len(harvest.Nums), len(harvest.Strings))
	}
	rng := newPropRNG(blk.Title)
	domains, err := buildPropDomains(blk.Givens, ev, harvest, rng)
	if err != nil {
		report.Total++
		report.Failed++
		report.Results = append(report.Results, CheckOutcome{
			Scope:        scopeName,
			TestTitle:    blk.Title,
			Line:         blk.Line,
			ContextLines: []int{blk.Line},
			Passed:       false,
			Message:      fmt.Sprintf("Property setup error: %v", err),
		})
		return
	}

	if ev.tryRunPropertyBFS(blk, prog, domains, srcLines, report) {
		return
	}
	cases := generatePropCases(domains, propDefaultMaxCases, rng)
	ev.logTrace("running %s (%d generated case(s))", scopeName, len(cases))

	var passedLines []int
	seenPassedLine := make(map[int]bool)

	for caseIdx, tuple := range cases {
		caseRep := ev.runOnePropCase(blk, tuple, srcLines, scopeName)
		if caseRep.Failed > 0 {
			ev.recordShrunkPropFailure(blk, domains, tuple, caseRep, caseIdx+1, srcLines, scopeName, report)
			return
		}
		for _, res := range caseRep.Results {
			if res.Passed && !seenPassedLine[res.Line] {
				seenPassedLine[res.Line] = true
				passedLines = append(passedLines, res.Line)
			}
		}
	}

	for _, line := range passedLines {
		report.Total++
		report.Passed++
		report.Results = append(report.Results, CheckOutcome{
			Scope:     scopeName,
			TestTitle: blk.Title,
			Line:      line,
			CasesRun:  len(cases),
			Passed:    true,
			Message:   fmt.Sprintf("Line %d: passed %d cases", line, len(cases)),
		})
	}
}

func (ev *Evaluator) runOnePropCase(blk *CheckBlock, tuple []Value, srcLines []string, scopeName string) *CheckReport {
	ev.testState.reset()
	caseRep := &CheckReport{TestBlocks: 1}
	runner := &testRunner{
		ev:           ev,
		srcLines:     srcLines,
		report:       caseRep,
		testTitle:    blk.Title,
		scope:        scopeName,
		contextLines: []int{blk.Line},
		stopOnFail:   true,
	}
	scopeEnv := NewEnv(ev.global)
	for i, g := range blk.Givens {
		scopeEnv.Define(g.Name, tuple[i], false)
	}
	runner.runStmts(blk.Body, scopeEnv)
	return caseRep
}

func (ev *Evaluator) recordShrunkPropFailure(
	blk *CheckBlock,
	domains []*propDomain,
	origTuple []Value,
	origRep *CheckReport,
	casesRun int,
	srcLines []string,
	scopeName string,
	report *CheckReport,
) {
	var origFail CheckOutcome
	for _, r := range origRep.Results {
		if !r.Passed {
			origFail = r
			break
		}
	}

	shrunkTuple, shrinkSteps := shrinkPropCase(domains, origTuple, func(cand []Value) bool {
		rep := ev.runOnePropCase(blk, cand, srcLines, scopeName)
		for _, r := range rep.Results {
			if !r.Passed && r.Line == origFail.Line {
				return true
			}
		}
		return false
	})

	finalRep := origRep
	if shrinkSteps > 0 {
		finalRep = ev.runOnePropCase(blk, shrunkTuple, srcLines, scopeName)
	}
	finalFail := origFail
	for _, r := range finalRep.Results {
		if !r.Passed {
			finalFail = r
			break
		}
	}

	if shrinkSteps > 0 && ev.trace != nil {
		ev.logTrace("%s: shrunk counterexample in %d step(s)", scopeName, shrinkSteps)
	}

	givenMap := make(map[string]string, len(blk.Givens))
	givenParts := make([]string, len(blk.Givens))
	for i, g := range blk.Givens {
		valStr := formatDetailValue(shrunkTuple[i])
		givenMap[g.Name] = valStr
		origStr := formatDetailValue(origTuple[i])
		if shrinkSteps > 0 && origStr != valStr {
			givenParts[i] = fmt.Sprintf("given %s = %s (shrunk from %s)", g.Name, valStr, origStr)
		} else {
			givenParts[i] = fmt.Sprintf("given %s = %s", g.Name, valStr)
		}
	}

	ctx := make([]int, 0, 1+len(blk.Givens)+len(finalFail.ContextLines))
	ctx = append(ctx, blk.Line)
	for _, g := range blk.Givens {
		ctx = append(ctx, g.Line)
	}
	if len(finalFail.ContextLines) > 1 {
		ctx = append(ctx, finalFail.ContextLines[1:]...)
	} else if finalFail.Line > 0 {
		ctx = append(ctx, finalFail.Line)
	}

	varsDetail := strings.Join(givenParts, ", ")
	if finalFail.VarsDetail != "" {
		varsDetail = varsDetail + "; " + finalFail.VarsDetail
	}
	finalFail.ContextLines = ctx
	finalFail.VarsDetail = varsDetail
	finalFail.Given = givenMap
	finalFail.CasesRun = casesRun

	report.Total++
	report.Failed++
	report.Results = append(report.Results, finalFail)
}

type testRunner struct {
	ev           *Evaluator
	srcLines     []string
	report       *CheckReport
	testTitle    string
	scope        string
	contextLines []int
	stopOnFail   bool
}

func (r *testRunner) recordPass(line int, msg string) {
	r.report.Total++
	r.report.Passed++
	r.report.Results = append(r.report.Results, CheckOutcome{
		Scope:     r.scope,
		TestTitle: r.testTitle,
		Line:      line,
		Passed:    true,
		Message:   msg,
	})
}

func causeFromError(err error) (string, int, string) {
	if ee, ok := errors.AsType[*EaseError](err); ok && ee.File != "" && ee.Line > 0 {
		return ee.File, ee.Line, ee.Source
	}
	return "", 0, ""
}

func (r *testRunner) recordFail(line int, varsDetail, msg string) {
	r.recordFailWithCause(line, varsDetail, msg, "", 0, "")
}

func (r *testRunner) recordFailWithCause(line int, varsDetail, msg, causeFile string, causeLine int, causeSource string) {
	r.report.Total++
	r.report.Failed++
	ctx := make([]int, len(r.contextLines)+1)
	copy(ctx, r.contextLines)
	ctx[len(r.contextLines)] = line
	r.report.Results = append(r.report.Results, CheckOutcome{
		Scope:        r.scope,
		TestTitle:    r.testTitle,
		Line:         line,
		ContextLines: ctx,
		VarsDetail:   varsDetail,
		CauseFile:    causeFile,
		CauseLine:    causeLine,
		CauseSource:  causeSource,
		Passed:       false,
		Message:      msg,
	})
}

func (r *testRunner) runStmts(items []Stmt, env *Env) {
	for _, item := range items {
		if r.stopOnFail && r.report.Failed > 0 {
			return
		}
		switch c := item.(type) {
		case *ConstDeclStmt, *AssignStmt, *SayStmt, *ExprStmt, *SpawnStmt:
			if _, _, err := r.ev.execStmt(c, env); err != nil {
				line, _ := c.Pos()
				cf, cl, cs := causeFromError(err)
				r.recordFailWithCause(line, errMessage(err), fmt.Sprintf("Setup error: %v", err), cf, cl, cs)
				return
			}

		case *LoopStmt:
			if c.Iterable == nil {
				r.recordFail(c.Line, "", "Infinite 'loop' cannot run directly inside a 'test' block; call a 'to' function from 'test' instead.")
				return
			}
			iterVal, err := r.ev.EvalExpr(c.Iterable, env)
			if err != nil {
				cf, cl, cs := causeFromError(err)
				r.recordFailWithCause(c.Line, errMessage(err), fmt.Sprintf("Loop iterable error: %v", err), cf, cl, cs)
				return
			}
			var iterItems []Value
			var isSeq bool
			switch cVal := iterVal.(type) {
			case *SequenceValue:
				isSeq = true
				iterItems = cVal.ToSlice()
			case *SetValue:
				iterItems = cVal.ToSortedSlice()
			case *BagValue:
				iterItems = cVal.ToSortedSlice()
			case *MapValue:
				entries := cVal.ToSortedEntries()
				iterItems = make([]Value, len(entries))
				for i, ent := range entries {
					iterItems[i] = &MapEntryValue{Key: ent.Key, Val: ent.Value}
				}
			case *GridValue:
				iterItems = make([]Value, 0, cVal.Len())
				cVal.ForEachRowMajor(func(x, y int, v Value) bool {
					iterItems = append(iterItems, &GridCellValue{X: float64(x), Y: float64(y), Val: v})
					return true
				})
			default:
				r.recordFail(c.Line, fmt.Sprintf("iterable = %s", FormatValue(iterVal)), fmt.Sprintf("'loop over' requires a sequence, set, bag, or map, got %s", TypeName(iterVal)))
				return
			}
			r.contextLines = append(r.contextLines, c.Line)
			for idx, el := range iterItems {
				loopEnv := NewEnv(env)
				loopEnv.Define("it", el, false)
				if isSeq {
					loopEnv.SetLoopIndex(float64(idx + 1))
				}
				r.runStmts(c.Body, loopEnv)
			}
			r.contextLines = r.contextLines[:len(r.contextLines)-1]

		case *CheckGuardStmt:
			if !c.IsEffectBlock {
				r.recordFail(c.Line, "", "Single-line 'if' is not used in 'test'; use 'expect ...' for assertions.")
				return
			}
			condVal, err := r.ev.EvalExpr(c.Cond, env)
			if err != nil {
				r.recordFail(c.Line, buildVarsDetail(r.ev, []Expr{c.Cond}, errMessage(err), env), fmt.Sprintf("Line %d ('if'): %v", c.Line, err))
				return
			}
			condBool, ok := condVal.(bool)
			if !ok {
				r.recordFail(c.Line, "", fmt.Sprintf("Line %d ('if'): condition must evaluate to a condition, got %s", c.Line, TypeName(condVal)))
				return
			}
			if condBool {
				r.contextLines = append(r.contextLines, c.Line)
				r.runStmts(c.Body, NewEnv(env))
				r.contextLines = r.contextLines[:len(r.contextLines)-1]
			} else if len(c.ElseBody) > 0 {
				r.contextLines = append(r.contextLines, c.Line)
				r.runStmts(c.ElseBody, NewEnv(env))
				r.contextLines = r.contextLines[:len(r.contextLines)-1]
			}

		case *CheckIsStmt, *CheckIsNotStmt, *CheckCondStmt:
			res := evalExpectStmt(r.ev, item, env)
			if res.passed {
				r.recordPass(res.line, res.passMsg)
			} else {
				r.recordFailWithCause(res.line, res.varsDetail, res.failMsg, res.causeFile, res.causeLine, res.causeSource)
			}
		}
	}
}

type expectEvalResult struct {
	handled     bool
	passed      bool
	line        int
	varsDetail  string
	passMsg     string
	failMsg     string
	causeFile   string
	causeLine   int
	causeSource string
}

func expectErrResult(line int, varsDetail, failMsg string, err error) expectEvalResult {
	cf, cl, cs := causeFromError(err)
	return expectEvalResult{
		handled:     true,
		line:        line,
		varsDetail:  varsDetail,
		failMsg:     failMsg,
		causeFile:   cf,
		causeLine:   cl,
		causeSource: cs,
	}
}

func evalExpectStmt(ev *Evaluator, item Stmt, env *Env) expectEvalResult {
	switch c := item.(type) {
	case *CheckIsStmt:
		actual, errA := ev.EvalExpr(c.Actual, env)
		if errA != nil {
			return expectErrResult(c.Line, buildVarsDetail(ev, []Expr{c.Actual, c.Expected}, errMessage(errA), env), fmt.Sprintf("Line %d ('is'): %v", c.Line, errA), errA)
		}
		expected, errE := ev.EvalExpr(c.Expected, env)
		if errE != nil {
			return expectErrResult(c.Line, buildVarsDetail(ev, []Expr{c.Actual, c.Expected}, errMessage(errE), env), fmt.Sprintf("Line %d ('is'): %v", c.Line, errE), errE)
		}
		matched, errM := ev.evalIs(actual, expected, c.Line, c.Col)
		if errM != nil {
			return expectErrResult(c.Line, buildVarsDetail(ev, []Expr{c.Actual, c.Expected}, errMessage(errM), env), fmt.Sprintf("Line %d ('is'): %v", c.Line, errM), errM)
		}
		if matched {
			return expectEvalResult{handled: true, passed: true, line: c.Line, passMsg: fmt.Sprintf("Line %d: %s (ok)", c.Line, FormatValue(actual))}
		}
		detail := buildVarsDetail(ev, []Expr{c.Actual, c.Expected}, "", env)
		if detail == "" {
			detail = fmt.Sprintf("%s is not %s", FormatValue(actual), FormatValue(expected))
		}
		return expectEvalResult{handled: true, line: c.Line, varsDetail: detail, failMsg: fmt.Sprintf("Line %d: %s", c.Line, detail)}

	case *CheckIsNotStmt:
		actual, errA := ev.EvalExpr(c.Actual, env)
		if errA != nil {
			return expectErrResult(c.Line, buildVarsDetail(ev, []Expr{c.Actual, c.Unexpected}, errMessage(errA), env), fmt.Sprintf("Line %d ('is not'): %v", c.Line, errA), errA)
		}
		unexpected, errU := ev.EvalExpr(c.Unexpected, env)
		if errU != nil {
			return expectErrResult(c.Line, buildVarsDetail(ev, []Expr{c.Actual, c.Unexpected}, errMessage(errU), env), fmt.Sprintf("Line %d ('is not'): %v", c.Line, errU), errU)
		}
		matched, errM := ev.evalIs(actual, unexpected, c.Line, c.Col)
		if errM != nil {
			return expectErrResult(c.Line, buildVarsDetail(ev, []Expr{c.Actual, c.Unexpected}, errMessage(errM), env), fmt.Sprintf("Line %d ('is not'): %v", c.Line, errM), errM)
		}
		if !matched {
			return expectEvalResult{handled: true, passed: true, line: c.Line, passMsg: fmt.Sprintf("Line %d: %s != %s (ok)", c.Line, FormatValue(actual), FormatValue(unexpected))}
		}
		detail := buildVarsDetail(ev, []Expr{c.Actual, c.Unexpected}, "", env)
		if detail == "" {
			detail = fmt.Sprintf("both sides evaluated to %s", FormatValue(actual))
		}
		return expectEvalResult{handled: true, line: c.Line, varsDetail: detail, failMsg: fmt.Sprintf("Line %d: %s", c.Line, detail)}

	case *CheckCondStmt:
		val, err := ev.EvalExpr(c.Condition, env)
		if err != nil {
			return expectErrResult(c.Line, buildVarsDetail(ev, []Expr{c.Condition}, errMessage(err), env), fmt.Sprintf("Line %d: %v", c.Line, err), err)
		}
		b, ok := val.(bool)
		if !ok {
			return expectEvalResult{handled: true, line: c.Line, varsDetail: buildVarsDetail(ev, []Expr{c.Condition}, fmt.Sprintf("got %s instead of condition", TypeName(val)), env), failMsg: fmt.Sprintf("Line %d: assertion must be a condition, got %s", c.Line, TypeName(val))}
		}
		if b {
			return expectEvalResult{handled: true, passed: true, line: c.Line, passMsg: fmt.Sprintf("Line %d: condition holds (ok)", c.Line)}
		}
		suffix := condComparisonSuffix(ev, c.Condition, env)
		detail := buildVarsDetail(ev, []Expr{c.Condition}, suffix, env)
		return expectEvalResult{handled: true, line: c.Line, varsDetail: detail, failMsg: fmt.Sprintf("Line %d: %s", c.Line, detail)}
	}
	return expectEvalResult{}
}

func errMessage(err error) string {
	if easeErr, ok := errors.AsType[*EaseError](err); ok {
		return easeErr.Message
	}
	return err.Error()
}

func condComparisonSuffix(ev *Evaluator, cond Expr, env *Env) string {
	be, ok := cond.(*BinaryExpr)
	if !ok {
		return ""
	}
	switch be.Op {
	case "<", "<=", ">", ">=", "is", "is-not":
		lv, errL := ev.EvalExpr(be.Left, env)
		rv, errR := ev.EvalExpr(be.Right, env)
		if errL != nil || errR != nil {
			return ""
		}
		op := be.Op
		if op == "is-not" {
			op = "is not"
		}
		return fmt.Sprintf("(%s %s %s)", FormatValue(lv), op, FormatValue(rv))
	}
	return ""
}

func buildVarsDetail(ev *Evaluator, exprs []Expr, suffix string, env *Env) string {
	seen := make(map[string]bool)
	var parts []string

	addVar := func(label string, val Value) {
		if seen[label] {
			return
		}
		seen[label] = true
		parts = append(parts, fmt.Sprintf("%s = %s", label, formatDetailValue(val)))
	}

	var visit func(e Expr) (descend, cont bool)
	visit = func(e Expr) (bool, bool) {
		switch ex := e.(type) {
		case *IdentExpr:
			if ev.global != nil {
				if _, isFunc := ev.global.LookupFunc(ex.Name); isFunc {
					return false, true
				}
			}
			if _, isBuiltin := builtinArities[ex.Name]; isBuiltin {
				return false, true
			}
			if val, ok := env.Lookup(ex.Name); ok {
				if rv, isRec := val.(*RecordValue); isRec && rv.IsPrototype {
					return false, true
				}
				if _, isUnion := val.(*UnionValue); isUnion {
					return false, true
				}
				addVar(ex.Name, val)
			}
			return false, true
		case *FieldExpr:
			if path, ok := fieldExprPath(ex); ok {
				if val, err := ev.EvalExpr(ex, env); err == nil {
					addVar(path, val)
					return false, true
				}
			}
		case *WhereExpr:
			walkExprCtrl(ex.Target, nil, visit)
			return false, true
		case *SwarmLoopExpr, *TypedSequenceExpr, *MatchExpr:
			return false, true
		}
		return true, true
	}

	for _, e := range exprs {
		walkExprCtrl(e, nil, visit)
	}

	if itVal, hasIt := env.Lookup("it"); hasIt && !seen["it"] {
		addVar("it", itVal)
	}

	joined := strings.Join(parts, ", ")
	if suffix != "" {
		if joined != "" {
			if strings.HasPrefix(suffix, "(") {
				return joined + " " + suffix
			}
			return joined + " (" + suffix + ")"
		}
		return suffix
	}
	return joined
}

func fieldExprPath(fe *FieldExpr) (string, bool) {
	switch t := fe.Target.(type) {
	case *IdentExpr:
		return t.Name + "." + fe.Field, true
	case *FieldExpr:
		if prefix, ok := fieldExprPath(t); ok {
			return prefix + "." + fe.Field, true
		}
	}
	return "", false
}

func formatDetailValue(v Value) string {
	if s, ok := v.(string); ok {
		return fmt.Sprintf("%q", s)
	}
	return FormatValue(v)
}

// FormatFailure renders a failed CheckOutcome with its full enclosing block context chain.
func FormatFailure(r CheckOutcome, fileLabel, source string) string {
	var b strings.Builder
	loc := fmt.Sprintf("line %d", r.Line)
	if fileLabel != "" {
		loc = fmt.Sprintf("%s:%d", fileLabel, r.Line)
	}
	kind := "test"
	if r.Scope == "step" {
		kind = "step"
	}
	fmt.Fprintf(&b, "FAIL  %s %q (%s)\n", kind, r.TestTitle, loc)

	srcLines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")
	lines := r.ContextLines
	if len(lines) == 0 && r.Line > 0 {
		lines = []int{r.Line}
	}
	if len(lines) == 0 {
		if r.VarsDetail != "" {
			fmt.Fprintf(&b, "      -> %s\n", r.VarsDetail)
		}
		return b.String()
	}

	maxLine := slices.Max(lines)
	width := max(2, len(strconv.Itoa(maxLine)))
	lastIndent := ""

	for i, lineNo := range lines {
		lineText := ""
		if lineNo >= 1 && lineNo <= len(srcLines) {
			lineText = srcLines[lineNo-1]
		}
		indent := leadingWhitespace(lineText)
		if i > 0 && lineNo-lines[i-1] > 1 {
			fmt.Fprintf(&b, "  %*s | %s...\n", width, ".", indent)
		}
		fmt.Fprintf(&b, "  %*d | %s\n", width, lineNo, lineText)
		lastIndent = indent
	}

	if r.VarsDetail != "" {
		fmt.Fprintf(&b, "  %*s | %s-> %s\n", width, "", lastIndent, r.VarsDetail)
	}
	if r.CauseFile != "" && r.CauseLine > 0 {
		fmt.Fprintf(&b, "  at %s:%d\n", r.CauseFile, r.CauseLine)
		if r.CauseSource != "" {
			causeLines := strings.Split(strings.ReplaceAll(r.CauseSource, "\r\n", "\n"), "\n")
			if r.CauseLine <= len(causeLines) {
				causeWidth := max(2, len(strconv.Itoa(r.CauseLine)))
				fmt.Fprintf(&b, "  %*d | %s\n", causeWidth, r.CauseLine, causeLines[r.CauseLine-1])
			}
		}
	}
	return b.String()
}

func leadingWhitespace(s string) string {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return s[:i]
}
