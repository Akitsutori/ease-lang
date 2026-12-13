package main

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/analysis"
)

const (
	defaultMaxCog  = 50
	defaultMaxNest = 5
	cogRatchetStep = 10
)

var cogAnalyzer = newCogAnalyzer(cogBaselines)

func newCogAnalyzer(baselines map[string]cogBaseline) *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "easecog",
		Doc:  "enforces cognitive complexity and nesting limits with a shrinking baseline",
		Run: func(pass *analysis.Pass) (any, error) {
			return runCog(pass, baselines)
		},
	}
}

func runCog(pass *analysis.Pass, baselines map[string]cogBaseline) (any, error) {
	pkgRel := strings.TrimPrefix(pass.Pkg.Path(), "ease-lang/")
	seen := make(map[string]bool)
	var firstNonTestFile *ast.File

	for _, f := range pass.Files {
		filename := pass.Fset.Position(f.Pos()).Filename
		if strings.HasSuffix(filename, "_test.go") {
			continue
		}
		if firstNonTestFile == nil {
			firstNonTestFile = f
		}
		fileBase := filepath.Base(filename)
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			key := pkgRel + "/" + fileBase + ":" + funcSymbolName(fn)
			seen[key] = true
			cog, nest := cognitiveComplexity(fn.Body, fn.Name.Name)
			checkCogThresholds(pass, fn, key, cog, nest, baselines)
		}
	}

	if firstNonTestFile != nil {
		reportStaleBaselines(pass, firstNonTestFile.Package, pkgRel+"/", seen, baselines)
	}
	return nil, nil
}

func checkCogThresholds(pass *analysis.Pass, fn *ast.FuncDecl, key string, cog, nest int, baselines map[string]cogBaseline) {
	base, hasBase := baselines[key]
	if !hasBase {
		if cog > defaultMaxCog || nest > defaultMaxNest {
			pass.Reportf(fn.Pos(), "%s exceeds complexity limits (cog=%d > %d or nest=%d > %d)",
				key, cog, defaultMaxCog, nest, defaultMaxNest)
		}
		return
	}

	if cog > base.cog || nest > base.nest {
		pass.Reportf(fn.Pos(), "%s exceeded its baseline (cog=%d > %d or nest=%d > %d)",
			key, cog, base.cog, nest, base.nest)
		return
	}

	if cog <= defaultMaxCog && nest <= defaultMaxNest {
		pass.Reportf(fn.Pos(), "%s now fits within limits (cog=%d, nest=%d); remove its baseline entry from tools/lint/baseline.go",
			key, cog, nest)
		return
	}

	if cog <= base.cog-cogRatchetStep || nest < base.nest {
		pass.Reportf(fn.Pos(), "%s improved below baseline (cog=%d vs %d, nest=%d vs %d); lower its baseline entry in tools/lint/baseline.go",
			key, cog, base.cog, nest, base.nest)
	}
}

func reportStaleBaselines(pass *analysis.Pass, pos token.Pos, prefix string, seen map[string]bool, baselines map[string]cogBaseline) {
	var stale []string
	for key := range baselines {
		if rest, ok := strings.CutPrefix(key, prefix); ok && !strings.Contains(rest, "/") && !seen[key] {
			stale = append(stale, key)
		}
	}
	sort.Strings(stale)
	for _, key := range stale {
		pass.Reportf(pos, "stale easecog baseline entry %q (function removed or renamed; remove from tools/lint/baseline.go)", key)
	}
}

func funcSymbolName(fn *ast.FuncDecl) string {
	name := fn.Name.Name
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		return "(" + recvTypeStr(fn.Recv.List[0].Type) + ")." + name
	}
	return name
}

func recvTypeStr(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return "*" + recvTypeStr(t.X)
	default:
		return "?"
	}
}

type cogCounter struct {
	funcName string
	score    int
	maxNest  int
}

func cognitiveComplexity(body *ast.BlockStmt, funcName string) (int, int) {
	c := &cogCounter{funcName: funcName}
	c.walkBlock(body, 0)
	return c.score, c.maxNest
}

func (c *cogCounter) recordNest(n int) {
	if n > c.maxNest {
		c.maxNest = n
	}
}

func (c *cogCounter) walkBlock(b *ast.BlockStmt, nest int) {
	if b == nil {
		return
	}
	c.recordNest(nest)
	for _, s := range b.List {
		c.walkStmt(s, nest, false)
	}
}

