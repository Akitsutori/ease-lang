package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tetratelabs/wazero/api"
	"golang.org/x/text/unicode/norm"
)

const maxAskLineBytes = 1024 * 1024

var errAskLineTooLong = errors.New("input line exceeds 1 MB limit")

func readHostLimitedLine(r *bufio.Reader, maxBytes int) (string, error) {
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

func (s *hostState) hostAsk(ctx context.Context, mod api.Module, promptPtr, promptLen uint32) uint64 {
	if err := s.policy.checkUI("ask"); err != nil {
		s.panicHost(err.Error())
		return 0
	}
	promptText := readWasmString(mod, promptPtr, promptLen)
	if promptText != "" {
		if !strings.HasSuffix(promptText, " ") {
			promptText += " "
		}
		_, _ = os.Stdout.WriteString(promptText)
	}
	inputLine, err := readHostLimitedLine(s.stdinReader, maxAskLineBytes)
	if err != nil && !errors.Is(err, io.EOF) {
		if errors.Is(err, errAskLineTooLong) {
			s.panicHost("Input line in 'ask' exceeds 1 MB limit")
			return 0
		}
		s.panicHost("Failed to read input: " + err.Error())
		return 0
	}
	if err == io.EOF && inputLine == "" {
		s.panicHost("Unexpected end of input (EOF) in 'ask'")
		return 0
	}
	if !utf8.ValidString(inputLine) {
		s.panicHost("Input from stdin contains invalid UTF-8 bytes")
		return 0
	}
	res := norm.NFC.String(strings.TrimRight(inputLine, "\r\n"))
	return allocPackedText(ctx, mod, res)
}

func writeLoadErr(ctx context.Context, mod api.Module, outStatusPtr, status uint32, msg string) uint64 {
	mem := mod.Memory()
	mem.WriteUint32Le(outStatusPtr, status)
	mem.WriteUint64Le(outStatusPtr+8, allocPackedText(ctx, mod, msg))
	return 0
}

func (s *hostState) hostLoadFile(ctx context.Context, mod api.Module, pathPtr, pathLen, mode, outStatusPtr uint32) uint64 {
	pathStr := readWasmString(mod, pathPtr, pathLen)
	if strings.TrimSpace(pathStr) == "" {
		return writeLoadErr(ctx, mod, outStatusPtr, 2, "load requires a non-empty file path")
	}
	if err := s.policy.checkPath("fs-read", pathStr); err != nil {
		return writeLoadErr(ctx, mod, outStatusPtr, 2, err.Error())
	}
	f, err := os.Open(pathStr)
	if err != nil {
		return writeLoadErr(ctx, mod, outStatusPtr, 1, fmt.Sprintf("Failed to read file %q: %v", pathStr, err))
	}
	defer func() { _ = f.Close() }()
	if info, sErr := f.Stat(); sErr == nil {
		if info.IsDir() {
			return writeLoadErr(ctx, mod, outStatusPtr, 1, fmt.Sprintf("Cannot load %q: path is a directory", pathStr))
		}
		if info.Size() > maxFileSize {
			return writeLoadErr(ctx, mod, outStatusPtr, 2, fmt.Sprintf("File %q exceeds %d MB limit", pathStr, maxFileSize/(1024*1024)))
		}
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return writeLoadErr(ctx, mod, outStatusPtr, 1, fmt.Sprintf("Failed to read file %q: %v", pathStr, err))
	}
	if len(raw) > maxFileSize {
		return writeLoadErr(ctx, mod, outStatusPtr, 2, fmt.Sprintf("File %q exceeds %d MB limit", pathStr, maxFileSize/(1024*1024)))
	}
	mem := mod.Memory()
	if mode == 1 {
		elems := make([]uint64, len(raw))
		for i, b := range raw {
			elems[i] = math.Float64bits(float64(b))
		}
		listPtr := buildWasmList(ctx, mod, elems)
		mem.WriteUint32Le(outStatusPtr, 0)
		return uint64(listPtr)
	}
	if !utf8.Valid(raw) {
		return writeLoadErr(ctx, mod, outStatusPtr, 2, fmt.Sprintf("File %q contains invalid UTF-8 bytes", pathStr))
	}
	text := norm.NFC.String(strings.TrimPrefix(string(raw), "\uFEFF"))
	mem.WriteUint32Le(outStatusPtr, 0)
	return allocPackedText(ctx, mod, text)
}

func (s *hostState) hostSaveFile(_ context.Context, mod api.Module, pathPtr, pathLen uint32, payload uint64, mode uint32) {
	pathStr := readWasmString(mod, pathPtr, pathLen)
	if strings.TrimSpace(pathStr) == "" {
		panicRuntimeError("save requires a non-empty text file path as first argument")
	}
	if err := s.policy.checkPath("fs-write", pathStr); err != nil {
		s.panicHost(err.Error())
		return
	}
	if mode == 1 {
		elems := readWasmList(mod, uint32(payload))
		buf := make([]byte, len(elems))
		for i, el := range elems {
			n := math.Float64frombits(el)
			if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || n < 0 || n > 255 {
				panicRuntimeError(fmt.Sprintf("save ... as bytes element %d must be an integer byte in 0..255", i+1))
			}
			buf[i] = byte(n)
		}
		if err := os.WriteFile(pathStr, buf, 0o644); err != nil {
			panicRuntimeError(fmt.Sprintf("Failed to save file %q: %v", pathStr, err))
		}
		return
	}
	str := readWasmPackedText(mod, payload)
	if !utf8.ValidString(str) {
		panicRuntimeError("Text passed to save contains invalid UTF-8 bytes")
	}
	if err := os.WriteFile(pathStr, []byte(str), 0o644); err != nil {
		panicRuntimeError(fmt.Sprintf("Failed to save file %q: %v", pathStr, err))
	}
}

func (s *hostState) hostSysArgs(ctx context.Context, mod api.Module) uint32 {
	if err := s.policy.checkEnv("system.arguments"); err != nil {
		s.panicHost(err.Error())
		return 0
	}
	rawArgs := os.Args[1:]
	elems := make([]uint64, len(rawArgs))
	for i, a := range rawArgs {
		if !utf8.ValidString(a) {
			panicRuntimeError("Command-line argument is not valid UTF-8")
		}
		elems[i] = allocPackedText(ctx, mod, norm.NFC.String(a))
	}
	return buildWasmList(ctx, mod, elems)
}

func (s *hostState) hostSysEnv(ctx context.Context, mod api.Module) uint32 {
	if err := s.policy.checkEnv("system.environment"); err != nil {
		s.panicHost(err.Error())
		return 0
	}
	envMap := make(map[string]string)
	for _, entry := range os.Environ() {
		k, val, ok := strings.Cut(entry, "=")
		if !ok || k == "" || !utf8.ValidString(k) || !utf8.ValidString(val) {
			continue
		}
		envMap[norm.NFC.String(k)] = norm.NFC.String(val)
	}
	sortedKeys := make([]string, 0, len(envMap))
	for k := range envMap {
		sortedKeys = append(sortedKeys, k)
	}
	sort.Strings(sortedKeys)
	keys := make([]uint64, len(sortedKeys))
	vals := make([]uint64, len(sortedKeys))
	for i, k := range sortedKeys {
		keys[i] = allocPackedText(ctx, mod, k)
		vals[i] = allocPackedText(ctx, mod, envMap[k])
	}
	return buildWasmMap(ctx, mod, keys, vals)
}

func readCmdU64(mem api.Memory, base, off uint32) uint64 {
	v, ok := mem.ReadUint64Le(base + off)
	if !ok {
		panicRuntimeError("system:run command read failed")
	}
	return v
}

func readCmdU32(mem api.Memory, base, off uint32) uint32 {
	v, ok := mem.ReadUint32Le(base + off)
	if !ok {
		panicRuntimeError("system:run command read failed")
	}
	return v
}

func buildMergedEnv(mod api.Module, mem api.Memory, envMapPtr uint32) []string {
	if envMapPtr == 0 {
		return nil
	}
	kListPtr, ok1 := mem.ReadUint32Le(envMapPtr)
	vListPtr, ok2 := mem.ReadUint32Le(envMapPtr + 4)
	if !ok1 || !ok2 {
		panicRuntimeError("system:run command.env read failed")
	}
	kElems := readWasmList(mod, kListPtr)
	vElems := readWasmList(mod, vListPtr)
	if len(kElems) == 0 {
		return nil
	}
	baseEnv := os.Environ()
	mergedEnv := make([]string, len(baseEnv))
	copy(mergedEnv, baseEnv)
	for i := range kElems {
		kStr := readWasmPackedText(mod, kElems[i])
		vStr := readWasmPackedText(mod, vElems[i])
		if kStr == "" || strings.ContainsRune(kStr, '=') || strings.ContainsRune(kStr, 0) {
			panicRuntimeError(fmt.Sprintf("Invalid environment variable name %q in command.env", kStr))
		}
		if strings.ContainsRune(vStr, 0) {
			panicRuntimeError(fmt.Sprintf("Environment variable %q value contains NUL byte", kStr))
		}
		mergedEnv = upsertEnvEntry(mergedEnv, kStr, vStr)
	}
	return mergedEnv
}

func upsertEnvEntry(mergedEnv []string, kStr, vStr string) []string {
	entry := kStr + "=" + vStr
	for j, existing := range mergedEnv {
		exKey, _, hasEq := strings.Cut(existing, "=")
		if !hasEq {
			continue
		}
		match := exKey == kStr
		if runtime.GOOS == "windows" {
			match = strings.EqualFold(exKey, kStr)
		}
		if match {
			mergedEnv[j] = entry
			return mergedEnv
		}
	}
	return append(mergedEnv, entry)
}

func (s *hostState) hostSysRun(ctx context.Context, mod api.Module, cmdRecPtr, outRepPtr uint32) {
	mem := mod.Memory()
	program := readWasmPackedText(mod, readCmdU64(mem, cmdRecPtr, 0))
	if strings.TrimSpace(program) == "" {
		panicRuntimeError("system:run requires a non-empty command.program")
	}
	if err := s.policy.checkRunProgram(program); err != nil {
		s.panicHost(err.Error())
		return
	}
	argPtrs := readWasmList(mod, readCmdU32(mem, cmdRecPtr, 8))
	cmdArgs := make([]string, len(argPtrs))
	for i, ap := range argPtrs {
		cmdArgs[i] = readWasmPackedText(mod, ap)
	}
	dir := readWasmPackedText(mod, readCmdU64(mem, cmdRecPtr, 16))
	stdinText := readWasmPackedText(mod, readCmdU64(mem, cmdRecPtr, 24))
	if !utf8.ValidString(stdinText) {
		panicRuntimeError("system:run command.stdin is not valid UTF-8")
	}
	mergedEnv := buildMergedEnv(mod, mem, readCmdU32(mem, cmdRecPtr, 32))
	timeoutSec := math.Float64frombits(readCmdU64(mem, cmdRecPtr, 40))
	if math.IsNaN(timeoutSec) || math.IsInf(timeoutSec, 0) || timeoutSec <= 0 {
		panicRuntimeError("system:run requires command.timeout > 0")
	}
	maxMB := math.Float64frombits(readCmdU64(mem, cmdRecPtr, 48))
	if math.IsNaN(maxMB) || math.IsInf(maxMB, 0) || maxMB <= 0 || maxMB > 512 {
		panicRuntimeError("system:run requires command.max_mb in (0..512]")
	}
	maxBytes := max(int(math.Round(maxMB*1024*1024)), 64)
	stdoutBuf := newRollingBuffer(maxBytes)
	stderrBuf := newRollingBuffer(maxBytes)

	timeoutDur := max(time.Duration(timeoutSec*float64(time.Second)), time.Millisecond)
	runCtx, cancel := context.WithTimeout(ctx, timeoutDur)
	defer cancel()

	execCmd := exec.CommandContext(runCtx, program, cmdArgs...)
	if dir != "" {
		execCmd.Dir = dir
	}
	if len(mergedEnv) > 0 {
		execCmd.Env = mergedEnv
	}
	execCmd.Stdin = strings.NewReader(stdinText)
	execCmd.Stdout = stdoutBuf
	execCmd.Stderr = stderrBuf

	code := 0
	if err := execCmd.Run(); err != nil {
		if runCtx.Err() == context.DeadlineExceeded {
			panicRuntimeError(fmt.Sprintf("system:run timed out after %gs running %q", timeoutSec, program))
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() >= 0 {
			code = exitErr.ExitCode()
		} else {
			panicRuntimeError(fmt.Sprintf("system:run failed to execute %q: %v", program, err))
		}
	}
	outBytes := stdoutBuf.Bytes()
	if !utf8.Valid(outBytes) {
		panicRuntimeError(fmt.Sprintf("system:run stdout from %q is not valid UTF-8", program))
	}
	errBytes := stderrBuf.Bytes()
	if !utf8.Valid(errBytes) {
		panicRuntimeError(fmt.Sprintf("system:run stderr from %q is not valid UTF-8", program))
	}
	mem.WriteUint64Le(outRepPtr, math.Float64bits(float64(code)))
	mem.WriteUint64Le(outRepPtr+8, allocPackedText(ctx, mod, norm.NFC.String(string(outBytes))))
	mem.WriteUint64Le(outRepPtr+16, allocPackedText(ctx, mod, norm.NFC.String(string(errBytes))))
}

func (s *hostState) hostSysRemove(_ context.Context, mod api.Module, pathPtr, pathLen uint32) {
	pathStr := readWasmString(mod, pathPtr, pathLen)
	trimmed := strings.TrimSpace(pathStr)
	if trimmed == "" {
		panicRuntimeError("system:remove requires a non-empty path")
	}
	if err := s.policy.checkPath("fs-write", pathStr); err != nil {
		s.panicHost(err.Error())
		return
	}
	cleaned := filepath.Clean(pathStr)
	if pathStr == "." || pathStr == ".." || cleaned == "." || cleaned == ".." {
		panicRuntimeError(fmt.Sprintf("system:remove refuses unsafe relative path %q", pathStr))
	}
	if pathStr == "/" || pathStr == "\\" || (len(trimmed) == 2 && trimmed[1] == ':') {
		panicRuntimeError(fmt.Sprintf("system:remove refuses root path %q", pathStr))
	}
	if abs, err := filepath.Abs(pathStr); err == nil {
		if filepath.Dir(abs) == abs {
			panicRuntimeError(fmt.Sprintf("system:remove refuses root path %q", pathStr))
		}
		if wd, wdErr := os.Getwd(); wdErr == nil && strings.EqualFold(abs, filepath.Clean(wd)) {
			panicRuntimeError(fmt.Sprintf("system:remove refuses current working directory %q", pathStr))
		}
	}
	if err := os.RemoveAll(pathStr); err != nil {
		panicRuntimeError(fmt.Sprintf("system:remove failed for %q: %v", pathStr, err))
	}
}

func (s *hostState) hostSysExitCode(code float64) {
	if math.IsNaN(code) || math.IsInf(code, 0) || math.Trunc(code) != code || code < 0 || code > 255 {
		s.panicHost("'system:exit' code must be an integer in 0..255")
		return
	}
	s.exitHost(int(code))
}

func (s *hostState) hostSysExitMsg(_ context.Context, mod api.Module, ptr, length uint32) {
	msg := readWasmString(mod, ptr, length)
	if strings.TrimSpace(msg) == "" {
		s.panicHost("Exit message cannot be empty; pass a message or 'system:exit system.ok'")
		return
	}
	s.lastErrMsg = msg
	fmt.Fprintln(os.Stderr, msg)
	s.exitHost(1)
}

func (s *hostState) hostSysNow(ctx context.Context, mod api.Module) uint64 {
	return allocPackedText(ctx, mod, time.Now().UTC().Format(time.RFC3339))
}

func (s *hostState) hostSysClock() float64 {
	return float64(time.Since(s.startMono).Microseconds()) / 1000.0
}

func (s *hostState) hostSysStat(ctx context.Context, mod api.Module, pathPtr, pathLen, outInfoPtr uint32) {
	pathStr := readWasmString(mod, pathPtr, pathLen)
	if strings.TrimSpace(pathStr) == "" {
		panicRuntimeError("system:stat requires a non-empty path")
	}
	if err := s.policy.checkPath("fs-read", pathStr); err != nil {
		s.panicHost(err.Error())
		return
	}
	mem := mod.Memory()
	info, err := os.Stat(pathStr)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			mem.WriteUint64Le(outInfoPtr, allocPackedText(ctx, mod, "missing"))
			mem.WriteUint64Le(outInfoPtr+8, math.Float64bits(0))
			mem.WriteUint64Le(outInfoPtr+16, allocPackedText(ctx, mod, ""))
			return
		}
		panicRuntimeError(fmt.Sprintf("system:stat failed for %q: %v", pathStr, err))
	}
	kind := "other"
	if info.Mode().IsRegular() {
		kind = "file"
	} else if info.IsDir() {
		kind = "dir"
	}
	mem.WriteUint64Le(outInfoPtr, allocPackedText(ctx, mod, kind))
	mem.WriteUint64Le(outInfoPtr+8, math.Float64bits(float64(info.Size())))
	mem.WriteUint64Le(outInfoPtr+16, allocPackedText(ctx, mod, info.ModTime().UTC().Format(time.RFC3339)))
}

