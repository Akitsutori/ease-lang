package ease

import (
	"fmt"
	"strings"
)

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

	emitPushTextPtrLen(c, pathL)
	if isBytes {
		c.i32Const(1)
	} else {
		c.i32Const(0)
	}
	c.localGet(statusPtr)
	c.call(wc.rt.impLoadFile)
	resL := wc.allocLocal(wasmI64)
	c.localSet(resL)

	emitPanicFromStatus := func() {
		_ = wc.emitUnpackText(c, func() error {
			c.localGet(statusPtr)
			c.memOp(opI64Load, 3, 8)
			return nil
		})
		c.call(wc.rt.impPanic)
		c.op(opUnreachable)
	}

	statusL := wc.allocLocal(wasmI32)
	c.localGet(statusPtr)
	c.memOp(opI32Load, 2, 0)
	c.localTee(statusL)
	c.i32Const(2)
	c.op(opI32Eq)
	c.ifOp(wasmBlockVoid)
	emitPanicFromStatus()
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
		emitPanicFromStatus()
		emitZeroPlaceholder(c, resWasm)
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
	if err := wc.emitUnpackText(c, func() error {
		return wc.emitExpr(c, pathExpr, wasmTypeInfo{kind: wkText})
	}); err != nil {
		return err
	}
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

func (wc *wasmCompiler) resolveStdModuleName(modAlias string) string {
	if modAlias == "" || wc.prog == nil {
		return modAlias
	}
	for _, imp := range wc.prog.Imports {
		if !imp.IsFileImport && (imp.Alias == modAlias || imp.Name == modAlias) {
			return imp.Name
		}
	}
	return modAlias
}

func (wc *wasmCompiler) emitCallExpr(c *wasmCodeBuf, ex *CallExpr) error {
	var handled bool
	var err error
	switch wc.resolveStdModuleName(ex.Module) {
	case "screen":
		handled, err = wc.emitScreenModuleCall(c, ex)
	case "system":
		handled, err = wc.emitSystemModuleCall(c, ex)
	case "random":
		handled, err = wc.emitRandomModuleCall(c, ex)
	case "text":
		handled, err = wc.emitTextModuleCall(c, ex)
	case "synth":
		handled, err = wc.emitSynthModuleCall(c, ex)
	case "":
		handled, err = wc.emitBuiltinCall(c, ex)
	}
	if err != nil {
		return err
	}
	if handled {
		return nil
	}
	return wc.emitUserFuncCall(c, ex)
}

func (wc *wasmCompiler) emitEnsureScreenOpened(c *wasmCodeBuf, arg Expr) error {
	c.globalGet(wc.screenOpenedGlob)
	c.op(opI32Eqz)
	c.ifOp(wasmBlockVoid)
	if err := wc.emitOpenScreenFromExpr(c, arg); err != nil {
		return err
	}
	c.op(opEnd)
	return nil
}

func (wc *wasmCompiler) emitScreenModuleCall(c *wasmCodeBuf, ex *CallExpr) (bool, error) {
	switch ex.Callee {
	case "open":
		if len(ex.Args) >= 1 {
			if err := wc.emitOpenScreenFromExpr(c, ex.Args[0]); err != nil {
				return true, err
			}
		}
		return true, nil
	case "clear":
		if len(ex.Args) >= 1 {
			if err := wc.emitEnsureScreenOpened(c, ex.Args[0]); err != nil {
				return true, err
			}
		}
		if len(ex.Args) >= 2 {
			if err := wc.emitUnpackText(c, func() error {
				return wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText})
			}); err != nil {
				return true, err
			}
			c.call(wc.rt.impClearScreen)
		}
		return true, nil
	case "blit":
		return true, wc.emitScreenBlitCall(c, ex)
	case "texture":
		return true, wc.emitScreenTextureCall(c, ex)
	case "render":
		return true, wc.emitScreenRenderCall(c, ex)
	case "exportGlb":
		return true, wc.emitScreenExportGlbCall(c, ex)
	case "exportPng":
		return true, wc.emitScreenExportPngCall(c, ex)
	case "draw":
		if len(ex.Args) >= 1 {
			if err := wc.emitEnsureScreenOpened(c, ex.Args[0]); err != nil {
				return true, err
			}
		}
		if len(ex.Args) >= 2 {
			if err := wc.emitScreenDrawArg(c, ex.Args[1]); err != nil {
				return true, err
			}
		}
		return true, nil
	case "show":
		if len(ex.Args) >= 1 {
			if err := wc.emitEnsureScreenOpened(c, ex.Args[0]); err != nil {
				return true, err
			}
		}
		wc.emitBuildFrameStateFromBuf(c)
		return true, nil
	case "aim", "project":
		return true, wc.emitScreenCameraCall(c, ex)
	case "box", "sphere", "cylinder", "capsule", "torus", "bevel", "lathe", "extrude":
		wc.emitScreenPrimitiveCall(c, ex)
		return true, nil
	case "normals":
		return true, wc.emitScreenNormalsCall(c, ex)
	}
	return false, nil
}

