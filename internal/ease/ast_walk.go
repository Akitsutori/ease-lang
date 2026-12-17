package ease

// walkStmts traverses stmts in pre-order, stopping immediately if onStmt or onExpr returns false.
func walkStmts(stmts []Stmt, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	for _, st := range stmts {
		if !walkStmt(st, onStmt, onExpr) {
			return false
		}
	}
	return true
}

// walkStmt visits st and all of its child statements and expressions in pre-order.
// Returning false from onStmt or onExpr stops the walk immediately.
func walkStmt(st Stmt, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	if st == nil {
		return true
	}
	if onStmt != nil && !onStmt(st) {
		return false
	}
	switch s := st.(type) {
	case *StepBlock:
		return walkStmts(s.Body, onStmt, onExpr)
	case *ConstDeclStmt:
		return walkExpr(s.Value, onStmt, onExpr)
	case *AssignStmt:
		return walkExpr(s.Value, onStmt, onExpr)
	case *SayStmt:
		return walkExpr(s.Value, onStmt, onExpr)
	case *ReturnStmt:
		return walkExpr(s.Value, onStmt, onExpr)
	case *ExprStmt:
		return walkExpr(s.Expression, onStmt, onExpr)
	case *LoopStmt:
		return walkExpr(s.Iterable, onStmt, onExpr) && walkStmts(s.Body, onStmt, onExpr)
	case *TakeStmt:
		return walkExpr(s.Inbox, onStmt, onExpr) && walkStmts(s.Body, onStmt, onExpr)
	case *CheckGuardStmt:
		return walkCheckGuardStmt(s, onStmt, onExpr)
	case *CheckIsStmt:
		return walkExpr(s.Actual, onStmt, onExpr) && walkExpr(s.Expected, onStmt, onExpr)
	case *CheckIsNotStmt:
		return walkExpr(s.Actual, onStmt, onExpr) && walkExpr(s.Unexpected, onStmt, onExpr)
	case *CheckCondStmt:
		return walkExpr(s.Condition, onStmt, onExpr)
	case *SpawnStmt:
		if s.Call != nil {
			return walkExpr(s.Call, onStmt, onExpr)
		}
	case *LoopStopStmt, *VoidReturnStmt:
		return true
	}
	return true
}

func walkCheckGuardStmt(s *CheckGuardStmt, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	if !walkExpr(s.Cond, onStmt, onExpr) {
		return false
	}
	for _, r := range s.Rules {
		if !walkExpr(r.Cond, onStmt, onExpr) {
			return false
		}
		if r.Action != nil && !walkStmt(r.Action, onStmt, onExpr) {
			return false
		}
	}
	return walkStmts(s.Body, onStmt, onExpr) && walkStmts(s.ElseBody, onStmt, onExpr)
}

// walkExpr visits e and all of its child expressions and statements in pre-order.
// Returning false from onStmt or onExpr stops the walk immediately.
func walkExpr(e Expr, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	if onExpr == nil {
		return walkExprCtrl(e, onStmt, nil)
	}
	return walkExprCtrl(e, onStmt, func(ex Expr) (bool, bool) {
		ok := onExpr(ex)
		return ok, ok
	})
}

// walkExprCtrl visits e and its children in pre-order.
// onExpr returns (descend, cont): descend=false skips e's children; cont=false stops the walk.
func walkExprCtrl(e Expr, onStmt func(Stmt) bool, onExpr func(Expr) (descend, cont bool)) bool {
	if e == nil {
		return true
	}
	if onExpr != nil {
		descend, cont := onExpr(e)
		if !cont {
			return false
		}
		if !descend {
			return true
		}
	}
	var wrap func(Expr) bool
	if onExpr != nil {
		return walkExprChildren(e, onStmt, onExpr)
	}
	_ = wrap
	return walkExprChildren(e, onStmt, nil)
}

