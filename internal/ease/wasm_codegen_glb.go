package ease

func (wc *wasmCompiler) emitGlbExportHelpers() {
	grpLay := wc.records["screen.Group3D"]
	propLay := wc.records["screen.Prop3D"]
	meshLay := wc.records["screen.Mesh3D"]
	matLay := wc.records["screen.Material3D"]
	ptLay := wc.records["screen.Point3D"]
	pt2Lay := wc.records["screen.Point2D"]
	if grpLay == nil || propLay == nil || meshLay == nil || matLay == nil || ptLay == nil || pt2Lay == nil {
		wc.mod.setFuncBody(wc.rt.fnMeasureGlbProps, nil, []byte{opI32Const, 0})
		wc.mod.setFuncBody(wc.rt.fnMeasureGlbGroups, nil, []byte{opI32Const, 0})
		wc.mod.setFuncBody(wc.rt.fnEmitGlbProps, nil, nil)
		wc.mod.setFuncBody(wc.rt.fnEmitGlbGroups, nil, nil)
		return
	}
	wc.emitMeasureGlbPropsBody(propLay, meshLay)
	wc.emitMeasureGlbGroupsBody(grpLay)
	wc.emitGlbPropsBody(propLay, meshLay, matLay, ptLay, pt2Lay)
	wc.emitGlbGroupsBody(grpLay, ptLay)
}

func (wc *wasmCompiler) emitMeasureGlbPropsBody(propLay, meshLay *wasmRecordLayout) {
	// params: 0=propsList(i32) -> i32 byte size
	// locals: 1=n, 2=i, 3=data, 4=item, 5=meshPtr, 6=profList, 7=total
	var c wasmCodeBuf
	c.i32Const(0)
	c.localSet(7)
	c.localGet(0)
	c.ifOp(wasmBlockVoid)
	c.localGet(0)
	c.memOp(opI32Load, 2, 0)
	c.localSet(3)
	c.localGet(0)
	c.memOp(opI32Load, 2, 4)
	c.localSet(1)
	c.i32Const(0)
	c.localSet(2)
	c.block()
	c.loop()
	c.localGet(2)
	c.localGet(1)
	c.op(opI32GeS)
	c.brIf()

	c.localGet(7)
	c.i32Const(120)
	c.op(opI32Add)
	c.localSet(7)

	c.localGet(3)
	c.localGet(2)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI32Load, 2, 0)
	c.localTee(4)
	c.ifOp(wasmBlockVoid)
	c.localGet(4)
	c.memOp(opI32Load, 2, propLay.byName["mesh"].offset)
	c.localTee(5)
	c.ifOp(wasmBlockVoid)
	if profField, ok := meshLay.byName["profile"]; ok {
		c.localGet(5)
		c.memOp(opI32Load, 2, profField.offset)
		c.localTee(6)
		c.ifOp(wasmBlockVoid)
		c.localGet(7)
		c.localGet(6)
		c.memOp(opI32Load, 2, 4)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.localSet(7)
		c.op(opEnd)
	}
	c.op(opEnd)
	c.op(opEnd)

	c.localGet(2)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(2)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)
	c.op(opEnd)
	c.localGet(7)
	wc.mod.setFuncBody(wc.rt.fnMeasureGlbProps, []byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, c.b)
}

func (wc *wasmCompiler) emitMeasureGlbGroupsBody(grpLay *wasmRecordLayout) {
	// params: 0=groupsList(i32) -> i32 byte size
	// locals: 1=n(i32), 2=i(i32), 3=data(i32), 4=item(i32), 5=sub(i32), 6=total(i32)
	var c wasmCodeBuf
	c.i32Const(0)
	c.localSet(6)
	c.localGet(0)
	c.ifOp(wasmBlockVoid)
	c.localGet(0)
	c.memOp(opI32Load, 2, 0)
	c.localSet(3)
	c.localGet(0)
	c.memOp(opI32Load, 2, 4)
	c.localSet(1)
	c.i32Const(0)
	c.localSet(2)
	c.block()
	c.loop()
	c.localGet(2)
	c.localGet(1)
	c.op(opI32GeS)
	c.brIf()

	c.localGet(3)
	c.localGet(2)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI32Load, 2, 0)
	c.localTee(4)
	c.ifOp(wasmBlockVoid)
	// Group header = 52 bytes
	c.localGet(6)
	c.i32Const(52)
	c.op(opI32Add)
	c.localSet(6)

	c.localGet(4)
	c.memOp(opI32Load, 2, grpLay.byName["props"].offset)
	c.localTee(5)
	c.ifOp(wasmBlockVoid)
	c.localGet(6)
	c.localGet(5)
	c.call(wc.rt.fnMeasureGlbProps)
	c.op(opI32Add)
	c.localSet(6)
	c.op(opEnd)

	c.localGet(4)
	c.memOp(opI32Load, 2, grpLay.byName["groups"].offset)
	c.localTee(5)
	c.ifOp(wasmBlockVoid)
	c.localGet(6)
	c.localGet(5)
	c.call(wc.rt.fnMeasureGlbGroups)
	c.op(opI32Add)
	c.localSet(6)
	c.op(opEnd)
	c.op(opEnd)

	c.localGet(2)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(2)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)
	c.op(opEnd)
	c.localGet(6)
	wc.mod.setFuncBody(wc.rt.fnMeasureGlbGroups, []byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, c.b)
}

