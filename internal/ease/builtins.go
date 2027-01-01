package ease

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"net/url"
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

func (ev *Evaluator) builtinMath1(name string, args []Value, line, col int) (Value, error) {
	if len(args) != 1 {
		if name == "abs" {
			return nil, newError("RuntimeError", line, col, ev.source, "abs() takes 1 argument", "")
		}
		return nil, newError("RuntimeError", line, col, ev.source, name+" takes 1 argument", "")
	}
	n, ok := args[0].(float64)
	if !ok {
		switch name {
		case "abs":
			return nil, newError("RuntimeError", line, col, ev.source, "abs() requires a number", "")
		case "floor":
			return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("floor requires a number, got %s", TypeName(args[0])), "Example: floor 3.7")
		default:
			return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("round requires a number, got %s", TypeName(args[0])), "Example: round 3.5")
		}
	}
	switch name {
	case "abs":
		return math.Abs(n), nil
	case "floor":
		return math.Floor(n), nil
	default:
		return math.Round(n), nil
	}
}

func mathNoiseHash(ix, iy int32) float64 {
	h := uint32(ix)*374761393 + uint32(iy)*668265263
	h = (h ^ (h >> 13)) * 1274126177
	h = h ^ (h >> 16)
	return float64(h&0x00ffffff) / float64(0x00ffffff)
}

func mathValueNoise2D(x, y float64) float64 {
	fx := math.Floor(x)
	fy := math.Floor(y)
	ix := int32(fx)
	iy := int32(fy)
	tx := x - fx
	ty := y - fy
	u := tx * tx * (3.0 - 2.0*tx)
	v := ty * ty * (3.0 - 2.0*ty)
	n00 := mathNoiseHash(ix, iy)
	n10 := mathNoiseHash(ix+1, iy)
	n01 := mathNoiseHash(ix, iy+1)
	n11 := mathNoiseHash(ix+1, iy+1)
	nx0 := n00 + (n10-n00)*u
	nx1 := n01 + (n11-n01)*u
	return nx0 + (nx1-nx0)*v
}

func mathPeriodicNoise2D(x, y, px, py float64) float64 {
	pxf := math.Floor(px)
	if pxf < 1.0 {
		pxf = 1.0
	}
	pyf := math.Floor(py)
	if pyf < 1.0 {
		pyf = 1.0
	}
	pxi := int32(pxf)
	pyi := int32(pyf)
	fx := math.Floor(x)
	fy := math.Floor(y)
	ix := int32(fx)
	iy := int32(fy)
	tx := x - fx
	ty := y - fy
	u := tx * tx * (3.0 - 2.0*tx)
	v := ty * ty * (3.0 - 2.0*ty)
	ix0 := ((ix % pxi) + pxi) % pxi
	ix1 := (ix0 + 1) % pxi
	iy0 := ((iy % pyi) + pyi) % pyi
	iy1 := (iy0 + 1) % pyi
	n00 := mathNoiseHash(ix0, iy0)
	n10 := mathNoiseHash(ix1, iy0)
	n01 := mathNoiseHash(ix0, iy1)
	n11 := mathNoiseHash(ix1, iy1)
	nx0 := n00 + (n10-n00)*u
	nx1 := n01 + (n11-n01)*u
	return nx0 + (nx1-nx0)*v
}

func (ev *Evaluator) builtinStdMathPNoise(args []Value, line, col int) (Value, error) {
	if len(args) != 4 {
		return nil, newError("RuntimeError", line, col, ev.source, "math_pnoise takes 4 arguments", "")
	}
	x, ok1 := args[0].(float64)
	y, ok2 := args[1].(float64)
	px, ok3 := args[2].(float64)
	py, ok4 := args[3].(float64)
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return nil, newError("TypeError", line, col, ev.source, "math_pnoise requires numbers", "")
	}
	return mathPeriodicNoise2D(x, y, px, py), nil
}

func mathFbm2D(x, y, octaves, px, py float64) float64 {
	oct := int(math.Floor(octaves))
	if oct < 1 {
		oct = 1
	} else if oct > 8 {
		oct = 8
	}
	periodic := px >= 1.0 && py >= 1.0
	amp := 0.5
	freq := 1.0
	sum := 0.0
	norm := 0.0
	for i := 0; i < oct; i++ {
		ox := float64(i) * 3.1
		oy := float64(i) * 1.7
		var s float64
		if periodic {
			s = mathPeriodicNoise2D(x*freq+ox, y*freq+oy, px*freq, py*freq)
		} else {
			s = mathValueNoise2D(x*freq+ox, y*freq+oy)
		}
		sum += s * amp
		norm += amp
		amp *= 0.5
		freq *= 2.0
	}
	return sum / norm
}

func (ev *Evaluator) builtinStdMathFbm(args []Value, line, col int) (Value, error) {
	if len(args) != 5 {
		return nil, newError("RuntimeError", line, col, ev.source, "math_fbm takes 5 arguments", "")
	}
	x, ok1 := args[0].(float64)
	y, ok2 := args[1].(float64)
	oct, ok3 := args[2].(float64)
	px, ok4 := args[3].(float64)
	py, ok5 := args[4].(float64)
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
		return nil, newError("TypeError", line, col, ev.source, "math_fbm requires numbers", "")
	}
	return mathFbm2D(x, y, oct, px, py), nil
}

