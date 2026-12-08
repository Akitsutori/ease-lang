package ease

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type wasmValKind int

const (
	wkVoid     wasmValKind = iota
	wkNum                  // f64
	wkText                 // i64 (packed ptr<<32 | len)
	wkCond                 // i32 (0 or 1)
	wkRec                  // i32 ptr to struct
	wkList                 // i32 ptr to list header
	wkUnion                // i32 ptr to [tag: i32, pad: i32, payload: i64]
	wkGrid                 // i32 ptr to grid header [dataPtr: i32 @0, width: i32 @4, height: i32 @8]
	wkGridCell             // i32 ptr to 24-byte struct [x: f64 @0, y: f64 @8, val: i64 @16]
	wkMap                  // i32 ptr to map header [keysListPtr: i32 @0, valsListPtr: i32 @4]
	wkMapEntry             // i32 ptr to 16-byte struct [key: i64 @0, val: i64 @8]
	wkSet                  // i32 ptr to set header [dataPtr: i32 @0, len: i32 @4, cap: i32 @8] (unique elements)
)

type wasmTypeInfo struct {
	kind     wasmValKind
	name     string // record, union, or list/grid/map value type
	elemKind wasmValKind
	keyKind  wasmValKind
	keyName  string
}

func (wt wasmTypeInfo) wasmStorageType() byte {
	switch wt.kind {
	case wkNum:
		return wasmF64
	case wkText:
		return wasmI64
	case wkCond, wkRec, wkList, wkUnion, wkGrid, wkGridCell, wkMap, wkMapEntry, wkSet:
		return wasmI32
	default:
		return wasmI64
	}
}

type wasmRecordField struct {
	name   string
	offset uint32
	typ    wasmTypeInfo
	def    *DefField
}

type wasmRecordLayout struct {
	name   string
	size   uint32
	fields []wasmRecordField
	byName map[string]wasmRecordField
	decl   *DefDecl
}

type wasmUnionVariant struct {
	tag       int32
	kind      wasmValKind
	name      string // record name or base type
	lit       string
	num       float64
	isBase    bool
	isRange   bool
	bounds    []resolvedBound
	isPattern bool
	pattern   *resolvedTextPattern
}

type wasmUnionLayout struct {
	name     string
	variants []wasmUnionVariant
}

type wasmFuncInfo struct {
	key        string // "fn" or "mod:fn"
	modAlias   string
	decl       *FuncDecl
	fnIdx      uint32
	paramTypes []wasmTypeInfo
	retType    wasmTypeInfo
}

type wasmVarSlot struct {
	isGlobal bool
	idx      uint32
	typ      wasmTypeInfo
}

type wasmCompiler struct {
	prog          *Program
	source        string
	filePath      string
	mod           *wasmModule
	rt            *wasmRuntime
	stepTotal     int
	stepIndex     int
	records       map[string]*wasmRecordLayout
	unions        map[string]*wasmUnionLayout
	unionDecls    map[string]*UnionDecl
	consts        map[string]*ConstDeclStmt
	sortedConsts  []*ConstDeclStmt
	emittedConsts map[string]bool
	funcs         map[string]*wasmFuncInfo
	globals       map[string]wasmVarSlot
	modules       map[string]*Program
	loopDepth     int
	breakDepth    int
	curFn         *wasmFuncInfo
	locals        map[string]wasmVarSlot
	localTypes    []byte

	// Browser screen-loop state machine
	hasScreenLoop    bool
	activeGlobal     uint32
	frameIdxGlob     uint32
	screenOpenedGlob uint32

	// Native CLI host caches
	allowHostCLI bool
	sysArgsGlob  uint32
	sysEnvGlob   uint32
}

// BuildWasmBundleFromFile compiles an Ease entry file and writes index.html, ease_host.js, and app.wasm into outDir.
func BuildWasmBundleFromFile(source, filePath, outDir string) error {
	wasmBytes, err := CompileProgramToWasm(source, filePath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("failed to create output directory %q: %w", outDir, err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "app.wasm"), wasmBytes, 0o644); err != nil {
		return fmt.Errorf("failed to write app.wasm: %w", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "ease_host.js"), []byte(wasmHostJS), 0o644); err != nil {
		return fmt.Errorf("failed to write ease_host.js: %w", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "index.html"), []byte(wasmIndexHTML), 0o644); err != nil {
		return fmt.Errorf("failed to write index.html: %w", err)
	}
	return nil
}

// CompileProgramToWasm parses, validates, and compiles an Ease program directly to a WASM 1.0 binary (browser target).
func CompileProgramToWasm(source, filePath string) ([]byte, error) {
	return compileProgramToWasmWithOpts(source, filePath, false)
}

// CompileProgramToWasmForHost parses, validates, and compiles an Ease program directly to a WASM 1.0 binary
// with native CLI host imports ('system', 'load', 'save', 'ask', 'map') enabled.
func CompileProgramToWasmForHost(source, filePath string) ([]byte, error) {
	return compileProgramToWasmWithOpts(source, filePath, true)
}

func compileProgramToWasmWithOpts(source, filePath string, allowHostCLI bool) ([]byte, error) {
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
	if err := validateWasmTargetSupported(prog, source, allowHostCLI); err != nil {
		return nil, err
	}

	stepTotal := 0
	for _, st := range prog.Body {
		if _, isStep := st.(*StepBlock); isStep {
			stepTotal++
		}
	}
	mod := newWasmModule(wasmStaticBase, 4) // 256 KB initial memory
	rt := newWasmRuntime(mod, allowHostCLI)
	wc := &wasmCompiler{
		prog:          prog,
		source:        source,
		filePath:      filePath,
		mod:           mod,
		rt:            rt,
		stepTotal:     stepTotal,
		records:       make(map[string]*wasmRecordLayout),
		unions:        make(map[string]*wasmUnionLayout),
		unionDecls:    make(map[string]*UnionDecl),
		consts:        make(map[string]*ConstDeclStmt),
		emittedConsts: make(map[string]bool),
		funcs:         make(map[string]*wasmFuncInfo),
		globals:       make(map[string]wasmVarSlot),
		modules:       make(map[string]*Program),
		allowHostCLI:  allowHostCLI,
	}

	if err := wc.compile(); err != nil {
		return nil, err
	}
	return mod.emit(), nil
}

func validateWasmTargetSupported(prog *Program, source string, allowHostCLI bool) error {
	for _, imp := range prog.Imports {
		if !imp.IsFileImport {
			switch imp.Name {
			case "network":
				return newError(
					"CompileError",
					imp.Line,
					imp.Col,
					source,
					fmt.Sprintf("Module %q is not supported for '--target wasm'", imp.Name),
					"Browser WASM builds support 'screen', 'random', 'synth', and local './file.ease' modules.",
				)
			case "system":
				if !allowHostCLI {
					return newError(
						"CompileError",
						imp.Line,
						imp.Col,
						source,
						fmt.Sprintf("Module %q is not supported for '--target wasm'", imp.Name),
						"Browser WASM builds support 'screen', 'random', 'synth', and local './file.ease' modules.",
					)
				}
			}
		} else if imp.ModuleProg != nil {
			if err := validateWasmTargetSupported(imp.ModuleProg, imp.ModuleSource, allowHostCLI); err != nil {
				return err
			}
		}
	}
	for _, fn := range prog.Functions {
		isBag := strings.HasPrefix(fn.ReturnType, "bag<")
		isMap := strings.HasPrefix(fn.ReturnType, "map<")
		if isBag || (!allowHostCLI && isMap) {
			return newError(
				"CompileError",
				fn.ReturnTypeLine,
				fn.ReturnTypeCol,
				source,
				fmt.Sprintf("'%s' return type is not supported for '--target wasm'", formatReturnTypeDisplay(fn.ReturnType, fn.ReturnElemType, fn.ReturnKeyType)),
				"Use 'sequence of <type>' when targeting browser WASM.",
			)
		}
	}
	var unsupportedErr error
	walkAllExprs(prog, func(e Expr) {
		if unsupportedErr != nil {
			return
		}
		switch ex := e.(type) {
		case *CallExpr:
			if ex.Module == "" && (ex.Callee == "load" || ex.Callee == "save") {
				if !allowHostCLI {
					unsupportedErr = newError(
						"CompileError",
						ex.Line,
						ex.Col,
						source,
						fmt.Sprintf("'%s' file I/O is not supported for '--target wasm'", ex.Callee),
						"Remove local filesystem 'load'/'save' calls when targeting browser WASM.",
					)
				}
			} else if ex.Module == "" && (ex.Callee == "insert" || ex.Callee == "keys") {
				if !allowHostCLI {
					unsupportedErr = newError(
						"CompileError",
						ex.Line,
						ex.Col,
						source,
						fmt.Sprintf("'%s' (map) is not supported for '--target wasm'", ex.Callee),
						"Use 'sequence' operations when targeting browser WASM.",
					)
				}
			}
		case *MapExpr:
			if !allowHostCLI {
				unsupportedErr = newError(
					"CompileError",
					ex.Line,
					ex.Col,
					source,
					"'map' container is not supported for '--target wasm'",
					"Use 'sequence' when targeting browser WASM.",
				)
			}
		case *SequenceExpr:
			if ex.ContainerKind() == "bag" {
				unsupportedErr = newError(
					"CompileError",
					ex.Line,
					ex.Col,
					source,
					fmt.Sprintf("'%s' container is not supported for '--target wasm'", ex.ContainerKind()),
					"Use 'sequence' when targeting browser WASM.",
				)
			}
		case *TypedSequenceExpr:
			if ex.ContainerKind() == "bag" {
				unsupportedErr = newError(
					"CompileError",
					ex.Line,
					ex.Col,
					source,
					fmt.Sprintf("'%s' container is not supported for '--target wasm'", ex.ContainerKind()),
					"Use 'sequence' when targeting browser WASM.",
				)
			}
		case *CastExpr:
			if ex.TypeName == "bag" || (!allowHostCLI && ex.MapKeyType != "") {
				unsupportedErr = newError(
					"CompileError",
					ex.TypeLine,
					ex.TypeCol,
					source,
					fmt.Sprintf("'as %s' is not supported for '--target wasm'", ex.TypeName),
					"Use 'sequence' when targeting browser WASM.",
				)
			}
		}
	})
	return unsupportedErr
}