type glbPropPackLocals struct {
	pos, item, matPtr, meshPtr, profList, profLen, j, profData, pt2Ptr uint32
	propLay, matLay, meshLay, pt2Lay                                   *wasmRecordLayout
}

func emitPackGlbPropExtra(c *wasmCodeBuf, p glbPropPackLocals) {
	posL, itemL, matPtrL, meshPtrL := p.pos, p.item, p.matPtr, p.meshPtr
	profListL, profLenL, jL, profDataL, pt2PtrL := p.profList, p.profLen, p.j, p.profData, p.pt2Ptr
	propLay, matLay, meshLay, pt2Lay := p.propLay, p.matLay, p.meshLay, p.pt2Lay
	// prop name (i64) @92
	if nameF, ok := propLay.byName["name"]; ok {
		c.localGet(posL)
		c.localGet(itemL)
		c.memOp(opI64Load, 3, nameF.offset)
		c.memOp(opI64Store, 3, 92)
	} else {
		c.localGet(posL)
		c.i64Const(0)
		c.memOp(opI64Store, 3, 92)
	}
	// material name (i64) @100
	if nameF, ok := matLay.byName["name"]; ok {
		c.localGet(posL)
		c.localGet(matPtrL)
		c.memOp(opI64Load, 3, nameF.offset)
		c.memOp(opI64Store, 3, 100)
	} else {
		c.localGet(posL)
		c.i64Const(0)
		c.memOp(opI64Store, 3, 100)
	}
	// radius (f32) @108
	if radF, ok := meshLay.byName["radius"]; ok {
		emitStoreRecF64AsF32(c, posL, 108, meshPtrL, radF.offset)
	} else {
		c.localGet(posL)
		c.f64Const(0)
		c.op(opF32DemoteF64)
		c.memOp(opF32Store, 2, 108)
	}
	// segments (i32) @112
	if segF, ok := meshLay.byName["segments"]; ok {
		c.localGet(posL)
		c.localGet(meshPtrL)
		c.memOp(opF64Load, 3, segF.offset)
		c.op(opI32TruncF64S)
		c.memOp(opI32Store, 2, 112)
	} else {
		c.localGet(posL)
		c.i32Const(24)
		c.memOp(opI32Store, 2, 112)
	}
	// profileLen (i32) @116
	c.i32Const(0)
	c.localSet(profLenL)
	if profF, ok := meshLay.byName["profile"]; ok {
		c.localGet(meshPtrL)
		c.memOp(opI32Load, 2, profF.offset)
		c.localTee(profListL)
		c.ifOp(wasmBlockVoid)
		c.localGet(profListL)
		c.memOp(opI32Load, 2, 4)
		c.localSet(profLenL)
		c.op(opEnd)
	}
	c.localGet(posL)
	c.localGet(profLenL)
	c.memOp(opI32Store, 2, 116)

	emitAdvancePos(c, posL, 120)

	c.localGet(profLenL)
	c.i32Const(0)
	c.op(opI32GtS)
	c.ifOp(wasmBlockVoid)
	c.localGet(profListL)
	c.memOp(opI32Load, 2, 0)
	c.localSet(profDataL)
	c.i32Const(0)
	c.localSet(jL)
	c.block()
	c.loop()
	c.localGet(jL)
	c.localGet(profLenL)
	c.op(opI32GeS)
	c.brIf()

	c.localGet(profDataL)
	c.localGet(jL)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI32Load, 2, 0)
	c.localSet(pt2PtrL)
	emitStoreRecF64AsF32(c, posL, 0, pt2PtrL, pt2Lay.byName["x"].offset)
	emitStoreRecF64AsF32(c, posL, 4, pt2PtrL, pt2Lay.byName["y"].offset)
	emitAdvancePos(c, posL, 8)

	c.localGet(jL)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(jL)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)
	c.op(opEnd)
}

