package ease

import (
	"fmt"
	"math"
	"strings"
)

func (v *typeValidator) checkValueExpr(e Expr) error {
	if err := v.checkExpr(e); err != nil {
		return err
	}
	if err := v.checkNotCondition(e); err != nil {
		return err
	}
	return v.checkNotVoidValue(e)
}

func (v *typeValidator) checkMapExpr(ex *MapExpr) error {
	if err := v.validateTypeTarget(ex.ValType, ex.ValTypeLine, ex.ValTypeCol, "map of", false); err != nil {
		return err
	}
	if err := v.validateTypeTarget(ex.KeyType, ex.KeyTypeLine, ex.KeyTypeCol, "map ... by", false); err != nil {
		return err
	}
	if err := v.checkHashableElemType(ex.KeyType, ex.KeyTypeLine, ex.KeyTypeCol, "map key", make(map[string]bool)); err != nil {
		return err
	}
	seenKeys := make(map[string]int, len(ex.Entries))
	for _, ent := range ex.Entries {
		if err := v.checkValueExpr(ent.Key); err != nil {
			return err
		}
		if err := v.checkNotBareMapEntry(ent.Key); err != nil {
			return err
		}
		if err := v.checkValueExpr(ent.Value); err != nil {
			return err
		}
		if err := v.checkNotBareMapEntry(ent.Value); err != nil {
			return err
		}
		if err := v.checkTypedElementValue(ex.KeyType, ent.Key, "use as key in", "map"); err != nil {
			return err
		}
		if err := v.checkTypedElementValue(ex.ValType, ent.Value, "store in", "map"); err != nil {
			return err
		}
		if litSig, ok := v.staticMapKeySig(ent.Key); ok {
			if prevLine, dup := seenKeys[litSig]; dup {
				return newError(
					"TypeError",
					ent.Line,
					ent.Col,
					v.source,
					fmt.Sprintf("Duplicate key in map literal (already defined at line %d)", prevLine),
					"Each key in a 'map of ... by ... with ... end' literal must be unique.",
				)
			}
			seenKeys[litSig] = ent.Line
		}
	}
	return nil
}

func (v *typeValidator) checkGridExpr(ex *GridExpr) error {
	if err := v.validateTypeTarget(ex.ElemType, ex.ElemTypeLine, ex.ElemTypeCol, "grid of", false); err != nil {
		return err
	}
	if err := v.checkGridDimensionExpr(ex.XExpr, "x"); err != nil {
		return err
	}
	if err := v.checkGridDimensionExpr(ex.YExpr, "y"); err != nil {
		return err
	}
	if len(ex.Rows) > 0 {
		if err := v.checkGridLiteralDims(ex); err != nil {
			return err
		}
		for _, row := range ex.Rows {
			if err := v.checkGridRow(ex.ElemType, row); err != nil {
				return err
			}
		}
		return nil
	}
	if ex.FillExpr != nil {
		if err := v.checkValueExpr(ex.FillExpr); err != nil {
			return err
		}
		if err := v.checkNotBareMapEntry(ex.FillExpr); err != nil {
			return err
		}
		if err := v.checkNotRequiredRecordPrototype(ex.FillExpr); err != nil {
			return err
		}
		return v.checkTypedElementValue(ex.ElemType, ex.FillExpr, "fill", "grid")
	}
	ok, reason := v.isGridElemTypeDefaultable(ex.ElemType, make(map[string]bool))
	if !ok {
		return newError(
			"TypeError",
			ex.ElemTypeLine,
			ex.ElemTypeCol,
			v.source,
			fmt.Sprintf("Type %q has no default value and requires 'with <val>' in 'grid' (%s)", ex.ElemType, reason),
			fmt.Sprintf("Provide an explicit fill value: 'grid <x> <y> of %s with <val>'.", ex.ElemType),
		)
	}
	return nil
}

func (v *typeValidator) checkGridDimensionExpr(dimExpr Expr, axis string) error {
	if err := v.checkValueExpr(dimExpr); err != nil {
		return err
	}
	if err := v.checkTypedElementValue("number", dimExpr, "set "+axis+" dimension of", "grid"); err != nil {
		return err
	}
	if val, isInt, known := v.evalStaticIntDim(dimExpr, make(map[string]bool)); known {
		if !isInt || val < 1 {
			line, col := dimExpr.Pos()
			return newError(
				"TypeError",
				line,
				col,
				v.source,
				fmt.Sprintf("Grid %s dimension must be an integer >= 1", axis),
				"Use positive integer dimensions (e.g. 'grid 10 20 of number').",
			)
		}
	}
	return nil
}

