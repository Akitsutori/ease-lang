package ease

// Fixed part of a packed Prop3D; wasm_run_jit.go and ease_host.js read the same layout.
const glbPropRecordBytes = 196

func (wc *wasmCompiler) emitGlbExportHelpers() {
	grpLay := wc.records["screen.Group3D"]
	propLay := wc.records["screen.Prop3D"]
	meshLay := wc.records["screen.Mesh3D"]
	matLay := wc.records["screen.Material3D"]
	ptLay := wc.records["screen.Point3D"]
	pt2Lay := wc.records["screen.Point2D"]
	ringLay := wc.records["screen.Ring2D"]
	if grpLay == nil || propLay == nil || meshLay == nil || matLay == nil || ptLay == nil || pt2Lay == nil || ringLay == nil {
		wc.mod.setFuncBody(wc.rt.fnMeasureGlbProps, nil, []byte{opI32Const, 0})
		wc.mod.setFuncBody(wc.rt.fnMeasureGlbGroups, nil, []byte{opI32Const, 0})
		wc.mod.setFuncBody(wc.rt.fnEmitGlbProps, nil, nil)
		wc.mod.setFuncBody(wc.rt.fnEmitGlbGroups, nil, nil)
		return
	}
	wc.emitMeasureGlbPropsBody(propLay, meshLay, ringLay)
	wc.emitMeasureGlbGroupsBody(grpLay)
	wc.emitGlbPropsBody(propLay, meshLay, matLay, ptLay, pt2Lay, ringLay)
	wc.emitGlbGroupsBody(grpLay, ptLay)
}

func (wc *wasmCompiler) emitMeasureGlbPropsBody(propLay, meshLay, ringLay *wasmRecordLayout) {
	// params: 0=propsList(i32) -> i32 byte size
	// locals: 1=n, 2=i, 3=data, 4=item, 5=meshPtr, 6=profList, 7=total, 8=holesList, 9=hc, 10=hi, 11=hData, 12=ringPtr, 13=ptsList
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
	c.i32Const(glbPropRecordBytes)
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
	if holesField, ok := meshLay.byName["holes"]; ok {
		c.localGet(5)
		c.memOp(opI32Load, 2, holesField.offset)
		c.localTee(8)
		c.ifOp(wasmBlockVoid)
		c.localGet(8)
		c.memOp(opI32Load, 2, 0)
		c.localSet(11)
		c.localGet(8)
		c.memOp(opI32Load, 2, 4)
		c.localSet(9)
		c.i32Const(0)
		c.localSet(10)
		c.block()
		c.loop()
		c.localGet(10)
		c.localGet(9)
		c.op(opI32GeS)
		c.brIf()
		c.localGet(7)
		c.i32Const(4)
		c.op(opI32Add)
		c.localSet(7)
		c.localGet(11)
		c.localGet(10)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI32Load, 2, 0)
		c.localTee(12)
		c.ifOp(wasmBlockVoid)
		c.localGet(12)
		c.memOp(opI32Load, 2, ringLay.byName["points"].offset)
		c.localTee(13)
		c.ifOp(wasmBlockVoid)
		c.localGet(7)
		c.localGet(13)
		c.memOp(opI32Load, 2, 4)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.localSet(7)
		c.op(opEnd)
		c.op(opEnd)
		c.localGet(10)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(10)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)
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
	wc.mod.setFuncBody(wc.rt.fnMeasureGlbProps, []byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, c.b)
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
	propLay, matLay, meshLay, pt2Lay, ringLay, defLay                  *wasmRecordLayout
	wc                                                                 *wasmCompiler
}

