package ease

import (
	"encoding/binary"
	"errors"
	"fmt"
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

func ensureWasmHostStub() ([]byte, error) {
	if len(embeddedWasmHost) > 0 {
		return embeddedWasmHost, nil
	}
	wasmHostStubOnce.Do(func() {
		repoRoot, err := findWasmHostRepoRoot()
		if err != nil {
			wasmHostStubErr = err
			return
		}
		ext := ""
		if runtime.GOOS == "windows" {
			ext = ".exe"
		}
		cachedPath := filepath.Join(os.TempDir(), fmt.Sprintf("ease-wasm-host-%s-%s-%s%s", Version, runtime.GOOS, runtime.GOARCH, ext))
		cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", cachedPath, "./cmd/ease-wasm-host")
		cmd.Dir = repoRoot
		if out, err := cmd.CombinedOutput(); err != nil {
			wasmHostStubErr = fmt.Errorf("build ease-wasm-host stub: %w\n%s", err, string(out))
			return
		}
		data, err := os.ReadFile(cachedPath)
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
// the full Ebitengine/interpreter runtime bundle.
func CanCompileToWasmExe(prog *Program) (bool, string) {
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
		for _, imp := range p.Imports {
			if !imp.IsFileImport {
				switch imp.Name {
				case "screen", "synth", "network":
					return false, fmt.Sprintf("uses %q module", imp.Name)
				}
			} else if imp.ModuleProg != nil {
				if ok, reason := checkProg(imp.ModuleProg); !ok {
					return false, reason
				}
			}
		}
		for _, fn := range p.Functions {
			if strings.HasPrefix(fn.ReturnType, "bag<") {
				return false, "uses 'bag' return type"
			}
		}

		reason := ""
		onStmt := func(st Stmt) {
			if reason != "" || st == nil {
				return
			}
			switch st.(type) {
			case *SpawnStmt:
				reason = "uses 'spawn' concurrency"
			case *TakeStmt:
				reason = "uses 'take' inbox concurrency"
			}
		}
		onExpr := func(e Expr) {
			if reason != "" || e == nil {
				return
			}
			switch ex := e.(type) {
			case *InboxExpr:
				reason = "uses 'inbox' concurrency"
			case *CallExpr:
				if ex.Module == "" && (ex.Callee == "put" || ex.Callee == "close") {
					reason = fmt.Sprintf("uses '%s' inbox operation", ex.Callee)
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
				case ex.TypeName == "json" || ex.TypeName == "csv":
					reason = fmt.Sprintf("uses 'as %s'", ex.TypeName)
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
