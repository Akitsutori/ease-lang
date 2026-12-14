package ease

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// rollingBuffer is a thread-safe in-memory ring buffer that retains the last
// maxBytes written to it (zero temp-file disk I/O) and heals split leading
// UTF-8 continuation bytes if the front was truncated.
type rollingBuffer struct {
	mu       sync.Mutex
	maxBytes int
	buf      []byte
	pos      int
	wrapped  bool
}

func newRollingBuffer(maxBytes int) *rollingBuffer {
	if maxBytes < 64 {
		maxBytes = 64
	}
	return &rollingBuffer{maxBytes: maxBytes}
}

func (b *rollingBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if n == 0 {
		return 0, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	if n >= b.maxBytes {
		if len(b.buf)+n > b.maxBytes {
			b.wrapped = true
		}
		if len(b.buf) != b.maxBytes {
			b.buf = make([]byte, b.maxBytes)
		}
		copy(b.buf, p[n-b.maxBytes:])
		b.pos = 0
		return n, nil
	}

	if !b.wrapped {
		if len(b.buf)+n <= b.maxBytes {
			b.buf = append(b.buf, p...)
			return n, nil
		}
		b.wrapped = true
		drop := len(b.buf) + n - b.maxBytes
		ring := make([]byte, b.maxBytes)
		copied := copy(ring, b.buf[drop:])
		copy(ring[copied:], p)
		b.buf = ring
		b.pos = 0
		return n, nil
	}

	first := copy(b.buf[b.pos:], p)
	if first < n {
		copy(b.buf[0:], p[first:])
	}
	b.pos = (b.pos + n) % b.maxBytes
	return n, nil
}

func (b *rollingBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !b.wrapped {
		out := make([]byte, len(b.buf))
		copy(out, b.buf)
		return out
	}

	out := make([]byte, b.maxBytes)
	n := copy(out, b.buf[b.pos:])
	copy(out[n:], b.buf[:b.pos])

	// If the front was truncated mid-rune, skip up to 3 leading UTF-8
	// continuation bytes (0b10xxxxxx) so valid UTF-8 output stays valid.
	skip := 0
	for skip < 3 && skip < len(out) && (out[skip]&0xC0) == 0x80 {
		skip++
	}
	return out[skip:]
}

func (ev *Evaluator) execSysNow() Value {
	now := time.Now()
	if ev.nowFunc != nil {
		now = ev.nowFunc()
	}
	return now.UTC().Format(time.RFC3339)
}

func (ev *Evaluator) execSysClock() Value {
	if ev.clockFunc != nil {
		return ev.clockFunc()
	}
	return float64(time.Since(ev.startMono).Microseconds()) / 1000.0
}

func (ev *Evaluator) resolveSysRunProgram(rec *RecordValue, line, col int) (string, error) {
	program, ok := rec.Fields["program"].(string)
	if !ok || strings.TrimSpace(program) == "" {
		return "", newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			"system:run requires a non-empty command.program",
			"Set 'program = \"...\"' on your system.command record.",
		)
	}
	if capErr := ev.policy.CheckRunProgram(program); capErr != nil {
		return "", newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			capErr.Error(),
			"Pass '--allow-run=<program>' to permit executing this program.",
		)
	}
	return program, nil
}

