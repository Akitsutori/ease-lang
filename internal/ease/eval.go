package ease

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

type reportSignal struct {
	val        Value
	loopStop   bool
	voidReturn bool
}

type lookupMissError struct {
	err error
}

func (e *lookupMissError) Error() string { return e.err.Error() }
func (e *lookupMissError) Unwrap() error { return e.err }

const (
	maxCallDepth     = 256
	maxListSize      = 1_000_000
	maxHTTPBodyBytes = 10 * 1024 * 1024
)

// Evaluator executes parsed Ease programs.
type Evaluator struct {
	source         string
	out            io.Writer
	trace          io.Writer
	ioMu           *sync.Mutex
	rt             *runtimeLifecycle
	isChild        bool
	inReader       *bufio.Reader
	modules        map[string]*Evaluator
	global         *Env
	callDepth      int
	inSwarmWorker  bool
	initErr        error
	headlessScreen bool
	headlessNet    bool
	headlessAudio  bool
	httpClient     *http.Client
	programArgs    []string
	programEnv     []string
	filePath       string
	debug          *DebugController
}

// SetHeadlessScreen toggles headless screen simulation for `--ci` / CI tests.
func (ev *Evaluator) SetHeadlessScreen(headless bool) {
	ev.headlessScreen = headless
	for _, modEv := range ev.modules {
		modEv.SetHeadlessScreen(headless)
	}
}

// SetHeadlessNet toggles headless TCP listener simulation for `--ci` mode.
func (ev *Evaluator) SetHeadlessNet(headless bool) {
	ev.headlessNet = headless
	for _, modEv := range ev.modules {
		modEv.SetHeadlessNet(headless)
	}
}

// SetHeadlessAudio toggles silent headless audio simulation for `--ci` / CI tests.
func (ev *Evaluator) SetHeadlessAudio(headless bool) {
	ev.headlessAudio = headless
	for _, modEv := range ev.modules {
		modEv.SetHeadlessAudio(headless)
	}
}

// Close releases any active OS resources (such as an open screen window, idle HTTP connections, and background workers).
func (ev *Evaluator) Close() {
	if !ev.isChild && ev.rt != nil {
		ev.rt.abort()
		ev.rt.wg.Wait()
	}
	if ev.httpClient != nil {
		ev.httpClient.CloseIdleConnections()
	}
	for _, modEv := range ev.modules {
		modEv.Close()
	}
}

// SetTrace enables live execution trace logging to `w` (pass nil to disable).
func (ev *Evaluator) SetTrace(w io.Writer) {
	ev.trace = w
	for _, modEv := range ev.modules {
		modEv.SetTrace(w)
	}
}

func (ev *Evaluator) logTrace(format string, args ...any) {
	if ev.trace != nil {
		if ev.ioMu != nil {
			ev.ioMu.Lock()
			defer ev.ioMu.Unlock()
		}
		fmt.Fprintf(ev.trace, "[trace] "+format+"\n", args...)
	}
}

func (ev *Evaluator) writeOutString(s string) {
	if s == "" {
		return
	}
	if ev.ioMu != nil && !ev.inSwarmWorker {
		ev.ioMu.Lock()
		defer ev.ioMu.Unlock()
	}
	fmt.Fprint(ev.out, s)
}

// NewEvaluator creates an Evaluator for `prog` writing `say` output to `out` and reading `ask` from os.Stdin.
func NewEvaluator(source string, prog *Program, out io.Writer) *Evaluator {
	return NewEvaluatorWithInput(source, prog, os.Stdin, out)
}

// NewEvaluatorWithInput creates an Evaluator reading `ask` input from `in` and writing `say` output to `out`.
func NewEvaluatorWithInput(source string, prog *Program, in io.Reader, out io.Writer) *Evaluator {
	return newEvaluatorWithOptions(source, prog, in, out, nil, nil, "", nil)
}

func newEvaluatorWithOptions(source string, prog *Program, in io.Reader, out io.Writer, args []string, env []string, filePath string, dbg *DebugController) *Evaluator {
	if out == nil {
		out = os.Stdout
	}
	if in == nil {
		in = os.Stdin
	}
	ev := &Evaluator{
		source:      source,
		out:         out,
		ioMu:        &sync.Mutex{},
		rt:          newRuntimeLifecycle(),
		inReader:    bufio.NewReader(in),
		modules:     make(map[string]*Evaluator),
		global:      NewEnv(nil),
		httpClient:  &http.Client{},
		programArgs: slices.Clone(args),
		programEnv:  slices.Clone(env),
		filePath:    filePath,
		debug:       dbg,
	}
	if err := ev.RegisterDeclarations(prog); err != nil {
		ev.initErr = err
	}
	return ev
}

