package main

import (
	"go/ast"
	"go/token"
	"strings"

	"golang.org/x/tools/go/analysis"
)

var ifelseAnalyzer = &analysis.Analyzer{
	Name: "easeifelse",
	Doc:  "reports unnecessary else blocks after an if body ending in return, continue, break, or goto",
	Run:  runIfElse,
}

func runIfElse(pass *analysis.Pass) (any, error) {
	for _, f := range pass.Files {
		filename := pass.Fset.Position(f.Pos()).Filename
		if strings.HasSuffix(filename, "_test.go") {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			ifStmt, ok := n.(*ast.IfStmt)
			if !ok || ifStmt.Else == nil {
				return true
			}
			elseBlock, ok := ifStmt.Else.(*ast.BlockStmt)
			if !ok {
				return true
			}
			if !blockEndsWithExit(ifStmt.Body) {
				return true
			}
			if initUsedInElse(ifStmt.Init, elseBlock) {
				return true
			}
			pass.Reportf(elseBlock.Pos(), "unnecessary else after early exit (return/continue/break/goto); unindent the else body")
			return true
		})
	}
	return nil, nil
}

func blockEndsWithExit(b *ast.BlockStmt) bool {
	if b == nil || len(b.List) == 0 {
		return false
	}
	last := b.List[len(b.List)-1]
	switch st := last.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return st.Tok == token.BREAK || st.Tok == token.CONTINUE || st.Tok == token.GOTO
	default:
		return false
	}
}

func initUsedInElse(init ast.Stmt, elseNode ast.Stmt) bool {
	if init == nil {
		return false
	}
	assign, ok := init.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE {
		return false
	}
	defined := make(map[string]bool)
	for _, lhs := range assign.Lhs {
		if id, ok := lhs.(*ast.Ident); ok && id.Name != "_" {
			defined[id.Name] = true
		}
	}
	if len(defined) == 0 {
		return false
	}
	used := false
	ast.Inspect(elseNode, func(n ast.Node) bool {
		if used {
			return false
		}
		if id, ok := n.(*ast.Ident); ok && defined[id.Name] {
			used = true
			return false
		}
		return true
	})
	return used
}