func emitPackPoint2DList(c *wasmCodeBuf, posL, listL, lenL, jL, dataL, pt2PtrL uint32, pt2Lay *wasmRecordLayout) {
	c.localGet(lenL)
	c.i32Const(0)
	c.op(opI32GtS)
	c.ifOp(wasmBlockVoid)
	c.localGet(listL)
	c.memOp(opI32Load, 2, 0)
	c.localSet(dataL)
	c.i32Const(0)
	c.localSet(jL)
	c.block()
	c.loop()
	c.localGet(jL)
	c.localGet(lenL)
	c.op(opI32GeS)
	c.brIf()

	c.localGet(dataL)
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

	// holeCount (i32) @120 (use pt2PtrL temporarily)
	c.i32Const(0)
	c.localSet(pt2PtrL)
	if holesF, ok := meshLay.byName["holes"]; ok {
		c.localGet(meshPtrL)
		c.memOp(opI32Load, 2, holesF.offset)
		c.localTee(profDataL)
		c.ifOp(wasmBlockVoid)
		c.localGet(profDataL)
		c.memOp(opI32Load, 2, 4)
		c.localSet(pt2PtrL)
		c.op(opEnd)
	}
	c.localGet(posL)
	c.localGet(pt2PtrL)
	c.memOp(opI32Store, 2, 120)

	// roughness_map (@124), metalness_map (@128), normal_map (@132)
	for _, tf := range []struct {
		name string
		off  uint32
	}{
		{"roughness_map", 124},
		{"metalness_map", 128},
		{"normal_map", 132},
	} {
		c.localGet(posL)
		if f, ok := matLay.byName[tf.name]; ok {
			c.localGet(matPtrL)
			c.memOp(opF64Load, 3, f.offset)
			c.op(opI32TruncF64S)
		} else {
			c.i32Const(0)
		}
		c.memOp(opI32Store, 2, tf.off)
	}

	// uv_scale.x (@136), uv_scale.y (@140)
	if uvF, ok := matLay.byName["uv_scale"]; ok {
		c.localGet(matPtrL)
		c.memOp(opI32Load, 2, uvF.offset)
		c.localTee(profDataL)
		c.ifOp(wasmBlockVoid)
		emitStoreRecF64AsF32(c, posL, 136, profDataL, pt2Lay.byName["x"].offset)
		emitStoreRecF64AsF32(c, posL, 140, profDataL, pt2Lay.byName["y"].offset)
		c.op(opElse)
		c.localGet(posL)
		c.f64Const(1.0)
		c.op(opF32DemoteF64)
		c.memOp(opF32Store, 2, 136)
		c.localGet(posL)
		c.f64Const(1.0)
		c.op(opF32DemoteF64)
		c.memOp(opF32Store, 2, 140)
		c.op(opEnd)
	} else {
		c.localGet(posL)
		c.f64Const(1.0)
		c.op(opF32DemoteF64)
		c.memOp(opF32Store, 2, 136)
		c.localGet(posL)
		c.f64Const(1.0)
		c.op(opF32DemoteF64)
		c.memOp(opF32Store, 2, 140)
	}

	// emissive_map (@144)
	c.localGet(posL)
	if f, ok := matLay.byName["emissive_map"]; ok {
		c.localGet(matPtrL)
		c.memOp(opF64Load, 3, f.offset)
		c.op(opI32TruncF64S)
	} else {
		c.i32Const(0)
	}
	c.memOp(opI32Store, 2, 144)

	// deform.{arch,cup,twist,wave,noise} (@148..@164)
	if defF, ok := meshLay.byName["deform"]; ok && p.defLay != nil {
		for di, name := range []string{"arch", "cup", "twist", "wave", "noise"} {
			off := uint32(148 + di*4)
			c.localGet(posL)
			c.localGet(meshPtrL)
			c.memOp(opI32Load, 2, defF.offset)
			c.op(opI32Eqz)
			c.ifOp(wasmF32)
			c.f64Const(0)
			c.op(opF32DemoteF64)
			c.op(opElse)
			if f, ok := p.defLay.byName[name]; ok {
				c.localGet(meshPtrL)
				c.memOp(opI32Load, 2, defF.offset)
				c.memOp(opF64Load, 3, f.offset)
				c.op(opF32DemoteF64)
			} else {
				c.f64Const(0)
				c.op(opF32DemoteF64)
			}
			c.op(opEnd)
			c.memOp(opF32Store, 2, off)
		}
	} else {
		for di := range 5 {
			c.localGet(posL)
			c.f64Const(0)
			c.op(opF32DemoteF64)
			c.memOp(opF32Store, 2, uint32(148+di*4))
		}
	}

	// alpha_mode (u8) @3
	c.localGet(posL)
	if f, ok := matLay.byName["alpha_mode"]; ok {
		for i, name := range []string{"opaque", "mask", "blend"} {
			c.localGet(matPtrL)
			c.memOp(opI64Load, 3, f.offset)
			c.i64Const(int64(p.wc.mod.internString(name)))
			c.call(p.wc.rt.fnStrEq)
			c.ifOp(wasmI32)
			c.i32Const(int32(i + 1))
			c.op(opElse)
		}
		c.i32Const(0)
		for range 3 {
			c.op(opEnd)
		}
	} else {
		c.i32Const(0)
	}
	c.memOp(opI32Store8, 0, 3)

	// detail_normal_map @168, detail_roughness_map @172, height_map @180 (i32)
	for _, tf := range []struct {
		name string
		off  uint32
	}{{"detail_normal_map", 168}, {"detail_roughness_map", 172}, {"height_map", 180}} {
		c.localGet(posL)
		if f, ok := matLay.byName[tf.name]; ok {
			c.localGet(matPtrL)
			c.memOp(opF64Load, 3, f.offset)
			c.op(opI32TruncF64S)
		} else {
			c.i32Const(0)
		}
		c.memOp(opI32Store, 2, tf.off)
	}
	// detail_scale @176, parallax_depth @184 (f32)
	emitStoreRecF64AsF32(c, posL, 176, matPtrL, matLay.byName["detail_scale"].offset)
	emitStoreRecF64AsF32(c, posL, 184, matPtrL, matLay.byName["parallax_depth"].offset)

	// shader (i64) @188
	if shF, ok := matLay.byName["shader"]; ok {
		c.localGet(posL)
		c.localGet(matPtrL)
		c.memOp(opI64Load, 3, shF.offset)
		c.memOp(opI64Store, 3, 188)
	} else {
		c.localGet(posL)
		c.i64Const(0)
		c.memOp(opI64Store, 3, 188)
	}

	emitAdvancePos(c, posL, glbPropRecordBytes)

	emitPackPoint2DList(c, posL, profListL, profLenL, jL, profDataL, pt2PtrL, pt2Lay)

	if holesF, ok := meshLay.byName["holes"]; ok {
		c.localGet(meshPtrL)
		c.memOp(opI32Load, 2, holesF.offset)
		c.localTee(profListL)
		c.ifOp(wasmBlockVoid)
		c.localGet(profListL)
		c.memOp(opI32Load, 2, 4)
		c.localSet(profLenL) // holeCount
		c.localGet(profListL)
		c.memOp(opI32Load, 2, 0)
		c.localSet(profListL) // holes data ptr
		c.i32Const(0)
		c.localSet(jL) // hi
		c.block()
		c.loop()
		c.localGet(jL)
		c.localGet(profLenL)
		c.op(opI32GeS)
		c.brIf()

		// ringLen = 0
		c.i32Const(0)
		c.localSet(pt2PtrL)
		c.localGet(profListL)
		c.localGet(jL)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI32Load, 2, 0)
		c.localTee(profDataL) // ringPtr
		c.ifOp(wasmBlockVoid)
		c.localGet(profDataL)
		c.memOp(opI32Load, 2, p.ringLay.byName["points"].offset)
		c.localTee(profDataL) // ptsList
		c.ifOp(wasmBlockVoid)
		c.localGet(profDataL)
		c.memOp(opI32Load, 2, 4)
		c.localSet(pt2PtrL) // ptsLen
		c.op(opEnd)
		c.op(opEnd)

		c.localGet(posL)
		c.localGet(pt2PtrL)
		c.memOp(opI32Store, 2, 0)
		emitAdvancePos(c, posL, 4)

		c.localGet(pt2PtrL)
		c.i32Const(0)
		c.op(opI32GtS)
		c.ifOp(wasmBlockVoid)
		// Save outer loop vars in matPtrL / itemL? No, matPtrL is unused after this!
		// Use matPtrL as inner index k, itemL is unused after this? Wait: itemL is used next outer iteration, which overwrites itemL at top of loop!
		// And profDataL has ptsList, pt2PtrL has ptsLen. We need data ptr and pt2Ptr: use matPtrL as k, meshPtrL as ptsData!
		c.localGet(profDataL)
		c.memOp(opI32Load, 2, 0)
		c.localSet(meshPtrL) // ptsData
		c.i32Const(0)
		c.localSet(matPtrL) // k
		c.block()
		c.loop()
		c.localGet(matPtrL)
		c.localGet(pt2PtrL)
		c.op(opI32GeS)
		c.brIf()
		c.localGet(meshPtrL)
		c.localGet(matPtrL)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI32Load, 2, 0)
		c.localSet(profDataL) // pt2Ptr
		emitStoreRecF64AsF32(c, posL, 0, profDataL, pt2Lay.byName["x"].offset)
		emitStoreRecF64AsF32(c, posL, 4, profDataL, pt2Lay.byName["y"].offset)
		emitAdvancePos(c, posL, 8)
		c.localGet(matPtrL)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(matPtrL)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)
		c.op(opEnd)

		c.localGet(jL)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(jL)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)
		c.op(opEnd)
	}
}

