package ease

import (
	"fmt"
	"strings"
)

func (wc *wasmCompiler) emitSequenceExpr(c *wasmCodeBuf, ex *SequenceExpr) error {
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
}

func (wc *wasmCompiler) emitTypedSequenceExpr(c *wasmCodeBuf, ex *TypedSequenceExpr) error {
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
					if err := wc.emitStoreRecordField(c, recTmp, lay.name, rf, u.Value); err != nil {
						return err
					}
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
}

func (wc *wasmCompiler) emitMapExpr(c *wasmCodeBuf, ex *MapExpr) error {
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
}

func (wc *wasmCompiler) emitGridExpr(c *wasmCodeBuf, ex *GridExpr) error {
	xL := wc.allocLocal(wasmF64)
	yL := wc.allocLocal(wasmF64)
	if err := wc.emitExpr(c, ex.XExpr, wasmTypeInfo{kind: wkNum}); err != nil {
		return err
	}
	c.localSet(xL)
	if err := wc.emitExpr(c, ex.YExpr, wasmTypeInfo{kind: wkNum}); err != nil {
		return err
	}
	c.localSet(yL)
	if len(ex.Rows) > 0 {
		return wc.emitGridRowsLiteral(c, ex, xL, yL)
	}
	elemT := wasmTypeInfo{kind: wc.typeKindForName(ex.ElemType), name: ex.ElemType}
	if ex.FillExpr != nil {
		return wc.emitFillGridExpr(c, ex, elemT, xL, yL)
	}
	return wc.emitDefaultGridExpr(c, elemT, xL, yL)
}

func (wc *wasmCompiler) emitGridRowsLiteral(c *wasmCodeBuf, ex *GridExpr, xL, yL uint32) error {
	rows := len(ex.Rows)
	cols := len(ex.Rows[0])
	// Verify xL and yL are integers matching cols and rows
	c.localGet(xL)
	c.localGet(xL)
	c.op(opF64Trunc)
	c.op(opF64Ne)
	c.localGet(yL)
	c.localGet(yL)
	c.op(opF64Trunc)
	c.op(opF64Ne)
	c.op(opI32Or)
	c.localGet(xL)
	c.f64Const(float64(cols))
	c.op(opF64Ne)
	c.op(opI32Or)
	c.localGet(yL)
	c.f64Const(float64(rows))
	c.op(opF64Ne)
	c.op(opI32Or)
	c.ifOp(wasmBlockVoid)
	wc.rt.emitPanicConst(c, "Grid literal dimensions do not match header")
	c.op(opEnd)

	c.i32Const(int32(cols))
	c.i32Const(int32(rows))
	c.call(wc.rt.fnGridAlloc)
	gridL := wc.allocLocal(wasmI32)
	c.localTee(gridL)
	c.memOp(opI32Load, 2, 0)
	dataL := wc.allocLocal(wasmI32)
	c.localSet(dataL)
	elemT := wasmTypeInfo{kind: wc.typeKindForName(ex.ElemType), name: ex.ElemType}
	for y, row := range ex.Rows {
		for x, cellExpr := range row {
			idx := y*cols + x
			c.localGet(dataL)
			if idx > 0 {
				c.i32Const(int32(idx * 8))
				c.op(opI32Add)
			}
			if err := wc.emitGridCellValueI64(c, cellExpr, elemT); err != nil {
				return err
			}
			c.memOp(opI64Store, 3, 0)
		}
	}
	c.localGet(gridL)
	return nil
}

func (wc *wasmCompiler) emitGridCellValueI64(c *wasmCodeBuf, valExpr Expr, elemT wasmTypeInfo) error {
	if ul := wc.unions[elemT.name]; ul != nil && (elemT.kind == wkNum || elemT.kind == wkText) {
		valL := wc.allocLocal(elemT.wasmStorageType())
		if err := wc.emitExpr(c, valExpr, elemT); err != nil {
			return err
		}
		c.localSet(valL)
		wc.emitCheckVariants(c, valL, elemT, ul.variants)
		c.op(opI32Eqz)
		c.ifOp(wasmBlockVoid)
		wc.rt.emitPanicConst(c, "Grid element does not satisfy domain constraint")
		c.op(opEnd)
		c.localGet(valL)
		if elemT.kind == wkNum {
			c.op(opI64ReinterpretF64)
		}
		return nil
	}
	return wc.emitExprAsI64(c, valExpr, elemT)
}

