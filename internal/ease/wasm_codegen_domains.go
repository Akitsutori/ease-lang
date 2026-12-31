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
	if call, isCall := ex.Target.(*CallExpr); isCall && wc.resolveStdModuleName(call.Module) == "system" {
		if call.Callee == "load" && len(call.Args) == 1 {
			return wc.emitLoadCall(c, call.Args[0], ex.TypeName == "bytes", ex.Fallback)
		}
		if call.Callee == "save" && len(call.Args) == 2 {
			return wc.emitSaveCall(c, call.Args[0], call.Args[1], ex.TypeName == "bytes")
		}
	}
	if ex.TypeName == "set" {
		return wc.emitCastToSet(c, ex.Target)
	}
	if ex.TypeName == "grid" {
		return wc.emitCastToGrid(c, ex)
	}
	if ex.TypeName == "sequence" {
		return wc.emitCastToSequence(c, ex)
	}
	if ex.TypeName == "text" || ex.TypeName == "number" || wc.unions[ex.TypeName] != nil {
		return wc.emitCastTextNumOrUnion(c, ex)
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
	return wc.emitExpr(c, ex.Target, wasmTypeInfo{kind: wkText})
}

func (wc *wasmCompiler) emitCastToGrid(c *wasmCodeBuf, ex *CastExpr) error {
	vt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
	seqL := wc.allocLocal(wasmI32)
	if err := wc.emitExpr(c, ex.Target, vt); err != nil {
		return err
	}
	c.localSet(seqL)
	xfL := wc.allocLocal(wasmF64)
	yfL := wc.allocLocal(wasmF64)
	if err := wc.emitExpr(c, ex.GridXExpr, wasmTypeInfo{kind: wkNum}); err != nil {
		return err
	}
	c.localSet(xfL)
	if err := wc.emitExpr(c, ex.GridYExpr, wasmTypeInfo{kind: wkNum}); err != nil {
		return err
	}
	c.localSet(yfL)

	// Validate dims without trapping (NaN-safe: >= 1.0 && <= maxGridCells && integer)
	okL := wc.allocLocal(wasmI32)
	emitF64IsValidGridDim(c, xfL)
	emitF64IsValidGridDim(c, yfL)
	c.op(opI32And)
	c.localSet(okL)

	xiL := wc.allocLocal(wasmI32)
	yiL := wc.allocLocal(wasmI32)
	seqLenL := wc.allocLocal(wasmI32)
	c.localGet(okL)
	c.ifOp(wasmBlockVoid)
	c.localGet(xfL)
	c.op(opI32TruncF64S)
	c.localSet(xiL)
	c.localGet(yfL)
	c.op(opI32TruncF64S)
	c.localSet(yiL)
	c.localGet(seqL)
	c.memOp(opI32Load, 2, 4)
	c.localSet(seqLenL)
	// Overflow-safe: (xiL <= maxGridCells / yiL) && (xiL * yiL == seqLenL)
	c.localGet(xiL)
	c.i32Const(maxGridCells)
	c.localGet(yiL)
	c.op(opI32DivS)
	c.op(opI32LeS)
	c.localGet(xiL)
	c.localGet(yiL)
	c.op(opI32Mul)
	c.localGet(seqLenL)
	c.op(opI32Eq)
	c.op(opI32And)
	c.localSet(okL)
	c.op(opEnd)

	c.localGet(okL)
	c.ifOp(wasmI32)
	gridL := wc.allocLocal(wasmI32)
	c.localGet(xiL)
	c.localGet(yiL)
	c.call(wc.rt.fnGridAlloc)
	c.localTee(gridL)
	c.memOp(opI32Load, 2, 0)
	c.localGet(seqL)
	c.memOp(opI32Load, 2, 0)
	c.localGet(seqLenL)
	c.i32Const(8)
	c.op(opI32Mul)
	c.call(wc.rt.fnMemcpy)
	c.localGet(gridL)
	c.op(opElse)
	if ex.Fallback != nil {
		if err := wc.emitExpr(c, ex.Fallback, wasmTypeInfo{kind: wkGrid, name: vt.name, elemKind: vt.elemKind}); err != nil {
			return err
		}
	} else {
		wc.rt.emitPanicConst(c, "Cannot convert sequence to grid: invalid dimensions or size mismatch")
		c.i32Const(0)
	}
	c.op(opEnd)
	return nil
}