func (wc *wasmCompiler) compile() error {
	wc.screenOpenedGlob = wc.mod.addGlobal(wasmI32, opI32Const)
	if wc.allowHostCLI {
		wc.sysArgsGlob = wc.mod.addGlobal(wasmI32, opI32Const)
		wc.sysEnvGlob = wc.mod.addGlobal(wasmI32, opI32Const)
	}
	wc.collectDecls()
	wc.rt.emitAllBodies()
	wc.emitPresentSceneHelper()

	if err := wc.compileFunctions(); err != nil {
		return err
	}
	if err := wc.compileEntryPoints(); err != nil {
		return err
	}

	// Set initial heapPtr right after static data.
	heapBase := wc.mod.heapBase()
	wc.mod.globals[wc.rt.heapPtrGlobal].initVal = int64(heapBase)
	wc.mod.globals[wc.rt.frameMarkGlobal].initVal = int64(heapBase)
	return nil
}

func (wc *wasmCompiler) collectDecls() {
	for _, st := range wc.prog.Body {
		if cs, ok := st.(*ConstDeclStmt); ok {
			wc.consts[cs.Name] = cs
		}
	}
	for _, imp := range wc.prog.Imports {
		alias := imp.Alias
		if alias == "" {
			alias = imp.Name
		}
		if imp.ModuleProg != nil {
			wc.modules[alias] = imp.ModuleProg
			for _, u := range imp.ModuleProg.Unions {
				wc.unionDecls[alias+"."+u.Name] = u
			}
		}
	}
	for _, u := range wc.prog.Unions {
		if !u.Imported {
			wc.unionDecls[u.Name] = u
		}
	}
	for _, imp := range wc.prog.Imports {
		alias := imp.Alias
		if alias == "" {
			alias = imp.Name
		}
		if imp.ModuleProg != nil {
			for _, u := range imp.ModuleProg.Unions {
				wc.registerUnion(alias+"."+u.Name, u, alias+".")
			}
			for _, d := range imp.ModuleProg.Defs {
				wc.registerDef(alias+"."+d.Name, d)
			}
			for _, fn := range imp.ModuleProg.Functions {
				if !imp.IsFileImport {
					if imp.Name == "system" && (fn.Name == "exit" || fn.Name == "run" || fn.Name == "remove" || fn.Name == "now" || fn.Name == "clock") {
						continue
					}
					if fn.Name == "open" || fn.Name == "present" || fn.Name == "clear" || fn.Name == "draw" || fn.Name == "show" || fn.Name == "roll" || fn.Name == "pick" || fn.Name == "shuffle" || fn.Name == "play" || fn.Name == "stop" {
						continue
					}
				}
				key := alias + ":" + fn.Name
				wc.funcs[key] = &wasmFuncInfo{key: key, modAlias: alias, decl: fn}
			}
		}
	}
	for _, u := range wc.prog.Unions {
		if !u.Imported {
			wc.registerUnion(u.Name, u, "")
		}
	}
	for _, d := range wc.prog.Defs {
		if !d.Imported {
			wc.registerDef(d.Name, d)
		}
	}
	if sorted, err := toposortConsts(wc.prog.Body, ""); err == nil {
		wc.sortedConsts = sorted
		for _, cs := range sorted {
			wt := wc.inferExprTypeWithEnv(cs.Value, wc.curEnvTypes(), "")
			if wt.kind == wkVoid {
				wt = wasmTypeInfo{kind: wkNum}
			}
			wc.ensureVar(cs.Name, wt)
		}
	}
	for _, fn := range wc.prog.Functions {
		wc.funcs[fn.Name] = &wasmFuncInfo{key: fn.Name, decl: fn}
	}

	// Sort function keys so signature inference and WASM function indices are 100% deterministic.
	funcKeys := make([]string, 0, len(wc.funcs))
	for k := range wc.funcs {
		funcKeys = append(funcKeys, k)
	}
	sort.Strings(funcKeys)

	// Multi-pass type inference without prematurely defaulting unknown params to f64,
	// so transitive callers (e.g. run_pacman -> ghost_step_x -> is_wall(maze)) propagate wkList cleanly.
	for range 4 {
		for _, k := range funcKeys {
			wc.inferFuncSig(wc.funcs[k], false)
		}
	}
	for _, k := range funcKeys {
		fi := wc.funcs[k]
		wc.inferFuncSig(fi, true)
		var pBytes []byte
		for _, pt := range fi.paramTypes {
			pBytes = append(pBytes, pt.wasmStorageType())
		}
		var rBytes []byte
		if fi.retType.kind != wkVoid {
			rBytes = []byte{fi.retType.wasmStorageType()}
		}
		fi.fnIdx = wc.mod.reserveFunc(pBytes, rBytes)
	}
}

func (wc *wasmCompiler) registerDef(name string, d *DefDecl) {
	if _, exists := wc.records[name]; exists {
		return
	}
	lay := &wasmRecordLayout{
		name:   name,
		byName: make(map[string]wasmRecordField, len(d.Fields)),
		decl:   d,
	}
	var off uint32
	for i := range d.Fields {
		f := &d.Fields[i]
		ft := wc.inferStaticExprType(f.Default, "")
		switch ft.kind {
		case wkUnion:
			if ul := wc.unions[ft.name]; ul != nil && len(ul.variants) > 0 {
				allText, allNum := true, true
				for _, uv := range ul.variants {
					if uv.kind != wkText {
						allText = false
					}
					if uv.kind != wkNum {
						allNum = false
					}
				}
				if allText {
					ft = wasmTypeInfo{kind: wkText}
				} else if allNum {
					ft = wasmTypeInfo{kind: wkNum}
				}
			}
		case wkVoid:
			if id, ok := f.Default.(*IdentExpr); ok {
				if dot := strings.LastIndex(name, "."); dot > 0 {
					qualU := name[:dot+1] + id.Name
					if wc.unions[qualU] != nil {
						ft = wasmTypeInfo{kind: wkText}
					}
				} else if wc.unions[id.Name] != nil {
					ft = wasmTypeInfo{kind: wkText}
				}
			}
		}
		if len(f.Allowed) > 0 {
			ft = wasmTypeInfo{kind: wkText}
		}
		rf := wasmRecordField{name: f.Name, offset: off, typ: ft, def: f}
		lay.fields = append(lay.fields, rf)
		lay.byName[f.Name] = rf
		off += 8
	}
	if off < 8 {
		off = 8
	}
	lay.size = off
	wc.records[name] = lay
}

func (wc *wasmCompiler) evalWasmBoundNum(e Expr) (float64, bool) {
	switch ex := e.(type) {
	case *NumberExpr:
		return ex.Value, true
	case *UnaryExpr:
		if ex.Op == "-" {
			if v, ok := wc.evalWasmBoundNum(ex.Right); ok {
				return -v, true
			}
		}
	case *IdentExpr:
		if cs := wc.consts[ex.Name]; cs != nil {
			return wc.evalWasmBoundNum(cs.Value)
		}
	}
	return 0, false
}

func (wc *wasmCompiler) resolveWasmTextPattern(tp *TextPatternExpr, name, prefix string) *resolvedTextPattern {
	segs := make([]resolvedTextPatternSeg, 0, len(tp.Segments))
	for _, seg := range tp.Segments {
		if !seg.IsExpr {
			segs = append(segs, resolvedTextPatternSeg{
				isLiteral: true,
				literal:   seg.Literal,
			})
			continue
		}
		var subName string
		switch tr := seg.TypeRef.(type) {
		case *IdentExpr:
			subName = tr.Name
			if prefix != "" && wc.unionDecls[prefix+subName] != nil {
				subName = prefix + subName
			}
		case *FieldExpr:
			if id, ok := tr.Target.(*IdentExpr); ok {
				subName = id.Name + "." + tr.Field
			}
		}
		if subDecl := wc.unionDecls[subName]; subDecl != nil {
			subPrefix := ""
			if dot := strings.LastIndex(subName, "."); dot > 0 {
				subPrefix = subName[:dot+1]
			}
			wc.registerUnion(subName, subDecl, subPrefix)
		}
		var subVariants []resolvedUnionVariant
		if subUL := wc.unions[subName]; subUL != nil {
			for _, uv := range subUL.variants {
				if uv.isPattern && uv.pattern != nil {
					subVariants = append(subVariants, resolvedUnionVariant{
						kind:        variantTextPattern,
						textPattern: uv.pattern,
					})
				} else if uv.kind == wkText && !uv.isBase {
					subVariants = append(subVariants, resolvedUnionVariant{
						kind:   variantStringLit,
						strVal: uv.lit,
					})
				}
			}
		}
		segs = append(segs, resolvedTextPatternSeg{
			isLiteral:   false,
			subName:     subName,
			subVariants: subVariants,
			repeat:      seg.Repeat,
		})
	}
	return &resolvedTextPattern{name: name, raw: tp.Raw, segs: segs}
}

