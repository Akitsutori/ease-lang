package ease

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

func (ev *Evaluator) evalSequenceExpr(e *SequenceExpr, env *Env) (Value, error) {
	cKind := e.ContainerKind()
	items := make([]Value, len(e.Elements))
	for i, el := range e.Elements {
		v, err := ev.EvalExpr(el, env)
		if err != nil {
			return nil, err
		}
		items[i] = v
	}
	firstType := ""
	if len(items) > 0 {
		firstType = structuredTypeName(items[0])
		for i := 1; i < len(items); i++ {
			gotType := structuredTypeName(items[i])
			if gotType != firstType {
				line, col := e.Elements[i].Pos()
				return nil, newError(
					"TypeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Mixed types in '%s': expected %s, got %s", cKind, firstType, gotType),
					fmt.Sprintf("All elements in a '%s' must have the same type. Use 'def' records for structured data.", cKind),
				)
			}
		}
	}
	switch cKind {
	case "set":
		return NewSet(firstType, items...), nil
	case "bag":
		return NewBag(firstType, items...), nil
	default:
		return NewSequence(firstType, items...), nil
	}
}

func (ev *Evaluator) evalMapExpr(e *MapExpr, env *Env) (Value, error) {
	m := NewMap(e.KeyType, e.ValType)
	if u, ok := lookupUnion(env, e.ValType); ok && isTrueFalseUnion(u.Values) {
		m.ValIsBoolUnion = true
	}
	for _, ent := range e.Entries {
		kVal, err := ev.EvalExpr(ent.Key, env)
		if err != nil {
			return nil, err
		}
		if condErr := ev.checkNotConditionValue(kVal, ent.Line, ent.Col); condErr != nil {
			return nil, condErr
		}
		if !isHashableRuntimeValue(kVal) {
			return nil, newError("TypeError", ent.Line, ent.Col, ev.source, fmt.Sprintf("Map key must be hashable, got %s", TypeName(kVal)), "Use text, number, or hashable records/unions as map keys.")
		}
		if !matchesListElemType(kVal, e.KeyType, env) {
			return nil, newError("TypeError", ent.Line, ent.Col, ev.source, fmt.Sprintf("Map key expected %s, got %s (%s)", e.KeyType, TypeName(kVal), FormatValue(kVal)), fmt.Sprintf("Use a key of type %s.", e.KeyType))
		}
		vVal, err := ev.EvalExpr(ent.Value, env)
		if err != nil {
			return nil, err
		}
		if condErr := ev.checkNotConditionValue(vVal, ent.Line, ent.Col); condErr != nil {
			return nil, condErr
		}
		if !matchesListElemType(vVal, e.ValType, env) {
			return nil, newError("TypeError", ent.Line, ent.Col, ev.source, fmt.Sprintf("Map value expected %s, got %s (%s)", e.ValType, TypeName(vVal), FormatValue(vVal)), fmt.Sprintf("Use a value of type %s.", e.ValType))
		}
		next, inserted := m.Insert(kVal, vVal)
		if !inserted {
			return nil, newError(
				"RuntimeError",
				ent.Line,
				ent.Col,
				ev.source,
				fmt.Sprintf("Duplicate key %s in map literal", FormatValue(kVal)),
				"Each key in a 'map of ... by ... end' literal must be unique.",
			)
		}
		m = next
	}
	return m, nil
}

func (ev *Evaluator) evalGridDim(dimExpr Expr, axis string, line, col int, env *Env) (int, error) {
	val, err := ev.EvalExpr(dimExpr, env)
	if err != nil {
		return 0, err
	}
	f, ok := val.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
		return 0, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Grid %s dimension must be an integer, got %s", axis, FormatValue(val)), "Use an integer >= 1 for grid dimensions.")
	}
	if f < 1 || f > float64(maxListSize) {
		return 0, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Grid %s dimension %d must be >= 1 and <= %d", axis, int(f), maxListSize), "Grid dimensions must be >= 1 and total cells <= 1000000.")
	}
	return int(f), nil
}