func (wc *wasmCompiler) emitGlbPropsBody(propLay, meshLay, matLay, ptLay, pt2Lay, ringLay *wasmRecordLayout) {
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
	if uvF, ok := meshLay.byName["uv_mode"]; ok {
		wc.emitStoreStrFlagU8(&c, 6, 1, 7, uvF.offset, "normalized")
	}
	if sidedF, ok := matLay.byName["sided"]; ok {
		c.localGet(5)
		c.memOp(opI32Load, 2, propLay.byName["material"].offset)
		c.localSet(7)
		wc.emitStoreStrFlagU8(&c, 6, 2, 7, sidedF.offset, "double")
		c.localGet(5)
		c.memOp(opI32Load, 2, propLay.byName["mesh"].offset)
		c.localSet(7)
	}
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
		wc: wc, pos: 6, item: 5, matPtr: 7, meshPtr: 8, profList: 9, profLen: 10, j: 12, profData: 13, pt2Ptr: 14,
		propLay: propLay, matLay: matLay, meshLay: meshLay, pt2Lay: pt2Lay, ringLay: ringLay, defLay: wc.records["screen.Deform3D"],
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

func (wc *wasmCompiler) emitPackWorld3DHeader(c *wasmCodeBuf, worldLay, camLay, sunLay, envLay, ptLay *wasmRecordLayout) {
	// Writes 92-byte Camera+Sun+Env header into buf (local 5). Uses locals 10 (subPtr), 11 (ptPtr).
	c.localGet(0)
	c.memOp(opI32Load, 2, worldLay.byName["camera"].offset)
	c.localSet(10)
	c.localGet(10)
	c.memOp(opI32Load, 2, camLay.byName["position"].offset)
	c.localSet(11)
	emitStorePoint3DF32(c, 5, 0, ptLay)
	emitStoreRecF64AsF32(c, 5, 12, 10, camLay.byName["yaw"].offset)
	emitStoreRecF64AsF32(c, 5, 16, 10, camLay.byName["pitch"].offset)
	emitStoreRecF64AsF32(c, 5, 20, 10, camLay.byName["roll"].offset)
	emitStoreRecF64AsF32(c, 5, 24, 10, camLay.byName["fov"].offset)

	c.localGet(0)
	c.memOp(opI32Load, 2, worldLay.byName["sun"].offset)
	c.localSet(10)
	c.localGet(10)
	c.memOp(opI32Load, 2, sunLay.byName["direction"].offset)
	c.localSet(11)
	emitStorePoint3DF32(c, 5, 28, ptLay)
	emitStorePackedTextRef(c, 5, 40, 10, sunLay.byName["color"].offset)
	emitStoreRecF64AsF32(c, 5, 48, 10, sunLay.byName["intensity"].offset)
	wc.emitStoreStrFlagU8(c, 5, 52, 10, sunLay.byName["shadows"].offset, "soft")

	c.localGet(0)
	c.memOp(opI32Load, 2, worldLay.byName["environment"].offset)
	c.localSet(10)
	emitStorePackedTextRef(c, 5, 56, 10, envLay.byName["sky"].offset)
	emitStorePackedTextRef(c, 5, 64, 10, envLay.byName["horizon"].offset)
	emitStoreRecF64AsF32(c, 5, 72, 10, envLay.byName["ambient"].offset)
	emitStoreRecF64AsF32(c, 5, 76, 10, envLay.byName["fog"].offset)
	emitStoreRecF64AsF32(c, 5, 80, 10, envLay.byName["bloom"].offset)
	emitStoreRecF64AsF32(c, 5, 84, 10, envLay.byName["exposure"].offset)
	wc.emitStoreStrFlagU8(c, 5, 88, 10, envLay.byName["tonemap"].offset, "aces")
}

func emitPackWorld3DLights(c *wasmCodeBuf, lightLay, ptLay *wasmRecordLayout) {
	// Serializes lightsList (2) of length lightCount (4) at *curPtr (6). Uses locals 7=i, 8=data, 9=item, 11=ptPtr, 14=pos.
	c.localGet(4)
	c.i32Const(0)
	c.op(opI32GtS)
	c.ifOp(wasmBlockVoid)
	c.localGet(6)
	c.memOp(opI32Load, 2, 0)
	c.localSet(14)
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
	emitStorePoint3DF32(c, 14, 0, ptLay)
	emitStoreRecF64AsF32(c, 14, 12, 9, lightLay.byName["intensity"].offset)
	emitStorePackedTextRef(c, 14, 16, 9, lightLay.byName["color"].offset)
	emitAdvancePos(c, 14, 24)
	c.localGet(7)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(7)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)
	c.op(opEnd)
}