func (wc *wasmCompiler) registerUnion(name string, u *UnionDecl, prefix string) {
	if _, exists := wc.unions[name]; exists {
		return
	}
	wc.unionDecls[name] = u
	ul := &wasmUnionLayout{name: name}
	wc.unions[name] = ul
	var tag int32
	for _, ve := range u.Variants {
		switch v := ve.(type) {
		case *StringExpr:
			tag++
			ul.variants = append(ul.variants, wasmUnionVariant{tag: tag, kind: wkText, lit: v.Value})
		case *NumberExpr:
			tag++
			ul.variants = append(ul.variants, wasmUnionVariant{tag: tag, kind: wkNum, num: v.Value})
		case *UnaryExpr:
			if v.Op == "-" {
				if num, ok := v.Right.(*NumberExpr); ok {
					tag++
					ul.variants = append(ul.variants, wasmUnionVariant{tag: tag, kind: wkNum, num: -num.Value})
				}
			}
		case *NumberConstraintExpr:
			bounds := make([]resolvedBound, 0, len(v.Bounds))
			for _, b := range v.Bounds {
				if bv, ok := wc.evalWasmBoundNum(b.Value); ok {
					bounds = append(bounds, resolvedBound{op: b.Op, val: bv})
				}
			}
			tag++
			ul.variants = append(ul.variants, wasmUnionVariant{tag: tag, kind: wkNum, isRange: true, bounds: bounds})
		case *TextPatternExpr:
			tag++
			pat := wc.resolveWasmTextPattern(v, name, prefix)
			ul.variants = append(ul.variants, wasmUnionVariant{tag: tag, kind: wkText, isPattern: true, pattern: pat})
		case *IdentExpr:
			switch v.Name {
			case "text":
				tag++
				ul.variants = append(ul.variants, wasmUnionVariant{tag: tag, kind: wkText, name: "text", isBase: true})
			case "number":
				tag++
				ul.variants = append(ul.variants, wasmUnionVariant{tag: tag, kind: wkNum, name: "number", isBase: true})
			default:
				subUName := prefix + v.Name
				if prefix != "" && wc.unionDecls[subUName] == nil && wc.unionDecls[v.Name] != nil {
					subUName = v.Name
				}
				if subDecl := wc.unionDecls[subUName]; subDecl != nil {
					subPrefix := ""
					if dot := strings.LastIndex(subUName, "."); dot > 0 {
						subPrefix = subUName[:dot+1]
					}
					wc.registerUnion(subUName, subDecl, subPrefix)
					if subUL := wc.unions[subUName]; subUL != nil {
						for _, sv := range subUL.variants {
							tag++
							sv.tag = tag
							ul.variants = append(ul.variants, sv)
						}
					}
					continue
				}
				recName := prefix + v.Name
				if prefix != "" && wc.records[recName] == nil && wc.records[v.Name] != nil {
					recName = v.Name
				}
				tag++
				ul.variants = append(ul.variants, wasmUnionVariant{tag: tag, kind: wkRec, name: recName})
			}
		case *FieldExpr:
			if id, ok := v.Target.(*IdentExpr); ok {
				qual := id.Name + "." + v.Field
				if subDecl := wc.unionDecls[qual]; subDecl != nil {
					wc.registerUnion(qual, subDecl, id.Name+".")
					if subUL := wc.unions[qual]; subUL != nil {
						for _, sv := range subUL.variants {
							tag++
							sv.tag = tag
							ul.variants = append(ul.variants, sv)
						}
					}
					continue
				}
				tag++
				ul.variants = append(ul.variants, wasmUnionVariant{tag: tag, kind: wkRec, name: qual})
			}
		}
	}
}

func (wc *wasmCompiler) inferFuncSig(fi *wasmFuncInfo, finalize bool) {
	// Infer parameter types from call sites; keep unknown params as wkVoid until finalize
	// so early passes never poison transitive callers with a premature wkNum fallback.
	if len(fi.paramTypes) != len(fi.decl.Params) {
		fi.paramTypes = make([]wasmTypeInfo, len(fi.decl.Params))
	}
	if fi.decl.ReturnType != "" {
		qualify := func(name string) string {
			if fi.modAlias != "" && name != "number" && name != "text" && !strings.Contains(name, ".") {
				q := fi.modAlias + "." + name
				if wc.records[q] != nil || wc.unions[q] != nil {
					return q
				}
			}
			return name
		}
		if fi.decl.ReturnElemType != "" {
			elemName := qualify(fi.decl.ReturnElemType)
			if strings.HasPrefix(fi.decl.ReturnType, "grid<") {
				fi.retType = wasmTypeInfo{kind: wkGrid, name: elemName, elemKind: wc.typeKindForName(elemName)}
			} else if strings.HasPrefix(fi.decl.ReturnType, "set<") {
				fi.retType = wasmTypeInfo{kind: wkSet, name: elemName, elemKind: wc.typeKindForName(elemName)}
			} else if strings.HasPrefix(fi.decl.ReturnType, "map<") {
				keyName := qualify(fi.decl.ReturnKeyType)
				if keyName == "" {
					keyName = "text"
				}
				fi.retType = wasmTypeInfo{kind: wkMap, name: elemName, elemKind: wc.typeKindForName(elemName), keyKind: wc.typeKindForName(keyName), keyName: keyName}
			} else {
				fi.retType = wasmTypeInfo{kind: wkList, name: elemName, elemKind: wc.typeKindForName(elemName)}
			}
		} else {
			retName := qualify(fi.decl.ReturnType)
			switch retName {
			case "number":
				fi.retType = wasmTypeInfo{kind: wkNum}
			case "text":
				fi.retType = wasmTypeInfo{kind: wkText}
			default:
				if wc.records[retName] != nil {
					fi.retType = wasmTypeInfo{kind: wkRec, name: retName}
				} else if wc.unions[retName] != nil {
					fi.retType = wc.unionWasmType(retName)
				} else {
					fi.retType = wasmTypeInfo{kind: wc.typeKindForName(retName), name: retName}
				}
			}
		}
	}
	for i, p := range fi.decl.Params {
		if t := wc.guessParamType(fi.decl, p); t.kind != wkVoid {
			fi.paramTypes[i] = t
		} else if fi.paramTypes[i].kind == wkVoid && fi.retType.kind != wkVoid {
			if retExpr := findFirstReturnExpr(fi.decl.Body); retExpr != nil {
				if id, ok := retExpr.(*IdentExpr); ok && id.Name == p {
					fi.paramTypes[i] = fi.retType
				}
			}
		}
		if finalize && fi.paramTypes[i].kind == wkVoid {
			fi.paramTypes[i] = wasmTypeInfo{kind: wkNum}
		}
	}
	if fi.decl.ReturnType != "" {
		return
	}
	if !stmtsHaveReturn(fi.decl.Body) {
		fi.retType = wasmTypeInfo{kind: wkVoid}
		return
	}
	// Infer return type from first ReturnStmt in body.
	retExpr := findFirstReturnExpr(fi.decl.Body)
	if retExpr == nil {
		fi.retType = wasmTypeInfo{kind: wkVoid}
		return
	}
	envTypes := make(map[string]wasmTypeInfo)
	for i, p := range fi.decl.Params {
		if fi.paramTypes[i].kind != wkVoid {
			envTypes[p] = fi.paramTypes[i]
		}
	}
	wc.collectLocalTypes(fi.decl.Body, envTypes, fi.modAlias)
	fi.retType = wc.inferExprTypeWithEnv(retExpr, envTypes, fi.modAlias)
	if finalize && fi.retType.kind == wkVoid {
		fi.retType = wasmTypeInfo{kind: wkNum}
	}
}

func (wc *wasmCompiler) collectLocalTypes(stmts []Stmt, env map[string]wasmTypeInfo, modPrefix string) {
	for _, st := range stmts {
		switch s := st.(type) {
		case *AssignStmt:
			if t := wc.inferExprTypeWithEnv(s.Value, env, modPrefix); t.kind != wkVoid {
				env[s.Name] = t
			}
		case *ConstDeclStmt:
			if t := wc.inferExprTypeWithEnv(s.Value, env, modPrefix); t.kind != wkVoid {
				env[s.Name] = t
			}
		case *LoopStmt:
			wc.collectLocalTypes(s.Body, env, modPrefix)
		case *TakeStmt:
			wc.collectLocalTypes(s.Body, env, modPrefix)
		case *CheckGuardStmt:
			wc.collectLocalTypes(s.Body, env, modPrefix)
			wc.collectLocalTypes(s.ElseBody, env, modPrefix)
		case *StepBlock:
			wc.collectLocalTypes(s.Body, env, modPrefix)
		}
	}
}

func findFirstReturnExpr(stmts []Stmt) Expr {
	for _, st := range stmts {
		switch s := st.(type) {
		case *ReturnStmt:
			return s.Value
		case *CheckGuardStmt:
			for _, r := range s.Rules {
				if r.Action != nil {
					if e := findFirstReturnExpr([]Stmt{r.Action}); e != nil {
						return e
					}
				}
			}
			if e := findFirstReturnExpr(s.Body); e != nil {
				return e
			}
			if e := findFirstReturnExpr(s.ElseBody); e != nil {
				return e
			}
		}
	}
	return nil
}

func cloneTypeEnv(env map[string]wasmTypeInfo, extraCap int) map[string]wasmTypeInfo {
	out := make(map[string]wasmTypeInfo, len(env)+extraCap)
	maps.Copy(out, env)
	return out
}

func (wc *wasmCompiler) bindIterableEnv(source Expr, curEnv, childEnv map[string]wasmTypeInfo) {
	lt := wc.inferExprTypeWithEnv(source, curEnv, "")
	childEnv["it.index"] = wasmTypeInfo{kind: wkNum}
	switch lt.kind {
	case wkGrid:
		childEnv["it.x"] = wasmTypeInfo{kind: wkNum}
		childEnv["it.y"] = wasmTypeInfo{kind: wkNum}
		childEnv["it.value"] = wasmTypeInfo{kind: lt.elemKind, name: lt.name}
	case wkMap:
		keyT := wasmTypeInfo{kind: lt.keyKind, name: lt.keyName}
		if keyT.kind == wkVoid {
			keyT = wasmTypeInfo{kind: wkText}
		}
		valT := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
		childEnv["it.key"] = keyT
		childEnv["it.value"] = valT
	case wkText:
		childEnv["it"] = wasmTypeInfo{kind: wkText}
	default:
		srcElem := wc.listElemWasmType(lt)
		if lt.elemKind != wkVoid {
			childEnv["it"] = srcElem
		}
	}
}

