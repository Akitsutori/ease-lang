package ease

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiagnoseSourceValidAndInvalid(t *testing.T) {
	valid := `
to greet name returns text
    -> "Hello {name}"
end

test
    expect greet "World" is "Hello World"
end
`
	if diags := DiagnoseSource(valid); len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for valid Ease code, got %+v", diags)
	}

	nestedTest := `
to greet name
    "Hello {name}"
test
    greet "World" is "Hello World"
end
`
	if diags := DiagnoseSource(nestedTest); len(diags) == 0 {
		t.Fatalf("expected diagnostic when 'to' is not closed with 'end' before 'test'")
	}

	invalid := `
to broken x
    say x
`
	diags := DiagnoseSource(invalid)
	if len(diags) == 0 {
		t.Fatalf("expected diagnostics for unclosed function, got 0")
	}
	if diags[0].Severity != 1 {
		t.Fatalf("expected error severity 1, got %d", diags[0].Severity)
	}
	if diags[0].Message == "" {
		t.Fatalf("expected non-empty diagnostic message")
	}
}

func TestDocumentSymbolsForSource(t *testing.T) {
	src := `
def Player
    name = "Hero"
    hp = 100
end

to heal amount returns number
    -> amount + 10
end
`
	syms := DocumentSymbolsForSource(src)
	if len(syms) != 2 {
		t.Fatalf("expected 2 top-level symbols, got %d", len(syms))
	}
	if syms[0].Name != "Player" || len(syms[0].Children) != 2 {
		t.Fatalf("expected Player def with 2 fields, got %+v", syms[0])
	}
	if syms[1].Name != "heal" {
		t.Fatalf("expected heal function symbol, got %+v", syms[1])
	}
}

func TestLSPServerRoundTrip(t *testing.T) {
	var inBuf bytes.Buffer
	writeFrame := func(payload any) {
		b, _ := json.Marshal(payload)
		fmt.Fprintf(&inBuf, "Content-Length: %d\r\n\r\n%s", len(b), b)
	}

	writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params":  map[string]any{},
	})
	writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"method":  "textDocument/didOpen",
		"params": map[string]any{
			"textDocument": map[string]any{
				"uri":  "file:///test.ease",
				"text": "to broken\n  say 1\n",
			},
		},
	})
	writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "shutdown",
	})
	writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"method":  "exit",
	})

	var outBuf bytes.Buffer
	srv := NewLSPServer(&inBuf, &outBuf)
	if err := srv.Run(); err != nil {
		t.Fatalf("LSPServer.Run() error: %v", err)
	}

	r := bufio.NewReader(&outBuf)
	// 1. initialize response
	initFrame, err := readLSPFrame(r)
	if err != nil {
		t.Fatalf("failed reading initialize response: %v", err)
	}
	if !strings.Contains(string(initFrame), "ease-lsp") {
		t.Fatalf("expected ease-lsp in initialize response, got %s", initFrame)
	}

	// 2. publishDiagnostics notification
	diagFrame, err := readLSPFrame(r)
	if err != nil {
		t.Fatalf("failed reading diagnostics notification: %v", err)
	}
	if !strings.Contains(string(diagFrame), "textDocument/publishDiagnostics") {
		t.Fatalf("expected publishDiagnostics, got %s", diagFrame)
	}
	if !strings.Contains(string(diagFrame), `"severity":1`) {
		t.Fatalf("expected error diagnostic, got %s", diagFrame)
	}

	// 3. shutdown response
	shutdownFrame, err := readLSPFrame(r)
	if err != nil {
		t.Fatalf("failed reading shutdown response: %v", err)
	}
	if !strings.Contains(string(shutdownFrame), `"id":2`) {
		t.Fatalf("expected shutdown response id 2, got %s", shutdownFrame)
	}
}

func TestLSPHandleMessagePanicRecovery(t *testing.T) {
	var inBuf bytes.Buffer
	writeFrame := func(payload any) {
		b, _ := json.Marshal(payload)
		fmt.Fprintf(&inBuf, "Content-Length: %d\r\n\r\n%s", len(b), b)
	}

	writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params":  map[string]any{},
	})
	writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "shutdown",
	})
	writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"method":  "exit",
	})

	var outBuf bytes.Buffer
	srv := NewLSPServer(&inBuf, &outBuf)

	// Simulate an unexpected panic inside handleMessage via a nil message.
	if exit := srv.handleMessage(nil); exit {
		t.Fatalf("expected recovered panic in handleMessage not to trigger server exit")
	}

	// Subsequent LSP requests on the same server instance must still succeed.
	if err := srv.Run(); err != nil {
		t.Fatalf("LSPServer.Run() after recovered panic failed: %v", err)
	}

	r := bufio.NewReader(&outBuf)
	initFrame, err := readLSPFrame(r)
	if err != nil {
		t.Fatalf("failed reading initialize response after recovery: %v", err)
	}
	if !strings.Contains(string(initFrame), "ease-lsp") {
		t.Fatalf("expected ease-lsp in initialize response, got %s", initFrame)
	}
}

func TestLSPRejectsOversizedContentLength(t *testing.T) {
	in := strings.NewReader("Content-Length: 3000000000\r\n\r\n")
	var out bytes.Buffer
	srv := NewLSPServer(in, &out)
	err := srv.Run()
	if err == nil || !strings.Contains(err.Error(), "exceeds limit") {
		t.Fatalf("expected error mentioning Content-Length limit, got: %v", err)
	}
}

func TestLSPUnicodeUTF16DiagnosticsAndSymbols(t *testing.T) {
	// Surrogate-pair emoji "👍" = 2 UTF-16 code units, 4 UTF-8 bytes, 1 rune.
	// Umlaut "ä" / "ö" = 1 UTF-16 code unit, 2 UTF-8 bytes, 1 rune.
	diagSrc := "to start\nmsg = \"👍\" as unknown_type\nend\n"
	diags := DiagnoseSource(diagSrc)
	if len(diags) == 0 {
		t.Fatalf("expected diagnostic for unknown_type")
	}
	// Line: `msg = "👍" as unknown_type`
	// Runes before `unknown_type`: m(0) s(1) g(2) ' '(3) =(4) ' '(5) "(6) 👍(7) "(8) ' '(9) a(10) s(11) ' '(12) u(13)
	// UTF-16 before `unknown_type`: 13 + 1 extra unit for 👍 = 14; `unknown_type` is 12 ASCII chars -> End = 26.
	if diags[0].Range.Start.Character != 14 || diags[0].Range.End.Character != 26 {
		t.Fatalf("expected UTF-16 diagnostic span [14, 26), got [%d, %d)",
			diags[0].Range.Start.Character, diags[0].Range.End.Character)
	}

	symSrc := "def größe\n    länge = 1\nend\nto prüfe ö returns number\n    -> ö\nend\n"
	syms := DocumentSymbolsForSource(symSrc)
	if len(syms) != 2 {
		t.Fatalf("expected 2 symbols, got %d", len(syms))
	}
	// `def größe`: "def " (4) + "größe" (5 UTF-16 units) = 9
	if syms[0].Name != "größe" || syms[0].Range.Start.Character != 0 || syms[0].Range.End.Character != 9 {
		t.Fatalf("unexpected UTF-16 range for def größe: %+v", syms[0].Range)
	}
	// `    länge = 1`: 4 spaces + "länge" (5 UTF-16 units) -> [4, 9)
	if len(syms[0].Children) != 1 || syms[0].Children[0].Range.Start.Character != 4 || syms[0].Children[0].Range.End.Character != 9 {
		t.Fatalf("unexpected UTF-16 range for field länge: %+v", syms[0].Children)
	}
	// `to prüfe ö`: "to " (3) + "prüfe" (5 UTF-16 units) = 8
	if syms[1].Name != "prüfe" || syms[1].Range.Start.Character != 0 || syms[1].Range.End.Character != 8 {
		t.Fatalf("unexpected UTF-16 range for to prüfe: %+v", syms[1].Range)
	}
}

