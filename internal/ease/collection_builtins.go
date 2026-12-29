package ease

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

func (ev *Evaluator) builtinSize(args []Value, line, col int) (Value, error) {
	if len(args) != 1 {
		return nil, newError("RuntimeError", line, col, ev.source, "size takes 1 argument", "")
	}
	switch v := args[0].(type) {
	case *SequenceValue:
		return float64(v.Len()), nil
	case *SetValue:
		return float64(v.Len()), nil
	case *BagValue:
		return float64(v.Len()), nil
	case *MapValue:
		return float64(v.Len()), nil
	case *RawMapValue:
		return float64(len(v.Order)), nil
	case *GridValue:
		return float64(v.Len()), nil
	case string:
		return float64(len([]rune(v))), nil
	default:
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("size requires a sequence, set, bag, map, or text, got %s", TypeName(args[0])), "")
	}
}

func (ev *Evaluator) builtinCount(args []Value, line, col int) (Value, error) {
	if len(args) != 2 {
		return nil, newError("RuntimeError", line, col, ev.source, "count takes 2 arguments (<bag_or_sequence> <item>)", "Example: count loot \"coin\" or size loot")
	}
	switch v := args[0].(type) {
	case *BagValue:
		return float64(v.CountOf(args[1])), nil
	case *GridValue:
		return float64(v.CountOf(args[1])), nil
	case *SequenceValue:
		n := 0
		v.ForEach(func(_ int, el Value) bool {
			if ValuesEqual(el, args[1]) {
				n++
			}
			return true
		})
		return float64(n), nil
	case *SetValue:
		return nil, newError("TypeError", line, col, ev.source, "'count' cannot be used on a set", "Use 'contains <set> <item>' to check membership in a set.")
	default:
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("'count <container> <item>' requires a bag or sequence, got %s", TypeName(args[0])), "Use 'size <value>' for total length, or pass a bag or sequence to 'count <c> <item>'.")
	}
}

func (ev *Evaluator) builtinRange(args []Value, line, col int) (Value, error) {
	if len(args) != 2 {
		return nil, newError("RuntimeError", line, col, ev.source, "range(start, end) takes 2 arguments", "")
	}
	s, ok1 := args[0].(float64)
	e, ok2 := args[1].(float64)
	if !ok1 || !ok2 {
		return nil, newError("RuntimeError", line, col, ev.source, "range() requires two numbers", "")
	}
	startF, endF := math.Trunc(s), math.Trunc(e)
	if math.Abs(startF) > float64(math.MaxInt64/2) || math.Abs(endF) > float64(math.MaxInt64/2) ||
		(endF >= startF && (endF-startF+1) > float64(maxListSize)) {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("range too large (limit %d elements)", maxListSize),
			fmt.Sprintf("Keep 'range start end' within %d elements.", maxListSize),
		)
	}
	start, end := int(startF), int(endF)
	out := make([]Value, 0, max(0, end-start+1))
	for i := start; i <= end; i++ {
		out = append(out, float64(i))
	}
	return NewSequence("number", out...), nil
}

func (ev *Evaluator) builtinAppend(args []Value, line, col int) (Value, error) {
	if len(args) != 2 {
		return nil, newError("RuntimeError", line, col, ev.source, "append takes 2 arguments", "")
	}
	seqVal, ok := args[0].(*SequenceValue)
	if !ok {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("append expects a sequence as first argument, got %s", TypeName(args[0])), "")
	}
	if seqVal.Len() >= maxListSize {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("sequence size exceeds limit (%d elements)", maxListSize),
			fmt.Sprintf("Keep sequences within %d elements.", maxListSize),
		)
	}
	gotType := structuredTypeName(args[1])
	elemType := seqVal.ElemType
	if elemType == "" {
		return seqVal.AppendWithType(args[1], gotType), nil
	}
	if !matchesListElemType(args[1], elemType, ev.global) {
		hint := fmt.Sprintf("This sequence only accepts elements of type %q.", elemType)
		if _, isSeq := args[1].(*SequenceValue); isSeq && elemType != "sequence" {
			hint = "Use 'concat seq1 seq2' to combine two sequences; 'append' adds a single item."
		}
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Cannot append %s into sequence of %s", gotType, elemType),
			hint,
		)
	}
	return seqVal.AppendWithType(args[1], elemType), nil
}

