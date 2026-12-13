package ease

import (
	"fmt"
	"slices"
	"strings"
)

func (v *typeValidator) inferExprTypeState(e Expr) varTypeState {
	switch ex := e.(type) {
	case *CastExpr:
		if ex.MapKeyType != "" && ex.MapValType != "" {
			return varTypeState{containerKind: "map", mapKeyType: ex.MapKeyType, listElemType: ex.MapValType}
		}
		switch ex.TypeName {
		case "bytes":
			return varTypeState{listElemType: "number"}
		case "csv":
			if call, isCall := ex.Target.(*CallExpr); isCall && call.Module == "" && call.Callee == "load" {
				return varTypeState{listElemType: "map"}
			}
			targetSt := v.inferExprTypeState(ex.Target)
			if targetSt.exactBaseType == "text" {
				return varTypeState{listElemType: "map"}
			}
			if targetSt.listElemType != "" {
				return varTypeState{exactNonRecord: true, exactBaseType: "text"}
			}
			return varTypeState{}
		case "json":
			if call, isCall := ex.Target.(*CallExpr); isCall && call.Module == "" && call.Callee == "load" {
				return varTypeState{}
			}
			targetSt := v.inferExprTypeState(ex.Target)
			if targetSt.exactRecord != "" || targetSt.listElemType != "" {
				return varTypeState{exactNonRecord: true, exactBaseType: "text"}
			}
			return varTypeState{}
		case "set", "bag":
			targetSt := v.inferExprTypeState(ex.Target)
			if targetSt.listElemType != "" {
				return varTypeState{
					containerKind:    ex.TypeName,
					listElemType:     targetSt.listElemType,
					listElemVariants: targetSt.listElemVariants,
					fromParam:        targetSt.fromParam,
				}
			}
			return varTypeState{
				containerKind: ex.TypeName,
				listElemType:  "any",
				fromParam:     !hasConcreteTypeInfo(targetSt) && v.exprDependsOnUnspecializedParam(ex.Target),
			}
		case "sequence":
			targetSt := v.inferExprTypeState(ex.Target)
			if targetSt.listElemType != "" {
				return varTypeState{
					containerKind:    "sequence",
					listElemType:     targetSt.listElemType,
					listElemVariants: targetSt.listElemVariants,
				}
			}
			return varTypeState{containerKind: "sequence", listElemType: "any"}
		default:
			if strings.HasPrefix(ex.TypeName, "set<") && strings.HasSuffix(ex.TypeName, ">") {
				return varTypeState{containerKind: "set", listElemType: ex.TypeName[4 : len(ex.TypeName)-1]}
			}
			if strings.HasPrefix(ex.TypeName, "bag<") && strings.HasSuffix(ex.TypeName, ">") {
				return varTypeState{containerKind: "bag", listElemType: ex.TypeName[4 : len(ex.TypeName)-1]}
			}
			targetSt := v.inferExprTypeState(ex.Target)
			if targetSt.listElemType != "" && !targetSt.isMap() {
				return varTypeState{containerKind: targetSt.effectiveContainerKind(), listElemType: ex.TypeName}
			}
			if !hasConcreteTypeInfo(targetSt) && v.exprDependsOnUnspecializedParam(ex.Target) {
				return varTypeState{fromParam: true}
			}
			return v.typeStateFromName(ex.TypeName)
		}
	case *MapExpr:
		return varTypeState{containerKind: "map", mapKeyType: ex.KeyType, listElemType: ex.ValType}
	case *GridExpr:
		elemType := ex.ElemType
		if elemType == "" && ex.FillExpr != nil {
			fillSt := v.inferExprTypeState(ex.FillExpr)
			if fillSt.exactBaseType != "" {
				elemType = fillSt.exactBaseType
			} else if fillSt.exactRecord != "" {
				elemType = fillSt.exactRecord
			} else if fillSt.unionName != "" {
				elemType = fillSt.unionName
			} else if fillSt.isMap() {
				elemType = "map<" + fillSt.mapKeyType + "," + fillSt.listElemType + ">"
			} else if fillSt.listElemType != "" {
				elemType = fillSt.effectiveContainerKind() + "<" + fillSt.listElemType + ">"
			} else if kind := v.staticTypeKind(fillSt, false); kind != "" {
				elemType = kind
			}
		}
		fromParam := false
		if elemType == "" {
			elemType = "any"
			if ex.FillExpr != nil && v.exprDependsOnUnspecializedParam(ex.FillExpr) {
				fromParam = true
			}
		}
		return varTypeState{containerKind: "grid", listElemType: elemType, fromParam: fromParam}
	case *TypedSequenceExpr:
		return varTypeState{containerKind: ex.ContainerKind(), listElemType: ex.ElemType}
	case *SequenceExpr:
		cKind := ex.ContainerKind()
		if len(ex.Elements) == 0 {
			return varTypeState{containerKind: cKind, listElemType: "any"}
		}
		firstSt := v.inferExprTypeState(ex.Elements[0])
		if firstSt.exactBaseType != "" {
			return varTypeState{containerKind: cKind, listElemType: firstSt.exactBaseType}
		}
		if firstSt.exactRecord != "" {
			return varTypeState{containerKind: cKind, listElemType: firstSt.exactRecord}
		}
		if firstSt.listElemType != "" {
			return varTypeState{containerKind: cKind, listElemType: firstSt.effectiveContainerKind() + "<" + firstSt.listElemType + ">"}
		}
		fromParam := len(ex.Elements) > 0 && v.exprDependsOnUnspecializedParam(ex.Elements[0])
		return varTypeState{containerKind: cKind, listElemType: "any", fromParam: fromParam}
	case *IdentExpr:
		if ex.Name == "number" || ex.Name == "text" {
			return varTypeState{exactNonRecord: true, exactBaseType: ex.Name}
		}
		if v.defs[ex.Name] != nil {
			return varTypeState{exactRecord: ex.Name}
		}
		if st, ok := v.lookupVar(ex.Name); ok {
			return st.clone()
		}
		if _, isUnion := v.resolvedUnions[ex.Name]; isUnion {
			return varTypeState{unionName: ex.Name}
		}
	case *NumberConstraintExpr:
		return varTypeState{exactNonRecord: true, exactBaseType: "number"}
	case *TextPatternExpr:
		return varTypeState{exactNonRecord: true, exactBaseType: "text"}
	case *WithExpr:
		baseSt := v.inferExprTypeState(ex.Base)
		if baseSt.exactRecord != "" {
			return varTypeState{exactRecord: baseSt.exactRecord}
		}
	case *WhereExpr:
		tSt := v.inferExprTypeState(ex.Target)
		if tSt.isGrid() {
			return varTypeState{containerKind: "sequence", listElemType: "grid_cell<" + tSt.listElemType + ">"}
		}
		return tSt
	case *ProjectExpr:
		srcSt := v.inferExprTypeState(ex.Source)
		if !hasConcreteTypeInfo(srcSt) && v.exprDependsOnUnspecializedParam(ex.Source) {
			return varTypeState{fromParam: true}
		}
		outKind := "sequence"
		if srcSt.isGrid() {
			outKind = "grid"
		} else if srcSt.isUnorderedContainer() {
			outKind = "bag"
		}
		projScope := v.pushScope()
		projScope.vars["it"] = v.inferIterableElemState(ex.Source)
		v.loopDepth++
		bodySt := v.inferExprTypeState(ex.Body)
		v.loopDepth--
		v.popScope()
		if bodySt.exactRecord != "" {
			return varTypeState{containerKind: outKind, listElemType: bodySt.exactRecord}
		}
		if bodySt.unionName != "" {
			return varTypeState{containerKind: outKind, listElemType: bodySt.unionName}
		}
		if bodySt.exactBaseType != "" {
			return varTypeState{containerKind: outKind, listElemType: bodySt.exactBaseType}
		}
		if bodySt.isMap() {
			return varTypeState{containerKind: outKind, listElemType: "map<" + bodySt.mapKeyType + "," + bodySt.listElemType + ">"}
		}
		if bodySt.listElemType != "" {
			return varTypeState{containerKind: outKind, listElemType: bodySt.effectiveContainerKind() + "<" + bodySt.listElemType + ">"}
		}
		if kind := v.staticTypeKind(bodySt, false); kind != "" {
			return varTypeState{containerKind: outKind, listElemType: kind}
		}
		return varTypeState{containerKind: outKind, listElemType: "any", fromParam: v.exprDependsOnUnspecializedParam(ex.Source)}
	case *UpdateExpr:
		return v.inferExprTypeState(ex.Target)
	case *SortByExpr:
		tSt := v.inferExprTypeState(ex.Target)
		if tSt.isMap() {
			return varTypeState{
				containerKind: "sequence",
				listElemType:  "map_entry<" + tSt.mapKeyType + "," + tSt.listElemType + ">",
				fromParam:     tSt.fromParam,
			}
		}
		if tSt.listElemType != "" {
			return varTypeState{containerKind: "sequence", listElemType: tSt.listElemType, listElemVariants: tSt.listElemVariants, fromParam: tSt.fromParam}
		}
		return tSt
	case *MatchExpr:
		return v.inferMatchExprTypeState(ex)
	case *SwarmLoopExpr:
		return v.inferSwarmLoopTypeState(ex)
	case *InboxExpr:
		return varTypeState{inboxElemType: ex.ElemType}
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok && id.Name == "it" && ex.Field == "index" && v.loopDepth > 0 {
			return varTypeState{exactNonRecord: true}
		}
		if id, ok := ex.Target.(*IdentExpr); ok && id.Name == "error" && (ex.Field == "type" || ex.Field == "message") && v.inErrorBlock {
			return varTypeState{exactNonRecord: true}
		}
		if id, ok := ex.Target.(*IdentExpr); ok {
			if mod, isMod := v.modules[id.Name]; isMod {
				if mod.defs[ex.Field] != nil {
					return varTypeState{exactRecord: id.Name + "." + ex.Field}
				}
				if mod.unions[ex.Field] != nil {
					return varTypeState{unionName: id.Name + "." + ex.Field}
				}
				if cExpr, isConst := mod.consts[ex.Field]; isConst {
					return v.inferExprTypeState(cExpr)
				}
			}
		}
		targetSt := v.inferExprTypeState(ex.Target)
		if targetSt.isGrid() {
			if ex.Field == "width" || ex.Field == "height" {
				return varTypeState{exactNonRecord: true, exactBaseType: "number"}
			}
			return varTypeState{}
		}
		if targetSt.isGridCell {
			if ex.Field == "x" || ex.Field == "y" {
				return varTypeState{exactNonRecord: true, exactBaseType: "number"}
			}
			if ex.Field == "value" {
				return v.typeStateFromName(targetSt.gridCellElemType)
			}
			return varTypeState{}
		}
		if targetSt.isMapEntry {
			if ex.Field == "key" {
				return v.typeStateFromName(targetSt.mapEntryKeyType)
			}
			if ex.Field == "value" {
				return v.typeStateFromName(targetSt.mapEntryValType)
			}
			return varTypeState{}
		}
		if targetSt.exactRecord != "" {
			if variants, label, ok := v.fieldUnionVariants(targetSt.exactRecord, ex.Field); ok {
				return varTypeState{
					unionName:           v.fieldNamedUnion(targetSt.exactRecord, ex.Field),
					inlineUnionLabel:    label,
					inlineUnionVariants: variants,
				}
			}
			if d := v.defs[targetSt.exactRecord]; d != nil {
				for _, f := range d.Fields {
					if f.Name == ex.Field && len(f.Allowed) == 0 && f.Default != nil {
						st := v.inferExprTypeState(f.Default)
						if dot := strings.IndexByte(targetSt.exactRecord, '.'); dot >= 0 {
							alias := targetSt.exactRecord[:dot]
							if mod, ok := v.modules[alias]; ok {
								st = prefixVarTypeState(st, alias, mod.defs, mod.unions)
							}
						}
						return st
					}
				}
			}
		}
	case *LookupExpr:
		targetSt := v.inferExprTypeState(ex.Target)
		if targetSt.listElemType != "" {
			return v.typeStateFromName(targetSt.listElemType)
		}
		if targetSt.exactBaseType == "text" {
			return varTypeState{exactNonRecord: true, exactBaseType: "text"}
		}
		if ex.Fallback != nil {
			return v.inferExprTypeState(ex.Fallback)
		}
	case *StringExpr:
		return varTypeState{
			exactNonRecord: true,
			exactBaseType:  "text",
			knownVariants:  []resolvedUnionVariant{{kind: variantStringLit, strVal: ex.Value}},
		}
	case *InterpStringExpr:
		return varTypeState{exactNonRecord: true, exactBaseType: "text"}
	case *NumberExpr:
		return varTypeState{
			exactNonRecord: true,
			exactBaseType:  "number",
			knownVariants:  []resolvedUnionVariant{{kind: variantNumberLit, numVal: ex.Value, rawNum: ex.Raw}},
		}
	case *UnaryExpr:
		if ex.Op == "-" {
			if num, isNum := ex.Right.(*NumberExpr); isNum {
				return varTypeState{
					exactNonRecord: true,
					exactBaseType:  "number",
					knownVariants:  []resolvedUnionVariant{{kind: variantNumberLit, numVal: -num.Value, rawNum: "-" + num.Raw}},
				}
			}
		}
		return varTypeState{exactNonRecord: true, exactBaseType: "number"}
	case *BinaryExpr:
		switch ex.Op {
		case "+", "-", "*", "/", "%":
			leftSt := v.inferExprTypeState(ex.Left)
			rightSt := v.inferExprTypeState(ex.Right)
			if (leftSt.isGrid() && (v.isNumericElemType(leftSt.listElemType) || (leftSt.listElemType == "any" && leftSt.fromParam))) ||
				(rightSt.isGrid() && (v.isNumericElemType(rightSt.listElemType) || (rightSt.listElemType == "any" && rightSt.fromParam))) {
				return varTypeState{containerKind: "grid", listElemType: "number"}
			}
			if !leftSt.isSetOrBag() && !rightSt.isSetOrBag() &&
				(v.isNumericElemType(leftSt.listElemType) || (leftSt.listElemType == "any" && leftSt.fromParam) ||
					v.isNumericElemType(rightSt.listElemType) || (rightSt.listElemType == "any" && rightSt.fromParam)) {
				return varTypeState{listElemType: "number"}
			}
			var isDirectParamArith func(Expr) bool
			isDirectParamArith = func(node Expr) bool {
				switch nx := node.(type) {
				case *IdentExpr:
					if nx.Name == "it" {
						return false
					}
					st, ok := v.lookupVar(nx.Name)
					return ok && st.isParam && !hasConcreteTypeInfo(st)
				case *BinaryExpr:
					return isDirectParamArith(nx.Left) || isDirectParamArith(nx.Right)
				}
				return false
			}
			if leftSt.isNumericOrVector || rightSt.isNumericOrVector || isDirectParamArith(ex.Left) || isDirectParamArith(ex.Right) {
				if ex.Op == "+" {
					if leftSt.exactBaseType == "text" || rightSt.exactBaseType == "text" {
						return varTypeState{exactNonRecord: true, exactBaseType: "text", fromParam: true}
					}
					if leftSt.exactBaseType == "number" || rightSt.exactBaseType == "number" || leftSt.isNumericOrVector || rightSt.isNumericOrVector {
						return varTypeState{exactNonRecord: true, isNumericOrVector: true, fromParam: true}
					}
					return varTypeState{fromParam: true}
				}
				return varTypeState{exactNonRecord: true, isNumericOrVector: true, fromParam: true}
			}
			if ex.Op == "+" {
				if leftSt.exactBaseType == "text" && rightSt.exactBaseType == "text" {
					return varTypeState{exactNonRecord: true, exactBaseType: "text"}
				}
				if leftSt.exactBaseType == "number" && rightSt.exactBaseType == "number" {
					return varTypeState{exactNonRecord: true, exactBaseType: "number"}
				}
				return varTypeState{exactNonRecord: true}
			}
			return varTypeState{exactNonRecord: true, exactBaseType: "number"}
		}
	case *CallExpr:
		if ex.Module != "" {
			if mod, ok := v.modules[ex.Module]; ok && mod.origName == "system" && ex.Callee == "run" {
				return varTypeState{exactRecord: ex.Module + ".process_report"}
			}
			if mod, ok := v.modules[ex.Module]; ok && mod.origName == "screen" && ex.Callee == "show" {
				return varTypeState{exactRecord: ex.Module + ".frame_state"}
			}
			if mod, ok := v.modules[ex.Module]; ok && mod.origName == "network" && ex.Callee == "request" {
				return varTypeState{exactRecord: ex.Module + ".http_response"}
			}
			if mod, ok := v.modules[ex.Module]; ok && mod.origName == "random" {
				switch ex.Callee {
				case "sys_args":
					return varTypeState{listElemType: "text"}
				case "roll":
					return varTypeState{exactNonRecord: true, exactBaseType: "number"}
				case "pick":
					if len(ex.Args) >= 1 {
						return v.inferIterableElemState(ex.Args[0])
					}
				case "shuffle":
					if len(ex.Args) >= 1 {
						return v.inferExprTypeState(ex.Args[0])
					}
				}
			}
			if mod, ok := v.modules[ex.Module]; ok && mod.origName == "" {
				if fn := mod.funcs[ex.Callee]; fn != nil && len(ex.Args) == len(fn.Params) {
					argStates := make([]varTypeState, len(ex.Args))
					for i, arg := range ex.Args {
						argStates[i] = v.inferExprTypeState(arg)
					}
					return v.inferFuncReturnState(ex.Module, fn, argStates)
				}
			}
			return varTypeState{}
		}
		switch ex.Callee {
		case "sys_args":
			return varTypeState{listElemType: "text"}
		case "sys_env":
			return varTypeState{containerKind: "map", mapKeyType: "text", listElemType: "text"}
		case "sys_run":
			return varTypeState{exactRecord: "process_report"}
		case "sys_now":
			return varTypeState{exactNonRecord: true, exactBaseType: "text"}
		case "sys_clock":
			return varTypeState{exactNonRecord: true, exactBaseType: "number"}
		case "screen_show":
			return varTypeState{exactRecord: "frame_state"}
		case "http_call":
			return varTypeState{exactRecord: "http_response"}
		case "append":
			if len(ex.Args) >= 1 {
				argSt := v.inferExprTypeState(ex.Args[0])
				if argSt.listElemType != "" {
					return varTypeState{listElemType: argSt.listElemType}
				}
				if len(ex.Args) >= 2 {
					arg2St := v.inferExprTypeState(ex.Args[1])
					if arg2St.listElemType != "" {
						return varTypeState{listElemType: "sequence<" + arg2St.listElemType + ">"}
					}
					if arg2St.unionName != "" {
						return varTypeState{listElemType: arg2St.unionName}
					}
					if arg2St.exactRecord != "" {
						return varTypeState{listElemType: arg2St.exactRecord}
					}
					switch ex.Args[1].(type) {
					case *NumberExpr:
						return varTypeState{listElemType: "number"}
					case *StringExpr, *InterpStringExpr:
						return varTypeState{listElemType: "text"}
					}
				}
			}
		case "concat":
			if len(ex.Args) >= 1 {
				argSt := v.inferExprTypeState(ex.Args[0])
				if argSt.listElemType != "" && argSt.listElemType != "any" {
					return varTypeState{listElemType: argSt.listElemType}
				}
				if len(ex.Args) >= 2 {
					arg2St := v.inferExprTypeState(ex.Args[1])
					if arg2St.listElemType != "" {
						return varTypeState{listElemType: arg2St.listElemType}
					}
				}
				return argSt
			}
		case "include", "exclude":
			if len(ex.Args) >= 1 {
				argSt := v.inferExprTypeState(ex.Args[0])
				if argSt.isMap() {
					return argSt
				}
				if argSt.listElemType != "" && argSt.listElemType != "any" {
					return varTypeState{containerKind: argSt.effectiveContainerKind(), listElemType: argSt.listElemType, listElemVariants: argSt.listElemVariants}
				}
				if len(ex.Args) >= 2 && argSt.isSetOrBag() {
					arg2St := v.inferExprTypeState(ex.Args[1])
					k := argSt.effectiveContainerKind()
					if arg2St.isMap() {
						return varTypeState{containerKind: k, listElemType: "map<" + arg2St.mapKeyType + "," + arg2St.listElemType + ">"}
					}
					if arg2St.listElemType != "" {
						return varTypeState{containerKind: k, listElemType: arg2St.effectiveContainerKind() + "<" + arg2St.listElemType + ">"}
					}
					if arg2St.unionName != "" {
						return varTypeState{containerKind: k, listElemType: arg2St.unionName}
					}
					if arg2St.exactRecord != "" {
						return varTypeState{containerKind: k, listElemType: arg2St.exactRecord}
					}
					if arg2St.exactBaseType != "" {
						return varTypeState{containerKind: k, listElemType: arg2St.exactBaseType}
					}
				}
				return argSt
			}
		case "insert":
			if len(ex.Args) >= 1 {
				return v.inferExprTypeState(ex.Args[0])
			}
		case "keys":
			if len(ex.Args) >= 1 {
				argSt := v.inferExprTypeState(ex.Args[0])
				if argSt.isMap() {
					return varTypeState{containerKind: "set", listElemType: argSt.mapKeyType}
				}
			}
		case "merge":
			if len(ex.Args) >= 1 {
				argSt := v.inferExprTypeState(ex.Args[0])
				if argSt.isMap() {
					return argSt
				}
				if argSt.listElemType != "" && argSt.listElemType != "any" {
					return varTypeState{containerKind: argSt.effectiveContainerKind(), listElemType: argSt.listElemType, listElemVariants: argSt.listElemVariants}
				}
				if len(ex.Args) >= 2 {
					arg2St := v.inferExprTypeState(ex.Args[1])
					if arg2St.listElemType != "" {
						return varTypeState{containerKind: arg2St.effectiveContainerKind(), listElemType: arg2St.listElemType, listElemVariants: arg2St.listElemVariants}
					}
				}
				return argSt
			}
		case "size", "count", "floor", "round", "abs", "min", "max", "sum", "avg":
			return varTypeState{exactNonRecord: true, exactBaseType: "number"}
		case "sort":
			if len(ex.Args) >= 1 {
				argSt := v.inferExprTypeState(ex.Args[0])
				if argSt.listElemType != "" {
					return varTypeState{containerKind: "sequence", listElemType: argSt.listElemType, listElemVariants: argSt.listElemVariants}
				}
				return argSt
			}
		case "slice":
			if len(ex.Args) >= 1 {
				return v.inferExprTypeState(ex.Args[0])
			}
		case "split":
			return varTypeState{listElemType: "text"}
		case "upper", "lower", "join", "trim", "replace":
			return varTypeState{exactNonRecord: true, exactBaseType: "text"}
		case "load":
			return varTypeState{exactNonRecord: true, exactBaseType: "text"}
		case "save":
			return varTypeState{}
		case "range":
			return varTypeState{listElemType: "number"}
		case "rand_roll":
			return varTypeState{exactNonRecord: true, exactBaseType: "number"}
		case "rand_pick":
			if len(ex.Args) >= 1 {
				return v.inferIterableElemState(ex.Args[0])
			}
		case "rand_shuffle":
			if len(ex.Args) >= 1 {
				return v.inferExprTypeState(ex.Args[0])
			}
		default:
			if fn := v.funcDecls[ex.Callee]; fn != nil && len(ex.Args) == len(fn.Params) {
				argStates := make([]varTypeState, len(ex.Args))
				for i, arg := range ex.Args {
					argStates[i] = v.inferExprTypeState(arg)
				}
				return v.inferFuncReturnState("", fn, argStates)
			}
		}
	}
	return varTypeState{}
}

