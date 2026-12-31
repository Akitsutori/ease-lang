package ease

import "math"

func (wc *wasmCompiler) emitScreenCameraCall(c *wasmCodeBuf, ex *CallExpr) error {
	if ex.Callee == "aim" {
		return wc.emitScreenAim(c, ex)
	}
	return wc.emitScreenProject(c, ex)
}

func (wc *wasmCompiler) emitLoadTrigPair(c *wasmCodeBuf, angleLocal, sinLocal, cosLocal uint32) {
	c.localGet(angleLocal)
	c.i32Const(0)
	c.call(wc.rt.fnCamTrig)
	c.localSet(sinLocal)

	c.localGet(angleLocal)
	c.i32Const(1)
	c.call(wc.rt.fnCamTrig)
	c.localSet(cosLocal)
}

func (wc *wasmCompiler) emitScreenAim(c *wasmCodeBuf, ex *CallExpr) error {
	camLay := wc.records["screen.Camera3D"]
	ptLay := wc.records["screen.Point3D"]
	if camLay == nil || ptLay == nil || len(ex.Args) < 1 {
		c.i32Const(0)
		return nil
	}
	if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkRec, name: "screen.Camera3D"}); err != nil {
		return err
	}
	camPtr := wc.allocLocal(wasmI32)
	c.localSet(camPtr)

	yaw := wc.allocLocal(wasmF64)
	pitch := wc.allocLocal(wasmF64)
	c.localGet(camPtr)
	c.memOp(opF64Load, 3, camLay.byName["yaw"].offset)
	c.localSet(yaw)
	c.localGet(camPtr)
	c.memOp(opF64Load, 3, camLay.byName["pitch"].offset)
	c.localSet(pitch)

	sy := wc.allocLocal(wasmF64)
	cy := wc.allocLocal(wasmF64)
	sp := wc.allocLocal(wasmF64)
	cp := wc.allocLocal(wasmF64)
	wc.emitLoadTrigPair(c, yaw, sy, cy)
	wc.emitLoadTrigPair(c, pitch, sp, cp)

	outPtr := wc.allocLocal(wasmI32)
	c.i32Const(int32(ptLay.size))
	c.call(wc.rt.fnAlloc)
	c.localSet(outPtr)

	// x = -sy * cp
	c.localGet(outPtr)
	c.localGet(sy)
	c.op(opF64Neg)
	c.localGet(cp)
	c.op(opF64Mul)
	c.memOp(opF64Store, 3, ptLay.byName["x"].offset)

	// y = sp
	c.localGet(outPtr)
	c.localGet(sp)
	c.memOp(opF64Store, 3, ptLay.byName["y"].offset)

	// z = -cy * cp
	c.localGet(outPtr)
	c.localGet(cy)
	c.op(opF64Neg)
	c.localGet(cp)
	c.op(opF64Mul)
	c.memOp(opF64Store, 3, ptLay.byName["z"].offset)

	c.localGet(outPtr)
	return nil
}

