package ease

import (
	"slices"
	"testing"
)

func TestWalkAllStmtAndExprChildren(t *testing.T) {
	id := func(name string) *IdentExpr { return &IdentExpr{Name: name} }

	stmts := []Stmt{
		&StepBlock{Body: []Stmt{&SayStmt{Value: id("step_say")}}},
		&ConstDeclStmt{Name: "c", Value: id("const_val")},
		&AssignStmt{Name: "a", Value: id("assign_val")},
		&ReturnStmt{Value: id("ret_val")},
		&ExprStmt{Expression: id("expr_stmt")},
		&LoopStmt{Iterable: id("loop_iter"), Body: []Stmt{&LoopStopStmt{}, &VoidReturnStmt{}}},
		&TakeStmt{Inbox: id("take_inbox"), Body: []Stmt{&SayStmt{Value: id("take_say")}}},
		&CheckGuardStmt{
			Cond: id("guard_cond"),
			Rules: []CheckRule{
				{Cond: id("rule_cond"), Action: &ReturnStmt{Value: id("rule_act")}},
			},
			Body:     []Stmt{&SayStmt{Value: id("guard_body")}},
			ElseBody: []Stmt{&SayStmt{Value: id("guard_else")}},
		},
		&MatchStmt{
			Target: id("match_stmt_target"),
			Arms: []MatchArmStmt{
				{Action: &ReturnStmt{Value: id("match_arm_act")}, Body: []Stmt{&SayStmt{Value: id("match_arm_body")}}},
			},
			ElseBody: []Stmt{&SayStmt{Value: id("match_stmt_else")}},
		},
		&CheckIsStmt{Actual: id("is_actual"), Expected: id("is_expected")},
		&CheckIsNotStmt{Actual: id("isnot_actual"), Unexpected: id("isnot_unexpected")},
		&CheckCondStmt{Condition: id("check_cond")},
		&CheckIsErrorStmt{Expression: id("check_is_err")},
		&SpawnStmt{Call: &CallExpr{Callee: "worker", Args: []Expr{id("spawn_arg")}}},
		&ExprStmt{Expression: &InterpStringExpr{Parts: []InterpPart{{IsExpr: false, Text: "hi"}, {IsExpr: true, Expr: id("interp_expr")}}}},
		&ExprStmt{Expression: &SequenceExpr{Elements: []Expr{id("seq_el")}}},
		&ExprStmt{Expression: &TypedSequenceExpr{Rows: [][]WithFieldUpdate{{{Name: "f", Value: id("tseq_val")}}}}},
		&ExprStmt{Expression: &MapExpr{Entries: []MapEntryExpr{{Key: id("map_k"), Value: id("map_v")}}}},
		&ExprStmt{Expression: &GridExpr{WidthExpr: id("grid_w"), HeightExpr: id("grid_h"), FillExpr: id("grid_f"), Rows: [][]Expr{{id("grid_cell")}}}},
		&ExprStmt{Expression: &UnaryExpr{Op: "-", Right: id("unary_r")}},
		&ExprStmt{Expression: &TypeCheckExpr{Target: id("tc_target")}},
		&ExprStmt{Expression: &CastExpr{Target: id("cast_target"), Fallback: id("cast_fb")}},
		&ExprStmt{Expression: &BinaryExpr{Left: id("bin_l"), Op: "+", Right: id("bin_r")}},
		&ExprStmt{Expression: &FieldExpr{Target: id("field_target"), Field: "x"}},
		&ExprStmt{Expression: &WithExpr{Base: id("with_base"), Updates: []WithFieldUpdate{{Name: "f", Value: id("with_val")}}}},
		&ExprStmt{Expression: &WhereExpr{Target: id("where_target"), Conditions: []Expr{id("where_cond")}}},
		&ExprStmt{Expression: &ProjectExpr{Source: id("proj_src"), Body: id("proj_body")}},
		&ExprStmt{Expression: &QuantifierExpr{Source: id("quant_src"), Cond: id("quant_cond")}},
		&ExprStmt{Expression: &UpdateExpr{
			Target:  id("upd_target"),
			Where:   id("upd_where"),
			Index:   id("upd_i1"),
			Index2:  id("upd_i2"),
			Val:     id("upd_val"),
			Updates: []WithFieldUpdate{{Name: "f", Value: id("upd_field")}},
		}},
		&ExprStmt{Expression: &SortByExpr{Target: id("sort_target"), Keys: []Expr{id("sort_key")}}},
		&ExprStmt{Expression: &LookupExpr{Target: id("lkp_target"), Index: id("lkp_i1"), Index2: id("lkp_i2"), Fallback: id("lkp_fb")}},
		&ExprStmt{Expression: &MatchExpr{
			Target:    id("me_target"),
			Arms:      []MatchArmExpr{{Value: id("me_arm")}},
			ElseBody:  []Stmt{&SayStmt{Value: id("me_else_stmt")}},
			ElseValue: id("me_else_val"),
		}},
		&ExprStmt{Expression: &SwarmLoopExpr{Iterable: id("swarm_iter"), Body: id("swarm_body")}},
		&ExprStmt{Expression: &NumberConstraintExpr{Bounds: []NumberBound{{Op: ">=", Value: id("num_bound")}}}},
		&ExprStmt{Expression: &TextPatternExpr{Segments: []TextPatternSegment{{IsExpr: false, Literal: "a"}, {IsExpr: true, TypeRef: id("txt_ref")}}}},
		&ExprStmt{Expression: &NumberExpr{Value: 1}},
		&ExprStmt{Expression: &StringExpr{Value: "s"}},
		&ExprStmt{Expression: &BoolExpr{Value: true}},
		&ExprStmt{Expression: &InboxExpr{ElemType: "number"}},
	}

	seen := map[string]bool{}
	ok := walkStmts(stmts, nil, func(e Expr) bool {
		if ex, isID := e.(*IdentExpr); isID {
			seen[ex.Name] = true
		}
		return true
	})
	if !ok {
		t.Fatal("expected walkStmts to return true")
	}

	want := []string{
		"step_say", "const_val", "assign_val", "ret_val", "expr_stmt",
		"loop_iter", "take_inbox", "take_say",
		"guard_cond", "rule_cond", "rule_act", "guard_body", "guard_else",
		"match_stmt_target", "match_arm_act", "match_arm_body", "match_stmt_else",
		"is_actual", "is_expected", "isnot_actual", "isnot_unexpected", "check_cond", "check_is_err",
		"spawn_arg", "interp_expr", "seq_el", "tseq_val", "map_k", "map_v",
		"grid_w", "grid_h", "grid_f", "grid_cell",
		"unary_r", "tc_target", "cast_target", "cast_fb", "bin_l", "bin_r",
		"field_target", "with_base", "with_val", "where_target", "where_cond",
		"proj_src", "proj_body", "quant_src", "quant_cond",
		"upd_target", "upd_where", "upd_i1", "upd_i2", "upd_val", "upd_field",
		"sort_target", "sort_key", "lkp_target", "lkp_i1", "lkp_i2", "lkp_fb",
		"me_target", "me_arm", "me_else_stmt", "me_else_val",
		"swarm_iter", "swarm_body", "num_bound", "txt_ref",
	}
	for _, w := range want {
		if !seen[w] {
			t.Errorf("walkStmts missed child sentinel %q", w)
		}
	}
}

