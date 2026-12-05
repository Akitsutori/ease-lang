package ease

import (
	"encoding/binary"
	"math"
)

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
