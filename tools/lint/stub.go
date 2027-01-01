package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/analysis"
)

var stubAnalyzer = &analysis.Analyzer{
	Name: "easestub",
	Doc:  "logs non-blocking warnings for empty function/method stubs across the codebase",
	Run:  runStubWarnings,
}

func runStubWarnings(pass *analysis.Pass) (any, error) {
	pkgRel := strings.TrimPrefix(pass.Pkg.Path(), "ease-lang/")
	for _, f := range pass.Files {
		filename := pass.Fset.Position(f.Pos()).Filename
		if strings.HasSuffix(filename, "_test.go") {
			continue
		}
		fileBase := filepath.Base(filename)
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			key := pkgRel + "/" + fileBase + ":" + funcSymbolName(fn)
			line := pass.Fset.Position(fn.Pos()).Line
			if reason := classifyStubFunc(fn); reason != "" {
				fmt.Fprintf(os.Stderr, "WARN [stub]: %s (line %d) %s\n", key, line, reason)
			}
		}
	}
	return nil, nil
}

func classifyStubFunc(fn *ast.FuncDecl) string {
	if isASTMarkerMethod(fn) {
		return ""
	}
	if len(fn.Body.List) == 0 {
		return "has empty body"
	}
	if len(fn.Body.List) == 1 {
		if ret, ok := fn.Body.List[0].(*ast.ReturnStmt); ok {
			if msg := stubErrorReturnReason(ret); msg != "" {
				return msg
			}
			if docHasStubMarker(fn.Doc) {
				return "is documented as a stub/no-op"
			}
		}
	}
	return ""
}

func isASTMarkerMethod(fn *ast.FuncDecl) bool {
	if fn.Recv == nil || fn.Name == nil {
		return false
	}
	if fn.Type.Params != nil && len(fn.Type.Params.List) > 0 {
		return false
	}
	if fn.Type.Results != nil && len(fn.Type.Results.List) > 0 {
		return false
	}
	name := fn.Name.Name
	return name == "exprNode" || name == "stmtNode"
}

func docHasStubMarker(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}
	s := strings.ToLower(doc.Text())
	for _, marker := range []string{"no-op", "stub", "not implemented", "not supported", "placeholder"} {
		if strings.Contains(s, marker) {
			return true
		}
	}
	return false
}

func stubErrorReturnReason(ret *ast.ReturnStmt) string {
	for _, res := range ret.Results {
		call, ok := res.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			continue
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			continue
		}
		msg := strings.ToLower(lit.Value)
		for _, marker := range []string{"not implemented", "not supported", "only supported", "stub", "requires windows", "requires linux", "todo"} {
			if strings.Contains(msg, marker) {
				return "returns stub/platform-missing error " + lit.Value
			}
		}
	}
	return ""
}