func (ev *Evaluator) evalGridExpr(e *GridExpr, env *Env) (Value, error) {
	xDim, err := ev.evalGridDim(e.XExpr, "x", e.Line, e.Col, env)
	if err != nil {
		return nil, err
	}
	yDim, err := ev.evalGridDim(e.YExpr, "y", e.Line, e.Col, env)
	if err != nil {
		return nil, err
	}
	if dimErr := gridDimsError(xDim, yDim); dimErr != nil {
		return nil, newError("RuntimeError", e.Line, e.Col, ev.source, dimErr.Error(), "Grid dimensions must be >= 1 and total cells <= 1000000.")
	}
	if len(e.Rows) > 0 {
		if len(e.Rows) != yDim || len(e.Rows[0]) != xDim {
			return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid literal has %dx%d cells, expected %dx%d", len(e.Rows[0]), len(e.Rows), xDim, yDim), "Match the grid literal dimensions to the header '<x> <y>'.")
		}
		rows := make([][]Value, len(e.Rows))
		for rIdx, rowExprs := range e.Rows {
			rowVals := make([]Value, len(rowExprs))
			for cIdx, cellExpr := range rowExprs {
				cellVal, cellErr := ev.EvalExpr(cellExpr, env)
				if cellErr != nil {
					return nil, cellErr
				}
				if condErr := ev.checkNotConditionValue(cellVal, e.Line, e.Col); condErr != nil {
					return nil, condErr
				}
				if !matchesListElemType(cellVal, e.ElemType, env) {
					return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid element expected %s, got %s (%s)", e.ElemType, TypeName(cellVal), FormatValue(cellVal)), fmt.Sprintf("Use values of type %s in 'grid ... of %s'.", e.ElemType, e.ElemType))
				}
				rowVals[cIdx] = cellVal
			}
			rows[rIdx] = rowVals
		}
		gv, rowErr := NewGridFromRows(e.ElemType, rows)
		if rowErr != nil {
			return nil, newError("RuntimeError", e.Line, e.Col, ev.source, rowErr.Error(), "Ensure every row in the grid has the same number of elements.")
		}
		return gv, nil
	}
	var fillVal Value
	if e.FillExpr != nil {
		fillVal, err = ev.EvalExpr(e.FillExpr, env)
		if err != nil {
			return nil, err
		}
		if condErr := ev.checkNotConditionValue(fillVal, e.Line, e.Col); condErr != nil {
			return nil, condErr
		}
		if !matchesListElemType(fillVal, e.ElemType, env) {
			return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid fill expected %s, got %s (%s)", e.ElemType, TypeName(fillVal), FormatValue(fillVal)), fmt.Sprintf("Use a fill value of type %s.", e.ElemType))
		}
	} else {
		fillVal, err = ev.defaultValueForTypeName(e.ElemType, env, e.ElemTypeLine, e.ElemTypeCol)
		if err != nil {
			return nil, err
		}
	}
	gv, err := NewGridFill(e.ElemType, xDim, yDim, fillVal)
	if err != nil {
		return nil, newError("RuntimeError", e.Line, e.Col, ev.source, err.Error(), "Grid dimensions must be >= 1 and total cells <= 1000000.")
	}
	return gv, nil
}

func (ev *Evaluator) evalTypedSequenceExpr(e *TypedSequenceExpr, env *Env) (Value, error) {
	cKind := e.ContainerKind()
	if len(e.Rows) == 0 {
		if e.ElemType != "number" && e.ElemType != "text" {
			protoVal, ok := lookupTypeInEnv(ev.global, e.ElemType)
			if !ok {
				return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Unknown type %q in '%s of %s'", e.ElemType, cKind, e.ElemType), "Define a record with 'def', a union, or use 'number' / 'text'.")
			}
			_, isRec := protoVal.(*RecordValue)
			_, isUnion := protoVal.(*UnionValue)
			if !isRec && !isUnion {
				return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("%q is not a 'def' record or union type", e.ElemType), fmt.Sprintf("Use '%s of <def_name>' or '%s of number' / '%s of text'.", cKind, cKind, cKind))
			}
		}
		switch cKind {
		case "set":
			return NewSet(e.ElemType), nil
		case "bag":
			return NewBag(e.ElemType), nil
		default:
			return NewSequence(e.ElemType), nil
		}
	}
	protoVal, ok := lookupTypeInEnv(ev.global, e.ElemType)
	if !ok {
		return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Unknown record type %q in '%s of %s with'", e.ElemType, cKind, e.ElemType), "Define it first with 'def "+e.ElemType+" ... end'.")
	}
	rec, isRec := protoVal.(*RecordValue)
	if !isRec {
		return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("%q is not a 'def' record", e.ElemType), fmt.Sprintf("Only 'def' records can be used with '%s of ... with'.", cKind))
	}
	out := make([]Value, 0, len(e.Rows))
	for _, row := range e.Rows {
		inst, err := ev.cloneRecordWithUpdates(rec, row, env)
		if err != nil {
			return nil, err
		}
		out = append(out, inst)
	}
	switch cKind {
	case "set":
		return NewSet(e.ElemType, out...), nil
	case "bag":
		return NewBag(e.ElemType, out...), nil
	default:
		return NewSequence(e.ElemType, out...), nil
	}
}

