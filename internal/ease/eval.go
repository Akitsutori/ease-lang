package ease

import (
	"bufio"
	"ease-lang/internal/desktop"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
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
	maxGridCells     = 50_000_000
	maxHTTPBodyBytes = 10 * 1024 * 1024
)

// StepOutcome records the execution result of a single `step ... end` runbook block.
type StepOutcome struct {
	Index      int
	Total      int
	Title      string
	OK         bool
	DurationMs int64
	Error      string
}

// Evaluator executes parsed Ease programs.
type Evaluator struct {
	source                string
	out                   io.Writer
	trace                 io.Writer
	ioMu                  *sync.Mutex
	rt                    *runtimeLifecycle
	isChild               bool
	inReader              *bufio.Reader
	modules               map[string]*Evaluator
	global                *Env
	callDepth             int
	inSwarmWorker         bool
	initErr               error
	headlessScreen        bool
	headlessNet           bool
	headlessAudio         bool
	httpClient            *http.Client
	programArgs           []string
	programEnv            []string
	filePath              string
	debug                 *DebugController
	policy                CapabilityPolicy
	startMono             time.Time
	nowFunc               func() time.Time
	clockFunc             func() float64
	testState             *testRuntimeState
	stepTTY               *bool
	stepTickInterval      time.Duration
	suppressStepOut       bool
	stepResults           *[]StepOutcome
	stepTotal             int
	stepIndex             int
	activeStepOpen        bool
	activeStepInterrupted bool
	activeStepLastLen     int
	activeStepPrefix      string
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
	if ev.ioMu != nil {
		ev.ioMu.Lock()
		defer ev.ioMu.Unlock()
	}
	if ev.activeStepOpen {
		fmt.Fprint(ev.out, "\n")
		ev.activeStepInterrupted = true
		ev.activeStepLastLen = 0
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
	return newEvaluatorWithPolicy(source, prog, in, out, args, env, filePath, dbg, AllowAllPolicy())
}

func newEvaluatorWithPolicy(source string, prog *Program, in io.Reader, out io.Writer, args []string, env []string, filePath string, dbg *DebugController, policy CapabilityPolicy) *Evaluator {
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
		httpClient:  newHardenedHTTPClient(),
		programArgs: slices.Clone(args),
		programEnv:  slices.Clone(env),
		filePath:    filePath,
		debug:       dbg,
		policy:      policy.Clone(),
		startMono:   time.Now(),
		testState:   newTestRuntimeState(),
	}
	if err := ev.RegisterDeclarations(prog); err != nil {
		ev.initErr = err
	}
	return ev
}

// RegisterDeclarations registers functions, record blueprints, and union types from `prog`
// into the evaluator's existing global scope without resetting existing bindings.
type declItem struct {
	name  string
	def   *DefDecl
	union *UnionDecl
}

func (ev *Evaluator) RegisterDeclarations(prog *Program) error {
	if prog == nil {
		return nil
	}
	if err := ev.registerImports(prog.Imports); err != nil {
		return err
	}
	for _, fn := range prog.Functions {
		ev.global.SetFunc(fn.Name, fn)
	}
	for _, item := range ev.prepareOrderedDecls(prog) {
		if item.def != nil {
			if err := ev.registerDefDecl(item.def); err != nil {
				return err
			}
		} else if item.union != nil {
			if err := ev.registerUnionDecl(item.union); err != nil {
				return err
			}
		}
	}
	return ev.registerConsts(prog.Body)
}

func propagateRuntimeLifecycle(ev *Evaluator, rt *runtimeLifecycle) {
	if ev == nil {
		return
	}
	ev.rt = rt
	for _, sub := range ev.modules {
		propagateRuntimeLifecycle(sub, rt)
	}
}

func propagateTestState(ev *Evaluator, ts *testRuntimeState) {
	if ev == nil {
		return
	}
	ev.testState = ts
	for _, sub := range ev.modules {
		propagateTestState(sub, ts)
	}
}

