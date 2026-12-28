package main

import (
	"fmt"
	"go/ast"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/analysis"
)

const (
	softMaxFuncLines  = 100
	softMaxFuncParams = 5
)

var softAnalyzer = &analysis.Analyzer{
	Name: "easesoft",
	Doc:  "logs soft warnings for functions exceeding length or parameter count guidelines",
	Run:  runSoftWarnings,
}

func runSoftWarnings(pass *analysis.Pass) (any, error) {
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
			startLine := pass.Fset.Position(fn.Body.Lbrace).Line
			endLine := pass.Fset.Position(fn.Body.Rbrace).Line
			lines := endLine - startLine + 1
			if lines > softMaxFuncLines {
				fmt.Fprintf(os.Stderr, "WARN [length]: %s has %d lines (> %d)\n", key, lines, softMaxFuncLines)
			}
			params := countFuncParams(fn.Type.Params)
			if params > softMaxFuncParams {
				fmt.Fprintf(os.Stderr, "WARN [params]: %s has %d params (> %d)\n", key, params, softMaxFuncParams)
			}
		}
	}
	return nil, nil
}

func countFuncParams(fields *ast.FieldList) int {
	if fields == nil {
		return 0
	}
	n := 0
	for _, fl := range fields.List {
		if len(fl.Names) == 0 {
			n++
		} else {
			n += len(fl.Names)
		}
	}
	return n
}
