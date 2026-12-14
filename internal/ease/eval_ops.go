package ease

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

func (ev *Evaluator) evalMatchList(lv *SequenceValue, arms []MatchArmExpr, hasElse bool, elseBody []Stmt, elseVal Expr, env *Env, line, col int) (*SequenceValue, error) {
	if lv.ElemType != "" && lv.ElemType != "text" {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("'match' on a sequence requires text items, got sequence of %s", lv.ElemType),
			"Convert items to text or pass a sequence of text values to 'match'.",
		)
	}
	var items []Value
	var firstType string
	var iterErr error
	lv.ForEach(func(idx int, el Value) bool {
		textItem, ok := el.(string)
		if !ok {
			iterErr = newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("'match' on a sequence requires text items, got %s at index %d", TypeName(el), idx+1),
				"Ensure every item in the target sequence is text.",
			)
			return false
		}
		itemEnv := NewEnv(env)
		itemEnv.Define("it", textItem, false)
		itemEnv.SetLoopIndex(float64(idx + 1))

		matchedAny := false
		for _, arm := range arms {
			bindings, matched, err := matchPatternRunes(textItem, arm.Pattern, env, ev.source)
			if err != nil {
				iterErr = err
				return false
			}
			if !matched {
				continue
			}
			matchedAny = true
			armEnv := NewEnv(itemEnv)
			for k, v := range bindings {
				armEnv.Define(k, v, false)
			}
			val, err := ev.EvalExpr(arm.Value, armEnv)
			if err != nil {
				iterErr = err
				return false
			}
			if err := ev.checkNotConditionValue(val, arm.Line, arm.Col); err != nil {
				iterErr = err
				return false
			}
			gotType := structuredTypeName(val)
			if len(items) == 0 {
				firstType = gotType
			} else if gotType != firstType {
				iterErr = newError(
					"TypeError",
					arm.Line,
					arm.Col,
					ev.source,
					fmt.Sprintf("Mixed result types in sequence 'match': expected %s, got %s", firstType, gotType),
					"All branches in a sequence 'match' must return the same type (use 'def' records or convert values with 'as text').",
				)
				return false
			}
			items = append(items, val)
			break
		}

		if !matchedAny && hasElse {
			elseEnv := NewEnv(itemEnv)
			val, sig, err := ev.execBlock(elseBody, elseEnv)
			if err != nil {
				iterErr = err
				return false
			}
			if sig != nil {
				if sig.loopStop {
					iterErr = newError("RuntimeError", line, col, ev.source, "Unexpected '-> stop' inside 'match' expression", "")
					return false
				}
				val = sig.val
			} else if elseVal != nil {
				val, err = ev.EvalExpr(elseVal, elseEnv)
				if err != nil {
					iterErr = err
					return false
				}
			}
			if err := ev.checkNotConditionValue(val, line, col); err != nil {
				iterErr = err
				return false
			}
			gotType := structuredTypeName(val)
			if len(items) == 0 {
				firstType = gotType
			} else if gotType != firstType {
				elLine, elCol := line, col
				if len(elseBody) > 0 {
					elLine, elCol = elseBody[len(elseBody)-1].Pos()
				}
				iterErr = newError(
					"TypeError",
					elLine,
					elCol,
					ev.source,
					fmt.Sprintf("Mixed result types in sequence 'match': expected %s, got %s", firstType, gotType),
					"All branches in a sequence 'match' (including 'else') must return the same type.",
				)
				return false
			}
			items = append(items, val)
		}
		return true
	})
	if iterErr != nil {
		return nil, iterErr
	}
	return NewSequence(firstType, items...), nil
}