func (ev *Evaluator) evalLookupFallback(e *LookupExpr, env *Env) (Value, error) {
	fb, fbErr := ev.EvalExpr(e.Fallback, env)
	if fbErr != nil {
		return nil, fbErr
	}
	if condErr := ev.checkNotConditionValue(fb, e.OrLine, e.OrCol); condErr != nil {
		return nil, condErr
	}
	return fb, nil
}

func (ev *Evaluator) evalLookupExpr(e *LookupExpr, env *Env) (Value, error) {
	targetVal, err := ev.EvalExpr(e.Target, env)
	if err != nil {
		return nil, err
	}
	if e.Kind == "first" || e.Kind == "last" {
		return ev.evalLookupFirstLast(e, targetVal, env)
	}

	idxVal, err := ev.EvalExpr(e.Index, env)
	if err != nil {
		return nil, err
	}
	if mv, isMap := targetVal.(*MapValue); isMap {
		return ev.evalLookupMap(e, mv, idxVal, env)
	}
	if mv, isMap := targetVal.(*RawMapValue); isMap {
		return ev.evalLookupRawMap(e, mv, idxVal, env)
	}
	if gv, ok := targetVal.(*GridValue); ok {
		return ev.evalLookupGrid(e, gv, idxVal, env)
	}
	if e.Index2 != nil {
		return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Cannot use 2D coordinates with 'get' on %s", TypeName(targetVal)), "Two-coordinate lookup 'get <grid> <x> <y>' is only supported on grids.")
	}
	return ev.evalLookupSeqOrText(e, targetVal, idxVal, env)
}

func (ev *Evaluator) evalLookupFirstLast(e *LookupExpr, targetVal Value, env *Env) (Value, error) {
	switch container := targetVal.(type) {
	case *SequenceValue:
		if container.Len() == 0 {
			if e.Fallback != nil {
				return ev.evalLookupFallback(e, env)
			}
			return nil, &lookupMissError{err: newError(
				"RuntimeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Cannot read '%s' from an empty sequence", e.Kind),
				fmt.Sprintf("Check 'size xs > 0' or provide a fallback: %s xs or <default>", e.Kind),
			)}
		}
		if e.Kind == "first" {
			return container.At(0), nil
		}
		return container.At(container.Len() - 1), nil
	case string:
		runes := []rune(container)
		if len(runes) == 0 {
			if e.Fallback != nil {
				return ev.evalLookupFallback(e, env)
			}
			return nil, &lookupMissError{err: newError(
				"RuntimeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Cannot read '%s' from an empty text", e.Kind),
				fmt.Sprintf("Check 'size s > 0' or provide a fallback: %s s or \"\"", e.Kind),
			)}
		}
		if e.Kind == "first" {
			return string(runes[0]), nil
		}
		return string(runes[len(runes)-1]), nil
	default:
		return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("'%s' requires a sequence or text, got %s", e.Kind, TypeName(targetVal)), "")
	}
}

func (ev *Evaluator) evalLookupMap(e *LookupExpr, mv *MapValue, idxVal Value, env *Env) (Value, error) {
	if !matchesListElemType(idxVal, mv.KeyType, env) && mv.KeyType != "" {
		return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Map lookup key expected %s, got %s", mv.KeyType, TypeName(idxVal)), fmt.Sprintf("Pass a key of type %s to 'get'.", mv.KeyType))
	}
	val, exists := mv.Get(idxVal)
	if !exists {
		if e.Fallback != nil {
			return ev.evalLookupFallback(e, env)
		}
		keyDisp := FormatValue(idxVal)
		if keyStr, isStr := idxVal.(string); isStr {
			keyDisp = fmt.Sprintf("%q", keyStr)
		}
		return nil, &lookupMissError{err: newError(
			"RuntimeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("Map has no key %s", keyDisp),
			"Use 'get <map> <key> or <fallback>' or check with 'contains <map> <key>'.",
		)}
	}
	return val, nil
}