func (wc *wasmCompiler) emitFillGridExpr(c *wasmCodeBuf, ex *GridExpr, elemT wasmTypeInfo, wL, hL uint32) error {
	if elemT.kind == wkRec {
		if lay := wc.records[elemT.name]; lay != nil {
			return wc.emitFillRecordGrid(c, ex.FillExpr, elemT, lay, wL, hL)
		}
	}
	if elemT.kind == wkUnion {
		return wc.emitFillBoxedUnionGrid(c, ex.FillExpr, elemT, wL, hL)
	}
	c.localGet(wL)
	c.localGet(hL)
	if err := wc.emitGridCellValueI64(c, ex.FillExpr, elemT); err != nil {
		return err
	}
	c.call(wc.rt.fnGridNew)
	return nil
}

func (wc *wasmCompiler) emitDefaultGridExpr(c *wasmCodeBuf, elemT wasmTypeInfo, wL, hL uint32) error {
	if elemT.kind == wkRec {
		if lay := wc.records[elemT.name]; lay != nil {
			return wc.emitDefaultRecordGrid(c, elemT, lay, wL, hL)
		}
	}
	if elemT.kind == wkUnion {
		return wc.emitDefaultBoxedUnionGrid(c, elemT, wL, hL)
	}
	c.localGet(wL)
	c.localGet(hL)
	if err := wc.emitDefaultValue(c, elemT); err != nil {
		return err
	}
	switch elemT.wasmStorageType() {
	case wasmF64:
		c.op(opI64ReinterpretF64)
	case wasmI32:
		c.op(opI64ExtendI32U)
	}
	c.call(wc.rt.fnGridNew)
	return nil
}

func (wc *wasmCompiler) emitClonePtrGrid(c *wasmCodeBuf, protoL uint32, cloneSize int32, wL, hL uint32) {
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
	c.block()
	c.loop()
	c.localGet(iL)
	c.localGet(totalL)
	c.op(opI32GeS)
	c.brIf()
	c.i32Const(cloneSize)
	c.call(wc.rt.fnAlloc)
	c.localTee(cellL)
	c.localGet(protoL)
	c.i32Const(cloneSize)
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
}

func (wc *wasmCompiler) emitFillRecordGrid(c *wasmCodeBuf, fillExpr Expr, ft wasmTypeInfo, lay *wasmRecordLayout, wL, hL uint32) error {
	protoL := wc.allocLocal(wasmI32)
	if err := wc.emitExpr(c, fillExpr, ft); err != nil {
		return err
	}
	c.localSet(protoL)
	wc.emitClonePtrGrid(c, protoL, int32(lay.size), wL, hL)
	return nil
}

func (wc *wasmCompiler) emitDefaultRecordGrid(c *wasmCodeBuf, ft wasmTypeInfo, lay *wasmRecordLayout, wL, hL uint32) error {
	protoL := wc.allocLocal(wasmI32)
	if err := wc.emitDefaultValue(c, ft); err != nil {
		return err
	}
	c.localSet(protoL)
	wc.emitClonePtrGrid(c, protoL, int32(lay.size), wL, hL)
	return nil
}

func (wc *wasmCompiler) emitFillBoxedUnionGrid(c *wasmCodeBuf, fillExpr Expr, ft wasmTypeInfo, wL, hL uint32) error {
	protoL := wc.allocLocal(wasmI32)
	if err := wc.emitExpr(c, fillExpr, ft); err != nil {
		return err
	}
	c.localSet(protoL)
	wc.emitClonePtrGrid(c, protoL, 16, wL, hL)
	return nil
}

func (wc *wasmCompiler) emitDefaultBoxedUnionGrid(c *wasmCodeBuf, ft wasmTypeInfo, wL, hL uint32) error {
	protoL := wc.allocLocal(wasmI32)
	if err := wc.emitDefaultValue(c, ft); err != nil {
		return err
	}
	c.localSet(protoL)
	wc.emitClonePtrGrid(c, protoL, 16, wL, hL)
	return nil
}

func (wc *wasmCompiler) emitWhereExpr(c *wasmCodeBuf, ex *WhereExpr) error {
	lt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
	switch lt.kind {
	case wkMap:
		return wc.emitWhereMap(c, ex, lt)
	case wkGrid:
		return wc.emitWhereGrid(c, ex, lt)
	default:
		return wc.emitWhereList(c, ex, lt)
	}
}