func (ev *Evaluator) evalUpdateRecordList(lv *SequenceValue, whereExpr Expr, updates []WithFieldUpdate, env *Env, line, col int) (*SequenceValue, error) {
	if lv.Len() == 0 {
		if lv.ElemType == "" {
			return nil, newError(
				"TypeError",
				line,
				col,
				ev.source,
				"Cannot use 'update' on empty untyped sequence",
				"'update' requires a sequence of 'def' records (e.g. 'sequence of <def>').",
			)
		}
		if lv.ElemType == "number" || lv.ElemType == "text" {
			return nil, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("'update' requires a sequence of 'def' records, got sequence of %s", lv.ElemType),
				"Construct a record sequence with 'sequence of <def> with ... end' or 'sequence rec1, rec2'.",
			)
		}
		protoVal, ok := lookupTypeInEnv(env, lv.ElemType)
		if !ok {
			protoVal, ok = lookupTypeInEnv(ev.global, lv.ElemType)
		}
		recProto, isRec := protoVal.(*RecordValue)
		if !ok || !isRec {
			return nil, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("'update' requires a sequence of 'def' records, got sequence of %s", lv.ElemType),
				"Construct a record sequence with 'sequence of <def> with ... end' or 'sequence rec1, rec2'.",
			)
		}
		for _, upd := range updates {
			if _, exists := recProto.Fields[upd.Name]; !exists {
				return nil, newError(
					"RuntimeError",
					upd.Line,
					upd.Col,
					ev.source,
					fmt.Sprintf("%s has no field %q", recProto.TypeName, upd.Name),
					missingFieldHint(upd.Name, recProto.Order),
				)
			}
		}
		return NewSequence(lv.ElemType), nil
	}

	out := make([]Value, 0, lv.Len())
	elemType := lv.ElemType
	var iterErr error
	lv.ForEach(func(idx int, item Value) bool {
		rec, ok := item.(*RecordValue)
		if !ok {
			iterErr = newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("'update' requires a sequence of 'def' records, got sequence of %s", structuredTypeName(item)),
				"Construct a record sequence with 'sequence of <def> with ... end' or 'sequence rec1, rec2'.",
			)
			return false
		}
		if elemType == "" {
			elemType = rec.TypeName
		}
		itemEnv := NewEnv(env)
		itemEnv.Define("it", rec, false)
		itemEnv.SetLoopIndex(float64(idx + 1))

		shouldUpdate := true
		if whereExpr != nil {
			condVal, err := ev.EvalExpr(whereExpr, itemEnv)
			if err != nil {
				iterErr = err
				return false
			}
			b, isBool := condVal.(bool)
			if !isBool {
				cLine, cCol := whereExpr.Pos()
				iterErr = newError(
					"TypeError",
					cLine,
					cCol,
					ev.source,
					fmt.Sprintf("'update ... where' requires a condition (e.g. 'x > 0' or 'x is ...'), got %s", TypeName(condVal)),
					"Write a comparison or membership test after 'where'.",
				)
				return false
			}
			shouldUpdate = b
		}
		if !shouldUpdate {
			out = append(out, rec)
			return true
		}
		inst, err := ev.cloneRecordWithUpdates(rec, updates, itemEnv)
		if err != nil {
			iterErr = err
			return false
		}
		out = append(out, inst)
		return true
	})
	if iterErr != nil {
		return nil, iterErr
	}
	return NewSequence(elemType, out...), nil
}

type sortKeyKind int

const (
	sortKeyNum sortKeyKind = iota + 1
	sortKeyText
	sortKeyUnionIdx
)

type sortKeyVal struct {
	kind sortKeyKind
	num  float64
	text string
}

func closedLiteralUnionIndex(allowed []Value, val Value) (int, bool) {
	if len(allowed) == 0 {
		return 0, false
	}
	for _, a := range allowed {
		switch a.(type) {
		case string, float64:
		default:
			return 0, false
		}
	}
	for i, a := range allowed {
		if ValuesEqual(a, val) {
			return i, true
		}
	}
	return 0, false
}

func (ev *Evaluator) resolveUnionSortKey(fe *FieldExpr, val Value, elemType string, iterEnv *Env) (sortKeyVal, bool) {
	targetVal, tErr := ev.EvalExpr(fe.Target, iterEnv)
	if tErr != nil {
		return sortKeyVal{}, false
	}
	if rec, isRec := targetVal.(*RecordValue); isRec {
		if allowed, hasAllowed := rec.Allowed[fe.Field]; hasAllowed {
			if idx, ok := closedLiteralUnionIndex(allowed, val); ok {
				return sortKeyVal{kind: sortKeyUnionIdx, num: float64(idx)}, true
			}
		}
		return sortKeyVal{}, false
	}
	if _, isEntry := targetVal.(*MapEntryValue); !isEntry || !strings.HasPrefix(elemType, "map_entry<") || !strings.HasSuffix(elemType, ">") {
		return sortKeyVal{}, false
	}
	kType, vType, okSplit := splitMapTypeArgs(elemType[10 : len(elemType)-1])
	if !okSplit {
		return sortKeyVal{}, false
	}
	targetUName := ""
	switch fe.Field {
	case "key":
		targetUName = kType
	case "value":
		targetUName = vType
	}
	if targetUName == "" {
		return sortKeyVal{}, false
	}
	if u, isU := lookupUnion(ev.global, targetUName); isU {
		if idx, ok := closedLiteralUnionIndex(u.Values, val); ok {
			return sortKeyVal{kind: sortKeyUnionIdx, num: float64(idx)}, true
		}
	}
	return sortKeyVal{}, false
}

