package ease

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"slices"
)

const (
	bfsMaxStates      = 256
	bfsMaxTransitions = 1000
	bfsMaxDepth       = 12
	bfsMaxFiniteElem  = 32
)

type bfsNode struct {
	prefix []Value
	snap   map[string]Value
}

type bfsVisitedSet struct {
	buckets map[uint64][]map[string]Value
}

func newBFSVisitedSet() *bfsVisitedSet {
	return &bfsVisitedSet{buckets: make(map[uint64][]map[string]Value)}
}

func (vs *bfsVisitedSet) addIfNew(hash uint64, snap map[string]Value) bool {
	for _, existing := range vs.buckets[hash] {
		if snapshotsEqual(existing, snap) {
			return false
		}
	}
	vs.buckets[hash] = append(vs.buckets[hash], snap)
	return true
}

func snapshotsEqual(a, b map[string]Value) bool {
	if len(a) != len(b) {
		return false
	}
	for k, av := range a {
		bv, ok := b[k]
		if !ok || CompareValues(av, bv) != 0 {
			return false
		}
	}
	return true
}

func snapshotHashableState(env *Env, excludeName string) (map[string]Value, uint64, bool) {
	snap := env.SnapshotBindings()
	delete(snap, excludeName)
	keys := make([]string, 0, len(snap))
	for k, v := range snap {
		if !isHashableRuntimeValue(v) {
			return nil, 0, false
		}
		keys = append(keys, k)
	}
	slices.Sort(keys)

	h := fnv.New64a()
	var buf [8]byte
	for _, k := range keys {
		_, _ = h.Write([]byte(k))
		_, _ = h.Write([]byte{0})
		binary.LittleEndian.PutUint64(buf[:], HashValue(snap[k]))
		_, _ = h.Write(buf[:])
	}
	return snap, h.Sum64(), true
}

func restoreEnvFromSnapshot(parent *Env, snap map[string]Value) *Env {
	env := NewEnv(parent)
	for k, v := range snap {
		env.Define(k, v, true)
	}
	return env
}

func detectBFSTarget(blk *CheckBlock, domains []*propDomain) (int, *LoopStmt, bool) {
	if len(blk.Givens) != 1 || len(domains) != 1 {
		return -1, nil, false
	}
	dom := domains[0]
	if dom.kind != domSequence || dom.elem == nil || !dom.elem.isFinite {
		return -1, nil, false
	}
	if len(dom.elem.finiteVals) == 0 || len(dom.elem.finiteVals) > bfsMaxFiniteElem {
		return -1, nil, false
	}

	gName := blk.Givens[0].Name
	loopIdx := -1
	var loopStmt *LoopStmt
	for i, st := range blk.Body {
		ls, ok := st.(*LoopStmt)
		if !ok || ls.Iterable == nil {
			continue
		}
		id, isId := ls.Iterable.(*IdentExpr)
		if !isId || id.Name != gName {
			continue
		}
		if loopIdx >= 0 {
			return -1, nil, false
		}
		loopIdx = i
		loopStmt = ls
	}
	if loopIdx < 0 || loopStmt == nil {
		return -1, nil, false
	}
	if !isBFSBodyEligible(blk.Body, loopIdx, loopStmt, gName) {
		return -1, nil, false
	}
	return loopIdx, loopStmt, true
}

func isBFSBodyEligible(body []Stmt, loopIdx int, loopStmt *LoopStmt, gName string) bool {
	reads := make(map[string]bool)
	collectStmtReads(body[:loopIdx], reads)
	collectStmtReads(loopStmt.Body, reads)
	collectStmtReads(body[loopIdx+1:], reads)
	if reads[gName] {
		return false
	}
	for _, st := range body[loopIdx+1:] {
		switch st.(type) {
		case *CheckIsStmt, *CheckIsNotStmt, *CheckCondStmt:
		default:
			return false
		}
	}
	nestedLoop := false
	walkStmts(loopStmt.Body, func(st Stmt) bool {
		if ls, ok := st.(*LoopStmt); ok && ls.Iterable != nil {
			if id, isId := ls.Iterable.(*IdentExpr); isId && id.Name == gName {
				nestedLoop = true
				return false
			}
		}
		return true
	}, nil)
	return !nestedLoop
}

func stmtsAllowStatePruning(stmts []Stmt, prog *Program) bool {
	if prog == nil {
		return false
	}
	visited := make(map[string]bool)
	var queue []*FuncDecl
	pure := true

	scanStmts := func(list []Stmt) {
		walkStmts(list, func(st Stmt) bool {
			if _, ok := st.(*SpawnStmt); ok {
				pure = false
				return false
			}
			return true
		}, func(e Expr) bool {
			switch ex := e.(type) {
			case *TakeExpr:
				pure = false
				return false
			case *CallExpr:
				if !callIsPureForPruning(ex, prog, &queue, visited) {
					pure = false
					return false
				}
			}
			return true
		})
	}

	scanStmts(stmts)
	for pure && len(queue) > 0 {
		fn := queue[0]
		queue = queue[1:]
		scanStmts(fn.Body)
	}
	return pure
}