func (wc *wasmCompiler) listElemWasmType(lt wasmTypeInfo) wasmTypeInfo {
	if lt.elemKind == wkMapEntry {
		return wasmTypeInfo{
			kind:     wkMapEntry,
			name:     lt.name,
			elemKind: wc.typeKindForName(lt.name),
			keyKind:  lt.keyKind,
			keyName:  lt.keyName,
		}
	}
	t := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
	if t.kind == wkVoid {
		t.kind = wkNum
	}
	return t
}

func (wc *wasmCompiler) bindMatchArmEnv(pat MatchPattern, curEnv map[string]wasmTypeInfo, bindIt bool) map[string]wasmTypeInfo {
	armEnv := cloneTypeEnv(curEnv, len(pat.Segments)+2)
	if bindIt {
		armEnv["it"] = wasmTypeInfo{kind: wkText}
		armEnv["it.index"] = wasmTypeInfo{kind: wkNum}
	}
	for _, seg := range pat.Segments {
		if seg.Kind == MatchSegCapture {
			ct := wasmTypeInfo{kind: wkText}
			if seg.CastType != "" {
				ct = wasmTypeInfo{kind: wc.typeKindForName(seg.CastType), name: seg.CastType}
			}
			armEnv[seg.VarName] = ct
		}
	}
	return armEnv
}

func (wc *wasmCompiler) extractUnionRecordNarrowInEnv(cond Expr, env map[string]wasmTypeInfo) (string, string, bool) {
	var varName, typeName string
	switch c := cond.(type) {
	case *BinaryExpr:
		if c.Op != "is" {
			return "", "", false
		}
		id, ok := c.Left.(*IdentExpr)
		if !ok {
			return "", "", false
		}
		tn, isType := wc.exprAsTypeName(c.Right)
		if !isType {
			return "", "", false
		}
		varName, typeName = id.Name, tn
	case *TypeCheckExpr:
		if c.Negated {
			return "", "", false
		}
		id, ok := c.Target.(*IdentExpr)
		if !ok {
			return "", "", false
		}
		varName, typeName = id.Name, c.TypeName
	default:
		return "", "", false
	}
	if t, ok := env[varName]; ok && t.kind == wkUnion && wc.records[typeName] != nil {
		return varName, typeName, true
	}
	return "", "", false
}

func (wc *wasmCompiler) walkScopedStmts(stmts []Stmt, env map[string]wasmTypeInfo, onExpr func(Expr, map[string]wasmTypeInfo) bool) bool {
	for _, st := range stmts {
		switch s := st.(type) {
		case *ConstDeclStmt:
			if !wc.walkScopedExpr(s.Value, env, onExpr) {
				return false
			}
			if t := wc.inferExprTypeWithEnv(s.Value, env, ""); t.kind != wkVoid {
				env[s.Name] = t
			}
		case *AssignStmt:
			if !wc.walkScopedExpr(s.Value, env, onExpr) {
				return false
			}
			if t := wc.inferExprTypeWithEnv(s.Value, env, ""); t.kind != wkVoid {
				env[s.Name] = t
			}
		case *SayStmt:
			if !wc.walkScopedExpr(s.Value, env, onExpr) {
				return false
			}
		case *ExprStmt:
			if !wc.walkScopedExpr(s.Expression, env, onExpr) {
				return false
			}
		case *ReturnStmt:
			if !wc.walkScopedExpr(s.Value, env, onExpr) {
				return false
			}
		case *SpawnStmt:
			if s.Call != nil && !wc.walkScopedExpr(s.Call, env, onExpr) {
				return false
			}
		case *LoopStmt:
			if !wc.walkScopedExpr(s.Iterable, env, onExpr) {
				return false
			}
			loopEnv := cloneTypeEnv(env, 4)
			if s.Iterable != nil {
				wc.bindIterableEnv(s.Iterable, env, loopEnv)
			}
			if !wc.walkScopedStmts(s.Body, loopEnv, onExpr) {
				return false
			}
		case *TakeStmt:
			if !wc.walkScopedExpr(s.Inbox, env, onExpr) {
				return false
			}
			if !wc.walkScopedStmts(s.Body, cloneTypeEnv(env, 2), onExpr) {
				return false
			}
		case *CheckGuardStmt:
			if !wc.walkScopedExpr(s.Cond, env, onExpr) {
				return false
			}
			for _, r := range s.Rules {
				if !wc.walkScopedExpr(r.Cond, env, onExpr) {
					return false
				}
				if r.Action != nil {
					rEnv := env
					if varName, recName, ok := wc.extractUnionRecordNarrowInEnv(r.Cond, env); ok {
						rEnv = cloneTypeEnv(env, 1)
						rEnv[varName] = wasmTypeInfo{kind: wkRec, name: recName}
					}
					if !wc.walkScopedStmts([]Stmt{r.Action}, rEnv, onExpr) {
						return false
					}
				}
			}
			bodyEnv := cloneTypeEnv(env, 2)
			if varName, recName, ok := wc.extractUnionRecordNarrowInEnv(s.Cond, env); ok {
				bodyEnv[varName] = wasmTypeInfo{kind: wkRec, name: recName}
			}
			if !wc.walkScopedStmts(s.Body, bodyEnv, onExpr) {
				return false
			}
			if !wc.walkScopedStmts(s.ElseBody, cloneTypeEnv(env, 2), onExpr) {
				return false
			}
		case *MatchStmt:
			if !wc.walkScopedExpr(s.Target, env, onExpr) {
				return false
			}
			for _, arm := range s.Arms {
				armEnv := wc.bindMatchArmEnv(arm.Pattern, env, false)
				if arm.Action != nil && !wc.walkScopedStmts([]Stmt{arm.Action}, armEnv, onExpr) {
					return false
				}
				if !wc.walkScopedStmts(arm.Body, armEnv, onExpr) {
					return false
				}
			}
			if !wc.walkScopedStmts(s.ElseBody, cloneTypeEnv(env, 2), onExpr) {
				return false
			}
		case *CheckIsStmt:
			if !wc.walkScopedExpr(s.Actual, env, onExpr) || !wc.walkScopedExpr(s.Expected, env, onExpr) {
				return false
			}
		case *CheckIsNotStmt:
			if !wc.walkScopedExpr(s.Actual, env, onExpr) || !wc.walkScopedExpr(s.Unexpected, env, onExpr) {
				return false
			}
		case *CheckCondStmt:
			if !wc.walkScopedExpr(s.Condition, env, onExpr) {
				return false
			}
		case *CheckIsErrorStmt:
			if !wc.walkScopedExpr(s.Expression, env, onExpr) {
				return false
			}
		case *StepBlock:
			if !wc.walkScopedStmts(s.Body, env, onExpr) {
				return false
			}
		}
	}
	return true
}

func (wc *wasmCompiler) walkScopedExpr(e Expr, env map[string]wasmTypeInfo, onExpr func(Expr, map[string]wasmTypeInfo) bool) bool {
	if e == nil {
		return true
	}
	if !onExpr(e, env) {
		return false
	}
	switch ex := e.(type) {
	case *UnaryExpr:
		return wc.walkScopedExpr(ex.Right, env, onExpr)
	case *BinaryExpr:
		return wc.walkScopedExpr(ex.Left, env, onExpr) && wc.walkScopedExpr(ex.Right, env, onExpr)
	case *CallExpr:
		for _, a := range ex.Args {
			if !wc.walkScopedExpr(a, env, onExpr) {
				return false
			}
		}
	case *FieldExpr:
		return wc.walkScopedExpr(ex.Target, env, onExpr)
	case *LookupExpr:
		return wc.walkScopedExpr(ex.Target, env, onExpr) &&
			wc.walkScopedExpr(ex.Index, env, onExpr) &&
			wc.walkScopedExpr(ex.Index2, env, onExpr) &&
			wc.walkScopedExpr(ex.Fallback, env, onExpr)
	case *GridExpr:
		if !wc.walkScopedExpr(ex.WidthExpr, env, onExpr) ||
			!wc.walkScopedExpr(ex.HeightExpr, env, onExpr) ||
			!wc.walkScopedExpr(ex.FillExpr, env, onExpr) {
			return false
		}
		for _, row := range ex.Rows {
			for _, cell := range row {
				if !wc.walkScopedExpr(cell, env, onExpr) {
					return false
				}
			}
		}
	case *SequenceExpr:
		for _, el := range ex.Elements {
			if !wc.walkScopedExpr(el, env, onExpr) {
				return false
			}
		}
	case *TypedSequenceExpr:
		for _, row := range ex.Rows {
			for _, u := range row {
				if !wc.walkScopedExpr(u.Value, env, onExpr) {
					return false
				}
			}
		}
	case *WithExpr:
		if !wc.walkScopedExpr(ex.Base, env, onExpr) {
			return false
		}
		for _, u := range ex.Updates {
			if !wc.walkScopedExpr(u.Value, env, onExpr) {
				return false
			}
		}
	case *WhereExpr:
		if !wc.walkScopedExpr(ex.Target, env, onExpr) {
			return false
		}
		wEnv := cloneTypeEnv(env, 4)
		wc.bindIterableEnv(ex.Target, env, wEnv)
		for _, c := range ex.Conditions {
			if !wc.walkScopedExpr(c, wEnv, onExpr) {
				return false
			}
		}
	case *ProjectExpr:
		if !wc.walkScopedExpr(ex.Source, env, onExpr) {
			return false
		}
		pEnv := cloneTypeEnv(env, 4)
		wc.bindIterableEnv(ex.Source, env, pEnv)
		return wc.walkScopedExpr(ex.Body, pEnv, onExpr)
	case *QuantifierExpr:
		if !wc.walkScopedExpr(ex.Source, env, onExpr) {
			return false
		}
		qEnv := cloneTypeEnv(env, 4)
		wc.bindIterableEnv(ex.Source, env, qEnv)
		return wc.walkScopedExpr(ex.Cond, qEnv, onExpr)
	case *UpdateExpr:
		if !wc.walkScopedExpr(ex.Target, env, onExpr) ||
			!wc.walkScopedExpr(ex.Index, env, onExpr) ||
			!wc.walkScopedExpr(ex.Index2, env, onExpr) ||
			!wc.walkScopedExpr(ex.Val, env, onExpr) {
			return false
		}
		uEnv := cloneTypeEnv(env, 4)
		wc.bindIterableEnv(ex.Target, env, uEnv)
		if !wc.walkScopedExpr(ex.Where, uEnv, onExpr) {
			return false
		}
		for _, u := range ex.Updates {
			if !wc.walkScopedExpr(u.Value, uEnv, onExpr) {
				return false
			}
		}
	case *SortByExpr:
		if !wc.walkScopedExpr(ex.Target, env, onExpr) {
			return false
		}
		sEnv := cloneTypeEnv(env, 4)
		wc.bindIterableEnv(ex.Target, env, sEnv)
		for _, k := range ex.Keys {
			if !wc.walkScopedExpr(k, sEnv, onExpr) {
				return false
			}
		}
	case *CastExpr:
		return wc.walkScopedExpr(ex.Target, env, onExpr) && wc.walkScopedExpr(ex.Fallback, env, onExpr)
	case *TypeCheckExpr:
		return wc.walkScopedExpr(ex.Target, env, onExpr)
	case *InterpStringExpr:
		for _, p := range ex.Parts {
			if p.IsExpr && !wc.walkScopedExpr(p.Expr, env, onExpr) {
				return false
			}
		}
	case *MatchExpr:
		if !wc.walkScopedExpr(ex.Target, env, onExpr) {
			return false
		}
		lt := wc.inferExprTypeWithEnv(ex.Target, env, "")
		isList := lt.kind == wkList || lt.kind == wkSet
		for _, arm := range ex.Arms {
			armEnv := wc.bindMatchArmEnv(arm.Pattern, env, isList)
			if !wc.walkScopedExpr(arm.Value, armEnv, onExpr) {
				return false
			}
		}
		return wc.walkScopedStmts(ex.ElseBody, cloneTypeEnv(env, 2), onExpr) &&
			wc.walkScopedExpr(ex.ElseValue, env, onExpr)
	case *SwarmLoopExpr:
		if !wc.walkScopedExpr(ex.Iterable, env, onExpr) {
			return false
		}
		swEnv := cloneTypeEnv(env, 4)
		wc.bindIterableEnv(ex.Iterable, env, swEnv)
		return wc.walkScopedExpr(ex.Body, swEnv, onExpr)
	}
	return true
}

