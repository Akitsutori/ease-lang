package ease

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadModuleDocScreenInventoryAndDetails(t *testing.T) {
	t.Setenv("EASE_STD", "")
	mod, err := LoadModuleDoc("screen")
	if err != nil {
		t.Fatalf("LoadModuleDoc(screen) failed: %v", err)
	}
	if len(mod.Unions) != 14 {
		t.Fatalf("expected 14 unions in screen, got %d", len(mod.Unions))
	}
	if len(mod.Records) != 26 {
		t.Fatalf("expected 26 records in screen, got %d", len(mod.Records))
	}
	if len(mod.Functions) != 33 {
		t.Fatalf("expected 33 functions in screen, got %d", len(mod.Functions))
	}

	// Shape includes Sprite.
	shapeSym, ok := LookupDocSymbol(mod, "Shape")
	if !ok || shapeSym.Union == nil {
		t.Fatal("expected Shape union in screen")
	}
	if !slices.Contains(shapeSym.Union.Variants, "Sprite") {
		t.Fatalf("expected Shape union to contain Sprite, got %v", shapeSym.Union.Variants)
	}

	// Screen.fps is marked required via the real typechecker path.
	scrSym, ok := LookupDocSymbol(mod, "Screen")
	if !ok || scrSym.Record == nil {
		t.Fatal("expected Screen record in screen")
	}
	fpsReq := false
	for _, f := range scrSym.Record.Fields {
		if f.Name == "fps" {
			fpsReq = f.Required
		}
	}
	if !fpsReq {
		t.Fatalf("expected Screen.fps to be required, got fields: %+v", scrSym.Record.Fields)
	}

	// FrameState exists.
	if _, hasFS := LookupDocSymbol(mod, "FrameState"); !hasFS {
		t.Fatal("expected FrameState record in screen")
	}

	// Group3D renders scale, props, and groups defaults without falling back to "".
	grpSym, ok := LookupDocSymbol(mod, "Group3D")
	if !ok || grpSym.Record == nil {
		t.Fatal("expected Group3D record in screen")
	}
	renderedGrp := RenderDocSymbol(grpSym)
	for _, want := range []string{
		"scale = Point3D with x = 1, y = 1, z = 1",
		"props = sequence of Prop3D",
		"groups = sequence of Group3D",
	} {
		if !strings.Contains(renderedGrp, want) {
			t.Fatalf("expected %q in Group3D doc, got:\n%s", want, renderedGrp)
		}
	}
	for _, forbidden := range []string{`scale = ""`, `props = ""`, `groups = ""`} {
		if strings.Contains(renderedGrp, forbidden) {
			t.Fatalf("Group3D doc must not fall back to %s:\n%s", forbidden, renderedGrp)
		}
	}

	// Camera3D documents the right-handed 3D coordinate system.
	camSym, ok := LookupDocSymbol(mod, "Camera3D")
	if !ok || camSym.Record == nil {
		t.Fatal("expected Camera3D record in screen")
	}
	if !strings.Contains(camSym.Record.Doc, "Right-handed 3D camera") {
		t.Fatalf("expected right-handed doc on Camera3D, got %q", camSym.Record.Doc)
	}

	// screen:draw has exact host mapping, capability, and updated comment (Sprite, not Drawable).
	drawSym, ok := LookupDocSymbol(mod, "draw")
	if !ok || drawSym.Func == nil || drawSym.Func.Host == nil {
		t.Fatalf("expected draw function with host mapping, got %+v", drawSym)
	}
	if drawSym.Func.Host.Name != "screen_draw" || drawSym.Func.Host.InternalHint != "screen:draw" {
		t.Fatalf("unexpected draw host mapping: %+v", drawSym.Func.Host)
	}
	if drawSym.Func.Capability != CapMedia || !drawSym.Func.IsVoid {
		t.Fatalf("expected draw CapMedia void, got cap=%s void=%v", drawSym.Func.Capability, drawSym.Func.IsVoid)
	}
	if !strings.Contains(drawSym.Func.Doc, "Sprite") || strings.Contains(drawSym.Func.Doc, "Drawable") {
		t.Fatalf("expected updated draw doc mentioning Sprite (not Drawable), got %q", drawSym.Func.Doc)
	}

	// screen:texture returns number, CapMedia, screen_texture host mapping.
	texSym, ok := LookupDocSymbol(mod, "texture")
	if !ok || texSym.Func == nil || texSym.Func.Host == nil {
		t.Fatalf("expected texture function with host mapping, got %+v", texSym)
	}
	if texSym.Func.ReturnType != "number" || texSym.Func.Host.Name != "screen_texture" || texSym.Func.Capability != CapMedia || texSym.Func.IsVoid {
		t.Fatalf("unexpected texture doc: %+v", texSym.Func)
	}

	// Pure primitive constructor has no host mapping and CapPure.
	boxFn, ok := LookupDocSymbol(mod, "box")
	if !ok || boxFn.Func == nil {
		t.Fatal("expected box function in screen")
	}
	if boxFn.Func.Host != nil || boxFn.Func.Capability != CapPure || boxFn.Func.ReturnType != "Mesh3D" {
		t.Fatalf("unexpected box func doc: %+v", boxFn.Func)
	}
}