func (ev *Evaluator) includeUnordered(kind, elemType string, item Value, apply func(string) Value, line, col int) (Value, error) {
	if elemType != "" {
		if !matchesListElemType(item, elemType, ev.global) {
			return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot include %s into %s of %s", structuredTypeName(item), kind, elemType), fmt.Sprintf("This %s only accepts elements of type %q.", kind, elemType))
		}
	} else {
		elemType = structuredTypeName(item)
	}
	return apply(elemType), nil
}

func (ev *Evaluator) builtinInclude(args []Value, line, col int) (Value, error) {
	if len(args) != 2 {
		return nil, newError("RuntimeError", line, col, ev.source, "include takes 2 arguments", "")
	}
	switch c := args[0].(type) {
	case *SetValue:
		return ev.includeUnordered("set", c.ElemType, args[1], func(et string) Value {
			res := c.Include(args[1])
			if res.ElemType == "" && et != "" {
				res = &SetValue{ElemType: et, count: res.count, hashSum: res.hashSum, root: res.root}
			}
			return res
		}, line, col)
	case *BagValue:
		return ev.includeUnordered("bag", c.ElemType, args[1], func(et string) Value {
			res := c.Include(args[1])
			if res.ElemType == "" && et != "" {
				res = &BagValue{ElemType: et, count: res.count, hashSum: res.hashSum, root: res.root}
			}
			return res
		}, line, col)
	default:
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("include requires a set or bag as first argument, got %s", TypeName(args[0])),
			"Use 'append <seq> <item>' for sequences.",
		)
	}
}

func (ev *Evaluator) excludeUnordered(kind string, item Value, res Value, removed bool, line, col int) (Value, error) {
	if !removed {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Cannot 'exclude' %s from %s: element is not present", FormatValue(item), kind), "Check 'if contains <c> <val>' first, or use 'filter <c> where it is not <val>' to filter safely.")
	}
	return res, nil
}

func (ev *Evaluator) builtinExclude(args []Value, line, col int) (Value, error) {
	if len(args) != 2 {
		return nil, newError("RuntimeError", line, col, ev.source, "exclude takes 2 arguments", "")
	}
	switch c := args[0].(type) {
	case *SetValue:
		res, removed := c.Exclude(args[1])
		return ev.excludeUnordered("set", args[1], res, removed, line, col)
	case *BagValue:
		res, removed := c.Exclude(args[1])
		return ev.excludeUnordered("bag", args[1], res, removed, line, col)
	case *MapValue:
		if !matchesListElemType(args[1], c.KeyType, ev.global) {
			return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Map key expected %s, got %s", c.KeyType, TypeName(args[1])), fmt.Sprintf("Use a key of type %s.", c.KeyType))
		}
		res, removed := c.Exclude(args[1])
		if !removed {
			return nil, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Cannot 'exclude' key %s from map: key is not present", FormatValue(args[1])),
				"Check 'if contains <map> <key>' first.",
			)
		}
		return res, nil
	default:
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("exclude requires a set, bag, or map as first argument, got %s", TypeName(args[0])),
			"Pass a set, bag, or map to 'exclude'.",
		)
	}
}

