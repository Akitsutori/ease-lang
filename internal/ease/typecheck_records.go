package ease

import (
	"fmt"
	"strings"
)

func (v *typeValidator) checkGridFieldAccess(ex *FieldExpr) error {
	switch ex.Field {
	case "x", "y":
		return nil
	case "width", "height":
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Grid has no field '.%s'", ex.Field),
			"Use '<grid>.x' and '<grid>.y' to read grid dimensions.",
		)
	case "index":
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Grid has no field '.%s'", ex.Field),
			"'.index' is not available on grids; use 'it.x' and 'it.y' inside a grid loop.",
		)
	default:
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Grid has no field '.%s'", ex.Field),
			"Grids only have '.x' and '.y' fields; use 'get <grid> <x> <y>' to read a cell.",
		)
	}
}

func (v *typeValidator) checkRecordMapOrGridFieldUpdate(recName, fieldName string, def Expr, valSt varTypeState, line, col int) error {
	var want string
	switch defEx := def.(type) {
	case *MapExpr:
		if valSt.isMap() && valSt.mapKeyType == defEx.KeyType && valSt.listElemType == defEx.ValType {
			return nil
		}
		want = fmt.Sprintf("map of %s by %s", defEx.ValType, defEx.KeyType)
	case *GridExpr:
		if valSt.isGrid() && (defEx.ElemType == "" || valSt.listElemType == "" || valSt.listElemType == "any" || valSt.listElemType == defEx.ElemType) {
			return nil
		}
		want = fmt.Sprintf("grid of %s", defEx.ElemType)
	default:
		return nil
	}
	got := v.staticConcreteType(valSt)
	if got == "" {
		got = "incompatible value"
	}
	return newError(
		"TypeError",
		line,
		col,
		v.source,
		fmt.Sprintf("Field '%s.%s' expected %s, got %s", recName, fieldName, want, got),
		fmt.Sprintf("Assign a '%s' to field %q.", want, fieldName),
	)
}