func TestLoadModuleDocRequiredMatchesTypecheckerForAllStdModules(t *testing.T) {
	t.Setenv("EASE_STD", "")
	summaries, err := ListStdModuleSummaries()
	if err != nil {
		t.Fatalf("ListStdModuleSummaries: %v", err)
	}
	for _, s := range summaries {
		if s.Doc == "" || strings.HasPrefix(s.Doc, "std/") {
			t.Errorf("expected descriptive header comment for std module %q, got %q", s.Name, s.Doc)
		}
	}
	// Module without header renders "(no description)".
	rendered := RenderDocModuleList([]ModuleSummary{{Name: "bare", Doc: ""}})
	if !strings.Contains(rendered, "(no description)") {
		t.Fatalf("expected (no description) placeholder for headerless module, got %q", rendered)
	}
	names := ListStdModules()
	if len(names) < 7 {
		t.Fatalf("expected at least 7 embedded std modules, got %v", names)
	}
	for _, name := range names {
		src, err := loadStdModuleSource(name)
		if err != nil {
			t.Fatalf("loadStdModuleSource(%s): %v", name, err)
		}
		prog, parseErr := parseProgramWithContext(src, "", map[string]bool{}, nil, nil, true, false)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", name, parseErr)
		}
		if tcErr := validateProgramTypesWithMode(prog, src, true); tcErr != nil {
			t.Fatalf("typecheck %s: %v", name, tcErr)
		}
		mod, docErr := LoadModuleDoc(name)
		if docErr != nil {
			t.Fatalf("LoadModuleDoc(%s): %v", name, docErr)
		}
		var nonImportedUnions []*UnionDecl
		for _, u := range prog.Unions {
			if !u.Imported {
				nonImportedUnions = append(nonImportedUnions, u)
			}
		}
		var nonImportedDefs []*DefDecl
		for _, d := range prog.Defs {
			if !d.Imported {
				nonImportedDefs = append(nonImportedDefs, d)
			}
		}
		var topLevelConsts []*ConstDeclStmt
		for _, st := range prog.Body {
			if cs, ok := st.(*ConstDeclStmt); ok {
				topLevelConsts = append(topLevelConsts, cs)
			}
		}
		if len(mod.Functions) != len(prog.Functions) {
			t.Fatalf("%s: function count mismatch doc=%d ast=%d", name, len(mod.Functions), len(prog.Functions))
		}
		if len(mod.Unions) != len(nonImportedUnions) {
			t.Fatalf("%s: union count mismatch doc=%d ast=%d", name, len(mod.Unions), len(nonImportedUnions))
		}
		if len(mod.Records) != len(nonImportedDefs) {
			t.Fatalf("%s: record count mismatch doc=%d ast=%d", name, len(mod.Records), len(nonImportedDefs))
		}
		if len(mod.Consts) != len(topLevelConsts) {
			t.Fatalf("%s: const count mismatch doc=%d ast=%d", name, len(mod.Consts), len(topLevelConsts))
		}
		renderedMod := RenderDocModule(mod)
		for _, fn := range prog.Functions {
			if !strings.Contains(renderedMod, fn.Name) {
				t.Errorf("%s: rendered doc missing function %q", name, fn.Name)
			}
		}
		for _, u := range nonImportedUnions {
			if !strings.Contains(renderedMod, u.Name) {
				t.Errorf("%s: rendered doc missing union %q", name, u.Name)
			}
		}
		for _, d := range nonImportedDefs {
			if !strings.Contains(renderedMod, d.Name) {
				t.Errorf("%s: rendered doc missing record %q", name, d.Name)
			}
		}
		for _, cs := range topLevelConsts {
			if !strings.Contains(renderedMod, cs.Name) {
				t.Errorf("%s: rendered doc missing const %q", name, cs.Name)
			}
		}
		for i, d := range nonImportedDefs {
			for j, f := range d.Fields {
				if mod.Records[i].Fields[j].Required != f.Required {
					t.Errorf("%s.%s.%s: doc Required=%v != typechecker Required=%v", name, d.Name, f.Name, mod.Records[i].Fields[j].Required, f.Required)
				}
			}
		}
	}
}

