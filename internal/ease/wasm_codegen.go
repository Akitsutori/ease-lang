package ease

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"
)

func (wc *wasmCompiler) allocLocal(t byte) uint32 {
	base := uint32(0)
	if wc.curFn != nil {
		base = uint32(len(wc.curFn.paramTypes))
	}
	idx := base + uint32(len(wc.localTypes))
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
	gIdx := wc.mod.addGlobal(wt.wasmStorageType(), true, initOp, 0)
	s := wasmVarSlot{isGlobal: true, idx: gIdx, typ: wt}
	wc.globals[name] = s
	return s
}

func (wc *wasmCompiler) pushLoopItVars(elemType wasmTypeInfo) (wasmVarSlot, wasmVarSlot, func()) {
	scopeMap := wc.globals
	if wc.curFn != nil {
		scopeMap = wc.locals
	}
	prevIt, hadIt := scopeMap["it"]
	prevIdx, hadIdx := scopeMap["it.index"]
	if hadIt {
		delete(scopeMap, "it")
	}
	if hadIdx {
		delete(scopeMap, "it.index")
	}
	itSlot := wc.ensureVar("it", elemType)
	idxSlot := wc.ensureVar("it.index", wasmTypeInfo{kind: wkNum})
	return itSlot, idxSlot, func() {
		if hadIt {
			scopeMap["it"] = prevIt
		} else {
			delete(scopeMap, "it")
		}
		if hadIdx {
			scopeMap["it.index"] = prevIdx
		} else {
			delete(scopeMap, "it.index")
		}
	}
}

func (wc *wasmCompiler) pushLoopGridItVars(elemType wasmTypeInfo) (xSlot, ySlot, valSlot, idxSlot wasmVarSlot, restore func()) {
	scopeMap := wc.globals
	if wc.curFn != nil {
		scopeMap = wc.locals
	}
	saveKey := func(k string) (wasmVarSlot, bool) {
		v, ok := scopeMap[k]
		return v, ok
	}
	prevX, hadX := saveKey("it.x")
	prevY, hadY := saveKey("it.y")
	prevV, hadV := saveKey("it.value")
	prevI, hadI := saveKey("it.index")
	if hadV && prevV.typ != elemType {
		delete(scopeMap, "it.value")
	}
	xSlot = wc.ensureVar("it.x", wasmTypeInfo{kind: wkNum})
	ySlot = wc.ensureVar("it.y", wasmTypeInfo{kind: wkNum})
	valSlot = wc.ensureVar("it.value", elemType)
	idxSlot = wc.ensureVar("it.index", wasmTypeInfo{kind: wkNum})
	restoreKey := func(k string, prev wasmVarSlot, had bool) {
		if had {
			scopeMap[k] = prev
		} else {
			delete(scopeMap, k)
		}
	}
	return xSlot, ySlot, valSlot, idxSlot, func() {
		restoreKey("it.x", prevX, hadX)
		restoreKey("it.y", prevY, hadY)
		restoreKey("it.value", prevV, hadV)
		restoreKey("it.index", prevI, hadI)
	}
}

func (wc *wasmCompiler) pushLoopMapItVars(keyType, valType wasmTypeInfo) (keySlot, valSlot, idxSlot wasmVarSlot, restore func()) {
	scopeMap := wc.globals
	if wc.curFn != nil {
		scopeMap = wc.locals
	}
	saveKey := func(k string) (wasmVarSlot, bool) {
		v, ok := scopeMap[k]
		return v, ok
	}
	prevK, hadK := saveKey("it.key")
	prevV, hadV := saveKey("it.value")
	prevI, hadI := saveKey("it.index")
	if hadK && prevK.typ != keyType {
		delete(scopeMap, "it.key")
	}
	if hadV && prevV.typ != valType {
		delete(scopeMap, "it.value")
	}
	keySlot = wc.ensureVar("it.key", keyType)
	valSlot = wc.ensureVar("it.value", valType)
	idxSlot = wc.ensureVar("it.index", wasmTypeInfo{kind: wkNum})
	restoreKey := func(k string, prev wasmVarSlot, had bool) {
		if had {
			scopeMap[k] = prev
		} else {
			delete(scopeMap, k)
		}
	}
	return keySlot, valSlot, idxSlot, func() {
		restoreKey("it.key", prevK, hadK)
		restoreKey("it.value", prevV, hadV)
		restoreKey("it.index", prevI, hadI)
	}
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

func (wc *wasmCompiler) emitSortSetIfNeeded(c *wasmCodeBuf, lt wasmTypeInfo) {
	if lt.kind != wkSet {
		return
	}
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
		wc.locals = make(map[string]wasmVarSlot)
		wc.localTypes = nil
		for i, p := range fi.decl.Params {
			wc.locals[p] = wasmVarSlot{isGlobal: false, idx: uint32(i), typ: fi.paramTypes[i]}
		}
		var c wasmCodeBuf
		if err := wc.emitStmts(&c, fi.decl.Body); err != nil {
			return err
		}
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
	wc.locals = nil
	wc.localTypes = nil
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

func (wc *wasmCompiler) tryCompileScreenApp(initFn, stepFn uint32) (bool, error) {
	// Case A: `08_haunted_hotel.ease`-style: `screen:open` + `spawn renderFn` + `take events`
	// Case B: `06_window.ease`-style: `loop ... screen:present ... end`
	var hasScreen bool
	walkAllExprs(wc.prog, func(e Expr) {
		if ce, ok := e.(*CallExpr); ok && ce.Module == "screen" && (ce.Callee == "present" || ce.Callee == "open" || ce.Callee == "clear" || ce.Callee == "draw" || ce.Callee == "show") {
			hasScreen = true
		}
	})
	if !hasScreen {
		return false, nil
	}

	// Check if there is a `spawn renderFn` + `take events` inside `prog.Body` or a top-level called function.
	var renderFn *FuncDecl
	var takeStmt *TakeStmt
	var preTakeStmts []Stmt
	var openCall *CallExpr
	var preOpenStmts []Stmt
	var postBody []Stmt
	visitedFuncs := make(map[string]bool)

	var collectFromStmts func(stmts []Stmt, topLevel bool)
	collectFromStmts = func(stmts []Stmt, topLevel bool) {
		for idx, st := range stmts {
			switch s := st.(type) {
			case *SpawnStmt:
				if s.Call != nil && s.Call.Module == "" {
					if fi := wc.funcs[s.Call.Callee]; fi != nil {
						renderFn = fi.decl
					}
				}
			case *TakeStmt:
				takeStmt = s
				preTakeStmts = stmts[:idx]
			case *ExprStmt:
				if ce, ok := s.Expression.(*CallExpr); ok {
					if ce.Module == "screen" && ce.Callee == "open" {
						openCall = ce
						preOpenStmts = stmts[:idx]
					} else if ce.Module == "" {
						if fi := wc.funcs[ce.Callee]; fi != nil && !visitedFuncs[ce.Callee] {
							visitedFuncs[ce.Callee] = true
							if topLevel {
								postBody = stmts[idx+1:]
							}
							collectFromStmts(fi.decl.Body, false)
						}
					}
				} else if id, ok := s.Expression.(*IdentExpr); ok {
					if fi := wc.funcs[id.Name]; fi != nil && !visitedFuncs[id.Name] {
						visitedFuncs[id.Name] = true
						if topLevel {
							postBody = stmts[idx+1:]
						}
						collectFromStmts(fi.decl.Body, false)
					}
				}
			case *ReturnStmt:
				if ce, ok := s.Value.(*CallExpr); ok && ce.Module == "" {
					if fi := wc.funcs[ce.Callee]; fi != nil && !visitedFuncs[ce.Callee] {
						visitedFuncs[ce.Callee] = true
						collectFromStmts(fi.decl.Body, false)
					}
				}
			case *AssignStmt:
				if ce, ok := s.Value.(*CallExpr); ok && ce.Module == "" {
					if fi := wc.funcs[ce.Callee]; fi != nil && !visitedFuncs[ce.Callee] {
						visitedFuncs[ce.Callee] = true
						if topLevel {
							postBody = stmts[idx+1:]
						}
						collectFromStmts(fi.decl.Body, false)
					}
				} else if id, ok := s.Value.(*IdentExpr); ok {
					if fi := wc.funcs[id.Name]; fi != nil && !visitedFuncs[id.Name] {
						visitedFuncs[id.Name] = true
						if topLevel {
							postBody = stmts[idx+1:]
						}
						collectFromStmts(fi.decl.Body, false)
					}
				}
			}
		}
	}
	collectFromStmts(wc.prog.Body, true)

	if openCall != nil && renderFn != nil && takeStmt != nil {
		if err := wc.emitSpawnTakeScreenApp(initFn, stepFn, preOpenStmts, preTakeStmts, openCall, renderFn, takeStmt, postBody); err != nil {
			return false, err
		}
		return true, nil
	}

	// Case B: Direct `loop ... screen:present ... end` inside `prog.Body` or an entry function.
	var loopStmt *LoopStmt
	var preLoop []Stmt
	targetStmts := wc.prog.Body
	for _, st := range wc.prog.Body {
		var fnName string
		switch s := st.(type) {
		case *ExprStmt:
			if ce, ok := s.Expression.(*CallExpr); ok && ce.Module == "" {
				fnName = ce.Callee
			} else if id, ok := s.Expression.(*IdentExpr); ok {
				fnName = id.Name
			}
		case *AssignStmt:
			if ce, ok := s.Value.(*CallExpr); ok && ce.Module == "" {
				fnName = ce.Callee
			} else if id, ok := s.Value.(*IdentExpr); ok {
				fnName = id.Name
			}
		}
		if fnName != "" {
			if fi := wc.funcs[fnName]; fi != nil && len(fi.decl.Body) > 0 {
				targetStmts = fi.decl.Body
				break
			}
		}
	}
	for i, st := range targetStmts {
		if lp, ok := st.(*LoopStmt); ok {
			hasPres := false
			walkStmtsAndExprs(lp.Body, nil, func(e Expr) {
				if ce, ok := e.(*CallExpr); ok && ce.Module == "screen" && (ce.Callee == "present" || ce.Callee == "show") {
					hasPres = true
				}
			})
			if hasPres {
				loopStmt = lp
				preLoop = targetStmts[:i]
				break
			}
		}
	}
	if loopStmt != nil {
		if err := wc.emitDirectLoopScreenApp(initFn, stepFn, preLoop, loopStmt); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

func (wc *wasmCompiler) emitDirectLoopScreenApp(initFn, stepFn uint32, preLoop []Stmt, lp *LoopStmt) error {
	wc.activeGlobal = wc.mod.addGlobal(wasmI32, true, opI32Const, 0)
	wc.frameIdxGlob = wc.mod.addGlobal(wasmF64, true, opF64Const, 0)
	wc.hasScreenLoop = true

	wc.curFn = nil
	wc.locals = nil
	wc.localTypes = nil
	var ic wasmCodeBuf
	if err := wc.emitTopLevelConsts(&ic); err != nil {
		return err
	}
	if err := wc.emitStmts(&ic, preLoop); err != nil {
		return err
	}
	ic.i32Const(1)
	ic.globalSet(wc.activeGlobal)
	ic.f64Const(1)
	ic.globalSet(wc.frameIdxGlob)
	ic.i32Const(1)
	wc.mod.setFuncBody(initFn, wc.localTypes, ic.b)

	// stepFn: runs 1 iteration of lp.Body, increments frameIdxGlob, returns activeGlobal.
	wc.curFn = nil
	wc.locals = nil
	wc.localTypes = nil
	var sc wasmCodeBuf
	sc.globalGet(wc.activeGlobal)
	sc.op(opI32Eqz)
	sc.ifOp(wasmBlockVoid)
	sc.i32Const(0)
	sc.op(opReturn)
	sc.op(opEnd)

	// Bind `it` (and `it.index`) to frameIdxGlob
	itSlot := wc.ensureVar("it", wasmTypeInfo{kind: wkNum})
	idxSlot := wc.ensureVar("it.index", wasmTypeInfo{kind: wkNum})
	sc.globalGet(wc.frameIdxGlob)
	wc.emitSetVar(&sc, itSlot)
	sc.globalGet(wc.frameIdxGlob)
	wc.emitSetVar(&sc, idxSlot)

	sc.block(wasmBlockVoid) // break target for `-> end` / `-> "..."` inside step
	wc.loopDepth++
	wc.breakDepth = 0
	for _, st := range lp.Body {
		if err := wc.emitStepStmt(&sc, st); err != nil {
			return err
		}
	}
	wc.loopDepth--
	sc.op(opEnd)

	sc.globalGet(wc.frameIdxGlob)
	sc.f64Const(1)
	sc.op(opF64Add)
	sc.globalSet(wc.frameIdxGlob)

	sc.globalGet(wc.activeGlobal)
	wc.mod.setFuncBody(stepFn, wc.localTypes, sc.b)
	wc.hasScreenLoop = false
	return nil
}

func (wc *wasmCompiler) emitSpawnTakeScreenApp(initFn, stepFn uint32, preOpenStmts, preTakeStmts []Stmt, openCall *CallExpr, renderFn *FuncDecl, takeStmt *TakeStmt, postBody []Stmt) error {
	wc.activeGlobal = wc.mod.addGlobal(wasmI32, true, opI32Const, 0)
	wc.frameIdxGlob = wc.mod.addGlobal(wasmF64, true, opF64Const, 0)
	wc.hasScreenLoop = true

	// ease_init: run pre-open and pre-take setup (e.g. win = screen.screen with ..., seen = list as text), open screen, set active = 1
	wc.curFn = nil
	wc.locals = nil
	wc.localTypes = nil
	var ic wasmCodeBuf
	if err := wc.emitTopLevelConsts(&ic); err != nil {
		return err
	}
	if err := wc.emitStmts(&ic, preOpenStmts); err != nil {
		return err
	}
	if err := wc.emitStmts(&ic, preTakeStmts); err != nil {
		return err
	}
	if len(openCall.Args) >= 1 {
		if err := wc.emitCallExpr(&ic, &CallExpr{Module: "screen", Callee: "open", Args: openCall.Args}); err != nil {
			return err
		}
	}
	ic.i32Const(1)
	ic.globalSet(wc.activeGlobal)
	ic.f64Const(1)
	ic.globalSet(wc.frameIdxGlob)
	ic.i32Const(1)
	wc.mod.setFuncBody(initFn, wc.localTypes, ic.b)

	// ease_step: drain poll_event into takeStmt.Body, then run 1 iteration of renderFn's loop
	wc.curFn = nil
	wc.locals = nil
	wc.localTypes = nil
	var sc wasmCodeBuf
	sc.globalGet(wc.activeGlobal)
	sc.op(opI32Eqz)
	sc.ifOp(wasmBlockVoid)
	sc.i32Const(0)
	sc.op(opReturn)
	sc.op(opEnd)

	// Poll queued DOM events
	evRecSlot := wc.ensureVar("it", wasmTypeInfo{kind: wkRec, name: "screen.event"})
	sc.block(wasmBlockVoid)
	sc.loop(wasmBlockVoid)
	sc.i32Const(int32(wasmEventBufAddr))
	sc.call(wc.rt.impPollEvent)
	sc.op(opI32Eqz)
	sc.brIf(1)
	wc.emitBuildEventRecordFromBuf(&sc)
	wc.emitSetVar(&sc, evRecSlot)
	// Execute takeStmt body (check close/escape -> activeGlobal = 0)
	for _, st := range takeStmt.Body {
		if cg, ok := st.(*CheckGuardStmt); ok && len(cg.Rules) == 1 {
			if _, isStop := cg.Rules[0].Action.(*LoopStopStmt); isStop {
				if err := wc.emitExpr(&sc, cg.Rules[0].Cond, wasmTypeInfo{kind: wkCond}); err != nil {
					return err
				}
				sc.ifOp(wasmBlockVoid)
				sc.i32Const(0)
				sc.globalSet(wc.activeGlobal)
				sc.br(2)
				sc.op(opEnd)
				continue
			}
		}
		if err := wc.emitStmt(&sc, st); err != nil {
			return err
		}
	}
	sc.br(0)
	sc.op(opEnd)
	sc.op(opEnd)

	// Run 1 tick of renderFn's loop (or body)
	idxSlot := wc.ensureVar("it.index", wasmTypeInfo{kind: wkNum})
	sc.globalGet(wc.frameIdxGlob)
	wc.emitSetVar(&sc, idxSlot)
	sc.block(wasmBlockVoid)
	wc.loopDepth++
	wc.breakDepth = 0
	for _, st := range renderFn.Body {
		if lp, ok := st.(*LoopStmt); ok {
			for _, lst := range lp.Body {
				if err := wc.emitStepStmt(&sc, lst); err != nil {
					return err
				}
			}
		} else {
			if err := wc.emitStmt(&sc, st); err != nil {
				return err
			}
		}
	}
	wc.loopDepth--
	sc.op(opEnd)
	sc.globalGet(wc.frameIdxGlob)
	sc.f64Const(1)
	sc.op(opF64Add)
	sc.globalSet(wc.frameIdxGlob)

	sc.globalGet(wc.activeGlobal)
	sc.op(opI32Eqz)
	sc.ifOp(wasmBlockVoid)
	if err := wc.emitStmts(&sc, postBody); err != nil {
		return err
	}
	sc.op(opEnd)

	sc.globalGet(wc.activeGlobal)
	wc.mod.setFuncBody(stepFn, wc.localTypes, sc.b)
	wc.hasScreenLoop = false
	return nil
}

func (wc *wasmCompiler) emitStepStmt(c *wasmCodeBuf, st Stmt) error {
	if _, isStop := st.(*LoopStopStmt); isStop {
		c.i32Const(0)
		c.globalSet(wc.activeGlobal)
		c.br(0)
		return nil
	}
	if cg, ok := st.(*CheckGuardStmt); ok && len(cg.Rules) == 1 {
		if cg.Rules[0].Action != nil {
			_, isStop := cg.Rules[0].Action.(*LoopStopStmt)
			_, isRet := cg.Rules[0].Action.(*ReturnStmt)
			if isStop || isRet {
				_ = wc.emitExpr(c, cg.Rules[0].Cond, wasmTypeInfo{kind: wkCond})
				c.ifOp(wasmBlockVoid)
				c.i32Const(0)
				c.globalSet(wc.activeGlobal)
				c.br(1)
				c.op(opEnd)
				return nil
			}
		}
	}
	return wc.emitStmt(c, st)
}

func (wc *wasmCompiler) emitBuildEventRecordFromBuf(c *wasmCodeBuf) {
	lay := wc.records["screen.event"]
	c.i32Const(int32(lay.size))
	c.call(wc.rt.fnAlloc)
	recTmp := wc.allocLocal(wasmI32)
	c.localSet(recTmp)

	// kind @0: 1=close, 2=key, 3=click, 4=move
	kindSlot := lay.byName["kind"]
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opI32Load8U, 0, 0)
	evKindTmp := wc.allocLocal(wasmI32)
	c.localSet(evKindTmp)

	c.localGet(recTmp)
	c.localGet(evKindTmp)
	c.i32Const(1)
	c.op(opI32Eq)
	c.ifOp(wasmI64)
	c.i64Const(int64(wc.mod.internString("close")))
	c.op(opElse)
	c.localGet(evKindTmp)
	c.i32Const(2)
	c.op(opI32Eq)
	c.ifOp(wasmI64)
	c.i64Const(int64(wc.mod.internString("key")))
	c.op(opElse)
	c.localGet(evKindTmp)
	c.i32Const(3)
	c.op(opI32Eq)
	c.ifOp(wasmI64)
	c.i64Const(int64(wc.mod.internString("click")))
	c.op(opElse)
	c.i64Const(int64(wc.mod.internString("move")))
	c.op(opEnd)
	c.op(opEnd)
	c.op(opEnd)
	c.memOp(opI64Store, 3, kindSlot.offset)

	// x @8, y @16
	c.localGet(recTmp)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opF64Load, 3, 8)
	c.memOp(opF64Store, 3, lay.byName["x"].offset)
	c.localGet(recTmp)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opF64Load, 3, 16)
	c.memOp(opF64Store, 3, lay.byName["y"].offset)

	// key_ptr @24, key_len @28 -> packed i64
	c.localGet(recTmp)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opI32Load, 2, 24)
	c.op(opI64ExtendI32U)
	c.i64Const(32)
	c.op(opI64Shl)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opI32Load, 2, 28)
	c.op(opI64ExtendI32U)
	c.op(opI64Or)
	c.memOp(opI64Store, 3, lay.byName["key"].offset)

	c.localGet(recTmp)
}

func (wc *wasmCompiler) emitBuildFrameStateFromBuf(c *wasmCodeBuf) {
	// Polls 1 event from env.poll_event(wasmEventBufAddr) and returns a `screen.frame_state` record ptr.
	lay := wc.records["screen.frame_state"]
	c.i32Const(int32(wasmEventBufAddr))
	c.call(wc.rt.impPollEvent)
	hasEv := wc.allocLocal(wasmI32)
	c.localSet(hasEv)

	c.i32Const(int32(lay.size))
	c.call(wc.rt.fnAlloc)
	recTmp := wc.allocLocal(wasmI32)
	c.localSet(recTmp)

	evKind := wc.allocLocal(wasmI32)
	c.localGet(hasEv)
	c.ifOp(wasmI32)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opI32Load8U, 0, 0)
	c.op(opElse)
	c.i32Const(0)
	c.op(opEnd)
	c.localSet(evKind)

	// status: "closed" if evKind == 1, else "open"
	c.localGet(recTmp)
	c.localGet(evKind)
	c.i32Const(1)
	c.op(opI32Eq)
	c.ifOp(wasmI64)
	c.i64Const(int64(wc.mod.internString("closed")))
	c.op(opElse)
	c.i64Const(int64(wc.mod.internString("open")))
	c.op(opEnd)
	c.memOp(opI64Store, 3, lay.byName["status"].offset)

	// Poll currently held keys into `keys` (list<text>) and fall back to keys[0] for `key`.
	const maxHeldKeys = 16
	keysBuf := wc.allocLocal(wasmI32)
	c.i32Const(maxHeldKeys * 8)
	c.call(wc.rt.fnAlloc)
	c.localTee(keysBuf)
	c.i32Const(maxHeldKeys)
	c.call(wc.rt.impPollKeys)
	keyCount := wc.allocLocal(wasmI32)
	c.localSet(keyCount)

	keysList := wc.allocLocal(wasmI32)
	c.i32Const(maxHeldKeys)
	c.call(wc.rt.fnListNew)
	c.localSet(keysList)

	ki := wc.allocLocal(wasmI32)
	c.i32Const(0)
	c.localSet(ki)
	c.block(wasmBlockVoid)
	c.loop(wasmBlockVoid)
	c.localGet(ki)
	c.localGet(keyCount)
	c.op(opI32GeS)
	c.brIf(1)
	c.localGet(keysList)
	c.localGet(keysBuf)
	c.localGet(ki)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI32Load, 2, 0)
	c.op(opI64ExtendI32U)
	c.i64Const(32)
	c.op(opI64Shl)
	c.localGet(keysBuf)
	c.localGet(ki)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI32Load, 2, 4)
	c.op(opI64ExtendI32U)
	c.op(opI64Or)
	c.call(wc.rt.fnListPush)
	c.localSet(keysList)
	c.localGet(ki)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(ki)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)

	c.localGet(recTmp)
	c.localGet(keysList)
	c.memOp(opI32Store, 2, lay.byName["keys"].offset)

	// key: event key if present and non-empty, else first held key (if not closed), else ""
	evKeyLen := wc.allocLocal(wasmI32)
	c.localGet(hasEv)
	c.ifOp(wasmI32)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opI32Load, 2, 28)
	c.op(opElse)
	c.i32Const(0)
	c.op(opEnd)
	c.localSet(evKeyLen)

	c.localGet(recTmp)
	c.localGet(evKeyLen)
	c.i32Const(0)
	c.op(opI32GtS)
	c.ifOp(wasmI64)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opI32Load, 2, 24)
	c.op(opI64ExtendI32U)
	c.i64Const(32)
	c.op(opI64Shl)
	c.localGet(evKeyLen)
	c.op(opI64ExtendI32U)
	c.op(opI64Or)
	c.op(opElse)
	c.localGet(evKind)
	c.i32Const(1)
	c.op(opI32Ne)
	c.localGet(keyCount)
	c.i32Const(0)
	c.op(opI32GtS)
	c.op(opI32And)
	c.ifOp(wasmI64)
	c.localGet(keysBuf)
	c.memOp(opI32Load, 2, 0)
	c.op(opI64ExtendI32U)
	c.i64Const(32)
	c.op(opI64Shl)
	c.localGet(keysBuf)
	c.memOp(opI32Load, 2, 4)
	c.op(opI64ExtendI32U)
	c.op(opI64Or)
	c.op(opElse)
	c.i64Const(int64(wc.mod.internString("")))
	c.op(opEnd)
	c.op(opEnd)
	c.memOp(opI64Store, 3, lay.byName["key"].offset)

	// mouse_x, mouse_y
	c.localGet(recTmp)
	c.localGet(hasEv)
	c.ifOp(wasmF64)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opF64Load, 3, 8)
	c.op(opElse)
	c.f64Const(0)
	c.op(opEnd)
	c.memOp(opF64Store, 3, lay.byName["mouse_x"].offset)

	c.localGet(recTmp)
	c.localGet(hasEv)
	c.ifOp(wasmF64)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opF64Load, 3, 16)
	c.op(opElse)
	c.f64Const(0)
	c.op(opEnd)
	c.memOp(opF64Store, 3, lay.byName["mouse_y"].offset)

	c.localGet(recTmp)
}

func (wc *wasmCompiler) emitStmts(c *wasmCodeBuf, stmts []Stmt) error {
	for _, st := range stmts {
		if err := wc.emitStmt(c, st); err != nil {
			return err
		}
	}
	return nil
}

func (wc *wasmCompiler) emitTopLevelConsts(c *wasmCodeBuf) error {
	for _, cs := range wc.sortedConsts {
		if wc.emittedConsts[cs.Name] {
			continue
		}
		wc.emittedConsts[cs.Name] = true
		wt := wc.inferExprTypeWithEnv(cs.Value, wc.curEnvTypes(), "")
		if wt.kind == wkVoid {
			wt = wasmTypeInfo{kind: wkNum}
		}
		slot := wc.ensureVar(cs.Name, wt)
		before := len(c.b)
		if err := wc.emitExpr(c, cs.Value, wt); err != nil {
			return err
		}
		if len(c.b) == before {
			return fmt.Errorf("wasm: ConstDeclStmt %q emitted 0 bytes for %T", cs.Name, cs.Value)
		}
		wc.emitSetVar(c, slot)
	}
	return nil
}