func walkExprChildren(e Expr, onStmt func(Stmt) bool, onExpr func(Expr) (bool, bool)) bool {
	walk := func(sub Expr) bool { return walkExprCtrl(sub, onStmt, onExpr) }
	switch ex := e.(type) {
	case *UnaryExpr:
		return walk(ex.Right)
	case *BinaryExpr:
		return walk(ex.Left) && walk(ex.Right)
	case *TypeCheckExpr:
		return walk(ex.Target)
	case *CastExpr:
		return walk(ex.Target) && walk(ex.GridXExpr) && walk(ex.GridYExpr) && walk(ex.Fallback)
	case *FieldExpr:
		return walk(ex.Target)
	case *ProjectExpr:
		return walk(ex.Source) && walk(ex.Body)
	case *QuantifierExpr:
		return walk(ex.Source) && walk(ex.Cond)
	case *SwarmLoopExpr:
		return walk(ex.Iterable) && walk(ex.Body)
	case *LookupExpr:
		return walk(ex.Target) && walk(ex.Index) && walk(ex.Index2) && walk(ex.Fallback)
	case *CallExpr:
		return walkExprSliceCtrl(ex.Args, onStmt, onExpr)
	case *SequenceExpr:
		return walkExprSliceCtrl(ex.Elements, onStmt, onExpr)
	case *WhereExpr:
		return walk(ex.Target) && walkExprSliceCtrl(ex.Conditions, onStmt, onExpr)
	case *SortByExpr:
		return walk(ex.Target) && walkExprSliceCtrl(ex.Keys, onStmt, onExpr)
	case *WithExpr:
		return walk(ex.Base) && walkWithUpdatesCtrl(ex.Updates, onStmt, onExpr)
	case *TypedSequenceExpr:
		for _, row := range ex.Rows {
			if !walkWithUpdatesCtrl(row, onStmt, onExpr) {
				return false
			}
		}
		return true
	case *UpdateExpr:
		return walk(ex.Target) && walk(ex.Where) && walk(ex.Index) && walk(ex.Index2) && walk(ex.Val) && walkWithUpdatesCtrl(ex.Updates, onStmt, onExpr)
	default:
		return walkCompoundExprCtrl(e, onStmt, onExpr)
	}
}

func walkExprSliceCtrl(exprs []Expr, onStmt func(Stmt) bool, onExpr func(Expr) (bool, bool)) bool {
	for _, sub := range exprs {
		if !walkExprCtrl(sub, onStmt, onExpr) {
			return false
		}
	}
	return true
}

func walkWithUpdatesCtrl(updates []WithFieldUpdate, onStmt func(Stmt) bool, onExpr func(Expr) (bool, bool)) bool {
	for _, u := range updates {
		if !walkExprCtrl(u.Value, onStmt, onExpr) {
			return false
		}
	}
	return true
}

func walkCompoundExprCtrl(e Expr, onStmt func(Stmt) bool, onExpr func(Expr) (bool, bool)) bool {
	walk := func(sub Expr) bool { return walkExprCtrl(sub, onStmt, onExpr) }
	switch ex := e.(type) {
	case *GridExpr:
		if !walk(ex.XExpr) || !walk(ex.YExpr) || !walk(ex.FillExpr) {
			return false
		}
		for _, row := range ex.Rows {
			if !walkExprSliceCtrl(row, onStmt, onExpr) {
				return false
			}
		}
	case *MapExpr:
		for _, ent := range ex.Entries {
			if !walk(ent.Key) || !walk(ent.Value) {
				return false
			}
		}
	case *InterpStringExpr:
		for _, p := range ex.Parts {
			if p.IsExpr && !walk(p.Expr) {
				return false
			}
		}
	case *MatchExpr:
		if !walk(ex.Target) {
			return false
		}
		for _, arm := range ex.Arms {
			if !walk(arm.Value) {
				return false
			}
		}
		return walk(ex.ElseValue)
	case *NumberConstraintExpr:
		for _, b := range ex.Bounds {
			if !walk(b.Value) {
				return false
			}
		}
	case *TextPatternExpr:
		for _, seg := range ex.Segments {
			if seg.IsExpr && !walk(seg.TypeRef) {
				return false
			}
		}
	}
	return true
}
