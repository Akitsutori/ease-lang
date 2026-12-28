package ease

import "math"

func (wc *wasmCompiler) isProvenIntExpr(e Expr) bool {
	if e == nil {
		return false
	}
	switch ex := e.(type) {
	case *NumberExpr:
		return ex.Value == float64(int64(ex.Value)) && ex.Value >= -1e15 && ex.Value <= 1e15
	case *IdentExpr:
		if wc.intLocals != nil && wc.intLocals[ex.Name] {
			return true
		}
		if wc.constParams != nil {
			if v, ok := wc.constParams[ex.Name]; ok {
				return v == float64(int64(v)) && v >= -1e15 && v <= 1e15
			}
		}
	}
	return false
}

func evalConstBinaryOp(op string, l, r float64) (float64, bool) {
	var res float64
	switch op {
	case "+":
		res = l + r
	case "-":
		res = l - r
	case "*":
		res = l * r
	case "/":
		if r == 0 {
			return 0, false
		}
		res = l / r
	case "%":
		if r == 0 {
			return 0, false
		}
		res = l - math.Trunc(l/r)*r
	default:
		return 0, false
	}
	if math.IsNaN(res) || math.IsInf(res, 0) {
		return 0, false
	}
	return res, true
}

func (wc *wasmCompiler) evalConstMathCall(ex *CallExpr) (float64, bool) {
	if ex.Module != "" {
		return 0, false
	}
	if len(ex.Args) == 1 {
		v, ok := wc.evalConstNumExpr(ex.Args[0])
		if !ok {
			return 0, false
		}
		switch ex.Callee {
		case "abs":
			return math.Abs(v), true
		case "floor":
			return math.Floor(v), true
		case "round":
			return math.RoundToEven(v), true
		}
		return 0, false
	}
	if len(ex.Args) == 2 && (ex.Callee == "min" || ex.Callee == "max") {
		a, ok1 := wc.evalConstNumExpr(ex.Args[0])
		b, ok2 := wc.evalConstNumExpr(ex.Args[1])
		if !ok1 || !ok2 {
			return 0, false
		}
		if ex.Callee == "min" {
			return math.Min(a, b), true
		}
		return math.Max(a, b), true
	}
	return 0, false
}

func (wc *wasmCompiler) evalConstNumExpr(e Expr) (float64, bool) {
	if e == nil {
		return 0, false
	}
	switch ex := e.(type) {
	case *NumberExpr:
		return ex.Value, true
	case *IdentExpr:
		if wc.constParams != nil {
			if v, ok := wc.constParams[ex.Name]; ok {
				return v, true
			}
		}
		if cs := wc.consts[ex.Name]; cs != nil {
			if _, isLocal := wc.locals[ex.Name]; !isLocal {
				return wc.evalConstNumExpr(cs.Value)
			}
		}
	case *UnaryExpr:
		if ex.Op == "-" {
			if v, ok := wc.evalConstNumExpr(ex.Right); ok {
				return -v, true
			}
		}
	case *BinaryExpr:
		l, lok := wc.evalConstNumExpr(ex.Left)
		r, rok := wc.evalConstNumExpr(ex.Right)
		if lok && rok {
			return evalConstBinaryOp(ex.Op, l, r)
		}
	case *CallExpr:
		return wc.evalConstMathCall(ex)
	}
	return 0, false
}

func (wc *wasmCompiler) evalConstCondExpr(e Expr) (bool, bool) {
	be, ok := e.(*BinaryExpr)
	if !ok {
		return false, false
	}
	l, lok := wc.evalConstNumExpr(be.Left)
	r, rok := wc.evalConstNumExpr(be.Right)
	if !lok || !rok {
		return false, false
	}
	switch be.Op {
	case "<":
		return l < r, true
	case "<=":
		return l <= r, true
	case ">":
		return l > r, true
	case ">=":
		return l >= r, true
	case "is", "==":
		return l == r, true
	case "is not", "is-not", "!=":
		return l != r, true
	}
	return false, false
}