func (s *hostState) hostSysList(ctx context.Context, mod api.Module, dirPtr, dirLen uint32) uint32 {
	dirStr := readWasmString(mod, dirPtr, dirLen)
	if strings.TrimSpace(dirStr) == "" {
		panicRuntimeError("system:list requires a non-empty path")
	}
	if err := s.policy.checkPath("fs-read", dirStr); err != nil {
		s.panicHost(err.Error())
		return 0
	}
	entries, err := os.ReadDir(dirStr)
	if err != nil {
		panicRuntimeError(fmt.Sprintf("system:list failed for %q: %v", dirStr, err))
	}
	elems := make([]uint64, len(entries))
	for i, ent := range entries {
		elems[i] = allocPackedText(ctx, mod, norm.NFC.String(ent.Name()))
	}
	return buildWasmList(ctx, mod, elems)
}

func (s *hostState) hostSysMkdir(_ context.Context, mod api.Module, dirPtr, dirLen uint32) {
	dirStr := readWasmString(mod, dirPtr, dirLen)
	if strings.TrimSpace(dirStr) == "" {
		panicRuntimeError("system:mkdir requires a non-empty path")
	}
	if err := s.policy.checkPath("fs-write", dirStr); err != nil {
		s.panicHost(err.Error())
		return
	}
	if err := os.MkdirAll(dirStr, 0o755); err != nil {
		panicRuntimeError(fmt.Sprintf("system:mkdir failed for %q: %v", dirStr, err))
	}
}

