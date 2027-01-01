package ease

func (wc *wasmCompiler) emitScreenPrimitiveCall(c *wasmCodeBuf, ex *CallExpr) {
	meshLay := wc.records["screen.Mesh3D"]
	ptLay := wc.records["screen.Point3D"]
	if meshLay == nil || ptLay == nil {
		c.i32Const(0)
		return
	}
	sx := wc.allocLocal(wasmF64)
	sy := wc.allocLocal(wasmF64)
	sz := wc.allocLocal(wasmF64)
	radL := wc.allocLocal(wasmF64)
	segL := wc.allocLocal(wasmF64)
	profL := wc.allocLocal(wasmI32)
	holesL := wc.allocLocal(wasmI32)
	c.f64Const(24)
	c.localSet(segL)
	switch ex.Callee {
	case "box":
		if len(ex.Args) >= 3 {
			_ = wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum})
			c.localSet(sx)
			_ = wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum})
			c.localSet(sy)
			_ = wc.emitExpr(c, ex.Args[2], wasmTypeInfo{kind: wkNum})
			c.localSet(sz)
		}
	case "sphere":
		if len(ex.Args) >= 1 {
			_ = wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum})
			c.localTee(sx)
			c.localTee(sy)
			c.localSet(sz)
		}
	case "cylinder", "capsule":
		if len(ex.Args) >= 2 {
			_ = wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum})
			c.localTee(sx)
			c.localSet(sz)
			_ = wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum})
			c.localSet(sy)
		}
	case "torus":
		if len(ex.Args) >= 2 {
			_ = wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum})
			c.localTee(sx)
			c.localSet(sz)
			_ = wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum})
			c.localSet(sy)
		}
	case "bevel":
		if len(ex.Args) >= 4 {
			_ = wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum})
			c.localSet(sx)
			_ = wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum})
			c.localSet(sy)
			_ = wc.emitExpr(c, ex.Args[2], wasmTypeInfo{kind: wkNum})
			c.localSet(sz)
			_ = wc.emitExpr(c, ex.Args[3], wasmTypeInfo{kind: wkNum})
			c.localSet(radL)
		}
	case "lathe":
		if len(ex.Args) >= 2 {
			_ = wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, name: "screen.Point2D", elemKind: wkRec})
			c.localSet(profL)
			_ = wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum})
			c.localSet(segL)
		}
	case "extrude":
		if len(ex.Args) >= 3 {
			_ = wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, name: "screen.Point2D", elemKind: wkRec})
			c.localSet(profL)
			_ = wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkList, name: "screen.Ring2D", elemKind: wkRec})
			c.localSet(holesL)
			c.f64Const(1)
			c.localTee(sx)
			c.localSet(sy)
			_ = wc.emitExpr(c, ex.Args[2], wasmTypeInfo{kind: wkNum})
			c.localSet(sz)
		}
	}
	ptPtr := wc.allocLocal(wasmI32)
	c.i32Const(int32(ptLay.size))
	c.call(wc.rt.fnAlloc)
	c.localSet(ptPtr)
	c.localGet(ptPtr)
	c.localGet(sx)
	c.memOp(opF64Store, 3, ptLay.byName["x"].offset)
	c.localGet(ptPtr)
	c.localGet(sy)
	c.memOp(opF64Store, 3, ptLay.byName["y"].offset)
	c.localGet(ptPtr)
	c.localGet(sz)
	c.memOp(opF64Store, 3, ptLay.byName["z"].offset)

	meshPtr := wc.allocLocal(wasmI32)
	c.i32Const(int32(meshLay.size))
	c.call(wc.rt.fnAlloc)
	c.localSet(meshPtr)
	// kind (i64 packed text)
	kindStr := wc.mod.internString(ex.Callee)
	c.localGet(meshPtr)
	c.i64Const(int64(kindStr))
	c.memOp(opI64Store, 3, meshLay.byName["kind"].offset)
	// size (Point3D ptr)
	c.localGet(meshPtr)
	c.localGet(ptPtr)
	c.memOp(opI32Store, 2, meshLay.byName["size"].offset)
	if radF, ok := meshLay.byName["radius"]; ok {
		c.localGet(meshPtr)
		c.localGet(radL)
		c.memOp(opF64Store, 3, radF.offset)
	}
	if segF, ok := meshLay.byName["segments"]; ok {
		c.localGet(meshPtr)
		c.localGet(segL)
		c.memOp(opF64Store, 3, segF.offset)
	}
	if profF, ok := meshLay.byName["profile"]; ok {
		c.localGet(meshPtr)
		c.localGet(profL)
		c.memOp(opI32Store, 2, profF.offset)
	}
	if holesF, ok := meshLay.byName["holes"]; ok {
		c.localGet(meshPtr)
		c.localGet(holesL)
		c.memOp(opI32Store, 2, holesF.offset)
	}
	c.localGet(meshPtr)
}