func (wc *wasmCompiler) emitGlbPropsBody(propLay, meshLay, matLay, ptLay, pt2Lay *wasmRecordLayout) {
	// params: 0=propsList(i32), 1=cursorPtr(i32)
	// locals: 2=n, 3=i, 4=data, 5=item, 6=pos, 7=subPtr, 8=meshPtr, 9=profList, 10=profLen, 11=ptPtr, 12=j, 13=profData, 14=pt2Ptr
	var c wasmCodeBuf
	c.localGet(0)
	c.ifOp(wasmBlockVoid)
	c.localGet(0)
	c.memOp(opI32Load, 2, 0)
	c.localSet(4)
	c.localGet(0)
	c.memOp(opI32Load, 2, 4)
	c.localSet(2)
	c.localGet(1)
	c.memOp(opI32Load, 2, 0)
	c.localSet(6)
	c.i32Const(0)
	c.localSet(3)

	c.block()
	c.loop()
	c.localGet(3)
	c.localGet(2)
	c.op(opI32GeS)
	c.brIf()

	c.localGet(4)
	c.localGet(3)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI32Load, 2, 0)
	c.localSet(5)

	c.localGet(5)
	c.memOp(opI32Load, 2, propLay.byName["mesh"].offset)
	c.localTee(8)
	c.localSet(7)
	wc.emitStoreMeshKindU8(&c, 6, 0, 7, meshLay.byName["kind"].offset)
	c.localGet(7)
	c.memOp(opI32Load, 2, meshLay.byName["size"].offset)
	c.localSet(11)
	emitStorePoint3DF32(&c, 6, 4, ptLay)

	c.localGet(5)
	c.memOp(opI32Load, 2, propLay.byName["position"].offset)
	c.localSet(11)
	emitStorePoint3DF32(&c, 6, 16, ptLay)
	c.localGet(5)
	c.memOp(opI32Load, 2, propLay.byName["rotation"].offset)
	c.localSet(11)
	emitStorePoint3DF32(&c, 6, 28, ptLay)
	c.localGet(5)
	c.memOp(opI32Load, 2, propLay.byName["scale"].offset)
	c.localSet(11)
	emitStorePoint3DF32(&c, 6, 40, ptLay)

	c.localGet(5)
	c.memOp(opI32Load, 2, propLay.byName["material"].offset)
	c.localSet(7)
	emitStorePackedTextRef(&c, 6, 52, 7, matLay.byName["color"].offset)
	emitStorePackedTextRef(&c, 6, 60, 7, matLay.byName["emissive"].offset)
	emitStoreRecF64AsF32(&c, 6, 68, 7, matLay.byName["roughness"].offset)
	emitStoreRecF64AsF32(&c, 6, 72, 7, matLay.byName["metalness"].offset)
	emitStoreRecF64AsF32(&c, 6, 76, 7, matLay.byName["glow"].offset)
	emitStoreRecF64AsF32(&c, 6, 80, 7, matLay.byName["opacity"].offset)
	wc.emitStorePatternU8(&c, 6, 84, 7, matLay.byName["pattern"].offset)
	wc.emitStoreStrFlagU8(&c, 6, 85, 7, matLay.byName["blend"].offset, "add")
	c.localGet(6)
	c.localGet(7)
	c.memOp(opF64Load, 3, matLay.byName["texture"].offset)
	c.op(opI32TruncF64S)
	c.memOp(opI32Store, 2, 88)

	emitPackGlbPropExtra(&c, glbPropPackLocals{
		pos: 6, item: 5, matPtr: 7, meshPtr: 8, profList: 9, profLen: 10, j: 12, profData: 13, pt2Ptr: 14,
		propLay: propLay, matLay: matLay, meshLay: meshLay, pt2Lay: pt2Lay,
	})

	c.localGet(3)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(3)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)

	c.localGet(1)
	c.localGet(6)
	c.memOp(opI32Store, 2, 0)
	c.op(opEnd)

	locals := []byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}
	wc.mod.setFuncBody(wc.rt.fnEmitGlbProps, locals, c.b)
}