func (ev *Evaluator) evalLookupRawMap(e *LookupExpr, mv *RawMapValue, idxVal Value, env *Env) (Value, error) {
	if keyStr, isStr := idxVal.(string); isStr {
		val, exists := mv.Fields[keyStr]
		if !exists {
			if e.Fallback != nil {
				return ev.evalLookupFallback(e, env)
			}
			return nil, &lookupMissError{err: newError(
				"RuntimeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Map has no key %q", keyStr),
				fmt.Sprintf("Available keys: %s.", strings.Join(mv.Order, ", ")),
			)}
		}
		return val, nil
	}
	idxFloat, ok := idxVal.(float64)
	if !ok || math.IsNaN(idxFloat) || math.IsInf(idxFloat, 0) || math.Trunc(idxFloat) != idxFloat {
		return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Map lookup key must be text or an integer column index, got %s", FormatValue(idxVal)), "Example: get row \"Product Name\" or get row 1")
	}
	idx := int(idxFloat)
	if idx < 1 || idx > len(mv.Order) {
		if e.Fallback != nil {
			return ev.evalLookupFallback(e, env)
		}
		return nil, &lookupMissError{err: indexOutOfRangeError("Column", "no columns", idx, len(mv.Order), e.Line, e.Col, ev.source)}
	}
	return mv.Fields[mv.Order[idx-1]], nil
}

func (ev *Evaluator) evalLookupGrid(e *LookupExpr, gv *GridValue, idxVal Value, env *Env) (Value, error) {
	if e.Index2 == nil {
		return nil, newError("TypeError", e.Line, e.Col, ev.source, "'get' on a grid requires two coordinates: x and y", "Write: get <grid> <x> <y> [or <fallback>]")
	}
	xFloat, ok := idxVal.(float64)
	if !ok || math.IsNaN(xFloat) || math.IsInf(xFloat, 0) || math.Trunc(xFloat) != xFloat {
		return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid x coordinate must be an integer, got %s", FormatValue(idxVal)), "Use 1-based integer coordinates: get <grid> <x> <y>.")
	}
	yVal, err := ev.EvalExpr(e.Index2, env)
	if err != nil {
		return nil, err
	}
	yFloat, ok := yVal.(float64)
	if !ok || math.IsNaN(yFloat) || math.IsInf(yFloat, 0) || math.Trunc(yFloat) != yFloat {
		return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid y coordinate must be an integer, got %s", FormatValue(yVal)), "Use 1-based integer coordinates: get <grid> <x> <y>.")
	}
	x, y := int(xFloat), int(yFloat)
	val, inBounds := gv.At(x, y)
	if !inBounds {
		if e.Fallback != nil {
			return ev.evalLookupFallback(e, env)
		}
		return nil, &lookupMissError{err: newError(
			"RuntimeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("Grid coordinates (%d, %d) out of range for %dx%d grid", x, y, gv.Width, gv.Height),
			"Grid coordinates are 1-based: x in 1..g.x, y in 1..g.y.",
		)}
	}
	return val, nil
}

func (ev *Evaluator) evalLookupSeqOrText(e *LookupExpr, targetVal, idxVal Value, env *Env) (Value, error) {
	idxFloat, ok := idxVal.(float64)
	if !ok || math.IsNaN(idxFloat) || math.IsInf(idxFloat, 0) || math.Trunc(idxFloat) != idxFloat {
		return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Index must be an integer, got %s", FormatValue(idxVal)), "Use 1-based integer indices starting at 1, e.g. get xs 1.")
	}
	idx := int(idxFloat)
	switch container := targetVal.(type) {
	case *SequenceValue:
		if idx < 1 || idx > container.Len() {
			if e.Fallback != nil {
				return ev.evalLookupFallback(e, env)
			}
			return nil, &lookupMissError{err: indexOutOfRangeError("Sequence", "sequence is empty", idx, container.Len(), e.Line, e.Col, ev.source)}
		}
		return container.At(idx - 1), nil
	case string:
		runes := []rune(container)
		if idx < 1 || idx > len(runes) {
			if e.Fallback != nil {
				return ev.evalLookupFallback(e, env)
			}
			return nil, &lookupMissError{err: indexOutOfRangeError("String", "string is empty", idx, len(runes), e.Line, e.Col, ev.source)}
		}
		return string(runes[idx-1]), nil
	default:
		return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Cannot read 'get' from %s", TypeName(targetVal)), "Only sequences, maps, and text support 'get <target> <pos>'.")
	}
}