func (ev *Evaluator) builtinInsert(args []Value, line, col int) (Value, error) {
	if len(args) != 3 {
		return nil, newError("RuntimeError", line, col, ev.source, "insert takes 3 arguments (<map> <key> <val>)", "Example: insert scores \"Ada\" 10")
	}
	mv, ok := args[0].(*MapValue)
	if !ok {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("'insert' requires a map as first argument, got %s", TypeName(args[0])), "Example: insert scores \"Ada\" 10")
	}
	if err := ev.checkNotConditionValue(args[1], line, col); err != nil {
		return nil, err
	}
	if err := ev.checkNotConditionValue(args[2], line, col); err != nil {
		return nil, err
	}
	if !isHashableRuntimeValue(args[1]) {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Map key must be hashable, got %s", TypeName(args[1])), "Use text, number, or hashable records/unions as map keys.")
	}
	if !matchesListElemType(args[1], mv.KeyType, ev.global) {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Map key expected %s, got %s", mv.KeyType, TypeName(args[1])), fmt.Sprintf("Use a key of type %s.", mv.KeyType))
	}
	if !matchesListElemType(args[2], mv.ValType, ev.global) {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Map value expected %s, got %s", mv.ValType, TypeName(args[2])), fmt.Sprintf("Use a value of type %s.", mv.ValType))
	}
	res, inserted := mv.Insert(args[1], args[2])
	if !inserted {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Key %s already exists in map", FormatValue(args[1])),
			"Use 'update <map> <key> <val>' to overwrite an existing key.",
		)
	}
	return res, nil
}

func (ev *Evaluator) builtinUpsert(args []Value, line, col int) (Value, error) {
	if len(args) != 3 {
		return nil, newError("RuntimeError", line, col, ev.source, "upsert takes 3 arguments (<map> <key> <val>)", "Example: upsert scores \"Ada\" 10")
	}
	mv, ok := args[0].(*MapValue)
	if !ok {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("'upsert' requires a map as first argument, got %s", TypeName(args[0])), "Use 'upsert <map> <key> <val>' for maps, 'update' for sequences/grids, 'include' for sets/bags, or 'append' for sequences.")
	}
	if err := ev.checkNotConditionValue(args[1], line, col); err != nil {
		return nil, err
	}
	if err := ev.checkNotConditionValue(args[2], line, col); err != nil {
		return nil, err
	}
	if !isHashableRuntimeValue(args[1]) {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Map key must be hashable, got %s", TypeName(args[1])), "Use text, number, or hashable records/unions as map keys.")
	}
	if !matchesListElemType(args[1], mv.KeyType, ev.global) {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Map key expected %s, got %s", mv.KeyType, TypeName(args[1])), fmt.Sprintf("Use a key of type %s.", mv.KeyType))
	}
	if !matchesListElemType(args[2], mv.ValType, ev.global) {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Map value expected %s, got %s", mv.ValType, TypeName(args[2])), fmt.Sprintf("Use a value of type %s.", mv.ValType))
	}
	return mv.Upsert(args[1], args[2]), nil
}

func (ev *Evaluator) builtinKeys(args []Value, line, col int) (Value, error) {
	if len(args) != 1 {
		return nil, newError("RuntimeError", line, col, ev.source, "keys takes 1 argument (<map>)", "Example: keys scores")
	}
	mv, ok := args[0].(*MapValue)
	if !ok {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("'keys' requires a map, got %s", TypeName(args[0])), "Pass a typed map to 'keys <map>'.")
	}
	return mv.Keys(), nil
}

func (ev *Evaluator) mergeUnordered(kind, et0, et1 string, doMerge func(string) Value, line, col int) (Value, error) {
	if et0 != "" && et1 != "" && et0 != et1 {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot merge %s of %s with %s of %s", kind, et0, kind, et1), fmt.Sprintf("Both %ss in 'merge' must have compatible element types.", kind))
	}
	elemType := et0
	if elemType == "" {
		elemType = et1
	}
	return doMerge(elemType), nil
}

