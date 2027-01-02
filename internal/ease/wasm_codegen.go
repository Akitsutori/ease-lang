package ease

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
)

func (wc *wasmCompiler) allocLocal(t byte) uint32 {
	idx := wc.fnParamBase + uint32(len(wc.localTypes))
	wc.localTypes = append(wc.localTypes, t)
	return idx
}

func (wc *wasmCompiler) resolveVar(name string) (wasmVarSlot, bool) {
	if wc.locals != nil {
		if s, ok := wc.locals[name]; ok {
			return s, true
		}
	}
	if s, ok := wc.globals[name]; ok {
		return s, true
	}
	return wasmVarSlot{}, false
}

func (wc *wasmCompiler) ensureVar(name string, wt wasmTypeInfo) wasmVarSlot {
	if wc.curFn != nil {
		if s, ok := wc.locals[name]; ok {
			return s
		}
		idx := wc.allocLocal(wt.wasmStorageType())
		s := wasmVarSlot{isGlobal: false, idx: idx, typ: wt}
		wc.locals[name] = s
		return s
	}
	if s, ok := wc.globals[name]; ok {
		return s
	}
	initOp := opI32Const
	if wt.wasmStorageType() == wasmF64 {
		initOp = opF64Const
	} else if wt.wasmStorageType() == wasmI64 {
		initOp = opI64Const
	}
	gIdx := wc.mod.addGlobal(wt.wasmStorageType(), initOp)
	s := wasmVarSlot{isGlobal: true, idx: gIdx, typ: wt}
	wc.globals[name] = s
	return s
}

type scopedVarSpec struct {
	name       string
	typ        wasmTypeInfo
	forceFresh bool
}

func (wc *wasmCompiler) pushScopedVars(specs []scopedVarSpec) ([]wasmVarSlot, func()) {
	scopeMap := wc.globals
	if wc.curFn != nil {
		scopeMap = wc.locals
	}
	type savedVar struct {
		name string
		prev wasmVarSlot
		had  bool
	}
	saved := make([]savedVar, len(specs))
	slots := make([]wasmVarSlot, len(specs))
	for i, sp := range specs {
		prev, had := scopeMap[sp.name]
		saved[i] = savedVar{name: sp.name, prev: prev, had: had}
		if had && (sp.forceFresh || prev.typ != sp.typ) {
			delete(scopeMap, sp.name)
		}
		slots[i] = wc.ensureVar(sp.name, sp.typ)
	}
	return slots, func() {
		for _, sv := range saved {
			if sv.had {
				scopeMap[sv.name] = sv.prev
			} else {
				delete(scopeMap, sv.name)
			}
		}
	}
}

func (wc *wasmCompiler) pushLoopItVars(elemType wasmTypeInfo) (wasmVarSlot, wasmVarSlot, func()) {
	slots, restore := wc.pushScopedVars([]scopedVarSpec{
		{name: "it", typ: elemType, forceFresh: true},
		{name: "it.index", typ: wasmTypeInfo{kind: wkNum}, forceFresh: true},
	})
	return slots[0], slots[1], restore
}

func (wc *wasmCompiler) pushLoopGridItVars(elemType wasmTypeInfo) (xSlot, ySlot, valSlot, idxSlot wasmVarSlot, restore func()) {
	numT := wasmTypeInfo{kind: wkNum}
	slots, r := wc.pushScopedVars([]scopedVarSpec{
		{name: "it.x", typ: numT},
		{name: "it.y", typ: numT},
		{name: "it.value", typ: elemType},
		{name: "it.index", typ: numT},
	})
	return slots[0], slots[1], slots[2], slots[3], r
}

func (wc *wasmCompiler) pushLoopMapItVars(keyType, valType wasmTypeInfo) (keySlot, valSlot, idxSlot wasmVarSlot, restore func()) {
	slots, r := wc.pushScopedVars([]scopedVarSpec{
		{name: "it.key", typ: keyType},
		{name: "it.value", typ: valType},
		{name: "it.index", typ: wasmTypeInfo{kind: wkNum}},
	})
	return slots[0], slots[1], slots[2], r
}

func setElemMode(k wasmValKind) int32 {
	switch k {
	case wkText:
		return 1
	case wkNum:
		return 0
	default:
		return 2
	}
}

func (wc *wasmCompiler) encodeRecordEqDesc(elemType wasmTypeInfo) int32 {
	if elemType.kind != wkRec {
		return 0
	}
	lay := wc.records[elemType.name]
	if lay == nil {
		return 0
	}
	buf := make([]byte, 4+len(lay.fields)*4)
	binary.LittleEndian.PutUint32(buf[0:4], uint32(len(lay.fields)))
	for i, rf := range lay.fields {
		var fk uint32
		switch rf.typ.wasmStorageType() {
		case wasmF64:
			fk = 0
		case wasmI64:
			fk = 1
		default:
			fk = 2
		}
		binary.LittleEndian.PutUint32(buf[4+i*4:8+i*4], fk)
	}
	return int32(wc.mod.allocStaticBytes(buf))
}

