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
	case *MatchStmt:
		return walkMatchStmt(s, onStmt, onExpr)
	case *CheckIsStmt:
		return walkExpr(s.Actual, onStmt, onExpr) && walkExpr(s.Expected, onStmt, onExpr)
	case *CheckIsNotStmt:
		return walkExpr(s.Actual, onStmt, onExpr) && walkExpr(s.Unexpected, onStmt, onExpr)
	case *CheckCondStmt:
		return walkExpr(s.Condition, onStmt, onExpr)
	case *CheckIsErrorStmt:
		return walkExpr(s.Expression, onStmt, onExpr)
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

func walkMatchStmt(s *MatchStmt, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	if !walkExpr(s.Target, onStmt, onExpr) {
		return false
	}
	for _, arm := range s.Arms {
		if arm.Action != nil && !walkStmt(arm.Action, onStmt, onExpr) {
			return false
		}
		if !walkStmts(arm.Body, onStmt, onExpr) {
			return false
		}
	}
	return walkStmts(s.ElseBody, onStmt, onExpr)
}

// walkExpr visits e and all of its child expressions and statements in pre-order.
// Returning false from onStmt or onExpr stops the walk immediately.
func walkExpr(e Expr, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	if e == nil {
		return true
	}
	if onExpr != nil && !onExpr(e) {
		return false
	}
	switch ex := e.(type) {
	case *UnaryExpr:
		return walkExpr(ex.Right, onStmt, onExpr)
	case *BinaryExpr:
		return walkExpr(ex.Left, onStmt, onExpr) && walkExpr(ex.Right, onStmt, onExpr)
	case *TypeCheckExpr:
		return walkExpr(ex.Target, onStmt, onExpr)
	case *CastExpr:
		return walkExpr(ex.Target, onStmt, onExpr) && walkExpr(ex.Fallback, onStmt, onExpr)
	case *FieldExpr:
		return walkExpr(ex.Target, onStmt, onExpr)
	case *ProjectExpr:
		return walkExpr(ex.Source, onStmt, onExpr) && walkExpr(ex.Body, onStmt, onExpr)
	case *QuantifierExpr:
		return walkExpr(ex.Source, onStmt, onExpr) && walkExpr(ex.Cond, onStmt, onExpr)
	case *SwarmLoopExpr:
		return walkExpr(ex.Iterable, onStmt, onExpr) && walkExpr(ex.Body, onStmt, onExpr)
	case *LookupExpr:
		return walkExpr(ex.Target, onStmt, onExpr) &&
			walkExpr(ex.Index, onStmt, onExpr) &&
			walkExpr(ex.Index2, onStmt, onExpr) &&
			walkExpr(ex.Fallback, onStmt, onExpr)
	case *CallExpr:
		return walkExprSlice(ex.Args, onStmt, onExpr)
	case *SequenceExpr:
		return walkExprSlice(ex.Elements, onStmt, onExpr)
	case *WhereExpr:
		return walkExpr(ex.Target, onStmt, onExpr) && walkExprSlice(ex.Conditions, onStmt, onExpr)
	case *SortByExpr:
		return walkExpr(ex.Target, onStmt, onExpr) && walkExprSlice(ex.Keys, onStmt, onExpr)
	case *WithExpr:
		return walkExpr(ex.Base, onStmt, onExpr) && walkWithUpdates(ex.Updates, onStmt, onExpr)
	case *TypedSequenceExpr:
		return walkTypedSequenceExpr(ex, onStmt, onExpr)
	case *UpdateExpr:
		return walkUpdateExpr(ex, onStmt, onExpr)
	case *GridExpr:
		return walkGridExpr(ex, onStmt, onExpr)
	case *MapExpr:
		return walkMapExpr(ex, onStmt, onExpr)
	case *InterpStringExpr:
		return walkInterpStringExpr(ex, onStmt, onExpr)
	case *MatchExpr:
		return walkMatchExpr(ex, onStmt, onExpr)
	case *NumberConstraintExpr:
		return walkNumberConstraintExpr(ex, onStmt, onExpr)
	case *TextPatternExpr:
		return walkTextPatternExpr(ex, onStmt, onExpr)
	case *NumberExpr, *StringExpr, *BoolExpr, *IdentExpr, *InboxExpr:
		return true
	}
	return true
}

func walkTypedSequenceExpr(ex *TypedSequenceExpr, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	for _, row := range ex.Rows {
		if !walkWithUpdates(row, onStmt, onExpr) {
			return false
		}
	}
	return true
}

func walkMapExpr(ex *MapExpr, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	for _, ent := range ex.Entries {
		if !walkExpr(ent.Key, onStmt, onExpr) || !walkExpr(ent.Value, onStmt, onExpr) {
			return false
		}
	}
	return true
}

func walkInterpStringExpr(ex *InterpStringExpr, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	for _, p := range ex.Parts {
		if p.IsExpr && !walkExpr(p.Expr, onStmt, onExpr) {
			return false
		}
	}
	return true
}

func walkNumberConstraintExpr(ex *NumberConstraintExpr, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	for _, b := range ex.Bounds {
		if !walkExpr(b.Value, onStmt, onExpr) {
			return false
		}
	}
	return true
}

func walkTextPatternExpr(ex *TextPatternExpr, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	for _, seg := range ex.Segments {
		if seg.IsExpr && !walkExpr(seg.TypeRef, onStmt, onExpr) {
			return false
		}
	}
	return true
}

func walkExprSlice(exprs []Expr, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	for _, ex := range exprs {
		if !walkExpr(ex, onStmt, onExpr) {
			return false
		}
	}
	return true
}

func walkWithUpdates(updates []WithFieldUpdate, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	for _, u := range updates {
		if !walkExpr(u.Value, onStmt, onExpr) {
			return false
		}
	}
	return true
}

func walkUpdateExpr(ex *UpdateExpr, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	if !walkExpr(ex.Target, onStmt, onExpr) ||
		!walkExpr(ex.Where, onStmt, onExpr) ||
		!walkExpr(ex.Index, onStmt, onExpr) ||
		!walkExpr(ex.Index2, onStmt, onExpr) ||
		!walkExpr(ex.Val, onStmt, onExpr) {
		return false
	}
	return walkWithUpdates(ex.Updates, onStmt, onExpr)
}

func walkGridExpr(ex *GridExpr, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	if !walkExpr(ex.WidthExpr, onStmt, onExpr) ||
		!walkExpr(ex.HeightExpr, onStmt, onExpr) ||
		!walkExpr(ex.FillExpr, onStmt, onExpr) {
		return false
	}
	for _, row := range ex.Rows {
		if !walkExprSlice(row, onStmt, onExpr) {
			return false
		}
	}
	return true
}

func walkMatchExpr(ex *MatchExpr, onStmt func(Stmt) bool, onExpr func(Expr) bool) bool {
	if !walkExpr(ex.Target, onStmt, onExpr) {
		return false
	}
	for _, arm := range ex.Arms {
		if !walkExpr(arm.Value, onStmt, onExpr) {
			return false
		}
	}
	return walkStmts(ex.ElseBody, onStmt, onExpr) && walkExpr(ex.ElseValue, onStmt, onExpr)
}