func (ev *Evaluator) builtinMerge(args []Value, line, col int) (Value, error) {
	if len(args) != 2 {
		return nil, newError("RuntimeError", line, col, ev.source, "merge takes 2 arguments", "")
	}
	switch c0 := args[0].(type) {
	case *SetValue:
		c1, ok := args[1].(*SetValue)
		if !ok {
			return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot merge set with %s", TypeName(args[1])), "Both arguments to 'merge' must be sets.")
		}
		return ev.mergeUnordered("set", c0.ElemType, c1.ElemType, func(et string) Value { return c0.Merge(c1, et) }, line, col)
	case *BagValue:
		c1, ok := args[1].(*BagValue)
		if !ok {
			return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot merge bag with %s", TypeName(args[1])), "Both arguments to 'merge' must be bags.")
		}
		return ev.mergeUnordered("bag", c0.ElemType, c1.ElemType, func(et string) Value { return c0.Merge(c1, et) }, line, col)
	case *MapValue:
		c1, ok := args[1].(*MapValue)
		if !ok {
			return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot merge map with %s", TypeName(args[1])), "Both arguments to 'merge' must be maps.")
		}
		if c0.KeyType != c1.KeyType || c0.ValType != c1.ValType {
			return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot merge map of %s by %s with map of %s by %s", c0.ValType, c0.KeyType, c1.ValType, c1.KeyType), "Both maps in 'merge' must have identical value and key types.")
		}
		res, collidingKey, merged := c0.Merge(c1)
		if !merged {
			return nil, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Cannot merge maps: duplicate key %s", FormatValue(collidingKey)),
				"Ensure both maps have disjoint keys before calling 'merge'.",
			)
		}
		return res, nil
	default:
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("merge requires two sets, two bags, or two maps, got %s and %s", TypeName(args[0]), TypeName(args[1])),
			"Use 'concat <seq1> <seq2>' for sequences.",
		)
	}
}

func (ev *Evaluator) builtinConcat(args []Value, line, col int) (Value, error) {
	if len(args) != 2 {
		return nil, newError("RuntimeError", line, col, ev.source, "concat takes 2 arguments", "")
	}
	leftSeq, ok1 := args[0].(*SequenceValue)
	rightSeq, ok2 := args[1].(*SequenceValue)
	if !ok1 || !ok2 {
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("concat requires two sequences, got %s and %s", TypeName(args[0]), TypeName(args[1])),
			"Example: concat (sequence 1, 2) (sequence 3, 4)",
		)
	}
	if leftSeq.ElemType != "" && rightSeq.ElemType != "" && leftSeq.ElemType != rightSeq.ElemType {
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Cannot concat sequence of %s with sequence of %s", leftSeq.ElemType, rightSeq.ElemType),
			"Both sequences in 'concat' must have compatible element types.",
		)
	}
	elemType := leftSeq.ElemType
	if elemType == "" {
		elemType = rightSeq.ElemType
	}
	if elemType != "" && rightSeq.ElemType == "" {
		var typeErr error
		rightSeq.ForEach(func(_ int, el Value) bool {
			if !matchesListElemType(el, elemType, ev.global) {
				typeErr = newError(
					"TypeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Cannot concat %s into sequence of %s", structuredTypeName(el), elemType),
					fmt.Sprintf("This sequence only accepts elements of type %q.", elemType),
				)
				return false
			}
			return true
		})
		if typeErr != nil {
			return nil, typeErr
		}
	}
	if leftSeq.Len()+rightSeq.Len() > maxListSize {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("sequence size exceeds limit (%d elements)", maxListSize),
			fmt.Sprintf("Keep sequences within %d elements.", maxListSize),
		)
	}
	return leftSeq.Concat(rightSeq, elemType), nil
}