func (ev *Evaluator) evalWithExpr(e *WithExpr, env *Env) (Value, error) {
	baseVal, err := ev.EvalExpr(e.Base, env)
	if err != nil {
		return nil, err
	}
	if modVal, isMod := baseVal.(*ModuleValue); isMod {
		withHint := fmt.Sprintf("Clone a blueprint inside the module, e.g.: %s.invoice with net = 100", modVal.Name)
		if _, hasSameDef := modVal.Env.Lookup(modVal.Name); hasSameDef {
			withHint = fmt.Sprintf("Use '%s.%s with ...' to instantiate the module's blueprint.", modVal.Name, modVal.Name)
		}
		return nil, newError(
			"RuntimeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("Cannot use 'with' on module %q", modVal.Name),
			withHint,
		)
	}
	rec, ok := baseVal.(*RecordValue)
	if !ok {
		return nil, newError(
			"TypeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("Cannot use 'with' on %s", TypeName(baseVal)),
			"'with' is exclusively for 'def' records (e.g. player with x = 10); use 'update <seq> <pos> <val>' for sequences.",
		)
	}
	return ev.cloneRecordWithUpdates(rec, e.Updates, env)
}

func (ev *Evaluator) evalUpdateExpr(e *UpdateExpr, env *Env) (Value, error) {
	targetVal, err := ev.EvalExpr(e.Target, env)
	if err != nil {
		return nil, err
	}
	if e.Index != nil {
		return ev.evalPositionalUpdate(e, targetVal, env)
	}
	switch c := targetVal.(type) {
	case *SequenceValue:
		return ev.evalUpdateRecordList(c, e.Where, e.Updates, env, e.Line, e.Col)
	case *SetValue:
		seq := NewSequence(c.ElemType, c.ToSortedSlice()...)
		updSeq, updErr := ev.evalUpdateRecordList(seq, e.Where, e.Updates, env, e.Line, e.Col)
		if updErr != nil {
			return nil, updErr
		}
		return NewSet(updSeq.ElemType, updSeq.ToSlice()...), nil
	case *BagValue:
		seq := NewSequence(c.ElemType, c.ToSortedSlice()...)
		updSeq, updErr := ev.evalUpdateRecordList(seq, e.Where, e.Updates, env, e.Line, e.Col)
		if updErr != nil {
			return nil, updErr
		}
		return NewBag(updSeq.ElemType, updSeq.ToSlice()...), nil
	default:
		return nil, newError(
			"TypeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("Cannot use 'update' on %s", TypeName(targetVal)),
			"'update' requires a sequence, set, or bag of 'def' records.",
		)
	}
}

func (ev *Evaluator) evalPositionalUpdate(e *UpdateExpr, targetVal Value, env *Env) (Value, error) {
	if mv, ok := targetVal.(*MapValue); ok {
		return ev.evalMapUpdate(e, mv, env)
	}
	if gv, ok := targetVal.(*GridValue); ok {
		return ev.evalGridUpdate(e, gv, env)
	}
	lv, ok := targetVal.(*SequenceValue)
	if !ok {
		return nil, newError(
			"TypeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("'update <seq> <pos> <val>' requires a sequence or map, got %s", TypeName(targetVal)),
			"Pass a sequence or map to 'update', or use 'include'/'exclude' for sets and bags.",
		)
	}
	return ev.evalSequencePosUpdate(lv, e.Index, e.Val, env, e.Line, e.Col)
}

