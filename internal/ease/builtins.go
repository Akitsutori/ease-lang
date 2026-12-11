package ease

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/ianaindex"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/unicode/norm"
)

const maxFileSize = 50 * 1024 * 1024

// builtinArities defines the fixed parameter count for every built-in function.
var builtinArities = map[string]int{
	"ask":            1,
	"size":           1,
	"count":          2,
	"type":           1,
	"abs":            1,
	"floor":          1,
	"round":          1,
	"upper":          1,
	"lower":          1,
	"fields":         1,
	"http_call":      1,
	"sum":            1,
	"avg":            1,
	"sort":           1,
	"trim":           1,
	"load":           1,
	"range":          2,
	"append":         2,
	"concat":         2,
	"include":        2,
	"exclude":        2,
	"merge":          2,
	"insert":         3,
	"keys":           1,
	"split":          2,
	"join":           2,
	"contains":       2,
	"save":           2,
	"put":            2,
	"close":          1,
	"min":            2,
	"max":            2,
	"screen_present": 2,
	"screen_open":    2,
	"screen_clear":   2,
	"screen_draw":    2,
	"screen_show":    1,
	"replace":        3,
	"slice":          3,
	"net_serve_http": 2,
	"net_reply_text": 3,
	"net_reply_json": 3,
	"net_serve_tcp":  2,
	"net_send":       2,
	"rand_roll":      2,
	"rand_pick":      1,
	"rand_shuffle":   1,
	"synth_play":     1,
	"synth_stop":     0,
	"sys_args":       0,
	"sys_env":        0,
	"sys_exit":       1,
	"sys_remove":     1,
	"sys_run":        1,
	"sys_now":        0,
	"sys_clock":      0,
}

