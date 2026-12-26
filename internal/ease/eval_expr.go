package ease

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

func (ev *Evaluator) EvalExpr(expr Expr, env *Env) (Value, error) {
	switch e := expr.(type) {
	case *NumberExpr:
		return e.Value, nil
	case *StringExpr:
		return e.Value, nil
	case *InterpStringExpr:
		return ev.evalInterpStringExpr(e, env)
	case *BoolExpr:
		return e.Value, nil
	case *IdentExpr:
		return ev.evalIdentExpr(e, env)
	case *SequenceExpr:
		return ev.evalSequenceExpr(e, env)
	case *MapExpr:
		return ev.evalMapExpr(e, env)
	case *GridExpr:
		return ev.evalGridExpr(e, env)
	case *TypedSequenceExpr:
		return ev.evalTypedSequenceExpr(e, env)
	case *UnaryExpr:
		return ev.evalUnaryExpr(e, env)
	case *BinaryExpr:
		return ev.evalBinaryExpr(e, env)
	case *LookupExpr:
		return ev.evalLookupExpr(e, env)
	case *TypeCheckExpr:
		return ev.evalTypeCheckExpr(e, env)
	case *CastExpr:
		return ev.evalCastExpr(e, env)
	case *FieldExpr:
		return ev.evalFieldExpr(e, env)
	case *WithExpr:
		return ev.evalWithExpr(e, env)
	case *UpdateExpr:
		return ev.evalUpdateExpr(e, env)
	case *SortByExpr:
		return ev.evalSortByExpr(e, env)
	case *WhereExpr:
		return ev.evalWhereExpr(e, env)
	case *ProjectExpr:
		return ev.evalProjectExpr(e, env)
	case *QuantifierExpr:
		return ev.evalQuantifierExpr(e, env)
	case *CallExpr:
		return ev.evalCallExpr(e, env)
	case *MatchExpr:
		return ev.evalMatchExpr(e, env)
	case *SwarmLoopExpr:
		return ev.evalSwarmLoop(e, env)
	case *InboxExpr:
		return ev.evalInboxExpr(e)
	case *TakeExpr:
		return ev.evalTakeExpr(e, env)
	case *NumberConstraintExpr:
		return ev.evalNumberConstraintExpr(e, env)
	case *TextPatternExpr:
		return ev.evalTextPatternExpr(e, env)
	}

	line, col := expr.Pos()
	return nil, newError("RuntimeError", line, col, ev.source, "Unsupported expression", "")
}

func (ev *Evaluator) evalInterpStringExpr(e *InterpStringExpr, env *Env) (Value, error) {
	var b strings.Builder
	for _, part := range e.Parts {
		if !part.IsExpr {
			if int64(b.Len())+int64(len(part.Text)) > maxStringBytes {
				return nil, newError("RuntimeError", e.Line, e.Col, ev.source,
					fmt.Sprintf("Text length exceeds %d MB limit", maxStringBytes/(1024*1024)),
					"Keep combined text values within the 50 MB limit.")
			}
			b.WriteString(part.Text)
			continue
		}
		val, err := ev.EvalExpr(part.Expr, env)
		if err != nil {
			return nil, err
		}
		if !isAtomicEaseValue(val) {
			pLine, pCol := part.Expr.Pos()
			if pLine == 0 {
				pLine, pCol = e.Line, e.Col
			}
			return nil, newError(
				"TypeError",
				pLine,
				pCol,
				ev.source,
				fmt.Sprintf("Cannot interpolate %s into text", TypeName(val)),
				"String interpolation '{...}' only allows atomic values (text, number). Interpolate a field like '{hero.hp}' or use '<value> as json'.",
			)
		}
		formatted := FormatValue(val)
		if int64(b.Len())+int64(len(formatted)) > maxStringBytes {
			return nil, newError("RuntimeError", e.Line, e.Col, ev.source,
				fmt.Sprintf("Text length exceeds %d MB limit", maxStringBytes/(1024*1024)),
				"Keep combined text values within the 50 MB limit.")
		}
		b.WriteString(formatted)
	}
	return b.String(), nil
}