func TestLSPFileURIToPath(t *testing.T) {
	if got, want := fileURIToPath("file:///d:/work/src/main.ease"), filepath.FromSlash("d:/work/src/main.ease"); got != want {
		t.Fatalf("fileURIToPath Windows URI: got %q, want %q", got, want)
	}
	if got, want := fileURIToPath("file:///tmp/my%20dir/main.ease"), filepath.FromSlash("/tmp/my dir/main.ease"); got != want {
		t.Fatalf("fileURIToPath POSIX URI: got %q, want %q", got, want)
	}
	if got := fileURIToPath("untitled:Untitled-1"); got != "" {
		t.Fatalf("expected empty path for non-file URI, got %q", got)
	}
	if got := fileURIToPath(""); got != "" {
		t.Fatalf("expected empty path for empty URI, got %q", got)
	}
}

func TestLSPDiagnoseRelativeModuleImportInSubdir(t *testing.T) {
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	billingPath := filepath.Join(srcDir, "billing.ease")
	billingSrc := "def invoice\n  net = 0\nend\nto total inv returns number\n  -> inv.net * 1.19\nend\n"
	if err := os.WriteFile(billingPath, []byte(billingSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(srcDir, "main.ease")
	mainSrc := "import \"./billing.ease\" as billing\n\ndef order\n  id = 1\nend\n\nto start\n  inv = billing.invoice with net = 100\n  say billing:total inv\nend\nstart\n"
	if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	slash := filepath.ToSlash(mainPath)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	uri := "file://" + slash

	diags := DiagnoseSourceForURI(uri, mainSrc)
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for valid relative module import, got: %+v", diags)
	}
	syms := DocumentSymbolsForURI(uri, mainSrc)
	if len(syms) != 3 || syms[0].Name != "billing" || syms[0].Kind != 2 || syms[1].Name != "order" || syms[1].Kind != 23 || syms[2].Name != "start" {
		t.Fatalf("expected [billing (Module), order (Struct), start (Function)], got: %+v", syms)
	}
	items := CompletionItemsForURI(uri, mainSrc)
	if len(items) == 0 {
		t.Fatalf("expected non-empty completion items")
	}
}

func TestLSPDiagnoseStdSynthModule(t *testing.T) {
	validSrc := `import synth

to start
    mel = synth.melody with
        notes  = split "E4/8 G4/8 C5/4 REST/8 B4/8 C5/2" " "
        bpm    = 160
        wave   = "square"
        repeat = "once"
    end

    synth:play mel
    spawn synth:play mel
end
start
`
	if diags := DiagnoseSource(validSrc); len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for valid synth usage, got: %+v", diags)
	}

	badWaveSrc := `import synth
to start
    w = "sine" as synth.wave_kind or "sawtooth"
    say w
end
`
	if diags := DiagnoseSource(badWaveSrc); len(diags) == 0 || !strings.Contains(diags[0].Message, `"sawtooth" is not a valid value`) {
		t.Fatalf("expected diagnostic for invalid synth.wave_kind fallback, got: %+v", diags)
	}

	voidAssignSrc := `import synth
to start
    m = synth.melody with notes = (sequence "C4/4"), wave = "triangle", repeat = "once"
    x = synth:play m
    say x
end
`
	diags := DiagnoseSource(voidAssignSrc)
	if len(diags) == 0 || !strings.Contains(diags[0].Message, "does not return a value") {
		t.Fatalf("expected void assignment diagnostic for synth:play, got: %+v", diags)
	}
}