func (wc *wasmCompiler) emitPackWorld3DHelper() {
	// Packs screen.World3D (param 0) into unified wire buffer -> i64 ((bufPtr << 32) | totalLen).
	// locals: 1=propsL, 2=lightsL, 3=propCnt, 4=lightCnt, 5=buf, 6=curPtr, 7..11=scratch, 12=groupsL, 13=groupCnt, 14=total
	worldLay := wc.records["screen.World3D"]
	camLay := wc.records["screen.Camera3D"]
	sunLay := wc.records["screen.Sun3D"]
	envLay := wc.records["screen.Environment3D"]
	lightLay := wc.records["screen.Light3D"]
	ptLay := wc.records["screen.Point3D"]
	if worldLay == nil || camLay == nil || sunLay == nil || envLay == nil || lightLay == nil || ptLay == nil {
		wc.mod.setFuncBody(wc.rt.fnPackWorld3D, nil, []byte{opI64Const, 0})
		return
	}
	var c wasmCodeBuf
	c.i32Const(104)
	c.localSet(14)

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
	c.localGet(14)
	c.localGet(1)
	c.call(wc.rt.fnMeasureGlbProps)
	c.op(opI32Add)
	c.localSet(14)

	c.i32Const(0)
	c.localSet(13)
	c.i32Const(0)
	c.localSet(12)
	if grpField, ok := worldLay.byName["groups"]; ok {
		c.localGet(0)
		c.memOp(opI32Load, 2, grpField.offset)
		c.localTee(12)
		c.ifOp(wasmBlockVoid)
		c.localGet(12)
		c.memOp(opI32Load, 2, 4)
		c.localSet(13)
		c.localGet(14)
		c.localGet(12)
		c.call(wc.rt.fnMeasureGlbGroups)
		c.op(opI32Add)
		c.localSet(14)
		c.op(opEnd)
	}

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
	c.localGet(14)
	c.localGet(4)
	c.i32Const(24)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.localSet(14)

	c.localGet(14)
	c.call(wc.rt.fnAlloc)
	c.localSet(5)
	c.i32Const(4)
	c.call(wc.rt.fnAlloc)
	c.localSet(6)

	wc.emitPackWorld3DHeader(&c, worldLay, camLay, sunLay, envLay, ptLay)
	c.localGet(5)
	c.localGet(3)
	c.memOp(opI32Store, 2, 92)
	c.localGet(5)
	c.localGet(13)
	c.memOp(opI32Store, 2, 96)
	c.localGet(5)
	c.localGet(4)
	c.memOp(opI32Store, 2, 100)

	c.localGet(6)
	c.localGet(5)
	c.i32Const(104)
	c.op(opI32Add)
	c.memOp(opI32Store, 2, 0)

	c.localGet(1)
	c.localGet(6)
	c.call(wc.rt.fnEmitGlbProps)
	c.localGet(12)
	c.localGet(6)
	c.call(wc.rt.fnEmitGlbGroups)
	emitPackWorld3DLights(&c, lightLay, ptLay)

	c.localGet(5)
	c.op(opI64ExtendI32U)
	c.i64Const(32)
	c.op(opI64Shl)
	c.localGet(14)
	c.op(opI64ExtendI32U)
	c.op(opI64Or)
	locals := make([]byte, 14)
	for i := range locals {
		locals[i] = wasmI32
	}
	wc.mod.setFuncBody(wc.rt.fnPackWorld3D, locals, c.b)
}

func (wc *wasmCompiler) emitScreenExportGlbCall(c *wasmCodeBuf, ex *CallExpr) error {
	if len(ex.Args) < 2 {
		c.f64Const(0)
		return nil
	}
	worldL := wc.allocLocal(wasmI32)
	pathL := wc.allocLocal(wasmI64)
	packedL := wc.allocLocal(wasmI64)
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
	c.call(wc.rt.fnPackWorld3D)
	c.localTee(packedL)
	emitUnpackPtr(c)
	c.localGet(packedL)
	emitUnpackLen(c)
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
