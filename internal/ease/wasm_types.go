package ease

import "strings"

func wasmElemName(t wasmTypeInfo) string {
	switch t.kind {
	case wkNum:
		return "number"
	case wkText:
		return "text"
	default:
		return t.name
	}
}

func (wc *wasmCompiler) inferIdentTypeWithEnv(ex *IdentExpr, env map[string]wasmTypeInfo, modPrefix string) wasmTypeInfo {
	if ex.Name == "number" {
		return wasmTypeInfo{kind: wkNum}
	}
	if ex.Name == "text" {
		return wasmTypeInfo{kind: wkText}
	}
	if env != nil {
		if t, ok := env[ex.Name]; ok {
			return t
		}
	}
	if g, ok := wc.globals[ex.Name]; ok {
		return g.typ
	}
	if modPrefix != "" && wc.records[modPrefix+"."+ex.Name] != nil {
		return wasmTypeInfo{kind: wkRec, name: modPrefix + "." + ex.Name}
	}
	if wc.records[ex.Name] != nil {
		return wasmTypeInfo{kind: wkRec, name: ex.Name}
	}
	if modPrefix != "" && wc.unions[modPrefix+"."+ex.Name] != nil {
		return wasmTypeInfo{kind: wkUnion, name: modPrefix + "." + ex.Name}
	}
	if wc.unions[ex.Name] != nil {
		return wasmTypeInfo{kind: wkUnion, name: ex.Name}
	}
	if fi := wc.funcs[ex.Name]; fi != nil && len(fi.decl.Params) == 0 {
		return fi.retType
	}
	return wasmTypeInfo{kind: wkVoid}
}

func (wc *wasmCompiler) inferModuleConstType(modName, field string) (wasmTypeInfo, bool) {
	modProg := wc.modules[modName]
	if modProg == nil {
		return wasmTypeInfo{}, false
	}
	for _, st := range modProg.Body {
		if cs, ok := st.(*ConstDeclStmt); ok && cs.Name == field {
			return wc.inferExprTypeWithEnv(cs.Value, nil, modName), true
		}
	}
	return wasmTypeInfo{}, false
}

func (wc *wasmCompiler) inferFieldTypeWithEnv(ex *FieldExpr, env map[string]wasmTypeInfo, modPrefix string) wasmTypeInfo {
	if id, ok := ex.Target.(*IdentExpr); ok {
		if id.Name == "it" {
			if ex.Field == "index" {
				return wasmTypeInfo{kind: wkNum}
			}
			if ft, has := env["it."+ex.Field]; has {
				return ft
			}
		}
		if wc.modules[id.Name] != nil {
			if id.Name == "system" {
				switch ex.Field {
				case "ok":
					return wasmTypeInfo{kind: wkNum}
				case "arguments":
					return wasmTypeInfo{kind: wkList, name: "text", elemKind: wkText}
				case "environment":
					return wasmTypeInfo{kind: wkMap, name: "text", elemKind: wkText, keyKind: wkText, keyName: "text"}
				}
			}
			qual := id.Name + "." + ex.Field
			if wc.records[qual] != nil {
				return wasmTypeInfo{kind: wkRec, name: qual}
			}
			if wc.unions[qual] != nil {
				return wasmTypeInfo{kind: wkUnion, name: qual}
			}
			if ct, ok := wc.inferModuleConstType(id.Name, ex.Field); ok {
				return ct
			}
		}
	}
	t := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
	if t.kind == wkRec {
		if lay := wc.records[t.name]; lay != nil {
			if rf, ok := lay.byName[ex.Field]; ok {
				return rf.typ
			}
		}
	}
	if t.kind == wkGrid && (ex.Field == "x" || ex.Field == "y") {
		return wasmTypeInfo{kind: wkNum}
	}
	if t.kind == wkGridCell {
		switch ex.Field {
		case "x", "y":
			return wasmTypeInfo{kind: wkNum}
		case "value":
			innerName := t.name
			if strings.HasPrefix(innerName, "grid_cell<") && strings.HasSuffix(innerName, ">") {
				innerName = innerName[10 : len(innerName)-1]
			}
			return wasmTypeInfo{kind: wc.typeKindForName(innerName), name: innerName}
		}
	}
	if t.kind == wkMapEntry {
		switch ex.Field {
		case "key":
			return wasmTypeInfo{kind: t.keyKind, name: t.keyName}
		case "value":
			return wasmTypeInfo{kind: t.elemKind, name: t.name}
		}
	}
	return wasmTypeInfo{kind: wkVoid}
}