// RegisterDeclarations registers functions, record blueprints, and union types from `prog`
// into the evaluator's existing global scope without resetting existing bindings.
func (ev *Evaluator) RegisterDeclarations(prog *Program) error {
	if prog == nil {
		return nil
	}
	for _, imp := range prog.Imports {
		if imp.ModuleProg == nil {
			continue
		}
		alias := imp.Alias
		if alias == "" {
			alias = imp.Name
		}
		if _, exists := ev.modules[alias]; exists {
			continue
		}
		modPath := ""
		if imp.IsFileImport && ev.filePath != "" && imp.Path != "" {
			modPath = filepath.Join(filepath.Dir(ev.filePath), filepath.FromSlash(imp.Path))
		}
		modEv := newEvaluatorWithOptions(imp.ModuleSource, imp.ModuleProg, ev.inReader, ev.out, ev.programArgs, ev.programEnv, modPath, ev.debug)
		modEv.ioMu = ev.ioMu
		modEv.rt = ev.rt
		modEv.isChild = true
		modEv.httpClient = ev.httpClient
		modEv.SetHeadlessScreen(ev.headlessScreen)
		modEv.SetHeadlessNet(ev.headlessNet)
		modEv.SetHeadlessAudio(ev.headlessAudio)
		modEv.SetTrace(ev.trace)
		if modEv.initErr != nil {
			return modEv.initErr
		}
		modVal := &ModuleValue{
			Name:   alias,
			Env:    modEv.global,
			Source: imp.ModuleSource,
		}
		ev.modules[alias] = modEv
		ev.global.Define(alias, modVal, false)
	}
	for _, fn := range prog.Functions {
		ev.global.SetFunc(fn.Name, fn)
	}
	type declItem struct {
		imported bool
		name     string
		line     int
		seq      int
		def      *DefDecl
		union    *UnionDecl
	}
	var importedItems []declItem
	var localItems []declItem
	seq := 0
	for _, d := range prog.Defs {
		it := declItem{imported: d.Imported, name: d.Name, line: d.Line, seq: seq, def: d}
		if d.Imported {
			importedItems = append(importedItems, it)
		} else {
			localItems = append(localItems, it)
		}
		seq++
	}
	for _, u := range prog.Unions {
		it := declItem{imported: u.Imported, name: u.Name, line: u.Line, seq: seq, union: u}
		if u.Imported {
			importedItems = append(importedItems, it)
		} else {
			localItems = append(localItems, it)
		}
		seq++
	}

	// Topologically order local defs/unions so top-down declarations work in any order.
	localByName := make(map[string]int, len(localItems))
	for i, it := range localItems {
		localByName[it.name] = i
	}
	inDegree := make([]int, len(localItems))
	dependents := make([][]int, len(localItems))
	addEdge := func(fromIdx, depIdx int) {
		if fromIdx == depIdx {
			return
		}
		for _, prev := range dependents[depIdx] {
			if prev == fromIdx {
				return
			}
		}
		dependents[depIdx] = append(dependents[depIdx], fromIdx)
		inDegree[fromIdx]++
	}
	var collectDeps func(expr Expr, ownerIdx int)
	collectDeps = func(expr Expr, ownerIdx int) {
		if expr == nil {
			return
		}
		switch ex := expr.(type) {
		case *IdentExpr:
			if depIdx, ok := localByName[ex.Name]; ok {
				addEdge(ownerIdx, depIdx)
			}
		case *TypedSequenceExpr:
			if depIdx, ok := localByName[ex.ElemType]; ok {
				addEdge(ownerIdx, depIdx)
			}
			for _, row := range ex.Rows {
				for _, u := range row {
					collectDeps(u.Value, ownerIdx)
				}
			}
		case *MapExpr:
			if depIdx, ok := localByName[ex.ValType]; ok {
				addEdge(ownerIdx, depIdx)
			}
			if depIdx, ok := localByName[ex.KeyType]; ok {
				addEdge(ownerIdx, depIdx)
			}
			for _, ent := range ex.Entries {
				collectDeps(ent.Key, ownerIdx)
				collectDeps(ent.Value, ownerIdx)
			}
		case *GridExpr:
			if depIdx, ok := localByName[ex.ElemType]; ok {
				addEdge(ownerIdx, depIdx)
			}
			collectDeps(ex.WidthExpr, ownerIdx)
			collectDeps(ex.HeightExpr, ownerIdx)
			collectDeps(ex.FillExpr, ownerIdx)
			for _, row := range ex.Rows {
				for _, cell := range row {
					collectDeps(cell, ownerIdx)
				}
			}
		case *WithExpr:
			collectDeps(ex.Base, ownerIdx)
			for _, u := range ex.Updates {
				collectDeps(u.Value, ownerIdx)
			}
		case *LookupExpr:
			collectDeps(ex.Index, ownerIdx)
			collectDeps(ex.Index2, ownerIdx)
			collectDeps(ex.Target, ownerIdx)
			collectDeps(ex.Fallback, ownerIdx)
		case *UpdateExpr:
			collectDeps(ex.Target, ownerIdx)
			collectDeps(ex.Index2, ownerIdx)
			collectDeps(ex.Where, ownerIdx)
			collectDeps(ex.Index, ownerIdx)
			collectDeps(ex.Val, ownerIdx)
			for _, u := range ex.Updates {
				collectDeps(u.Value, ownerIdx)
			}
		case *SortByExpr:
			collectDeps(ex.Target, ownerIdx)
			for _, k := range ex.Keys {
				collectDeps(k, ownerIdx)
			}
		case *SequenceExpr:
			for _, el := range ex.Elements {
				collectDeps(el, ownerIdx)
			}
		case *UnaryExpr:
			collectDeps(ex.Right, ownerIdx)
		case *BinaryExpr:
			collectDeps(ex.Left, ownerIdx)
			collectDeps(ex.Right, ownerIdx)
		case *CallExpr:
			for _, a := range ex.Args {
				collectDeps(a, ownerIdx)
			}
		case *TextPatternExpr:
			for _, seg := range ex.Segments {
				if seg.IsExpr {
					collectDeps(seg.TypeRef, ownerIdx)
				}
			}
		case *NumberConstraintExpr:
			for _, b := range ex.Bounds {
				collectDeps(b.Value, ownerIdx)
			}
		}
	}
	for i, it := range localItems {
		if it.def != nil {
			for _, f := range it.def.Fields {
				for _, opt := range f.Allowed {
					collectDeps(opt, i)
				}
				collectDeps(f.Default, i)
			}
		} else if it.union != nil {
			for _, ve := range it.union.Variants {
				collectDeps(ve, i)
			}
		}
	}

	var orderedLocal []declItem
	placed := make([]bool, len(localItems))
	var queue []int
	for i := range localItems {
		if inDegree[i] == 0 {
			queue = append(queue, i)
		}
	}
	for len(queue) > 0 {
		idx := queue[0]
		queue = queue[1:]
		placed[idx] = true
		orderedLocal = append(orderedLocal, localItems[idx])
		for _, depOf := range dependents[idx] {
			inDegree[depOf]--
			if inDegree[depOf] == 0 {
				queue = append(queue, depOf)
			}
		}
	}
	// If mutual `list as ...` references form a cycle among remaining items,
	// pre-register empty record placeholders before evaluating fields.
	for i, it := range localItems {
		if !placed[i] && it.def != nil {
			ev.global.Define(it.def.Name, &RecordValue{
				TypeName:    it.def.Name,
				Fields:      make(map[string]Value),
				Allowed:     make(map[string][]Value),
				IsPrototype: true,
			}, false)
		}
	}
	for i, it := range localItems {
		if !placed[i] {
			orderedLocal = append(orderedLocal, it)
		}
	}

	items := make([]declItem, 0, len(importedItems)+len(orderedLocal))
	items = append(items, importedItems...)
	items = append(items, orderedLocal...)

	for _, item := range items {
		if item.def != nil {
			def := item.def
			fields := make(map[string]Value, len(def.Fields))
			allowed := make(map[string][]Value)
			required := make(map[string]bool)
			order := make([]string, 0, len(def.Fields))
			for _, f := range def.Fields {
				order = append(order, f.Name)
				if f.Required {
					required[f.Name] = true
				}
				if len(f.Allowed) > 0 {
					var opts []Value
					for _, optExpr := range f.Allowed {
						optVals, err := ev.evalUnionVariantExpr(optExpr, ev.global)
						if err != nil {
							return err
						}
						opts = append(opts, optVals...)
					}
					allowed[f.Name] = opts
					fields[f.Name] = defaultValueForUnionOption(opts[0])
					continue
				}
				if id, isId := f.Default.(*IdentExpr); isId && (id.Name == "number" || id.Name == "text") {
					bt := BaseTypeValue(id.Name)
					allowed[f.Name] = []Value{bt}
					fields[f.Name] = defaultValueForUnionOption(bt)
					required[f.Name] = true
					continue
				}
				val, err := ev.EvalExpr(f.Default, ev.global)
				if err != nil {
					return err
				}
				if uVal, isUnion := val.(*UnionValue); isUnion {
					opts := make([]Value, len(uVal.Values))
					copy(opts, uVal.Values)
					allowed[f.Name] = opts
					if len(opts) > 0 {
						fields[f.Name] = defaultValueForUnionOption(opts[0])
					} else {
						fields[f.Name] = nil
					}
					continue
				}
				if _, isNR := val.(*NumberRangeValue); isNR {
					allowed[f.Name] = []Value{val}
					fields[f.Name] = nil
					required[f.Name] = true
					continue
				}
				if _, isTP := val.(*TextPatternValue); isTP {
					allowed[f.Name] = []Value{val}
					fields[f.Name] = nil
					required[f.Name] = true
					continue
				}
				fields[f.Name] = instantiateRecordValue(val)
			}
			ev.global.Define(def.Name, &RecordValue{
				TypeName:    def.Name,
				Fields:      fields,
				Allowed:     allowed,
				Required:    required,
				Order:       order,
				IsPrototype: true,
			}, false)
		} else if item.union != nil {
			u := item.union
			vals := make([]Value, 0, len(u.Variants))
			for _, ve := range u.Variants {
				vItems, err := ev.evalUnionVariantExpr(ve, ev.global)
				if err != nil {
					return err
				}
				vals = append(vals, vItems...)
			}
			if len(vals) == 1 {
				if tp, ok := vals[0].(*TextPatternValue); ok && tp != nil {
					tp.TypeName = u.Name
					if tp.Pattern != nil {
						tp.Pattern.name = u.Name
					}
				} else if nr, ok := vals[0].(*NumberRangeValue); ok && nr != nil {
					nr.TypeName = u.Name
				}
			}
			ev.global.Define(u.Name, &UnionValue{
				TypeName: u.Name,
				Values:   vals,
			}, false)
		}
	}
	orderedConsts, err := toposortConsts(prog.Body, ev.source)
	if err != nil {
		return err
	}
	for _, cs := range orderedConsts {
		val, err := ev.EvalExpr(cs.Value, ev.global)
		if err != nil {
			return err
		}
		if err := ev.checkNotConditionValue(val, cs.Line, cs.Col); err != nil {
			return err
		}
		ev.global.Define(cs.Name, val, false)
	}
	return nil
}

func instantiateRecordValue(v Value) Value {
	if lv, ok := v.(*SequenceValue); ok && lv != nil {
		elems := make([]Value, lv.Len())
		lv.ForEach(func(i int, el Value) bool {
			elems[i] = instantiateRecordValue(el)
			return true
		})
		return NewSequence(lv.ElemType, elems...)
	}
	if mv, ok := v.(*MapValue); ok && mv != nil {
		res := NewMap(mv.KeyType, mv.ValType)
		res.ValIsBoolUnion = mv.ValIsBoolUnion
		mv.ForEachSorted(func(k, val Value) bool {
			res, _ = res.Insert(instantiateRecordValue(k), instantiateRecordValue(val))
			return true
		})
		return res
	}
	if gv, ok := v.(*GridValue); ok && gv != nil {
		elems := make([]Value, 0, gv.Len())
		gv.Cells.ForEach(func(_ int, el Value) bool {
			elems = append(elems, instantiateRecordValue(el))
			return true
		})
		return &GridValue{ElemType: gv.ElemType, Width: gv.Width, Height: gv.Height, Cells: NewSequence(gv.ElemType, elems...)}
	}
	if gc, ok := v.(*GridCellValue); ok && gc != nil {
		return &GridCellValue{X: gc.X, Y: gc.Y, Val: instantiateRecordValue(gc.Val)}
	}
	rec, ok := v.(*RecordValue)
	if !ok || rec == nil || !rec.IsPrototype {
		return v
	}
	fieldsCopy := make(map[string]Value, len(rec.Fields))
	for k, fv := range rec.Fields {
		fieldsCopy[k] = instantiateRecordValue(fv)
	}
	orderCopy := make([]string, len(rec.Order))
	copy(orderCopy, rec.Order)
	return &RecordValue{
		TypeName:    rec.TypeName,
		Fields:      fieldsCopy,
		Allowed:     rec.Allowed,
		Order:       orderCopy,
		IsPrototype: false,
	}
}

func (ev *Evaluator) evalUnionVariantExpr(expr Expr, env *Env) ([]Value, error) {
	if id, ok := expr.(*IdentExpr); ok {
		if id.Name == "text" || id.Name == "number" {
			return []Value{BaseTypeValue(id.Name)}, nil
		}
	}
	val, err := ev.EvalExpr(expr, env)
	if err != nil {
		return nil, err
	}
	if subUnion, ok := val.(*UnionValue); ok {
		out := make([]Value, len(subUnion.Values))
		copy(out, subUnion.Values)
		return out, nil
	}
	return []Value{val}, nil
}

func defaultValueForUnionOption(opt Value) Value {
	switch o := opt.(type) {
	case *NumberRangeValue, *TextPatternValue:
		return nil
	case BaseTypeValue:
		if o == "number" {
			return float64(0)
		}
		return ""
	case *RecordValue:
		fieldsCopy := make(map[string]Value, len(o.Fields))
		for k, v := range o.Fields {
			fieldsCopy[k] = instantiateRecordValue(v)
		}
		orderCopy := make([]string, len(o.Order))
		copy(orderCopy, o.Order)
		return &RecordValue{
			TypeName:    o.TypeName,
			Fields:      fieldsCopy,
			Allowed:     o.Allowed,
			Order:       orderCopy,
			IsPrototype: false,
		}
	default:
		return opt
	}
}

// EvalProgramWithInput parses and executes `source` with custom stdin/stdout streams.
func EvalProgramWithInput(source string, in io.Reader, out io.Writer) (Value, error) {
	return EvalProgramWithTrace(source, in, out, nil)
}

// EvalOptions configures program execution for CLI and embedded runs.
type EvalOptions struct {
	In       io.Reader
	Out      io.Writer
	Trace    io.Writer
	Headless bool
	Args     []string
	Env      []string
	Debug    *DebugController
}