func (wc *wasmCompiler) emitScreenBlitCall(c *wasmCodeBuf, ex *CallExpr) error {
	if len(ex.Args) >= 1 {
		if err := wc.emitEnsureScreenOpened(c, ex.Args[0]); err != nil {
			return err
		}
	}
	if len(ex.Args) < 2 {
		return nil
	}
	gt := wc.inferExprTypeWithEnv(ex.Args[1], wc.curEnvTypes(), "")
	gridL := wc.allocLocal(wasmI32)
	if err := wc.emitExpr(c, ex.Args[1], gt); err != nil {
		return err
	}
	c.localTee(gridL)
	c.memOp(opI32Load, 2, 0) // dataPtr
	c.localGet(gridL)
	c.memOp(opI32Load, 2, 4) // width
	c.localGet(gridL)
	c.memOp(opI32Load, 2, 8) // height
	c.call(wc.rt.impBlitGrid)
	return nil
}

func (wc *wasmCompiler) emitScreenDrawArg(c *wasmCodeBuf, arg Expr) error {
	dt := wc.inferExprTypeWithEnv(arg, wc.curEnvTypes(), "")
	if dt.kind != wkList {
		itemLocal := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, arg, dt); err != nil {
			return err
		}
		c.localSet(itemLocal)
		wc.emitDrawShapeItem(c, itemLocal, dt)
		return nil
	}
	listLocal := wc.allocLocal(wasmI32)
	nLocal := wc.allocLocal(wasmI32)
	dataLocal := wc.allocLocal(wasmI32)
	iLocal := wc.allocLocal(wasmI32)
	elLocal := wc.allocLocal(wasmI32)
	if err := wc.emitExpr(c, arg, dt); err != nil {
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
	c.block()
	c.loop()
	c.localGet(iLocal)
	c.localGet(nLocal)
	c.op(opI32GeS)
	c.brIf()
	emitSlotAddr(c, dataLocal, iLocal)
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
	return nil
}

func (wc *wasmCompiler) emitSystemModuleCall(c *wasmCodeBuf, ex *CallExpr) (bool, error) {
	switch ex.Callee {
	case "exit":
		at := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
		if at.kind == wkNum {
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
				return true, err
			}
			c.call(wc.rt.impSysExitCode)
		} else {
			if err := wc.emitUnpackText(c, func() error {
				return wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText})
			}); err != nil {
				return true, err
			}
			c.call(wc.rt.impSysExitMsg)
		}
		c.op(opUnreachable)
		return true, nil
	case "run":
		cmdL := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkRec, name: "system.command"}); err != nil {
			return true, err
		}
		c.localSet(cmdL)
		repL := wc.allocLocal(wasmI32)
		c.i32Const(24)
		c.call(wc.rt.fnAlloc)
		c.localTee(repL)
		c.localGet(cmdL)
		c.localGet(repL)
		c.call(wc.rt.impSysRun)
		return true, nil
	case "remove":
		return true, wc.emitTextImp1(c, ex.Args[0], wc.rt.impSysRemove)
	case "load":
		return true, wc.emitLoadCall(c, ex.Args[0], false, nil)
	case "save":
		return true, wc.emitSaveCall(c, ex.Args[0], ex.Args[1], false)
	case "stat":
		infoL := wc.allocLocal(wasmI32)
		c.i32Const(24)
		c.call(wc.rt.fnAlloc)
		c.localTee(infoL)
		if err := wc.emitUnpackText(c, func() error {
			return wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText})
		}); err != nil {
			return true, err
		}
		c.localGet(infoL)
		c.call(wc.rt.impSysStat)
		return true, nil
	case "list":
		return true, wc.emitTextImp1(c, ex.Args[0], wc.rt.impSysList)
	case "mkdir":
		return true, wc.emitTextImp1(c, ex.Args[0], wc.rt.impSysMkdir)
	case "move":
		return true, wc.emitTextImp2(c, ex.Args[0], ex.Args[1], wc.rt.impSysMove)
	case "copy":
		return true, wc.emitTextImp2(c, ex.Args[0], ex.Args[1], wc.rt.impSysCopy)
	case "append_file":
		return true, wc.emitTextImp2(c, ex.Args[0], ex.Args[1], wc.rt.impSysAppend)
	case "cwd":
		c.call(wc.rt.impSysCwd)
		return true, nil
	case "sleep":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
			return true, err
		}
		c.call(wc.rt.impSysSleep)
		return true, nil
	case "now":
		c.call(wc.rt.impSysNow)
		return true, nil
	case "clock":
		c.call(wc.rt.impSysClock)
		return true, nil
	}
	return false, nil
}