func (ev *Evaluator) evalSortKeyVal(keyExpr Expr, elemType string, iterEnv *Env) (sortKeyVal, error) {
	val, err := ev.EvalExpr(keyExpr, iterEnv)
	if err != nil {
		return sortKeyVal{}, err
	}
	// Check if keyExpr is a field access on a record or map_entry with a closed literal union constraint.
	if fe, isField := keyExpr.(*FieldExpr); isField {
		if kv, ok := ev.resolveUnionSortKey(fe, val, elemType, iterEnv); ok {
			return kv, nil
		}
	}
	switch v := val.(type) {
	case float64:
		if math.IsNaN(v) {
			kLine, kCol := keyExpr.Pos()
			return sortKeyVal{}, newError("RuntimeError", kLine, kCol, ev.source, "Cannot sort by NaN", "Ensure sort key values are valid numbers.")
		}
		return sortKeyVal{kind: sortKeyNum, num: v}, nil
	case string:
		return sortKeyVal{kind: sortKeyText, text: v}, nil
	default:
		kLine, kCol := keyExpr.Pos()
		return sortKeyVal{}, newError(
			"TypeError",
			kLine,
			kCol,
			ev.source,
			fmt.Sprintf("'sort ... by' key must be number, text, or a closed literal union field, got %s", TypeName(val)),
			"Project a scalar field or expression (e.g. 'it.score', 'it.name', or 'it.priority').",
		)
	}
}

func (ev *Evaluator) evalSortRow(el Value, idx int, keys []Expr, colKinds []sortKeyKind, elemType string, env *Env) ([]sortKeyVal, error) {
	iterEnv := NewEnv(env)
	iterEnv.Define("it", el, false)
	iterEnv.SetLoopIndex(float64(idx + 1))

	row := make([]sortKeyVal, len(keys))
	for j, keyExpr := range keys {
		kv, err := ev.evalSortKeyVal(keyExpr, elemType, iterEnv)
		if err != nil {
			return nil, err
		}
		if idx == 0 {
			colKinds[j] = kv.kind
		} else if colKinds[j] != kv.kind {
			kLine, kCol := keyExpr.Pos()
			return nil, newError(
				"TypeError",
				kLine,
				kCol,
				ev.source,
				"All elements in 'sort ... by' must produce the same key type",
				"Ensure every element's key evaluates consistently to number or text.",
			)
		}
		row[j] = kv
	}
	return row, nil
}

func (ev *Evaluator) evalSortByList(lv *SequenceValue, keys []Expr, env *Env) (*SequenceValue, error) {
	n := lv.Len()
	if n == 0 {
		return NewSequence(lv.ElemType), nil
	}

	kCount := len(keys)
	rows := make([][]sortKeyVal, n)
	colKinds := make([]sortKeyKind, kCount)

	var iterErr error
	lv.ForEach(func(i int, el Value) bool {
		row, err := ev.evalSortRow(el, i, keys, colKinds, lv.ElemType, env)
		if err != nil {
			iterErr = err
			return false
		}
		rows[i] = row
		return true
	})
	if iterErr != nil {
		return nil, iterErr
	}

	if n == 1 {
		return lv, nil
	}

	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		ra, rb := rows[a], rows[b]
		for j := range kCount {
			var c int
			if colKinds[j] == sortKeyText {
				c = cmp.Compare(ra[j].text, rb[j].text)
			} else {
				c = cmp.Compare(ra[j].num, rb[j].num)
			}
			if c != 0 {
				return c
			}
		}
		return 0
	})

	out := make([]Value, n)
	for i, origIdx := range order {
		out[i] = lv.At(origIdx)
	}
	return NewSequence(lv.ElemType, out...), nil
}

