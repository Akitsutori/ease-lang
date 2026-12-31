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
	c.call(wc.rt.fnRenderWorld)
	return nil
}

func (wc *wasmCompiler) emitStoreMeshKindU8(c *wasmCodeBuf, dstBuf, dstOff, meshPtr, kindOff uint32) {
	// 1=box, 2=sphere, 3=cylinder, 4=capsule, 5=torus, 0=custom
	cases := []struct {
		name string
		code int32
	}{
		{"box", 1}, {"sphere", 2}, {"cylinder", 3}, {"capsule", 4}, {"torus", 5}, {"bevel", 6}, {"lathe", 7},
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

func (wc *wasmCompiler) emitRenderWorldHelper() {
	// Packs `screen.World3D` (param 0: i32) into compact binary buffer for env.render_world:
	//   Header (100 B): camPos(3xf32), yaw/pitch/roll/fov(4xf32), sunDir(3xf32),
	//     sunColPtr/Len(2xu32), sunIntensity(f32), sunShadows(u8+3pad),
	//     skyPtr/Len(2xu32), horizonPtr/Len(2xu32), ambient/fog/bloom/exposure(4xf32),
	//     tonemap(u8+3pad), propCount(u32), lightCount(u32)
	//   Props (propCount x 92 B):
	//     meshKind(u8+3pad), meshSize(3xf32), pos(3xf32), rot(3xf32), scale(3xf32),
	//     colorPtr/Len(2xu32), emissivePtr/Len(2xu32), roughness/metalness/glow/opacity(4xf32),
	//     pattern(u8+3pad), texture(u32)
	//   Lights (lightCount x 24 B): pos(3xf32), intensity(f32), colorPtr/Len(2xu32)
	worldLay := wc.records["screen.World3D"]
	camLay := wc.records["screen.Camera3D"]
	sunLay := wc.records["screen.Sun3D"]
	envLay := wc.records["screen.Environment3D"]
	propLay := wc.records["screen.Prop3D"]
	meshLay := wc.records["screen.Mesh3D"]
	matLay := wc.records["screen.Material3D"]
	lightLay := wc.records["screen.Light3D"]
	ptLay := wc.records["screen.Point3D"]
	if worldLay == nil || camLay == nil || sunLay == nil || envLay == nil ||
		propLay == nil || meshLay == nil || matLay == nil || lightLay == nil || ptLay == nil {
		wc.mod.setFuncBody(wc.rt.fnRenderWorld, nil, nil)
		return
	}

	var c wasmCodeBuf
	// locals:
	// 1=propsList, 2=lightsList, 3=propCount, 4=lightCount, 5=buf, 6=pos,
	// 7=i, 8=data, 9=item, 10=subPtr, 11=ptPtr, 12=groupsList, 13=grpPropCount
	locals := []byte{
		wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32,
		wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32,
	}

	c.globalGet(wc.rt.heapPtrGlobal)
	c.globalSet(wc.rt.frameMarkGlobal)

	// Load propsList (1) and direct propCount (3)
	c.localGet(0)
	c.memOp(opI32Load, 2, worldLay.byName["props"].offset)
	c.localTee(1)
	c.ifOp(wasmI32)
	c.localGet(1)
	c.memOp(opI32Load, 2, 4)
	c.op(opElse)
	c.i32Const(0)
	c.op(opEnd)
	c.localSet(3)

	// Load groupsList (12) and groupPropCount (13)
	c.i32Const(0)
	c.localSet(13)
	if grpField, hasGroups := worldLay.byName["groups"]; hasGroups {
		c.localGet(0)
		c.memOp(opI32Load, 2, grpField.offset)
		c.localTee(12)
		c.ifOp(wasmBlockVoid)
		c.localGet(12)
		c.call(wc.rt.fnCountGroupProps)
		c.localSet(13)
		c.op(opEnd)
	}

	// Load lightsList (2) and lightCount (4)
	c.localGet(0)
	c.memOp(opI32Load, 2, worldLay.byName["lights"].offset)
	c.localTee(2)
	c.ifOp(wasmI32)
	c.localGet(2)
	c.memOp(opI32Load, 2, 4)
	c.op(opElse)
	c.i32Const(0)
	c.op(opEnd)
	c.localSet(4)

	// buf = alloc(100 + (propCount+groupPropCount)*92 + lightCount*24)
	c.i32Const(100)
	c.localGet(3)
	c.localGet(13)
	c.op(opI32Add)
	c.i32Const(92)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.localGet(4)
	c.i32Const(24)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.call(wc.rt.fnAlloc)
	c.localSet(5)

	// Camera header @0..27
	c.localGet(0)
	c.memOp(opI32Load, 2, worldLay.byName["camera"].offset)
	c.localSet(10)
	c.localGet(10)
	c.memOp(opI32Load, 2, camLay.byName["position"].offset)
	c.localSet(11)
	emitStorePoint3DF32(&c, 5, 0, ptLay)
	emitStoreRecF64AsF32(&c, 5, 12, 10, camLay.byName["yaw"].offset)
	emitStoreRecF64AsF32(&c, 5, 16, 10, camLay.byName["pitch"].offset)
	emitStoreRecF64AsF32(&c, 5, 20, 10, camLay.byName["roll"].offset)
	emitStoreRecF64AsF32(&c, 5, 24, 10, camLay.byName["fov"].offset)

	// Sun header @28..55
	c.localGet(0)
	c.memOp(opI32Load, 2, worldLay.byName["sun"].offset)
	c.localSet(10)
	c.localGet(10)
	c.memOp(opI32Load, 2, sunLay.byName["direction"].offset)
	c.localSet(11)
	emitStorePoint3DF32(&c, 5, 28, ptLay)
	emitStorePackedTextRef(&c, 5, 40, 10, sunLay.byName["color"].offset)
	emitStoreRecF64AsF32(&c, 5, 48, 10, sunLay.byName["intensity"].offset)
	wc.emitStoreStrFlagU8(&c, 5, 52, 10, sunLay.byName["shadows"].offset, "soft")

	// Environment header @56..91
	c.localGet(0)
	c.memOp(opI32Load, 2, worldLay.byName["environment"].offset)
	c.localSet(10)
	emitStorePackedTextRef(&c, 5, 56, 10, envLay.byName["sky"].offset)
	emitStorePackedTextRef(&c, 5, 64, 10, envLay.byName["horizon"].offset)
	emitStoreRecF64AsF32(&c, 5, 72, 10, envLay.byName["ambient"].offset)
	emitStoreRecF64AsF32(&c, 5, 76, 10, envLay.byName["fog"].offset)
	emitStoreRecF64AsF32(&c, 5, 80, 10, envLay.byName["bloom"].offset)
	emitStoreRecF64AsF32(&c, 5, 84, 10, envLay.byName["exposure"].offset)
	wc.emitStoreStrFlagU8(&c, 5, 88, 10, envLay.byName["tonemap"].offset, "aces")

	// Counts @92, @96
	c.localGet(5)
	c.localGet(3)
	c.localGet(13)
	c.op(opI32Add)
	c.memOp(opI32Store, 2, 92)
	c.localGet(5)
	c.localGet(4)
	c.memOp(opI32Store, 2, 96)

	// pos = buf + 100
	c.localGet(5)
	c.i32Const(100)
	c.op(opI32Add)
	c.localSet(6)

	// Serialize props
	c.localGet(3)
	c.i32Const(0)
	c.op(opI32GtS)
	c.ifOp(wasmBlockVoid)
	c.localGet(1)
	c.memOp(opI32Load, 2, 0)
	c.localSet(8)
	c.i32Const(0)
	c.localSet(7)
	c.block()
	c.loop()
	c.localGet(7)
	c.localGet(3)
	c.op(opI32GeS)
	c.brIf()

	c.localGet(8)
	c.localGet(7)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI32Load, 2, 0)
	c.localSet(9)

	// mesh (subPtr = 10)
	c.localGet(9)
	c.memOp(opI32Load, 2, propLay.byName["mesh"].offset)
	c.localSet(10)
	wc.emitStoreMeshKindU8(&c, 6, 0, 10, meshLay.byName["kind"].offset)
	c.localGet(10)
	c.memOp(opI32Load, 2, meshLay.byName["size"].offset)
	c.localSet(11)
	emitStorePoint3DF32(&c, 6, 4, ptLay)

	// pos, rot, scale
	c.localGet(9)
	c.memOp(opI32Load, 2, propLay.byName["position"].offset)
	c.localSet(11)
	emitStorePoint3DF32(&c, 6, 16, ptLay)
	c.localGet(9)
	c.memOp(opI32Load, 2, propLay.byName["rotation"].offset)
	c.localSet(11)
	emitStorePoint3DF32(&c, 6, 28, ptLay)
	c.localGet(9)
	c.memOp(opI32Load, 2, propLay.byName["scale"].offset)
	c.localSet(11)
	emitStorePoint3DF32(&c, 6, 40, ptLay)

	// material (subPtr = 10)
	c.localGet(9)
	c.memOp(opI32Load, 2, propLay.byName["material"].offset)
	c.localSet(10)
	emitStorePackedTextRef(&c, 6, 52, 10, matLay.byName["color"].offset)
	emitStorePackedTextRef(&c, 6, 60, 10, matLay.byName["emissive"].offset)
	emitStoreRecF64AsF32(&c, 6, 68, 10, matLay.byName["roughness"].offset)
	emitStoreRecF64AsF32(&c, 6, 72, 10, matLay.byName["metalness"].offset)
	emitStoreRecF64AsF32(&c, 6, 76, 10, matLay.byName["glow"].offset)
	emitStoreRecF64AsF32(&c, 6, 80, 10, matLay.byName["opacity"].offset)
	wc.emitStorePatternU8(&c, 6, 84, 10, matLay.byName["pattern"].offset)
	wc.emitStoreStrFlagU8(&c, 6, 85, 10, matLay.byName["blend"].offset, "add")
	c.localGet(6)
	c.localGet(10)
	c.memOp(opF64Load, 3, matLay.byName["texture"].offset)
	c.op(opI32TruncF64S)
	c.memOp(opI32Store, 2, 88)

	emitAdvancePos(&c, 6, 92)
	c.localGet(7)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(7)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)
	c.op(opEnd)

	// Flatten hierarchical Group3Ds
	c.localGet(13)
	c.i32Const(0)
	c.op(opI32GtS)
	c.ifOp(wasmBlockVoid)
	// rootXform (10) = 72 bytes (pos=0, rot=0, scale=1,1,1)
	c.i32Const(72)
	c.call(wc.rt.fnAlloc)
	c.localTee(10)
	c.f64Const(1.0)
	c.memOp(opF64Store, 3, 48)
	c.localGet(10)
	c.f64Const(1.0)
	c.memOp(opF64Store, 3, 56)
	c.localGet(10)
	c.f64Const(1.0)
	c.memOp(opF64Store, 3, 64)
	// cursorPtr (11) = 4 bytes holding pos (6)
	c.i32Const(4)
	c.call(wc.rt.fnAlloc)
	c.localTee(11)
	c.localGet(6)
	c.memOp(opI32Store, 2, 0)
	c.localGet(12)
	c.localGet(10)
	c.localGet(11)
	c.call(wc.rt.fnEmitGroupProps)
	c.localGet(11)
	c.memOp(opI32Load, 2, 0)
	c.localSet(6)
	c.op(opEnd)

	// Serialize lights
	c.localGet(4)
	c.i32Const(0)
	c.op(opI32GtS)
	c.ifOp(wasmBlockVoid)
	c.localGet(2)
	c.memOp(opI32Load, 2, 0)
	c.localSet(8)
	c.i32Const(0)
	c.localSet(7)
	c.block()
	c.loop()
	c.localGet(7)
	c.localGet(4)
	c.op(opI32GeS)
	c.brIf()

	c.localGet(8)
	c.localGet(7)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI32Load, 2, 0)
	c.localSet(9)

	c.localGet(9)
	c.memOp(opI32Load, 2, lightLay.byName["position"].offset)
	c.localSet(11)
	emitStorePoint3DF32(&c, 6, 0, ptLay)
	emitStoreRecF64AsF32(&c, 6, 12, 9, lightLay.byName["intensity"].offset)
	emitStorePackedTextRef(&c, 6, 16, 9, lightLay.byName["color"].offset)
	emitAdvancePos(&c, 6, 24)

	c.localGet(7)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(7)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)
	c.op(opEnd)

	// Call env.render_world(buf, pos - buf)
	c.localGet(5)
	c.localGet(6)
	c.localGet(5)
	c.op(opI32Sub)
	c.call(wc.rt.impRenderWorld)

	// Reclaim temporary buffer immediately
	c.globalGet(wc.rt.frameMarkGlobal)
	c.globalSet(wc.rt.heapPtrGlobal)

	wc.mod.setFuncBody(wc.rt.fnRenderWorld, locals, c.b)
}