func (wc *wasmCompiler) emitTextImp1(c *wasmCodeBuf, a0 Expr, imp uint32) error {
	if err := wc.emitUnpackText(c, func() error {
		return wc.emitExpr(c, a0, wasmTypeInfo{kind: wkText})
	}); err != nil {
		return err
	}
	c.call(imp)
	return nil
}

func (wc *wasmCompiler) emitTextImp2(c *wasmCodeBuf, a0, a1 Expr, imp uint32) error {
	if err := wc.emitUnpackText(c, func() error {
		return wc.emitExpr(c, a0, wasmTypeInfo{kind: wkText})
	}); err != nil {
		return err
	}
	if err := wc.emitUnpackText(c, func() error {
		return wc.emitExpr(c, a1, wasmTypeInfo{kind: wkText})
	}); err != nil {
		return err
	}
	c.call(imp)
	return nil
}

func (wc *wasmCompiler) emitTextModuleCall(c *wasmCodeBuf, ex *CallExpr) (bool, error) {
	switch ex.Callee {
	case "detect":
		if len(ex.Args) < 1 {
			return false, nil
		}
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, elemKind: wkNum}); err != nil {
			return true, err
		}
		c.call(wc.rt.fnTextDetect)
		return true, nil
	case "decode":
		if len(ex.Args) < 2 {
			return false, nil
		}
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, elemKind: wkNum}); err != nil {
			return true, err
		}
		if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
			return true, err
		}
		c.i32Const(1)
		c.i64Const(0)
		c.call(wc.rt.fnTextDecodeRecover)
		return true, nil
	case "recover":
		if len(ex.Args) < 3 {
			return false, nil
		}
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, elemKind: wkNum}); err != nil {
			return true, err
		}
		if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
			return true, err
		}
		c.i32Const(0)
		if err := wc.emitExpr(c, ex.Args[2], wasmTypeInfo{kind: wkText}); err != nil {
			return true, err
		}
		c.call(wc.rt.fnTextDecodeRecover)
		return true, nil
	case "extract":
		if len(ex.Args) < 2 {
			return false, nil
		}
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
			return true, err
		}
		if tp, isPat := ex.Args[1].(*TextPatternExpr); isPat {
			modPrefix := ""
			if wc.curFn != nil {
				modPrefix = wc.curFn.modAlias
			}
			pat := wc.resolveWasmTextPattern(tp, "text:extract", modPrefix)
			c.i32Const(int32(wc.encodeDomainPatternWithOrder(pat, true)))
			c.call(wc.rt.fnTextExtractPat)
			return true, nil
		}
		if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
			return true, err
		}
		c.call(wc.rt.fnTextExtractLit)
		return true, nil
	}
	return false, nil
}