func (wc *wasmCompiler) encodeUnionEqDesc(unionName string) int32 {
	ul := wc.unions[unionName]
	if ul == nil || len(ul.variants) == 0 {
		return 0
	}
	buf := make([]byte, 4+len(ul.variants)*4)
	binary.LittleEndian.PutUint32(buf[0:4], uint32(len(ul.variants)))
	for i, vr := range ul.variants {
		var vk uint32
		switch vr.kind {
		case wkNum:
			vk = 0
		case wkText:
			vk = 1
		case wkRec:
			if rd := wc.encodeRecordEqDesc(wasmTypeInfo{kind: wkRec, name: vr.name}); rd > 0 {
				vk = uint32(rd)
			} else {
				vk = 2
			}
		default:
			vk = 2
		}
		binary.LittleEndian.PutUint32(buf[4+i*4:8+i*4], vk)
	}
	return int32(wc.mod.allocStaticBytes(buf))
}

func (wc *wasmCompiler) emitSortSetIfNeeded(c *wasmCodeBuf, lt wasmTypeInfo) {
	if lt.kind != wkSet {
		return
	}
	// Dereference elemsListPtr @0 from the 16-byte wkSet header before iterating or sorting.
	c.memOp(opI32Load, 2, 0)
	switch lt.elemKind {
	case wkText:
		c.call(wc.rt.fnListSortText)
	case wkNum:
		c.call(wc.rt.fnListSortNum)
	}
}

func (wc *wasmCompiler) emitGetVar(c *wasmCodeBuf, s wasmVarSlot) {
	if s.isGlobal {
		c.globalGet(s.idx)
	} else {
		c.localGet(s.idx)
	}
}

func (wc *wasmCompiler) emitSetVar(c *wasmCodeBuf, s wasmVarSlot) {
	if s.isGlobal {
		c.globalSet(s.idx)
	} else {
		c.localSet(s.idx)
	}
}

func (wc *wasmCompiler) compileFunctions() error {
	keys := make([]string, 0, len(wc.funcs))
	for k := range wc.funcs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fi := wc.funcs[k]
		wc.curFn = fi
		wc.fnParamBase = uint32(len(fi.paramTypes))
		wc.locals = make(map[string]wasmVarSlot)
		wc.localTypes = nil
		wc.reclaimableGrids, wc.ephemeralGrids = computeReclaimableGrids(fi.decl.Body, fi.decl.Params)
		wc.intLocals = computeIntLocals(fi.decl.Body, fi.decl.Params)
		wc.constParams = nil
		for i, p := range fi.decl.Params {
			wc.locals[p] = wasmVarSlot{isGlobal: false, idx: uint32(i), typ: fi.paramTypes[i]}
		}
		var c wasmCodeBuf
		if err := wc.emitStmts(&c, fi.decl.Body); err != nil {
			return err
		}
		wc.emitFreeEphemeralGrids(&c)
		if fi.retType.kind != wkVoid {
			switch fi.retType.wasmStorageType() {
			case wasmF64:
				c.f64Const(0)
			case wasmI64:
				c.i64Const(0)
			default:
				c.i32Const(0)
			}
		}
		wc.mod.setFuncBody(fi.fnIdx, wc.localTypes, c.b)
	}
	wc.curFn = nil
	wc.fnParamBase = 0
	wc.locals = nil
	wc.localTypes = nil
	wc.reclaimableGrids = nil
	wc.ephemeralGrids = nil
	wc.intLocals = nil
	wc.constParams = nil
	return nil
}

func (wc *wasmCompiler) compileEntryPoints() error {
	initFn := wc.mod.reserveFunc(nil, []byte{wasmI32})
	stepFn := wc.mod.reserveFunc(nil, []byte{wasmI32})
	wc.mod.addExport("ease_init", wasmKindFunc, initFn)
	wc.mod.addExport("ease_step", wasmKindFunc, stepFn)

	// Detect GUI loop pattern in top-level or called entry function (`06_window.ease` / `08_haunted_hotel.ease`).
	handled, err := wc.tryCompileScreenApp(initFn, stepFn)
	if err != nil {
		return err
	}
	if handled {
		return nil
	}

	// Non-GUI program: run all top-level statements in ease_init(), return 0 (done).
	wc.curFn = nil
	wc.fnParamBase = 0
	wc.locals = nil
	wc.localTypes = nil
	var ic wasmCodeBuf
	if err := wc.emitTopLevelConsts(&ic); err != nil {
		return err
	}
	if err := wc.emitStmts(&ic, wc.prog.Body); err != nil {
		return err
	}
	ic.i32Const(0)
	wc.mod.setFuncBody(initFn, wc.localTypes, ic.b)

	var sc wasmCodeBuf
	sc.i32Const(0)
	wc.mod.setFuncBody(stepFn, nil, sc.b)
	return nil
}

func (wc *wasmCompiler) emitStmts(c *wasmCodeBuf, stmts []Stmt) error {
	for _, st := range stmts {
		if err := wc.emitStmt(c, st); err != nil {
			return err
		}
	}
	return nil
}

func markExprIdentsAliased(e Expr, aliased map[string]bool) {
	if e == nil {
		return
	}
	walkExpr(e, nil, func(child Expr) bool {
		if id, ok := child.(*IdentExpr); ok {
			aliased[id.Name] = true
		}
		return true
	})
}

