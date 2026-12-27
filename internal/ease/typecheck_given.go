package ease

import (
	"fmt"
)

func (v *typeValidator) validateTestBlock(chk *CheckBlock) error {
	ts := v.pushScope()
	if !v.allowTrailingValueExpr {
		ts.isTestRoot = true
	}
	v.inTestBlock = true
	defer func() {
		v.inTestBlock = false
		v.popScope()
	}()

	if err := v.checkTestBlockGivens(chk, ts); err != nil {
		return err
	}
	if err := v.checkStmts(chk.Body, false); err != nil {
		return err
	}
	if len(chk.Givens) > 0 {
		if err := v.checkGivenBindingsUsed(chk); err != nil {
			return err
		}
		if !testBodyHasExpect(chk.Body) {
			return newError(
				"TypeError",
				chk.Line,
				chk.Col,
				v.source,
				fmt.Sprintf("Property test %q with 'given' bindings has no 'expect' assertions", chk.Title),
				"Add at least one 'expect ...' assertion inside the 'test' block.",
			)
		}
	}
	return nil
}

func (v *typeValidator) checkTestBlockGivens(chk *CheckBlock, ts *typeScope) error {
	seen := make(map[string]int, len(chk.Givens))
	for _, g := range chk.Givens {
		if prevLine, dup := seen[g.Name]; dup {
			return newError(
				"TypeError",
				g.Line,
				g.Col,
				v.source,
				fmt.Sprintf("Duplicate 'given' binding %q in test %q (already declared on line %d)", g.Name, chk.Title, prevLine),
				"Use a distinct variable name for each 'given' binding in a 'test' block.",
			)
		}
		seen[g.Name] = g.Line
		if err := v.checkNameNotCallable(g.Name, g.Line, g.Col, "given binding"); err != nil {
			return err
		}
		if _, isType := v.known[g.Name]; isType {
			return newError(
				"TypeError",
				g.Line,
				g.Col,
				v.source,
				fmt.Sprintf("Cannot name 'given' binding %q: it conflicts with a 'def' type", g.Name),
				"Choose a different binding name.",
			)
		}
		st, err := v.resolveGivenDomainTypeState(g)
		if err != nil {
			return err
		}
		st.isGiven = true
		ts.vars[g.Name] = st
	}
	return nil
}

func (v *typeValidator) resolveGivenDomainTypeState(g GivenBinding) (varTypeState, error) {
	switch ex := g.Domain.(type) {
	case *NumberConstraintExpr:
		variants, err := v.expandUnionVariantExpr(ex, &UnionDecl{Name: g.Name}, "", make(map[string]bool))
		if err != nil {
			return varTypeState{}, err
		}
		return varTypeState{
			exactBaseType:       "number",
			exactNonRecord:      true,
			inlineUnionLabel:    g.Name,
			inlineUnionVariants: variants,
		}, nil

	case *IdentExpr:
		if ex.Name == "number" || ex.Name == "text" {
			return varTypeState{
				exactBaseType:  ex.Name,
				exactNonRecord: true,
			}, nil
		}
		return v.resolveNamedGivenDomain(ex.Name, g.Line, g.Col)

	case *TypedSequenceExpr:
		if ex.ElemType != "number" && ex.ElemType != "text" {
			if _, err := v.resolveNamedGivenDomain(ex.ElemType, ex.TypeLine, ex.TypeCol); err != nil {
				return varTypeState{}, err
			}
		}
		return varTypeState{
			containerKind:    "sequence",
			listElemType:     ex.ElemType,
			listElemVariants: v.resolvedUnions[ex.ElemType],
			exactNonRecord:   true,
		}, nil

	case *FieldExpr:
		id, ok := ex.Target.(*IdentExpr)
		if !ok {
			return varTypeState{}, newError(
				"TypeError",
				g.Line,
				g.Col,
				v.source,
				"Invalid domain type in 'given' binding",
				"Use a named 'def' type, 'mod.Type', 'number', 'text', or 'number >= a and <= b'.",
			)
		}
		mod, isMod := v.modules[id.Name]
		if !isMod {
			return varTypeState{}, newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("Unknown module %q in 'given' domain %q", id.Name, id.Name+"."+ex.Field),
				"Import the module first or use a local 'def' type.",
			)
		}
		_ = mod
		qual := id.Name + "." + ex.Field
		return v.resolveNamedGivenDomain(qual, ex.Line, ex.Col)

	default:
		return varTypeState{}, newError(
			"TypeError",
			g.Line,
			g.Col,
			v.source,
			"Unsupported domain expression in 'given' binding",
			"Use a named 'def' type, 'number', 'text', or 'number >= a and <= b'.",
		)
	}
}

