package ease

import (
	"sort"
	"strings"
)

func isPureParallelStmtKind(st Stmt) bool {
	switch st.(type) {
	case *SayStmt, *SpawnStmt:
		return false
	}
	return true
}

func (wc *wasmCompiler) isPureParallelCall(ex *CallExpr, visited map[uint32]bool) bool {
	modName := wc.resolveStdModuleName(ex.Module)
	switch modName {
	case "screen", "system", "random", "synth":
		return false
	case "":
		if ex.Callee == "ask" || ex.Callee == "close" {
			return false
		}
	}
	key := ex.Callee
	if ex.Module != "" {
		key = ex.Module + ":" + ex.Callee
	}
	fi := wc.funcs[key]
	if fi == nil || visited[fi.fnIdx] {
		return true
	}
	visited[fi.fnIdx] = true
	for _, st := range fi.decl.Body {
		pure := walkStmt(st, isPureParallelStmtKind, func(ce Expr) bool {
			return wc.isPureParallelExpr(ce, visited)
		})
		if !pure {
			return false
		}
	}
	return true
}

func (wc *wasmCompiler) isPureParallelExpr(e Expr, visited map[uint32]bool) bool {
	if e == nil {
		return true
	}
	ok := true
	walkExpr(e, isPureParallelStmtKind, func(child Expr) bool {
		switch ex := child.(type) {
		case *TakeExpr, *InboxExpr, *GridExpr, *ProjectExpr, *SwarmLoopExpr:
			ok = false
			return false
		case *CallExpr:
			if !wc.isPureParallelCall(ex, visited) {
				ok = false
				return false
			}
		}
		return ok
	})
	return ok
}

type parGridCapture struct {
	name string
	slot wasmVarSlot
}

func (wc *wasmCompiler) collectGridProjCaptures(body Expr) ([]parGridCapture, bool) {
	seen := make(map[string]bool)
	var caps []parGridCapture
	ok := true
	walkExpr(body, nil, func(child Expr) bool {
		id, isId := child.(*IdentExpr)
		if !isId {
			return true
		}
		name := id.Name
		if name == "it" || strings.HasPrefix(name, "it.") || seen[name] {
			return true
		}
		if slot, exists := wc.resolveVar(name); exists {
			seen[name] = true
			caps = append(caps, parGridCapture{name: name, slot: slot})
			return true
		}
		if wc.records[name] != nil || wc.unions[name] != nil || wc.modules[name] != nil || wc.funcs[name] != nil {
			return true
		}
		ok = false
		return false
	})
	if !ok {
		return nil, false
	}
	sort.Slice(caps, func(i, j int) bool { return caps[i].name < caps[j].name })
	return caps, true
}