func (wc *wasmCompiler) emitWhereMap(c *wasmCodeBuf, ex *WhereExpr, lt wasmTypeInfo) error {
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

	kType, vType := mapKeyValTypes(lt)
	keySlot, valSlot, idxSlot, restoreIt := wc.pushLoopMapItVars(kType, vType)
	defer restoreIt()

	iL := wc.allocLocal(wasmI32)
	keyRawL := wc.allocLocal(wasmI64)
	valRawL := wc.allocLocal(wasmI64)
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
	wc.emitSetVar(c, idxSlot)

	c.localGet(keysDataL)
	c.localGet(iL)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI64Load, 3, 0)
	c.localTee(keyRawL)
	emitUnboxI64(c, kType)
	wc.emitSetVar(c, keySlot)

	c.localGet(valsDataL)
	c.localGet(iL)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI64Load, 3, 0)
	c.localTee(valRawL)
	emitUnboxI64(c, vType)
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

func (wc *wasmCompiler) emitWhereGrid(c *wasmCodeBuf, ex *WhereExpr, lt wasmTypeInfo) error {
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

	elemType := gridElemType(lt)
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

	c.localGet(dataL)
	c.localGet(iL)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI64Load, 3, 0)
	c.localTee(valI64)
	emitUnboxI64(c, elemType)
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

func (wc *wasmCompiler) emitWhereList(c *wasmCodeBuf, ex *WhereExpr, lt wasmTypeInfo) error {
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
	c.memOp(opI64Load, 3, 0)
	c.localTee(elI64)
	emitUnboxI64(c, elemType)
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
}

func (wc *wasmCompiler) emitProjectExpr(c *wasmCodeBuf, ex *ProjectExpr) error {
	lt := wc.inferExprTypeWithEnv(ex.Source, wc.curEnvTypes(), "")
	switch lt.kind {
	case wkMap:
		return wc.emitProjectMap(c, ex, lt)
	case wkGrid:
		return wc.emitProjectGrid(c, ex, lt)
	default:
		return wc.emitProjectList(c, ex, lt)
	}
}

func (wc *wasmCompiler) emitProjectMap(c *wasmCodeBuf, ex *ProjectExpr, lt wasmTypeInfo) error {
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

	kType, vType := mapKeyValTypes(lt)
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
	wc.emitSetVar(c, idxSlot)

	c.localGet(keysDataL)
	c.localGet(iL)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI64Load, 3, 0)
	emitUnboxI64(c, kType)
	wc.emitSetVar(c, keySlot)

	c.localGet(valsDataL)
	c.localGet(iL)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI64Load, 3, 0)
	emitUnboxI64(c, vType)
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