func (ev *Evaluator) callBuiltin(name string, args []Value, line, col int) (Value, bool, error) {
	switch name {
	case "ask":
		if ev.inSwarmWorker {
			return nil, true, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				"'ask' cannot be used inside 'swarm loop'",
				"Read interactive input before 'swarm loop', not inside parallel workers.",
			)
		}
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "ask requires 1 argument (prompt)", "Example: ask \"Name?\" or ask \"\"")
		}
		promptText := FormatValue(args[0])
		if promptText != "" {
			if !strings.HasSuffix(promptText, " ") {
				promptText += " "
			}
			fmt.Fprint(ev.out, promptText)
		}
		ev.logTrace("line %d: ask (waiting for stdin...)", line)
		inputLine, err := ev.inReader.ReadString('\n')
		if err != nil && err != io.EOF {
			return nil, true, newError("RuntimeError", line, col, ev.source, "Failed to read input: "+err.Error(), "")
		}
		if err == io.EOF && inputLine == "" {
			eofErr := newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				"Unexpected end of input (EOF) in 'ask'",
				"Provide interactive stdin input or handle end-of-input before calling 'ask'.",
			)
			eofErr.isAskEOF = true
			return nil, true, eofErr
		}
		if !utf8.ValidString(inputLine) {
			return nil, true, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				"Input from stdin contains invalid UTF-8 bytes",
				"Ensure standard input provides valid UTF-8 text.",
			)
		}
		res := norm.NFC.String(strings.TrimRight(inputLine, "\r\n"))
		ev.logTrace("line %d: ask received %q", line, res)
		return res, true, nil

	case "size":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "size takes 1 argument", "")
		}
		switch v := args[0].(type) {
		case *SequenceValue:
			return float64(v.Len()), true, nil
		case *SetValue:
			return float64(v.Len()), true, nil
		case *BagValue:
			return float64(v.Len()), true, nil
		case *MapValue:
			return float64(v.Len()), true, nil
		case *RawMapValue:
			return float64(len(v.Order)), true, nil
		case *GridValue:
			return float64(v.Len()), true, nil
		case string:
			return float64(len([]rune(v))), true, nil
		default:
			return nil, true, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("size requires a sequence, set, bag, map, or text, got %s", TypeName(args[0])), "")
		}

	case "count":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "count takes 2 arguments (<bag_or_sequence> <item>)", "Example: count loot \"coin\" or size loot")
		}
		switch v := args[0].(type) {
		case *BagValue:
			return float64(v.CountOf(args[1])), true, nil
		case *GridValue:
			return float64(v.CountOf(args[1])), true, nil
		case *SequenceValue:
			n := 0
			v.ForEach(func(_ int, el Value) bool {
				if ValuesEqual(el, args[1]) {
					n++
				}
				return true
			})
			return float64(n), true, nil
		case *SetValue:
			return nil, true, newError("TypeError", line, col, ev.source, "'count' cannot be used on a set", "Use 'contains <set> <item>' to check membership in a set.")
		default:
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("'count <container> <item>' requires a bag or sequence, got %s", TypeName(args[0])), "Use 'size <value>' for total length, or pass a bag or sequence to 'count <c> <item>'.")
		}

	case "type":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "type() takes 1 argument", "")
		}
		return TypeName(args[0]), true, nil

	case "range":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "range(start, end) takes 2 arguments", "")
		}
		s, ok1 := args[0].(float64)
		e, ok2 := args[1].(float64)
		if !ok1 || !ok2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "range() requires two numbers", "")
		}
		startF, endF := math.Trunc(s), math.Trunc(e)
		if math.Abs(startF) > float64(math.MaxInt64/2) || math.Abs(endF) > float64(math.MaxInt64/2) {
			return nil, true, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("range too large (limit %d elements)", maxListSize),
				fmt.Sprintf("Keep 'range start end' within %d elements.", maxListSize),
			)
		}
		if endF >= startF && (endF-startF+1) > float64(maxListSize) {
			return nil, true, newError(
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
		return NewSequence("number", out...), true, nil

	case "append":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "append takes 2 arguments", "")
		}
		seqVal, ok := args[0].(*SequenceValue)
		if !ok {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("append expects a sequence as first argument, got %s", TypeName(args[0])), "")
		}
		if seqVal.Len() >= maxListSize {
			return nil, true, newError(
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
		if elemType != "" {
			if !matchesListElemType(args[1], elemType, ev.global) {
				hint := fmt.Sprintf("This sequence only accepts elements of type %q.", elemType)
				if _, isSeq := args[1].(*SequenceValue); isSeq && elemType != "sequence" {
					hint = "Use 'concat seq1 seq2' to combine two sequences; 'append' adds a single item."
				}
				return nil, true, newError(
					"TypeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Cannot append %s into sequence of %s", gotType, elemType),
					hint,
				)
			}
		} else {
			elemType = gotType
		}
		return seqVal.AppendWithType(args[1], elemType), true, nil

	case "include":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "include takes 2 arguments", "")
		}
		switch c := args[0].(type) {
		case *SetValue:
			elemType := c.ElemType
			if elemType != "" {
				if !matchesListElemType(args[1], elemType, ev.global) {
					return nil, true, newError(
						"TypeError",
						line,
						col,
						ev.source,
						fmt.Sprintf("Cannot include %s into set of %s", structuredTypeName(args[1]), elemType),
						fmt.Sprintf("This set only accepts elements of type %q.", elemType),
					)
				}
			} else {
				elemType = structuredTypeName(args[1])
			}
			res := c.Include(args[1])
			if res.ElemType == "" && elemType != "" {
				res = &SetValue{ElemType: elemType, count: res.count, hashSum: res.hashSum, root: res.root}
			}
			return res, true, nil
		case *BagValue:
			elemType := c.ElemType
			if elemType != "" {
				if !matchesListElemType(args[1], elemType, ev.global) {
					return nil, true, newError(
						"TypeError",
						line,
						col,
						ev.source,
						fmt.Sprintf("Cannot include %s into bag of %s", structuredTypeName(args[1]), elemType),
						fmt.Sprintf("This bag only accepts elements of type %q.", elemType),
					)
				}
			} else {
				elemType = structuredTypeName(args[1])
			}
			res := c.Include(args[1])
			if res.ElemType == "" && elemType != "" {
				res = &BagValue{ElemType: elemType, count: res.count, hashSum: res.hashSum, root: res.root}
			}
			return res, true, nil
		default:
			return nil, true, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("include requires a set or bag as first argument, got %s", TypeName(args[0])),
				"Use 'append <seq> <item>' for sequences.",
			)
		}

	case "exclude":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "exclude takes 2 arguments", "")
		}
		switch c := args[0].(type) {
		case *SetValue:
			res, removed := c.Exclude(args[1])
			if !removed {
				return nil, true, newError(
					"RuntimeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Cannot 'exclude' %s from set: element is not present", FormatValue(args[1])),
					"Check 'if contains <c> <val>' first, or use '<c> where it is not <val>' to filter safely.",
				)
			}
			return res, true, nil
		case *BagValue:
			res, removed := c.Exclude(args[1])
			if !removed {
				return nil, true, newError(
					"RuntimeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Cannot 'exclude' %s from bag: element is not present", FormatValue(args[1])),
					"Check 'if contains <c> <val>' first, or use '<c> where it is not <val>' to filter safely.",
				)
			}
			return res, true, nil
		case *MapValue:
			if !matchesListElemType(args[1], c.KeyType, ev.global) {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("Map key expected %s, got %s", c.KeyType, TypeName(args[1])), fmt.Sprintf("Use a key of type %s.", c.KeyType))
			}
			res, removed := c.Exclude(args[1])
			if !removed {
				return nil, true, newError(
					"RuntimeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Cannot 'exclude' key %s from map: key is not present", FormatValue(args[1])),
					"Check 'if contains <map> <key>' first.",
				)
			}
			return res, true, nil
		default:
			return nil, true, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("exclude requires a set, bag, or map as first argument, got %s", TypeName(args[0])),
				"Pass a set, bag, or map to 'exclude'.",
			)
		}

	case "insert":
		if len(args) != 3 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "insert takes 3 arguments (<map> <key> <val>)", "Example: insert scores \"Ada\" 10")
		}
		mv, ok := args[0].(*MapValue)
		if !ok {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("'insert' requires a map as first argument, got %s", TypeName(args[0])), "Example: insert scores \"Ada\" 10")
		}
		if err := ev.checkNotConditionValue(args[1], line, col); err != nil {
			return nil, true, err
		}
		if err := ev.checkNotConditionValue(args[2], line, col); err != nil {
			return nil, true, err
		}
		if !isHashableRuntimeValue(args[1]) {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("Map key must be hashable, got %s", TypeName(args[1])), "Use text, number, or hashable records/unions as map keys.")
		}
		if !matchesListElemType(args[1], mv.KeyType, ev.global) {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("Map key expected %s, got %s", mv.KeyType, TypeName(args[1])), fmt.Sprintf("Use a key of type %s.", mv.KeyType))
		}
		if !matchesListElemType(args[2], mv.ValType, ev.global) {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("Map value expected %s, got %s", mv.ValType, TypeName(args[2])), fmt.Sprintf("Use a value of type %s.", mv.ValType))
		}
		res, inserted := mv.Insert(args[1], args[2])
		if !inserted {
			return nil, true, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Key %s already exists in map", FormatValue(args[1])),
				"Use 'update <map> <key> <val>' to overwrite an existing key.",
			)
		}
		return res, true, nil

	case "keys":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "keys takes 1 argument (<map>)", "Example: keys scores")
		}
		mv, ok := args[0].(*MapValue)
		if !ok {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("'keys' requires a map, got %s", TypeName(args[0])), "Pass a typed map to 'keys <map>'.")
		}
		return mv.Keys(), true, nil

	case "merge":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "merge takes 2 arguments", "")
		}
		switch c0 := args[0].(type) {
		case *SetValue:
			c1, ok := args[1].(*SetValue)
			if !ok {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot merge set with %s", TypeName(args[1])), "Both arguments to 'merge' must be sets.")
			}
			if c0.ElemType != "" && c1.ElemType != "" && c0.ElemType != c1.ElemType {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot merge set of %s with set of %s", c0.ElemType, c1.ElemType), "Both sets in 'merge' must have compatible element types.")
			}
			elemType := c0.ElemType
			if elemType == "" {
				elemType = c1.ElemType
			}
			return c0.Merge(c1, elemType), true, nil
		case *BagValue:
			c1, ok := args[1].(*BagValue)
			if !ok {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot merge bag with %s", TypeName(args[1])), "Both arguments to 'merge' must be bags.")
			}
			if c0.ElemType != "" && c1.ElemType != "" && c0.ElemType != c1.ElemType {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot merge bag of %s with bag of %s", c0.ElemType, c1.ElemType), "Both bags in 'merge' must have compatible element types.")
			}
			elemType := c0.ElemType
			if elemType == "" {
				elemType = c1.ElemType
			}
			return c0.Merge(c1, elemType), true, nil
		case *MapValue:
			c1, ok := args[1].(*MapValue)
			if !ok {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot merge map with %s", TypeName(args[1])), "Both arguments to 'merge' must be maps.")
			}
			if c0.KeyType != c1.KeyType || c0.ValType != c1.ValType {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot merge map of %s by %s with map of %s by %s", c0.ValType, c0.KeyType, c1.ValType, c1.KeyType), "Both maps in 'merge' must have identical value and key types.")
			}
			res, collidingKey, merged := c0.Merge(c1)
			if !merged {
				return nil, true, newError(
					"RuntimeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Cannot merge maps: duplicate key %s", FormatValue(collidingKey)),
					"Ensure both maps have disjoint keys before calling 'merge'.",
				)
			}
			return res, true, nil
		default:
			return nil, true, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("merge requires two sets, two bags, or two maps, got %s and %s", TypeName(args[0]), TypeName(args[1])),
				"Use 'concat <seq1> <seq2>' for sequences.",
			)
		}

	case "concat":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "concat takes 2 arguments", "")
		}
		leftSeq, ok1 := args[0].(*SequenceValue)
		rightSeq, ok2 := args[1].(*SequenceValue)
		if !ok1 || !ok2 {
			return nil, true, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("concat requires two sequences, got %s and %s", TypeName(args[0]), TypeName(args[1])),
				"Example: concat (sequence 1, 2) (sequence 3, 4)",
			)
		}
		if leftSeq.ElemType != "" && rightSeq.ElemType != "" && leftSeq.ElemType != rightSeq.ElemType {
			return nil, true, newError(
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
				return nil, true, typeErr
			}
		}
		if leftSeq.Len()+rightSeq.Len() > maxListSize {
			return nil, true, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("sequence size exceeds limit (%d elements)", maxListSize),
				fmt.Sprintf("Keep sequences within %d elements.", maxListSize),
			)
		}
		return leftSeq.Concat(rightSeq, elemType), true, nil

	case "put":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "put takes 2 arguments", "Write: put <inbox> <value>")
		}
		ib, ok := args[0].(*InboxValue)
		if !ok {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("'put' requires an inbox as first argument, got %s", TypeName(args[0])), "Create an inbox with 'ch = inbox of <type>' first.")
		}
		if !matchesListElemType(args[1], ib.ElemType, ev.global) {
			return nil, true, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Cannot 'put' %s into inbox of %s", structuredTypeName(args[1]), ib.ElemType),
				fmt.Sprintf("This inbox only accepts values of type %q.", ib.ElemType),
			)
		}
		freezeValueForParallel(args[1], make(map[any]bool))
		if err := ib.Put(ev.ctx(), args[1], line, col, ev.source); err != nil {
			return nil, true, err
		}
		return nil, true, nil

	case "close":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "close takes 1 argument", "Write: close <inbox>")
		}
		ib, ok := args[0].(*InboxValue)
		if !ok {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("'close' requires an inbox, got %s", TypeName(args[0])), "Pass an inbox created with 'inbox of <type>'.")
		}
		ib.Close()
		return nil, true, nil

	case "sum":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "sum takes 1 argument", "")
		}
		switch c := args[0].(type) {
		case *SequenceValue:
			if !isNumericListForEnv(c, ev.global) {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("sum requires a numeric container, got %s", describeListOrType(args[0])), "Pass a numeric sequence, set, or bag to 'sum'.")
			}
			total := 0.0
			c.ForEach(func(_ int, el Value) bool {
				total += el.(float64)
				return true
			})
			return total, true, nil
		case *SetValue:
			if c.ElemType != "" && !isNumericElemType(c.ElemType, ev.global) {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("sum requires a set of numbers, got set of %s", c.ElemType), "Pass a numeric set to 'sum'.")
			}
			total := 0.0
			for _, el := range c.ToSortedSlice() {
				n, ok := el.(float64)
				if !ok {
					return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("sum requires a set of numbers, got %s", TypeName(el)), "Pass a numeric set to 'sum'.")
				}
				total += n
			}
			return total, true, nil
		case *BagValue:
			if c.ElemType != "" && !isNumericElemType(c.ElemType, ev.global) {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("sum requires a bag of numbers, got bag of %s", c.ElemType), "Pass a numeric bag to 'sum'.")
			}
			total := 0.0
			for _, ent := range c.ToSortedEntries() {
				n, ok := ent.Value.(float64)
				if !ok {
					return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("sum requires a bag of numbers, got %s", TypeName(ent.Value)), "Pass a numeric bag to 'sum'.")
				}
				total += n * float64(ent.Count)
			}
			return total, true, nil
		case *GridValue:
			if c.ElemType != "" && !isNumericElemType(c.ElemType, ev.global) {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("sum requires a grid of numbers, got grid of %s", c.ElemType), "Pass a numeric grid to 'sum'.")
			}
			if !isNumericListForEnv(c.Cells, ev.global) {
				return nil, true, newError("TypeError", line, col, ev.source, "sum requires a grid of numbers", "Pass a numeric grid to 'sum'.")
			}
			total := 0.0
			c.Cells.ForEach(func(_ int, el Value) bool {
				total += el.(float64)
				return true
			})
			return total, true, nil
		default:
			return nil, true, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("sum requires a sequence, set, or bag of numbers, got %s", TypeName(args[0])),
				"Pass a numeric sequence, set, or bag, e.g. sum (sequence 1, 2, 3).",
			)
		}

	case "avg":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "avg takes 1 argument", "")
		}
		switch c := args[0].(type) {
		case *SequenceValue:
			if !isNumericListForEnv(c, ev.global) {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("avg requires a sequence of numbers, got %s", describeListOrType(args[0])), "Pass a non-empty numeric sequence, e.g. avg (sequence 10, 20).")
			}
			if c.Len() == 0 {
				return nil, true, newError("RuntimeError", line, col, ev.source, "Cannot compute average of an empty sequence", "Check 'count xs > 0' before calling 'avg'.")
			}
			total := 0.0
			c.ForEach(func(_ int, el Value) bool {
				total += el.(float64)
				return true
			})
			return total / float64(c.Len()), true, nil
		case *SetValue:
			if c.ElemType != "" && !isNumericElemType(c.ElemType, ev.global) {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("avg requires a set of numbers, got set of %s", c.ElemType), "Pass a non-empty numeric set to 'avg'.")
			}
			if c.Len() == 0 {
				return nil, true, newError("RuntimeError", line, col, ev.source, "Cannot compute average of an empty set", "Check 'count xs > 0' before calling 'avg'.")
			}
			total := 0.0
			for _, el := range c.ToSortedSlice() {
				n, ok := el.(float64)
				if !ok {
					return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("avg requires a set of numbers, got %s", TypeName(el)), "")
				}
				total += n
			}
			return total / float64(c.Len()), true, nil
		case *BagValue:
			if c.ElemType != "" && !isNumericElemType(c.ElemType, ev.global) {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("avg requires a bag of numbers, got bag of %s", c.ElemType), "Pass a non-empty numeric bag to 'avg'.")
			}
			if c.Len() == 0 {
				return nil, true, newError("RuntimeError", line, col, ev.source, "Cannot compute average of an empty bag", "Check 'count xs > 0' before calling 'avg'.")
			}
			total := 0.0
			for _, ent := range c.ToSortedEntries() {
				n, ok := ent.Value.(float64)
				if !ok {
					return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("avg requires a bag of numbers, got %s", TypeName(ent.Value)), "")
				}
				total += n * float64(ent.Count)
			}
			return total / float64(c.Len()), true, nil
		case *GridValue:
			if c.ElemType != "" && !isNumericElemType(c.ElemType, ev.global) {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("avg requires a grid of numbers, got grid of %s", c.ElemType), "Pass a numeric grid to 'avg'.")
			}
			if !isNumericListForEnv(c.Cells, ev.global) {
				return nil, true, newError("TypeError", line, col, ev.source, "avg requires a grid of numbers", "Pass a numeric grid to 'avg'.")
			}
			total := 0.0
			c.Cells.ForEach(func(_ int, el Value) bool {
				total += el.(float64)
				return true
			})
			return total / float64(c.Len()), true, nil
		default:
			return nil, true, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("avg requires a sequence, set, or bag of numbers, got %s", TypeName(args[0])),
				"Pass a non-empty numeric sequence, set, or bag, e.g. avg (sequence 10, 20).",
			)
		}

	case "sort":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "sort takes 1 argument", "")
		}
		if sv, ok := args[0].(*SetValue); ok {
			return NewSequence(sv.ElemType, sv.ToSortedSlice()...), true, nil
		}
		if bv, ok := args[0].(*BagValue); ok {
			return NewSequence(bv.ElemType, bv.ToSortedSlice()...), true, nil
		}
		if _, isMap := args[0].(*MapValue); isMap {
			return nil, true, newError(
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
			return nil, true, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("sort requires a sequence, set, or bag, got %s", TypeName(args[0])),
				"Pass a sequence, set, or bag, e.g. sort (sequence 3, 1, 2).",
			)
		}
		if lv.Len() == 0 {
			return NewSequence(lv.ElemType), true, nil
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
			return NewSequence("number", out...), true, nil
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
			return NewSequence("text", out...), true, nil
		}
		return nil, true, newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("sort requires a homogeneous sequence of numbers or text, got %s", describeListOrType(args[0])),
			"Only number and text sequences can be sorted directly.",
		)

	case "abs":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "abs() takes 1 argument", "")
		}
		n, ok := args[0].(float64)
		if !ok {
			return nil, true, newError("RuntimeError", line, col, ev.source, "abs() requires a number", "")
		}
		return math.Abs(n), true, nil

	case "floor":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "floor takes 1 argument", "")
		}
		n, ok := args[0].(float64)
		if !ok {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("floor requires a number, got %s", TypeName(args[0])), "Example: floor 3.7")
		}
		return math.Floor(n), true, nil

	case "round":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "round takes 1 argument", "")
		}
		n, ok := args[0].(float64)
		if !ok {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("round requires a number, got %s", TypeName(args[0])), "Example: round 3.5")
		}
		return math.Round(n), true, nil

	case "min", "max":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("%s() takes 2 arguments", name), "")
		}
		a, ok1 := args[0].(float64)
		b, ok2 := args[1].(float64)
		if !ok1 || !ok2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("%s() requires numbers", name), "")
		}
		if name == "min" {
			return math.Min(a, b), true, nil
		}
		return math.Max(a, b), true, nil

	case "fields":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "fields takes 1 argument", "Example: fields player")
		}
		if _, ok := args[0].(*MapValue); ok {
			return nil, true, newError("TypeError", line, col, ev.source, "'fields' cannot be used on a typed map", "Use 'keys <map>' to get the set of keys of a map.")
		}
		if mv, ok := args[0].(*RawMapValue); ok {
			out := make([]Value, len(mv.Order))
			for i, k := range mv.Order {
				out[i] = k
			}
			return NewSequence("text", out...), true, nil
		}
		rec, ok := args[0].(*RecordValue)
		if !ok {
			return nil, true, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("fields() requires a 'def' record or map, got %s", TypeName(args[0])), "Define a record with 'def ... end'.")
		}
		out := make([]Value, len(rec.Order))
		for i, k := range rec.Order {
			out[i] = k
		}
		return NewSequence("text", out...), true, nil

	case "split":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "split takes 2 arguments", "")
		}
		s, ok1 := args[0].(string)
		sep, ok2 := args[1].(string)
		if !ok1 || !ok2 {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("split requires two text arguments, got %s and %s", TypeName(args[0]), TypeName(args[1])), "Example: split \"a,b,c\" \",\"")
		}
		parts := strings.Split(s, sep)
		if len(parts) > maxListSize {
			return nil, true, newError(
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
		return NewSequence("text", out...), true, nil

	case "join":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "join takes 2 arguments", "")
		}
		lv, ok1 := args[0].(*SequenceValue)
		sep, ok2 := args[1].(string)
		if !ok1 || !isTextListForEnv(lv, ev.global) || !ok2 {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("join requires a sequence of text and a text separator, got %s and %s", describeListOrType(args[0]), TypeName(args[1])), "Example: join (sequence \"a\", \"b\") \"-\"")
		}
		strs := make([]string, lv.Len())
		lv.ForEach(func(i int, el Value) bool {
			strs[i] = el.(string)
			return true
		})
		return strings.Join(strs, sep), true, nil

	case "trim":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "trim takes 1 argument", "")
		}
		s, ok := args[0].(string)
		if !ok {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("trim requires text, got %s", TypeName(args[0])), "Example: trim \"  hello  \"")
		}
		return strings.TrimSpace(s), true, nil

	case "upper":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "upper takes 1 argument", "")
		}
		s, ok := args[0].(string)
		if !ok {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("upper requires text, got %s", TypeName(args[0])), "Example: upper \"hello\"")
		}
		return strings.ToUpper(s), true, nil

	case "lower":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "lower takes 1 argument", "")
		}
		s, ok := args[0].(string)
		if !ok {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("lower requires text, got %s", TypeName(args[0])), "Example: lower \"HELLO\"")
		}
		return strings.ToLower(s), true, nil

	case "slice":
		if len(args) != 3 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "slice takes 3 arguments", "Example: slice items 1 3")
		}
		startNum, ok1 := args[1].(float64)
		endNum, ok2 := args[2].(float64)
		if !ok1 || !ok2 {
			return nil, true, newError("TypeError", line, col, ev.source, "slice start and end must be numbers", "Example: slice items 1 3")
		}
		if math.IsNaN(startNum) || math.IsInf(startNum, 0) || math.Trunc(startNum) != startNum ||
			math.IsNaN(endNum) || math.IsInf(endNum, 0) || math.Trunc(endNum) != endNum {
			return nil, true, newError("RuntimeError", line, col, ev.source, "slice start and end must be whole numbers", "Use 1-based integer indices such as 1, 2, 3.")
		}
		clampInclusiveBounds := func(length int) (int, int) {
			if length == 0 || endNum < 1 || startNum > float64(length) || startNum > endNum {
				return 0, 0
			}
			s := int(startNum)
			e := int(endNum)
			if s < 1 {
				s = 1
			}
			if e > length {
				e = length
			}
			if s > e {
				return 0, 0
			}
			return s - 1, e
		}
		switch target := args[0].(type) {
		case *SequenceValue:
			s, e := clampInclusiveBounds(target.Len())
			return target.Slice(s, e), true, nil
		case string:
			runes := []rune(target)
			s, e := clampInclusiveBounds(len(runes))
			return string(runes[s:e]), true, nil
		default:
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("slice requires a sequence or text, got %s", TypeName(args[0])), "Example: slice \"hello\" 1 4")
		}

	case "replace":
		if len(args) != 3 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "replace takes 3 arguments", "")
		}
		s, ok1 := args[0].(string)
		oldStr, ok2 := args[1].(string)
		newStr, ok3 := args[2].(string)
		if !ok1 || !ok2 || !ok3 {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("replace requires three text arguments, got %s, %s, and %s", TypeName(args[0]), TypeName(args[1]), TypeName(args[2])), "Example: replace \"foo bar\" \"foo\" \"baz\"")
		}
		if oldStr == "" {
			return nil, true, newError("RuntimeError", line, col, ev.source, "replace requires a non-empty search text", "Pass a non-empty substring as the second argument to 'replace'.")
		}
		return strings.ReplaceAll(s, oldStr, newStr), true, nil

	case "contains":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "contains takes 2 arguments", "")
		}
		switch container := args[0].(type) {
		case string:
			sub, ok2 := args[1].(string)
			if !ok2 {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("contains on text requires a text argument, got %s", TypeName(args[1])), "Example: check contains email \"@example.com\" -> ...")
			}
			return strings.Contains(container, sub), true, nil
		case *SequenceValue:
			if container.ElemType != "" && !isAtomicListElemType(container.ElemType, ev.global) {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot use 'contains' on sequence of %s; 'contains' only supports text or sequences of atomic values", container.ElemType), "Use 'count (xs where it is ...) > 0' to query record sequences.")
			}
			if !isAtomicValue(args[1]) {
				return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot use 'contains' with non-atomic %s", structuredTypeName(args[1])), "Use 'count (xs where it is ...) > 0' to query record sequences.")
			}
			if container.ElemType != "" {
				if !matchesListElemType(args[1], container.ElemType, ev.global) {
					if _, isUnion := lookupUnion(ev.global, container.ElemType); isUnion {
						return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("Value %s is not valid for sequence union %q", formatScalarErrVal(args[1]), container.ElemType), fmt.Sprintf("Provide a valid member of union %s.", container.ElemType))
					}
					return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot check 'contains' for %s in sequence of %s", structuredTypeName(args[1]), container.ElemType), fmt.Sprintf("Provide a value of type %q.", container.ElemType))
				}
			} else {
				var nonAtomicErr error
				container.ForEach(func(_ int, el Value) bool {
					if !isAtomicValue(el) {
						nonAtomicErr = newError("TypeError", line, col, ev.source, "Cannot use 'contains' on sequence containing non-atomic values", "Use 'count (xs where it is ...) > 0' to query record sequences.")
						return false
					}
					return true
				})
				if nonAtomicErr != nil {
					return nil, true, nonAtomicErr
				}
			}
			found := false
			container.ForEach(func(_ int, el Value) bool {
				if ValuesEqual(el, args[1]) {
					found = true
					return false
				}
				return true
			})
			return found, true, nil
		case *SetValue:
			return container.Contains(args[1]), true, nil
		case *BagValue:
			return container.Contains(args[1]), true, nil
		case *MapValue:
			return container.Contains(args[1]), true, nil
		case *GridValue:
			return container.Contains(args[1]), true, nil
		default:
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("contains requires text or a list of atomic values, got %s", TypeName(args[0])), "Example: check contains roles \"admin\" -> ...")
		}

	case "load":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "load takes 1 argument (file path)", "")
		}
		pathStr, ok := args[0].(string)
		if !ok {
			return nil, true, newError("TypeError", line, col, ev.source, fmt.Sprintf("load requires a text file path, got %s", TypeName(args[0])), "Example: load \"./notes.txt\"")
		}
		val, err := ev.evalLoad(pathStr, "text", line, col)
		if err != nil {
			return nil, true, err
		}
		return val, true, nil

	case "save":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "save takes 2 arguments (path, data)", "")
		}
		pathStr, ok := args[0].(string)
		if !ok || strings.TrimSpace(pathStr) == "" {
			return nil, true, newError("TypeError", line, col, ev.source, "save requires a non-empty text file path as first argument", "Example: save \"./out.txt\" content")
		}
		if err := ev.evalSave(pathStr, args[1], "", ev.global, line, col); err != nil {
			return nil, true, err
		}
		return nil, true, nil

	case "http_call":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "http_call takes 1 argument (http_request)", "")
		}
		reqRec, ok := args[0].(*RecordValue)
		if !ok {
			return nil, true, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("http_call requires an http_request record, got %s", TypeName(args[0])), "")
		}
		resRec, err := ev.execHTTPCall(reqRec, line, col)
		if err != nil {
			return nil, true, err
		}
		return resRec, true, nil

	case "screen_open":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_open takes 2 arguments (screen, events)", "")
		}
		err := ev.execScreenOpen(args, line, col)
		return nil, true, err

	case "screen_present":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_present takes 2 arguments (screen, scene)", "")
		}
		v, err := ev.execScreenPresent(args, line, col)
		return v, true, err

	case "screen_clear":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_clear takes 2 arguments (screen, color)", "")
		}
		err := ev.execScreenClear(args, line, col)
		return nil, true, err

	case "screen_draw":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_draw takes 2 arguments (screen, drawable_or_list)", "")
		}
		err := ev.execScreenDraw(args, line, col)
		return nil, true, err

	case "screen_show":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_show takes 1 argument (screen)", "")
		}
		v, err := ev.execScreenShow(args, line, col)
		return v, true, err

	case "net_serve_http":
		v, err := ev.execNetServeHTTP(args, line, col)
		return v, true, err

	case "net_reply_text":
		v, err := ev.execNetReplyText(args, line, col)
		return v, true, err

	case "net_reply_json":
		v, err := ev.execNetReplyJSON(args, line, col)
		return v, true, err

	case "net_serve_tcp":
		v, err := ev.execNetServeTCP(args, line, col)
		return v, true, err

	case "net_send":
		err := ev.execNetSend(args, line, col)
		return nil, true, err

	case "rand_roll":
		v, err := ev.execRandRoll(args, line, col)
		return v, true, err

	case "rand_pick":
		v, err := ev.execRandPick(args, line, col)
		return v, true, err

	case "rand_shuffle":
		v, err := ev.execRandShuffle(args, line, col)
		return v, true, err

	case "synth_play":
		v, err := ev.execSynthPlay(args, line, col)
		return v, true, err

	case "synth_stop":
		ev.execSynthStop()
		return nil, true, nil

	case "sys_run":
		v, err := ev.execSysRun(args, line, col)
		return v, true, err

	case "sys_remove":
		err := ev.execSysRemove(args, line, col)
		return nil, true, err

	case "sys_now":
		return ev.execSysNow(), true, nil

	case "sys_clock":
		return ev.execSysClock(), true, nil

	case "sys_env":
		m := NewMap("text", "text")
		for _, entry := range ev.programEnv {
			k, val, ok := strings.Cut(entry, "=")
			if !ok || k == "" || !utf8.ValidString(k) || !utf8.ValidString(val) {
				continue
			}
			nk := norm.NFC.String(k)
			nv := norm.NFC.String(val)
			if m.Contains(nk) {
				m, _ = m.Update(nk, nv)
			} else {
				m, _ = m.Insert(nk, nv)
			}
		}
		return m, true, nil

	case "sys_args":
		elems := make([]Value, len(ev.programArgs))
		for i, a := range ev.programArgs {
			if !utf8.ValidString(a) {
				return nil, true, newError(
					"RuntimeError",
					line,
					col,
					ev.source,
					"Command-line argument is not valid UTF-8",
					"Pass valid UTF-8 command-line arguments.",
				)
			}
			elems[i] = norm.NFC.String(a)
		}
		return NewSequence("text", elems...), true, nil

	case "sys_exit":
		if ev.inSwarmWorker {
			return nil, true, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				"'system:exit' cannot be used inside 'swarm loop'",
				"Return an outcome union/record from 'swarm loop' and call 'system:exit' at the top level.",
			)
		}
		switch val := args[0].(type) {
		case float64:
			if math.IsNaN(val) || math.IsInf(val, 0) || math.Trunc(val) != val || val < 0 || val > 255 {
				return nil, true, newError(
					"RuntimeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Exit code must be an integer in 0..255, got %s", FormatValue(val)),
					"Pass an integer between 0 and 255 (e.g. 'system:exit system.ok' or 'system:exit 2').",
				)
			}
			return nil, true, &ExitError{Code: int(val)}
		case string:
			if strings.TrimSpace(val) == "" {
				return nil, true, newError(
					"RuntimeError",
					line,
					col,
					ev.source,
					"Exit message cannot be empty; pass a message or 'system:exit system.ok'",
					"Provide a descriptive error message or call 'system:exit system.ok'.",
				)
			}
			return nil, true, &ExitError{Code: 1, Message: val}
		default:
			return nil, true, newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("'system:exit' expects a number (0..255, e.g. 'system.ok') or a non-empty text message, got %s", TypeName(args[0])),
				"Example: system:exit system.ok or system:exit \"Missing config\"",
			)
		}
	}

	return nil, false, nil
}

