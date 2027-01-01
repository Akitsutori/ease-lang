package ease

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	maxFileSize       = 50 * 1024 * 1024
	maxStringBytes    = maxFileSize
	maxJSONDepth      = 128
	maxAskLineBytes   = 1024 * 1024
	maxHTTPTimeoutSec = 300.0
)

var errAskLineTooLong = errors.New("input line exceeds 1 MB limit")

func readLimitedLine(r *bufio.Reader, maxBytes int) (string, error) {
	var lineBuf []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(lineBuf)+len(frag) > maxBytes {
			return "", errAskLineTooLong
		}
		lineBuf = append(lineBuf, frag...)
		if err == nil {
			return string(lineBuf), nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) {
			return string(lineBuf), io.EOF
		}
		return "", err
	}
}

// builtinArities defines the fixed parameter count for every built-in function.
var builtinArities = buildBuiltinArities()

func (ev *Evaluator) callBuiltin(name string, args []Value, line, col int) (Value, bool, error) {
	if capErr := ev.policy.CheckBuiltin(name); capErr != nil {
		return nil, true, newError("RuntimeError", line, col, ev.source, capErr.Error(), "Grant the required capability flag or run without '--sandbox'.")
	}
	var v Value
	var err error
	switch name {
	case "ask":
		v, err = ev.builtinAsk(args, line, col)
	case "size":
		v, err = ev.builtinSize(args, line, col)
	case "count":
		v, err = ev.builtinCount(args, line, col)
	case "type":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "type() takes 1 argument", "")
		}
		return TypeName(args[0]), true, nil
	case "range":
		v, err = ev.builtinRange(args, line, col)
	case "append":
		v, err = ev.builtinAppend(args, line, col)
	case "include":
		v, err = ev.builtinInclude(args, line, col)
	case "exclude":
		v, err = ev.builtinExclude(args, line, col)
	case "insert":
		v, err = ev.builtinInsert(args, line, col)
	case "upsert":
		v, err = ev.builtinUpsert(args, line, col)
	case "keys":
		v, err = ev.builtinKeys(args, line, col)
	case "merge":
		v, err = ev.builtinMerge(args, line, col)
	case "concat":
		v, err = ev.builtinConcat(args, line, col)
	case "put":
		err = ev.builtinPut(args, line, col)
	case "close":
		err = ev.builtinClose(args, line, col)
	case "sum":
		v, err = ev.builtinSum(args, line, col)
	case "avg":
		v, err = ev.builtinAvg(args, line, col)
	case "sort":
		v, err = ev.builtinSort(args, line, col)
	case "abs", "floor", "round":
		v, err = ev.builtinMath1(name, args, line, col)
	case "math_sin", "math_cos", "math_tan", "math_sqrt", "math_exp", "math_log":
		v, err = ev.builtinStdMath1(name, args, line, col)
	case "math_atan2", "math_pow", "math_noise":
		v, err = ev.builtinStdMath2(name, args, line, col)
	case "math_pnoise":
		v, err = ev.builtinStdMathPNoise(args, line, col)
	case "math_fbm":
		v, err = ev.builtinStdMathFbm(args, line, col)
	case "min", "max":
		v, err = ev.builtinMinMax(name, args, line, col)
	case "fields":
		v, err = ev.builtinFields(args, line, col)
	case "split":
		v, err = ev.builtinSplit(args, line, col)
	case "join":
		v, err = ev.builtinJoin(args, line, col)
	case "trim", "upper", "lower":
		v, err = ev.builtinText1(name, args, line, col)
	case "slice":
		v, err = ev.builtinSlice(args, line, col)
	case "replace":
		v, err = ev.builtinReplace(args, line, col)
	case "contains":
		v, err = ev.builtinContains(args, line, col)
	case "http_call":
		v, err = ev.builtinHTTPCall(args, line, col)
	case "screen_open":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_open takes 2 arguments (screen, events)", "")
		}
		err = ev.execScreenOpen(args, line, col)
	case "screen_clear":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_clear takes 2 arguments (screen, color)", "")
		}
		err = ev.execScreenClear(args, line, col)
	case "screen_draw":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_draw takes 2 arguments (screen, drawable_or_list)", "")
		}
		err = ev.execScreenDraw(args, line, col)
	case "screen_blit":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_blit takes 2 arguments (screen, pixel_grid)", "")
		}
		err = ev.execScreenBlit(args, line, col)
	case "screen_texture":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_texture takes 2 arguments (Screen, pixel_grid)", "")
		}
		v, err = ev.execScreenTexture(args, line, col)
	case "screen_normals":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_normals takes 2 arguments (heights, strength)", "")
		}
		v, err = ev.execScreenNormals(args, line, col)
	case "screen_render":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_render takes 2 arguments (Screen, World3D)", "")
		}
		err = ev.execScreenRender(args, line, col)
	case "screen_show":
		if len(args) != 1 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_show takes 1 argument (screen)", "")
		}
		v, err = ev.execScreenShow(args, line, col)
	case "screen_aim", "screen_project":
		return ev.execScreenCamera(name, args, line, col)
	case "screen_export_glb":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_export_glb takes 2 arguments (World3D, path)", "")
		}
		v, err = ev.execScreenExportGlb(args, line, col)
	case "screen_export_png":
		if len(args) != 2 {
			return nil, true, newError("RuntimeError", line, col, ev.source, "screen_export_png takes 2 arguments (grid, path)", "")
		}
		v, err = ev.execScreenExportPng(args, line, col)
	case "net_serve_http":
		v, err = ev.execNetServeHTTP(args, line, col)
	case "net_reply_text":
		v, err = ev.execNetReplyText(args, line, col)
	case "net_reply_html":
		v, err = ev.execNetReplyHTML(args, line, col)
	case "net_reply_json":
		v, err = ev.execNetReplyJSON(args, line, col)
	case "net_serve_tcp":
		v, err = ev.execNetServeTCP(args, line, col)
	case "net_send":
		err = ev.execNetSend(args, line, col)
	case "rand_roll":
		v, err = ev.execRandRoll(args, line, col)
	case "rand_pick":
		v, err = ev.execRandPick(args, line, col)
	case "rand_shuffle":
		v, err = ev.execRandShuffle(args, line, col)
	case "text_detect":
		v, err = ev.execTextDetect(args, line, col)
	case "text_decode":
		v, err = ev.execTextDecode(args, line, col)
	case "text_recover":
		v, err = ev.execTextRecover(args, line, col)
	case "text_extract":
		v, err = ev.execTextExtract(args, line, col)
	case "synth_play":
		v, err = ev.execSynthPlay(args, line, col)
	case "synth_stop":
		ev.execSynthStop()
	case "sys_run":
		v, err = ev.execSysRun(args, line, col)
	case "sys_remove":
		err = ev.execSysRemove(args, line, col)
	case "sys_load":
		v, err = ev.builtinLoad(args, line, col)
	case "sys_save":
		err = ev.builtinSave(args, line, col)
	case "sys_stat":
		v, err = ev.execSysStat(args, line, col)
	case "sys_list":
		v, err = ev.execSysList(args, line, col)
	case "sys_mkdir":
		err = ev.execSysMkdir(args, line, col)
	case "sys_move":
		err = ev.execSysMove(args, line, col)
	case "sys_copy":
		err = ev.execSysCopy(args, line, col)
	case "sys_append":
		err = ev.execSysAppend(args, line, col)
	case "sys_cwd":
		v, err = ev.execSysCwd(line, col)
	case "sys_sleep":
		err = ev.execSysSleep(args, line, col)
	case "sys_now":
		v = ev.execSysNow()
	case "sys_clock":
		v = ev.execSysClock()
	case "test_set_now":
		err = ev.execTestSetNow(args, line, col)
	case "test_set_clock":
		err = ev.execTestSetClock(args, line, col)
	case "test_advance":
		err = ev.execTestAdvance(args, line, col)
	case "test_enable_memfs":
		ev.execTestEnableMemFS()
	case "sys_env":
		v = ev.builtinSysEnv()
	case "sys_args":
		v, err = ev.builtinSysArgs(line, col)
	case "sys_exit":
		err = ev.builtinSysExit(args, line, col)
	default:
		return nil, false, nil
	}
	return v, true, err
}