func (wc *wasmCompiler) emitRandomModuleCall(c *wasmCodeBuf, ex *CallExpr) (bool, error) {
	switch ex.Callee {
	case "roll":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
			return true, err
		}
		c.op(opI64TruncF64S)
		if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
			return true, err
		}
		c.op(opI64TruncF64S)
		c.call(wc.rt.impRandomInt)
		c.op(opF64ConvertI64S)
		return true, nil
	case "pick":
		lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
		listTmp := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Args[0], lt); err != nil {
			return true, err
		}
		c.localTee(listTmp)
		c.i64Const(1)
		c.localGet(listTmp)
		c.memOp(opI32Load, 2, 4)
		c.op(opI64ExtendI32U)
		c.call(wc.rt.impRandomInt)
		c.op(opF64ConvertI64S)
		c.call(wc.rt.fnListGet)
		emitUnboxI64(c, wasmTypeInfo{kind: lt.elemKind, name: lt.name})
		return true, nil
	case "shuffle":
		lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
		return true, wc.emitExpr(c, ex.Args[0], lt)
	}
	return false, nil
}

func (wc *wasmCompiler) emitSynthModuleCall(c *wasmCodeBuf, ex *CallExpr) (bool, error) {
	switch ex.Callee {
	case "stop":
		c.call(wc.rt.impStopMelody)
		return true, nil
	case "play":
		if len(ex.Args) < 1 {
			return true, nil
		}
		lay := wc.records["synth.melody"]
		if lay == nil {
			return true, nil
		}
		melTmp := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkRec, name: "synth.melody"}); err != nil {
			return true, err
		}
		c.localSet(melTmp)

		// notes listPtr (i32)
		c.localGet(melTmp)
		c.memOp(opI32Load, 2, lay.byName["notes"].offset)
		// bpm (f64)
		c.localGet(melTmp)
		c.memOp(opF64Load, 3, lay.byName["bpm"].offset)
		// wave ptr (i32), wave len (i32)
		_ = wc.emitUnpackText(c, func() error {
			c.localGet(melTmp)
			c.memOp(opI64Load, 3, lay.byName["wave"].offset)
			return nil
		})
		// volume (f64)
		c.localGet(melTmp)
		c.memOp(opF64Load, 3, lay.byName["volume"].offset)
		// isForever (i32)
		c.localGet(melTmp)
		c.memOp(opI64Load, 3, lay.byName["repeat"].offset)
		c.i64Const(int64(wc.mod.internString("forever")))
		c.call(wc.rt.fnStrEq)
		c.call(wc.rt.impPlayMelody)
		return true, nil
	}
	return false, nil
}

