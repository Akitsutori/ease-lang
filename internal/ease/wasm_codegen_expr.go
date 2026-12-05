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
				} else {
					if err := wc.emitExpr(c, p.Expr, wasmTypeInfo{kind: wkText}); err != nil {
						return err
					}
				}
			}
			if i > 0 {
				c.call(wc.rt.fnStrConcat)
			}
		}
		return nil

	case *IdentExpr:
		if ex.Name == "it.index" {
			if s, ok := wc.resolveVar("it.index"); ok {
				wc.emitGetVar(c, s)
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
		if targetType.kind == wkNum {
			c.f64Const(0)
		} else {
			c.i64Const(0)
		}
		return nil

	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok && id.Name == "it" {
			switch ex.Field {
			case "index":
				if s, ok := wc.resolveVar("it.index"); ok {
					wc.emitGetVar(c, s)
					return nil
				}
			case "x":
				if s, ok := wc.resolveVar("it.x"); ok {
					wc.emitGetVar(c, s)
					return nil
				}
			case "y":
				if s, ok := wc.resolveVar("it.y"); ok {
					wc.emitGetVar(c, s)
					return nil
				}
			case "value":
				if s, ok := wc.resolveVar("it.value"); ok {
					wc.emitGetVar(c, s)
					return nil
				}
			case "key":
				if s, ok := wc.resolveVar("it.key"); ok {
					wc.emitGetVar(c, s)
					return nil
				}
			}
		}
		if id, ok := ex.Target.(*IdentExpr); ok && wc.modules[id.Name] != nil {
			if id.Name == "system" {
				switch ex.Field {
				case "ok":
					c.f64Const(0)
					return nil
				case "arguments":
					c.globalGet(wc.sysArgsGlob)
					c.op(opI32Eqz)
					c.ifOp(wasmBlockVoid)
					c.call(wc.rt.impSysArgs)
					c.globalSet(wc.sysArgsGlob)
					c.op(opEnd)
					c.globalGet(wc.sysArgsGlob)
					return nil
				case "environment":
					c.globalGet(wc.sysEnvGlob)
					c.op(opI32Eqz)
					c.ifOp(wasmBlockVoid)
					c.call(wc.rt.impSysEnv)
					c.globalSet(wc.sysEnvGlob)
					c.op(opEnd)
					c.globalGet(wc.sysEnvGlob)
					return nil
				}
			}
			qual := id.Name + "." + ex.Field
			if lay := wc.records[qual]; lay != nil {
				return wc.emitDefaultRecord(c, lay)
			}
		}
		recT := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
		if recT.kind == wkGrid && (ex.Field == "width" || ex.Field == "height") {
			if err := wc.emitExpr(c, ex.Target, recT); err != nil {
				return err
			}
			if ex.Field == "width" {
				c.memOp(opI32Load, 2, 4)
			} else {
				c.memOp(opI32Load, 2, 8)
			}
			c.op(opF64ConvertI32S)
			return nil
		}
		if recT.kind == wkMapEntry {
			if err := wc.emitExpr(c, ex.Target, recT); err != nil {
				return err
			}
			var fieldTyp wasmTypeInfo
			var off uint32
			if ex.Field == "key" {
				fieldTyp = wasmTypeInfo{kind: recT.keyKind, name: recT.keyName}
				off = 0
			} else {
				fieldTyp = wasmTypeInfo{kind: recT.elemKind, name: recT.name}
				off = 8
			}
			switch fieldTyp.wasmStorageType() {
			case wasmF64:
				c.memOp(opF64Load, 3, off)
			case wasmI64:
				c.memOp(opI64Load, 3, off)
			default:
				c.memOp(opI32Load, 2, off)
			}
			return nil
		}
		if recT.kind == wkGridCell {
			if err := wc.emitExpr(c, ex.Target, recT); err != nil {
				return err
			}
			switch ex.Field {
			case "x":
				c.memOp(opF64Load, 3, 0)
			case "y":
				c.memOp(opF64Load, 3, 8)
			case "value":
				innerName := recT.name
				if strings.HasPrefix(innerName, "grid_cell<") && strings.HasSuffix(innerName, ">") {
					innerName = innerName[10 : len(innerName)-1]
				}
				ek := wc.typeKindForName(innerName)
				valT := wasmTypeInfo{kind: ek, name: innerName}
				switch valT.wasmStorageType() {
				case wasmF64:
					c.memOp(opF64Load, 3, 16)
				case wasmI64:
					c.memOp(opI64Load, 3, 16)
				default:
					c.memOp(opI32Load, 2, 16)
				}
			default:
				return fmt.Errorf("wasm: unknown grid_cell field '.%s'", ex.Field)
			}
			return nil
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
		switch rf.typ.wasmStorageType() {
		case wasmF64:
			c.memOp(opF64Load, 3, rf.offset)
		case wasmI64:
			c.memOp(opI64Load, 3, rf.offset)
		default:
			c.memOp(opI32Load, 2, rf.offset)
		}
		return nil

	case *WithExpr:
		baseT := wc.inferExprTypeWithEnv(ex.Base, wc.curEnvTypes(), "")
		lay := wc.records[baseT.name]
		if lay == nil {
			return fmt.Errorf("wasm: unknown record %q in 'with'", baseT.name)
		}
		srcTmp := wc.allocLocal(wasmI32)
		dstTmp := wc.allocLocal(wasmI32)
		if err := wc.emitExpr(c, ex.Base, baseT); err != nil {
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
			c.localGet(dstTmp)
			if err := wc.emitValueForField(c, upd.Value, rf.typ); err != nil {
				return err
			}
			switch rf.typ.wasmStorageType() {
			case wasmF64:
				c.memOp(opF64Store, 3, rf.offset)
			case wasmI64:
				c.memOp(opI64Store, 3, rf.offset)
			default:
				c.memOp(opI32Store, 2, rf.offset)
			}
			wc.emitValidateRecordField(c, lay.name, dstTmp, rf)
		}
		c.localGet(dstTmp)
		return nil

	case *SequenceExpr:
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

	case *TypedSequenceExpr:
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
						c.localGet(recTmp)
						if err := wc.emitValueForField(c, u.Value, rf.typ); err != nil {
							return err
						}
						switch rf.typ.wasmStorageType() {
						case wasmF64:
							c.memOp(opF64Store, 3, rf.offset)
						case wasmI64:
							c.memOp(opI64Store, 3, rf.offset)
						default:
							c.memOp(opI32Store, 2, rf.offset)
						}
						wc.emitValidateRecordField(c, lay.name, recTmp, rf)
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

	case *MapExpr:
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

	case *GridExpr:
		if ex.WidthExpr != nil {
			wL := wc.allocLocal(wasmF64)
			hL := wc.allocLocal(wasmF64)
			if err := wc.emitExpr(c, ex.WidthExpr, wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			c.localSet(wL)
			if err := wc.emitExpr(c, ex.HeightExpr, wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			c.localSet(hL)
			ft := wc.inferExprTypeWithEnv(ex.FillExpr, wc.curEnvTypes(), "")
			if ft.kind == wkRec {
				if lay := wc.records[ft.name]; lay != nil {
					protoL := wc.allocLocal(wasmI32)
					if err := wc.emitExpr(c, ex.FillExpr, ft); err != nil {
						return err
					}
					c.localSet(protoL)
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
					c.block(wasmBlockVoid)
					c.loop(wasmBlockVoid)
					c.localGet(iL)
					c.localGet(totalL)
					c.op(opI32GeS)
					c.brIf(1)
					c.i32Const(int32(lay.size))
					c.call(wc.rt.fnAlloc)
					c.localTee(cellL)
					c.localGet(protoL)
					c.i32Const(int32(lay.size))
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
					return nil
				}
			}
			c.localGet(wL)
			c.localGet(hL)
			if err := wc.emitExprAsI64(c, ex.FillExpr, ft); err != nil {
				return err
			}
			c.call(wc.rt.fnGridNew)
			return nil
		}
		rows := len(ex.Rows)
		cols := 0
		if rows > 0 {
			cols = len(ex.Rows[0])
		}
		c.i32Const(int32(cols))
		c.i32Const(int32(rows))
		c.call(wc.rt.fnGridAlloc)
		gridL := wc.allocLocal(wasmI32)
		c.localTee(gridL)
		c.memOp(opI32Load, 2, 0)
		dataL := wc.allocLocal(wasmI32)
		c.localSet(dataL)
		var elemT wasmTypeInfo
		if ex.ElemType != "" {
			elemT = wasmTypeInfo{kind: wc.typeKindForName(ex.ElemType), name: ex.ElemType}
		} else if rows > 0 && cols > 0 {
			elemT = wc.inferExprTypeWithEnv(ex.Rows[0][0], wc.curEnvTypes(), "")
		}
		for y, row := range ex.Rows {
			for x, cellExpr := range row {
				idx := y*cols + x
				c.localGet(dataL)
				if idx > 0 {
					c.i32Const(int32(idx * 8))
					c.op(opI32Add)
				}
				if err := wc.emitExprAsI64(c, cellExpr, elemT); err != nil {
					return err
				}
				c.memOp(opI64Store, 3, 0)
			}
		}
		c.localGet(gridL)
		return nil

	case *LookupExpr:
		return wc.emitLookupExpr(c, ex, targetType, -1)

	case *WhereExpr:
		lt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
		if lt.kind == wkMap {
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

			kType := wasmTypeInfo{kind: lt.keyKind, name: lt.keyName}
			if kType.kind == wkVoid {
				kType = wasmTypeInfo{kind: wkText}
			}
			vType := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
			if vType.kind == wkVoid {
				vType = wasmTypeInfo{kind: wkText}
			}
			keySlot, valSlot, idxSlot, restoreIt := wc.pushLoopMapItVars(kType, vType)
			defer restoreIt()

			iL := wc.allocLocal(wasmI32)
			keyRawL := wc.allocLocal(wasmI64)
			valRawL := wc.allocLocal(wasmI64)
			c.i32Const(0)
			c.localSet(iL)
			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(lenL)
			c.op(opI32GeS)
			c.brIf(1)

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
			switch kType.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			wc.emitSetVar(c, keySlot)

			c.localGet(valsDataL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			c.localTee(valRawL)
			switch vType.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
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
		if lt.kind == wkGrid {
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

			elemType := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
			if elemType.kind == wkVoid {
				elemType.kind = wkNum
			}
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

			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(totalL)
			c.op(opI32GeS)
			c.brIf(1)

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
			switch elemType.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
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
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iLocal)
		c.localGet(nLocal)
		c.op(opI32GeS)
		c.brIf(1)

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
		switch elemType.wasmStorageType() {
		case wasmF64:
			c.op(opF64ReinterpretI64)
		case wasmI32:
			c.op(opI32WrapI64)
		}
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

	case *ProjectExpr:
		lt := wc.inferExprTypeWithEnv(ex.Source, wc.curEnvTypes(), "")
		if lt.kind == wkMap {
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

			kType := wasmTypeInfo{kind: lt.keyKind, name: lt.keyName}
			if kType.kind == wkVoid {
				kType = wasmTypeInfo{kind: wkText}
			}
			vType := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
			if vType.kind == wkVoid {
				vType = wasmTypeInfo{kind: wkText}
			}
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
			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(lenL)
			c.op(opI32GeS)
			c.brIf(1)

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
			switch kType.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			wc.emitSetVar(c, keySlot)

			c.localGet(valsDataL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			switch vType.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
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
		if lt.kind == wkGrid {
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

			srcElem := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
			if srcElem.kind == wkVoid {
				srcElem.kind = wkNum
			}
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

			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(totalL)
			c.op(opI32GeS)
			c.brIf(1)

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
			switch srcElem.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			wc.emitSetVar(c, valSlot)

			c.localGet(outData)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			if err := wc.emitExpr(c, ex.Body, dstElem); err != nil {
				return err
			}
			switch dstElem.wasmStorageType() {
			case wasmF64:
				c.op(opI64ReinterpretF64)
			case wasmI32:
				c.op(opI64ExtendI32U)
			}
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
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iLocal)
		c.localGet(nLocal)
		c.op(opI32GeS)
		c.brIf(1)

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
		switch srcElem.wasmStorageType() {
		case wasmF64:
			c.op(opF64ReinterpretI64)
		case wasmI32:
			c.op(opI32WrapI64)
		}
		wc.emitSetVar(c, itSlot)

		c.localGet(outList)
		if err := wc.emitExpr(c, ex.Body, dstElem); err != nil {
			return err
		}
		switch dstElem.wasmStorageType() {
		case wasmF64:
			c.op(opI64ReinterpretF64)
		case wasmI32:
			c.op(opI64ExtendI32U)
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

	case *QuantifierExpr:
		lt := wc.inferExprTypeWithEnv(ex.Source, wc.curEnvTypes(), "")
		if lt.kind == wkMap {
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
			if ex.Kind == "none" {
				c.i32Const(1)
			} else {
				c.i32Const(0)
			}
			c.localSet(resLocal)

			kType := wasmTypeInfo{kind: lt.keyKind, name: lt.keyName}
			if kType.kind == wkVoid {
				kType = wasmTypeInfo{kind: wkText}
			}
			vType := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
			if vType.kind == wkVoid {
				vType = wasmTypeInfo{kind: wkText}
			}
			keySlot, valSlot, idxSlot, restoreIt := wc.pushLoopMapItVars(kType, vType)
			defer restoreIt()

			iL := wc.allocLocal(wasmI32)
			c.i32Const(0)
			c.localSet(iL)
			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(lenL)
			c.op(opI32GeS)
			c.brIf(1)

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
			switch kType.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			wc.emitSetVar(c, keySlot)

			c.localGet(valsDataL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			switch vType.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			wc.emitSetVar(c, valSlot)

			if err := wc.emitExpr(c, ex.Cond, wasmTypeInfo{kind: wkCond}); err != nil {
				return err
			}
			c.ifOp(wasmBlockVoid)
			if ex.Kind == "none" {
				c.i32Const(0)
			} else {
				c.i32Const(1)
			}
			c.localSet(resLocal)
			c.br(2)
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
		if lt.kind == wkGrid {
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
			if ex.Kind == "none" {
				c.i32Const(1)
			} else {
				c.i32Const(0)
			}
			c.localSet(resLocal)

			srcElem := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
			if srcElem.kind == wkVoid {
				srcElem.kind = wkNum
			}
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

			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(totalL)
			c.op(opI32GeS)
			c.brIf(1)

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
			switch srcElem.wasmStorageType() {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			wc.emitSetVar(c, valSlot)

			if err := wc.emitExpr(c, ex.Cond, wasmTypeInfo{kind: wkCond}); err != nil {
				return err
			}
			c.ifOp(wasmBlockVoid)
			if ex.Kind == "none" {
				c.i32Const(0)
			} else {
				c.i32Const(1)
			}
			c.localSet(resLocal)
			c.br(2)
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
		if ex.Kind == "none" {
			c.i32Const(1)
		} else {
			c.i32Const(0)
		}
		c.localSet(resLocal)

		srcElem := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
		if srcElem.kind == wkVoid {
			srcElem.kind = wkNum
		}
		itSlot, idxSlot, restoreIt := wc.pushLoopItVars(srcElem)
		defer restoreIt()

		iLocal := wc.allocLocal(wasmI32)
		c.i32Const(0)
		c.localSet(iLocal)
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iLocal)
		c.localGet(nLocal)
		c.op(opI32GeS)
		c.brIf(1)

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
		switch srcElem.wasmStorageType() {
		case wasmF64:
			c.op(opF64ReinterpretI64)
		case wasmI32:
			c.op(opI32WrapI64)
		}
		wc.emitSetVar(c, itSlot)

		if err := wc.emitExpr(c, ex.Cond, wasmTypeInfo{kind: wkCond}); err != nil {
			return err
		}
		c.ifOp(wasmBlockVoid)
		if ex.Kind == "none" {
			c.i32Const(0)
		} else {
			c.i32Const(1)
		}
		c.localSet(resLocal)
		c.br(2)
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

	case *SwarmLoopExpr:
		return wc.emitSwarmLoopExpr(c, ex)
	case *MatchExpr:
		return wc.emitMatchExpr(c, ex, targetType)
	case *UpdateExpr:
		lt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
		if ex.Index2 != nil {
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
		if ex.Index != nil {
			if lt.kind == wkMap {
				kT := wasmTypeInfo{kind: lt.keyKind, name: lt.keyName}
				if kT.kind == wkVoid {
					kT = wasmTypeInfo{kind: wkText}
				}
				vT := wasmTypeInfo{kind: lt.elemKind, name: lt.name}
				if vT.kind == wkVoid {
					vT = wasmTypeInfo{kind: wkText}
				}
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
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iLocal)
		c.localGet(nLocal)
		c.op(opI32GeS)
		c.brIf(1)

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

		emitCloneAndUpdate := func() error {
			c.i32Const(int32(lay.size))
			c.call(wc.rt.fnAlloc)
			c.localTee(dstTmp)
			c.localGet(elI32)
			c.i32Const(int32(lay.size))
			c.call(wc.rt.fnMemcpy)
			for _, u := range ex.Updates {
				rf, ok := lay.byName[u.Name]
				if !ok {
					continue
				}
				c.localGet(dstTmp)
				if err := wc.emitValueForField(c, u.Value, rf.typ); err != nil {
					return err
				}
				switch rf.typ.wasmStorageType() {
				case wasmF64:
					c.memOp(opF64Store, 3, rf.offset)
				case wasmI64:
					c.memOp(opI64Store, 3, rf.offset)
				default:
					c.memOp(opI32Store, 2, rf.offset)
				}
				wc.emitValidateRecordField(c, lay.name, dstTmp, rf)
			}
			c.localGet(dstTmp)
			c.op(opI64ExtendI32U)
			return nil
		}

		c.localGet(outList)
		if ex.Where != nil {
			if err := wc.emitExpr(c, ex.Where, wasmTypeInfo{kind: wkCond}); err != nil {
				return err
			}
			c.ifOp(wasmI64)
			if err := emitCloneAndUpdate(); err != nil {
				return err
			}
			c.op(opElse)
			c.localGet(elI64)
			c.op(opEnd)
		} else {
			if err := emitCloneAndUpdate(); err != nil {
				return err
			}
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

	case *SortByExpr:
		lt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
		srcList := wc.allocLocal(wasmI32)
		outList := wc.allocLocal(wasmI32)
		nLocal := wc.allocLocal(wasmI32)
		srcData := wc.allocLocal(wasmI32)
		outData := wc.allocLocal(wasmI32)

		var elemType wasmTypeInfo
		if lt.kind == wkMap {
			srcMap := wc.allocLocal(wasmI32)
			if err := wc.emitExpr(c, ex.Target, lt); err != nil {
				return err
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
			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iFill)
			c.localGet(nLocal)
			c.op(opI32GeS)
			c.brIf(1)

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
		} else {
			if err := wc.emitExpr(c, ex.Target, lt); err != nil {
				return err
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

			elemType = wc.listElemWasmType(lt)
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
		for m := 0; m < kCount; m++ {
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

		// Pre-evaluate all K keys once per element.
		iLocal := wc.allocLocal(wasmI32)
		c.i32Const(0)
		c.localSet(iLocal)
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iLocal)
		c.localGet(nLocal)
		c.op(opI32GeS)
		c.brIf(1)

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
		switch elemType.wasmStorageType() {
		case wasmF64:
			c.op(opF64ReinterpretI64)
		case wasmI32:
			c.op(opI32WrapI64)
		}
		wc.emitSetVar(c, itSlot)

		for m, keyExpr := range sortKeys {
			c.localGet(keyBufs[m])
			c.localGet(iLocal)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)

			var closedVars []wasmUnionVariant
			isClosedUnion := false
			if fe, isField := keyExpr.(*FieldExpr); isField {
				ft := wc.inferExprTypeWithEnv(fe.Target, wc.curEnvTypes(), "")
				if ft.kind == wkRec && ft.name != "" {
					closedVars, isClosedUnion = wc.closedLiteralUnionVariants(ft.name, fe.Field)
				} else if ft.kind == wkMapEntry && fe.Field == "key" && ft.keyName != "" {
					closedVars, isClosedUnion = wc.closedLiteralUnionVariantsByName(ft.keyName)
				} else if ft.kind == wkMapEntry && fe.Field == "value" && ft.name != "" {
					closedVars, isClosedUnion = wc.closedLiteralUnionVariantsByName(ft.name)
				}
			}

			if isClosedUnion {
				keyTypes[m] = wasmTypeInfo{kind: wkNum}
				kt := wc.inferExprTypeWithEnv(keyExpr, wc.curEnvTypes(), "")
				if kt.kind == wkText || (len(closedVars) > 0 && closedVars[0].kind == wkText) {
					valI64 := wc.allocLocal(wasmI64)
					if err := wc.emitExpr(c, keyExpr, wasmTypeInfo{kind: wkText}); err != nil {
						return err
					}
					c.localSet(valI64)
					idxF64 := wc.allocLocal(wasmF64)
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
					c.localGet(idxF64)
					c.op(opI64ReinterpretF64)
				} else {
					valF64 := wc.allocLocal(wasmF64)
					if err := wc.emitExpr(c, keyExpr, wasmTypeInfo{kind: wkNum}); err != nil {
						return err
					}
					c.localSet(valF64)
					idxF64 := wc.allocLocal(wasmF64)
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
					c.localGet(idxF64)
					c.op(opI64ReinterpretF64)
				}
			} else {
				kt := wc.inferExprTypeWithEnv(keyExpr, wc.curEnvTypes(), "")
				if kt.kind == wkText {
					keyTypes[m] = kt
					if err := wc.emitExpr(c, keyExpr, wasmTypeInfo{kind: wkText}); err != nil {
						return err
					}
				} else if kt.kind == wkRec || kt.kind == wkUnion {
					keyTypes[m] = kt
					if err := wc.emitExpr(c, keyExpr, kt); err != nil {
						return err
					}
					c.op(opI64ExtendI32U)
				} else {
					keyTypes[m] = wasmTypeInfo{kind: wkNum}
					if err := wc.emitExpr(c, keyExpr, wasmTypeInfo{kind: wkNum}); err != nil {
						return err
					}
					c.op(opI64ReinterpretF64)
				}
			}
			c.memOp(opI64Store, 3, 0)
		}

		c.localGet(iLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(iLocal)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)

		// Stable insertion sort on outData + keyBufs in lockstep.
		jLocal := wc.allocLocal(wasmI32)
		savedEl := wc.allocLocal(wasmI64)
		curKey := wc.allocLocal(wasmI64)
		cmpRes := wc.allocLocal(wasmI32)

		c.i32Const(1)
		c.localSet(iLocal)
		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(iLocal)
		c.localGet(nLocal)
		c.op(opI32GeS)
		c.brIf(1)

		c.localGet(outData)
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.localSet(savedEl)
		for m := 0; m < kCount; m++ {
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

		c.block(wasmBlockVoid)
		c.loop(wasmBlockVoid)
		c.localGet(jLocal)
		c.i32Const(0)
		c.op(opI32LtS)
		c.brIf(1)

		// Multi-key comparison: set cmpRes = -1 / 0 / 1 across keys 0..K-1.
		c.i32Const(0)
		c.localSet(cmpRes)
		for m := 0; m < kCount; m++ {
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
		c.brIf(1)

		// Shift element and keys from j to j+1.
		c.localGet(outData)
		c.localGet(jLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.localGet(outData)
		c.localGet(jLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.memOp(opI64Store, 3, 0)
		for m := 0; m < kCount; m++ {
			c.localGet(keyBufs[m])
			c.localGet(jLocal)
			c.i32Const(1)
			c.op(opI32Add)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.localGet(keyBufs[m])
			c.localGet(jLocal)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			c.memOp(opI64Store, 3, 0)
		}

		c.localGet(jLocal)
		c.i32Const(1)
		c.op(opI32Sub)
		c.localSet(jLocal)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)

		// Store savedEl and savedKeys at j+1.
		c.localGet(outData)
		c.localGet(jLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.localGet(savedEl)
		c.memOp(opI64Store, 3, 0)
		for m := 0; m < kCount; m++ {
			c.localGet(keyBufs[m])
			c.localGet(jLocal)
			c.i32Const(1)
			c.op(opI32Add)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.localGet(savedKeys[m])
			c.memOp(opI64Store, 3, 0)
		}

		c.localGet(iLocal)
		c.i32Const(1)
		c.op(opI32Add)
		c.localSet(iLocal)
		c.br(0)
		c.op(opEnd)
		c.op(opEnd)

		c.localGet(outList)
		return nil

	case *UnaryExpr:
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
		vt := wc.inferExprTypeWithEnv(ex.Target, wc.curEnvTypes(), "")
		if err := wc.emitExpr(c, ex.Target, vt); err != nil {
			return err
		}
		if vt.kind == wkUnion && ex.TypeName != vt.name {
			if wc.emitUnionSubTypeCheck(c, vt.name, ex.TypeName, ex.Negated) {
				return nil
			}
		}
		match := false
		switch ex.TypeName {
		case "number":
			match = vt.kind == wkNum
		case "text":
			match = vt.kind == wkText
		case "bool":
			match = vt.kind == wkCond
		case "grid":
			match = vt.kind == wkGrid
		case "sequence", "list":
			match = vt.kind == wkList
		case "set":
			match = vt.kind == wkSet
		default:
			match = vt.name == ex.TypeName
		}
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

	case *InboxExpr:
		c.i32Const(1)
		return nil

	case *CallExpr:
		return wc.emitCallExpr(c, ex)
	}
	return nil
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
	switch wt.wasmStorageType() {
	case wasmF64:
		c.op(opI64ReinterpretF64)
	case wasmI32:
		c.op(opI64ExtendI32U)
	}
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
				c.memOp(opF64Store, 3, rf.offset)
			case wasmI64:
				c.i64Const(0)
				c.memOp(opI64Store, 3, rf.offset)
			default:
				c.i32Const(0)
				c.memOp(opI32Store, 2, rf.offset)
			}
			continue
		}
		if rf.typ.kind == wkUnion {
			if ul := wc.unions[rf.typ.name]; ul != nil && len(ul.variants) > 0 {
				v0 := ul.variants[0]
				boxPtr := wc.allocLocal(wasmI32)
				c.i32Const(16)
				c.call(wc.rt.fnAlloc)
				c.localTee(boxPtr)
				c.i32Const(v0.tag)
				c.memOp(opI32Store, 2, 0)
				c.localGet(boxPtr)
				switch v0.kind {
				case wkText:
					c.i64Const(int64(wc.mod.internString(v0.lit)))
				case wkNum:
					c.f64Const(v0.num)
					c.op(opI64ReinterpretF64)
				default:
					c.i64Const(0)
				}
				c.memOp(opI64Store, 3, 8)
				c.localGet(boxPtr)
				c.memOp(opI32Store, 2, rf.offset)
				continue
			}
		}
		var valExpr Expr
		if len(rf.def.Allowed) > 0 {
			valExpr = rf.def.Allowed[0]
		} else {
			valExpr = rf.def.Default
		}
		vt := wc.inferExprTypeWithEnv(valExpr, wc.curEnvTypes(), "")
		if err := wc.emitExpr(c, valExpr, rf.typ); err != nil {
			return err
		}
		if rf.typ.wasmStorageType() == wasmI64 && vt.kind == wkNum {
			c.call(wc.rt.fnF64ToText)
		}
		switch rf.typ.wasmStorageType() {
		case wasmF64:
			c.memOp(opF64Store, 3, rf.offset)
		case wasmI64:
			c.memOp(opI64Store, 3, rf.offset)
		default:
			c.memOp(opI32Store, 2, rf.offset)
		}
	}
	c.localGet(tmp)
	return nil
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
	case "and":
		if err := wc.emitExpr(c, ex.Left, wasmTypeInfo{kind: wkCond}); err != nil {
			return err
		}
		c.ifOp(wasmI32)
		if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkCond}); err != nil {
			return err
		}
		c.op(opElse)
		c.i32Const(0)
		c.op(opEnd)
		return nil
	case "or":
		if err := wc.emitExpr(c, ex.Left, wasmTypeInfo{kind: wkCond}); err != nil {
			return err
		}
		c.ifOp(wasmI32)
		c.i32Const(1)
		c.op(opElse)
		if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkCond}); err != nil {
			return err
		}
		c.op(opEnd)
		return nil
	case "is", "is not", "is-not", "==", "!=":
		// In Ease, `x is MyRecord` / `x is not screen.frame_state` is parsed as BinaryExpr
		// where Right is a record/union type name rather than a runtime value.
		if typeName, isType := wc.exprAsTypeName(ex.Right); isType && (ex.Op == "is" || ex.Op == "is not" || ex.Op == "is-not") {
			lt := wc.inferExprTypeWithEnv(ex.Left, wc.curEnvTypes(), "")
			if err := wc.emitExpr(c, ex.Left, lt); err != nil {
				return err
			}
			if ul := wc.unions[typeName]; ul != nil && (lt.kind == wkNum || lt.kind == wkText) {
				valL := wc.allocLocal(lt.wasmStorageType())
				c.localSet(valL)
				wc.emitCheckUnionValue(c, valL, lt, typeName)
				if ex.Op != "is" {
					c.op(opI32Eqz)
				}
				return nil
			}
			if lt.kind == wkUnion && typeName != lt.name {
				if wc.emitUnionSubTypeCheck(c, lt.name, typeName, ex.Op != "is") {
					return nil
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
			return nil
		}
		lt := wc.inferExprTypeWithEnv(ex.Left, wc.curEnvTypes(), "")
		if lt.kind == wkUnion {
			if strR, isStr := ex.Right.(*StringExpr); isStr {
				if ul := wc.unions[lt.name]; ul != nil {
					for _, vr := range ul.variants {
						if vr.kind == wkText && !vr.isBase && !vr.isPattern && vr.lit == strR.Value {
							if err := wc.emitExpr(c, ex.Left, lt); err != nil {
								return err
							}
							c.memOp(opI32Load, 2, 0)
							c.i32Const(vr.tag)
							c.op(opI32Eq)
							if ex.Op != "is" && ex.Op != "==" {
								c.op(opI32Eqz)
							}
							return nil
						}
					}
				}
			}
			if numR, isNum := ex.Right.(*NumberExpr); isNum {
				if ul := wc.unions[lt.name]; ul != nil {
					for _, vr := range ul.variants {
						if vr.kind == wkNum && !vr.isBase && !vr.isRange && vr.num == numR.Value {
							if err := wc.emitExpr(c, ex.Left, lt); err != nil {
								return err
							}
							c.memOp(opI32Load, 2, 0)
							c.i32Const(vr.tag)
							c.op(opI32Eq)
							if ex.Op != "is" && ex.Op != "==" {
								c.op(opI32Eqz)
							}
							return nil
						}
					}
				}
			}
		}
		if lt.kind == wkGrid {
			if err := wc.emitExpr(c, ex.Left, lt); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Right, lt); err != nil {
				return err
			}
			switch lt.elemKind {
			case wkText:
				c.call(wc.rt.fnGridEqText)
			case wkNum:
				c.call(wc.rt.fnGridEqNum)
			default:
				c.call(wc.rt.fnGridEqRec)
			}
		} else if lt.kind == wkSet {
			if err := wc.emitExpr(c, ex.Left, lt); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Right, lt); err != nil {
				return err
			}
			c.i32Const(setElemMode(lt.elemKind))
			c.i32Const(wc.encodeRecordEqDesc(wasmTypeInfo{kind: lt.elemKind, name: lt.name}))
			c.call(wc.rt.fnSetEq)
		} else if lt.kind == wkText || lt.wasmStorageType() == wasmI64 {
			if err := wc.emitExpr(c, ex.Left, wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			c.call(wc.rt.fnStrEq)
		} else if lt.wasmStorageType() == wasmI32 {
			if err := wc.emitExpr(c, ex.Left, lt); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Right, lt); err != nil {
				return err
			}
			c.op(opI32Eq)
		} else {
			if err := wc.emitExpr(c, ex.Left, wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Right, wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			c.op(opF64Eq)
		}
		if ex.Op != "is" && ex.Op != "==" {
			c.op(opI32Eqz)
		}
		return nil
	}

	lt := wc.inferExprTypeWithEnv(ex.Left, wc.curEnvTypes(), "")
	rt := wc.inferExprTypeWithEnv(ex.Right, wc.curEnvTypes(), "")
	if (ex.Op == "+" || ex.Op == "-" || ex.Op == "*" || ex.Op == "/" || ex.Op == "%") && (lt.kind == wkGrid || rt.kind == wkGrid) {
		return wc.emitGridBinaryExpr(c, ex, lt, rt)
	}
	if (ex.Op == "+" || ex.Op == "-" || ex.Op == "*" || ex.Op == "/" || ex.Op == "%") && (lt.kind == wkList || rt.kind == wkList) {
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

	c.block(wasmBlockVoid)
	c.loop(wasmBlockVoid)
	c.localGet(iLocal)
	c.localGet(nLocal)
	c.op(opI32GeS)
	c.brIf(1)

	c.localGet(outList)
	if leftIsList {
		c.localGet(leftDataL)
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.op(opF64ReinterpretI64)
	} else {
		c.localGet(leftNumL)
	}
	if rightIsList {
		c.localGet(rightDataL)
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opI64Load, 3, 0)
		c.op(opF64ReinterpretI64)
	} else {
		c.localGet(rightNumL)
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

	c.block(wasmBlockVoid)
	c.loop(wasmBlockVoid)
	c.localGet(iLocal)
	c.localGet(totalL)
	c.op(opI32GeS)
	c.brIf(1)

	c.localGet(outData)
	c.localGet(iLocal)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)

	if leftIsGrid {
		c.localGet(leftDataL)
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opF64Load, 3, 0)
	} else {
		c.localGet(leftNumL)
	}
	if rightIsGrid {
		c.localGet(rightDataL)
		c.localGet(iLocal)
		c.i32Const(8)
		c.op(opI32Mul)
		c.op(opI32Add)
		c.memOp(opF64Load, 3, 0)
	} else {
		c.localGet(rightNumL)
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
	c.op(opI64ReinterpretF64)
	c.memOp(opI64Store, 3, 0)

	c.localGet(iLocal)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(iLocal)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)

	c.localGet(outGrid)
	return nil
}

func (wc *wasmCompiler) emitLoadCall(c *wasmCodeBuf, pathExpr Expr, isBytes bool, fallback Expr) error {
	pathL := wc.allocLocal(wasmI64)
	if err := wc.emitExpr(c, pathExpr, wasmTypeInfo{kind: wkText}); err != nil {
		return err
	}
	c.localSet(pathL)

	statusPtr := wc.allocLocal(wasmI32)
	c.i32Const(16)
	c.call(wc.rt.fnAlloc)
	c.localSet(statusPtr)

	c.localGet(pathL)
	emitUnpackPtr(c)
	c.localGet(pathL)
	emitUnpackLen(c)
	if isBytes {
		c.i32Const(1)
	} else {
		c.i32Const(0)
	}
	c.localGet(statusPtr)
	c.call(wc.rt.impLoadFile)
	resL := wc.allocLocal(wasmI64)
	c.localSet(resL)

	statusL := wc.allocLocal(wasmI32)
	c.localGet(statusPtr)
	c.memOp(opI32Load, 2, 0)
	c.localTee(statusL)
	c.i32Const(2)
	c.op(opI32Eq)
	c.ifOp(wasmBlockVoid)
	errTxt := wc.allocLocal(wasmI64)
	c.localGet(statusPtr)
	c.memOp(opI64Load, 3, 8)
	c.localTee(errTxt)
	emitUnpackPtr(c)
	c.localGet(errTxt)
	emitUnpackLen(c)
	c.call(wc.rt.impPanic)
	c.op(opUnreachable)
	c.op(opEnd)

	resWasm := wasmI64
	outType := wasmTypeInfo{kind: wkText}
	if isBytes {
		resWasm = wasmI32
		outType = wasmTypeInfo{kind: wkList, name: "number", elemKind: wkNum}
	}

	c.localGet(statusL)
	c.i32Const(0)
	c.op(opI32Ne)
	c.ifOp(resWasm)
	if fallback != nil {
		if err := wc.emitExpr(c, fallback, outType); err != nil {
			return err
		}
	} else {
		errTxt2 := wc.allocLocal(wasmI64)
		c.localGet(statusPtr)
		c.memOp(opI64Load, 3, 8)
		c.localTee(errTxt2)
		emitUnpackPtr(c)
		c.localGet(errTxt2)
		emitUnpackLen(c)
		c.call(wc.rt.impPanic)
		c.op(opUnreachable)
		if isBytes {
			c.i32Const(0)
		} else {
			c.i64Const(0)
		}
	}
	c.op(opElse)
	c.localGet(resL)
	if isBytes {
		c.op(opI32WrapI64)
	}
	c.op(opEnd)
	return nil
}

func (wc *wasmCompiler) emitSaveCall(c *wasmCodeBuf, pathExpr, dataExpr Expr, isBytes bool) error {
	pathL := wc.allocLocal(wasmI64)
	if err := wc.emitExpr(c, pathExpr, wasmTypeInfo{kind: wkText}); err != nil {
		return err
	}
	c.localSet(pathL)

	c.localGet(pathL)
	emitUnpackPtr(c)
	c.localGet(pathL)
	emitUnpackLen(c)
	if isBytes {
		if err := wc.emitExpr(c, dataExpr, wasmTypeInfo{kind: wkList, name: "number", elemKind: wkNum}); err != nil {
			return err
		}
		c.op(opI64ExtendI32U)
		c.i32Const(1)
	} else {
		if err := wc.emitExpr(c, dataExpr, wasmTypeInfo{kind: wkText}); err != nil {
			return err
		}
		c.i32Const(0)
	}
	c.call(wc.rt.impSaveFile)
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
			switch resWasmType {
			case wasmF64:
				c.op(opF64ReinterpretI64)
			case wasmI32:
				c.op(opI32WrapI64)
			}
			c.op(opEnd)
			return nil
		}
		c.localGet(gridL)
		c.localGet(xL)
		c.localGet(yL)
		c.call(wc.rt.fnGridGet)
		switch resWasmType {
		case wasmF64:
			c.op(opF64ReinterpretI64)
		case wasmI32:
			c.op(opI32WrapI64)
		}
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

		resWasmType := targetType.wasmStorageType()
		if resWasmType == 0 {
			resWasmType = wasmTypeInfo{kind: lt.elemKind, name: lt.name}.wasmStorageType()
		}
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
			switch resWasmType {
			case wasmF64:
				c.memOp(opF64Load, 3, 0)
			case wasmI64:
				c.memOp(opI64Load, 3, 0)
			default:
				c.memOp(opI32Load, 2, 0)
			}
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
		switch resWasmType {
		case wasmF64:
			c.memOp(opF64Load, 3, 0)
		case wasmI64:
			c.memOp(opI64Load, 3, 0)
		default:
			c.memOp(opI32Load, 2, 0)
		}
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
		c.localGet(idxLocal)
		c.localGet(idxLocal)
		c.op(opF64Trunc)
		c.op(opF64Ne)
		c.ifOp(wasmBlockVoid)
		wc.rt.emitPanicConst(c, "Index must be an integer")
		c.op(opEnd)
	}

	resWasmType := targetType.wasmStorageType()
	if resWasmType == 0 {
		resWasmType = wasmTypeInfo{kind: lt.elemKind, name: lt.name}.wasmStorageType()
	}
	if hasFallback {
		c.localGet(lenLocal)
		c.i32Const(0)
		c.op(opI32LeS)
		c.localGet(idxLocal)
		c.f64Const(1)
		c.op(opF64Lt)
		c.op(opI32Or)
		c.localGet(idxLocal)
		c.localGet(lenLocal)
		c.op(opF64ConvertI32S)
		c.op(opF64Gt)
		c.op(opI32Or)
		c.ifOp(resWasmType)
		if err := emitMiss(resWasmType); err != nil {
			return err
		}
		c.op(opElse)
		c.localGet(seqLocal)
		c.localGet(idxLocal)
		c.call(wc.rt.fnListGet)
		switch resWasmType {
		case wasmF64:
			c.op(opF64ReinterpretI64)
		case wasmI32:
			c.op(opI32WrapI64)
		}
		c.op(opEnd)
		return nil
	}
	c.localGet(seqLocal)
	c.localGet(idxLocal)
	c.call(wc.rt.fnListGet)
	switch resWasmType {
	case wasmF64:
		c.op(opF64ReinterpretI64)
	case wasmI32:
		c.op(opI32WrapI64)
	}
	return nil
}

func (wc *wasmCompiler) emitCallExpr(c *wasmCodeBuf, ex *CallExpr) error {
	if ex.Module == "screen" {
		switch ex.Callee {
		case "open":
			if len(ex.Args) >= 1 {
				if err := wc.emitOpenScreenFromExpr(c, ex.Args[0]); err != nil {
					return err
				}
			}
			return nil
		case "present":
			if len(ex.Args) >= 1 {
				c.globalGet(wc.screenOpenedGlob)
				c.op(opI32Eqz)
				c.ifOp(wasmBlockVoid)
				if err := wc.emitOpenScreenFromExpr(c, ex.Args[0]); err != nil {
					return err
				}
				c.op(opEnd)
			}
			if len(ex.Args) >= 2 {
				if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkRec, name: "screen.scene"}); err != nil {
					return err
				}
				c.call(wc.rt.fnPresentScene)
			}
			c.i64Const(int64(wc.mod.internString("{}")))
			return nil
		case "clear":
			if len(ex.Args) >= 1 {
				c.globalGet(wc.screenOpenedGlob)
				c.op(opI32Eqz)
				c.ifOp(wasmBlockVoid)
				if err := wc.emitOpenScreenFromExpr(c, ex.Args[0]); err != nil {
					return err
				}
				c.op(opEnd)
			}
			if len(ex.Args) >= 2 {
				bgTmp := wc.allocLocal(wasmI64)
				if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
					return err
				}
				c.localTee(bgTmp)
				emitUnpackPtr(c)
				c.localGet(bgTmp)
				emitUnpackLen(c)
				c.call(wc.rt.impClearScreen)
			}
			return nil
		case "draw":
			if len(ex.Args) >= 1 {
				c.globalGet(wc.screenOpenedGlob)
				c.op(opI32Eqz)
				c.ifOp(wasmBlockVoid)
				if err := wc.emitOpenScreenFromExpr(c, ex.Args[0]); err != nil {
					return err
				}
				c.op(opEnd)
			}
			if len(ex.Args) >= 2 {
				dt := wc.inferExprTypeWithEnv(ex.Args[1], wc.curEnvTypes(), "")
				if dt.kind == wkList {
					listLocal := wc.allocLocal(wasmI32)
					nLocal := wc.allocLocal(wasmI32)
					dataLocal := wc.allocLocal(wasmI32)
					iLocal := wc.allocLocal(wasmI32)
					elLocal := wc.allocLocal(wasmI32)
					if err := wc.emitExpr(c, ex.Args[1], dt); err != nil {
						return err
					}
					c.localTee(listLocal)
					c.memOp(opI32Load, 2, 4)
					c.localSet(nLocal)
					c.localGet(listLocal)
					c.memOp(opI32Load, 2, 0)
					c.localSet(dataLocal)
					c.i32Const(0)
					c.localSet(iLocal)
					c.block(wasmBlockVoid)
					c.loop(wasmBlockVoid)
					c.localGet(iLocal)
					c.localGet(nLocal)
					c.op(opI32GeS)
					c.brIf(1)
					c.localGet(dataLocal)
					c.localGet(iLocal)
					c.i32Const(8)
					c.op(opI32Mul)
					c.op(opI32Add)
					c.memOp(opI32Load, 2, 0)
					c.localSet(elLocal)
					wc.emitDrawShapeItem(c, elLocal, wasmTypeInfo{kind: dt.elemKind, name: dt.name})
					c.localGet(iLocal)
					c.i32Const(1)
					c.op(opI32Add)
					c.localSet(iLocal)
					c.br(0)
					c.op(opEnd)
					c.op(opEnd)
				} else {
					itemLocal := wc.allocLocal(wasmI32)
					if err := wc.emitExpr(c, ex.Args[1], dt); err != nil {
						return err
					}
					c.localSet(itemLocal)
					wc.emitDrawShapeItem(c, itemLocal, dt)
				}
			}
			return nil
		case "show":
			if len(ex.Args) >= 1 {
				c.globalGet(wc.screenOpenedGlob)
				c.op(opI32Eqz)
				c.ifOp(wasmBlockVoid)
				if err := wc.emitOpenScreenFromExpr(c, ex.Args[0]); err != nil {
					return err
				}
				c.op(opEnd)
			}
			wc.emitBuildFrameStateFromBuf(c)
			return nil
		}
	}
	if ex.Module == "system" {
		switch ex.Callee {
		case "exit":
			at := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if at.kind == wkNum {
				if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
					return err
				}
				c.call(wc.rt.impSysExitCode)
			} else {
				msgL := wc.allocLocal(wasmI64)
				if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
					return err
				}
				c.localTee(msgL)
				emitUnpackPtr(c)
				c.localGet(msgL)
				emitUnpackLen(c)
				c.call(wc.rt.impSysExitMsg)
			}
			c.op(opUnreachable)
			return nil
		case "run":
			cmdL := wc.allocLocal(wasmI32)
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkRec, name: "system.command"}); err != nil {
				return err
			}
			c.localSet(cmdL)
			repL := wc.allocLocal(wasmI32)
			c.i32Const(24)
			c.call(wc.rt.fnAlloc)
			c.localTee(repL)
			c.localGet(cmdL)
			c.localGet(repL)
			c.call(wc.rt.impSysRun)
			return nil
		case "remove":
			pL := wc.allocLocal(wasmI64)
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			c.localTee(pL)
			emitUnpackPtr(c)
			c.localGet(pL)
			emitUnpackLen(c)
			c.call(wc.rt.impSysRemove)
			return nil
		}
	}
	if ex.Module == "random" {
		switch ex.Callee {
		case "roll":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			c.op(opI64TruncF64S)
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			c.op(opI64TruncF64S)
			c.call(wc.rt.impRandomInt)
			c.op(opF64ConvertI64S)
			return nil
		case "pick":
			lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			listTmp := wc.allocLocal(wasmI32)
			if err := wc.emitExpr(c, ex.Args[0], lt); err != nil {
				return err
			}
			c.localTee(listTmp)
			c.i64Const(1)
			c.localGet(listTmp)
			c.memOp(opI32Load, 2, 4)
			c.op(opI64ExtendI32U)
			c.call(wc.rt.impRandomInt)
			c.op(opF64ConvertI64S)
			c.call(wc.rt.fnListGet)
			if lt.elemKind == wkNum {
				c.op(opF64ReinterpretI64)
			} else if lt.elemKind != wkText {
				c.op(opI32WrapI64)
			}
			return nil
		case "shuffle":
			lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			return wc.emitExpr(c, ex.Args[0], lt)
		}
	}
	if ex.Module == "synth" {
		switch ex.Callee {
		case "stop":
			c.call(wc.rt.impStopMelody)
			return nil
		case "play":
			if len(ex.Args) >= 1 {
				lay := wc.records["synth.melody"]
				if lay == nil {
					return nil
				}
				melTmp := wc.allocLocal(wasmI32)
				if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkRec, name: "synth.melody"}); err != nil {
					return err
				}
				c.localSet(melTmp)

				// notes listPtr (i32)
				c.localGet(melTmp)
				c.memOp(opI32Load, 2, lay.byName["notes"].offset)
				// bpm (f64)
				c.localGet(melTmp)
				c.memOp(opF64Load, 3, lay.byName["bpm"].offset)
				// wave ptr (i32), wave len (i32)
				waveTmp := wc.allocLocal(wasmI64)
				c.localGet(melTmp)
				c.memOp(opI64Load, 3, lay.byName["wave"].offset)
				c.localTee(waveTmp)
				emitUnpackPtr(c)
				c.localGet(waveTmp)
				emitUnpackLen(c)
				// volume (f64)
				c.localGet(melTmp)
				c.memOp(opF64Load, 3, lay.byName["volume"].offset)
				// isForever (i32)
				c.localGet(melTmp)
				c.memOp(opI64Load, 3, lay.byName["repeat"].offset)
				c.i64Const(int64(wc.mod.internString("forever")))
				c.call(wc.rt.fnStrEq)
				c.call(wc.rt.impPlayMelody)
			}
			return nil
		}
	}

	if ex.Module == "" {
		switch ex.Callee {
		case "abs", "floor", "round":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			switch ex.Callee {
			case "abs":
				c.op(opF64Abs)
			case "floor":
				c.op(opF64Floor)
			case "round":
				c.op(opF64Nearest)
			}
			return nil
		case "min", "max":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			if ex.Callee == "min" {
				c.op(opF64Min)
			} else {
				c.op(opF64Max)
			}
			return nil
		case "ask":
			pL := wc.allocLocal(wasmI64)
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			c.localTee(pL)
			emitUnpackPtr(c)
			c.localGet(pL)
			emitUnpackLen(c)
			c.call(wc.rt.impAsk)
			return nil
		case "load":
			return wc.emitLoadCall(c, ex.Args[0], false, nil)
		case "save":
			return wc.emitSaveCall(c, ex.Args[0], ex.Args[1], false)
		case "insert", "update":
			mt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			kT := wasmTypeInfo{kind: mt.keyKind, name: mt.keyName}
			if kT.kind == wkVoid {
				kT = wasmTypeInfo{kind: wkText}
			}
			vT := wasmTypeInfo{kind: mt.elemKind, name: mt.name}
			if vT.kind == wkVoid {
				vT = wasmTypeInfo{kind: wkText}
			}
			isTextKey := int32(0)
			if kT.kind == wkText {
				isTextKey = 1
			}
			if err := wc.emitExpr(c, ex.Args[0], mt); err != nil {
				return err
			}
			if err := wc.emitExprAsI64(c, ex.Args[1], kT); err != nil {
				return err
			}
			if err := wc.emitExprAsI64(c, ex.Args[2], vT); err != nil {
				return err
			}
			c.i32Const(isTextKey)
			if ex.Callee == "insert" {
				c.call(wc.rt.fnMapInsert)
			} else {
				c.call(wc.rt.fnMapUpdate)
			}
			return nil
		case "include":
			st := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			eT := wasmTypeInfo{kind: st.elemKind, name: st.name}
			if eT.kind == wkVoid {
				eT = wc.inferExprTypeWithEnv(ex.Args[1], wc.curEnvTypes(), "")
			}
			if err := wc.emitExpr(c, ex.Args[0], st); err != nil {
				return err
			}
			if err := wc.emitExprAsI64(c, ex.Args[1], eT); err != nil {
				return err
			}
			c.i32Const(setElemMode(eT.kind))
			c.i32Const(wc.encodeRecordEqDesc(eT))
			c.call(wc.rt.fnSetInclude)
			return nil
		case "exclude":
			mt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if mt.kind == wkSet {
				eT := wasmTypeInfo{kind: mt.elemKind, name: mt.name}
				if eT.kind == wkVoid {
					eT = wc.inferExprTypeWithEnv(ex.Args[1], wc.curEnvTypes(), "")
				}
				if err := wc.emitExpr(c, ex.Args[0], mt); err != nil {
					return err
				}
				if err := wc.emitExprAsI64(c, ex.Args[1], eT); err != nil {
					return err
				}
				c.i32Const(setElemMode(eT.kind))
				c.i32Const(wc.encodeRecordEqDesc(eT))
				c.call(wc.rt.fnSetExclude)
				return nil
			}
			kT := wasmTypeInfo{kind: mt.keyKind, name: mt.keyName}
			if kT.kind == wkVoid {
				kT = wasmTypeInfo{kind: wkText}
			}
			isTextKey := int32(0)
			if kT.kind == wkText {
				isTextKey = 1
			}
			if err := wc.emitExpr(c, ex.Args[0], mt); err != nil {
				return err
			}
			if err := wc.emitExprAsI64(c, ex.Args[1], kT); err != nil {
				return err
			}
			c.i32Const(isTextKey)
			c.call(wc.rt.fnMapExclude)
			return nil
		case "merge":
			mt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if mt.kind == wkSet {
				if err := wc.emitExpr(c, ex.Args[0], mt); err != nil {
					return err
				}
				if err := wc.emitExpr(c, ex.Args[1], mt); err != nil {
					return err
				}
				c.i32Const(setElemMode(mt.elemKind))
				c.i32Const(wc.encodeRecordEqDesc(wasmTypeInfo{kind: mt.elemKind, name: mt.name}))
				c.call(wc.rt.fnSetMerge)
				return nil
			}
			isTextKey := int32(0)
			if mt.keyKind == wkText || mt.keyKind == wkVoid {
				isTextKey = 1
			}
			if err := wc.emitExpr(c, ex.Args[0], mt); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], mt); err != nil {
				return err
			}
			c.i32Const(isTextKey)
			c.call(wc.rt.fnMapMerge)
			return nil
		case "keys":
			mt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if err := wc.emitExpr(c, ex.Args[0], mt); err != nil {
				return err
			}
			c.memOp(opI32Load, 2, 0)
			return nil
		case "size":
			at := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if err := wc.emitExpr(c, ex.Args[0], at); err != nil {
				return err
			}
			if at.kind == wkText {
				c.call(wc.rt.fnUtf8RuneLen)
				c.op(opF64ConvertI32U)
			} else if at.kind == wkGrid {
				c.call(wc.rt.fnGridSize)
			} else if at.kind == wkMap {
				c.memOp(opI32Load, 2, 0)
				c.call(wc.rt.fnListLen)
			} else {
				c.call(wc.rt.fnListLen)
			}
			return nil
		case "count":
			lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if lt.kind == wkGrid {
				if err := wc.emitExpr(c, ex.Args[0], lt); err != nil {
					return err
				}
				if lt.elemKind == wkText {
					if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
						return err
					}
					c.call(wc.rt.fnGridCountText)
				} else {
					if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
						return err
					}
					c.call(wc.rt.fnGridCountNum)
				}
				return nil
			}
			srcL := wc.allocLocal(wasmI32)
			if err := wc.emitExpr(c, ex.Args[0], lt); err != nil {
				return err
			}
			c.localTee(srcL)
			c.memOp(opI32Load, 2, 4)
			nL := wc.allocLocal(wasmI32)
			c.localSet(nL)
			c.localGet(srcL)
			c.memOp(opI32Load, 2, 0)
			dL := wc.allocLocal(wasmI32)
			c.localSet(dL)
			isText := lt.elemKind == wkText
			var needleNumL, needleTxtL uint32
			if isText {
				needleTxtL = wc.allocLocal(wasmI64)
				if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
					return err
				}
				c.localSet(needleTxtL)
			} else {
				needleNumL = wc.allocLocal(wasmF64)
				if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
					return err
				}
				c.localSet(needleNumL)
			}
			iL := wc.allocLocal(wasmI32)
			hitsL := wc.allocLocal(wasmI32)
			c.i32Const(0)
			c.localSet(iL)
			c.i32Const(0)
			c.localSet(hitsL)
			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(nL)
			c.op(opI32GeS)
			c.brIf(1)
			c.localGet(dL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			if isText {
				c.localGet(needleTxtL)
				c.call(wc.rt.fnStrEq)
			} else {
				c.op(opF64ReinterpretI64)
				c.localGet(needleNumL)
				c.op(opF64Eq)
			}
			c.ifOp(wasmBlockVoid)
			c.localGet(hitsL)
			c.i32Const(1)
			c.op(opI32Add)
			c.localSet(hitsL)
			c.op(opEnd)
			c.localGet(iL)
			c.i32Const(1)
			c.op(opI32Add)
			c.localSet(iL)
			c.br(0)
			c.op(opEnd)
			c.op(opEnd)
			c.localGet(hitsL)
			c.op(opF64ConvertI32S)
			return nil
		case "range":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			c.call(wc.rt.fnListRange)
			return nil
		case "concat":
			lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if err := wc.emitExpr(c, ex.Args[0], lt); err != nil {
				return err
			}
			argT := wc.inferExprTypeWithEnv(ex.Args[1], wc.curEnvTypes(), "")
			outL := wc.allocLocal(wasmI32)
			srcL := wc.allocLocal(wasmI32)
			nL := wc.allocLocal(wasmI32)
			dL := wc.allocLocal(wasmI32)
			iL := wc.allocLocal(wasmI32)
			c.localSet(outL)
			if err := wc.emitExpr(c, ex.Args[1], argT); err != nil {
				return err
			}
			c.localTee(srcL)
			c.memOp(opI32Load, 2, 4)
			c.localSet(nL)
			c.localGet(srcL)
			c.memOp(opI32Load, 2, 0)
			c.localSet(dL)
			c.i32Const(0)
			c.localSet(iL)
			c.block(wasmBlockVoid)
			c.loop(wasmBlockVoid)
			c.localGet(iL)
			c.localGet(nL)
			c.op(opI32GeS)
			c.brIf(1)
			c.localGet(outL)
			c.localGet(dL)
			c.localGet(iL)
			c.i32Const(8)
			c.op(opI32Mul)
			c.op(opI32Add)
			c.memOp(opI64Load, 3, 0)
			c.call(wc.rt.fnListPush)
			c.localSet(outL)
			c.localGet(iL)
			c.i32Const(1)
			c.op(opI32Add)
			c.localSet(iL)
			c.br(0)
			c.op(opEnd)
			c.op(opEnd)
			c.localGet(outL)
			return nil
		case "append":
			lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if err := wc.emitExpr(c, ex.Args[0], lt); err != nil {
				return err
			}
			argT := wc.inferExprTypeWithEnv(ex.Args[1], wc.curEnvTypes(), "")
			// Handle union element wrapping when appending a concrete shape record into sequence<screen.shape>
			if lt.name == "screen.shape" && argT.kind == wkRec {
				if ul := wc.unions["screen.shape"]; ul != nil {
					var tag int32 = 1
					for _, vr := range ul.variants {
						if vr.name == argT.name || strings.HasSuffix(argT.name, "."+vr.name) {
							tag = vr.tag
							break
						}
					}
					recTmp := wc.allocLocal(wasmI32)
					if err := wc.emitExpr(c, ex.Args[1], argT); err != nil {
						return err
					}
					c.localSet(recTmp)
					uTmp := wc.allocLocal(wasmI32)
					c.i32Const(16)
					c.call(wc.rt.fnAlloc)
					c.localTee(uTmp)
					c.i32Const(tag)
					c.memOp(opI32Store, 2, 0)
					c.localGet(uTmp)
					c.localGet(recTmp)
					c.memOp(opI32Store, 2, 8)
					c.localGet(uTmp)
					c.op(opI64ExtendI32U)
					c.call(wc.rt.fnListPush)
					return nil
				}
			}
			if err := wc.emitExprAsI64(c, ex.Args[1], argT); err != nil {
				return err
			}
			c.call(wc.rt.fnListPush)
			return nil
		case "sum":
			at := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if at.kind == wkGrid {
				if err := wc.emitExpr(c, ex.Args[0], at); err != nil {
					return err
				}
				c.call(wc.rt.fnGridSum)
				return nil
			}
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, elemKind: wkNum}); err != nil {
				return err
			}
			c.call(wc.rt.fnListSum)
			return nil
		case "avg":
			at := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if at.kind == wkGrid {
				if err := wc.emitExpr(c, ex.Args[0], at); err != nil {
					return err
				}
				c.call(wc.rt.fnGridAvg)
				return nil
			}
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, elemKind: wkNum}); err != nil {
				return err
			}
			c.call(wc.rt.fnListAvg)
			return nil
		case "sort":
			lt := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if err := wc.emitExpr(c, ex.Args[0], lt); err != nil {
				return err
			}
			if lt.elemKind == wkText {
				c.call(wc.rt.fnListSortText)
			} else {
				c.call(wc.rt.fnListSortNum)
			}
			return nil
		case "slice":
			at := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if err := wc.emitExpr(c, ex.Args[0], at); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[2], wasmTypeInfo{kind: wkNum}); err != nil {
				return err
			}
			if at.kind == wkText {
				c.call(wc.rt.fnStrSlice)
			} else {
				c.call(wc.rt.fnListSlice)
			}
			return nil
		case "trim", "upper", "lower":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			switch ex.Callee {
			case "trim":
				c.call(wc.rt.fnStrTrim)
			case "upper":
				c.call(wc.rt.fnStrUpper)
			case "lower":
				c.call(wc.rt.fnStrLower)
			}
			return nil
		case "contains":
			cType := wc.inferExprTypeWithEnv(ex.Args[0], wc.curEnvTypes(), "")
			if cType.kind == wkMap {
				kT := wasmTypeInfo{kind: cType.keyKind, name: cType.keyName}
				if kT.kind == wkVoid {
					kT = wasmTypeInfo{kind: wkText}
				}
				isTextKey := int32(0)
				if kT.kind == wkText {
					isTextKey = 1
				}
				if err := wc.emitExpr(c, ex.Args[0], cType); err != nil {
					return err
				}
				if err := wc.emitExprAsI64(c, ex.Args[1], kT); err != nil {
					return err
				}
				c.i32Const(isTextKey)
				c.call(wc.rt.fnMapFindIdx)
				c.i32Const(0)
				c.op(opI32GeS)
				return nil
			}
			if cType.kind == wkGrid {
				if err := wc.emitExpr(c, ex.Args[0], cType); err != nil {
					return err
				}
				if cType.elemKind == wkText {
					if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
						return err
					}
					c.call(wc.rt.fnGridContainsText)
				} else {
					if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
						return err
					}
					c.call(wc.rt.fnGridContainsNum)
				}
				return nil
			}
			if cType.kind == wkList || cType.kind == wkSet {
				if cType.kind == wkSet {
					eT := wasmTypeInfo{kind: cType.elemKind, name: cType.name}
					if eT.kind == wkVoid {
						eT = wc.inferExprTypeWithEnv(ex.Args[1], wc.curEnvTypes(), "")
					}
					if err := wc.emitExpr(c, ex.Args[0], cType); err != nil {
						return err
					}
					if err := wc.emitExprAsI64(c, ex.Args[1], eT); err != nil {
						return err
					}
					c.i32Const(setElemMode(eT.kind))
					c.i32Const(wc.encodeRecordEqDesc(eT))
					c.call(wc.rt.fnSetFindIdx)
					c.i32Const(0)
					c.op(opI32GeS)
					return nil
				}
				if err := wc.emitExpr(c, ex.Args[0], cType); err != nil {
					return err
				}
				if cType.elemKind == wkText {
					if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
						return err
					}
					c.call(wc.rt.fnListContainsText)
				} else {
					if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkNum}); err != nil {
						return err
					}
					c.call(wc.rt.fnListContainsNum)
				}
				return nil
			}
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			c.call(wc.rt.fnStrContains)
			return nil
		case "split":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			c.call(wc.rt.fnStrSplit)
			return nil
		case "join":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkList, elemKind: wkText}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			c.call(wc.rt.fnStrJoin)
			return nil
		case "replace":
			if err := wc.emitExpr(c, ex.Args[0], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[1], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			if err := wc.emitExpr(c, ex.Args[2], wasmTypeInfo{kind: wkText}); err != nil {
				return err
			}
			c.call(wc.rt.fnStrReplace)
			return nil
		case "close":
			if wc.hasScreenLoop {
				c.i32Const(0)
				c.globalSet(wc.activeGlobal)
			}
			return nil
		}
	}

	key := ex.Callee
	if ex.Module != "" {
		key = ex.Module + ":" + ex.Callee
	}
	fi := wc.funcs[key]
	if fi == nil && wc.curFn != nil && wc.curFn.modAlias != "" && ex.Module == "" {
		fi = wc.funcs[wc.curFn.modAlias+":"+ex.Callee]
	}
	if fi == nil {
		return fmt.Errorf("wasm: unsupported or unknown function %q", key)
	}
	for i, arg := range ex.Args {
		pt := wasmTypeInfo{kind: wkNum}
		if i < len(fi.paramTypes) {
			pt = fi.paramTypes[i]
		}
		if err := wc.emitExpr(c, arg, pt); err != nil {
			return err
		}
	}
	c.call(fi.fnIdx)
	return nil
}
