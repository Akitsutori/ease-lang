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
					c.block()
					c.loop()
					c.localGet(iLocal)
					c.localGet(nLocal)
					c.op(opI32GeS)
					c.brIf()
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
		case "now":
			c.call(wc.rt.impSysNow)
			return nil
		case "clock":
			c.call(wc.rt.impSysClock)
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
			switch at.kind {
			case wkText:
				c.call(wc.rt.fnUtf8RuneLen)
				c.op(opF64ConvertI32U)
			case wkGrid:
				c.call(wc.rt.fnGridSize)
			case wkMap:
				c.memOp(opI32Load, 2, 0)
				c.call(wc.rt.fnListLen)
			default:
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