func (wc *wasmCompiler) guessParamType(fn *FuncDecl, param string) wasmTypeInfo {
	// Check call sites across program (including caller local variable types and loop/match scopes) first.
	var guessed wasmTypeInfo
	checkStmts := func(stmts []Stmt, env map[string]wasmTypeInfo) {
		wc.walkScopedStmts(stmts, env, func(e Expr, curEnv map[string]wasmTypeInfo) bool {
			if guessed.kind != wkVoid {
				return false
			}
			if ce, ok := e.(*CallExpr); ok && ce.Callee == fn.Name {
				for i, p := range fn.Params {
					if p == param && i < len(ce.Args) {
						t := wc.inferExprTypeWithEnv(ce.Args[i], curEnv, "")
						if t.kind != wkVoid {
							guessed = t
							return false
						}
					}
				}
			}
			return true
		})
	}
	topEnv := make(map[string]wasmTypeInfo)
	wc.collectLocalTypes(wc.prog.Body, topEnv, "")
	checkStmts(wc.prog.Body, topEnv)
	for _, caller := range wc.prog.Functions {
		if guessed.kind != wkVoid {
			break
		}
		cEnv := make(map[string]wasmTypeInfo)
		if cfi := wc.funcs[caller.Name]; cfi != nil {
			for i, cp := range caller.Params {
				if i < len(cfi.paramTypes) && cfi.paramTypes[i].kind != wkVoid {
					cEnv[cp] = cfi.paramTypes[i]
				}
			}
		}
		wc.collectLocalTypes(caller.Body, cEnv, "")
		checkStmts(caller.Body, cEnv)
	}
	if guessed.kind != wkVoid {
		return guessed
	}
	walkStmtsAndExprs(fn.Body, func(st Stmt) {
		if guessed.kind != wkVoid {
			return
		}
		if ms, ok := st.(*MatchStmt); ok {
			if id, isId := ms.Target.(*IdentExpr); isId && id.Name == param {
				guessed = wasmTypeInfo{kind: wkText}
			}
		}
	}, func(e Expr) {
		if guessed.kind != wkVoid || e == nil {
			return
		}
		if ce, ok := e.(*CallExpr); ok && ce.Module == "" {
			switch ce.Callee {
			case "trim", "upper", "lower", "split", "replace", "load":
				if len(ce.Args) >= 1 {
					if id, isId := ce.Args[0].(*IdentExpr); isId && id.Name == param {
						guessed = wasmTypeInfo{kind: wkText}
					}
				}
			}
		}
	})
	if guessed.kind != wkVoid {
		return guessed
	}
	return wasmTypeInfo{kind: wkVoid}
}

func (wc *wasmCompiler) inferStaticExprType(e Expr, modPrefix string) wasmTypeInfo {
	return wc.inferExprTypeWithEnv(e, nil, modPrefix)
}

func (wc *wasmCompiler) closedLiteralUnionVariants(recName, fieldName string) ([]wasmUnionVariant, bool) {
	lay := wc.records[recName]
	if lay == nil {
		return nil, false
	}
	rf, ok := lay.byName[fieldName]
	if !ok || rf.def == nil {
		return nil, false
	}

	modPrefix := ""
	if dot := strings.LastIndex(recName, "."); dot > 0 {
		modPrefix = recName[:dot+1]
	}
	if len(rf.def.Allowed) > 0 {
		return wc.closedLiteralUnionVariantsFromExprs(rf.def.Allowed, modPrefix)
	}
	if rf.def.Default != nil {
		switch rf.def.Default.(type) {
		case *IdentExpr, *FieldExpr:
			return wc.closedLiteralUnionVariantsFromExprs([]Expr{rf.def.Default}, modPrefix)
		}
	}
	return nil, false
}

func (wc *wasmCompiler) closedLiteralUnionVariantsByName(unionName string) ([]wasmUnionVariant, bool) {
	ud := wc.unionDecls[unionName]
	if ud == nil {
		return nil, false
	}
	modPrefix := ""
	if dot := strings.LastIndex(unionName, "."); dot > 0 {
		modPrefix = unionName[:dot+1]
	}
	return wc.closedLiteralUnionVariantsFromExprs(ud.Variants, modPrefix)
}

func (wc *wasmCompiler) closedLiteralUnionVariantsFromExprs(exprs []Expr, modPrefix string) ([]wasmUnionVariant, bool) {
	visiting := make(map[string]bool)
	var expandExprs func(exprs []Expr, pfx string) ([]wasmUnionVariant, bool)
	expandExprs = func(exprs []Expr, pfx string) ([]wasmUnionVariant, bool) {
		var out []wasmUnionVariant
		for _, ve := range exprs {
			switch ex := ve.(type) {
			case *StringExpr:
				out = append(out, wasmUnionVariant{kind: wkText, lit: ex.Value})
			case *NumberExpr:
				out = append(out, wasmUnionVariant{kind: wkNum, num: ex.Value})
			case *UnaryExpr:
				if ex.Op == "-" {
					if n, isNum := ex.Right.(*NumberExpr); isNum {
						out = append(out, wasmUnionVariant{kind: wkNum, num: -n.Value})
						continue
					}
				}
				return nil, false
			case *IdentExpr:
				if ex.Name == "text" || ex.Name == "number" {
					return nil, false
				}
				uName := pfx + ex.Name
				ud := wc.unionDecls[uName]
				if ud == nil {
					uName = ex.Name
					ud = wc.unionDecls[uName]
				}
				if ud == nil || visiting[uName] {
					return nil, false
				}
				visiting[uName] = true
				subPfx := ""
				if dot := strings.LastIndex(uName, "."); dot > 0 {
					subPfx = uName[:dot+1]
				}
				sub, ok := expandExprs(ud.Variants, subPfx)
				delete(visiting, uName)
				if !ok {
					return nil, false
				}
				out = append(out, sub...)
			case *FieldExpr:
				id, ok := ex.Target.(*IdentExpr)
				if !ok {
					return nil, false
				}
				uName := id.Name + "." + ex.Field
				ud := wc.unionDecls[uName]
				if ud == nil || visiting[uName] {
					return nil, false
				}
				visiting[uName] = true
				sub, ok := expandExprs(ud.Variants, id.Name+".")
				delete(visiting, uName)
				if !ok {
					return nil, false
				}
				out = append(out, sub...)
			default:
				return nil, false
			}
		}
		return out, len(out) > 0
	}
	return expandExprs(exprs, modPrefix)
}