func (wc *wasmCompiler) emitCastToSequence(c *wasmCodeBuf, ex *CastExpr) error {
	vt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
	if err := wc.emitExpr(c, ex.Target, vt); err != nil {
		return err
	}
	switch vt.kind {
	case wkGrid:
		c.call(wc.rt.fnGridToList)
	case wkSet:
		c.memOp(opI32Load, 2, 0)
	}
	return nil
}

func (wc *wasmCompiler) emitCastToSet(c *wasmCodeBuf, target Expr) error {
	vt := wc.inferExprTypeWithEnv(target, wc.curEnvTypes(), "")
	if vt.kind == wkSet {
		return wc.emitExpr(c, target, vt)
	}
	srcL := wc.allocLocal(wasmI32)
	if err := wc.emitExpr(c, target, vt); err != nil {
		return err
	}
	c.localSet(srcL)
	outSet := wc.allocLocal(wasmI32)
	c.call(wc.rt.fnSetNew)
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
	c.block()
	c.loop()
	c.localGet(iL)
	c.localGet(lenL)
	c.op(opI32GeS)
	c.brIf()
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

func (wc *wasmCompiler) emitCastTextNumOrUnion(c *wasmCodeBuf, ex *CastExpr) error {
	vt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
	var lookup *LookupExpr
	if ex.Fallback != nil {
		if l, ok := ex.Target.(*LookupExpr); ok && l.Fallback == nil {
			lookup = l
		}
	}
	var targetCastType wasmTypeInfo
	switch ex.TypeName {
	case "text":
		targetCastType = wasmTypeInfo{kind: wkText}
	case "number":
		targetCastType = wasmTypeInfo{kind: wkNum}
	default:
		targetCastType = wc.unionWasmType(ex.TypeName)
	}
	if vt.kind == wkList {
		return wc.emitCastList(c, ex, vt, targetCastType)
	}
	if lookup != nil {
		return wc.emitCastLookupFallback(c, ex, lookup, vt, targetCastType)
	}
	return wc.emitCastTarget(c, ex, vt, targetCastType, func() error {
		return wc.emitExpr(c, ex.Target, vt)
	})
}

func (wc *wasmCompiler) emitTextToF64WithOk(c *wasmCodeBuf) uint32 {
	okPtr := wc.allocLocal(wasmI32)
	c.i32Const(8)
	c.call(wc.rt.fnAlloc)
	c.localTee(okPtr)
	c.call(wc.rt.fnTextToF64)
	return okPtr
}

func (wc *wasmCompiler) emitBoxUnionValue(c *wasmCodeBuf, typeName string, valType, targetCastType wasmTypeInfo, emitVal func() error) error {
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
		wc.emitTextToF64WithOk(c)
		c.op(opDrop)
		return nil
	}
	if valType.kind == wkUnion && valType.name == typeName {
		return emitVal()
	}
	tag, ok := wc.unionVariantTag(typeName, valType.name, valType.kind)
	if !ok {
		return fmt.Errorf("wasm: value of type %q is not a member of union %q", valType.name, typeName)
	}
	boxPtr := wc.allocLocal(wasmI32)
	if err := wc.emitBoxUnion(c, boxPtr, tag, func() error {
		if err := emitVal(); err != nil {
			return err
		}
		emitBoxToI64(c, valType)
		return nil
	}); err != nil {
		return err
	}
	c.localGet(boxPtr)
	return nil
}

func (wc *wasmCompiler) emitFallbackOrPanic(c *wasmCodeBuf, fb Expr, typ wasmTypeInfo, panicMsg string, emitFb func() error) error {
	if fb != nil {
		if emitFb != nil {
			return emitFb()
		}
		return wc.emitExpr(c, fb, typ)
	}
	wc.rt.emitPanicConst(c, panicMsg)
	emitZeroPlaceholder(c, typ.wasmStorageType())
	return nil
}