func (ev *Evaluator) newHTTPResponseRecord(status float64, headers *MapValue, body, errMsg string) *RecordValue {
	if headers == nil {
		headers = NewMap("text", "text")
	}
	return &RecordValue{
		TypeName: "http_response",
		Fields: map[string]Value{
			"status":  status,
			"headers": headers,
			"body":    body,
			"error":   errMsg,
		},
		Order: []string{"status", "headers", "body", "error"},
	}
}

func validateHTTPHeader(name, value string) error {
	if name == "" {
		return fmt.Errorf("HTTP header name cannot be empty")
	}
	if !utf8.ValidString(name) {
		return fmt.Errorf("HTTP header name %q is not valid UTF-8", name)
	}
	for _, r := range name {
		if r <= 0x20 || r >= 0x7f || r == ':' {
			return fmt.Errorf("invalid HTTP header name %q", name)
		}
	}
	if !utf8.ValidString(value) {
		return fmt.Errorf("HTTP header %q value is not valid UTF-8", name)
	}
	if strings.ContainsAny(value, "\r\n\x00") {
		return fmt.Errorf("HTTP header %q value contains forbidden control characters", name)
	}
	return nil
}

func applyRequestHeaders(httpReq *http.Request, headersVal Value, line, col int, src string) error {
	headersMap, ok := headersVal.(*MapValue)
	if !ok || headersMap == nil {
		return newError(
			"RuntimeError",
			line,
			col,
			src,
			"http_call requires http_request.headers to be a map of text by text",
			"Set 'headers = map of text by text' or populate key -> value entries.",
		)
	}
	if headersMap.Len() == 0 {
		return nil
	}
	var headerErr error
	headersMap.ForEachSorted(func(kVal, vVal Value) bool {
		kStr, kOk := kVal.(string)
		vStr, vOk := vVal.(string)
		if !kOk || !vOk {
			headerErr = newError(
				"RuntimeError",
				line,
				col,
				src,
				"http_call requires http_request.headers to be a map of text by text",
				"Use text keys and text values in http_request.headers.",
			)
			return false
		}
		if err := validateHTTPHeader(kStr, vStr); err != nil {
			headerErr = newError(
				"RuntimeError",
				line,
				col,
				src,
				err.Error(),
				"Use valid HTTP header names (ASCII token without ':' or whitespace) and values without CR, LF, or NUL.",
			)
			return false
		}
		httpReq.Header.Set(kStr, vStr)
		if strings.EqualFold(kStr, "Host") {
			httpReq.Host = vStr
		}
		return true
	})
	return headerErr
}