func (wc *wasmCompiler) emitBuiltinCall(c *wasmCodeBuf, ex *CallExpr) (bool, error) {
	switch ex.Callee {
	case "abs", "floor", "round", "min", "max":
		return true, wc.emitMathBuiltinCall(c, ex)
	case "math_sin", "math_cos", "math_tan", "math_atan2", "math_sqrt", "math_pow", "math_exp", "math_log", "math_noise", "math_pnoise", "math_fbm":
		return true, wc.emitStdMathCall(c, ex)
	case "screen_normals":
		return true, wc.emitScreenNormalsCall(c, ex)
	case "trim", "upper", "lower", "slice", "split", "join", "replace":
		return true, wc.emitTextBuiltinCall(c, ex)
	case "text_detect":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, elemKind: wkNum}); err != nil {
			return true, err
		}
		c.call(wc.rt.fnTextDetect)
		return true, nil
	case "text_decode":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, elemKind: wkNum}); err != nil {
			return true, err
		}
		if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
			return true, err
		}
		c.i32Const(1)
		c.i64Const(0)
		c.call(wc.rt.fnTextDecodeRecover)
		return true, nil
	case "text_recover":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, elemKind: wkNum}); err != nil {
			return true, err
		}
		if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
			return true, err
		}
		c.i32Const(0)
		if err := wc.emitExpr(c, ex.Args[2], wasmTypeInfo{kind: wkText}); err != nil {
			return true, err
		}
		c.call(wc.rt.fnTextDecodeRecover)
		return true, nil
	case "text_extract":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
			return true, err
		}
		if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
			return true, err
		}
		c.call(wc.rt.fnTextExtractLit)
		return true, nil
	case "ask":
		if err := wc.emitUnpackText(c, func() error {
			return wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText})
		}); err != nil {
			return true, err
		}
		c.call(wc.rt.impAsk)
		return true, nil
	case "insert", "update", "upsert":
		return true, wc.emitMapInsertUpdateCall(c, ex)
	case "include":
		return true, wc.emitIncludeCall(c, ex)
	case "exclude":
		return true, wc.emitExcludeCall(c, ex)
	case "merge":
		return true, wc.emitMergeCall(c, ex)
	case "keys":
		mt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
		if err := wc.emitExpr(c, ex.Args[0], mt); err != nil {
			return true, err
		}
		// Wrap map's keysListPtr @0 and hash table (@8, @12) in a 16-byte wkSet header.
		mapTmp := wc.allocLocal(wasmI32)
		setTmp := wc.allocLocal(wasmI32)
		c.localSet(mapTmp)
		c.i32Const(16)
		c.call(wc.rt.fnAlloc)
		c.localTee(setTmp)
		c.localGet(mapTmp)
		c.memOp(opI32Load, 2, 0)
		c.memOp(opI32Store, 2, 0)
		c.localGet(setTmp)
		c.i32Const(0)
		c.memOp(opI32Store, 2, 4)
		c.localGet(setTmp)
		c.localGet(mapTmp)
		c.memOp(opI32Load, 2, 8)
		c.memOp(opI32Store, 2, 8)
		c.localGet(setTmp)
		c.localGet(mapTmp)
		c.memOp(opI32Load, 2, 12)
		c.memOp(opI32Store, 2, 12)
		c.localGet(setTmp)
		return true, nil
	case "size":
		return true, wc.emitSizeCall(c, ex)
	case "count":
		return true, wc.emitCountCall(c, ex)
	case "range":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
			return true, err
		}
		if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
			return true, err
		}
		c.call(wc.rt.fnListRange)
		return true, nil
	case "concat":
		return true, wc.emitConcatCall(c, ex)
	case "append":
		return true, wc.emitAppendCall(c, ex)
	case "sum", "avg":
		return true, wc.emitSumAvgCall(c, ex)
	case "sort":
		lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
		if err := wc.emitExpr(c, ex.Args[0], lt); err != nil {
			return true, err
		}
		if lt.kind == wkSet {
			c.memOp(opI32Load, 2, 0)
		}
		if lt.elemKind == wkText {
			c.call(wc.rt.fnListSortText)
		} else {
			c.call(wc.rt.fnListSortNum)
		}
		return true, nil
	case "contains":
		return true, wc.emitContainsCall(c, ex)
	case "close":
		if wc.hasScreenLoop {
			c.i32Const(0)
			c.globalSet(wc.activeGlobal)
		}
		return true, nil
	}
	return false, nil
}

func (wc *wasmCompiler) emitMathBuiltinCall(c *wasmCodeBuf, ex *CallExpr) error {
	if v, ok := wc.evalConstNumExpr(ex); ok {
		c.f64Const(v)
		return nil
	}
	if ex.Callee == "min" || ex.Callee == "max" {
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
	}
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
}

func (wc *wasmCompiler) emitStdMathCall(c *wasmCodeBuf, ex *CallExpr) error {
	switch ex.Callee {
	case "math_sin":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.i32Const(0)
		c.call(wc.rt.fnCamTrig)
	case "math_cos":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.i32Const(1)
		c.call(wc.rt.fnCamTrig)
	case "math_tan":
		argL := wc.allocLocal(wasmF64)
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localTee(argL)
		c.i32Const(0)
		c.call(wc.rt.fnCamTrig)
		c.localGet(argL)
		c.i32Const(1)
		c.call(wc.rt.fnCamTrig)
		c.op(opF64Div)
	case "math_sqrt":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.op(opF64Sqrt)
	case "math_exp":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.call(wc.rt.fnMathExp)
	case "math_log":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.call(wc.rt.fnMathLog)
	case "math_atan2":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.call(wc.rt.fnMathAtan2)
	case "math_pow":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.call(wc.rt.fnMathPow)
	case "math_noise":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.call(wc.rt.fnMathNoise)
	case "math_pnoise":
		for i := range 4 {
			if err := wc.emitExpr(c, ex.Args[i], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
		}
		c.call(wc.rt.fnMathPNoise)
	case "math_fbm":
		for i := range 5 {
			if err := wc.emitExpr(c, ex.Args[i], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
		}
		c.call(wc.rt.fnMathFbm)
	}
	return nil
}

func (wc *wasmCompiler) emitTextBuiltinCall(c *wasmCodeBuf, ex *CallExpr) error {
	switch ex.Callee {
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
	case "split":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
			return err
		}
		if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
			return err
		}
		c.call(wc.rt.fnStrSplit)
	case "join":
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, elemKind: wkText}); err != nil {
			return err
		}
		if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
			return err
		}
		c.call(wc.rt.fnStrJoin)
	case "replace":
		for i := range 3 {
			if err := wc.emitExpr(c, ex.Args[i], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
		}
		c.call(wc.rt.fnStrReplace)
	}
	return nil
}

