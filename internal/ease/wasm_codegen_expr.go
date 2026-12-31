package ease

import (
	"fmt"
	"strings"
)

func (wc *wasmCompiler) emitExpr(c *wasmCodeBuf, e Expr, targetType wasmTypeInfo) error {
	if e == nil {
		return nil
	}
	switch ex := e.(type) {
	case *NumberExpr:
		c.f64Const(ex.Value)
		return nil
	case *StringExpr:
		c.i64Const(int64(wc.mod.internString(ex.Value)))
		return nil
	case *InterpStringExpr:
		return wc.emitInterpStringExpr(c, ex)
	case *IdentExpr:
		return wc.emitIdentExpr(c, ex, targetType)
	case *FieldExpr:
		return wc.emitFieldExpr(c, ex)
	case *WithExpr:
		return wc.emitWithExpr(c, ex)
	case *SequenceExpr:
		return wc.emitSequenceExpr(c, ex)
	case *TypedSequenceExpr:
		return wc.emitTypedSequenceExpr(c, ex)
	case *MapExpr:
		return wc.emitMapExpr(c, ex)
	case *GridExpr:
		return wc.emitGridExpr(c, ex)
	case *LookupExpr:
		return wc.emitLookupExpr(c, ex, targetType, -1)
	case *WhereExpr:
		return wc.emitWhereExpr(c, ex)
	case *ProjectExpr:
		return wc.emitProjectExpr(c, ex)
	case *QuantifierExpr:
		return wc.emitQuantifierExpr(c, ex)
	case *SwarmLoopExpr:
		return wc.emitSwarmLoopExpr(c, ex)
	case *MatchExpr:
		return wc.emitMatchExpr(c, ex, targetType)
	case *UpdateExpr:
		return wc.emitUpdateExpr(c, ex)
	case *SortByExpr:
		return wc.emitSortByExpr(c, ex)
	case *UnaryExpr:
		return wc.emitUnaryExpr(c, ex)
	case *BinaryExpr:
		return wc.emitBinaryExpr(c, ex)
	case *CastExpr:
		return wc.emitCastExpr(c, ex)
	case *BoolExpr:
		if ex.Value {
			c.i32Const(1)
		} else {
			c.i32Const(0)
		}
		return nil
	case *TypeCheckExpr:
		return wc.emitTypeCheckExpr(c, ex)
	case *InboxExpr:
		c.i32Const(1)
		return nil
	case *CallExpr:
		return wc.emitCallExpr(c, ex)
	}
	return nil
}

