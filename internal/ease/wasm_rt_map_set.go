package ease

func (rt *wasmRuntime) emitMapOps() {
	// 1. fnMapNew() -> i32 ([keysListPtr: i32 @0, valsListPtr: i32 @4])
	{
		var c wasmCodeBuf
		c.i32Const(8)
		c.call(rt.fnAlloc)
		c.localTee(0)
		c.i32Const(4)
		c.call(rt.fnListNew)
		c.memOp(opI32Store, 2, 0)
		c.localGet(0)
		c.i32Const(4)
		c.call(rt.fnListNew)
		c.memOp(opI32Store, 2, 4)
		c.localGet(0)
		rt.mod.setFuncBody(rt.fnMapNew, []byte{wasmI32}, c.b)
	}

	// 2. fnMapFindIdx(mapPtr: i32, key: i64, isTextKey: i32) -> i32 (-1 if not found)
	// locals: 3=keysList, 4=len, 5=dataPtr, 6=i, 7=curKey(i64)
	{
		var c wasmCodeBuf
		c.localGet(0)
		c.memOp(opI32Load, 2, 0)
		c.localTee(3)
		c.memOp(opI32Load, 2, 4)
		c.localSet(4)
		c.localGet(3)
		c.memOp(opI32Load, 2, 0)
		c.localSet(5)

		c.i32Const(0)
		c.localSet(6)
		c.block()
		c.loop()
		c.localGet(6)
		c.localGet(4)
		c.op(opI32GeS)
		c.brIf()

		c.localGet(5)
		c.localGet(6)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.localSet(7)

		c.localGet(2)
		c.ifOp(wasmI32)
		c.localGet(7)
		c.localGet(1)
		c.call(rt.fnStrEq)
		c.op(opElse)
		c.localGet(7)
		c.op(opF64ReinterpretI64)
		c.localGet(1)
		c.op(opF64ReinterpretI64)
		c.op(opF64Eq)
		c.op(opEnd)

		c.ifOp(wasmBlockVoid)
		c.localGet(6)
		c.op(opReturn)
		c.op(opEnd)

		c.localGet(6)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(6)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)

		c.i32Const(-1)
		rt.mod.setFuncBody(rt.fnMapFindIdx, []byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI64}, c.b)
	}

	// 3. fnMapInsert(mapPtr: i32, key: i64, val: i64, isTextKey: i32) -> i32
	// locals: 4=outMap
	{
		var c wasmCodeBuf
		c.localGet(0)
		c.localGet(1)
		c.localGet(3)
		c.call(rt.fnMapFindIdx)
		c.i32Const(0)
		c.op(opI32GeS)
		c.ifOp(wasmBlockVoid)
		rt.emitPanicConst(&c, "Map already contains key")
		c.op(opEnd)

		c.i32Const(8)
		c.call(rt.fnAlloc)
		c.localTee(4)
		c.localGet(0)
		c.memOp(opI32Load, 2, 0)
		c.localGet(1)
		c.call(rt.fnListPush)
		c.memOp(opI32Store, 2, 0)

		c.localGet(4)
		c.localGet(0)
		c.memOp(opI32Load, 2, 4)
		c.localGet(2)
		c.call(rt.fnListPush)
		c.memOp(opI32Store, 2, 4)

		c.localGet(4)
		rt.mod.setFuncBody(rt.fnMapInsert, []byte{wasmI32}, c.b)
	}

	// 4. fnMapUpdate(mapPtr: i32, key: i64, val: i64, isTextKey: i32) -> i32
	// locals: 4=idx, 5=outMap
	{
		var c wasmCodeBuf
		c.localGet(0)
		c.localGet(1)
		c.localGet(3)
		c.call(rt.fnMapFindIdx)
		c.localTee(4)
		c.i32Const(0)
		c.op(opI32LtS)
		c.ifOp(wasmBlockVoid)
		rt.emitPanicConst(&c, "Map key not found")
		c.op(opEnd)

		c.i32Const(8)
		c.call(rt.fnAlloc)
		c.localTee(5)
		c.localGet(0)
		c.memOp(opI32Load, 2, 0)
		c.memOp(opI32Store, 2, 0)

		c.localGet(5)
		c.localGet(0)
		c.memOp(opI32Load, 2, 4)
		c.localGet(4)
		c.i32Const(1)
		c.op(opI32Add)
		c.op(opF64ConvertI32S)
		c.localGet(2)
		c.call(rt.fnListSet)
		c.memOp(opI32Store, 2, 4)

		c.localGet(5)
		rt.mod.setFuncBody(rt.fnMapUpdate, []byte{wasmI32, wasmI32}, c.b)
	}

	// 5. fnMapExclude(mapPtr: i32, key: i64, isTextKey: i32) -> i32
	// locals: 3=idx, 4=keysList, 5=valsList, 6=len, 7=newKeys, 8=newVals, 9=i
	{
		var c wasmCodeBuf
		c.localGet(0)
		c.localGet(1)
		c.localGet(2)
		c.call(rt.fnMapFindIdx)
		c.localTee(3)
		c.i32Const(0)
		c.op(opI32LtS)
		c.ifOp(wasmBlockVoid)
		rt.emitPanicConst(&c, "Map key not found")
		c.op(opEnd)

		c.localGet(0)
		c.memOp(opI32Load, 2, 0)
		c.localTee(4)
		c.memOp(opI32Load, 2, 4)
		c.localSet(6)
		c.localGet(0)
		c.memOp(opI32Load, 2, 4)
		c.localSet(5)

		c.localGet(6)
		c.call(rt.fnListNew)
		c.localSet(7)
		c.localGet(6)
		c.call(rt.fnListNew)
		c.localSet(8)

		rt.emitListCopyExceptIdx(&c, 6, 3, 9, []listCopyPair{
			{srcListLocal: 4, dstListLocal: 7},
			{srcListLocal: 5, dstListLocal: 8},
		})

		c.i32Const(8)
		c.call(rt.fnAlloc)
		c.localTee(9)
		c.localGet(7)
		c.memOp(opI32Store, 2, 0)
		c.localGet(9)
		c.localGet(8)
		c.memOp(opI32Store, 2, 4)
		c.localGet(9)
		rt.mod.setFuncBody(rt.fnMapExclude, []byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, c.b)
	}

	// 6. fnMapMerge(m1: i32, m2: i32, isTextKey: i32) -> i32
	// locals: 3=out, 4=k2, 5=v2, 6=len2, 7=i
	{
		var c wasmCodeBuf
		c.localGet(0)
		c.localSet(3)
		c.localGet(1)
		c.memOp(opI32Load, 2, 0)
		c.localTee(4)
		c.memOp(opI32Load, 2, 4)
		c.localSet(6)
		c.localGet(1)
		c.memOp(opI32Load, 2, 4)
		c.localSet(5)

		c.i32Const(0)
		c.localSet(7)
		c.block()
		c.loop()
		c.localGet(7)
		c.localGet(6)
		c.op(opI32GeS)
		c.brIf()

		c.localGet(3)
		c.localGet(4)
		c.memOp(opI32Load, 2, 0)
		c.localGet(7)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.localGet(5)
		c.memOp(opI32Load, 2, 0)
		c.localGet(7)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.localGet(2)
		c.call(rt.fnMapInsert)
		c.localSet(3)

		c.localGet(7)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(7)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)

		c.localGet(3)
		rt.mod.setFuncBody(rt.fnMapMerge, []byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, c.b)
	}
}