func (wc *wasmCompiler) emitMapInsertUpdateCall(c *wasmCodeBuf, ex *CallExpr) error {
	mt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
	kT, vT := mapKeyValTypes(mt)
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
	switch ex.Callee {
	case "insert":
		c.call(wc.rt.fnMapInsert)
	case "upsert":
		c.call(wc.rt.fnMapUpsert)
	default:
		c.call(wc.rt.fnMapUpdate)
	}
	return nil
}

func (wc *wasmCompiler) emitIncludeCall(c *wasmCodeBuf, ex *CallExpr) error {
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
}

func (wc *wasmCompiler) emitExcludeCall(c *wasmCodeBuf, ex *CallExpr) error {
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
	kT, _ := mapKeyValTypes(mt)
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
}

func (wc *wasmCompiler) emitMergeCall(c *wasmCodeBuf, ex *CallExpr) error {
	mt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
	if err := wc.emitExpr(c, ex.Args[0], mt); err != nil {
		return err
	}
	if err := wc.emitExpr(c, ex.Args[1], mt); err != nil {
		return err
	}
	if mt.kind == wkSet {
		c.i32Const(setElemMode(mt.elemKind))
		c.i32Const(wc.encodeRecordEqDesc(wasmTypeInfo{kind: mt.elemKind, name: mt.name}))
		c.call(wc.rt.fnSetMerge)
		return nil
	}
	isTextKey := int32(0)
	if mt.keyKind == wkText || mt.keyKind == wkVoid {
		isTextKey = 1
	}
	c.i32Const(isTextKey)
	c.call(wc.rt.fnMapMerge)
	return nil
}

func (wc *wasmCompiler) emitSizeCall(c *wasmCodeBuf, ex *CallExpr) error {
	at := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
	if err := wc.emitExpr(c, ex.Args[0], at); err != nil {
		return err
	}
	switch at.kind {
	case wkText:
		c.call(wc.rt.fnUtf8RuneLen)
		c.op(opF64ConvertI32U)
	case wkGrid:
		c.call(wc.rt.fnGridSize)
	case wkMap, wkSet:
		c.memOp(opI32Load, 2, 0)
		c.call(wc.rt.fnListLen)
	default:
		c.call(wc.rt.fnListLen)
	}
	return nil
}

