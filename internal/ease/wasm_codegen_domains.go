package ease

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"
)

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