func checkGridSafeExpr(e Expr, safeIdent bool, aliased map[string]bool) {
	if e == nil {
		return
	}
	switch ex := e.(type) {
	case *BinaryExpr:
		checkGridSafeExpr(ex.Left, true, aliased)
		checkGridSafeExpr(ex.Right, true, aliased)
	case *UnaryExpr:
		checkGridSafeExpr(ex.Right, true, aliased)
	case *ProjectExpr:
		checkGridSafeExpr(ex.Source, true, aliased)
		markExprIdentsAliased(ex.Body, aliased)
	case *UpdateExpr:
		checkGridSafeExpr(ex.Target, true, aliased)
		markExprIdentsAliased(ex.Index, aliased)
		markExprIdentsAliased(ex.Index2, aliased)
		markExprIdentsAliased(ex.Val, aliased)
		markExprIdentsAliased(ex.Where, aliased)
		for _, u := range ex.Updates {
			markExprIdentsAliased(u.Value, aliased)
		}
	case *LookupExpr:
		checkGridSafeExpr(ex.Target, true, aliased)
		markExprIdentsAliased(ex.Index, aliased)
		markExprIdentsAliased(ex.Index2, aliased)
		markExprIdentsAliased(ex.Fallback, aliased)
	case *FieldExpr:
		checkGridSafeExpr(ex.Target, true, aliased)
	case *CallExpr:
		isSafeRead := ex.Module == "" && (ex.Callee == "sum" || ex.Callee == "avg" || ex.Callee == "size" || ex.Callee == "count" || ex.Callee == "contains")
		isScreenBlit := ex.Module == "screen" && ex.Callee == "blit"
		for i, a := range ex.Args {
			if (isSafeRead && i == 0) || (isScreenBlit && i == 1) {
				checkGridSafeExpr(a, true, aliased)
			} else {
				markExprIdentsAliased(a, aliased)
			}
		}
	case *IdentExpr:
		if !safeIdent {
			aliased[ex.Name] = true
		}
	default:
		markExprIdentsAliased(e, aliased)
	}
}

func computeReclaimableGrids(body []Stmt, params []string) (map[string]bool, map[string]bool) {
	aliased := make(map[string]bool, len(params))
	for _, p := range params {
		aliased[p] = true
	}
	reassigned := make(map[string]bool)
	assigned := make(map[string]bool)

	var walkStmts func(stmts []Stmt)
	walkStmts = func(stmts []Stmt) {
		for _, st := range stmts {
			switch s := st.(type) {
			case *AssignStmt:
				assigned[s.Name] = true
				switch s.Value.(type) {
				case *GridExpr, *BinaryExpr, *ProjectExpr, *UpdateExpr, *SwarmLoopExpr, *CallExpr:
					reassigned[s.Name] = true
				}
				checkGridSafeExpr(s.Value, false, aliased)
			case *SayStmt:
				checkGridSafeExpr(s.Value, false, aliased)
			case *ExprStmt:
				checkGridSafeExpr(s.Expression, false, aliased)
			case *ReturnStmt:
				markExprIdentsAliased(s.Value, aliased)
			case *LoopStmt:
				checkGridSafeExpr(s.Iterable, true, aliased)
				walkStmts(s.Body)
			case *CheckGuardStmt:
				markExprIdentsAliased(s.Cond, aliased)
				if s.Action != nil {
					walkStmts([]Stmt{s.Action})
				}
				walkStmts(s.Body)
				walkStmts(s.ElseBody)
			default:
				walkStmt(st, nil, func(e Expr) bool {
					if id, ok := e.(*IdentExpr); ok {
						aliased[id.Name] = true
					}
					return true
				})
			}
		}
	}
	walkStmts(body)

	reclaim := make(map[string]bool)
	for name := range reassigned {
		if !aliased[name] {
			reclaim[name] = true
		}
	}
	ephemeral := make(map[string]bool)
	for name := range assigned {
		if !aliased[name] {
			ephemeral[name] = true
		}
	}
	return reclaim, ephemeral
}

func (wc *wasmCompiler) emitFreeEphemeralGrids(c *wasmCodeBuf) {
	if len(wc.ephemeralGrids) == 0 {
		return
	}
	names := make([]string, 0, len(wc.ephemeralGrids))
	for name := range wc.ephemeralGrids {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		slot, ok := wc.locals[name]
		if !ok || slot.isGlobal || slot.typ.kind != wkGrid {
			continue
		}
		c.localGet(slot.idx)
		c.i32Const(0)
		c.op(opI32Ne)
		c.ifOp(wasmBlockVoid)
		c.localGet(slot.idx)
		c.call(wc.rt.fnGridFree)
		c.op(opEnd)
	}
}