// EvalProgramWithOptions parses and executes `source` resolved relative to `filePath` with `opts`.
func EvalProgramWithOptions(source string, filePath string, opts EvalOptions) (Value, error) {
	return evalProgramWithOptions(source, filePath, opts.In, opts.Out, opts.Trace, opts.Headless, opts.Args, opts.Env, opts.Debug)
}

// EvalProgramWithTrace parses and executes `source` with custom stdin, stdout, and optional trace output.
func EvalProgramWithTrace(source string, in io.Reader, out io.Writer, trace io.Writer) (Value, error) {
	return evalProgramWithOptions(source, "", in, out, trace, false, nil, nil, nil)
}

// EvalProgramWithTraceFromFile parses and executes `source` resolved relative to `filePath`.
func EvalProgramWithTraceFromFile(source string, filePath string, in io.Reader, out io.Writer, trace io.Writer) (Value, error) {
	return evalProgramWithOptions(source, filePath, in, out, trace, false, nil, nil, nil)
}

// EvalProgramHeadlessWithTrace parses and executes `source` with headless screen simulation.
func EvalProgramHeadlessWithTrace(source string, in io.Reader, out io.Writer, trace io.Writer) (Value, error) {
	return evalProgramWithOptions(source, "", in, out, trace, true, nil, nil, nil)
}

// EvalProgramHeadlessWithTraceFromFile parses and executes `source` resolved relative to `filePath` with headless screen simulation.
func EvalProgramHeadlessWithTraceFromFile(source string, filePath string, in io.Reader, out io.Writer, trace io.Writer) (Value, error) {
	return evalProgramWithOptions(source, filePath, in, out, trace, true, nil, nil, nil)
}

func evalProgramWithOptions(source string, filePath string, in io.Reader, out io.Writer, trace io.Writer, headless bool, args []string, env []string, dbg *DebugController) (Value, error) {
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
	ev := newEvaluatorWithOptions(source, prog, in, out, args, env, filePath, dbg)
	if dbg != nil {
		dbg.setProgramContext(prog, source, ev)
		dbg.PushFrame("<main>", filePath, 1, 1, ev.global)
		defer dbg.PopFrame()
	}
	defer ev.Close()
	ev.SetHeadlessScreen(headless)
	ev.SetHeadlessNet(headless)
	ev.SetHeadlessAudio(headless)
	ev.SetTrace(trace)
	ev.logTrace("parsed %d def(s), %d function(s), %d check block(s), %d top-level statement(s)",
		len(prog.Defs), len(prog.Functions), len(prog.Checks), len(prog.Body))
	res, execErr := ev.ExecStatements(prog.Body, ev.global)
	if execErr != nil {
		if headless && isAskEOFError(execErr) {
			ev.logTrace("headless execution stopped on interactive 'ask' (EOF)")
			ev.Close()
			return nil, nil
		}
		ev.Close()
		return nil, execErr
	}
	if wErr := ev.WaitWorkers(); wErr != nil {
		return nil, wErr
	}
	return res, nil
}

// EvalProgram parses and executes `source`, writing `say` output to `out`.
func EvalProgram(source string, out io.Writer) (Value, error) {
	return evalProgramWithOptions(source, "", os.Stdin, out, nil, false, nil, nil, nil)
}

// EvalProgramFromFile parses and executes `source` resolved relative to `filePath`, writing `say` output to `out`.
func EvalProgramFromFile(source string, filePath string, out io.Writer) (Value, error) {
	return evalProgramWithOptions(source, filePath, os.Stdin, out, nil, false, nil, nil, nil)
}

// ExecTopLevel runs a sequence of top-level statements in the evaluator's global environment.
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

func (ev *Evaluator) execStmt(stmt Stmt, env *Env) (Value, *reportSignal, error) {
	line, col := stmt.Pos()
	if ev.debug != nil && !ev.inSwarmWorker {
		if err := ev.debug.BeforeStmt(ev.filePath, line, col, env); err != nil {
			return nil, nil, err
		}
	}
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
	}
	switch s := stmt.(type) {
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
		if s.Iterable == nil {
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
		iterVal, err := ev.EvalExpr(s.Iterable, env)
		if err != nil {
			return nil, nil, err
		}
		var iterItems []Value
		var isSeq bool
		switch c := iterVal.(type) {
		case *SequenceValue:
			isSeq = true
			iterItems = c.ToSlice()
		case *SetValue:
			iterItems = c.ToSortedSlice()
		case *BagValue:
			iterItems = c.ToSortedSlice()
		case *MapValue:
			entries := c.ToSortedEntries()
			iterItems = make([]Value, len(entries))
			for i, ent := range entries {
				iterItems[i] = &MapEntryValue{Key: ent.Key, Val: ent.Value}
			}
		case *GridValue:
			iterItems = make([]Value, 0, c.Len())
			c.ForEachRowMajor(func(x, y int, v Value) bool {
				iterItems = append(iterItems, &GridCellValue{X: float64(x), Y: float64(y), Val: v})
				return true
			})
		default:
			line, col := s.Iterable.Pos()
			if nFloat, isNum := iterVal.(float64); isNum {
				return nil, nil, newError(
					"TypeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("'for each in' requires a sequence or range, got number. Use 'for each in range 1 %s' instead.", FormatValue(nFloat)),
					fmt.Sprintf("Write: for each in range 1 %s ... end", FormatValue(nFloat)),
				)
			}
			return nil, nil, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("'for each in' requires a sequence, set, bag, or range, got %s", TypeName(iterVal)),
				"Iterate over a container like 'for each in xs ... end' or a range like 'for each in range 1 5 ... end'.",
			)
		}
		var last Value
		var loopSig *reportSignal
		var loopErr error
		for idx, item := range iterItems {
			loopEnv := NewEnv(env)
			loopEnv.Define("it", item, false)
			if isSeq {
				loopEnv.SetLoopIndex(float64(idx + 1))
			}
			val, sig, err := ev.execBlock(s.Body, loopEnv)
			if err != nil {
				last = val
				loopErr = err
				break
			}
			if sig != nil {
				if sig.loopStop {
					break
				}
				last = val
				loopSig = sig
				break
			}
			last = val
		}
		if loopErr != nil {
			return last, nil, loopErr
		}
		if loopSig != nil {
			return last, loopSig, nil
		}
		return last, nil, nil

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
				val, sig, err := ev.execBlock(s.Body, NewEnv(env))
				if err != nil || sig != nil {
					return val, sig, err
				}
				return nil, nil, nil
			}
			if len(s.ElseBody) > 0 {
				val, sig, err := ev.execBlock(s.ElseBody, NewEnv(env))
				if err != nil || sig != nil {
					return val, sig, err
				}
			}
			return nil, nil, nil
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
		if len(s.ElseBody) > 0 {
			val, sig, err := ev.execBlock(s.ElseBody, NewEnv(env))
			if err != nil || sig != nil {
				return val, sig, err
			}
		}
		return nil, nil, nil

	case *MatchStmt:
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
				val, sig, err := ev.execBlock(arm.Body, armEnv)
				if err != nil || sig != nil {
					return val, sig, err
				}
				return nil, nil, nil
			}
			return ev.execStmt(arm.Action, armEnv)
		}
		if len(s.ElseBody) > 0 {
			val, sig, err := ev.execBlock(s.ElseBody, NewEnv(env))
			if err != nil || sig != nil {
				return val, sig, err
			}
		}
		return nil, nil, nil

	default:
		line, col := stmt.Pos()
		return nil, nil, newError("RuntimeError", line, col, ev.source, "Unsupported statement", "")
	}
}