func (wc *wasmCompiler) emitScreenTextureCall(c *wasmCodeBuf, ex *CallExpr) error {
	if len(ex.Args) >= 1 {
		if err := wc.emitEnsureScreenOpened(c, ex.Args[0]); err != nil {
			return err
		}
	}
	if len(ex.Args) < 2 {
		c.f64Const(0)
		return nil
	}
	gt := wc.inferExprTypeWithEnv(ex.Args[1], wc.curEnvTypes(), "")
	srcL := wc.allocLocal(wasmI32)
	if err := wc.emitExpr(c, ex.Args[1], gt); err != nil {
		return err
	}
	if gt.kind == wkList {
		c.localTee(srcL)
		c.memOp(opI32Load, 2, 0) // dataPtr (f64 bytes)
		c.localGet(srcL)
		c.memOp(opI32Load, 2, 4) // count
		c.call(wc.rt.impUploadImgBytes)
		c.op(opF64ConvertI32S)
		return nil
	}
	if gt.kind == wkGrid && gt.elemKind == wkRec {
		c.localSet(srcL)
		return wc.emitColorGridTextureUpload(c, srcL, gt.name)
	}
	c.localTee(srcL)
	c.memOp(opI32Load, 2, 0) // dataPtr
	c.localGet(srcL)
	c.memOp(opI32Load, 2, 4) // width
	c.localGet(srcL)
	c.memOp(opI32Load, 2, 8) // height
	c.call(wc.rt.impUploadTex)
	c.op(opF64ConvertI32S)
	return nil
}

func emitStoreClampedRGBA8Byte(c *wasmCodeBuf, recL, recOff, dstPtrL, byteOff uint32) {
	c.localGet(dstPtrL)
	c.localGet(recL)
	c.memOp(opF64Load, 3, recOff)
	c.op(opF64Nearest)
	c.f64Const(0)
	c.op(opF64Max)
	c.f64Const(255)
	c.op(opF64Min)
	c.op(opI32TruncF64S)
	c.memOp(opI32Store8, 0, byteOff)
}