func TestDocInternalHintMappingsMatchWrapperAST(t *testing.T) {
	t.Setenv("EASE_STD", "")
	seen := make(map[string]string)
	for _, name := range ListStdModules() {
		mod, err := LoadModuleDoc(name)
		if err != nil {
			t.Fatalf("LoadModuleDoc(%s): %v", name, err)
		}
		for _, fn := range mod.Functions {
			if fn.Host != nil {
				seen[fn.Host.Name] = name + ":" + fn.Name
			}
		}
		for _, c := range mod.Consts {
			if c.Host != nil {
				seen[c.Host.Name] = name + "." + c.Name
			}
		}
	}
	for hostName, spec := range builtinRegistry {
		if spec.InternalHint == "" {
			continue
		}
		if strings.Contains(spec.InternalHint, " / ") {
			continue // multi-alias hint such as network:fetch / network:send / network:request
		}
		got, ok := seen[hostName]
		if !ok {
			t.Errorf("internal builtin %q (hint %q) has no matching stdlib wrapper", hostName, spec.InternalHint)
			continue
		}
		if got != spec.InternalHint {
			t.Errorf("internal builtin %q hint=%q, actual wrapper=%q", hostName, spec.InternalHint, got)
		}
	}
}

func TestDocCommentExtraction(t *testing.T) {
	src := "# Module header line 1\r\n# Module header line 2\r\n\r\n# Detached comment\r\n\r\n# Single line\r\nto alpha x returns number\r\n    -> x\r\nend\r\n\r\n# Line one\r\n# Line two\r\ndef Beta\r\n    v = 0\r\nend\r\n\r\nto no_doc returns number\r\n    -> 1\r\nend\r\n"
	lines := splitLinesNormalized(src)
	if hdr := extractModuleHeaderComment(lines); hdr != "Module header line 1\nModule header line 2" {
		t.Fatalf("unexpected header comment: %q", hdr)
	}
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	mod := BuildModuleDocFromAST("sample", src, prog)
	alpha, _ := LookupDocSymbol(mod, "alpha")
	if alpha.Func.Doc != "Single line" {
		t.Fatalf("expected single-line doc for alpha, got %q", alpha.Func.Doc)
	}
	beta, _ := LookupDocSymbol(mod, "Beta")
	if beta.Record.Doc != "Line one\nLine two" {
		t.Fatalf("expected multi-line doc for Beta, got %q", beta.Record.Doc)
	}
	noDoc, _ := LookupDocSymbol(mod, "no_doc")
	if noDoc.Func.Doc != "" {
		t.Fatalf("expected empty doc for no_doc, got %q", noDoc.Func.Doc)
	}

	// Comment directly above first declaration without blank line must NOT become module header.
	noHdr := "# Directly on fn\nto only_fn\n    -> 1\nend\n"
	if got := extractModuleHeaderComment(splitLinesNormalized(noHdr)); got != "" {
		t.Fatalf("expected empty module header when attached to first decl, got %q", got)
	}
}