func (ev *Evaluator) evalIdentExpr(e *IdentExpr, env *Env) (Value, error) {
	val, ok, blockedKind := env.lookupCheckedKind(e.Name)
	if !ok {
		if blockedKind == 2 {
			return nil, newError(
				"RuntimeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Cannot modify outer variable %q inside 'swarm over'", e.Name),
				fmt.Sprintf("Assign to a different local variable name instead of reusing outer %q.", e.Name),
			)
		}
		if itVal, hasIt := env.Lookup("it"); hasIt {
			if rec, isRec := itVal.(*RecordValue); isRec && rec != nil {
				if _, hasField := rec.Fields[e.Name]; hasField {
					return nil, newError(
						"RuntimeError",
						e.Line,
						e.Col,
						ev.source,
						fmt.Sprintf("Unknown variable %q (field %q belongs to loop item 'it' of type %s â€” write 'it.%s')", e.Name, e.Name, rec.TypeName, e.Name),
						fmt.Sprintf("Record fields are not injected into 'loop' blocks. Use 'it.%s' instead of bare '%s'.", e.Name, e.Name),
					)
				}
			}
		}
		varHint := fmt.Sprintf("Define %q first with '%s = ...' or 'def %s = ...'.", e.Name, e.Name, e.Name)
		var modMatches []string
		for modAlias, modEv := range ev.modules {
			if _, ok := modEv.global.LookupFunc(e.Name); ok {
				modMatches = append(modMatches, fmt.Sprintf("%s:%s", modAlias, e.Name))
			}
		}
		slices.Sort(modMatches)
		if len(modMatches) > 0 {
			varHint = fmt.Sprintf("Did you mean '%s'? Module functions must be called with ':'.", modMatches[0])
		} else {
			candidates := append(env.collectVisibleNames(), ev.collectCallableNames()...)
			if suggestion := closestTypeName(e.Name, candidates); suggestion != "" {
				varHint = fmt.Sprintf("Did you mean %q? %s", suggestion, varHint)
			}
		}
		return nil, newError(
			"RuntimeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("Unknown variable %q", e.Name),
			varHint,
		)
	}
	return val, nil
}

func (ev *Evaluator) evalUnaryExpr(e *UnaryExpr, env *Env) (Value, error) {
	right, err := ev.EvalExpr(e.Right, env)
	if err != nil {
		return nil, err
	}
	switch e.Op {
	case "-":
		num, ok := right.(float64)
		if !ok {
			return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Cannot negate %s", TypeName(right)), "Unary '-' only works on numbers.")
		}
		return -num, nil
	case "not":
		b, ok := right.(bool)
		if !ok {
			return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("'not' requires a condition, got %s", TypeName(right)), "Example: not (x is 0)")
		}
		return !b, nil
	}
	return nil, newError("RuntimeError", e.Line, e.Col, ev.source, "Unsupported unary operator", "")
}

func (ev *Evaluator) evalBinaryExpr(e *BinaryExpr, env *Env) (Value, error) {
	if e.Op == "and" || e.Op == "or" {
		return ev.evalBinaryShortCircuit(e, env)
	}
	left, err := ev.EvalExpr(e.Left, env)
	if err != nil {
		return nil, err
	}
	right, err := ev.EvalExpr(e.Right, env)
	if err != nil {
		return nil, err
	}
	if condErr := ev.checkNotConditionValue(left, e.Line, e.Col); condErr != nil {
		return nil, condErr
	}
	if condErr := ev.checkNotConditionValue(right, e.Line, e.Col); condErr != nil {
		return nil, condErr
	}
	if e.Op == "is" || e.Op == "is not" {
		if litErr := ev.checkBinaryUnionFieldLiteral(e, env); litErr != nil {
			return nil, litErr
		}
	}
	return ev.evalBinaryOp(e.Op, left, right, e.Line, e.Col)
}