func (c *cogCounter) walkStmt(s ast.Stmt, nest int, isElseIf bool) {
	if s == nil {
		return
	}
	switch st := s.(type) {
	case *ast.BlockStmt:
		c.walkBlock(st, nest)
	case *ast.IfStmt:
		c.walkIf(st, nest, isElseIf)
	case *ast.ForStmt:
		c.score += 1 + nest
		c.recordNest(nest + 1)
		c.score += countLogicalOps(st.Cond)
		c.walkExpr(st.Cond, nest)
		c.walkBlock(st.Body, nest+1)
	case *ast.RangeStmt:
		c.score += 1 + nest
		c.recordNest(nest + 1)
		c.walkExpr(st.X, nest)
		c.walkBlock(st.Body, nest+1)
	case *ast.SwitchStmt:
		c.score += 1 + nest
		c.recordNest(nest + 1)
		c.walkExpr(st.Tag, nest)
		c.walkBlock(st.Body, nest+1)
	case *ast.TypeSwitchStmt:
		c.score += 1 + nest
		c.recordNest(nest + 1)
		c.walkBlock(st.Body, nest+1)
	case *ast.SelectStmt:
		c.score += 1 + nest
		c.recordNest(nest + 1)
		c.walkBlock(st.Body, nest+1)
	case *ast.CaseClause:
		for _, sub := range st.Body {
			c.walkStmt(sub, nest, false)
		}
	case *ast.CommClause:
		for _, sub := range st.Body {
			c.walkStmt(sub, nest, false)
		}
	case *ast.BranchStmt:
		if st.Label != nil {
			c.score++
		}
	default:
		c.walkSimpleStmtExprs(s, nest)
	}
}

func (c *cogCounter) walkIf(st *ast.IfStmt, nest int, isElseIf bool) {
	if isElseIf {
		c.score++
	} else {
		c.score += 1 + nest
	}
	c.recordNest(nest + 1)
	c.score += countLogicalOps(st.Cond)
	c.walkExpr(st.Cond, nest)
	c.walkBlock(st.Body, nest+1)
	if st.Else == nil {
		return
	}
	if elseIf, ok := st.Else.(*ast.IfStmt); ok {
		c.walkStmt(elseIf, nest, true)
		return
	}
	c.score++
	if b, ok := st.Else.(*ast.BlockStmt); ok {
		c.walkBlock(b, nest+1)
		return
	}
	c.walkStmt(st.Else, nest+1, false)
}

func (c *cogCounter) walkSimpleStmtExprs(s ast.Stmt, nest int) {
	switch st := s.(type) {
	case *ast.ExprStmt:
		c.walkExpr(st.X, nest)
	case *ast.AssignStmt:
		for _, r := range st.Rhs {
			c.walkExpr(r, nest)
		}
	case *ast.ReturnStmt:
		for _, r := range st.Results {
			c.walkExpr(r, nest)
		}
	case *ast.DeferStmt:
		c.walkExpr(st.Call, nest)
	case *ast.GoStmt:
		c.walkExpr(st.Call, nest)
	}
}

func (c *cogCounter) walkExpr(e ast.Expr, nest int) {
	if e == nil {
		return
	}
	ast.Inspect(e, func(n ast.Node) bool {
		if fl, ok := n.(*ast.FuncLit); ok {
			c.walkBlock(fl.Body, nest+1)
			return false
		}
		if ce, ok := n.(*ast.CallExpr); ok {
			if id, ok := ce.Fun.(*ast.Ident); ok && id.Name == c.funcName {
				c.score++
			}
		}
		return true
	})
}

func countLogicalOps(e ast.Expr) int {
	var prevOp token.Token
	cnt := 0
	var walkBool func(ex ast.Expr)
	walkBool = func(ex ast.Expr) {
		switch x := ex.(type) {
		case *ast.BinaryExpr:
			if x.Op == token.LAND || x.Op == token.LOR {
				walkBool(x.X)
				if x.Op != prevOp {
					cnt++
					prevOp = x.Op
				}
				walkBool(x.Y)
				return
			}
		case *ast.ParenExpr:
			walkBool(x.X)
			return
		}
		prevOp = 0
	}
	walkBool(e)
	return cnt
}