func TestDocLiveReloadAndEaseStdSemantics(t *testing.T) {
	// 1. EASE_STD=0 / false disables overrides.
	tmpDir := t.TempDir()
	extraPath := filepath.Join(tmpDir, "extra_mod.ease")
	if err := os.WriteFile(extraPath, []byte("# Extra mod\n\nto ping\n    -> 1\nend\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EASE_STD", "0")
	if slices.Contains(ListStdModules(), "extra_mod") {
		t.Fatal("EASE_STD=0 must disable override directory scanning")
	}
	t.Setenv("EASE_STD", "false")
	if slices.Contains(ListStdModules(), "extra_mod") {
		t.Fatal("EASE_STD=false must disable override directory scanning")
	}

	// 2. EASE_STD=<dir> discovers extra modules and overrides existing ones.
	screenPath := filepath.Join(tmpDir, "screen.ease")
	v1 := "# Header v1\n\ndef Mode = \"a\" | \"b\"\n\n# First description\nto draw target item\n    screen_draw target item\nend\n"
	if err := os.WriteFile(screenPath, []byte(v1), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EASE_STD", tmpDir)
	if !slices.Contains(ListStdModules(), "extra_mod") {
		t.Fatal("expected extra_mod to be discovered via EASE_STD")
	}

	doc1, err := LoadModuleDoc("screen")
	if err != nil {
		t.Fatalf("LoadModuleDoc v1 failed: %v", err)
	}
	if doc1.Doc != "Header v1" {
		t.Fatalf("expected Header v1, got %q", doc1.Doc)
	}
	d1, _ := LookupDocSymbol(doc1, "draw")
	if d1.Func.Doc != "First description" {
		t.Fatalf("expected First description, got %q", d1.Func.Doc)
	}

	// 3. Modify EASE_STD file inside the SAME Go test process — zero caching allowed.
	v2 := "# Header v2\n\ndef Mode = \"a\" | \"c\"\n\ndef Extra\n    name = text\nend\n\n# Second description\nto draw target item\n    screen_draw target item\nend\n\n# Brand new helper\nto helper x returns number\n    -> x\nend\n"
	if wErr := os.WriteFile(screenPath, []byte(v2), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	doc2, err := LoadModuleDoc("screen")
	if err != nil {
		t.Fatalf("LoadModuleDoc v2 failed: %v", err)
	}
	if doc2.Doc != "Header v2" {
		t.Fatalf("expected Header v2 after live edit, got %q", doc2.Doc)
	}
	m2, _ := LookupDocSymbol(doc2, "Mode")
	if !slices.Contains(m2.Union.Variants, `"c"`) {
		t.Fatalf("expected updated Mode union variant \"c\", got %v", m2.Union.Variants)
	}
	e2, ok := LookupDocSymbol(doc2, "Extra")
	if !ok || !e2.Record.Fields[0].Required {
		t.Fatalf("expected Extra.name to be required after live edit, got %+v", e2)
	}
	d2, _ := LookupDocSymbol(doc2, "draw")
	if d2.Func.Doc != "Second description" {
		t.Fatalf("expected Second description after live edit, got %q", d2.Func.Doc)
	}
	if _, ok := LookupDocSymbol(doc2, "helper"); !ok {
		t.Fatal("expected helper function after live edit")
	}

	// 4. EASE_STD=1 and EASE_STD=true resolve to local "std" directory.
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	localRoot := t.TempDir()
	localStd := filepath.Join(localRoot, "std")
	if mkErr := os.MkdirAll(localStd, 0o755); mkErr != nil {
		t.Fatal(mkErr)
	}
	if wrErr := os.WriteFile(filepath.Join(localStd, "local_only.ease"), []byte("# Local std\n\nto ok\n    -> 1\nend\n"), 0o644); wrErr != nil {
		t.Fatal(wrErr)
	}
	if chErr := os.Chdir(localRoot); chErr != nil {
		t.Fatal(chErr)
	}
	defer func() { _ = os.Chdir(cwd) }()

	for _, val := range []string{"1", "true"} {
		t.Setenv("EASE_STD", val)
		if !slices.Contains(ListStdModules(), "local_only") {
			t.Fatalf("expected EASE_STD=%s to scan local ./std directory", val)
		}
	}
}

func TestDocFieldCommentsAndQuoteAwareness(t *testing.T) {
	src := `# Camera module

def Cam
    # World origin
    pos = 0
    fov = 70  # Vertical FOV in degrees
    # Above note
    tint = "#0f172a"  # Background hex
    bare = "#ffffff"
end
`
	prog, err := ParseProgram(src)
	if err != nil {
		t.Fatalf("ParseProgram failed: %v", err)
	}
	mod := BuildModuleDocFromAST("cam", src, prog)
	sym, ok := LookupDocSymbol(mod, "Cam")
	if !ok || sym.Record == nil {
		t.Fatal("expected Cam record")
	}
	got := make(map[string]string, len(sym.Record.Fields))
	for _, f := range sym.Record.Fields {
		got[f.Name] = f.Doc
	}
	if got["pos"] != "World origin" {
		t.Fatalf("pos doc = %q, want %q", got["pos"], "World origin")
	}
	if got["fov"] != "Vertical FOV in degrees" {
		t.Fatalf("fov doc = %q, want %q", got["fov"], "Vertical FOV in degrees")
	}
	if got["tint"] != "Above note\nBackground hex" {
		t.Fatalf("tint doc = %q, want %q", got["tint"], "Above note\nBackground hex")
	}
	if got["bare"] != "" {
		t.Fatalf("bare hex string must not be parsed as comment, got %q", got["bare"])
	}
	rendered := RenderDocSymbol(sym)
	if !strings.Contains(rendered, "# Vertical FOV in degrees") || !strings.Contains(rendered, "# Background hex") {
		t.Fatalf("expected field comments in rendered record:\n%s", rendered)
	}
}

func TestDocFileModulesAndParseDocTarget(t *testing.T) {
	cases := []struct {
		args    []string
		wantMod string
		wantSym string
	}{
		{[]string{"./v2.player.ease"}, "./v2.player.ease", ""},
		{[]string{"./v2.player.ease", "move"}, "./v2.player.ease", "move"},
		{[]string{"./v2.player.ease.Player"}, "./v2.player.ease", "Player"},
		{[]string{"./v2.player.ease:move"}, "./v2.player.ease", "move"},
		{[]string{"screen.Sprite"}, "screen", "Sprite"},
		{[]string{"screen:draw"}, "screen", "draw"},
	}
	for _, tc := range cases {
		m, s := ParseDocTarget(tc.args)
		if m != tc.wantMod || s != tc.wantSym {
			t.Errorf("ParseDocTarget(%v) = (%q, %q), want (%q, %q)", tc.args, m, s, tc.wantMod, tc.wantSym)
		}
	}

	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "v2.player.ease")
	src := `# Player helpers

def Player
    hp = 100  # Hit points
end

# Heal player by amount
to heal amount returns number
    -> amount
end
`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	mod, err := LoadFileModuleDoc(path)
	if err != nil {
		t.Fatalf("LoadFileModuleDoc failed: %v", err)
	}
	if mod.Doc != "Player helpers" || len(mod.Records) != 1 || len(mod.Functions) != 1 {
		t.Fatalf("unexpected file ModuleDoc: %+v", mod)
	}
	if mod.Records[0].Fields[0].Doc != "Hit points" {
		t.Fatalf("expected inline field doc, got %q", mod.Records[0].Fields[0].Doc)
	}

	// Syntax error in local file fails loudly.
	badPath := filepath.Join(tmpDir, "broken.ease")
	if wErr := os.WriteFile(badPath, []byte("to broken\n"), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	if _, lErr := LoadFileModuleDoc(badPath); lErr == nil {
		t.Fatal("expected error for broken local file")
	}
}

func TestDocStrictEaseStdValidation(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does_not_exist")
	t.Setenv("EASE_STD", missing)
	if _, err := ListStdModuleSummaries(); err == nil {
		t.Fatal("expected strict error for missing EASE_STD directory in ListStdModuleSummaries")
	}
	if _, err := LoadModuleDoc("screen"); err == nil {
		t.Fatal("expected strict error for missing EASE_STD directory in LoadModuleDoc")
	}

	// File instead of directory must also fail strictly.
	notDir := filepath.Join(t.TempDir(), "file.txt")
	if wErr := os.WriteFile(notDir, []byte("hi"), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	t.Setenv("EASE_STD", notDir)
	if _, err := LoadModuleDoc("screen"); err == nil {
		t.Fatal("expected strict error when EASE_STD points to a regular file")
	}

	// Runtime non-strict loader falls back cleanly to embedded modules.
	if !slices.Contains(ListStdModules(), "screen") {
		t.Fatal("expected non-strict ListStdModules to fall back to embedded screen module")
	}
}

func TestDocSymbolCollisions(t *testing.T) {
	// Ease parser rejects const+func collisions at parse time; verify LookupDocSymbols
	// and RenderDocSymbols never silently drop duplicates if a ModuleDoc contains them.
	mod := &ModuleDoc{
		Name: "dup",
		Functions: []FuncDoc{
			{Name: "item", ReturnType: "number", Capability: CapPure, Doc: "Item builder"},
		},
		Consts: []ConstDoc{
			{Name: "item", Value: "42"},
		},
	}
	matches := LookupDocSymbols(mod, "item")
	if len(matches) != 2 {
		t.Fatalf("expected 2 colliding symbols for item, got %d (%+v)", len(matches), matches)
	}
	if matches[0].Kind != "function" || matches[1].Kind != "const" {
		t.Fatalf("unexpected deterministic order: %s, %s", matches[0].Kind, matches[1].Kind)
	}
	rendered := RenderDocSymbols("dup", "item", matches)
	if !strings.Contains(rendered, `Note: 2 symbols named "item"`) || !strings.Contains(rendered, "---") {
		t.Fatalf("expected collision notice in text output:\n%s", rendered)
	}
}

func TestLSPHoverUsesModuleDoc(t *testing.T) {
	t.Setenv("EASE_STD", "")
	src := `import screen

to demo
    sp = screen.Sprite with alpha = 0.5
    screen:draw (screen.Screen with fps = 60) sp
end
`
	// Hover on `screen` module alias uses live header from std/screen.ease (not deleted stdModuleDocs).
	modHover := HoverForURI("file:///demo.ease", src, LSPPosition{Line: 0, Character: 8})
	if modHover == nil || !strings.Contains(modHover.Contents.Value, "2D and 3D windowing") {
		t.Fatalf("expected module header hover from std/screen.ease, got %+v", modHover)
	}
	// Hover on `screen:draw` shows doc comment and capability from ModuleDoc.
	drawHover := HoverForURI("file:///demo.ease", src, LSPPosition{Line: 4, Character: 12})
	if drawHover == nil || !strings.Contains(drawHover.Contents.Value, "Sprite") || !strings.Contains(drawHover.Contents.Value, "`media`") {
		t.Fatalf("expected ModuleDoc hover for screen:draw, got %+v", drawHover)
	}
	// Hover on `alpha` field inside `with` block uses lspInferExprType.
	fieldHover := HoverForURI("file:///demo.ease", src, LSPPosition{Line: 3, Character: 29})
	if fieldHover == nil || !strings.Contains(fieldHover.Contents.Value, "Sprite.alpha") {
		t.Fatalf("expected field hover for Sprite.alpha, got %+v", fieldHover)
	}
}