func (ev *Evaluator) execSysRun(args []Value, line, col int) (Value, error) {
	rec, ok := args[0].(*RecordValue)
	if !ok || rec.TypeName != "command" {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("system:run expects a 'system.command' record, got %s", TypeName(args[0])),
			"Construct a command with 'system.command with program = \"...\", args = list \"...\"'.",
		)
	}

	program, progErr := ev.resolveSysRunProgram(rec, line, col)
	if progErr != nil {
		return nil, progErr
	}

	rawArgs, ok := rec.Fields["args"].(*SequenceValue)
	if !ok {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			"system:run requires command.args to be a sequence of text",
			"Set 'args = sequence \"arg1\", \"arg2\"' (or 'sequence of text').",
		)
	}
	cmdArgs := make([]string, rawArgs.Len())
	for i := 0; i < rawArgs.Len(); i++ {
		el := rawArgs.At(i)
		s, strOK := el.(string)
		if !strOK {
			return nil, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("system:run command.args element %d must be text, got %s", i+1, TypeName(el)),
				"Pass only text items in command.args.",
			)
		}
		cmdArgs[i] = s
	}

	dir, ok := rec.Fields["dir"].(string)
	if !ok {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			"system:run requires command.dir to be text",
			"Set 'dir = \"\"' or a directory path string.",
		)
	}

	stdinText, ok := rec.Fields["stdin"].(string)
	if !ok {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			"system:run requires command.stdin to be text",
			"Set 'stdin = \"\"' or a text input string.",
		)
	}
	if !utf8.ValidString(stdinText) {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			"system:run command.stdin is not valid UTF-8",
			"Pass valid UTF-8 text in command.stdin.",
		)
	}

	envMap, ok := rec.Fields["env"].(*MapValue)
	if !ok || envMap == nil {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			"system:run requires command.env to be a map of text by text",
			"Set 'env = map of text by text' or populate key -> value entries.",
		)
	}
	var mergedEnv []string
	if envMap.Len() > 0 {
		baseEnv := ev.programEnv
		if len(baseEnv) == 0 {
			baseEnv = os.Environ()
		}
		mergedEnv = make([]string, len(baseEnv))
		copy(mergedEnv, baseEnv)
		var validationErr error
		envMap.ForEachSorted(func(kVal, vVal Value) bool {
			kStr, kOk := kVal.(string)
			vStr, vOk := vVal.(string)
			if !kOk || !vOk {
				validationErr = newError(
					"RuntimeError",
					line,
					col,
					ev.source,
					"system:run command.env must be a map of text by text",
					"Use text keys and text values in command.env.",
				)
				return false
			}
			if kStr == "" || strings.ContainsRune(kStr, '=') || strings.ContainsRune(kStr, 0) {
				validationErr = newError(
					"RuntimeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Invalid environment variable name %q in command.env", kStr),
					"Environment variable names must be non-empty and cannot contain '=' or NUL bytes.",
				)
				return false
			}
			if strings.ContainsRune(vStr, 0) {
				validationErr = newError(
					"RuntimeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Environment variable %q value contains NUL byte", kStr),
					"Environment variable values cannot contain NUL bytes.",
				)
				return false
			}
			entry := kStr + "=" + vStr
			replaced := false
			for i, existing := range mergedEnv {
				exKey, _, hasEq := strings.Cut(existing, "=")
				if !hasEq {
					continue
				}
				match := exKey == kStr
				if runtime.GOOS == "windows" {
					match = strings.EqualFold(exKey, kStr)
				}
				if match {
					mergedEnv[i] = entry
					replaced = true
					break
				}
			}
			if !replaced {
				mergedEnv = append(mergedEnv, entry)
			}
			return true
		})
		if validationErr != nil {
			return nil, validationErr
		}
	}

	timeoutSec, ok := rec.Fields["timeout"].(float64)
	if !ok || math.IsNaN(timeoutSec) || math.IsInf(timeoutSec, 0) || timeoutSec <= 0 {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			"system:run requires command.timeout > 0",
			"Set 'timeout' to a positive number of seconds (default: 30).",
		)
	}

	maxMB, ok := rec.Fields["max_mb"].(float64)
	if !ok || math.IsNaN(maxMB) || math.IsInf(maxMB, 0) || maxMB <= 0 || maxMB > 512 {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			"system:run requires command.max_mb in (0..512]",
			"Set 'max_mb' between 0 (exclusive) and 512 MB (default: 10).",
		)
	}

	maxBytes := max(int(math.Round(maxMB*1024*1024)), 64)
	stdoutBuf := newRollingBuffer(maxBytes)
	stderrBuf := newRollingBuffer(maxBytes)

	parentCtx := context.Background()
	if ev.rt != nil && ev.rt.ctx != nil {
		parentCtx = ev.rt.ctx
	}
	timeoutDur := time.Duration(timeoutSec * float64(time.Second))
	if timeoutDur <= 0 {
		timeoutDur = time.Millisecond
	}
	ctx, cancel := context.WithTimeout(parentCtx, timeoutDur)
	defer cancel()

	execCmd := exec.CommandContext(ctx, program, cmdArgs...)
	if dir != "" {
		execCmd.Dir = dir
	}
	if len(mergedEnv) > 0 {
		execCmd.Env = mergedEnv
	}
	execCmd.Stdin = strings.NewReader(stdinText)
	execCmd.Stdout = stdoutBuf
	execCmd.Stderr = stderrBuf

	err := execCmd.Run()
	exitCode := 0
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("system:run timed out after %ss running %q", FormatValue(timeoutSec), program),
				"Increase command.timeout or inspect why the subprocess did not finish.",
			)
		}
		if parentCtx.Err() != nil {
			return nil, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				"system:run cancelled",
				"The parent Ease execution context was cancelled.",
			)
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() >= 0 {
			exitCode = exitErr.ExitCode()
		} else {
			return nil, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("system:run failed to execute %q: %v", program, err),
				"Verify that command.program exists, is executable, and command.dir is valid.",
			)
		}
	}

	outBytes := stdoutBuf.Bytes()
	if !utf8.Valid(outBytes) {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("system:run stdout from %q is not valid UTF-8", program),
			"Ensure the subprocess outputs valid UTF-8 text.",
		)
	}
	errBytes := stderrBuf.Bytes()
	if !utf8.Valid(errBytes) {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("system:run stderr from %q is not valid UTF-8", program),
			"Ensure the subprocess outputs valid UTF-8 text.",
		)
	}

	return &RecordValue{
		TypeName: "process_report",
		Fields: map[string]Value{
			"code":   float64(exitCode),
			"stdout": norm.NFC.String(string(outBytes)),
			"stderr": norm.NFC.String(string(errBytes)),
		},
		Order: []string{"code", "stdout", "stderr"},
	}, nil
}