func (v *typeValidator) checkFieldAccessOnState(st varTypeState, varName string, ex *FieldExpr) error {
	if st.isGridCell {
		if ex.Field == "x" || ex.Field == "y" || ex.Field == "value" {
			return nil
		}
		hint := "Grid cell 'it' only has fields 'it.x', 'it.y', and 'it.value'."
		if ex.Field == "index" {
			hint = "'it.index' is not available on grids; use 'it.x' and 'it.y' for 1-based cell coordinates."
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Grid cell 'it' has no field %q", ex.Field),
			hint,
		)
	}
	if st.isGrid() {
		return v.checkGridFieldAccess(ex)
	}
	if st.isMapEntry {
		if ex.Field == "key" || ex.Field == "value" {
			return nil
		}
		hint := "Map iteration entry 'it' only has fields 'it.key' and 'it.value'."
		if ex.Field == "index" {
			hint = "'it.index' is not available on unordered maps; use 'it.key' and 'it.value'."
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Map iteration entry 'it' has no field %q", ex.Field),
			hint,
		)
	}
	if st.isMap() {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot access field '.%s' on a map", ex.Field),
			fmt.Sprintf("Use 'get <map> %q' to look up a key in a map.", ex.Field),
		)
	}
	if st.listElemType != "" {
		if ex.Field == "index" && v.loopDepth > 0 {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"Cannot access field '.index' on a list",
				"Lists have no '.index' field; use 'it.index' for the 1-based loop position or 'count <list>' for length.",
			)
		}
		if idxSt, ok := v.lookupVar(ex.Field); ok && (idxSt.exactBaseType == "number" || (idxSt.isParam && idxSt.exactBaseType == "" && idxSt.exactRecord == "" && idxSt.listElemType == "" && idxSt.unionName == "")) {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("Cannot access field '.%s' on a list", ex.Field),
				fmt.Sprintf("To index a list by variable %q, use 1-based dynamic indexing: '.(%s)' (e.g. 'xs.(%s)').", ex.Field, ex.Field, ex.Field),
			)
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot access field '.%s' on a list", ex.Field),
			"Lists only support 1-based positional indexing ('.1' or '.(expr)').",
		)
	}
	if st.exactRecord != "" {
		if defDecl, ok := v.defs[st.exactRecord]; ok && !hasDefField(defDecl, ex.Field) {
			fieldNames := make([]string, len(defDecl.Fields))
			for i, f := range defDecl.Fields {
				fieldNames[i] = f.Name
			}
			fieldHint := fmt.Sprintf("Available fields on %s: %s.", st.exactRecord, defFieldNames(defDecl))
			if suggestion := closestTypeName(ex.Field, fieldNames); suggestion != "" {
				fieldHint = fmt.Sprintf("Did you mean %q? %s", suggestion, fieldHint)
			}
			if ex.Field == "index" && v.loopDepth > 0 {
				fieldHint = "Note: '.index' is only available directly on the loop variable 'it' ('it.index'), not on copied variables. " + fieldHint
			}
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("%s has no field %q", st.exactRecord, ex.Field),
				fieldHint,
			)
		}
		return nil
	}
	if st.exactNonRecord {
		msg := fmt.Sprintf("Cannot read field '.%s' on non-record value", ex.Field)
		hint := fmt.Sprintf("Narrow the value with '<var> is <Record>' before accessing '.%s'.", ex.Field)
		if varName != "" {
			msg = fmt.Sprintf("Cannot read field '.%s' on non-record variable %q", ex.Field, varName)
			hint = fmt.Sprintf("Narrow %q with '%s is <Record>' before accessing '.%s'.", varName, varName, ex.Field)
		}
		if ex.Field == "index" && v.loopDepth > 0 {
			hint = "Note: '.index' is only available directly on the loop variable 'it' ('it.index'), not on copied variables. " + hint
		}
		return newError("TypeError", ex.Line, ex.Col, v.source, msg, hint)
	}
	if st.unionName != "" && varName != "" {
		recOpts := v.unionRecordNames(st.unionName)
		hint := fmt.Sprintf("Union %q has no record variants.", st.unionName)
		if len(recOpts) > 0 {
			hint = fmt.Sprintf("Narrow %q first (e.g. 'check %s is %s -> ...').", varName, varName, recOpts[0])
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot read field '.%s' on union variable %q (%s) before narrowing", ex.Field, varName, st.unionName),
			hint,
		)
	}
	if len(st.excludedRecords) > 0 && varName != "" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot read field '.%s' on un-narrowed variable %q", ex.Field, varName),
			fmt.Sprintf("Narrow %q with '%s is <Record>' before accessing '.%s'.", varName, varName, ex.Field),
		)
	}
	return nil
}