func computeIntLocals(body []Stmt, params []string) map[string]bool {
	paramSet := make(map[string]bool, len(params))
	for _, p := range params {
		paramSet[p] = true
	}
	var assigns []*AssignStmt
	candidates := make(map[string]bool)
	walkStmts(body, func(st Stmt) bool {
		if as, ok := st.(*AssignStmt); ok {
			assigns = append(assigns, as)
			if !paramSet[as.Name] && !strings.HasPrefix(as.Name, "it.") && as.Name != "it" {
				candidates[as.Name] = true
			}
		}
		return true
	}, nil)
	var isIntExpr func(e Expr) bool
	isIntExpr = func(e Expr) bool {
		switch ex := e.(type) {
		case *NumberExpr:
			return ex.Value == float64(int64(ex.Value)) && ex.Value >= -1e15 && ex.Value <= 1e15
		case *IdentExpr:
			return candidates[ex.Name]
		case *UnaryExpr:
			return ex.Op == "-" && isIntExpr(ex.Right)
		case *BinaryExpr:
			return (ex.Op == "+" || ex.Op == "-") && isIntExpr(ex.Left) && isIntExpr(ex.Right)
		}
		return false
	}
	for changed := true; changed; {
		changed = false
		for _, as := range assigns {
			if candidates[as.Name] && !isIntExpr(as.Value) {
				delete(candidates, as.Name)
				changed = true
			}
		}
	}
	return candidates
}

func (wc *wasmCompiler) curModPrefix() string {
	if wc.curFn != nil {
		return wc.curFn.modAlias
	}
	return ""
}

func (wc *wasmCompiler) emitAssignVar(c *wasmCodeBuf, name string, valExpr Expr, label string) error {
	if _, isTake := valExpr.(*TakeExpr); isTake {
		return nil
	}
	if len(wc.constParams) > 0 {
		delete(wc.constParams, name)
	}
	wt := wc.inferExprTypeWithEnv(valExpr, wc.curEnvTypes(), wc.curModPrefix())
	if wt.kind == wkVoid {
		wt = wasmTypeInfo{kind: wkNum}
	}
	slot := wc.ensureVar(name, wt)
	reclaimOld := wt.kind == wkGrid && (!slot.isGlobal || wc.allowGlobalGridReclaim) && wc.reclaimableGrids[name]
	if reclaimOld {
		if ue, ok := valExpr.(*UpdateExpr); ok && ue.Index2 != nil {
			if id, ok := ue.Target.(*IdentExpr); ok && id.Name == name {
				if err := wc.emitGridUpdateWith(c, ue, wt, wc.rt.fnGridSetInPlace); err != nil {
					return err
				}
				wc.emitSetVar(c, slot)
				return nil
			}
		}
	}
	var oldGridLocal uint32
	if reclaimOld {
		oldGridLocal = wc.allocLocal(wasmI32)
		wc.emitGetVar(c, slot)
		c.localSet(oldGridLocal)
	}
	before := len(c.b)
	if err := wc.emitExpr(c, valExpr, wt); err != nil {
		return err
	}
	if len(c.b) == before {
		return fmt.Errorf("wasm: %s %q emitted 0 bytes for %T", label, name, valExpr)
	}
	wc.emitSetVar(c, slot)
	if reclaimOld {
		c.localGet(oldGridLocal)
		c.i32Const(0)
		c.op(opI32Ne)
		c.localGet(oldGridLocal)
		wc.emitGetVar(c, slot)
		c.op(opI32Ne)
		c.op(opI32And)
		c.ifOp(wasmBlockVoid)
		c.localGet(oldGridLocal)
		c.call(wc.rt.fnGridFree)
		c.op(opEnd)
	}
	return nil
}

func (wc *wasmCompiler) emitTopLevelConsts(c *wasmCodeBuf) error {
	for _, cs := range wc.sortedConsts {
		if wc.emittedConsts[cs.Name] {
			continue
		}
		wc.emittedConsts[cs.Name] = true
		if err := wc.emitAssignVar(c, cs.Name, cs.Value, "ConstDeclStmt"); err != nil {
			return err
		}
	}
	return nil
}

func (wc *wasmCompiler) emitReturnStmt(c *wasmCodeBuf, s *ReturnStmt) error {
	if wc.inlinedRetActive {
		if err := wc.emitExpr(c, s.Value, wc.inlinedRetType); err != nil {
			return err
		}
		c.localSet(wc.inlinedRetLocal)
		c.br(uint32(wc.breakDepth))
		return nil
	}
	if wc.curFn == nil {
		return nil
	}
	if wc.curFn.retType.kind == wkUnion {
		if err := wc.emitValueForField(c, s.Value, wc.curFn.retType); err != nil {
			return err
		}
	} else {
		if err := wc.emitExpr(c, s.Value, wc.curFn.retType); err != nil {
			return err
		}
	}
	wc.emitValidateReturnValue(c)
	if len(wc.ephemeralGrids) > 0 {
		retTmp := wc.allocLocal(wc.curFn.retType.wasmStorageType())
		c.localSet(retTmp)
		wc.emitFreeEphemeralGrids(c)
		c.localGet(retTmp)
	}
	c.op(opReturn)
	return nil
}