func (wc *wasmCompiler) emitStmt(c *wasmCodeBuf, st Stmt) error {
	switch s := st.(type) {
	case *ConstDeclStmt:
		if wc.emittedConsts[s.Name] {
			return nil
		}
		wc.emittedConsts[s.Name] = true
		wt := wc.inferExprTypeWithEnv(s.Value, wc.curEnvTypes(), "")
		if wt.kind == wkVoid {
			wt = wasmTypeInfo{kind: wkNum}
		}
		slot := wc.ensureVar(s.Name, wt)
		before := len(c.b)
		if err := wc.emitExpr(c, s.Value, wt); err != nil {
			return err
		}
		if len(c.b) == before {
			return fmt.Errorf("wasm: AssignStmt %q emitted 0 bytes for %T", s.Name, s.Value)
		}
		wc.emitSetVar(c, slot)
		return nil

	case *AssignStmt:
		// Special case: `raw_state = screen:present ...` followed by `as json` + `as screen.frame_state`
		wt := wc.inferExprTypeWithEnv(s.Value, wc.curEnvTypes(), "")
		if wt.kind == wkVoid {
			wt = wasmTypeInfo{kind: wkNum}
		}
		if ce, ok := s.Value.(*CastExpr); ok && ce.TypeName == "screen.frame_state" {
			wt = wasmTypeInfo{kind: wkRec, name: "screen.frame_state"}
			slot := wc.ensureVar(s.Name, wt)
			wc.emitBuildFrameStateFromBuf(c)
			wc.emitSetVar(c, slot)
			return nil
		}
		slot := wc.ensureVar(s.Name, wt)
		before := len(c.b)
		if err := wc.emitExpr(c, s.Value, wt); err != nil {
			return err
		}
		if len(c.b) == before {
			return fmt.Errorf("wasm: AssignStmt %q emitted 0 bytes for %T", s.Name, s.Value)
		}
		wc.emitSetVar(c, slot)
		return nil

	case *SayStmt:
		vt := wc.inferExprTypeWithEnv(s.Value, wc.curEnvTypes(), "")
		if vt.kind == wkNum {
			if err := wc.emitExpr(c, s.Value, vt); err != nil {
				return err
			}
			c.call(wc.rt.fnF64ToText)
		} else {
			if err := wc.emitExpr(c, s.Value, wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
		}
		tmp := wc.allocLocal(wasmI64)
		c.localTee(tmp)
		emitUnpackPtr(c)
		c.localGet(tmp)
		emitUnpackLen(c)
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
		c.op(opReturn)
		return nil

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
		if s.IsEffectBlock {
			if err := wc.emitExpr(c, s.Cond, wasmTypeInfo{kind: wkCond}); err != nil {
				return err
			}
			c.ifOp(wasmBlockVoid)
			wc.breakDepth++
			if err := emitBranchBody(s.Cond, func() error { return wc.emitStmts(c, s.Body) }); err != nil {
				return err
			}
			if len(s.ElseBody) > 0 {
				c.op(opElse)
				if err := wc.emitStmts(c, s.ElseBody); err != nil {
					return err
				}
			}
			wc.breakDepth--
			c.op(opEnd)
			return nil
		}
		for _, r := range s.Rules {
			if err := wc.emitExpr(c, r.Cond, wasmTypeInfo{kind: wkCond}); err != nil {
				return err
			}
			c.ifOp(wasmBlockVoid)
			wc.breakDepth++
			if r.Action != nil {
				if err := emitBranchBody(r.Cond, func() error { return wc.emitStmt(c, r.Action) }); err != nil {
					return err
				}
			}
			wc.breakDepth--
			c.op(opEnd)
		}
		return wc.emitStmts(c, s.ElseBody)

	case *LoopStmt:
		return wc.emitLoopStmt(c, s)

	case *MatchStmt:
		return wc.emitMatchStmt(c, s)

	case *SpawnStmt:
		if s.Call != nil && s.Call.Module == "synth" && s.Call.Callee == "play" {
			return wc.emitCallExpr(c, s.Call)
		}
		return nil
	}
	return nil
}

func (wc *wasmCompiler) emitLoopStmt(c *wasmCodeBuf, s *LoopStmt) error {
	idxSlot := wc.ensureVar("it.index", wasmTypeInfo{kind: wkNum})
	if s.Iterable == nil {
		// Infinite loop with `-> end`
		cnt := wc.allocLocal(wasmF64)
		c.f64Const(1)
		c.localSet(cnt)
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(cnt)
		wc.emitSetVar(c, idxSlot)
		wc.loopDepth++
		prevBD := wc.breakDepth
		wc.breakDepth = 0
		if err := wc.emitStmts(c, s.Body); err != nil {
			return err
		}
		wc.breakDepth = prevBD
		wc.loopDepth--
		c.localGet(cnt)
		c.f64Const(1)
		c.op(opF64Add)
		c.localSet(cnt)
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
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iL)
		c.localGet(lenL)
		c.op(opI32GeS)
		c.brIf(1)

		c.localGet(iL)
		c.i32Const(1)
		c.op(opI32Add)
		c.op(opF64ConvertI32S)
		wc.emitSetVar(c, loopIdxSlot)

		loadI64At := func(dataL uint32, typ wasmTypeInfo) {
			c.localGet(dataL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			switch typ.wasmStorageType() {
			case wasmF64:
				c.memOp(opF64Load, 3, 0)
			case wasmI64:
				c.memOp(opI64Load, 3, 0)
			default:
				c.memOp(opI32Load, 2, 0)
			}
		}
		loadI64At(keysDataL, kType)
		wc.emitSetVar(c, keySlot)
		loadI64At(valsDataL, vType)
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
		c.localTee(gridL)
		c.memOp(opI32Load, 2, 4)
		wL := wc.allocLocal(wasmI32)
		c.localSet(wL)
		c.localGet(gridL)
		c.memOp(opI32Load, 2, 8)
		hL := wc.allocLocal(wasmI32)
		c.localSet(hL)
		dataL := wc.allocLocal(wasmI32)
		c.localGet(gridL)
		c.memOp(opI32Load, 2, 0)
		c.localSet(dataL)
		totalL := wc.allocLocal(wasmI32)
		c.localGet(wL)
		c.localGet(hL)
		c.op(opI32Mul)
		c.localSet(totalL)

		elemType := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
		if elemType.kind == wkVoid {
			elemType.kind = wkNum
		}
		xSlot, ySlot, valSlot, loopIdxSlot, restoreIt := wc.pushLoopGridItVars(elemType)
		defer restoreIt()

		iL := wc.allocLocal(wasmI32)
		xL := wc.allocLocal(wasmI32)
		yL := wc.allocLocal(wasmI32)
		c.i32Const(0)
		c.localSet(iL)
		c.i32Const(1)
		c.localSet(xL)
		c.i32Const(1)
		c.localSet(yL)

		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iL)
		c.localGet(totalL)
		c.op(opI32GeS)
		c.brIf(1)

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

		c.localGet(dataL)
		c.localGet(iL)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		switch elemType.wasmStorageType() {
		case wasmF64:
			c.memOp(opF64Load, 3, 0)
		case wasmI64:
			c.memOp(opI64Load, 3, 0)
		default:
			c.memOp(opI32Load, 2, 0)
		}
		wc.emitSetVar(c, valSlot)

		wc.loopDepth++
		prevBD := wc.breakDepth
		wc.breakDepth = 0
		if err := wc.emitStmts(c, s.Body); err != nil {
			return err
		}
		wc.breakDepth = prevBD
		wc.loopDepth--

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

	listLocal := wc.allocLocal(wasmI32)
	if err := wc.emitExpr(c, s.Iterable, lt); err != nil {
		return err
	}
	wc.emitSortSetIfNeeded(c, lt)
	c.localTee(listLocal)
	c.memOp(opI32Load, 2, 4)
	nLocal := wc.allocLocal(wasmI32)
	c.localSet(nLocal)
	dataLocal := wc.allocLocal(wasmI32)
	c.localGet(listLocal)
	c.memOp(opI32Load, 2, 0)
	c.localSet(dataLocal)

	elemType := wc.listElemWasmType(lt)
	itSlot, loopIdxSlot, restoreIt := wc.pushLoopItVars(elemType)
	defer restoreIt()
	_ = idxSlot
	idxSlot = loopIdxSlot

	iLocal := wc.allocLocal(wasmI32)
	c.i32Const(0)
	c.localSet(iLocal)

	c.block(wasmBlockVoid)
	c.loop(wasmBlockVoid)
	c.localGet(iLocal)
	c.localGet(nLocal)
	c.op(opI32GeS)
	c.brIf(1)

	c.localGet(iLocal)
	c.i32Const(1)
	c.op(opI32Add)
	c.op(opF64ConvertI32S)
	wc.emitSetVar(c, idxSlot)

	c.localGet(dataLocal)
	c.localGet(iLocal)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	switch elemType.wasmStorageType() {
	case wasmF64:
		c.memOp(opF64Load, 3, 0)
	case wasmI64:
		c.memOp(opI64Load, 3, 0)
	default:
		c.memOp(opI32Load, 2, 0)
	}
	wc.emitSetVar(c, itSlot)

	wc.loopDepth++
	prevBD := wc.breakDepth
	wc.breakDepth = 0
	if err := wc.emitStmts(c, s.Body); err != nil {
		return err
	}
	wc.breakDepth = prevBD
	wc.loopDepth--

	c.localGet(iLocal)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(iLocal)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)
	return nil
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
		c.localTee(srcGrid)
		c.memOp(opI32Load, 2, 4)
		wL := wc.allocLocal(wasmI32)
		c.localSet(wL)
		c.localGet(srcGrid)
		c.memOp(opI32Load, 2, 8)
		hL := wc.allocLocal(wasmI32)
		c.localSet(hL)
		srcData := wc.allocLocal(wasmI32)
		c.localGet(srcGrid)
		c.memOp(opI32Load, 2, 0)
		c.localSet(srcData)
		totalL := wc.allocLocal(wasmI32)
		c.localGet(wL)
		c.localGet(hL)
		c.op(opI32Mul)
		c.localSet(totalL)

		outGrid := wc.allocLocal(wasmI32)
		c.localGet(wL)
		c.localGet(hL)
		c.call(wc.rt.fnGridAlloc)
		c.localTee(outGrid)
		c.memOp(opI32Load, 2, 0)
		outData := wc.allocLocal(wasmI32)
		c.localSet(outData)

		srcElem := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
		if srcElem.kind == wkVoid {
			srcElem.kind = wkNum
		}
		xSlot, ySlot, valSlot, idxSlot, restoreIt := wc.pushLoopGridItVars(srcElem)
		defer restoreIt()

		iL := wc.allocLocal(wasmI32)
		xL := wc.allocLocal(wasmI32)
		yL := wc.allocLocal(wasmI32)
		c.i32Const(0)
		c.localSet(iL)
		c.i32Const(1)
		c.localSet(xL)
		c.i32Const(1)
		c.localSet(yL)

		wc.loopDepth++
		prevBD := wc.breakDepth
		wc.breakDepth = 0
		defer func() {
			wc.breakDepth = prevBD
			wc.loopDepth--
		}()

		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iL)
		c.localGet(totalL)
		c.op(opI32GeS)
		c.brIf(1)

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

		c.localGet(srcData)
		c.localGet(iL)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		switch srcElem.wasmStorageType() {
		case wasmF64:
			c.memOp(opF64Load, 3, 0)
		case wasmI64:
			c.memOp(opI64Load, 3, 0)
		default:
			c.memOp(opI32Load, 2, 0)
		}
		wc.emitSetVar(c, valSlot)

		c.localGet(outData)
		c.localGet(iL)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		if err := wc.emitExprAsI64(c, ex.Body, retT); err != nil {
			return err
		}
		c.memOp(opI64Store, 3, 0)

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
	nLocal := wc.allocLocal(wasmI32)
	c.localSet(nLocal)
	srcData := wc.allocLocal(wasmI32)
	c.localGet(srcList)
	c.memOp(opI32Load, 2, 0)
	c.localSet(srcData)

	outList := wc.allocLocal(wasmI32)
	c.localGet(nLocal)
	c.call(wc.rt.fnListNew)
	c.localSet(outList)

	elemType := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
	if elemType.kind == wkVoid {
		elemType.kind = wkNum
	}
	itSlot, idxSlot, restoreIt := wc.pushLoopItVars(elemType)
	defer restoreIt()

	iL := wc.allocLocal(wasmI32)
	c.i32Const(0)
	c.localSet(iL)

	wc.loopDepth++
	prevBD := wc.breakDepth
	wc.breakDepth = 0
	defer func() {
		wc.breakDepth = prevBD
		wc.loopDepth--
	}()

	c.block(wasmBlockVoid)
	c.loop(wasmBlockVoid)
	c.localGet(iL)
	c.localGet(nLocal)
	c.op(opI32GeS)
	c.brIf(1)

	c.localGet(iL)
	c.i32Const(1)
	c.op(opI32Add)
	c.op(opF64ConvertI32S)
	wc.emitSetVar(c, idxSlot)

	c.localGet(srcData)
	c.localGet(iL)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	switch elemType.wasmStorageType() {
	case wasmF64:
		c.memOp(opF64Load, 3, 0)
	case wasmI64:
		c.memOp(opI64Load, 3, 0)
	default:
		c.memOp(opI32Load, 2, 0)
	}
	wc.emitSetVar(c, itSlot)

	c.localGet(outList)
	if err := wc.emitExprAsI64(c, ex.Body, retT); err != nil {
		return err
	}
	c.call(wc.rt.fnListPush)
	c.localSet(outList)

	c.localGet(iL)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(iL)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)

	c.localGet(outList)
	return nil
}

type matchCaptureSlot struct {
	name string
	typ  wasmTypeInfo
	slot int
}

func (wc *wasmCompiler) encodeMatchPattern(pat MatchPattern) (uint32, []matchCaptureSlot) {
	segs := pat.Segments
	n := len(segs)
	minRem := make([]int, n+1)
	for i := n - 1; i >= 0; i-- {
		minRem[i] = minRem[i+1]
		switch segs[i].Kind {
		case MatchSegLiteral:
			minRem[i] += len([]rune(segs[i].Literal))
		case MatchSegCapture, MatchSegWildcard:
			if segs[i].FixedWidth > 0 {
				minRem[i] += segs[i].FixedWidth
			}
		}
	}

	slotMap := make(map[string]int)
	var slots []matchCaptureSlot

	desc := make([]byte, 4+n*28)
	binary.LittleEndian.PutUint32(desc[0:4], uint32(n))

	for i, seg := range segs {
		off := 4 + i*28
		var kind uint32
		switch seg.Kind {
		case MatchSegLiteral:
			kind = 0
		case MatchSegWildcard:
			kind = 1
		case MatchSegCapture:
			kind = 2
		}
		binary.LittleEndian.PutUint32(desc[off:off+4], kind)
		binary.LittleEndian.PutUint32(desc[off+4:off+8], uint32(seg.FixedWidth))

		var castKind uint32
		var auxPtr, auxCount uint32
		switch seg.CastType {
		case "", "text":
			castKind = 0
		case "number":
			castKind = 1
		default:
			if ul := wc.unions[seg.CastType]; ul != nil {
				ut := wc.unionWasmType(seg.CastType)
				switch ut.kind {
				case wkText:
					castKind = 2
				case wkNum:
					castKind = 3
				default:
					castKind = 4
				}
				uBuf := make([]byte, len(ul.variants)*24)
				for vi, vr := range ul.variants {
					vOff := vi * 24
					var vKind uint32
					switch vr.kind {
					case wkText:
						if vr.isPattern && vr.pattern != nil {
							vKind = 5
							patPtr := wc.encodeDomainPattern(vr.pattern)
							binary.LittleEndian.PutUint32(uBuf[vOff+8:vOff+12], patPtr)
						} else if vr.isBase || vr.name == "text" {
							vKind = 2
						} else {
							vKind = 0
							packed := wc.mod.internString(vr.lit)
							binary.LittleEndian.PutUint32(uBuf[vOff+8:vOff+12], uint32(packed>>32))
							binary.LittleEndian.PutUint32(uBuf[vOff+12:vOff+16], uint32(packed))
						}
					case wkNum:
						if vr.isRange {
							vKind = 4
							bPtr := wc.encodeNumBounds(vr.bounds)
							binary.LittleEndian.PutUint32(uBuf[vOff+8:vOff+12], bPtr)
						} else if vr.isBase || vr.name == "number" {
							vKind = 3
						} else {
							vKind = 1
							binary.LittleEndian.PutUint64(uBuf[vOff+16:vOff+24], math.Float64bits(vr.num))
						}
					}
					uTag := int32(-1)
					if castKind == 4 {
						uTag = vr.tag
					}
					binary.LittleEndian.PutUint32(uBuf[vOff:vOff+4], vKind)
					binary.LittleEndian.PutUint32(uBuf[vOff+4:vOff+8], uint32(uTag))
				}
				auxPtr = wc.mod.allocStaticBytes(uBuf)
				auxCount = uint32(len(ul.variants))
			}
		}

		slotIdx := int32(-1)
		if seg.Kind == MatchSegCapture {
			if idx, ok := slotMap[seg.VarName]; ok {
				slotIdx = int32(idx)
			} else {
				idx = len(slots)
				slotMap[seg.VarName] = idx
				slotIdx = int32(idx)
				cTyp := wasmTypeInfo{kind: wkText}
				if seg.CastType != "" {
					cTyp = wasmTypeInfo{kind: wc.typeKindForName(seg.CastType), name: seg.CastType}
				}
				slots = append(slots, matchCaptureSlot{name: seg.VarName, typ: cTyp, slot: idx})
			}
		}

		if seg.Kind == MatchSegLiteral {
			packed := wc.mod.internString(seg.Literal)
			auxPtr = uint32(packed >> 32)
			auxCount = uint32(packed)
		}

		binary.LittleEndian.PutUint32(desc[off+8:off+12], castKind)
		binary.LittleEndian.PutUint32(desc[off+12:off+16], uint32(slotIdx))
		binary.LittleEndian.PutUint32(desc[off+16:off+20], auxPtr)
		binary.LittleEndian.PutUint32(desc[off+20:off+24], auxCount)
		binary.LittleEndian.PutUint32(desc[off+24:off+28], uint32(minRem[i]))
	}

	descPtr := wc.mod.allocStaticBytes(desc)
	return descPtr, slots
}

func (wc *wasmCompiler) bindMatchSlots(c *wasmCodeBuf, outValsPtr uint32, slots []matchCaptureSlot) func() {
	scopeMap := wc.globals
	if wc.curFn != nil {
		scopeMap = wc.locals
	}
	type savedVar struct {
		name string
		prev wasmVarSlot
		had  bool
	}
	saved := make([]savedVar, 0, len(slots))
	for _, sl := range slots {
		prev, had := scopeMap[sl.name]
		saved = append(saved, savedVar{name: sl.name, prev: prev, had: had})
		if had && prev.typ != sl.typ {
			delete(scopeMap, sl.name)
		}
		varSlot := wc.ensureVar(sl.name, sl.typ)
		c.localGet(outValsPtr)
		off := uint32(sl.slot * 8)
		switch sl.typ.wasmStorageType() {
		case wasmF64:
			c.memOp(opF64Load, 3, off)
		case wasmI64:
			c.memOp(opI64Load, 3, off)
		default:
			c.memOp(opI32Load, 2, off)
		}
		wc.emitSetVar(c, varSlot)
	}
	return func() {
		for _, sv := range saved {
			if sv.had {
				scopeMap[sv.name] = sv.prev
			} else {
				delete(scopeMap, sv.name)
			}
		}
	}
}

func (wc *wasmCompiler) emitMatchStmt(c *wasmCodeBuf, s *MatchStmt) error {
	targetL := wc.allocLocal(wasmI64)
	if err := wc.emitExpr(c, s.Target, wasmTypeInfo{kind: wkText}); err != nil {
		return err
	}
	c.localSet(targetL)

	c.block(wasmBlockVoid)
	for _, arm := range s.Arms {
		descPtr, slots := wc.encodeMatchPattern(arm.Pattern)
		outValsPtr := wc.allocLocal(wasmI32)
		allocSize := int32(max(8, len(slots)*8))
		c.i32Const(allocSize)
		c.call(wc.rt.fnAlloc)
		c.localSet(outValsPtr)

		c.localGet(targetL)
		c.i32Const(int32(descPtr))
		c.localGet(outValsPtr)
		c.call(wc.rt.fnMatchPattern)
		c.ifOp(wasmBlockVoid)
		restore := wc.bindMatchSlots(c, outValsPtr, slots)
		wc.breakDepth += 2
		var err error
		if len(arm.Body) > 0 {
			err = wc.emitStmts(c, arm.Body)
		} else if arm.Action != nil {
			err = wc.emitStmt(c, arm.Action)
		}
		wc.breakDepth -= 2
		restore()
		if err != nil {
			return err
		}
		c.br(1)
		c.op(opEnd)
	}
	if len(s.ElseBody) > 0 {
		wc.breakDepth++
		err := wc.emitStmts(c, s.ElseBody)
		wc.breakDepth--
		if err != nil {
			return err
		}
	}
	c.op(opEnd)
	return nil
}

func (wc *wasmCompiler) emitMatchExpr(c *wasmCodeBuf, ex *MatchExpr, targetType wasmTypeInfo) error {
	lt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
	isList := lt.kind == wkList || lt.kind == wkSet
	if isList {
		srcList := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Target, lt); err != nil {
			return err
		}
		c.localTee(srcList)
		c.memOp(opI32Load, 2, 4)
		nLocal := wc.allocLocal(wasmI32)
		c.localSet(nLocal)
		srcData := wc.allocLocal(wasmI32)
		c.localGet(srcList)
		c.memOp(opI32Load, 2, 0)
		c.localSet(srcData)

		outList := wc.allocLocal(wasmI32)
		c.localGet(nLocal)
		c.call(wc.rt.fnListNew)
		c.localSet(outList)

		elemRet := wasmTypeInfo{kind: targetType.elemKind, name: targetType.name}
		if elemRet.kind == wkVoid {
			inferred := wc.inferExprTypeWithEnv(ex, wc.curEnvTypes(), "")
			elemRet = wasmTypeInfo{kind: inferred.elemKind, name: inferred.name}
			if elemRet.kind == wkVoid {
				elemRet = wasmTypeInfo{kind: wkText}
			}
		}

		itSlot, idxSlot, restoreIt := wc.pushLoopItVars(wasmTypeInfo{kind: wkText})
		defer restoreIt()

		iL := wc.allocLocal(wasmI32)
		itemL := wc.allocLocal(wasmI64)
		c.i32Const(0)
		c.localSet(iL)

		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iL)
		c.localGet(nLocal)
		c.op(opI32GeS)
		c.brIf(1)

		c.localGet(iL)
		c.i32Const(1)
		c.op(opI32Add)
		c.op(opF64ConvertI32S)
		wc.emitSetVar(c, idxSlot)

		c.localGet(srcData)
		c.localGet(iL)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.localTee(itemL)
		wc.emitSetVar(c, itSlot)

		c.block(wasmBlockVoid)
		for _, arm := range ex.Arms {
			descPtr, slots := wc.encodeMatchPattern(arm.Pattern)
			outValsPtr := wc.allocLocal(wasmI32)
			c.i32Const(int32(max(8, len(slots)*8)))
			c.call(wc.rt.fnAlloc)
			c.localSet(outValsPtr)

			c.localGet(itemL)
			c.i32Const(int32(descPtr))
			c.localGet(outValsPtr)
			c.call(wc.rt.fnMatchPattern)
			c.ifOp(wasmBlockVoid)
			restore := wc.bindMatchSlots(c, outValsPtr, slots)
			c.localGet(outList)
			err := wc.emitExprAsI64(c, arm.Value, elemRet)
			restore()
			if err != nil {
				return err
			}
			c.call(wc.rt.fnListPush)
			c.localSet(outList)
			c.br(1)
			c.op(opEnd)
		}
		if ex.HasElse {
			if len(ex.ElseBody) > 0 {
				if err := wc.emitStmts(c, ex.ElseBody); err != nil {
					return err
				}
			}
			if ex.ElseValue != nil {
				c.localGet(outList)
				if err := wc.emitExprAsI64(c, ex.ElseValue, elemRet); err != nil {
					return err
				}
				c.call(wc.rt.fnListPush)
				c.localSet(outList)
			}
		}
		c.op(opEnd)

		c.localGet(iL)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(iL)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)

		c.localGet(outList)
		return nil
	}

	// Single text MatchExpr
	targetL := wc.allocLocal(wasmI64)
	if err := wc.emitExpr(c, ex.Target, wasmTypeInfo{kind: wkText}); err != nil {
		return err
	}
	c.localSet(targetL)

	resType := targetType
	if resType.kind == wkVoid {
		resType = wc.inferExprTypeWithEnv(ex, wc.curEnvTypes(), "")
		if resType.kind == wkVoid {
			resType = wasmTypeInfo{kind: wkText}
		}
	}
	resWasm := resType.wasmStorageType()
	resL := wc.allocLocal(resWasm)

	c.block(wasmBlockVoid)
	for _, arm := range ex.Arms {
		descPtr, slots := wc.encodeMatchPattern(arm.Pattern)
		outValsPtr := wc.allocLocal(wasmI32)
		c.i32Const(int32(max(8, len(slots)*8)))
		c.call(wc.rt.fnAlloc)
		c.localSet(outValsPtr)

		c.localGet(targetL)
		c.i32Const(int32(descPtr))
		c.localGet(outValsPtr)
		c.call(wc.rt.fnMatchPattern)
		c.ifOp(wasmBlockVoid)
		restore := wc.bindMatchSlots(c, outValsPtr, slots)
		err := wc.emitExpr(c, arm.Value, resType)
		restore()
		if err != nil {
			return err
		}
		c.localSet(resL)
		c.br(1)
		c.op(opEnd)
	}
	if ex.HasElse {
		if len(ex.ElseBody) > 0 {
			if err := wc.emitStmts(c, ex.ElseBody); err != nil {
				return err
			}
		}
		if ex.ElseValue != nil {
			if err := wc.emitExpr(c, ex.ElseValue, resType); err != nil {
				return err
			}
			c.localSet(resL)
		}
	}
	c.op(opEnd)
	c.localGet(resL)
	return nil
}

