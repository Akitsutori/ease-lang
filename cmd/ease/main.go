package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"ease-lang/internal/desktop"
	"ease-lang/internal/ease"
)

func main() {
	runtime.LockOSThread()

	mainWorkCh := make(chan func())
	exitCh := make(chan int, 1)
	ease.MainThreadDispatch = func(fn func()) {
		mainWorkCh <- fn
	}

	go func() {
		exitCh <- runCLI()
	}()

	for {
		select {
		case fn := <-mainWorkCh:
			if fn != nil {
				func() {
					defer func() {
						if r := recover(); r != nil {
							fmt.Fprintf(os.Stderr, "InternalError: unexpected panic on main thread: %v\n", r)
						}
					}()
					fn()
				}()
			}
		case code := <-exitCh:
			os.Exit(code)
		}
	}
}

func runCLI() (exitCode int) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "InternalError: unexpected panic: %v\n", r)
			exitCode = 1
		}
	}()
	// If this binary carries an embedded `.ease` program/bundle, run directly as a standalone app.
	if bundle, ok, err := ease.ReadEmbeddedBundle(""); err == nil && ok {
		return runEmbeddedBundle(bundle, os.Args[1:])
	}

	if len(os.Args) < 2 {
		printUsage()
		return 0
	}

	cmd := os.Args[1]
	switch cmd {
	case "run":
		return cmdRun(os.Args[2:])
	case "serve":
		return cmdServe(os.Args[2:])
	case "check":
		return cmdCheck(os.Args[2:])
	case "test":
		return cmdTest(os.Args[2:])
	case "build":
		return cmdBuild(os.Args[2:])
	case "preview":
		return cmdPreview(os.Args[2:])
	case "ast":
		return cmdAst(os.Args[2:])
	case "doc":
		return cmdDoc(os.Args[2:])
	case "tokens":
		return cmdTokens(os.Args[2:])
	case "repl":
		return cmdRepl()
	case "lsp":
		return cmdLsp()
	case "dap":
		return cmdDap()
	case "version", "--version", "-v":
		fmt.Printf("ease %s\n", ease.Version)
		return 0
	case "help", "--help", "-h":
		printUsage()
		return 0
	default:
		// Convenience: allow `ease.exe program.ease` directly.
		if strings.HasSuffix(cmd, ".ease") {
			return cmdRun(os.Args[1:])
		}
		fmt.Fprintf(os.Stderr, "Unknown command %q\n\n", cmd)
		printUsage()
		return 2
	}
}