func (ev *Evaluator) evalMapUpdate(e *UpdateExpr, mv *MapValue, env *Env) (Value, error) {
	keyVal, err := ev.EvalExpr(e.Index, env)
	if err != nil {
		return nil, err
	}
	newVal, err := ev.EvalExpr(e.Val, env)
	if err != nil {
		return nil, err
	}
	if condErr := ev.checkNotConditionValue(newVal, e.Line, e.Col); condErr != nil {
		return nil, condErr
	}
	if !matchesListElemType(keyVal, mv.KeyType, env) {
		return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Map key expected %s, got %s", mv.KeyType, TypeName(keyVal)), fmt.Sprintf("Use a key of type %s.", mv.KeyType))
	}
	if !matchesListElemType(newVal, mv.ValType, env) {
		return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Map value expected %s, got %s", mv.ValType, TypeName(newVal)), fmt.Sprintf("Use a value of type %s.", mv.ValType))
	}
	updated, ok := mv.Update(keyVal, newVal)
	if !ok {
		return nil, newError(
			"RuntimeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("Cannot update missing key %s in map", FormatValue(keyVal)),
			"Use 'insert <map> <key> <val>' to add a new key; 'update' only updates existing keys.",
		)
	}
	return updated, nil
}

func (ev *Evaluator) evalGridUpdate(e *UpdateExpr, gv *GridValue, env *Env) (Value, error) {
	if e.Index2 == nil {
		return nil, newError("TypeError", e.Line, e.Col, ev.source, "'update' on a grid requires two coordinates: x and y", "Write: update <grid> <x> <y> <val>")
	}
	xVal, err := ev.EvalExpr(e.Index, env)
	if err != nil {
		return nil, err
	}
	xFloat, ok := xVal.(float64)
	if !ok || math.IsNaN(xFloat) || math.IsInf(xFloat, 0) || math.Trunc(xFloat) != xFloat {
		return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid x coordinate must be an integer, got %s", FormatValue(xVal)), "Use 1-based integer coordinates: update <grid> <x> <y> <val>.")
	}
	yVal, err := ev.EvalExpr(e.Index2, env)
	if err != nil {
		return nil, err
	}
	yFloat, ok := yVal.(float64)
	if !ok || math.IsNaN(yFloat) || math.IsInf(yFloat, 0) || math.Trunc(yFloat) != yFloat {
		return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid y coordinate must be an integer, got %s", FormatValue(yVal)), "Use 1-based integer coordinates: update <grid> <x> <y> <val>.")
	}
	newVal, err := ev.EvalExpr(e.Val, env)
	if err != nil {
		return nil, err
	}
	if condErr := ev.checkNotConditionValue(newVal, e.Line, e.Col); condErr != nil {
		return nil, condErr
	}
	if gv.ElemType != "" && gv.ElemType != "any" && !matchesListElemType(newVal, gv.ElemType, env) {
		return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid element expected %s, got %s", gv.ElemType, TypeName(newVal)), fmt.Sprintf("Use a value of type %s.", gv.ElemType))
	}
	x, y := int(xFloat), int(yFloat)
	updated, inBounds := gv.Set(x, y, newVal)
	if !inBounds {
		return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid coordinates (%d, %d) out of range for %dx%d grid", x, y, gv.Width, gv.Height), "Grid coordinates are 1-based: x in 1..g.x, y in 1..g.y.")
	}
	return updated, nil
}

func (ev *Evaluator) evalSortByExpr(e *SortByExpr, env *Env) (Value, error) {
	targetVal, err := ev.EvalExpr(e.Target, env)
	if err != nil {
		return nil, err
	}
	switch c := targetVal.(type) {
	case *SequenceValue:
		return ev.evalSortByList(c, e.Keys, env)
	case *SetValue:
		return ev.evalSortByList(NewSequence(c.ElemType, c.ToSortedSlice()...), e.Keys, env)
	case *BagValue:
		return ev.evalSortByList(NewSequence(c.ElemType, c.ToSortedSlice()...), e.Keys, env)
	case *MapValue:
		sorted := c.ToSortedEntries()
		if u, isU := lookupUnion(ev.global, c.KeyType); isU && len(sorted) > 1 {
			if _, isClosed := closedLiteralUnionIndex(u.Values, sorted[0].Key); isClosed {
				slices.SortStableFunc(sorted, func(a, b MapEntry) int {
					ia, okA := closedLiteralUnionIndex(u.Values, a.Key)
					ib, okB := closedLiteralUnionIndex(u.Values, b.Key)
					if okA && okB {
						return ia - ib
					}
					return 0
				})
			}
		}
		entries := make([]Value, len(sorted))
		for i, ent := range sorted {
			entries[i] = &MapEntryValue{Key: ent.Key, Val: ent.Value}
		}
		return ev.evalSortByList(NewSequence("map_entry<"+c.KeyType+","+c.ValType+">", entries...), e.Keys, env)
	default:
		return nil, newError(
			"TypeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("'sort ... by' requires a sequence, set, or bag, got %s", TypeName(targetVal)),
			"Write: sort <container> by <key1> [, <key2> ...]",
		)
	}
}