func (v *typeValidator) checkGridLiteralDims(ex *GridExpr) error {
	if xVal, isInt, known := v.evalStaticIntDim(ex.XExpr, make(map[string]bool)); known && isInt && len(ex.Rows[0]) != xVal {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Grid literal has %d column(s) per row, but header declares x = %d", len(ex.Rows[0]), xVal),
			fmt.Sprintf("Match the column count (%d) or update the header dimension.", len(ex.Rows[0])),
		)
	}
	if yVal, isInt, known := v.evalStaticIntDim(ex.YExpr, make(map[string]bool)); known && isInt && len(ex.Rows) != yVal {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Grid literal has %d row(s), but header declares y = %d", len(ex.Rows), yVal),
			fmt.Sprintf("Match the row count (%d) or update the header dimension.", len(ex.Rows)),
		)
	}
	return nil
}

func (v *typeValidator) evalStaticDimFloat(e Expr, seen map[string]bool) (float64, bool) {
	if e == nil {
		return 0, false
	}
	switch ex := e.(type) {
	case *NumberExpr:
		return ex.Value, true
	case *UnaryExpr:
		if ex.Op == "-" {
			if val, ok := v.evalStaticDimFloat(ex.Right, seen); ok {
				return -val, true
			}
		}
	case *IdentExpr:
		if seen[ex.Name] {
			return 0, false
		}
		if ce, ok := v.constExprs[ex.Name]; ok {
			seen[ex.Name] = true
			defer delete(seen, ex.Name)
			return v.evalStaticDimFloat(ce, seen)
		}
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok {
			if mod, isMod := v.modules[id.Name]; isMod {
				if ce, isConst := mod.consts[ex.Field]; isConst {
					qual := id.Name + "." + ex.Field
					if seen[qual] {
						return 0, false
					}
					seen[qual] = true
					defer delete(seen, qual)
					return v.evalStaticDimFloat(ce, seen)
				}
			}
		}
	case *BinaryExpr:
		l, lok := v.evalStaticDimFloat(ex.Left, seen)
		r, rok := v.evalStaticDimFloat(ex.Right, seen)
		if !lok || !rok {
			return 0, false
		}
		switch ex.Op {
		case "+":
			return l + r, true
		case "-":
			return l - r, true
		case "*":
			return l * r, true
		}
	}
	return 0, false
}

func (v *typeValidator) evalStaticIntDim(e Expr, seen map[string]bool) (int, bool, bool) {
	f, ok := v.evalStaticDimFloat(e, seen)
	if !ok {
		return 0, false, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
		return 0, false, true
	}
	return int(f), true, true
}

func (v *typeValidator) isGridElemTypeDefaultable(elemType string, visited map[string]bool) (bool, string) {
	if elemType == "number" || elemType == "text" {
		return true, ""
	}
	if strings.HasPrefix(elemType, "grid<") && strings.HasSuffix(elemType, ">") {
		return false, "nested grid has no default dimensions"
	}
	if strings.HasPrefix(elemType, "sequence<") ||
		strings.HasPrefix(elemType, "set<") ||
		strings.HasPrefix(elemType, "bag<") ||
		strings.HasPrefix(elemType, "map<") {
		return true, ""
	}
	if visited[elemType] {
		return false, "recursive type"
	}
	visited[elemType] = true
	defer delete(visited, elemType)
	if v.defs[elemType] != nil {
		if v.hasRequiredFields(elemType) {
			return false, "record has required fields"
		}
		return true, ""
	}
	if variants, ok := v.resolvedUnions[elemType]; ok && len(variants) > 0 {
		v0 := variants[0]
		switch v0.kind {
		case variantNumberLit, variantStringLit, variantBaseType:
			return true, ""
		case variantRecord:
			if v.hasRequiredFields(v0.recordName) {
				return false, fmt.Sprintf("first variant %q has required fields", v0.recordName)
			}
			return true, ""
		case variantNumberRange:
			return false, "constrained number domain has no default"
		case variantTextPattern:
			return false, "text pattern domain has no default"
		}
	}
	return false, "type has no default value"
}