func (wc *wasmCompiler) inferExprTypeWithEnv(e Expr, env map[string]wasmTypeInfo, modPrefix string) wasmTypeInfo {
	if e == nil {
		return wasmTypeInfo{kind: wkVoid}
	}
	switch ex := e.(type) {
	case *NumberExpr, *NumberConstraintExpr:
		return wasmTypeInfo{kind: wkNum}
	case *StringExpr, *InterpStringExpr, *TextPatternExpr:
		return wasmTypeInfo{kind: wkText}
	case *IdentExpr:
		if ex.Name == "number" {
			return wasmTypeInfo{kind: wkNum}
		}
		if ex.Name == "text" {
			return wasmTypeInfo{kind: wkText}
		}
		if env != nil {
			if t, ok := env[ex.Name]; ok {
				return t
			}
		}
		if g, ok := wc.globals[ex.Name]; ok {
			return g.typ
		}
		if modPrefix != "" && wc.records[modPrefix+"."+ex.Name] != nil {
			return wasmTypeInfo{kind: wkRec, name: modPrefix + "." + ex.Name}
		}
		if wc.records[ex.Name] != nil {
			return wasmTypeInfo{kind: wkRec, name: ex.Name}
		}
		if modPrefix != "" && wc.unions[modPrefix+"."+ex.Name] != nil {
			return wasmTypeInfo{kind: wkUnion, name: modPrefix + "." + ex.Name}
		}
		if wc.unions[ex.Name] != nil {
			return wasmTypeInfo{kind: wkUnion, name: ex.Name}
		}
		if fi := wc.funcs[ex.Name]; fi != nil && len(fi.decl.Params) == 0 {
			return fi.retType
		}
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok && id.Name == "it" && ex.Field == "index" {
			return wasmTypeInfo{kind: wkNum}
		}
		if id, ok := ex.Target.(*IdentExpr); ok && id.Name == "it" {
			if ft, has := env["it."+ex.Field]; has {
				return ft
			}
		}
		if id, ok := ex.Target.(*IdentExpr); ok {
			if wc.modules[id.Name] != nil {
				if id.Name == "system" {
					switch ex.Field {
					case "ok":
						return wasmTypeInfo{kind: wkNum}
					case "arguments":
						return wasmTypeInfo{kind: wkList, name: "text", elemKind: wkText}
					case "environment":
						return wasmTypeInfo{kind: wkMap, name: "text", elemKind: wkText, keyKind: wkText, keyName: "text"}
					}
				}
				qual := id.Name + "." + ex.Field
				if wc.records[qual] != nil {
					return wasmTypeInfo{kind: wkRec, name: qual}
				}
				if wc.unions[qual] != nil {
					return wasmTypeInfo{kind: wkUnion, name: qual}
				}
			}
		}
		t := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
		if t.kind == wkRec {
			if lay := wc.records[t.name]; lay != nil {
				if rf, ok := lay.byName[ex.Field]; ok {
					return rf.typ
				}
			}
		}
		if t.kind == wkGrid && (ex.Field == "width" || ex.Field == "height") {
			return wasmTypeInfo{kind: wkNum}
		}
		if t.kind == wkGridCell {
			switch ex.Field {
			case "x", "y":
				return wasmTypeInfo{kind: wkNum}
			case "value":
				innerName := t.name
				if strings.HasPrefix(innerName, "grid_cell<") && strings.HasSuffix(innerName, ">") {
					innerName = innerName[10 : len(innerName)-1]
				}
				return wasmTypeInfo{kind: wc.typeKindForName(innerName), name: innerName}
			}
		}
		if t.kind == wkMapEntry {
			switch ex.Field {
			case "key":
				return wasmTypeInfo{kind: t.keyKind, name: t.keyName}
			case "value":
				return wasmTypeInfo{kind: t.elemKind, name: t.name}
			}
		}
	case *WithExpr:
		return wc.inferExprTypeWithEnv(ex.Base, env, modPrefix)
	case *TypedSequenceExpr:
		k := wkList
		if ex.ContainerKind() == "set" {
			k = wkSet
		}
		return wasmTypeInfo{kind: k, name: ex.ElemType, elemKind: wc.typeKindForName(ex.ElemType)}
	case *SequenceExpr:
		k := wkList
		if ex.ContainerKind() == "set" {
			k = wkSet
		}
		if len(ex.Elements) > 0 {
			et := wc.inferExprTypeWithEnv(ex.Elements[0], env, modPrefix)
			return wasmTypeInfo{kind: k, name: et.name, elemKind: et.kind}
		}
		return wasmTypeInfo{kind: k, elemKind: wkNum}
	case *MapExpr:
		keyName := ex.KeyType
		if keyName == "" {
			keyName = "text"
		}
		valName := ex.ValType
		if valName == "" {
			valName = "text"
		}
		return wasmTypeInfo{
			kind:     wkMap,
			name:     valName,
			elemKind: wc.typeKindForName(valName),
			keyKind:  wc.typeKindForName(keyName),
			keyName:  keyName,
		}
	case *GridExpr:
		elemName := ex.ElemType
		if elemName == "" && ex.FillExpr != nil {
			ft := wc.inferExprTypeWithEnv(ex.FillExpr, env, modPrefix)
			elemName = ft.name
			switch ft.kind {
			case wkNum:
				elemName = "number"
			case wkText:
				elemName = "text"
			}
		}
		if elemName == "" && len(ex.Rows) > 0 && len(ex.Rows[0]) > 0 {
			ft := wc.inferExprTypeWithEnv(ex.Rows[0][0], env, modPrefix)
			elemName = ft.name
			switch ft.kind {
			case wkNum:
				elemName = "number"
			case wkText:
				elemName = "text"
			}
		}
		return wasmTypeInfo{kind: wkGrid, name: elemName, elemKind: wc.typeKindForName(elemName)}
	case *LookupExpr:
		lt := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
		if lt.kind == wkList || lt.kind == wkGrid || lt.kind == wkMap {
			if lt.kind == wkList && lt.elemKind == wkMapEntry {
				return wc.listElemWasmType(lt)
			}
			return wasmTypeInfo{kind: lt.elemKind, name: lt.name}
		}
		if lt.kind == wkText {
			return wasmTypeInfo{kind: wkText}
		}
		if ex.Fallback != nil {
			return wc.inferExprTypeWithEnv(ex.Fallback, env, modPrefix)
		}
	case *CastExpr:
		if call, isCall := ex.Target.(*CallExpr); isCall && call.Module == "" && call.Callee == "save" {
			return wasmTypeInfo{kind: wkVoid}
		}
		if ex.TypeName == "number" {
			vt := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
			if vt.kind == wkList {
				return wasmTypeInfo{kind: wkList, name: "number", elemKind: wkNum}
			}
			return wasmTypeInfo{kind: wkNum}
		}
		if ex.TypeName == "bytes" {
			return wasmTypeInfo{kind: wkList, name: "number", elemKind: wkNum}
		}
		if ex.TypeName == "text" {
			vt := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
			if vt.kind == wkList {
				return wasmTypeInfo{kind: wkList, name: "text", elemKind: wkText}
			}
			return wasmTypeInfo{kind: wkText}
		}
		if ex.TypeName == "json" {
			return wasmTypeInfo{kind: wkText}
		}
		if ex.TypeName == "set" {
			vt := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
			return wasmTypeInfo{kind: wkSet, name: vt.name, elemKind: vt.elemKind}
		}
		if wc.records[ex.TypeName] != nil {
			return wasmTypeInfo{kind: wkRec, name: ex.TypeName}
		}
		if wc.unions[ex.TypeName] != nil {
			vt := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
			ut := wc.unionWasmType(ex.TypeName)
			if vt.kind == wkList {
				return wasmTypeInfo{kind: wkList, name: ex.TypeName, elemKind: ut.kind}
			}
			return ut
		}
	case *BinaryExpr:
		switch ex.Op {
		case ">", "<", ">=", "<=", "is", "is not", "is-not", "and", "or":
			return wasmTypeInfo{kind: wkCond}
		case "+", "-", "*", "/", "%":
			lt := wc.inferExprTypeWithEnv(ex.Left, env, modPrefix)
			rt := wc.inferExprTypeWithEnv(ex.Right, env, modPrefix)
			if lt.kind == wkGrid || rt.kind == wkGrid {
				if lt.kind == wkGrid {
					return lt
				}
				return rt
			}
			if lt.kind == wkList || rt.kind == wkList {
				return wasmTypeInfo{kind: wkList, name: "number", elemKind: wkNum}
			}
			if ex.Op == "+" && lt.kind == wkText {
				return wasmTypeInfo{kind: wkText}
			}
			return wasmTypeInfo{kind: wkNum}
		default:
			return wasmTypeInfo{kind: wkNum}
		}
	case *UnaryExpr:
		if ex.Op == "not" {
			return wasmTypeInfo{kind: wkCond}
		}
		return wasmTypeInfo{kind: wkNum}
	case *TypeCheckExpr:
		return wasmTypeInfo{kind: wkCond}
	case *InboxExpr:
		return wasmTypeInfo{kind: wkList, name: ex.ElemType}
	case *BoolExpr:
		return wasmTypeInfo{kind: wkCond}
	case *QuantifierExpr:
		return wasmTypeInfo{kind: wkCond}
	case *WhereExpr:
		wt := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
		if wt.kind == wkGrid {
			return wasmTypeInfo{kind: wkList, name: "grid_cell<" + wt.name + ">", elemKind: wkGridCell}
		}
		if wt.kind == wkMap {
			return wasmTypeInfo{kind: wkList, name: wt.name, elemKind: wkMapEntry, keyKind: wt.keyKind, keyName: wt.keyName}
		}
		return wt
	case *ProjectExpr:
		lt := wc.inferExprTypeWithEnv(ex.Source, env, modPrefix)
		if lt.kind == wkMap {
			projEnv := make(map[string]wasmTypeInfo, len(env)+2)
			maps.Copy(projEnv, env)
			projEnv["it"] = wasmTypeInfo{kind: wkMapEntry, name: lt.name, elemKind: lt.elemKind, keyKind: lt.keyKind, keyName: lt.keyName}
			projEnv["it.index"] = wasmTypeInfo{kind: wkNum}
			bt := wc.inferExprTypeWithEnv(ex.Body, projEnv, modPrefix)
			if bt.kind == wkVoid {
				bt.kind = wkNum
			}
			return wasmTypeInfo{kind: wkList, name: bt.name, elemKind: bt.kind}
		}
		if lt.kind == wkGrid {
			projEnv := make(map[string]wasmTypeInfo, len(env)+2)
			maps.Copy(projEnv, env)
			projEnv["it"] = wasmTypeInfo{kind: wkGridCell, name: "grid_cell<" + lt.name + ">"}
			projEnv["it.index"] = wasmTypeInfo{kind: wkNum}
			bt := wc.inferExprTypeWithEnv(ex.Body, projEnv, modPrefix)
			if bt.kind == wkVoid {
				bt.kind = wkNum
			}
			ek := bt.kind
			ename := bt.name
			switch ek {
			case wkNum:
				ename = "number"
			case wkText:
				ename = "text"
			}
			return wasmTypeInfo{kind: wkGrid, name: ename, elemKind: ek}
		}
		srcElem := wc.listElemWasmType(lt)
		if lt.elemKind == wkList && strings.HasPrefix(lt.name, "list<") && strings.HasSuffix(lt.name, ">") {
			inner := lt.name[5 : len(lt.name)-1]
			srcElem = wasmTypeInfo{kind: wkList, name: inner, elemKind: wc.typeKindForName(inner)}
		}
		projEnv := make(map[string]wasmTypeInfo, len(env)+2)
		maps.Copy(projEnv, env)
		projEnv["it"] = srcElem
		projEnv["it.index"] = wasmTypeInfo{kind: wkNum}
		bt := wc.inferExprTypeWithEnv(ex.Body, projEnv, modPrefix)
		if bt.kind == wkVoid {
			bt.kind = wkNum
		}
		outName := bt.name
		if bt.kind == wkList {
			outName = "list<" + bt.name + ">"
		}
		return wasmTypeInfo{kind: wkList, name: outName, elemKind: bt.kind}
	case *SwarmLoopExpr:
		lt := wc.inferExprTypeWithEnv(ex.Iterable, env, modPrefix)
		swarmEnv := make(map[string]wasmTypeInfo, len(env)+4)
		maps.Copy(swarmEnv, env)
		if lt.kind == wkGrid {
			swarmEnv["it.x"] = wasmTypeInfo{kind: wkNum}
			swarmEnv["it.y"] = wasmTypeInfo{kind: wkNum}
			swarmEnv["it.value"] = wasmTypeInfo{kind: lt.elemKind, name: lt.name}
			swarmEnv["it.index"] = wasmTypeInfo{kind: wkNum}
		} else {
			elemT := wc.listElemWasmType(lt)
			swarmEnv["it"] = elemT
			swarmEnv["it.index"] = wasmTypeInfo{kind: wkNum}
		}
		retT := wc.inferExprTypeWithEnv(ex.Body, swarmEnv, modPrefix)
		if retT.kind == wkVoid {
			retT.kind = wkNum
		}
		if lt.kind == wkGrid {
			ename := retT.name
			switch retT.kind {
			case wkNum:
				ename = "number"
			case wkText:
				ename = "text"
			}
			return wasmTypeInfo{kind: wkGrid, name: ename, elemKind: retT.kind}
		}
		return wasmTypeInfo{kind: wkList, name: retT.name, elemKind: retT.kind}
	case *MatchExpr:
		lt := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
		isList := lt.kind == wkList || lt.kind == wkSet
		var elemRet wasmTypeInfo
		if len(ex.Arms) > 0 {
			arm := ex.Arms[0]
			armEnv := make(map[string]wasmTypeInfo, len(env)+len(arm.Pattern.Segments)+2)
			maps.Copy(armEnv, env)
			if isList {
				armEnv["it"] = wasmTypeInfo{kind: wkText}
				armEnv["it.index"] = wasmTypeInfo{kind: wkNum}
			}
			for _, seg := range arm.Pattern.Segments {
				if seg.Kind == MatchSegCapture {
					ct := wasmTypeInfo{kind: wkText}
					if seg.CastType != "" {
						ct = wasmTypeInfo{kind: wc.typeKindForName(seg.CastType), name: seg.CastType}
					}
					armEnv[seg.VarName] = ct
				}
			}
			elemRet = wc.inferExprTypeWithEnv(arm.Value, armEnv, modPrefix)
		} else if ex.HasElse && ex.ElseValue != nil {
			elemRet = wc.inferExprTypeWithEnv(ex.ElseValue, env, modPrefix)
		}
		if isList {
			return wasmTypeInfo{kind: wkList, name: elemRet.name, elemKind: elemRet.kind}
		}
		return elemRet
	case *UpdateExpr:
		return wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
	case *SortByExpr:
		st := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
		if st.kind == wkMap {
			return wasmTypeInfo{kind: wkList, name: st.name, elemKind: wkMapEntry, keyKind: st.keyKind, keyName: st.keyName}
		}
		if st.kind == wkSet {
			return wasmTypeInfo{kind: wkList, name: st.name, elemKind: st.elemKind, keyKind: st.keyKind, keyName: st.keyName}
		}
		return st
	case *CallExpr:
		if ex.Module != "" {
			if fi := wc.funcs[ex.Module+":"+ex.Callee]; fi != nil {
				return fi.retType
			}
			if ex.Module == "screen" && (ex.Callee == "open" || ex.Callee == "clear" || ex.Callee == "draw") {
				return wasmTypeInfo{kind: wkVoid}
			}
			if ex.Module == "screen" && ex.Callee == "present" {
				return wasmTypeInfo{kind: wkText}
			}
			if ex.Module == "screen" && ex.Callee == "show" {
				return wasmTypeInfo{kind: wkRec, name: "screen.frame_state"}
			}
			if ex.Module == "synth" && (ex.Callee == "play" || ex.Callee == "stop") {
				return wasmTypeInfo{kind: wkVoid}
			}
			if ex.Module == "system" {
				switch ex.Callee {
				case "run":
					return wasmTypeInfo{kind: wkRec, name: "system.process_report"}
				case "now":
					return wasmTypeInfo{kind: wkText}
				case "clock":
					return wasmTypeInfo{kind: wkNum}
				case "remove", "exit":
					return wasmTypeInfo{kind: wkVoid}
				}
			}
			if ex.Module == "random" {
				if ex.Callee == "roll" {
					return wasmTypeInfo{kind: wkNum}
				}
				if ex.Callee == "pick" && len(ex.Args) >= 1 {
					lt := wc.inferExprTypeWithEnv(ex.Args[0], env, modPrefix)
					return wasmTypeInfo{kind: lt.elemKind, name: lt.name}
				}
				if ex.Callee == "shuffle" && len(ex.Args) >= 1 {
					return wc.inferExprTypeWithEnv(ex.Args[0], env, modPrefix)
				}
			}
			return wasmTypeInfo{kind: wkNum}
		}
		switch ex.Callee {
		case "ask":
			return wasmTypeInfo{kind: wkText}
		case "load":
			if len(ex.Args) >= 2 {
				if fmtStr, ok := ex.Args[1].(*StringExpr); ok && fmtStr.Value == "bytes" {
					return wasmTypeInfo{kind: wkList, name: "number", elemKind: wkNum}
				}
			}
			return wasmTypeInfo{kind: wkText}
		case "save":
			return wasmTypeInfo{kind: wkVoid}
		case "insert", "update", "exclude", "merge":
			if len(ex.Args) >= 1 {
				if t := wc.inferExprTypeWithEnv(ex.Args[0], env, modPrefix); t.kind != wkVoid {
					return t
				}
			}
			return wasmTypeInfo{kind: wkMap, name: "text", elemKind: wkText, keyKind: wkText, keyName: "text"}
		case "keys":
			if len(ex.Args) >= 1 {
				mt := wc.inferExprTypeWithEnv(ex.Args[0], env, modPrefix)
				return wasmTypeInfo{kind: wkSet, name: mt.keyName, elemKind: mt.keyKind}
			}
			return wasmTypeInfo{kind: wkSet, name: "text", elemKind: wkText}
		case "include":
			if len(ex.Args) >= 1 {
				if t := wc.inferExprTypeWithEnv(ex.Args[0], env, modPrefix); t.kind != wkVoid {
					return t
				}
			}
			return wasmTypeInfo{kind: wkSet, name: "text", elemKind: wkText}
		case "trim", "upper", "lower", "replace", "join", "slice":
			if ex.Callee == "slice" && len(ex.Args) >= 1 {
				return wc.inferExprTypeWithEnv(ex.Args[0], env, modPrefix)
			}
			return wasmTypeInfo{kind: wkText}
		case "split":
			return wasmTypeInfo{kind: wkList, name: "text", elemKind: wkText}
		case "range":
			return wasmTypeInfo{kind: wkList, name: "number", elemKind: wkNum}
		case "append", "concat", "sort":
			if len(ex.Args) >= 1 {
				if t := wc.inferExprTypeWithEnv(ex.Args[0], env, modPrefix); t.kind != wkVoid {
					if ex.Callee == "sort" && t.kind == wkSet {
						return wasmTypeInfo{kind: wkList, name: t.name, elemKind: t.elemKind}
					}
					return t
				}
				return wasmTypeInfo{kind: wkList, elemKind: wkText}
			}
		case "size", "count", "sum", "avg", "abs", "floor", "round", "min", "max":
			return wasmTypeInfo{kind: wkNum}
		case "contains":
			return wasmTypeInfo{kind: wkCond}
		case "close":
			return wasmTypeInfo{kind: wkVoid}
		default:
			if fi := wc.funcs[ex.Callee]; fi != nil {
				return fi.retType
			}
		}
	}
	return wasmTypeInfo{kind: wkVoid}
}