func (wc *wasmCompiler) emitStmt(c *wasmCodeBuf, st Stmt) error {
	switch s := st.(type) {
	case *ConstDeclStmt:
		if wc.emittedConsts[s.Name] {
			return nil
		}
		wc.emittedConsts[s.Name] = true
		return wc.emitAssignVar(c, s.Name, s.Value, "AssignStmt")

	case *AssignStmt:
		return wc.emitAssignVar(c, s.Name, s.Value, "AssignStmt")

	case *SayStmt:
		vt := wc.inferExprTypeWithEnv(s.Value, wc.curEnvTypes(), "")
		if err := wc.emitUnpackText(c, func() error {
			if vt.kind == wkNum {
				if err := wc.emitExpr(c, s.Value, vt); err != nil {
					return err
				}
				c.call(wc.rt.fnF64ToText)
				return nil
			}
			return wc.emitExpr(c, s.Value, wasmTypeInfo{kind: wkText})
		}); err != nil {
			return err
		}
		c.call(wc.rt.impLog)
		return nil

	case *ExprStmt:
		vt := wc.inferExprTypeWithEnv(s.Expression, wc.curEnvTypes(), "")
		if err := wc.emitExpr(c, s.Expression, vt); err != nil {
			return err
		}
		if vt.kind != wkVoid {
			c.op(opDrop)
		}
		return nil

	case *ReturnStmt:
		return wc.emitReturnStmt(c, s)

	case *LoopStopStmt:
		if wc.loopDepth > 0 {
			c.br(uint32(wc.breakDepth + 1))
		}
		return nil

	case *VoidReturnStmt:
		c.op(opReturn)
		return nil

	case *CheckGuardStmt:
		emitBranchBody := func(cond Expr, emit func() error) error {
			if varName, recName, ok := wc.extractUnionRecordNarrow(cond); ok {
				origSlot, hasSlot := wc.resolveVar(varName)
				if hasSlot {
					narrowPtr := wc.allocLocal(wasmI32)
					wc.emitGetVar(c, origSlot)
					c.memOp(opI32Load, 2, 8)
					c.localSet(narrowPtr)
					scopeMap := wc.globals
					if wc.locals != nil {
						scopeMap = wc.locals
					}
					prev, hadPrev := scopeMap[varName]
					scopeMap[varName] = wasmVarSlot{isGlobal: false, idx: narrowPtr, typ: wasmTypeInfo{kind: wkRec, name: recName}}
					err := emit()
					if hadPrev {
						scopeMap[varName] = prev
					} else {
						delete(scopeMap, varName)
					}
					return err
				}
			}
			return emit()
		}
		if err := wc.emitExpr(c, s.Cond, wasmTypeInfo{kind: wkCond}); err != nil {
			return err
		}
		c.ifOp(wasmBlockVoid)
		wc.breakDepth++
		if s.Action != nil {
			if err := emitBranchBody(s.Cond, func() error { return wc.emitStmt(c, s.Action) }); err != nil {
				return err
			}
		} else {
			if err := emitBranchBody(s.Cond, func() error { return wc.emitStmts(c, s.Body) }); err != nil {
				return err
			}
			if len(s.ElseBody) > 0 {
				c.op(opElse)
				if err := wc.emitStmts(c, s.ElseBody); err != nil {
					return err
				}
			}
		}
		wc.breakDepth--
		c.op(opEnd)
		return nil

	case *LoopStmt:
		return wc.emitLoopStmt(c, s)

	case *SpawnStmt:
		if s.Call != nil && s.Call.Module == "synth" && s.Call.Callee == "play" {
			return wc.emitCallExpr(c, s.Call)
		}
		return nil

	case *StepBlock:
		return wc.emitStepBlock(c, s)
	}
	return nil
}

func (wc *wasmCompiler) sourceLineText(line int) string {
	if line <= 0 || wc.source == "" {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(wc.source, "\r\n", "\n"), "\n")
	if line > len(lines) {
		return ""
	}
	return lines[line-1]
}

func (wc *wasmCompiler) emitStepBlock(c *wasmCodeBuf, s *StepBlock) error {
	emitStrPtrLen := func(str string) {
		packed := wc.mod.internString(str)
		c.i32Const(int32(packed >> 32))
		c.i32Const(int32(packed & 0xFFFFFFFF))
	}

	if wc.allowHostCLI {
		wc.stepIndex++
		idx := wc.stepIndex
		total := max(wc.stepTotal, idx)
		c.i32Const(int32(idx))
		c.i32Const(int32(total))
		emitStrPtrLen(s.Title)
		c.i32Const(int32(s.Line))
		c.call(wc.rt.impStepBegin)
	}

	stepLineText := wc.sourceLineText(s.Line)
	for _, st := range s.Body {
		var cond Expr
		var failLine int
		var detail string
		switch cs := st.(type) {
		case *CheckIsStmt:
			cond = &BinaryExpr{Line: cs.Line, Col: cs.Col, Left: cs.Actual, Op: "is", Right: cs.Expected}
			failLine = cs.Line
			detail = strings.TrimSpace(wc.sourceLineText(cs.Line))
		case *CheckIsNotStmt:
			cond = &BinaryExpr{Line: cs.Line, Col: cs.Col, Left: cs.Actual, Op: "is-not", Right: cs.Unexpected}
			failLine = cs.Line
			detail = strings.TrimSpace(wc.sourceLineText(cs.Line))
		case *CheckCondStmt:
			cond = cs.Condition
			failLine = cs.Line
			detail = strings.TrimSpace(wc.sourceLineText(cs.Line))
		}
		if cond != nil {
			if err := wc.emitExpr(c, cond, wasmTypeInfo{kind: wkCond}); err != nil {
				return err
			}
			c.op(opI32Eqz)
			c.ifOp(wasmBlockVoid)
			if wc.allowHostCLI {
				c.i32Const(int32(failLine))
				emitStrPtrLen(detail)
				emitStrPtrLen(stepLineText)
				emitStrPtrLen(wc.sourceLineText(failLine))
				c.call(wc.rt.impStepFail)
			}
			c.op(opUnreachable)
			c.op(opEnd)
			continue
		}
		if err := wc.emitStmt(c, st); err != nil {
			return err
		}
	}

	if wc.allowHostCLI {
		c.call(wc.rt.impStepEnd)
	}
	return nil
}