func (v *typeValidator) checkRecordWithUpdates(recName string, updates []WithFieldUpdate, fallbackLine, fallbackCol int) error {
	d := v.defs[recName]
	if d == nil {
		return nil
	}
	fieldByName := make(map[string]DefField, len(d.Fields))
	for _, f := range d.Fields {
		fieldByName[f.Name] = f
	}
	modPrefix := ""
	if dot := strings.IndexByte(recName, '.'); dot >= 0 {
		modPrefix = recName[:dot+1]
	}

	for _, upd := range updates {
		line, col := upd.Line, upd.Col
		if line == 0 {
			line, col = fallbackLine, fallbackCol
		}
		f, ok := fieldByName[upd.Name]
		if !ok {
			return newError(
				"TypeError",
				line,
				col,
				v.source,
				fmt.Sprintf("%s has no field %q", recName, upd.Name),
				fmt.Sprintf("Available fields on %s: %s.", recName, defFieldNames(d)),
			)
		}

		valSt := v.inferExprTypeState(upd.Value)
		if !hasConcreteTypeInfo(valSt) {
			continue
		}

		// 1. Inline or named union field constraint.
		if len(f.Allowed) > 0 {
			if variants, label, ok := v.fieldUnionVariants(recName, f.Name); ok && len(variants) > 0 {
				if err := v.checkValueAgainstUnionVariants(upd.Value, valSt, variants, label, line, col); err != nil {
					return err
				}
				if err := v.checkNonLiteralMatchesUnion(upd.Value, valSt, variants, label, line, col); err != nil {
					return err
				}
			}
			continue
		}
		if id, isId := f.Default.(*IdentExpr); isId {
			uName := ""
			if modPrefix != "" && len(v.resolvedUnions[modPrefix+id.Name]) > 0 {
				uName = modPrefix + id.Name
			} else if len(v.resolvedUnions[id.Name]) > 0 {
				uName = id.Name
			}
			if uName != "" {
				if err := v.checkValueAgainstUnionVariants(upd.Value, valSt, v.resolvedUnions[uName], uName, line, col); err != nil {
					return err
				}
				if err := v.checkNonLiteralMatchesUnion(upd.Value, valSt, v.resolvedUnions[uName], uName, line, col); err != nil {
					return err
				}
				continue
			}
			wantRec := ""
			if modPrefix != "" && v.defs[modPrefix+id.Name] != nil {
				wantRec = modPrefix + id.Name
			} else if v.defs[id.Name] != nil {
				wantRec = id.Name
			}
			if wantRec != "" {
				if valSt.exactBaseType != "" || valSt.listElemType != "" || valSt.inboxElemType != "" || (valSt.exactRecord != "" && valSt.exactRecord != wantRec) {
					return newError(
						"TypeError",
						line,
						col,
						v.source,
						fmt.Sprintf("Field '%s.%s' expected %s, got %s", recName, f.Name, wantRec, v.staticConcreteType(valSt)),
						fmt.Sprintf("Assign a '%s' value to field %q.", wantRec, f.Name),
					)
				}
				continue
			}
		}

		// 2. Plain default-typed or inline-constrained fields (number, text, list, bounds, patterns).
		switch defEx := f.Default.(type) {
		case *NumberConstraintExpr:
			if variants, err := v.expandUnionVariantExpr(defEx, &UnionDecl{Name: recName + "." + f.Name}, "", make(map[string]bool)); err == nil && len(variants) > 0 {
				label := recName + "." + f.Name
				if err := v.checkValueAgainstUnionVariants(upd.Value, valSt, variants, label, line, col); err != nil {
					return err
				}
				if err := v.checkNonLiteralMatchesUnion(upd.Value, valSt, variants, label, line, col); err != nil {
					return err
				}
			}
		case *TextPatternExpr:
			if variants, err := v.expandUnionVariantExpr(defEx, &UnionDecl{Name: recName + "." + f.Name}, "", make(map[string]bool)); err == nil && len(variants) > 0 {
				label := recName + "." + f.Name
				if err := v.checkValueAgainstUnionVariants(upd.Value, valSt, variants, label, line, col); err != nil {
					return err
				}
				if err := v.checkNonLiteralMatchesUnion(upd.Value, valSt, variants, label, line, col); err != nil {
					return err
				}
			}
		case *IdentExpr:
			switch defEx.Name {
			case "number":
				if (valSt.exactBaseType != "" && valSt.exactBaseType != "number") || valSt.exactRecord != "" || valSt.listElemType != "" || valSt.inboxElemType != "" {
					return newError(
						"TypeError",
						line,
						col,
						v.source,
						fmt.Sprintf("Field '%s.%s' expected number, got %s", recName, f.Name, v.staticConcreteType(valSt)),
						fmt.Sprintf("Assign a number to field %q.", f.Name),
					)
				}
			case "text":
				if (valSt.exactBaseType != "" && valSt.exactBaseType != "text") || valSt.exactRecord != "" || valSt.listElemType != "" || valSt.inboxElemType != "" {
					return newError(
						"TypeError",
						line,
						col,
						v.source,
						fmt.Sprintf("Field '%s.%s' expected text, got %s", recName, f.Name, v.staticConcreteType(valSt)),
						fmt.Sprintf("Assign text to field %q.", f.Name),
					)
				}
			}
		case *NumberExpr:
			if (valSt.exactBaseType != "" && valSt.exactBaseType != "number") || valSt.exactRecord != "" || valSt.listElemType != "" || valSt.inboxElemType != "" {
				return newError(
					"TypeError",
					line,
					col,
					v.source,
					fmt.Sprintf("Field '%s.%s' expected number, got %s", recName, f.Name, v.staticConcreteType(valSt)),
					fmt.Sprintf("Assign a number to field %q.", f.Name),
				)
			}
		case *UnaryExpr:
			if defEx.Op == "-" {
				if (valSt.exactBaseType != "" && valSt.exactBaseType != "number") || valSt.exactRecord != "" || valSt.listElemType != "" || valSt.inboxElemType != "" {
					return newError(
						"TypeError",
						line,
						col,
						v.source,
						fmt.Sprintf("Field '%s.%s' expected number, got %s", recName, f.Name, v.staticConcreteType(valSt)),
						fmt.Sprintf("Assign a number to field %q.", f.Name),
					)
				}
			}
		case *StringExpr, *InterpStringExpr:
			if (valSt.exactBaseType != "" && valSt.exactBaseType != "text") || valSt.exactRecord != "" || valSt.listElemType != "" || valSt.inboxElemType != "" {
				return newError(
					"TypeError",
					line,
					col,
					v.source,
					fmt.Sprintf("Field '%s.%s' expected text, got %s", recName, f.Name, v.staticConcreteType(valSt)),
					fmt.Sprintf("Assign text to field %q.", f.Name),
				)
			}
		case *MapExpr, *GridExpr:
			if err := v.checkRecordMapOrGridFieldUpdate(recName, f.Name, f.Default, valSt, line, col); err != nil {
				return err
			}
		case *TypedSequenceExpr, *SequenceExpr:
			wantKind := "sequence"
			if ts, ok := f.Default.(*TypedSequenceExpr); ok {
				wantKind = ts.ContainerKind()
			} else if sq, ok := f.Default.(*SequenceExpr); ok {
				wantKind = sq.ContainerKind()
			}
			gotKind := valSt.effectiveContainerKind()
			if valSt.exactBaseType != "" || valSt.exactRecord != "" || valSt.inboxElemType != "" || (gotKind != "" && gotKind != wantKind) {
				got := v.staticConcreteType(valSt)
				if got == "" {
					got = gotKind
				}
				return newError(
					"TypeError",
					line,
					col,
					v.source,
					fmt.Sprintf("Field '%s.%s' expected %s, got %s", recName, f.Name, wantKind, got),
					fmt.Sprintf("Assign a %s to field %q.", wantKind, f.Name),
				)
			}
		}
	}
	return nil
}

