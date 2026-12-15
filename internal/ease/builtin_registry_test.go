package ease

import (
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"strconv"
	"testing"
)

func TestBuiltinRegistryMetadata(t *testing.T) {
	validCaps := map[Capability]bool{
		CapPure: true, CapFSRead: true, CapFSWrite: true, CapNet: true,
		CapSysExec: true, CapSysEnv: true, CapUI: true, CapMedia: true,
	}
	for name, spec := range builtinRegistry {
		if spec.Arity < 0 {
			t.Errorf("builtin %q has negative arity %d", name, spec.Arity)
		}
		if !validCaps[spec.Capability] {
			t.Errorf("builtin %q has missing or invalid Capability %q", name, spec.Capability)
		}
		if spec.InternalHint == "" {
			if spec.Sig == "" || spec.Desc == "" {
				t.Errorf("public builtin %q missing Sig or Desc", name)
			}
			continue
		}
		if spec.IsVoid && spec.VoidLabel == "" {
			t.Errorf("internal void builtin %q missing VoidLabel", name)
		}
	}
}

func TestBuiltinRegistryMatchesCallBuiltin(t *testing.T) {
	cases := extractCallBuiltinCases(t, "builtins.go")
	for name := range cases {
		if _, ok := builtinRegistry[name]; !ok {
			t.Errorf("callBuiltin handles %q, which is missing from builtinRegistry", name)
		}
	}
	for name := range builtinRegistry {
		if !cases[name] {
			t.Errorf("builtinRegistry defines %q, which has no case in Evaluator.callBuiltin", name)
		}
	}
}

func TestBuiltinRegistrySync(t *testing.T) {
	if len(builtinArities) != len(builtinRegistry) {
		t.Fatalf("len(builtinArities)=%d != len(builtinRegistry)=%d", len(builtinArities), len(builtinRegistry))
	}
	for _, name := range []string{"insert", "keys", "say"} {
		if _, ok := builtinDocs[name]; !ok {
			t.Errorf("builtinDocs missing %q", name)
		}
	}
	if _, ok := builtinRegistry["say"]; ok {
		t.Error("statement keyword 'say' must not be in builtinRegistry")
	}
	if got := len(requiredLlmsSymbols()); got != 73 {
		t.Fatalf("len(requiredLlmsSymbols())=%d, want 73 (40 keywords + 33 public builtins)", got)
	}
}

func extractCallBuiltinCases(t *testing.T, goFile string) map[string]bool {
	t.Helper()
	fset := token.NewFileSet()
	f, err := goparser.ParseFile(fset, goFile, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", goFile, err)
	}
	var sw *goast.SwitchStmt
	for _, decl := range f.Decls {
		fn, ok := decl.(*goast.FuncDecl)
		if !ok || fn.Name.Name != "callBuiltin" || fn.Body == nil {
			continue
		}
		for _, stmt := range fn.Body.List {
			if s, isSw := stmt.(*goast.SwitchStmt); isSw {
				sw = s
				break
			}
		}
	}
	if sw == nil {
		t.Fatalf("could not locate switch statement in callBuiltin")
	}
	out := make(map[string]bool)
	for _, stmt := range sw.Body.List {
		cc, ok := stmt.(*goast.CaseClause)
		if !ok {
			continue
		}
		for _, expr := range cc.List {
			bl, ok := expr.(*goast.BasicLit)
			if ok && bl.Kind == token.STRING {
				if unq, unqErr := strconv.Unquote(bl.Value); unqErr == nil {
					out[unq] = true
				}
			}
		}
	}
	return out
}