func (wc *wasmCompiler) inferGridTypeWithEnv(ex *GridExpr, env map[string]wasmTypeInfo, modPrefix string) wasmTypeInfo {
	elemName := ex.ElemType
	if elemName == "" && ex.FillExpr != nil {
		elemName = wasmElemName(wc.inferExprTypeWithEnv(ex.FillExpr, env, modPrefix))
	}
	if elemName == "" && len(ex.Rows) > 0 && len(ex.Rows[0]) > 0 {
		elemName = wasmElemName(wc.inferExprTypeWithEnv(ex.Rows[0][0], env, modPrefix))
	}
	return wasmTypeInfo{kind: wkGrid, name: elemName, elemKind: wc.typeKindForName(elemName)}
}

func (wc *wasmCompiler) inferLookupTypeWithEnv(ex *LookupExpr, env map[string]wasmTypeInfo, modPrefix string) wasmTypeInfo {
	lt := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
	if lt.kind == wkList || lt.kind == wkGrid || lt.kind == wkMap {
		if lt.kind == wkList && lt.elemKind == wkMapEntry {
			return wc.listElemWasmType(lt)
		}
		return wasmTypeInfo{kind: lt.elemKind, name: lt.name}
	}
	if lt.kind == wkText {
		return wasmTypeInfo{kind: wkText}
	}
	if ex.Fallback != nil {
		return wc.inferExprTypeWithEnv(ex.Fallback, env, modPrefix)
	}
	return wasmTypeInfo{kind: wkVoid}
}

func (wc *wasmCompiler) inferCastTypeWithEnv(ex *CastExpr, env map[string]wasmTypeInfo, modPrefix string) wasmTypeInfo {
	if call, isCall := ex.Target.(*CallExpr); isCall && wc.resolveStdModuleName(call.Module) == "system" && call.Callee == "save" {
		return wasmTypeInfo{kind: wkVoid}
	}
	switch ex.TypeName {
	case "number":
		vt := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
		if vt.kind == wkList {
			return wasmTypeInfo{kind: wkList, name: "number", elemKind: wkNum}
		}
		return wasmTypeInfo{kind: wkNum}
	case "bytes":
		return wasmTypeInfo{kind: wkList, name: "number", elemKind: wkNum}
	case "text":
		vt := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
		if vt.kind == wkList {
			return wasmTypeInfo{kind: wkList, name: "text", elemKind: wkText}
		}
		return wasmTypeInfo{kind: wkText}
	case "json":
		return wasmTypeInfo{kind: wkText}
	case "set":
		vt := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
		return wasmTypeInfo{kind: wkSet, name: vt.name, elemKind: vt.elemKind}
	case "grid":
		vt := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
		return wasmTypeInfo{kind: wkGrid, name: vt.name, elemKind: vt.elemKind}
	case "sequence":
		vt := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
		return wasmTypeInfo{kind: wkList, name: vt.name, elemKind: vt.elemKind}
	}
	if wc.records[ex.TypeName] != nil {
		return wasmTypeInfo{kind: wkRec, name: ex.TypeName}
	}
	if wc.unions[ex.TypeName] != nil {
		vt := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
		ut := wc.unionWasmType(ex.TypeName)
		if vt.kind == wkList {
			return wasmTypeInfo{kind: wkList, name: ex.TypeName, elemKind: ut.kind}
		}
		return ut
	}
	return wasmTypeInfo{kind: wkVoid}
}