func (wc *wasmCompiler) exprAsTypeName(e Expr) (string, bool) {
	switch ex := e.(type) {
	case *IdentExpr:
		if _, isVar := wc.resolveVar(ex.Name); isVar {
			return "", false
		}
		if wc.records[ex.Name] != nil || wc.unions[ex.Name] != nil {
			return ex.Name, true
		}
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok && wc.modules[id.Name] != nil {
			qual := id.Name + "." + ex.Field
			if wc.records[qual] != nil || wc.unions[qual] != nil {
				return qual, true
			}
		}
	}
	return "", false
}

func (wc *wasmCompiler) emitBinaryExpr(c *wasmCodeBuf, ex *BinaryExpr) error {
	switch ex.Op {
	case "and", "or":
		return wc.emitLogicalBinaryExpr(c, ex)
	case "is", "is not", "is-not", "==", "!=":
		return wc.emitEqualityBinaryExpr(c, ex)
	}

	lt := wc.inferExprTypeWithEnv(ex.Left, wc.curEnvTypes(), "")
	rt := wc.inferExprTypeWithEnv(ex.Right, wc.curEnvTypes(), "")
	isArithOp := ex.Op == "+" || ex.Op == "-" || ex.Op == "*" || ex.Op == "/" || ex.Op == "%"
	if isArithOp && (lt.kind == wkGrid || rt.kind == wkGrid) {
		return wc.emitGridBinaryExpr(c, ex, lt, rt)
	}
	if isArithOp && (lt.kind == wkList || rt.kind == wkList) {
		return wc.emitVectorBinaryExpr(c, ex, lt, rt)
	}
	if ex.Op == "+" && lt.kind == wkText {
		if err := wc.emitExpr(c, ex.Left, lt); err != nil {
			return err
		}
		if err := wc.emitExpr(c, ex.Right, lt); err != nil {
			return err
		}
		c.call(wc.rt.fnStrConcat)
		return nil
	}
	return wc.emitScalarBinaryOp(c, ex)
}

func (wc *wasmCompiler) emitLogicalBinaryExpr(c *wasmCodeBuf, ex *BinaryExpr) error {
	if err := wc.emitExpr(c, ex.Left, wasmTypeInfo{kind: wkCond}); err != nil {
		return err
	}
	c.ifOp(wasmI32)
	if ex.Op == "and" {
		if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkCond}); err != nil {
			return err
		}
		c.op(opElse)
		c.i32Const(0)
		c.op(opEnd)
		return nil
	}
	c.i32Const(1)
	c.op(opElse)
	if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkCond}); err != nil {
		return err
	}
	c.op(opEnd)
	return nil
}

func (wc *wasmCompiler) emitEqualityBinaryExpr(c *wasmCodeBuf, ex *BinaryExpr) error {
	if ex.Op == "is" || ex.Op == "is not" || ex.Op == "is-not" {
		if handled, err := wc.emitTypeEqualityCheck(c, ex); err != nil || handled {
			return err
		}
	}
	lt := wc.inferExprTypeWithEnv(ex.Left, wc.curEnvTypes(), "")
	if lt.kind == wkUnion {
		if handled, err := wc.emitUnionLiteralEqCheck(c, ex, lt); err != nil || handled {
			return err
		}
	}
	return wc.emitValueEqualityOp(c, ex, lt)
}