func (wc *wasmCompiler) emitForEachSeq(c *wasmCodeBuf, listLocal uint32, body func(iLocal, nLocal, dataLocal uint32) error) error {
	nLocal := wc.allocLocal(wasmI32)
	dataLocal := wc.allocLocal(wasmI32)
	iLocal := wc.allocLocal(wasmI32)
	c.localGet(listLocal)
	c.memOp(opI32Load, 2, 4)
	c.localSet(nLocal)
	c.localGet(listLocal)
	c.memOp(opI32Load, 2, 0)
	c.localSet(dataLocal)
	c.i32Const(0)
	c.localSet(iLocal)

	c.block()
	c.loop()
	c.localGet(iLocal)
	c.localGet(nLocal)
	c.op(opI32GeS)
	c.brIf()

	if err := body(iLocal, nLocal, dataLocal); err != nil {
		return err
	}

	c.localGet(iLocal)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(iLocal)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)
	return nil
}

func (wc *wasmCompiler) emitForEachGrid(c *wasmCodeBuf, gridLocal uint32, body func(iLocal, totalLocal, dataLocal, xLocal, yLocal, wLocal, hLocal uint32) error) error {
	wL := wc.allocLocal(wasmI32)
	hL := wc.allocLocal(wasmI32)
	dataL := wc.allocLocal(wasmI32)
	totalL := wc.allocLocal(wasmI32)
	iL := wc.allocLocal(wasmI32)
	xL := wc.allocLocal(wasmI32)
	yL := wc.allocLocal(wasmI32)
	c.localGet(gridLocal)
	c.memOp(opI32Load, 2, 4)
	c.localSet(wL)
	c.localGet(gridLocal)
	c.memOp(opI32Load, 2, 8)
	c.localSet(hL)
	c.localGet(gridLocal)
	c.memOp(opI32Load, 2, 0)
	c.localSet(dataL)
	c.localGet(wL)
	c.localGet(hL)
	c.op(opI32Mul)
	c.localSet(totalL)
	c.i32Const(0)
	c.localSet(iL)
	c.i32Const(1)
	c.localSet(xL)
	c.i32Const(1)
	c.localSet(yL)

	c.block()
	c.loop()
	c.localGet(iL)
	c.localGet(totalL)
	c.op(opI32GeS)
	c.brIf()

	if err := body(iL, totalL, dataL, xL, yL, wL, hL); err != nil {
		return err
	}

	c.localGet(xL)
	c.i32Const(1)
	c.op(opI32Add)
	c.localTee(xL)
	c.localGet(wL)
	c.op(opI32GtS)
	c.ifOp(wasmBlockVoid)
	c.i32Const(1)
	c.localSet(xL)
	c.localGet(yL)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(yL)
	c.op(opEnd)

	c.localGet(iL)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(iL)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)
	return nil
}

func stmtsUseIdent(stmts []Stmt, name string) bool {
	used := false
	walkStmts(stmts, nil, func(e Expr) bool {
		if id, ok := e.(*IdentExpr); ok && id.Name == name {
			used = true
			return false
		}
		if fe, ok := e.(*FieldExpr); ok && name == "it.index" && fe.Field == "index" {
			if id, ok := fe.Target.(*IdentExpr); ok && id.Name == "it" {
				used = true
				return false
			}
		}
		return true
	})
	return used
}

func exprUsesIdent(expr Expr, name string) bool {
	if expr == nil {
		return false
	}
	used := false
	walkExpr(expr, nil, func(e Expr) bool {
		if id, ok := e.(*IdentExpr); ok && id.Name == name {
			used = true
			return false
		}
		if fe, ok := e.(*FieldExpr); ok && name == "it.index" && fe.Field == "index" {
			if id, ok := fe.Target.(*IdentExpr); ok && id.Name == "it" {
				used = true
				return false
			}
		}
		return true
	})
	return used
}

