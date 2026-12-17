package ease

import (
	"encoding/binary"
	"fmt"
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
	gIdx := wc.mod.addGlobal(wt.wasmStorageType(), initOp)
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

func (wc *wasmCompiler) emitLoopStmt(c *wasmCodeBuf, s *LoopStmt) error {
	idxSlot := wc.ensureVar("it.index", wasmTypeInfo{kind: wkNum})
	if s.Iterable == nil {
		// Infinite loop with `-> end`
		cnt := wc.allocLocal(wasmF64)
		c.f64Const(1)
		c.localSet(cnt)
		c.block()
		c.loop()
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

		c.block()
		c.loop()
		c.localGet(iL)
		c.localGet(totalL)
		c.op(opI32GeS)
		c.brIf()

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

	c.block()
	c.loop()
	c.localGet(iLocal)
	c.localGet(nLocal)
	c.op(opI32GeS)
	c.brIf()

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

		c.block()
		c.loop()
		c.localGet(iL)
		c.localGet(totalL)
		c.op(opI32GeS)
		c.brIf()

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

	c.block()
	c.loop()
	c.localGet(iL)
	c.localGet(nLocal)
	c.op(opI32GeS)
	c.brIf()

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