func (v *typeValidator) checkGridRow(elemType string, row []Expr) error {
	for _, cell := range row {
		if err := v.checkValueExpr(cell); err != nil {
			return err
		}
		if err := v.checkNotBareMapEntry(cell); err != nil {
			return err
		}
		if err := v.checkTypedElementValue(elemType, cell, "store in", "grid"); err != nil {
			return err
		}
	}
	return nil
}

func (v *typeValidator) checkTypedSequenceExpr(ex *TypedSequenceExpr) error {
	for _, row := range ex.Rows {
		for _, upd := range row {
			if err := v.checkExpr(upd.Value); err != nil {
				return err
			}
			if err := v.checkNotCondition(upd.Value); err != nil {
				return err
			}
		}
	}
	cKind := ex.ContainerKind()
	requireRecord := len(ex.Rows) > 0
	if err := v.validateTypeTarget(ex.ElemType, ex.TypeLine, ex.TypeCol, cKind+" of", requireRecord); err != nil {
		return err
	}
	if cKind == "set" || cKind == "bag" {
		if err := v.checkHashableElemType(ex.ElemType, ex.TypeLine, ex.TypeCol, cKind+" of", make(map[string]bool)); err != nil {
			return err
		}
	}
	if len(ex.Rows) > 0 && v.defs[ex.ElemType] != nil {
		for _, row := range ex.Rows {
			for _, upd := range row {
				if err := v.checkNotRequiredRecordPrototype(upd.Value); err != nil {
					return err
				}
			}
			if err := v.checkRecordRequiredFieldsSet(ex.ElemType, row, ex.Line, ex.Col); err != nil {
				return err
			}
			if err := v.checkRecordWithUpdates(ex.ElemType, row, ex.Line, ex.Col); err != nil {
				return err
			}
		}
	}
	return nil
}

func (v *typeValidator) checkSequenceExpr(ex *SequenceExpr) error {
	cKind := ex.ContainerKind()
	for _, el := range ex.Elements {
		if err := v.checkValueExpr(el); err != nil {
			return err
		}
		if err := v.checkNotRequiredRecordPrototype(el); err != nil {
			return err
		}
		if cKind == "set" || cKind == "bag" {
			elSt := v.inferExprTypeState(el)
			if err := v.checkHashableTypeState(elSt, el, cKind); err != nil {
				return err
			}
		}
	}
	return nil
}

func (v *typeValidator) checkLookupExpr(ex *LookupExpr) error {
	if err := v.checkValueExpr(ex.Target); err != nil {
		return err
	}
	if err := v.checkLookupTargetShape(ex); err != nil {
		return err
	}
	if ex.Index != nil {
		if err := v.checkLookupIndex1(ex); err != nil {
			return err
		}
	}
	if ex.Index2 != nil {
		if err := v.checkValueExpr(ex.Index2); err != nil {
			return err
		}
		if err := v.checkTypedElementValue("number", ex.Index2, "use as y coordinate in", "grid"); err != nil {
			return err
		}
	}
	if ex.Fallback != nil {
		return v.checkLookupFallback(ex)
	}
	return nil
}

func (v *typeValidator) checkLookupTargetShape(ex *LookupExpr) error {
	tSt := v.inferExprTypeState(ex.Target)
	if tSt.isSetOrBag() {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot index unordered %s with '%s'", tSt.effectiveContainerKind(), ex.Kind),
			"Use 'contains <c> <item>' or convert to a sequence with 'sort <c>' first.",
		)
	}
	if tSt.isMap() && (ex.Kind == "first" || ex.Kind == "last") {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot use '%s' on unordered map", ex.Kind),
			"Use 'get <map> <key> [or <fallback>]' to look up a key, or 'keys <map>' / '<map> as bag'.",
		)
	}
	if tSt.isGrid() {
		if ex.Kind == "first" || ex.Kind == "last" {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("Cannot use '%s' on a grid", ex.Kind),
				"Use 'get <grid> <x> <y> [or <fallback>]' to look up a cell by 1-based coordinates.",
			)
		}
		if ex.Index2 == nil {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"'get' on a grid requires two coordinates: x and y",
				"Write: get <grid> <x> <y> [or <fallback>]",
			)
		}
		return nil
	}
	if ex.Index2 != nil && hasConcreteTypeInfo(tSt) {
		targetKind := v.staticConcreteType(tSt)
		if targetKind == "" {
			targetKind = "non-grid value"
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot use 2D coordinates with 'get' on %s", targetKind),
			"Two-coordinate lookup 'get <grid> <x> <y>' is only supported on grids.",
		)
	}
	return nil
}

func (v *typeValidator) checkLookupIndex1(ex *LookupExpr) error {
	if err := v.checkValueExpr(ex.Index); err != nil {
		return err
	}
	tSt := v.inferExprTypeState(ex.Target)
	if tSt.isMap() {
		return v.checkTypedElementValue(tSt.mapKeyType, ex.Index, "look up in", "map")
	}
	if tSt.isGrid() {
		return v.checkTypedElementValue("number", ex.Index, "use as x coordinate in", "grid")
	}
	return nil
}

func (v *typeValidator) checkLookupFallback(ex *LookupExpr) error {
	if err := v.checkValueExpr(ex.Fallback); err != nil {
		return err
	}
	targetSt := v.inferExprTypeState(ex.Target)
	if targetSt.listElemType != "" && targetSt.listElemType != "any" && targetSt.listElemType != "map" && !strings.HasPrefix(targetSt.listElemType, "sequence<") {
		return v.checkTypedElementValue(targetSt.listElemType, ex.Fallback, "use as fallback in", "sequence")
	}
	if targetSt.exactBaseType == "text" {
		return v.checkTypedElementValue("text", ex.Fallback, "use as fallback in", "text")
	}
	return nil
}

func (v *typeValidator) checkWithExpr(ex *WithExpr) error {
	if err := v.checkExpr(ex.Base); err != nil {
		return err
	}
	if id, ok := ex.Base.(*IdentExpr); ok {
		if mod, isMod := v.modules[id.Name]; isMod {
			hint := "'with' is exclusively for 'def' records."
			if mod.defs[id.Name] != nil {
				hint = fmt.Sprintf("Use '%s.%s with ...' to instantiate the module's blueprint.", id.Name, id.Name)
			}
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("Cannot use 'with' on module %q", id.Name),
				hint,
			)
		}
	}
	baseSt := v.inferExprTypeState(ex.Base)
	if err := v.checkWithTargetKind(ex, baseSt); err != nil {
		return err
	}
	for _, upd := range ex.Updates {
		if err := v.checkValueExpr(upd.Value); err != nil {
			return err
		}
		if err := v.checkNotRequiredRecordPrototype(upd.Value); err != nil {
			return err
		}
	}
	if baseSt.exactRecord != "" && v.defs[baseSt.exactRecord] != nil {
		if v.isRecordPrototypeExpr(ex.Base) {
			if err := v.checkRecordRequiredFieldsSet(baseSt.exactRecord, ex.Updates, ex.Line, ex.Col); err != nil {
				return err
			}
		}
		return v.checkRecordWithUpdates(baseSt.exactRecord, ex.Updates, ex.Line, ex.Col)
	}
	return nil
}

func (v *typeValidator) checkWithTargetKind(ex *WithExpr, baseSt varTypeState) error {
	if baseSt.isMapEntry {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"Cannot use 'with' on map entry 'it'",
			"'with' is exclusively for 'def' records; access 'it.key' and 'it.value' instead.",
		)
	}
	if baseSt.isGridCell {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"Cannot use 'with' on grid cell 'it'",
			"'with' is exclusively for 'def' records; access 'it.x', 'it.y', and 'it.value' instead.",
		)
	}
	if baseSt.listElemType != "" {
		cKind := baseSt.effectiveContainerKind()
		hint := "Use 'update <seq> <pos> <val>' for positional sequence updates; 'with' is exclusively for 'def' records."
		switch cKind {
		case "set", "bag":
			hint = "Use 'include' or 'exclude' to modify a set or bag, or 'update <c> [where ...] with ...' for record fields."
		case "map":
			hint = "Use 'insert <map> <key> <val>' or 'update <map> <key> <val>' to modify a map; 'with' is exclusively for 'def' records."
		case "grid":
			hint = "Use 'update <grid> <x> <y> <val>' to update a cell; 'with' is exclusively for 'def' records."
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot use 'with' on %s", cKind),
			hint,
		)
	}
	return nil
}