func (wc *wasmCompiler) emitCountCall(c *wasmCodeBuf, ex *CallExpr) error {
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
	if lt.kind == wkSet {
		c.memOp(opI32Load, 2, 0)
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
	c.block()
	c.loop()
	c.localGet(iL)
	c.localGet(nL)
	c.op(opI32GeS)
	c.brIf()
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
}

func (wc *wasmCompiler) emitConcatCall(c *wasmCodeBuf, ex *CallExpr) error {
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
	if argT.kind == wkSet {
		c.memOp(opI32Load, 2, 0)
	}
	c.localTee(srcL)
	c.memOp(opI32Load, 2, 4)
	c.localSet(nL)
	c.localGet(srcL)
	c.memOp(opI32Load, 2, 0)
	c.localSet(dL)
	c.i32Const(0)
	c.localSet(iL)
	c.block()
	c.loop()
	c.localGet(iL)
	c.localGet(nL)
	c.op(opI32GeS)
	c.brIf()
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
}

func (wc *wasmCompiler) emitAppendCall(c *wasmCodeBuf, ex *CallExpr) error {
	modName := ""
	if wc.curFn != nil {
		modName = wc.curFn.modAlias
	}
	lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), modName)
	if err := wc.emitExpr(c, ex.Args[0], lt); err != nil {
		return err
	}
	argT := wc.inferExprTypeWithEnv(ex.Args[1], wc.curEnvTypes(), modName)
	// Handle union element wrapping when appending a concrete record into sequence<Union>
	if lt.elemKind == wkUnion && argT.kind == wkRec {
		if ul := wc.unions[lt.name]; ul != nil {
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
			if err := wc.emitBoxUnion(c, uTmp, tag, func() error {
				c.localGet(recTmp)
				c.op(opI64ExtendI32U)
				return nil
			}); err != nil {
				return err
			}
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
}

func (wc *wasmCompiler) emitSumAvgCall(c *wasmCodeBuf, ex *CallExpr) error {
	at := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
	if at.kind == wkGrid {
		if err := wc.emitExpr(c, ex.Args[0], at); err != nil {
			return err
		}
		if ex.Callee == "sum" {
			c.call(wc.rt.fnGridSum)
		} else {
			c.call(wc.rt.fnGridAvg)
		}
		return nil
	}
	if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, elemKind: wkNum}); err != nil {
		return err
	}
	if at.kind == wkSet {
		c.memOp(opI32Load, 2, 0)
	}
	if ex.Callee == "sum" {
		c.call(wc.rt.fnListSum)
	} else {
		c.call(wc.rt.fnListAvg)
	}
	return nil
}

func (wc *wasmCompiler) emitContainsCall(c *wasmCodeBuf, ex *CallExpr) error {
	cType := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
	switch cType.kind {
	case wkMap:
		kT, _ := mapKeyValTypes(cType)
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
	case wkGrid:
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
	case wkSet:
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
	case wkList:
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
	default:
		if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
			return err
		}
		if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
			return err
		}
		c.call(wc.rt.fnStrContains)
		return nil
	}
}

func isInlineExprSafe(e Expr) bool {
	if e == nil {
		return true
	}
	ok := true
	walkExpr(e, nil, func(child Expr) bool {
		switch child.(type) {
		case *GridExpr, *ProjectExpr, *SwarmLoopExpr, *TakeExpr:
			ok = false
			return false
		}
		return true
	})
	return ok
}

func isInlineStmtSafe(st Stmt) bool {
	switch s := st.(type) {
	case *AssignStmt:
		return isInlineExprSafe(s.Value)
	case *ReturnStmt:
		return isInlineExprSafe(s.Value)
	case *CheckGuardStmt:
		if s.Action == nil || !isInlineExprSafe(s.Cond) || !isInlineStmtSafe(s.Action) {
			return false
		}
		for _, b := range s.Body {
			if !isInlineStmtSafe(b) {
				return false
			}
		}
		for _, b := range s.ElseBody {
			if !isInlineStmtSafe(b) {
				return false
			}
		}
		return true
	case *LoopStmt:
		if s.Iterable != nil || len(s.Body) > 32 {
			return false
		}
		for _, b := range s.Body {
			if !isInlineStmtSafe(b) {
				return false
			}
		}
		return true
	case *LoopStopStmt:
		return true
	default:
		return false
	}
}

func (wc *wasmCompiler) canInlineFunc(fi *wasmFuncInfo) bool {
	if fi == nil || fi.decl == nil || wc.inlineDepth >= 3 || wc.inlineActive[fi.fnIdx] {
		return false
	}
	if fi.retType.kind == wkVoid || fi.retType.kind == wkUnion || fi.retType.kind == wkGrid {
		return false
	}
	if fi.decl.ReturnType != "" && fi.decl.ReturnType != "number" && fi.decl.ReturnType != "text" {
		return false
	}
	if len(fi.decl.Body) == 0 || len(fi.decl.Body) > 48 {
		return false
	}
	for _, st := range fi.decl.Body {
		if !isInlineStmtSafe(st) {
			return false
		}
	}
	return true
}