func (v *typeValidator) inferIterableElemState(iter Expr) varTypeState {
	st := v.inferExprTypeState(iter)
	fromParam := st.isParam || st.fromParam
	if st.isGrid() {
		return varTypeState{
			isGridCell:       true,
			gridCellElemType: st.listElemType,
			fromParam:        fromParam && (st.listElemType == "" || st.listElemType == "any"),
		}
	}
	if st.isMap() {
		return varTypeState{
			isMapEntry:      true,
			mapEntryKeyType: st.mapKeyType,
			mapEntryValType: st.listElemType,
			fromParam:       fromParam && (st.mapKeyType == "" || st.mapKeyType == "any" || st.listElemType == "" || st.listElemType == "any"),
		}
	}
	if st.listElemType != "" {
		elem := v.typeStateFromName(st.listElemType)
		if fromParam && (st.listElemType == "any" || !hasConcreteTypeInfo(elem)) {
			elem.fromParam = true
		}
		return elem
	}
	if st.unionName != "" {
		return varTypeState{unionName: st.unionName}
	}
	if st.exactRecord != "" {
		return varTypeState{exactRecord: st.exactRecord}
	}
	return varTypeState{fromParam: fromParam}
}

func (v *typeValidator) checkContainsCall(ex *CallExpr) error {
	cSt := v.inferExprTypeState(ex.Args[0])
	iSt := v.inferExprTypeState(ex.Args[1])

	if cSt.isMap() {
		return v.checkTypedElementValue(cSt.mapKeyType, ex.Args[1], "check membership in", "map")
	}

	if cSt.exactRecord != "" || cSt.exactBaseType == "number" || cSt.inboxElemType != "" {
		got := v.staticConcreteType(cSt)
		if got == "" {
			got = "non-container"
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("contains requires text or a list of atomic values, got %s", got),
			"Example: check contains roles \"admin\" -> ...",
		)
	}
	if cSt.listElemType == "" && cSt.unionName != "" {
		if uVars, ok := v.resolvedUnions[cSt.unionName]; ok && !v.unionContainsOnlyBaseType(uVars, "text") {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("contains requires text or a list of atomic values, got %s", cSt.unionName),
				"Example: check contains roles \"admin\" -> ...",
			)
		}
	}

	if cSt.exactBaseType == "text" {
		if iSt.exactRecord != "" || iSt.listElemType != "" || iSt.inboxElemType != "" ||
			(iSt.exactBaseType != "" && iSt.exactBaseType != "text") {
			got := v.staticConcreteType(iSt)
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("contains on text requires a text argument, got %s", got),
				"Example: check contains email \"@example.com\" -> ...",
			)
		}
		if uVars := v.unionVariantsForTypeState(iSt); len(uVars) > 0 && !v.unionContainsOnlyBaseType(uVars, "text") {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"contains on text requires a text argument",
				"Example: check contains email \"@example.com\" -> ...",
			)
		}
		return nil
	}

	if cSt.listElemType != "" {
		cKind := cSt.effectiveContainerKind()
		if !cSt.isSetOrBag() && !v.isAtomicElemType(cSt.listElemType) {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("Cannot use 'contains' on list of %s; 'contains' only supports text or lists of atomic values", cSt.listElemType),
				"Use 'count (xs where it is ...) > 0' to query record lists.",
			)
		}
		if (cSt.listElemType == "number" || cSt.listElemType == "text") && iSt.exactBaseType != "" && iSt.exactBaseType != cSt.listElemType {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("Cannot check 'contains' for %s in %s of %s", iSt.exactBaseType, cKind, cSt.listElemType),
				fmt.Sprintf("Provide a value of type %q.", cSt.listElemType),
			)
		}
		if cSt.listElemType == "any" {
			return nil
		}
		return v.checkTypedElementValue(cSt.listElemType, ex.Args[1], "check 'contains'", cKind)
	}

	// Empty untyped list (e.g. '[]' as json) or unknown list: still reject known non-atomic items.
	if iSt.exactRecord != "" || iSt.listElemType != "" || iSt.inboxElemType != "" {
		got := v.staticConcreteType(iSt)
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot use 'contains' with non-atomic %s", got),
			"Use 'count (xs where it is ...) > 0' to query record lists.",
		)
	}
	if uVars := v.unionVariantsForTypeState(iSt); len(uVars) > 0 {
		for _, vr := range uVars {
			if vr.kind == variantRecord {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot use 'contains' with non-atomic %s", vr.display()),
					"Use 'count (xs where it is ...) > 0' to query record lists.",
				)
			}
		}
	}
	return nil
}