func (wc *wasmCompiler) emitExpr(c *wasmCodeBuf, e Expr, targetType wasmTypeInfo) error {
	if e == nil {
		return nil
	}
	switch ex := e.(type) {
	case *NumberExpr:
		c.f64Const(ex.Value)
		return nil

	case *StringExpr:
		c.i64Const(int64(wc.mod.internString(ex.Value)))
		return nil

	case *InterpStringExpr:
		if len(ex.Parts) == 0 {
			c.i64Const(int64(wc.mod.internString("")))
			return nil
		}
		for i, p := range ex.Parts {
			if !p.IsExpr {
				c.i64Const(int64(wc.mod.internString(p.Text)))
			} else {
				pt := wc.inferExprTypeWithEnv(p.Expr, wc.curEnvTypes(), "")
				if pt.kind == wkNum {
					if err := wc.emitExpr(c, p.Expr, pt); err != nil {
						return err
					}
					c.call(wc.rt.fnF64ToText)
				} else {
					if err := wc.emitExpr(c, p.Expr, wasmTypeInfo{kind: wkText}); err != nil {
						return err
					}
				}
			}
			if i > 0 {
				c.call(wc.rt.fnStrConcat)
			}
		}
		return nil

	case *IdentExpr:
		if ex.Name == "it.index" {
			if s, ok := wc.resolveVar("it.index"); ok {
				wc.emitGetVar(c, s)
				return nil
			}
		}
		if s, ok := wc.resolveVar(ex.Name); ok {
			wc.emitGetVar(c, s)
			return nil
		}
		if lay := wc.records[ex.Name]; lay != nil {
			return wc.emitDefaultRecord(c, lay)
		}
		if ul := wc.unions[ex.Name]; ul != nil && len(ul.variants) > 0 {
			v0 := ul.variants[0]
			switch v0.kind {
			case wkText:
				c.i64Const(int64(wc.mod.internString(v0.lit)))
				return nil
			case wkNum:
				c.f64Const(v0.num)
				return nil
			}
		}
		if fi := wc.funcs[ex.Name]; fi != nil && len(fi.decl.Params) == 0 {
			c.call(fi.fnIdx)
			return nil
		}
		if targetType.kind == wkNum {
			c.f64Const(0)
		} else {
			c.i64Const(0)
		}
		return nil

	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok && id.Name == "it" {
			switch ex.Field {
			case "index":
				if s, ok := wc.resolveVar("it.index"); ok {
					wc.emitGetVar(c, s)
					return nil
				}
			case "x":
				if s, ok := wc.resolveVar("it.x"); ok {
					wc.emitGetVar(c, s)
					return nil
				}
			case "y":
				if s, ok := wc.resolveVar("it.y"); ok {
					wc.emitGetVar(c, s)
					return nil
				}
			case "value":
				if s, ok := wc.resolveVar("it.value"); ok {
					wc.emitGetVar(c, s)
					return nil
				}
			case "key":
				if s, ok := wc.resolveVar("it.key"); ok {
					wc.emitGetVar(c, s)
					return nil
				}
			}
		}
		if id, ok := ex.Target.(*IdentExpr); ok && wc.modules[id.Name] != nil {
			if id.Name == "system" {
				switch ex.Field {
				case "ok":
					c.f64Const(0)
					return nil
				case "arguments":
					c.globalGet(wc.sysArgsGlob)
					c.op(opI32Eqz)
					c.ifOp(wasmBlockVoid)
					c.call(wc.rt.impSysArgs)
					c.globalSet(wc.sysArgsGlob)
					c.op(opEnd)
					c.globalGet(wc.sysArgsGlob)
					return nil
				case "environment":
					c.globalGet(wc.sysEnvGlob)
					c.op(opI32Eqz)
					c.ifOp(wasmBlockVoid)
					c.call(wc.rt.impSysEnv)
					c.globalSet(wc.sysEnvGlob)
					c.op(opEnd)
					c.globalGet(wc.sysEnvGlob)
					return nil
				}
			}
			qual := id.Name + "." + ex.Field
			if lay := wc.records[qual]; lay != nil {
				return wc.emitDefaultRecord(c, lay)
			}
		}
		recT := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
		if recT.kind == wkGrid && (ex.Field == "width" || ex.Field == "height") {
			if err := wc.emitExpr(c, ex.Target, recT); err != nil {
				return err
			}
			if ex.Field == "width" {
				c.memOp(opI32Load, 2, 4)
			} else {
				c.memOp(opI32Load, 2, 8)
			}
			c.op(opF64ConvertI32S)
			return nil
		}
		if recT.kind == wkMapEntry {
			if err := wc.emitExpr(c, ex.Target, recT); err != nil {
				return err
			}
			var fieldTyp wasmTypeInfo
			var off uint32
			if ex.Field == "key" {
				fieldTyp = wasmTypeInfo{kind: recT.keyKind, name: recT.keyName}
				off = 0
			} else {
				fieldTyp = wasmTypeInfo{kind: recT.elemKind, name: recT.name}
				off = 8
			}
			switch fieldTyp.wasmStorageType() {
			case wasmF64:
				c.memOp(opF64Load, 3, off)
			case wasmI64:
				c.memOp(opI64Load, 3, off)
			default:
				c.memOp(opI32Load, 2, off)
			}
			return nil
		}
		if recT.kind == wkGridCell {
			if err := wc.emitExpr(c, ex.Target, recT); err != nil {
				return err
			}
			switch ex.Field {
			case "x":
				c.memOp(opF64Load, 3, 0)
			case "y":
				c.memOp(opF64Load, 3, 8)
			case "value":
				innerName := recT.name
				if strings.HasPrefix(innerName, "grid_cell<") && strings.HasSuffix(innerName, ">") {
					innerName = innerName[10 : len(innerName)-1]
				}
				ek := wc.typeKindForName(innerName)
				valT := wasmTypeInfo{kind: ek, name: innerName}
				switch valT.wasmStorageType() {
				case wasmF64:
					c.memOp(opF64Load, 3, 16)
				case wasmI64:
					c.memOp(opI64Load, 3, 16)
				default:
					c.memOp(opI32Load, 2, 16)
				}
			default:
				return fmt.Errorf("wasm: unknown grid_cell field '.%s'", ex.Field)
			}
			return nil
		}
		lay := wc.records[recT.name]
		if lay == nil {
			return fmt.Errorf("wasm: unknown record type %q for field '.%s'", recT.name, ex.Field)
		}
		rf, ok := lay.byName[ex.Field]
		if !ok {
			return fmt.Errorf("wasm: unknown field '%s.%s'", recT.name, ex.Field)
		}
		if err := wc.emitExpr(c, ex.Target, recT); err != nil {
			return err
		}
		switch rf.typ.wasmStorageType() {
		case wasmF64:
			c.memOp(opF64Load, 3, rf.offset)
		case wasmI64:
			c.memOp(opI64Load, 3, rf.offset)
		default:
			c.memOp(opI32Load, 2, rf.offset)
		}
		return nil

	case *WithExpr:
		baseT := wc.inferExprTypeWithEnv(ex.Base, wc.curEnvTypes(), "")
		lay := wc.records[baseT.name]
		if lay == nil {
			return fmt.Errorf("wasm: unknown record %q in 'with'", baseT.name)
		}
		srcTmp := wc.allocLocal(wasmI32)
		dstTmp := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Base, baseT); err != nil {
			return err
		}
		c.localSet(srcTmp)
		c.i32Const(int32(lay.size))
		c.call(wc.rt.fnAlloc)
		c.localTee(dstTmp)
		c.localGet(srcTmp)
		c.i32Const(int32(lay.size))
		c.call(wc.rt.fnMemcpy)
		for _, upd := range ex.Updates {
			rf, ok := lay.byName[upd.Name]
			if !ok {
				continue
			}
			c.localGet(dstTmp)
			if err := wc.emitValueForField(c, upd.Value, rf.typ); err != nil {
				return err
			}
			switch rf.typ.wasmStorageType() {
			case wasmF64:
				c.memOp(opF64Store, 3, rf.offset)
			case wasmI64:
				c.memOp(opI64Store, 3, rf.offset)
			default:
				c.memOp(opI32Store, 2, rf.offset)
			}
			wc.emitValidateRecordField(c, lay.name, dstTmp, rf)
		}
		c.localGet(dstTmp)
		return nil

	case *SequenceExpr:
		capN := max(4, len(ex.Elements))
		c.i32Const(int32(capN))
		c.call(wc.rt.fnListNew)
		listTmp := wc.allocLocal(wasmI32)
		c.localSet(listTmp)
		var elemT wasmTypeInfo
		if len(ex.Elements) > 0 {
			elemT = wc.inferExprTypeWithEnv(ex.Elements[0], wc.curEnvTypes(), "")
		}
		for _, el := range ex.Elements {
			c.localGet(listTmp)
			if err := wc.emitExprAsI64(c, el, elemT); err != nil {
				return err
			}
			if ex.ContainerKind() == "set" {
				c.i32Const(setElemMode(elemT.kind))
				c.i32Const(wc.encodeRecordEqDesc(elemT))
				c.call(wc.rt.fnSetInclude)
			} else {
				c.call(wc.rt.fnListPush)
			}
			c.localSet(listTmp)
		}
		c.localGet(listTmp)
		return nil

	case *TypedSequenceExpr:
		capN := max(4, len(ex.Rows))
		c.i32Const(int32(capN))
		c.call(wc.rt.fnListNew)
		listTmp := wc.allocLocal(wasmI32)
		c.localSet(listTmp)
		lay := wc.records[ex.ElemType]
		for _, row := range ex.Rows {
			c.localGet(listTmp)
			if lay != nil {
				if err := wc.emitDefaultRecord(c, lay); err != nil {
					return err
				}
				recTmp := wc.allocLocal(wasmI32)
				c.localSet(recTmp)
				for _, u := range row {
					if rf, ok := lay.byName[u.Name]; ok {
						c.localGet(recTmp)
						if err := wc.emitValueForField(c, u.Value, rf.typ); err != nil {
							return err
						}
						switch rf.typ.wasmStorageType() {
						case wasmF64:
							c.memOp(opF64Store, 3, rf.offset)
						case wasmI64:
							c.memOp(opI64Store, 3, rf.offset)
						default:
							c.memOp(opI32Store, 2, rf.offset)
						}
						wc.emitValidateRecordField(c, lay.name, recTmp, rf)
					}
				}
				c.localGet(recTmp)
				c.op(opI64ExtendI32U)
			} else {
				c.i64Const(0)
			}
			if ex.ContainerKind() == "set" {
				c.i32Const(2)
				c.i32Const(wc.encodeRecordEqDesc(wasmTypeInfo{kind: wkRec, name: ex.ElemType}))
				c.call(wc.rt.fnSetInclude)
			} else {
				c.call(wc.rt.fnListPush)
			}
			c.localSet(listTmp)
		}
		c.localGet(listTmp)
		return nil

	case *MapExpr:
		c.call(wc.rt.fnMapNew)
		mapTmp := wc.allocLocal(wasmI32)
		c.localSet(mapTmp)
		keyName := ex.KeyType
		if keyName == "" {
			keyName = "text"
		}
		valName := ex.ValType
		if valName == "" {
			valName = "text"
		}
		kT := wasmTypeInfo{kind: wc.typeKindForName(keyName), name: keyName}
		vT := wasmTypeInfo{kind: wc.typeKindForName(valName), name: valName}
		isTextKey := int32(0)
		if kT.kind == wkText {
			isTextKey = 1
		}
		for _, ent := range ex.Entries {
			c.localGet(mapTmp)
			if err := wc.emitExprAsI64(c, ent.Key, kT); err != nil {
				return err
			}
			if err := wc.emitExprAsI64(c, ent.Value, vT); err != nil {
				return err
			}
			c.i32Const(isTextKey)
			c.call(wc.rt.fnMapInsert)
			c.localSet(mapTmp)
		}
		c.localGet(mapTmp)
		return nil

	case *GridExpr:
		if ex.WidthExpr != nil {
			wL := wc.allocLocal(wasmF64)
			hL := wc.allocLocal(wasmF64)
			if err := wc.emitExpr(c, ex.WidthExpr, wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			c.localSet(wL)
			if err := wc.emitExpr(c, ex.HeightExpr, wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			c.localSet(hL)
			ft := wc.inferExprTypeWithEnv(ex.FillExpr, wc.curEnvTypes(), "")
			if ft.kind == wkRec {
				if lay := wc.records[ft.name]; lay != nil {
					protoL := wc.allocLocal(wasmI32)
					if err := wc.emitExpr(c, ex.FillExpr, ft); err != nil {
						return err
					}
					c.localSet(protoL)
					gridL := wc.allocLocal(wasmI32)
					c.localGet(wL)
					c.localGet(hL)
					c.i64Const(0)
					c.call(wc.rt.fnGridNew)
					c.localSet(gridL)
					dataL := wc.allocLocal(wasmI32)
					c.localGet(gridL)
					c.memOp(opI32Load, 2, 0)
					c.localSet(dataL)
					totalL := wc.allocLocal(wasmI32)
					c.localGet(gridL)
					c.memOp(opI32Load, 2, 4)
					c.localGet(gridL)
					c.memOp(opI32Load, 2, 8)
					c.op(opI32Mul)
					c.localSet(totalL)
					iL := wc.allocLocal(wasmI32)
					cellL := wc.allocLocal(wasmI32)
					c.i32Const(0)
					c.localSet(iL)
					c.block(wasmBlockVoid)
					c.loop(wasmBlockVoid)
					c.localGet(iL)
					c.localGet(totalL)
					c.op(opI32GeS)
					c.brIf(1)
					c.i32Const(int32(lay.size))
					c.call(wc.rt.fnAlloc)
					c.localTee(cellL)
					c.localGet(protoL)
					c.i32Const(int32(lay.size))
					c.call(wc.rt.fnMemcpy)
					c.localGet(dataL)
					c.localGet(iL)
					c.i32Const(8)
					c.op(opI32Mul)
					c.op(opI32Add)
					c.localGet(cellL)
					c.op(opI64ExtendI32U)
					c.memOp(opI64Store, 3, 0)
					c.localGet(iL)
					c.i32Const(1)
					c.op(opI32Add)
					c.localSet(iL)
					c.br(0)
					c.op(opEnd)
					c.op(opEnd)
					c.localGet(gridL)
					return nil
				}
			}
			c.localGet(wL)
			c.localGet(hL)
			if err := wc.emitExprAsI64(c, ex.FillExpr, ft); err != nil {
				return err
			}
			c.call(wc.rt.fnGridNew)
			return nil
		}
		rows := len(ex.Rows)
		cols := 0
		if rows > 0 {
			cols = len(ex.Rows[0])
		}
		c.i32Const(int32(cols))
		c.i32Const(int32(rows))
		c.call(wc.rt.fnGridAlloc)
		gridL := wc.allocLocal(wasmI32)
		c.localTee(gridL)
		c.memOp(opI32Load, 2, 0)
		dataL := wc.allocLocal(wasmI32)
		c.localSet(dataL)
		var elemT wasmTypeInfo
		if ex.ElemType != "" {
			elemT = wasmTypeInfo{kind: wc.typeKindForName(ex.ElemType), name: ex.ElemType}
		} else if rows > 0 && cols > 0 {
			elemT = wc.inferExprTypeWithEnv(ex.Rows[0][0], wc.curEnvTypes(), "")
		}
		for y, row := range ex.Rows {
			for x, cellExpr := range row {
				idx := y*cols + x
				c.localGet(dataL)
				if idx > 0 {
					c.i32Const(int32(idx * 8))
					c.op(opI32Add)
				}
				if err := wc.emitExprAsI64(c, cellExpr, elemT); err != nil {
					return err
				}
				c.memOp(opI64Store, 3, 0)
			}
		}
		c.localGet(gridL)
		return nil

	case *LookupExpr:
		return wc.emitLookupExpr(c, ex, targetType, -1)

	case *WhereExpr:
		lt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
		if lt.kind == wkMap {
			srcMap := wc.allocLocal(wasmI32)
			if err := wc.emitExpr(c, ex.Target, lt); err != nil {
				return err
			}
			c.localTee(srcMap)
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
			c.localGet(srcMap)
			c.memOp(opI32Load, 2, 4)
			c.memOp(opI32Load, 2, 0)
			c.localSet(valsDataL)

			outList := wc.allocLocal(wasmI32)
			c.i32Const(4)
			c.call(wc.rt.fnListNew)
			c.localSet(outList)

			kType := wasmTypeInfo{kind: lt.keyKind, name: lt.keyName}
			if kType.kind == wkVoid {
				kType = wasmTypeInfo{kind: wkText}
			}
			vType := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
			if vType.kind == wkVoid {
				vType = wasmTypeInfo{kind: wkText}
			}
			keySlot, valSlot, idxSlot, restoreIt := wc.pushLoopMapItVars(kType, vType)
			defer restoreIt()

			iL := wc.allocLocal(wasmI32)
			keyRawL := wc.allocLocal(wasmI64)
			valRawL := wc.allocLocal(wasmI64)
			c.i32Const(0)
			c.localSet(iL)
			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(lenL)
			c.op(opI32GeS)
			c.brIf(1)

			c.localGet(iL)
			c.i32Const(1)
			c.op(opI32Add)
			c.op(opF64ConvertI32S)
			wc.emitSetVar(c, idxSlot)

			c.localGet(keysDataL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			c.localTee(keyRawL)
			switch kType.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			wc.emitSetVar(c, keySlot)

			c.localGet(valsDataL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			c.localTee(valRawL)
			switch vType.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			wc.emitSetVar(c, valSlot)

			c.i32Const(1)
			condLocal := wc.allocLocal(wasmI32)
			c.localSet(condLocal)
			for _, cond := range ex.Conditions {
				c.localGet(condLocal)
				c.ifOp(wasmBlockVoid)
				if err := wc.emitExpr(c, cond, wasmTypeInfo{kind: wkCond}); err != nil {
					return err
				}
				c.localSet(condLocal)
				c.op(opEnd)
			}
			c.localGet(condLocal)
			c.ifOp(wasmBlockVoid)
			entryPtr := wc.allocLocal(wasmI32)
			c.i32Const(16)
			c.call(wc.rt.fnAlloc)
			c.localTee(entryPtr)
			c.localGet(keyRawL)
			c.memOp(opI64Store, 3, 0)
			c.localGet(entryPtr)
			c.localGet(valRawL)
			c.memOp(opI64Store, 3, 8)
			c.localGet(outList)
			c.localGet(entryPtr)
			c.op(opI64ExtendI32U)
			c.call(wc.rt.fnListPush)
			c.localSet(outList)
			c.op(opEnd)

			c.localGet(iL)
			c.i32Const(1)
			c.op(opI32Add)
			c.localSet(iL)
			c.br(0)
			c.op(opEnd)
			c.op(opEnd)

			c.localGet(outList)
			return nil
		}
		if lt.kind == wkGrid {
			srcGrid := wc.allocLocal(wasmI32)
			if err := wc.emitExpr(c, ex.Target, lt); err != nil {
				return err
			}
			c.localTee(srcGrid)
			c.memOp(opI32Load, 2, 4)
			wL := wc.allocLocal(wasmI32)
			c.localSet(wL)
			c.localGet(srcGrid)
			c.memOp(opI32Load, 2, 8)
			hL := wc.allocLocal(wasmI32)
			c.localSet(hL)
			dataL := wc.allocLocal(wasmI32)
			c.localGet(srcGrid)
			c.memOp(opI32Load, 2, 0)
			c.localSet(dataL)
			totalL := wc.allocLocal(wasmI32)
			c.localGet(wL)
			c.localGet(hL)
			c.op(opI32Mul)
			c.localSet(totalL)

			outList := wc.allocLocal(wasmI32)
			c.i32Const(4)
			c.call(wc.rt.fnListNew)
			c.localSet(outList)

			elemType := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
			if elemType.kind == wkVoid {
				elemType.kind = wkNum
			}
			xSlot, ySlot, valSlot, idxSlot, restoreIt := wc.pushLoopGridItVars(elemType)
			defer restoreIt()

			iL := wc.allocLocal(wasmI32)
			xL := wc.allocLocal(wasmI32)
			yL := wc.allocLocal(wasmI32)
			valI64 := wc.allocLocal(wasmI64)
			cellPtr := wc.allocLocal(wasmI32)
			c.i32Const(0)
			c.localSet(iL)
			c.i32Const(1)
			c.localSet(xL)
			c.i32Const(1)
			c.localSet(yL)

			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(totalL)
			c.op(opI32GeS)
			c.brIf(1)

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

			c.localGet(dataL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			c.localTee(valI64)
			switch elemType.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			wc.emitSetVar(c, valSlot)

			c.i32Const(1)
			for _, cond := range ex.Conditions {
				if err := wc.emitExpr(c, cond, wasmTypeInfo{kind: wkCond}); err != nil {
					return err
				}
				c.op(opI32And)
			}
			c.ifOp(wasmBlockVoid)
			c.i32Const(24)
			c.call(wc.rt.fnAlloc)
			c.localTee(cellPtr)
			c.localGet(xL)
			c.op(opF64ConvertI32S)
			c.memOp(opF64Store, 3, 0)
			c.localGet(cellPtr)
			c.localGet(yL)
			c.op(opF64ConvertI32S)
			c.memOp(opF64Store, 3, 8)
			c.localGet(cellPtr)
			c.localGet(valI64)
			c.memOp(opI64Store, 3, 16)
			c.localGet(outList)
			c.localGet(cellPtr)
			c.op(opI64ExtendI32U)
			c.call(wc.rt.fnListPush)
			c.localSet(outList)
			c.op(opEnd)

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
			c.localGet(outList)
			return nil
		}
		srcList := wc.allocLocal(wasmI32)
		outList := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Target, lt); err != nil {
			return err
		}
		c.localTee(srcList)
		c.memOp(opI32Load, 2, 4)
		nLocal := wc.allocLocal(wasmI32)
		c.localSet(nLocal)
		c.i32Const(4)
		c.call(wc.rt.fnListNew)
		c.localSet(outList)

		dataLocal := wc.allocLocal(wasmI32)
		c.localGet(srcList)
		c.memOp(opI32Load, 2, 0)
		c.localSet(dataLocal)

		elemType := wc.listElemWasmType(lt)
		itSlot, idxSlot, restoreIt := wc.pushLoopItVars(elemType)
		defer restoreIt()

		iLocal := wc.allocLocal(wasmI32)
		elI64 := wc.allocLocal(wasmI64)
		c.i32Const(0)
		c.localSet(iLocal)
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iLocal)
		c.localGet(nLocal)
		c.op(opI32GeS)
		c.brIf(1)

		c.localGet(iLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.op(opF64ConvertI32S)
		wc.emitSetVar(c, idxSlot)

		c.localGet(dataLocal)
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.localTee(elI64)
		switch elemType.wasmStorageType() {
		case wasmF64:
			c.op(opF64ReinterpretI64)
		case wasmI32:
			c.op(opI32WrapI64)
		}
		wc.emitSetVar(c, itSlot)

		c.i32Const(1)
		for _, cond := range ex.Conditions {
			if err := wc.emitExpr(c, cond, wasmTypeInfo{kind: wkCond}); err != nil {
				return err
			}
			c.op(opI32And)
		}
		c.ifOp(wasmBlockVoid)
		c.localGet(outList)
		c.localGet(elI64)
		c.call(wc.rt.fnListPush)
		c.localSet(outList)
		c.op(opEnd)

		c.localGet(iLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(iLocal)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)
		c.localGet(outList)
		return nil

	case *ProjectExpr:
		lt := wc.inferExprTypeWithEnv(ex.Source, wc.curEnvTypes(), "")
		if lt.kind == wkMap {
			srcMap := wc.allocLocal(wasmI32)
			if err := wc.emitExpr(c, ex.Source, lt); err != nil {
				return err
			}
			c.localTee(srcMap)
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
			c.localGet(srcMap)
			c.memOp(opI32Load, 2, 4)
			c.memOp(opI32Load, 2, 0)
			c.localSet(valsDataL)

			outList := wc.allocLocal(wasmI32)
			c.i32Const(4)
			c.call(wc.rt.fnListNew)
			c.localSet(outList)

			kType := wasmTypeInfo{kind: lt.keyKind, name: lt.keyName}
			if kType.kind == wkVoid {
				kType = wasmTypeInfo{kind: wkText}
			}
			vType := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
			if vType.kind == wkVoid {
				vType = wasmTypeInfo{kind: wkText}
			}
			keySlot, valSlot, idxSlot, restoreIt := wc.pushLoopMapItVars(kType, vType)
			defer restoreIt()

			projEnv := wc.curEnvTypes()
			projEnv["it"] = wasmTypeInfo{kind: wkMapEntry, name: lt.name, elemKind: lt.elemKind, keyKind: lt.keyKind, keyName: lt.keyName}
			projEnv["it.index"] = wasmTypeInfo{kind: wkNum}
			bodyType := wc.inferExprTypeWithEnv(ex.Body, projEnv, "")
			if bodyType.kind == wkVoid {
				bodyType.kind = wkNum
			}

			iL := wc.allocLocal(wasmI32)
			c.i32Const(0)
			c.localSet(iL)
			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(lenL)
			c.op(opI32GeS)
			c.brIf(1)

			c.localGet(iL)
			c.i32Const(1)
			c.op(opI32Add)
			c.op(opF64ConvertI32S)
			wc.emitSetVar(c, idxSlot)

			c.localGet(keysDataL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			switch kType.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			wc.emitSetVar(c, keySlot)

			c.localGet(valsDataL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			switch vType.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			wc.emitSetVar(c, valSlot)

			c.localGet(outList)
			if err := wc.emitExprAsI64(c, ex.Body, bodyType); err != nil {
				return err
			}
			c.call(wc.rt.fnListPush)
			c.localSet(outList)

			c.localGet(iL)
			c.i32Const(1)
			c.op(opI32Add)
			c.localSet(iL)
			c.br(0)
			c.op(opEnd)
			c.op(opEnd)

			c.localGet(outList)
			return nil
		}
		if lt.kind == wkGrid {
			srcGrid := wc.allocLocal(wasmI32)
			if err := wc.emitExpr(c, ex.Source, lt); err != nil {
				return err
			}
			c.localTee(srcGrid)
			c.memOp(opI32Load, 2, 4)
			wL := wc.allocLocal(wasmI32)
			c.localSet(wL)
			c.localGet(srcGrid)
			c.memOp(opI32Load, 2, 8)
			hL := wc.allocLocal(wasmI32)
			c.localSet(hL)
			srcData := wc.allocLocal(wasmI32)
			c.localGet(srcGrid)
			c.memOp(opI32Load, 2, 0)
			c.localSet(srcData)
			totalL := wc.allocLocal(wasmI32)
			c.localGet(wL)
			c.localGet(hL)
			c.op(opI32Mul)
			c.localSet(totalL)

			outGrid := wc.allocLocal(wasmI32)
			c.localGet(wL)
			c.localGet(hL)
			c.call(wc.rt.fnGridAlloc)
			c.localTee(outGrid)
			c.memOp(opI32Load, 2, 0)
			outData := wc.allocLocal(wasmI32)
			c.localSet(outData)

			srcElem := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
			if srcElem.kind == wkVoid {
				srcElem.kind = wkNum
			}
			xSlot, ySlot, valSlot, idxSlot, restoreIt := wc.pushLoopGridItVars(srcElem)
			defer restoreIt()

			dstElem := wc.inferExprTypeWithEnv(ex.Body, wc.curEnvTypes(), "")
			if dstElem.kind == wkVoid {
				dstElem.kind = wkNum
			}

			iL := wc.allocLocal(wasmI32)
			xL := wc.allocLocal(wasmI32)
			yL := wc.allocLocal(wasmI32)
			c.i32Const(0)
			c.localSet(iL)
			c.i32Const(1)
			c.localSet(xL)
			c.i32Const(1)
			c.localSet(yL)

			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(totalL)
			c.op(opI32GeS)
			c.brIf(1)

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

			c.localGet(srcData)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			switch srcElem.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			wc.emitSetVar(c, valSlot)

			c.localGet(outData)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			if err := wc.emitExpr(c, ex.Body, dstElem); err != nil {
				return err
			}
			switch dstElem.wasmStorageType() {
			case wasmF64:
				c.op(opI64ReinterpretF64)
			case wasmI32:
				c.op(opI64ExtendI32U)
			}
			c.memOp(opI64Store, 3, 0)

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
			c.localGet(outGrid)
			return nil
		}
		srcList := wc.allocLocal(wasmI32)
		outList := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Source, lt); err != nil {
			return err
		}
		c.localTee(srcList)
		c.memOp(opI32Load, 2, 4)
		nLocal := wc.allocLocal(wasmI32)
		c.localSet(nLocal)
		c.i32Const(4)
		c.call(wc.rt.fnListNew)
		c.localSet(outList)

		dataLocal := wc.allocLocal(wasmI32)
		c.localGet(srcList)
		c.memOp(opI32Load, 2, 0)
		c.localSet(dataLocal)

		srcElem := wc.listElemWasmType(lt)
		if lt.elemKind == wkList && strings.HasPrefix(lt.name, "list<") && strings.HasSuffix(lt.name, ">") {
			inner := lt.name[5 : len(lt.name)-1]
			srcElem = wasmTypeInfo{kind: wkList, name: inner, elemKind: wc.typeKindForName(inner)}
		}
		if srcElem.kind == wkVoid {
			srcElem.kind = wkNum
		}
		itSlot, idxSlot, restoreIt := wc.pushLoopItVars(srcElem)
		defer restoreIt()

		dstElem := wc.inferExprTypeWithEnv(ex.Body, wc.curEnvTypes(), "")
		if dstElem.kind == wkVoid {
			dstElem.kind = wkNum
		}

		iLocal := wc.allocLocal(wasmI32)
		c.i32Const(0)
		c.localSet(iLocal)
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iLocal)
		c.localGet(nLocal)
		c.op(opI32GeS)
		c.brIf(1)

		c.localGet(iLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.op(opF64ConvertI32S)
		wc.emitSetVar(c, idxSlot)

		c.localGet(dataLocal)
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		switch srcElem.wasmStorageType() {
		case wasmF64:
			c.op(opF64ReinterpretI64)
		case wasmI32:
			c.op(opI32WrapI64)
		}
		wc.emitSetVar(c, itSlot)

		c.localGet(outList)
		if err := wc.emitExpr(c, ex.Body, dstElem); err != nil {
			return err
		}
		switch dstElem.wasmStorageType() {
		case wasmF64:
			c.op(opI64ReinterpretF64)
		case wasmI32:
			c.op(opI64ExtendI32U)
		}
		c.call(wc.rt.fnListPush)
		c.localSet(outList)

		c.localGet(iLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(iLocal)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)
		c.localGet(outList)
		return nil

	case *QuantifierExpr:
		lt := wc.inferExprTypeWithEnv(ex.Source, wc.curEnvTypes(), "")
		if lt.kind == wkMap {
			srcMap := wc.allocLocal(wasmI32)
			if err := wc.emitExpr(c, ex.Source, lt); err != nil {
				return err
			}
			c.localTee(srcMap)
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
			c.localGet(srcMap)
			c.memOp(opI32Load, 2, 4)
			c.memOp(opI32Load, 2, 0)
			c.localSet(valsDataL)

			resLocal := wc.allocLocal(wasmI32)
			if ex.Kind == "none" {
				c.i32Const(1)
			} else {
				c.i32Const(0)
			}
			c.localSet(resLocal)

			kType := wasmTypeInfo{kind: lt.keyKind, name: lt.keyName}
			if kType.kind == wkVoid {
				kType = wasmTypeInfo{kind: wkText}
			}
			vType := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
			if vType.kind == wkVoid {
				vType = wasmTypeInfo{kind: wkText}
			}
			keySlot, valSlot, idxSlot, restoreIt := wc.pushLoopMapItVars(kType, vType)
			defer restoreIt()

			iL := wc.allocLocal(wasmI32)
			c.i32Const(0)
			c.localSet(iL)
			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(lenL)
			c.op(opI32GeS)
			c.brIf(1)

			c.localGet(iL)
			c.i32Const(1)
			c.op(opI32Add)
			c.op(opF64ConvertI32S)
			wc.emitSetVar(c, idxSlot)

			c.localGet(keysDataL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			switch kType.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			wc.emitSetVar(c, keySlot)

			c.localGet(valsDataL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			switch vType.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			wc.emitSetVar(c, valSlot)

			if err := wc.emitExpr(c, ex.Cond, wasmTypeInfo{kind: wkCond}); err != nil {
				return err
			}
			c.ifOp(wasmBlockVoid)
			if ex.Kind == "none" {
				c.i32Const(0)
			} else {
				c.i32Const(1)
			}
			c.localSet(resLocal)
			c.br(2)
			c.op(opEnd)

			c.localGet(iL)
			c.i32Const(1)
			c.op(opI32Add)
			c.localSet(iL)
			c.br(0)
			c.op(opEnd)
			c.op(opEnd)
			c.localGet(resLocal)
			return nil
		}
		if lt.kind == wkGrid {
			srcGrid := wc.allocLocal(wasmI32)
			if err := wc.emitExpr(c, ex.Source, lt); err != nil {
				return err
			}
			c.localTee(srcGrid)
			c.memOp(opI32Load, 2, 4)
			wL := wc.allocLocal(wasmI32)
			c.localSet(wL)
			c.localGet(srcGrid)
			c.memOp(opI32Load, 2, 8)
			hL := wc.allocLocal(wasmI32)
			c.localSet(hL)
			dataL := wc.allocLocal(wasmI32)
			c.localGet(srcGrid)
			c.memOp(opI32Load, 2, 0)
			c.localSet(dataL)
			totalL := wc.allocLocal(wasmI32)
			c.localGet(wL)
			c.localGet(hL)
			c.op(opI32Mul)
			c.localSet(totalL)

			resLocal := wc.allocLocal(wasmI32)
			if ex.Kind == "none" {
				c.i32Const(1)
			} else {
				c.i32Const(0)
			}
			c.localSet(resLocal)

			srcElem := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
			if srcElem.kind == wkVoid {
				srcElem.kind = wkNum
			}
			xSlot, ySlot, valSlot, idxSlot, restoreIt := wc.pushLoopGridItVars(srcElem)
			defer restoreIt()

			iL := wc.allocLocal(wasmI32)
			xL := wc.allocLocal(wasmI32)
			yL := wc.allocLocal(wasmI32)
			c.i32Const(0)
			c.localSet(iL)
			c.i32Const(1)
			c.localSet(xL)
			c.i32Const(1)
			c.localSet(yL)

			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(totalL)
			c.op(opI32GeS)
			c.brIf(1)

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

			c.localGet(dataL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			switch srcElem.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			wc.emitSetVar(c, valSlot)

			if err := wc.emitExpr(c, ex.Cond, wasmTypeInfo{kind: wkCond}); err != nil {
				return err
			}
			c.ifOp(wasmBlockVoid)
			if ex.Kind == "none" {
				c.i32Const(0)
			} else {
				c.i32Const(1)
			}
			c.localSet(resLocal)
			c.br(2)
			c.op(opEnd)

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
			c.localGet(resLocal)
			return nil
		}
		srcList := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Source, lt); err != nil {
			return err
		}
		c.localTee(srcList)
		c.memOp(opI32Load, 2, 4)
		nLocal := wc.allocLocal(wasmI32)
		c.localSet(nLocal)
		dataLocal := wc.allocLocal(wasmI32)
		c.localGet(srcList)
		c.memOp(opI32Load, 2, 0)
		c.localSet(dataLocal)

		resLocal := wc.allocLocal(wasmI32)
		if ex.Kind == "none" {
			c.i32Const(1)
		} else {
			c.i32Const(0)
		}
		c.localSet(resLocal)

		srcElem := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
		if srcElem.kind == wkVoid {
			srcElem.kind = wkNum
		}
		itSlot, idxSlot, restoreIt := wc.pushLoopItVars(srcElem)
		defer restoreIt()

		iLocal := wc.allocLocal(wasmI32)
		c.i32Const(0)
		c.localSet(iLocal)
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iLocal)
		c.localGet(nLocal)
		c.op(opI32GeS)
		c.brIf(1)

		c.localGet(iLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.op(opF64ConvertI32S)
		wc.emitSetVar(c, idxSlot)

		c.localGet(dataLocal)
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		switch srcElem.wasmStorageType() {
		case wasmF64:
			c.op(opF64ReinterpretI64)
		case wasmI32:
			c.op(opI32WrapI64)
		}
		wc.emitSetVar(c, itSlot)

		if err := wc.emitExpr(c, ex.Cond, wasmTypeInfo{kind: wkCond}); err != nil {
			return err
		}
		c.ifOp(wasmBlockVoid)
		if ex.Kind == "none" {
			c.i32Const(0)
		} else {
			c.i32Const(1)
		}
		c.localSet(resLocal)
		c.br(2)
		c.op(opEnd)

		c.localGet(iLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(iLocal)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)
		c.localGet(resLocal)
		return nil

	case *SwarmLoopExpr:
		return wc.emitSwarmLoopExpr(c, ex)
	case *MatchExpr:
		return wc.emitMatchExpr(c, ex, targetType)
	case *UpdateExpr:
		lt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
		if ex.Index2 != nil {
			if err := wc.emitExpr(c, ex.Target, lt); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Index, wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Index2, wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			if err := wc.emitExprAsI64(c, ex.Val, wasmTypeInfo{kind: lt.elemKind, name: lt.name}); err != nil {
				return err
			}
			c.call(wc.rt.fnGridSet)
			return nil
		}
		if ex.Index != nil {
			if lt.kind == wkMap {
				kT := wasmTypeInfo{kind: lt.keyKind, name: lt.keyName}
				if kT.kind == wkVoid {
					kT = wasmTypeInfo{kind: wkText}
				}
				vT := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
				if vT.kind == wkVoid {
					vT = wasmTypeInfo{kind: wkText}
				}
				isTextKey := int32(0)
				if kT.kind == wkText {
					isTextKey = 1
				}
				if err := wc.emitExpr(c, ex.Target, lt); err != nil {
					return err
				}
				if err := wc.emitExprAsI64(c, ex.Index, kT); err != nil {
					return err
				}
				if err := wc.emitExprAsI64(c, ex.Val, vT); err != nil {
					return err
				}
				c.i32Const(isTextKey)
				c.call(wc.rt.fnMapUpdate)
				return nil
			}
			if err := wc.emitExpr(c, ex.Target, lt); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Index, wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			if err := wc.emitExprAsI64(c, ex.Val, wasmTypeInfo{kind: lt.elemKind, name: lt.name}); err != nil {
				return err
			}
			c.call(wc.rt.fnListSet)
			return nil
		}
		lay := wc.records[lt.name]
		if lay == nil {
			return fmt.Errorf("wasm: unknown record %q in 'update'", lt.name)
		}
		srcList := wc.allocLocal(wasmI32)
		outList := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Target, lt); err != nil {
			return err
		}
		c.localTee(srcList)
		c.memOp(opI32Load, 2, 4)
		nLocal := wc.allocLocal(wasmI32)
		c.localSet(nLocal)
		c.i32Const(4)
		c.call(wc.rt.fnListNew)
		c.localSet(outList)

		dataLocal := wc.allocLocal(wasmI32)
		c.localGet(srcList)
		c.memOp(opI32Load, 2, 0)
		c.localSet(dataLocal)

		elemType := wasmTypeInfo{kind: wkRec, name: lt.name}
		itSlot, idxSlot, restoreIt := wc.pushLoopItVars(elemType)
		defer restoreIt()

		iLocal := wc.allocLocal(wasmI32)
		elI64 := wc.allocLocal(wasmI64)
		elI32 := wc.allocLocal(wasmI32)
		dstTmp := wc.allocLocal(wasmI32)

		c.i32Const(0)
		c.localSet(iLocal)
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iLocal)
		c.localGet(nLocal)
		c.op(opI32GeS)
		c.brIf(1)

		c.localGet(iLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.op(opF64ConvertI32S)
		wc.emitSetVar(c, idxSlot)

		c.localGet(dataLocal)
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.localTee(elI64)
		c.op(opI32WrapI64)
		c.localTee(elI32)
		wc.emitSetVar(c, itSlot)

		emitCloneAndUpdate := func() error {
			c.i32Const(int32(lay.size))
			c.call(wc.rt.fnAlloc)
			c.localTee(dstTmp)
			c.localGet(elI32)
			c.i32Const(int32(lay.size))
			c.call(wc.rt.fnMemcpy)
			for _, u := range ex.Updates {
				rf, ok := lay.byName[u.Name]
				if !ok {
					continue
				}
				c.localGet(dstTmp)
				if err := wc.emitValueForField(c, u.Value, rf.typ); err != nil {
					return err
				}
				switch rf.typ.wasmStorageType() {
				case wasmF64:
					c.memOp(opF64Store, 3, rf.offset)
				case wasmI64:
					c.memOp(opI64Store, 3, rf.offset)
				default:
					c.memOp(opI32Store, 2, rf.offset)
				}
				wc.emitValidateRecordField(c, lay.name, dstTmp, rf)
			}
			c.localGet(dstTmp)
			c.op(opI64ExtendI32U)
			return nil
		}

		c.localGet(outList)
		if ex.Where != nil {
			if err := wc.emitExpr(c, ex.Where, wasmTypeInfo{kind: wkCond}); err != nil {
				return err
			}
			c.ifOp(wasmI64)
			if err := emitCloneAndUpdate(); err != nil {
				return err
			}
			c.op(opElse)
			c.localGet(elI64)
			c.op(opEnd)
		} else {
			if err := emitCloneAndUpdate(); err != nil {
				return err
			}
		}
		c.call(wc.rt.fnListPush)
		c.localSet(outList)

		c.localGet(iLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(iLocal)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)
		c.localGet(outList)
		return nil

	case *SortByExpr:
		lt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
		srcList := wc.allocLocal(wasmI32)
		outList := wc.allocLocal(wasmI32)
		nLocal := wc.allocLocal(wasmI32)
		srcData := wc.allocLocal(wasmI32)
		outData := wc.allocLocal(wasmI32)

		var elemType wasmTypeInfo
		if lt.kind == wkMap {
			srcMap := wc.allocLocal(wasmI32)
			if err := wc.emitExpr(c, ex.Target, lt); err != nil {
				return err
			}
			c.localTee(srcMap)
			c.memOp(opI32Load, 2, 0)
			keysListL := wc.allocLocal(wasmI32)
			c.localTee(keysListL)
			c.memOp(opI32Load, 2, 4)
			c.localTee(nLocal)
			c.call(wc.rt.fnListNew)
			c.localTee(outList)
			c.memOp(opI32Load, 2, 0)
			c.localSet(outData)
			keysDataL := wc.allocLocal(wasmI32)
			c.localGet(keysListL)
			c.memOp(opI32Load, 2, 0)
			c.localSet(keysDataL)
			valsDataL := wc.allocLocal(wasmI32)
			c.localGet(srcMap)
			c.memOp(opI32Load, 2, 4)
			c.memOp(opI32Load, 2, 0)
			c.localSet(valsDataL)

			c.localGet(outList)
			c.localGet(nLocal)
			c.memOp(opI32Store, 2, 4)
			c.localGet(outData)
			c.i32Const(8)
			c.op(opI32Sub)
			c.localGet(nLocal)
			c.memOp(opI32Store, 2, 0)

			iFill := wc.allocLocal(wasmI32)
			entryPtr := wc.allocLocal(wasmI32)
			c.i32Const(0)
			c.localSet(iFill)
			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iFill)
			c.localGet(nLocal)
			c.op(opI32GeS)
			c.brIf(1)

			c.i32Const(16)
			c.call(wc.rt.fnAlloc)
			c.localTee(entryPtr)
			c.localGet(keysDataL)
			c.localGet(iFill)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			c.memOp(opI64Store, 3, 0)

			c.localGet(entryPtr)
			c.localGet(valsDataL)
			c.localGet(iFill)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			c.memOp(opI64Store, 3, 8)

			c.localGet(outData)
			c.localGet(iFill)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.localGet(entryPtr)
			c.op(opI64ExtendI32U)
			c.memOp(opI64Store, 3, 0)

			c.localGet(iFill)
			c.i32Const(1)
			c.op(opI32Add)
			c.localSet(iFill)
			c.br(0)
			c.op(opEnd)
			c.op(opEnd)

			elemType = wasmTypeInfo{
				kind:     wkMapEntry,
				name:     lt.name,
				elemKind: wc.typeKindForName(lt.name),
				keyKind:  lt.keyKind,
				keyName:  lt.keyName,
			}
		} else {
			if err := wc.emitExpr(c, ex.Target, lt); err != nil {
				return err
			}
			c.localTee(srcList)
			c.memOp(opI32Load, 2, 4)
			c.localTee(nLocal)
			c.call(wc.rt.fnListNew)
			c.localTee(outList)
			c.memOp(opI32Load, 2, 0)
			c.localTee(outData)
			c.localGet(srcList)
			c.memOp(opI32Load, 2, 0)
			c.localTee(srcData)
			c.localGet(nLocal)
			c.i32Const(8)
			c.op(opI32Mul)
			c.call(wc.rt.fnMemcpy)
			c.localGet(outList)
			c.localGet(nLocal)
			c.memOp(opI32Store, 2, 4)
			c.localGet(outData)
			c.i32Const(8)
			c.op(opI32Sub)
			c.localGet(nLocal)
			c.memOp(opI32Store, 2, 0)

			elemType = wc.listElemWasmType(lt)
		}
		itSlot, idxSlot, restoreIt := wc.pushLoopItVars(elemType)
		defer restoreIt()

		sortKeys := ex.Keys
		if lt.kind == wkMap {
			sortKeys = make([]Expr, len(ex.Keys)+1)
			copy(sortKeys, ex.Keys)
			sortKeys[len(ex.Keys)] = &FieldExpr{Target: &IdentExpr{Name: "it"}, Field: "key"}
		}
		kCount := len(sortKeys)
		keyBufs := make([]uint32, kCount)
		keyTypes := make([]wasmTypeInfo, kCount)
		savedKeys := make([]uint32, kCount)
		for m := 0; m < kCount; m++ {
			keyBufs[m] = wc.allocLocal(wasmI32)
			savedKeys[m] = wc.allocLocal(wasmI64)
			c.localGet(nLocal)
			c.i32Const(1)
			c.op(opI32Add) // avoid 0-byte alloc
			c.i32Const(8)
			c.op(opI32Mul)
			c.call(wc.rt.fnAlloc)
			c.localSet(keyBufs[m])
		}

		// Pre-evaluate all K keys once per element.
		iLocal := wc.allocLocal(wasmI32)
		c.i32Const(0)
		c.localSet(iLocal)
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iLocal)
		c.localGet(nLocal)
		c.op(opI32GeS)
		c.brIf(1)

		c.localGet(iLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.op(opF64ConvertI32S)
		wc.emitSetVar(c, idxSlot)

		c.localGet(outData)
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		switch elemType.wasmStorageType() {
		case wasmF64:
			c.op(opF64ReinterpretI64)
		case wasmI32:
			c.op(opI32WrapI64)
		}
		wc.emitSetVar(c, itSlot)

		for m, keyExpr := range sortKeys {
			c.localGet(keyBufs[m])
			c.localGet(iLocal)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)

			var closedVars []wasmUnionVariant
			isClosedUnion := false
			if fe, isField := keyExpr.(*FieldExpr); isField {
				ft := wc.inferExprTypeWithEnv(fe.Target, wc.curEnvTypes(), "")
				if ft.kind == wkRec && ft.name != "" {
					closedVars, isClosedUnion = wc.closedLiteralUnionVariants(ft.name, fe.Field)
				} else if ft.kind == wkMapEntry && fe.Field == "key" && ft.keyName != "" {
					closedVars, isClosedUnion = wc.closedLiteralUnionVariantsByName(ft.keyName)
				} else if ft.kind == wkMapEntry && fe.Field == "value" && ft.name != "" {
					closedVars, isClosedUnion = wc.closedLiteralUnionVariantsByName(ft.name)
				}
			}

			if isClosedUnion {
				keyTypes[m] = wasmTypeInfo{kind: wkNum}
				kt := wc.inferExprTypeWithEnv(keyExpr, wc.curEnvTypes(), "")
				if kt.kind == wkText || (len(closedVars) > 0 && closedVars[0].kind == wkText) {
					valI64 := wc.allocLocal(wasmI64)
					if err := wc.emitExpr(c, keyExpr, wasmTypeInfo{kind: wkText}); err != nil {
						return err
					}
					c.localSet(valI64)
					idxF64 := wc.allocLocal(wasmF64)
					c.f64Const(0)
					c.localSet(idxF64)
					for uIdx, uv := range closedVars {
						c.localGet(valI64)
						c.i64Const(int64(wc.mod.internString(uv.lit)))
						c.call(wc.rt.fnStrEq)
						c.ifOp(wasmBlockVoid)
						c.f64Const(float64(uIdx))
						c.localSet(idxF64)
						c.op(opEnd)
					}
					c.localGet(idxF64)
					c.op(opI64ReinterpretF64)
				} else {
					valF64 := wc.allocLocal(wasmF64)
					if err := wc.emitExpr(c, keyExpr, wasmTypeInfo{kind: wkNum}); err != nil {
						return err
					}
					c.localSet(valF64)
					idxF64 := wc.allocLocal(wasmF64)
					c.f64Const(0)
					c.localSet(idxF64)
					for uIdx, uv := range closedVars {
						c.localGet(valF64)
						c.f64Const(uv.num)
						c.op(opF64Eq)
						c.ifOp(wasmBlockVoid)
						c.f64Const(float64(uIdx))
						c.localSet(idxF64)
						c.op(opEnd)
					}
					c.localGet(idxF64)
					c.op(opI64ReinterpretF64)
				}
			} else {
				kt := wc.inferExprTypeWithEnv(keyExpr, wc.curEnvTypes(), "")
				if kt.kind == wkText {
					keyTypes[m] = kt
					if err := wc.emitExpr(c, keyExpr, wasmTypeInfo{kind: wkText}); err != nil {
						return err
					}
				} else if kt.kind == wkRec || kt.kind == wkUnion {
					keyTypes[m] = kt
					if err := wc.emitExpr(c, keyExpr, kt); err != nil {
						return err
					}
					c.op(opI64ExtendI32U)
				} else {
					keyTypes[m] = wasmTypeInfo{kind: wkNum}
					if err := wc.emitExpr(c, keyExpr, wasmTypeInfo{kind: wkNum}); err != nil {
						return err
					}
					c.op(opI64ReinterpretF64)
				}
			}
			c.memOp(opI64Store, 3, 0)
		}

		c.localGet(iLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(iLocal)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)

		// Stable insertion sort on outData + keyBufs in lockstep.
		jLocal := wc.allocLocal(wasmI32)
		savedEl := wc.allocLocal(wasmI64)
		curKey := wc.allocLocal(wasmI64)
		cmpRes := wc.allocLocal(wasmI32)

		c.i32Const(1)
		c.localSet(iLocal)
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iLocal)
		c.localGet(nLocal)
		c.op(opI32GeS)
		c.brIf(1)

		c.localGet(outData)
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.localSet(savedEl)
		for m := 0; m < kCount; m++ {
			c.localGet(keyBufs[m])
			c.localGet(iLocal)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			c.localSet(savedKeys[m])
		}

		c.localGet(iLocal)
		c.i32Const(1)
		c.op(opI32Sub)
		c.localSet(jLocal)

		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(jLocal)
		c.i32Const(0)
		c.op(opI32LtS)
		c.brIf(1)

		// Multi-key comparison: set cmpRes = -1 / 0 / 1 across keys 0..K-1.
		c.i32Const(0)
		c.localSet(cmpRes)
		for m := 0; m < kCount; m++ {
			c.localGet(cmpRes)
			c.op(opI32Eqz)
			c.ifOp(wasmBlockVoid)
			c.localGet(keyBufs[m])
			c.localGet(jLocal)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			c.localSet(curKey)
			wc.emitCompareWasmI64(c, curKey, savedKeys[m], keyTypes[m], cmpRes)
			c.op(opEnd)
		}
		// If cmpRes <= 0, cur <= saved -> break inner loop (preserves stability on ties).
		c.localGet(cmpRes)
		c.i32Const(0)
		c.op(opI32LeS)
		c.brIf(1)

		// Shift element and keys from j to j+1.
		c.localGet(outData)
		c.localGet(jLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.localGet(outData)
		c.localGet(jLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.memOp(opI64Store, 3, 0)
		for m := 0; m < kCount; m++ {
			c.localGet(keyBufs[m])
			c.localGet(jLocal)
			c.i32Const(1)
			c.op(opI32Add)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.localGet(keyBufs[m])
			c.localGet(jLocal)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			c.memOp(opI64Store, 3, 0)
		}

		c.localGet(jLocal)
		c.i32Const(1)
		c.op(opI32Sub)
		c.localSet(jLocal)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)

		// Store savedEl and savedKeys at j+1.
		c.localGet(outData)
		c.localGet(jLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.localGet(savedEl)
		c.memOp(opI64Store, 3, 0)
		for m := 0; m < kCount; m++ {
			c.localGet(keyBufs[m])
			c.localGet(jLocal)
			c.i32Const(1)
			c.op(opI32Add)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.localGet(savedKeys[m])
			c.memOp(opI64Store, 3, 0)
		}

		c.localGet(iLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(iLocal)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)

		c.localGet(outList)
		return nil

	case *UnaryExpr:
		if ex.Op == "not" {
			if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkCond}); err != nil {
				return err
			}
			c.op(opI32Eqz)
			return nil
		}
		if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.op(opF64Neg)
		return nil

	case *BinaryExpr:
		return wc.emitBinaryExpr(c, ex)

	case *CastExpr:
		return wc.emitCastExpr(c, ex)

	case *BoolExpr:
		if ex.Value {
			c.i32Const(1)
		} else {
			c.i32Const(0)
		}
		return nil

	case *TypeCheckExpr:
		vt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
		if err := wc.emitExpr(c, ex.Target, vt); err != nil {
			return err
		}
		if vt.kind == wkUnion && ex.TypeName != vt.name {
			if wc.emitUnionSubTypeCheck(c, vt.name, ex.TypeName, ex.Negated) {
				return nil
			}
		}
		match := false
		switch ex.TypeName {
		case "number":
			match = vt.kind == wkNum
		case "text":
			match = vt.kind == wkText
		case "bool":
			match = vt.kind == wkCond
		case "grid":
			match = vt.kind == wkGrid
		case "sequence", "list":
			match = vt.kind == wkList
		case "set":
			match = vt.kind == wkSet
		default:
			match = vt.name == ex.TypeName
		}
		if vt.wasmStorageType() == wasmI32 && match {
			c.i32Const(0)
			c.op(opI32Ne)
		} else {
			c.op(opDrop)
			if match {
				c.i32Const(1)
			} else {
				c.i32Const(0)
			}
		}
		if ex.Negated {
			c.op(opI32Eqz)
		}
		return nil

	case *InboxExpr:
		c.i32Const(1)
		return nil

	case *CallExpr:
		return wc.emitCallExpr(c, ex)
	}
	return nil
}

func (wc *wasmCompiler) emitExprAsI64(c *wasmCodeBuf, e Expr, wt wasmTypeInfo) error {
	if wt.kind == wkVoid {
		wt = wc.inferExprTypeWithEnv(e, wc.curEnvTypes(), "")
	}
	if wt.kind == wkUnion {
		if err := wc.emitValueForField(c, e, wt); err != nil {
			return err
		}
	} else if err := wc.emitExpr(c, e, wt); err != nil {
		return err
	}
	switch wt.wasmStorageType() {
	case wasmF64:
		c.op(opI64ReinterpretF64)
	case wasmI32:
		c.op(opI64ExtendI32U)
	}
	return nil
}

func (wc *wasmCompiler) emitDefaultRecord(c *wasmCodeBuf, lay *wasmRecordLayout) error {
	c.i32Const(int32(lay.size))
	c.call(wc.rt.fnAlloc)
	tmp := wc.allocLocal(wasmI32)
	c.localSet(tmp)
	for _, rf := range lay.fields {
		c.localGet(tmp)
		if rf.def != nil && rf.def.Required {
			switch rf.typ.wasmStorageType() {
			case wasmF64:
				c.f64Const(0)
				c.memOp(opF64Store, 3, rf.offset)
			case wasmI64:
				c.i64Const(0)
				c.memOp(opI64Store, 3, rf.offset)
			default:
				c.i32Const(0)
				c.memOp(opI32Store, 2, rf.offset)
			}
			continue
		}
		if rf.typ.kind == wkUnion {
			if ul := wc.unions[rf.typ.name]; ul != nil && len(ul.variants) > 0 {
				v0 := ul.variants[0]
				boxPtr := wc.allocLocal(wasmI32)
				c.i32Const(16)
				c.call(wc.rt.fnAlloc)
				c.localTee(boxPtr)
				c.i32Const(v0.tag)
				c.memOp(opI32Store, 2, 0)
				c.localGet(boxPtr)
				switch v0.kind {
				case wkText:
					c.i64Const(int64(wc.mod.internString(v0.lit)))
				case wkNum:
					c.f64Const(v0.num)
					c.op(opI64ReinterpretF64)
				default:
					c.i64Const(0)
				}
				c.memOp(opI64Store, 3, 8)
				c.localGet(boxPtr)
				c.memOp(opI32Store, 2, rf.offset)
				continue
			}
		}
		var valExpr Expr
		if len(rf.def.Allowed) > 0 {
			valExpr = rf.def.Allowed[0]
		} else {
			valExpr = rf.def.Default
		}
		vt := wc.inferExprTypeWithEnv(valExpr, wc.curEnvTypes(), "")
		if err := wc.emitExpr(c, valExpr, rf.typ); err != nil {
			return err
		}
		if rf.typ.wasmStorageType() == wasmI64 && vt.kind == wkNum {
			c.call(wc.rt.fnF64ToText)
		}
		switch rf.typ.wasmStorageType() {
		case wasmF64:
			c.memOp(opF64Store, 3, rf.offset)
		case wasmI64:
			c.memOp(opI64Store, 3, rf.offset)
		default:
			c.memOp(opI32Store, 2, rf.offset)
		}
	}
	c.localGet(tmp)
	return nil
}

func (wc *wasmCompiler) exprAsTypeName(e Expr) (string, bool) {
	switch ex := e.(type) {
	case *IdentExpr:
		if _, isVar := wc.resolveVar(ex.Name); isVar {
			return "", false
		}
		if wc.records[ex.Name] != nil || wc.unions[ex.Name] != nil {
			return ex.Name, true
		}
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok && wc.modules[id.Name] != nil {
			qual := id.Name + "." + ex.Field
			if wc.records[qual] != nil || wc.unions[qual] != nil {
				return qual, true
			}
		}
	}
	return "", false
}

func (wc *wasmCompiler) emitBinaryExpr(c *wasmCodeBuf, ex *BinaryExpr) error {
	switch ex.Op {
	case "and":
		if err := wc.emitExpr(c, ex.Left, wasmTypeInfo{kind: wkCond}); err != nil {
			return err
		}
		c.ifOp(wasmI32)
		if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkCond}); err != nil {
			return err
		}
		c.op(opElse)
		c.i32Const(0)
		c.op(opEnd)
		return nil
	case "or":
		if err := wc.emitExpr(c, ex.Left, wasmTypeInfo{kind: wkCond}); err != nil {
			return err
		}
		c.ifOp(wasmI32)
		c.i32Const(1)
		c.op(opElse)
		if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkCond}); err != nil {
			return err
		}
		c.op(opEnd)
		return nil
	case "is", "is not", "is-not", "==", "!=":
		// In Ease, `x is MyRecord` / `x is not screen.frame_state` is parsed as BinaryExpr
		// where Right is a record/union type name rather than a runtime value.
		if typeName, isType := wc.exprAsTypeName(ex.Right); isType && (ex.Op == "is" || ex.Op == "is not" || ex.Op == "is-not") {
			lt := wc.inferExprTypeWithEnv(ex.Left, wc.curEnvTypes(), "")
			if err := wc.emitExpr(c, ex.Left, lt); err != nil {
				return err
			}
			if ul := wc.unions[typeName]; ul != nil && (lt.kind == wkNum || lt.kind == wkText) {
				valL := wc.allocLocal(lt.wasmStorageType())
				c.localSet(valL)
				wc.emitCheckUnionValue(c, valL, lt, typeName)
				if ex.Op != "is" {
					c.op(opI32Eqz)
				}
				return nil
			}
			if lt.kind == wkUnion && typeName != lt.name {
				if wc.emitUnionSubTypeCheck(c, lt.name, typeName, ex.Op != "is") {
					return nil
				}
			}
			match := lt.name == typeName
			if lt.wasmStorageType() == wasmI32 && match {
				c.i32Const(0)
				c.op(opI32Ne)
			} else {
				c.op(opDrop)
				if match {
					c.i32Const(1)
				} else {
					c.i32Const(0)
				}
			}
			if ex.Op != "is" {
				c.op(opI32Eqz)
			}
			return nil
		}
		lt := wc.inferExprTypeWithEnv(ex.Left, wc.curEnvTypes(), "")
		if lt.kind == wkUnion {
			if strR, isStr := ex.Right.(*StringExpr); isStr {
				if ul := wc.unions[lt.name]; ul != nil {
					for _, vr := range ul.variants {
						if vr.kind == wkText && !vr.isBase && !vr.isPattern && vr.lit == strR.Value {
							if err := wc.emitExpr(c, ex.Left, lt); err != nil {
								return err
							}
							c.memOp(opI32Load, 2, 0)
							c.i32Const(vr.tag)
							c.op(opI32Eq)
							if ex.Op != "is" && ex.Op != "==" {
								c.op(opI32Eqz)
							}
							return nil
						}
					}
				}
			}
			if numR, isNum := ex.Right.(*NumberExpr); isNum {
				if ul := wc.unions[lt.name]; ul != nil {
					for _, vr := range ul.variants {
						if vr.kind == wkNum && !vr.isBase && !vr.isRange && vr.num == numR.Value {
							if err := wc.emitExpr(c, ex.Left, lt); err != nil {
								return err
							}
							c.memOp(opI32Load, 2, 0)
							c.i32Const(vr.tag)
							c.op(opI32Eq)
							if ex.Op != "is" && ex.Op != "==" {
								c.op(opI32Eqz)
							}
							return nil
						}
					}
				}
			}
		}
		if lt.kind == wkGrid {
			if err := wc.emitExpr(c, ex.Left, lt); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Right, lt); err != nil {
				return err
			}
			switch lt.elemKind {
			case wkText:
				c.call(wc.rt.fnGridEqText)
			case wkNum:
				c.call(wc.rt.fnGridEqNum)
			default:
				c.call(wc.rt.fnGridEqRec)
			}
		} else if lt.kind == wkSet {
			if err := wc.emitExpr(c, ex.Left, lt); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Right, lt); err != nil {
				return err
			}
			c.i32Const(setElemMode(lt.elemKind))
			c.i32Const(wc.encodeRecordEqDesc(wasmTypeInfo{kind: lt.elemKind, name: lt.name}))
			c.call(wc.rt.fnSetEq)
		} else if lt.kind == wkText || lt.wasmStorageType() == wasmI64 {
			if err := wc.emitExpr(c, ex.Left, wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			c.call(wc.rt.fnStrEq)
		} else if lt.wasmStorageType() == wasmI32 {
			if err := wc.emitExpr(c, ex.Left, lt); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Right, lt); err != nil {
				return err
			}
			c.op(opI32Eq)
		} else {
			if err := wc.emitExpr(c, ex.Left, wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			c.op(opF64Eq)
		}
		if ex.Op != "is" && ex.Op != "==" {
			c.op(opI32Eqz)
		}
		return nil
	}

	lt := wc.inferExprTypeWithEnv(ex.Left, wc.curEnvTypes(), "")
	rt := wc.inferExprTypeWithEnv(ex.Right, wc.curEnvTypes(), "")
	if (ex.Op == "+" || ex.Op == "-" || ex.Op == "*" || ex.Op == "/" || ex.Op == "%") && (lt.kind == wkGrid || rt.kind == wkGrid) {
		return wc.emitGridBinaryExpr(c, ex, lt, rt)
	}
	if (ex.Op == "+" || ex.Op == "-" || ex.Op == "*" || ex.Op == "/" || ex.Op == "%") && (lt.kind == wkList || rt.kind == wkList) {
		return wc.emitVectorBinaryExpr(c, ex, lt, rt)
	}
	if ex.Op == "+" && lt.kind == wkText {
		if err := wc.emitExpr(c, ex.Left, lt); err != nil {
			return err
		}
		if err := wc.emitExpr(c, ex.Right, lt); err != nil {
			return err
		}
		c.call(wc.rt.fnStrConcat)
		return nil
	}

	if err := wc.emitExpr(c, ex.Left, wasmTypeInfo{kind: wkNum}); err != nil {
		return err
	}
	if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkNum}); err != nil {
		return err
	}
	switch ex.Op {
	case "+":
		c.op(opF64Add)
	case "-":
		c.op(opF64Sub)
	case "*":
		c.op(opF64Mul)
	case "/":
		c.op(opF64Div)
	case "%":
		// WASM 1.0 has no f64.rem: a - f64.trunc(a / b) * b
		bTmp := wc.allocLocal(wasmF64)
		aTmp := wc.allocLocal(wasmF64)
		c.localSet(bTmp)
		c.localSet(aTmp)
		c.localGet(aTmp)
		c.localGet(aTmp)
		c.localGet(bTmp)
		c.op(opF64Div)
		c.op(opF64Trunc)
		c.localGet(bTmp)
		c.op(opF64Mul)
		c.op(opF64Sub)
	case "<":
		c.op(opF64Lt)
	case "<=":
		c.op(opF64Le)
	case ">":
		c.op(opF64Gt)
	case ">=":
		c.op(opF64Ge)
	}
	return nil
}