// tryEmitParallelGridProject emits a row-striped exported kernel function for a pure
// `loop over grid -> numExpr` or `swarm over grid -> numExpr` projection and dispatches it via env.grid_proj_dispatch.
func (wc *wasmCompiler) tryEmitParallelGridProject(
	c *wasmCodeBuf,
	body Expr,
	srcGrid uint32,
	outGrid uint32,
	outData uint32,
	srcElem wasmTypeInfo,
	dstElem wasmTypeInfo,
	usesVal bool,
	usesIdx bool,
) (bool, error) {
	if !wc.allowHostCLI || wc.inParallelKernel || dstElem.kind != wkNum {
		return false, nil
	}
	if !wc.isPureParallelExpr(body, make(map[uint32]bool)) {
		return false, nil
	}
	caps, ok := wc.collectGridProjCaptures(body)
	if !ok || len(caps) > 16 {
		return false, nil
	}

	// Reserve exported kernel:
	// (outData: i32, w: i32, h: i32, yStart: i32, yEnd: i32, srcData: i32, argsBuf: i32) -> ()
	kernelIdx := wc.gridProjCount
	wc.gridProjCount++
	fnIdx := wc.mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, nil)
	exportName := "__ease_gp_" + itoaSimple(kernelIdx)
	wc.mod.addExport(exportName, wasmKindFunc, fnIdx)

	// Save compiler state and emit kernel body
	savedCurFn := wc.curFn
	savedFnParamBase := wc.fnParamBase
	savedLocals := wc.locals
	savedLocalTypes := wc.localTypes
	savedBreakDepth := wc.breakDepth
	savedLoopDepth := wc.loopDepth
	savedRetActive := wc.inlinedRetActive
	savedReclaim := wc.reclaimableGrids
	savedEphemeral := wc.ephemeralGrids
	savedAllowGlob := wc.allowGlobalGridReclaim
	savedIntLocals := wc.intLocals
	savedConstParams := wc.constParams
	savedInPar := wc.inParallelKernel

	dummyFn := &wasmFuncInfo{key: exportName, fnIdx: fnIdx}
	wc.curFn = dummyFn
	wc.fnParamBase = 7 // 7 fixed params above
	wc.locals = make(map[string]wasmVarSlot, len(caps)+4)
	wc.localTypes = nil
	wc.breakDepth = 0
	wc.loopDepth = 0
	wc.inlinedRetActive = false
	wc.reclaimableGrids = nil
	wc.ephemeralGrids = nil
	wc.allowGlobalGridReclaim = false
	wc.intLocals = nil
	wc.constParams = nil
	wc.inParallelKernel = true

	var kc wasmCodeBuf
	// Unpack captured args from argsBuf (param 6), each stored as 8-byte slot
	for i, capVar := range caps {
		st := capVar.slot.typ.wasmStorageType()
		l := wc.allocLocal(st)
		kc.localGet(6)
		emitTypedMemLoad(&kc, capVar.slot.typ, uint32(i*8))
		kc.localSet(l)
		wc.locals[capVar.name] = wasmVarSlot{isGlobal: false, idx: l, typ: capVar.slot.typ}
	}

	numT := wasmTypeInfo{kind: wkNum}
	xSlot := wc.ensureVar("it.x", numT)
	ySlot := wc.ensureVar("it.y", numT)
	var valSlot, idxSlot wasmVarSlot
	if usesVal {
		valSlot = wc.ensureVar("it.value", srcElem)
	}
	if usesIdx {
		idxSlot = wc.ensureVar("it.index", numT)
	}

	// Row loop: yL from yStart (3) to yEnd (4)
	yL := wc.allocLocal(wasmI32)
	xL := wc.allocLocal(wasmI32)
	rowIdxL := wc.allocLocal(wasmI32)
	iL := wc.allocLocal(wasmI32)

	kc.localGet(3)
	kc.localSet(yL)
	kc.block()
	kc.loop()
	kc.localGet(yL)
	kc.localGet(4)
	kc.op(opI32GeS)
	kc.brIf()

	kc.localGet(yL)
	kc.i32Const(1)
	kc.op(opI32Add)
	kc.op(opF64ConvertI32S)
	wc.emitSetVar(&kc, ySlot)

	kc.localGet(yL)
	kc.localGet(1) // w
	kc.op(opI32Mul)
	kc.localSet(rowIdxL)

	kc.i32Const(0)
	kc.localSet(xL)
	kc.block()
	kc.loop()
	kc.localGet(xL)
	kc.localGet(1) // w
	kc.op(opI32GeS)
	kc.brIf()

	kc.localGet(xL)
	kc.i32Const(1)
	kc.op(opI32Add)
	kc.op(opF64ConvertI32S)
	wc.emitSetVar(&kc, xSlot)

	if usesVal || usesIdx {
		kc.localGet(rowIdxL)
		kc.localGet(xL)
		kc.op(opI32Add)
		kc.localSet(iL)
	}
	if usesIdx {
		kc.localGet(iL)
		kc.i32Const(1)
		kc.op(opI32Add)
		kc.op(opF64ConvertI32S)
		wc.emitSetVar(&kc, idxSlot)
	}
	if usesVal {
		kc.localGet(5) // srcData
		kc.localGet(iL)
		kc.i32Const(8)
		kc.op(opI32Mul)
		kc.op(opI32Add)
		emitTypedMemLoad(&kc, srcElem, 0)
		wc.emitSetVar(&kc, valSlot)
	}

	// Store outData[(rowIdxL + xL)*8] = expr
	kc.localGet(0) // outData
	kc.localGet(rowIdxL)
	kc.localGet(xL)
	kc.op(opI32Add)
	kc.i32Const(8)
	kc.op(opI32Mul)
	kc.op(opI32Add)
	if err := wc.emitExpr(&kc, body, dstElem); err != nil {
		wc.restoreParallelState(savedCurFn, savedFnParamBase, savedLocals, savedLocalTypes, savedBreakDepth, savedLoopDepth, savedRetActive, savedReclaim, savedEphemeral, savedAllowGlob, savedIntLocals, savedConstParams, savedInPar)
		return false, err
	}
	kc.memOp(opF64Store, 3, 0)

	kc.localGet(xL)
	kc.i32Const(1)
	kc.op(opI32Add)
	kc.localSet(xL)
	kc.br(0)
	kc.op(opEnd)
	kc.op(opEnd)

	kc.localGet(yL)
	kc.i32Const(1)
	kc.op(opI32Add)
	kc.localSet(yL)
	kc.br(0)
	kc.op(opEnd)
	kc.op(opEnd)

	wc.mod.setFuncBody(fnIdx, wc.localTypes, kc.b)
	wc.restoreParallelState(savedCurFn, savedFnParamBase, savedLocals, savedLocalTypes, savedBreakDepth, savedLoopDepth, savedRetActive, savedReclaim, savedEphemeral, savedAllowGlob, savedIntLocals, savedConstParams, savedInPar)

	// Emit call site: allocate outGrid, pack captured args into argsBuf, call env.grid_proj_dispatch
	wL := wc.allocLocal(wasmI32)
	hL := wc.allocLocal(wasmI32)
	srcDataL := wc.allocLocal(wasmI32)
	argsBufL := wc.allocLocal(wasmI32)

	c.localGet(srcGrid)
	c.memOp(opI32Load, 2, 4)
	c.localSet(wL)
	c.localGet(srcGrid)
	c.memOp(opI32Load, 2, 8)
	c.localSet(hL)
	c.localGet(srcGrid)
	c.memOp(opI32Load, 2, 0)
	c.localSet(srcDataL)

	c.localGet(wL)
	c.localGet(hL)
	c.call(wc.rt.fnGridAlloc)
	c.localTee(outGrid)
	c.memOp(opI32Load, 2, 0)
	c.localSet(outData)

	if len(caps) > 0 {
		c.i32Const(int32(len(caps) * 8))
		c.call(wc.rt.fnAlloc)
		c.localSet(argsBufL)
		for i, capVar := range caps {
			c.localGet(argsBufL)
			wc.emitGetVar(c, capVar.slot)
			emitTypedMemStore(c, capVar.slot.typ, uint32(i*8))
		}
	} else {
		c.i32Const(0)
		c.localSet(argsBufL)
	}

	c.i32Const(int32(kernelIdx))
	c.localGet(outData)
	c.localGet(wL)
	c.localGet(hL)
	c.localGet(srcDataL)
	c.localGet(argsBufL)
	c.i32Const(int32(len(caps) * 8))
	c.call(wc.rt.impGridProjDispatch)

	c.localGet(outGrid)
	return true, nil
}

func (wc *wasmCompiler) restoreParallelState(
	curFn *wasmFuncInfo,
	fnParamBase uint32,
	locals map[string]wasmVarSlot,
	localTypes []byte,
	breakDepth, loopDepth int,
	retActive bool,
	reclaim, ephemeral map[string]bool,
	allowGlob bool,
	intLocals map[string]bool,
	constParams map[string]float64,
	inPar bool,
) {
	wc.curFn = curFn
	wc.fnParamBase = fnParamBase
	wc.locals = locals
	wc.localTypes = localTypes
	wc.breakDepth = breakDepth
	wc.loopDepth = loopDepth
	wc.inlinedRetActive = retActive
	wc.reclaimableGrids = reclaim
	wc.ephemeralGrids = ephemeral
	wc.allowGlobalGridReclaim = allowGlob
	wc.intLocals = intLocals
	wc.constParams = constParams
	wc.inParallelKernel = inPar
}

func itoaSimple(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