func (wc *wasmCompiler) emitColorGridTextureUpload(c *wasmCodeBuf, srcL uint32, recName string) error {
	lay := wc.records[recName]
	if lay == nil {
		c.f64Const(0)
		return nil
	}
	rField, hasR := lay.byName["r"]
	gField, hasG := lay.byName["g"]
	bField, hasB := lay.byName["b"]
	aField, hasA := lay.byName["a"]
	if !hasR || !hasG || !hasB {
		c.f64Const(0)
		return nil
	}
	dataL := wc.allocLocal(wasmI32)
	wL := wc.allocLocal(wasmI32)
	hL := wc.allocLocal(wasmI32)
	totalL := wc.allocLocal(wasmI32)
	bufL := wc.allocLocal(wasmI32)
	iL := wc.allocLocal(wasmI32)
	dstL := wc.allocLocal(wasmI32)
	recL := wc.allocLocal(wasmI32)
	handleL := wc.allocLocal(wasmI32)

	c.localGet(srcL)
	c.memOp(opI32Load, 2, 0)
	c.localSet(dataL)
	c.localGet(srcL)
	c.memOp(opI32Load, 2, 4)
	c.localTee(wL)
	c.localGet(srcL)
	c.memOp(opI32Load, 2, 8)
	c.localTee(hL)
	c.op(opI32Mul)
	c.localTee(totalL)

	c.i32Const(0)
	c.op(opI32LeS)
	c.ifOp(wasmF64)
	c.f64Const(0)
	c.op(opElse)

	c.globalGet(wc.rt.heapPtrGlobal)
	c.globalSet(wc.rt.frameMarkGlobal)

	c.localGet(totalL)
	c.i32Const(4)
	c.op(opI32Mul)
	c.call(wc.rt.fnAlloc)
	c.localSet(bufL)

	c.i32Const(0)
	c.localSet(iL)
	c.block()
	c.loop()
	c.localGet(iL)
	c.localGet(totalL)
	c.op(opI32GeS)
	c.brIf()

	// dst = buf + i*4
	c.localGet(bufL)
	c.localGet(iL)
	c.i32Const(4)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.localSet(dstL)

	// rec = i32.load(data + i*8)
	c.localGet(dataL)
	c.localGet(iL)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI32Load, 2, 0)
	c.localTee(recL)
	c.ifOp(wasmBlockVoid)
	emitStoreClampedRGBA8Byte(c, recL, rField.offset, dstL, 0)
	emitStoreClampedRGBA8Byte(c, recL, gField.offset, dstL, 1)
	emitStoreClampedRGBA8Byte(c, recL, bField.offset, dstL, 2)
	if hasA {
		emitStoreClampedRGBA8Byte(c, recL, aField.offset, dstL, 3)
	} else {
		c.localGet(dstL)
		c.i32Const(255)
		c.memOp(opI32Store8, 0, 3)
	}
	c.op(opElse)
	c.localGet(dstL)
	c.i32Const(0)
	c.memOp(opI32Store8, 0, 0)
	c.localGet(dstL)
	c.i32Const(0)
	c.memOp(opI32Store8, 0, 1)
	c.localGet(dstL)
	c.i32Const(0)
	c.memOp(opI32Store8, 0, 2)
	c.localGet(dstL)
	c.i32Const(255)
	c.memOp(opI32Store8, 0, 3)
	c.op(opEnd)

	c.localGet(iL)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(iL)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)

	c.localGet(bufL)
	c.localGet(wL)
	c.localGet(hL)
	c.call(wc.rt.impUploadRGBA)
	c.localSet(handleL)

	c.globalGet(wc.rt.frameMarkGlobal)
	c.globalSet(wc.rt.heapPtrGlobal)

	c.localGet(handleL)
	c.op(opF64ConvertI32S)
	c.op(opEnd)
	return nil
}

func (wc *wasmCompiler) emitScreenRenderCall(c *wasmCodeBuf, ex *CallExpr) error {
	if len(ex.Args) >= 1 {
		if err := wc.emitEnsureScreenOpened(c, ex.Args[0]); err != nil {
			return err
		}
	}
	if len(ex.Args) < 2 {
		return nil
	}
	if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkRec, name: "screen.World3D"}); err != nil {
		return err
	}
	packedL := wc.allocLocal(wasmI64)
	c.globalGet(wc.rt.heapPtrGlobal)
	c.globalSet(wc.rt.frameMarkGlobal)
	c.call(wc.rt.fnPackWorld3D)
	c.localTee(packedL)
	emitUnpackPtr(c)
	c.localGet(packedL)
	emitUnpackLen(c)
	c.call(wc.rt.impRenderWorld)
	c.globalGet(wc.rt.frameMarkGlobal)
	c.globalSet(wc.rt.heapPtrGlobal)
	return nil
}

func (wc *wasmCompiler) emitStoreMeshKindU8(c *wasmCodeBuf, dstBuf, dstOff, meshPtr, kindOff uint32) {
	// 1=box, 2=sphere, 3=cylinder, 4=capsule, 5=torus, 0=custom
	cases := []struct {
		name string
		code int32
	}{
		{"box", 1}, {"sphere", 2}, {"cylinder", 3}, {"capsule", 4}, {"torus", 5}, {"bevel", 6}, {"lathe", 7}, {"extrude", 8}, {"sweep", 9}, {"sweep_profile", 10}, {"loft", 11}, {"patch", 12}, {"surface", 13},
	}
	c.localGet(dstBuf)
	for _, cs := range cases {
		lit := wc.mod.internString(cs.name)
		c.localGet(meshPtr)
		c.memOp(opI64Load, 3, kindOff)
		c.i64Const(int64(lit))
		c.call(wc.rt.fnStrEq)
		c.ifOp(wasmI32)
		c.i32Const(cs.code)
		c.op(opElse)
	}
	c.i32Const(0)
	for range cases {
		c.op(opEnd)
	}
	c.memOp(opI32Store8, 0, dstOff)
}