func callIsPureForPruning(ex *CallExpr, prog *Program, queue *[]*FuncDecl, visited map[string]bool) bool {
	if ex.Module == "" {
		if ex.Callee == "put" || ex.Callee == "close" {
			return false
		}
		for _, fn := range prog.Functions {
			if fn.Name == ex.Callee && !visited[fn.Name] {
				visited[fn.Name] = true
				*queue = append(*queue, fn)
			}
		}
		return true
	}
	for _, imp := range prog.Imports {
		alias := imp.Alias
		if alias == "" {
			alias = imp.Name
		}
		if alias != ex.Module {
			continue
		}
		if !imp.IsFileImport {
			switch imp.Name {
			case "random", "network", "system":
				return false
			}
			return true
		}
		if imp.ModuleProg != nil {
			for _, fn := range imp.ModuleProg.Functions {
				key := alias + ":" + fn.Name
				if fn.Name == ex.Callee && !visited[key] {
					visited[key] = true
					*queue = append(*queue, fn)
				}
			}
		}
	}
	return true
}

func (ev *Evaluator) tryRunPropertyBFS(
	blk *CheckBlock,
	prog *Program,
	domains []*propDomain,
	srcLines []string,
	report *CheckReport,
) bool {
	loopIdx, loopStmt, ok := detectBFSTarget(blk, domains)
	if !ok {
		return false
	}
	ev.runPropertyBFS(blk, prog, domains[0], loopIdx, loopStmt, srcLines, report)
	return true
}

type bfsStats struct {
	uniqueStates int
	transitions  int
	pruned       int
	maxDepth     int
	budgetHit    bool
	usePruning   bool
}

func (ev *Evaluator) runPropertyBFS(
	blk *CheckBlock,
	prog *Program,
	seqDom *propDomain,
	loopIdx int,
	loopStmt *LoopStmt,
	srcLines []string,
	report *CheckReport,
) {
	scopeName := fmt.Sprintf("test %q", blk.Title)
	g := blk.Givens[0]
	elemType := seqDom.elemType
	postExpects := blk.Body[loopIdx+1:]

	initEnv := NewEnv(ev.global)
	initEnv.Define(g.Name, NewSequence(elemType), false)
	setupRunner := &testRunner{
		ev: ev, srcLines: srcLines, report: &CheckReport{TestBlocks: 1},
		testTitle: blk.Title, scope: scopeName, contextLines: []int{blk.Line}, stopOnFail: true,
	}
	setupRunner.runStmts(blk.Body[:loopIdx], initEnv)
	if setupRunner.report.Failed > 0 {
		ev.recordBFSFailure(blk, g, loopStmt, nil, setupRunner.report.Results[0], 0, report)
		return
	}

	var passedLines []int
	seenPassedLine := make(map[int]bool)
	recordPassed := func(rep *CheckReport) {
		for _, r := range rep.Results {
			if r.Passed && !seenPassedLine[r.Line] {
				seenPassedLine[r.Line] = true
				passedLines = append(passedLines, r.Line)
			}
		}
	}

	if failOut, failed := evalBFSExpectList(ev, postExpects, initEnv, blk, srcLines, scopeName, recordPassed); failed {
		ev.recordBFSFailure(blk, g, loopStmt, nil, failOut, 0, report)
		return
	}

	initSnap, initHash, hashable := snapshotHashableState(initEnv, g.Name)
	usePruning := hashable && stmtsAllowStatePruning(loopStmt.Body, prog)
	stats := bfsStats{uniqueStates: 1, usePruning: usePruning}

	visited := newBFSVisitedSet()
	if usePruning {
		visited.addIfNew(initHash, initSnap)
	}
	queue := []bfsNode{{prefix: nil, snap: initSnap}}

	for len(queue) > 0 && stats.transitions < bfsMaxTransitions {
		node := queue[0]
		queue = queue[1:]
		if len(node.prefix) >= bfsMaxDepth {
			stats.budgetHit = true
			continue
		}
		for _, act := range seqDom.elem.finiteVals {
			if stats.transitions >= bfsMaxTransitions {
				stats.budgetHit = true
				break
			}
			stats.transitions++
			nextPrefix := append(slices.Clone(node.prefix), act)
			if len(nextPrefix) > stats.maxDepth {
				stats.maxDepth = len(nextPrefix)
			}

			stepEnv := restoreEnvFromSnapshot(ev.global, node.snap)
			stepEnv.Define(g.Name, NewSequence(elemType, nextPrefix...), false)

			loopRep := ev.runBFSLoopStep(blk, loopStmt, stepEnv, act, len(nextPrefix), srcLines, scopeName)
			if loopRep.Failed > 0 {
				ev.recordBFSFailure(blk, g, loopStmt, nextPrefix, loopRep.Results[0], stats.transitions, report)
				return
			}
			recordPassed(loopRep)

			if failOut, failed := evalBFSExpectList(ev, postExpects, stepEnv, blk, srcLines, scopeName, recordPassed); failed {
				ev.recordBFSFailure(blk, g, loopStmt, nextPrefix, failOut, stats.transitions, report)
				return
			}

			nextSnap, nextHash, nextHashable := snapshotHashableState(stepEnv, g.Name)
			if !nextHashable {
				stats.usePruning = false
				usePruning = false
				nextSnap = stepEnv.SnapshotBindings()
				delete(nextSnap, g.Name)
			}
			if usePruning && !visited.addIfNew(nextHash, nextSnap) {
				stats.pruned++
				continue
			}
			if stats.uniqueStates >= bfsMaxStates {
				stats.budgetHit = true
				continue
			}
			stats.uniqueStates++
			queue = append(queue, bfsNode{prefix: nextPrefix, snap: nextSnap})
		}
	}

	ev.logBFSTrace(scopeName, stats)
	for _, line := range passedLines {
		report.Total++
		report.Passed++
		report.Results = append(report.Results, CheckOutcome{
			Scope:     scopeName,
			TestTitle: blk.Title,
			Line:      line,
			CasesRun:  stats.transitions,
			Passed:    true,
			Message:   fmt.Sprintf("Line %d: passed %d transitions (%d states)", line, stats.transitions, stats.uniqueStates),
		})
	}
}