func (wc *wasmCompiler) emitLoopStmt(c *wasmCodeBuf, s *LoopStmt) error {
	if s.Iterable == nil && stmtsHaveBlockingTake(s.Body) {
		return nil
	}
	if s.Iterable == nil {
		useIdx := stmtsUseIdent(s.Body, "it.index")
		var idxSlot wasmVarSlot
		var cnt uint32
		if useIdx {
			idxSlot = wc.ensureVar("it.index", wasmTypeInfo{kind: wkNum})
			cnt = wc.allocLocal(wasmF64)
			c.f64Const(1)
			c.localSet(cnt)
		}
		c.block()
		c.loop()
		if useIdx {
			c.localGet(cnt)
			wc.emitSetVar(c, idxSlot)
		}
		wc.loopDepth++
		prevBD := wc.breakDepth
		wc.breakDepth = 0
		if err := wc.emitStmts(c, s.Body); err != nil {
			return err
		}
		wc.breakDepth = prevBD
		wc.loopDepth--
		if useIdx {
			c.localGet(cnt)
			c.f64Const(1)
			c.op(opF64Add)
			c.localSet(cnt)
		}
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)
		return nil
	}

	lt := wc.inferExprTypeWithEnv(s.Iterable, wc.curEnvTypes(), "")
	if lt.kind == wkMap {
		mapL := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, s.Iterable, lt); err != nil {
			return err
		}
		c.localTee(mapL)
		c.memOp(opI32Load, 2, 0)
		keysListL := wc.allocLocal(wasmI32)
		c.localTee(keysListL)
		c.memOp(opI32Load, 2, 4)
		lenL := wc.allocLocal(wasmI32)
		c.localSet(lenL)
		keysDataL := wc.allocLocal(wasmI32)
		c.localGet(keysListL)
		c.memOp(opI32Load, 2, 0)
		c.localSet(keysDataL)
		valsDataL := wc.allocLocal(wasmI32)
		c.localGet(mapL)
		c.memOp(opI32Load, 2, 4)
		c.memOp(opI32Load, 2, 0)
		c.localSet(valsDataL)

		kType := wasmTypeInfo{kind: lt.keyKind, name: lt.keyName}
		if kType.kind == wkVoid {
			kType = wasmTypeInfo{kind: wkText}
		}
		vType := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
		if vType.kind == wkVoid {
			vType = wasmTypeInfo{kind: wkText}
		}
		keySlot, valSlot, loopIdxSlot, restoreIt := wc.pushLoopMapItVars(kType, vType)
		defer restoreIt()

		iL := wc.allocLocal(wasmI32)
		c.i32Const(0)
		c.localSet(iL)
		c.block()
		c.loop()
		c.localGet(iL)
		c.localGet(lenL)
		c.op(opI32GeS)
		c.brIf()

		c.localGet(iL)
		c.i32Const(1)
		c.op(opI32Add)
		c.op(opF64ConvertI32S)
		wc.emitSetVar(c, loopIdxSlot)

		emitSlotLoad(c, keysDataL, iL, kType)
		wc.emitSetVar(c, keySlot)
		emitSlotLoad(c, valsDataL, iL, vType)
		wc.emitSetVar(c, valSlot)

		wc.loopDepth++
		prevBD := wc.breakDepth
		wc.breakDepth = 0
		if err := wc.emitStmts(c, s.Body); err != nil {
			return err
		}
		wc.breakDepth = prevBD
		wc.loopDepth--

		c.localGet(iL)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(iL)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)
		return nil
	}
	if lt.kind == wkGrid {
		gridL := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, s.Iterable, lt); err != nil {
			return err
		}
		c.localSet(gridL)

		elemType := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
		if elemType.kind == wkVoid {
			elemType.kind = wkNum
		}
		xSlot, ySlot, valSlot, loopIdxSlot, restoreIt := wc.pushLoopGridItVars(elemType)
		defer restoreIt()

		return wc.emitForEachGrid(c, gridL, func(iL, _, dataL, xL, yL, _, _ uint32) error {
			c.localGet(iL)
			c.i32Const(1)
			c.op(opI32Add)
			c.op(opF64ConvertI32S)
			wc.emitSetVar(c, loopIdxSlot)

			c.localGet(xL)
			c.op(opF64ConvertI32S)
			wc.emitSetVar(c, xSlot)

			c.localGet(yL)
			c.op(opF64ConvertI32S)
			wc.emitSetVar(c, ySlot)

			emitSlotLoad(c, dataL, iL, elemType)
			wc.emitSetVar(c, valSlot)

			wc.loopDepth++
			prevBD := wc.breakDepth
			wc.breakDepth = 0
			if err := wc.emitStmts(c, s.Body); err != nil {
				return err
			}
			wc.breakDepth = prevBD
			wc.loopDepth--
			return nil
		})
	}

	listLocal := wc.allocLocal(wasmI32)
	if err := wc.emitExpr(c, s.Iterable, lt); err != nil {
		return err
	}
	wc.emitSortSetIfNeeded(c, lt)
	c.localSet(listLocal)

	elemType := wc.listElemWasmType(lt)
	itSlot, loopIdxSlot, restoreIt := wc.pushLoopItVars(elemType)
	defer restoreIt()

	return wc.emitForEachSeq(c, listLocal, func(iLocal, _, dataLocal uint32) error {
		c.localGet(iLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.op(opF64ConvertI32S)
		wc.emitSetVar(c, loopIdxSlot)

		emitSlotLoad(c, dataLocal, iLocal, elemType)
		wc.emitSetVar(c, itSlot)

		wc.loopDepth++
		prevBD := wc.breakDepth
		wc.breakDepth = 0
		if err := wc.emitStmts(c, s.Body); err != nil {
			return err
		}
		wc.breakDepth = prevBD
		wc.loopDepth--
		return nil
	})
}

func (wc *wasmCompiler) curEnvTypes() map[string]wasmTypeInfo {
	out := make(map[string]wasmTypeInfo)
	for k, s := range wc.globals {
		out[k] = s.typ
	}
	for k, s := range wc.locals {
		out[k] = s.typ
	}
	return out
}