func indexOutOfRangeError(kind, emptyLabel string, idx, length, line, col int, source string) error {
	var msg string
	if length == 0 {
		msg = fmt.Sprintf("%s index %d out of range (%s)", kind, idx, emptyLabel)
	} else {
		msg = fmt.Sprintf("%s index %d out of range (1..%d)", kind, idx, length)
	}
	hint := fmt.Sprintf("Valid indices are 1 to %d.", length)
	if length == 0 {
		hint = fmt.Sprintf("Cannot index into an empty %s.", strings.ToLower(kind))
		if kind == "Column" {
			hint = "The row has no columns."
		}
	}
	if idx == 0 {
		hint = fmt.Sprintf("%s indices in Ease are 1-based; use 1 for the first element.", kind)
	}
	return newError("RuntimeError", line, col, source, msg, hint)
}

func (ev *Evaluator) evalSequencePosUpdate(lv *SequenceValue, posExpr, valExpr Expr, env *Env, line, col int) (*SequenceValue, error) {
	idxVal, err := ev.EvalExpr(posExpr, env)
	if err != nil {
		return nil, err
	}
	idxFloat, ok := idxVal.(float64)
	if !ok || math.IsNaN(idxFloat) || math.IsInf(idxFloat, 0) || math.Trunc(idxFloat) != idxFloat {
		pLine, pCol := posExpr.Pos()
		return nil, newError(
			"RuntimeError",
			pLine,
			pCol,
			ev.source,
			fmt.Sprintf("Sequence index must be an integer, got %s", FormatValue(idxVal)),
			"Use 1-based integer indices, e.g. update xs 1 val or update xs (i + 1) val.",
		)
	}
	if idxFloat < 1 || idxFloat > float64(lv.Len()) {
		idxInt := int(idxFloat)
		if idxFloat < float64(math.MinInt) || idxFloat > float64(math.MaxInt) {
			idxInt = math.MaxInt
		}
		return nil, indexOutOfRangeError("Sequence", "sequence is empty", idxInt, lv.Len(), line, col, ev.source)
	}
	idx := int(idxFloat)
	newVal, err := ev.EvalExpr(valExpr, env)
	if err != nil {
		return nil, err
	}
	if err := ev.checkNotConditionValue(newVal, line, col); err != nil {
		return nil, err
	}
	if lv.ElemType != "" && !matchesListElemType(newVal, lv.ElemType, ev.global) {
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Cannot assign %s to element %d of sequence of %s", structuredTypeName(newVal), idx, lv.ElemType),
			fmt.Sprintf("This sequence requires elements of type %q.", lv.ElemType),
		)
	}
	return lv.Set(idx-1, newVal), nil
}

func (ev *Evaluator) cloneRecordWithUpdates(rec *RecordValue, updates []WithFieldUpdate, env *Env) (*RecordValue, error) {
	if rec.IsPrototype && len(rec.Required) > 0 {
		set := make(map[string]bool, len(updates))
		for _, upd := range updates {
			set[upd.Name] = true
		}
		var missing []string
		for _, fname := range rec.Order {
			if rec.Required[fname] && !set[fname] {
				missing = append(missing, fname)
			}
		}
		if len(missing) > 0 {
			line, col := 0, 0
			if len(updates) > 0 {
				line, col = updates[0].Line, updates[0].Col
			}
			return nil, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("%s is missing required field(s): %s", rec.TypeName, strings.Join(missing, ", ")),
				fmt.Sprintf("Set all required fields in '%s with %s = ...'.", rec.TypeName, missing[0]),
			)
		}
	}
	cloned := make(map[string]Value, len(rec.Fields))
	for k, v := range rec.Fields {
		cloned[k] = instantiateRecordValue(v)
	}
	for _, upd := range updates {
		if _, exists := cloned[upd.Name]; !exists {
			return nil, newError(
				"RuntimeError",
				upd.Line,
				upd.Col,
				ev.source,
				fmt.Sprintf("%s has no field %q", rec.TypeName, upd.Name),
				missingFieldHint(upd.Name, rec.Order),
			)
		}
		newVal, err := ev.EvalExpr(upd.Value, env)
		if err != nil {
			return nil, err
		}
		if opts, constrained := rec.Allowed[upd.Name]; constrained {
			matched := false
			for _, opt := range opts {
				if valueMatchesUnionOption(newVal, opt) {
					matched = true
					break
				}
			}
			if !matched {
				return nil, newError(
					"RuntimeError",
					upd.Line,
					upd.Col,
					ev.source,
					fmt.Sprintf("Invalid value %s for %s.%s", FormatValue(newVal), rec.TypeName, upd.Name),
					fmt.Sprintf("Allowed values: %s", strings.Join(formatUnionOptions(opts), " | ")),
				)
			}
		} else if origVal := cloned[upd.Name]; origVal != nil && TypeName(origVal) != TypeName(newVal) {
			return nil, newError(
				"TypeError",
				upd.Line,
				upd.Col,
				ev.source,
				fmt.Sprintf("Field '%s.%s' expected %s, got %s (%s)", rec.TypeName, upd.Name, TypeName(origVal), TypeName(newVal), FormatValue(newVal)),
				fmt.Sprintf("Keep the field type of '%s.%s' (%s).", rec.TypeName, upd.Name, TypeName(origVal)),
			)
		}
		cloned[upd.Name] = instantiateRecordValue(newVal)
	}
	orderCopy := make([]string, len(rec.Order))
	copy(orderCopy, rec.Order)
	return &RecordValue{
		TypeName:    rec.TypeName,
		Fields:      cloned,
		Allowed:     rec.Allowed,
		Order:       orderCopy,
		IsPrototype: false,
	}, nil
}