func (wc *wasmCompiler) tryEmitInlinedUserCall(c *wasmCodeBuf, fi *wasmFuncInfo, args []Expr) (bool, error) {
	if !wc.canInlineFunc(fi) || len(args) != len(fi.decl.Params) {
		return false, nil
	}
	argLocals := make([]uint32, len(args))
	for i, arg := range args {
		pt := wasmTypeInfo{kind: wkNum}
		if i < len(fi.paramTypes) {
			pt = fi.paramTypes[i]
		}
		if pt.kind == wkUnion {
			if err := wc.emitValueForField(c, arg, pt); err != nil {
				return true, err
			}
		} else if err := wc.emitExpr(c, arg, pt); err != nil {
			return true, err
		}
		l := wc.allocLocal(pt.wasmStorageType())
		c.localSet(l)
		argLocals[i] = l
	}

	retLocal := wc.allocLocal(fi.retType.wasmStorageType())
	if wc.inlineActive == nil {
		wc.inlineActive = make(map[uint32]bool)
	}
	savedLocals := wc.locals
	savedCurFn := wc.curFn
	savedBreakDepth := wc.breakDepth
	savedLoopDepth := wc.loopDepth
	savedRetActive := wc.inlinedRetActive
	savedRetLocal := wc.inlinedRetLocal
	savedRetType := wc.inlinedRetType
	savedReclaim := wc.reclaimableGrids
	savedEphemeral := wc.ephemeralGrids
	savedAllowGlob := wc.allowGlobalGridReclaim
	savedIntLocals := wc.intLocals
	savedConstParams := wc.constParams

	reassigned := make(map[string]bool)
	walkStmts(fi.decl.Body, func(st Stmt) bool {
		if as, ok := st.(*AssignStmt); ok {
			reassigned[as.Name] = true
		}
		return true
	}, nil)
	var constParams map[string]float64
	inlinedLocals := make(map[string]wasmVarSlot, len(fi.decl.Params)+4)
	for i, p := range fi.decl.Params {
		pt := wasmTypeInfo{kind: wkNum}
		if i < len(fi.paramTypes) {
			pt = fi.paramTypes[i]
		}
		inlinedLocals[p] = wasmVarSlot{isGlobal: false, idx: argLocals[i], typ: pt}
		if pt.kind == wkNum && !reassigned[p] {
			if cv, ok := wc.evalConstNumExpr(args[i]); ok {
				if constParams == nil {
					constParams = make(map[string]float64)
				}
				constParams[p] = cv
			}
		}
	}
	wc.locals = inlinedLocals
	wc.curFn = fi
	wc.breakDepth = 0
	wc.loopDepth = 0
	wc.inlinedRetActive = true
	wc.inlinedRetLocal = retLocal
	wc.inlinedRetType = fi.retType
	wc.reclaimableGrids = nil
	wc.ephemeralGrids = nil
	wc.allowGlobalGridReclaim = false
	wc.intLocals = computeIntLocals(fi.decl.Body, fi.decl.Params)
	wc.constParams = constParams
	wc.inlineDepth++
	wc.inlineActive[fi.fnIdx] = true

	c.block()
	err := wc.emitStmts(c, fi.decl.Body)
	c.op(opEnd)

	delete(wc.inlineActive, fi.fnIdx)
	wc.inlineDepth--
	wc.locals = savedLocals
	wc.curFn = savedCurFn
	wc.breakDepth = savedBreakDepth
	wc.loopDepth = savedLoopDepth
	wc.inlinedRetActive = savedRetActive
	wc.inlinedRetLocal = savedRetLocal
	wc.inlinedRetType = savedRetType
	wc.reclaimableGrids = savedReclaim
	wc.ephemeralGrids = savedEphemeral
	wc.allowGlobalGridReclaim = savedAllowGlob
	wc.intLocals = savedIntLocals
	wc.constParams = savedConstParams

	if err != nil {
		return true, err
	}
	c.localGet(retLocal)
	return true, nil
}

func (wc *wasmCompiler) emitUserFuncCall(c *wasmCodeBuf, ex *CallExpr) error {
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
	if inlined, err := wc.tryEmitInlinedUserCall(c, fi, ex.Args); inlined {
		return err
	}
	for i, arg := range ex.Args {
		pt := wasmTypeInfo{kind: wkNum}
		if i < len(fi.paramTypes) {
			pt = fi.paramTypes[i]
		}
		if pt.kind == wkUnion {
			if err := wc.emitValueForField(c, arg, pt); err != nil {
				return err
			}
		} else if err := wc.emitExpr(c, arg, pt); err != nil {
			return err
		}
	}
	c.call(fi.fnIdx)
	return nil
}