func (ev *Evaluator) builtinPut(args []Value, line, col int) error {
	if len(args) != 2 {
		return newError("RuntimeError", line, col, ev.source, "put takes 2 arguments", "Write: put <inbox> <value>")
	}
	ib, ok := args[0].(*InboxValue)
	if !ok {
		return newError("TypeError", line, col, ev.source, fmt.Sprintf("'put' requires an inbox as first argument, got %s", TypeName(args[0])), "Create an inbox with 'ch = inbox of <type>' first.")
	}
	if !matchesListElemType(args[1], ib.ElemType, ev.global) {
		return newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Cannot 'put' %s into inbox of %s", structuredTypeName(args[1]), ib.ElemType),
			fmt.Sprintf("This inbox only accepts values of type %q.", ib.ElemType),
		)
	}
	freezeValueForParallel(args[1], make(map[any]bool))
	return ib.Put(ev.ctx(), args[1], line, col, ev.source)
}

func (ev *Evaluator) builtinClose(args []Value, line, col int) error {
	if len(args) != 1 {
		return newError("RuntimeError", line, col, ev.source, "close takes 1 argument", "Write: close <inbox>")
	}
	ib, ok := args[0].(*InboxValue)
	if !ok {
		return newError("TypeError", line, col, ev.source, fmt.Sprintf("'close' requires an inbox, got %s", TypeName(args[0])), "Pass an inbox created with 'inbox of <type>'.")
	}
	ib.Close()
	return nil
}

func (ev *Evaluator) builtinSum(args []Value, line, col int) (Value, error) {
	if len(args) != 1 {
		return nil, newError("RuntimeError", line, col, ev.source, "sum takes 1 argument", "")
	}
	total, _, err := ev.sumNumericContainer(args[0], "sum", false, line, col)
	if err != nil {
		return nil, err
	}
	return total, nil
}

func (ev *Evaluator) builtinAvg(args []Value, line, col int) (Value, error) {
	if len(args) != 1 {
		return nil, newError("RuntimeError", line, col, ev.source, "avg takes 1 argument", "")
	}
	total, count, err := ev.sumNumericContainer(args[0], "avg", true, line, col)
	if err != nil {
		return nil, err
	}
	return total / float64(count), nil
}

func (ev *Evaluator) sumNumericContainer(arg Value, op string, needNonEmpty bool, line, col int) (float64, int, error) {
	switch c := arg.(type) {
	case *SequenceValue:
		if !isNumericListForEnv(c, ev.global) {
			if op == "avg" {
				return 0, 0, newError("TypeError", line, col, ev.source, fmt.Sprintf("avg requires a sequence of numbers, got %s", describeListOrType(arg)), "Pass a non-empty numeric sequence, e.g. avg (sequence 10, 20).")
			}
			return 0, 0, newError("TypeError", line, col, ev.source, fmt.Sprintf("sum requires a numeric container, got %s", describeListOrType(arg)), "Pass a numeric sequence, set, or bag to 'sum'.")
		}
		if needNonEmpty && c.Len() == 0 {
			return 0, 0, newError("RuntimeError", line, col, ev.source, "Cannot compute average of an empty sequence", "Check 'count xs > 0' before calling 'avg'.")
		}
		total := 0.0
		c.ForEach(func(_ int, el Value) bool {
			total += el.(float64)
			return true
		})
		return total, c.Len(), nil
	case *SetValue:
		return ev.sumNumericSet(c, op, needNonEmpty, line, col)
	case *BagValue:
		return ev.sumNumericBag(c, op, needNonEmpty, line, col)
	case *GridValue:
		if c.ElemType != "" && !isNumericElemType(c.ElemType, ev.global) {
			return 0, 0, newError("TypeError", line, col, ev.source, fmt.Sprintf("%s requires a grid of numbers, got grid of %s", op, c.ElemType), fmt.Sprintf("Pass a numeric grid to '%s'.", op))
		}
		if !isNumericListForEnv(c.Cells, ev.global) {
			return 0, 0, newError("TypeError", line, col, ev.source, fmt.Sprintf("%s requires a grid of numbers", op), fmt.Sprintf("Pass a numeric grid to '%s'.", op))
		}
		total := 0.0
		c.Cells.ForEach(func(_ int, el Value) bool {
			total += el.(float64)
			return true
		})
		return total, c.Len(), nil
	default:
		hint := "Pass a numeric sequence, set, or bag, e.g. sum (sequence 1, 2, 3)."
		if op == "avg" {
			hint = "Pass a non-empty numeric sequence, set, or bag, e.g. avg (sequence 10, 20)."
		}
		return 0, 0, newError("TypeError", line, col, ev.source, fmt.Sprintf("%s requires a sequence, set, or bag of numbers, got %s", op, TypeName(arg)), hint)
	}
}