func (ev *Evaluator) runBFSLoopStep(
	blk *CheckBlock,
	loopStmt *LoopStmt,
	stepEnv *Env,
	act Value,
	stepNum int,
	srcLines []string,
	scopeName string,
) *CheckReport {
	rep := &CheckReport{TestBlocks: 1}
	runner := &testRunner{
		ev:           ev,
		srcLines:     srcLines,
		report:       rep,
		testTitle:    blk.Title,
		scope:        scopeName,
		contextLines: []int{blk.Line, loopStmt.Line},
		stopOnFail:   true,
	}
	loopEnv := NewEnv(stepEnv)
	loopEnv.Define("it", act, false)
	loopEnv.SetLoopIndex(float64(stepNum))
	runner.runStmts(loopStmt.Body, loopEnv)
	return rep
}

func evalBFSExpectList(
	ev *Evaluator,
	expects []Stmt,
	env *Env,
	blk *CheckBlock,
	srcLines []string,
	scopeName string,
	onPass func(*CheckReport),
) (CheckOutcome, bool) {
	if len(expects) == 0 {
		return CheckOutcome{}, false
	}
	rep := &CheckReport{TestBlocks: 1}
	runner := &testRunner{
		ev: ev, srcLines: srcLines, report: rep,
		testTitle: blk.Title, scope: scopeName, contextLines: []int{blk.Line}, stopOnFail: true,
	}
	runner.runStmts(expects, env)
	if rep.Failed > 0 {
		return rep.Results[0], true
	}
	onPass(rep)
	return CheckOutcome{}, false
}

func (ev *Evaluator) recordBFSFailure(
	blk *CheckBlock,
	g GivenBinding,
	loopStmt *LoopStmt,
	prefix []Value,
	failOut CheckOutcome,
	transitions int,
	report *CheckReport,
) {
	seqVal := NewSequence("", prefix...)
	seqText := FormatValue(seqVal)
	givenMap := map[string]string{g.Name: seqText}

	stepInfo := ""
	if len(prefix) > 0 {
		stepInfo = fmt.Sprintf(" (step %d/%d)", len(prefix), len(prefix))
	}
	varsDetail := fmt.Sprintf("given %s = %s%s", g.Name, seqText, stepInfo)
	if failOut.VarsDetail != "" {
		varsDetail += "; " + failOut.VarsDetail
	}

	ctx := make([]int, 0, 3+len(failOut.ContextLines))
	ctx = append(ctx, blk.Line, g.Line)
	if len(prefix) > 0 && !slices.Contains(failOut.ContextLines, loopStmt.Line) {
		ctx = append(ctx, loopStmt.Line)
	}
	for _, ln := range failOut.ContextLines {
		if ln != blk.Line && ln != g.Line {
			ctx = append(ctx, ln)
		}
	}

	failOut.ContextLines = ctx
	failOut.VarsDetail = varsDetail
	failOut.Given = givenMap
	failOut.CasesRun = transitions
	if ev.trace != nil {
		ev.logTrace("test %q: state-BFS found shortest failing prefix %s at transition %d", blk.Title, seqText, transitions)
	}

	report.Total++
	report.Failed++
	report.Results = append(report.Results, failOut)
}

func (ev *Evaluator) logBFSTrace(scopeName string, stats bfsStats) {
	if ev.trace == nil {
		return
	}
	note := ""
	if !stats.usePruning {
		note = " (pruning disabled)"
	} else if stats.budgetHit {
		note = " (budget reached; auxiliary state may vary per step)"
	}
	ev.logTrace("%s: state-BFS explored %d unique state(s), %d transition(s), %d pruned, max depth %d%s",
		scopeName, stats.uniqueStates, stats.transitions, stats.pruned, stats.maxDepth, note)
}