func TestDocumentSymbolsImportsConstsAndFilter(t *testing.T) {
	dir := t.TempDir()
	helperPath := filepath.Join(dir, "helper.ease")
	if err := os.WriteFile(helperPath, []byte("def Remote\n    id = 0\nend\nto ping returns text\n    -> \"pong\"\nend\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(dir, "main.ease")
	mainSrc := `import "./helper.ease" as h
import system

def max_items = 10

def Local
    title = ""
end

def Status = "ok" | "err"

to run returns text
    -> "ok"
end
`
	mainURI := pathToFileURI(mainPath)
	syms := DocumentSymbolsForURI(mainURI, mainSrc)
	kinds := make(map[string]int)
	for _, sym := range syms {
		kinds[sym.Name] = sym.Kind
	}
	if kinds["h"] != 2 || kinds["system"] != 2 {
		t.Fatalf("expected Module (Kind 2) symbols for imports, got: %+v", kinds)
	}
	if kinds["max_items"] != 14 {
		t.Fatalf("expected Constant (Kind 14) for max_items, got: %+v", kinds)
	}
	if kinds["Local"] != 23 || kinds["Status"] != 10 || kinds["run"] != 12 {
		t.Fatalf("expected Local(23), Status(10), run(12), got: %+v", kinds)
	}
	if _, leaked := kinds["Remote"]; leaked {
		t.Fatalf("did not expect imported Remote def in DocumentSymbolsForURI, got: %+v", kinds)
	}
}

func TestLSPDefinitionLocalCrossFileAndFields(t *testing.T) {
	dir := t.TempDir()
	helperPath := filepath.Join(dir, "helper.ease")
	helperSrc := `def User
    name = "Ada"
    role = "admin"
end

to greet u returns text
    -> "Hi {u.name}"
end
`
	if err := os.WriteFile(helperPath, []byte(helperSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(dir, "main.ease")
	mainSrc := `import "./helper.ease" as h

def Local
    label = "äöü"
end

to shadow x returns number
    -> x + 1
end

to start
    u = h.User with name = "Grace"
    say u.name
    say h:greet u
    say shadow 5
    loc = Local with label = "ok"
    say loc.label
end
start
`
	s := NewLSPServer(nil, nil)
	mainURI := pathToFileURI(mainPath)
	helperURI := pathToFileURI(helperPath)
	s.setDoc(mainURI, mainSrc)
	s.setDoc(helperURI, helperSrc)

	// 1. Click on `h:greet` -> jumps to `to greet` in helper.ease (line 5, 0-based).
	locs := s.definitionForURI(mainURI, LSPPosition{Line: 13, Character: 11})
	if len(locs) != 1 || !pathsEqual(fileURIToPath(locs[0].URI), helperPath) || locs[0].Range.Start.Line != 5 {
		t.Fatalf("expected cross-file def for h:greet at helper.ease:5, got: %+v", locs)
	}

	// 2. Click on `u.name` -> jumps to `name = "Ada"` in helper.ease (line 1, 0-based).
	fieldLocs := s.definitionForURI(mainURI, LSPPosition{Line: 12, Character: 11})
	if len(fieldLocs) != 1 || !pathsEqual(fileURIToPath(fieldLocs[0].URI), helperPath) || fieldLocs[0].Range.Start.Line != 1 {
		t.Fatalf("expected field def for u.name at helper.ease:1, got: %+v", fieldLocs)
	}

	// 3. Click on `name` inside `h.User with name = "Grace"` -> jumps to `name` in helper.ease (line 1).
	withLocs := s.definitionForURI(mainURI, LSPPosition{Line: 11, Character: 21})
	if len(withLocs) != 1 || !pathsEqual(fileURIToPath(withLocs[0].URI), helperPath) || withLocs[0].Range.Start.Line != 1 {
		t.Fatalf("expected field def for with name at helper.ease:1, got: %+v", withLocs)
	}

	// 4. Click on `"./helper.ease"` import string -> jumps to helper.ease line 0.
	impLocs := s.definitionForURI(mainURI, LSPPosition{Line: 0, Character: 10})
	if len(impLocs) != 1 || !pathsEqual(fileURIToPath(impLocs[0].URI), helperPath) || impLocs[0].Range.Start.Line != 0 {
		t.Fatalf("expected import path def at helper.ease:0, got: %+v", impLocs)
	}

	// 5. Parameter `x` inside `to shadow x returns number` jumps to `to shadow x returns number` (line 6).
	paramLocs := s.definitionForURI(mainURI, LSPPosition{Line: 7, Character: 7})
	if len(paramLocs) != 1 || paramLocs[0].Range.Start.Line != 6 {
		t.Fatalf("expected param x def at line 6, got: %+v", paramLocs)
	}

	// 6. Click on `loc.label` -> jumps to `label` in Local (line 3).
	localFieldLocs := s.definitionForURI(mainURI, LSPPosition{Line: 16, Character: 12})
	if len(localFieldLocs) != 1 || localFieldLocs[0].Range.Start.Line != 3 {
		t.Fatalf("expected local field def at line 3, got: %+v", localFieldLocs)
	}
}

func TestLSPHoverAndReferences(t *testing.T) {
	dir := t.TempDir()
	modPath := filepath.Join(dir, "math_mod.ease")
	modSrc := `def Point
    x = 0
end

to double n returns number
    -> n * 2
end

to log_msg msg
    say msg
end
`
	if err := os.WriteFile(modPath, []byte(modSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	appPath := filepath.Join(dir, "app.ease")
	appSrc := `import "./math_mod.ease" as m
import system

to start
    p = m.Point with x = 3
    v = m:double p.x
    say v
    say size system.arguments
end
start
`
	s := NewLSPServer(nil, nil)
	modURI := pathToFileURI(modPath)
	appURI := pathToFileURI(appPath)
	s.setDoc(modURI, modSrc)
	s.setDoc(appURI, appSrc)

	// Hover on `m:double` -> shows `to m:double n` and `returns value`.
	hDouble := s.hoverForURI(appURI, LSPPosition{Line: 5, Character: 11})
	if hDouble == nil || !strings.Contains(hDouble.Contents.Value, "to m:double n") || !strings.Contains(hDouble.Contents.Value, "returns number") {
		t.Fatalf("unexpected hover for m:double: %+v", hDouble)
	}

	// Hover on `log_msg` -> shows `void procedure`.
	hVoid := s.hoverForURI(modURI, LSPPosition{Line: 8, Character: 4})
	if hVoid == nil || !strings.Contains(hVoid.Contents.Value, "void procedure") {
		t.Fatalf("unexpected hover for void function: %+v", hVoid)
	}

	// Hover on built-in `size` and module `system`.
	hCount := s.hoverForURI(appURI, LSPPosition{Line: 7, Character: 9})
	if hCount == nil || !strings.Contains(hCount.Contents.Value, "size <container_or_text>") {
		t.Fatalf("unexpected hover for builtin size: %+v", hCount)
	}
	hSys := s.hoverForURI(appURI, LSPPosition{Line: 7, Character: 15})
	if hSys == nil || !strings.Contains(hSys.Contents.Value, "Filesystem I/O, CLI arguments") {
		t.Fatalf("unexpected hover for stdlib system: %+v", hSys)
	}

	// Cross-file references for `double`: declaration in math_mod.ease + call in app.ease.
	refsWithDecl := s.referencesForURI(appURI, LSPPosition{Line: 5, Character: 11}, true)
	if len(refsWithDecl) != 2 {
		t.Fatalf("expected 2 references for double (decl + call), got: %+v", refsWithDecl)
	}
	refsNoDecl := s.referencesForURI(appURI, LSPPosition{Line: 5, Character: 11}, false)
	if len(refsNoDecl) != 1 || !pathsEqual(fileURIToPath(refsNoDecl[0].URI), appPath) {
		t.Fatalf("expected 1 call-site reference for double in app.ease, got: %+v", refsNoDecl)
	}
}

func TestLSPLastGoodASTFallbackOnSyntaxError(t *testing.T) {
	s := NewLSPServer(nil, nil)
	uri := "file:///tmp/typing_test.ease"
	goodSrc := `def User
    name = "Ada"
end

to greet u returns text
    -> "Hi {u.name}"
end

to start
    u = User with name = "Grace"
    say greet u
end
start
`
	s.setDoc(uri, goodSrc)

	// Simulate user mid-line with a syntax error:
	brokenSrc := goodSrc + "\nsay (\n"
	s.setDoc(uri, brokenSrc)

	syms := s.documentSymbolsForURI(uri)
	if len(syms) == 0 {
		t.Fatalf("expected lastGoodAST fallback symbols during syntax error, got 0")
	}
	locs := s.definitionForURI(uri, LSPPosition{Line: 10, Character: 9})
	if len(locs) != 1 || locs[0].Range.Start.Line != 4 {
		t.Fatalf("expected lastGoodAST fallback definition for 'greet' at line 4, got: %+v", locs)
	}
	hov := s.hoverForURI(uri, LSPPosition{Line: 10, Character: 9})
	if hov == nil || !strings.Contains(hov.Contents.Value, "to greet u") {
		t.Fatalf("expected lastGoodAST fallback hover for 'greet', got: %+v", hov)
	}
	refs := s.referencesForURI(uri, LSPPosition{Line: 10, Character: 9}, true)
	if len(refs) != 2 {
		t.Fatalf("expected lastGoodAST fallback references for 'greet', got: %+v", refs)
	}
}

func TestLSPReturnTypeHoverDefAndInfer(t *testing.T) {
	src := `def block
    x = 0
end

to make_block v returns block
    -> block with x = v
end

to start
    b = make_block 5
    say b.x
end
start
`
	uri := "file:///ret.ease"
	// Hover on `make_block` call at line 9, col 9
	hov := HoverForURI(uri, src, LSPPosition{Line: 9, Character: 9})
	if hov == nil || !strings.Contains(hov.Contents.Value, "to make_block v returns block") {
		t.Fatalf("expected hover with 'returns block', got: %+v", hov)
	}
	// Go-to-Definition on `block` in `to make_block v returns block` (line 4, col 25)
	locs := DefinitionForURI(uri, src, LSPPosition{Line: 4, Character: 25})
	if len(locs) != 1 || locs[0].Range.Start.Line != 0 {
		t.Fatalf("expected definition jump to def block at line 0, got: %+v", locs)
	}
	// Go-to-Definition on `b.x` (line 10, col 10) relies on lspInferExprType(make_block 5) -> block
	fieldLocs := DefinitionForURI(uri, src, LSPPosition{Line: 10, Character: 10})
	if len(fieldLocs) != 1 || fieldLocs[0].Range.Start.Line != 1 {
		t.Fatalf("expected definition jump to block.x at line 1, got: %+v", fieldLocs)
	}
}

func TestLSPOrderIndependentDefConstant(t *testing.T) {
	src := `to get_val returns number
    -> (first catalog).x
end

def item
    x = 0
end

def catalog = sequence of item with
    x = 42
end
`
	uri := "file:///const.ease"
	locs := DefinitionForURI(uri, src, LSPPosition{Line: 1, Character: 17})
	if len(locs) != 1 || locs[0].Range.Start.Line != 8 {
		t.Fatalf("expected definition jump to def catalog at line 8, got: %+v", locs)
	}
}

func TestLSPListProjectionItFieldDefinition(t *testing.T) {
	src := `def user
    name = ""
end

to start
    users = sequence of user
    names = loop over users -> it.name
    say size names
end
start
`
	uri := "file:///proj.ease"
	// Cursor on `name` in `loop over users -> it.name` (line 6, col 37)
	locs := DefinitionForURI(uri, src, LSPPosition{Line: 6, Character: 37})
	if len(locs) != 1 || locs[0].Range.Start.Line != 1 {
		t.Fatalf("expected definition jump to user.name at line 1, got: %+v", locs)
	}
}

func TestLSPQuantifierItFieldDefinition(t *testing.T) {
	src := `def user
    name = ""
end

to start
    users = sequence of user
    if any users where it.name is "Ada"
        say 1
    end
end
start
`
	uri := "file:///quant.ease"
	// Cursor on `name` in `if any users where it.name is "Ada"` (line 6, col 27)
	locs := DefinitionForURI(uri, src, LSPPosition{Line: 6, Character: 27})
	if len(locs) != 1 || locs[0].Range.Start.Line != 1 {
		t.Fatalf("expected definition jump to user.name at line 1, got: %+v", locs)
	}
}

func completionLabels(items []LSPCompletionItem) map[string]LSPCompletionItem {
	m := make(map[string]LSPCompletionItem, len(items))
	for _, it := range items {
		m[it.Label] = it
	}
	return m
}

func TestLSPCompletionDotRecordAndModule(t *testing.T) {
	dir := t.TempDir()
	modPath := filepath.Join(dir, "world.ease")
	modSrc := `def max_hp = 100
def Element = "fire" | "ice"

def Addr
    city = "Berlin"
    zip = 10115
end

# Player record doc
def Player
    name = "Ada"
    hp = 50
    addr = Addr with city = "Berlin"
end

to helper_fn x returns number
    -> x
end
`
	if err := os.WriteFile(modPath, []byte(modSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(dir, "main.ease")
	mainSrc := `import "./world.ease" as w

def Item
    title = ""
end

step "s"
p = w.Player with name = "Grace"
players = sequence p
role_set = set p
bag_items = bag (Item with title = "gem")

res1 = p.
res2 = p.addr.
res3 = (first players).
res4 = w.
res5 = loop over players -> it.
loop over role_set
    say it.
end
res6 = filter bag_items where it.
end
`
	mainURI := pathToFileURI(mainPath)

	// 1. p. -> Player fields only (no keywords/builtins)
	dotPlayer := completionLabels(CompletionItemsForURIAt(mainURI, mainSrc, LSPPosition{Line: 12, Character: 9}))
	if dotPlayer["name"].Kind != lspKindField || dotPlayer["hp"].Kind != lspKindField || dotPlayer["addr"].Kind != lspKindField {
		t.Fatalf("expected Player fields for p., got: %+v", dotPlayer)
	}
	if _, hasKw := dotPlayer["sequence"]; hasKw {
		t.Fatalf("did not expect keyword in p. completions, got: %+v", dotPlayer)
	}

	// 2. p.addr. -> Addr fields
	dotAddr := completionLabels(CompletionItemsForURIAt(mainURI, mainSrc, LSPPosition{Line: 13, Character: 14}))
	if dotAddr["city"].Kind != lspKindField || dotAddr["zip"].Kind != lspKindField || len(dotAddr) != 2 {
		t.Fatalf("expected only Addr fields (city, zip) for p.addr., got: %+v", dotAddr)
	}

	// 3. (first players). -> Player fields
	dotFirst := completionLabels(CompletionItemsForURIAt(mainURI, mainSrc, LSPPosition{Line: 14, Character: 23}))
	if _, ok := dotFirst["hp"]; !ok {
		t.Fatalf("expected Player fields for (first players)., got: %+v", dotFirst)
	}

	// 4. w. -> Defs (Addr, Player), Unions (Element), Consts (max_hp), NO `to` functions
	dotMod := completionLabels(CompletionItemsForURIAt(mainURI, mainSrc, LSPPosition{Line: 15, Character: 9}))
	if dotMod["Player"].Kind != lspKindStruct || dotMod["Element"].Kind != lspKindEnum || dotMod["max_hp"].Kind != lspKindConstant {
		t.Fatalf("expected Def/Union/Const in w., got: %+v", dotMod)
	}
	if dotMod["Player"].Documentation != "Player record doc" {
		t.Fatalf("expected Player Documentation in w. completion, got: %+v", dotMod["Player"])
	}
	if _, hasFn := dotMod["helper_fn"]; hasFn {
		t.Fatalf("did not expect to-function helper_fn in w., got: %+v", dotMod)
	}

	// 5. `loop over players -> it.` (sequence) -> Player fields + `index`
	dotSeqIt := completionLabels(CompletionItemsForURIAt(mainURI, mainSrc, LSPPosition{Line: 16, Character: 31}))
	if _, ok := dotSeqIt["name"]; !ok {
		t.Fatalf("expected Player field 'name' on sequence it., got: %+v", dotSeqIt)
	}
	if idxItem, hasIdx := dotSeqIt["index"]; !hasIdx || idxItem.Kind != lspKindField {
		t.Fatalf("expected 'index' on sequence it., got: %+v", dotSeqIt)
	}

	// 6. `loop over role_set` -> `it.` has Player fields, MUST NOT have `index`
	dotSetIt := completionLabels(CompletionItemsForURIAt(mainURI, mainSrc, LSPPosition{Line: 18, Character: 11}))
	if _, ok := dotSetIt["name"]; !ok {
		t.Fatalf("expected Player field 'name' on set it., got: %+v", dotSetIt)
	}
	if _, hasIdx := dotSetIt["index"]; hasIdx {
		t.Fatalf("did not expect 'index' on set it., got: %+v", dotSetIt)
	}

	// 7. `filter bag_items where it.` -> `it.` has Item.title, MUST NOT have `index`
	dotBagIt := completionLabels(CompletionItemsForURIAt(mainURI, mainSrc, LSPPosition{Line: 20, Character: 33}))
	if _, ok := dotBagIt["title"]; !ok {
		t.Fatalf("expected Item field 'title' on bag it., got: %+v", dotBagIt)
	}
	if _, hasIdx := dotBagIt["index"]; hasIdx {
		t.Fatalf("did not expect 'index' on bag it., got: %+v", dotBagIt)
	}
}

func TestLSPCompletionColonModuleFunctions(t *testing.T) {
	dir := t.TempDir()
	modPath := filepath.Join(dir, "calc.ease")
	modSrc := `def pi = 3
def Vec
    x = 0
end

# Add two numbers
to add_nums a b returns number
    -> a + b
end

to ping
    say "ok"
end
`
	if err := os.WriteFile(modPath, []byte(modSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(dir, "main.ease")
	mainSrc := `import "./calc.ease" as c

x = c:
`
	mainURI := pathToFileURI(mainPath)
	items := completionLabels(CompletionItemsForURIAt(mainURI, mainSrc, LSPPosition{Line: 2, Character: 6}))
	if items["add_nums"].Kind != lspKindFunction || !strings.Contains(items["add_nums"].Detail, "returns number") {
		t.Fatalf("expected add_nums function with return detail, got: %+v", items["add_nums"])
	}
	if items["add_nums"].Documentation != "Add two numbers" {
		t.Fatalf("expected add_nums Documentation in c: completion, got: %+v", items["add_nums"])
	}
	if items["ping"].Kind != lspKindFunction {
		t.Fatalf("expected ping function, got: %+v", items["ping"])
	}
	if len(items) != 2 {
		t.Fatalf("expected ONLY module functions for c:, got: %+v", items)
	}
}

func TestLSPArchitectureGuard(t *testing.T) {
	if _, err := os.Stat("lsp_nav.go"); !os.IsNotExist(err) {
		t.Fatalf("expected lsp_nav.go to be removed, stat err=%v", err)
	}
	contractFiles := []string{
		"lsp_scope.go",
		"lsp_types.go",
		"lsp_hover.go",
		"lsp_navigation.go",
		"lsp_completion.go",
		"lsp_completion_context.go",
		"lsp_completion_members.go",
		"lsp_completion_types.go",
	}
	for _, f := range contractFiles {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("missing required file %s: %v", f, err)
		}
		if !strings.HasPrefix(string(raw), "// CONTRACT:") {
			t.Errorf("%s must start with // CONTRACT: header", f)
		}
	}
}

func TestLSPCompletionNetworkEncodingField(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.ease")
	mainSrc := "import network\n\nto start\n  c = network.network with \nend\n"
	mainURI := pathToFileURI(mainPath)
	items := completionLabels(CompletionItemsForURIAt(mainURI, mainSrc, LSPPosition{Line: 3, Character: 27}))
	if _, ok := items["encoding"]; !ok {
		t.Fatalf("expected 'encoding' field completion on 'network.network with ', got: %+v", items)
	}
	if _, ok := items["url"]; !ok {
		t.Fatalf("expected 'url' field completion on 'network.network with ', got: %+v", items)
	}
	if _, ok := items["headers"]; !ok {
		t.Fatalf("expected 'headers' field completion on 'network.network with ', got: %+v", items)
	}

	reqSrc := "import network\n\nto start\n  r = network.http_request with \nend\n"
	reqItems := completionLabels(CompletionItemsForURIAt(mainURI, reqSrc, LSPPosition{Line: 3, Character: 32}))
	if _, ok := reqItems["headers"]; !ok {
		t.Fatalf("expected 'headers' field completion on 'network.http_request with ', got: %+v", reqItems)
	}

	respSrc := "import network\n\nto start\n  r = network.http_response with \nend\n"
	respItems := completionLabels(CompletionItemsForURIAt(mainURI, respSrc, LSPPosition{Line: 3, Character: 33}))
	if _, ok := respItems["headers"]; !ok {
		t.Fatalf("expected 'headers' field completion on 'network.http_response with ', got: %+v", respItems)
	}

	netCallSrc := "import network\n\nto start\n  c = network.network with url = \"http://127.0.0.1:1\"\n  req = network.http_request with method = \"GET\", path = \"/\"\n  res = network:\nend\n"
	netCallItems := completionLabels(CompletionItemsForURIAt(mainURI, netCallSrc, LSPPosition{Line: 5, Character: 16}))
	if _, ok := netCallItems["request"]; !ok {
		t.Fatalf("expected 'request' completion on 'network:', got: %+v", netCallItems)
	}

	resDotSrc := "import network\n\nstep \"s\"\n  c = network.network with url = \"http://127.0.0.1:1\"\n  req = network.http_request with method = \"GET\", path = \"/\"\n  res = network:request c req\n  say res.\nend\n"
	resDotItems := completionLabels(CompletionItemsForURIAt(mainURI, resDotSrc, LSPPosition{Line: 6, Character: 10}))
	for _, want := range []string{"status", "headers", "body", "error"} {
		if _, ok := resDotItems[want]; !ok {
			t.Fatalf("expected %q dot completion on network:request result, got: %+v", want, resDotItems)
		}
	}
}

func TestLSPCompletionVerbContainerFiltering(t *testing.T) {
	src := `def Job
    id = 0
end

step "s"
seq_nums = sequence 1, 2, 3
seq_words = sequence "a", "b"
set_nums = set 1, 2
set_words = set "x"
bag_words = bag "coin"
ch = inbox of Job
txt = "hello"
raw_num = 42

a1 = append 
a2 = count 
a3 = include 
a4 = sum 
a5 = join 
a6 = put 
a7 = first 
a8 = size 
end
`
	uri := "file:///verbs.ease"

	// append -> sequences only
	cAppend := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 14, Character: 12}))
	if _, ok := cAppend["seq_nums"]; !ok {
		t.Fatalf("expected seq_nums for append, got: %+v", cAppend)
	}
	if _, bad := cAppend["set_nums"]; bad {
		t.Fatalf("did not expect set_nums for append, got: %+v", cAppend)
	}
	if _, bad := cAppend["raw_num"]; bad {
		t.Fatalf("did not expect raw_num for append, got: %+v", cAppend)
	}

	// count -> bag & sequence, STRICTLY NOT set
	cCount := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 15, Character: 11}))
	if _, ok := cCount["bag_words"]; !ok {
		t.Fatalf("expected bag_words for count, got: %+v", cCount)
	}
	if _, ok := cCount["seq_nums"]; !ok {
		t.Fatalf("expected seq_nums for count, got: %+v", cCount)
	}
	if _, bad := cCount["set_nums"]; bad {
		t.Fatalf("did not expect set_nums for count, got: %+v", cCount)
	}

	// include -> set & bag only
	cInclude := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 16, Character: 13}))
	if _, ok := cInclude["set_words"]; !ok {
		t.Fatalf("expected set_words for include, got: %+v", cInclude)
	}
	if _, ok := cInclude["bag_words"]; !ok {
		t.Fatalf("expected bag_words for include, got: %+v", cInclude)
	}
	if _, bad := cInclude["seq_nums"]; bad {
		t.Fatalf("did not expect seq_nums for include, got: %+v", cInclude)
	}

	// sum -> number containers only
	cSum := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 17, Character: 9}))
	if _, ok := cSum["seq_nums"]; !ok {
		t.Fatalf("expected seq_nums for sum, got: %+v", cSum)
	}
	if _, ok := cSum["set_nums"]; !ok {
		t.Fatalf("expected set_nums for sum, got: %+v", cSum)
	}
	if _, bad := cSum["seq_words"]; bad {
		t.Fatalf("did not expect seq_words for sum, got: %+v", cSum)
	}

	// join -> sequence<text> only
	cJoin := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 18, Character: 10}))
	if _, ok := cJoin["seq_words"]; !ok {
		t.Fatalf("expected seq_words for join, got: %+v", cJoin)
	}
	if _, bad := cJoin["set_words"]; bad {
		t.Fatalf("did not expect set_words for join, got: %+v", cJoin)
	}
	if _, bad := cJoin["seq_nums"]; bad {
		t.Fatalf("did not expect seq_nums for join, got: %+v", cJoin)
	}

	// put -> inbox only
	cPut := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 19, Character: 9}))
	if _, ok := cPut["ch"]; !ok || len(cPut) != 1 {
		t.Fatalf("expected only ch inbox for put, got: %+v", cPut)
	}

	// first -> sequence & text
	cFirst := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 20, Character: 11}))
	if _, ok := cFirst["seq_nums"]; !ok {
		t.Fatalf("expected seq_nums for first, got: %+v", cFirst)
	}
	if _, ok := cFirst["txt"]; !ok {
		t.Fatalf("expected txt for first, got: %+v", cFirst)
	}
	if _, bad := cFirst["set_nums"]; bad {
		t.Fatalf("did not expect set_nums for first, got: %+v", cFirst)
	}

	// size -> sequence, set, bag, text
	cSize := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 21, Character: 10}))
	for _, want := range []string{"seq_nums", "set_nums", "bag_words", "txt"} {
		if _, ok := cSize[want]; !ok {
			t.Fatalf("expected %s for size, got: %+v", want, cSize)
		}
	}
	if _, bad := cSize["ch"]; bad {
		t.Fatalf("did not expect inbox ch for size, got: %+v", cSize)
	}
}