func (wc *wasmCompiler) emitProjectGrid(c *wasmCodeBuf, ex *ProjectExpr, lt wasmTypeInfo) error {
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

	srcElem := gridElemType(lt)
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
	c.memOp(opI64Load, 3, 0)
	emitUnboxI64(c, srcElem)
	wc.emitSetVar(c, valSlot)

	c.localGet(outData)
	c.localGet(iL)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	if err := wc.emitExpr(c, ex.Body, dstElem); err != nil {
		return err
	}
	emitBoxToI64(c, dstElem)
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

func (wc *wasmCompiler) emitProjectList(c *wasmCodeBuf, ex *ProjectExpr, lt wasmTypeInfo) error {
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
	c.memOp(opI64Load, 3, 0)
	emitUnboxI64(c, srcElem)
	wc.emitSetVar(c, itSlot)

	c.localGet(outList)
	if err := wc.emitExpr(c, ex.Body, dstElem); err != nil {
		return err
	}
	emitBoxToI64(c, dstElem)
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

func (wc *wasmCompiler) emitQuantifierExpr(c *wasmCodeBuf, ex *QuantifierExpr) error {
	lt := wc.inferExprTypeWithEnv(ex.Source, wc.curEnvTypes(), "")
	switch lt.kind {
	case wkMap:
		return wc.emitQuantifierMap(c, ex, lt)
	case wkGrid:
		return wc.emitQuantifierGrid(c, ex, lt)
	default:
		return wc.emitQuantifierList(c, ex, lt)
	}
}

func (wc *wasmCompiler) emitQuantifierMap(c *wasmCodeBuf, ex *QuantifierExpr, lt wasmTypeInfo) error {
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
	emitQuantifierInitRes(c, ex.Kind, resLocal)

	kType, vType := mapKeyValTypes(lt)
	keySlot, valSlot, idxSlot, restoreIt := wc.pushLoopMapItVars(kType, vType)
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
	wc.emitSetVar(c, idxSlot)

	c.localGet(keysDataL)
	c.localGet(iL)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI64Load, 3, 0)
	emitUnboxI64(c, kType)
	wc.emitSetVar(c, keySlot)

	c.localGet(valsDataL)
	c.localGet(iL)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI64Load, 3, 0)
	emitUnboxI64(c, vType)
	wc.emitSetVar(c, valSlot)

	if err := wc.emitExpr(c, ex.Cond, wasmTypeInfo{kind: wkCond}); err != nil {
		return err
	}
	c.ifOp(wasmBlockVoid)
	emitQuantifierHitBreak(c, ex.Kind, resLocal)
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

func (wc *wasmCompiler) emitQuantifierGrid(c *wasmCodeBuf, ex *QuantifierExpr, lt wasmTypeInfo) error {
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
	emitQuantifierInitRes(c, ex.Kind, resLocal)

	srcElem := gridElemType(lt)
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

	c.localGet(dataL)
	c.localGet(iL)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI64Load, 3, 0)
	emitUnboxI64(c, srcElem)
	wc.emitSetVar(c, valSlot)

	if err := wc.emitExpr(c, ex.Cond, wasmTypeInfo{kind: wkCond}); err != nil {
		return err
	}
	c.ifOp(wasmBlockVoid)
	emitQuantifierHitBreak(c, ex.Kind, resLocal)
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

func (wc *wasmCompiler) emitQuantifierList(c *wasmCodeBuf, ex *QuantifierExpr, lt wasmTypeInfo) error {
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
	emitQuantifierInitRes(c, ex.Kind, resLocal)

	srcElem := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
	if srcElem.kind == wkVoid {
		srcElem.kind = wkNum
	}
	itSlot, idxSlot, restoreIt := wc.pushLoopItVars(srcElem)
	defer restoreIt()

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
	c.memOp(opI64Load, 3, 0)
	emitUnboxI64(c, srcElem)
	wc.emitSetVar(c, itSlot)

	if err := wc.emitExpr(c, ex.Cond, wasmTypeInfo{kind: wkCond}); err != nil {
		return err
	}
	c.ifOp(wasmBlockVoid)
	emitQuantifierHitBreak(c, ex.Kind, resLocal)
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
}

func emitQuantifierInitRes(c *wasmCodeBuf, kind string, resLocal uint32) {
	if kind == "none" {
		c.i32Const(1)
	} else {
		c.i32Const(0)
	}
	c.localSet(resLocal)
}

func emitQuantifierHitBreak(c *wasmCodeBuf, kind string, resLocal uint32) {
	if kind == "none" {
		c.i32Const(0)
	} else {
		c.i32Const(1)
	}
	c.localSet(resLocal)
	c.br(2)
}

func (wc *wasmCompiler) emitUpdateExpr(c *wasmCodeBuf, ex *UpdateExpr) error {
	lt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
	if ex.Index2 != nil {
		return wc.emitGridUpdate(c, ex, lt)
	}
	if ex.Index != nil {
		return wc.emitIndexedUpdate(c, ex, lt)
	}
	return wc.emitRecordListUpdate(c, ex, lt)
}

func (wc *wasmCompiler) emitGridUpdate(c *wasmCodeBuf, ex *UpdateExpr, lt wasmTypeInfo) error {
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

func (wc *wasmCompiler) emitIndexedUpdate(c *wasmCodeBuf, ex *UpdateExpr, lt wasmTypeInfo) error {
	if lt.kind == wkMap {
		kT, vT := mapKeyValTypes(lt)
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

func (wc *wasmCompiler) emitRecordListUpdate(c *wasmCodeBuf, ex *UpdateExpr, lt wasmTypeInfo) error {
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
	c.memOp(opI64Load, 3, 0)
	c.localTee(elI64)
	c.op(opI32WrapI64)
	c.localTee(elI32)
	wc.emitSetVar(c, itSlot)

	c.localGet(outList)
	if ex.Where != nil {
		if err := wc.emitExpr(c, ex.Where, wasmTypeInfo{kind: wkCond}); err != nil {
			return err
		}
		c.ifOp(wasmI64)
		if err := wc.emitRecordCloneAndUpdate(c, ex.Updates, lay, elI32, dstTmp); err != nil {
			return err
		}
		c.op(opElse)
		c.localGet(elI64)
		c.op(opEnd)
	} else if err := wc.emitRecordCloneAndUpdate(c, ex.Updates, lay, elI32, dstTmp); err != nil {
		return err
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
}

func (wc *wasmCompiler) emitRecordCloneAndUpdate(c *wasmCodeBuf, updates []WithFieldUpdate, lay *wasmRecordLayout, elI32, dstTmp uint32) error {
	c.i32Const(int32(lay.size))
	c.call(wc.rt.fnAlloc)
	c.localTee(dstTmp)
	c.localGet(elI32)
	c.i32Const(int32(lay.size))
	c.call(wc.rt.fnMemcpy)
	for _, u := range updates {
		rf, ok := lay.byName[u.Name]
		if !ok {
			continue
		}
		if err := wc.emitStoreRecordField(c, dstTmp, lay.name, rf, u.Value); err != nil {
			return err
		}
	}
	c.localGet(dstTmp)
	c.op(opI64ExtendI32U)
	return nil
}

func (wc *wasmCompiler) emitSortByExpr(c *wasmCodeBuf, ex *SortByExpr) error {
	lt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
	outList, outData, nLocal, elemType, err := wc.emitSortInitList(c, ex.Target, lt)
	if err != nil {
		return err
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
	for m := range kCount {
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

	if err := wc.emitSortEvalKeys(c, sortKeys, outData, nLocal, elemType, itSlot, idxSlot, keyBufs, keyTypes); err != nil {
		return err
	}
	wc.emitSortInsertionPass(c, outData, nLocal, keyBufs, keyTypes, savedKeys)
	c.localGet(outList)
	return nil
}

func (wc *wasmCompiler) emitSortInitList(c *wasmCodeBuf, target Expr, lt wasmTypeInfo) (outList, outData, nLocal uint32, elemType wasmTypeInfo, err error) {
	outList = wc.allocLocal(wasmI32)
	nLocal = wc.allocLocal(wasmI32)
	outData = wc.allocLocal(wasmI32)

	if lt.kind == wkMap {
		srcMap := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, target, lt); err != nil {
			return 0, 0, 0, wasmTypeInfo{}, err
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
		c.block()
		c.loop()
		c.localGet(iFill)
		c.localGet(nLocal)
		c.op(opI32GeS)
		c.brIf()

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
		return outList, outData, nLocal, elemType, nil
	}

	srcList := wc.allocLocal(wasmI32)
	srcData := wc.allocLocal(wasmI32)
	if err := wc.emitExpr(c, target, lt); err != nil {
		return 0, 0, 0, wasmTypeInfo{}, err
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

	return outList, outData, nLocal, wc.listElemWasmType(lt), nil
}

func (wc *wasmCompiler) emitSortEvalKeys(c *wasmCodeBuf, sortKeys []Expr, outData, nLocal uint32, elemType wasmTypeInfo, itSlot, idxSlot wasmVarSlot, keyBufs []uint32, keyTypes []wasmTypeInfo) error {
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

	c.localGet(outData)
	c.localGet(iLocal)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI64Load, 3, 0)
	emitUnboxI64(c, elemType)
	wc.emitSetVar(c, itSlot)

	for m, keyExpr := range sortKeys {
		c.localGet(keyBufs[m])
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)

		kt, err := wc.emitSortKeyValue(c, keyExpr)
		if err != nil {
			return err
		}
		keyTypes[m] = kt
		c.memOp(opI64Store, 3, 0)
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

func (wc *wasmCompiler) emitSortKeyValue(c *wasmCodeBuf, keyExpr Expr) (wasmTypeInfo, error) {
	if fe, isField := keyExpr.(*FieldExpr); isField {
		closedVars, isClosedUnion := wc.lookupClosedUnionField(fe)
		if isClosedUnion {
			return wasmTypeInfo{kind: wkNum}, wc.emitClosedUnionKeyIndex(c, keyExpr, closedVars)
		}
	}
	kt := wc.inferExprTypeWithEnv(keyExpr, wc.curEnvTypes(), "")
	switch kt.kind {
	case wkText:
		return kt, wc.emitExpr(c, keyExpr, wasmTypeInfo{kind: wkText})
	case wkRec, wkUnion:
		if err := wc.emitExpr(c, keyExpr, kt); err != nil {
			return kt, err
		}
		c.op(opI64ExtendI32U)
		return kt, nil
	default:
		if err := wc.emitExpr(c, keyExpr, wasmTypeInfo{kind: wkNum}); err != nil {
			return wasmTypeInfo{}, err
		}
		c.op(opI64ReinterpretF64)
		return wasmTypeInfo{kind: wkNum}, nil
	}
}

func (wc *wasmCompiler) lookupClosedUnionField(fe *FieldExpr) ([]wasmUnionVariant, bool) {
	ft := wc.inferExprTypeWithEnv(fe.Target, wc.curEnvTypes(), "")
	if ft.kind == wkRec && ft.name != "" {
		return wc.closedLiteralUnionVariants(ft.name, fe.Field)
	}
	if ft.kind == wkMapEntry && fe.Field == "key" && ft.keyName != "" {
		return wc.closedLiteralUnionVariantsByName(ft.keyName)
	}
	if ft.kind == wkMapEntry && fe.Field == "value" && ft.name != "" {
		return wc.closedLiteralUnionVariantsByName(ft.name)
	}
	return nil, false
}

func (wc *wasmCompiler) emitClosedUnionKeyIndex(c *wasmCodeBuf, keyExpr Expr, closedVars []wasmUnionVariant) error {
	kt := wc.inferExprTypeWithEnv(keyExpr, wc.curEnvTypes(), "")
	idxF64 := wc.allocLocal(wasmF64)
	if kt.kind == wkText || (len(closedVars) > 0 && closedVars[0].kind == wkText) {
		valI64 := wc.allocLocal(wasmI64)
		if err := wc.emitExpr(c, keyExpr, wasmTypeInfo{kind: wkText}); err != nil {
			return err
		}
		c.localSet(valI64)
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
	} else {
		valF64 := wc.allocLocal(wasmF64)
		if err := wc.emitExpr(c, keyExpr, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localSet(valF64)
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
	}
	c.localGet(idxF64)
	c.op(opI64ReinterpretF64)
	return nil
}

func (wc *wasmCompiler) emitSortInsertionPass(c *wasmCodeBuf, outData, nLocal uint32, keyBufs []uint32, keyTypes []wasmTypeInfo, savedKeys []uint32) {
	kCount := len(keyBufs)
	iLocal := wc.allocLocal(wasmI32)
	jLocal := wc.allocLocal(wasmI32)
	savedEl := wc.allocLocal(wasmI64)
	curKey := wc.allocLocal(wasmI64)
	cmpRes := wc.allocLocal(wasmI32)

	c.i32Const(1)
	c.localSet(iLocal)
	c.block()
	c.loop()
	c.localGet(iLocal)
	c.localGet(nLocal)
	c.op(opI32GeS)
	c.brIf()

	c.localGet(outData)
	c.localGet(iLocal)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI64Load, 3, 0)
	c.localSet(savedEl)
	for m := range kCount {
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

	c.block()
	c.loop()
	c.localGet(jLocal)
	c.i32Const(0)
	c.op(opI32LtS)
	c.brIf()

	// Multi-key comparison: set cmpRes = -1 / 0 / 1 across keys 0..K-1.
	c.i32Const(0)
	c.localSet(cmpRes)
	for m := range kCount {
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
	c.brIf()

	// Shift element and keys from j to j+1.
	emitShiftElem := func(buf uint32) {
		c.localGet(buf)
		c.localGet(jLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.localGet(buf)
		c.localGet(jLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.memOp(opI64Store, 3, 0)
	}
	emitShiftElem(outData)
	for m := range kCount {
		emitShiftElem(keyBufs[m])
	}

	c.localGet(jLocal)
	c.i32Const(1)
	c.op(opI32Sub)
	c.localSet(jLocal)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)

	// Store savedEl and savedKeys at j+1.
	emitStoreAtJPlus1 := func(buf, valLocal uint32) {
		c.localGet(buf)
		c.localGet(jLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.localGet(valLocal)
		c.memOp(opI64Store, 3, 0)
	}
	emitStoreAtJPlus1(outData, savedEl)
	for m := range kCount {
		emitStoreAtJPlus1(keyBufs[m], savedKeys[m])
	}

	c.localGet(iLocal)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(iLocal)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)
}

func mapKeyValTypes(lt wasmTypeInfo) (kType, vType wasmTypeInfo) {
	kType = wasmTypeInfo{kind: lt.keyKind, name: lt.keyName}
	if kType.kind == wkVoid {
		kType = wasmTypeInfo{kind: wkText}
	}
	vType = wasmTypeInfo{kind: lt.elemKind, name: lt.name}
	if vType.kind == wkVoid {
		vType = wasmTypeInfo{kind: wkText}
	}
	return kType, vType
}

func gridElemType(lt wasmTypeInfo) wasmTypeInfo {
	elemType := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
	if elemType.kind == wkVoid {
		elemType.kind = wkNum
	}
	return elemType
}