func (wc *wasmCompiler) emitStorePatternU8(c *wasmCodeBuf, dstBuf, dstOff, matPtr, patOff uint32) {
	// 0=solid, 1=grid, 2=checker, 3=noise, 4=edge
	cases := []struct {
		name string
		code int32
	}{
		{"grid", 1}, {"checker", 2}, {"noise", 3}, {"edge", 4},
	}
	c.localGet(dstBuf)
	for _, cs := range cases {
		lit := wc.mod.internString(cs.name)
		c.localGet(matPtr)
		c.memOp(opI64Load, 3, patOff)
		c.i64Const(int64(lit))
		c.call(wc.rt.fnStrEq)
		c.ifOp(wasmI32)
		c.i32Const(cs.code)
		c.op(opElse)
	}
	c.i32Const(0)
	for range cases {
		c.op(opEnd)
	}
	c.memOp(opI32Store8, 0, dstOff)
}

func (wc *wasmCompiler) emitStoreStrFlagU8(c *wasmCodeBuf, dstBuf, dstOff, recPtr, fieldOff uint32, trueLit string) {
	lit := wc.mod.internString(trueLit)
	c.localGet(dstBuf)
	c.localGet(recPtr)
	c.memOp(opI64Load, 3, fieldOff)
	c.i64Const(int64(lit))
	c.call(wc.rt.fnStrEq)
	c.memOp(opI32Store8, 0, dstOff)
}