func runEmbeddedBundle(bundle *ease.EmbeddedBundle, args []string) int {
	if len(bundle.Files) == 1 && !strings.Contains(bundle.Entry, "/") {
		src := bundle.Files[bundle.Entry]
		if _, err := ease.EvalProgramWithOptions(src, "", ease.EvalOptions{In: os.Stdin, Out: os.Stdout, Args: args, Env: os.Environ()}); err != nil {
			if exitErr, ok := errors.AsType[*ease.ExitError](err); ok {
				if exitErr.Message != "" {
					fmt.Fprintln(os.Stderr, exitErr.Message)
				}
				return exitErr.Code
			}
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}

	tmpDir, err := os.MkdirTemp("", "ease-app-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to unpack embedded bundle: %v\n", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	for relSlash, src := range bundle.Files {
		cleanRel := filepath.Clean(filepath.FromSlash(relSlash))
		if filepath.IsAbs(cleanRel) || strings.HasPrefix(cleanRel, "..") {
			fmt.Fprintf(os.Stderr, "Invalid embedded bundle path %q\n", relSlash)
			return 1
		}
		target := filepath.Join(tmpDir, cleanRel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to create embedded bundle directory: %v\n", err)
			return 1
		}
		if err := os.WriteFile(target, []byte(src), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to write embedded bundle file: %v\n", err)
			return 1
		}
	}

	entryFile := filepath.Join(tmpDir, filepath.FromSlash(bundle.Entry))
	entrySrc := bundle.Files[bundle.Entry]
	if _, err := ease.EvalProgramWithOptions(entrySrc, entryFile, ease.EvalOptions{In: os.Stdin, Out: os.Stdout, Args: args, Env: os.Environ()}); err != nil {
		if exitErr, ok := errors.AsType[*ease.ExitError](err); ok {
			if exitErr.Message != "" {
				fmt.Fprintln(os.Stderr, exitErr.Message)
			}
			return exitErr.Code
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

type jsonErrorInfo struct {
	Stage   string `json:"stage"`
	File    string `json:"file,omitempty"`
	Line    int    `json:"line"`
	Col     int    `json:"col"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

type jsonErrorResponse struct {
	OK    bool             `json:"ok"`
	File  string           `json:"file"`
	Error *jsonErrorInfo   `json:"error"`
	Steps []jsonStepResult `json:"steps,omitempty"`
}

type jsonCheckResult struct {
	OK         bool   `json:"ok"`
	File       string `json:"file"`
	Defs       int    `json:"defs"`
	Functions  int    `json:"functions"`
	TestBlocks int    `json:"test_blocks"`
}

type jsonTestFailure struct {
	Test         string            `json:"test"`
	Line         int               `json:"line"`
	ContextLines []int             `json:"context_lines,omitempty"`
	Vars         string            `json:"vars,omitempty"`
	Given        map[string]string `json:"given,omitempty"`
	CasesRun     int               `json:"cases_run,omitempty"`
	Message      string            `json:"message"`
	CauseFile    string            `json:"cause_file,omitempty"`
	CauseLine    int               `json:"cause_line,omitempty"`
}

type jsonTestResult struct {
	OK         bool              `json:"ok"`
	File       string            `json:"file"`
	Passed     int               `json:"passed"`
	Failed     int               `json:"failed"`
	Total      int               `json:"total"`
	TestBlocks int               `json:"test_blocks"`
	Failures   []jsonTestFailure `json:"failures"`
}

type jsonStepResult struct {
	Index      int    `json:"index"`
	Total      int    `json:"total"`
	Title      string `json:"title"`
	OK         bool   `json:"ok"`
	DurationMs int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
}

type jsonRunResult struct {
	OK    bool             `json:"ok"`
	File  string           `json:"file"`
	Steps []jsonStepResult `json:"steps,omitempty"`
}

func toJSONSteps(steps []ease.StepOutcome) []jsonStepResult {
	if len(steps) == 0 {
		return nil
	}
	out := make([]jsonStepResult, len(steps))
	for i, s := range steps {
		out[i] = jsonStepResult{
			Index:      s.Index,
			Total:      s.Total,
			Title:      s.Title,
			OK:         s.OK,
			DurationMs: s.DurationMs,
			Error:      s.Error,
		}
	}
	return out
}

func toJSONError(err error) *jsonErrorInfo {
	if err == nil {
		return nil
	}
	if ee, ok := errors.AsType[*ease.EaseError](err); ok {
		stage := ee.Stage
		if stage == "" {
			stage = "EaseError"
		}
		return &jsonErrorInfo{
			Stage:   stage,
			File:    ee.File,
			Line:    ee.Line,
			Col:     ee.Col,
			Message: ee.Message,
			Hint:    ee.Hint,
		}
	}
	return &jsonErrorInfo{
		Stage:   "IOError",
		Message: err.Error(),
	}
}

func writeJSON(out io.Writer, v any) {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func cmdCheck(args []string) int {
	return cmdCheckWithWriters(args, os.Stdout, os.Stderr)
}

func checkNonEmptySource(src string) error {
	tokens, err := ease.NewLexer(src).Tokenize()
	if err != nil {
		return err
	}
	for _, tok := range tokens {
		if tok.Type != ease.TOK_NEWLINE && tok.Type != ease.TOK_EOF {
			return nil
		}
	}
	return ease.NewEmptyFileError(src)
}

type checkArgs struct {
	file        string
	jsonMode    bool
	glbMode     bool
	top         int
	budget      desktop.GLBBudget
	comparePath string
	cmpBudget   desktop.GLBCompareBudget
}

func isCheckIntFlag(key string) bool {
	switch key {
	case "--max-tris", "-max-tris", "--max-meshes", "-max-meshes",
		"--max-materials", "-max-materials", "--top", "-top":
		return true
	}
	return false
}

func isCheckFloatFlag(key string) bool {
	switch key {
	case "--max-hausdorff-ratio", "--max-bbox-ratio", "--max-area-ratio", "--max-volume-ratio":
		return true
	}
	return false
}

func parseCheckIntFlag(key, raw string, ca *checkArgs, errOut io.Writer) bool {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		fmt.Fprintf(errOut, "check: invalid %s %q\n", key, raw)
		return false
	}
	switch key {
	case "--max-tris", "-max-tris":
		ca.budget.MaxTris = n
	case "--max-meshes", "-max-meshes":
		ca.budget.MaxMeshes = n
	case "--max-materials", "-max-materials":
		ca.budget.MaxMaterials = n
	case "--top", "-top":
		ca.top = n
	}
	return true
}

func parseCheckFloatFlag(key, raw string, ca *checkArgs, errOut io.Writer) bool {
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v < 0 {
		fmt.Fprintf(errOut, "check: invalid %s %q\n", key, raw)
		return false
	}
	switch key {
	case "--max-hausdorff-ratio":
		ca.cmpBudget.MaxHausdorffRatio = v
	case "--max-bbox-ratio":
		ca.cmpBudget.MaxBBoxDeltaRatio = v
	case "--max-area-ratio":
		ca.cmpBudget.MaxAreaDeltaRatio = v
	case "--max-volume-ratio":
		ca.cmpBudget.MaxVolDeltaRatio = v
	}
	return true
}

func takeFlagValue(args []string, idx *int, key, val string, hasEq bool, errOut io.Writer) (string, bool) {
	if hasEq {
		return val, true
	}
	if *idx+1 >= len(args) {
		fmt.Fprintf(errOut, "check: missing value after %s\n", key)
		return "", false
	}
	*idx++
	return args[*idx], true
}

func parseCheckArgs(args []string, errOut io.Writer) (checkArgs, int) {
	var ca checkArgs
	for i := 0; i < len(args); i++ {
		a := args[i]
		key, val, hasEq := splitFlagToken(a)
		if isCheckIntFlag(key) {
			v, ok := takeFlagValue(args, &i, key, val, hasEq, errOut)
			if !ok || !parseCheckIntFlag(key, v, &ca, errOut) {
				return ca, 2
			}
			continue
		}
		if isCheckFloatFlag(key) {
			v, ok := takeFlagValue(args, &i, key, val, hasEq, errOut)
			if !ok || !parseCheckFloatFlag(key, v, &ca, errOut) {
				return ca, 2
			}
			continue
		}
		switch key {
		case "--compare":
			v, ok := takeFlagValue(args, &i, key, val, hasEq, errOut)
			if !ok || strings.TrimSpace(v) == "" {
				return ca, 2
			}
			ca.comparePath = v
		case "--json":
			ca.jsonMode = true
		case "--glb", "-glb":
			ca.glbMode = true
		default:
			if ca.file == "" && !strings.HasPrefix(a, "-") {
				ca.file = a
			}
		}
	}
	if ca.file == "" {
		fmt.Fprintln(errOut, "Usage: ease check [--glb] <file.ease|file.glb> [--json] [--max-tris N] [--max-meshes N] [--max-materials N] [--top N] [--compare <ref.glb>] [--max-hausdorff-ratio R] [--max-bbox-ratio R] [--max-area-ratio R] [--max-volume-ratio R]")
		return ca, 2
	}
	return ca, 0
}

func applyGLBCompare(ca checkArgs, src []byte, rep *desktop.GLBReport) {
	if ca.comparePath == "" {
		return
	}
	refData, err := os.ReadFile(ca.comparePath)
	if err != nil {
		rep.Errors = append(rep.Errors, fmt.Sprintf("compare read %q: %v", ca.comparePath, err))
		rep.OK = false
		return
	}
	cmpRep, err := desktop.CompareGLB(refData, src, ca.cmpBudget)
	if err != nil {
		rep.Errors = append(rep.Errors, fmt.Sprintf("compare failed: %v", err))
		rep.OK = false
		return
	}
	rep.Compare = &cmpRep
	if !cmpRep.OK {
		rep.Errors = append(rep.Errors, cmpRep.Errors...)
		rep.OK = false
	}
}

func runCheckGLB(ca checkArgs, src []byte, out, errOut io.Writer) int {
	rep, inspectErr := desktop.InspectGLB(src)
	if inspectErr == nil {
		if ca.top > 0 {
			rep.TopGroups = rep.TopTriGroups(ca.top)
		}
		rep.ApplyBudget(ca.budget)
		applyGLBCompare(ca, src, &rep)
	}
	if ca.jsonMode {
		writeJSON(out, rep)
	} else if inspectErr != nil {
		fmt.Fprintf(errOut, "FAIL: %s: %v\n", ca.file, inspectErr)
	} else {
		status := "OK"
		if !rep.OK {
			status = "FAIL"
		}
		fmt.Fprintf(out, "%s: %s (%d nodes, %d meshes, %d tris, %d materials, %d images, badNormalDots=%d, zeroNormals=%d, bounds=[%.3f,%.3f,%.3f]..[%.3f,%.3f,%.3f])\n",
			status, ca.file, rep.Nodes, rep.Meshes, rep.Triangles, rep.Materials, rep.Images,
			rep.BadNormalDots, rep.ZeroLengthNormals,
			rep.MinPos[0], rep.MinPos[1], rep.MinPos[2],
			rep.MaxPos[0], rep.MaxPos[1], rep.MaxPos[2])
		if rep.Compare != nil {
			c := rep.Compare
			fmt.Fprintf(out, "  compare vs %s: tris=%d->%d (%.1f%%), hausdorff=%.4fm (%.3f%% diag), rms=%.4fm (%.3f%% diag), bbox=%.4fm (%.3f%% diag), areaDelta=%.2f%%, volDelta=%.2f%%, mats=%d->%d, imgs=%d->%d\n",
				ca.comparePath, c.RefTris, c.CandTris, c.TriRatio*100.0,
				c.HausdorffDist, c.HausdorffRatio*100.0,
				c.RMSDist, c.RMSRatio*100.0,
				c.BBoxDelta, c.BBoxDeltaRatio*100.0,
				c.AreaDeltaRatio*100.0, c.VolDeltaRatio*100.0,
				c.RefMaterials, c.CandMaterials, c.RefImages, c.CandImages)
		}
		if ca.top > 0 && len(rep.TopGroups) > 0 {
			fmt.Fprintf(out, "  top %d triangle groups:\n", len(rep.TopGroups))
			denom := float64(max(1, rep.Triangles))
			for _, g := range rep.TopGroups {
				fmt.Fprintf(out, "    %6d tris (%5.1f%%)  %2dx  %s\n", g.Triangles, float64(g.Triangles)*100.0/denom, g.Count, g.Key)
			}
		}
		for _, iss := range rep.MeshIssues {
			fmt.Fprintf(errOut, "  issue node=%q mesh=%d prim=%d tris=%d badNormalDots=%d zeroNormals=%d minDot=%.3f hasNormals=%v\n",
				iss.Node, iss.Mesh, iss.Primitive, iss.Triangles, iss.BadNormalDots, iss.ZeroLengthNormals, iss.MinNormalDot, iss.HasNormals)
		}
		for _, e := range rep.Errors {
			fmt.Fprintf(errOut, "  error: %s\n", e)
		}
	}
	if inspectErr != nil || !rep.OK {
		return 1
	}
	return 0
}

func cmdCheckWithWriters(args []string, out, errOut io.Writer) int {
	ca, code := parseCheckArgs(args, errOut)
	if code != 0 {
		return code
	}
	file, jsonMode, glbMode := ca.file, ca.jsonMode, ca.glbMode

	src, err := os.ReadFile(file)
	if err != nil {
		if jsonMode {
			writeJSON(out, jsonErrorResponse{OK: false, File: file, Error: toJSONError(err)})
		} else {
			fmt.Fprintf(errOut, "Cannot read %q: %v\n", file, err)
		}
		return 1
	}
	if glbMode || strings.EqualFold(filepath.Ext(file), ".glb") || (len(src) >= 4 && string(src[:4]) == "glTF") {
		return runCheckGLB(ca, src, out, errOut)
	}
	if emptyErr := checkNonEmptySource(string(src)); emptyErr != nil {
		if jsonMode {
			writeJSON(out, jsonErrorResponse{OK: false, File: file, Error: toJSONError(emptyErr)})
		} else {
			fmt.Fprintln(errOut, emptyErr)
		}
		return 1
	}

	prog, err := ease.ParseProgramFromFile(string(src), file)
	if err != nil {
		if jsonMode {
			writeJSON(out, jsonErrorResponse{OK: false, File: file, Error: toJSONError(err)})
		} else {
			fmt.Fprintln(errOut, err)
		}
		return 1
	}

	if jsonMode {
		writeJSON(out, jsonCheckResult{
			OK:         true,
			File:       file,
			Defs:       len(prog.Defs),
			Functions:  len(prog.Functions),
			TestBlocks: len(prog.Checks),
		})
	} else {
		fmt.Fprintf(out, "OK: %s (%d defs, %d functions, %d test blocks)\n",
			file, len(prog.Defs), len(prog.Functions), len(prog.Checks))
	}
	return 0
}

func cmdRun(args []string) int {
	return cmdRunWithWriters(args, os.Stdout, os.Stderr)
}

type runConfig struct {
	file           string
	ciMode         bool
	traceMode      bool
	jsonMode       bool
	headlessMode   bool
	debugEnabled   bool
	debugPort      int
	glbMaxError    float64
	glbMaxRelError float64
	glbThinRadius  float64
	glbSuffix      string
	progArgs       []string
}

func parseRunLODFlag(args []string, idx *int, cfg *runConfig, errOut io.Writer) (bool, int) {
	key, val, hasEq := splitFlagToken(args[*idx])
	switch key {
	case "--glb-max-error":
		v, ok := takeFlagValue(args, idx, key, val, hasEq, errOut)
		if !ok {
			return true, 2
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 {
			fmt.Fprintf(errOut, "Invalid --glb-max-error value %q (must be >= 0)\n", v)
			return true, 2
		}
		cfg.glbMaxError = f
		return true, 0
	case "--glb-max-rel-error":
		v, ok := takeFlagValue(args, idx, key, val, hasEq, errOut)
		if !ok {
			return true, 2
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 {
			fmt.Fprintf(errOut, "Invalid --glb-max-rel-error value %q (must be >= 0)\n", v)
			return true, 2
		}
		cfg.glbMaxRelError = f
		return true, 0
	case "--glb-thin-radius":
		v, ok := takeFlagValue(args, idx, key, val, hasEq, errOut)
		if !ok {
			return true, 2
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 {
			fmt.Fprintf(errOut, "Invalid --glb-thin-radius value %q (must be >= 0)\n", v)
			return true, 2
		}
		cfg.glbThinRadius = f
		return true, 0
	case "--glb-suffix":
		v, ok := takeFlagValue(args, idx, key, val, hasEq, errOut)
		if !ok {
			return true, 2
		}
		cfg.glbSuffix = v
		return true, 0
	}
	return false, 0
}

func parseRunArgs(args []string, errOut io.Writer) (runConfig, int) {
	cfg := runConfig{debugPort: 7889}
	afterDashDash := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if afterDashDash {
			cfg.progArgs = append(cfg.progArgs, a)
			continue
		}
		if a == "--" {
			afterDashDash = true
			continue
		}
		if matched, code := parseRunLODFlag(args, &i, &cfg, errOut); matched {
			if code != 0 {
				return cfg, code
			}
			continue
		}
		switch a {
		case "--ci":
			cfg.ciMode = true
		case "--headless":
			cfg.headlessMode = true
		case "--debug", "-d":
			cfg.debugEnabled = true
		case "--debug-port":
			if i+1 >= len(args) {
				fmt.Fprintln(errOut, "Missing value after --debug-port")
				return cfg, 2
			}
			i++
			dp, err := strconv.Atoi(args[i])
			if err != nil || dp < 0 || dp > 65535 {
				fmt.Fprintf(errOut, "Invalid --debug-port value %q (must be 0..65535)\n", args[i])
				return cfg, 2
			}
			cfg.debugEnabled = true
			cfg.debugPort = dp
		case "--trace":
			cfg.traceMode = true
		case "--json":
			cfg.jsonMode = true
		default:
			if after, ok := strings.CutPrefix(a, "--debug-port="); ok {
				dp, err := strconv.Atoi(after)
				if err != nil || dp < 0 || dp > 65535 {
					fmt.Fprintf(errOut, "Invalid --debug-port value %q (must be 0..65535)\n", after)
					return cfg, 2
				}
				cfg.debugEnabled = true
				cfg.debugPort = dp
			} else if cfg.file == "" && !strings.HasPrefix(a, "-") {
				cfg.file = a
			} else if cfg.file != "" {
				cfg.progArgs = append(cfg.progArgs, a)
			}
		}
	}
	if cfg.file == "" {
		fmt.Fprintln(errOut, "Usage: ease run <file.ease> [--json] [--ci] [--headless] [--debug] [--debug-port <n>] [--trace] [--glb-max-error <m>] [--glb-suffix <s>] [-- args...]")
		return cfg, 2
	}
	return cfg, 0
}

func tryRunWasmFastPath(src, file string, debugEnabled, traceMode, jsonMode, headlessMode bool, progArgs []string, glbOpts ease.GLBExportOptions, out, errOut io.Writer) (bool, int) {
	jitFrames := 0
	if rawJF := strings.TrimSpace(os.Getenv("EASE_RUN_HEADLESS_FRAMES")); rawJF != "" {
		if n, convErr := strconv.Atoi(rawJF); convErr == nil && n > 0 {
			jitFrames = n
		}
	}
	if headlessMode && jitFrames == 0 && (glbOpts.MaxError > 0 || glbOpts.MaxRelError > 0 || glbOpts.PathSuffix != "") {
		jitFrames = 1
	}
	if debugEnabled || traceMode || jsonMode || (headlessMode && jitFrames == 0) || len(progArgs) > 0 {
		return false, 0
	}
	handled, code, jitErr := ease.TryRunWasmGUIWithOptions(src, file, out, errOut, jitFrames, glbOpts)
	if handled && jitErr != nil {
		fmt.Fprintln(errOut, jitErr)
	}
	return handled, code
}

func cmdRunWithWriters(args []string, out, errOut io.Writer) int {
	policy, args := parseCapabilityFlags(args)
	cfg, code := parseRunArgs(args, errOut)
	if code != 0 {
		return code
	}
	file, ciMode, traceMode, jsonMode := cfg.file, cfg.ciMode, cfg.traceMode, cfg.jsonMode
	headlessMode, debugEnabled, debugPort, progArgs := cfg.headlessMode, cfg.debugEnabled, cfg.debugPort, cfg.progArgs

	src, err := os.ReadFile(file)
	if err != nil {
		if jsonMode {
			writeJSON(out, jsonErrorResponse{OK: false, File: file, Error: toJSONError(err)})
		} else {
			fmt.Fprintf(errOut, "Cannot read %q: %v\n", file, err)
		}
		return 1
	}
	if emptyErr := checkNonEmptySource(string(src)); emptyErr != nil {
		if jsonMode {
			writeJSON(out, jsonErrorResponse{OK: false, File: file, Error: toJSONError(emptyErr)})
		} else {
			fmt.Fprintln(errOut, emptyErr)
		}
		return 1
	}
	if ciMode {
		if code := executeChecksWithWriters(string(src), file, traceMode, false, jsonMode, out, errOut); code != 0 {
			return code
		}
		if !jsonMode {
			fmt.Fprintln(out, "---")
		}
	}
	var traceOut io.Writer
	if traceMode {
		traceOut = errOut
	}
	var runDbg *ease.RunDebugServer
	if debugEnabled {
		var dbgErr error
		runDbg, dbgErr = ease.StartRunDebugServer(file, debugPort, headlessMode || ciMode)
		if dbgErr != nil {
			if jsonMode {
				writeJSON(out, jsonErrorResponse{OK: false, File: file, Error: toJSONError(dbgErr)})
			} else {
				fmt.Fprintf(errOut, "Failed to start debug server: %v\n", dbgErr)
			}
			return 1
		}
		defer runDbg.Close()
		if !jsonMode {
			fmt.Fprintf(errOut, "debug socket: %s (loopback opt-in)\n", runDbg.Addr())
			fmt.Fprintf(errOut, "debug auth:   :auth %s\n", runDbg.Token())
		}
	}

	var stepResults []ease.StepOutcome
	var errEval error
	if ciMode {
		inR := io.Reader(strings.NewReader(""))
		if runDbg != nil {
			inR = runDbg.StdinReader()
		}
		_, errEval = ease.EvalProgramWithOptions(string(src), file, ease.EvalOptions{
			In:                 inR,
			Out:                out,
			Trace:              traceOut,
			Headless:           true,
			Args:               nil,
			RunDebug:           runDbg,
			SuppressStepOutput: jsonMode,
			StepResults:        &stepResults,
			Policy:             policy,
			GLBMaxError:        cfg.glbMaxError,
			GLBMaxRelError:     cfg.glbMaxRelError,
			GLBThinRadius:      cfg.glbThinRadius,
			GLBPathSuffix:      cfg.glbSuffix,
		})
	} else {
		glbOpts := ease.GLBExportOptions{
			MaxError:    cfg.glbMaxError,
			MaxRelError: cfg.glbMaxRelError,
			ThinRadius:  cfg.glbThinRadius,
			PathSuffix:  cfg.glbSuffix,
		}
		if handled, code := tryRunWasmFastPath(string(src), file, debugEnabled, traceMode, jsonMode, headlessMode, progArgs, glbOpts, out, errOut); handled {
			return code
		}
		inR := io.Reader(os.Stdin)
		if runDbg != nil {
			inR = runDbg.StdinReader()
		}
		_, errEval = ease.EvalProgramWithOptions(string(src), file, ease.EvalOptions{
			In:                 inR,
			Out:                out,
			Trace:              traceOut,
			Headless:           headlessMode,
			Args:               progArgs,
			Env:                os.Environ(),
			RunDebug:           runDbg,
			SuppressStepOutput: jsonMode,
			StepResults:        &stepResults,
			Policy:             policy,
			GLBMaxError:        cfg.glbMaxError,
			GLBMaxRelError:     cfg.glbMaxRelError,
			GLBThinRadius:      cfg.glbThinRadius,
			GLBPathSuffix:      cfg.glbSuffix,
		})
	}
	if errEval != nil {
		if exitErr, ok := errors.AsType[*ease.ExitError](errEval); ok {
			if jsonMode {
				if exitErr.Code == 0 {
					writeJSON(out, jsonRunResult{OK: true, File: file, Steps: toJSONSteps(stepResults)})
				} else {
					writeJSON(out, jsonErrorResponse{OK: false, File: file, Error: &jsonErrorInfo{Stage: "ExitError", Message: exitErr.Error()}, Steps: toJSONSteps(stepResults)})
				}
			} else if exitErr.Message != "" {
				fmt.Fprintln(errOut, exitErr.Message)
			}
			return exitErr.Code
		}
		if jsonMode {
			writeJSON(out, jsonErrorResponse{OK: false, File: file, Error: toJSONError(errEval), Steps: toJSONSteps(stepResults)})
		} else {
			fmt.Fprintln(errOut, errEval)
		}
		return 1
	}
	if jsonMode {
		writeJSON(out, jsonRunResult{OK: true, File: file, Steps: toJSONSteps(stepResults)})
	}
	return 0
}

func cmdServe(args []string) int {
	return cmdServeWithContext(context.Background(), args, os.Stdout, os.Stderr)
}

func cmdServeWithContext(parentCtx context.Context, args []string, out, errOut io.Writer) int {
	policy, args := parseCapabilityFlags(args)
	var file string
	portOverride := 0
	watchMode := false
	debugEnabled := false
	debugPort := 7888
	debugPortExplicit := false
	jsonMode := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--watch", "-w":
			watchMode = true
		case "--debug", "-d":
			debugEnabled = true
		case "--json":
			jsonMode = true
		case "--port", "-p":
			if i+1 >= len(args) {
				fmt.Fprintln(errOut, "Missing value after --port")
				return 2
			}
			i++
			p, err := strconv.Atoi(args[i])
			if err != nil || p <= 0 || p > 65535 {
				fmt.Fprintf(errOut, "Invalid --port value %q (must be 1..65535)\n", args[i])
				return 2
			}
			portOverride = p
		case "--debug-port":
			if i+1 >= len(args) {
				fmt.Fprintln(errOut, "Missing value after --debug-port")
				return 2
			}
			i++
			dp, err := strconv.Atoi(args[i])
			if err != nil || dp < 0 || dp > 65535 {
				fmt.Fprintf(errOut, "Invalid --debug-port value %q (must be 0..65535)\n", args[i])
				return 2
			}
			debugEnabled = true
			debugPort = dp
			debugPortExplicit = true
		default:
			if after, ok := strings.CutPrefix(arg, "--port="); ok {
				val := after
				p, err := strconv.Atoi(val)
				if err != nil || p <= 0 || p > 65535 {
					fmt.Fprintf(errOut, "Invalid --port value %q (must be 1..65535)\n", val)
					return 2
				}
				portOverride = p
			} else if after, ok := strings.CutPrefix(arg, "--debug-port="); ok {
				val := after
				dp, err := strconv.Atoi(val)
				if err != nil || dp < 0 || dp > 65535 {
					fmt.Fprintf(errOut, "Invalid --debug-port value %q (must be 0..65535)\n", val)
					return 2
				}
				debugEnabled = true
				debugPort = dp
				debugPortExplicit = true
			} else if strings.HasPrefix(arg, "-") {
				fmt.Fprintf(errOut, "Unknown flag %q\n", arg)
				return 2
			} else if file == "" {
				file = arg
			} else {
				fmt.Fprintf(errOut, "Unexpected extra argument %q\n", arg)
				return 2
			}
		}
	}

	if debugEnabled && !debugPortExplicit {
		debugPort = 7888
	}

	if file == "" {
		fmt.Fprintln(errOut, "Usage: ease serve <file.ease> [--port <n>] [--watch] [--debug] [--debug-port <n>] [--json]")
		return 2
	}

	svc, err := ease.StartService(ease.ServiceOptions{
		FilePath:     file,
		PortOverride: portOverride,
		Watch:        watchMode,
		DebugEnabled: debugEnabled,
		DebugPort:    debugPort,
		Policy:       policy,
		JSONLogs:     jsonMode,
		Out:          out,
		ErrOut:       errOut,
	})
	if err != nil {
		if jsonMode {
			writeJSON(out, jsonErrorResponse{OK: false, File: file, Error: toJSONError(err)})
		} else {
			fmt.Fprintln(errOut, err)
		}
		return 1
	}

	listeners := svc.Listeners()
	if jsonMode {
		writeJSON(out, map[string]any{
			"event":       "started",
			"file":        file,
			"listeners":   listeners,
			"workers":     svc.ActiveWorkers(),
			"watch":       watchMode,
			"debug_addr":  svc.DebugAddr(),
			"debug_token": svc.DebugToken(),
		})
	} else {
		fmt.Fprintf(out, "Serving %s (%d listener(s), %d worker(s))\n", file, len(listeners), svc.ActiveWorkers())
		for _, l := range listeners {
			fmt.Fprintf(out, "  listening (%s): %s\n", l.Kind, l.Addr)
		}
		if watchMode {
			fmt.Fprintln(out, "  hot-reload watch active (300ms)")
		}
		if addr := svc.DebugAddr(); addr != "" {
			fmt.Fprintf(out, "  debug socket: %s (loopback opt-in)\n", addr)
			fmt.Fprintf(out, "  debug auth:   :auth %s\n", svc.DebugToken())
		}
	}

	ctx, stop := signal.NotifyContext(parentCtx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	if jsonMode {
		writeJSON(out, map[string]any{"event": "stopping", "file": file})
	} else {
		fmt.Fprintln(out, "Shutting down service...")
	}
	_ = svc.ShutdownService(2 * time.Second)
	return 0
}

func cmdTest(args []string) int {
	return cmdTestWithWriters(args, os.Stdout, os.Stderr)
}

func cmdTestWithWriters(args []string, out, errOut io.Writer) int {
	file := ""
	traceMode := false
	verbose := false
	jsonMode := false
	for _, a := range args {
		switch a {
		case "--trace":
			traceMode = true
		case "--verbose", "-v":
			verbose = true
		case "--json":
			jsonMode = true
		default:
			if file == "" && !strings.HasPrefix(a, "-") {
				file = a
			}
		}
	}
	if file == "" {
		fmt.Fprintln(errOut, "Usage: ease test <file.ease> [--json] [--verbose] [--trace]")
		return 2
	}
	src, err := os.ReadFile(file)
	if err != nil {
		if jsonMode {
			writeJSON(out, jsonErrorResponse{OK: false, File: file, Error: toJSONError(err)})
		} else {
			fmt.Fprintf(errOut, "Cannot read %q: %v\n", file, err)
		}
		return 1
	}
	if emptyErr := checkNonEmptySource(string(src)); emptyErr != nil {
		if jsonMode {
			writeJSON(out, jsonErrorResponse{OK: false, File: file, Error: toJSONError(emptyErr)})
		} else {
			fmt.Fprintln(errOut, emptyErr)
		}
		return 1
	}
	return executeChecksWithWriters(string(src), file, traceMode, verbose, jsonMode, out, errOut)
}

func executeChecksWithWriters(source, label string, traceMode, verbose, jsonMode bool, out, errOut io.Writer) int {
	var report *ease.CheckReport
	var err error
	if traceMode {
		report, err = ease.RunChecksWithTraceFromFile(source, label, errOut)
	} else {
		report, err = ease.RunChecksFromFile(source, label)
	}
	if err != nil {
		if jsonMode {
			writeJSON(out, jsonErrorResponse{OK: false, File: label, Error: toJSONError(err)})
		} else {
			fmt.Fprintln(errOut, err)
		}
		return 1
	}
	if jsonMode {
		failures := make([]jsonTestFailure, 0, report.Failed)
		for _, r := range report.Results {
			if !r.Passed {
				failures = append(failures, jsonTestFailure{
					Test:         r.TestTitle,
					Line:         r.Line,
					ContextLines: r.ContextLines,
					Vars:         r.VarsDetail,
					Given:        r.Given,
					CasesRun:     r.CasesRun,
					Message:      r.Message,
					CauseFile:    r.CauseFile,
					CauseLine:    r.CauseLine,
				})
			}
		}
		writeJSON(out, jsonTestResult{
			OK:         report.Failed == 0,
			File:       label,
			Passed:     report.Passed,
			Failed:     report.Failed,
			Total:      report.Total,
			TestBlocks: report.TestBlocks,
			Failures:   failures,
		})
		if report.Failed > 0 {
			return 1
		}
		return 0
	}
	for _, r := range report.Results {
		if !r.Passed {
			fmt.Fprint(out, ease.FormatFailure(r, label, source))
		} else if verbose {
			fmt.Fprintf(out, "[PASS] (%s) %s\n", r.Scope, r.Message)
		}
	}
	fmt.Fprintf(out, "Summary: %d passed, %d failed (%d assertions in %d test blocks)\n", report.Passed, report.Failed, report.Total, report.TestBlocks)
	if report.Failed > 0 {
		return 1
	}
	return 0
}

func cmdBuild(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: ease build <file.ease> [--target web] [-o <out>]")
		return 2
	}
	inputFile := ""
	outFile := ""
	target := "exe"
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-o" && i+1 < len(args):
			outFile = args[i+1]
			i++
		case arg == "--target" && i+1 < len(args):
			target = args[i+1]
			i++
		case strings.HasPrefix(arg, "--target="):
			target = strings.TrimPrefix(arg, "--target=")
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(os.Stderr, "Unknown build flag %q\n", arg)
			return 2
		case inputFile == "":
			inputFile = arg
		default:
			fmt.Fprintf(os.Stderr, "Unexpected argument %q\n", arg)
			return 2
		}
	}
	if inputFile == "" {
		fmt.Fprintln(os.Stderr, "Usage: ease build <file.ease> [--target web] [-o <out>]")
		return 2
	}
	if target != "exe" && target != "web" {
		fmt.Fprintf(os.Stderr, "Unknown build target %q (expected 'web' or omit for standalone executable)\n", target)
		return 2
	}
	if outFile == "" {
		base := strings.TrimSuffix(filepath.Base(inputFile), filepath.Ext(inputFile))
		if target == "web" {
			outFile = base + "_web"
		} else if runtime.GOOS == "windows" {
			outFile = base + ".exe"
		} else {
			outFile = base
		}
	}

	src, err := os.ReadFile(inputFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Cannot read %q: %v\n", inputFile, err)
		return 1
	}
	if err = checkNonEmptySource(string(src)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if target == "web" {
		if err = ease.BuildWasmBundleFromFile(string(src), inputFile, outFile); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("Built browser bundle in %s (index.html, ease_host.js, app.wasm)\n", outFile)
		return 0
	}
	prog, err := ease.ParseProgramFromFile(string(src), inputFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ok, reason := ease.CanCompileToWasmExe(prog)
	if ok {
		buildErr := ease.BuildWasmExeFromFile(string(src), inputFile, outFile)
		if buildErr == nil {
			fmt.Printf("Built standalone executable (wazero host): %s\n", outFile)
			return 0
		}
		reason = fmt.Sprintf("wazero fallback: %v", buildErr)
		fmt.Fprintf(os.Stderr, "Note: wazero build fell back to full runtime (%v)\n", buildErr)
	}
	if err := ease.BuildStandaloneExeFromFile("", string(src), inputFile, outFile); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("Built standalone executable (full runtime, %s): %s\n", reason, outFile)
	return 0
}

func cmdAst(args []string) int {
	return cmdAstWithWriters(args, os.Stdout, os.Stderr)
}

func cmdAstWithWriters(args []string, out, errOut io.Writer) int {
	file := ""
	jsonMode := false
	for _, a := range args {
		switch a {
		case "--json":
			jsonMode = true
		default:
			if file == "" && !strings.HasPrefix(a, "-") {
				file = a
			}
		}
	}
	if file == "" {
		fmt.Fprintln(errOut, "Usage: ease ast <file.ease> [--json]")
		return 2
	}
	src, err := os.ReadFile(file)
	if err != nil {
		if jsonMode {
			writeJSON(out, jsonErrorResponse{OK: false, File: file, Error: toJSONError(err)})
		} else {
			fmt.Fprintf(errOut, "Cannot read %q: %v\n", file, err)
		}
		return 1
	}
	prog, err := ease.ParseProgramFromFile(string(src), file)
	if err != nil {
		if jsonMode {
			writeJSON(out, jsonErrorResponse{OK: false, File: file, Error: toJSONError(err)})
		} else {
			fmt.Fprintln(errOut, err)
		}
		return 1
	}
	if jsonMode {
		raw, mErr := json.MarshalIndent(prog, "", "  ")
		if mErr != nil {
			writeJSON(out, jsonErrorResponse{OK: false, File: file, Error: toJSONError(mErr)})
			return 1
		}
		fmt.Fprintln(out, string(raw))
		return 0
	}
	fmt.Fprintf(out, "Program AST (%d defs, %d functions, %d test blocks, %d top-level statements)\n",
		len(prog.Defs), len(prog.Functions), len(prog.Checks), len(prog.Body))
	for _, d := range prog.Defs {
		names := make([]string, len(d.Fields))
		for i, f := range d.Fields {
			names[i] = f.Name
		}
		fmt.Fprintf(out, "  - def %s (%s)\n", d.Name, strings.Join(names, ", "))
	}
	for _, fn := range prog.Functions {
		fmt.Fprintf(out, "  - to %s %s (body=%d stmts)\n",
			fn.Name, strings.Join(fn.Params, ", "), len(fn.Body))
	}
	for _, blk := range prog.Checks {
		fmt.Fprintf(out, "  - test %q (%d items)\n", blk.Title, len(blk.Body))
	}
	return 0
}

func cmdDoc(args []string) int {
	return cmdDocWithWriters(args, os.Stdout, os.Stderr)
}

func cmdDocWithWriters(args []string, out, errOut io.Writer) int {
	jsonMode := false
	var rest []string
	for _, a := range args {
		if a == "--json" {
			jsonMode = true
			continue
		}
		if strings.HasPrefix(a, "-") {
			fmt.Fprintf(errOut, "Unknown flag %q for 'ease doc'\n", a)
			return 2
		}
		rest = append(rest, a)
	}

	writeJSON := func(v any) int {
		data, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			fmt.Fprintf(errOut, "Failed to encode JSON: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintln(out, string(data))
		return 0
	}

	if len(rest) == 0 {
		summaries, err := ease.ListStdModuleSummaries()
		if err != nil {
			fmt.Fprintf(errOut, "DocError: %v\n", err)
			return 1
		}
		if jsonMode {
			return writeJSON(summaries)
		}
		_, _ = fmt.Fprint(out, ease.RenderDocModuleList(summaries))
		return 0
	}

	modName, symName := ease.ParseDocTarget(rest)
	var mod *ease.ModuleDoc
	var err error
	if ease.IsDocFilePath(modName) {
		mod, err = ease.LoadFileModuleDoc(modName)
	} else {
		mod, err = ease.LoadModuleDoc(modName)
	}
	if err != nil {
		fmt.Fprintf(errOut, "DocError: %v\n", err)
		return 1
	}
	if symName == "" {
		if jsonMode {
			return writeJSON(mod)
		}
		_, _ = fmt.Fprint(out, ease.RenderDocModule(mod))
		return 0
	}
	matches := ease.LookupDocSymbols(mod, symName)
	if len(matches) == 0 {
		fmt.Fprintf(errOut, "DocError: symbol %q not found in module %q\n", symName, modName)
		return 1
	}
	if jsonMode {
		return writeJSON(ease.DocLookupResult{
			Module:  mod.Name,
			Symbol:  symName,
			Matches: matches,
		})
	}
	_, _ = fmt.Fprint(out, ease.RenderDocSymbols(mod.Name, symName, matches))
	return 0
}

func cmdTokens(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: ease tokens <file.ease>")
		return 2
	}
	src, err := os.ReadFile(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "Cannot read %q: %v\n", args[0], err)
		return 1
	}
	tokens, err := ease.NewLexer(string(src)).Tokenize()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	for _, tok := range tokens {
		fmt.Printf("%3d:%-3d %-15s %q\n", tok.Line, tok.Col, tok.Type, tok.Lexeme)
	}
	return 0
}

func cmdRepl() int {
	return runRepl(os.Stdin, os.Stdout, os.Stderr)
}

func runRepl(in io.Reader, out, errOut io.Writer) int {
	fmt.Fprintf(out, "Ease %s REPL (type 'exit' to quit, ':reset' to cancel block)\n", ease.Version)
	scanner := bufio.NewScanner(in)
	prog := &ease.Program{}
	ev := ease.NewEvaluator("", prog, out)
	defer ev.Close()

	var declsSrc strings.Builder
	var pending strings.Builder

	for {
		if pending.Len() == 0 {
			fmt.Fprint(out, "ease> ")
		} else {
			fmt.Fprint(out, "...   ")
		}
		if !scanner.Scan() {
			break
		}
		rawLine := scanner.Text()
		trimmed := strings.TrimSpace(rawLine)
		if pending.Len() == 0 {
			if trimmed == "" {
				continue
			}
			if trimmed == "exit" || trimmed == "quit" {
				break
			}
		} else if trimmed == ":reset" {
			pending.Reset()
			continue
		}

		if pending.Len() > 0 {
			pending.WriteByte('\n')
		}
		pending.WriteString(rawLine)
		chunk := pending.String()

		func() {
			defer func() {
				if r := recover(); r != nil {
					fmt.Fprintf(errOut, "InternalError: unexpected panic: %v\n", r)
					pending.Reset()
				}
			}()
			preamble := ev.BuildReplPreamble(declsSrc.String())
			fullSrc := chunk
			if preamble != "" {
				fullSrc = preamble + "\n" + chunk
			}
			parsed, err := ease.ParseProgramForRepl(fullSrc)
			if err != nil {
				if ease.IsIncompleteBlockError(err) {
					return
				}
				fmt.Fprintln(errOut, err)
				pending.Reset()
				return
			}
			pending.Reset()

			preProg := &ease.Program{}
			if preamble != "" {
				if p, preErr := ease.ParseProgramForRepl(preamble); preErr == nil {
					preProg = p
				}
			}
			newBody := parsed.Body[len(preProg.Body):]
			preChecksLen := len(preProg.Checks)

			// The preamble stands in for earlier values with empty stubs, so only
			// this turn's statements may be evaluated.
			turn := *parsed
			turn.Body = newBody
			if err := ev.RegisterDeclarations(&turn); err != nil {
				fmt.Fprintln(errOut, err)
				return
			}
			addsDecls := len(parsed.Defs) > len(preProg.Defs) || len(parsed.Unions) > len(preProg.Unions) ||
				len(parsed.Functions) > len(preProg.Functions) || len(parsed.Imports) > len(preProg.Imports)
			if addsDecls && len(newBody) == 0 && len(parsed.Checks) == preChecksLen {
				if declsSrc.Len() > 0 {
					declsSrc.WriteByte('\n')
				}
				declsSrc.WriteString(chunk)
			}

			if len(newBody) > 0 {
				val, err := ev.ExecTopLevel(newBody)
				if err != nil {
					fmt.Fprintln(errOut, err)
					return
				}
				if val != nil {
					if _, isSay := newBody[len(newBody)-1].(*ease.SayStmt); !isSay {
						lastStmt := newBody[len(newBody)-1]
						line, col := lastStmt.Pos()
						if condErr := ease.CheckNotConditionValue(val, line, col, fullSrc); condErr != nil {
							fmt.Fprintln(errOut, condErr)
							return
						}
						fmt.Fprintln(out, ease.FormatValue(val))
					}
				}
			}

			if len(parsed.Checks) > preChecksLen {
				newChecks := parsed.Checks[preChecksLen:]
				report, err := ev.RunCheckBlocks(newChecks, fullSrc)
				if err != nil {
					fmt.Fprintln(errOut, err)
					return
				}
				for _, r := range report.Results {
					if !r.Passed {
						fmt.Fprint(out, ease.FormatFailure(r, "<repl>", fullSrc))
					}
				}
				fmt.Fprintf(out, "Summary: %d passed, %d failed (%d assertions in %d test blocks)\n",
					report.Passed, report.Failed, report.Total, report.TestBlocks)
			}
		}()
	}
	if err := scanner.Err(); err != nil {
		fmt.Fprintf(errOut, "read input error: %v\n", err)
		return 1
	}
	return 0
}

func cmdLsp() int {
	srv := ease.NewLSPServer(os.Stdin, os.Stdout)
	if err := srv.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "LSP server error: %v\n", err)
		return 1
	}
	return 0
}

func cmdDap() int {
	srv := ease.NewDAPServer(os.Stdin, os.Stdout)
	if err := srv.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "DAP server error: %v\n", err)
		return 1
	}
	return 0
}

func printUsage() {
	fmt.Println("Ease Programming Language CLI")
	fmt.Println("")
	fmt.Println("Usage:")
	fmt.Println("  ease <file.ease> [--json] [--ci] [--headless] [--debug] [--debug-port <n>] [--trace] [--sandbox] [--allow-*]")
	fmt.Println("                                                       Run an Ease program ('ease run <file.ease>' is also accepted)")
	fmt.Println("  ease serve <file.ease> [--port <n>] [--watch] [--debug] [--debug-port <n>] [--json]")
	fmt.Println("                                                       Run a persistent service with hot-reload and opt-in loopback debug port")
	fmt.Println("  ease check <file.ease> [--json]                      Parse and type-check without executing")
	fmt.Println("  ease test <file.ease> [--json] [--verbose] [--trace] Run all 'test' assertions")
	fmt.Println("  ease build <file.ease> [--target web] [-o <out>]")
	fmt.Println("                                                       Build a standalone executable (default) or browser bundle (--target web)")
	fmt.Println("  ease preview <file.ease> [-out <preview.png>] [-size <tile_px>] [-zoom <factor>]")
	fmt.Println("                                                       Render a headless 2x2 studio preview (Front/Right/Back/Iso) to PNG")
	fmt.Println("  ease ast <file.ease> [--json]                        Inspect parsed defs, functions, checks, and statements")
	fmt.Println("  ease doc [<module> [<symbol>]] [--json]              Inspect live API docs for standard modules")
	fmt.Println("  ease tokens <file.ease>                              Inspect lexer tokens with line/column positions")
	fmt.Println("  ease repl                                            Start interactive Ease REPL")
	fmt.Println("  ease lsp                                             Start Language Server (stdio JSON-RPC for editors)")
	fmt.Println("  ease dap                                             Start Debug Adapter (stdio DAP for editors)")
	fmt.Println("  ease version                                         Print Ease CLI version")
}