func resolveTextEncoding(name string) (encoding.Encoding, bool, bool) {
	normName := strings.ToLower(strings.TrimSpace(name))
	switch normName {
	case "", "utf-8", "utf8", "us-ascii", "ascii":
		return nil, true, true
	}
	if enc, err := htmlindex.Get(normName); err == nil && enc != nil {
		if enc == unicode.UTF8 {
			return nil, true, true
		}
		return enc, false, true
	}
	if enc, err := ianaindex.IANA.Encoding(normName); err == nil && enc != nil {
		if enc == unicode.UTF8 {
			return nil, true, true
		}
		return enc, false, true
	}
	return nil, false, false
}

func charsetFromContentType(contentType string) string {
	if strings.TrimSpace(contentType) == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(params["charset"])
}

func decodeHTTPBody(rawBody []byte, mode string, explicitEnc encoding.Encoding, explicitStrictUTF8 bool, contentType string) (string, string) {
	var enc encoding.Encoding
	var strictUTF8 bool
	label := mode

	switch mode {
	case "utf-8":
		strictUTF8 = true
	case "auto":
		charset := charsetFromContentType(contentType)
		if charset == "" {
			strictUTF8 = true
		} else {
			var ok bool
			enc, strictUTF8, ok = resolveTextEncoding(charset)
			if !ok {
				return "", fmt.Sprintf("HTTP response uses unsupported charset %q", charset)
			}
			label = charset
		}
	default:
		enc = explicitEnc
		strictUTF8 = explicitStrictUTF8
	}

	if strictUTF8 {
		if !utf8.Valid(rawBody) {
			return "", "HTTP response body contains invalid UTF-8 bytes"
		}
		return norm.NFC.String(string(rawBody)), ""
	}
	decoded, err := enc.NewDecoder().Bytes(rawBody)
	if err != nil {
		return "", fmt.Sprintf("HTTP response body could not be decoded as %s: %v", label, err)
	}
	return norm.NFC.String(string(decoded)), ""
}