func (wc *wasmCompiler) emitInterpStringExpr(c *wasmCodeBuf, ex *InterpStringExpr) error {
	if len(ex.Parts) == 0 {
		c.i64Const(int64(wc.mod.internString("")))
		return nil
	}
	for i, p := range ex.Parts {
		if !p.IsExpr {
			c.i64Const(int64(wc.mod.internString(p.Text)))
		} else {
			pt := wc.inferExprTypeWithEnv(p.Expr, wc.curEnvTypes(), "")
			if pt.kind == wkNum {
				if err := wc.emitExpr(c, p.Expr, pt); err != nil {
					return err
				}
				c.call(wc.rt.fnF64ToText)
			} else if err := wc.emitExpr(c, p.Expr, wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
		}
		if i > 0 {
			c.call(wc.rt.fnStrConcat)
		}
	}
	return nil
}

func (wc *wasmCompiler) emitIdentExpr(c *wasmCodeBuf, ex *IdentExpr, targetType wasmTypeInfo) error {
	if targetType.kind == wkNum && wc.constParams != nil {
		if v, ok := wc.constParams[ex.Name]; ok {
			c.f64Const(v)
			return nil
		}
	}
	if s, ok := wc.resolveVar(ex.Name); ok {
		wc.emitGetVar(c, s)
		return nil
	}
	if lay := wc.records[ex.Name]; lay != nil {
		return wc.emitDefaultRecord(c, lay)
	}
	if ul := wc.unions[ex.Name]; ul != nil && len(ul.variants) > 0 {
		v0 := ul.variants[0]
		switch v0.kind {
		case wkText:
			c.i64Const(int64(wc.mod.internString(v0.lit)))
			return nil
		case wkNum:
			c.f64Const(v0.num)
			return nil
		}
	}
	if fi := wc.funcs[ex.Name]; fi != nil && len(fi.decl.Params) == 0 {
		c.call(fi.fnIdx)
		return nil
	}
	switch targetType.wasmStorageType() {
	case wasmF64:
		c.f64Const(0)
	case wasmI32:
		c.i32Const(0)
	default:
		c.i64Const(0)
	}
	return nil
}

func (wc *wasmCompiler) emitFieldExpr(c *wasmCodeBuf, ex *FieldExpr) error {
	if id, ok := ex.Target.(*IdentExpr); ok {
		if id.Name == "it" && wc.emitItField(c, ex.Field) {
			return nil
		}
		if wc.modules[id.Name] != nil {
			if handled, err := wc.emitModuleField(c, id.Name, ex.Field); handled || err != nil {
				return err
			}
		}
	}
	recT := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
	if recT.kind == wkGrid && (ex.Field == "x" || ex.Field == "y") {
		if err := wc.emitExpr(c, ex.Target, recT); err != nil {
			return err
		}
		if ex.Field == "x" {
			c.memOp(opI32Load, 2, 4)
		} else {
			c.memOp(opI32Load, 2, 8)
		}
		c.op(opF64ConvertI32S)
		return nil
	}
	if recT.kind == wkMapEntry {
		return wc.emitMapEntryField(c, ex.Target, recT, ex.Field)
	}
	if recT.kind == wkGridCell {
		return wc.emitGridCellField(c, ex.Target, recT, ex.Field)
	}
	lay := wc.records[recT.name]
	if lay == nil {
		return fmt.Errorf("wasm: unknown record type %q for field '.%s'", recT.name, ex.Field)
	}
	rf, ok := lay.byName[ex.Field]
	if !ok {
		return fmt.Errorf("wasm: unknown field '%s.%s'", recT.name, ex.Field)
	}
	if err := wc.emitExpr(c, ex.Target, recT); err != nil {
		return err
	}
	emitTypedMemLoad(c, rf.typ, rf.offset)
	return nil
}

func (wc *wasmCompiler) emitItField(c *wasmCodeBuf, field string) bool {
	switch field {
	case "index", "x", "y", "value", "key":
		if s, ok := wc.resolveVar("it." + field); ok {
			wc.emitGetVar(c, s)
			return true
		}
	}
	return false
}

func (wc *wasmCompiler) emitModuleField(c *wasmCodeBuf, modName, field string) (bool, error) {
	if modName == "system" {
		switch field {
		case "ok":
			c.f64Const(0)
			return true, nil
		case "arguments":
			wc.emitLazySystemGlobal(c, wc.sysArgsGlob, wc.rt.impSysArgs)
			return true, nil
		case "environment":
			wc.emitLazySystemGlobal(c, wc.sysEnvGlob, wc.rt.impSysEnv)
			return true, nil
		}
	}
	qual := modName + "." + field
	if lay := wc.records[qual]; lay != nil {
		return true, wc.emitDefaultRecord(c, lay)
	}
	if modProg := wc.modules[modName]; modProg != nil {
		for _, st := range modProg.Body {
			if cs, ok := st.(*ConstDeclStmt); ok && cs.Name == field {
				ct := wc.inferExprTypeWithEnv(cs.Value, nil, modName)
				return true, wc.emitExpr(c, cs.Value, ct)
			}
		}
	}
	return false, nil
}

func (wc *wasmCompiler) emitLazySystemGlobal(c *wasmCodeBuf, globIdx, impFn uint32) {
	c.globalGet(globIdx)
	c.op(opI32Eqz)
	c.ifOp(wasmBlockVoid)
	c.call(impFn)
	c.globalSet(globIdx)
	c.op(opEnd)
	c.globalGet(globIdx)
}

func (wc *wasmCompiler) emitMapEntryField(c *wasmCodeBuf, target Expr, recT wasmTypeInfo, field string) error {
	if err := wc.emitExpr(c, target, recT); err != nil {
		return err
	}
	var fieldTyp wasmTypeInfo
	var off uint32
	if field == "key" {
		fieldTyp = wasmTypeInfo{kind: recT.keyKind, name: recT.keyName}
		off = 0
	} else {
		fieldTyp = wasmTypeInfo{kind: recT.elemKind, name: recT.name}
		off = 8
	}
	emitTypedMemLoad(c, fieldTyp, off)
	return nil
}

func (wc *wasmCompiler) emitGridCellField(c *wasmCodeBuf, target Expr, recT wasmTypeInfo, field string) error {
	if err := wc.emitExpr(c, target, recT); err != nil {
		return err
	}
	switch field {
	case "x":
		c.memOp(opF64Load, 3, 0)
	case "y":
		c.memOp(opF64Load, 3, 8)
	case "value":
		innerName := recT.name
		if strings.HasPrefix(innerName, "grid_cell<") && strings.HasSuffix(innerName, ">") {
			innerName = innerName[10 : len(innerName)-1]
		}
		valT := wasmTypeInfo{kind: wc.typeKindForName(innerName), name: innerName}
		emitTypedMemLoad(c, valT, 16)
	default:
		return fmt.Errorf("wasm: unknown grid_cell field '.%s'", field)
	}
	return nil
}

func (wc *wasmCompiler) emitWithExpr(c *wasmCodeBuf, ex *WithExpr) error {
	modPrefix := ""
	if wc.curFn != nil && wc.curFn.modAlias != "" {
		modPrefix = wc.curFn.modAlias + "."
	}
	return wc.emitWithExprWithPrefix(c, ex, modPrefix)
}

func (wc *wasmCompiler) emitWithExprWithPrefix(c *wasmCodeBuf, ex *WithExpr, modPrefix string) error {
	baseT := wc.inferExprTypeWithEnv(ex.Base, wc.curEnvTypes(), modPrefix)
	if id, ok := ex.Base.(*IdentExpr); ok && modPrefix != "" && wc.records[modPrefix+id.Name] != nil {
		baseT = wasmTypeInfo{kind: wkRec, name: modPrefix + id.Name}
	}
	lay := wc.records[baseT.name]
	if lay == nil {
		return fmt.Errorf("wasm: unknown record %q in 'with'", baseT.name)
	}
	srcTmp := wc.allocLocal(wasmI32)
	dstTmp := wc.allocLocal(wasmI32)
	if id, ok := ex.Base.(*IdentExpr); ok && modPrefix != "" && wc.records[modPrefix+id.Name] != nil {
		if err := wc.emitDefaultRecord(c, wc.records[modPrefix+id.Name]); err != nil {
			return err
		}
	} else if err := wc.emitExpr(c, ex.Base, baseT); err != nil {
		return err
	}
	c.localSet(srcTmp)
	c.i32Const(int32(lay.size))
	c.call(wc.rt.fnAlloc)
	c.localTee(dstTmp)
	c.localGet(srcTmp)
	c.i32Const(int32(lay.size))
	c.call(wc.rt.fnMemcpy)
	for _, upd := range ex.Updates {
		rf, ok := lay.byName[upd.Name]
		if !ok {
			continue
		}
		if err := wc.emitStoreRecordField(c, dstTmp, lay.name, rf, upd.Value); err != nil {
			return err
		}
	}
	c.localGet(dstTmp)
	return nil
}

func (wc *wasmCompiler) emitUnaryExpr(c *wasmCodeBuf, ex *UnaryExpr) error {
	if ex.Op == "not" {
		if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkCond}); err != nil {
			return err
		}
		c.op(opI32Eqz)
		return nil
	}
	if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkNum}); err != nil {
		return err
	}
	c.op(opF64Neg)
	return nil
}