func (ev *Evaluator) evalWhereExpr(e *WhereExpr, env *Env) (Value, error) {
	targetVal, err := ev.EvalExpr(e.Target, env)
	if err != nil {
		return nil, err
	}
	if mv, isMap := targetVal.(*MapValue); isMap {
		return ev.evalWhereMap(e, mv, env)
	}
	var iterItems []Value
	var elemType string
	var cKind string
	var isSeq bool
	switch c := targetVal.(type) {
	case *SequenceValue:
		isSeq = true
		cKind = "sequence"
		elemType = c.ElemType
		iterItems = c.ToSlice()
	case *SetValue:
		cKind = "set"
		elemType = c.ElemType
		iterItems = c.ToSortedSlice()
	case *BagValue:
		cKind = "bag"
		elemType = c.ElemType
		iterItems = c.ToSortedSlice()
	case *GridValue:
		cKind = "grid"
		elemType = "grid_cell<" + c.ElemType + ">"
		iterItems = make([]Value, 0, c.Len())
		c.ForEachRowMajor(func(x, y int, v Value) bool {
			iterItems = append(iterItems, &GridCellValue{X: float64(x), Y: float64(y), Val: v})
			return true
		})
	default:
		return nil, newError(
			"TypeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("Cannot use 'where' on %s", TypeName(targetVal)),
			"'where' filters a sequence, set, or bag, e.g.: orders where it.amount > 50.",
		)
	}
	out := make([]Value, 0)
	for idx, el := range iterItems {
		iterEnv := NewEnv(env)
		iterEnv.Define("it", el, false)
		if isSeq {
			iterEnv.SetLoopIndex(float64(idx + 1))
		}
		keep, condErr := ev.evalWhereConditions(e.Conditions, iterEnv, "Write a comparison like 'it.amount > 50' or 'it.status is \"paid\"'.")
		if condErr != nil {
			return nil, condErr
		}
		if keep {
			out = append(out, el)
		}
	}
	switch cKind {
	case "set":
		return NewSet(elemType, out...), nil
	case "bag":
		return NewBag(elemType, out...), nil
	default:
		return NewSequence(elemType, out...), nil
	}
}

func (ev *Evaluator) evalWhereMap(e *WhereExpr, c *MapValue, env *Env) (Value, error) {
	res := NewMap(c.KeyType, c.ValType)
	res.ValIsBoolUnion = c.ValIsBoolUnion
	for _, ent := range c.ToSortedEntries() {
		iterEnv := NewEnv(env)
		iterEnv.Define("it", &MapEntryValue{Key: ent.Key, Val: ent.Value}, false)
		keep, err := ev.evalWhereConditions(e.Conditions, iterEnv, "Write a comparison like 'it.value > 50' or 'it.key is \"Ada\"'.")
		if err != nil {
			return nil, err
		}
		if keep {
			res, _ = res.Insert(ent.Key, ent.Value)
		}
	}
	return res, nil
}

func (ev *Evaluator) evalWhereConditions(conditions []Expr, iterEnv *Env, hint string) (bool, error) {
	for _, cond := range conditions {
		condVal, err := ev.EvalExpr(cond, iterEnv)
		if err != nil {
			return false, err
		}
		b, isBool := condVal.(bool)
		if !isBool {
			cLine, cCol := cond.Pos()
			return false, newError(
				"TypeError",
				cLine,
				cCol,
				ev.source,
				fmt.Sprintf("'where' condition must evaluate to a condition, got %s", TypeName(condVal)),
				hint,
			)
		}
		if !b {
			return false, nil
		}
	}
	return true, nil
}