func TestLSPCompletionUnionLiteralsAndTypes(t *testing.T) {
	src := `def Priority = "low" | "med" | "urgent"

def Task
    title = ""
    prio = "low" | "med" | "urgent"
end

step "s"
p = "low" as Priority
t = Task with prio = "low"
roles = set of Priority

if p is 
if p is ""
if p is "
if t.prio is not "
roles2 = include roles "
t2 = Task with prio = "
to build x returns 
to build2 x returns sequence of 
ch = inbox of 
raw = system:load "data.json" as 
end
`
	uri := "file:///union_types.ease"

	// 1. No opening quote (`if p is `) -> InsertText includes both quotes
	u1 := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 12, Character: 8}))
	if it, ok := u1[`"urgent"`]; !ok || it.Kind != lspKindEnumMember || it.InsertText != `"urgent"` {
		t.Fatalf("expected EnumMember \"urgent\" with quoted InsertText, got: %+v", u1)
	}

	// 2. Auto-closed quotes in VS Code (`if p is "|"`) -> InsertText has NO outer quotes (`urgent`)
	u2 := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 13, Character: 9}))
	if it, ok := u2[`"urgent"`]; !ok || it.InsertText != "urgent" {
		t.Fatalf("expected InsertText \"urgent\" inside auto-closed quotes, got: %+v", u2)
	}

	// 3. Open quote without right closing quote (`if p is "`) -> InsertText adds closing quote (`urgent"`)
	u3 := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 14, Character: 9}))
	if it, ok := u3[`"urgent"`]; !ok || it.InsertText != `urgent"` {
		t.Fatalf("expected InsertText `urgent\"` inside unclosed quote, got: %+v", u3)
	}

	// 4. Inline union on DefField (`if t.prio is not "`)
	u4 := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 15, Character: 18}))
	if _, ok := u4[`"med"`]; !ok {
		t.Fatalf("expected inline union literal \"med\" for t.prio, got: %+v", u4)
	}

	// 5. Collection verb 2nd arg (`include roles "`)
	u5 := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 16, Character: 24}))
	if _, ok := u5[`"urgent"`]; !ok {
		t.Fatalf("expected Priority literal for include 2nd arg, got: %+v", u5)
	}

	// 6. Field assignment inside `with` (`Task with prio = "`)
	u6 := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 17, Character: 23}))
	if _, ok := u6[`"urgent"`]; !ok {
		t.Fatalf("expected inline union literal for Task.prio in with, got: %+v", u6)
	}

	// 7. Return type targets (`returns ` and `returns sequence of `)
	tRet := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 18, Character: 19}))
	for _, want := range []string{"number", "text", "sequence", "set", "bag", "Task", "Priority"} {
		if _, ok := tRet[want]; !ok {
			t.Fatalf("expected %s after returns, got: %+v", want, tRet)
		}
	}
	if _, bad := tRet["json"]; bad {
		t.Fatalf("did not expect format 'json' after returns, got: %+v", tRet)
	}

	tRetSeq := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 19, Character: 32}))
	for _, want := range []string{"number", "text", "Task", "Priority"} {
		if _, ok := tRetSeq[want]; !ok {
			t.Fatalf("expected %s after returns sequence of, got: %+v", want, tRetSeq)
		}
	}
	if _, bad := tRetSeq["sequence"]; bad {
		t.Fatalf("did not expect nested container after returns sequence of, got: %+v", tRetSeq)
	}

	// 8. `inbox of ` and `load ... as `
	tInbox := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 20, Character: 14}))
	if _, ok := tInbox["Task"]; !ok {
		t.Fatalf("expected Task after inbox of, got: %+v", tInbox)
	}
	tLoadAs := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 21, Character: 33}))
	if _, ok := tLoadAs["json"]; !ok || len(tLoadAs) != 4 {
		t.Fatalf("expected 4 I/O formats for load ... as, got: %+v", tLoadAs)
	}
}