func (wc *wasmCompiler) emitSwarmLoopExpr(c *wasmCodeBuf, ex *SwarmLoopExpr) error {
	lt := wc.inferExprTypeWithEnv(ex.Iterable, wc.curEnvTypes(), "")
	swarmEnv := wc.curEnvTypes()
	if lt.kind == wkGrid {
		swarmEnv["it.x"] = wasmTypeInfo{kind: wkNum}
		swarmEnv["it.y"] = wasmTypeInfo{kind: wkNum}
		swarmEnv["it.value"] = wasmTypeInfo{kind: lt.elemKind, name: lt.name}
		swarmEnv["it.index"] = wasmTypeInfo{kind: wkNum}
	} else {
		elemT := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
		if elemT.kind == wkVoid {
			elemT.kind = wkNum
		}
		swarmEnv["it"] = elemT
		swarmEnv["it.index"] = wasmTypeInfo{kind: wkNum}
	}
	retT := wc.inferExprTypeWithEnv(ex.Body, swarmEnv, "")
	if retT.kind == wkVoid {
		retT.kind = wkNum
	}

	if lt.kind == wkGrid {
		srcGrid := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Iterable, lt); err != nil {
			return err
		}
		c.localSet(srcGrid)
		outGrid := wc.allocLocal(wasmI32)
		outData := wc.allocLocal(wasmI32)
		srcElem := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
		if srcElem.kind == wkVoid {
			srcElem.kind = wkNum
		}
		if wc.allowHostCLI && !wc.inParallelKernel && retT.kind == wkNum {
			usesVal := false
			walkExpr(ex.Body, nil, func(child Expr) bool {
				if id, ok := child.(*IdentExpr); ok && (id.Name == "it" || id.Name == "it.value") {
					usesVal = true
					return false
				}
				return true
			})
			usesIdx := exprUsesIdent(ex.Body, "it.index")
			handled, err := wc.tryEmitParallelGridProject(c, ex.Body, srcGrid, outGrid, outData, srcElem, retT, usesVal, usesIdx)
			if err != nil {
				return err
			}
			if handled {
				return nil
			}
		}
		c.localGet(srcGrid)
		c.memOp(opI32Load, 2, 4)
		c.localGet(srcGrid)
		c.memOp(opI32Load, 2, 8)
		c.call(wc.rt.fnGridAlloc)
		c.localTee(outGrid)
		c.memOp(opI32Load, 2, 0)
		c.localSet(outData)
		xSlot, ySlot, valSlot, idxSlot, restoreIt := wc.pushLoopGridItVars(srcElem)
		defer restoreIt()

		wc.loopDepth++
		prevBD := wc.breakDepth
		wc.breakDepth = 0
		defer func() {
			wc.breakDepth = prevBD
			wc.loopDepth--
		}()

		if err := wc.emitForEachGrid(c, srcGrid, func(iL, _, srcData, xL, yL, _, _ uint32) error {
			c.localGet(iL)
			c.i32Const(1)
			c.op(opI32Add)
			c.op(opF64ConvertI32S)
			wc.emitSetVar(c, idxSlot)
			c.localGet(xL)
			c.op(opF64ConvertI32S)
			wc.emitSetVar(c, xSlot)
			c.localGet(yL)
			c.op(opF64ConvertI32S)
			wc.emitSetVar(c, ySlot)

			emitSlotLoad(c, srcData, iL, srcElem)
			wc.emitSetVar(c, valSlot)

			emitSlotAddr(c, outData, iL)
			if err := wc.emitExprAsI64(c, ex.Body, retT); err != nil {
				return err
			}
			c.memOp(opI64Store, 3, 0)
			return nil
		}); err != nil {
			return err
		}

		c.localGet(outGrid)
		return nil
	}

	// Sequence / Set swarm loop
	srcList := wc.allocLocal(wasmI32)
	if err := wc.emitExpr(c, ex.Iterable, lt); err != nil {
		return err
	}
	wc.emitSortSetIfNeeded(c, lt)
	c.localTee(srcList)
	c.memOp(opI32Load, 2, 4)
	c.call(wc.rt.fnListNew)
	outList := wc.allocLocal(wasmI32)
	c.localSet(outList)

	elemType := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
	if elemType.kind == wkVoid {
		elemType.kind = wkNum
	}
	itSlot, idxSlot, restoreIt := wc.pushLoopItVars(elemType)
	defer restoreIt()

	wc.loopDepth++
	prevBD := wc.breakDepth
	wc.breakDepth = 0
	defer func() {
		wc.breakDepth = prevBD
		wc.loopDepth--
	}()

	if err := wc.emitForEachSeq(c, srcList, func(iL, _, srcData uint32) error {
		c.localGet(iL)
		c.i32Const(1)
		c.op(opI32Add)
		c.op(opF64ConvertI32S)
		wc.emitSetVar(c, idxSlot)

		emitSlotLoad(c, srcData, iL, elemType)
		wc.emitSetVar(c, itSlot)

		c.localGet(outList)
		if err := wc.emitExprAsI64(c, ex.Body, retT); err != nil {
			return err
		}
		c.call(wc.rt.fnListPush)
		c.localSet(outList)
		return nil
	}); err != nil {
		return err
	}

	c.localGet(outList)
	return nil
}