func (ev *Evaluator) checkLeftOfIsNotType(left Value, line, col int) error {
	if rec, ok := left.(*RecordValue); ok && rec.IsPrototype {
		return newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("cannot use record type '%s' as a value on the left side of 'is'", rec.TypeName),
			fmt.Sprintf("Put the value on the left and the type on the right (e.g. 'item is %s'), or create an instance with '%s with ...'.", rec.TypeName, rec.TypeName),
		)
	}
	if u, ok := left.(*UnionValue); ok {
		return newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("cannot use union type '%s' as a value on the left side of 'is'", u.TypeName),
			fmt.Sprintf("Put a concrete value on the left side of 'is' (e.g. 'val is %s').", u.TypeName),
		)
	}
	return nil
}

func (ev *Evaluator) evalIs(left, right Value, line, col int) (bool, error) {
	if err := ev.checkLeftOfIsNotType(left, line, col); err != nil {
		return false, err
	}
	if recRight, ok := right.(*RecordValue); ok && recRight.IsPrototype {
		recLeft, isRec := left.(*RecordValue)
		return isRec && !recLeft.IsPrototype && recLeft.TypeName == recRight.TypeName, nil
	}
	if uRight, ok := right.(*UnionValue); ok {
		return valueInUnion(left, uRight), nil
	}
	if btRight, ok := right.(BaseTypeValue); ok {
		return matchesEaseType(left, string(btRight)), nil
	}
	return ValuesEqual(left, right), nil
}

func (ev *Evaluator) evalBinaryOp(op string, left, right Value, line, col int) (Value, error) {
	switch op {
	case "is":
		return ev.evalIs(left, right, line, col)
	case "is-not":
		eq, err := ev.evalIs(left, right, line, col)
		if err != nil {
			return nil, err
		}
		return !eq, nil
	case "+":
		if _, isLeftList := left.(*SequenceValue); isLeftList {
			return ev.evalVectorArithmetic("+", left, right, line, col)
		}
		if _, isRightList := right.(*SequenceValue); isRightList {
			return ev.evalVectorArithmetic("+", left, right, line, col)
		}
		if _, isLeftGrid := left.(*GridValue); isLeftGrid {
			return ev.evalGridArithmetic("+", left, right, line, col)
		}
		if _, isRightGrid := right.(*GridValue); isRightGrid {
			return ev.evalGridArithmetic("+", left, right, line, col)
		}
		if ls, lok := left.(string); lok {
			if rs, rok := right.(string); rok {
				if int64(len(ls))+int64(len(rs)) > maxStringBytes {
					return nil, newError(
						"RuntimeError",
						line,
						col,
						ev.source,
						fmt.Sprintf("Text length exceeds %d MB limit", maxStringBytes/(1024*1024)),
						"Keep combined text values within the 50 MB limit.",
					)
				}
				return norm.NFC.String(ls + rs), nil
			}
			return nil, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Cannot add %s and %s with '+'", TypeName(left), TypeName(right)),
				"Use string interpolation '\"{a}{b}\"' or explicit 'as text' conversion to combine text with other values.",
			)
		}
		if _, rok := right.(string); rok {
			return nil, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Cannot add %s and %s with '+'", TypeName(left), TypeName(right)),
				"Use string interpolation '\"{a}{b}\"' or explicit 'as text' conversion to combine text with other values.",
			)
		}
		ln, lok := left.(float64)
		rn, rok := right.(float64)
		if lok && rok {
			return ln + rn, nil
		}
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Cannot add %s and %s with '+'", TypeName(left), TypeName(right)),
			"Use string interpolation '\"{a}{b}\"' or explicit 'as text' conversion to combine text with other values.",
		)

	case "-", "*", "/", "%":
		if _, isLeftList := left.(*SequenceValue); isLeftList {
			return ev.evalVectorArithmetic(op, left, right, line, col)
		}
		if _, isRightList := right.(*SequenceValue); isRightList {
			return ev.evalVectorArithmetic(op, left, right, line, col)
		}
		if _, isLeftGrid := left.(*GridValue); isLeftGrid {
			return ev.evalGridArithmetic(op, left, right, line, col)
		}
		if _, isRightGrid := right.(*GridValue); isRightGrid {
			return ev.evalGridArithmetic(op, left, right, line, col)
		}
		ln, lok := left.(float64)
		rn, rok := right.(float64)
		if !lok || !rok {
			return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Operator %q requires numbers or numeric lists, got %s and %s", op, TypeName(left), TypeName(right)), "Convert strings to numbers with num if needed.")
		}
		return ev.evalNumericScalarOp(op, ln, rn, line, col)

	case "<", "<=", ">", ">=":
		ln, lok := left.(float64)
		rn, rok := right.(float64)
		if !lok || !rok {
			return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Operator %q requires numbers, got %s and %s", op, TypeName(left), TypeName(right)), "Convert strings to numbers with num if needed.")
		}
		switch op {
		case "<":
			return ln < rn, nil
		case "<=":
			return ln <= rn, nil
		case ">":
			return ln > rn, nil
		case ">=":
			return ln >= rn, nil
		}
	}
	return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Unknown operator %q", op), "")
}