func (wc *wasmCompiler) emitVectorBinaryExpr(c *wasmCodeBuf, ex *BinaryExpr, lt, rt wasmTypeInfo) error {
	leftIsList := lt.kind == wkList
	rightIsList := rt.kind == wkList

	var leftListL, leftDataL, rightListL, rightDataL, nLocal uint32
	var leftNumL, rightNumL uint32

	if leftIsList {
		leftListL = wc.allocLocal(wasmI32)
		leftDataL = wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Left, lt); err != nil {
			return err
		}
		c.localTee(leftListL)
		c.memOp(opI32Load, 2, 0)
		c.localSet(leftDataL)
	} else {
		leftNumL = wc.allocLocal(wasmF64)
		if err := wc.emitExpr(c, ex.Left, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localSet(leftNumL)
	}

	if rightIsList {
		rightListL = wc.allocLocal(wasmI32)
		rightDataL = wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Right, rt); err != nil {
			return err
		}
		c.localTee(rightListL)
		c.memOp(opI32Load, 2, 0)
		c.localSet(rightDataL)
	} else {
		rightNumL = wc.allocLocal(wasmF64)
		if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localSet(rightNumL)
	}

	nLocal = wc.allocLocal(wasmI32)
	if leftIsList {
		c.localGet(leftListL)
	} else {
		c.localGet(rightListL)
	}
	c.memOp(opI32Load, 2, 4)
	c.localSet(nLocal)

	outList := wc.allocLocal(wasmI32)
	c.localGet(nLocal)
	c.call(wc.rt.fnListNew)
	c.localSet(outList)

	iLocal := wc.allocLocal(wasmI32)
	c.i32Const(0)
	c.localSet(iLocal)

	c.block(wasmBlockVoid)
	c.loop(wasmBlockVoid)
	c.localGet(iLocal)
	c.localGet(nLocal)
	c.op(opI32GeS)
	c.brIf(1)

	c.localGet(outList)
	if leftIsList {
		c.localGet(leftDataL)
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.op(opF64ReinterpretI64)
	} else {
		c.localGet(leftNumL)
	}
	if rightIsList {
		c.localGet(rightDataL)
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.op(opF64ReinterpretI64)
	} else {
		c.localGet(rightNumL)
	}
	switch ex.Op {
	case "+":
		c.op(opF64Add)
	case "-":
		c.op(opF64Sub)
	case "*":
		c.op(opF64Mul)
	case "/":
		c.op(opF64Div)
	case "%":
		bTmp := wc.allocLocal(wasmF64)
		aTmp := wc.allocLocal(wasmF64)
		c.localSet(bTmp)
		c.localSet(aTmp)
		c.localGet(aTmp)
		c.localGet(aTmp)
		c.localGet(bTmp)
		c.op(opF64Div)
		c.op(opF64Trunc)
		c.localGet(bTmp)
		c.op(opF64Mul)
		c.op(opF64Sub)
	}
	c.op(opI64ReinterpretF64)
	c.call(wc.rt.fnListPush)
	c.localSet(outList)

	c.localGet(iLocal)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(iLocal)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)

	c.localGet(outList)
	return nil
}