func (wc *wasmCompiler) typeKindForName(name string) wasmValKind {
	switch name {
	case "number":
		return wkNum
	case "text":
		return wkText
	default:
		if strings.HasPrefix(name, "grid<") {
			return wkGrid
		}
		if strings.HasPrefix(name, "grid_cell<") {
			return wkGridCell
		}
		if strings.HasPrefix(name, "set<") {
			return wkSet
		}
		if strings.HasPrefix(name, "map<") {
			return wkMap
		}
		if wc.records[name] != nil {
			return wkRec
		}
		if wc.unions[name] != nil {
			return wc.unionWasmType(name).kind
		}
		return wkNum
	}
}

func (wc *wasmCompiler) unionWasmType(name string) wasmTypeInfo {
	ul := wc.unions[name]
	if ul == nil || len(ul.variants) == 0 {
		return wasmTypeInfo{kind: wkUnion, name: name}
	}
	allText := true
	allNum := true
	for _, vr := range ul.variants {
		if vr.kind != wkText {
			allText = false
		}
		if vr.kind != wkNum {
			allNum = false
		}
	}
	if allText {
		return wasmTypeInfo{kind: wkText}
	}
	if allNum {
		return wasmTypeInfo{kind: wkNum}
	}
	return wasmTypeInfo{kind: wkUnion, name: name}
}