func (ev *Evaluator) evalBinaryShortCircuit(e *BinaryExpr, env *Env) (Value, error) {
	lv, err := ev.EvalExpr(e.Left, env)
	if err != nil {
		return nil, err
	}
	lb, ok := lv.(bool)
	if !ok {
		return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("'%s' requires condition values, got %s", e.Op, TypeName(lv)), "")
	}
	if e.Op == "and" && !lb {
		return false, nil
	}
	if e.Op == "or" && lb {
		return true, nil
	}
	rv, err := ev.EvalExpr(e.Right, env)
	if err != nil {
		return nil, err
	}
	rb, ok := rv.(bool)
	if !ok {
		return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("'%s' requires condition values, got %s", e.Op, TypeName(rv)), "")
	}
	return rb, nil
}

func (ev *Evaluator) checkBinaryUnionFieldLiteral(e *BinaryExpr, env *Env) error {
	fe, isField := e.Left.(*FieldExpr)
	if !isField {
		return nil
	}
	rightStr, isStr := e.Right.(*StringExpr)
	if !isStr {
		return nil
	}
	targetVal, tErr := ev.EvalExpr(fe.Target, env)
	if tErr != nil {
		return nil
	}
	rec, isRec := targetVal.(*RecordValue)
	if !isRec || rec.IsPrototype {
		return nil
	}
	if opts := rec.Allowed[fe.Field]; len(opts) > 0 {
		return ev.checkRuntimeUnionLiteral(rightStr.Value, opts, fmt.Sprintf("%s.%s", rec.TypeName, fe.Field), e.Line, e.Col)
	}
	return nil
}

func (ev *Evaluator) evalTypeCheckExpr(e *TypeCheckExpr, env *Env) (Value, error) {
	targetVal, err := ev.EvalExpr(e.Target, env)
	if err != nil {
		return nil, err
	}
	if err := ev.checkLeftOfIsNotType(targetVal, e.Line, e.Col); err != nil {
		return nil, err
	}
	matched := matchesEaseType(targetVal, e.TypeName)
	if e.Negated {
		return !matched, nil
	}
	return matched, nil
}

func (ev *Evaluator) isSystemIOCall(call *CallExpr, fn string) bool {
	if call == nil || call.Callee != fn || call.Module == "" {
		return false
	}
	if modEv := ev.modules[call.Module]; modEv != nil && modEv.global != nil {
		_, hasFileInfo := modEv.global.Lookup("file_info")
		return hasFileInfo
	}
	return call.Module == "system"
}

func (ev *Evaluator) evalCastExpr(e *CastExpr, env *Env) (Value, error) {
	if call, isCall := e.Target.(*CallExpr); isCall && ev.isSystemIOCall(call, "load") && (e.TypeName == "csv" || e.TypeName == "bytes" || e.TypeName == "text" || e.TypeName == "json") {
		if handled, val, err := ev.evalLoadCastExpr(e, call, env); handled {
			return val, err
		}
	}
	if call, isCall := e.Target.(*CallExpr); isCall && ev.isSystemIOCall(call, "save") {
		return ev.evalSaveCastExpr(e, call, env)
	}
	targetVal, err := ev.EvalExpr(e.Target, env)
	if err != nil {
		if e.Fallback != nil {
			if lookupExpr, isLookup := e.Target.(*LookupExpr); isLookup && lookupExpr.Fallback == nil {
				if _, ok := errors.AsType[*lookupMissError](err); ok {
					line, col := e.TypeLine, e.TypeCol
					if line == 0 {
						line, col = e.Line, e.Col
					}
					if _, typeErr := ev.validateCastFallbackType(e, env, line, col); typeErr != nil {
						return nil, typeErr
					}
					return ev.evalValidatedCastFallback(e, env)
				}
			}
		}
		return nil, err
	}
	return ev.castValue(e, targetVal, env)
}

