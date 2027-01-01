package ease

import (
	"fmt"
	"math"
	"strings"
)

func (ev *Evaluator) builtinSplit(args []Value, line, col int) (Value, error) {
	if len(args) != 2 {
		return nil, newError("RuntimeError", line, col, ev.source, "split takes 2 arguments", "")
	}
	s, ok1 := args[0].(string)
	sep, ok2 := args[1].(string)
	if !ok1 || !ok2 {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("split requires two text arguments, got %s and %s", TypeName(args[0]), TypeName(args[1])), "Example: split \"a,b,c\" \",\"")
	}
	parts := strings.Split(s, sep)
	if len(parts) > maxListSize {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("split result exceeds sequence limit (%d elements)", maxListSize),
			fmt.Sprintf("Keep split results within %d elements.", maxListSize),
		)
	}
	out := make([]Value, len(parts))
	for i, p := range parts {
		out[i] = p
	}
	return NewSequence("text", out...), nil
}

func (ev *Evaluator) builtinJoin(args []Value, line, col int) (Value, error) {
	if len(args) != 2 {
		return nil, newError("RuntimeError", line, col, ev.source, "join takes 2 arguments", "")
	}
	lv, ok1 := args[0].(*SequenceValue)
	sep, ok2 := args[1].(string)
	if !ok1 || !isTextListForEnv(lv, ev.global) || !ok2 {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("join requires a sequence of text and a text separator, got %s and %s", describeListOrType(args[0]), TypeName(args[1])), "Example: join (sequence \"a\", \"b\") \"-\"")
	}
	strs := make([]string, lv.Len())
	var totalBytes int64
	sepLen := int64(len(sep))
	lv.ForEach(func(i int, el Value) bool {
		s := el.(string)
		totalBytes += int64(len(s))
		if i > 0 {
			totalBytes += sepLen
		}
		strs[i] = s
		return true
	})
	if totalBytes > maxStringBytes {
		return nil, newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("Text length exceeds %d MB limit", maxStringBytes/(1024*1024)),
			"Keep combined text values within the 50 MB limit.")
	}
	return strings.Join(strs, sep), nil
}

func (ev *Evaluator) builtinText1(name string, args []Value, line, col int) (Value, error) {
	if len(args) != 1 {
		return nil, newError("RuntimeError", line, col, ev.source, name+" takes 1 argument", "")
	}
	s, ok := args[0].(string)
	if !ok {
		hints := map[string]string{
			"trim":  "Example: trim \"  hello  \"",
			"upper": "Example: upper \"hello\"",
			"lower": "Example: lower \"HELLO\"",
		}
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("%s requires text, got %s", name, TypeName(args[0])), hints[name])
	}
	switch name {
	case "trim":
		return strings.TrimSpace(s), nil
	case "upper":
		return strings.ToUpper(s), nil
	default:
		return strings.ToLower(s), nil
	}
}

func (ev *Evaluator) builtinSlice(args []Value, line, col int) (Value, error) {
	if len(args) != 3 {
		return nil, newError("RuntimeError", line, col, ev.source, "slice takes 3 arguments", "Example: slice items 1 3")
	}
	startNum, ok1 := args[1].(float64)
	endNum, ok2 := args[2].(float64)
	if !ok1 || !ok2 {
		return nil, newError("TypeError", line, col, ev.source, "slice start and end must be numbers", "Example: slice items 1 3")
	}
	if math.IsNaN(startNum) || math.IsInf(startNum, 0) || math.Trunc(startNum) != startNum ||
		math.IsNaN(endNum) || math.IsInf(endNum, 0) || math.Trunc(endNum) != endNum {
		return nil, newError("RuntimeError", line, col, ev.source, "slice start and end must be whole numbers", "Use 1-based integer indices such as 1, 2, 3.")
	}
	clampInclusiveBounds := func(length int) (int, int) {
		if length == 0 || endNum < 1 || startNum > float64(length) || startNum > endNum {
			return 0, 0
		}
		s := max(1, int(startNum))
		e := min(length, int(endNum))
		if s > e {
			return 0, 0
		}
		return s - 1, e
	}
	switch target := args[0].(type) {
	case *SequenceValue:
		s, e := clampInclusiveBounds(target.Len())
		return target.Slice(s, e), nil
	case string:
		runes := []rune(target)
		s, e := clampInclusiveBounds(len(runes))
		return string(runes[s:e]), nil
	default:
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("slice requires a sequence or text, got %s", TypeName(args[0])), "Example: slice \"hello\" 1 4")
	}
}

func (ev *Evaluator) builtinReplace(args []Value, line, col int) (Value, error) {
	if len(args) != 3 {
		return nil, newError("RuntimeError", line, col, ev.source, "replace takes 3 arguments", "")
	}
	s, ok1 := args[0].(string)
	oldStr, ok2 := args[1].(string)
	newStr, ok3 := args[2].(string)
	if !ok1 || !ok2 || !ok3 {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("replace requires three text arguments, got %s, %s, and %s", TypeName(args[0]), TypeName(args[1]), TypeName(args[2])), "Example: replace \"foo bar\" \"foo\" \"baz\"")
	}
	if oldStr == "" {
		return nil, newError("RuntimeError", line, col, ev.source, "replace requires a non-empty search text", "Pass a non-empty substring as the second argument to 'replace'.")
	}
	if len(newStr) > len(oldStr) {
		count := int64(strings.Count(s, oldStr))
		delta := int64(len(newStr) - len(oldStr))
		if int64(len(s))+count*delta > maxStringBytes {
			return nil, newError("RuntimeError", line, col, ev.source,
				fmt.Sprintf("Text length exceeds %d MB limit", maxStringBytes/(1024*1024)),
				"Keep combined text values within the 50 MB limit.")
		}
	}
	return strings.ReplaceAll(s, oldStr, newStr), nil
}