func (ev *Evaluator) sumNumericUnordered(kind, elemType string, length int, forEach func(func(Value, int) bool), op string, needNonEmpty bool, line, col int) (float64, int, error) {
	if elemType != "" && !isNumericElemType(elemType, ev.global) {
		hint := fmt.Sprintf("Pass a numeric %s to '%s'.", kind, op)
		if op == "avg" {
			hint = fmt.Sprintf("Pass a non-empty numeric %s to 'avg'.", kind)
		}
		return 0, 0, newError("TypeError", line, col, ev.source, fmt.Sprintf("%s requires a %s of numbers, got %s of %s", op, kind, kind, elemType), hint)
	}
	if needNonEmpty && length == 0 {
		return 0, 0, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Cannot compute average of an empty %s", kind), "Check 'count xs > 0' before calling 'avg'.")
	}
	total := 0.0
	var elemErr error
	forEach(func(el Value, mult int) bool {
		n, ok := el.(float64)
		if !ok {
			hint := ""
			if op == "sum" {
				hint = fmt.Sprintf("Pass a numeric %s to 'sum'.", kind)
			}
			elemErr = newError("TypeError", line, col, ev.source, fmt.Sprintf("%s requires a %s of numbers, got %s", op, kind, TypeName(el)), hint)
			return false
		}
		total += n * float64(mult)
		return true
	})
	if elemErr != nil {
		return 0, 0, elemErr
	}
	return total, length, nil
}

func (ev *Evaluator) sumNumericSet(c *SetValue, op string, needNonEmpty bool, line, col int) (float64, int, error) {
	return ev.sumNumericUnordered("set", c.ElemType, c.Len(), func(fn func(Value, int) bool) {
		for _, el := range c.ToSortedSlice() {
			if !fn(el, 1) {
				return
			}
		}
	}, op, needNonEmpty, line, col)
}

func (ev *Evaluator) sumNumericBag(c *BagValue, op string, needNonEmpty bool, line, col int) (float64, int, error) {
	return ev.sumNumericUnordered("bag", c.ElemType, c.Len(), func(fn func(Value, int) bool) {
		for _, ent := range c.ToSortedEntries() {
			if !fn(ent.Value, ent.Count) {
				return
			}
		}
	}, op, needNonEmpty, line, col)
}

func (ev *Evaluator) builtinSort(args []Value, line, col int) (Value, error) {
	if len(args) != 1 {
		return nil, newError("RuntimeError", line, col, ev.source, "sort takes 1 argument", "")
	}
	if sv, ok := args[0].(*SetValue); ok {
		return NewSequence(sv.ElemType, sv.ToSortedSlice()...), nil
	}
	if bv, ok := args[0].(*BagValue); ok {
		return NewSequence(bv.ElemType, bv.ToSortedSlice()...), nil
	}
	if _, isMap := args[0].(*MapValue); isMap {
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			"Cannot sort an unordered map without a 'by' clause",
			"Sorting a map requires a 'by' clause (e.g. 'sort m by it.value' or 'sort m by -it.value, it.key').",
		)
	}
	lv, ok := args[0].(*SequenceValue)
	if !ok {
		return nil, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("sort requires a sequence, set, or bag, got %s", TypeName(args[0])),
			"Pass a sequence, set, or bag, e.g. sort (sequence 3, 1, 2).",
		)
	}
	if lv.Len() == 0 {
		return NewSequence(lv.ElemType), nil
	}
	if isNumericListForEnv(lv, ev.global) {
		nums := make([]float64, lv.Len())
		lv.ForEach(func(i int, el Value) bool {
			nums[i] = el.(float64)
			return true
		})
		slices.Sort(nums)
		out := make([]Value, len(nums))
		for i, n := range nums {
			out[i] = n
		}
		return NewSequence("number", out...), nil
	}
	if isTextListForEnv(lv, ev.global) {
		strs := make([]string, lv.Len())
		lv.ForEach(func(i int, el Value) bool {
			strs[i] = el.(string)
			return true
		})
		slices.Sort(strs)
		out := make([]Value, len(strs))
		for i, s := range strs {
			out[i] = s
		}
		return NewSequence("text", out...), nil
	}
	return nil, newError(
		"TypeError",
		line,
		col,
		ev.source,
		fmt.Sprintf("sort requires a homogeneous sequence of numbers or text, got %s", describeListOrType(args[0])),
		"Only number and text sequences can be sorted directly.",
	)
}