func (wc *wasmCompiler) emitGlbGroupsBody(grpLay, ptLay *wasmRecordLayout) {
	// params: 0=groupsList(i32), 1=cursorPtr(i32)
	// locals: 2=n, 3=i, 4=data, 5=item, 6=pos, 7=propsList, 8=subGroups, 9=propCnt, 10=subCnt, 11=ptPtr
	var c wasmCodeBuf
	c.localGet(0)
	c.ifOp(wasmBlockVoid)
	c.localGet(0)
	c.memOp(opI32Load, 2, 0)
	c.localSet(4)
	c.localGet(0)
	c.memOp(opI32Load, 2, 4)
	c.localSet(2)
	c.i32Const(0)
	c.localSet(3)

	c.block()
	c.loop()
	c.localGet(3)
	c.localGet(2)
	c.op(opI32GeS)
	c.brIf()

	c.localGet(4)
	c.localGet(3)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI32Load, 2, 0)
	c.localTee(5)
	c.ifOp(wasmBlockVoid)
	c.localGet(1)
	c.memOp(opI32Load, 2, 0)
	c.localSet(6)

	// pos (0..11)
	c.localGet(5)
	c.memOp(opI32Load, 2, grpLay.byName["position"].offset)
	c.localSet(11)
	emitStorePoint3DF32(&c, 6, 0, ptLay)
	// rot (12..23)
	c.localGet(5)
	c.memOp(opI32Load, 2, grpLay.byName["rotation"].offset)
	c.localSet(11)
	emitStorePoint3DF32(&c, 6, 12, ptLay)
	// scale (24..35), default (1,1,1) if scale ptr is 0
	c.localGet(5)
	c.memOp(opI32Load, 2, grpLay.byName["scale"].offset)
	c.localTee(11)
	c.ifOp(wasmBlockVoid)
	emitStorePoint3DF32(&c, 6, 24, ptLay)
	c.op(opElse)
	c.localGet(6)
	c.f64Const(1)
	c.op(opF32DemoteF64)
	c.memOp(opF32Store, 2, 24)
	c.localGet(6)
	c.f64Const(1)
	c.op(opF32DemoteF64)
	c.memOp(opF32Store, 2, 28)
	c.localGet(6)
	c.f64Const(1)
	c.op(opF32DemoteF64)
	c.memOp(opF32Store, 2, 32)
	c.op(opEnd)

	// propsList (7), propCnt (9)
	c.localGet(5)
	c.memOp(opI32Load, 2, grpLay.byName["props"].offset)
	c.localTee(7)
	c.ifOp(wasmI32)
	c.localGet(7)
	c.memOp(opI32Load, 2, 4)
	c.op(opElse)
	c.i32Const(0)
	c.op(opEnd)
	c.localSet(9)

	// subGroups (8), subCnt (10)
	c.localGet(5)
	c.memOp(opI32Load, 2, grpLay.byName["groups"].offset)
	c.localTee(8)
	c.ifOp(wasmI32)
	c.localGet(8)
	c.memOp(opI32Load, 2, 4)
	c.op(opElse)
	c.i32Const(0)
	c.op(opEnd)
	c.localSet(10)

	c.localGet(6)
	c.localGet(9)
	c.memOp(opI32Store, 2, 36)
	c.localGet(6)
	c.localGet(10)
	c.memOp(opI32Store, 2, 40)

	// name (i64) @44
	if nameF, ok := grpLay.byName["name"]; ok {
		c.localGet(6)
		c.localGet(5)
		c.memOp(opI64Load, 3, nameF.offset)
		c.memOp(opI64Store, 3, 44)
	} else {
		c.localGet(6)
		c.i64Const(0)
		c.memOp(opI64Store, 3, 44)
	}

	// Advance cursor by 52
	c.localGet(1)
	c.localGet(6)
	c.i32Const(52)
	c.op(opI32Add)
	c.memOp(opI32Store, 2, 0)

	c.localGet(7)
	c.localGet(1)
	c.call(wc.rt.fnEmitGlbProps)

	c.localGet(8)
	c.localGet(1)
	c.call(wc.rt.fnEmitGlbGroups)
	c.op(opEnd)

	c.localGet(3)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(3)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)
	c.op(opEnd)

	locals := []byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}
	wc.mod.setFuncBody(wc.rt.fnEmitGlbGroups, locals, c.b)
}