func (wc *wasmCompiler) emitTypeEqualityCheck(c *wasmCodeBuf, ex *BinaryExpr) (bool, error) {
	// In Ease, `x is MyRecord` / `x is not screen.FrameState` is parsed as BinaryExpr
	// where Right is a record/union type name rather than a runtime value.
	typeName, isType := wc.exprAsTypeName(ex.Right)
	if !isType {
		return false, nil
	}
	lt := wc.inferExprTypeWithEnv(ex.Left, wc.curEnvTypes(), "")
	if err := wc.emitExpr(c, ex.Left, lt); err != nil {
		return false, err
	}
	if ul := wc.unions[typeName]; ul != nil && (lt.kind == wkNum || lt.kind == wkText) {
		valL := wc.allocLocal(lt.wasmStorageType())
		c.localSet(valL)
		wc.emitCheckUnionValue(c, valL, lt, typeName)
		if ex.Op != "is" {
			c.op(opI32Eqz)
		}
		return true, nil
	}
	if lt.kind == wkUnion && typeName != lt.name {
		if wc.emitUnionSubTypeCheck(c, lt.name, typeName, ex.Op != "is") {
			return true, nil
		}
	}
	match := lt.name == typeName
	if lt.wasmStorageType() == wasmI32 && match {
		c.i32Const(0)
		c.op(opI32Ne)
	} else {
		c.op(opDrop)
		if match {
			c.i32Const(1)
		} else {
			c.i32Const(0)
		}
	}
	if ex.Op != "is" {
		c.op(opI32Eqz)
	}
	return true, nil
}

func (wc *wasmCompiler) emitUnionLiteralEqCheck(c *wasmCodeBuf, ex *BinaryExpr, lt wasmTypeInfo) (bool, error) {
	ul := wc.unions[lt.name]
	if ul == nil {
		return false, nil
	}
	var matchedTag int32
	var found bool
	switch r := ex.Right.(type) {
	case *StringExpr:
		for _, vr := range ul.variants {
			if vr.kind == wkText && !vr.isBase && !vr.isPattern && vr.lit == r.Value {
				matchedTag = vr.tag
				found = true
				break
			}
		}
	case *NumberExpr:
		for _, vr := range ul.variants {
			if vr.kind == wkNum && !vr.isBase && !vr.isRange && vr.num == r.Value {
				matchedTag = vr.tag
				found = true
				break
			}
		}
	}
	if !found {
		return false, nil
	}
	if err := wc.emitExpr(c, ex.Left, lt); err != nil {
		return false, err
	}
	c.memOp(opI32Load, 2, 0)
	c.i32Const(matchedTag)
	c.op(opI32Eq)
	if ex.Op != "is" && ex.Op != "==" {
		c.op(opI32Eqz)
	}
	return true, nil
}

func (wc *wasmCompiler) emitValueEqualityOp(c *wasmCodeBuf, ex *BinaryExpr, lt wasmTypeInfo) error {
	leftType, rightType := lt, lt
	if lt.kind != wkGrid && lt.kind != wkSet {
		if lt.kind == wkText || lt.wasmStorageType() == wasmI64 {
			leftType, rightType = wasmTypeInfo{kind: wkText}, wasmTypeInfo{kind: wkText}
		} else if lt.wasmStorageType() != wasmI32 {
			leftType, rightType = wasmTypeInfo{kind: wkNum}, wasmTypeInfo{kind: wkNum}
		}
	}
	if err := wc.emitExpr(c, ex.Left, leftType); err != nil {
		return err
	}
	if err := wc.emitExpr(c, ex.Right, rightType); err != nil {
		return err
	}
	switch {
	case lt.kind == wkGrid:
		switch lt.elemKind {
		case wkText:
			c.call(wc.rt.fnGridEqText)
		case wkNum:
			c.call(wc.rt.fnGridEqNum)
		case wkRec:
			c.i32Const(wc.encodeRecordEqDesc(wasmTypeInfo{kind: wkRec, name: lt.name}))
			c.call(wc.rt.fnGridEqRec)
		case wkUnion:
			c.i32Const(-wc.encodeUnionEqDesc(lt.name))
			c.call(wc.rt.fnGridEqRec)
		default:
			c.i32Const(0)
			c.call(wc.rt.fnGridEqRec)
		}
	case lt.kind == wkSet:
		c.i32Const(setElemMode(lt.elemKind))
		c.i32Const(wc.encodeRecordEqDesc(wasmTypeInfo{kind: lt.elemKind, name: lt.name}))
		c.call(wc.rt.fnSetEq)
	case lt.kind == wkText || lt.wasmStorageType() == wasmI64:
		c.call(wc.rt.fnStrEq)
	case lt.wasmStorageType() == wasmI32:
		c.op(opI32Eq)
	default:
		c.op(opF64Eq)
	}
	if ex.Op != "is" && ex.Op != "==" {
		c.op(opI32Eqz)
	}
	return nil
}