func (ev *Evaluator) execHTTPCall(reqRec *RecordValue, line, col int) (*RecordValue, error) {
	method := "GET"
	if v, ok := reqRec.Fields["method"].(string); ok && v != "" {
		method = strings.ToUpper(v)
	}
	targetURL, _ := reqRec.Fields["url"].(string)
	bodyText, _ := reqRec.Fields["body"].(string)
	token, _ := reqRec.Fields["token"].(string)
	timeoutSec := 5.0
	if t, ok := reqRec.Fields["timeout"].(float64); ok && t > 0 {
		timeoutSec = t
	}
	rawMode, _ := reqRec.Fields["encoding"].(string)
	mode := strings.ToLower(strings.TrimSpace(rawMode))
	if mode == "" {
		mode = "utf-8"
	}
	var explicitEnc encoding.Encoding
	var explicitStrictUTF8 bool
	if mode != "utf-8" && mode != "auto" {
		var ok bool
		explicitEnc, explicitStrictUTF8, ok = resolveTextEncoding(mode)
		if !ok {
			return nil, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Unknown HTTP response encoding %q", rawMode),
				`Use "utf-8", "auto", or a valid WHATWG/IANA encoding name (e.g. "iso-8859-1", "windows-1251", "shift_jis").`,
			)
		}
	}

	var bodyReader io.Reader
	if bodyText != "" {
		bodyReader = strings.NewReader(bodyText)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSec*float64(time.Second)))
	defer cancel()

	httpReq, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return ev.newHTTPResponseRecord(0, nil, "", err.Error()), nil
	}
	if token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+token)
	}
	if bodyText != "" && (method == "POST" || method == "PUT" || method == "PATCH") {
		trimmed := strings.TrimSpace(bodyText)
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			httpReq.Header.Set("Content-Type", "application/json")
		} else {
			httpReq.Header.Set("Content-Type", "text/plain; charset=utf-8")
		}
	}
	if hdrErr := applyRequestHeaders(httpReq, reqRec.Fields["headers"], line, col, ev.source); hdrErr != nil {
		return nil, hdrErr
	}

	client := ev.httpClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return ev.newHTTPResponseRecord(0, nil, "", err.Error()), nil
	}
	defer func() { _ = resp.Body.Close() }()
	respHeaders := httpHeadersToEaseMap(resp.Header)

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, maxHTTPBodyBytes+1))
	if err != nil {
		return ev.newHTTPResponseRecord(float64(resp.StatusCode), respHeaders, "", err.Error()), nil
	}
	if len(rawBody) > maxHTTPBodyBytes {
		return ev.newHTTPResponseRecord(
			float64(resp.StatusCode),
			respHeaders,
			"",
			fmt.Sprintf("HTTP response body exceeds %d MB limit", maxHTTPBodyBytes/(1024*1024)),
		), nil
	}
	decodedBody, decodeErr := decodeHTTPBody(rawBody, mode, explicitEnc, explicitStrictUTF8, resp.Header.Get("Content-Type"))
	if decodeErr != "" {
		return ev.newHTTPResponseRecord(float64(resp.StatusCode), respHeaders, "", decodeErr), nil
	}
	return ev.newHTTPResponseRecord(float64(resp.StatusCode), respHeaders, decodedBody, ""), nil
}