func (wc *wasmCompiler) emitPresentSceneHelper() {
	// Serializes `screen.scene` (param 0: i32 ptr) into binary Display-List format,
	// preserving heapPtr via frameMarkGlobal around env.present_scene!
	sceneLay := wc.records["screen.scene"]
	if sceneLay == nil {
		wc.mod.setFuncBody(wc.rt.fnPresentScene, nil, nil)
		return
	}
	var c wasmCodeBuf
	// locals: 1=bg(i64), 2=circles(i32), 3=boxes(i32), 4=lines(i32), 5=tris(i32), 6=labels(i32), 7=shapes(i32),
	// 8=total(i32), 9=buf(i32), 10=pos(i32), 11=i(i32), 12=n(i32), 13=item(i32), 14=data(i32), 15=tag(i32), 16=payload(i32)
	locals := []byte{
		wasmI64, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32,
		wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32,
	}

	// Save frameMark = heapPtr BEFORE temporary display-list allocation
	c.globalGet(wc.rt.heapPtrGlobal)
	c.globalSet(wc.rt.frameMarkGlobal)

	loadFieldPtr := func(fieldName string, dstLocal uint32) {
		rf := sceneLay.byName[fieldName]
		c.localGet(0)
		c.memOp(opI32Load, 2, rf.offset)
		c.localSet(dstLocal)
	}
	// background: i64
	bgF := sceneLay.byName["background"]
	c.localGet(0)
	c.memOp(opI64Load, 3, bgF.offset)
	c.localSet(1)

	loadFieldPtr("circles", 2)
	loadFieldPtr("boxes", 3)
	loadFieldPtr("lines", 4)
	loadFieldPtr("triangles", 5)
	loadFieldPtr("labels", 6)
	loadFieldPtr("shapes", 7)

	// total = len(circles)+len(boxes)+len(lines)+len(triangles)+len(labels)+len(shapes)
	c.i32Const(0)
	for _, lIdx := range []uint32{2, 3, 4, 5, 6, 7} {
		c.localGet(lIdx)
		c.ifOp(wasmI32)
		c.localGet(lIdx)
		c.memOp(opI32Load, 2, 4)
		c.op(opElse)
		c.i32Const(0)
		c.op(opEnd)
		c.op(opI32Add)
	}
	c.localTee(8)

	// buf = alloc(12 + total * 64)
	c.i32Const(64)
	c.op(opI32Mul)
	c.i32Const(12)
	c.op(opI32Add)
	c.call(wc.rt.fnAlloc)
	c.localTee(9)

	// Header: bgPtr @0, bgLen @4, count @8
	c.localGet(1)
	emitUnpackPtr(&c)
	c.memOp(opI32Store, 2, 0)
	c.localGet(9)
	c.localGet(1)
	emitUnpackLen(&c)
	c.memOp(opI32Store, 2, 4)
	c.localGet(9)
	c.localGet(8)
	c.memOp(opI32Store, 2, 8)

	c.localGet(9)
	c.i32Const(12)
	c.op(opI32Add)
	c.localSet(10) // pos

	emitStoreF64Field := func(recName, fieldName string) {
		rf := wc.records[recName].byName[fieldName]
		c.localGet(10)
		c.localGet(13)
		c.memOp(opF64Load, 3, rf.offset)
		c.memOp(opF64Store, 3, 0)
		c.localGet(10)
		c.i32Const(8)
		c.op(opI32Add)
		c.localSet(10)
	}
	emitStoreStyle := func(recName string) {
		rf := wc.records[recName].byName["style"]
		solidStr := wc.mod.internString("solid")
		c.localGet(10)
		c.localGet(13)
		c.memOp(opI64Load, 3, rf.offset)
		c.i64Const(int64(solidStr))
		c.call(wc.rt.fnStrEq)
		c.memOp(opI32Store8, 0, 0)
		c.localGet(10)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(10)
	}
	emitStoreTextField := func(recName, fieldName string) {
		rf := wc.records[recName].byName[fieldName]
		// ptr
		c.localGet(10)
		c.localGet(13)
		c.memOp(opI64Load, 3, rf.offset)
		emitUnpackPtr(&c)
		c.memOp(opI32Store, 2, 0)
		// len
		c.localGet(10)
		c.localGet(13)
		c.memOp(opI64Load, 3, rf.offset)
		emitUnpackLen(&c)
		c.memOp(opI32Store, 2, 4)
		c.localGet(10)
		c.i32Const(8)
		c.op(opI32Add)
		c.localSet(10)
	}
	emitShapeSerialize := func(opcode byte, recName string) {
		c.localGet(10)
		c.i32Const(int32(opcode))
		c.memOp(opI32Store8, 0, 0)
		c.localGet(10)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(10)
		switch opcode {
		case 1: // circle
			emitStoreF64Field(recName, "x")
			emitStoreF64Field(recName, "y")
			emitStoreF64Field(recName, "size")
			emitStoreF64Field(recName, "stroke")
			emitStoreStyle(recName)
			emitStoreTextField(recName, "color")
		case 2: // box
			emitStoreF64Field(recName, "x")
			emitStoreF64Field(recName, "y")
			emitStoreF64Field(recName, "width")
			emitStoreF64Field(recName, "height")
			emitStoreF64Field(recName, "stroke")
			emitStoreStyle(recName)
			emitStoreTextField(recName, "color")
		case 3: // line
			emitStoreF64Field(recName, "x1")
			emitStoreF64Field(recName, "y1")
			emitStoreF64Field(recName, "x2")
			emitStoreF64Field(recName, "y2")
			emitStoreF64Field(recName, "width")
			emitStoreTextField(recName, "color")
		case 4: // triangle
			emitStoreF64Field(recName, "x1")
			emitStoreF64Field(recName, "y1")
			emitStoreF64Field(recName, "x2")
			emitStoreF64Field(recName, "y2")
			emitStoreF64Field(recName, "x3")
			emitStoreF64Field(recName, "y3")
			emitStoreF64Field(recName, "stroke")
			emitStoreStyle(recName)
			emitStoreTextField(recName, "color")
		case 5: // label
			emitStoreF64Field(recName, "x")
			emitStoreF64Field(recName, "y")
			emitStoreF64Field(recName, "size")
			emitStoreTextField(recName, "content")
			emitStoreTextField(recName, "color")
		}
	}

	emitListLoop := func(listLocal uint32, opcode byte, recName string) {
		c.localGet(listLocal)
		c.ifOp(wasmBlockVoid)
		c.localGet(listLocal)
		c.memOp(opI32Load, 2, 4)
		c.localSet(12)
		c.localGet(listLocal)
		c.memOp(opI32Load, 2, 0)
		c.localSet(14)
		c.i32Const(0)
		c.localSet(11)
		c.block()
		c.loop()
		c.localGet(11)
		c.localGet(12)
		c.op(opI32GeS)
		c.brIf()
		c.localGet(14)
		c.localGet(11)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI32Load, 2, 0)
		c.localSet(13)
		emitShapeSerialize(opcode, recName)
		c.localGet(11)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(11)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)
		c.op(opEnd)
	}

	emitListLoop(2, 1, "screen.circle")
	emitListLoop(3, 2, "screen.box")
	emitListLoop(4, 3, "screen.line")
	emitListLoop(5, 4, "screen.triangle")

	// shapes: list<screen.shape> (tagged union [tag: i32 @0, payload: i32 @8])
	c.localGet(7)
	c.ifOp(wasmBlockVoid)
	c.localGet(7)
	c.memOp(opI32Load, 2, 4)
	c.localSet(12)
	c.localGet(7)
	c.memOp(opI32Load, 2, 0)
	c.localSet(14)
	c.i32Const(0)
	c.localSet(11)
	c.block()
	c.loop()
	c.localGet(11)
	c.localGet(12)
	c.op(opI32GeS)
	c.brIf()
	c.localGet(14)
	c.localGet(11)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI32Load, 2, 0)
	c.localTee(16)
	c.memOp(opI32Load, 2, 0)
	c.localSet(15) // tag 1..5
	c.localGet(16)
	c.memOp(opI32Load, 2, 8)
	c.localSet(13) // payload record ptr

	for idx, recName := range []string{"screen.circle", "screen.box", "screen.line", "screen.triangle", "screen.label"} {
		c.localGet(15)
		c.i32Const(int32(idx + 1))
		c.op(opI32Eq)
		c.ifOp(wasmBlockVoid)
		emitShapeSerialize(byte(idx+1), recName)
		c.op(opEnd)
	}

	c.localGet(11)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(11)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)
	c.op(opEnd)

	// Render sc.labels AFTER sc.shapes so HUD and overlay text always appear on top.
	emitListLoop(6, 5, "screen.label")

	// Call env.present_scene(buf, pos - buf)
	c.localGet(9)
	c.localGet(10)
	c.localGet(9)
	c.op(opI32Sub)
	c.call(wc.rt.impPresentScene)

	// Restore heapPtr = frameMark immediately after JS has read the buffer!
	c.globalGet(wc.rt.frameMarkGlobal)
	c.globalSet(wc.rt.heapPtrGlobal)

	wc.mod.setFuncBody(wc.rt.fnPresentScene, locals, c.b)
}