func (v *typeValidator) isAtomicElemType(elemType string) bool {
	switch elemType {
	case "", "number", "text":
		return true
	case "sequence", "list", "map", "inbox":
		return false
	default:
		if v.defs[elemType] != nil {
			return false
		}
		if uVars, isU := v.resolvedUnions[elemType]; isU {
			for _, vr := range uVars {
				if vr.kind == variantRecord {
					return false
				}
			}
			return true
		}
		return false
	}
}

func (v *typeValidator) checkExpr(e Expr) error {
	if e == nil {
		return nil
	}
	switch ex := e.(type) {
	case *CastExpr:
		return v.checkCastExpr(ex)
	case *MapExpr:
		return v.checkMapExpr(ex)
	case *GridExpr:
		return v.checkGridExpr(ex)
	case *TypedSequenceExpr:
		return v.checkTypedSequenceExpr(ex)
	case *SequenceExpr:
		return v.checkSequenceExpr(ex)
	case *InterpStringExpr:
		return v.checkInterpStringExpr(ex)
	case *UnaryExpr:
		return v.checkUnaryExpr(ex)
	case *BinaryExpr:
		return v.checkBinaryExpr(ex)
	case *TypeCheckExpr:
		return v.checkExpr(ex.Target)
	case *FieldExpr:
		return v.checkFieldExpr(ex)
	case *LookupExpr:
		return v.checkLookupExpr(ex)
	case *WithExpr:
		return v.checkWithExpr(ex)
	case *UpdateExpr:
		return v.checkUpdateExpr(ex)
	case *SortByExpr:
		return v.checkSortByExpr(ex)
	case *WhereExpr:
		return v.checkWhereExpr(ex)
	case *ProjectExpr:
		return v.checkProjectExpr(ex)
	case *QuantifierExpr:
		return v.checkQuantifierExpr(ex)
	case *MatchExpr:
		return v.checkMatchExpr(ex)
	case *SwarmLoopExpr:
		return v.checkSwarmLoopExpr(ex)
	case *NumberConstraintExpr:
		return v.checkNumberConstraintExpr(ex)
	case *TextPatternExpr:
		return nil
	case *InboxExpr:
		return v.checkInboxExpr(ex)
	case *IdentExpr:
		return v.checkIdentExpr(ex)
	case *CallExpr:
		return v.checkCallExpr(ex)
	}
	return nil
}

func (v *typeValidator) checkInterpStringExpr(ex *InterpStringExpr) error {
	for _, p := range ex.Parts {
		if p.IsExpr {
			if err := v.checkValueExpr(p.Expr); err != nil {
				return err
			}
		}
	}
	return nil
}

func (v *typeValidator) checkUnaryExpr(ex *UnaryExpr) error {
	if err := v.checkExpr(ex.Right); err != nil {
		return err
	}
	if ex.Op == "not" {
		if err := v.checkMustBeCondition(ex.Right, "not"); err != nil {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"'not' requires a condition",
				"Example: not (x is 0) or not (contains txt \"a\")",
			)
		}
		return nil
	}
	return v.checkNotCondition(ex.Right)
}

func (v *typeValidator) checkBinaryExpr(ex *BinaryExpr) error {
	if err := v.checkExpr(ex.Left); err != nil {
		return err
	}
	if ex.Op == "and" || ex.Op == "or" {
		if err := v.checkMustBeCondition(ex.Left, ex.Op); err != nil {
			return err
		}
		rhsScope := v.pushScope()
		v.applyCondNarrowing(rhsScope, ex.Left, ex.Op == "and")
		err := v.checkExpr(ex.Right)
		v.popScope()
		if err != nil {
			return err
		}
		return v.checkMustBeCondition(ex.Right, ex.Op)
	}
	if err := v.checkNotCondition(ex.Left); err != nil {
		return err
	}
	if err := v.checkNotVoidValue(ex.Left); err != nil {
		return err
	}
	if err := v.checkValueExpr(ex.Right); err != nil {
		return err
	}
	if (ex.Op == "is" || ex.Op == "is not") && !v.inErrorTestExpr {
		return v.checkUnionLiteralComparison(ex)
	}
	if !v.inErrorTestExpr && (ex.Op == "+" || ex.Op == "-" || ex.Op == "*" || ex.Op == "/" || ex.Op == "%") {
		return v.checkBinaryArithmeticExpr(ex)
	}
	return nil
}

func (v *typeValidator) checkBinaryArithmeticExpr(ex *BinaryExpr) error {
	leftSt := v.inferExprTypeState(ex.Left)
	rightSt := v.inferExprTypeState(ex.Right)
	if leftSt.isSetOrBag() || rightSt.isSetOrBag() {
		kind := leftSt.effectiveContainerKind()
		if !leftSt.isSetOrBag() {
			kind = rightSt.effectiveContainerKind()
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Operator %q is not supported on %s", ex.Op, kind),
			"Use 'include', 'exclude', or 'merge' for set and bag operations.",
		)
	}
	leftBadElem := leftSt.listElemType != "" && !v.isNumericElemType(leftSt.listElemType) && (leftSt.listElemType != "any" || !leftSt.fromParam)
	rightBadElem := rightSt.listElemType != "" && !v.isNumericElemType(rightSt.listElemType) && (rightSt.listElemType != "any" || !rightSt.fromParam)
	if leftBadElem || rightBadElem {
		if ex.Op == "+" {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"Cannot use '+' on non-numeric sequences",
				"Use 'concat xs ys' to combine sequences; '+' on sequences performs element-wise numeric addition.",
			)
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Operator %q only supports numbers or numeric sequences", ex.Op),
			"Vector arithmetic requires numeric sequences.",
		)
	}
	if ex.Op == "+" {
		lt := v.staticAddOperandType(leftSt)
		rt := v.staticAddOperandType(rightSt)
		if lt != "" && rt != "" {
			allowed := (lt == "text" && rt == "text") ||
				(lt == "number" && rt == "number") ||
				(lt == "sequence" && rt == "sequence") ||
				(lt == "sequence" && rt == "number") ||
				(lt == "number" && rt == "sequence") ||
				(lt == "grid" && rt == "grid") ||
				(lt == "grid" && rt == "number") ||
				(lt == "number" && rt == "grid")
			if !allowed {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot add %s and %s with '+'", lt, rt),
					"Use string interpolation '\"{a}{b}\"' or explicit 'as text' conversion to combine text with other values.",
				)
			}
		}
		return nil
	}
	if (leftSt.isGrid() && rightSt.effectiveContainerKind() == "sequence") || (rightSt.isGrid() && leftSt.effectiveContainerKind() == "sequence") {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot apply %q between grid and sequence", ex.Op),
			"Grid arithmetic only supports grid-with-grid or grid-with-number.",
		)
	}
	return nil
}

func (v *typeValidator) checkFieldExpr(ex *FieldExpr) error {
	if err := v.checkExpr(ex.Target); err != nil {
		return err
	}
	id, isIdent := ex.Target.(*IdentExpr)
	if !isIdent {
		if err := v.checkNotRequiredRecordPrototype(ex.Target); err != nil {
			return err
		}
		if v.inErrorTestExpr {
			return nil
		}
		targetSt := v.inferExprTypeState(ex.Target)
		return v.checkFieldAccessOnState(targetSt, "", ex)
	}
	if _, isMod := v.modules[id.Name]; !isMod {
		if err := v.checkNotRequiredRecordPrototype(ex.Target); err != nil {
			return err
		}
	}
	if v.inErrorTestExpr {
		return nil
	}
	return v.checkIdentFieldExpr(id, ex)
}

func (v *typeValidator) checkIdentFieldExpr(id *IdentExpr, ex *FieldExpr) error {
	if id.Name == "error" {
		if !v.inErrorBlock {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"'error' can only be used inside an 'expr -> ... end' error block",
				"Wrap error assertions in 'expr -> error.type is \"...\" end'.",
			)
		}
		if ex.Field != "type" && ex.Field != "message" {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("error has no field %q", ex.Field),
				"Available fields on error: type, message.",
			)
		}
		return nil
	}
	if id.Name == "it" && ex.Field == "index" && v.loopDepth > 0 {
		if st, ok := v.lookupVar("it"); ok && st.isGridCell {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"'it.index' is not available on grids",
				"Use 'it.x' and 'it.y' for 1-based cell coordinates.",
			)
		}
		if v.unorderedIterDepth > 0 {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"'it.index' is not available on unordered 'set', 'bag', or 'map' collections",
				"Use 'it.key'/'it.value' on maps, or convert sets/bags to a sequence with 'sort <c>' if you need positional indices.",
			)
		}
		return nil
	}
	if mod, isMod := v.modules[id.Name]; isMod {
		if mod.funcs[ex.Field] != nil {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("Cannot access module function %q on '%s' with '.'", ex.Field, id.Name),
				fmt.Sprintf("Use ':' to call module functions, e.g. '%s:%s ...'.", id.Name, ex.Field),
			)
		}
		if mod.defs[ex.Field] == nil && mod.unions[ex.Field] == nil && mod.consts[ex.Field] == nil {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("Module %q has no member %q", id.Name, ex.Field),
				fmt.Sprintf("Check the definitions exported by module %q.", id.Name),
			)
		}
		return nil
	}
	if st, tracked := v.lookupVar(id.Name); tracked {
		return v.checkFieldAccessOnState(st, id.Name, ex)
	}
	return nil
}

func (v *typeValidator) checkNumberConstraintExpr(ex *NumberConstraintExpr) error {
	for _, b := range ex.Bounds {
		if err := v.checkExpr(b.Value); err != nil {
			return err
		}
	}
	return nil
}

func (v *typeValidator) checkInboxExpr(ex *InboxExpr) error {
	if ex.ElemType == "csv" || ex.ElemType == "bytes" {
		return newError(
			"TypeError",
			ex.TypeLine,
			ex.TypeCol,
			v.source,
			fmt.Sprintf("Type %q cannot be used with 'inbox of'", ex.ElemType),
			"Use 'text', 'number', a 'def' record, or a union type.",
		)
	}
	return v.validateTypeTarget(ex.ElemType, ex.TypeLine, ex.TypeCol, "inbox of", false)
}

func (v *typeValidator) checkIdentExpr(ex *IdentExpr) error {
	if err := v.checkIdentScopeIsolation(ex); err != nil {
		return err
	}
	if !v.inErrorTestExpr {
		if ex.Name == "decode_json" {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"'decode_json' was removed from Ease",
				"Use '<text> as json' instead (e.g. 'data = raw as json').",
			)
		}
		if ex.Name == "encode_json" {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"'encode_json' was removed from Ease",
				"Use '<value> as json' instead (e.g. 'raw = user as json').",
			)
		}
		if ex.Name == "continue" {
			if _, ok := v.lookupVar("continue"); !ok {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					`Unknown variable "continue"`,
					"Ease has no 'continue' keyword; wrap the remaining loop body in 'check <inverted_cond> ... end' instead.",
				)
			}
		}
	}
	if v.swarmDepth > 0 && v.workerAssigned != nil && v.workerAssigned[ex.Name] {
		return v.checkSwarmOuterVarAccess(ex)
	}
	return nil
}

