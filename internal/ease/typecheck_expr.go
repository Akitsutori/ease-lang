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
		if err := v.checkNotRequiredRecordPrototype(ex.Target); err != nil {
			return err
		}
		if _, isTargetCast := ex.Target.(*CastExpr); isTargetCast {
			return newError(
				"TypeError",
				ex.TypeLine,
				ex.TypeCol,
				v.source,
				"Cannot chain multiple 'as' conversions in one expression",
				"Assign the intermediate value to a named variable first (e.g. 'json_data = raw as json', then 'user = json_data as api_user').",
			)
		}
		if _, isFallbackCast := ex.Fallback.(*CastExpr); isFallbackCast {
			return newError(
				"TypeError",
				ex.OrLine,
				ex.OrCol,
				v.source,
				"Cannot chain multiple 'as' conversions in one expression",
				"Assign the intermediate value to a named variable first (e.g. 'json_data = raw as json', then 'user = json_data as api_user').",
			)
		}
		if call, isCall := ex.Target.(*CallExpr); isCall && call.Module == "" && call.Callee == "save" {
			return v.checkSaveCastExpr(ex, call)
		}
		if err := v.checkExpr(ex.Target); err != nil {
			return err
		}
		if err := v.checkNotCondition(ex.Target); err != nil {
			return err
		}
		if err := v.checkNotVoidValue(ex.Target); err != nil {
			return err
		}
		if !v.inErrorTestExpr && ex.MapKeyType != "" && ex.MapValType != "" {
			if ex.Fallback != nil {
				return newError(
					"TypeError",
					ex.OrLine,
					ex.OrCol,
					v.source,
					"'or' fallback cannot be used with 'as map of ...'",
					"Convert directly with '<expr> as map of <Val> by text'.",
				)
			}
			if err := v.validateTypeTarget(ex.MapValType, ex.TypeLine, ex.TypeCol, "as map of", false); err != nil {
				return err
			}
			if err := v.validateTypeTarget(ex.MapKeyType, ex.TypeLine, ex.TypeCol, "as map ... by", false); err != nil {
				return err
			}
			if err := v.checkJSONMapKeyType(ex.MapKeyType, ex.TypeLine, ex.TypeCol, "as map of ... by"); err != nil {
				return err
			}
			return nil
		}
		typedSetBagKind, typedSetBagElem, isTypedSetBag := "", "", false
		if strings.HasPrefix(ex.TypeName, "set<") && strings.HasSuffix(ex.TypeName, ">") {
			typedSetBagKind, typedSetBagElem, isTypedSetBag = "set", ex.TypeName[4:len(ex.TypeName)-1], true
		} else if strings.HasPrefix(ex.TypeName, "bag<") && strings.HasSuffix(ex.TypeName, ">") {
			typedSetBagKind, typedSetBagElem, isTypedSetBag = "bag", ex.TypeName[4:len(ex.TypeName)-1], true
		}
		if !v.inErrorTestExpr && (ex.TypeName == "set" || ex.TypeName == "bag" || ex.TypeName == "sequence" || isTypedSetBag) {
			displayTarget := ex.TypeName
			kindName := ex.TypeName
			if isTypedSetBag {
				kindName = typedSetBagKind
				displayTarget = typedSetBagKind + " of " + typedSetBagElem
			}
			if ex.Fallback != nil {
				return newError(
					"TypeError",
					ex.OrLine,
					ex.OrCol,
					v.source,
					fmt.Sprintf("'or' fallback cannot be used with 'as %s'", displayTarget),
					fmt.Sprintf("Convert directly with '<expr> as %s'.", displayTarget),
				)
			}
			if isTypedSetBag {
				if err := v.validateTypeTarget(typedSetBagElem, ex.TypeLine, ex.TypeCol, "as "+kindName+" of", false); err != nil {
					return err
				}
				if err := v.checkHashableElemType(typedSetBagElem, ex.TypeLine, ex.TypeCol, "as "+kindName+" of", make(map[string]bool)); err != nil {
					return err
				}
			}
			targetSt := v.inferExprTypeState(ex.Target)
			if ex.TypeName == "sequence" {
				if targetSt.isMap() {
					return newError(
						"TypeError",
						ex.TypeLine,
						ex.TypeCol,
						v.source,
						"Cannot convert unordered map to 'sequence' with 'as sequence'",
						"Maps are unordered and cannot be cast with 'as sequence'. Use 'sort <map> by it.value' (or 'by it.key') directly to get an ordered sequence of .key/.value entries.",
					)
				}
				return newError(
					"TypeError",
					ex.TypeLine,
					ex.TypeCol,
					v.source,
					"Cannot convert container to 'sequence' with 'as sequence'",
					"Use 'sort <c>' to convert a set or bag into an ordered sequence.",
				)
			}
			if targetSt.listElemType == "" {
				if !hasConcreteTypeInfo(targetSt) && v.exprDependsOnUnspecializedParam(ex.Target) {
					return nil
				}
				got := v.staticConcreteType(targetSt)
				if got == "" {
					got = "non-container"
				}
				return newError(
					"TypeError",
					ex.TypeLine,
					ex.TypeCol,
					v.source,
					fmt.Sprintf("Cannot convert %s with 'as %s'", got, displayTarget),
					fmt.Sprintf("'as %s' requires a sequence, set, bag, or map (map values).", displayTarget),
				)
			}
			if isTypedSetBag && targetSt.listElemType != "any" && targetSt.listElemType != typedSetBagElem {
				return newError(
					"TypeError",
					ex.TypeLine,
					ex.TypeCol,
					v.source,
					fmt.Sprintf("Cannot convert %s of %s with 'as %s'", targetSt.effectiveContainerKind(), targetSt.listElemType, displayTarget),
					fmt.Sprintf("Element type mismatch: expected %s, got %s.", typedSetBagElem, targetSt.listElemType),
				)
			}
			if targetSt.listElemType != "any" {
				if err := v.checkHashableElemType(targetSt.listElemType, ex.TypeLine, ex.TypeCol, "as "+displayTarget, make(map[string]bool)); err != nil {
					return err
				}
			}
			return nil
		}
		isLoadCall := false
		if call, isCall := ex.Target.(*CallExpr); isCall && call.Module == "" && call.Callee == "load" {
			isLoadCall = true
		}
		if ex.Fallback != nil && isLoadCall && (ex.TypeName == "text" || ex.TypeName == "bytes") {
			if err := v.checkExpr(ex.Fallback); err != nil {
				return err
			}
			if err := v.checkNotCondition(ex.Fallback); err != nil {
				return err
			}
			if err := v.checkNotVoidValue(ex.Fallback); err != nil {
				return err
			}
			if !v.inErrorTestExpr {
				if ex.TypeName == "text" {
					if err := v.checkTypedElementValue("text", ex.Fallback, "use as fallback in", "load"); err != nil {
						return err
					}
				} else {
					fbSt := v.inferExprTypeState(ex.Fallback)
					if fbSt.effectiveContainerKind() != "sequence" || fbSt.listElemType != "number" {
						return newError(
							"TypeError",
							ex.OrLine,
							ex.OrCol,
							v.source,
							"'load ... as bytes or' fallback must be a sequence of numbers",
							"Example: load \"./blob.bin\" as bytes or sequence of number",
						)
					}
				}
			}
			return nil
		}
		if ex.Fallback != nil && (ex.TypeName == "json" || ex.TypeName == "csv" || ex.TypeName == "bytes" || isLoadCall) {
			if err := v.checkExpr(ex.Fallback); err != nil {
				return err
			}
			if err := v.checkNotCondition(ex.Fallback); err != nil {
				return err
			}
			if !v.inErrorTestExpr {
				if isLoadCall {
					return newError(
						"TypeError",
						ex.OrLine,
						ex.OrCol,
						v.source,
						fmt.Sprintf("'or' fallback cannot be used with 'load ... as %s'", ex.TypeName),
						"Handle file loading errors separately; 'or' fallbacks are for value conversions.",
					)
				}
				return newError(
					"TypeError",
					ex.OrLine,
					ex.OrCol,
					v.source,
					fmt.Sprintf("'or' fallback cannot be used with 'as %s'", ex.TypeName),
					fmt.Sprintf("'as %s' does not support 'or' fallbacks.", ex.TypeName),
				)
			}
			return nil
		}
		switch ex.TypeName {
		case "bytes":
			if !isLoadCall && !v.inErrorTestExpr {
				return newError(
					"TypeError",
					ex.TypeLine,
					ex.TypeCol,
					v.source,
					"Target type \"bytes\" can only be used with 'load <path> as bytes' or 'save <path> <data> as bytes'",
					"Write: load \"./path\" as bytes",
				)
			}
			return nil
		case "json":
			if isLoadCall {
				return nil
			}
			if !v.inErrorTestExpr {
				if isConditionExpr(ex.Target) {
					return newError("TypeError", ex.TypeLine, ex.TypeCol, v.source, "Conditions cannot be formatted with 'as json'", "Model states with explicit union types or records.")
				}
				targetSt := v.inferExprTypeState(ex.Target)
				if targetSt.exactBaseType == "number" {
					return newError(
						"TypeError",
						ex.TypeLine,
						ex.TypeCol,
						v.source,
						"Cannot format number with 'as json'",
						"Use '<num> as text' for numbers, or pass a record, list, map, or JSON text to 'as json'.",
					)
				}
				if targetSt.inboxElemType != "" {
					return newError(
						"TypeError",
						ex.TypeLine,
						ex.TypeCol,
						v.source,
						"Cannot format inbox with 'as json'",
						"Pass JSON text to parse, or a record, list, or map to serialize with 'as json'.",
					)
				}
				if targetSt.isGrid() {
					return newError(
						"TypeError",
						ex.TypeLine,
						ex.TypeCol,
						v.source,
						"Cannot format grid with 'as json'",
						"Convert cells with 'filter <grid> where ...' or 'for each in <grid>' if you need JSON output.",
					)
				}
				if targetSt.isMap() {
					if err := v.checkJSONMapKeyType(targetSt.mapKeyType, ex.TypeLine, ex.TypeCol, "as json"); err != nil {
						return err
					}
				}
			}
			return nil
		case "csv":
			if isLoadCall {
				return nil
			}
			if !v.inErrorTestExpr {
				return v.checkCSVFormatArg(ex.Target, ex.TypeLine, ex.TypeCol)
			}
			return nil
		}
		if isLoadCall && ex.TypeName == "text" {
			return nil
		}
		if err := v.validateTypeTarget(ex.TypeName, ex.TypeLine, ex.TypeCol, "as", false); err != nil {
			return err
		}
		if ex.Fallback != nil {
			return v.checkCastFallback(ex)
		}
		if !v.inErrorTestExpr {
			targetSt := v.inferExprTypeState(ex.Target)
			if ex.TypeName == "number" || ex.TypeName == "text" {
				if targetSt.exactRecord != "" {
					return newError(
						"TypeError",
						ex.TypeLine,
						ex.TypeCol,
						v.source,
						fmt.Sprintf("Cannot convert %s to %s", targetSt.exactRecord, ex.TypeName),
						fmt.Sprintf("Only atomic values (text, number) or scalar sequences can be cast with 'as %s'.", ex.TypeName),
					)
				}
				if targetSt.isMap() || targetSt.isGrid() || targetSt.containerKind == "set" || targetSt.containerKind == "bag" {
					return newError(
						"TypeError",
						ex.TypeLine,
						ex.TypeCol,
						v.source,
						fmt.Sprintf("Cannot convert %s to %s", targetSt.effectiveContainerKind(), ex.TypeName),
						fmt.Sprintf("Only atomic values (text, number) or scalar sequences can be cast with 'as %s'.", ex.TypeName),
					)
				}
				if targetSt.listElemType != "" && targetSt.listElemType != "any" && v.known[targetSt.listElemType].isRecord {
					return newError(
						"TypeError",
						ex.TypeLine,
						ex.TypeCol,
						v.source,
						fmt.Sprintf("Cannot convert sequence of %s to %s", targetSt.listElemType, ex.TypeName),
						"Sequences of records cannot be cast to scalar types.",
					)
				}
			} else if uVariants, isUnion := v.resolvedUnions[ex.TypeName]; isUnion {
				if targetSt.listElemType != "" && targetSt.listElemType != "any" && v.known[targetSt.listElemType].isRecord {
					recInUnion := false
					for _, uv := range uVariants {
						if uv.kind == variantRecord && uv.recordName == targetSt.listElemType {
							recInUnion = true
							break
						}
					}
					if !recInUnion {
						return newError(
							"TypeError",
							ex.TypeLine,
							ex.TypeCol,
							v.source,
							fmt.Sprintf("Cannot validate sequence of %s as union %q", targetSt.listElemType, ex.TypeName),
							fmt.Sprintf("Sequence element type %q does not match any variant of %s.", targetSt.listElemType, ex.TypeName),
						)
					}
				}
			}
		}
		return nil

	case *MapExpr:
		if err := v.validateTypeTarget(ex.ValType, ex.ValTypeLine, ex.ValTypeCol, "map of", false); err != nil {
			return err
		}
		if err := v.validateTypeTarget(ex.KeyType, ex.KeyTypeLine, ex.KeyTypeCol, "map ... by", false); err != nil {
			return err
		}
		if !v.inErrorTestExpr {
			if err := v.checkHashableElemType(ex.KeyType, ex.KeyTypeLine, ex.KeyTypeCol, "map key", make(map[string]bool)); err != nil {
				return err
			}
		}
		seenKeys := make(map[string]int, len(ex.Entries))
		for _, ent := range ex.Entries {
			if err := v.checkExpr(ent.Key); err != nil {
				return err
			}
			if err := v.checkNotCondition(ent.Key); err != nil {
				return err
			}
			if err := v.checkNotVoidValue(ent.Key); err != nil {
				return err
			}
			if err := v.checkNotBareMapEntry(ent.Key); err != nil {
				return err
			}
			if err := v.checkExpr(ent.Value); err != nil {
				return err
			}
			if err := v.checkNotCondition(ent.Value); err != nil {
				return err
			}
			if err := v.checkNotVoidValue(ent.Value); err != nil {
				return err
			}
			if err := v.checkNotBareMapEntry(ent.Value); err != nil {
				return err
			}
			if !v.inErrorTestExpr {
				if err := v.checkTypedElementValue(ex.KeyType, ent.Key, "use as key in", "map"); err != nil {
					return err
				}
				if err := v.checkTypedElementValue(ex.ValType, ent.Value, "store in", "map"); err != nil {
					return err
				}
				if litSig, ok := v.staticMapKeySig(ent.Key); ok {
					if prevLine, dup := seenKeys[litSig]; dup {
						return newError(
							"TypeError",
							ent.Line,
							ent.Col,
							v.source,
							fmt.Sprintf("Duplicate key in map literal (already defined at line %d)", prevLine),
							"Each key in a 'map of ... by ... with ... end' literal must be unique.",
						)
					}
					seenKeys[litSig] = ent.Line
				}
			}
		}
		return nil

	case *GridExpr:
		if ex.WidthExpr != nil && ex.HeightExpr != nil {
			if err := v.checkExpr(ex.WidthExpr); err != nil {
				return err
			}
			if err := v.checkNotCondition(ex.WidthExpr); err != nil {
				return err
			}
			if err := v.checkNotVoidValue(ex.WidthExpr); err != nil {
				return err
			}
			if err := v.checkExpr(ex.HeightExpr); err != nil {
				return err
			}
			if err := v.checkNotCondition(ex.HeightExpr); err != nil {
				return err
			}
			if err := v.checkNotVoidValue(ex.HeightExpr); err != nil {
				return err
			}
			if err := v.checkExpr(ex.FillExpr); err != nil {
				return err
			}
			if err := v.checkNotCondition(ex.FillExpr); err != nil {
				return err
			}
			if err := v.checkNotVoidValue(ex.FillExpr); err != nil {
				return err
			}
			if err := v.checkNotBareMapEntry(ex.FillExpr); err != nil {
				return err
			}
			if !v.inErrorTestExpr {
				if err := v.checkTypedElementValue("number", ex.WidthExpr, "set width of", "grid"); err != nil {
					return err
				}
				if err := v.checkTypedElementValue("number", ex.HeightExpr, "set height of", "grid"); err != nil {
					return err
				}
			}
			return nil
		}
		if err := v.validateTypeTarget(ex.ElemType, ex.ElemTypeLine, ex.ElemTypeCol, "grid of", false); err != nil {
			return err
		}
		for _, row := range ex.Rows {
			for _, cell := range row {
				if err := v.checkExpr(cell); err != nil {
					return err
				}
				if err := v.checkNotCondition(cell); err != nil {
					return err
				}
				if err := v.checkNotVoidValue(cell); err != nil {
					return err
				}
				if err := v.checkNotBareMapEntry(cell); err != nil {
					return err
				}
				if !v.inErrorTestExpr {
					if err := v.checkTypedElementValue(ex.ElemType, cell, "store in", "grid"); err != nil {
						return err
					}
				}
			}
		}
		return nil

	case *TypedSequenceExpr:
		for _, row := range ex.Rows {
			for _, upd := range row {
				if err := v.checkExpr(upd.Value); err != nil {
					return err
				}
				if err := v.checkNotCondition(upd.Value); err != nil {
					return err
				}
			}
		}
		cKind := ex.ContainerKind()
		requireRecord := len(ex.Rows) > 0
		if err := v.validateTypeTarget(ex.ElemType, ex.TypeLine, ex.TypeCol, cKind+" of", requireRecord); err != nil {
			return err
		}
		if !v.inErrorTestExpr && (cKind == "set" || cKind == "bag") {
			if err := v.checkHashableElemType(ex.ElemType, ex.TypeLine, ex.TypeCol, cKind+" of", make(map[string]bool)); err != nil {
				return err
			}
		}
		if !v.inErrorTestExpr && len(ex.Rows) > 0 && v.defs[ex.ElemType] != nil {
			for _, row := range ex.Rows {
				for _, upd := range row {
					if err := v.checkNotRequiredRecordPrototype(upd.Value); err != nil {
						return err
					}
				}
				if err := v.checkRecordRequiredFieldsSet(ex.ElemType, row, ex.Line, ex.Col); err != nil {
					return err
				}
				if err := v.checkRecordWithUpdates(ex.ElemType, row, ex.Line, ex.Col); err != nil {
					return err
				}
			}
		}
		return nil

	case *SequenceExpr:
		cKind := ex.ContainerKind()
		for _, el := range ex.Elements {
			if err := v.checkExpr(el); err != nil {
				return err
			}
			if err := v.checkNotCondition(el); err != nil {
				return err
			}
			if err := v.checkNotVoidValue(el); err != nil {
				return err
			}
			if err := v.checkNotRequiredRecordPrototype(el); err != nil {
				return err
			}
			if !v.inErrorTestExpr && (cKind == "set" || cKind == "bag") {
				elSt := v.inferExprTypeState(el)
				if err := v.checkHashableTypeState(elSt, el, cKind); err != nil {
					return err
				}
			}
		}

	case *InterpStringExpr:
		for _, p := range ex.Parts {
			if p.IsExpr {
				if err := v.checkExpr(p.Expr); err != nil {
					return err
				}
				if err := v.checkNotCondition(p.Expr); err != nil {
					return err
				}
				if err := v.checkNotVoidValue(p.Expr); err != nil {
					return err
				}
			}
		}

	case *UnaryExpr:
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

	case *BinaryExpr:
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
		if err := v.checkExpr(ex.Right); err != nil {
			return err
		}
		if err := v.checkNotCondition(ex.Right); err != nil {
			return err
		}
		if err := v.checkNotVoidValue(ex.Right); err != nil {
			return err
		}
		if (ex.Op == "is" || ex.Op == "is not") && !v.inErrorTestExpr {
			return v.checkUnionLiteralComparison(ex)
		}
		if !v.inErrorTestExpr && (ex.Op == "+" || ex.Op == "-" || ex.Op == "*" || ex.Op == "/" || ex.Op == "%") {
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
			} else if (leftSt.isGrid() && rightSt.effectiveContainerKind() == "sequence") || (rightSt.isGrid() && leftSt.effectiveContainerKind() == "sequence") {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot apply %q between grid and sequence", ex.Op),
					"Grid arithmetic only supports grid-with-grid or grid-with-number.",
				)
			}
		}
		return nil

	case *TypeCheckExpr:
		return v.checkExpr(ex.Target)

	case *FieldExpr:
		if err := v.checkExpr(ex.Target); err != nil {
			return err
		}
		if id, ok := ex.Target.(*IdentExpr); ok {
			if _, isMod := v.modules[id.Name]; isMod {
				// Module-qualified reference (`mod.Type` or `mod.const`).
			} else if err := v.checkNotRequiredRecordPrototype(ex.Target); err != nil {
				return err
			}
		} else if err := v.checkNotRequiredRecordPrototype(ex.Target); err != nil {
			return err
		}
		if v.inErrorTestExpr {
			return nil
		}
		if id, ok := ex.Target.(*IdentExpr); ok {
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
				if err := v.checkFieldAccessOnState(st, id.Name, ex); err != nil {
					return err
				}
			}
		} else {
			targetSt := v.inferExprTypeState(ex.Target)
			if err := v.checkFieldAccessOnState(targetSt, "", ex); err != nil {
				return err
			}
		}
		return nil

	case *LookupExpr:
		if err := v.checkExpr(ex.Target); err != nil {
			return err
		}
		if err := v.checkNotCondition(ex.Target); err != nil {
			return err
		}
		if err := v.checkNotVoidValue(ex.Target); err != nil {
			return err
		}
		if !v.inErrorTestExpr {
			tSt := v.inferExprTypeState(ex.Target)
			if tSt.isSetOrBag() {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot index unordered %s with '%s'", tSt.effectiveContainerKind(), ex.Kind),
					"Use 'contains <c> <item>' or convert to a sequence with 'sort <c>' first.",
				)
			}
			if tSt.isMap() && (ex.Kind == "first" || ex.Kind == "last") {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot use '%s' on unordered map", ex.Kind),
					"Use 'get <map> <key> [or <fallback>]' to look up a key, or 'keys <map>' / '<map> as bag'.",
				)
			}
			if tSt.isGrid() {
				if ex.Kind == "first" || ex.Kind == "last" {
					return newError(
						"TypeError",
						ex.Line,
						ex.Col,
						v.source,
						fmt.Sprintf("Cannot use '%s' on a grid", ex.Kind),
						"Use 'get <grid> <x> <y> [or <fallback>]' to look up a cell by 1-based coordinates.",
					)
				}
				if ex.Index2 == nil {
					return newError(
						"TypeError",
						ex.Line,
						ex.Col,
						v.source,
						"'get' on a grid requires two coordinates: x and y",
						"Write: get <grid> <x> <y> [or <fallback>]",
					)
				}
			} else if ex.Index2 != nil && hasConcreteTypeInfo(tSt) {
				targetKind := v.staticConcreteType(tSt)
				if targetKind == "" {
					targetKind = "non-grid value"
				}
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot use 2D coordinates with 'get' on %s", targetKind),
					"Two-coordinate lookup 'get <grid> <x> <y>' is only supported on grids.",
				)
			}
		}
		if ex.Index != nil {
			if err := v.checkExpr(ex.Index); err != nil {
				return err
			}
			if err := v.checkNotCondition(ex.Index); err != nil {
				return err
			}
			if err := v.checkNotVoidValue(ex.Index); err != nil {
				return err
			}
			if !v.inErrorTestExpr {
				tSt := v.inferExprTypeState(ex.Target)
				if tSt.isMap() {
					if err := v.checkTypedElementValue(tSt.mapKeyType, ex.Index, "look up in", "map"); err != nil {
						return err
					}
				} else if tSt.isGrid() {
					if err := v.checkTypedElementValue("number", ex.Index, "use as x coordinate in", "grid"); err != nil {
						return err
					}
				}
			}
		}
		if ex.Index2 != nil {
			if err := v.checkExpr(ex.Index2); err != nil {
				return err
			}
			if err := v.checkNotCondition(ex.Index2); err != nil {
				return err
			}
			if err := v.checkNotVoidValue(ex.Index2); err != nil {
				return err
			}
			if !v.inErrorTestExpr {
				if err := v.checkTypedElementValue("number", ex.Index2, "use as y coordinate in", "grid"); err != nil {
					return err
				}
			}
		}
		if ex.Fallback != nil {
			if err := v.checkExpr(ex.Fallback); err != nil {
				return err
			}
			if err := v.checkNotCondition(ex.Fallback); err != nil {
				return err
			}
			if err := v.checkNotVoidValue(ex.Fallback); err != nil {
				return err
			}
			if !v.inErrorTestExpr {
				targetSt := v.inferExprTypeState(ex.Target)
				if targetSt.listElemType != "" && targetSt.listElemType != "any" && targetSt.listElemType != "map" && !strings.HasPrefix(targetSt.listElemType, "sequence<") {
					if err := v.checkTypedElementValue(targetSt.listElemType, ex.Fallback, "use as fallback in", "sequence"); err != nil {
						return err
					}
				} else if targetSt.exactBaseType == "text" {
					if err := v.checkTypedElementValue("text", ex.Fallback, "use as fallback in", "text"); err != nil {
						return err
					}
				}
			}
		}
		return nil

	case *WithExpr:
		if err := v.checkExpr(ex.Base); err != nil {
			return err
		}
		if id, ok := ex.Base.(*IdentExpr); ok {
			if mod, isMod := v.modules[id.Name]; isMod {
				hint := "'with' is exclusively for 'def' records."
				if mod.defs[id.Name] != nil {
					hint = fmt.Sprintf("Use '%s.%s with ...' to instantiate the module's blueprint.", id.Name, id.Name)
				}
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot use 'with' on module %q", id.Name),
					hint,
				)
			}
		}
		baseSt := v.inferExprTypeState(ex.Base)
		if !v.inErrorTestExpr && baseSt.isMapEntry {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"Cannot use 'with' on map entry 'it'",
				"'with' is exclusively for 'def' records; access 'it.key' and 'it.value' instead.",
			)
		}
		if !v.inErrorTestExpr && baseSt.isGridCell {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"Cannot use 'with' on grid cell 'it'",
				"'with' is exclusively for 'def' records; access 'it.x', 'it.y', and 'it.value' instead.",
			)
		}
		if !v.inErrorTestExpr && baseSt.listElemType != "" {
			cKind := baseSt.effectiveContainerKind()
			hint := "Use 'update <seq> <pos> <val>' for positional sequence updates; 'with' is exclusively for 'def' records."
			switch cKind {
			case "set", "bag":
				hint = "Use 'include' or 'exclude' to modify a set or bag, or 'update <c> [where ...] with ...' for record fields."
			case "map":
				hint = "Use 'insert <map> <key> <val>' or 'update <map> <key> <val>' to modify a map; 'with' is exclusively for 'def' records."
			case "grid":
				hint = "Use 'update <grid> <x> <y> <val>' to update a cell; 'with' is exclusively for 'def' records."
			}
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("Cannot use 'with' on %s", cKind),
				hint,
			)
		}
		for _, upd := range ex.Updates {
			if err := v.checkExpr(upd.Value); err != nil {
				return err
			}
			if err := v.checkNotCondition(upd.Value); err != nil {
				return err
			}
			if err := v.checkNotVoidValue(upd.Value); err != nil {
				return err
			}
			if err := v.checkNotRequiredRecordPrototype(upd.Value); err != nil {
				return err
			}
		}
		if !v.inErrorTestExpr && baseSt.exactRecord != "" && v.defs[baseSt.exactRecord] != nil {
			if v.isRecordPrototypeExpr(ex.Base) {
				if err := v.checkRecordRequiredFieldsSet(baseSt.exactRecord, ex.Updates, ex.Line, ex.Col); err != nil {
					return err
				}
			}
			return v.checkRecordWithUpdates(baseSt.exactRecord, ex.Updates, ex.Line, ex.Col)
		}

	case *UpdateExpr:
		if err := v.checkExpr(ex.Target); err != nil {
			return err
		}
		if err := v.checkNotCondition(ex.Target); err != nil {
			return err
		}
		if err := v.checkNotVoidValue(ex.Target); err != nil {
			return err
		}
		targetSt := v.inferExprTypeState(ex.Target)
		if ex.Index != nil {
			if err := v.checkExpr(ex.Index); err != nil {
				return err
			}
			if err := v.checkNotCondition(ex.Index); err != nil {
				return err
			}
			if err := v.checkNotVoidValue(ex.Index); err != nil {
				return err
			}
			if ex.Index2 != nil {
				if err := v.checkExpr(ex.Index2); err != nil {
					return err
				}
				if err := v.checkNotCondition(ex.Index2); err != nil {
					return err
				}
				if err := v.checkNotVoidValue(ex.Index2); err != nil {
					return err
				}
			}
			if err := v.checkExpr(ex.Val); err != nil {
				return err
			}
			if err := v.checkNotCondition(ex.Val); err != nil {
				return err
			}
			if err := v.checkNotVoidValue(ex.Val); err != nil {
				return err
			}
			if !v.inErrorTestExpr {
				if targetSt.isSetOrBag() {
					return newError(
						"TypeError",
						ex.Line,
						ex.Col,
						v.source,
						fmt.Sprintf("Cannot update unordered %s by position", targetSt.effectiveContainerKind()),
						"Use 'include' or 'exclude' to modify a set or bag.",
					)
				}
				if targetSt.exactRecord != "" || targetSt.exactNonRecord || targetSt.unionName != "" || targetSt.inboxElemType != "" {
					return newError(
						"TypeError",
						ex.Line,
						ex.Col,
						v.source,
						"'update <seq> <pos> <val>' requires a sequence or map",
						"Pass a sequence or map to 'update', or write 'rec with field = val' for a record.",
					)
				}
				if targetSt.isMap() {
					if ex.Index2 != nil {
						return newError(
							"TypeError",
							ex.Line,
							ex.Col,
							v.source,
							"Cannot use 2D coordinates with 'update' on a map",
							"Use 'update <map> <key> <val>' for maps.",
						)
					}
					if err := v.checkTypedElementValue(targetSt.mapKeyType, ex.Index, "update key in", "map"); err != nil {
						return err
					}
					if err := v.checkTypedElementValue(targetSt.listElemType, ex.Val, "assign value in", "map"); err != nil {
						return err
					}
					return nil
				}
				if targetSt.isGrid() {
					if ex.Index2 == nil {
						return newError(
							"TypeError",
							ex.Line,
							ex.Col,
							v.source,
							"'update' on a grid requires two coordinates: x and y",
							"Write: update <grid> <x> <y> <val>",
						)
					}
					if err := v.checkTypedElementValue("number", ex.Index, "use as x coordinate in", "grid"); err != nil {
						return err
					}
					if err := v.checkTypedElementValue("number", ex.Index2, "use as y coordinate in", "grid"); err != nil {
						return err
					}
					if targetSt.listElemType != "" && targetSt.listElemType != "any" {
						if err := v.checkTypedElementValue(targetSt.listElemType, ex.Val, "assign", "grid"); err != nil {
							return err
						}
					}
					return nil
				}
				if ex.Index2 != nil {
					if !hasConcreteTypeInfo(targetSt) {
						return nil
					}
					return newError(
						"TypeError",
						ex.Line,
						ex.Col,
						v.source,
						"2D coordinate 'update <target> <x> <y> <val>' is only supported on grids",
						"Use 'update <seq> <pos> <val>' for sequences.",
					)
				}
				idxSt := v.inferExprTypeState(ex.Index)
				badIdx := (idxSt.exactBaseType != "" && idxSt.exactBaseType != "number") ||
					idxSt.exactRecord != "" || idxSt.listElemType != "" || idxSt.inboxElemType != ""
				if !badIdx && (idxSt.unionName != "" || idxSt.inlineUnionLabel != "") {
					if ct := v.staticConcreteType(idxSt); ct != "" && ct != "number" {
						badIdx = true
					}
				}
				if badIdx {
					iLine, iCol := ex.Index.Pos()
					return newError(
						"TypeError",
						iLine,
						iCol,
						v.source,
						"Sequence position in 'update' must be a number",
						"Use a 1-based integer number, e.g. update xs 1 val or update xs (i + 1) val.",
					)
				}
				if targetSt.listElemType != "" && targetSt.listElemType != "any" && targetSt.listElemType != "sequence" && !strings.HasPrefix(targetSt.listElemType, "sequence<") {
					if err := v.checkTypedElementValue(targetSt.listElemType, ex.Val, "assign", "sequence"); err != nil {
						return err
					}
				}
			}
			return nil
		}
		if !v.inErrorTestExpr {
			if targetSt.exactRecord != "" || targetSt.exactNonRecord || targetSt.unionName != "" || targetSt.inboxElemType != "" {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"Cannot use 'update' on non-list value",
					"'update' requires a list of 'def' records, e.g.: update users where it.role is \"guest\" with role = \"member\".",
				)
			}
			if targetSt.isMap() {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"Cannot use bulk 'update ... with' on a map",
					"Use 'update <map> <key> <val>' to update an existing key in a map.",
				)
			}
			if targetSt.isGrid() {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"Cannot use bulk 'update ... with' on a grid",
					"Use 'update <grid> <x> <y> <val>' to update a cell, or 'for each in <grid> -> ...' to transform a grid.",
				)
			}
			if targetSt.listElemType != "" && v.defs[targetSt.listElemType] == nil {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("'update' requires a list of 'def' records, got list of %s", targetSt.listElemType),
					"Construct a record list with 'list as <def> with ... end' or 'list rec1, rec2'.",
				)
			}
		}
		updateScope := v.pushScope()
		prevUnordered := v.unorderedIterDepth
		if targetSt.isSetOrBag() {
			v.unorderedIterDepth++
		} else {
			v.unorderedIterDepth = 0
		}
		if targetSt.listElemType != "" {
			updateScope.vars["it"] = v.typeStateFromName(targetSt.listElemType)
		} else {
			updateScope.vars["it"] = varTypeState{}
		}
		v.loopDepth++
		var updErr error
		if ex.Where != nil {
			if err := v.checkExpr(ex.Where); err != nil {
				updErr = err
			} else if err := v.checkMustBeCondition(ex.Where, "update ... where"); err != nil {
				updErr = err
			} else {
				v.applyCondNarrowing(updateScope, ex.Where, true)
			}
		}
		if updErr == nil {
			for _, upd := range ex.Updates {
				if err := v.checkExpr(upd.Value); err != nil {
					updErr = err
					break
				}
				if err := v.checkNotCondition(upd.Value); err != nil {
					updErr = err
					break
				}
				if err := v.checkNotVoidValue(upd.Value); err != nil {
					updErr = err
					break
				}
			}
		}
		if updErr == nil && !v.inErrorTestExpr && targetSt.listElemType != "" && v.defs[targetSt.listElemType] != nil {
			updErr = v.checkRecordWithUpdates(targetSt.listElemType, ex.Updates, ex.Line, ex.Col)
		}
		v.loopDepth--
		v.unorderedIterDepth = prevUnordered
		v.popScope()
		return updErr

	case *SortByExpr:
		if err := v.checkExpr(ex.Target); err != nil {
			return err
		}
		if err := v.checkNotCondition(ex.Target); err != nil {
			return err
		}
		if err := v.checkNotVoidValue(ex.Target); err != nil {
			return err
		}
		targetSt := v.inferExprTypeState(ex.Target)
		if !v.inErrorTestExpr {
			if targetSt.isGrid() {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"Cannot sort a grid directly",
					"Use 'filter <grid> where ...' or '<grid> as bag' first.",
				)
			}
			if targetSt.exactRecord != "" || targetSt.exactNonRecord || targetSt.unionName != "" || targetSt.inboxElemType != "" {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"'sort ... by' requires a list",
					"Write: sort <list> by <key1> [, <key2> ...]",
				)
			}
			if targetSt.listElemType == "list" {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"Cannot sort a list of lists",
					"Sort a list of records, maps, numbers, or text.",
				)
			}
		}
		sortScope := v.pushScope()
		prevUnordered := v.unorderedIterDepth
		if targetSt.isSetOrBag() || targetSt.isMap() {
			v.unorderedIterDepth++
		} else {
			v.unorderedIterDepth = 0
		}
		sortScope.vars["it"] = v.inferIterableElemState(ex.Target)
		v.loopDepth++
		var sortErr error
		for _, k := range ex.Keys {
			if err := v.checkExpr(k); err != nil {
				sortErr = err
				break
			}
			if err := v.checkNotCondition(k); err != nil {
				sortErr = err
				break
			}
			if err := v.checkNotVoidValue(k); err != nil {
				sortErr = err
				break
			}
			if !v.inErrorTestExpr {
				kSt := v.inferExprTypeState(k)
				kLine, kCol := k.Pos()
				_ = kSt
				_ = kLine
				_ = kCol
				if kSt.exactRecord != "" || kSt.listElemType != "" || kSt.inboxElemType != "" {
					sortErr = newError(
						"TypeError",
						kLine,
						kCol,
						v.source,
						fmt.Sprintf("'sort ... by' key must be number, text, or a scalar union, got %s", v.staticConcreteType(kSt)),
						"Project a scalar field or expression (e.g. 'it.score', 'it.name', or 'it.priority').",
					)
					break
				}
				var uVars []resolvedUnionVariant
				if len(kSt.inlineUnionVariants) > 0 {
					uVars = kSt.inlineUnionVariants
				} else if kSt.unionName != "" {
					uVars = v.resolvedUnions[kSt.unionName]
				}
				if len(uVars) > 0 {
					hasNum, hasText, hasRec := false, false, false
					for _, uv := range uVars {
						switch uv.kind {
						case variantRecord:
							hasRec = true
						case variantNumberLit:
							hasNum = true
						case variantStringLit:
							hasText = true
						case variantBaseType:
							switch uv.baseType {
							case "number":
								hasNum = true
							case "text":
								hasText = true
							}
						}
					}
					if hasRec || (hasNum && hasText) {
						sortErr = newError(
							"TypeError",
							kLine,
							kCol,
							v.source,
							"Cannot sort by mixed or record-containing union key",
							"Project a pure number, text, or single-kind scalar union key.",
						)
						break
					}
				}
			}
		}
		v.loopDepth--
		v.unorderedIterDepth = prevUnordered
		v.popScope()
		return sortErr

	case *WhereExpr:
		if err := v.checkExpr(ex.Target); err != nil {
			return err
		}
		targetSt := v.inferExprTypeState(ex.Target)
		if !v.inErrorTestExpr && (targetSt.exactRecord != "" || targetSt.exactNonRecord || targetSt.unionName != "") {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"Cannot use 'where' on non-list value",
				"'where' filters a list, e.g.: orders where it.amount > 50.",
			)
		}
		whereScope := v.pushScope()
		prevUnordered := v.unorderedIterDepth
		if targetSt.isUnorderedContainer() {
			v.unorderedIterDepth++
		} else {
			v.unorderedIterDepth = 0
		}
		whereScope.vars["it"] = v.inferIterableElemState(ex.Target)
		v.loopDepth++
		var condErr error
		for _, cond := range ex.Conditions {
			if err := v.checkExpr(cond); err != nil {
				condErr = err
				break
			}
			if err := v.checkMustBeCondition(cond, "where"); err != nil {
				condErr = err
				break
			}
			v.applyCondNarrowing(whereScope, cond, true)
		}
		v.loopDepth--
		v.unorderedIterDepth = prevUnordered
		v.popScope()
		return condErr

	case *ProjectExpr:
		if err := v.checkExpr(ex.Source); err != nil {
			return err
		}
		sourceSt := v.inferExprTypeState(ex.Source)
		if !v.inErrorTestExpr && (sourceSt.exactRecord != "" || sourceSt.exactNonRecord || sourceSt.unionName != "" || sourceSt.inboxElemType != "") {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"Cannot project non-list value with '->'",
				"List projection '<list> -> <expr>' requires a list on the left.",
			)
		}
		projScope := v.pushScope()
		prevUnordered := v.unorderedIterDepth
		if sourceSt.isUnorderedContainer() {
			v.unorderedIterDepth++
		} else {
			v.unorderedIterDepth = 0
		}
		projScope.vars["it"] = v.inferIterableElemState(ex.Source)
		v.loopDepth++
		var bodyErr error
		if err := v.checkExpr(ex.Body); err != nil {
			bodyErr = err
		} else if err := v.checkNotCondition(ex.Body); err != nil {
			bodyErr = err
		} else if err := v.checkNotVoidValue(ex.Body); err != nil {
			bodyErr = err
		} else if err := v.checkNotBareMapEntry(ex.Body); err != nil {
			bodyErr = err
		}
		v.loopDepth--
		v.unorderedIterDepth = prevUnordered
		v.popScope()
		return bodyErr

	case *QuantifierExpr:
		if err := v.checkExpr(ex.Source); err != nil {
			return err
		}
		sourceSt := v.inferExprTypeState(ex.Source)
		if !v.inErrorTestExpr && (sourceSt.exactRecord != "" || sourceSt.exactNonRecord || sourceSt.unionName != "" || sourceSt.inboxElemType != "") {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("Cannot use '%s' on non-list value", ex.Kind),
				fmt.Sprintf("'%s <list> where <cond>' requires a list.", ex.Kind),
			)
		}
		qScope := v.pushScope()
		prevUnordered := v.unorderedIterDepth
		if sourceSt.isUnorderedContainer() {
			v.unorderedIterDepth++
		} else {
			v.unorderedIterDepth = 0
		}
		qScope.vars["it"] = v.inferIterableElemState(ex.Source)
		v.loopDepth++
		var condErr error
		if err := v.checkExpr(ex.Cond); err != nil {
			condErr = err
		} else if err := v.checkMustBeCondition(ex.Cond, ex.Kind); err != nil {
			condErr = err
		}
		v.loopDepth--
		v.unorderedIterDepth = prevUnordered
		v.popScope()
		return condErr

	case *MatchExpr:
		return v.checkMatchExpr(ex)

	case *SwarmLoopExpr:
		return v.checkSwarmLoopExpr(ex)

	case *NumberConstraintExpr:
		for _, b := range ex.Bounds {
			if err := v.checkExpr(b.Value); err != nil {
				return err
			}
		}
		return nil

	case *TextPatternExpr:
		return nil

	case *InboxExpr:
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

	case *IdentExpr:
		if (v.currentReturnFunc != nil || (v.inTestBlock && !v.allowTrailingValueExpr)) && v.consts[ex.Name] == 0 {
			if _, isType := v.known[ex.Name]; !isType {
				if _, isMod := v.modules[ex.Name]; !isMod {
					if _, isFn := v.funcDecls[ex.Name]; !isFn {
						foundLocal := false
						for cur := v.scope; cur != nil && cur != v.globalScope; cur = cur.parent {
							if _, ok := cur.vars[ex.Name]; ok {
								foundLocal = true
								break
							}
						}
						if !foundLocal {
							if _, inGlobal := v.globalScope.vars[ex.Name]; inGlobal {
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
						}
					}
				}
			}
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
			assignedLocal := false
			for cur := v.scope; cur != nil && cur != v.workerOuterScope; cur = cur.parent {
				if _, ok := cur.vars[ex.Name]; ok {
					assignedLocal = true
					break
				}
			}
			if !assignedLocal && v.workerOuterScope != nil {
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
			}
		}
		return nil

	case *CallExpr:
		if !v.allowInternalBuiltins && !v.inErrorTestExpr && ex.Module == "" {
			if publicAlt, isInternal := internalStdlibBuiltins[ex.Callee]; isInternal {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Internal built-in %q cannot be called directly; use %s instead", ex.Callee, publicAlt),
					fmt.Sprintf("Import the standard module and call %s.", publicAlt),
				)
			}
		}
		if v.swarmDepth > 0 && !v.inErrorTestExpr && ex.Module == "" {
			if ex.Callee == "ask" {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"'ask' cannot be used inside 'swarm loop'",
					"Read interactive input before 'swarm loop', not inside parallel workers.",
				)
			}
			if v.funcUsesSpawn(ex.Callee) {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot call %q inside 'swarm loop' because it uses 'spawn'; 'swarm loop' already runs iterations in parallel", ex.Callee),
					"Move 'spawn' outside 'swarm loop' or use top-level inbox pipelines.",
				)
			}
			if forbidden := v.funcUsesSwarmForbidden(ex.Callee); forbidden != "" {
				if forbidden == "ask" {
					return newError(
						"TypeError",
						ex.Line,
						ex.Col,
						v.source,
						fmt.Sprintf("Cannot call %q inside 'swarm for each in' because it uses 'ask'", ex.Callee),
						"Read interactive input before 'swarm for each in', not inside parallel workers.",
					)
				}
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot call %q inside 'swarm for each in' because it uses 'system:exit'", ex.Callee),
					"Return an outcome union/record from 'swarm for each in' and call 'system:exit' at the top level.",
				)
			}
		}
		if ex.Module != "" {
			mod, isMod := v.modules[ex.Module]
			if !isMod {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Unknown module %q", ex.Module),
					"Import the file module with 'import \"./file.ease\" as <alias>' first.",
				)
			}
			if mod.funcs[ex.Callee] == nil {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Module %q has no function %q", ex.Module, ex.Callee),
					fmt.Sprintf("Define 'to %s ...' in module %q.", ex.Callee, ex.Module),
				)
			}
			if !v.inErrorTestExpr && mod.origName == "screen" {
				if ex.Callee == "clear" && len(ex.Args) >= 2 {
					bgSt := v.inferExprTypeState(ex.Args[1])
					if bgSt.exactBaseType != "" && bgSt.exactBaseType != "text" {
						return newError(
							"TypeError",
							ex.Line,
							ex.Col,
							v.source,
							fmt.Sprintf("screen:clear requires a text color, got %s", bgSt.exactBaseType),
							"Pass a color name or hex string, e.g. 'screen:clear win \"#0f172a\"'.",
						)
					}
				}
				if ex.Callee == "draw" && len(ex.Args) >= 2 {
					isDrawableName := func(n string) bool {
						base := n
						if dot := strings.LastIndexByte(base, '.'); dot >= 0 {
							base = base[dot+1:]
						}
						switch base {
						case "box", "circle", "line", "triangle", "label", "shape", "drawable":
							return true
						}
						return false
					}
					dSt := v.inferExprTypeState(ex.Args[1])
					if dSt.exactBaseType != "" {
						return newError(
							"TypeError",
							ex.Line,
							ex.Col,
							v.source,
							fmt.Sprintf("screen:draw requires a screen drawable or list of drawables, got %s", dSt.exactBaseType),
							"Draw a screen.box, circle, line, triangle, label, or a list of them.",
						)
					}
					if dSt.exactRecord != "" && !isDrawableName(dSt.exactRecord) {
						return newError(
							"TypeError",
							ex.Line,
							ex.Col,
							v.source,
							fmt.Sprintf("screen:draw cannot draw record %q", dSt.exactRecord),
							"Draw a screen.box, circle, line, triangle, or label.",
						)
					}
					if dSt.listElemType != "" && !isDrawableName(dSt.listElemType) {
						return newError(
							"TypeError",
							ex.Line,
							ex.Col,
							v.source,
							fmt.Sprintf("screen:draw requires a list of drawables, got list of %s", dSt.listElemType),
							"Pass a list of screen.box, circle, line, triangle, label, or screen.drawable.",
						)
					}
				}
			}
		}
		isSystemExitCall := (ex.Module == "" && ex.Callee == "sys_exit")
		if !isSystemExitCall && ex.Module != "" {
			if mod, isMod := v.modules[ex.Module]; isMod && mod.origName == "system" && ex.Callee == "exit" {
				isSystemExitCall = true
			}
		}
		if v.swarmDepth > 0 && !v.inErrorTestExpr && isSystemExitCall {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"'system:exit' cannot be used inside 'swarm loop'",
				"Return an outcome union/record from 'swarm loop' and call 'system:exit' at the top level.",
			)
		}
		if !v.inErrorTestExpr && len(ex.Args) == 1 && isSystemExitCall {
			argSt := v.inferExprTypeState(ex.Args[0])
			if argSt.exactRecord != "" || argSt.listElemType != "" || argSt.inboxElemType != "" || (argSt.exactBaseType != "" && argSt.exactBaseType != "number" && argSt.exactBaseType != "text") {
				gotType := v.staticConcreteType(argSt)
				if gotType == "" {
					gotType = "value"
				}
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("'system:exit' expects a number (0..255, e.g. 'system.ok') or a non-empty text message, got %s", gotType),
					"Example: system:exit system.ok or system:exit \"Missing config\"",
				)
			}
		}
		if !v.inErrorTestExpr && len(ex.Args) == 1 && ex.Module != "" {
			if mod, isMod := v.modules[ex.Module]; isMod && mod.origName == "system" && ex.Callee == "run" {
				argSt := v.inferExprTypeState(ex.Args[0])
				wantRec := ex.Module + ".command"
				if argSt.exactNonRecord || argSt.exactBaseType != "" || argSt.listElemType != "" || argSt.inboxElemType != "" || (argSt.exactRecord != "" && argSt.exactRecord != wantRec) {
					gotType := v.staticConcreteType(argSt)
					if gotType == "" {
						gotType = "value"
					}
					return newError(
						"TypeError",
						ex.Line,
						ex.Col,
						v.source,
						fmt.Sprintf("'system:run' expects a '%s' record, got %s", wantRec, gotType),
						fmt.Sprintf("Pass '%s with program = \"...\"' to 'system:run'.", wantRec),
					)
				}
			}
		}
		if !v.inErrorTestExpr && ex.Module == "" && ex.Callee == "save" && len(ex.Args) == 2 {
			dataSt := v.inferExprTypeState(ex.Args[1])
			if dataSt.exactRecord != "" || dataSt.listElemType != "" || dataSt.unionName != "" || dataSt.inboxElemType != "" || (dataSt.exactBaseType != "" && dataSt.exactBaseType != "text") {
				gotType := "value"
				switch {
				case dataSt.exactRecord != "":
					gotType = dataSt.exactRecord
				case dataSt.listElemType != "":
					gotType = "list of " + dataSt.listElemType
				case dataSt.unionName != "":
					gotType = dataSt.unionName
				case dataSt.inboxElemType != "":
					gotType = "inbox"
				case dataSt.exactBaseType != "":
					gotType = dataSt.exactBaseType
				}
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot save %s without an explicit format; write 'save <path> <data> as json|csv|bytes'", gotType),
					"Add 'as json', 'as csv', or 'as bytes' after the data argument.",
				)
			}
		}
		if !v.inErrorTestExpr && ex.Module == "" && (ex.Callee == "sum" || ex.Callee == "avg") && len(ex.Args) >= 1 {
			argSt := v.inferExprTypeState(ex.Args[0])
			isParamAny := argSt.listElemType == "any" && v.exprDependsOnUnspecializedParam(ex.Args[0])
			isNumericElem := v.isNumericElemType(argSt.listElemType)
			if (!isParamAny && argSt.listElemType != "" && !isNumericElem) || argSt.exactRecord != "" {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("%s requires a list of numbers", ex.Callee),
					fmt.Sprintf("Pass a numeric list to '%s'.", ex.Callee),
				)
			}
		}
		if !v.inErrorTestExpr && ex.Module == "" && ex.Callee == "contains" && len(ex.Args) == 2 {
			if err := v.checkContainsCall(ex); err != nil {
				return err
			}
		}
		if !v.inErrorTestExpr && ex.Module == "" && ex.Callee == "count" && len(ex.Args) == 2 {
			cSt := v.inferExprTypeState(ex.Args[0])
			cKind := cSt.effectiveContainerKind()
			if cKind == "set" {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"'count' cannot be used on a set",
					"Use 'contains <set> <item>' to check membership in a set.",
				)
			}
			if cKind == "map" {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"'count' cannot be used on a map",
					"Use 'size <map>' for entry count or 'contains <map> <key>' to check key membership.",
				)
			}
			if cKind == "" && (cSt.exactRecord != "" || cSt.exactNonRecord || cSt.unionName != "" || cSt.inboxElemType != "") {
				got := v.staticConcreteType(cSt)
				if got == "" {
					got = "value"
				}
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("'count <container> <item>' requires a bag or sequence, got %s", got),
					"Use 'size <value>' for total length, or pass a bag or sequence to 'count <c> <item>'.",
				)
			}
			if cSt.listElemType != "" && cSt.listElemType != "any" {
				wantKind := cKind
				if wantKind == "" {
					wantKind = "sequence"
				}
				if err := v.checkTypedElementValue(cSt.listElemType, ex.Args[1], "count", wantKind); err != nil {
					return err
				}
			}
		}
		if !v.inErrorTestExpr && ex.Module == "" && (ex.Callee == "include" || ex.Callee == "exclude") && len(ex.Args) == 2 {
			cSt := v.inferExprTypeState(ex.Args[0])
			if cSt.effectiveContainerKind() == "sequence" {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot use '%s' on a sequence", ex.Callee),
					"Use 'append <seq> <item>' for sequences; 'include'/'exclude' are for sets and bags.",
				)
			}
			if cSt.isGrid() {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot use '%s' on a grid", ex.Callee),
					"Grids have fixed dimensions; use 'update <grid> <x> <y> <val>' to replace a cell.",
				)
			}
			if cSt.isMap() {
				if ex.Callee == "include" {
					return newError(
						"TypeError",
						ex.Line,
						ex.Col,
						v.source,
						"Cannot use 'include' on a map",
						"Use 'insert <map> <key> <val>' to add a new key-value pair.",
					)
				}
				return v.checkTypedElementValue(cSt.mapKeyType, ex.Args[1], "exclude", "map")
			}
			if !cSt.isSetOrBag() && (cSt.exactRecord != "" || cSt.exactNonRecord || cSt.unionName != "" || cSt.inboxElemType != "") {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("'%s' requires a set or bag as first argument", ex.Callee),
					fmt.Sprintf("Example: %s (set 1, 2) 3", ex.Callee),
				)
			}
			if cSt.listElemType != "" && cSt.listElemType != "any" {
				if err := v.checkTypedElementValue(cSt.listElemType, ex.Args[1], ex.Callee, cSt.effectiveContainerKind()); err != nil {
					return err
				}
			}
			if err := v.checkHashableTypeState(v.inferExprTypeState(ex.Args[1]), ex.Args[1], cSt.effectiveContainerKind()); err != nil {
				return err
			}
		}
		if !v.inErrorTestExpr && ex.Module == "" && ex.Callee == "insert" && len(ex.Args) == 3 {
			cSt := v.inferExprTypeState(ex.Args[0])
			if !cSt.isMap() {
				if hasConcreteTypeInfo(cSt) {
					return newError(
						"TypeError",
						ex.Line,
						ex.Col,
						v.source,
						fmt.Sprintf("'insert' requires a map as first argument, got %s", v.staticConcreteType(cSt)),
						"Use 'insert <map> <key> <val>' for maps, 'append' for sequences, or 'include' for sets/bags.",
					)
				}
			} else {
				if err := v.checkTypedElementValue(cSt.mapKeyType, ex.Args[1], "insert key into", "map"); err != nil {
					return err
				}
				if err := v.checkTypedElementValue(cSt.listElemType, ex.Args[2], "insert value into", "map"); err != nil {
					return err
				}
			}
		}
		if !v.inErrorTestExpr && ex.Module == "" && (ex.Callee == "keys") && len(ex.Args) == 1 {
			cSt := v.inferExprTypeState(ex.Args[0])
			if !cSt.isMap() && hasConcreteTypeInfo(cSt) {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("'%s' requires a map, got %s", ex.Callee, v.staticConcreteType(cSt)),
					fmt.Sprintf("Pass a typed map to '%s <map>'.", ex.Callee),
				)
			}
		}
		if !v.inErrorTestExpr && ex.Module == "" && ex.Callee == "fields" && len(ex.Args) == 1 {
			cSt := v.inferExprTypeState(ex.Args[0])
			if cSt.isMap() {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"'fields' cannot be used on a typed map",
					"Use 'keys <map>' to get the set of keys of a map.",
				)
			}
			if cSt.isGrid() {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"'fields' cannot be used on a grid",
					"Grids have '.width' and '.height' properties; use 'get <grid> <x> <y>' to access cells.",
				)
			}
		}
		if !v.inErrorTestExpr && ex.Module == "" && ex.Callee == "sort" && len(ex.Args) == 1 {
			cSt := v.inferExprTypeState(ex.Args[0])
			if cSt.isMap() {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"Cannot sort an unordered map without a 'by' clause",
					"Sorting a map requires a 'by' clause (e.g. 'sort m by it.value' or 'sort m by -it.value, it.key').",
				)
			}
			if cSt.isGrid() {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"Cannot sort a grid directly",
					"Use 'filter <grid> where ...' or '<grid> as bag' first.",
				)
			}
		}
		if !v.inErrorTestExpr && ex.Module == "" && ex.Callee == "merge" && len(ex.Args) == 2 {
			s0 := v.inferExprTypeState(ex.Args[0])
			s1 := v.inferExprTypeState(ex.Args[1])
			k0 := s0.effectiveContainerKind()
			k1 := s1.effectiveContainerKind()
			if k0 == "grid" || k1 == "grid" {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"Cannot use 'merge' on a grid",
					"Grids have fixed dimensions; use 'for each in <grid> -> ...' or arithmetic operators to combine grids.",
				)
			}
			if k0 == "sequence" || k1 == "sequence" {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"Cannot use 'merge' on a sequence",
					"Use 'concat <seq1> <seq2>' to combine two sequences; 'merge' is for sets, bags, and maps.",
				)
			}
			if (!s0.isSetOrBag() && !s0.isMap() && (s0.exactRecord != "" || s0.exactNonRecord || s0.unionName != "" || s0.inboxElemType != "")) ||
				(!s1.isSetOrBag() && !s1.isMap() && (s1.exactRecord != "" || s1.exactNonRecord || s1.unionName != "" || s1.inboxElemType != "")) {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					"'merge' requires two sets, two bags, or two maps",
					"Example: merge (set 1, 2) (set 2, 3) or merge map1 map2",
				)
			}
			if k0 != "" && k1 != "" && k0 != k1 {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot merge %s with %s", k0, k1),
					"Both arguments to 'merge' must have the same container kind (both set, both bag, or both map).",
				)
			}
			if s0.isMap() && s1.isMap() {
				if s0.mapKeyType != s1.mapKeyType || s0.listElemType != s1.listElemType {
					return newError(
						"TypeError",
						ex.Line,
						ex.Col,
						v.source,
						fmt.Sprintf("Cannot merge map of %s by %s with map of %s by %s", s0.listElemType, s0.mapKeyType, s1.listElemType, s1.mapKeyType),
						"Both maps in 'merge' must have identical value and key types.",
					)
				}
			} else if s0.listElemType != "" && s0.listElemType != "any" && s1.listElemType != "" && s1.listElemType != "any" && s0.listElemType != s1.listElemType {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot merge %s of %s with %s of %s", k0, s0.listElemType, k1, s1.listElemType),
					"Both containers in 'merge' must have compatible element types.",
				)
			}
		}
		if !v.inErrorTestExpr && ex.Module == "" && ex.Callee == "append" && len(ex.Args) >= 1 {
			if cSt := v.inferExprTypeState(ex.Args[0]); cSt.isSetOrBag() || cSt.isMap() || cSt.isGrid() {
				hint := "Use 'include <c> <item>' to add an element to a set or bag."
				if cSt.isMap() {
					hint = "Use 'insert <map> <key> <val>' to add a new key-value pair to a map."
				} else if cSt.isGrid() {
					hint = "Grids have fixed dimensions; use 'update <grid> <x> <y> <val>' to replace a cell."
				}
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot use 'append' on %s", cSt.effectiveContainerKind()),
					hint,
				)
			}
		}
		if !v.inErrorTestExpr && ex.Module == "" && ex.Callee == "concat" && len(ex.Args) == 2 {
			if s0 := v.inferExprTypeState(ex.Args[0]); s0.isSetOrBag() || s0.isMap() || s0.isGrid() {
				hint := "Use 'merge <c1> <c2>' to combine two sets, bags, or maps."
				if s0.isGrid() {
					hint = "Grids have fixed dimensions and cannot be concatenated."
				}
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot use 'concat' on %s", s0.effectiveContainerKind()),
					hint,
				)
			}
			if s1 := v.inferExprTypeState(ex.Args[1]); s1.isSetOrBag() || s1.isMap() || s1.isGrid() {
				hint := "Use 'merge <c1> <c2>' to combine two sets, bags, or maps."
				if s1.isGrid() {
					hint = "Grids have fixed dimensions and cannot be concatenated."
				}
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot use 'concat' on %s", s1.effectiveContainerKind()),
					hint,
				)
			}
		}
		if !v.inErrorTestExpr && ex.Module == "" && (ex.Callee == "slice" || ex.Callee == "join") && len(ex.Args) >= 1 {
			if cSt := v.inferExprTypeState(ex.Args[0]); cSt.isUnorderedContainer() || cSt.isGrid() {
				hint := fmt.Sprintf("Convert to an ordered sequence with 'sort <c>' before calling '%s'.", ex.Callee)
				if cSt.isMap() {
					hint = fmt.Sprintf("Maps are unordered; '%s' is only supported on sequences (or text for 'slice').", ex.Callee)
				} else if cSt.isGrid() {
					hint = fmt.Sprintf("Cannot use '%s' on a grid; use 'get <grid> <x> <y>' or 'filter <grid> where ...' instead.", ex.Callee)
				}
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot use '%s' on %s", ex.Callee, cSt.effectiveContainerKind()),
					hint,
				)
			}
		}
		if !v.inErrorTestExpr && ((ex.Module == "" && ex.Callee == "rand_shuffle") || (ex.Module != "" && v.modules[ex.Module].origName == "random" && ex.Callee == "shuffle")) && len(ex.Args) >= 1 {
			if cSt := v.inferExprTypeState(ex.Args[0]); cSt.isUnorderedContainer() {
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("Cannot use 'random:shuffle' on unordered %s", cSt.effectiveContainerKind()),
					"Unordered containers cannot be shuffled directly; use 'sort <c>' on a set/bag first.",
				)
			}
		}
		if !v.inErrorTestExpr && ex.Module == "" && ex.Callee == "put" && len(ex.Args) == 2 {
			inSt := v.inferExprTypeState(ex.Args[0])
			if inSt.inboxElemType == "" {
				if inSt.exactRecord != "" || inSt.exactNonRecord || inSt.unionName != "" || inSt.listElemType != "" || inSt.exactBaseType != "" {
					return newError(
						"TypeError",
						ex.Line,
						ex.Col,
						v.source,
						"'put' requires an inbox as first argument",
						"Create an inbox with 'ch = inbox of <type>' and write 'put ch val'.",
					)
				}
			} else if err := v.checkInboxElementType(inSt.inboxElemType, ex.Args[1]); err != nil {
				return err
			}
		}
		if !v.inErrorTestExpr && ex.Module == "" && ex.Callee == "close" && len(ex.Args) == 1 {
			inSt := v.inferExprTypeState(ex.Args[0])
			if inSt.inboxElemType == "" {
				if inSt.exactRecord != "" || inSt.exactNonRecord || inSt.unionName != "" || inSt.listElemType != "" || inSt.exactBaseType != "" {
					return newError(
						"TypeError",
						ex.Line,
						ex.Col,
						v.source,
						"'close' requires an inbox",
						"Pass an inbox created with 'inbox of <type>' to 'close'.",
					)
				}
			}
		}
		for _, arg := range ex.Args {
			if err := v.checkExpr(arg); err != nil {
				return err
			}
			if err := v.checkNotCondition(arg); err != nil {
				return err
			}
			if err := v.checkNotVoidValue(arg); err != nil {
				return err
			}
			if err := v.checkNotBareMapEntry(arg); err != nil {
				return err
			}
		}
		if !v.inErrorTestExpr {
			if err := v.checkCallSiteSpecialization(ex); err != nil {
				return err
			}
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