func (s *hostState) hostSysMove(_ context.Context, mod api.Module, srcPtr, srcLen, dstPtr, dstLen uint32) {
	src := readWasmString(mod, srcPtr, srcLen)
	dst := readWasmString(mod, dstPtr, dstLen)
	if strings.TrimSpace(src) == "" || strings.TrimSpace(dst) == "" {
		panicRuntimeError("system:move requires non-empty paths")
	}
	if err := s.policy.checkPath("fs-read", src); err != nil {
		s.panicHost(err.Error())
		return
	}
	if err := s.policy.checkPath("fs-write", src); err != nil {
		s.panicHost(err.Error())
		return
	}
	if err := s.policy.checkPath("fs-write", dst); err != nil {
		s.panicHost(err.Error())
		return
	}
	if err := os.Rename(src, dst); err != nil {
		panicRuntimeError(fmt.Sprintf("system:move failed (%q -> %q): %v", src, dst, err))
	}
}

func (s *hostState) hostSysCopy(_ context.Context, mod api.Module, srcPtr, srcLen, dstPtr, dstLen uint32) {
	src := readWasmString(mod, srcPtr, srcLen)
	dst := readWasmString(mod, dstPtr, dstLen)
	if strings.TrimSpace(src) == "" || strings.TrimSpace(dst) == "" {
		panicRuntimeError("system:copy requires non-empty paths")
	}
	if err := s.policy.checkPath("fs-read", src); err != nil {
		s.panicHost(err.Error())
		return
	}
	if err := s.policy.checkPath("fs-write", dst); err != nil {
		s.panicHost(err.Error())
		return
	}
	in, err := os.Open(src)
	if err != nil {
		panicRuntimeError(fmt.Sprintf("system:copy failed to open %q: %v", src, err))
	}
	defer func() { _ = in.Close() }()
	info, err := in.Stat()
	if err != nil {
		panicRuntimeError(fmt.Sprintf("system:copy failed to stat %q: %v", src, err))
	}
	if info.IsDir() {
		panicRuntimeError(fmt.Sprintf("system:copy cannot copy directory %q", src))
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		panicRuntimeError(fmt.Sprintf("system:copy failed to create %q: %v", dst, err))
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		panicRuntimeError(fmt.Sprintf("system:copy failed (%q -> %q): %v", src, dst, copyErr))
	}
	if closeErr != nil {
		panicRuntimeError(fmt.Sprintf("system:copy failed to close %q: %v", dst, closeErr))
	}
}