func (wc *wasmCompiler) emitScreenNormalsCall(c *wasmCodeBuf, ex *CallExpr) error {
	lay := wc.records["screen.Color"]
	if lay == nil || len(ex.Args) < 2 {
		c.i32Const(0)
		return nil
	}
	rOff := lay.byName["r"].offset
	gOff := lay.byName["g"].offset
	bOff := lay.byName["b"].offset
	aOff := lay.byName["a"].offset

	srcL := wc.allocLocal(wasmI32)
	strL := wc.allocLocal(wasmF64)
	if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkGrid, elemKind: wkNum}); err != nil {
		return err
	}
	c.localSet(srcL)
	if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
		return err
	}
	c.localSet(strL)

	wL := wc.allocLocal(wasmI32)
	hL := wc.allocLocal(wasmI32)
	srcDataL := wc.allocLocal(wasmI32)
	outGridL := wc.allocLocal(wasmI32)
	outDataL := wc.allocLocal(wasmI32)
	xL := wc.allocLocal(wasmI32)
	yL := wc.allocLocal(wasmI32)
	xmL := wc.allocLocal(wasmI32)
	xpL := wc.allocLocal(wasmI32)
	ymL := wc.allocLocal(wasmI32)
	ypL := wc.allocLocal(wasmI32)
	recL := wc.allocLocal(wasmI32)
	nxL := wc.allocLocal(wasmF64)
	nyL := wc.allocLocal(wasmF64)
	invL := wc.allocLocal(wasmF64)

	c.localGet(srcL)
	c.memOp(opI32Load, 2, 0)
	c.localSet(srcDataL)
	c.localGet(srcL)
	c.memOp(opI32Load, 2, 4)
	c.localSet(wL)
	c.localGet(srcL)
	c.memOp(opI32Load, 2, 8)
	c.localSet(hL)

	c.localGet(wL)
	c.localGet(hL)
	c.call(wc.rt.fnGridAlloc)
	c.localTee(outGridL)
	c.memOp(opI32Load, 2, 0)
	c.localSet(outDataL)

	emitWrapIdx := func(idxL, delta int32, dimL, dstL uint32) {
		c.localGet(uint32(idxL))
		c.i32Const(delta)
		c.op(opI32Add)
		c.localGet(dimL)
		c.op(opI32Add)
		c.localGet(dimL)
		c.op(opI32RemU)
		c.localSet(dstL)
	}
	emitLoadHeight := func(rowL, colL uint32) {
		c.localGet(srcDataL)
		c.localGet(rowL)
		c.localGet(wL)
		c.op(opI32Mul)
		c.localGet(colL)
		c.op(opI32Add)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opF64Load, 3, 0)
	}
	emitStoreChannel := func(valCode func(), off uint32) {
		c.localGet(recL)
		valCode()
		c.f64Const(0.5)
		c.op(opF64Mul)
		c.f64Const(0.5)
		c.op(opF64Add)
		c.f64Const(255.0)
		c.op(opF64Mul)
		c.f64Const(0.5)
		c.op(opF64Add)
		c.op(opF64Floor)
		c.f64Const(0.0)
		c.op(opF64Max)
		c.f64Const(255.0)
		c.op(opF64Min)
		c.memOp(opF64Store, 3, off)
	}

	c.i32Const(0)
	c.localSet(yL)
	c.block()
	c.loop()
	c.localGet(yL)
	c.localGet(hL)
	c.op(opI32GeS)
	c.brIf()
	emitWrapIdx(int32(yL), -1, hL, ymL)
	emitWrapIdx(int32(yL), 1, hL, ypL)

	c.i32Const(0)
	c.localSet(xL)
	c.block()
	c.loop()
	c.localGet(xL)
	c.localGet(wL)
	c.op(opI32GeS)
	c.brIf()
	emitWrapIdx(int32(xL), -1, wL, xmL)
	emitWrapIdx(int32(xL), 1, wL, xpL)

	emitLoadHeight(yL, xmL)
	emitLoadHeight(yL, xpL)
	c.op(opF64Sub)
	c.f64Const(0.5)
	c.op(opF64Mul)
	c.localGet(strL)
	c.op(opF64Mul)
	c.localSet(nxL)

	// PNG row 0 is top (+Y down), so ym is above and yp is below in glTF/OpenGL tangent space.
	// Matches Go execScreenNormals: ny = (hD - hU) * 0.5 * strength = (heights[yp] - heights[ym]) * 0.5 * strength.
	emitLoadHeight(ypL, xL)
	emitLoadHeight(ymL, xL)
	c.op(opF64Sub)
	c.f64Const(0.5)
	c.op(opF64Mul)
	c.localGet(strL)
	c.op(opF64Mul)
	c.localSet(nyL)

	c.f64Const(1.0)
	c.localGet(nxL)
	c.localGet(nxL)
	c.op(opF64Mul)
	c.localGet(nyL)
	c.localGet(nyL)
	c.op(opF64Mul)
	c.op(opF64Add)
	c.f64Const(1.0)
	c.op(opF64Add)
	c.op(opF64Sqrt)
	c.op(opF64Div)
	c.localSet(invL)

	c.i32Const(int32(lay.size))
	c.call(wc.rt.fnAlloc)
	c.localSet(recL)
	emitStoreChannel(func() {
		c.localGet(nxL)
		c.localGet(invL)
		c.op(opF64Mul)
	}, rOff)
	emitStoreChannel(func() {
		c.localGet(nyL)
		c.localGet(invL)
		c.op(opF64Mul)
	}, gOff)
	emitStoreChannel(func() {
		c.localGet(invL)
	}, bOff)
	c.localGet(recL)
	c.f64Const(255.0)
	c.memOp(opF64Store, 3, aOff)

	c.localGet(outDataL)
	c.localGet(yL)
	c.localGet(wL)
	c.op(opI32Mul)
	c.localGet(xL)
	c.op(opI32Add)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.localGet(recL)
	c.op(opI64ExtendI32U)
	c.memOp(opI64Store, 3, 0)

	c.localGet(xL)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(xL)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)

	c.localGet(yL)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(yL)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)

	c.localGet(outGridL)
	return nil
}

// Packs `screen.World3D` (param 0: i32) into compact binary buffer for env.render_world:
