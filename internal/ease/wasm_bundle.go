package ease

import (
	"bytes"
	"compress/gzip"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const wasmExeMagic = "EASE_WASM_V1"

var (
	wasmHostStubOnce sync.Once
	wasmHostStubData []byte
	wasmHostStubErr  error
)

func findWasmHostRepoRoot() (string, error) {
	checkDir := func(start string) string {
		dir := start
		for {
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
				if _, err2 := os.Stat(filepath.Join(dir, "cmd", "ease-wasm-host", "main.go")); err2 == nil {
					return dir
				}
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				return ""
			}
			dir = parent
		}
	}
	if wd, err := os.Getwd(); err == nil {
		if root := checkDir(wd); root != "" {
			return root, nil
		}
	}
	if _, thisFile, _, ok := runtime.Caller(0); ok {
		if root := checkDir(filepath.Dir(thisFile)); root != "" {
			return root, nil
		}
	}
	return "", errors.New("could not locate Ease repository root containing cmd/ease-wasm-host")
}

func stripWasmExeTrailer(data []byte) []byte {
	trailerSize := 8 + len(wasmExeMagic)
	if len(data) < trailerSize {
		return data
	}
	magicStart := len(data) - len(wasmExeMagic)
	if string(data[magicStart:]) != wasmExeMagic {
		return data
	}
	lenStart := magicStart - 8
	wasmLen := binary.LittleEndian.Uint64(data[lenStart:magicStart])
	if wasmLen <= uint64(lenStart) {
		return data[:lenStart-int(wasmLen)]
	}
	return data
}

func gunzipBytes(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty gzip input")
	}
	gr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer func() { _ = gr.Close() }()
	return io.ReadAll(gr)
}

func ensureWasmHostStub() ([]byte, error) {
	wasmHostStubOnce.Do(func() {
		if len(embeddedWasmHost) > 0 {
			data, err := gunzipBytes(embeddedWasmHost)
			if err != nil {
				wasmHostStubErr = fmt.Errorf("decompress embedded ease-wasm-host stub: %w", err)
				return
			}
			wasmHostStubData = data
			return
		}
		repoRoot, err := findWasmHostRepoRoot()
		if err != nil {
			wasmHostStubErr = err
			return
		}
		ext := ""
		if runtime.GOOS == "windows" {
			ext = ".exe"
		}
		tmpDir, err := os.MkdirTemp("", "ease-wasm-host-*")
		if err != nil {
			wasmHostStubErr = fmt.Errorf("create temp dir for ease-wasm-host stub: %w", err)
			return
		}
		defer func() { _ = os.RemoveAll(tmpDir) }()
		stubPath := filepath.Join(tmpDir, "ease-wasm-host"+ext)
		cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", stubPath, "./cmd/ease-wasm-host")
		cmd.Dir = repoRoot
		if out, buildErr := cmd.CombinedOutput(); buildErr != nil {
			wasmHostStubErr = fmt.Errorf("build ease-wasm-host stub: %w\n%s", buildErr, string(out))
			return
		}
		data, err := os.ReadFile(stubPath)
		if err != nil {
			wasmHostStubErr = fmt.Errorf("read built ease-wasm-host stub: %w", err)
			return
		}
		wasmHostStubData = data
	})
	if wasmHostStubErr != nil {
		return nil, wasmHostStubErr
	}
	if len(wasmHostStubData) == 0 {
		return nil, errors.New("ease-wasm-host stub is empty")
	}
	return wasmHostStubData, nil
}

// CanCompileToWasmExe reports whether `prog` (including transitive file imports)
// can be compiled into a lightweight Wasm+wazero executable instead of requiring
// the full interpreter runtime bundle.
func CanCompileToWasmExe(prog *Program) (bool, string) {
	return canCompileToWasmExe(prog, false)
}

func canCompileToWasmExe(prog *Program, allowNonWinMedia bool) (bool, string) {
	if prog == nil {
		return false, "nil program"
	}
	visited := make(map[*Program]bool)
	var checkProg func(p *Program) (bool, string)
	checkProg = func(p *Program) (bool, string) {
		if p == nil || visited[p] {
			return true, ""
		}
		visited[p] = true

		usesScreen := false
		for _, imp := range p.Imports {
			if !imp.IsFileImport {
				switch imp.Name {
				case "network":
					return false, fmt.Sprintf("uses %q module", imp.Name)
				case "screen", "synth":
					if !allowNonWinMedia && runtime.GOOS != "windows" {
						return false, fmt.Sprintf("uses %q module (not yet supported in wasm-host on %s)", imp.Name, runtime.GOOS)
					}
					if imp.Name == "screen" {
						usesScreen = true
					}
				}
			} else if imp.ModuleProg != nil {
				if ok, reason := checkProg(imp.ModuleProg); !ok {
					return false, reason
				}
			}
		}
		recordNames := make(map[string]bool, len(p.Defs))
		for _, def := range p.Defs {
			if len(def.Fields) > 0 {
				recordNames[def.Name] = true
			}
		}
		for _, fn := range p.Functions {
			if strings.HasPrefix(fn.ReturnType, "bag<") {
				return false, "uses 'bag' return type"
			}
		}

		// Pre-scan for the Wasm-supported `screen:open` + `inbox of screen.Event` pattern
		// and for user-record casts (e.g. `(raw as json) as DeployConfig`).
		hasScreenOpen := false
		hasScreenEventInbox := false
		hasUserRecordCast := false
		scanExpr := func(e Expr) {
			if e == nil {
				return
			}
			switch ex := e.(type) {
			case *CallExpr:
				if ex.Module == "screen" && ex.Callee == "open" {
					hasScreenOpen = true
				}
			case *InboxExpr:
				if ex.ElemType == "screen.Event" {
					hasScreenEventInbox = true
				}
			case *CastExpr:
				if ex.TypeName != "" && recordNames[ex.TypeName] {
					hasUserRecordCast = true
				}
			}
		}
		walkStmtsAndExprs(p.Body, nil, scanExpr)
		for _, fn := range p.Functions {
			walkStmtsAndExprs(fn.Body, nil, scanExpr)
		}
		hasScreenEventLoop := usesScreen && hasScreenOpen && hasScreenEventInbox

		reason := ""
		onStmt := func(st Stmt) {
			if reason != "" || st == nil {
				return
			}
			switch s := st.(type) {
			case *SpawnStmt:
				if s.Call != nil && s.Call.Module == "synth" && s.Call.Callee == "play" {
					return
				}
				if hasScreenEventLoop && s.Call != nil && s.Call.Module == "" {
					return
				}
				reason = "uses 'spawn' concurrency"
			}
		}
		onExpr := func(e Expr) {
			if reason != "" || e == nil {
				return
			}
			switch ex := e.(type) {
			case *TakeExpr:
				if hasScreenEventLoop {
					return
				}
				reason = "uses 'take' inbox concurrency"
			case *InboxExpr:
				if ex.ElemType == "screen.Event" && hasScreenEventLoop {
					return
				}
				reason = "uses 'inbox' concurrency"
			case *CallExpr:
				if ex.Module == "" && ex.Callee == "put" {
					reason = "uses 'put' inbox operation"
				} else if ex.Module == "" && ex.Callee == "close" {
					if hasScreenEventLoop {
						return
					}
					reason = "uses 'close' inbox operation"
				}
			case *SequenceExpr:
				if ex.ContainerKind() == "bag" {
					reason = "uses 'bag' container"
				}
			case *TypedSequenceExpr:
				if ex.ContainerKind() == "bag" {
					reason = "uses 'bag' container"
				}
			case *CastExpr:
				switch {
				case ex.TypeName == "bag":
					reason = "uses 'as bag'"
				case ex.TypeName == "csv":
					reason = "uses 'as csv'"
				case ex.TypeName == "json":
					if usesScreen && !hasUserRecordCast {
						return
					}
					reason = "uses 'as json'"
				case ex.MapKeyType != "":
					reason = "uses 'as map'"
				}
			}
		}
		walkStmtsAndExprs(p.Body, onStmt, onExpr)
		for _, fn := range p.Functions {
			if reason != "" {
				break
			}
			walkStmtsAndExprs(fn.Body, onStmt, onExpr)
		}
		if reason != "" {
			return false, reason
		}
		return true, ""
	}
	return checkProg(prog)
}