func (ev *Evaluator) builtinStdMath1(name string, args []Value, line, col int) (Value, error) {
	if len(args) != 1 {
		return nil, newError("RuntimeError", line, col, ev.source, name+" takes 1 argument", "")
	}
	n, ok := args[0].(float64)
	if !ok {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("%s requires a number, got %s", name, TypeName(args[0])), "")
	}
	switch name {
	case "math_sin":
		return math.Sin(n), nil
	case "math_cos":
		return math.Cos(n), nil
	case "math_tan":
		return math.Tan(n), nil
	case "math_sqrt":
		return math.Sqrt(n), nil
	case "math_exp":
		return math.Exp(n), nil
	default:
		return math.Log(n), nil
	}
}

func (ev *Evaluator) builtinStdMath2(name string, args []Value, line, col int) (Value, error) {
	if len(args) != 2 {
		return nil, newError("RuntimeError", line, col, ev.source, name+" takes 2 arguments", "")
	}
	a, ok1 := args[0].(float64)
	b, ok2 := args[1].(float64)
	if !ok1 || !ok2 {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("%s requires numbers", name), "")
	}
	switch name {
	case "math_atan2":
		return math.Atan2(a, b), nil
	case "math_pow":
		return math.Pow(a, b), nil
	default:
		return mathValueNoise2D(a, b), nil
	}
}

func (ev *Evaluator) builtinMinMax(name string, args []Value, line, col int) (Value, error) {
	if len(args) != 2 {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("%s() takes 2 arguments", name), "")
	}
	a, ok1 := args[0].(float64)
	b, ok2 := args[1].(float64)
	if !ok1 || !ok2 {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("%s() requires numbers", name), "")
	}
	if name == "min" {
		return math.Min(a, b), nil
	}
	return math.Max(a, b), nil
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

func (ev *Evaluator) builtinHTTPCall(args []Value, line, col int) (Value, error) {
	if len(args) != 1 {
		return nil, newError("RuntimeError", line, col, ev.source, "http_call takes 1 argument (http_request)", "")
	}
	reqRec, ok := args[0].(*RecordValue)
	if !ok {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("http_call requires an http_request record, got %s", TypeName(args[0])), "")
	}
	return ev.execHTTPCall(reqRec, line, col)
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

func applyRequestHeaders(httpReq *http.Request, headersVal Value, line, col int, src string) ([]string, error) {
	headersMap, ok := headersVal.(*MapValue)
	if !ok || headersMap == nil {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			src,
			"http_call requires http_request.headers to be a map of text by text",
			"Set 'headers = map of text by text' or populate key -> value entries.",
		)
	}
	if headersMap.Len() == 0 {
		return nil, nil
	}
	customNames := make([]string, 0, headersMap.Len())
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
		customNames = append(customNames, kStr)
		if strings.EqualFold(kStr, "Host") {
			httpReq.Host = vStr
		}
		return true
	})
	return customNames, headerErr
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
	parsedURL, parseErr := url.Parse(strings.TrimSpace(targetURL))
	if parseErr != nil || !isAllowedHTTPScheme(parsedURL.Scheme) || parsedURL.Host == "" {
		return ev.newHTTPResponseRecord(0, nil, "", "HTTP request URL must use http:// or https:// with a valid host"), nil
	}
	if hostErr := ev.policy.CheckNetHost(parsedURL.Hostname()); hostErr != nil {
		return ev.newHTTPResponseRecord(0, nil, "", hostErr.Error()), nil
	}
	bodyText, _ := reqRec.Fields["body"].(string)
	timeoutSec := 5.0
	if t, ok := reqRec.Fields["timeout"].(float64); ok {
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return ev.newHTTPResponseRecord(0, nil, "", "HTTP request timeout must be a finite number"), nil
		}
		if t > 0 {
			timeoutSec = min(t, maxHTTPTimeoutSec)
		}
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
	ctx, cancel := context.WithTimeout(ev.ctx(), time.Duration(timeoutSec*float64(time.Second)))
	defer cancel()

	httpReq, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return ev.newHTTPResponseRecord(0, nil, "", err.Error()), nil
	}
	if bodyText != "" && (method == "POST" || method == "PUT" || method == "PATCH") {
		trimmed := strings.TrimSpace(bodyText)
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			httpReq.Header.Set("Content-Type", "application/json")
		} else {
			httpReq.Header.Set("Content-Type", "text/plain; charset=utf-8")
		}
	}
	customHeaders, hdrErr := applyRequestHeaders(httpReq, reqRec.Fields["headers"], line, col, ev.source)
	if hdrErr != nil {
		return nil, hdrErr
	}
	if len(customHeaders) > 0 {
		httpReq = httpReq.WithContext(context.WithValue(httpReq.Context(), httpCustomHeadersCtxKey{}, customHeaders))
	}
	if ev.policy.Enforce {
		httpReq = httpReq.WithContext(context.WithValue(httpReq.Context(), httpPolicyCtxKey{}, ev.policy))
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

type loadIOError struct {
	err *EaseError
}

func (e *loadIOError) Error() string { return e.err.Error() }
func (e *loadIOError) Unwrap() error { return e.err }

func (ev *Evaluator) readLoadBytes(pathStr string, line, col int) ([]byte, error) {
	if mfs := ev.activeMemFS(); mfs != nil {
		raw, isDir, err := mfs.readFile(pathStr)
		if isDir {
			return nil, &loadIOError{err: newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Cannot load %q: path is a directory", pathStr), "Pass a file path to 'load'.")}
		}
		if err != nil {
			return nil, &loadIOError{err: newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to read file %q: %v", pathStr, err), "Check that the file path exists and is readable.")}
		}
		if len(raw) > maxFileSize {
			return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("File %q exceeds %d MB limit", pathStr, maxFileSize/(1024*1024)), "Keep loaded files within the 50 MB size limit.")
		}
		return raw, nil
	}
	if capErr := ev.policy.CheckPath(CapFSRead, pathStr); capErr != nil {
		return nil, newError("RuntimeError", line, col, ev.source, capErr.Error(), "Pass '--allow-read=<dir>' to permit reading this path.")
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
	return raw, nil
}

func (ev *Evaluator) evalLoad(pathStr, mode string, line, col int) (Value, error) {
	if strings.TrimSpace(pathStr) == "" {
		return nil, newError("RuntimeError", line, col, ev.source, "load requires a non-empty file path", "Example: load \"./notes.txt\"")
	}
	raw, err := ev.readLoadBytes(pathStr, line, col)
	if err != nil {
		return nil, err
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
	if len(text) > maxFileSize {
		return nil, newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("%s exceeds %d MB limit", sourceLabel, maxFileSize/(1024*1024)),
			"Keep CSV inputs within the 50 MB size limit.")
	}
	reader := csv.NewReader(strings.NewReader(text))
	headerRow, err := reader.Read()
	if errors.Is(err, io.EOF) || len(headerRow) == 0 {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("%s is empty", sourceLabel), "Provide at least a header row in the CSV.")
	}
	if err != nil {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Invalid CSV in %s: %v", sourceLabel, err), "Check CSV quoting and ensure every row has the same number of columns.")
	}

	headers := make([]string, len(headerRow))
	seenHeaders := make(map[string]bool, len(headerRow))
	for i, h := range headerRow {
		nh := norm.NFC.String(h)
		if seenHeaders[nh] {
			return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Duplicate CSV header %q in %s", nh, sourceLabel), "Ensure every CSV column header has a unique name.")
		}
		seenHeaders[nh] = true
		headers[i] = nh
	}

	var rows []Value
	for {
		row, rErr := reader.Read()
		if errors.Is(rErr, io.EOF) {
			break
		}
		if rErr != nil {
			return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Invalid CSV in %s: %v", sourceLabel, rErr), "Check CSV quoting and ensure every row has the same number of columns.")
		}
		if len(rows) >= maxListSize {
			return nil, newError("RuntimeError", line, col, ev.source,
				fmt.Sprintf("%s exceeds maximum of %d rows", sourceLabel, maxListSize),
				fmt.Sprintf("Keep CSV inputs within %d rows.", maxListSize))
		}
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

func (ev *Evaluator) writeFileBytes(pathStr string, data []byte, line, col int) error {
	if mfs := ev.activeMemFS(); mfs != nil {
		if err := mfs.writeFile(pathStr, data, ev.currentNow()); err != nil {
			return newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to save file %q: %v", pathStr, err), "Check that the target directory exists and is not a directory.")
		}
		return nil
	}
	if err := os.WriteFile(pathStr, data, 0o644); err != nil {
		return newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to save file %q: %v", pathStr, err), "Check that the target directory exists and is writable.")
	}
	return nil
}

func (ev *Evaluator) evalSave(pathStr string, data Value, format string, env *Env, line, col int) error {
	if strings.TrimSpace(pathStr) == "" {
		return newError("TypeError", line, col, ev.source, "save requires a non-empty text file path as first argument", "Example: save \"./out.txt\" content")
	}
	if capErr := ev.policy.CheckPath(CapFSWrite, pathStr); capErr != nil {
		return newError("RuntimeError", line, col, ev.source, capErr.Error(), "Pass '--allow-write=<dir>' to permit writing this path.")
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
		if err := ev.writeFileBytes(pathStr, []byte(str), line, col); err != nil {
			return err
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
		if err := ev.writeFileBytes(pathStr, []byte(jsonText), line, col); err != nil {
			return err
		}
		return nil

	case "csv":
		csvText, err := ev.formatCSVValue(data, env, line, col)
		if err != nil {
			return err
		}
		if err := ev.writeFileBytes(pathStr, []byte(csvText), line, col); err != nil {
			return err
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
		if err := ev.writeFileBytes(pathStr, buf, line, col); err != nil {
			return err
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