func (ev *Evaluator) evalNumericScalarOp(op string, ln, rn float64, line, col int) (float64, error) {
	switch op {
	case "-":
		return ln - rn, nil
	case "+":
		return ln + rn, nil
	case "*":
		return ln * rn, nil
	case "/":
		if rn == 0 {
			return 0, newError("RuntimeError", line, col, ev.source, "Division by zero", "Check that the divisor is not 0 before dividing.")
		}
		return ln / rn, nil
	case "%":
		if rn == 0 {
			return 0, newError("RuntimeError", line, col, ev.source, "Modulo by zero", "The right-hand divisor of '%' cannot be 0.")
		}
		return math.Mod(ln, rn), nil
	default:
		return 0, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Unknown operator %q", op), "")
	}
}

func (ev *Evaluator) evalGridArithmetic(op string, left, right Value, line, col int) (Value, error) {
	lg, leftIsGrid := left.(*GridValue)
	rg, rightIsGrid := right.(*GridValue)
	if leftIsGrid && !isNumericListForEnv(lg.Cells, ev.global) {
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Operator %q requires numeric grids, got grid of %s", op, lg.ElemType),
			"Grid arithmetic only supports grids of numbers.",
		)
	}
	if rightIsGrid && !isNumericListForEnv(rg.Cells, ev.global) {
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Operator %q requires numeric grids, got grid of %s", op, rg.ElemType),
			"Grid arithmetic only supports grids of numbers.",
		)
	}
	if leftIsGrid && rightIsGrid {
		if lg.Width != rg.Width || lg.Height != rg.Height {
			return nil, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Grid dimension mismatch for operator %q: left is %dx%d, right is %dx%d", op, lg.Width, lg.Height, rg.Width, rg.Height),
				"Both grids in element-wise arithmetic must have identical width and height.",
			)
		}
		out := make([]Value, lg.Len())
		for i := 0; i < lg.Len(); i++ {
			res, err := ev.evalNumericScalarOp(op, lg.Cells.At(i).(float64), rg.Cells.At(i).(float64), line, col)
			if err != nil {
				return nil, err
			}
			out[i] = res
		}
		return &GridValue{ElemType: "number", Width: lg.Width, Height: lg.Height, Cells: NewSequence("number", out...)}, nil
	}
	if leftIsGrid {
		rn, ok := right.(float64)
		if !ok {
			return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Operator %q requires a number or numeric grid, got %s", op, TypeName(right)), "Grid arithmetic only supports grid-with-grid or grid-with-number.")
		}
		out := make([]Value, lg.Len())
		for i := 0; i < lg.Len(); i++ {
			res, err := ev.evalNumericScalarOp(op, lg.Cells.At(i).(float64), rn, line, col)
			if err != nil {
				return nil, err
			}
			out[i] = res
		}
		return &GridValue{ElemType: "number", Width: lg.Width, Height: lg.Height, Cells: NewSequence("number", out...)}, nil
	}
	ln, ok := left.(float64)
	if !ok {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Operator %q requires a number or numeric grid, got %s", op, TypeName(left)), "Grid arithmetic only supports grid-with-grid or grid-with-number.")
	}
	out := make([]Value, rg.Len())
	for i := 0; i < rg.Len(); i++ {
		res, err := ev.evalNumericScalarOp(op, ln, rg.Cells.At(i).(float64), line, col)
		if err != nil {
			return nil, err
		}
		out[i] = res
	}
	return &GridValue{ElemType: "number", Width: rg.Width, Height: rg.Height, Cells: NewSequence("number", out...)}, nil
}