func (wc *wasmCompiler) emitScalarBinaryOp(c *wasmCodeBuf, ex *BinaryExpr) error {
	switch ex.Op {
	case "+", "-", "*", "/", "%":
		if v, ok := wc.evalConstNumExpr(ex); ok {
			c.f64Const(v)
			return nil
		}
	case "<", "<=", ">", ">=":
		if b, ok := wc.evalConstCondExpr(ex); ok {
			if b {
				c.i32Const(1)
			} else {
				c.i32Const(0)
			}
			return nil
		}
	}
	if err := wc.emitExpr(c, ex.Left, wasmTypeInfo{kind: wkNum}); err != nil {
		return err
	}
	if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkNum}); err != nil {
		return err
	}
	switch ex.Op {
	case "+":
		c.op(opF64Add)
	case "-":
		c.op(opF64Sub)
	case "*":
		c.op(opF64Mul)
	case "/":
		c.op(opF64Div)
	case "%":
		// WASM 1.0 has no f64.rem: a - f64.trunc(a / b) * b
		bTmp := wc.allocLocal(wasmF64)
		aTmp := wc.allocLocal(wasmF64)
		c.localSet(bTmp)
		c.localSet(aTmp)
		c.localGet(aTmp)
		c.localGet(aTmp)
		c.localGet(bTmp)
		c.op(opF64Div)
		c.op(opF64Trunc)
		c.localGet(bTmp)
		c.op(opF64Mul)
		c.op(opF64Sub)
	case "<":
		c.op(opF64Lt)
	case "<=":
		c.op(opF64Le)
	case ">":
		c.op(opF64Gt)
	case ">=":
		c.op(opF64Ge)
	}
	return nil
}

func (wc *wasmCompiler) emitVectorBinaryExpr(c *wasmCodeBuf, ex *BinaryExpr, lt, rt wasmTypeInfo) error {
	leftIsList := lt.kind == wkList
	rightIsList := rt.kind == wkList

	var leftListL, leftDataL, rightListL, rightDataL, nLocal uint32
	var leftNumL, rightNumL uint32

	if leftIsList {
		leftListL = wc.allocLocal(wasmI32)
		leftDataL = wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Left, lt); err != nil {
			return err
		}
		c.localTee(leftListL)
		c.memOp(opI32Load, 2, 0)
		c.localSet(leftDataL)
	} else {
		leftNumL = wc.allocLocal(wasmF64)
		if err := wc.emitExpr(c, ex.Left, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localSet(leftNumL)
	}

	if rightIsList {
		rightListL = wc.allocLocal(wasmI32)
		rightDataL = wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Right, rt); err != nil {
			return err
		}
		c.localTee(rightListL)
		c.memOp(opI32Load, 2, 0)
		c.localSet(rightDataL)
	} else {
		rightNumL = wc.allocLocal(wasmF64)
		if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localSet(rightNumL)
	}

	nLocal = wc.allocLocal(wasmI32)
	if leftIsList {
		c.localGet(leftListL)
	} else {
		c.localGet(rightListL)
	}
	c.memOp(opI32Load, 2, 4)
	c.localSet(nLocal)

	outList := wc.allocLocal(wasmI32)
	c.localGet(nLocal)
	c.call(wc.rt.fnListNew)
	c.localSet(outList)

	iLocal := wc.allocLocal(wasmI32)
	c.i32Const(0)
	c.localSet(iLocal)

	c.block()
	c.loop()
	c.localGet(iLocal)
	c.localGet(nLocal)
	c.op(opI32GeS)
	c.brIf()

	c.localGet(outList)
	if leftIsList {
		emitSlotLoad(c, leftDataL, iLocal, wasmTypeInfo{kind: wkNum})
	} else {
		c.localGet(leftNumL)
	}
	if rightIsList {
		emitSlotLoad(c, rightDataL, iLocal, wasmTypeInfo{kind: wkNum})
	} else {
		c.localGet(rightNumL)
	}
	wc.emitBinaryF64Op(c, ex.Op)
	c.op(opI64ReinterpretF64)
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