func (ev *Evaluator) evalProjectExpr(e *ProjectExpr, env *Env) (Value, error) {
	srcVal, err := ev.EvalExpr(e.Source, env)
	if err != nil {
		return nil, err
	}
	var iterItems []Value
	var isSeq, isUnordered, isGrid bool
	var gridW, gridH int
	switch c := srcVal.(type) {
	case *SequenceValue:
		isSeq = true
		iterItems = c.ToSlice()
	case *SetValue:
		isUnordered = true
		iterItems = c.ToSortedSlice()
	case *BagValue:
		isUnordered = true
		iterItems = c.ToSortedSlice()
	case *MapValue:
		isUnordered = true
		entries := c.ToSortedEntries()
		iterItems = make([]Value, len(entries))
		for i, ent := range entries {
			iterItems[i] = &MapEntryValue{Key: ent.Key, Val: ent.Value}
		}
	case *GridValue:
		isGrid = true
		gridW, gridH = c.Width, c.Height
		iterItems = make([]Value, 0, c.Len())
		c.ForEachRowMajor(func(x, y int, v Value) bool {
			iterItems = append(iterItems, &GridCellValue{X: float64(x), Y: float64(y), Val: v})
			return true
		})
	default:
		return nil, newError(
			"TypeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("Cannot project %s with '->'", TypeName(srcVal)),
			"Projection 'loop over <c> -> <expr>' requires a sequence, set, or bag.",
		)
	}
	out := make([]Value, 0, len(iterItems))
	elemType := ""
	for idx, el := range iterItems {
		iterEnv := NewEnv(env)
		iterEnv.Define("it", el, false)
		if isSeq {
			iterEnv.SetLoopIndex(float64(idx + 1))
		}
		projVal, pErr := ev.EvalExpr(e.Body, iterEnv)
		if pErr != nil {
			return nil, pErr
		}
		if condErr := ev.checkNotConditionValue(projVal, e.Line, e.Col); condErr != nil {
			return nil, condErr
		}
		if elemType == "" {
			elemType = structuredTypeName(projVal)
			if elemType == "none" {
				elemType = ""
			}
		}
		out = append(out, projVal)
	}
	if isGrid {
		return &GridValue{ElemType: elemType, Width: gridW, Height: gridH, Cells: NewSequence(elemType, out...)}, nil
	}
	if isUnordered {
		return NewBag(elemType, out...), nil
	}
	return NewSequence(elemType, out...), nil
}

func (ev *Evaluator) evalQuantifierExpr(e *QuantifierExpr, env *Env) (Value, error) {
	srcVal, err := ev.EvalExpr(e.Source, env)
	if err != nil {
		return nil, err
	}
	var iterItems []Value
	var isSeq bool
	switch c := srcVal.(type) {
	case *SequenceValue:
		isSeq = true
		iterItems = c.ToSlice()
	case *SetValue:
		iterItems = c.ToSortedSlice()
	case *BagValue:
		iterItems = c.ToSortedSlice()
	case *MapValue:
		entries := c.ToSortedEntries()
		iterItems = make([]Value, len(entries))
		for i, ent := range entries {
			iterItems[i] = &MapEntryValue{Key: ent.Key, Val: ent.Value}
		}
	case *GridValue:
		iterItems = make([]Value, 0, c.Len())
		c.ForEachRowMajor(func(x, y int, v Value) bool {
			iterItems = append(iterItems, &GridCellValue{X: float64(x), Y: float64(y), Val: v})
			return true
		})
	default:
		return nil, newError(
			"TypeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("Cannot use '%s' on %s", e.Kind, TypeName(srcVal)),
			fmt.Sprintf("'%s <container> where <cond>' requires a sequence, set, or bag.", e.Kind),
		)
	}
	found := false
	for idx, el := range iterItems {
		iterEnv := NewEnv(env)
		iterEnv.Define("it", el, false)
		if isSeq {
			iterEnv.SetLoopIndex(float64(idx + 1))
		}
		condVal, cErr := ev.EvalExpr(e.Cond, iterEnv)
		if cErr != nil {
			return nil, cErr
		}
		b, isBool := condVal.(bool)
		if !isBool {
			cLine, cCol := e.Cond.Pos()
			return nil, newError(
				"TypeError",
				cLine,
				cCol,
				ev.source,
				fmt.Sprintf("'%s' condition must evaluate to a condition, got %s", e.Kind, TypeName(condVal)),
				"Write a comparison like 'it.status is \"done\"' or 'it > 0'.",
			)
		}
		if b {
			found = true
			break
		}
	}
	if e.Kind == "none" {
		return !found, nil
	}
	return found, nil
}