// EvalExpr evaluates a single expression node inside `env`.
func (ev *Evaluator) EvalExpr(expr Expr, env *Env) (Value, error) {
	switch e := expr.(type) {
	case *NumberExpr:
		return e.Value, nil
	case *StringExpr:
		return e.Value, nil
	case *InterpStringExpr:
		var b strings.Builder
		for _, part := range e.Parts {
			if !part.IsExpr {
				b.WriteString(part.Text)
				continue
			}
			val, err := ev.EvalExpr(part.Expr, env)
			if err != nil {
				return nil, err
			}
			if !isAtomicEaseValue(val) {
				pLine, pCol := part.Expr.Pos()
				if pLine == 0 {
					pLine, pCol = e.Line, e.Col
				}
				return nil, newError(
					"TypeError",
					pLine,
					pCol,
					ev.source,
					fmt.Sprintf("Cannot interpolate %s into text", TypeName(val)),
					"String interpolation '{...}' only allows atomic values (text, number). Interpolate a field like '{hero.hp}' or use '<value> as json'.",
				)
			}
			b.WriteString(FormatValue(val))
		}
		return b.String(), nil
	case *BoolExpr:
		return e.Value, nil
	case *IdentExpr:
		val, ok, blockedKind := env.lookupCheckedKind(e.Name)
		if !ok {
			if blockedKind == 2 {
				return nil, newError(
					"RuntimeError",
					e.Line,
					e.Col,
					ev.source,
					fmt.Sprintf("Cannot modify outer variable %q inside 'swarm loop'", e.Name),
					fmt.Sprintf("Assign to a different local variable name instead of reusing outer %q.", e.Name),
				)
			}
			if blockedKind == 1 {
				return nil, newError(
					"RuntimeError",
					e.Line,
					e.Col,
					ev.source,
					fmt.Sprintf("Cannot modify global '%s' inside a function; pass it in and return the new value instead.", e.Name),
					fmt.Sprintf("If you intended a local variable, assign '%s = ...' before reading it.", e.Name),
				)
			}
			if itVal, hasIt := env.Lookup("it"); hasIt {
				if rec, isRec := itVal.(*RecordValue); isRec && rec != nil {
					if _, hasField := rec.Fields[e.Name]; hasField {
						return nil, newError(
							"RuntimeError",
							e.Line,
							e.Col,
							ev.source,
							fmt.Sprintf("Unknown variable %q (field %q belongs to loop item 'it' of type %s — write 'it.%s')", e.Name, e.Name, rec.TypeName, e.Name),
							fmt.Sprintf("Record fields are not injected into 'loop' blocks. Use 'it.%s' instead of bare '%s'.", e.Name, e.Name),
						)
					}
				}
			}
			varHint := fmt.Sprintf("Define %q first with '%s = ...' or 'def %s = ...'.", e.Name, e.Name, e.Name)
			var modMatches []string
			for modAlias, modEv := range ev.modules {
				if _, ok := modEv.global.LookupFunc(e.Name); ok {
					modMatches = append(modMatches, fmt.Sprintf("%s:%s", modAlias, e.Name))
				}
			}
			slices.Sort(modMatches)
			if len(modMatches) > 0 {
				varHint = fmt.Sprintf("Did you mean '%s'? Module functions must be called with ':'.", modMatches[0])
			} else {
				candidates := append(env.collectVisibleNames(), ev.collectCallableNames()...)
				if suggestion := closestTypeName(e.Name, candidates); suggestion != "" {
					varHint = fmt.Sprintf("Did you mean %q? %s", suggestion, varHint)
				}
			}
			return nil, newError(
				"RuntimeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Unknown variable %q", e.Name),
				varHint,
			)
		}
		return val, nil

	case *SequenceExpr:
		cKind := e.ContainerKind()
		items := make([]Value, len(e.Elements))
		for i, el := range e.Elements {
			v, err := ev.EvalExpr(el, env)
			if err != nil {
				return nil, err
			}
			items[i] = v
		}
		firstType := ""
		if len(items) > 0 {
			firstType = structuredTypeName(items[0])
			for i := 1; i < len(items); i++ {
				gotType := structuredTypeName(items[i])
				if gotType != firstType {
					line, col := e.Elements[i].Pos()
					return nil, newError(
						"TypeError",
						line,
						col,
						ev.source,
						fmt.Sprintf("Mixed types in '%s': expected %s, got %s", cKind, firstType, gotType),
						fmt.Sprintf("All elements in a '%s' must have the same type. Use 'def' records for structured data.", cKind),
					)
				}
			}
		}
		switch cKind {
		case "set":
			return NewSet(firstType, items...), nil
		case "bag":
			return NewBag(firstType, items...), nil
		default:
			return NewSequence(firstType, items...), nil
		}

	case *MapExpr:
		m := NewMap(e.KeyType, e.ValType)
		if u, ok := lookupUnion(env, e.ValType); ok && isTrueFalseUnion(u.Values) {
			m.ValIsBoolUnion = true
		}
		for _, ent := range e.Entries {
			kVal, err := ev.EvalExpr(ent.Key, env)
			if err != nil {
				return nil, err
			}
			if err := ev.checkNotConditionValue(kVal, ent.Line, ent.Col); err != nil {
				return nil, err
			}
			if !isHashableRuntimeValue(kVal) {
				return nil, newError("TypeError", ent.Line, ent.Col, ev.source, fmt.Sprintf("Map key must be hashable, got %s", TypeName(kVal)), "Use text, number, or hashable records/unions as map keys.")
			}
			if !matchesListElemType(kVal, e.KeyType, env) {
				return nil, newError("TypeError", ent.Line, ent.Col, ev.source, fmt.Sprintf("Map key expected %s, got %s (%s)", e.KeyType, TypeName(kVal), FormatValue(kVal)), fmt.Sprintf("Use a key of type %s.", e.KeyType))
			}
			vVal, err := ev.EvalExpr(ent.Value, env)
			if err != nil {
				return nil, err
			}
			if err := ev.checkNotConditionValue(vVal, ent.Line, ent.Col); err != nil {
				return nil, err
			}
			if !matchesListElemType(vVal, e.ValType, env) {
				return nil, newError("TypeError", ent.Line, ent.Col, ev.source, fmt.Sprintf("Map value expected %s, got %s (%s)", e.ValType, TypeName(vVal), FormatValue(vVal)), fmt.Sprintf("Use a value of type %s.", e.ValType))
			}
			next, inserted := m.Insert(kVal, vVal)
			if !inserted {
				return nil, newError(
					"RuntimeError",
					ent.Line,
					ent.Col,
					ev.source,
					fmt.Sprintf("Duplicate key %s in map literal", FormatValue(kVal)),
					"Each key in a 'map of ... by ... end' literal must be unique.",
				)
			}
			m = next
		}
		return m, nil

	case *GridExpr:
		if e.WidthExpr != nil && e.HeightExpr != nil {
			wVal, err := ev.EvalExpr(e.WidthExpr, env)
			if err != nil {
				return nil, err
			}
			wFloat, ok := wVal.(float64)
			if !ok || math.IsNaN(wFloat) || math.IsInf(wFloat, 0) || math.Trunc(wFloat) != wFloat {
				return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid width must be an integer, got %s", FormatValue(wVal)), "Use an integer >= 1 for grid width.")
			}
			hVal, err := ev.EvalExpr(e.HeightExpr, env)
			if err != nil {
				return nil, err
			}
			hFloat, ok := hVal.(float64)
			if !ok || math.IsNaN(hFloat) || math.IsInf(hFloat, 0) || math.Trunc(hFloat) != hFloat {
				return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid height must be an integer, got %s", FormatValue(hVal)), "Use an integer >= 1 for grid height.")
			}
			fillVal, err := ev.EvalExpr(e.FillExpr, env)
			if err != nil {
				return nil, err
			}
			if err := ev.checkNotConditionValue(fillVal, e.Line, e.Col); err != nil {
				return nil, err
			}
			elemType := e.ElemType
			if elemType == "" {
				elemType = structuredTypeName(fillVal)
				if elemType == "none" {
					elemType = ""
				}
			}
			gv, err := NewGridFill(elemType, int(wFloat), int(hFloat), fillVal)
			if err != nil {
				return nil, newError("RuntimeError", e.Line, e.Col, ev.source, err.Error(), "Grid dimensions must be >= 1 and total cells <= 1000000.")
			}
			return gv, nil
		}
		rows := make([][]Value, len(e.Rows))
		for rIdx, rowExprs := range e.Rows {
			rowVals := make([]Value, len(rowExprs))
			for cIdx, cellExpr := range rowExprs {
				cellVal, err := ev.EvalExpr(cellExpr, env)
				if err != nil {
					return nil, err
				}
				if err := ev.checkNotConditionValue(cellVal, e.Line, e.Col); err != nil {
					return nil, err
				}
				if !matchesListElemType(cellVal, e.ElemType, env) {
					return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid element expected %s, got %s (%s)", e.ElemType, TypeName(cellVal), FormatValue(cellVal)), fmt.Sprintf("Use values of type %s in 'grid of %s'.", e.ElemType, e.ElemType))
				}
				rowVals[cIdx] = cellVal
			}
			rows[rIdx] = rowVals
		}
		gv, err := NewGridFromRows(e.ElemType, rows)
		if err != nil {
			return nil, newError("RuntimeError", e.Line, e.Col, ev.source, err.Error(), "Ensure every row in the grid has the same number of elements.")
		}
		return gv, nil

	case *TypedSequenceExpr:
		cKind := e.ContainerKind()
		if len(e.Rows) == 0 {
			if e.ElemType != "number" && e.ElemType != "text" {
				protoVal, ok := lookupTypeInEnv(ev.global, e.ElemType)
				if !ok {
					return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Unknown type %q in '%s of %s'", e.ElemType, cKind, e.ElemType), "Define a record with 'def', a union, or use 'number' / 'text'.")
				}
				_, isRec := protoVal.(*RecordValue)
				_, isUnion := protoVal.(*UnionValue)
				if !isRec && !isUnion {
					return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("%q is not a 'def' record or union type", e.ElemType), fmt.Sprintf("Use '%s of <def_name>' or '%s of number' / '%s of text'.", cKind, cKind, cKind))
				}
			}
			switch cKind {
			case "set":
				return NewSet(e.ElemType), nil
			case "bag":
				return NewBag(e.ElemType), nil
			default:
				return NewSequence(e.ElemType), nil
			}
		}
		protoVal, ok := lookupTypeInEnv(ev.global, e.ElemType)
		if !ok {
			return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Unknown record type %q in '%s of %s with'", e.ElemType, cKind, e.ElemType), "Define it first with 'def "+e.ElemType+" ... end'.")
		}
		rec, isRec := protoVal.(*RecordValue)
		if !isRec {
			return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("%q is not a 'def' record", e.ElemType), fmt.Sprintf("Only 'def' records can be used with '%s of ... with'.", cKind))
		}
		out := make([]Value, 0, len(e.Rows))
		for _, row := range e.Rows {
			inst, err := ev.cloneRecordWithUpdates(rec, row, env)
			if err != nil {
				return nil, err
			}
			out = append(out, inst)
		}
		switch cKind {
		case "set":
			return NewSet(e.ElemType, out...), nil
		case "bag":
			return NewBag(e.ElemType, out...), nil
		default:
			return NewSequence(e.ElemType, out...), nil
		}

	case *UnaryExpr:
		right, err := ev.EvalExpr(e.Right, env)
		if err != nil {
			return nil, err
		}
		switch e.Op {
		case "-":
			num, ok := right.(float64)
			if !ok {
				return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Cannot negate %s", TypeName(right)), "Unary '-' only works on numbers.")
			}
			return -num, nil
		case "not":
			b, ok := right.(bool)
			if !ok {
				return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("'not' requires a condition, got %s", TypeName(right)), "Example: not (x is 0)")
			}
			return !b, nil
		}

	case *BinaryExpr:
		if e.Op == "and" {
			lv, err := ev.EvalExpr(e.Left, env)
			if err != nil {
				return nil, err
			}
			lb, ok := lv.(bool)
			if !ok {
				return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("'and' requires condition values, got %s", TypeName(lv)), "")
			}
			if !lb {
				return false, nil
			}
			rv, err := ev.EvalExpr(e.Right, env)
			if err != nil {
				return nil, err
			}
			rb, ok := rv.(bool)
			if !ok {
				return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("'and' requires condition values, got %s", TypeName(rv)), "")
			}
			return rb, nil
		}
		if e.Op == "or" {
			lv, err := ev.EvalExpr(e.Left, env)
			if err != nil {
				return nil, err
			}
			lb, ok := lv.(bool)
			if !ok {
				return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("'or' requires condition values, got %s", TypeName(lv)), "")
			}
			if lb {
				return true, nil
			}
			rv, err := ev.EvalExpr(e.Right, env)
			if err != nil {
				return nil, err
			}
			rb, ok := rv.(bool)
			if !ok {
				return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("'or' requires condition values, got %s", TypeName(rv)), "")
			}
			return rb, nil
		}

		left, err := ev.EvalExpr(e.Left, env)
		if err != nil {
			return nil, err
		}
		right, err := ev.EvalExpr(e.Right, env)
		if err != nil {
			return nil, err
		}
		if err := ev.checkNotConditionValue(left, e.Line, e.Col); err != nil {
			return nil, err
		}
		if err := ev.checkNotConditionValue(right, e.Line, e.Col); err != nil {
			return nil, err
		}
		if e.Op == "is" || e.Op == "is not" {
			if fe, isField := e.Left.(*FieldExpr); isField {
				if rightStr, isStr := e.Right.(*StringExpr); isStr {
					if targetVal, tErr := ev.EvalExpr(fe.Target, env); tErr == nil {
						if rec, isRec := targetVal.(*RecordValue); isRec && !rec.IsPrototype {
							if opts := rec.Allowed[fe.Field]; len(opts) > 0 {
								if err := ev.checkRuntimeUnionLiteral(rightStr.Value, opts, fmt.Sprintf("%s.%s", rec.TypeName, fe.Field), e.Line, e.Col); err != nil {
									return nil, err
								}
							}
						}
					}
				}
			}
		}
		return ev.evalBinaryOp(e.Op, left, right, e.Line, e.Col)

	case *LookupExpr:
		targetVal, err := ev.EvalExpr(e.Target, env)
		if err != nil {
			return nil, err
		}
		evalFallback := func() (Value, error) {
			fb, fbErr := ev.EvalExpr(e.Fallback, env)
			if fbErr != nil {
				return nil, fbErr
			}
			if err := ev.checkNotConditionValue(fb, e.OrLine, e.OrCol); err != nil {
				return nil, err
			}
			return fb, nil
		}
		if e.Kind == "first" || e.Kind == "last" {
			switch container := targetVal.(type) {
			case *SequenceValue:
				if container.Len() == 0 {
					if e.Fallback != nil {
						return evalFallback()
					}
					return nil, &lookupMissError{err: newError(
						"RuntimeError",
						e.Line,
						e.Col,
						ev.source,
						fmt.Sprintf("Cannot read '%s' from an empty sequence", e.Kind),
						fmt.Sprintf("Check 'size xs > 0' or provide a fallback: %s xs or <default>", e.Kind),
					)}
				}
				if e.Kind == "first" {
					return container.At(0), nil
				}
				return container.At(container.Len() - 1), nil
			case string:
				runes := []rune(container)
				if len(runes) == 0 {
					if e.Fallback != nil {
						return evalFallback()
					}
					return nil, &lookupMissError{err: newError(
						"RuntimeError",
						e.Line,
						e.Col,
						ev.source,
						fmt.Sprintf("Cannot read '%s' from an empty text", e.Kind),
						fmt.Sprintf("Check 'size s > 0' or provide a fallback: %s s or \"\"", e.Kind),
					)}
				}
				if e.Kind == "first" {
					return string(runes[0]), nil
				}
				return string(runes[len(runes)-1]), nil
			default:
				return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("'%s' requires a sequence or text, got %s", e.Kind, TypeName(targetVal)), "")
			}
		}

		// Kind == "get"
		idxVal, err := ev.EvalExpr(e.Index, env)
		if err != nil {
			return nil, err
		}
		if mv, isMap := targetVal.(*MapValue); isMap {
			if !matchesListElemType(idxVal, mv.KeyType, env) && mv.KeyType != "" {
				return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Map lookup key expected %s, got %s", mv.KeyType, TypeName(idxVal)), fmt.Sprintf("Pass a key of type %s to 'get'.", mv.KeyType))
			}
			val, exists := mv.Get(idxVal)
			if !exists {
				if e.Fallback != nil {
					return evalFallback()
				}
				keyDisp := FormatValue(idxVal)
				if keyStr, isStr := idxVal.(string); isStr {
					keyDisp = fmt.Sprintf("%q", keyStr)
				}
				return nil, &lookupMissError{err: newError(
					"RuntimeError",
					e.Line,
					e.Col,
					ev.source,
					fmt.Sprintf("Map has no key %s", keyDisp),
					"Use 'get <map> <key> or <fallback>' or check with 'contains <map> <key>'.",
				)}
			}
			return val, nil
		}
		if mv, isMap := targetVal.(*RawMapValue); isMap {
			if keyStr, isStr := idxVal.(string); isStr {
				val, exists := mv.Fields[keyStr]
				if !exists {
					if e.Fallback != nil {
						return evalFallback()
					}
					return nil, &lookupMissError{err: newError(
						"RuntimeError",
						e.Line,
						e.Col,
						ev.source,
						fmt.Sprintf("Map has no key %q", keyStr),
						fmt.Sprintf("Available keys: %s.", strings.Join(mv.Order, ", ")),
					)}
				}
				return val, nil
			}
			idxFloat, ok := idxVal.(float64)
			if !ok || math.IsNaN(idxFloat) || math.IsInf(idxFloat, 0) || math.Trunc(idxFloat) != idxFloat {
				return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Map lookup key must be text or an integer column index, got %s", FormatValue(idxVal)), "Example: get row \"Product Name\" or get row 1")
			}
			idx := int(idxFloat)
			if idx < 1 || idx > len(mv.Order) {
				if e.Fallback != nil {
					return evalFallback()
				}
				return nil, &lookupMissError{err: indexOutOfRangeError("Column", "no columns", idx, len(mv.Order), e.Line, e.Col, ev.source)}
			}
			return mv.Fields[mv.Order[idx-1]], nil
		}
		if gv, ok := targetVal.(*GridValue); ok {
			if e.Index2 == nil {
				return nil, newError("TypeError", e.Line, e.Col, ev.source, "'get' on a grid requires two coordinates: x and y", "Write: get <grid> <x> <y> [or <fallback>]")
			}
			xFloat, ok := idxVal.(float64)
			if !ok || math.IsNaN(xFloat) || math.IsInf(xFloat, 0) || math.Trunc(xFloat) != xFloat {
				return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid x coordinate must be an integer, got %s", FormatValue(idxVal)), "Use 1-based integer coordinates: get <grid> <x> <y>.")
			}
			yVal, err := ev.EvalExpr(e.Index2, env)
			if err != nil {
				return nil, err
			}
			yFloat, ok := yVal.(float64)
			if !ok || math.IsNaN(yFloat) || math.IsInf(yFloat, 0) || math.Trunc(yFloat) != yFloat {
				return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid y coordinate must be an integer, got %s", FormatValue(yVal)), "Use 1-based integer coordinates: get <grid> <x> <y>.")
			}
			x, y := int(xFloat), int(yFloat)
			val, inBounds := gv.At(x, y)
			if !inBounds {
				if e.Fallback != nil {
					return evalFallback()
				}
				return nil, &lookupMissError{err: newError(
					"RuntimeError",
					e.Line,
					e.Col,
					ev.source,
					fmt.Sprintf("Grid coordinates (%d, %d) out of range for %dx%d grid", x, y, gv.Width, gv.Height),
					"Grid coordinates are 1-based: x in 1..width, y in 1..height.",
				)}
			}
			return val, nil
		}
		if e.Index2 != nil {
			return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Cannot use 2D coordinates with 'get' on %s", TypeName(targetVal)), "Two-coordinate lookup 'get <grid> <x> <y>' is only supported on grids.")
		}
		idxFloat, ok := idxVal.(float64)
		if !ok || math.IsNaN(idxFloat) || math.IsInf(idxFloat, 0) || math.Trunc(idxFloat) != idxFloat {
			return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Index must be an integer, got %s", FormatValue(idxVal)), "Use 1-based integer indices starting at 1, e.g. get xs 1.")
		}
		idx := int(idxFloat)
		switch container := targetVal.(type) {
		case *SequenceValue:
			if idx < 1 || idx > container.Len() {
				if e.Fallback != nil {
					return evalFallback()
				}
				return nil, &lookupMissError{err: indexOutOfRangeError("Sequence", "sequence is empty", idx, container.Len(), e.Line, e.Col, ev.source)}
			}
			return container.At(idx - 1), nil
		case string:
			runes := []rune(container)
			if idx < 1 || idx > len(runes) {
				if e.Fallback != nil {
					return evalFallback()
				}
				return nil, &lookupMissError{err: indexOutOfRangeError("String", "string is empty", idx, len(runes), e.Line, e.Col, ev.source)}
			}
			return string(runes[idx-1]), nil
		default:
			return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Cannot read 'get' from %s", TypeName(targetVal)), "Only sequences, maps, and text support 'get <target> <pos>'.")
		}

	case *TypeCheckExpr:
		targetVal, err := ev.EvalExpr(e.Target, env)
		if err != nil {
			return nil, err
		}
		if err := ev.checkLeftOfIsNotType(targetVal, e.Line, e.Col); err != nil {
			return nil, err
		}
		matched := matchesEaseType(targetVal, e.TypeName)
		if e.Negated {
			return !matched, nil
		}
		return matched, nil

	case *CastExpr:
		if call, isCall := e.Target.(*CallExpr); isCall && call.Module == "" && call.Callee == "load" && (e.TypeName == "csv" || e.TypeName == "bytes" || e.TypeName == "text" || e.TypeName == "json") {
			if e.Fallback != nil && e.TypeName != "text" && e.TypeName != "bytes" {
				return nil, newError(
					"TypeError",
					e.OrLine,
					e.OrCol,
					ev.source,
					fmt.Sprintf("'or' fallback cannot be used with 'load ... as %s'", e.TypeName),
					"Handle file loading errors separately; 'or' fallbacks are for value conversions.",
				)
			}
			if len(call.Args) == 1 {
				pathVal, err := ev.EvalExpr(call.Args[0], env)
				if err != nil {
					return nil, err
				}
				pathStr, ok := pathVal.(string)
				if !ok {
					return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("load requires a text file path, got %s", TypeName(pathVal)), "Example: load \"./data.csv\" as csv")
				}
				loaded, loadErr := ev.evalLoad(pathStr, e.TypeName, e.Line, e.Col)
				if loadErr == nil {
					return loaded, nil
				}
				var ioErr *loadIOError
				if e.Fallback != nil && errors.As(loadErr, &ioErr) {
					fbVal, fbErr := ev.EvalExpr(e.Fallback, env)
					if fbErr != nil {
						return nil, fbErr
					}
					if e.TypeName == "text" {
						if _, isStr := fbVal.(string); !isStr {
							return nil, newError("TypeError", e.OrLine, e.OrCol, ev.source, fmt.Sprintf("'load ... or' fallback must be text, got %s", TypeName(fbVal)), "Example: load \"./config.txt\" or \"\"")
						}
						return fbVal, nil
					}
					seq, isSeq := fbVal.(*SequenceValue)
					if !isSeq {
						return nil, newError("TypeError", e.OrLine, e.OrCol, ev.source, fmt.Sprintf("'load ... as bytes or' fallback must be a sequence of numbers (0..255), got %s", TypeName(fbVal)), "Example: load \"./blob.bin\" as bytes or sequence of number")
					}
					for i := 0; i < seq.Len(); i++ {
						n, isNum := seq.At(i).(float64)
						if !isNum || math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || n < 0 || n > 255 {
							return nil, newError("RuntimeError", e.OrLine, e.OrCol, ev.source, fmt.Sprintf("'load ... as bytes or' fallback element %d must be an integer byte in 0..255", i+1), "Provide integer byte values 0..255.")
						}
					}
					return fbVal, nil
				}
				return nil, loadErr
			}
		}
		if call, isCall := e.Target.(*CallExpr); isCall && call.Module == "" && call.Callee == "save" {
			if e.Fallback != nil {
				return nil, newError(
					"TypeError",
					e.OrLine,
					e.OrCol,
					ev.source,
					"'or' fallback cannot be used with 'save'",
					"Write: save \"./out.json\" data as json",
				)
			}
			if len(call.Args) != 2 {
				return nil, newError("RuntimeError", e.Line, e.Col, ev.source, "save takes 2 arguments (path, data)", "")
			}
			pathVal, err := ev.EvalExpr(call.Args[0], env)
			if err != nil {
				return nil, err
			}
			pathStr, ok := pathVal.(string)
			if !ok {
				return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("save requires a text file path as first argument, got %s", TypeName(pathVal)), "Example: save \"./out.json\" data as json")
			}
			dataVal, err := ev.EvalExpr(call.Args[1], env)
			if err != nil {
				return nil, err
			}
			if err := ev.evalSave(pathStr, dataVal, e.TypeName, env, e.Line, e.Col); err != nil {
				return nil, err
			}
			return nil, nil
		}
		targetVal, err := ev.EvalExpr(e.Target, env)
		if err != nil {
			if e.Fallback != nil {
				if lookupExpr, isLookup := e.Target.(*LookupExpr); isLookup && lookupExpr.Fallback == nil {
					var missErr *lookupMissError
					if errors.As(err, &missErr) {
						line, col := e.TypeLine, e.TypeCol
						if line == 0 {
							line, col = e.Line, e.Col
						}
						if _, typeErr := ev.validateCastFallbackType(e, env, line, col); typeErr != nil {
							return nil, typeErr
						}
						return ev.evalValidatedCastFallback(e, env)
					}
				}
			}
			return nil, err
		}
		return ev.castValue(e, targetVal, env)

	case *FieldExpr:
		if id, ok := e.Target.(*IdentExpr); ok && id.Name == "it" && e.Field == "index" {
			if idx, hasIdx := env.LookupLoopIndex(); hasIdx {
				return idx, nil
			}
		}
		targetVal, err := ev.EvalExpr(e.Target, env)
		if err != nil {
			return nil, err
		}
		if mv, ok := targetVal.(*ModuleValue); ok {
			if _, isFunc := mv.Env.LookupFunc(e.Field); isFunc {
				return nil, newError(
					"RuntimeError",
					e.Line,
					e.Col,
					ev.source,
					fmt.Sprintf("Use ':' to call module functions, e.g. '%s:%s ...'", mv.Name, e.Field),
					"Access module constants and blueprints with '.', and call module functions with ':'.",
				)
			}
			val, exists := mv.Env.Lookup(e.Field)
			if !exists {
				return nil, newError(
					"RuntimeError",
					e.Line,
					e.Col,
					ev.source,
					fmt.Sprintf("Module %q has no member %q", mv.Name, e.Field),
					fmt.Sprintf("Check exported 'def' constants, records, or functions in module %q.", mv.Name),
				)
			}
			return val, nil
		}
		if gv, ok := targetVal.(*GridValue); ok {
			switch e.Field {
			case "width":
				return float64(gv.Width), nil
			case "height":
				return float64(gv.Height), nil
			default:
				return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid has no field '.%s'", e.Field), "Grids only have '.width' and '.height' fields.")
			}
		}
		if gc, ok := targetVal.(*GridCellValue); ok {
			switch e.Field {
			case "x":
				return gc.X, nil
			case "y":
				return gc.Y, nil
			case "value":
				return gc.Val, nil
			default:
				return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid cell 'it' has no field %q", e.Field), "Available fields on grid cell 'it': x, y, value.")
			}
		}
		if me, ok := targetVal.(*MapEntryValue); ok {
			switch e.Field {
			case "key":
				return me.Key, nil
			case "value":
				return me.Val, nil
			default:
				return nil, newError(
					"TypeError",
					e.Line,
					e.Col,
					ev.source,
					fmt.Sprintf("Map entry 'it' has no field %q", e.Field),
					"Available fields on map entry 'it': key, value.",
				)
			}
		}
		if mv, ok := targetVal.(*MapValue); ok {
			_ = mv
			return nil, newError(
				"TypeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Cannot read field '.%s' on typed map", e.Field),
				fmt.Sprintf("Use 'get <map> %q' instead of dot access.", e.Field),
			)
		}
		if mv, ok := targetVal.(*RawMapValue); ok {
			val, exists := mv.Fields[e.Field]
			if !exists {
				return nil, newError(
					"RuntimeError",
					e.Line,
					e.Col,
					ev.source,
					fmt.Sprintf("map has no field %q", e.Field),
					missingFieldHint(e.Field, mv.Order),
				)
			}
			return val, nil
		}
		rec, ok := targetVal.(*RecordValue)
		if !ok {
			return nil, newError(
				"RuntimeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Cannot read field '.%s' on %s", e.Field, TypeName(targetVal)),
				"Field access '.name' only works on 'def' records or maps.",
			)
		}
		val, exists := rec.Fields[e.Field]
		if !exists {
			return nil, newError(
				"RuntimeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("%s has no field %q", rec.TypeName, e.Field),
				missingFieldHint(e.Field, rec.Order),
			)
		}
		return val, nil

	case *WithExpr:
		baseVal, err := ev.EvalExpr(e.Base, env)
		if err != nil {
			return nil, err
		}
		if modVal, isMod := baseVal.(*ModuleValue); isMod {
			withHint := fmt.Sprintf("Clone a blueprint inside the module, e.g.: %s.invoice with net = 100", modVal.Name)
			if _, hasSameDef := modVal.Env.Lookup(modVal.Name); hasSameDef {
				withHint = fmt.Sprintf("Use '%s.%s with ...' to instantiate the module's blueprint.", modVal.Name, modVal.Name)
			}
			return nil, newError(
				"RuntimeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Cannot use 'with' on module %q", modVal.Name),
				withHint,
			)
		}
		rec, ok := baseVal.(*RecordValue)
		if !ok {
			return nil, newError(
				"TypeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Cannot use 'with' on %s", TypeName(baseVal)),
				"'with' is exclusively for 'def' records (e.g. player with x = 10); use 'update <seq> <pos> <val>' for sequences.",
			)
		}
		return ev.cloneRecordWithUpdates(rec, e.Updates, env)

	case *UpdateExpr:
		targetVal, err := ev.EvalExpr(e.Target, env)
		if err != nil {
			return nil, err
		}
		if e.Index != nil {
			if mv, ok := targetVal.(*MapValue); ok {
				keyVal, err := ev.EvalExpr(e.Index, env)
				if err != nil {
					return nil, err
				}
				newVal, err := ev.EvalExpr(e.Val, env)
				if err != nil {
					return nil, err
				}
				if err := ev.checkNotConditionValue(newVal, e.Line, e.Col); err != nil {
					return nil, err
				}
				if !matchesListElemType(keyVal, mv.KeyType, env) {
					return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Map key expected %s, got %s", mv.KeyType, TypeName(keyVal)), fmt.Sprintf("Use a key of type %s.", mv.KeyType))
				}
				if !matchesListElemType(newVal, mv.ValType, env) {
					return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Map value expected %s, got %s", mv.ValType, TypeName(newVal)), fmt.Sprintf("Use a value of type %s.", mv.ValType))
				}
				updated, ok := mv.Update(keyVal, newVal)
				if !ok {
					return nil, newError(
						"RuntimeError",
						e.Line,
						e.Col,
						ev.source,
						fmt.Sprintf("Cannot update missing key %s in map", FormatValue(keyVal)),
						"Use 'insert <map> <key> <val>' to add a new key; 'update' only updates existing keys.",
					)
				}
				return updated, nil
			}
			if gv, ok := targetVal.(*GridValue); ok {
				if e.Index2 == nil {
					return nil, newError("TypeError", e.Line, e.Col, ev.source, "'update' on a grid requires two coordinates: x and y", "Write: update <grid> <x> <y> <val>")
				}
				xVal, err := ev.EvalExpr(e.Index, env)
				if err != nil {
					return nil, err
				}
				xFloat, ok := xVal.(float64)
				if !ok || math.IsNaN(xFloat) || math.IsInf(xFloat, 0) || math.Trunc(xFloat) != xFloat {
					return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid x coordinate must be an integer, got %s", FormatValue(xVal)), "Use 1-based integer coordinates: update <grid> <x> <y> <val>.")
				}
				yVal, err := ev.EvalExpr(e.Index2, env)
				if err != nil {
					return nil, err
				}
				yFloat, ok := yVal.(float64)
				if !ok || math.IsNaN(yFloat) || math.IsInf(yFloat, 0) || math.Trunc(yFloat) != yFloat {
					return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid y coordinate must be an integer, got %s", FormatValue(yVal)), "Use 1-based integer coordinates: update <grid> <x> <y> <val>.")
				}
				newVal, err := ev.EvalExpr(e.Val, env)
				if err != nil {
					return nil, err
				}
				if err := ev.checkNotConditionValue(newVal, e.Line, e.Col); err != nil {
					return nil, err
				}
				if gv.ElemType != "" && gv.ElemType != "any" && !matchesListElemType(newVal, gv.ElemType, env) {
					return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid element expected %s, got %s", gv.ElemType, TypeName(newVal)), fmt.Sprintf("Use a value of type %s.", gv.ElemType))
				}
				x, y := int(xFloat), int(yFloat)
				updated, inBounds := gv.Set(x, y, newVal)
				if !inBounds {
					return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid coordinates (%d, %d) out of range for %dx%d grid", x, y, gv.Width, gv.Height), "Grid coordinates are 1-based: x in 1..width, y in 1..height.")
				}
				return updated, nil
			}
			lv, ok := targetVal.(*SequenceValue)
			if !ok {
				return nil, newError(
					"TypeError",
					e.Line,
					e.Col,
					ev.source,
					fmt.Sprintf("'update <seq> <pos> <val>' requires a sequence or map, got %s", TypeName(targetVal)),
					"Pass a sequence or map to 'update', or use 'include'/'exclude' for sets and bags.",
				)
			}
			return ev.evalSequencePosUpdate(lv, e.Index, e.Val, env, e.Line, e.Col)
		}
		switch c := targetVal.(type) {
		case *SequenceValue:
			return ev.evalUpdateRecordList(c, e.Where, e.Updates, env, e.Line, e.Col)
		case *SetValue:
			seq := NewSequence(c.ElemType, c.ToSortedSlice()...)
			updSeq, err := ev.evalUpdateRecordList(seq, e.Where, e.Updates, env, e.Line, e.Col)
			if err != nil {
				return nil, err
			}
			return NewSet(updSeq.ElemType, updSeq.ToSlice()...), nil
		case *BagValue:
			seq := NewSequence(c.ElemType, c.ToSortedSlice()...)
			updSeq, err := ev.evalUpdateRecordList(seq, e.Where, e.Updates, env, e.Line, e.Col)
			if err != nil {
				return nil, err
			}
			return NewBag(updSeq.ElemType, updSeq.ToSlice()...), nil
		default:
			return nil, newError(
				"TypeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Cannot use 'update' on %s", TypeName(targetVal)),
				"'update' requires a sequence, set, or bag of 'def' records.",
			)
		}

	case *SortByExpr:
		targetVal, err := ev.EvalExpr(e.Target, env)
		if err != nil {
			return nil, err
		}
		switch c := targetVal.(type) {
		case *SequenceValue:
			return ev.evalSortByList(c, e.Keys, env, e.Line, e.Col)
		case *SetValue:
			return ev.evalSortByList(NewSequence(c.ElemType, c.ToSortedSlice()...), e.Keys, env, e.Line, e.Col)
		case *BagValue:
			return ev.evalSortByList(NewSequence(c.ElemType, c.ToSortedSlice()...), e.Keys, env, e.Line, e.Col)
		case *MapValue:
			sorted := c.ToSortedEntries()
			if u, isU := lookupUnion(ev.global, c.KeyType); isU && len(sorted) > 1 {
				if _, isClosed := closedLiteralUnionIndex(u.Values, sorted[0].Key); isClosed {
					slices.SortStableFunc(sorted, func(a, b MapEntry) int {
						ia, okA := closedLiteralUnionIndex(u.Values, a.Key)
						ib, okB := closedLiteralUnionIndex(u.Values, b.Key)
						if okA && okB {
							return ia - ib
						}
						return 0
					})
				}
			}
			entries := make([]Value, len(sorted))
			for i, ent := range sorted {
				entries[i] = &MapEntryValue{Key: ent.Key, Val: ent.Value}
			}
			return ev.evalSortByList(NewSequence("map_entry<"+c.KeyType+","+c.ValType+">", entries...), e.Keys, env, e.Line, e.Col)
		default:
			return nil, newError(
				"TypeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("'sort ... by' requires a sequence, set, or bag, got %s", TypeName(targetVal)),
				"Write: sort <container> by <key1> [, <key2> ...]",
			)
		}

	case *WhereExpr:
		targetVal, err := ev.EvalExpr(e.Target, env)
		if err != nil {
			return nil, err
		}
		var iterItems []Value
		var elemType string
		var cKind string
		var isSeq bool
		switch c := targetVal.(type) {
		case *SequenceValue:
			isSeq = true
			cKind = "sequence"
			elemType = c.ElemType
			iterItems = c.ToSlice()
		case *SetValue:
			cKind = "set"
			elemType = c.ElemType
			iterItems = c.ToSortedSlice()
		case *BagValue:
			cKind = "bag"
			elemType = c.ElemType
			iterItems = c.ToSortedSlice()
		case *GridValue:
			cKind = "grid"
			elemType = "grid_cell<" + c.ElemType + ">"
			iterItems = make([]Value, 0, c.Len())
			c.ForEachRowMajor(func(x, y int, v Value) bool {
				iterItems = append(iterItems, &GridCellValue{X: float64(x), Y: float64(y), Val: v})
				return true
			})
		case *MapValue:
			res := NewMap(c.KeyType, c.ValType)
			res.ValIsBoolUnion = c.ValIsBoolUnion
			for _, ent := range c.ToSortedEntries() {
				iterEnv := NewEnv(env)
				iterEnv.Define("it", &MapEntryValue{Key: ent.Key, Val: ent.Value}, false)
				keep := true
				for _, cond := range e.Conditions {
					condVal, err := ev.EvalExpr(cond, iterEnv)
					if err != nil {
						return nil, err
					}
					b, isBool := condVal.(bool)
					if !isBool {
						cLine, cCol := cond.Pos()
						return nil, newError(
							"TypeError",
							cLine,
							cCol,
							ev.source,
							fmt.Sprintf("'where' condition must evaluate to a condition, got %s", TypeName(condVal)),
							"Write a comparison like 'it.value > 50' or 'it.key is \"Ada\"'.",
						)
					}
					if !b {
						keep = false
						break
					}
				}
				if keep {
					res, _ = res.Insert(ent.Key, ent.Value)
				}
			}
			return res, nil
		default:
			return nil, newError(
				"TypeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Cannot use 'where' on %s", TypeName(targetVal)),
				"'where' filters a sequence, set, or bag, e.g.: orders where it.amount > 50.",
			)
		}
		out := make([]Value, 0)
		for idx, el := range iterItems {
			iterEnv := NewEnv(env)
			iterEnv.Define("it", el, false)
			if isSeq {
				iterEnv.SetLoopIndex(float64(idx + 1))
			}
			keep := true
			for _, cond := range e.Conditions {
				condVal, err := ev.EvalExpr(cond, iterEnv)
				if err != nil {
					return nil, err
				}
				b, isBool := condVal.(bool)
				if !isBool {
					cLine, cCol := cond.Pos()
					return nil, newError(
						"TypeError",
						cLine,
						cCol,
						ev.source,
						fmt.Sprintf("'where' condition must evaluate to a condition, got %s", TypeName(condVal)),
						"Write a comparison like 'it.amount > 50' or 'it.status is \"paid\"'.",
					)
				}
				if !b {
					keep = false
					break
				}
			}
			if keep {
				out = append(out, el)
			}
		}
		switch cKind {
		case "set":
			return NewSet(elemType, out...), nil
		case "bag":
			return NewBag(elemType, out...), nil
		default:
			return NewSequence(elemType, out...), nil
		}

	case *ProjectExpr:
		srcVal, err := ev.EvalExpr(e.Source, env)
		if err != nil {
			return nil, err
		}
		var iterItems []Value
		var isSeq bool
		var isUnordered bool
		var isGrid bool
		var gridW, gridH int
		switch c := srcVal.(type) {
		case *SequenceValue:
			isSeq = true
			iterItems = c.ToSlice()
		case *SetValue:
			isUnordered = true
			iterItems = c.ToSortedSlice()
		case *BagValue:
			isUnordered = true
			iterItems = c.ToSortedSlice()
		case *MapValue:
			isUnordered = true
			entries := c.ToSortedEntries()
			iterItems = make([]Value, len(entries))
			for i, ent := range entries {
				iterItems[i] = &MapEntryValue{Key: ent.Key, Val: ent.Value}
			}
		case *GridValue:
			isGrid = true
			gridW, gridH = c.Width, c.Height
			iterItems = make([]Value, 0, c.Len())
			c.ForEachRowMajor(func(x, y int, v Value) bool {
				iterItems = append(iterItems, &GridCellValue{X: float64(x), Y: float64(y), Val: v})
				return true
			})
		default:
			return nil, newError(
				"TypeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Cannot project %s with '->'", TypeName(srcVal)),
				"Projection 'for each in <c> -> <expr>' requires a sequence, set, or bag.",
			)
		}
		out := make([]Value, 0, len(iterItems))
		elemType := ""
		for idx, el := range iterItems {
			iterEnv := NewEnv(env)
			iterEnv.Define("it", el, false)
			if isSeq {
				iterEnv.SetLoopIndex(float64(idx + 1))
			}
			projVal, err := ev.EvalExpr(e.Body, iterEnv)
			if err != nil {
				return nil, err
			}
			if err := ev.checkNotConditionValue(projVal, e.Line, e.Col); err != nil {
				return nil, err
			}
			if elemType == "" {
				elemType = structuredTypeName(projVal)
				if elemType == "none" {
					elemType = ""
				}
			}
			out = append(out, projVal)
		}
		if isGrid {
			return &GridValue{ElemType: elemType, Width: gridW, Height: gridH, Cells: NewSequence(elemType, out...)}, nil
		}
		if isUnordered {
			return NewBag(elemType, out...), nil
		}
		return NewSequence(elemType, out...), nil

	case *QuantifierExpr:
		srcVal, err := ev.EvalExpr(e.Source, env)
		if err != nil {
			return nil, err
		}
		var iterItems []Value
		var isSeq bool
		switch c := srcVal.(type) {
		case *SequenceValue:
			isSeq = true
			iterItems = c.ToSlice()
		case *SetValue:
			iterItems = c.ToSortedSlice()
		case *BagValue:
			iterItems = c.ToSortedSlice()
		case *MapValue:
			entries := c.ToSortedEntries()
			iterItems = make([]Value, len(entries))
			for i, ent := range entries {
				iterItems[i] = &MapEntryValue{Key: ent.Key, Val: ent.Value}
			}
		case *GridValue:
			iterItems = make([]Value, 0, c.Len())
			c.ForEachRowMajor(func(x, y int, v Value) bool {
				iterItems = append(iterItems, &GridCellValue{X: float64(x), Y: float64(y), Val: v})
				return true
			})
		default:
			return nil, newError(
				"TypeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Cannot use '%s' on %s", e.Kind, TypeName(srcVal)),
				fmt.Sprintf("'%s <container> where <cond>' requires a sequence, set, or bag.", e.Kind),
			)
		}
		found := false
		for idx, el := range iterItems {
			iterEnv := NewEnv(env)
			iterEnv.Define("it", el, false)
			if isSeq {
				iterEnv.SetLoopIndex(float64(idx + 1))
			}
			condVal, err := ev.EvalExpr(e.Cond, iterEnv)
			if err != nil {
				return nil, err
			}
			b, isBool := condVal.(bool)
			if !isBool {
				cLine, cCol := e.Cond.Pos()
				return nil, newError(
					"TypeError",
					cLine,
					cCol,
					ev.source,
					fmt.Sprintf("'%s' condition must evaluate to a condition, got %s", e.Kind, TypeName(condVal)),
					"Write a comparison like 'it.status is \"done\"' or 'it > 0'.",
				)
			}
			if b {
				found = true
				break
			}
		}
		if e.Kind == "none" {
			return !found, nil
		}
		return found, nil

	case *CallExpr:
		args := make([]Value, len(e.Args))
		for i, a := range e.Args {
			v, err := ev.EvalExpr(a, env)
			if err != nil {
				return nil, err
			}
			if err := ev.checkNotConditionValue(v, e.Line, e.Col); err != nil {
				return nil, err
			}
			args[i] = v
		}
		if e.Module != "" {
			modEv, ok := ev.modules[e.Module]
			if !ok {
				return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Unknown module %q", e.Module), "")
			}
			return modEv.callModuleFunction(e.Callee, args, e.Line, e.Col)
		}
		return ev.callFunction(e.Callee, args, e.Line, e.Col)

	case *MatchExpr:
		targetVal, err := ev.EvalExpr(e.Target, env)
		if err != nil {
			return nil, err
		}
		if err := ev.checkNotConditionValue(targetVal, e.Line, e.Col); err != nil {
			return nil, err
		}
		switch tv := targetVal.(type) {
		case string:
			if !e.HasElse {
				return nil, newError(
					"RuntimeError",
					e.Line,
					e.Col,
					ev.source,
					"'match' expression on text requires an 'else' branch",
					"Add 'else -> <fallback>' before 'end', or use statement form without assignment.",
				)
			}
			for _, arm := range e.Arms {
				bindings, matched, err := matchPatternRunes(tv, arm.Pattern, env, ev.source)
				if err != nil {
					return nil, err
				}
				if !matched {
					continue
				}
				armEnv := NewEnv(env)
				for k, v := range bindings {
					armEnv.Define(k, v, false)
				}
				val, err := ev.EvalExpr(arm.Value, armEnv)
				if err != nil {
					return nil, err
				}
				if err := ev.checkNotConditionValue(val, arm.Line, arm.Col); err != nil {
					return nil, err
				}
				return val, nil
			}
			elseEnv := NewEnv(env)
			val, sig, err := ev.execBlock(e.ElseBody, elseEnv)
			if err != nil {
				return nil, err
			}
			if sig != nil {
				if sig.loopStop {
					return nil, newError("RuntimeError", e.Line, e.Col, ev.source, "Unexpected '-> stop' inside 'match' expression", "")
				}
				val = sig.val
			} else if e.ElseValue != nil {
				val, err = ev.EvalExpr(e.ElseValue, elseEnv)
				if err != nil {
					return nil, err
				}
			}
			if err := ev.checkNotConditionValue(val, e.Line, e.Col); err != nil {
				return nil, err
			}
			return val, nil

		case *SequenceValue:
			return ev.evalMatchList(tv, e.Arms, e.HasElse, e.ElseBody, e.ElseValue, env, e.Line, e.Col)

		default:
			return nil, newError(
				"RuntimeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("'match' requires text or a sequence of text, got %s", TypeName(targetVal)),
				"Pass a text string or a sequence of text items to 'match'.",
			)
		}

	case *SwarmLoopExpr:
		return ev.evalSwarmLoop(e, env)
	case *InboxExpr:
		return ev.evalInboxExpr(e)
	case *NumberConstraintExpr:
		bounds := make([]resolvedBound, 0, len(e.Bounds))
		for _, b := range e.Bounds {
			val, err := ev.EvalExpr(b.Value, env)
			if err != nil {
				return nil, err
			}
			n, ok := val.(float64)
			if !ok {
				return nil, newError("TypeError", b.Line, b.Col, ev.source, "Number constraint bound must evaluate to a number", "Use a numeric literal or constant.")
			}
			bounds = append(bounds, resolvedBound{op: b.Op, val: n})
		}
		return &NumberRangeValue{Bounds: bounds}, nil
	case *TextPatternExpr:
		segs := make([]resolvedTextPatternSeg, 0, len(e.Segments))
		for _, seg := range e.Segments {
			if !seg.IsExpr {
				segs = append(segs, resolvedTextPatternSeg{
					isLiteral: true,
					literal:   seg.Literal,
				})
				continue
			}
			optVals, err := ev.evalUnionVariantExpr(seg.TypeRef, env)
			if err != nil {
				return nil, err
			}
			subVariants := make([]resolvedUnionVariant, 0, len(optVals))
			for _, ov := range optVals {
				switch v := ov.(type) {
				case string:
					subVariants = append(subVariants, resolvedUnionVariant{kind: variantStringLit, strVal: v})
				case *TextPatternValue:
					subVariants = append(subVariants, resolvedUnionVariant{kind: variantTextPattern, textPattern: v.Pattern})
				}
			}
			segs = append(segs, resolvedTextPatternSeg{
				isLiteral:   false,
				subVariants: subVariants,
				repeat:      seg.Repeat,
			})
		}
		return &TextPatternValue{
			Pattern: &resolvedTextPattern{
				raw:  e.Raw,
				segs: segs,
			},
		}, nil
	}

	line, col := expr.Pos()
	return nil, newError("RuntimeError", line, col, ev.source, "Unsupported expression", "")
}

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
	return ev.callUserFunction(fn, args, line, col)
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
	return ev.callUserFunction(fn, args, line, col)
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
func buildDeclValues(prog *Program, source string) (map[string]*FuncDecl, map[string]Value, error) {
	staging := NewEvaluatorWithInput(source, prog, strings.NewReader(""), io.Discard)
	defer staging.Close()
	if staging.initErr != nil {
		return nil, nil, staging.initErr
	}
	fnList := staging.global.ListFuncs()
	funcsMap := make(map[string]*FuncDecl, len(fnList))
	for _, fn := range fnList {
		funcsMap[fn.Name] = fn
	}
	declsMap := make(map[string]Value)
	for name, val := range staging.global.SnapshotBindings() {
		switch tv := val.(type) {
		case *RecordValue:
			if tv != nil && tv.IsPrototype {
				declsMap[name] = tv
			}
		case *UnionValue:
			if tv != nil {
				declsMap[name] = tv
			}
		}
	}
	return funcsMap, declsMap, nil
}