func (v *typeValidator) checkUpdateExpr(ex *UpdateExpr) error {
	if err := v.checkValueExpr(ex.Target); err != nil {
		return err
	}
	targetSt := v.inferExprTypeState(ex.Target)
	if ex.Index != nil {
		return v.checkPositionalUpdate(ex, targetSt)
	}
	return v.checkBulkRecordUpdate(ex, targetSt)
}

func (v *typeValidator) checkPositionalUpdate(ex *UpdateExpr, targetSt varTypeState) error {
	if err := v.checkValueExpr(ex.Index); err != nil {
		return err
	}
	if ex.Index2 != nil {
		if err := v.checkValueExpr(ex.Index2); err != nil {
			return err
		}
	}
	if err := v.checkValueExpr(ex.Val); err != nil {
		return err
	}
	if targetSt.isSetOrBag() {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot update unordered %s by position", targetSt.effectiveContainerKind()),
			"Use 'include' or 'exclude' to modify a set or bag.",
		)
	}
	if targetSt.exactRecord != "" || targetSt.exactNonRecord || targetSt.unionName != "" || targetSt.inboxElemType != "" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"'update <seq> <pos> <val>' requires a sequence or map",
			"Pass a sequence or map to 'update', or write 'rec with field = val' for a record.",
		)
	}
	if targetSt.isMap() {
		return v.checkPositionalMapUpdate(ex, targetSt)
	}
	if targetSt.isGrid() {
		return v.checkPositionalGridUpdate(ex, targetSt)
	}
	return v.checkPositionalSequenceUpdate(ex, targetSt)
}

func (v *typeValidator) checkPositionalMapUpdate(ex *UpdateExpr, targetSt varTypeState) error {
	if ex.Index2 != nil {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"Cannot use 2D coordinates with 'update' on a map",
			"Use 'update <map> <key> <val>' for maps.",
		)
	}
	if err := v.checkTypedElementValue(targetSt.mapKeyType, ex.Index, "update key in", "map"); err != nil {
		return err
	}
	return v.checkTypedElementValue(targetSt.listElemType, ex.Val, "assign value in", "map")
}

func (v *typeValidator) checkPositionalGridUpdate(ex *UpdateExpr, targetSt varTypeState) error {
	if ex.Index2 == nil {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"'update' on a grid requires two coordinates: x and y",
			"Write: update <grid> <x> <y> <val>",
		)
	}
	if err := v.checkTypedElementValue("number", ex.Index, "use as x coordinate in", "grid"); err != nil {
		return err
	}
	if err := v.checkTypedElementValue("number", ex.Index2, "use as y coordinate in", "grid"); err != nil {
		return err
	}
	if targetSt.listElemType != "" && targetSt.listElemType != "any" {
		return v.checkTypedElementValue(targetSt.listElemType, ex.Val, "assign", "grid")
	}
	return nil
}

func (v *typeValidator) checkPositionalSequenceUpdate(ex *UpdateExpr, targetSt varTypeState) error {
	if ex.Index2 != nil {
		if !hasConcreteTypeInfo(targetSt) {
			return nil
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"2D coordinate 'update <target> <x> <y> <val>' is only supported on grids",
			"Use 'update <seq> <pos> <val>' for sequences.",
		)
	}
	idxSt := v.inferExprTypeState(ex.Index)
	badIdx := (idxSt.exactBaseType != "" && idxSt.exactBaseType != "number") ||
		idxSt.exactRecord != "" || idxSt.listElemType != "" || idxSt.inboxElemType != ""
	if !badIdx && (idxSt.unionName != "" || idxSt.inlineUnionLabel != "") {
		if ct := v.staticConcreteType(idxSt); ct != "" && ct != "number" {
			badIdx = true
		}
	}
	if badIdx {
		iLine, iCol := ex.Index.Pos()
		return newError(
			"TypeError",
			iLine,
			iCol,
			v.source,
			"Sequence position in 'update' must be a number",
			"Use a 1-based integer number, e.g. update xs 1 val or update xs (i + 1) val.",
		)
	}
	if targetSt.listElemType != "" && targetSt.listElemType != "any" && targetSt.listElemType != "sequence" && !strings.HasPrefix(targetSt.listElemType, "sequence<") {
		return v.checkTypedElementValue(targetSt.listElemType, ex.Val, "assign", "sequence")
	}
	return nil
}

func (v *typeValidator) checkBulkRecordUpdate(ex *UpdateExpr, targetSt varTypeState) error {
	if err := v.checkBulkUpdateTargetKind(ex, targetSt); err != nil {
		return err
	}
	updateScope := v.pushScope()
	prevUnordered := v.unorderedIterDepth
	if targetSt.isSetOrBag() {
		v.unorderedIterDepth++
	} else {
		v.unorderedIterDepth = 0
	}
	if targetSt.listElemType != "" {
		updateScope.vars["it"] = v.typeStateFromName(targetSt.listElemType)
	} else {
		updateScope.vars["it"] = varTypeState{}
	}
	v.loopDepth++
	updErr := v.checkBulkUpdateBody(ex, targetSt, updateScope)
	v.loopDepth--
	v.unorderedIterDepth = prevUnordered
	v.popScope()
	return updErr
}

func (v *typeValidator) checkBulkUpdateTargetKind(ex *UpdateExpr, targetSt varTypeState) error {
	if targetSt.exactRecord != "" || targetSt.exactNonRecord || targetSt.unionName != "" || targetSt.inboxElemType != "" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"Cannot use 'update' on non-list value",
			"'update' requires a list of 'def' records, e.g.: update users where it.role is \"guest\" with role = \"member\".",
		)
	}
	if targetSt.isMap() {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"Cannot use bulk 'update ... with' on a map",
			"Use 'update <map> <key> <val>' to update an existing key in a map.",
		)
	}
	if targetSt.isGrid() {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"Cannot use bulk 'update ... with' on a grid",
			"Use 'update <grid> <x> <y> <val>' to update a cell, or 'loop over <grid> -> ...' to transform a grid.",
		)
	}
	if targetSt.listElemType != "" && v.defs[targetSt.listElemType] == nil {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("'update' requires a list of 'def' records, got list of %s", targetSt.listElemType),
			"Construct a record list with 'list as <def> with ... end' or 'list rec1, rec2'.",
		)
	}
	return nil
}

func (v *typeValidator) checkBulkUpdateBody(ex *UpdateExpr, targetSt varTypeState, updateScope *typeScope) error {
	if ex.Where != nil {
		if err := v.checkExpr(ex.Where); err != nil {
			return err
		}
		if err := v.checkMustBeCondition(ex.Where, "update ... where"); err != nil {
			return err
		}
		v.applyCondNarrowing(updateScope, ex.Where, true)
	}
	for _, upd := range ex.Updates {
		if err := v.checkValueExpr(upd.Value); err != nil {
			return err
		}
	}
	if targetSt.listElemType != "" && v.defs[targetSt.listElemType] != nil {
		return v.checkRecordWithUpdates(targetSt.listElemType, ex.Updates, ex.Line, ex.Col)
	}
	return nil
}

func (v *typeValidator) checkSortByExpr(ex *SortByExpr) error {
	if err := v.checkValueExpr(ex.Target); err != nil {
		return err
	}
	targetSt := v.inferExprTypeState(ex.Target)
	if err := v.checkSortTargetKind(ex, targetSt); err != nil {
		return err
	}
	sortScope := v.pushScope()
	prevUnordered := v.unorderedIterDepth
	if targetSt.isSetOrBag() || targetSt.isMap() {
		v.unorderedIterDepth++
	} else {
		v.unorderedIterDepth = 0
	}
	sortScope.vars["it"] = v.inferIterableElemState(ex.Target)
	v.loopDepth++
	var sortErr error
	for _, k := range ex.Keys {
		if err := v.checkSortKeyExpr(k); err != nil {
			sortErr = err
			break
		}
	}
	v.loopDepth--
	v.unorderedIterDepth = prevUnordered
	v.popScope()
	return sortErr
}

func (v *typeValidator) checkSortTargetKind(ex *SortByExpr, targetSt varTypeState) error {
	if targetSt.isGrid() {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"Cannot sort a grid directly",
			"Use 'filter <grid> where ...' or '<grid> as bag' first.",
		)
	}
	if targetSt.exactRecord != "" || targetSt.exactNonRecord || targetSt.unionName != "" || targetSt.inboxElemType != "" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"'sort ... by' requires a list",
			"Write: sort <list> by <key1> [, <key2> ...]",
		)
	}
	if targetSt.listElemType == "list" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"Cannot sort a list of lists",
			"Sort a list of records, maps, numbers, or text.",
		)
	}
	return nil
}

func (v *typeValidator) checkSortKeyExpr(k Expr) error {
	if err := v.checkValueExpr(k); err != nil {
		return err
	}
	kSt := v.inferExprTypeState(k)
	kLine, kCol := k.Pos()
	if kSt.exactRecord != "" || kSt.listElemType != "" || kSt.inboxElemType != "" {
		return newError(
			"TypeError",
			kLine,
			kCol,
			v.source,
			fmt.Sprintf("'sort ... by' key must be number, text, or a scalar union, got %s", v.staticConcreteType(kSt)),
			"Project a scalar field or expression (e.g. 'it.score', 'it.name', or 'it.priority').",
		)
	}
	var uVars []resolvedUnionVariant
	if len(kSt.inlineUnionVariants) > 0 {
		uVars = kSt.inlineUnionVariants
	} else if kSt.unionName != "" {
		uVars = v.resolvedUnions[kSt.unionName]
	}
	if len(uVars) == 0 {
		return nil
	}
	return v.checkSortUnionKey(uVars, kLine, kCol)
}

func (v *typeValidator) checkSortUnionKey(uVars []resolvedUnionVariant, kLine, kCol int) error {
	hasNum, hasText, hasRec := false, false, false
	for _, uv := range uVars {
		switch uv.kind {
		case variantRecord:
			hasRec = true
		case variantNumberLit:
			hasNum = true
		case variantStringLit:
			hasText = true
		case variantBaseType:
			switch uv.baseType {
			case "number":
				hasNum = true
			case "text":
				hasText = true
			}
		}
	}
	if hasRec || (hasNum && hasText) {
		return newError(
			"TypeError",
			kLine,
			kCol,
			v.source,
			"Cannot sort by mixed or record-containing union key",
			"Project a pure number, text, or single-kind scalar union key.",
		)
	}
	return nil
}

func (v *typeValidator) checkWhereExpr(ex *WhereExpr) error {
	if err := v.checkExpr(ex.Target); err != nil {
		return err
	}
	targetSt := v.inferExprTypeState(ex.Target)
	if targetSt.exactRecord != "" || targetSt.exactNonRecord || targetSt.unionName != "" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"Cannot use 'where' on non-list value",
			"'where' filters a list, e.g.: orders where it.amount > 50.",
		)
	}
	whereScope := v.pushScope()
	prevUnordered := v.unorderedIterDepth
	if targetSt.isUnorderedContainer() {
		v.unorderedIterDepth++
	} else {
		v.unorderedIterDepth = 0
	}
	whereScope.vars["it"] = v.inferIterableElemState(ex.Target)
	v.loopDepth++
	var condErr error
	for _, cond := range ex.Conditions {
		if err := v.checkExpr(cond); err != nil {
			condErr = err
			break
		}
		if err := v.checkMustBeCondition(cond, "where"); err != nil {
			condErr = err
			break
		}
		v.applyCondNarrowing(whereScope, cond, true)
	}
	v.loopDepth--
	v.unorderedIterDepth = prevUnordered
	v.popScope()
	return condErr
}

func (v *typeValidator) checkProjectExpr(ex *ProjectExpr) error {
	if err := v.checkExpr(ex.Source); err != nil {
		return err
	}
	sourceSt := v.inferExprTypeState(ex.Source)
	if sourceSt.exactRecord != "" || sourceSt.exactNonRecord || sourceSt.unionName != "" || sourceSt.inboxElemType != "" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"Cannot project non-list value with '->'",
			"List projection '<list> -> <expr>' requires a list on the left.",
		)
	}
	projScope := v.pushScope()
	prevUnordered := v.unorderedIterDepth
	if sourceSt.isUnorderedContainer() {
		v.unorderedIterDepth++
	} else {
		v.unorderedIterDepth = 0
	}
	projScope.vars["it"] = v.inferIterableElemState(ex.Source)
	v.loopDepth++
	var bodyErr error
	if err := v.checkValueExpr(ex.Body); err != nil {
		bodyErr = err
	} else if err := v.checkNotBareMapEntry(ex.Body); err != nil {
		bodyErr = err
	}
	v.loopDepth--
	v.unorderedIterDepth = prevUnordered
	v.popScope()
	return bodyErr
}