func (wc *wasmCompiler) inferBinaryTypeWithEnv(ex *BinaryExpr, env map[string]wasmTypeInfo, modPrefix string) wasmTypeInfo {
	switch ex.Op {
	case ">", "<", ">=", "<=", "is", "is not", "is-not", "and", "or":
		return wasmTypeInfo{kind: wkCond}
	case "+", "-", "*", "/", "%":
		lt := wc.inferExprTypeWithEnv(ex.Left, env, modPrefix)
		rt := wc.inferExprTypeWithEnv(ex.Right, env, modPrefix)
		if lt.kind == wkGrid || rt.kind == wkGrid {
			if lt.kind == wkGrid {
				return lt
			}
			return rt
		}
		if lt.kind == wkList || rt.kind == wkList {
			return wasmTypeInfo{kind: wkList, name: "number", elemKind: wkNum}
		}
		if ex.Op == "+" && lt.kind == wkText {
			return wasmTypeInfo{kind: wkText}
		}
		return wasmTypeInfo{kind: wkNum}
	default:
		return wasmTypeInfo{kind: wkNum}
	}
}

func (wc *wasmCompiler) inferProjectTypeWithEnv(ex *ProjectExpr, env map[string]wasmTypeInfo, modPrefix string) wasmTypeInfo {
	lt := wc.inferExprTypeWithEnv(ex.Source, env, modPrefix)
	if lt.kind == wkMap {
		projEnv := cloneTypeEnv(env, 2)
		projEnv["it"] = wasmTypeInfo{kind: wkMapEntry, name: lt.name, elemKind: lt.elemKind, keyKind: lt.keyKind, keyName: lt.keyName}
		projEnv["it.index"] = wasmTypeInfo{kind: wkNum}
		bt := wc.inferExprTypeWithEnv(ex.Body, projEnv, modPrefix)
		if bt.kind == wkVoid {
			bt.kind = wkNum
		}
		return wasmTypeInfo{kind: wkList, name: bt.name, elemKind: bt.kind}
	}
	if lt.kind == wkGrid {
		projEnv := cloneTypeEnv(env, 2)
		projEnv["it"] = wasmTypeInfo{kind: wkGridCell, name: "grid_cell<" + lt.name + ">"}
		projEnv["it.index"] = wasmTypeInfo{kind: wkNum}
		bt := wc.inferExprTypeWithEnv(ex.Body, projEnv, modPrefix)
		if bt.kind == wkVoid {
			bt.kind = wkNum
		}
		return wasmTypeInfo{kind: wkGrid, name: wasmElemName(bt), elemKind: bt.kind}
	}
	srcElem := wc.listElemWasmType(lt)
	if lt.elemKind == wkList && strings.HasPrefix(lt.name, "list<") && strings.HasSuffix(lt.name, ">") {
		inner := lt.name[5 : len(lt.name)-1]
		srcElem = wasmTypeInfo{kind: wkList, name: inner, elemKind: wc.typeKindForName(inner)}
	}
	projEnv := cloneTypeEnv(env, 2)
	projEnv["it"] = srcElem
	projEnv["it.index"] = wasmTypeInfo{kind: wkNum}
	bt := wc.inferExprTypeWithEnv(ex.Body, projEnv, modPrefix)
	if bt.kind == wkVoid {
		bt.kind = wkNum
	}
	outName := bt.name
	if bt.kind == wkList {
		outName = "list<" + bt.name + ">"
	}
	return wasmTypeInfo{kind: wkList, name: outName, elemKind: bt.kind}
}

func (wc *wasmCompiler) inferSwarmLoopTypeWithEnv(ex *SwarmLoopExpr, env map[string]wasmTypeInfo, modPrefix string) wasmTypeInfo {
	lt := wc.inferExprTypeWithEnv(ex.Iterable, env, modPrefix)
	swarmEnv := cloneTypeEnv(env, 4)
	if lt.kind == wkGrid {
		swarmEnv["it.x"] = wasmTypeInfo{kind: wkNum}
		swarmEnv["it.y"] = wasmTypeInfo{kind: wkNum}
		swarmEnv["it.value"] = wasmTypeInfo{kind: lt.elemKind, name: lt.name}
		swarmEnv["it.index"] = wasmTypeInfo{kind: wkNum}
	} else {
		elemT := wc.listElemWasmType(lt)
		swarmEnv["it"] = elemT
		swarmEnv["it.index"] = wasmTypeInfo{kind: wkNum}
	}
	retT := wc.inferExprTypeWithEnv(ex.Body, swarmEnv, modPrefix)
	if retT.kind == wkVoid {
		retT.kind = wkNum
	}
	if lt.kind == wkGrid {
		return wasmTypeInfo{kind: wkGrid, name: wasmElemName(retT), elemKind: retT.kind}
	}
	return wasmTypeInfo{kind: wkList, name: retT.name, elemKind: retT.kind}
}