func (v *typeValidator) resolveNamedGivenDomain(typeName string, line, col int) (varTypeState, error) {
	if variants, ok := v.resolvedUnions[typeName]; ok {
		for _, vr := range variants {
			if vr.kind == variantRecord {
				if err := v.checkRecordGeneratable(vr.recordName, line, col, make(map[string]bool)); err != nil {
					return varTypeState{}, err
				}
			}
		}
		st := varTypeState{unionName: typeName}
		if base := inferUnionUniformBaseType(variants); base != "" {
			st.exactBaseType = base
			st.exactNonRecord = true
		}
		return st, nil
	}
	if v.defs[typeName] != nil {
		if err := v.checkRecordGeneratable(typeName, line, col, make(map[string]bool)); err != nil {
			return varTypeState{}, err
		}
		return varTypeState{exactRecord: typeName}, nil
	}
	return varTypeState{}, newError(
		"TypeError",
		line,
		col,
		v.source,
		fmt.Sprintf("Unknown domain type %q in 'given' binding", typeName),
		"Define the type with 'def', or use 'number', 'text', or 'number >= a and <= b'.",
	)
}

func inferUnionUniformBaseType(variants []resolvedUnionVariant) string {
	if len(variants) == 0 {
		return ""
	}
	allNum, allText := true, true
	for _, vr := range variants {
		switch vr.kind {
		case variantNumberLit, variantNumberRange:
			allText = false
		case variantStringLit, variantTextPattern:
			allNum = false
		case variantBaseType:
			switch vr.baseType {
			case "number":
				allText = false
			case "text":
				allNum = false
			default:
				return ""
			}
		default:
			return ""
		}
	}
	if allNum {
		return "number"
	}
	if allText {
		return "text"
	}
	return ""
}

func (v *typeValidator) checkRecordGeneratable(recName string, line, col int, seen map[string]bool) error {
	if seen[recName] {
		return nil
	}
	seen[recName] = true
	d := v.defs[recName]
	if d == nil {
		return nil
	}
	for _, f := range d.Fields {
		if _, isInbox := f.Default.(*InboxExpr); isInbox {
			return newError(
				"TypeError",
				line,
				col,
				v.source,
				fmt.Sprintf("Record %q cannot be generated by 'given' because field %q is an 'inbox'", recName, f.Name),
				"Use a record with value fields (numbers, text, unions, patterns, or nested records) in 'given' bindings.",
			)
		}
		if id, ok := f.Default.(*IdentExpr); ok {
			if v.defs[id.Name] != nil {
				if err := v.checkRecordGeneratable(id.Name, line, col, seen); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (v *typeValidator) checkGivenBindingsUsed(chk *CheckBlock) error {
	reads := make(map[string]bool)
	collectStmtReads(chk.Body, reads)
	for _, g := range chk.Givens {
		if !reads[g.Name] {
			return newError(
				"TypeError",
				g.Line,
				g.Col,
				v.source,
				fmt.Sprintf("'given' binding %q is never used in test %q", g.Name, chk.Title),
				fmt.Sprintf("Reference %q in an 'expect' assertion or setup statement, or remove the unused 'given' binding.", g.Name),
			)
		}
	}
	return nil
}

func testBodyHasExpect(stmts []Stmt) bool {
	found := false
	walkStmts(stmts, func(st Stmt) bool {
		switch st.(type) {
		case *CheckIsStmt, *CheckIsNotStmt, *CheckCondStmt:
			found = true
			return false
		}
		return true
	}, nil)
	return found
}