type listCopyPair struct {
	srcListLocal uint32
	srcDataLocal uint32 // if != 0, use directly; otherwise load from srcListLocal@0
	dstListLocal uint32
}

func (rt *wasmRuntime) emitListCopyExceptIdx(c *wasmCodeBuf, lenLocal, skipIdxLocal, loopLocal uint32, pairs []listCopyPair) {
	c.i32Const(0)
	c.localSet(loopLocal)
	c.block()
	c.loop()
	c.localGet(loopLocal)
	c.localGet(lenLocal)
	c.op(opI32GeS)
	c.brIf()

	c.localGet(loopLocal)
	c.localGet(skipIdxLocal)
	c.op(opI32Ne)
	c.ifOp(wasmBlockVoid)
	for _, p := range pairs {
		c.localGet(p.dstListLocal)
		if p.srcDataLocal != 0 {
			c.localGet(p.srcDataLocal)
		} else {
			c.localGet(p.srcListLocal)
			c.memOp(opI32Load, 2, 0)
		}
		c.localGet(loopLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.call(rt.fnListPush)
		c.localSet(p.dstListLocal)
	}
	c.op(opEnd)

	c.localGet(loopLocal)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(loopLocal)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)
}

func emitPtrEqNullGuard(c *wasmCodeBuf, aLocal, bLocal uint32) {
	c.localGet(aLocal)
	c.localGet(bLocal)
	c.op(opI32Eq)
	c.ifOp(wasmBlockVoid)
	c.i32Const(1)
	c.op(opReturn)
	c.op(opEnd)
	c.localGet(aLocal)
	c.op(opI32Eqz)
	c.localGet(bLocal)
	c.op(opI32Eqz)
	c.op(opI32Or)
	c.ifOp(wasmBlockVoid)
	c.i32Const(0)
	c.op(opReturn)
	c.op(opEnd)
}