func (v *typeValidator) checkHashableTypeState(st varTypeState, expr Expr, containerKind string) error {
	line, col := expr.Pos()
	if st.inboxElemType != "" {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Cannot store inbox in %s; elements must be hashable", containerKind),
			"Only text, number, unions, sequences/sets/bags of hashables, and immutable def-records without inbox/map fields are allowed.",
		)
	}
	if st.listElemType == "map" && !st.isMap() {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Cannot store map in %s; elements must be hashable", containerKind),
			"Convert JSON/CSV maps into typed 'def' records or 'map of <Val> by <Key>' before storing in a set, bag, or map.",
		)
	}
	if st.isMap() {
		if err := v.checkHashableElemType(st.mapKeyType, line, col, containerKind, make(map[string]bool)); err != nil {
			return err
		}
		if err := v.checkHashableElemType(st.listElemType, line, col, containerKind, make(map[string]bool)); err != nil {
			return err
		}
		return nil
	}
	if st.exactRecord != "" {
		return v.checkHashableElemType(st.exactRecord, line, col, containerKind, make(map[string]bool))
	}
	if st.unionName != "" {
		return v.checkHashableElemType(st.unionName, line, col, containerKind, make(map[string]bool))
	}
	if st.listElemType != "" && st.listElemType != "any" {
		return v.checkHashableElemType(st.listElemType, line, col, containerKind, make(map[string]bool))
	}
	return nil
}