func jsonAnyToEase(v any) Value {
	switch x := v.(type) {
	case map[string]any:
		fields := make(map[string]Value, len(x))
		order := make([]string, 0, len(x))
		for k := range x {
			order = append(order, k)
		}
		slices.Sort(order)
		for _, k := range order {
			fields[k] = jsonAnyToEase(x[k])
		}
		return &RawMapValue{Fields: fields, Order: order}
	case []any:
		out := make([]Value, len(x))
		elemType := ""
		for i, el := range x {
			conv := jsonAnyToEase(el)
			out[i] = conv
			et := structuredTypeName(conv)
			if i == 0 {
				elemType = et
			} else if elemType != "" && et != elemType {
				elemType = ""
			}
		}
		return NewSequence(elemType, out...)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case string:
		return norm.NFC.String(x)
	default:
		return x
	}
}

func isTrueFalseUnion(opts []Value) bool {
	if len(opts) != 2 {
		return false
	}
	s0, ok0 := opts[0].(string)
	s1, ok1 := opts[1].(string)
	if !ok0 || !ok1 {
		return false
	}
	return (s0 == "true" && s1 == "false") || (s0 == "false" && s1 == "true")
}

// CheckNotConditionValue rejects raw boolean condition values where a data value is expected.
func CheckNotConditionValue(v Value, line, col int, source string) error {
	if _, isCond := v.(bool); isCond {
		return newError(
			"TypeError",
			line,
			col,
			source,
			"Conditions cannot be stored or printed. Use a domain union instead, e.g.: def state = \"free\" | \"occupied\"",
			"Evaluate conditions directly inside 'check' or 'test', and return/store explicit union variants instead.",
		)
	}
	return nil
}