func TestLSPCompletionWithFields(t *testing.T) {
	src := `def Player
    name = "Ada"
    hp = 100
    score = 0
end

step "s"
players = sequence of Player
p1 = Player with 
p2 = Player with name = "Grace", 
p3 = Player with
    name = "Grace"
    
end
rows = sequence of Player with
    name = "Grace", hp = 80
    
end
u1 = update players where it.hp < 50 with 
end
`
	uri := "file:///with.ease"

	// 1. Single-line `Player with ` -> all 3 fields
	w1 := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 8, Character: 17}))
	if len(w1) != 3 || w1["name"].Kind != lspKindField || w1["hp"].Kind != lspKindField || w1["score"].Kind != lspKindField {
		t.Fatalf("expected all 3 Player fields for `Player with `, got: %+v", w1)
	}

	// 2. Single-line `Player with name = "Grace", ` -> hp, score only (`name` excluded)
	w2 := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 9, Character: 33}))
	if _, bad := w2["name"]; bad {
		t.Fatalf("expected already-set field 'name' to be excluded, got: %+v", w2)
	}
	if _, ok := w2["hp"]; !ok || len(w2) != 2 {
		t.Fatalf("expected hp and score only, got: %+v", w2)
	}

	// 3. Multiline record `with`: excludes `name` set on previous line
	w3 := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 12, Character: 4}))
	if _, bad := w3["name"]; bad || len(w3) != 2 {
		t.Fatalf("expected hp and score in multiline record with, got: %+v", w3)
	}

	// 4. Multiline table `sequence of Player with`: new row starts fresh with all 3 fields
	w4 := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 16, Character: 4}))
	if len(w4) != 3 {
		t.Fatalf("expected all 3 Player fields on new table row, got: %+v", w4)
	}

	// 5. `update players where ... with `
	w5 := completionLabels(CompletionItemsForURIAt(uri, src, LSPPosition{Line: 18, Character: 42}))
	if len(w5) != 3 || w5["score"].Kind != lspKindField {
		t.Fatalf("expected Player fields after update ... with, got: %+v", w5)
	}
}