func (wc *wasmCompiler) inferMatchTypeWithEnv(ex *MatchExpr, env map[string]wasmTypeInfo, modPrefix string) wasmTypeInfo {
	lt := wc.inferExprTypeWithEnv(ex.Target, env, modPrefix)
	isList := lt.kind == wkList || lt.kind == wkSet
	var elemRet wasmTypeInfo
	if len(ex.Arms) > 0 {
		arm := ex.Arms[0]
		armEnv := wc.bindMatchArmEnv(arm.Pattern, env, isList)
		elemRet = wc.inferExprTypeWithEnv(arm.Value, armEnv, modPrefix)
	} else if ex.ElseValue != nil {
		elemRet = wc.inferExprTypeWithEnv(ex.ElseValue, env, modPrefix)
	}
	if isList {
		return wasmTypeInfo{kind: wkList, name: elemRet.name, elemKind: elemRet.kind}
	}
	return elemRet
}

func (wc *wasmCompiler) inferCallTypeWithEnv(ex *CallExpr, env map[string]wasmTypeInfo, modPrefix string) wasmTypeInfo {
	if ex.Module != "" {
		return wc.inferModuleCallTypeWithEnv(ex, env, modPrefix)
	}
	return wc.inferBuiltinCallTypeWithEnv(ex, env, modPrefix)
}

func (wc *wasmCompiler) inferModuleCallTypeWithEnv(ex *CallExpr, env map[string]wasmTypeInfo, modPrefix string) wasmTypeInfo {
	if fi := wc.funcs[ex.Module+":"+ex.Callee]; fi != nil {
		return fi.retType
	}
	switch wc.resolveStdModuleName(ex.Module) {
	case "screen":
		switch ex.Callee {
		case "open", "clear", "draw", "blit", "render":
			return wasmTypeInfo{kind: wkVoid}
		case "texture":
			return wasmTypeInfo{kind: wkNum}
		case "present", "show":
			return wasmTypeInfo{kind: wkRec, name: "screen.FrameState"}
		case "aim":
			return wasmTypeInfo{kind: wkRec, name: "screen.Point3D"}
		case "project":
			return wasmTypeInfo{kind: wkRec, name: "screen.Point2D"}
		case "box", "sphere", "cylinder", "capsule", "torus", "bevel", "lathe", "extrude":
			return wasmTypeInfo{kind: wkRec, name: "screen.Mesh3D"}
		case "normals":
			return wasmTypeInfo{kind: wkGrid, name: "screen.Color", elemKind: wkRec}
		}
	case "synth":
		if ex.Callee == "play" || ex.Callee == "stop" {
			return wasmTypeInfo{kind: wkVoid}
		}
	case "system":
		switch ex.Callee {
		case "run":
			return wasmTypeInfo{kind: wkRec, name: "system.process_report"}
		case "stat":
			return wasmTypeInfo{kind: wkRec, name: "system.file_info"}
		case "list":
			return wasmTypeInfo{kind: wkList, name: "text", elemKind: wkText}
		case "load":
			if len(ex.Args) >= 2 {
				if fmtStr, ok := ex.Args[1].(*StringExpr); ok && fmtStr.Value == "bytes" {
					return wasmTypeInfo{kind: wkList, name: "number", elemKind: wkNum}
				}
			}
			return wasmTypeInfo{kind: wkText}
		case "now", "cwd":
			return wasmTypeInfo{kind: wkText}
		case "clock":
			return wasmTypeInfo{kind: wkNum}
		case "save", "remove", "mkdir", "move", "copy", "append_file", "sleep", "exit":
			return wasmTypeInfo{kind: wkVoid}
		}
	case "random":
		switch ex.Callee {
		case "roll":
			return wasmTypeInfo{kind: wkNum}
		case "pick":
			if len(ex.Args) >= 1 {
				lt := wc.inferExprTypeWithEnv(ex.Args[0], env, modPrefix)
				return wasmTypeInfo{kind: lt.elemKind, name: lt.name}
			}
		case "shuffle":
			if len(ex.Args) >= 1 {
				return wc.inferExprTypeWithEnv(ex.Args[0], env, modPrefix)
			}
		}
	case "text":
		switch ex.Callee {
		case "detect", "decode", "recover":
			return wasmTypeInfo{kind: wkText}
		case "extract":
			return wasmTypeInfo{kind: wkList, name: "text", elemKind: wkText}
		}
	}
	return wasmTypeInfo{kind: wkNum}
}