func (ev *Evaluator) checkNotConditionValue(v Value, line, col int) error {
	return CheckNotConditionValue(v, line, col, ev.source)
}

func (ev *Evaluator) checkRuntimeUnionLiteral(lit string, opts []Value, label string, line, col int) error {
	var allowedDisplay []string
	for _, opt := range opts {
		if bt, ok := opt.(BaseTypeValue); ok && string(bt) == "text" {
			return nil
		}
		if s, ok := opt.(string); ok && s == lit {
			return nil
		}
		allowedDisplay = append(allowedDisplay, formatUnionOption(opt))
	}
	return newError(
		"TypeError",
		line,
		col,
		ev.source,
		fmt.Sprintf("%q is not a value of %s (%s)", lit, label, strings.Join(allowedDisplay, " | ")),
		fmt.Sprintf("Valid values for %s: %s.", label, strings.Join(allowedDisplay, " | ")),
	)
}

func validateJSONEncodable(v Value) error {
	switch x := v.(type) {
	case bool:
		return fmt.Errorf("Cannot encode condition to JSON")
	case BaseTypeValue:
		return fmt.Errorf("Cannot encode base type %q to JSON", string(x))
	case *UnionValue:
		return fmt.Errorf("Cannot encode union definition %q to JSON", x.TypeName)
	case *RecordValue:
		for _, k := range x.Order {
			if err := validateJSONEncodable(x.Fields[k]); err != nil {
				return err
			}
		}
	case *RawMapValue:
		for _, k := range x.Order {
			if err := validateJSONEncodable(x.Fields[k]); err != nil {
				return err
			}
		}
	case *MapValue:
		var encErr error
		x.ForEachSorted(func(k, val Value) bool {
			if _, isStr := k.(string); !isStr {
				encErr = fmt.Errorf("JSON map keys must be text, got %s", TypeName(k))
				return false
			}
			if err := validateJSONEncodable(val); err != nil {
				encErr = err
				return false
			}
			return true
		})
		if encErr != nil {
			return encErr
		}
	case *SequenceValue:
		var encErr error
		x.ForEach(func(_ int, el Value) bool {
			if err := validateJSONEncodable(el); err != nil {
				encErr = err
				return false
			}
			return true
		})
		if encErr != nil {
			return encErr
		}
	case *SetValue:
		for _, el := range x.ToSortedSlice() {
			if err := validateJSONEncodable(el); err != nil {
				return err
			}
		}
	case *BagValue:
		for _, ent := range x.ToSortedEntries() {
			if err := validateJSONEncodable(ent.Value); err != nil {
				return err
			}
		}
	}
	return nil
}

func easeValueToJSON(v Value) any {
	switch x := v.(type) {
	case *RecordValue:
		out := make(map[string]any, len(x.Fields))
		for k, val := range x.Fields {
			if isTrueFalseUnion(x.Allowed[k]) {
				if s, ok := val.(string); ok {
					if s == "true" {
						out[k] = true
						continue
					}
					if s == "false" {
						out[k] = false
						continue
					}
				}
			}
			out[k] = easeValueToJSON(val)
		}
		return out
	case *RawMapValue:
		out := make(map[string]any, len(x.Fields))
		for k, val := range x.Fields {
			out[k] = easeValueToJSON(val)
		}
		return out
	case *MapValue:
		out := make(map[string]any, x.Len())
		x.ForEachSorted(func(k, val Value) bool {
			ks := k.(string)
			if x.ValIsBoolUnion {
				if s, ok := val.(string); ok {
					if s == "true" {
						out[ks] = true
						return true
					}
					if s == "false" {
						out[ks] = false
						return true
					}
				}
			}
			out[ks] = easeValueToJSON(val)
			return true
		})
		return out
	case *SequenceValue:
		out := make([]any, x.Len())
		x.ForEach(func(i int, el Value) bool {
			out[i] = easeValueToJSON(el)
			return true
		})
		return out
	case *SetValue:
		sorted := x.ToSortedSlice()
		out := make([]any, len(sorted))
		for i, el := range sorted {
			out[i] = easeValueToJSON(el)
		}
		return out
	case *BagValue:
		sorted := x.ToSortedSlice()
		out := make([]any, len(sorted))
		for i, el := range sorted {
			out[i] = easeValueToJSON(el)
		}
		return out
	default:
		return x
	}
}

func isNumericElemType(elemType string, env *Env) bool {
	if elemType == "number" {
		return true
	}
	if u, ok := lookupUnion(env, elemType); ok && u != nil && len(u.Values) > 0 {
		for _, ov := range u.Values {
			switch ov.(type) {
			case float64, *NumberRangeValue:
			case BaseTypeValue:
				if ov != BaseTypeValue("number") {
					return false
				}
			default:
				return false
			}
		}
		return true
	}
	return false
}

func isTextElemType(elemType string, env *Env) bool {
	if elemType == "text" {
		return true
	}
	if u, ok := lookupUnion(env, elemType); ok && u != nil && len(u.Values) > 0 {
		for _, ov := range u.Values {
			switch ov.(type) {
			case string, *TextPatternValue:
			case BaseTypeValue:
				if ov != BaseTypeValue("text") {
					return false
				}
			default:
				return false
			}
		}
		return true
	}
	return false
}

func isNumericListForEnv(lv *SequenceValue, env *Env) bool {
	if lv.ElemType != "" {
		return isNumericElemType(lv.ElemType, env)
	}
	return isNumericList(lv)
}

func isTextListForEnv(lv *SequenceValue, env *Env) bool {
	if lv.ElemType != "" {
		return isTextElemType(lv.ElemType, env)
	}
	return isTextList(lv)
}

func isNumericList(lv *SequenceValue) bool {
	if lv.ElemType != "" {
		return lv.ElemType == "number"
	}
	ok := true
	lv.ForEach(func(_ int, el Value) bool {
		if _, isNum := el.(float64); !isNum {
			ok = false
			return false
		}
		return true
	})
	return ok
}

func isTextList(lv *SequenceValue) bool {
	if lv.ElemType != "" {
		return lv.ElemType == "text"
	}
	ok := true
	lv.ForEach(func(_ int, el Value) bool {
		if _, isStr := el.(string); !isStr {
			ok = false
			return false
		}
		return true
	})
	return ok
}

func describeListOrType(v Value) string {
	if lv, ok := v.(*SequenceValue); ok {
		if lv.ElemType != "" {
			return "sequence of " + lv.ElemType
		}
		return "sequence"
	}
	return TypeName(v)
}

type loadIOError struct {
	err *EaseError
}

func (e *loadIOError) Error() string { return e.err.Error() }
func (e *loadIOError) Unwrap() error { return e.err }