func programUsesScreen(source, sourcePath string) bool {
	var (
		prog *Program
		err  error
	)
	if sourcePath != "" {
		prog, err = ParseProgramFromFile(source, sourcePath)
	} else {
		prog, err = ParseProgram(source)
	}
	if err != nil {
		return false
	}
	return progUsesScreenParsed(prog)
}

func progUsesScreenParsed(prog *Program) bool {
	if prog == nil {
		return false
	}
	visited := make(map[*Program]bool)
	var walk func(p *Program) bool
	walk = func(p *Program) bool {
		if p == nil || visited[p] {
			return false
		}
		visited[p] = true
		for _, imp := range p.Imports {
			if !imp.IsFileImport && imp.Name == "screen" {
				return true
			}
			if imp.IsFileImport && walk(imp.ModuleProg) {
				return true
			}
		}
		return false
	}
	return walk(prog)
}

func patchPESubsystemToGUI(peBytes []byte) error {
	pf, err := pe.NewFile(bytes.NewReader(peBytes))
	if err != nil {
		return err
	}
	defer func() { _ = pf.Close() }()

	var curSub uint16
	switch oh := pf.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		curSub = oh.Subsystem
	case *pe.OptionalHeader32:
		curSub = oh.Subsystem
	default:
		return errors.New("unsupported PE optional header")
	}
	if curSub == pe.IMAGE_SUBSYSTEM_WINDOWS_GUI {
		return nil
	}
	if len(peBytes) < 0x40 {
		return errors.New("PE file too small")
	}
	peOff := int(binary.LittleEndian.Uint32(peBytes[0x3C:0x40]))
	subOff := peOff + 4 + 20 + 68
	if subOff+2 > len(peBytes) || string(peBytes[peOff:peOff+4]) != "PE\x00\x00" {
		return errors.New("invalid PE header offset")
	}
	if binary.LittleEndian.Uint16(peBytes[subOff:subOff+2]) != curSub {
		return errors.New("PE subsystem offset mismatch")
	}
	binary.LittleEndian.PutUint16(peBytes[subOff:subOff+2], pe.IMAGE_SUBSYSTEM_WINDOWS_GUI)
	return nil
}

// BuildWasmExeFromFile compiles an Ease program to Wasm 1.0 and packages it
// with the minimal wazero host stub into a self-contained native executable.
func BuildWasmExeFromFile(source, sourcePath, outExePath string) error {
	wasmBytes, err := CompileProgramToWasmForHost(source, sourcePath)
	if err != nil {
		return err
	}
	stub, err := ensureWasmHostStub()
	if err != nil {
		return err
	}
	baseStub := stripWasmExeTrailer(stub)
	if len(baseStub) == 0 {
		return errors.New("wasm host stub is empty")
	}
	if runtime.GOOS == "windows" && programUsesScreen(source, sourcePath) {
		patched := make([]byte, len(baseStub))
		copy(patched, baseStub)
		if err := patchPESubsystemToGUI(patched); err != nil {
			return fmt.Errorf("patch PE subsystem to GUI: %w", err)
		}
		baseStub = patched
	}

	if err := os.MkdirAll(filepath.Dir(outExePath), 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	var lenBuf [8]byte
	binary.LittleEndian.PutUint64(lenBuf[:], uint64(len(wasmBytes)))

	out := make([]byte, 0, len(baseStub)+len(wasmBytes)+len(lenBuf)+len(wasmExeMagic))
	out = append(out, baseStub...)
	out = append(out, wasmBytes...)
	out = append(out, lenBuf[:]...)
	out = append(out, wasmExeMagic...)

	if err := os.WriteFile(outExePath, out, 0o755); err != nil {
		return fmt.Errorf("write standalone wasm executable %q: %w", outExePath, err)
	}
	return nil
}