func (v *typeValidator) checkIdentScopeIsolation(ex *IdentExpr) error {
	if (v.currentReturnFunc == nil && (!v.inTestBlock || v.allowTrailingValueExpr)) || v.consts[ex.Name] != 0 {
		return nil
	}
	if _, isType := v.known[ex.Name]; isType {
		return nil
	}
	if _, isMod := v.modules[ex.Name]; isMod {
		return nil
	}
	if _, isFn := v.funcDecls[ex.Name]; isFn {
		return nil
	}
	for cur := v.scope; cur != nil && cur != v.globalScope; cur = cur.parent {
		if _, ok := cur.vars[ex.Name]; ok {
			return nil
		}
	}
	if _, inGlobal := v.globalScope.vars[ex.Name]; !inGlobal {
		return nil
	}
	if v.currentReturnFunc != nil {
		if v.stepBoundVars[ex.Name] != "" {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("Cannot access step variable %q inside 'to %s'", ex.Name, v.currentReturnFunc.Name),
				fmt.Sprintf("Declare shared constants with 'def %s = ...' or pass %q as a parameter to 'to %s'.", ex.Name, ex.Name, v.currentReturnFunc.Name),
			)
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot access top-level variable %q inside 'to %s'", ex.Name, v.currentReturnFunc.Name),
			fmt.Sprintf("Declare shared constants with 'def %s = ...' or pass %q as a parameter to 'to %s'.", ex.Name, ex.Name, v.currentReturnFunc.Name),
		)
	}
	if v.stepBoundVars[ex.Name] != "" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot access step variable %q inside a 'test' block", ex.Name),
			fmt.Sprintf("Define test setup variables inside the 'test ... end' block, or declare shared immutable values with 'def %s = ...'.", ex.Name),
		)
	}
	return newError(
		"TypeError",
		ex.Line,
		ex.Col,
		v.source,
		fmt.Sprintf("Cannot access top-level script variable %q inside a 'test' block", ex.Name),
		fmt.Sprintf("Define test setup variables inside the 'test ... end' block, or declare shared immutable values with 'def %s = ...'.", ex.Name),
	)
}

func (v *typeValidator) checkSwarmOuterVarAccess(ex *IdentExpr) error {
	for cur := v.scope; cur != nil && cur != v.workerOuterScope; cur = cur.parent {
		if _, ok := cur.vars[ex.Name]; ok {
			return nil
		}
	}
	if v.workerOuterScope == nil {
		return nil
	}
	for cur := v.workerOuterScope; cur != nil; cur = cur.parent {
		if _, inOuter := cur.vars[ex.Name]; inOuter {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("Cannot modify outer variable %q inside 'swarm loop'", ex.Name),
				fmt.Sprintf("Assign to a different local variable name instead of reusing outer %q.", ex.Name),
			)
		}
	}
	return nil
}

func (v *typeValidator) resolveStaticScalarValue(e Expr) (isStr bool, strVal string, isNum bool, numVal float64, rawNum string) {
	return v.resolveStaticScalarValueSeen(e, make(map[string]bool))
}

func (v *typeValidator) resolveStaticScalarValueSeen(e Expr, seen map[string]bool) (isStr bool, strVal string, isNum bool, numVal float64, rawNum string) {
	switch ex := e.(type) {
	case *StringExpr:
		return true, ex.Value, false, 0, ""
	case *NumberExpr:
		return false, "", true, ex.Value, ex.Raw
	case *UnaryExpr:
		if ex.Op == "-" {
			_, _, ok, nv, rn := v.resolveStaticScalarValueSeen(ex.Right, seen)
			if ok {
				return false, "", true, -nv, "-" + rn
			}
		}
	case *IdentExpr:
		if seen[ex.Name] {
			return false, "", false, 0, ""
		}
		if cExpr, isConst := v.constExprs[ex.Name]; isConst {
			seen[ex.Name] = true
			defer delete(seen, ex.Name)
			return v.resolveStaticScalarValueSeen(cExpr, seen)
		}
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok {
			if mod, isMod := v.modules[id.Name]; isMod {
				if cExpr, isConst := mod.consts[ex.Field]; isConst {
					return v.resolveStaticScalarValueSeen(cExpr, seen)
				}
			}
		}
	}
	return false, "", false, 0, ""
}

func (v *typeValidator) checkValueAgainstUnionVariants(valExpr Expr, valSt varTypeState, variants []resolvedUnionVariant, label string, line, col int) error {
	isStr, strVal, isNum, numVal, rawNum := v.resolveStaticScalarValue(valExpr)
	if isStr {
		for _, vr := range variants {
			if (vr.kind == variantBaseType && vr.baseType == "text") ||
				(vr.kind == variantStringLit && vr.strVal == strVal) ||
				(vr.kind == variantTextPattern && matchTextPattern(strVal, vr.textPattern)) {
				return nil
			}
		}
		allowed := make([]string, len(variants))
		for i, vr := range variants {
			allowed[i] = vr.display()
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Invalid value %q for %s (%s)", strVal, label, strings.Join(allowed, " | ")),
			fmt.Sprintf("Valid values for %s: %s.", label, strings.Join(allowed, " | ")),
		)
	}
	if isNum {
		for _, vr := range variants {
			if (vr.kind == variantBaseType && vr.baseType == "number") ||
				(vr.kind == variantNumberLit && vr.numVal == numVal) ||
				(vr.kind == variantNumberRange && matchNumberBounds(numVal, vr.bounds)) {
				return nil
			}
		}
		allowed := make([]string, len(variants))
		for i, vr := range variants {
			allowed[i] = vr.display()
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Invalid value %s for %s (%s)", rawNum, label, strings.Join(allowed, " | ")),
			fmt.Sprintf("Valid values for %s: %s.", label, strings.Join(allowed, " | ")),
		)
	}
	if valSt.exactRecord != "" {
		for _, vr := range variants {
			if vr.kind == variantRecord && vr.recordName == valSt.exactRecord {
				return nil
			}
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Record %q is not a member of %s", valSt.exactRecord, label),
			fmt.Sprintf("Pass a valid member of %s.", label),
		)
	}
	return nil
}