func (ev *Evaluator) evalLoad(pathStr, mode string, line, col int) (Value, error) {
	if strings.TrimSpace(pathStr) == "" {
		return nil, newError("RuntimeError", line, col, ev.source, "load requires a non-empty file path", "Example: load \"./notes.txt\"")
	}
	f, err := os.Open(pathStr)
	if err != nil {
		return nil, &loadIOError{err: newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to read file %q: %v", pathStr, err), "Check that the file path exists and is readable.")}
	}
	defer func() { _ = f.Close() }()

	if info, statErr := f.Stat(); statErr == nil {
		if info.IsDir() {
			return nil, &loadIOError{err: newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Cannot load %q: path is a directory", pathStr), "Pass a file path to 'load'.")}
		}
		if info.Size() > maxFileSize {
			return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("File %q exceeds %d MB limit", pathStr, maxFileSize/(1024*1024)), "Keep loaded files within the 50 MB size limit.")
		}
	}

	raw, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return nil, &loadIOError{err: newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to read file %q: %v", pathStr, err), "")}
	}
	if len(raw) > maxFileSize {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("File %q exceeds %d MB limit", pathStr, maxFileSize/(1024*1024)), "Keep loaded files within the 50 MB size limit.")
	}

	if mode == "bytes" {
		out := make([]Value, len(raw))
		for i, b := range raw {
			out[i] = float64(b)
		}
		return NewSequence("number", out...), nil
	}

	if !utf8.Valid(raw) {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("File %q contains invalid UTF-8 bytes", pathStr),
			"Use 'load <path> as bytes' for binary files.",
		)
	}
	text := norm.NFC.String(strings.TrimPrefix(string(raw), "\uFEFF"))
	if mode == "text" {
		return text, nil
	}

	if mode == "json" {
		return ev.parseJSONValue(text, line, col)
	}

	// mode == "csv"
	return ev.parseCSVText(text, fmt.Sprintf("CSV file %q", pathStr), line, col)
}

func (ev *Evaluator) parseCSVText(text, sourceLabel string, line, col int) (*SequenceValue, error) {
	reader := csv.NewReader(strings.NewReader(text))
	records, err := reader.ReadAll()
	if err != nil {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Invalid CSV in %s: %v", sourceLabel, err), "Check CSV quoting and ensure every row has the same number of columns.")
	}
	if len(records) == 0 || len(records[0]) == 0 {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("%s is empty", sourceLabel), "Provide at least a header row in the CSV.")
	}

	headers := make([]string, len(records[0]))
	seenHeaders := make(map[string]bool, len(records[0]))
	for i, h := range records[0] {
		nh := norm.NFC.String(h)
		if seenHeaders[nh] {
			return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Duplicate CSV header %q in %s", nh, sourceLabel), "Ensure every CSV column header has a unique name.")
		}
		seenHeaders[nh] = true
		headers[i] = nh
	}

	rows := make([]Value, 0, len(records)-1)
	for _, row := range records[1:] {
		fields := make(map[string]Value, len(headers))
		order := make([]string, len(headers))
		copy(order, headers)
		for i, h := range headers {
			fields[h] = norm.NFC.String(row[i])
		}
		rows = append(rows, &RawMapValue{Fields: fields, Order: order, FromCSV: true})
	}
	return NewSequence("", rows...), nil
}

func (ev *Evaluator) evalSave(pathStr string, data Value, format string, env *Env, line, col int) error {
	if strings.TrimSpace(pathStr) == "" {
		return newError("TypeError", line, col, ev.source, "save requires a non-empty text file path as first argument", "Example: save \"./out.txt\" content")
	}
	switch format {
	case "", "text":
		str, ok := data.(string)
		if !ok {
			if format == "text" {
				return newError("TypeError", line, col, ev.source, fmt.Sprintf("save ... as text requires text, got %s", TypeName(data)), "Write 'save <path> <data> as json|csv|bytes' for structured data or bytes.")
			}
			return newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Cannot save %s without an explicit format; write 'save <path> <data> as json|csv|bytes'", TypeName(data)),
				"Add 'as json', 'as csv', or 'as bytes' after the data argument.",
			)
		}
		if !utf8.ValidString(str) {
			return newError("RuntimeError", line, col, ev.source, "Text passed to save contains invalid UTF-8 bytes", "")
		}
		if err := os.WriteFile(pathStr, []byte(str), 0o644); err != nil {
			return newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to save file %q: %v", pathStr, err), "Check that the target directory exists and is writable.")
		}
		return nil

	case "json":
		if _, isStr := data.(string); isStr {
			return newError(
				"TypeError",
				line,
				col,
				ev.source,
				"Cannot save raw text with 'as json'; pass a record, list, or map instead",
				"To save a text string directly, omit 'as json': save \"./out.txt\" txt",
			)
		}
		jsonText, err := ev.formatJSONValue(data, line, col)
		if err != nil {
			return err
		}
		if err := os.WriteFile(pathStr, []byte(jsonText), 0o644); err != nil {
			return newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to save file %q: %v", pathStr, err), "Check that the target directory exists and is writable.")
		}
		return nil

	case "csv":
		csvText, err := ev.formatCSVValue(data, env, line, col)
		if err != nil {
			return err
		}
		if err := os.WriteFile(pathStr, []byte(csvText), 0o644); err != nil {
			return newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to save file %q: %v", pathStr, err), "Check that the target directory exists and is writable.")
		}
		return nil

	case "bytes":
		lv, ok := data.(*SequenceValue)
		if !ok {
			return newError("TypeError", line, col, ev.source, fmt.Sprintf("save ... as bytes requires a sequence of byte numbers (0..255), got %s", TypeName(data)), "Example: save \"./out.bin\" byte_seq as bytes")
		}
		buf := make([]byte, lv.Len())
		var byteErr error
		lv.ForEach(func(i int, el Value) bool {
			n, isNum := el.(float64)
			if !isNum || n != math.Trunc(n) || n < 0 || n > 255 {
				byteErr = newError(
					"RuntimeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Byte value at index %d must be an integer in 0..255, got %s", i+1, FormatValue(el)),
					"Pass a sequence of integer byte values (0..255) to 'save ... as bytes'.",
				)
				return false
			}
			buf[i] = byte(int(n))
			return true
		})
		if byteErr != nil {
			return byteErr
		}
		if err := os.WriteFile(pathStr, buf, 0o644); err != nil {
			return newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to save file %q: %v", pathStr, err), "Check that the target directory exists and is writable.")
		}
		return nil

	default:
		return newError("TypeError", line, col, ev.source, fmt.Sprintf("Unsupported format %q for 'save'", format), "Supported formats for 'save' are: text, json, csv, bytes.")
	}
}

func isAtomicValue(v Value) bool {
	switch v.(type) {
	case float64, string:
		return true
	default:
		return false
	}
}

func isAtomicListElemType(elemType string, env *Env) bool {
	switch elemType {
	case "", "number", "text":
		return true
	case "sequence", "list", "map", "inbox":
		return false
	default:
		if uVal, ok := lookupUnion(env, elemType); ok {
			for _, opt := range uVal.Values {
				switch opt.(type) {
				case *RecordValue, *RawMapValue, *MapValue, *SequenceValue, *InboxValue:
					return false
				}
			}
			return true
		}
		return false
	}
}

func formatScalarErrVal(v Value) string {
	switch x := v.(type) {
	case string:
		return fmt.Sprintf("%q", x)
	case float64:
		return FormatValue(x)
	default:
		return structuredTypeName(v)
	}
}