func (ev *Evaluator) registerImports(imports []*ImportDecl) error {
	for _, imp := range imports {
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
		if !imp.IsFileImport && imp.Name != "" {
			modPath = "std/" + imp.Name + ".ease"
		} else if imp.IsFileImport && imp.Path != "" {
			if ev.filePath != "" {
				modPath = filepath.Join(filepath.Dir(ev.filePath), filepath.FromSlash(imp.Path))
			} else {
				modPath = filepath.Clean(imp.Path)
			}
		}
		modEv := newEvaluatorWithPolicy(imp.ModuleSource, imp.ModuleProg, ev.inReader, ev.out, ev.programArgs, ev.programEnv, modPath, ev.debug, ev.policy)
		modEv.ioMu = ev.ioMu
		propagateRuntimeLifecycle(modEv, ev.rt)
		propagateTestState(modEv, ev.testState)
		modEv.startMono = ev.startMono
		modEv.nowFunc = ev.nowFunc
		modEv.clockFunc = ev.clockFunc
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
	return nil
}

func addDeclExprDeps(expr Expr, ownerIdx int, localByName map[string]int, addEdge func(int, int)) {
	walkExpr(expr, nil, func(e Expr) bool {
		switch ex := e.(type) {
		case *IdentExpr:
			if depIdx, ok := localByName[ex.Name]; ok {
				addEdge(ownerIdx, depIdx)
			}
		case *TypedSequenceExpr:
			if depIdx, ok := localByName[ex.ElemType]; ok {
				addEdge(ownerIdx, depIdx)
			}
		case *MapExpr:
			if depIdx, ok := localByName[ex.ValType]; ok {
				addEdge(ownerIdx, depIdx)
			}
			if depIdx, ok := localByName[ex.KeyType]; ok {
				addEdge(ownerIdx, depIdx)
			}
		case *GridExpr:
			if depIdx, ok := localByName[ex.ElemType]; ok {
				addEdge(ownerIdx, depIdx)
			}
		}
		return true
	})
}

func (ev *Evaluator) prepareOrderedDecls(prog *Program) []declItem {
	var importedItems []declItem
	var localItems []declItem
	for _, d := range prog.Defs {
		it := declItem{name: d.Name, def: d}
		if d.Imported {
			importedItems = append(importedItems, it)
		} else {
			localItems = append(localItems, it)
		}
	}
	for _, u := range prog.Unions {
		it := declItem{name: u.Name, union: u}
		if u.Imported {
			importedItems = append(importedItems, it)
		} else {
			localItems = append(localItems, it)
		}
	}

	// Topologically order local defs/unions so top-down declarations work in any order.
	localByName := make(map[string]int, len(localItems))
	for i, it := range localItems {
		localByName[it.name] = i
	}
	inDegree := make([]int, len(localItems))
	dependents := make([][]int, len(localItems))
	addEdge := func(fromIdx, depIdx int) {
		if fromIdx == depIdx || slices.Contains(dependents[depIdx], fromIdx) {
			return
		}
		dependents[depIdx] = append(dependents[depIdx], fromIdx)
		inDegree[fromIdx]++
	}
	for i, it := range localItems {
		if it.def != nil {
			for _, f := range it.def.Fields {
				for _, opt := range f.Allowed {
					addDeclExprDeps(opt, i, localByName, addEdge)
				}
				if f.Domain != nil {
					addDeclExprDeps(f.Domain, i, localByName, addEdge)
				}
				addDeclExprDeps(f.Default, i, localByName, addEdge)
			}
		} else if it.union != nil {
			for _, ve := range it.union.Variants {
				addDeclExprDeps(ve, i, localByName, addEdge)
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
	// Pre-register empty record and union placeholders for all local decls so
	// self-referential and mutually recursive declarations resolve in any order.
	for _, it := range localItems {
		if it.def != nil {
			ev.global.Define(it.def.Name, &RecordValue{
				TypeName:    it.def.Name,
				Fields:      make(map[string]Value),
				Allowed:     make(map[string][]Value),
				Required:    make(map[string]bool),
				IsPrototype: true,
			}, false)
		} else if it.union != nil {
			ev.global.Define(it.union.Name, &UnionValue{
				TypeName: it.union.Name,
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
	return items
}

func (ev *Evaluator) registerDefDecl(def *DefDecl) error {
	fields := make(map[string]Value, len(def.Fields))
	allowed := make(map[string][]Value)
	required := make(map[string]bool)
	order := make([]string, 0, len(def.Fields))
	for _, f := range def.Fields {
		order = append(order, f.Name)
		if f.Domain != nil {
			if id, isId := f.Domain.(*IdentExpr); isId && (id.Name == "number" || id.Name == "text") {
				allowed[f.Name] = []Value{BaseTypeValue(id.Name)}
			} else {
				domVal, err := ev.EvalExpr(f.Domain, ev.global)
				if err != nil {
					return err
				}
				switch dv := domVal.(type) {
				case *UnionValue:
					opts := make([]Value, len(dv.Values))
					copy(opts, dv.Values)
					allowed[f.Name] = opts
				case *NumberRangeValue, *TextPatternValue:
					allowed[f.Name] = []Value{dv}
				}
			}
			defVal, err := ev.EvalExpr(f.Default, ev.global)
			if err != nil {
				return err
			}
			fields[f.Name] = instantiateRecordValue(defVal)
			continue
		}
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
			fields[f.Name] = nil
			required[f.Name] = true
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
			fields[f.Name] = nil
			required[f.Name] = true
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
	if existing, ok := ev.global.SnapshotBindings()[def.Name]; ok {
		if rv, isRec := existing.(*RecordValue); isRec && rv != nil {
			rv.Fields = fields
			rv.Allowed = allowed
			rv.Required = required
			rv.Order = order
			rv.IsPrototype = true
			return nil
		}
	}
	ev.global.Define(def.Name, &RecordValue{
		TypeName:    def.Name,
		Fields:      fields,
		Allowed:     allowed,
		Required:    required,
		Order:       order,
		IsPrototype: true,
	}, false)
	return nil
}

func (ev *Evaluator) registerUnionDecl(u *UnionDecl) error {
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
	if existing, ok := ev.global.SnapshotBindings()[u.Name]; ok {
		if uv, isUnion := existing.(*UnionValue); isUnion && uv != nil {
			uv.Values = vals
			return nil
		}
	}
	ev.global.Define(u.Name, &UnionValue{
		TypeName: u.Name,
		Values:   vals,
	}, false)
	return nil
}

func (ev *Evaluator) registerConsts(body []Stmt) error {
	orderedConsts, err := toposortConsts(body, ev.source)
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

func (ev *Evaluator) defaultValueForTypeName(typeName string, env *Env, line, col int) (Value, error) {
	switch typeName {
	case "number":
		return float64(0), nil
	case "text":
		return "", nil
	}
	if strings.HasPrefix(typeName, "sequence<") && strings.HasSuffix(typeName, ">") {
		return NewSequence(typeName[9 : len(typeName)-1]), nil
	}
	if strings.HasPrefix(typeName, "set<") && strings.HasSuffix(typeName, ">") {
		return NewSet(typeName[4 : len(typeName)-1]), nil
	}
	if strings.HasPrefix(typeName, "bag<") && strings.HasSuffix(typeName, ">") {
		return NewBag(typeName[4 : len(typeName)-1]), nil
	}
	if strings.HasPrefix(typeName, "map<") && strings.HasSuffix(typeName, ">") {
		inner := typeName[4 : len(typeName)-1]
		if k, v, ok := strings.Cut(inner, ","); ok {
			return NewMap(k, v), nil
		}
	}
	typeVal, ok := lookupTypeInEnv(env, typeName)
	if !ok {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Unknown grid element type %q", typeName), "Declare the type with 'def' or use 'number'/'text'.")
	}
	switch tv := typeVal.(type) {
	case *RecordValue:
		if len(tv.Required) > 0 {
			return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Record %q has required fields and cannot be default-filled in 'grid'", typeName), fmt.Sprintf("Provide an explicit fill value: 'grid <x> <y> of %s with <val>'.", typeName))
		}
		return instantiateRecordValue(tv), nil
	case *UnionValue:
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Union %q has no default value and requires 'with <val>' in 'grid'", typeName), fmt.Sprintf("Provide an explicit fill value: 'grid <x> <y> of %s with <val>'.", typeName))
	}
	return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Type %q has no default value and requires 'with <val>' in 'grid'", typeName), fmt.Sprintf("Provide an explicit fill value: 'grid <x> <y> of %s with <val>'.", typeName))
}

// EvalProgramWithInput parses and executes `source` with custom stdin/stdout streams.
func EvalProgramWithInput(source string, in io.Reader, out io.Writer) (Value, error) {
	return EvalProgramWithTrace(source, in, out, nil)
}

// EvalOptions configures program execution for CLI and embedded runs.
type EvalOptions struct {
	In                 io.Reader
	Out                io.Writer
	Trace              io.Writer
	Headless           bool
	Args               []string
	Env                []string
	Debug              *DebugController
	RunDebug           *RunDebugServer
	Now                func() time.Time
	Clock              func() float64
	StepTTY            *bool
	StepTickInterval   time.Duration
	SuppressStepOutput bool
	StepResults        *[]StepOutcome
	Policy             CapabilityPolicy
	CaptureWorld3D     func(world *desktop.World3D, textures map[uint32]desktop.PreviewTexture)
	GLBMaxError        float64
	GLBMaxRelError     float64
	GLBThinRadius      float64
	GLBPathSuffix      string
}

// EvalProgramWithOptions parses and executes `source` resolved relative to `filePath` with `opts`.
func EvalProgramWithOptions(source string, filePath string, opts EvalOptions) (Value, error) {
	return evalProgramWithEvalOptions(source, filePath, opts)
}

// EvalProgramWithTrace parses and executes `source` with custom stdin, stdout, and optional trace output.
func EvalProgramWithTrace(source string, in io.Reader, out io.Writer, trace io.Writer) (Value, error) {
	return evalProgramWithOptions(source, "", in, out, trace, false)
}

// EvalProgramWithTraceFromFile parses and executes `source` resolved relative to `filePath`.
func EvalProgramWithTraceFromFile(source string, filePath string, in io.Reader, out io.Writer, trace io.Writer) (Value, error) {
	return evalProgramWithOptions(source, filePath, in, out, trace, false)
}

// EvalProgramHeadlessWithTrace parses and executes `source` with headless screen simulation.
func EvalProgramHeadlessWithTrace(source string, in io.Reader, out io.Writer, trace io.Writer) (Value, error) {
	return evalProgramWithOptions(source, "", in, out, trace, true)
}

// EvalProgramHeadlessWithTraceFromFile parses and executes `source` resolved relative to `filePath` with headless screen simulation.
func EvalProgramHeadlessWithTraceFromFile(source string, filePath string, in io.Reader, out io.Writer, trace io.Writer) (Value, error) {
	return evalProgramWithOptions(source, filePath, in, out, trace, true)
}

func evalProgramWithOptions(source string, filePath string, in io.Reader, out io.Writer, trace io.Writer, headless bool) (Value, error) {
	return evalProgramWithEvalOptions(source, filePath, EvalOptions{
		In:       in,
		Out:      out,
		Trace:    trace,
		Headless: headless,
	})
}

func evalProgramWithEvalOptions(source string, filePath string, opts EvalOptions) (Value, error) {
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
	debugCtrl := opts.Debug
	if debugCtrl == nil && opts.RunDebug != nil {
		debugCtrl = opts.RunDebug.Controller()
	}
	ev := newEvaluatorWithPolicy(source, prog, opts.In, opts.Out, opts.Args, opts.Env, filePath, debugCtrl, opts.Policy)
	if opts.RunDebug != nil {
		ev.rt.runDebug = opts.RunDebug
		defer opts.RunDebug.MarkDone()
	}
	ev.nowFunc = opts.Now
	ev.clockFunc = opts.Clock
	ev.stepTTY = opts.StepTTY
	ev.stepTickInterval = opts.StepTickInterval
	ev.suppressStepOut = opts.SuppressStepOutput
	ev.stepResults = opts.StepResults
	for _, modEv := range ev.modules {
		modEv.nowFunc = ev.nowFunc
		modEv.clockFunc = ev.clockFunc
	}
	for _, st := range prog.Body {
		if _, isStep := st.(*StepBlock); isStep {
			ev.stepTotal++
		}
	}
	if debugCtrl != nil {
		debugCtrl.setProgramContext(prog, source, ev)
		debugCtrl.PushFrame("<main>", filePath, 1, 1, ev.global)
		defer debugCtrl.PopFrame()
	}
	defer ev.Close()
	ev.SetHeadlessScreen(opts.Headless)
	ev.SetHeadlessNet(opts.Headless)
	ev.SetHeadlessAudio(opts.Headless)
	ev.SetTrace(opts.Trace)
	ev.rt.captureWorld3D = opts.CaptureWorld3D
	ev.rt.glbMaxError = opts.GLBMaxError
	ev.rt.glbMaxRelError = opts.GLBMaxRelError
	ev.rt.glbThinRadius = opts.GLBThinRadius
	ev.rt.glbPathSuffix = opts.GLBPathSuffix
	ev.logTrace("parsed %d def(s), %d function(s), %d check block(s), %d top-level statement(s)",
		len(prog.Defs), len(prog.Functions), len(prog.Checks), len(prog.Body))
	res, execErr := ev.ExecStatements(prog.Body, ev.global)
	if execErr != nil {
		if opts.Headless && isAskEOFError(execErr) {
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
	return evalProgramWithOptions(source, "", os.Stdin, out, nil, false)
}

// EvalProgramFromFile parses and executes `source` resolved relative to `filePath`, writing `say` output to `out`.
func EvalProgramFromFile(source string, filePath string, out io.Writer) (Value, error) {
	return evalProgramWithOptions(source, filePath, os.Stdin, out, nil, false)
}

// ExecTopLevel runs a sequence of top-level statements in the evaluator's global environment.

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