func TestWalkNilSafety(t *testing.T) {
	if !walkStmt(nil, func(Stmt) bool { t.Fatal("unexpected stmt"); return true }, func(Expr) bool { t.Fatal("unexpected expr"); return true }) {
		t.Fatal("walkStmt(nil) should return true")
	}
	if !walkExpr(nil, func(Stmt) bool { t.Fatal("unexpected stmt"); return true }, func(Expr) bool { t.Fatal("unexpected expr"); return true }) {
		t.Fatal("walkExpr(nil) should return true")
	}
	// Typed-nil Call inside SpawnStmt must not invoke onExpr with a typed-nil Expr.
	ok := walkStmt(&SpawnStmt{Call: nil}, nil, func(e Expr) bool {
		t.Fatalf("unexpected onExpr call for nil SpawnStmt.Call: %#v", e)
		return true
	})
	if !ok {
		t.Fatal("expected true for SpawnStmt with nil Call")
	}
}

func TestWalkEarlyStop(t *testing.T) {
	t.Run("stop on stmt", func(t *testing.T) {
		stmts := []Stmt{
			&LoopStmt{
				Iterable: &IdentExpr{Name: "child"},
				Body:     []Stmt{&SayStmt{Value: &IdentExpr{Name: "nested"}}},
			},
			&SayStmt{Value: &IdentExpr{Name: "sibling"}},
		}
		var visited []string
		ok := walkStmts(stmts, func(st Stmt) bool {
			if _, isLoop := st.(*LoopStmt); isLoop {
				visited = append(visited, "loop")
				return false
			}
			visited = append(visited, "other_stmt")
			return true
		}, func(e Expr) bool {
			visited = append(visited, "expr")
			return true
		})
		if ok {
			t.Fatal("expected early stop to return false")
		}
		if !slices.Equal(visited, []string{"loop"}) {
			t.Fatalf("visited=%v, want [loop]", visited)
		}
	})

	t.Run("stop on expr", func(t *testing.T) {
		expr := &BinaryExpr{
			Left:  &IdentExpr{Name: "stop_here"},
			Right: &IdentExpr{Name: "never_reached"},
		}
		var visited []string
		ok := walkExpr(expr, nil, func(e Expr) bool {
			if id, isID := e.(*IdentExpr); isID {
				visited = append(visited, id.Name)
				return id.Name != "stop_here"
			}
			return true
		})
		if ok {
			t.Fatal("expected early stop to return false")
		}
		if !slices.Equal(visited, []string{"stop_here"}) {
			t.Fatalf("visited=%v, want [stop_here]", visited)
		}
	})
}