func (ev *Evaluator) execSysRemove(args []Value, line, col int) error {
	pathStr, ok := args[0].(string)
	if !ok {
		return newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("system:remove requires a text path, got %s", TypeName(args[0])),
			"Example: system:remove \"./tmp/out.txt\"",
		)
	}
	trimmed := strings.TrimSpace(pathStr)
	if trimmed == "" {
		return newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			"system:remove requires a non-empty path",
			"Pass a valid file or directory path.",
		)
	}
	if capErr := ev.policy.CheckPath(CapFSWrite, pathStr); capErr != nil {
		return newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			capErr.Error(),
			"Pass '--allow-write=<dir>' to permit removing this path.",
		)
	}
	cleaned := filepath.Clean(pathStr)
	if pathStr == "." || pathStr == ".." || cleaned == "." || cleaned == ".." {
		return newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("system:remove refuses unsafe relative path %q", pathStr),
			"Pass a specific file or subdirectory path instead of '.' or '..'.",
		)
	}
	if pathStr == "/" || pathStr == "\\" || (len(trimmed) == 2 && trimmed[1] == ':') {
		return newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("system:remove refuses root path %q", pathStr),
			"Pass a specific file or subdirectory path.",
		)
	}
	abs, err := filepath.Abs(pathStr)
	if err == nil {
		if filepath.Dir(abs) == abs {
			return newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("system:remove refuses root path %q", pathStr),
				"Pass a specific file or subdirectory path.",
			)
		}
		if cwd, wdErr := os.Getwd(); wdErr == nil && pathsEqual(abs, cwd) {
			return newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("system:remove refuses current working directory %q", pathStr),
				"Pass a specific file or subdirectory path inside the workspace.",
			)
		}
	}
	if err := os.RemoveAll(pathStr); err != nil {
		return newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("system:remove failed for %q: %v", pathStr, err),
			"Check file permissions and ensure the target is not locked.",
		)
	}
	return nil
}

func (ev *Evaluator) builtinSysEnv() Value {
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
	return m
}

func (ev *Evaluator) builtinSysArgs(line, col int) (Value, error) {
	elems := make([]Value, len(ev.programArgs))
	for i, a := range ev.programArgs {
		if !utf8.ValidString(a) {
			return nil, newError(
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
	return NewSequence("text", elems...), nil
}

func (ev *Evaluator) builtinSysExit(args []Value, line, col int) error {
	if ev.inSwarmWorker {
		return newError(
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
			return newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Exit code must be an integer in 0..255, got %s", FormatValue(val)),
				"Pass an integer between 0 and 255 (e.g. 'system:exit system.ok' or 'system:exit 2').",
			)
		}
		return &ExitError{Code: int(val)}
	case string:
		if strings.TrimSpace(val) == "" {
			return newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				"Exit message cannot be empty; pass a message or 'system:exit system.ok'",
				"Provide a descriptive error message or call 'system:exit system.ok'.",
			)
		}
		return &ExitError{Code: 1, Message: val}
	default:
		return newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("'system:exit' expects a number (0..255, e.g. 'system.ok') or a non-empty text message, got %s", TypeName(args[0])),
			"Example: system:exit system.ok or system:exit \"Missing config\"",
		)
	}
}