func (v *typeValidator) checkQuantifierExpr(ex *QuantifierExpr) error {
	if err := v.checkExpr(ex.Source); err != nil {
		return err
	}
	sourceSt := v.inferExprTypeState(ex.Source)
	if sourceSt.exactRecord != "" || sourceSt.exactNonRecord || sourceSt.unionName != "" || sourceSt.inboxElemType != "" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot use '%s' on non-list value", ex.Kind),
			fmt.Sprintf("'%s <list> where <cond>' requires a list.", ex.Kind),
		)
	}
	qScope := v.pushScope()
	prevUnordered := v.unorderedIterDepth
	if sourceSt.isUnorderedContainer() {
		v.unorderedIterDepth++
	} else {
		v.unorderedIterDepth = 0
	}
	qScope.vars["it"] = v.inferIterableElemState(ex.Source)
	v.loopDepth++
	var condErr error
	if err := v.checkExpr(ex.Cond); err != nil {
		condErr = err
	} else if err := v.checkMustBeCondition(ex.Cond, ex.Kind); err != nil {
		condErr = err
	}
	v.loopDepth--
	v.unorderedIterDepth = prevUnordered
	v.popScope()
	return condErr
}

func (v *typeValidator) inferContainerElemType(st varTypeState, baseFirst bool) string {
	if baseFirst && st.exactBaseType != "" {
		return st.exactBaseType
	}
	if st.exactRecord != "" {
		return st.exactRecord
	}
	if st.unionName != "" {
		return st.unionName
	}
	if !baseFirst && st.exactBaseType != "" {
		return st.exactBaseType
	}
	if st.isMap() {
		return "map<" + st.mapKeyType + "," + st.listElemType + ">"
	}
	if st.listElemType != "" {
		return st.effectiveContainerKind() + "<" + st.listElemType + ">"
	}
	return v.staticTypeKind(st, false)
}

func (v *typeValidator) inferGridExprTypeState(ex *GridExpr) varTypeState {
	elemType := ex.ElemType
	if elemType == "" {
		elemType = "any"
	}
	return varTypeState{containerKind: "grid", listElemType: elemType}
}

func (v *typeValidator) inferSequenceExprTypeState(ex *SequenceExpr) varTypeState {
	cKind := ex.ContainerKind()
	if len(ex.Elements) == 0 {
		return varTypeState{containerKind: cKind, listElemType: "any"}
	}
	firstSt := v.inferExprTypeState(ex.Elements[0])
	if firstSt.exactBaseType != "" {
		return varTypeState{containerKind: cKind, listElemType: firstSt.exactBaseType}
	}
	if firstSt.exactRecord != "" {
		return varTypeState{containerKind: cKind, listElemType: firstSt.exactRecord}
	}
	if firstSt.listElemType != "" {
		return varTypeState{containerKind: cKind, listElemType: firstSt.effectiveContainerKind() + "<" + firstSt.listElemType + ">"}
	}
	fromParam := len(ex.Elements) > 0 && v.exprDependsOnUnspecializedParam(ex.Elements[0])
	return varTypeState{containerKind: cKind, listElemType: "any", fromParam: fromParam}
}

func (v *typeValidator) inferProjectExprTypeState(ex *ProjectExpr) varTypeState {
	srcSt := v.inferExprTypeState(ex.Source)
	if !hasConcreteTypeInfo(srcSt) && v.exprDependsOnUnspecializedParam(ex.Source) {
		return varTypeState{fromParam: true}
	}
	outKind := "sequence"
	if srcSt.isGrid() {
		outKind = "grid"
	} else if srcSt.isUnorderedContainer() {
		outKind = "bag"
	}
	projScope := v.pushScope()
	projScope.vars["it"] = v.inferIterableElemState(ex.Source)
	v.loopDepth++
	bodySt := v.inferExprTypeState(ex.Body)
	v.loopDepth--
	v.popScope()
	if elemType := v.inferContainerElemType(bodySt, false); elemType != "" {
		return varTypeState{containerKind: outKind, listElemType: elemType}
	}
	return varTypeState{containerKind: outKind, listElemType: "any", fromParam: v.exprDependsOnUnspecializedParam(ex.Source)}
}