func (s *hostState) hostSysAppend(_ context.Context, mod api.Module, pathPtr, pathLen, contentPtr, contentLen uint32) {
	pathStr := readWasmString(mod, pathPtr, pathLen)
	content := readWasmString(mod, contentPtr, contentLen)
	if strings.TrimSpace(pathStr) == "" {
		panicRuntimeError("system:append_file requires a non-empty path")
	}
	if !utf8.ValidString(content) {
		panicRuntimeError("system:append_file content is not valid UTF-8")
	}
	if err := s.policy.checkPath("fs-write", pathStr); err != nil {
		s.panicHost(err.Error())
		return
	}
	f, err := os.OpenFile(pathStr, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		panicRuntimeError(fmt.Sprintf("system:append_file failed to open %q: %v", pathStr, err))
	}
	_, writeErr := f.WriteString(content)
	closeErr := f.Close()
	if writeErr != nil {
		panicRuntimeError(fmt.Sprintf("system:append_file failed for %q: %v", pathStr, writeErr))
	}
	if closeErr != nil {
		panicRuntimeError(fmt.Sprintf("system:append_file failed to close %q: %v", pathStr, closeErr))
	}
}

func (s *hostState) hostSysCwd(ctx context.Context, mod api.Module) uint64 {
	wd, err := os.Getwd()
	if err != nil {
		panicRuntimeError(fmt.Sprintf("system:cwd failed: %v", err))
	}
	return allocPackedText(ctx, mod, norm.NFC.String(wd))
}

func (s *hostState) hostSysSleep(ctx context.Context, ms float64) {
	if math.IsNaN(ms) || math.IsInf(ms, 0) || ms < 0 {
		panicRuntimeError(fmt.Sprintf("system:sleep requires a non-negative finite number of milliseconds, got %g", ms))
	}
	if ms == 0 {
		return
	}
	timer := time.NewTimer(time.Duration(ms * float64(time.Millisecond)))
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		panicRuntimeError("system:sleep cancelled")
	}
}