func (wc *wasmCompiler) emitCastTarget(c *wasmCodeBuf, ex *CastExpr, srcVt, targetCastType wasmTypeInfo, emitSrc func() error) error {
	switch ex.TypeName {
	case "text":
		if err := emitSrc(); err != nil {
			return err
		}
		if srcVt.kind == wkNum {
			c.call(wc.rt.fnF64ToText)
		}
		return nil
	case "number":
		if srcVt.kind == wkNum {
			return emitSrc()
		}
		if err := emitSrc(); err != nil {
			return err
		}
		okPtr := wc.emitTextToF64WithOk(c)
		resTmp := wc.allocLocal(wasmF64)
		c.localSet(resTmp)
		c.localGet(okPtr)
		c.memOp(opI32Load, 2, 0)
		c.op(opI32Eqz)
		c.ifOp(wasmF64)
		if err := wc.emitFallbackOrPanic(c, ex.Fallback, wasmTypeInfo{kind: wkNum}, "Cannot convert text to number", nil); err != nil {
			return err
		}
		c.op(opElse)
		c.localGet(resTmp)
		c.op(opEnd)
		return nil
	default:
		return wc.emitCastToDomainUnion(c, ex, srcVt, targetCastType, emitSrc)
	}
}

func (wc *wasmCompiler) emitCastToDomainUnion(c *wasmCodeBuf, ex *CastExpr, srcVt, targetCastType wasmTypeInfo, emitSrc func() error) error {
	if targetCastType.kind == wkNum {
		return wc.emitCastToNumUnion(c, ex, srcVt, emitSrc)
	}
	if targetCastType.kind == wkText {
		return wc.emitCastToTextUnion(c, ex, srcVt, emitSrc)
	}
	if srcVt.kind == wkUnion && srcVt.name == ex.TypeName {
		return emitSrc()
	}
	ul := wc.unions[ex.TypeName]
	if srcVt.kind == wkRec || ul == nil {
		return wc.emitBoxUnionValue(c, ex.TypeName, srcVt, targetCastType, emitSrc)
	}
	return wc.emitCastToTaggedUnion(c, ex, srcVt, targetCastType, ul, emitSrc)
}