func (ev *Evaluator) builtinAsk(args []Value, line, col int) (Value, error) {
	if ev.inSwarmWorker {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			"'ask' cannot be used inside 'swarm over'",
			"Read interactive input before 'swarm over', not inside parallel workers.",
		)
	}
	if len(args) != 1 {
		return nil, newError("RuntimeError", line, col, ev.source, "ask requires 1 argument (prompt)", "Example: ask \"Name?\" or ask \"\"")
	}
	promptText := FormatValue(args[0])
	if promptText != "" {
		if !strings.HasSuffix(promptText, " ") {
			promptText += " "
		}
		fmt.Fprint(ev.out, promptText)
	}
	ev.logTrace("line %d: ask (waiting for stdin...)", line)
	inputLine, err := readLimitedLine(ev.inReader, maxAskLineBytes)
	if err != nil && !errors.Is(err, io.EOF) {
		if errors.Is(err, errAskLineTooLong) {
			return nil, newError("RuntimeError", line, col, ev.source,
				"Input line in 'ask' exceeds 1 MB limit",
				"Keep interactive stdin lines within 1 MB.")
		}
		return nil, newError("RuntimeError", line, col, ev.source, "Failed to read input: "+err.Error(), "")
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
		return nil, eofErr
	}
	if !utf8.ValidString(inputLine) {
		return nil, newError(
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
	return res, nil
}

func (ev *Evaluator) builtinFields(args []Value, line, col int) (Value, error) {
	if len(args) != 1 {
		return nil, newError("RuntimeError", line, col, ev.source, "fields takes 1 argument", "Example: fields player")
	}
	if _, ok := args[0].(*MapValue); ok {
		return nil, newError("TypeError", line, col, ev.source, "'fields' cannot be used on a typed map", "Use 'keys <map>' to get the set of keys of a map.")
	}
	if mv, ok := args[0].(*RawMapValue); ok {
		out := make([]Value, len(mv.Order))
		for i, k := range mv.Order {
			out[i] = k
		}
		return NewSequence("text", out...), nil
	}
	rec, ok := args[0].(*RecordValue)
	if !ok {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("fields() requires a 'def' record or map, got %s", TypeName(args[0])), "Define a record with 'def ... end'.")
	}
	out := make([]Value, len(rec.Order))
	for i, k := range rec.Order {
		out[i] = k
	}
	return NewSequence("text", out...), nil
}