func (ev *Evaluator) evalVectorArithmetic(op string, left, right Value, line, col int) (Value, error) {
	la, leftIsList := left.(*SequenceValue)
	rb, rightIsList := right.(*SequenceValue)

	if leftIsList && !isNumericListForEnv(la, ev.global) {
		if op == "+" {
			return nil, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Cannot use '+' on %s", describeListOrType(la)),
				"Use 'concat xs ys' to combine sequences; '+' on sequences performs element-wise numeric addition.",
			)
		}
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Operator %q requires numbers or numeric sequences, got %s and %s", op, describeListOrType(left), describeListOrType(right)),
			"Vector arithmetic only supports numeric sequences.",
		)
	}
	if rightIsList && !isNumericListForEnv(rb, ev.global) {
		if op == "+" {
			return nil, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Cannot use '+' on %s", describeListOrType(rb)),
				"Use 'concat xs ys' to combine sequences; '+' on sequences performs element-wise numeric addition.",
			)
		}
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Operator %q requires numbers or numeric sequences, got %s and %s", op, describeListOrType(left), describeListOrType(right)),
			"Vector arithmetic only supports numeric sequences.",
		)
	}

	if leftIsList && rightIsList {
		if la.Len() != rb.Len() {
			return nil, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Sequence length mismatch for operator %q: left has %d element(s), right has %d element(s)", op, la.Len(), rb.Len()),
				"Both sequences in element-wise arithmetic must have the same length.",
			)
		}
		out := make([]Value, la.Len())
		for i := 0; i < la.Len(); i++ {
			res, err := ev.evalNumericScalarOp(op, la.At(i).(float64), rb.At(i).(float64), line, col)
			if err != nil {
				return nil, err
			}
			out[i] = res
		}
		return NewSequence("number", out...), nil
	}

	if leftIsList {
		scalar, ok := right.(float64)
		if !ok {
			if op == "+" {
				return nil, newError(
					"TypeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Cannot use '+' on %s and %s", describeListOrType(left), TypeName(right)),
					"Use 'append xs item' to add elements or pass a number for broadcasting.",
				)
			}
			return nil, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Operator %q requires numbers or numeric sequences, got %s and %s", op, describeListOrType(left), TypeName(right)),
				"Broadcast arithmetic requires a numeric scalar.",
			)
		}
		out := make([]Value, la.Len())
		for i := 0; i < la.Len(); i++ {
			res, err := ev.evalNumericScalarOp(op, la.At(i).(float64), scalar, line, col)
			if err != nil {
				return nil, err
			}
			out[i] = res
		}
		return NewSequence("number", out...), nil
	}

	scalar, ok := left.(float64)
	if !ok {
		if op == "+" {
			return nil, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Cannot use '+' on %s and %s", TypeName(left), describeListOrType(right)),
				"Use 'append xs item' to add elements or pass a number for broadcasting.",
			)
		}
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Operator %q requires numbers or numeric sequences, got %s and %s", op, TypeName(left), describeListOrType(right)),
			"Broadcast arithmetic requires a numeric scalar.",
		)
	}
	out := make([]Value, rb.Len())
	for i := 0; i < rb.Len(); i++ {
		res, err := ev.evalNumericScalarOp(op, scalar, rb.At(i).(float64), line, col)
		if err != nil {
			return nil, err
		}
		out[i] = res
	}
	return NewSequence("number", out...), nil
}