func (wc *wasmCompiler) emitBinaryF64Op(c *wasmCodeBuf, op string) {
	switch op {
	case "+":
		c.op(opF64Add)
	case "-":
		c.op(opF64Sub)
	case "*":
		c.op(opF64Mul)
	case "/":
		c.op(opF64Div)
	case "%":
		bTmp := wc.allocLocal(wasmF64)
		aTmp := wc.allocLocal(wasmF64)
		c.localSet(bTmp)
		c.localSet(aTmp)
		c.localGet(aTmp)
		c.localGet(aTmp)
		c.localGet(bTmp)
		c.op(opF64Div)
		c.op(opF64Trunc)
		c.localGet(bTmp)
		c.op(opF64Mul)
		c.op(opF64Sub)
	}
}

func isFreshGridExpr(e Expr) bool {
	switch e.(type) {
	case *BinaryExpr, *ProjectExpr, *UpdateExpr, *GridExpr:
		return true
	}
	return false
}

func (wc *wasmCompiler) emitGridBinaryExpr(c *wasmCodeBuf, ex *BinaryExpr, lt, rt wasmTypeInfo) error {
	leftIsGrid := lt.kind == wkGrid
	rightIsGrid := rt.kind == wkGrid

	var leftGridL, leftDataL, rightGridL, rightDataL, wL, hL, rwL, rhL uint32
	var leftNumL, rightNumL uint32

	if leftIsGrid {
		leftGridL = wc.allocLocal(wasmI32)
		leftDataL = wc.allocLocal(wasmI32)
		wL = wc.allocLocal(wasmI32)
		hL = wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Left, lt); err != nil {
			return err
		}
		c.localTee(leftGridL)
		c.memOp(opI32Load, 2, 0)
		c.localSet(leftDataL)
		c.localGet(leftGridL)
		c.memOp(opI32Load, 2, 4)
		c.localSet(wL)
		c.localGet(leftGridL)
		c.memOp(opI32Load, 2, 8)
		c.localSet(hL)
	} else {
		leftNumL = wc.allocLocal(wasmF64)
		if err := wc.emitExpr(c, ex.Left, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localSet(leftNumL)
	}

	if rightIsGrid {
		rightGridL = wc.allocLocal(wasmI32)
		rightDataL = wc.allocLocal(wasmI32)
		rwL = wc.allocLocal(wasmI32)
		rhL = wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Right, rt); err != nil {
			return err
		}
		c.localTee(rightGridL)
		c.memOp(opI32Load, 2, 0)
		c.localSet(rightDataL)
		c.localGet(rightGridL)
		c.memOp(opI32Load, 2, 4)
		c.localSet(rwL)
		c.localGet(rightGridL)
		c.memOp(opI32Load, 2, 8)
		c.localSet(rhL)
		if !leftIsGrid {
			wL = rwL
			hL = rhL
		}
	} else {
		rightNumL = wc.allocLocal(wasmF64)
		if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localSet(rightNumL)
	}

	if leftIsGrid && rightIsGrid {
		c.localGet(wL)
		c.localGet(rwL)
		c.op(opI32Ne)
		c.localGet(hL)
		c.localGet(rhL)
		c.op(opI32Ne)
		c.op(opI32Or)
		c.ifOp(wasmBlockVoid)
		wc.rt.emitPanicConst(c, "Grid dimensions do not match")
		c.op(opEnd)
	}

	totalL := wc.allocLocal(wasmI32)
	c.localGet(wL)
	c.localGet(hL)
	c.op(opI32Mul)
	c.localSet(totalL)

	outGrid := wc.allocLocal(wasmI32)
	outData := wc.allocLocal(wasmI32)
	c.localGet(wL)
	c.localGet(hL)
	c.call(wc.rt.fnGridAlloc)
	c.localTee(outGrid)
	c.memOp(opI32Load, 2, 0)
	c.localSet(outData)

	iLocal := wc.allocLocal(wasmI32)
	c.i32Const(0)
	c.localSet(iLocal)

	c.block()
	c.loop()
	c.localGet(iLocal)
	c.localGet(totalL)
	c.op(opI32GeS)
	c.brIf()

	emitSlotAddr(c, outData, iLocal)

	if leftIsGrid {
		emitSlotLoad(c, leftDataL, iLocal, wasmTypeInfo{kind: wkNum})
	} else {
		c.localGet(leftNumL)
	}
	if rightIsGrid {
		emitSlotLoad(c, rightDataL, iLocal, wasmTypeInfo{kind: wkNum})
	} else {
		c.localGet(rightNumL)
	}
	wc.emitBinaryF64Op(c, ex.Op)
	c.op(opI64ReinterpretF64)
	c.memOp(opI64Store, 3, 0)

	c.localGet(iLocal)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(iLocal)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)

	if leftIsGrid && isFreshGridExpr(ex.Left) {
		c.localGet(leftGridL)
		c.call(wc.rt.fnGridFree)
	}
	if rightIsGrid && isFreshGridExpr(ex.Right) {
		c.localGet(rightGridL)
		c.call(wc.rt.fnGridFree)
	}

	c.localGet(outGrid)
	return nil
}