func (ev *Evaluator) evalLoadCastExpr(e *CastExpr, call *CallExpr, env *Env) (bool, Value, error) {
	if e.Fallback != nil && e.TypeName != "text" && e.TypeName != "bytes" {
		return true, nil, newError(
			"TypeError",
			e.OrLine,
			e.OrCol,
			ev.source,
			fmt.Sprintf("'or' fallback cannot be used with 'load ... as %s'", e.TypeName),
			"Handle file loading errors separately; 'or' fallbacks are for value conversions.",
		)
	}
	if len(call.Args) != 1 {
		return false, nil, nil
	}
	pathVal, err := ev.EvalExpr(call.Args[0], env)
	if err != nil {
		return true, nil, err
	}
	pathStr, ok := pathVal.(string)
	if !ok {
		return true, nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("load requires a text file path, got %s", TypeName(pathVal)), "Example: load \"./data.csv\" as csv")
	}
	loaded, loadErr := ev.evalLoad(pathStr, e.TypeName, e.Line, e.Col)
	if loadErr == nil {
		return true, loaded, nil
	}
	var ioErr *loadIOError
	if e.Fallback != nil && errors.As(loadErr, &ioErr) {
		fbVal, fbErr := ev.evalLoadCastFallback(e, env)
		return true, fbVal, fbErr
	}
	return true, nil, loadErr
}

func (ev *Evaluator) evalLoadCastFallback(e *CastExpr, env *Env) (Value, error) {
	fbVal, fbErr := ev.EvalExpr(e.Fallback, env)
	if fbErr != nil {
		return nil, fbErr
	}
	if e.TypeName == "text" {
		if _, isStr := fbVal.(string); !isStr {
			return nil, newError("TypeError", e.OrLine, e.OrCol, ev.source, fmt.Sprintf("'load ... or' fallback must be text, got %s", TypeName(fbVal)), "Example: load \"./config.txt\" or \"\"")
		}
		return fbVal, nil
	}
	seq, isSeq := fbVal.(*SequenceValue)
	if !isSeq {
		return nil, newError("TypeError", e.OrLine, e.OrCol, ev.source, fmt.Sprintf("'load ... as bytes or' fallback must be a sequence of numbers (0..255), got %s", TypeName(fbVal)), "Example: load \"./blob.bin\" as bytes or sequence of number")
	}
	for i := 0; i < seq.Len(); i++ {
		n, isNum := seq.At(i).(float64)
		if !isNum || math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || n < 0 || n > 255 {
			return nil, newError("RuntimeError", e.OrLine, e.OrCol, ev.source, fmt.Sprintf("'load ... as bytes or' fallback element %d must be an integer byte in 0..255", i+1), "Provide integer byte values 0..255.")
		}
	}
	return fbVal, nil
}

func (ev *Evaluator) evalSaveCastExpr(e *CastExpr, call *CallExpr, env *Env) (Value, error) {
	if e.Fallback != nil {
		return nil, newError(
			"TypeError",
			e.OrLine,
			e.OrCol,
			ev.source,
			"'or' fallback cannot be used with 'save'",
			"Write: save \"./out.json\" data as json",
		)
	}
	if len(call.Args) != 2 {
		return nil, newError("RuntimeError", e.Line, e.Col, ev.source, "save takes 2 arguments (path, data)", "")
	}
	pathVal, err := ev.EvalExpr(call.Args[0], env)
	if err != nil {
		return nil, err
	}
	pathStr, ok := pathVal.(string)
	if !ok {
		return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("save requires a text file path as first argument, got %s", TypeName(pathVal)), "Example: save \"./out.json\" data as json")
	}
	dataVal, err := ev.EvalExpr(call.Args[1], env)
	if err != nil {
		return nil, err
	}
	if saveErr := ev.evalSave(pathStr, dataVal, e.TypeName, env, e.Line, e.Col); saveErr != nil {
		return nil, saveErr
	}
	return nil, nil
}