func (wc *wasmCompiler) emitScreenExportGlbCall(c *wasmCodeBuf, ex *CallExpr) error {
	if len(ex.Args) < 2 {
		c.f64Const(0)
		return nil
	}
	worldLay := wc.records["screen.World3D"]
	if worldLay == nil {
		c.f64Const(0)
		return nil
	}
	worldL := wc.allocLocal(wasmI32)
	pathL := wc.allocLocal(wasmI64)
	propsL := wc.allocLocal(wasmI32)
	propCntL := wc.allocLocal(wasmI32)
	groupsL := wc.allocLocal(wasmI32)
	groupCntL := wc.allocLocal(wasmI32)
	totalL := wc.allocLocal(wasmI32)
	bufL := wc.allocLocal(wasmI32)
	curL := wc.allocLocal(wasmI32)

	if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkRec, name: "screen.World3D"}); err != nil {
		return err
	}
	c.localSet(worldL)
	if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
		return err
	}
	c.localSet(pathL)

	c.globalGet(wc.rt.heapPtrGlobal)
	c.globalSet(wc.rt.frameMarkGlobal)

	c.localGet(worldL)
	c.memOp(opI32Load, 2, worldLay.byName["props"].offset)
	c.localTee(propsL)
	c.ifOp(wasmI32)
	c.localGet(propsL)
	c.memOp(opI32Load, 2, 4)
	c.op(opElse)
	c.i32Const(0)
	c.op(opEnd)
	c.localSet(propCntL)

	c.i32Const(0)
	c.localSet(groupCntL)
	c.i32Const(0)
	c.localSet(groupsL)
	c.i32Const(8)
	c.localGet(propsL)
	c.call(wc.rt.fnMeasureGlbProps)
	c.op(opI32Add)
	c.localSet(totalL)

	if grpField, ok := worldLay.byName["groups"]; ok {
		c.localGet(worldL)
		c.memOp(opI32Load, 2, grpField.offset)
		c.localTee(groupsL)
		c.ifOp(wasmBlockVoid)
		c.localGet(groupsL)
		c.memOp(opI32Load, 2, 4)
		c.localSet(groupCntL)
		c.localGet(totalL)
		c.localGet(groupsL)
		c.call(wc.rt.fnMeasureGlbGroups)
		c.op(opI32Add)
		c.localSet(totalL)
		c.op(opEnd)
	}

	c.localGet(totalL)
	c.call(wc.rt.fnAlloc)
	c.localSet(bufL)
	c.i32Const(4)
	c.call(wc.rt.fnAlloc)
	c.localSet(curL)

	c.localGet(bufL)
	c.localGet(propCntL)
	c.memOp(opI32Store, 2, 0)
	c.localGet(bufL)
	c.localGet(groupCntL)
	c.memOp(opI32Store, 2, 4)
	c.localGet(curL)
	c.localGet(bufL)
	c.i32Const(8)
	c.op(opI32Add)
	c.memOp(opI32Store, 2, 0)

	c.localGet(propsL)
	c.localGet(curL)
	c.call(wc.rt.fnEmitGlbProps)
	c.localGet(groupsL)
	c.localGet(curL)
	c.call(wc.rt.fnEmitGlbGroups)

	c.localGet(bufL)
	c.localGet(totalL)
	c.localGet(pathL)
	c.call(wc.rt.impExportGlb)

	c.globalGet(wc.rt.frameMarkGlobal)
	c.globalSet(wc.rt.heapPtrGlobal)

	c.op(opF64ConvertI32S)
	return nil
}

func (wc *wasmCompiler) emitScreenExportPngCall(c *wasmCodeBuf, ex *CallExpr) error {
	if len(ex.Args) < 2 {
		c.f64Const(0)
		return nil
	}
	gridL := wc.allocLocal(wasmI32)
	pathL := wc.allocLocal(wasmI64)
	if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkGrid, elemKind: wkNum}); err != nil {
		return err
	}
	c.localSet(gridL)
	if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
		return err
	}
	c.localSet(pathL)

	c.localGet(gridL)
	c.ifOp(wasmI32)
	c.localGet(gridL)
	c.memOp(opI32Load, 2, 0) // dataPtr
	c.localGet(gridL)
	c.memOp(opI32Load, 2, 4) // width
	c.op(opI64ExtendI32U)
	c.i64Const(32)
	c.op(opI64Shl)
	c.localGet(gridL)
	c.memOp(opI32Load, 2, 8) // height
	c.op(opI64ExtendI32U)
	c.op(opI64Or)
	c.localGet(pathL)
	c.call(wc.rt.impExportPng)
	c.op(opElse)
	c.i32Const(0)
	c.op(opEnd)
	c.op(opF64ConvertI32S)
	return nil
}