func emitZeroPlaceholder(c *wasmCodeBuf, wt byte) {
	switch wt {
	case wasmF64:
		c.f64Const(0)
	case wasmI64:
		c.i64Const(0)
	default:
		c.i32Const(0)
	}
}

func (wc *wasmCompiler) emitLookupExpr(c *wasmCodeBuf, ex *LookupExpr, targetType wasmTypeInfo, missLocal int64) error {
	lt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
	hasFallback := ex.Fallback != nil || missLocal >= 0
	emitMiss := func(resWasmType byte) error {
		if missLocal >= 0 {
			c.i32Const(1)
			c.localSet(uint32(missLocal))
			emitZeroPlaceholder(c, resWasmType)
			return nil
		}
		return wc.emitExpr(c, ex.Fallback, targetType)
	}

	if lt.kind == wkGrid {
		gridL := wc.allocLocal(wasmI32)
		xL := wc.allocLocal(wasmF64)
		yL := wc.allocLocal(wasmF64)
		if err := wc.emitExpr(c, ex.Target, lt); err != nil {
			return err
		}
		c.localSet(gridL)
		if err := wc.emitExpr(c, ex.Index, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localSet(xL)
		if err := wc.emitExpr(c, ex.Index2, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localSet(yL)
		resWasmType := targetType.wasmStorageType()
		if resWasmType == 0 {
			resWasmType = wasmTypeInfo{kind: lt.elemKind, name: lt.name}.wasmStorageType()
		}
		if hasFallback {
			c.localGet(xL)
			c.localGet(xL)
			c.op(opF64Trunc)
			c.op(opF64Ne)
			c.localGet(yL)
			c.localGet(yL)
			c.op(opF64Trunc)
			c.op(opF64Ne)
			c.op(opI32Or)
			c.ifOp(wasmBlockVoid)
			wc.rt.emitPanicConst(c, "Grid coordinates must be integers")
			c.op(opEnd)

			wL := wc.allocLocal(wasmI32)
			hL := wc.allocLocal(wasmI32)
			xiL := wc.allocLocal(wasmI32)
			yiL := wc.allocLocal(wasmI32)
			c.localGet(gridL)
			c.memOp(opI32Load, 2, 4)
			c.localSet(wL)
			c.localGet(gridL)
			c.memOp(opI32Load, 2, 8)
			c.localSet(hL)
			c.localGet(xL)
			c.op(opI32TruncF64S)
			c.localSet(xiL)
			c.localGet(yL)
			c.op(opI32TruncF64S)
			c.localSet(yiL)

			c.localGet(xiL)
			c.i32Const(1)
			c.op(opI32LtS)
			c.localGet(xiL)
			c.localGet(wL)
			c.op(opI32GtS)
			c.op(opI32Or)
			c.localGet(yiL)
			c.i32Const(1)
			c.op(opI32LtS)
			c.op(opI32Or)
			c.localGet(yiL)
			c.localGet(hL)
			c.op(opI32GtS)
			c.op(opI32Or)
			c.ifOp(resWasmType)
			if err := emitMiss(resWasmType); err != nil {
				return err
			}
			c.op(opElse)
			c.localGet(gridL)
			c.localGet(xL)
			c.localGet(yL)
			c.call(wc.rt.fnGridGet)
			emitUnboxI64Kind(c, resWasmType)
			c.op(opEnd)
			return nil
		}
		c.localGet(gridL)
		c.localGet(xL)
		c.localGet(yL)
		c.call(wc.rt.fnGridGet)
		emitUnboxI64Kind(c, resWasmType)
		return nil
	}
	if lt.kind == wkText {
		strLocal := wc.allocLocal(wasmI64)
		if err := wc.emitExpr(c, ex.Target, lt); err != nil {
			return err
		}
		c.localSet(strLocal)
		lenLocal := wc.allocLocal(wasmF64)
		c.localGet(strLocal)
		c.call(wc.rt.fnUtf8RuneLen)
		c.op(opF64ConvertI32U)
		c.localSet(lenLocal)

		idxLocal := wc.allocLocal(wasmF64)
		switch ex.Kind {
		case "first":
			c.f64Const(1)
			c.localSet(idxLocal)
		case "last":
			c.localGet(lenLocal)
			c.localSet(idxLocal)
		default:
			if err := wc.emitExpr(c, ex.Index, wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			c.localSet(idxLocal)
			c.localGet(idxLocal)
			c.localGet(idxLocal)
			c.op(opF64Trunc)
			c.op(opF64Ne)
			c.ifOp(wasmBlockVoid)
			wc.rt.emitPanicConst(c, "Index must be an integer")
			c.op(opEnd)
		}

		c.localGet(lenLocal)
		c.f64Const(0)
		c.op(opF64Le)
		c.localGet(idxLocal)
		c.f64Const(1)
		c.op(opF64Lt)
		c.op(opI32Or)
		c.localGet(idxLocal)
		c.localGet(lenLocal)
		c.op(opF64Gt)
		c.op(opI32Or)
		if hasFallback {
			c.ifOp(wasmI64)
			if err := emitMiss(wasmI64); err != nil {
				return err
			}
			c.op(opElse)
			c.localGet(strLocal)
			c.localGet(idxLocal)
			c.localGet(idxLocal)
			c.call(wc.rt.fnStrSlice)
			c.op(opEnd)
			return nil
		}
		c.ifOp(wasmBlockVoid)
		wc.rt.emitPanicConst(c, "String index out of bounds")
		c.op(opEnd)
		c.localGet(strLocal)
		c.localGet(idxLocal)
		c.localGet(idxLocal)
		c.call(wc.rt.fnStrSlice)
		return nil
	}

	if lt.kind == wkMap {
		mapLocal := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Target, lt); err != nil {
			return err
		}
		c.localSet(mapLocal)

		kType := wasmTypeInfo{kind: lt.keyKind, name: lt.keyName}
		if kType.kind == wkVoid {
			kType = wasmTypeInfo{kind: wkText}
		}
		isTextKey := int32(0)
		if kType.kind == wkText {
			isTextKey = 1
		}
		idxLocal := wc.allocLocal(wasmI32)
		c.localGet(mapLocal)
		if err := wc.emitExprAsI64(c, ex.Index, kType); err != nil {
			return err
		}
		c.i32Const(isTextKey)
		c.call(wc.rt.fnMapFindIdx)
		c.localSet(idxLocal)

		resType := targetType
		if resType.wasmStorageType() == 0 {
			resType = wasmTypeInfo{kind: lt.elemKind, name: lt.name}
		}
		resWasmType := resType.wasmStorageType()
		c.localGet(idxLocal)
		c.i32Const(0)
		c.op(opI32LtS)
		if hasFallback {
			c.ifOp(resWasmType)
			if err := emitMiss(resWasmType); err != nil {
				return err
			}
			c.op(opElse)
			c.localGet(mapLocal)
			c.memOp(opI32Load, 2, 4)
			c.memOp(opI32Load, 2, 0)
			c.localGet(idxLocal)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			emitTypedMemLoad(c, resType, 0)
			c.op(opEnd)
			return nil
		}
		c.ifOp(wasmBlockVoid)
		wc.rt.emitPanicConst(c, "Map key not found")
		c.op(opEnd)
		c.localGet(mapLocal)
		c.memOp(opI32Load, 2, 4)
		c.memOp(opI32Load, 2, 0)
		c.localGet(idxLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		emitTypedMemLoad(c, resType, 0)
		return nil
	}

	// Sequence lookup
	seqLocal := wc.allocLocal(wasmI32)
	if err := wc.emitExpr(c, ex.Target, lt); err != nil {
		return err
	}
	c.localSet(seqLocal)
	lenLocal := wc.allocLocal(wasmI32)
	c.localGet(seqLocal)
	c.memOp(opI32Load, 2, 4)
	c.localSet(lenLocal)

	idxLocal := wc.allocLocal(wasmF64)
	switch ex.Kind {
	case "first":
		c.f64Const(1)
		c.localSet(idxLocal)
	case "last":
		c.localGet(lenLocal)
		c.op(opF64ConvertI32S)
		c.localSet(idxLocal)
	default:
		if err := wc.emitExpr(c, ex.Index, wasmTypeInfo{kind: wkNum}); err != nil {
			return err
		}
		c.localSet(idxLocal)
		wc.emitAssertIntIndex(c, ex.Index, idxLocal)
	}

	resType := targetType
	if resType.wasmStorageType() == 0 {
		resType = wasmTypeInfo{kind: lt.elemKind, name: lt.name}
	}
	resWasmType := resType.wasmStorageType()
	idxI32 := wc.allocLocal(wasmI32)
	c.localGet(idxLocal)
	c.op(opI32TruncF64S)
	c.localSet(idxI32)

	emitInlineSeqLoad := func() {
		c.localGet(seqLocal)
		c.memOp(opI32Load, 2, 0)
		c.localGet(idxI32)
		c.i32Const(1)
		c.op(opI32Sub)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		emitTypedMemLoad(c, resType, 0)
	}
	// Single unsigned bounds check: uint32(idxI32 - 1) >= uint32(lenLocal)
	emitOutOfBoundsCond := func() {
		c.localGet(idxI32)
		c.i32Const(1)
		c.op(opI32Sub)
		c.localGet(lenLocal)
		c.op(opI32GeU)
	}
	if hasFallback {
		emitOutOfBoundsCond()
		c.ifOp(resWasmType)
		if err := emitMiss(resWasmType); err != nil {
			return err
		}
		c.op(opElse)
		emitInlineSeqLoad()
		c.op(opEnd)
		return nil
	}
	emitOutOfBoundsCond()
	c.ifOp(wasmBlockVoid)
	wc.rt.emitPanicConst(c, "List index out of bounds")
	c.op(opEnd)
	emitInlineSeqLoad()
	return nil
}

func (wc *wasmCompiler) emitAssertIntIndex(c *wasmCodeBuf, idxExpr Expr, idxLocal uint32) {
	if wc.isProvenIntExpr(idxExpr) {
		return
	}
	c.localGet(idxLocal)
	c.localGet(idxLocal)
	c.op(opF64Trunc)
	c.op(opF64Ne)
	c.ifOp(wasmBlockVoid)
	wc.rt.emitPanicConst(c, "Index must be an integer")
	c.op(opEnd)
}