func (ev *Evaluator) builtinLoad(args []Value, line, col int) (Value, error) {
	if len(args) != 1 {
		return nil, newError("RuntimeError", line, col, ev.source, "load takes 1 argument (file path)", "")
	}
	pathStr, ok := args[0].(string)
	if !ok {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("load requires a text file path, got %s", TypeName(args[0])), "Example: load \"./notes.txt\"")
	}
	return ev.evalLoad(pathStr, "text", line, col)
}

func (ev *Evaluator) builtinSave(args []Value, line, col int) error {
	if len(args) != 2 {
		return newError("RuntimeError", line, col, ev.source, "save takes 2 arguments (path, data)", "")
	}
	pathStr, ok := args[0].(string)
	if !ok || strings.TrimSpace(pathStr) == "" {
		return newError("TypeError", line, col, ev.source, "save requires a non-empty text file path as first argument", "Example: save \"./out.txt\" content")
	}
	return ev.evalSave(pathStr, args[1], "", ev.global, line, col)
}

func jsonAnyToEaseWithDepth(v any, depth int) (Value, error) {
	if depth > maxJSONDepth {
		return nil, fmt.Errorf("JSON nesting exceeds %d levels", maxJSONDepth)
	}
	switch x := v.(type) {
	case map[string]any:
		fields := make(map[string]Value, len(x))
		order := make([]string, 0, len(x))
		for k := range x {
			order = append(order, k)
		}
		slices.Sort(order)
		for _, k := range order {
			conv, err := jsonAnyToEaseWithDepth(x[k], depth+1)
			if err != nil {
				return nil, err
			}
			fields[k] = conv
		}
		return &RawMapValue{Fields: fields, Order: order}, nil
	case []any:
		out := make([]Value, len(x))
		elemType := ""
		for i, el := range x {
			conv, err := jsonAnyToEaseWithDepth(el, depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = conv
			et := structuredTypeName(conv)
			if i == 0 {
				elemType = et
			} else if elemType != "" && et != elemType {
				elemType = ""
			}
		}
		return NewSequence(elemType, out...), nil
	case bool:
		if x {
			return "true", nil
		}
		return "false", nil
	case string:
		return norm.NFC.String(x), nil
	default:
		return x, nil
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
	case "sequence", "map", "inbox":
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