func (wc *wasmCompiler) emitGridBinaryExpr(c *wasmCodeBuf, ex *BinaryExpr, lt, rt wasmTypeInfo) error {
	leftIsGrid := lt.kind == wkGrid
	rightIsGrid := rt.kind == wkGrid

	var leftGridL, leftDataL, rightGridL, rightDataL, wL, hL, rwL, rhL uint32
	var leftNumL, rightNumL uint32

	if leftIsGrid {
		leftGridL = wc.allocLocal(wasmI32)
		leftDataL = wc.allocLocal(wasmI32)
		wL = wc.allocLocal(wasmI32)
		hL = wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Left, lt); err != nil {
			return err
		}
		c.localTee(leftGridL)
		c.memOp(opI32Load, 2, 0)
		c.localSet(leftDataL)
		c.localGet(leftGridL)
		c.memOp(opI32Load, 2, 4)
		c.localSet(wL)
		c.localGet(leftGridL)
		c.memOp(opI32Load, 2, 8)
		c.localSet(hL)
	} else {
		leftNumL = wc.allocLocal(wasmF64)
		if err := wc.emitExpr(c, ex.Left, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localSet(leftNumL)
	}

	if rightIsGrid {
		rightGridL = wc.allocLocal(wasmI32)
		rightDataL = wc.allocLocal(wasmI32)
		rwL = wc.allocLocal(wasmI32)
		rhL = wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Right, rt); err != nil {
			return err
		}
		c.localTee(rightGridL)
		c.memOp(opI32Load, 2, 0)
		c.localSet(rightDataL)
		c.localGet(rightGridL)
		c.memOp(opI32Load, 2, 4)
		c.localSet(rwL)
		c.localGet(rightGridL)
		c.memOp(opI32Load, 2, 8)
		c.localSet(rhL)
		if !leftIsGrid {
			wL = rwL
			hL = rhL
		}
	} else {
		rightNumL = wc.allocLocal(wasmF64)
		if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localSet(rightNumL)
	}

	if leftIsGrid && rightIsGrid {
		c.localGet(wL)
		c.localGet(rwL)
		c.op(opI32Ne)
		c.localGet(hL)
		c.localGet(rhL)
		c.op(opI32Ne)
		c.op(opI32Or)
		c.ifOp(wasmBlockVoid)
		wc.rt.emitPanicConst(c, "Grid dimensions do not match")
		c.op(opEnd)
	}

	totalL := wc.allocLocal(wasmI32)
	c.localGet(wL)
	c.localGet(hL)
	c.op(opI32Mul)
	c.localSet(totalL)

	outGrid := wc.allocLocal(wasmI32)
	outData := wc.allocLocal(wasmI32)
	c.localGet(wL)
	c.localGet(hL)
	c.call(wc.rt.fnGridAlloc)
	c.localTee(outGrid)
	c.memOp(opI32Load, 2, 0)
	c.localSet(outData)

	iLocal := wc.allocLocal(wasmI32)
	c.i32Const(0)
	c.localSet(iLocal)

	c.block(wasmBlockVoid)
	c.loop(wasmBlockVoid)
	c.localGet(iLocal)
	c.localGet(totalL)
	c.op(opI32GeS)
	c.brIf(1)

	c.localGet(outData)
	c.localGet(iLocal)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)

	if leftIsGrid {
		c.localGet(leftDataL)
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opF64Load, 3, 0)
	} else {
		c.localGet(leftNumL)
	}
	if rightIsGrid {
		c.localGet(rightDataL)
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opF64Load, 3, 0)
	} else {
		c.localGet(rightNumL)
	}
	switch ex.Op {
	case "+":
		c.op(opF64Add)
	case "-":
		c.op(opF64Sub)
	case "*":
		c.op(opF64Mul)
	case "/":
		c.op(opF64Div)
	case "%":
		bTmp := wc.allocLocal(wasmF64)
		aTmp := wc.allocLocal(wasmF64)
		c.localSet(bTmp)
		c.localSet(aTmp)
		c.localGet(aTmp)
		c.localGet(aTmp)
		c.localGet(bTmp)
		c.op(opF64Div)
		c.op(opF64Trunc)
		c.localGet(bTmp)
		c.op(opF64Mul)
		c.op(opF64Sub)
	}
	c.op(opI64ReinterpretF64)
	c.memOp(opI64Store, 3, 0)

	c.localGet(iLocal)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(iLocal)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)

	c.localGet(outGrid)
	return nil
}

func (wc *wasmCompiler) emitUnionSubTypeCheck(c *wasmCodeBuf, unionName, targetTypeName string, negated bool) bool {
	if tag, ok := wc.unionVariantTag(unionName, targetTypeName, wkVoid); ok {
		c.memOp(opI32Load, 2, 0)
		c.i32Const(tag)
		c.op(opI32Eq)
		if negated {
			c.op(opI32Eqz)
		}
		return true
	}
	ul, subUl := wc.unions[unionName], wc.unions[targetTypeName]
	if ul == nil || subUl == nil {
		return false
	}
	boxL := wc.allocLocal(wasmI32)
	tagL := wc.allocLocal(wasmI32)
	resL := wc.allocLocal(wasmI32)
	c.localTee(boxL)
	c.memOp(opI32Load, 2, 0)
	c.localSet(tagL)
	c.i32Const(0)
	c.localSet(resL)
	for _, vr := range ul.variants {
		if vr.kind != wkNum && vr.kind != wkText {
			continue
		}
		c.localGet(resL)
		c.op(opI32Eqz)
		c.ifOp(wasmBlockVoid)
		c.localGet(tagL)
		c.i32Const(vr.tag)
		c.op(opI32Eq)
		c.ifOp(wasmBlockVoid)
		payVt := wasmTypeInfo{kind: vr.kind}
		payL := wc.allocLocal(payVt.wasmStorageType())
		c.localGet(boxL)
		if vr.kind == wkNum {
			c.memOp(opF64Load, 3, 8)
		} else {
			c.memOp(opI64Load, 3, 8)
		}
		c.localSet(payL)
		wc.emitCheckVariants(c, payL, payVt, subUl.variants)
		c.localSet(resL)
		c.op(opEnd)
		c.op(opEnd)
	}
	c.localGet(resL)
	if negated {
		c.op(opI32Eqz)
	}
	return true
}

func (wc *wasmCompiler) unionVariantTag(unionName, targetName string, targetKind wasmValKind) (int32, bool) {
	ul := wc.unions[unionName]
	if ul == nil {
		return 0, false
	}
	for _, vr := range ul.variants {
		if vr.kind == wkRec && vr.name == targetName {
			return int32(vr.tag), true
		}
		if targetName == "number" && vr.kind == wkNum {
			return int32(vr.tag), true
		}
		if targetName == "text" && vr.kind == wkText {
			return int32(vr.tag), true
		}
		if targetName == "" && vr.kind == targetKind {
			return int32(vr.tag), true
		}
	}
	return 0, false
}

func (wc *wasmCompiler) extractUnionRecordNarrow(cond Expr) (string, string, bool) {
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
	slot, ok := wc.resolveVar(varName)
	if !ok || slot.typ.kind != wkUnion || wc.records[typeName] == nil {
		return "", "", false
	}
	return varName, typeName, true
}

func (wc *wasmCompiler) emitLoadCall(c *wasmCodeBuf, pathExpr Expr, isBytes bool, fallback Expr) error {
	pathL := wc.allocLocal(wasmI64)
	if err := wc.emitExpr(c, pathExpr, wasmTypeInfo{kind: wkText}); err != nil {
		return err
	}
	c.localSet(pathL)

	statusPtr := wc.allocLocal(wasmI32)
	c.i32Const(16)
	c.call(wc.rt.fnAlloc)
	c.localSet(statusPtr)

	c.localGet(pathL)
	emitUnpackPtr(c)
	c.localGet(pathL)
	emitUnpackLen(c)
	if isBytes {
		c.i32Const(1)
	} else {
		c.i32Const(0)
	}
	c.localGet(statusPtr)
	c.call(wc.rt.impLoadFile)
	resL := wc.allocLocal(wasmI64)
	c.localSet(resL)

	statusL := wc.allocLocal(wasmI32)
	c.localGet(statusPtr)
	c.memOp(opI32Load, 2, 0)
	c.localTee(statusL)
	c.i32Const(2)
	c.op(opI32Eq)
	c.ifOp(wasmBlockVoid)
	errTxt := wc.allocLocal(wasmI64)
	c.localGet(statusPtr)
	c.memOp(opI64Load, 3, 8)
	c.localTee(errTxt)
	emitUnpackPtr(c)
	c.localGet(errTxt)
	emitUnpackLen(c)
	c.call(wc.rt.impPanic)
	c.op(opUnreachable)
	c.op(opEnd)

	resWasm := wasmI64
	outType := wasmTypeInfo{kind: wkText}
	if isBytes {
		resWasm = wasmI32
		outType = wasmTypeInfo{kind: wkList, name: "number", elemKind: wkNum}
	}

	c.localGet(statusL)
	c.i32Const(0)
	c.op(opI32Ne)
	c.ifOp(resWasm)
	if fallback != nil {
		if err := wc.emitExpr(c, fallback, outType); err != nil {
			return err
		}
	} else {
		errTxt2 := wc.allocLocal(wasmI64)
		c.localGet(statusPtr)
		c.memOp(opI64Load, 3, 8)
		c.localTee(errTxt2)
		emitUnpackPtr(c)
		c.localGet(errTxt2)
		emitUnpackLen(c)
		c.call(wc.rt.impPanic)
		c.op(opUnreachable)
		if isBytes {
			c.i32Const(0)
		} else {
			c.i64Const(0)
		}
	}
	c.op(opElse)
	c.localGet(resL)
	if isBytes {
		c.op(opI32WrapI64)
	}
	c.op(opEnd)
	return nil
}