func (wc *wasmCompiler) inferBuiltinCallTypeWithEnv(ex *CallExpr, env map[string]wasmTypeInfo, modPrefix string) wasmTypeInfo {
	switch ex.Callee {
	case "ask", "text_detect", "text_decode", "text_recover":
		return wasmTypeInfo{kind: wkText}
	case "close":
		return wasmTypeInfo{kind: wkVoid}
	case "insert", "update", "upsert", "exclude", "merge":
		if len(ex.Args) >= 1 {
			if t := wc.inferExprTypeWithEnv(ex.Args[0], env, modPrefix); t.kind != wkVoid {
				return t
			}
		}
		return wasmTypeInfo{kind: wkMap, name: "text", elemKind: wkText, keyKind: wkText, keyName: "text"}
	case "keys":
		if len(ex.Args) >= 1 {
			mt := wc.inferExprTypeWithEnv(ex.Args[0], env, modPrefix)
			return wasmTypeInfo{kind: wkSet, name: mt.keyName, elemKind: mt.keyKind}
		}
		return wasmTypeInfo{kind: wkSet, name: "text", elemKind: wkText}
	case "include":
		if len(ex.Args) >= 1 {
			if t := wc.inferExprTypeWithEnv(ex.Args[0], env, modPrefix); t.kind != wkVoid {
				return t
			}
		}
		return wasmTypeInfo{kind: wkSet, name: "text", elemKind: wkText}
	case "trim", "upper", "lower", "replace", "join", "slice":
		if ex.Callee == "slice" && len(ex.Args) >= 1 {
			return wc.inferExprTypeWithEnv(ex.Args[0], env, modPrefix)
		}
		return wasmTypeInfo{kind: wkText}
	case "split", "text_extract":
		return wasmTypeInfo{kind: wkList, name: "text", elemKind: wkText}
	case "range":
		return wasmTypeInfo{kind: wkList, name: "number", elemKind: wkNum}
	case "append", "concat", "sort":
		if len(ex.Args) >= 1 {
			if t := wc.inferExprTypeWithEnv(ex.Args[0], env, modPrefix); t.kind != wkVoid {
				if ex.Callee == "sort" && t.kind == wkSet {
					return wasmTypeInfo{kind: wkList, name: t.name, elemKind: t.elemKind}
				}
				return t
			}
			return wasmTypeInfo{kind: wkList, elemKind: wkText}
		}
	case "size", "count", "sum", "avg", "abs", "floor", "round", "min", "max", "math_sin", "math_cos", "math_tan", "math_atan2", "math_sqrt", "math_pow", "math_exp", "math_log", "math_noise", "math_pnoise", "math_fbm":
		return wasmTypeInfo{kind: wkNum}
	case "screen_normals":
		return wasmTypeInfo{kind: wkGrid, name: "screen.Color", elemKind: wkRec}
	case "contains":
		return wasmTypeInfo{kind: wkCond}
	default:
		if modPrefix != "" {
			if fi := wc.funcs[modPrefix+":"+ex.Callee]; fi != nil {
				return fi.retType
			}
		}
		if fi := wc.funcs[ex.Callee]; fi != nil {
			return fi.retType
		}
	}
	return wasmTypeInfo{kind: wkVoid}
}