func (wc *wasmCompiler) emitCastToNumUnion(c *wasmCodeBuf, ex *CastExpr, srcVt wasmTypeInfo, emitSrc func() error) error {
	resTmp := wc.allocLocal(wasmF64)
	okTmp := wc.allocLocal(wasmI32)
	if err := emitSrc(); err != nil {
		return err
	}
	if srcVt.kind == wkNum {
		c.localSet(resTmp)
		c.i32Const(1)
		c.localSet(okTmp)
	} else {
		okPtr := wc.emitTextToF64WithOk(c)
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
	if err := wc.emitFallbackOrPanic(c, ex.Fallback, wasmTypeInfo{kind: wkNum}, fmt.Sprintf("Value is not valid for %s", ex.TypeName), nil); err != nil {
		return err
	}
	c.op(opElse)
	c.localGet(resTmp)
	c.op(opEnd)
	return nil
}

func (wc *wasmCompiler) emitCastToTextUnion(c *wasmCodeBuf, ex *CastExpr, srcVt wasmTypeInfo, emitSrc func() error) error {
	resTmp := wc.allocLocal(wasmI64)
	if err := emitSrc(); err != nil {
		return err
	}
	if srcVt.kind == wkNum {
		c.call(wc.rt.fnF64ToText)
	}
	c.localSet(resTmp)
	wc.emitCheckUnionValue(c, resTmp, wasmTypeInfo{kind: wkText}, ex.TypeName)
	c.op(opI32Eqz)
	c.ifOp(wasmI64)
	if err := wc.emitFallbackOrPanic(c, ex.Fallback, wasmTypeInfo{kind: wkText}, fmt.Sprintf("Value is not valid for %s", ex.TypeName), nil); err != nil {
		return err
	}
	c.op(opElse)
	c.localGet(resTmp)
	c.op(opEnd)
	return nil
}

func (wc *wasmCompiler) emitMatchUnionVariants(c *wasmCodeBuf, valLocal uint32, valKind wasmValKind, variants []wasmUnionVariant, matchedL, outBoxL uint32) {
	for _, vr := range variants {
		if vr.kind != valKind {
			continue
		}
		c.localGet(matchedL)
		c.op(opI32Eqz)
		c.ifOp(wasmBlockVoid)
		wc.emitCheckVariants(c, valLocal, wasmTypeInfo{kind: valKind}, []wasmUnionVariant{vr})
		c.ifOp(wasmBlockVoid)
		_ = wc.emitBoxUnion(c, outBoxL, vr.tag, func() error {
			c.localGet(valLocal)
			if valKind == wkNum {
				c.op(opI64ReinterpretF64)
			}
			return nil
		})
		c.i32Const(1)
		c.localSet(matchedL)
		c.op(opEnd)
		c.op(opEnd)
	}
}

func (wc *wasmCompiler) emitCastToTaggedUnion(c *wasmCodeBuf, ex *CastExpr, srcVt, targetCastType wasmTypeInfo, ul *wasmUnionLayout, emitSrc func() error) error {
	matchedL := wc.allocLocal(wasmI32)
	outBoxL := wc.allocLocal(wasmI32)
	c.i32Const(0)
	c.localSet(matchedL)
	c.i32Const(0)
	c.localSet(outBoxL)
	switch srcVt.kind {
	case wkNum:
		numL := wc.allocLocal(wasmF64)
		if err := emitSrc(); err != nil {
			return err
		}
		c.localSet(numL)
		wc.emitMatchUnionVariants(c, numL, wkNum, ul.variants, matchedL, outBoxL)
	case wkText:
		txtL := wc.allocLocal(wasmI64)
		if err := emitSrc(); err != nil {
			return err
		}
		c.localSet(txtL)
		wc.emitMatchUnionVariants(c, txtL, wkText, ul.variants, matchedL, outBoxL)
		hasNumVar := false
		for _, vr := range ul.variants {
			if vr.kind == wkNum {
				hasNumVar = true
				break
			}
		}
		if hasNumVar {
			c.localGet(matchedL)
			c.op(opI32Eqz)
			c.ifOp(wasmBlockVoid)
			resNumL := wc.allocLocal(wasmF64)
			c.localGet(txtL)
			okPtr := wc.emitTextToF64WithOk(c)
			c.localSet(resNumL)
			c.localGet(okPtr)
			c.memOp(opI32Load, 2, 0)
			c.ifOp(wasmBlockVoid)
			wc.emitMatchUnionVariants(c, resNumL, wkNum, ul.variants, matchedL, outBoxL)
			c.op(opEnd)
			c.op(opEnd)
		}
	}
	c.localGet(matchedL)
	c.op(opI32Eqz)
	c.ifOp(wasmI32)
	if err := wc.emitFallbackOrPanic(c, ex.Fallback, targetCastType, fmt.Sprintf("Value is not valid for %s", ex.TypeName), func() error {
		return wc.emitValueForField(c, ex.Fallback, targetCastType)
	}); err != nil {
		return err
	}
	c.op(opElse)
	c.localGet(outBoxL)
	c.op(opEnd)
	return nil
}

func (wc *wasmCompiler) emitCastList(c *wasmCodeBuf, ex *CastExpr, vt, targetCastType wasmTypeInfo) error {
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
	c.block()
	c.loop()
	c.localGet(idxL)
	c.localGet(lenL)
	c.op(opI32GeS)
	c.brIf()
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
	if err := wc.emitCastTarget(c, ex, elemVt, targetCastType, func() error {
		c.localGet(elemL)
		return nil
	}); err != nil {
		return err
	}
	emitBoxToI64(c, targetCastType)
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

func (wc *wasmCompiler) emitCastLookupFallback(c *wasmCodeBuf, ex *CastExpr, lookup *LookupExpr, vt, targetCastType wasmTypeInfo) error {
	missLocal := wc.allocLocal(wasmI32)
	c.i32Const(0)
	c.localSet(missLocal)
	rawLocal := wc.allocLocal(vt.wasmStorageType())
	if err := wc.emitLookupExpr(c, lookup, vt, int64(missLocal)); err != nil {
		return err
	}
	c.localSet(rawLocal)

	c.localGet(missLocal)
	c.ifOp(targetCastType.wasmStorageType())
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
		if err := wc.emitBoxUnionValue(c, ex.TypeName, fbVt, targetCastType, func() error {
			return wc.emitExpr(c, ex.Fallback, fbVt)
		}); err != nil {
			return err
		}
	}
	c.op(opElse)
	if err := wc.emitCastTarget(c, ex, vt, targetCastType, func() error {
		c.localGet(rawLocal)
		return nil
	}); err != nil {
		return err
	}
	c.op(opEnd)
	return nil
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
	return wc.encodeDomainPatternWithOrder(pat, false)
}

func (wc *wasmCompiler) encodeDomainPatternWithOrder(pat *resolvedTextPattern, preserveOrder bool) uint32 {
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
			rep := max(seg.repeat, 1)
			binary.LittleEndian.PutUint32(buf[off+4:off+8], uint32(rep))
			vars := make([]resolvedUnionVariant, len(seg.subVariants))
			copy(vars, seg.subVariants)
			if !preserveOrder {
				sort.SliceStable(vars, func(a, b int) bool {
					if vars[a].kind == variantStringLit && vars[b].kind == variantStringLit {
						return len(vars[a].strVal) > len(vars[b].strVal)
					}
					return vars[a].kind < vars[b].kind
				})
			}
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
					subPtr := wc.encodeDomainPatternWithOrder(sv.textPattern, preserveOrder)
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
		if rt.kind == wkSet {
			c.memOp(opI32Load, 2, 0)
		}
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
		c.block()
		c.loop()
		c.localGet(idxL)
		c.localGet(lenL)
		c.op(opI32GeS)
		c.brIf()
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

func (wc *wasmCompiler) resolveRecordFieldVariants(recName string, rf wasmRecordField) []wasmUnionVariant {
	if len(rf.def.Allowed) > 0 {
		tmpU := &UnionDecl{Name: recName + "." + rf.name, Variants: rf.def.Allowed}
		wc.registerUnion(tmpU.Name, tmpU, "")
		if ul := wc.unions[tmpU.Name]; ul != nil {
			return ul.variants
		}
		return nil
	}
	typeExpr := rf.def.Domain
	if typeExpr == nil {
		typeExpr = rf.def.Default
	}
	if typeExpr == nil {
		return nil
	}
	modPrefix := ""
	if idx := strings.IndexByte(recName, '.'); idx >= 0 {
		modPrefix = recName[:idx+1]
	}
	switch de := typeExpr.(type) {
	case *NumberConstraintExpr:
		bounds := make([]resolvedBound, 0, len(de.Bounds))
		for _, b := range de.Bounds {
			if bv, ok := wc.evalWasmBoundNum(b.Value); ok {
				bounds = append(bounds, resolvedBound{op: b.Op, val: bv})
			}
		}
		return []wasmUnionVariant{{kind: wkNum, isRange: true, bounds: bounds}}
	case *TextPatternExpr:
		pat := wc.resolveWasmTextPattern(de, recName+"."+rf.name, "")
		return []wasmUnionVariant{{kind: wkText, isPattern: true, pattern: pat}}
	case *IdentExpr:
		if modPrefix != "" {
			if ul := wc.unions[modPrefix+de.Name]; ul != nil {
				return ul.variants
			}
		}
		if ul := wc.unions[de.Name]; ul != nil {
			return ul.variants
		}
	case *FieldExpr:
		if id, ok := de.Target.(*IdentExpr); ok {
			if ul := wc.unions[id.Name+"."+de.Field]; ul != nil {
				return ul.variants
			}
		}
	}
	return nil
}

func (wc *wasmCompiler) emitValidateRecordField(c *wasmCodeBuf, recName string, recPtrLocal uint32, rf wasmRecordField) {
	if rf.def == nil {
		return
	}
	variants := wc.resolveRecordFieldVariants(recName, rf)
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
	if targetType.kind == wkUnion && (vt.kind != wkUnion || vt.name != targetType.name) {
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
			if err := wc.emitBoxUnion(c, boxPtr, tag, func() error {
				if err := wc.emitExpr(c, valExpr, vt); err != nil {
					return err
				}
				emitBoxToI64(c, vt)
				return nil
			}); err != nil {
				return err
			}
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