func (rt *wasmRuntime) emitSetOps() {
	// 0. fnRecEq(aI64: i64, bI64: i64, descPtr: i32) -> i32
	// desc: [numFields: i32 @0, kind0: i32 @4, ...] where kind: 0=f64, 1=text, 2=i32
	// locals: 3=aPtr, 4=bPtr, 5=nFields, 6=i, 7=fKind, 8=off
	{
		var c wasmCodeBuf
		c.localGet(0)
		c.op(opI32WrapI64)
		c.localSet(3)
		c.localGet(1)
		c.op(opI32WrapI64)
		c.localSet(4)
		emitPtrEqNullGuard(&c, 3, 4)

		c.localGet(2)
		c.memOp(opI32Load, 2, 0)
		c.localSet(5)
		c.i32Const(0)
		c.localSet(6)
		c.block()
		c.loop()
		c.localGet(6)
		c.localGet(5)
		c.op(opI32GeS)
		c.brIf()

		c.localGet(2)
		c.i32Const(4)
		c.op(opI32Add)
		c.localGet(6)
		c.i32Const(4)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI32Load, 2, 0)
		c.localSet(7)
		c.localGet(6)
		c.i32Const(8)
		c.op(opI32Mul)
		c.localSet(8)

		c.localGet(7)
		c.op(opI32Eqz)
		c.ifOp(wasmBlockVoid)
		c.localGet(3)
		c.localGet(8)
		c.op(opI32Add)
		c.memOp(opF64Load, 3, 0)
		c.localGet(4)
		c.localGet(8)
		c.op(opI32Add)
		c.memOp(opF64Load, 3, 0)
		c.op(opF64Ne)
		c.ifOp(wasmBlockVoid)
		c.i32Const(0)
		c.op(opReturn)
		c.op(opEnd)
		c.op(opElse)
		c.localGet(7)
		c.i32Const(1)
		c.op(opI32Eq)
		c.ifOp(wasmBlockVoid)
		c.localGet(3)
		c.localGet(8)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.localGet(4)
		c.localGet(8)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.call(rt.fnStrEq)
		c.op(opI32Eqz)
		c.ifOp(wasmBlockVoid)
		c.i32Const(0)
		c.op(opReturn)
		c.op(opEnd)
		c.op(opElse)
		c.localGet(3)
		c.localGet(8)
		c.op(opI32Add)
		c.memOp(opI32Load, 2, 0)
		c.localGet(4)
		c.localGet(8)
		c.op(opI32Add)
		c.memOp(opI32Load, 2, 0)
		c.op(opI32Ne)
		c.ifOp(wasmBlockVoid)
		c.i32Const(0)
		c.op(opReturn)
		c.op(opEnd)
		c.op(opEnd)
		c.op(opEnd)

		c.localGet(6)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(6)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)
		c.i32Const(1)
		rt.mod.setFuncBody(rt.fnRecEq, []byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, c.b)
	}

	// 1. fnSetFindIdx(setPtr: i32, val: i64, elemMode: i32, recDescPtr: i32) -> i32
	// elemMode: 0=f64, 1=text, 2=i64/rec
	// locals: 4=len, 5=dataPtr, 6=i, 7=cur(i64)
	{
		var c wasmCodeBuf
		c.localGet(0)
		c.memOp(opI32Load, 2, 4)
		c.localSet(4)
		c.localGet(0)
		c.memOp(opI32Load, 2, 0)
		c.localSet(5)

		c.i32Const(0)
		c.localSet(6)
		c.block()
		c.loop()
		c.localGet(6)
		c.localGet(4)
		c.op(opI32GeS)
		c.brIf()

		c.localGet(5)
		c.localGet(6)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.localSet(7)

		c.localGet(2)
		c.i32Const(1)
		c.op(opI32Eq)
		c.ifOp(wasmI32)
		c.localGet(7)
		c.localGet(1)
		c.call(rt.fnStrEq)
		c.op(opElse)
		c.localGet(2)
		c.op(opI32Eqz)
		c.ifOp(wasmI32)
		c.localGet(7)
		c.op(opF64ReinterpretI64)
		c.localGet(1)
		c.op(opF64ReinterpretI64)
		c.op(opF64Eq)
		c.op(opElse)
		c.localGet(3)
		c.i32Const(0)
		c.op(opI32Ne)
		c.ifOp(wasmI32)
		c.localGet(7)
		c.localGet(1)
		c.localGet(3)
		c.call(rt.fnRecEq)
		c.op(opElse)
		c.localGet(7)
		c.localGet(1)
		c.op(opI64Eq)
		c.op(opEnd)
		c.op(opEnd)
		c.op(opEnd)

		c.ifOp(wasmBlockVoid)
		c.localGet(6)
		c.op(opReturn)
		c.op(opEnd)

		c.localGet(6)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(6)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)

		c.i32Const(-1)
		rt.mod.setFuncBody(rt.fnSetFindIdx, []byte{wasmI32, wasmI32, wasmI32, wasmI64}, c.b)
	}

	// 2. fnSetInclude(setPtr: i32, val: i64, elemMode: i32, recDescPtr: i32) -> i32
	{
		var c wasmCodeBuf
		c.localGet(0)
		c.localGet(1)
		c.localGet(2)
		c.localGet(3)
		c.call(rt.fnSetFindIdx)
		c.i32Const(0)
		c.op(opI32GeS)
		c.ifOp(wasmBlockVoid)
		c.localGet(0)
		c.op(opReturn)
		c.op(opEnd)
		c.localGet(0)
		c.localGet(1)
		c.call(rt.fnListPush)
		rt.mod.setFuncBody(rt.fnSetInclude, nil, c.b)
	}

	// 3. fnSetExclude(setPtr: i32, val: i64, elemMode: i32, recDescPtr: i32) -> i32
	// locals: 4=idx, 5=len, 6=dataPtr, 7=out, 8=i
	{
		var c wasmCodeBuf
		c.localGet(0)
		c.localGet(1)
		c.localGet(2)
		c.localGet(3)
		c.call(rt.fnSetFindIdx)
		c.localTee(4)
		c.i32Const(0)
		c.op(opI32LtS)
		c.ifOp(wasmBlockVoid)
		rt.emitPanicConst(&c, "Cannot 'exclude' from set: element is not present")
		c.op(opEnd)

		c.localGet(0)
		c.memOp(opI32Load, 2, 4)
		c.localSet(5)
		c.localGet(0)
		c.memOp(opI32Load, 2, 0)
		c.localSet(6)
		c.localGet(5)
		c.call(rt.fnListNew)
		c.localSet(7)

		rt.emitListCopyExceptIdx(&c, 5, 4, 8, []listCopyPair{
			{srcDataLocal: 6, dstListLocal: 7},
		})

		c.localGet(7)
		rt.mod.setFuncBody(rt.fnSetExclude, []byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, c.b)
	}

	// 4. fnSetMerge(s1: i32, s2: i32, elemMode: i32, recDescPtr: i32) -> i32
	// locals: 4=out, 5=len2, 6=data2, 7=i
	{
		var c wasmCodeBuf
		c.localGet(0)
		c.localSet(4)
		c.localGet(1)
		c.memOp(opI32Load, 2, 4)
		c.localSet(5)
		c.localGet(1)
		c.memOp(opI32Load, 2, 0)
		c.localSet(6)

		c.i32Const(0)
		c.localSet(7)
		c.block()
		c.loop()
		c.localGet(7)
		c.localGet(5)
		c.op(opI32GeS)
		c.brIf()

		c.localGet(4)
		c.localGet(6)
		c.localGet(7)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.localGet(2)
		c.localGet(3)
		c.call(rt.fnSetInclude)
		c.localSet(4)

		c.localGet(7)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(7)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)

		c.localGet(4)
		rt.mod.setFuncBody(rt.fnSetMerge, []byte{wasmI32, wasmI32, wasmI32, wasmI32}, c.b)
	}

	// 5. fnSetEq(s1: i32, s2: i32, elemMode: i32, recDescPtr: i32) -> i32
	// locals: 4=len1, 5=data1, 6=i
	{
		var c wasmCodeBuf
		c.localGet(0)
		c.memOp(opI32Load, 2, 4)
		c.localTee(4)
		c.localGet(1)
		c.memOp(opI32Load, 2, 4)
		c.op(opI32Ne)
		c.ifOp(wasmBlockVoid)
		c.i32Const(0)
		c.op(opReturn)
		c.op(opEnd)

		c.localGet(0)
		c.memOp(opI32Load, 2, 0)
		c.localSet(5)
		c.i32Const(0)
		c.localSet(6)
		c.block()
		c.loop()
		c.localGet(6)
		c.localGet(4)
		c.op(opI32GeS)
		c.brIf()

		c.localGet(1)
		c.localGet(5)
		c.localGet(6)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.localGet(2)
		c.localGet(3)
		c.call(rt.fnSetFindIdx)
		c.i32Const(0)
		c.op(opI32LtS)
		c.ifOp(wasmBlockVoid)
		c.i32Const(0)
		c.op(opReturn)
		c.op(opEnd)

		c.localGet(6)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(6)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)

		c.i32Const(1)
		rt.mod.setFuncBody(rt.fnSetEq, []byte{wasmI32, wasmI32, wasmI32}, c.b)
	}
}
