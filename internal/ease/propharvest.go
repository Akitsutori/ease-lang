package ease

import (
	"math"
	"slices"
)

const maxHarvestedConsts = 24

type harvestedConstants struct {
	Nums         []float64
	FieldNums    map[string][]float64
	Strings      []string
	FieldStrings map[string][]string
}

func (h *harvestedConstants) addNum(v float64, field string) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return
	}
	if len(h.Nums) < maxHarvestedConsts && !slices.Contains(h.Nums, v) {
		h.Nums = append(h.Nums, v)
	}
	if field != "" {
		if h.FieldNums == nil {
			h.FieldNums = make(map[string][]float64)
		}
		if len(h.FieldNums[field]) < maxHarvestedConsts && !slices.Contains(h.FieldNums[field], v) {
			h.FieldNums[field] = append(h.FieldNums[field], v)
		}
	}
}

func (h *harvestedConstants) addStr(s string, field string) {
	if len(h.Strings) < maxHarvestedConsts && !slices.Contains(h.Strings, s) {
		h.Strings = append(h.Strings, s)
	}
	if field != "" {
		if h.FieldStrings == nil {
			h.FieldStrings = make(map[string][]string)
		}
		if len(h.FieldStrings[field]) < maxHarvestedConsts && !slices.Contains(h.FieldStrings[field], s) {
			h.FieldStrings[field] = append(h.FieldStrings[field], s)
		}
	}
}

type harvestScope struct {
	modKey string
	prog   *Program
	ev     *Evaluator
}

type harvestFuncRef struct {
	scope harvestScope
	fn    *FuncDecl
}

func harvestTestConstants(blk *CheckBlock, prog *Program, ev *Evaluator) harvestedConstants {
	var out harvestedConstants
	if blk == nil || prog == nil {
		return out
	}

	rootScope := harvestScope{modKey: "", prog: prog, ev: ev}
	visited := make(map[string]bool)
	var queue []harvestFuncRef

	enqueueCalls := func(stmts []Stmt, sc harvestScope) {
		walkStmts(stmts, nil, func(e Expr) bool {
			if call, ok := e.(*CallExpr); ok {
				if ref, found := resolveHarvestCall(call, sc); found {
					key := ref.scope.modKey + ":" + ref.fn.Name
					if !visited[key] {
						visited[key] = true
						queue = append(queue, ref)
					}
				}
			}
			return true
		})
	}

	collectConstsInStmts(blk.Body, rootScope, &out)
	enqueueCalls(blk.Body, rootScope)

	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		collectConstsInStmts(ref.fn.Body, ref.scope, &out)
		enqueueCalls(ref.fn.Body, ref.scope)
	}
	return out
}

func resolveHarvestCall(call *CallExpr, sc harvestScope) (harvestFuncRef, bool) {
	if call == nil || sc.prog == nil {
		return harvestFuncRef{}, false
	}
	if call.Module == "" {
		for _, fn := range sc.prog.Functions {
			if fn.Name == call.Callee {
				return harvestFuncRef{scope: sc, fn: fn}, true
			}
		}
		return harvestFuncRef{}, false
	}
	for _, imp := range sc.prog.Imports {
		if !imp.IsFileImport || imp.ModuleProg == nil {
			continue
		}
		alias := imp.Alias
		if alias == "" {
			alias = imp.Name
		}
		if alias != call.Module {
			continue
		}
		var modEv *Evaluator
		if sc.ev != nil {
			modEv = sc.ev.modules[alias]
		}
		nextKey := sc.modKey + "/" + alias
		nextScope := harvestScope{modKey: nextKey, prog: imp.ModuleProg, ev: modEv}
		for _, fn := range imp.ModuleProg.Functions {
			if fn.Name == call.Callee {
				return harvestFuncRef{scope: nextScope, fn: fn}, true
			}
		}
	}
	return harvestFuncRef{}, false
}

func collectConstsInStmts(stmts []Stmt, sc harvestScope, out *harvestedConstants) {
	walkStmts(stmts, nil, func(e Expr) bool {
		switch ex := e.(type) {
		case *BinaryExpr:
			switch ex.Op {
			case "<", "<=", ">", ">=", "is", "is-not":
				harvestComparisonPair(ex.Left, ex.Right, sc, out)
				harvestComparisonPair(ex.Right, ex.Left, sc, out)
			}
		case *MatchExpr:
			for _, arm := range ex.Arms {
				if len(arm.Pattern.Segments) == 1 && arm.Pattern.Segments[0].Kind == MatchSegLiteral {
					out.addStr(arm.Pattern.Segments[0].Literal, "")
				}
			}
		}
		return true
	})
}

func harvestComparisonPair(constSide, otherSide Expr, sc harvestScope, out *harvestedConstants) {
	field := ""
	if fe, ok := otherSide.(*FieldExpr); ok {
		field = fe.Field
	}
	if n, ok := evalHarvestNumber(constSide, sc); ok {
		out.addNum(n, field)
		return
	}
	if s, ok := evalHarvestString(constSide, sc); ok {
		out.addStr(s, field)
	}
}

func evalHarvestNumber(e Expr, sc harvestScope) (float64, bool) {
	switch ex := e.(type) {
	case *NumberExpr:
		return ex.Value, true
	case *UnaryExpr:
		if ex.Op == "-" {
			if v, ok := evalHarvestNumber(ex.Right, sc); ok {
				return -v, true
			}
		}
	case *IdentExpr:
		if sc.ev != nil && sc.ev.global != nil && isConstInProg(ex.Name, sc.prog) {
			if val, ok := sc.ev.global.Lookup(ex.Name); ok {
				if n, isNum := val.(float64); isNum {
					return n, true
				}
			}
		}
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok && sc.ev != nil {
			if modEv, isMod := sc.ev.modules[id.Name]; isMod && modEv.global != nil {
				if val, ok := modEv.global.Lookup(ex.Field); ok {
					if n, isNum := val.(float64); isNum {
						return n, true
					}
				}
			}
		}
	}
	return 0, false
}

func evalHarvestString(e Expr, sc harvestScope) (string, bool) {
	switch ex := e.(type) {
	case *StringExpr:
		return ex.Value, true
	case *IdentExpr:
		if sc.ev != nil && sc.ev.global != nil && isConstInProg(ex.Name, sc.prog) {
			if val, ok := sc.ev.global.Lookup(ex.Name); ok {
				if s, isStr := val.(string); isStr {
					return s, true
				}
			}
		}
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok && sc.ev != nil {
			if modEv, isMod := sc.ev.modules[id.Name]; isMod && modEv.global != nil {
				if val, ok := modEv.global.Lookup(ex.Field); ok {
					if s, isStr := val.(string); isStr {
						return s, true
					}
				}
			}
		}
	}
	return "", false
}

func isConstInProg(name string, prog *Program) bool {
	if prog == nil {
		return false
	}
	for _, st := range prog.Body {
		if cs, ok := st.(*ConstDeclStmt); ok && cs.Name == name {
			return true
		}
	}
	return false
}