func (ev *Evaluator) evalFieldExpr(e *FieldExpr, env *Env) (Value, error) {
	if id, ok := e.Target.(*IdentExpr); ok && id.Name == "it" && e.Field == "index" {
		if idx, hasIdx := env.LookupLoopIndex(); hasIdx {
			return idx, nil
		}
	}
	targetVal, err := ev.EvalExpr(e.Target, env)
	if err != nil {
		return nil, err
	}
	if mv, ok := targetVal.(*ModuleValue); ok {
		if _, isFunc := mv.Env.LookupFunc(e.Field); isFunc {
			return nil, newError(
				"RuntimeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Use ':' to call module functions, e.g. '%s:%s ...'", mv.Name, e.Field),
				"Access module constants and blueprints with '.', and call module functions with ':'.",
			)
		}
		val, exists := mv.Env.Lookup(e.Field)
		if !exists {
			return nil, newError(
				"RuntimeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Module %q has no member %q", mv.Name, e.Field),
				fmt.Sprintf("Check exported 'def' constants, records, or functions in module %q.", mv.Name),
			)
		}
		return val, nil
	}
	if gv, ok := targetVal.(*GridValue); ok {
		switch e.Field {
		case "x":
			return float64(gv.Width), nil
		case "y":
			return float64(gv.Height), nil
		case "width", "height":
			return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid has no field '.%s'", e.Field), "Use '<grid>.x' and '<grid>.y' to read grid dimensions.")
		default:
			return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid has no field '.%s'", e.Field), "Grids only have '.x' and '.y' fields.")
		}
	}
	if gc, ok := targetVal.(*GridCellValue); ok {
		switch e.Field {
		case "x":
			return gc.X, nil
		case "y":
			return gc.Y, nil
		case "value":
			return gc.Val, nil
		default:
			return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("Grid cell 'it' has no field %q", e.Field), "Available fields on grid cell 'it': x, y, value.")
		}
	}
	if me, ok := targetVal.(*MapEntryValue); ok {
		switch e.Field {
		case "key":
			return me.Key, nil
		case "value":
			return me.Val, nil
		default:
			return nil, newError(
				"TypeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Map entry 'it' has no field %q", e.Field),
				"Available fields on map entry 'it': key, value.",
			)
		}
	}
	if _, ok := targetVal.(*MapValue); ok {
		return nil, newError(
			"TypeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("Cannot read field '.%s' on typed map", e.Field),
			fmt.Sprintf("Use 'get <map> %q' instead of dot access.", e.Field),
		)
	}
	if mv, ok := targetVal.(*RawMapValue); ok {
		val, exists := mv.Fields[e.Field]
		if !exists {
			return nil, newError(
				"RuntimeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("map has no field %q", e.Field),
				missingFieldHint(e.Field, mv.Order),
			)
		}
		return val, nil
	}
	rec, ok := targetVal.(*RecordValue)
	if !ok {
		return nil, newError(
			"RuntimeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("Cannot read field '.%s' on %s", e.Field, TypeName(targetVal)),
			"Field access '.name' only works on 'def' records or maps.",
		)
	}
	val, exists := rec.Fields[e.Field]
	if !exists {
		return nil, newError(
			"RuntimeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("%s has no field %q", rec.TypeName, e.Field),
			missingFieldHint(e.Field, rec.Order),
		)
	}
	return val, nil
}

func (ev *Evaluator) evalCallExpr(e *CallExpr, env *Env) (Value, error) {
	if e.Module != "" && e.Callee == "extract" && len(e.Args) == 2 {
		if patExpr, isPat := e.Args[1].(*TextPatternExpr); isPat {
			srcVal, err := ev.EvalExpr(e.Args[0], env)
			if err != nil {
				return nil, err
			}
			src, isStr := srcVal.(string)
			if !isStr {
				return nil, newError("TypeError", e.Line, e.Col, ev.source, fmt.Sprintf("text:extract source must be text, got %s", TypeName(srcVal)), "Pass a text value as the first argument to text:extract.")
			}
			tpVal, err := ev.evalTextPatternExpr(patExpr, env)
			if err != nil {
				return nil, err
			}
			tp, _ := tpVal.(*TextPatternValue)
			return extractTextByPattern(src, tp.Pattern, e.Line, e.Col, ev.source)
		}
	}
	args := make([]Value, len(e.Args))
	for i, a := range e.Args {
		v, err := ev.EvalExpr(a, env)
		if err != nil {
			return nil, err
		}
		if condErr := ev.checkNotConditionValue(v, e.Line, e.Col); condErr != nil {
			return nil, condErr
		}
		args[i] = v
	}
	if e.Module != "" {
		modEv, ok := ev.modules[e.Module]
		if !ok {
			return nil, newError("RuntimeError", e.Line, e.Col, ev.source, fmt.Sprintf("Unknown module %q", e.Module), "")
		}
		return modEv.callModuleFunction(e.Callee, args, e.Line, e.Col)
	}
	return ev.callFunction(e.Callee, args, e.Line, e.Col)
}