func (ev *Evaluator) builtinContains(args []Value, line, col int) (Value, error) {
	if len(args) != 2 {
		return nil, newError("RuntimeError", line, col, ev.source, "contains takes 2 arguments", "")
	}
	switch container := args[0].(type) {
	case string:
		sub, ok2 := args[1].(string)
		if !ok2 {
			return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("contains on text requires a text argument, got %s", TypeName(args[1])), "Example: check contains email \"@example.com\" -> ...")
		}
		return strings.Contains(container, sub), nil
	case *SequenceValue:
		return ev.sequenceContains(container, args[1], line, col)
	case *SetValue:
		return container.Contains(args[1]), nil
	case *BagValue:
		return container.Contains(args[1]), nil
	case *MapValue:
		return container.Contains(args[1]), nil
	case *GridValue:
		return container.Contains(args[1]), nil
	default:
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("contains requires text or a list of atomic values, got %s", TypeName(args[0])), "Example: check contains roles \"admin\" -> ...")
	}
}

func (ev *Evaluator) sequenceContains(container *SequenceValue, item Value, line, col int) (bool, error) {
	if container.ElemType != "" && !isAtomicListElemType(container.ElemType, ev.global) {
		return false, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot use 'contains' on sequence of %s; 'contains' only supports text or sequences of atomic values", container.ElemType), "Use 'count (filter xs where it is ...) > 0' to query record sequences.")
	}
	if !isAtomicValue(item) {
		return false, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot use 'contains' with non-atomic %s", structuredTypeName(item)), "Use 'count (filter xs where it is ...) > 0' to query record sequences.")
	}
	if container.ElemType != "" {
		if !matchesListElemType(item, container.ElemType, ev.global) {
			if _, isUnion := lookupUnion(ev.global, container.ElemType); isUnion {
				return false, newError("TypeError", line, col, ev.source, fmt.Sprintf("Value %s is not valid for sequence union %q", formatScalarErrVal(item), container.ElemType), fmt.Sprintf("Provide a valid member of union %s.", container.ElemType))
			}
			return false, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot check 'contains' for %s in sequence of %s", structuredTypeName(item), container.ElemType), fmt.Sprintf("Provide a value of type %q.", container.ElemType))
		}
	} else {
		var nonAtomicErr error
		container.ForEach(func(_ int, el Value) bool {
			if !isAtomicValue(el) {
				nonAtomicErr = newError("TypeError", line, col, ev.source, "Cannot use 'contains' on sequence containing non-atomic values", "Use 'count (filter xs where it is ...) > 0' to query record sequences.")
				return false
			}
			return true
		})
		if nonAtomicErr != nil {
			return false, nonAtomicErr
		}
	}
	found := false
	container.ForEach(func(_ int, el Value) bool {
		if ValuesEqual(el, item) {
			found = true
			return false
		}
		return true
	})
	return found, nil
}