func TestLSPCompletionIncompleteLineWithLastGoodAndUTF16(t *testing.T) {
	s := NewLSPServer(nil, nil)
	uri := "file:///live_utf16.ease"
	goodSrc := `def User
    name = "Ada"
    age = 30
end

step "s"
u = User with name = "Grace"
end
`
	s.setDoc(uri, goodSrc)

	// Add broken lines including UTF-16 surrogate pair emoji "👍", string suppression, interpolation, and comment.
	brokenSrc := `def User
    name = "Ada"
    age = 30
end

step "s"
u = User with name = "Grace"
say "👍" + u.
say "Hello world "
say 'raw text '
say "Hello {u.}"
# comment u.
end
`
	s.setDoc(uri, brokenSrc)

	// 1. `say "👍" + u.` -> runes: `say "`(5) + 👍(2 UTF-16) + `" + u.`(7) = char 14!
	itemsEmoji := completionLabels(s.completionItemsForURIAt(uri, LSPPosition{Line: 7, Character: 14}))
	if itemsEmoji["name"].Kind != lspKindField || itemsEmoji["age"].Kind != lspKindField {
		t.Fatalf("expected User fields after UTF-16 emoji + lastGood fallback, got: %+v", itemsEmoji)
	}

	// 2. Normal string `say "Hello world "` -> MUST return empty [] (no autocomplete spam!)
	itemsStr := s.completionItemsForURIAt(uri, LSPPosition{Line: 8, Character: 17})
	if len(itemsStr) != 0 {
		t.Fatalf("expected empty completions inside normal string, got: %+v", itemsStr)
	}

	// 3. Raw string `say 'raw text '` -> MUST return empty []
	itemsRaw := s.completionItemsForURIAt(uri, LSPPosition{Line: 9, Character: 14})
	if len(itemsRaw) != 0 {
		t.Fatalf("expected empty completions inside raw string, got: %+v", itemsRaw)
	}

	// 4. Interpolation `say "Hello {u.}"` -> cursor right after `u.` (char 14) gives User fields
	itemsInterp := completionLabels(s.completionItemsForURIAt(uri, LSPPosition{Line: 10, Character: 14}))
	if itemsInterp["name"].Kind != lspKindField || itemsInterp["age"].Kind != lspKindField {
		t.Fatalf("expected User fields inside {u.} interpolation, got: %+v", itemsInterp)
	}

	// 5. Comment `# comment u.` -> empty []
	itemsComment := s.completionItemsForURIAt(uri, LSPPosition{Line: 11, Character: 12})
	if len(itemsComment) != 0 {
		t.Fatalf("expected empty completions inside comment, got: %+v", itemsComment)
	}

	// 6. Out-of-bounds position must never panic
	_ = s.completionItemsForURIAt(uri, LSPPosition{Line: -5, Character: -1})
	_ = s.completionItemsForURIAt(uri, LSPPosition{Line: 999, Character: 999})

	// 7. End-to-end JSON-RPC `textDocument/completion` with `position`
	var inBuf bytes.Buffer
	writeFrame := func(payload any) {
		b, _ := json.Marshal(payload)
		fmt.Fprintf(&inBuf, "Content-Length: %d\r\n\r\n%s", len(b), b)
	}
	writeFrame(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{}})
	writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"method":  "textDocument/didOpen",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": "file:///rpc_comp.ease", "text": goodSrc},
		},
	})
	writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"method":  "textDocument/didChange",
		"params": map[string]any{
			"textDocument":   map[string]any{"uri": "file:///rpc_comp.ease"},
			"contentChanges": []map[string]any{{"text": brokenSrc}},
		},
	})
	writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "textDocument/completion",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": "file:///rpc_comp.ease"},
			"position":     map[string]any{"line": 6, "character": 14},
		},
	})
	writeFrame(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "shutdown"})
	writeFrame(map[string]any{"jsonrpc": "2.0", "method": "exit"})

	var outBuf bytes.Buffer
	rpcSrv := NewLSPServer(&inBuf, &outBuf)
	if err := rpcSrv.Run(); err != nil {
		t.Fatalf("RPC server failed: %v", err)
	}
	r := bufio.NewReader(&outBuf)
	initFrame, _ := readLSPFrame(r) // initialize
	if !strings.Contains(string(initFrame), `"\""`) {
		t.Fatalf("expected quote trigger character in initialize response, got: %s", initFrame)
	}
	_, _ = readLSPFrame(r) // didOpen diagnostics
	_, _ = readLSPFrame(r) // didChange diagnostics
	compFrame, err := readLSPFrame(r)
	if err != nil {
		t.Fatalf("failed reading completion frame: %v", err)
	}
	if !strings.Contains(string(compFrame), `"name"`) || !strings.Contains(string(compFrame), `"age"`) {
		t.Fatalf("expected User fields in JSON-RPC completion response, got: %s", compFrame)
	}
}

func TestMapLSPCompletions(t *testing.T) {
	hasLabel := func(items []LSPCompletionItem, label string) bool {
		for _, it := range items {
			if it.Label == label {
				return true
			}
		}
		return false
	}

	// 1. `it.` inside `loop over m -> "{it.}"` (string interpolation), `filter m where it.`, `any m where it.`, `swarm over m`
	src1 := "def User\n    name = \"\"\nend\nstep \"s\"\nusers = map of User by text with\n    \"u1\" -> User with name = \"Ada\"\nend\nlabels = loop over users -> \"{it.}\"\nkept = filter users where it.\nhas_ada = any users where it.\nres = swarm over users -> it.\nend\n"

	for _, tc := range []struct {
		name string
		line int
		char int
	}{
		{"interp", 7, 33},
		{"filter", 8, 29},
		{"any", 9, 29},
		{"swarm", 10, 29},
	} {
		items := CompletionItemsForURIAt("file:///map_it.ease", src1, LSPPosition{Line: tc.line, Character: tc.char})
		if !hasLabel(items, "key") || !hasLabel(items, "value") {
			t.Fatalf("%s: expected 'key' and 'value' completions for map 'it.', got %+v", tc.name, items)
		}
		if hasLabel(items, "index") {
			t.Fatalf("%s: did NOT expect 'index' completion on unordered map 'it.'", tc.name)
		}
	}

	// 2. `it.value.` and `(get users "u1").` suggest Record fields (`name`)
	src2 := "def User\n    name = \"\"\nend\nstep \"s\"\nusers = map of User by text with\n    \"u1\" -> User with name = \"Ada\"\nend\nnames = loop over users -> it.value.\nfirst_name = (get users \"u1\").\nend\n"
	itValItems := CompletionItemsForURIAt("file:///map_rec.ease", src2, LSPPosition{Line: 7, Character: 36})
	if !hasLabel(itValItems, "name") {
		t.Fatalf("expected User.name on it.value., got %+v", itValItems)
	}
	getItems := CompletionItemsForURIAt("file:///map_rec.ease", src2, LSPPosition{Line: 8, Character: 31})
	if !hasLabel(getItems, "name") {
		t.Fatalf("expected User.name on (get users \"u1\")., got %+v", getItems)
	}

	// 3. Verb filtering: `insert `, `keys ` include `users` and exclude `nums`; `count ` excludes `users`
	src3 := "step \"s\"\nusers = map of number by text\nnums = sequence 1, 2, 3\nx = insert \ny = keys \nz = 0\nw = count \nt = map of \nu = map of number by \nend\n"
	for _, tc := range []struct {
		verb string
		line int
		char int
	}{
		{"insert", 3, 11},
		{"keys", 4, 9},
	} {
		items := CompletionItemsForURIAt("file:///map_verbs.ease", src3, LSPPosition{Line: tc.line, Character: tc.char})
		if !hasLabel(items, "users") {
			t.Fatalf("%s: expected 'users' map completion, got %+v", tc.verb, items)
		}
		if hasLabel(items, "nums") {
			t.Fatalf("%s: did NOT expect sequence 'nums' for map-only verb", tc.verb)
		}
	}
	cntItems := CompletionItemsForURIAt("file:///map_verbs.ease", src3, LSPPosition{Line: 6, Character: 10})
	if hasLabel(cntItems, "users") {
		t.Fatalf("count: did NOT expect map 'users' in 'count ' completions")
	}
	ofItems := CompletionItemsForURIAt("file:///map_verbs.ease", src3, LSPPosition{Line: 7, Character: 11})
	if !hasLabel(ofItems, "number") || !hasLabel(ofItems, "text") {
		t.Fatalf("map of: expected type completions, got %+v", ofItems)
	}
	byItems := CompletionItemsForURIAt("file:///map_verbs.ease", src3, LSPPosition{Line: 8, Character: 21})
	if !hasLabel(byItems, "text") || !hasLabel(byItems, "number") {
		t.Fatalf("map of ... by: expected key type completions, got %+v", byItems)
	}
}

func TestGridLSPCompletions(t *testing.T) {
	hasLabel := func(items []LSPCompletionItem, label string) bool {
		for _, it := range items {
			if it.Label == label {
				return true
			}
		}
		return false
	}

	// 1. `board.` suggests `x` and `y`; `it.` in `loop over board -> "{it.}"` and `loop over (filter board where ...) -> it.` suggests `x`, `y`, `value` (no `index`)
	src1 := "step \"s\"\nboard = grid 3 2 of number\nw = board.\nlabels = loop over board -> \"{it.}\"\ndiag = filter board where it.x is it.y\ndiag_vals = loop over diag -> it.\nend\n"
	boardItems := CompletionItemsForURIAt("file:///grid_dot.ease", src1, LSPPosition{Line: 2, Character: 10})
	if !hasLabel(boardItems, "x") || !hasLabel(boardItems, "y") || len(boardItems) != 2 {
		t.Fatalf("expected only 'x' and 'y' on board., got %+v", boardItems)
	}
	for _, tc := range []struct {
		name string
		line int
		char int
	}{
		{"interp", 3, 33},
		{"filtered", 5, 33},
	} {
		items := CompletionItemsForURIAt("file:///grid_dot.ease", src1, LSPPosition{Line: tc.line, Character: tc.char})
		if !hasLabel(items, "x") || !hasLabel(items, "y") || !hasLabel(items, "value") {
			t.Fatalf("%s: expected 'x', 'y', 'value' completions on grid 'it.', got %+v", tc.name, items)
		}
		if hasLabel(items, "index") {
			t.Fatalf("%s: did NOT expect 'index' completion on grid 'it.'", tc.name)
		}
	}

	// 2. `it.value.` on a Record-Grid suggests Record fields, and `grid 3 2 of ` suggests element types
	src2 := "def Tile\n    kind = \"\"\n    hp = 0\nend\nstep \"s\"\nboard = grid 2 2 of Tile with (Tile with kind = \"wall\")\nkinds = loop over board -> it.value.\nnext_board = grid 3 2 of \nend\n"
	recItems := CompletionItemsForURIAt("file:///grid_rec.ease", src2, LSPPosition{Line: 6, Character: 36})
	if !hasLabel(recItems, "kind") || !hasLabel(recItems, "hp") {
		t.Fatalf("expected Tile fields 'kind' and 'hp' on it.value., got %+v", recItems)
	}
	ofItems := CompletionItemsForURIAt("file:///grid_rec.ease", src2, LSPPosition{Line: 7, Character: 25})
	if !hasLabel(ofItems, "number") || !hasLabel(ofItems, "text") || !hasLabel(ofItems, "Tile") {
		t.Fatalf("expected element type completions after 'grid 3 2 of ', got %+v", ofItems)
	}

	// 3. Verb filtering: `count ` includes `board`; `first ` and `sort ` exclude `board`
	src3 := "step \"s\"\nboard = grid 2 2 of number\nnums = sequence 1, 2\nc = count \nf = first \ns = sort \nend\n"
	cntItems := CompletionItemsForURIAt("file:///grid_verbs.ease", src3, LSPPosition{Line: 3, Character: 10})
	if !hasLabel(cntItems, "board") {
		t.Fatalf("count: expected 'board' grid completion, got %+v", cntItems)
	}
	for _, tc := range []struct {
		verb string
		line int
		char int
	}{
		{"first", 4, 10},
		{"sort", 5, 9},
	} {
		items := CompletionItemsForURIAt("file:///grid_verbs.ease", src3, LSPPosition{Line: tc.line, Character: tc.char})
		if hasLabel(items, "board") {
			t.Fatalf("%s: did NOT expect grid 'board' in '%s ' completions, got %+v", tc.verb, tc.verb, items)
		}
		if !hasLabel(items, "nums") {
			t.Fatalf("%s: expected sequence 'nums' in '%s ' completions, got %+v", tc.verb, tc.verb, items)
		}
	}
}