func (wc *wasmCompiler) emitScreenProject(c *wasmCodeBuf, ex *CallExpr) error {
	camLay := wc.records["screen.Camera3D"]
	scrLay := wc.records["screen.Screen"]
	pt3Lay := wc.records["screen.Point3D"]
	pt2Lay := wc.records["screen.Point2D"]
	if camLay == nil || scrLay == nil || pt3Lay == nil || pt2Lay == nil || len(ex.Args) < 3 {
		c.i32Const(0)
		return nil
	}

	if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkRec, name: "screen.Camera3D"}); err != nil {
		return err
	}
	camPtr := wc.allocLocal(wasmI32)
	c.localSet(camPtr)

	if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkRec, name: "screen.Screen"}); err != nil {
		return err
	}
	scrPtr := wc.allocLocal(wasmI32)
	c.localSet(scrPtr)

	if err := wc.emitExpr(c, ex.Args[2], wasmTypeInfo{kind: wkRec, name: "screen.Point3D"}); err != nil {
		return err
	}
	ptPtr := wc.allocLocal(wasmI32)
	c.localSet(ptPtr)

	camPosPtr := wc.allocLocal(wasmI32)
	c.localGet(camPtr)
	c.memOp(opI32Load, 2, camLay.byName["position"].offset)
	c.localSet(camPosPtr)

	dx := wc.allocLocal(wasmF64)
	dy := wc.allocLocal(wasmF64)
	dz := wc.allocLocal(wasmF64)
	c.localGet(ptPtr)
	c.memOp(opF64Load, 3, pt3Lay.byName["x"].offset)
	c.localGet(camPosPtr)
	c.memOp(opF64Load, 3, pt3Lay.byName["x"].offset)
	c.op(opF64Sub)
	c.localSet(dx)

	c.localGet(ptPtr)
	c.memOp(opF64Load, 3, pt3Lay.byName["y"].offset)
	c.localGet(camPosPtr)
	c.memOp(opF64Load, 3, pt3Lay.byName["y"].offset)
	c.op(opF64Sub)
	c.localSet(dy)

	c.localGet(ptPtr)
	c.memOp(opF64Load, 3, pt3Lay.byName["z"].offset)
	c.localGet(camPosPtr)
	c.memOp(opF64Load, 3, pt3Lay.byName["z"].offset)
	c.op(opF64Sub)
	c.localSet(dz)

	yaw := wc.allocLocal(wasmF64)
	pitch := wc.allocLocal(wasmF64)
	roll := wc.allocLocal(wasmF64)
	fov := wc.allocLocal(wasmF64)
	c.localGet(camPtr)
	c.memOp(opF64Load, 3, camLay.byName["yaw"].offset)
	c.localSet(yaw)
	c.localGet(camPtr)
	c.memOp(opF64Load, 3, camLay.byName["pitch"].offset)
	c.localSet(pitch)
	c.localGet(camPtr)
	c.memOp(opF64Load, 3, camLay.byName["roll"].offset)
	c.localSet(roll)
	c.localGet(camPtr)
	c.memOp(opF64Load, 3, camLay.byName["fov"].offset)
	c.localTee(fov)
	c.f64Const(0)
	c.op(opF64Gt)
	c.op(opI32Eqz)
	c.ifOp(wasmBlockVoid)
	c.f64Const(70.0)
	c.localSet(fov)
	c.op(opEnd)

	w := wc.allocLocal(wasmF64)
	h := wc.allocLocal(wasmF64)
	c.localGet(scrPtr)
	c.memOp(opF64Load, 3, scrLay.byName["width"].offset)
	c.localTee(w)
	c.f64Const(0)
	c.op(opF64Gt)
	c.op(opI32Eqz)
	c.ifOp(wasmBlockVoid)
	c.f64Const(800.0)
	c.localSet(w)
	c.op(opEnd)

	c.localGet(scrPtr)
	c.memOp(opF64Load, 3, scrLay.byName["height"].offset)
	c.localTee(h)
	c.f64Const(0)
	c.op(opF64Gt)
	c.op(opI32Eqz)
	c.ifOp(wasmBlockVoid)
	c.f64Const(600.0)
	c.localSet(h)
	c.op(opEnd)

	sy := wc.allocLocal(wasmF64)
	cy := wc.allocLocal(wasmF64)
	sp := wc.allocLocal(wasmF64)
	cp := wc.allocLocal(wasmF64)
	sr := wc.allocLocal(wasmF64)
	cr := wc.allocLocal(wasmF64)
	wc.emitLoadTrigPair(c, yaw, sy, cy)
	wc.emitLoadTrigPair(c, pitch, sp, cp)
	wc.emitLoadTrigPair(c, roll, sr, cr)

	// x1 = dx*cy - dz*sy; z1 = dx*sy + dz*cy; y1 = dy
	x1 := wc.allocLocal(wasmF64)
	z1 := wc.allocLocal(wasmF64)
	c.localGet(dx)
	c.localGet(cy)
	c.op(opF64Mul)
	c.localGet(dz)
	c.localGet(sy)
	c.op(opF64Mul)
	c.op(opF64Sub)
	c.localSet(x1)

	c.localGet(dx)
	c.localGet(sy)
	c.op(opF64Mul)
	c.localGet(dz)
	c.localGet(cy)
	c.op(opF64Mul)
	c.op(opF64Add)
	c.localSet(z1)

	// y2 = dy*cp + z1*sp; z2 = -dy*sp + z1*cp
	y2 := wc.allocLocal(wasmF64)
	z2 := wc.allocLocal(wasmF64)
	c.localGet(dy)
	c.localGet(cp)
	c.op(opF64Mul)
	c.localGet(z1)
	c.localGet(sp)
	c.op(opF64Mul)
	c.op(opF64Add)
	c.localSet(y2)

	c.localGet(z1)
	c.localGet(cp)
	c.op(opF64Mul)
	c.localGet(dy)
	c.localGet(sp)
	c.op(opF64Mul)
	c.op(opF64Sub)
	c.localSet(z2)

	// x3 = x1*cr + y2*sr; y3 = -x1*sr + y2*cr
	x3 := wc.allocLocal(wasmF64)
	y3 := wc.allocLocal(wasmF64)
	c.localGet(x1)
	c.localGet(cr)
	c.op(opF64Mul)
	c.localGet(y2)
	c.localGet(sr)
	c.op(opF64Mul)
	c.op(opF64Add)
	c.localSet(x3)

	c.localGet(y2)
	c.localGet(cr)
	c.op(opF64Mul)
	c.localGet(x1)
	c.localGet(sr)
	c.op(opF64Mul)
	c.op(opF64Sub)
	c.localSet(y3)

	// depth = -z2
	depth := wc.allocLocal(wasmF64)
	c.localGet(z2)
	c.op(opF64Neg)
	c.localSet(depth)

	outPtr := wc.allocLocal(wasmI32)
	c.i32Const(int32(pt2Lay.size))
	c.call(wc.rt.fnAlloc)
	c.localSet(outPtr)

	half := wc.allocLocal(wasmF64)
	focal := wc.allocLocal(wasmF64)

	c.localGet(depth)
	c.f64Const(0.15)
	c.op(opF64Gt)
	c.ifOp(wasmBlockVoid)
	// half = ((fov * pi) / 180.0) * 0.5
	c.localGet(fov)
	c.f64Const(math.Pi)
	c.op(opF64Mul)
	c.f64Const(180.0)
	c.op(opF64Div)
	c.f64Const(0.5)
	c.op(opF64Mul)
	c.localTee(half)
	c.i32Const(0)
	c.call(wc.rt.fnCamTrig)
	c.localGet(half)
	c.i32Const(1)
	c.call(wc.rt.fnCamTrig)
	c.op(opF64Div)
	// stack: tan(half); compute (h * 0.5) / tan(half)
	c.localSet(focal)
	c.localGet(h)
	c.f64Const(0.5)
	c.op(opF64Mul)
	c.localGet(focal)
	c.op(opF64Div)
	c.localSet(focal)

	// out.x = w*0.5 + (x3/depth)*focal
	c.localGet(outPtr)
	c.localGet(w)
	c.f64Const(0.5)
	c.op(opF64Mul)
	c.localGet(x3)
	c.localGet(depth)
	c.op(opF64Div)
	c.localGet(focal)
	c.op(opF64Mul)
	c.op(opF64Add)
	c.memOp(opF64Store, 3, pt2Lay.byName["x"].offset)

	// out.y = h*0.5 - (y3/depth)*focal
	c.localGet(outPtr)
	c.localGet(h)
	c.f64Const(0.5)
	c.op(opF64Mul)
	c.localGet(y3)
	c.localGet(depth)
	c.op(opF64Div)
	c.localGet(focal)
	c.op(opF64Mul)
	c.op(opF64Sub)
	c.memOp(opF64Store, 3, pt2Lay.byName["y"].offset)

	c.op(opElse)
	c.localGet(outPtr)
	c.f64Const(-10000.0)
	c.memOp(opF64Store, 3, pt2Lay.byName["x"].offset)
	c.localGet(outPtr)
	c.f64Const(-10000.0)
	c.memOp(opF64Store, 3, pt2Lay.byName["y"].offset)
	c.op(opEnd)

	c.localGet(outPtr)
	return nil
}