func (ev *Evaluator) evalMatchExpr(e *MatchExpr, env *Env) (Value, error) {
	targetVal, err := ev.EvalExpr(e.Target, env)
	if err != nil {
		return nil, err
	}
	if condErr := ev.checkNotConditionValue(targetVal, e.Line, e.Col); condErr != nil {
		return nil, condErr
	}
	switch tv := targetVal.(type) {
	case string:
		return ev.evalMatchStringExpr(e, tv, env)
	case *SequenceValue:
		return ev.evalMatchList(tv, e.Arms, e.ElseValue, env, e.Line, e.Col)
	default:
		return nil, newError(
			"RuntimeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("'match' requires text or a sequence of text, got %s", TypeName(targetVal)),
			"Pass a text string or a sequence of text items to 'match'.",
		)
	}
}

func (ev *Evaluator) evalMatchStringExpr(e *MatchExpr, tv string, env *Env) (Value, error) {
	for _, arm := range e.Arms {
		bindings, matched, err := matchPatternRunes(tv, arm.Pattern, env, ev.source)
		if err != nil {
			return nil, err
		}
		if !matched {
			continue
		}
		armEnv := NewEnv(env)
		for k, v := range bindings {
			armEnv.Define(k, v, false)
		}
		val, err := ev.EvalExpr(arm.Value, armEnv)
		if err != nil {
			return nil, err
		}
		if condErr := ev.checkNotConditionValue(val, arm.Line, arm.Col); condErr != nil {
			return nil, condErr
		}
		return val, nil
	}
	val, err := ev.EvalExpr(e.ElseValue, NewEnv(env))
	if err != nil {
		return nil, err
	}
	if condErr := ev.checkNotConditionValue(val, e.Line, e.Col); condErr != nil {
		return nil, condErr
	}
	return val, nil
}

func (ev *Evaluator) evalNumberConstraintExpr(e *NumberConstraintExpr, env *Env) (Value, error) {
	bounds := make([]resolvedBound, 0, len(e.Bounds))
	for _, b := range e.Bounds {
		val, err := ev.EvalExpr(b.Value, env)
		if err != nil {
			return nil, err
		}
		n, ok := val.(float64)
		if !ok {
			return nil, newError("TypeError", b.Line, b.Col, ev.source, "Number constraint bound must evaluate to a number", "Use a numeric literal or constant.")
		}
		bounds = append(bounds, resolvedBound{op: b.Op, val: n})
	}
	return &NumberRangeValue{Bounds: bounds}, nil
}

func (ev *Evaluator) evalTextPatternExpr(e *TextPatternExpr, env *Env) (Value, error) {
	segs := make([]resolvedTextPatternSeg, 0, len(e.Segments))
	for _, seg := range e.Segments {
		if !seg.IsExpr {
			segs = append(segs, resolvedTextPatternSeg{
				isLiteral: true,
				literal:   seg.Literal,
			})
			continue
		}
		optVals, err := ev.evalUnionVariantExpr(seg.TypeRef, env)
		if err != nil {
			return nil, err
		}
		subVariants := make([]resolvedUnionVariant, 0, len(optVals))
		for _, ov := range optVals {
			switch v := ov.(type) {
			case string:
				subVariants = append(subVariants, resolvedUnionVariant{kind: variantStringLit, strVal: v})
			case *TextPatternValue:
				subVariants = append(subVariants, resolvedUnionVariant{kind: variantTextPattern, textPattern: v.Pattern})
			}
		}
		segs = append(segs, resolvedTextPatternSeg{
			isLiteral:   false,
			subVariants: subVariants,
			repeat:      seg.Repeat,
		})
	}
	return &TextPatternValue{
		Pattern: &resolvedTextPattern{
			raw:  e.Raw,
			segs: segs,
		},
	}, nil
}