func (v *typeValidator) checkHashableElemType(elemType string, line, col int, ctx string, visited map[string]bool) error {
	if elemType == "" || elemType == "any" || elemType == "text" || elemType == "number" {
		return nil
	}
	if strings.HasPrefix(elemType, "map<") && strings.HasSuffix(elemType, ">") {
		if k, val, ok := splitMapTypeArgs(elemType[4 : len(elemType)-1]); ok {
			if err := v.checkHashableElemType(k, line, col, ctx, visited); err != nil {
				return err
			}
			return v.checkHashableElemType(val, line, col, ctx, visited)
		}
	}
	for _, prefix := range []string{"sequence<", "set<", "bag<", "grid<"} {
		if strings.HasPrefix(elemType, prefix) && strings.HasSuffix(elemType, ">") {
			inner := elemType[len(prefix) : len(elemType)-1]
			return v.checkHashableElemType(inner, line, col, ctx, visited)
		}
	}
	if elemType == "map" || elemType == "inbox" || elemType == "module" {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Type %q is not hashable and cannot be used in %s", elemType, ctx),
			"Only text, number, unions, sequences/sets/bags of hashables, and immutable def-records without inbox/map fields are allowed.",
		)
	}
	if visited[elemType] {
		return nil
	}
	visited[elemType] = true

	if uVars, isUnion := v.resolvedUnions[elemType]; isUnion {
		for _, vr := range uVars {
			if vr.kind == variantRecord {
				if err := v.checkHashableElemType(vr.recordName, line, col, ctx, visited); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if defDecl := v.defs[elemType]; defDecl != nil {
		for _, f := range defDecl.Fields {
			if f.Default != nil {
				fSt := v.inferExprTypeState(f.Default)
				if fSt.inboxElemType != "" {
					return newError(
						"TypeError",
						line,
						col,
						v.source,
						fmt.Sprintf("Record %q contains non-hashable inbox field %q and cannot be stored in a set or bag", elemType, f.Name),
						"Remove 'inbox' fields from records used as set or bag elements.",
					)
				}
				if fSt.listElemType == "map" {
					return newError(
						"TypeError",
						line,
						col,
						v.source,
						fmt.Sprintf("Record %q contains non-hashable map field %q and cannot be stored in a set or bag", elemType, f.Name),
						"Use typed def-records instead of raw maps in set or bag elements.",
					)
				}
				if fSt.exactRecord != "" {
					if err := v.checkHashableElemType(fSt.exactRecord, line, col, ctx, visited); err != nil {
						return err
					}
				} else if fSt.unionName != "" {
					if err := v.checkHashableElemType(fSt.unionName, line, col, ctx, visited); err != nil {
						return err
					}
				} else if fSt.listElemType != "" && fSt.listElemType != "any" {
					if err := v.checkHashableElemType(fSt.listElemType, line, col, ctx, visited); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func (v *typeValidator) checkNotBareMapEntry(e Expr) error {
	if e == nil {
		return nil
	}
	st := v.inferExprTypeState(e)
	if st.isMapEntry {
		line, col := e.Pos()
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			"Cannot use map iteration entry 'it' directly as a value",
			"Access 'it.key' or 'it.value' instead of bare 'it'.",
		)
	}
	return v.checkNotRequiredRecordPrototype(e)
}

func (v *typeValidator) computeRequiredRecordFields(prog *Program) {
	changed := true
	for changed {
		changed = false
		for _, d := range prog.Defs {
			if d.Imported {
				continue
			}
			for i := range d.Fields {
				if d.Fields[i].Required {
					continue
				}
				if v.fieldExprHasNoDefault(d.Fields[i]) {
					d.Fields[i].Required = true
					changed = true
				}
			}
		}
	}
}

func (v *typeValidator) fieldExprHasNoDefault(f DefField) bool {
	if len(f.Allowed) > 0 {
		return true
	}
	return v.exprHasNoDefault(f.Default)
}

func (v *typeValidator) exprHasNoDefault(e Expr) bool {
	if e == nil {
		return false
	}
	switch ex := e.(type) {
	case *NumberConstraintExpr, *TextPatternExpr:
		return true
	case *IdentExpr:
		noDef, _ := v.typeNameNoDefaultReason(ex.Name, false)
		return noDef
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok {
			noDef, _ := v.typeNameNoDefaultReason(id.Name+"."+ex.Field, false)
			return noDef
		}
	}
	return false
}

func (v *typeValidator) typeNameNoDefaultReason(name string, allowBaseTypes bool) (bool, string) {
	if name == "number" || name == "text" {
		if allowBaseTypes {
			return false, ""
		}
		return true, "base type has no default"
	}
	if v.defs[name] != nil {
		if v.hasRequiredFields(name) {
			return true, "record has required fields"
		}
		return false, ""
	}
	if variants, ok := v.resolvedUnions[name]; ok && len(variants) > 0 {
		return true, "union type has no implicit default"
	}
	if allowBaseTypes {
		return true, "type has no default value"
	}
	return false, ""
}

func (v *typeValidator) hasRequiredFields(recName string) bool {
	d := v.defs[recName]
	if d == nil {
		return false
	}
	for _, f := range d.Fields {
		if f.Required {
			return true
		}
	}
	return false
}

func (v *typeValidator) requiredFieldNames(recName string) []string {
	d := v.defs[recName]
	if d == nil {
		return nil
	}
	var names []string
	for _, f := range d.Fields {
		if f.Required {
			names = append(names, f.Name)
		}
	}
	return names
}

func (v *typeValidator) isRecordPrototypeExpr(e Expr) bool {
	switch ex := e.(type) {
	case *IdentExpr:
		if _, isVar := v.lookupVar(ex.Name); isVar {
			return false
		}
		return v.defs[ex.Name] != nil
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok {
			if _, isMod := v.modules[id.Name]; isMod {
				return v.defs[id.Name+"."+ex.Field] != nil
			}
		}
	}
	return false
}

func (v *typeValidator) checkRecordRequiredFieldsSet(recName string, updates []WithFieldUpdate, line, col int) error {
	d := v.defs[recName]
	if d == nil {
		return nil
	}
	set := make(map[string]bool, len(updates))
	for _, u := range updates {
		set[u.Name] = true
	}
	var missing []string
	for _, f := range d.Fields {
		if f.Required && !set[f.Name] {
			missing = append(missing, f.Name)
		}
	}
	if len(missing) > 0 {
		hint := fmt.Sprintf("Set all required fields in '%s with %s = ...'.", recName, missing[0])
		if variants, _, ok := v.fieldUnionVariants(recName, missing[0]); ok && len(variants) > 0 {
			hint = fmt.Sprintf("Set '%s' explicitly in '%s with ..., %s = <value>' (allowed: %s).", missing[0], recName, missing[0], formatUnionVariantsHint(variants))
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("%s is missing required field(s): %s", recName, strings.Join(missing, ", ")),
			hint,
		)
	}
	return nil
}

func formatUnionVariantsHint(variants []resolvedUnionVariant) string {
	const maxShown = 4
	limit := min(len(variants), maxShown)
	parts := make([]string, limit)
	for i := range limit {
		parts[i] = variants[i].display()
	}
	if len(variants) > maxShown {
		parts = append(parts, "...")
	}
	return strings.Join(parts, " | ")
}

func (v *typeValidator) checkNotRequiredRecordPrototype(e Expr) error {
	if e == nil {
		return nil
	}
	var recName string
	switch ex := e.(type) {
	case *IdentExpr:
		if _, isVar := v.lookupVar(ex.Name); !isVar && v.defs[ex.Name] != nil {
			recName = ex.Name
		}
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok {
			if _, isMod := v.modules[id.Name]; isMod {
				qual := id.Name + "." + ex.Field
				if v.defs[qual] != nil {
					recName = qual
				}
			}
		}
	}
	if recName != "" && v.hasRequiredFields(recName) {
		line, col := e.Pos()
		req := v.requiredFieldNames(recName)
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Record %q has required field(s) (%s) and cannot be used without 'with'", recName, strings.Join(req, ", ")),
			fmt.Sprintf("Instantiate it with '%s with %s = ...'.", recName, req[0]),
		)
	}
	return nil
}

func (v *typeValidator) checkJSONMapKeyType(keyType string, line, col int, ctx string) error {
	if keyType == "text" {
		return nil
	}
	if uVars, isUnion := v.resolveUnionVariantsByName(keyType); isUnion && v.unionContainsOnlyBaseType(uVars, "text") {
		return nil
	}
	return newError(
		"TypeError",
		line,
		col,
		v.source,
		fmt.Sprintf("JSON map keys must be 'text' (or a text union) in %s, got %q", ctx, keyType),
		"JSON object keys are always strings; use 'by text' for JSON-compatible maps.",
	)
}

func (v *typeValidator) staticMapKeySig(e Expr) (string, bool) {
	switch ex := e.(type) {
	case *StringExpr:
		return "S:" + ex.Value, true
	case *NumberExpr:
		val := ex.Value
		if val == 0 {
			val = 0
		}
		return fmt.Sprintf("N:%g", val), true
	case *UnaryExpr:
		if ex.Op == "-" {
			if n, ok := ex.Right.(*NumberExpr); ok {
				val := -n.Value
				if val == 0 {
					val = 0
				}
				return fmt.Sprintf("N:%g", val), true
			}
		}
	case *IdentExpr:
		if cExpr, isConst := v.constExprs[ex.Name]; isConst {
			return v.staticMapKeySig(cExpr)
		}
	}
	return "", false
}

func (v *typeValidator) inferFieldExprTypeState(ex *FieldExpr) varTypeState {
	if id, ok := ex.Target.(*IdentExpr); ok {
		if id.Name == "it" && ex.Field == "index" && v.loopDepth > 0 {
			return varTypeState{exactNonRecord: true}
		}
		if mod, isMod := v.modules[id.Name]; isMod {
			if mod.defs[ex.Field] != nil {
				return varTypeState{exactRecord: id.Name + "." + ex.Field}
			}
			if mod.unions[ex.Field] != nil {
				return varTypeState{unionName: id.Name + "." + ex.Field}
			}
			if cExpr, isConst := mod.consts[ex.Field]; isConst {
				return v.inferExprTypeState(cExpr)
			}
		}
	}
	targetSt := v.inferExprTypeState(ex.Target)
	if targetSt.isGrid() {
		if ex.Field == "x" || ex.Field == "y" {
			return varTypeState{exactNonRecord: true, exactBaseType: "number"}
		}
		return varTypeState{}
	}
	if targetSt.isGridCell {
		if ex.Field == "x" || ex.Field == "y" {
			return varTypeState{exactNonRecord: true, exactBaseType: "number"}
		}
		if ex.Field == "value" {
			return v.typeStateFromName(targetSt.gridCellElemType)
		}
		return varTypeState{}
	}
	if targetSt.isMapEntry {
		if ex.Field == "key" {
			return v.typeStateFromName(targetSt.mapEntryKeyType)
		}
		if ex.Field == "value" {
			return v.typeStateFromName(targetSt.mapEntryValType)
		}
		return varTypeState{}
	}
	if targetSt.exactRecord != "" {
		return v.inferRecordFieldTypeState(targetSt.exactRecord, ex.Field)
	}
	return varTypeState{}
}

func (v *typeValidator) inferRecordFieldTypeState(recordName, fieldName string) varTypeState {
	if variants, label, ok := v.fieldUnionVariants(recordName, fieldName); ok {
		return varTypeState{
			unionName:           v.fieldNamedUnion(recordName, fieldName),
			inlineUnionLabel:    label,
			inlineUnionVariants: variants,
		}
	}
	d := v.defs[recordName]
	if d == nil {
		return varTypeState{}
	}
	for _, f := range d.Fields {
		if f.Name != fieldName || len(f.Allowed) != 0 || f.Default == nil {
			continue
		}
		st := v.inferExprTypeState(f.Default)
		if alias, _, ok := strings.Cut(recordName, "."); ok {
			if mod, ok := v.modules[alias]; ok {
				st = prefixVarTypeState(st, alias, mod.defs, mod.unions)
			}
		}
		return st
	}
	return varTypeState{}
}