func (wc *wasmCompiler) emitSaveCall(c *wasmCodeBuf, pathExpr, dataExpr Expr, isBytes bool) error {
	pathL := wc.allocLocal(wasmI64)
	if err := wc.emitExpr(c, pathExpr, wasmTypeInfo{kind: wkText}); err != nil {
		return err
	}
	c.localSet(pathL)

	c.localGet(pathL)
	emitUnpackPtr(c)
	c.localGet(pathL)
	emitUnpackLen(c)
	if isBytes {
		if err := wc.emitExpr(c, dataExpr, wasmTypeInfo{kind: wkList, name: "number", elemKind: wkNum}); err != nil {
			return err
		}
		c.op(opI64ExtendI32U)
		c.i32Const(1)
	} else {
		if err := wc.emitExpr(c, dataExpr, wasmTypeInfo{kind: wkText}); err != nil {
			return err
		}
		c.i32Const(0)
	}
	c.call(wc.rt.impSaveFile)
	return nil
}

func emitZeroPlaceholder(c *wasmCodeBuf, wt byte) {
	switch wt {
	case wasmF64:
		c.f64Const(0)
	case wasmI64:
		c.i64Const(0)
	default:
		c.i32Const(0)
	}
}

func (wc *wasmCompiler) emitLookupExpr(c *wasmCodeBuf, ex *LookupExpr, targetType wasmTypeInfo, missLocal int64) error {
	lt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
	hasFallback := ex.Fallback != nil || missLocal >= 0
	emitMiss := func(resWasmType byte) error {
		if missLocal >= 0 {
			c.i32Const(1)
			c.localSet(uint32(missLocal))
			emitZeroPlaceholder(c, resWasmType)
			return nil
		}
		return wc.emitExpr(c, ex.Fallback, targetType)
	}

	if lt.kind == wkGrid {
		gridL := wc.allocLocal(wasmI32)
		xL := wc.allocLocal(wasmF64)
		yL := wc.allocLocal(wasmF64)
		if err := wc.emitExpr(c, ex.Target, lt); err != nil {
			return err
		}
		c.localSet(gridL)
		if err := wc.emitExpr(c, ex.Index, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localSet(xL)
		if err := wc.emitExpr(c, ex.Index2, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localSet(yL)
		resWasmType := targetType.wasmStorageType()
		if resWasmType == 0 {
			resWasmType = wasmTypeInfo{kind: lt.elemKind, name: lt.name}.wasmStorageType()
		}
		if hasFallback {
			c.localGet(xL)
			c.localGet(xL)
			c.op(opF64Trunc)
			c.op(opF64Ne)
			c.localGet(yL)
			c.localGet(yL)
			c.op(opF64Trunc)
			c.op(opF64Ne)
			c.op(opI32Or)
			c.ifOp(wasmBlockVoid)
			wc.rt.emitPanicConst(c, "Grid coordinates must be integers")
			c.op(opEnd)

			wL := wc.allocLocal(wasmI32)
			hL := wc.allocLocal(wasmI32)
			xiL := wc.allocLocal(wasmI32)
			yiL := wc.allocLocal(wasmI32)
			c.localGet(gridL)
			c.memOp(opI32Load, 2, 4)
			c.localSet(wL)
			c.localGet(gridL)
			c.memOp(opI32Load, 2, 8)
			c.localSet(hL)
			c.localGet(xL)
			c.op(opI32TruncF64S)
			c.localSet(xiL)
			c.localGet(yL)
			c.op(opI32TruncF64S)
			c.localSet(yiL)

			c.localGet(xiL)
			c.i32Const(1)
			c.op(opI32LtS)
			c.localGet(xiL)
			c.localGet(wL)
			c.op(opI32GtS)
			c.op(opI32Or)
			c.localGet(yiL)
			c.i32Const(1)
			c.op(opI32LtS)
			c.op(opI32Or)
			c.localGet(yiL)
			c.localGet(hL)
			c.op(opI32GtS)
			c.op(opI32Or)
			c.ifOp(resWasmType)
			if err := emitMiss(resWasmType); err != nil {
				return err
			}
			c.op(opElse)
			c.localGet(gridL)
			c.localGet(xL)
			c.localGet(yL)
			c.call(wc.rt.fnGridGet)
			switch resWasmType {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			c.op(opEnd)
			return nil
		}
		c.localGet(gridL)
		c.localGet(xL)
		c.localGet(yL)
		c.call(wc.rt.fnGridGet)
		switch resWasmType {
		case wasmF64:
			c.op(opF64ReinterpretI64)
		case wasmI32:
			c.op(opI32WrapI64)
		}
		return nil
	}
	if lt.kind == wkText {
		strLocal := wc.allocLocal(wasmI64)
		if err := wc.emitExpr(c, ex.Target, lt); err != nil {
			return err
		}
		c.localSet(strLocal)
		lenLocal := wc.allocLocal(wasmF64)
		c.localGet(strLocal)
		c.call(wc.rt.fnUtf8RuneLen)
		c.op(opF64ConvertI32U)
		c.localSet(lenLocal)

		idxLocal := wc.allocLocal(wasmF64)
		switch ex.Kind {
		case "first":
			c.f64Const(1)
			c.localSet(idxLocal)
		case "last":
			c.localGet(lenLocal)
			c.localSet(idxLocal)
		default:
			if err := wc.emitExpr(c, ex.Index, wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			c.localSet(idxLocal)
			c.localGet(idxLocal)
			c.localGet(idxLocal)
			c.op(opF64Trunc)
			c.op(opF64Ne)
			c.ifOp(wasmBlockVoid)
			wc.rt.emitPanicConst(c, "Index must be an integer")
			c.op(opEnd)
		}

		c.localGet(lenLocal)
		c.f64Const(0)
		c.op(opF64Le)
		c.localGet(idxLocal)
		c.f64Const(1)
		c.op(opF64Lt)
		c.op(opI32Or)
		c.localGet(idxLocal)
		c.localGet(lenLocal)
		c.op(opF64Gt)
		c.op(opI32Or)
		if hasFallback {
			c.ifOp(wasmI64)
			if err := emitMiss(wasmI64); err != nil {
				return err
			}
			c.op(opElse)
			c.localGet(strLocal)
			c.localGet(idxLocal)
			c.localGet(idxLocal)
			c.call(wc.rt.fnStrSlice)
			c.op(opEnd)
			return nil
		}
		c.ifOp(wasmBlockVoid)
		wc.rt.emitPanicConst(c, "String index out of bounds")
		c.op(opEnd)
		c.localGet(strLocal)
		c.localGet(idxLocal)
		c.localGet(idxLocal)
		c.call(wc.rt.fnStrSlice)
		return nil
	}

	if lt.kind == wkMap {
		mapLocal := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Target, lt); err != nil {
			return err
		}
		c.localSet(mapLocal)

		kType := wasmTypeInfo{kind: lt.keyKind, name: lt.keyName}
		if kType.kind == wkVoid {
			kType = wasmTypeInfo{kind: wkText}
		}
		isTextKey := int32(0)
		if kType.kind == wkText {
			isTextKey = 1
		}
		idxLocal := wc.allocLocal(wasmI32)
		c.localGet(mapLocal)
		if err := wc.emitExprAsI64(c, ex.Index, kType); err != nil {
			return err
		}
		c.i32Const(isTextKey)
		c.call(wc.rt.fnMapFindIdx)
		c.localSet(idxLocal)

		resWasmType := targetType.wasmStorageType()
		if resWasmType == 0 {
			resWasmType = wasmTypeInfo{kind: lt.elemKind, name: lt.name}.wasmStorageType()
		}
		c.localGet(idxLocal)
		c.i32Const(0)
		c.op(opI32LtS)
		if hasFallback {
			c.ifOp(resWasmType)
			if err := emitMiss(resWasmType); err != nil {
				return err
			}
			c.op(opElse)
			c.localGet(mapLocal)
			c.memOp(opI32Load, 2, 4)
			c.memOp(opI32Load, 2, 0)
			c.localGet(idxLocal)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			switch resWasmType {
			case wasmF64:
				c.memOp(opF64Load, 3, 0)
			case wasmI64:
				c.memOp(opI64Load, 3, 0)
			default:
				c.memOp(opI32Load, 2, 0)
			}
			c.op(opEnd)
			return nil
		}
		c.ifOp(wasmBlockVoid)
		wc.rt.emitPanicConst(c, "Map key not found")
		c.op(opEnd)
		c.localGet(mapLocal)
		c.memOp(opI32Load, 2, 4)
		c.memOp(opI32Load, 2, 0)
		c.localGet(idxLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		switch resWasmType {
		case wasmF64:
			c.memOp(opF64Load, 3, 0)
		case wasmI64:
			c.memOp(opI64Load, 3, 0)
		default:
			c.memOp(opI32Load, 2, 0)
		}
		return nil
	}

	// Sequence lookup
	seqLocal := wc.allocLocal(wasmI32)
	if err := wc.emitExpr(c, ex.Target, lt); err != nil {
		return err
	}
	c.localSet(seqLocal)
	lenLocal := wc.allocLocal(wasmI32)
	c.localGet(seqLocal)
	c.memOp(opI32Load, 2, 4)
	c.localSet(lenLocal)

	idxLocal := wc.allocLocal(wasmF64)
	switch ex.Kind {
	case "first":
		c.f64Const(1)
		c.localSet(idxLocal)
	case "last":
		c.localGet(lenLocal)
		c.op(opF64ConvertI32S)
		c.localSet(idxLocal)
	default:
		if err := wc.emitExpr(c, ex.Index, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localSet(idxLocal)
		c.localGet(idxLocal)
		c.localGet(idxLocal)
		c.op(opF64Trunc)
		c.op(opF64Ne)
		c.ifOp(wasmBlockVoid)
		wc.rt.emitPanicConst(c, "Index must be an integer")
		c.op(opEnd)
	}

	resWasmType := targetType.wasmStorageType()
	if resWasmType == 0 {
		resWasmType = wasmTypeInfo{kind: lt.elemKind, name: lt.name}.wasmStorageType()
	}
	if hasFallback {
		c.localGet(lenLocal)
		c.i32Const(0)
		c.op(opI32LeS)
		c.localGet(idxLocal)
		c.f64Const(1)
		c.op(opF64Lt)
		c.op(opI32Or)
		c.localGet(idxLocal)
		c.localGet(lenLocal)
		c.op(opF64ConvertI32S)
		c.op(opF64Gt)
		c.op(opI32Or)
		c.ifOp(resWasmType)
		if err := emitMiss(resWasmType); err != nil {
			return err
		}
		c.op(opElse)
		c.localGet(seqLocal)
		c.localGet(idxLocal)
		c.call(wc.rt.fnListGet)
		switch resWasmType {
		case wasmF64:
			c.op(opF64ReinterpretI64)
		case wasmI32:
			c.op(opI32WrapI64)
		}
		c.op(opEnd)
		return nil
	}
	c.localGet(seqLocal)
	c.localGet(idxLocal)
	c.call(wc.rt.fnListGet)
	switch resWasmType {
	case wasmF64:
		c.op(opF64ReinterpretI64)
	case wasmI32:
		c.op(opI32WrapI64)
	}
	return nil
}

func (wc *wasmCompiler) emitCastExpr(c *wasmCodeBuf, ex *CastExpr) error {
	if call, isCall := ex.Target.(*CallExpr); isCall && call.Module == "" {
		if call.Callee == "load" && len(call.Args) == 1 {
			return wc.emitLoadCall(c, call.Args[0], ex.TypeName == "bytes", ex.Fallback)
		}
		if call.Callee == "save" && len(call.Args) == 2 {
			return wc.emitSaveCall(c, call.Args[0], call.Args[1], ex.TypeName == "bytes")
		}
	}
	if ex.TypeName == "set" {
		vt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
		if vt.kind == wkSet {
			return wc.emitExpr(c, ex.Target, vt)
		}
		srcL := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Target, vt); err != nil {
			return err
		}
		c.localSet(srcL)
		outSet := wc.allocLocal(wasmI32)
		c.i32Const(4)
		c.call(wc.rt.fnListNew)
		c.localSet(outSet)
		dataL := wc.allocLocal(wasmI32)
		lenL := wc.allocLocal(wasmI32)
		switch vt.kind {
		case wkGrid:
			c.localGet(srcL)
			c.memOp(opI32Load, 2, 0)
			c.localSet(dataL)
			c.localGet(srcL)
			c.memOp(opI32Load, 2, 4)
			c.localGet(srcL)
			c.memOp(opI32Load, 2, 8)
			c.op(opI32Mul)
			c.localSet(lenL)
		case wkMap:
			valsListL := wc.allocLocal(wasmI32)
			c.localGet(srcL)
			c.memOp(opI32Load, 2, 4)
			c.localTee(valsListL)
			c.memOp(opI32Load, 2, 0)
			c.localSet(dataL)
			c.localGet(valsListL)
			c.memOp(opI32Load, 2, 4)
			c.localSet(lenL)
		default:
			c.localGet(srcL)
			c.memOp(opI32Load, 2, 0)
			c.localSet(dataL)
			c.localGet(srcL)
			c.memOp(opI32Load, 2, 4)
			c.localSet(lenL)
		}
		iL := wc.allocLocal(wasmI32)
		c.i32Const(0)
		c.localSet(iL)
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iL)
		c.localGet(lenL)
		c.op(opI32GeS)
		c.brIf(1)
		c.localGet(outSet)
		c.localGet(dataL)
		c.localGet(iL)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.i32Const(setElemMode(vt.elemKind))
		c.i32Const(wc.encodeRecordEqDesc(wasmTypeInfo{kind: vt.elemKind, name: vt.name}))
		c.call(wc.rt.fnSetInclude)
		c.localSet(outSet)
		c.localGet(iL)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(iL)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)
		c.localGet(outSet)
		return nil
	}
	if ex.TypeName == "text" || ex.TypeName == "number" || wc.unions[ex.TypeName] != nil {
		vt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
		isLookupMissFallback := false
		var lookup *LookupExpr
		if ex.Fallback != nil {
			if l, ok := ex.Target.(*LookupExpr); ok && l.Fallback == nil {
				isLookupMissFallback = true
				lookup = l
			}
		}

		targetCastType := wasmTypeInfo{kind: wkText}
		switch ex.TypeName {
		case "text":
			targetCastType = wasmTypeInfo{kind: wkText}
		case "number":
			targetCastType = wasmTypeInfo{kind: wkNum}
		default:
			targetCastType = wc.unionWasmType(ex.TypeName)
		}

		emitBoxUnion := func(valType wasmTypeInfo, emitVal func() error) error {
			if targetCastType.kind == wkText {
				if err := emitVal(); err != nil {
					return err
				}
				if valType.kind == wkNum {
					c.call(wc.rt.fnF64ToText)
				}
				return nil
			}
			if targetCastType.kind == wkNum {
				if err := emitVal(); err != nil {
					return err
				}
				if valType.kind == wkNum {
					return nil
				}
				okPtr := wc.allocLocal(wasmI32)
				c.i32Const(8)
				c.call(wc.rt.fnAlloc)
				c.localTee(okPtr)
				c.call(wc.rt.fnTextToF64)
				c.op(opDrop)
				return nil
			}
			if valType.kind == wkUnion && valType.name == ex.TypeName {
				return emitVal()
			}
			tag, ok := wc.unionVariantTag(ex.TypeName, valType.name, valType.kind)
			if !ok {
				return fmt.Errorf("wasm: value of type %q is not a member of union %q", valType.name, ex.TypeName)
			}
			boxPtr := wc.allocLocal(wasmI32)
			c.i32Const(16)
			c.call(wc.rt.fnAlloc)
			c.localTee(boxPtr)
			c.i32Const(tag)
			c.memOp(opI32Store, 2, 0)
			c.localGet(boxPtr)
			if err := emitVal(); err != nil {
				return err
			}
			switch valType.wasmStorageType() {
			case wasmF64:
				c.op(opI64ReinterpretF64)
			case wasmI32:
				c.op(opI64ExtendI32U)
			}
			c.memOp(opI64Store, 3, 8)
			c.localGet(boxPtr)
			return nil
		}

		emitConvertedTarget := func(srcVt wasmTypeInfo, loadTarget func()) error {
			switch ex.TypeName {
			case "text":
				loadTarget()
				if srcVt.kind == wkNum {
					c.call(wc.rt.fnF64ToText)
				}
				return nil
			case "number":
				if srcVt.kind == wkNum {
					loadTarget()
					return nil
				}
				loadTarget()
				okPtr := wc.allocLocal(wasmI32)
				c.i32Const(8)
				c.call(wc.rt.fnAlloc)
				c.localTee(okPtr)
				c.call(wc.rt.fnTextToF64)
				resTmp := wc.allocLocal(wasmF64)
				c.localSet(resTmp)
				c.localGet(okPtr)
				c.memOp(opI32Load, 2, 0)
				c.op(opI32Eqz)
				c.ifOp(wasmF64)
				if ex.Fallback != nil {
					if err := wc.emitExpr(c, ex.Fallback, wasmTypeInfo{kind: wkNum}); err != nil {
						return err
					}
				} else {
					wc.rt.emitPanicConst(c, "Cannot convert text to number")
					c.f64Const(0)
				}
				c.op(opElse)
				c.localGet(resTmp)
				c.op(opEnd)
				return nil
			default: // Named union / domain type
				if targetCastType.kind == wkNum {
					resTmp := wc.allocLocal(wasmF64)
					okTmp := wc.allocLocal(wasmI32)
					if srcVt.kind == wkNum {
						loadTarget()
						c.localSet(resTmp)
						c.i32Const(1)
						c.localSet(okTmp)
					} else {
						loadTarget()
						okPtr := wc.allocLocal(wasmI32)
						c.i32Const(8)
						c.call(wc.rt.fnAlloc)
						c.localTee(okPtr)
						c.call(wc.rt.fnTextToF64)
						c.localSet(resTmp)
						c.localGet(okPtr)
						c.memOp(opI32Load, 2, 0)
						c.localSet(okTmp)
					}
					c.localGet(okTmp)
					c.ifOp(wasmI32)
					wc.emitCheckUnionValue(c, resTmp, wasmTypeInfo{kind: wkNum}, ex.TypeName)
					c.op(opElse)
					c.i32Const(0)
					c.op(opEnd)
					c.op(opI32Eqz)
					c.ifOp(wasmF64)
					if ex.Fallback != nil {
						if err := wc.emitExpr(c, ex.Fallback, wasmTypeInfo{kind: wkNum}); err != nil {
							return err
						}
					} else {
						wc.rt.emitPanicConst(c, fmt.Sprintf("Value is not valid for %s", ex.TypeName))
						c.f64Const(0)
					}
					c.op(opElse)
					c.localGet(resTmp)
					c.op(opEnd)
					return nil
				}
				if targetCastType.kind == wkText {
					resTmp := wc.allocLocal(wasmI64)
					loadTarget()
					if srcVt.kind == wkNum {
						c.call(wc.rt.fnF64ToText)
					}
					c.localSet(resTmp)
					wc.emitCheckUnionValue(c, resTmp, wasmTypeInfo{kind: wkText}, ex.TypeName)
					c.op(opI32Eqz)
					c.ifOp(wasmI64)
					if ex.Fallback != nil {
						if err := wc.emitExpr(c, ex.Fallback, wasmTypeInfo{kind: wkText}); err != nil {
							return err
						}
					} else {
						wc.rt.emitPanicConst(c, fmt.Sprintf("Value is not valid for %s", ex.TypeName))
						c.i64Const(0)
					}
					c.op(opElse)
					c.localGet(resTmp)
					c.op(opEnd)
					return nil
				}
				if srcVt.kind == wkUnion && srcVt.name == ex.TypeName {
					loadTarget()
					return nil
				}
				if srcVt.kind == wkRec {
					return emitBoxUnion(srcVt, func() error {
						loadTarget()
						return nil
					})
				}
				ul := wc.unions[ex.TypeName]
				if ul == nil {
					return emitBoxUnion(srcVt, func() error {
						loadTarget()
						return nil
					})
				}
				matchedL := wc.allocLocal(wasmI32)
				outBoxL := wc.allocLocal(wasmI32)
				c.i32Const(0)
				c.localSet(matchedL)
				c.i32Const(0)
				c.localSet(outBoxL)
				emitStoreBox := func(tag int32, emitPayloadI64 func()) {
					c.i32Const(16)
					c.call(wc.rt.fnAlloc)
					c.localTee(outBoxL)
					c.i32Const(tag)
					c.memOp(opI32Store, 2, 0)
					c.localGet(outBoxL)
					emitPayloadI64()
					c.memOp(opI64Store, 3, 8)
					c.i32Const(1)
					c.localSet(matchedL)
				}
				if srcVt.kind == wkNum {
					numL := wc.allocLocal(wasmF64)
					loadTarget()
					c.localSet(numL)
					for _, vr := range ul.variants {
						if vr.kind != wkNum {
							continue
						}
						c.localGet(matchedL)
						c.op(opI32Eqz)
						c.ifOp(wasmBlockVoid)
						wc.emitCheckVariants(c, numL, wasmTypeInfo{kind: wkNum}, []wasmUnionVariant{vr})
						c.ifOp(wasmBlockVoid)
						emitStoreBox(vr.tag, func() {
							c.localGet(numL)
							c.op(opI64ReinterpretF64)
						})
						c.op(opEnd)
						c.op(opEnd)
					}
				} else if srcVt.kind == wkText {
					txtL := wc.allocLocal(wasmI64)
					loadTarget()
					c.localSet(txtL)
					hasNumVar := false
					for _, vr := range ul.variants {
						if vr.kind == wkNum {
							hasNumVar = true
							continue
						}
						if vr.kind != wkText {
							continue
						}
						c.localGet(matchedL)
						c.op(opI32Eqz)
						c.ifOp(wasmBlockVoid)
						wc.emitCheckVariants(c, txtL, wasmTypeInfo{kind: wkText}, []wasmUnionVariant{vr})
						c.ifOp(wasmBlockVoid)
						emitStoreBox(vr.tag, func() {
							c.localGet(txtL)
						})
						c.op(opEnd)
						c.op(opEnd)
					}
					if hasNumVar {
						c.localGet(matchedL)
						c.op(opI32Eqz)
						c.ifOp(wasmBlockVoid)
						okPtr := wc.allocLocal(wasmI32)
						resNumL := wc.allocLocal(wasmF64)
						c.localGet(txtL)
						c.i32Const(8)
						c.call(wc.rt.fnAlloc)
						c.localTee(okPtr)
						c.call(wc.rt.fnTextToF64)
						c.localSet(resNumL)
						c.localGet(okPtr)
						c.memOp(opI32Load, 2, 0)
						c.ifOp(wasmBlockVoid)
						for _, vr := range ul.variants {
							if vr.kind != wkNum {
								continue
							}
							c.localGet(matchedL)
							c.op(opI32Eqz)
							c.ifOp(wasmBlockVoid)
							wc.emitCheckVariants(c, resNumL, wasmTypeInfo{kind: wkNum}, []wasmUnionVariant{vr})
							c.ifOp(wasmBlockVoid)
							emitStoreBox(vr.tag, func() {
								c.localGet(resNumL)
								c.op(opI64ReinterpretF64)
							})
							c.op(opEnd)
							c.op(opEnd)
						}
						c.op(opEnd)
						c.op(opEnd)
					}
				}
				c.localGet(matchedL)
				c.op(opI32Eqz)
				c.ifOp(wasmI32)
				if ex.Fallback != nil {
					if err := wc.emitValueForField(c, ex.Fallback, targetCastType); err != nil {
						return err
					}
				} else {
					wc.rt.emitPanicConst(c, fmt.Sprintf("Value is not valid for %s", ex.TypeName))
					c.i32Const(0)
				}
				c.op(opElse)
				c.localGet(outBoxL)
				c.op(opEnd)
				return nil
			}
		}

		if vt.kind == wkList {
			inListL := wc.allocLocal(wasmI32)
			dataL := wc.allocLocal(wasmI32)
			lenL := wc.allocLocal(wasmI32)
			outListL := wc.allocLocal(wasmI32)
			idxL := wc.allocLocal(wasmI32)
			elemVt := wasmTypeInfo{kind: vt.elemKind, name: vt.name}
			elemL := wc.allocLocal(elemVt.wasmStorageType())
			if err := wc.emitExpr(c, ex.Target, vt); err != nil {
				return err
			}
			c.localTee(inListL)
			c.memOp(opI32Load, 2, 0)
			c.localSet(dataL)
			c.localGet(inListL)
			c.memOp(opI32Load, 2, 4)
			c.localTee(lenL)
			c.call(wc.rt.fnListNew)
			c.localSet(outListL)
			c.i32Const(0)
			c.localSet(idxL)
			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(idxL)
			c.localGet(lenL)
			c.op(opI32GeS)
			c.brIf(1)
			c.localGet(dataL)
			c.localGet(idxL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			switch elemVt.wasmStorageType() {
			case wasmF64:
				c.memOp(opF64Load, 3, 0)
			case wasmI32:
				c.memOp(opI64Load, 3, 0)
				c.op(opI32WrapI64)
			default:
				c.memOp(opI64Load, 3, 0)
			}
			c.localSet(elemL)
			c.localGet(outListL)
			if err := emitConvertedTarget(elemVt, func() { c.localGet(elemL) }); err != nil {
				return err
			}
			switch targetCastType.wasmStorageType() {
			case wasmF64:
				c.op(opI64ReinterpretF64)
			case wasmI32:
				c.op(opI64ExtendI32U)
			}
			c.call(wc.rt.fnListPush)
			c.localSet(outListL)
			c.localGet(idxL)
			c.i32Const(1)
			c.op(opI32Add)
			c.localSet(idxL)
			c.br(0)
			c.op(opEnd)
			c.op(opEnd)
			c.localGet(outListL)
			return nil
		}

		if isLookupMissFallback {
			missLocal := wc.allocLocal(wasmI32)
			c.i32Const(0)
			c.localSet(missLocal)
			rawLocal := wc.allocLocal(vt.wasmStorageType())
			if err := wc.emitLookupExpr(c, lookup, vt, int64(missLocal)); err != nil {
				return err
			}
			c.localSet(rawLocal)

			outWasm := targetCastType.wasmStorageType()

			c.localGet(missLocal)
			c.ifOp(outWasm)
			switch ex.TypeName {
			case "text":
				if err := wc.emitExpr(c, ex.Fallback, wasmTypeInfo{kind: wkText}); err != nil {
					return err
				}
			case "number":
				if err := wc.emitExpr(c, ex.Fallback, wasmTypeInfo{kind: wkNum}); err != nil {
					return err
				}
			default:
				fbVt := wc.inferExprTypeWithEnv(ex.Fallback, wc.curEnvTypes(), "")
				if err := emitBoxUnion(fbVt, func() error {
					return wc.emitExpr(c, ex.Fallback, fbVt)
				}); err != nil {
					return err
				}
			}
			c.op(opElse)
			if err := emitConvertedTarget(vt, func() { c.localGet(rawLocal) }); err != nil {
				return err
			}
			c.op(opEnd)
			return nil
		}

		var emitErr error
		if err := emitConvertedTarget(vt, func() {
			emitErr = wc.emitExpr(c, ex.Target, vt)
		}); err != nil {
			return err
		}
		return emitErr
	}
	if ex.TypeName == "json" {
		vt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
		if err := wc.emitExpr(c, ex.Target, vt); err != nil {
			return err
		}
		if vt.kind == wkText {
			return nil
		}
		if vt.kind == wkNum {
			c.call(wc.rt.fnF64ToText)
			return nil
		}
		c.op(opDrop)
		c.i64Const(int64(wc.mod.internString("[]")))
		return nil
	}
	if ex.TypeName == "screen.frame_state" {
		wc.emitBuildFrameStateFromBuf(c)
		return nil
	}
	return wc.emitExpr(c, ex.Target, wasmTypeInfo{kind: wkText})
}

func (wc *wasmCompiler) encodeNumBounds(bounds []resolvedBound) uint32 {
	buf := make([]byte, 4+len(bounds)*16)
	binary.LittleEndian.PutUint32(buf[0:4], uint32(len(bounds)))
	for i, b := range bounds {
		off := 4 + i*16
		var opCode uint32
		switch b.op {
		case "<":
			opCode = 0
		case "<=":
			opCode = 1
		case ">":
			opCode = 2
		case ">=":
			opCode = 3
		}
		binary.LittleEndian.PutUint32(buf[off:off+4], opCode)
		binary.LittleEndian.PutUint64(buf[off+8:off+16], math.Float64bits(b.val))
	}
	return wc.mod.allocStaticBytes(buf)
}

func (wc *wasmCompiler) encodeDomainPattern(pat *resolvedTextPattern) uint32 {
	if pat == nil {
		buf := make([]byte, 4)
		return wc.mod.allocStaticBytes(buf)
	}
	buf := make([]byte, 4+len(pat.segs)*16)
	binary.LittleEndian.PutUint32(buf[0:4], uint32(len(pat.segs)))
	for i, seg := range pat.segs {
		off := 4 + i*16
		if seg.isLiteral {
			binary.LittleEndian.PutUint32(buf[off:off+4], 0)
			binary.LittleEndian.PutUint32(buf[off+4:off+8], 1)
			packed := wc.mod.internString(seg.literal)
			binary.LittleEndian.PutUint32(buf[off+8:off+12], uint32(packed>>32))
			binary.LittleEndian.PutUint32(buf[off+12:off+16], uint32(packed))
		} else {
			binary.LittleEndian.PutUint32(buf[off:off+4], 1)
			rep := seg.repeat
			if rep < 1 {
				rep = 1
			}
			binary.LittleEndian.PutUint32(buf[off+4:off+8], uint32(rep))
			// Sort string literal alternatives longest-first so prefix alternatives don't shadow longer matches.
			vars := make([]resolvedUnionVariant, len(seg.subVariants))
			copy(vars, seg.subVariants)
			sort.SliceStable(vars, func(a, b int) bool {
				if vars[a].kind == variantStringLit && vars[b].kind == variantStringLit {
					return len(vars[a].strVal) > len(vars[b].strVal)
				}
				return vars[a].kind < vars[b].kind
			})
			altBuf := make([]byte, len(vars)*12)
			for ai, sv := range vars {
				aOff := ai * 12
				if sv.kind == variantStringLit {
					binary.LittleEndian.PutUint32(altBuf[aOff:aOff+4], 0)
					packed := wc.mod.internString(sv.strVal)
					binary.LittleEndian.PutUint32(altBuf[aOff+4:aOff+8], uint32(packed>>32))
					binary.LittleEndian.PutUint32(altBuf[aOff+8:aOff+12], uint32(packed))
				} else if sv.kind == variantTextPattern && sv.textPattern != nil {
					binary.LittleEndian.PutUint32(altBuf[aOff:aOff+4], 1)
					subPtr := wc.encodeDomainPattern(sv.textPattern)
					binary.LittleEndian.PutUint32(altBuf[aOff+4:aOff+8], subPtr)
				}
			}
			altsPtr := wc.mod.allocStaticBytes(altBuf)
			binary.LittleEndian.PutUint32(buf[off+8:off+12], altsPtr)
			binary.LittleEndian.PutUint32(buf[off+12:off+16], uint32(len(vars)))
		}
	}
	return wc.mod.allocStaticBytes(buf)
}

func (wc *wasmCompiler) emitCheckVariants(c *wasmCodeBuf, valLocal uint32, vt wasmTypeInfo, variants []wasmUnionVariant) {
	okL := wc.allocLocal(wasmI32)
	c.i32Const(0)
	c.localSet(okL)
	for _, vr := range variants {
		if vt.kind == wkNum && vr.kind == wkNum {
			if vr.isBase || vr.name == "number" {
				c.i32Const(1)
				c.localSet(okL)
				continue
			}
			if vr.isRange {
				c.localGet(valLocal)
				c.i32Const(int32(wc.encodeNumBounds(vr.bounds)))
				c.call(wc.rt.fnCheckNumBounds)
			} else {
				c.localGet(valLocal)
				c.f64Const(vr.num)
				c.op(opF64Eq)
			}
			c.ifOp(wasmBlockVoid)
			c.i32Const(1)
			c.localSet(okL)
			c.op(opEnd)
		} else if vt.kind == wkText && vr.kind == wkText {
			if vr.isBase || vr.name == "text" {
				c.i32Const(1)
				c.localSet(okL)
				continue
			}
			if vr.isPattern && vr.pattern != nil {
				c.localGet(valLocal)
				c.i32Const(int32(wc.encodeDomainPattern(vr.pattern)))
				c.call(wc.rt.fnMatchDomainPattern)
			} else {
				c.localGet(valLocal)
				c.i64Const(int64(wc.mod.internString(vr.lit)))
				c.call(wc.rt.fnStrEq)
			}
			c.ifOp(wasmBlockVoid)
			c.i32Const(1)
			c.localSet(okL)
			c.op(opEnd)
		}
	}
	c.localGet(okL)
}

func (wc *wasmCompiler) emitValidateReturnValue(c *wasmCodeBuf) {
	if wc.curFn == nil || wc.curFn.decl == nil || wc.curFn.decl.ReturnType == "" {
		return
	}
	qualify := func(name string) string {
		if wc.curFn.modAlias != "" && !strings.Contains(name, ".") {
			if q := wc.curFn.modAlias + "." + name; wc.unions[q] != nil {
				return q
			}
		}
		return name
	}
	if wc.curFn.decl.ReturnElemType != "" {
		rt := wc.curFn.retType
		if rt.kind != wkList && rt.kind != wkSet && rt.kind != wkGrid {
			return
		}
		elemName := qualify(wc.curFn.decl.ReturnElemType)
		ul := wc.unions[elemName]
		if ul == nil || (rt.elemKind != wkNum && rt.elemKind != wkText) {
			return
		}
		elemType := wasmTypeInfo{kind: rt.elemKind, name: elemName}
		ptrL := wc.allocLocal(wasmI32)
		dataL := wc.allocLocal(wasmI32)
		lenL := wc.allocLocal(wasmI32)
		idxL := wc.allocLocal(wasmI32)
		elL := wc.allocLocal(elemType.wasmStorageType())
		c.localTee(ptrL)
		c.memOp(opI32Load, 2, 0)
		c.localSet(dataL)
		if rt.kind == wkGrid {
			c.localGet(ptrL)
			c.memOp(opI32Load, 2, 4)
			c.localGet(ptrL)
			c.memOp(opI32Load, 2, 8)
			c.op(opI32Mul)
		} else {
			c.localGet(ptrL)
			c.memOp(opI32Load, 2, 4)
		}
		c.localSet(lenL)
		c.i32Const(0)
		c.localSet(idxL)
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(idxL)
		c.localGet(lenL)
		c.op(opI32GeS)
		c.brIf(1)
		c.localGet(dataL)
		c.localGet(idxL)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		if elemType.wasmStorageType() == wasmF64 {
			c.memOp(opF64Load, 3, 0)
		} else {
			c.memOp(opI64Load, 3, 0)
		}
		c.localSet(elL)
		wc.emitCheckVariants(c, elL, elemType, ul.variants)
		c.op(opI32Eqz)
		c.ifOp(wasmBlockVoid)
		wc.rt.emitPanicConst(c, fmt.Sprintf("Invalid return element for %s", elemName))
		c.op(opEnd)
		c.localGet(idxL)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(idxL)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)
		c.localGet(ptrL)
		return
	}
	retName := qualify(wc.curFn.decl.ReturnType)
	ul := wc.unions[retName]
	if ul == nil {
		return
	}
	if wc.curFn.retType.kind == wkNum || wc.curFn.retType.kind == wkText {
		retL := wc.allocLocal(wc.curFn.retType.wasmStorageType())
		c.localSet(retL)
		wc.emitCheckVariants(c, retL, wc.curFn.retType, ul.variants)
		c.op(opI32Eqz)
		c.ifOp(wasmBlockVoid)
		wc.rt.emitPanicConst(c, fmt.Sprintf("Invalid return value for %s", retName))
		c.op(opEnd)
		c.localGet(retL)
		return
	}
	if wc.curFn.retType.kind == wkUnion {
		ptrL := wc.allocLocal(wasmI32)
		tagL := wc.allocLocal(wasmI32)
		c.localTee(ptrL)
		c.memOp(opI32Load, 2, 0)
		c.localSet(tagL)
		for _, vr := range ul.variants {
			if vr.kind == wkNum && vr.isRange {
				c.localGet(tagL)
				c.i32Const(vr.tag)
				c.op(opI32Eq)
				c.ifOp(wasmBlockVoid)
				c.localGet(ptrL)
				c.memOp(opF64Load, 3, 8)
				c.i32Const(int32(wc.encodeNumBounds(vr.bounds)))
				c.call(wc.rt.fnCheckNumBounds)
				c.op(opI32Eqz)
				c.ifOp(wasmBlockVoid)
				wc.rt.emitPanicConst(c, fmt.Sprintf("Invalid return value for %s", retName))
				c.op(opEnd)
				c.op(opEnd)
			} else if vr.kind == wkText && vr.isPattern && vr.pattern != nil {
				c.localGet(tagL)
				c.i32Const(vr.tag)
				c.op(opI32Eq)
				c.ifOp(wasmBlockVoid)
				c.localGet(ptrL)
				c.memOp(opI64Load, 3, 8)
				c.i32Const(int32(wc.encodeDomainPattern(vr.pattern)))
				c.call(wc.rt.fnMatchDomainPattern)
				c.op(opI32Eqz)
				c.ifOp(wasmBlockVoid)
				wc.rt.emitPanicConst(c, fmt.Sprintf("Invalid return value for %s", retName))
				c.op(opEnd)
				c.op(opEnd)
			}
		}
		c.localGet(ptrL)
	}
}

func (wc *wasmCompiler) emitCompareWasmI64(c *wasmCodeBuf, aI64, bI64 uint32, t wasmTypeInfo, cmpRes uint32) {
	switch t.kind {
	case wkText:
		c.localGet(aI64)
		c.localGet(bI64)
		c.call(wc.rt.fnStrCmp)
		c.localSet(cmpRes)
	case wkRec:
		lay := wc.records[t.name]
		if lay == nil {
			c.i32Const(0)
			c.localSet(cmpRes)
			return
		}
		pa := wc.allocLocal(wasmI32)
		pb := wc.allocLocal(wasmI32)
		c.localGet(aI64)
		c.op(opI32WrapI64)
		c.localSet(pa)
		c.localGet(bI64)
		c.op(opI32WrapI64)
		c.localSet(pb)
		c.i32Const(0)
		c.localSet(cmpRes)
		for _, rf := range lay.fields {
			c.localGet(cmpRes)
			c.op(opI32Eqz)
			c.ifOp(wasmBlockVoid)
			fa := wc.allocLocal(wasmI64)
			fb := wc.allocLocal(wasmI64)
			loadField := func(ptrL, dstL uint32) {
				c.localGet(ptrL)
				switch rf.typ.wasmStorageType() {
				case wasmF64:
					c.memOp(opF64Load, 3, rf.offset)
					c.op(opI64ReinterpretF64)
				case wasmI64:
					c.memOp(opI64Load, 3, rf.offset)
				default:
					c.memOp(opI32Load, 2, rf.offset)
					c.op(opI64ExtendI32U)
				}
				c.localSet(dstL)
			}
			loadField(pa, fa)
			loadField(pb, fb)
			wc.emitCompareWasmI64(c, fa, fb, rf.typ, cmpRes)
			c.op(opEnd)
		}
	case wkUnion:
		ul := wc.unions[t.name]
		if ul == nil {
			c.i32Const(0)
			c.localSet(cmpRes)
			return
		}
		pa := wc.allocLocal(wasmI32)
		pb := wc.allocLocal(wasmI32)
		tagA := wc.allocLocal(wasmI32)
		tagB := wc.allocLocal(wasmI32)
		rankA := wc.allocLocal(wasmI32)
		rankB := wc.allocLocal(wasmI32)
		c.localGet(aI64)
		c.op(opI32WrapI64)
		c.localTee(pa)
		c.memOp(opI32Load, 2, 0)
		c.localSet(tagA)
		c.localGet(bI64)
		c.op(opI32WrapI64)
		c.localTee(pb)
		c.memOp(opI32Load, 2, 0)
		c.localSet(tagB)

		rankOf := func(vr wasmUnionVariant) int32 {
			switch vr.kind {
			case wkNum:
				return 1
			case wkText:
				return 2
			case wkRec:
				return 3
			default:
				return 4
			}
		}
		c.i32Const(4)
		c.localSet(rankA)
		c.i32Const(4)
		c.localSet(rankB)
		for _, vr := range ul.variants {
			r := rankOf(vr)
			c.localGet(tagA)
			c.i32Const(vr.tag)
			c.op(opI32Eq)
			c.ifOp(wasmBlockVoid)
			c.i32Const(r)
			c.localSet(rankA)
			c.op(opEnd)
			c.localGet(tagB)
			c.i32Const(vr.tag)
			c.op(opI32Eq)
			c.ifOp(wasmBlockVoid)
			c.i32Const(r)
			c.localSet(rankB)
			c.op(opEnd)
		}

		c.localGet(rankA)
		c.localGet(rankB)
		c.op(opI32LtS)
		c.ifOp(wasmBlockVoid)
		c.i32Const(-1)
		c.localSet(cmpRes)
		c.op(opElse)
		c.localGet(rankA)
		c.localGet(rankB)
		c.op(opI32GtS)
		c.ifOp(wasmBlockVoid)
		c.i32Const(1)
		c.localSet(cmpRes)
		c.op(opElse)
		c.i32Const(0)
		c.localSet(cmpRes)
		vaL := wc.allocLocal(wasmI64)
		vbL := wc.allocLocal(wasmI64)
		c.localGet(pa)
		c.memOp(opI64Load, 3, 8)
		c.localSet(vaL)
		c.localGet(pb)
		c.memOp(opI64Load, 3, 8)
		c.localSet(vbL)

		c.localGet(rankA)
		c.i32Const(1)
		c.op(opI32Eq)
		c.ifOp(wasmBlockVoid)
		wc.emitCompareWasmI64(c, vaL, vbL, wasmTypeInfo{kind: wkNum}, cmpRes)
		c.op(opEnd)

		c.localGet(rankA)
		c.i32Const(2)
		c.op(opI32Eq)
		c.ifOp(wasmBlockVoid)
		wc.emitCompareWasmI64(c, vaL, vbL, wasmTypeInfo{kind: wkText}, cmpRes)
		c.op(opEnd)

		c.localGet(rankA)
		c.i32Const(3)
		c.op(opI32Eq)
		c.ifOp(wasmBlockVoid)
		for _, va := range ul.variants {
			if va.kind != wkRec {
				continue
			}
			c.localGet(tagA)
			c.i32Const(va.tag)
			c.op(opI32Eq)
			c.ifOp(wasmBlockVoid)
			for _, vb := range ul.variants {
				if vb.kind != wkRec {
					continue
				}
				c.localGet(tagB)
				c.i32Const(vb.tag)
				c.op(opI32Eq)
				c.ifOp(wasmBlockVoid)
				if va.name != vb.name {
					if va.name < vb.name {
						c.i32Const(-1)
					} else {
						c.i32Const(1)
					}
					c.localSet(cmpRes)
				} else {
					wc.emitCompareWasmI64(c, vaL, vbL, wasmTypeInfo{kind: wkRec, name: va.name}, cmpRes)
				}
				c.op(opEnd)
			}
			c.op(opEnd)
		}
		c.op(opEnd)
		c.op(opEnd)
		c.op(opEnd)
	default:
		c.i32Const(0)
		c.localSet(cmpRes)
		c.localGet(aI64)
		c.op(opF64ReinterpretI64)
		c.localGet(bI64)
		c.op(opF64ReinterpretI64)
		c.op(opF64Lt)
		c.ifOp(wasmBlockVoid)
		c.i32Const(-1)
		c.localSet(cmpRes)
		c.op(opElse)
		c.localGet(aI64)
		c.op(opF64ReinterpretI64)
		c.localGet(bI64)
		c.op(opF64ReinterpretI64)
		c.op(opF64Gt)
		c.ifOp(wasmBlockVoid)
		c.i32Const(1)
		c.localSet(cmpRes)
		c.op(opEnd)
		c.op(opEnd)
	}
}

func (wc *wasmCompiler) emitCheckUnionValue(c *wasmCodeBuf, valLocal uint32, vt wasmTypeInfo, unionName string) {
	ul := wc.unions[unionName]
	if ul == nil {
		c.i32Const(0)
		return
	}
	wc.emitCheckVariants(c, valLocal, vt, ul.variants)
}

func (wc *wasmCompiler) emitValidateRecordField(c *wasmCodeBuf, recName string, recPtrLocal uint32, rf wasmRecordField) {
	if rf.def == nil {
		return
	}
	var variants []wasmUnionVariant
	if len(rf.def.Allowed) > 0 {
		tmpU := &UnionDecl{Name: recName + "." + rf.name, Variants: rf.def.Allowed}
		wc.registerUnion(tmpU.Name, tmpU, "")
		if ul := wc.unions[tmpU.Name]; ul != nil {
			variants = ul.variants
		}
	} else if rf.def.Default != nil {
		switch de := rf.def.Default.(type) {
		case *NumberConstraintExpr:
			bounds := make([]resolvedBound, 0, len(de.Bounds))
			for _, b := range de.Bounds {
				if bv, ok := wc.evalWasmBoundNum(b.Value); ok {
					bounds = append(bounds, resolvedBound{op: b.Op, val: bv})
				}
			}
			variants = []wasmUnionVariant{{kind: wkNum, isRange: true, bounds: bounds}}
		case *TextPatternExpr:
			pat := wc.resolveWasmTextPattern(de, recName+"."+rf.name, "")
			variants = []wasmUnionVariant{{kind: wkText, isPattern: true, pattern: pat}}
		case *IdentExpr:
			if ul := wc.unions[de.Name]; ul != nil {
				variants = ul.variants
			}
		case *FieldExpr:
			if id, ok := de.Target.(*IdentExpr); ok {
				if ul := wc.unions[id.Name+"."+de.Field]; ul != nil {
					variants = ul.variants
				}
			}
		}
	}
	if len(variants) == 0 || (rf.typ.kind != wkNum && rf.typ.kind != wkText) {
		return
	}
	valL := wc.allocLocal(rf.typ.wasmStorageType())
	c.localGet(recPtrLocal)
	if rf.typ.wasmStorageType() == wasmF64 {
		c.memOp(opF64Load, 3, rf.offset)
	} else {
		c.memOp(opI64Load, 3, rf.offset)
	}
	c.localSet(valL)
	wc.emitCheckVariants(c, valL, rf.typ, variants)
	c.op(opI32Eqz)
	c.ifOp(wasmBlockVoid)
	wc.rt.emitPanicConst(c, fmt.Sprintf("Invalid value for %s.%s", recName, rf.name))
	c.op(opEnd)
}

func (wc *wasmCompiler) emitValueForField(c *wasmCodeBuf, valExpr Expr, targetType wasmTypeInfo) error {
	vt := wc.inferExprTypeWithEnv(valExpr, wc.curEnvTypes(), "")
	if targetType.kind == wkUnion && !(vt.kind == wkUnion && vt.name == targetType.name) {
		var tag int32
		var found bool
		if ul := wc.unions[targetType.name]; ul != nil {
			if s, ok := valExpr.(*StringExpr); ok {
				for _, vr := range ul.variants {
					if vr.kind == wkText && !vr.isBase && !vr.isPattern && vr.lit == s.Value {
						tag, found = vr.tag, true
						break
					}
				}
			} else if n, ok := valExpr.(*NumberExpr); ok {
				for _, vr := range ul.variants {
					if vr.kind == wkNum && !vr.isBase && !vr.isRange && vr.num == n.Value {
						tag, found = vr.tag, true
						break
					}
				}
			}
		}
		if !found {
			tag, found = wc.unionVariantTag(targetType.name, vt.name, vt.kind)
		}
		if found {
			boxPtr := wc.allocLocal(wasmI32)
			c.i32Const(16)
			c.call(wc.rt.fnAlloc)
			c.localTee(boxPtr)
			c.i32Const(tag)
			c.memOp(opI32Store, 2, 0)
			c.localGet(boxPtr)
			if err := wc.emitExpr(c, valExpr, vt); err != nil {
				return err
			}
			switch vt.wasmStorageType() {
			case wasmF64:
				c.op(opI64ReinterpretF64)
			case wasmI32:
				c.op(opI64ExtendI32U)
			}
			c.memOp(opI64Store, 3, 8)
			c.localGet(boxPtr)
			return nil
		}
	}
	if err := wc.emitExpr(c, valExpr, targetType); err != nil {
		return err
	}
	if targetType.wasmStorageType() == wasmI64 && vt.kind == wkNum {
		c.call(wc.rt.fnF64ToText)
	}
	return nil
}

func (wc *wasmCompiler) emitOpenScreenFromExpr(c *wasmCodeBuf, scrExpr Expr) error {
	scrT := wasmTypeInfo{kind: wkRec, name: "screen.screen"}
	scrPtr := wc.allocLocal(wasmI32)
	if err := wc.emitExpr(c, scrExpr, scrT); err != nil {
		return err
	}
	c.localSet(scrPtr)
	lay := wc.records["screen.screen"]
	// Parse win.fps (text like "60" or "unlimited") -> f64 (default 60.0 if <= 0 or non-numeric)
	okPtr := wc.allocLocal(wasmI32)
	fpsVal := wc.allocLocal(wasmF64)
	c.i32Const(8)
	c.call(wc.rt.fnAlloc)
	c.localSet(okPtr)
	c.localGet(scrPtr)
	c.memOp(opI64Load, 3, lay.byName["fps"].offset)
	c.localGet(okPtr)
	c.call(wc.rt.fnTextToF64)
	c.localSet(fpsVal)
	c.localGet(okPtr)
	c.memOp(opI32Load, 2, 0)
	c.op(opI32Eqz)
	c.ifOp(wasmBlockVoid)
	c.f64Const(60)
	c.localSet(fpsVal)
	c.op(opEnd)
	c.localGet(fpsVal)
	c.f64Const(0)
	c.op(opF64Le)
	c.ifOp(wasmBlockVoid)
	c.f64Const(60)
	c.localSet(fpsVal)
	c.op(opEnd)

	c.localGet(scrPtr)
	c.memOp(opF64Load, 3, lay.byName["width"].offset)
	c.localGet(scrPtr)
	c.memOp(opF64Load, 3, lay.byName["height"].offset)
	c.localGet(scrPtr)
	c.memOp(opI64Load, 3, lay.byName["title"].offset)
	titleTmp := wc.allocLocal(wasmI64)
	c.localTee(titleTmp)
	emitUnpackPtr(c)
	c.localGet(titleTmp)
	emitUnpackLen(c)
	c.localGet(fpsVal)
	c.call(wc.rt.impOpenScreen)
	c.i32Const(1)
	c.globalSet(wc.screenOpenedGlob)
	return nil
}

func (wc *wasmCompiler) emitDrawShapeItem(c *wasmCodeBuf, itemLocal uint32, itemType wasmTypeInfo) {
	buf := wc.allocLocal(wasmI32)
	pos := wc.allocLocal(wasmI32)
	c.i32Const(72)
	c.call(wc.rt.fnAlloc)
	c.localSet(buf)

	emitRecordOp := func(recLocal uint32, opcode byte, recName string) {
		lay := wc.records[recName]
		if lay == nil {
			return
		}
		c.localGet(buf)
		c.i32Const(int32(opcode))
		c.memOp(opI32Store8, 0, 0)
		c.localGet(buf)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(pos)

		storeF64 := func(field string) {
			rf := lay.byName[field]
			c.localGet(pos)
			c.localGet(recLocal)
			c.memOp(opF64Load, 3, rf.offset)
			c.memOp(opF64Store, 3, 0)
			c.localGet(pos)
			c.i32Const(8)
			c.op(opI32Add)
			c.localSet(pos)
		}
		storeStyle := func() {
			rf := lay.byName["style"]
			solidStr := wc.mod.internString("solid")
			c.localGet(pos)
			c.localGet(recLocal)
			c.memOp(opI64Load, 3, rf.offset)
			c.i64Const(int64(solidStr))
			c.call(wc.rt.fnStrEq)
			c.memOp(opI32Store8, 0, 0)
			c.localGet(pos)
			c.i32Const(1)
			c.op(opI32Add)
			c.localSet(pos)
		}
		storeText := func(field string) {
			rf := lay.byName[field]
			c.localGet(pos)
			c.localGet(recLocal)
			c.memOp(opI64Load, 3, rf.offset)
			emitUnpackPtr(c)
			c.memOp(opI32Store, 2, 0)
			c.localGet(pos)
			c.localGet(recLocal)
			c.memOp(opI64Load, 3, rf.offset)
			emitUnpackLen(c)
			c.memOp(opI32Store, 2, 4)
			c.localGet(pos)
			c.i32Const(8)
			c.op(opI32Add)
			c.localSet(pos)
		}

		switch opcode {
		case 1:
			storeF64("x")
			storeF64("y")
			storeF64("size")
			storeF64("stroke")
			storeStyle()
			storeText("color")
		case 2:
			storeF64("x")
			storeF64("y")
			storeF64("width")
			storeF64("height")
			storeF64("stroke")
			storeStyle()
			storeText("color")
		case 3:
			storeF64("x1")
			storeF64("y1")
			storeF64("x2")
			storeF64("y2")
			storeF64("width")
			storeText("color")
		case 4:
			storeF64("x1")
			storeF64("y1")
			storeF64("x2")
			storeF64("y2")
			storeF64("x3")
			storeF64("y3")
			storeF64("stroke")
			storeStyle()
			storeText("color")
		case 5:
			storeF64("x")
			storeF64("y")
			storeF64("size")
			storeText("content")
			storeText("color")
		}
		c.localGet(buf)
		c.localGet(pos)
		c.localGet(buf)
		c.op(opI32Sub)
		c.call(wc.rt.impDrawShape)
	}

	if itemType.kind == wkUnion {
		tagL := wc.allocLocal(wasmI32)
		payL := wc.allocLocal(wasmI32)
		c.localGet(itemLocal)
		c.memOp(opI32Load, 2, 0)
		c.localSet(tagL)
		c.localGet(itemLocal)
		c.memOp(opI32Load, 2, 8)
		c.localSet(payL)
		for idx, recName := range []string{"screen.circle", "screen.box", "screen.line", "screen.triangle", "screen.label"} {
			c.localGet(tagL)
			c.i32Const(int32(idx + 1))
			c.op(opI32Eq)
			c.ifOp(wasmBlockVoid)
			emitRecordOp(payL, byte(idx+1), recName)
			c.op(opEnd)
		}
		return
	}

	switch itemType.name {
	case "screen.circle":
		emitRecordOp(itemLocal, 1, "screen.circle")
	case "screen.box":
		emitRecordOp(itemLocal, 2, "screen.box")
	case "screen.line":
		emitRecordOp(itemLocal, 3, "screen.line")
	case "screen.triangle":
		emitRecordOp(itemLocal, 4, "screen.triangle")
	case "screen.label":
		emitRecordOp(itemLocal, 5, "screen.label")
	}
}

func (wc *wasmCompiler) emitCallExpr(c *wasmCodeBuf, ex *CallExpr) error {
	if ex.Module == "screen" {
		switch ex.Callee {
		case "open":
			if len(ex.Args) >= 1 {
				if err := wc.emitOpenScreenFromExpr(c, ex.Args[0]); err != nil {
					return err
				}
			}
			return nil
		case "present":
			if len(ex.Args) >= 1 {
				c.globalGet(wc.screenOpenedGlob)
				c.op(opI32Eqz)
				c.ifOp(wasmBlockVoid)
				if err := wc.emitOpenScreenFromExpr(c, ex.Args[0]); err != nil {
					return err
				}
				c.op(opEnd)
			}
			if len(ex.Args) >= 2 {
				if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkRec, name: "screen.scene"}); err != nil {
					return err
				}
				c.call(wc.rt.fnPresentScene)
			}
			c.i64Const(int64(wc.mod.internString("{}")))
			return nil
		case "clear":
			if len(ex.Args) >= 1 {
				c.globalGet(wc.screenOpenedGlob)
				c.op(opI32Eqz)
				c.ifOp(wasmBlockVoid)
				if err := wc.emitOpenScreenFromExpr(c, ex.Args[0]); err != nil {
					return err
				}
				c.op(opEnd)
			}
			if len(ex.Args) >= 2 {
				bgTmp := wc.allocLocal(wasmI64)
				if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
					return err
				}
				c.localTee(bgTmp)
				emitUnpackPtr(c)
				c.localGet(bgTmp)
				emitUnpackLen(c)
				c.call(wc.rt.impClearScreen)
			}
			return nil
		case "draw":
			if len(ex.Args) >= 1 {
				c.globalGet(wc.screenOpenedGlob)
				c.op(opI32Eqz)
				c.ifOp(wasmBlockVoid)
				if err := wc.emitOpenScreenFromExpr(c, ex.Args[0]); err != nil {
					return err
				}
				c.op(opEnd)
			}
			if len(ex.Args) >= 2 {
				dt := wc.inferExprTypeWithEnv(ex.Args[1], wc.curEnvTypes(), "")
				if dt.kind == wkList {
					listLocal := wc.allocLocal(wasmI32)
					nLocal := wc.allocLocal(wasmI32)
					dataLocal := wc.allocLocal(wasmI32)
					iLocal := wc.allocLocal(wasmI32)
					elLocal := wc.allocLocal(wasmI32)
					if err := wc.emitExpr(c, ex.Args[1], dt); err != nil {
						return err
					}
					c.localTee(listLocal)
					c.memOp(opI32Load, 2, 4)
					c.localSet(nLocal)
					c.localGet(listLocal)
					c.memOp(opI32Load, 2, 0)
					c.localSet(dataLocal)
					c.i32Const(0)
					c.localSet(iLocal)
					c.block(wasmBlockVoid)
					c.loop(wasmBlockVoid)
					c.localGet(iLocal)
					c.localGet(nLocal)
					c.op(opI32GeS)
					c.brIf(1)
					c.localGet(dataLocal)
					c.localGet(iLocal)
					c.i32Const(8)
					c.op(opI32Mul)
					c.op(opI32Add)
					c.memOp(opI32Load, 2, 0)
					c.localSet(elLocal)
					wc.emitDrawShapeItem(c, elLocal, wasmTypeInfo{kind: dt.elemKind, name: dt.name})
					c.localGet(iLocal)
					c.i32Const(1)
					c.op(opI32Add)
					c.localSet(iLocal)
					c.br(0)
					c.op(opEnd)
					c.op(opEnd)
				} else {
					itemLocal := wc.allocLocal(wasmI32)
					if err := wc.emitExpr(c, ex.Args[1], dt); err != nil {
						return err
					}
					c.localSet(itemLocal)
					wc.emitDrawShapeItem(c, itemLocal, dt)
				}
			}
			return nil
		case "show":
			if len(ex.Args) >= 1 {
				c.globalGet(wc.screenOpenedGlob)
				c.op(opI32Eqz)
				c.ifOp(wasmBlockVoid)
				if err := wc.emitOpenScreenFromExpr(c, ex.Args[0]); err != nil {
					return err
				}
				c.op(opEnd)
			}
			wc.emitBuildFrameStateFromBuf(c)
			return nil
		}
	}
	if ex.Module == "system" {
		switch ex.Callee {
		case "exit":
			at := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if at.kind == wkNum {
				if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
					return err
				}
				c.call(wc.rt.impSysExitCode)
			} else {
				msgL := wc.allocLocal(wasmI64)
				if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
					return err
				}
				c.localTee(msgL)
				emitUnpackPtr(c)
				c.localGet(msgL)
				emitUnpackLen(c)
				c.call(wc.rt.impSysExitMsg)
			}
			c.op(opUnreachable)
			return nil
		case "run":
			cmdL := wc.allocLocal(wasmI32)
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkRec, name: "system.command"}); err != nil {
				return err
			}
			c.localSet(cmdL)
			repL := wc.allocLocal(wasmI32)
			c.i32Const(24)
			c.call(wc.rt.fnAlloc)
			c.localTee(repL)
			c.localGet(cmdL)
			c.localGet(repL)
			c.call(wc.rt.impSysRun)
			return nil
		case "remove":
			pL := wc.allocLocal(wasmI64)
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			c.localTee(pL)
			emitUnpackPtr(c)
			c.localGet(pL)
			emitUnpackLen(c)
			c.call(wc.rt.impSysRemove)
			return nil
		}
	}
	if ex.Module == "random" {
		switch ex.Callee {
		case "roll":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			c.op(opI64TruncF64S)
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			c.op(opI64TruncF64S)
			c.call(wc.rt.impRandomInt)
			c.op(opF64ConvertI64S)
			return nil
		case "pick":
			lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			listTmp := wc.allocLocal(wasmI32)
			if err := wc.emitExpr(c, ex.Args[0], lt); err != nil {
				return err
			}
			c.localTee(listTmp)
			c.i64Const(1)
			c.localGet(listTmp)
			c.memOp(opI32Load, 2, 4)
			c.op(opI64ExtendI32U)
			c.call(wc.rt.impRandomInt)
			c.op(opF64ConvertI64S)
			c.call(wc.rt.fnListGet)
			if lt.elemKind == wkNum {
				c.op(opF64ReinterpretI64)
			} else if lt.elemKind != wkText {
				c.op(opI32WrapI64)
			}
			return nil
		case "shuffle":
			lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			return wc.emitExpr(c, ex.Args[0], lt)
		}
	}
	if ex.Module == "synth" {
		switch ex.Callee {
		case "stop":
			c.call(wc.rt.impStopMelody)
			return nil
		case "play":
			if len(ex.Args) >= 1 {
				lay := wc.records["synth.melody"]
				if lay == nil {
					return nil
				}
				melTmp := wc.allocLocal(wasmI32)
				if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkRec, name: "synth.melody"}); err != nil {
					return err
				}
				c.localSet(melTmp)

				// notes listPtr (i32)
				c.localGet(melTmp)
				c.memOp(opI32Load, 2, lay.byName["notes"].offset)
				// bpm (f64)
				c.localGet(melTmp)
				c.memOp(opF64Load, 3, lay.byName["bpm"].offset)
				// wave ptr (i32), wave len (i32)
				waveTmp := wc.allocLocal(wasmI64)
				c.localGet(melTmp)
				c.memOp(opI64Load, 3, lay.byName["wave"].offset)
				c.localTee(waveTmp)
				emitUnpackPtr(c)
				c.localGet(waveTmp)
				emitUnpackLen(c)
				// volume (f64)
				c.localGet(melTmp)
				c.memOp(opF64Load, 3, lay.byName["volume"].offset)
				// isForever (i32)
				c.localGet(melTmp)
				c.memOp(opI64Load, 3, lay.byName["repeat"].offset)
				c.i64Const(int64(wc.mod.internString("forever")))
				c.call(wc.rt.fnStrEq)
				c.call(wc.rt.impPlayMelody)
			}
			return nil
		}
	}

	if ex.Module == "" {
		switch ex.Callee {
		case "abs", "floor", "round":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			switch ex.Callee {
			case "abs":
				c.op(opF64Abs)
			case "floor":
				c.op(opF64Floor)
			case "round":
				c.op(opF64Nearest)
			}
			return nil
		case "min", "max":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			if ex.Callee == "min" {
				c.op(opF64Min)
			} else {
				c.op(opF64Max)
			}
			return nil
		case "ask":
			pL := wc.allocLocal(wasmI64)
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			c.localTee(pL)
			emitUnpackPtr(c)
			c.localGet(pL)
			emitUnpackLen(c)
			c.call(wc.rt.impAsk)
			return nil
		case "load":
			return wc.emitLoadCall(c, ex.Args[0], false, nil)
		case "save":
			return wc.emitSaveCall(c, ex.Args[0], ex.Args[1], false)
		case "insert", "update":
			mt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			kT := wasmTypeInfo{kind: mt.keyKind, name: mt.keyName}
			if kT.kind == wkVoid {
				kT = wasmTypeInfo{kind: wkText}
			}
			vT := wasmTypeInfo{kind: mt.elemKind, name: mt.name}
			if vT.kind == wkVoid {
				vT = wasmTypeInfo{kind: wkText}
			}
			isTextKey := int32(0)
			if kT.kind == wkText {
				isTextKey = 1
			}
			if err := wc.emitExpr(c, ex.Args[0], mt); err != nil {
				return err
			}
			if err := wc.emitExprAsI64(c, ex.Args[1], kT); err != nil {
				return err
			}
			if err := wc.emitExprAsI64(c, ex.Args[2], vT); err != nil {
				return err
			}
			c.i32Const(isTextKey)
			if ex.Callee == "insert" {
				c.call(wc.rt.fnMapInsert)
			} else {
				c.call(wc.rt.fnMapUpdate)
			}
			return nil
		case "include":
			st := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			eT := wasmTypeInfo{kind: st.elemKind, name: st.name}
			if eT.kind == wkVoid {
				eT = wc.inferExprTypeWithEnv(ex.Args[1], wc.curEnvTypes(), "")
			}
			if err := wc.emitExpr(c, ex.Args[0], st); err != nil {
				return err
			}
			if err := wc.emitExprAsI64(c, ex.Args[1], eT); err != nil {
				return err
			}
			c.i32Const(setElemMode(eT.kind))
			c.i32Const(wc.encodeRecordEqDesc(eT))
			c.call(wc.rt.fnSetInclude)
			return nil
		case "exclude":
			mt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if mt.kind == wkSet {
				eT := wasmTypeInfo{kind: mt.elemKind, name: mt.name}
				if eT.kind == wkVoid {
					eT = wc.inferExprTypeWithEnv(ex.Args[1], wc.curEnvTypes(), "")
				}
				if err := wc.emitExpr(c, ex.Args[0], mt); err != nil {
					return err
				}
				if err := wc.emitExprAsI64(c, ex.Args[1], eT); err != nil {
					return err
				}
				c.i32Const(setElemMode(eT.kind))
				c.i32Const(wc.encodeRecordEqDesc(eT))
				c.call(wc.rt.fnSetExclude)
				return nil
			}
			kT := wasmTypeInfo{kind: mt.keyKind, name: mt.keyName}
			if kT.kind == wkVoid {
				kT = wasmTypeInfo{kind: wkText}
			}
			isTextKey := int32(0)
			if kT.kind == wkText {
				isTextKey = 1
			}
			if err := wc.emitExpr(c, ex.Args[0], mt); err != nil {
				return err
			}
			if err := wc.emitExprAsI64(c, ex.Args[1], kT); err != nil {
				return err
			}
			c.i32Const(isTextKey)
			c.call(wc.rt.fnMapExclude)
			return nil
		case "merge":
			mt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if mt.kind == wkSet {
				if err := wc.emitExpr(c, ex.Args[0], mt); err != nil {
					return err
				}
				if err := wc.emitExpr(c, ex.Args[1], mt); err != nil {
					return err
				}
				c.i32Const(setElemMode(mt.elemKind))
				c.i32Const(wc.encodeRecordEqDesc(wasmTypeInfo{kind: mt.elemKind, name: mt.name}))
				c.call(wc.rt.fnSetMerge)
				return nil
			}
			isTextKey := int32(0)
			if mt.keyKind == wkText || mt.keyKind == wkVoid {
				isTextKey = 1
			}
			if err := wc.emitExpr(c, ex.Args[0], mt); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], mt); err != nil {
				return err
			}
			c.i32Const(isTextKey)
			c.call(wc.rt.fnMapMerge)
			return nil
		case "keys":
			mt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if err := wc.emitExpr(c, ex.Args[0], mt); err != nil {
				return err
			}
			c.memOp(opI32Load, 2, 0)
			return nil
		case "size":
			at := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if err := wc.emitExpr(c, ex.Args[0], at); err != nil {
				return err
			}
			if at.kind == wkText {
				c.call(wc.rt.fnUtf8RuneLen)
				c.op(opF64ConvertI32U)
			} else if at.kind == wkGrid {
				c.call(wc.rt.fnGridSize)
			} else if at.kind == wkMap {
				c.memOp(opI32Load, 2, 0)
				c.call(wc.rt.fnListLen)
			} else {
				c.call(wc.rt.fnListLen)
			}
			return nil
		case "count":
			lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if lt.kind == wkGrid {
				if err := wc.emitExpr(c, ex.Args[0], lt); err != nil {
					return err
				}
				if lt.elemKind == wkText {
					if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
						return err
					}
					c.call(wc.rt.fnGridCountText)
				} else {
					if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
						return err
					}
					c.call(wc.rt.fnGridCountNum)
				}
				return nil
			}
			srcL := wc.allocLocal(wasmI32)
			if err := wc.emitExpr(c, ex.Args[0], lt); err != nil {
				return err
			}
			c.localTee(srcL)
			c.memOp(opI32Load, 2, 4)
			nL := wc.allocLocal(wasmI32)
			c.localSet(nL)
			c.localGet(srcL)
			c.memOp(opI32Load, 2, 0)
			dL := wc.allocLocal(wasmI32)
			c.localSet(dL)
			isText := lt.elemKind == wkText
			var needleNumL, needleTxtL uint32
			if isText {
				needleTxtL = wc.allocLocal(wasmI64)
				if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
					return err
				}
				c.localSet(needleTxtL)
			} else {
				needleNumL = wc.allocLocal(wasmF64)
				if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
					return err
				}
				c.localSet(needleNumL)
			}
			iL := wc.allocLocal(wasmI32)
			hitsL := wc.allocLocal(wasmI32)
			c.i32Const(0)
			c.localSet(iL)
			c.i32Const(0)
			c.localSet(hitsL)
			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(nL)
			c.op(opI32GeS)
			c.brIf(1)
			c.localGet(dL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			if isText {
				c.localGet(needleTxtL)
				c.call(wc.rt.fnStrEq)
			} else {
				c.op(opF64ReinterpretI64)
				c.localGet(needleNumL)
				c.op(opF64Eq)
			}
			c.ifOp(wasmBlockVoid)
			c.localGet(hitsL)
			c.i32Const(1)
			c.op(opI32Add)
			c.localSet(hitsL)
			c.op(opEnd)
			c.localGet(iL)
			c.i32Const(1)
			c.op(opI32Add)
			c.localSet(iL)
			c.br(0)
			c.op(opEnd)
			c.op(opEnd)
			c.localGet(hitsL)
			c.op(opF64ConvertI32S)
			return nil
		case "range":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			c.call(wc.rt.fnListRange)
			return nil
		case "concat":
			lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if err := wc.emitExpr(c, ex.Args[0], lt); err != nil {
				return err
			}
			argT := wc.inferExprTypeWithEnv(ex.Args[1], wc.curEnvTypes(), "")
			outL := wc.allocLocal(wasmI32)
			srcL := wc.allocLocal(wasmI32)
			nL := wc.allocLocal(wasmI32)
			dL := wc.allocLocal(wasmI32)
			iL := wc.allocLocal(wasmI32)
			c.localSet(outL)
			if err := wc.emitExpr(c, ex.Args[1], argT); err != nil {
				return err
			}
			c.localTee(srcL)
			c.memOp(opI32Load, 2, 4)
			c.localSet(nL)
			c.localGet(srcL)
			c.memOp(opI32Load, 2, 0)
			c.localSet(dL)
			c.i32Const(0)
			c.localSet(iL)
			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(nL)
			c.op(opI32GeS)
			c.brIf(1)
			c.localGet(outL)
			c.localGet(dL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			c.call(wc.rt.fnListPush)
			c.localSet(outL)
			c.localGet(iL)
			c.i32Const(1)
			c.op(opI32Add)
			c.localSet(iL)
			c.br(0)
			c.op(opEnd)
			c.op(opEnd)
			c.localGet(outL)
			return nil
		case "append":
			lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if err := wc.emitExpr(c, ex.Args[0], lt); err != nil {
				return err
			}
			argT := wc.inferExprTypeWithEnv(ex.Args[1], wc.curEnvTypes(), "")
			// Handle union element wrapping when appending a concrete shape record into sequence<screen.shape>
			if lt.name == "screen.shape" && argT.kind == wkRec {
				if ul := wc.unions["screen.shape"]; ul != nil {
					var tag int32 = 1
					for _, vr := range ul.variants {
						if vr.name == argT.name || strings.HasSuffix(argT.name, "."+vr.name) {
							tag = vr.tag
							break
						}
					}
					recTmp := wc.allocLocal(wasmI32)
					if err := wc.emitExpr(c, ex.Args[1], argT); err != nil {
						return err
					}
					c.localSet(recTmp)
					uTmp := wc.allocLocal(wasmI32)
					c.i32Const(16)
					c.call(wc.rt.fnAlloc)
					c.localTee(uTmp)
					c.i32Const(tag)
					c.memOp(opI32Store, 2, 0)
					c.localGet(uTmp)
					c.localGet(recTmp)
					c.memOp(opI32Store, 2, 8)
					c.localGet(uTmp)
					c.op(opI64ExtendI32U)
					c.call(wc.rt.fnListPush)
					return nil
				}
			}
			if err := wc.emitExprAsI64(c, ex.Args[1], argT); err != nil {
				return err
			}
			c.call(wc.rt.fnListPush)
			return nil
		case "sum":
			at := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if at.kind == wkGrid {
				if err := wc.emitExpr(c, ex.Args[0], at); err != nil {
					return err
				}
				c.call(wc.rt.fnGridSum)
				return nil
			}
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, elemKind: wkNum}); err != nil {
				return err
			}
			c.call(wc.rt.fnListSum)
			return nil
		case "avg":
			at := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if at.kind == wkGrid {
				if err := wc.emitExpr(c, ex.Args[0], at); err != nil {
					return err
				}
				c.call(wc.rt.fnGridAvg)
				return nil
			}
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, elemKind: wkNum}); err != nil {
				return err
			}
			c.call(wc.rt.fnListAvg)
			return nil
		case "sort":
			lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if err := wc.emitExpr(c, ex.Args[0], lt); err != nil {
				return err
			}
			if lt.elemKind == wkText {
				c.call(wc.rt.fnListSortText)
			} else {
				c.call(wc.rt.fnListSortNum)
			}
			return nil
		case "slice":
			at := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if err := wc.emitExpr(c, ex.Args[0], at); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[2], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			if at.kind == wkText {
				c.call(wc.rt.fnStrSlice)
			} else {
				c.call(wc.rt.fnListSlice)
			}
			return nil
		case "trim", "upper", "lower":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			switch ex.Callee {
			case "trim":
				c.call(wc.rt.fnStrTrim)
			case "upper":
				c.call(wc.rt.fnStrUpper)
			case "lower":
				c.call(wc.rt.fnStrLower)
			}
			return nil
		case "contains":
			cType := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if cType.kind == wkMap {
				kT := wasmTypeInfo{kind: cType.keyKind, name: cType.keyName}
				if kT.kind == wkVoid {
					kT = wasmTypeInfo{kind: wkText}
				}
				isTextKey := int32(0)
				if kT.kind == wkText {
					isTextKey = 1
				}
				if err := wc.emitExpr(c, ex.Args[0], cType); err != nil {
					return err
				}
				if err := wc.emitExprAsI64(c, ex.Args[1], kT); err != nil {
					return err
				}
				c.i32Const(isTextKey)
				c.call(wc.rt.fnMapFindIdx)
				c.i32Const(0)
				c.op(opI32GeS)
				return nil
			}
			if cType.kind == wkGrid {
				if err := wc.emitExpr(c, ex.Args[0], cType); err != nil {
					return err
				}
				if cType.elemKind == wkText {
					if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
						return err
					}
					c.call(wc.rt.fnGridContainsText)
				} else {
					if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
						return err
					}
					c.call(wc.rt.fnGridContainsNum)
				}
				return nil
			}
			if cType.kind == wkList || cType.kind == wkSet {
				if cType.kind == wkSet {
					eT := wasmTypeInfo{kind: cType.elemKind, name: cType.name}
					if eT.kind == wkVoid {
						eT = wc.inferExprTypeWithEnv(ex.Args[1], wc.curEnvTypes(), "")
					}
					if err := wc.emitExpr(c, ex.Args[0], cType); err != nil {
						return err
					}
					if err := wc.emitExprAsI64(c, ex.Args[1], eT); err != nil {
						return err
					}
					c.i32Const(setElemMode(eT.kind))
					c.i32Const(wc.encodeRecordEqDesc(eT))
					c.call(wc.rt.fnSetFindIdx)
					c.i32Const(0)
					c.op(opI32GeS)
					return nil
				}
				if err := wc.emitExpr(c, ex.Args[0], cType); err != nil {
					return err
				}
				if cType.elemKind == wkText {
					if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
						return err
					}
					c.call(wc.rt.fnListContainsText)
				} else {
					if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
						return err
					}
					c.call(wc.rt.fnListContainsNum)
				}
				return nil
			}
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			c.call(wc.rt.fnStrContains)
			return nil
		case "split":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			c.call(wc.rt.fnStrSplit)
			return nil
		case "join":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, elemKind: wkText}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			c.call(wc.rt.fnStrJoin)
			return nil
		case "replace":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[2], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			c.call(wc.rt.fnStrReplace)
			return nil
		case "close":
			if wc.hasScreenLoop {
				c.i32Const(0)
				c.globalSet(wc.activeGlobal)
			}
			return nil
		}
	}

	key := ex.Callee
	if ex.Module != "" {
		key = ex.Module + ":" + ex.Callee
	}
	fi := wc.funcs[key]
	if fi == nil && wc.curFn != nil && wc.curFn.modAlias != "" && ex.Module == "" {
		fi = wc.funcs[wc.curFn.modAlias+":"+ex.Callee]
	}
	if fi == nil {
		return fmt.Errorf("wasm: unsupported or unknown function %q", key)
	}
	for i, arg := range ex.Args {
		pt := wasmTypeInfo{kind: wkNum}
		if i < len(fi.paramTypes) {
			pt = fi.paramTypes[i]
		}
		if err := wc.emitExpr(c, arg, pt); err != nil {
			return err
		}
	}
	c.call(fi.fnIdx)
	return nil
}

// Helper for unused strings import check
var _ = strings.TrimSpace