func (wc *wasmCompiler) emitTypeCheckExpr(c *wasmCodeBuf, ex *TypeCheckExpr) error {
	vt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
	if err := wc.emitExpr(c, ex.Target, vt); err != nil {
		return err
	}
	if vt.kind == wkUnion && ex.TypeName != vt.name {
		if wc.emitUnionSubTypeCheck(c, vt.name, ex.TypeName, ex.Negated) {
			return nil
		}
	}
	match := typeCheckMatches(vt, ex.TypeName)
	if vt.wasmStorageType() == wasmI32 && match {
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
	if ex.Negated {
		c.op(opI32Eqz)
	}
	return nil
}

func typeCheckMatches(vt wasmTypeInfo, typeName string) bool {
	switch typeName {
	case "number":
		return vt.kind == wkNum
	case "text":
		return vt.kind == wkText
	case "bool":
		return vt.kind == wkCond
	case "grid":
		return vt.kind == wkGrid
	case "sequence":
		return vt.kind == wkList
	case "set":
		return vt.kind == wkSet
	default:
		return vt.name == typeName
	}
}

func (wc *wasmCompiler) emitExprAsI64(c *wasmCodeBuf, e Expr, wt wasmTypeInfo) error {
	if wt.kind == wkVoid {
		wt = wc.inferExprTypeWithEnv(e, wc.curEnvTypes(), "")
	}
	if wt.kind == wkUnion {
		if err := wc.emitValueForField(c, e, wt); err != nil {
			return err
		}
	} else if err := wc.emitExpr(c, e, wt); err != nil {
		return err
	}
	emitBoxToI64(c, wt)
	return nil
}

func emitUnboxI64Kind(c *wasmCodeBuf, wasmTyp byte) {
	switch wasmTyp {
	case wasmF64:
		c.op(opF64ReinterpretI64)
	case wasmI32:
		c.op(opI32WrapI64)
	}
}

func emitUnboxI64(c *wasmCodeBuf, typ wasmTypeInfo) {
	emitUnboxI64Kind(c, typ.wasmStorageType())
}

func emitBoxToI64(c *wasmCodeBuf, typ wasmTypeInfo) {
	switch typ.wasmStorageType() {
	case wasmF64:
		c.op(opI64ReinterpretF64)
	case wasmI32:
		c.op(opI64ExtendI32U)
	}
}

func emitSlotAddr(c *wasmCodeBuf, dataLocal, idxLocal uint32) {
	c.localGet(dataLocal)
	c.localGet(idxLocal)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
}

func emitSlotLoad(c *wasmCodeBuf, dataLocal, idxLocal uint32, typ wasmTypeInfo) {
	emitSlotAddr(c, dataLocal, idxLocal)
	emitTypedMemLoad(c, typ, 0)
}

func emitPushTextPtrLen(c *wasmCodeBuf, txtLocal uint32) {
	c.localGet(txtLocal)
	emitUnpackPtr(c)
	c.localGet(txtLocal)
	emitUnpackLen(c)
}

func (wc *wasmCompiler) emitUnpackText(c *wasmCodeBuf, emitTxt func() error) error {
	txtL := wc.allocLocal(wasmI64)
	if err := emitTxt(); err != nil {
		return err
	}
	c.localSet(txtL)
	emitPushTextPtrLen(c, txtL)
	return nil
}

func (wc *wasmCompiler) emitBoxUnion(c *wasmCodeBuf, boxPtr uint32, tag int32, emitPayloadI64 func() error) error {
	c.i32Const(16)
	c.call(wc.rt.fnAlloc)
	c.localTee(boxPtr)
	c.i32Const(tag)
	c.memOp(opI32Store, 2, 0)
	c.localGet(boxPtr)
	if err := emitPayloadI64(); err != nil {
		return err
	}
	c.memOp(opI64Store, 3, 8)
	return nil
}

func emitTypedMemLoad(c *wasmCodeBuf, typ wasmTypeInfo, offset uint32) {
	switch typ.wasmStorageType() {
	case wasmF64:
		c.memOp(opF64Load, 3, offset)
	case wasmI64:
		c.memOp(opI64Load, 3, offset)
	default:
		c.memOp(opI32Load, 2, offset)
	}
}

func emitTypedMemStore(c *wasmCodeBuf, typ wasmTypeInfo, offset uint32) {
	switch typ.wasmStorageType() {
	case wasmF64:
		c.memOp(opF64Store, 3, offset)
	case wasmI64:
		c.memOp(opI64Store, 3, offset)
	default:
		c.memOp(opI32Store, 2, offset)
	}
}

func (wc *wasmCompiler) emitStoreRecordField(c *wasmCodeBuf, recPtr uint32, recName string, rf wasmRecordField, val Expr) error {
	c.localGet(recPtr)
	if err := wc.emitValueForField(c, val, rf.typ); err != nil {
		return err
	}
	emitTypedMemStore(c, rf.typ, rf.offset)
	wc.emitValidateRecordField(c, recName, recPtr, rf)
	return nil
}

func (wc *wasmCompiler) emitDefaultRecord(c *wasmCodeBuf, lay *wasmRecordLayout) error {
	c.i32Const(int32(lay.size))
	c.call(wc.rt.fnAlloc)
	tmp := wc.allocLocal(wasmI32)
	c.localSet(tmp)
	for _, rf := range lay.fields {
		c.localGet(tmp)
		if rf.def != nil && rf.def.Required {
			switch rf.typ.wasmStorageType() {
			case wasmF64:
				c.f64Const(0)
			case wasmI64:
				c.i64Const(0)
			default:
				c.i32Const(0)
			}
			emitTypedMemStore(c, rf.typ, rf.offset)
			continue
		}
		if rf.typ.kind == wkUnion {
			if rf.def != nil && rf.def.Domain != nil {
				if err := wc.emitValueForField(c, rf.def.Default, rf.typ); err != nil {
					return err
				}
				emitTypedMemStore(c, rf.typ, rf.offset)
				continue
			}
			c.i32Const(0)
			c.memOp(opI32Store, 2, rf.offset)
			continue
		}
		valExpr := rf.def.Default
		modPrefix := ""
		if idx := strings.IndexByte(lay.name, '.'); idx >= 0 {
			modPrefix = lay.name[:idx+1]
		}
		if id, ok := valExpr.(*IdentExpr); ok && rf.typ.kind == wkRec {
			if subLay := wc.records[rf.typ.name]; subLay != nil && (id.Name == subLay.name || modPrefix+id.Name == subLay.name) {
				if err := wc.emitDefaultRecord(c, subLay); err != nil {
					return err
				}
				emitTypedMemStore(c, rf.typ, rf.offset)
				continue
			}
		}
		vt := wc.inferExprTypeWithEnv(valExpr, wc.curEnvTypes(), modPrefix)
		if wx, ok := valExpr.(*WithExpr); ok && modPrefix != "" {
			if err := wc.emitWithExprWithPrefix(c, wx, modPrefix); err != nil {
				return err
			}
		} else if err := wc.emitExpr(c, valExpr, rf.typ); err != nil {
			return err
		}
		if rf.typ.wasmStorageType() == wasmI64 && vt.kind == wkNum {
			c.call(wc.rt.fnF64ToText)
		}
		emitTypedMemStore(c, rf.typ, rf.offset)
	}
	c.localGet(tmp)
	return nil
}

func (wc *wasmCompiler) emitDefaultValue(c *wasmCodeBuf, t wasmTypeInfo) error {
	switch t.kind {
	case wkNum:
		c.f64Const(0)
		return nil
	case wkText:
		c.i64Const(int64(wc.mod.internString("")))
		return nil
	case wkRec:
		if lay := wc.records[t.name]; lay != nil {
			return wc.emitDefaultRecord(c, lay)
		}
		c.i32Const(0)
		return nil
	case wkList:
		c.i32Const(4)
		c.call(wc.rt.fnListNew)
		return nil
	case wkSet:
		c.call(wc.rt.fnSetNew)
		return nil
	case wkMap:
		c.call(wc.rt.fnMapNew)
		return nil
	default:
		c.i32Const(0)
		return nil
	}
}