func TestHermeticTestBlockLSPCompletions(t *testing.T) {
	hasLabel := func(items []LSPCompletionItem, label string) bool {
		for _, it := range items {
			if it.Label == label {
				return true
			}
		}
		return false
	}

	src := "def shared_const = 42\nscript_var = 10\nto helper x returns number\n    -> x + 1\nend\ntest \"hermetic\"\n    local_var = 5\n    expect \nend\n"
	items := CompletionItemsForURIAt("file:///hermetic_test.ease", src, LSPPosition{Line: 7, Character: 11})
	if !hasLabel(items, "shared_const") {
		t.Fatalf("expected def constant 'shared_const' in test completions, got %+v", items)
	}
	if !hasLabel(items, "local_var") {
		t.Fatalf("expected local test variable 'local_var' in test completions, got %+v", items)
	}
	if !hasLabel(items, "helper") {
		t.Fatalf("expected function 'helper' in test completions, got %+v", items)
	}
	if hasLabel(items, "script_var") {
		t.Fatalf("did NOT expect top-level script variable 'script_var' in test completions, got %+v", items)
	}
}

func TestTextModuleLSPCompletions(t *testing.T) {
	hasLabel := func(items []LSPCompletionItem, label string) bool {
		for _, it := range items {
			if it.Label == label {
				return true
			}
		}
		return false
	}

	uri := "file:///text_mod.ease"
	colonSrc := "import text\n\nto start\n  raw = sequence 65\n  enc = text:\nend\n"
	colonItems := CompletionItemsForURIAt(uri, colonSrc, LSPPosition{Line: 4, Character: 13})
	if !hasLabel(colonItems, "detect") || !hasLabel(colonItems, "decode") || !hasLabel(colonItems, "recover") || !hasLabel(colonItems, "extract") {
		t.Fatalf("expected 'detect', 'decode', 'recover', and 'extract' after 'text:', got %+v", colonItems)
	}

	dotSrc := "import text\n\nto f enc returns text.encoding_kind\n  -> enc\nend\n"
	dotItems := CompletionItemsForURIAt(uri, dotSrc, LSPPosition{Line: 2, Character: 22})
	if !hasLabel(dotItems, "encoding_kind") {
		t.Fatalf("expected 'encoding_kind' after 'text.', got %+v", dotItems)
	}
}

func TestSystem5BLSPCompletions(t *testing.T) {
	hasLabel := func(items []LSPCompletionItem, label string) bool {
		for _, it := range items {
			if it.Label == label {
				return true
			}
		}
		return false
	}

	src := "import system\ncmd = system.command with \np = get system.environment \"PORT\"\nk = keys system.environment\nsys_items = system.\nsys_call = system:\n"
	withItems := CompletionItemsForURIAt("file:///sys5b.ease", src, LSPPosition{Line: 1, Character: 26})
	if !hasLabel(withItems, "stdin") || !hasLabel(withItems, "env") {
		t.Fatalf("expected 'stdin' and 'env' in system.command with completions, got %+v", withItems)
	}
	modItems := CompletionItemsForURIAt("file:///sys5b.ease", src, LSPPosition{Line: 4, Character: 19})
	if !hasLabel(modItems, "environment") {
		t.Fatalf("expected 'environment' in system. completions, got %+v", modItems)
	}
	colonItems := CompletionItemsForURIAt("file:///sys5b.ease", src, LSPPosition{Line: 5, Character: 18})
	if !hasLabel(colonItems, "remove") {
		t.Fatalf("expected 'remove' in system: completions, got %+v", colonItems)
	}
}

func TestLSPLoopOverProjectionDoesNotShadowOuterBlock(t *testing.T) {
	src := "def User\n    name = \"\"\nend\nstep \"s\"\nusers = sequence of User with\n    name = \"Ada\"\nend\nnames = loop over users -> it.name\nloop over users\n    say it.\nend\nend\n"
	items := CompletionItemsForURIAt("file:///loop_proj.ease", src, LSPPosition{Line: 9, Character: 11})
	hasName := false
	for _, item := range items {
		if item.Label == "name" {
			hasName = true
			break
		}
	}
	if !hasName {
		t.Fatalf("expected 'name' completion on it. inside loop over block after single-line loop over projection, got %+v", items)
	}
}

func TestLSPSingleLineToAndIfHeaders(t *testing.T) {
	if isBlockOpeningHeader("to double x returns number -> x * 2") {
		t.Fatalf("expected single-line 'to ... -> ...' not to be treated as block opening header")
	}
	if !isBlockOpeningHeader("to double x returns number") {
		t.Fatalf("expected multi-line 'to ...' to be treated as block opening header")
	}
	if isBlockOpeningHeader("if x > 0 -> x") {
		t.Fatalf("expected single-line 'if ... -> ...' not to be treated as block opening header")
	}
	if !isBlockOpeningHeader("if x > 0") {
		t.Fatalf("expected multi-line 'if ...' to be treated as block opening header")
	}

	src := "def Box\n    x = 0\nend\nto double n returns number -> n * 2\nto mk_box v returns Box -> Box with x = v\nsay double 3\n"
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	if len(prog.Functions) != 2 {
		t.Fatalf("expected 2 functions, got %d", len(prog.Functions))
	}
	if endLine := funcEndLine(prog.Functions[0]); endLine != 4 {
		t.Fatalf("expected funcEndLine=4 for single-line 'to' on line 4, got %d", endLine)
	}
	sc := collectLSPScope(prog, 6)
	if sc.enclosingFn != nil {
		t.Fatalf("expected no enclosingFn on line 6 after single-line 'to' on line 5, got %s", sc.enclosingFn.Name)
	}
	if _, leaked := sc.params["v"]; leaked {
		t.Fatalf("single-line 'to' parameter 'v' leaked into top-level scope on line 6")
	}

	syms := DocumentSymbolsForSource(src)
	foundDouble := false
	foundMkBox := false
	for _, sym := range syms {
		if sym.Name == "double" && sym.Kind == 12 {
			foundDouble = true
		}
		if sym.Name == "mk_box" && sym.Kind == 12 {
			foundMkBox = true
		}
	}
	if !foundDouble || !foundMkBox {
		t.Fatalf("expected DocumentSymbols for single-line 'to' functions, got %+v", syms)
	}
}

func TestLSPScreenShowDotCompletion(t *testing.T) {
	src := "import screen\n\nstep \"s\"\n    win = screen.Screen\n    st = screen:show win\n    say st.\nend\n"
	items := CompletionItemsForURIAt("file:///screen_show.ease", src, LSPPosition{Line: 5, Character: 11})
	labels := completionLabels(items)
	for _, field := range []string{"status", "key", "keys", "mouse_x", "mouse_y"} {
		if it, ok := labels[field]; !ok || it.Kind != lspKindField {
			t.Fatalf("expected field completion %q after st = screen:show win, got: %+v", field, labels)
		}
	}
}