func (v *typeValidator) exprDependsOnUnspecializedParam(e Expr) bool {
	if e == nil {
		return false
	}
	switch ex := e.(type) {
	case *IdentExpr:
		for sc := v.scope; sc != nil; sc = sc.parent {
			if st, ok := sc.vars[ex.Name]; ok {
				return (st.isParam || st.fromParam) && (!hasConcreteTypeInfo(st) ||
					st.listElemType == "any" ||
					(st.listElemType != "" && st.containerKind == "") ||
					(st.isGridCell && (st.gridCellElemType == "" || st.gridCellElemType == "any")) ||
					(st.isMapEntry && (st.mapEntryKeyType == "" || st.mapEntryKeyType == "any" || st.mapEntryValType == "" || st.mapEntryValType == "any")))
			}
		}
		return false
	case *WithExpr:
		return v.exprDependsOnUnspecializedParam(ex.Base)
	case *UpdateExpr:
		return v.exprDependsOnUnspecializedParam(ex.Target) || v.exprDependsOnUnspecializedParam(ex.Index) || v.exprDependsOnUnspecializedParam(ex.Index2) || v.exprDependsOnUnspecializedParam(ex.Val)
	case *WhereExpr:
		return v.exprDependsOnUnspecializedParam(ex.Target)
	case *ProjectExpr:
		return v.exprDependsOnUnspecializedParam(ex.Source) || v.exprDependsOnUnspecializedParam(ex.Body)
	case *QuantifierExpr:
		return v.exprDependsOnUnspecializedParam(ex.Source) || v.exprDependsOnUnspecializedParam(ex.Cond)
	case *SortByExpr:
		return v.exprDependsOnUnspecializedParam(ex.Target)
	case *FieldExpr:
		return v.exprDependsOnUnspecializedParam(ex.Target)
	case *LookupExpr:
		return v.exprDependsOnUnspecializedParam(ex.Target) || v.exprDependsOnUnspecializedParam(ex.Index) || v.exprDependsOnUnspecializedParam(ex.Index2) || v.exprDependsOnUnspecializedParam(ex.Fallback)
	case *BinaryExpr:
		return v.exprDependsOnUnspecializedParam(ex.Left) || v.exprDependsOnUnspecializedParam(ex.Right)
	case *UnaryExpr:
		return v.exprDependsOnUnspecializedParam(ex.Right)
	case *CallExpr:
		if slices.ContainsFunc(ex.Args, v.exprDependsOnUnspecializedParam) {
			return true
		}
	case *SwarmLoopExpr:
		return v.exprDependsOnUnspecializedParam(ex.Iterable)
	case *MatchExpr:
		return v.exprDependsOnUnspecializedParam(ex.Target)
	case *CastExpr:
		if ex.TypeName == "json" || ex.TypeName == "csv" || ex.TypeName == "bytes" || ex.MapKeyType != "" {
			return false
		}
		return v.exprDependsOnUnspecializedParam(ex.Target)
	case *GridExpr:
		if v.exprDependsOnUnspecializedParam(ex.WidthExpr) || v.exprDependsOnUnspecializedParam(ex.HeightExpr) || v.exprDependsOnUnspecializedParam(ex.FillExpr) {
			return true
		}
		for _, row := range ex.Rows {
			if slices.ContainsFunc(row, v.exprDependsOnUnspecializedParam) {
				return true
			}
		}
	case *MapExpr:
		for _, ent := range ex.Entries {
			if v.exprDependsOnUnspecializedParam(ent.Key) || v.exprDependsOnUnspecializedParam(ent.Value) {
				return true
			}
		}
	}
	return false
}

func (v *typeValidator) isNumericElemType(t string) bool {
	if t == "number" {
		return true
	}
	if t != "" {
		if uVars, ok := v.resolveUnionVariantsByName(t); ok && v.unionContainsOnlyBaseType(uVars, "number") {
			return true
		}
	}
	return false
}

func (v *typeValidator) checkNonLiteralMatchesUnion(valExpr Expr, valSt varTypeState, variants []resolvedUnionVariant, unionName string, line, col int) error {
	switch valExpr.(type) {
	case *StringExpr, *NumberExpr:
		return nil
	}
	if valSt.exactRecord != "" {
		return nil
	}
	if valSt.listElemType != "" {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Value of type list is not statically guaranteed to belong to union '%s'", unionName),
			fmt.Sprintf("Use 'as %s' or return a concrete %s variant.", unionName, unionName),
		)
	}
	if valSt.inboxElemType != "" {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Value of type inbox is not statically guaranteed to belong to union '%s'", unionName),
			fmt.Sprintf("Use 'as %s' or return a concrete %s variant.", unionName, unionName),
		)
	}
	if len(valSt.knownVariants) > 0 {
		if unionVariantsSubset(valSt.knownVariants, variants) {
			return nil
		}
		allowed := make([]string, len(variants))
		for i, vr := range variants {
			allowed[i] = vr.display()
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Value is not statically guaranteed to belong to union '%s'", unionName),
			fmt.Sprintf("Valid values for %s: %s.", unionName, strings.Join(allowed, " | ")),
		)
	}
	if valSt.hasRemainingTracking && len(valSt.remainingVariants) > 0 {
		if unionVariantsSubset(valSt.remainingVariants, variants) {
			return nil
		}
	} else if valSt.unionName != "" && valSt.unionName == unionName {
		return nil
	}
	if valSt.exactBaseType != "" {
		for _, vr := range variants {
			if (vr.kind == variantBaseType && vr.baseType == valSt.exactBaseType) ||
				(vr.kind == variantNumberRange && valSt.exactBaseType == "number") ||
				(vr.kind == variantTextPattern && valSt.exactBaseType == "text") {
				return nil
			}
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Value of type %s is not statically guaranteed to belong to union '%s'", valSt.exactBaseType, unionName),
			fmt.Sprintf("Use 'as %s' or return a concrete %s variant.", unionName, unionName),
		)
	}
	if valSt.unionName != "" && valSt.unionName != unionName {
		if srcVariants, ok := v.resolveUnionVariantsByName(valSt.unionName); ok && len(srcVariants) > 0 && unionVariantsSubset(srcVariants, variants) {
			return nil
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Union '%s' does not match declared union '%s'", valSt.unionName, unionName),
			fmt.Sprintf("Return a valid '%s' variant.", unionName),
		)
	}
	return nil
}

func unionVariantsSubset(sub, sup []resolvedUnionVariant) bool {
	for _, sv := range sub {
		matched := false
		for _, pv := range sup {
			if pv.kind == sv.kind {
				switch sv.kind {
				case variantStringLit:
					matched = sv.strVal == pv.strVal
				case variantNumberLit:
					matched = sv.numVal == pv.numVal
				case variantBaseType:
					matched = sv.baseType == pv.baseType
				case variantRecord:
					matched = sv.recordName == pv.recordName
				case variantNumberRange:
					matched = sv.key() == pv.key()
				case variantTextPattern:
					matched = sv.key() == pv.key()
				}
			} else if pv.kind == variantBaseType {
				if (sv.kind == variantStringLit || sv.kind == variantTextPattern) && pv.baseType == "text" {
					matched = true
				} else if (sv.kind == variantNumberLit || sv.kind == variantNumberRange) && pv.baseType == "number" {
					matched = true
				}
			} else if pv.kind == variantNumberRange && sv.kind == variantNumberLit && matchNumberBounds(sv.numVal, pv.bounds) {
				matched = true
			} else if pv.kind == variantTextPattern && sv.kind == variantStringLit && matchTextPattern(sv.strVal, pv.textPattern) {
				matched = true
			}
			if matched {
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}
