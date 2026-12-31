package ease

import (
	"fmt"
	"strings"
)

func (v *typeValidator) checkCallExpr(ex *CallExpr) error {
	if err := v.checkCallPermissions(ex); err != nil {
		return err
	}
	if err := v.checkModuleCall(ex); err != nil {
		return err
	}
	if err := v.checkSystemCall(ex); err != nil {
		return err
	}
	if ex.Module == "" {
		if err := v.checkBuiltinCall(ex); err != nil {
			return err
		}
	} else if mod, isMod := v.modules[ex.Module]; isMod && mod.origName == "random" && ex.Callee == "shuffle" && len(ex.Args) >= 1 {
		if err := v.checkRandomShuffleCall(ex); err != nil {
			return err
		}
	}
	for _, arg := range ex.Args {
		if err := v.checkValueExpr(arg); err != nil {
			return err
		}
		if err := v.checkNotBareMapEntry(arg); err != nil {
			return err
		}
	}
	return v.checkCallSiteSpecialization(ex)
}

func (v *typeValidator) checkCallPermissions(ex *CallExpr) error {
	if ex.Module != "" {
		return nil
	}
	if ex.Callee == "screen_normals" && len(ex.Args) >= 2 {
		argSt := v.inferExprTypeState(ex.Args[0])
		if argSt.isGrid() && argSt.listElemType != "" && argSt.listElemType != "any" && argSt.listElemType != "number" {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("screen:normals heights must be a grid of number, got grid of %s", argSt.listElemType),
				"Use 'grid w h of number' for heightmaps.",
			)
		}
	}
	if ex.Callee == "screen_texture" && len(ex.Args) >= 2 {
		argSt := v.inferExprTypeState(ex.Args[1])
		if argSt.isGrid() && argSt.listElemType != "" && argSt.listElemType != "any" && argSt.listElemType != "number" && argSt.listElemType != "Color" && !strings.HasSuffix(argSt.listElemType, ".Color") {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("screen:texture grid must contain numbers or Color records, got grid of %s", argSt.listElemType),
				"Use 'grid w h of screen.Color' or 'grid w h of number'.",
			)
		}
	}
	if !v.allowInternalBuiltins {
		if publicAlt, isInternal := internalBuiltinHint(ex.Callee); isInternal {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("Internal built-in %q cannot be called directly; use %s instead", ex.Callee, publicAlt),
				fmt.Sprintf("Import the standard module and call %s.", publicAlt),
			)
		}
	}
	if v.swarmDepth <= 0 {
		return nil
	}
	if ex.Callee == "ask" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"'ask' cannot be used inside 'swarm over'",
			"Read interactive input before 'swarm over', not inside parallel workers.",
		)
	}
	if v.funcUsesSpawn(ex.Callee) {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot call %q inside 'swarm over' because it uses 'spawn'; 'swarm over' already runs iterations in parallel", ex.Callee),
			"Move 'spawn' outside 'swarm over' or use top-level inbox pipelines.",
		)
	}
	if forbidden := v.funcUsesSwarmForbidden(ex.Callee); forbidden != "" {
		if forbidden == "ask" {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("Cannot call %q inside 'swarm over' because it uses 'ask'", ex.Callee),
				"Read interactive input before 'swarm over', not inside parallel workers.",
			)
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot call %q inside 'swarm over' because it uses 'system:exit'", ex.Callee),
			"Return an outcome union/record from 'swarm over' and call 'system:exit' at the top level.",
		)
	}
	return nil
}

func (v *typeValidator) checkModuleCall(ex *CallExpr) error {
	if ex.Module == "" {
		return nil
	}
	mod, isMod := v.modules[ex.Module]
	if !isMod {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Unknown module %q", ex.Module),
			"Import the file module with 'import \"./file.ease\" as <alias>' first.",
		)
	}
	if mod.funcs[ex.Callee] == nil {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Module %q has no function %q", ex.Module, ex.Callee),
			fmt.Sprintf("Define 'to %s ...' in module %q.", ex.Callee, ex.Module),
		)
	}
	if mod.origName == "screen" {
		return v.checkScreenModuleCall(ex)
	}
	if mod.origName == "text" {
		return v.checkTextModuleCall(ex)
	}
	if mod.origName == "system" && ex.Callee == "save" && len(ex.Args) == 2 {
		return v.checkSaveBuiltinCall(ex)
	}
	if mod.origName == "testing" && !v.inTestBlock {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("'testing:%s' can only be called inside a 'test ... end' block", ex.Callee),
			fmt.Sprintf("Move 'testing:%s' into a top-level 'test \"...\" ... end' block; production code and 'step' runbooks must use real 'system' operations.", ex.Callee),
		)
	}
	return nil
}

func (v *typeValidator) checkByteSeqArg(fnName string, arg Expr, line, col int) error {
	st := v.inferExprTypeState(arg)
	if st.containerKind != "" && st.containerKind != "sequence" {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("text:%s requires a sequence of numbers (0..255), got %s", fnName, st.containerKind),
			fmt.Sprintf("Example: text:%s (load \"./file.bin\" as bytes)", fnName),
		)
	}
	if st.exactRecord != "" || st.exactBaseType != "" || st.unionName != "" {
		got := st.exactRecord
		if got == "" {
			got = st.exactBaseType
		}
		if got == "" {
			got = st.unionName
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("text:%s requires a sequence of numbers (0..255), got %s", fnName, got),
			fmt.Sprintf("Example: text:%s (load \"./file.bin\" as bytes)", fnName),
		)
	}
	if st.listElemType != "" && st.listElemType != "number" {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("text:%s requires a sequence of numbers (0..255), got sequence of %s", fnName, st.listElemType),
			"Pass a sequence of integer bytes in 0..255.",
		)
	}
	return nil
}

func (v *typeValidator) checkTextArg(fnName, paramName string, arg Expr, line, col int) error {
	st := v.inferExprTypeState(arg)
	if st.containerKind != "" {
		return newError("TypeError", line, col, v.source, fmt.Sprintf("text:%s %s must be text, got %s", fnName, paramName, st.containerKind), "Pass a text value.")
	}
	if st.exactRecord != "" {
		return newError("TypeError", line, col, v.source, fmt.Sprintf("text:%s %s must be text, got %s", fnName, paramName, st.exactRecord), "Pass a text value.")
	}
	if st.exactBaseType != "" && st.exactBaseType != "text" {
		return newError("TypeError", line, col, v.source, fmt.Sprintf("text:%s %s must be text, got %s", fnName, paramName, st.exactBaseType), "Pass a text value.")
	}
	return nil
}

func textPatternCanMatchEmpty(pat *resolvedTextPattern) bool {
	if pat == nil {
		return false
	}
	for _, seg := range pat.segs {
		if seg.isLiteral {
			if seg.literal != "" {
				return false
			}
			continue
		}
		if seg.repeat > 0 && !unionVariantsCanMatchEmpty(seg.subVariants) {
			return false
		}
	}
	return true
}

func unionVariantsCanMatchEmpty(variants []resolvedUnionVariant) bool {
	for _, vr := range variants {
		switch vr.kind {
		case variantStringLit:
			if vr.strVal == "" {
				return true
			}
		case variantTextPattern:
			if textPatternCanMatchEmpty(vr.textPattern) {
				return true
			}
		}
	}
	return false
}

func (v *typeValidator) lookupDefOrUnionName(ex Expr) (label string, isKnown bool, isNonText bool) {
	switch t := ex.(type) {
	case *IdentExpr:
		if v.defs[t.Name] != nil {
			return t.Name, true, true
		}
		if u := v.unions[t.Name]; u != nil {
			return t.Name, true, v.isNonTextUnion(u)
		}
	case *FieldExpr:
		if id, ok := t.Target.(*IdentExpr); ok {
			if mod, isMod := v.modules[id.Name]; isMod {
				if mod.defs[t.Field] != nil {
					return id.Name + "." + t.Field, true, true
				}
				if u := mod.unions[t.Field]; u != nil {
					return id.Name + "." + t.Field, true, v.isNonTextUnion(u)
				}
			}
		}
	}
	return "", false, false
}

func (v *typeValidator) isNonTextUnion(u *UnionDecl) bool {
	if u == nil || len(u.Variants) == 0 {
		return false
	}
	for _, vr := range u.Variants {
		switch vr.(type) {
		case *NumberConstraintExpr, *NumberExpr:
			return true
		}
	}
	return false
}

func (v *typeValidator) validateExtractTextPattern(patExpr *TextPatternExpr, line, col int) error {
	variants, err := v.expandUnionVariantExpr(patExpr, &UnionDecl{Name: "text:extract"}, "", make(map[string]bool))
	if err != nil {
		return err
	}
	if unionVariantsCanMatchEmpty(variants) {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			"text:extract pattern can match empty text \"\"",
			"Ensure every branch of the def pattern matches at least 1 character.",
		)
	}
	return nil
}

func (v *typeValidator) normalizeExtractArg(ex *CallExpr) error {
	arg := ex.Args[1]
	if patExpr, isPat := arg.(*TextPatternExpr); isPat {
		return v.validateExtractTextPattern(patExpr, ex.Line, ex.Col)
	}
	if name, isKnown, _ := v.lookupDefOrUnionName(arg); isKnown {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("text:extract pattern must be text, got type %q", name),
			fmt.Sprintf("Wrap the type in a pattern string: text:extract ... \"{%s}\"", name),
		)
	}
	interp, isInterp := arg.(*InterpStringExpr)
	if !isInterp {
		return v.checkTextArg("extract", "pattern", arg, ex.Line, ex.Col)
	}
	return v.classifyExtractInterp(ex, interp)
}

func (v *typeValidator) classifyExtractInterp(ex *CallExpr, interp *InterpStringExpr) error {
	hasDefSlot := false
	hasRuntime := false
	segs := make([]TextPatternSegment, 0, len(interp.Parts))
	var rawB strings.Builder

	for _, part := range interp.Parts {
		if !part.IsExpr {
			rawB.WriteString(part.Text)
			if part.Text != "" {
				segs = append(segs, TextPatternSegment{Line: interp.Line, Col: interp.Col, IsExpr: false, Literal: part.Text})
			}
			continue
		}
		if _, isCast := part.Expr.(*CastExpr); isCast {
			return newError(
				"TypeError",
				interp.Line,
				interp.Col,
				v.source,
				"Captures like '{d as Digit}' are not allowed in text:extract",
				"Use text:extract with '{Digit}' or '{Digit: 1}', then bind captures in 'match'.",
			)
		}
		name, isKnown, isNonText := v.lookupDefOrUnionName(part.Expr)
		if isKnown {
			if isNonText {
				return newError(
					"TypeError",
					interp.Line,
					interp.Col,
					v.source,
					fmt.Sprintf("text:extract slot %q must be a text def-pattern or text union, not %s", name, name),
					"Use a text pattern or closed text union in text:extract.",
				)
			}
			hasDefSlot = true
			rawB.WriteByte('{')
			rawB.WriteString(name)
			rawB.WriteByte('}')
			segs = append(segs, TextPatternSegment{Line: interp.Line, Col: interp.Col, IsExpr: true, TypeRef: part.Expr, Repeat: 1})
			continue
		}
		hasRuntime = true
	}

	if hasDefSlot && hasRuntime {
		return newError(
			"TypeError",
			interp.Line,
			interp.Col,
			v.source,
			"Cannot mix runtime interpolation with def-pattern types in text:extract",
			"Use either only def-pattern slots (e.g. \"abc{Digit: 1}efg\") or only runtime text interpolation.",
		)
	}
	if !hasDefSlot {
		return nil
	}
	patExpr := &TextPatternExpr{Line: interp.Line, Col: interp.Col, Raw: rawB.String(), Segments: segs}
	if err := v.validateExtractTextPattern(patExpr, ex.Line, ex.Col); err != nil {
		return err
	}
	ex.Args[1] = patExpr
	return nil
}

func (v *typeValidator) checkTextModuleCall(ex *CallExpr) error {
	if len(ex.Args) < 1 {
		return nil
	}
	switch ex.Callee {
	case "detect":
		return v.checkByteSeqArg("detect", ex.Args[0], ex.Line, ex.Col)
	case "decode":
		if err := v.checkByteSeqArg("decode", ex.Args[0], ex.Line, ex.Col); err != nil {
			return err
		}
		if len(ex.Args) >= 2 {
			return v.checkTextArg("decode", "encoding", ex.Args[1], ex.Line, ex.Col)
		}
	case "recover":
		if err := v.checkByteSeqArg("recover", ex.Args[0], ex.Line, ex.Col); err != nil {
			return err
		}
		if len(ex.Args) >= 2 {
			if err := v.checkTextArg("recover", "encoding", ex.Args[1], ex.Line, ex.Col); err != nil {
				return err
			}
		}
		if len(ex.Args) >= 3 {
			return v.checkTextArg("recover", "marker", ex.Args[2], ex.Line, ex.Col)
		}
	case "extract":
		if err := v.checkTextArg("extract", "source", ex.Args[0], ex.Line, ex.Col); err != nil {
			return err
		}
		if len(ex.Args) >= 2 {
			return v.normalizeExtractArg(ex)
		}
	}
	return nil
}

func (v *typeValidator) checkScreenModuleCall(ex *CallExpr) error {
	if ex.Callee == "clear" && len(ex.Args) >= 2 {
		bgSt := v.inferExprTypeState(ex.Args[1])
		if bgSt.exactBaseType != "" && bgSt.exactBaseType != "text" {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("screen:clear requires a text color, got %s", bgSt.exactBaseType),
				"Pass a color name or hex string, e.g. 'screen:clear win \"#0f172a\"'.",
			)
		}
	}
	if ex.Callee == "draw" && len(ex.Args) >= 2 {
		return v.checkScreenDrawCall(ex)
	}
	return nil
}

func (v *typeValidator) checkScreenDrawCall(ex *CallExpr) error {
	isDrawableName := func(n string) bool {
		base := n
		if dot := strings.LastIndexByte(base, '.'); dot >= 0 {
			base = base[dot+1:]
		}
		switch base {
		case "Box", "Circle", "Line", "Triangle", "Label", "Sprite", "Shape":
			return true
		}
		return false
	}
	dSt := v.inferExprTypeState(ex.Args[1])
	if dSt.exactBaseType != "" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("screen:draw requires a screen drawable or list of drawables, got %s", dSt.exactBaseType),
			"Draw a screen.Box, circle, line, triangle, label, or a list of them.",
		)
	}
	if dSt.exactRecord != "" && !isDrawableName(dSt.exactRecord) {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("screen:draw cannot draw record %q", dSt.exactRecord),
			"Draw a screen.Box, circle, line, triangle, or label.",
		)
	}
	if dSt.listElemType != "" && !isDrawableName(dSt.listElemType) {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("screen:draw requires a list of drawables, got list of %s", dSt.listElemType),
			"Pass a sequence of screen.Box, circle, line, triangle, label, or screen.Shape.",
		)
	}
	return nil
}

func (v *typeValidator) checkSystemCall(ex *CallExpr) error {
	isSystemExitCall := ex.Module == "" && ex.Callee == "sys_exit"
	if !isSystemExitCall && ex.Module != "" {
		if mod, isMod := v.modules[ex.Module]; isMod && mod.origName == "system" && ex.Callee == "exit" {
			isSystemExitCall = true
		}
	}
	if v.swarmDepth > 0 && isSystemExitCall {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"'system:exit' cannot be used inside 'swarm over'",
			"Return an outcome union/record from 'swarm over' and call 'system:exit' at the top level.",
		)
	}
	if len(ex.Args) == 1 && isSystemExitCall {
		argSt := v.inferExprTypeState(ex.Args[0])
		if argSt.exactRecord != "" || argSt.listElemType != "" || argSt.inboxElemType != "" || (argSt.exactBaseType != "" && argSt.exactBaseType != "number" && argSt.exactBaseType != "text") {
			gotType := v.staticConcreteType(argSt)
			if gotType == "" {
				gotType = "value"
			}
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("'system:exit' expects a number (0..255, e.g. 'system.ok') or a non-empty text message, got %s", gotType),
				"Example: system:exit system.ok or system:exit \"Missing config\"",
			)
		}
	}
	if len(ex.Args) == 1 && ex.Module != "" {
		if mod, isMod := v.modules[ex.Module]; isMod && mod.origName == "system" && ex.Callee == "run" {
			argSt := v.inferExprTypeState(ex.Args[0])
			wantRec := ex.Module + ".command"
			if argSt.exactNonRecord || argSt.exactBaseType != "" || argSt.listElemType != "" || argSt.inboxElemType != "" || (argSt.exactRecord != "" && argSt.exactRecord != wantRec) {
				gotType := v.staticConcreteType(argSt)
				if gotType == "" {
					gotType = "value"
				}
				return newError(
					"TypeError",
					ex.Line,
					ex.Col,
					v.source,
					fmt.Sprintf("'system:run' expects a '%s' record, got %s", wantRec, gotType),
					fmt.Sprintf("Pass '%s with program = \"...\"' to 'system:run'.", wantRec),
				)
			}
		}
	}
	return nil
}

func (v *typeValidator) checkBuiltinCall(ex *CallExpr) error {
	switch ex.Callee {
	case "sys_save":
		if len(ex.Args) == 2 {
			return v.checkSaveBuiltinCall(ex)
		}
	case "sum", "avg":
		if len(ex.Args) >= 1 {
			return v.checkSumAvgBuiltinCall(ex)
		}
	case "contains":
		if len(ex.Args) == 2 {
			return v.checkContainsCall(ex)
		}
	case "count":
		if len(ex.Args) == 2 {
			return v.checkCountBuiltinCall(ex)
		}
	case "include", "exclude":
		if len(ex.Args) == 2 {
			return v.checkIncludeExcludeBuiltinCall(ex)
		}
	case "insert", "upsert":
		if len(ex.Args) == 3 {
			return v.checkInsertBuiltinCall(ex)
		}
	case "keys":
		if len(ex.Args) == 1 {
			return v.checkKeysBuiltinCall(ex)
		}
	case "fields":
		if len(ex.Args) == 1 {
			return v.checkFieldsBuiltinCall(ex)
		}
	case "sort":
		if len(ex.Args) == 1 {
			return v.checkSortBuiltinCall(ex)
		}
	case "merge":
		if len(ex.Args) == 2 {
			return v.checkMergeBuiltinCall(ex)
		}
	case "append":
		if len(ex.Args) >= 1 {
			return v.checkAppendBuiltinCall(ex)
		}
	case "concat":
		if len(ex.Args) == 2 {
			return v.checkConcatBuiltinCall(ex)
		}
	case "slice", "join":
		if len(ex.Args) >= 1 {
			return v.checkSliceJoinBuiltinCall(ex)
		}
	case "rand_shuffle":
		if len(ex.Args) >= 1 {
			return v.checkRandomShuffleCall(ex)
		}
	case "put":
		if len(ex.Args) == 2 {
			return v.checkPutBuiltinCall(ex)
		}
	case "close":
		if len(ex.Args) == 1 {
			return v.checkCloseBuiltinCall(ex)
		}
	}
	return nil
}

func (v *typeValidator) checkSaveBuiltinCall(ex *CallExpr) error {
	dataSt := v.inferExprTypeState(ex.Args[1])
	if dataSt.exactRecord == "" && dataSt.listElemType == "" && dataSt.unionName == "" && dataSt.inboxElemType == "" && (dataSt.exactBaseType == "" || dataSt.exactBaseType == "text") {
		return nil
	}
	gotType := "value"
	switch {
	case dataSt.exactRecord != "":
		gotType = dataSt.exactRecord
	case dataSt.listElemType != "":
		gotType = "list of " + dataSt.listElemType
	case dataSt.unionName != "":
		gotType = dataSt.unionName
	case dataSt.inboxElemType != "":
		gotType = "inbox"
	case dataSt.exactBaseType != "":
		gotType = dataSt.exactBaseType
	}
	return newError(
		"TypeError",
		ex.Line,
		ex.Col,
		v.source,
		fmt.Sprintf("Cannot save %s without an explicit format; write 'save <path> <data> as json|csv|bytes'", gotType),
		"Add 'as json', 'as csv', or 'as bytes' after the data argument.",
	)
}

func (v *typeValidator) checkSumAvgBuiltinCall(ex *CallExpr) error {
	argSt := v.inferExprTypeState(ex.Args[0])
	isParamAny := argSt.listElemType == "any" && v.exprDependsOnUnspecializedParam(ex.Args[0])
	isNumericElem := v.isNumericElemType(argSt.listElemType)
	if (!isParamAny && argSt.listElemType != "" && !isNumericElem) || argSt.exactRecord != "" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("%s requires a list of numbers", ex.Callee),
			fmt.Sprintf("Pass a numeric list to '%s'.", ex.Callee),
		)
	}
	return nil
}

func (v *typeValidator) checkCountBuiltinCall(ex *CallExpr) error {
	cSt := v.inferExprTypeState(ex.Args[0])
	cKind := cSt.effectiveContainerKind()
	if cKind == "set" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"'count' cannot be used on a set",
			"Use 'contains <set> <item>' to check membership in a set.",
		)
	}
	if cKind == "map" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"'count' cannot be used on a map",
			"Use 'size <map>' for entry count or 'contains <map> <key>' to check key membership.",
		)
	}
	if cKind == "" && (cSt.exactRecord != "" || cSt.exactNonRecord || cSt.unionName != "" || cSt.inboxElemType != "") {
		got := v.staticConcreteType(cSt)
		if got == "" {
			got = "value"
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("'count <container> <item>' requires a bag or sequence, got %s", got),
			"Use 'size <value>' for total length, or pass a bag or sequence to 'count <c> <item>'.",
		)
	}
	if cSt.listElemType != "" && cSt.listElemType != "any" {
		wantKind := cKind
		if wantKind == "" {
			wantKind = "sequence"
		}
		return v.checkTypedElementValue(cSt.listElemType, ex.Args[1], "count", wantKind)
	}
	return nil
}

func (v *typeValidator) checkIncludeExcludeBuiltinCall(ex *CallExpr) error {
	cSt := v.inferExprTypeState(ex.Args[0])
	if cSt.effectiveContainerKind() == "sequence" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot use '%s' on a sequence", ex.Callee),
			"Use 'append <seq> <item>' for sequences; 'include'/'exclude' are for sets and bags.",
		)
	}
	if cSt.isGrid() {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot use '%s' on a grid", ex.Callee),
			"Grids have fixed dimensions; use 'update <grid> <x> <y> <val>' to replace a cell.",
		)
	}
	if cSt.isMap() {
		if ex.Callee == "include" {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"Cannot use 'include' on a map",
				"Use 'insert <map> <key> <val>' to add a new key-value pair.",
			)
		}
		return v.checkTypedElementValue(cSt.mapKeyType, ex.Args[1], "exclude", "map")
	}
	if !cSt.isSetOrBag() && (cSt.exactRecord != "" || cSt.exactNonRecord || cSt.unionName != "" || cSt.inboxElemType != "") {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("'%s' requires a set or bag as first argument", ex.Callee),
			fmt.Sprintf("Example: %s (set 1, 2) 3", ex.Callee),
		)
	}
	if cSt.listElemType != "" && cSt.listElemType != "any" {
		if err := v.checkTypedElementValue(cSt.listElemType, ex.Args[1], ex.Callee, cSt.effectiveContainerKind()); err != nil {
			return err
		}
	}
	return v.checkHashableTypeState(v.inferExprTypeState(ex.Args[1]), ex.Args[1], cSt.effectiveContainerKind())
}

func (v *typeValidator) checkInsertBuiltinCall(ex *CallExpr) error {
	cSt := v.inferExprTypeState(ex.Args[0])
	if !cSt.isMap() {
		if hasConcreteTypeInfo(cSt) {
			hint := "Use 'insert <map> <key> <val>' for maps, 'append' for sequences, or 'include' for sets/bags."
			if ex.Callee == "upsert" {
				hint = "Use 'upsert <map> <key> <val>' for maps, 'update' for sequences/grids, 'include' for sets/bags, or 'append' for sequences."
			}
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("'%s' requires a map as first argument, got %s", ex.Callee, v.staticConcreteType(cSt)),
				hint,
			)
		}
		return nil
	}
	if err := v.checkTypedElementValue(cSt.mapKeyType, ex.Args[1], ex.Callee+" key into", "map"); err != nil {
		return err
	}
	return v.checkTypedElementValue(cSt.listElemType, ex.Args[2], ex.Callee+" value into", "map")
}

func (v *typeValidator) checkKeysBuiltinCall(ex *CallExpr) error {
	cSt := v.inferExprTypeState(ex.Args[0])
	if !cSt.isMap() && hasConcreteTypeInfo(cSt) {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("'%s' requires a map, got %s", ex.Callee, v.staticConcreteType(cSt)),
			fmt.Sprintf("Pass a typed map to '%s <map>'.", ex.Callee),
		)
	}
	return nil
}

func (v *typeValidator) checkFieldsBuiltinCall(ex *CallExpr) error {
	cSt := v.inferExprTypeState(ex.Args[0])
	if cSt.isMap() {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"'fields' cannot be used on a typed map",
			"Use 'keys <map>' to get the set of keys of a map.",
		)
	}
	if cSt.isGrid() {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"'fields' cannot be used on a grid",
			"Grids have '.x' and '.y' properties; use 'get <grid> <x> <y>' to access cells.",
		)
	}
	return nil
}

func (v *typeValidator) checkSortBuiltinCall(ex *CallExpr) error {
	cSt := v.inferExprTypeState(ex.Args[0])
	if cSt.isMap() {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"Cannot sort an unordered map without a 'by' clause",
			"Sorting a map requires a 'by' clause (e.g. 'sort m by it.value' or 'sort m by -it.value, it.key').",
		)
	}
	if cSt.isGrid() {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"Cannot sort a grid directly",
			"Use 'filter <grid> where ...' or '<grid> as bag' first.",
		)
	}
	return nil
}

func (v *typeValidator) checkMergeBuiltinCall(ex *CallExpr) error {
	s0 := v.inferExprTypeState(ex.Args[0])
	s1 := v.inferExprTypeState(ex.Args[1])
	k0 := s0.effectiveContainerKind()
	k1 := s1.effectiveContainerKind()
	if k0 == "grid" || k1 == "grid" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"Cannot use 'merge' on a grid",
			"Grids have fixed dimensions; use 'loop over <grid> -> ...' or arithmetic operators to combine grids.",
		)
	}
	if k0 == "sequence" || k1 == "sequence" {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"Cannot use 'merge' on a sequence",
			"Use 'concat <seq1> <seq2>' to combine two sequences; 'merge' is for sets, bags, and maps.",
		)
	}
	if (!s0.isSetOrBag() && !s0.isMap() && (s0.exactRecord != "" || s0.exactNonRecord || s0.unionName != "" || s0.inboxElemType != "")) ||
		(!s1.isSetOrBag() && !s1.isMap() && (s1.exactRecord != "" || s1.exactNonRecord || s1.unionName != "" || s1.inboxElemType != "")) {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			"'merge' requires two sets, two bags, or two maps",
			"Example: merge (set 1, 2) (set 2, 3) or merge map1 map2",
		)
	}
	if k0 != "" && k1 != "" && k0 != k1 {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot merge %s with %s", k0, k1),
			"Both arguments to 'merge' must have the same container kind (both set, both bag, or both map).",
		)
	}
	if s0.isMap() && s1.isMap() {
		if s0.mapKeyType != s1.mapKeyType || s0.listElemType != s1.listElemType {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				fmt.Sprintf("Cannot merge map of %s by %s with map of %s by %s", s0.listElemType, s0.mapKeyType, s1.listElemType, s1.mapKeyType),
				"Both maps in 'merge' must have identical value and key types.",
			)
		}
		return nil
	}
	if s0.listElemType != "" && s0.listElemType != "any" && s1.listElemType != "" && s1.listElemType != "any" && s0.listElemType != s1.listElemType {
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot merge %s of %s with %s of %s", k0, s0.listElemType, k1, s1.listElemType),
			"Both containers in 'merge' must have compatible element types.",
		)
	}
	return nil
}

func (v *typeValidator) checkAppendBuiltinCall(ex *CallExpr) error {
	cSt := v.inferExprTypeState(ex.Args[0])
	if !cSt.isSetOrBag() && !cSt.isMap() && !cSt.isGrid() {
		return nil
	}
	hint := "Use 'include <c> <item>' to add an element to a set or bag."
	if cSt.isMap() {
		hint = "Use 'insert <map> <key> <val>' to add a new key-value pair to a map."
	} else if cSt.isGrid() {
		hint = "Grids have fixed dimensions; use 'update <grid> <x> <y> <val>' to replace a cell."
	}
	return newError(
		"TypeError",
		ex.Line,
		ex.Col,
		v.source,
		fmt.Sprintf("Cannot use 'append' on %s", cSt.effectiveContainerKind()),
		hint,
	)
}

func (v *typeValidator) checkConcatBuiltinCall(ex *CallExpr) error {
	for _, arg := range ex.Args {
		s := v.inferExprTypeState(arg)
		if !s.isSetOrBag() && !s.isMap() && !s.isGrid() {
			continue
		}
		hint := "Use 'merge <c1> <c2>' to combine two sets, bags, or maps."
		if s.isGrid() {
			hint = "Grids have fixed dimensions and cannot be concatenated."
		}
		return newError(
			"TypeError",
			ex.Line,
			ex.Col,
			v.source,
			fmt.Sprintf("Cannot use 'concat' on %s", s.effectiveContainerKind()),
			hint,
		)
	}
	return nil
}

func (v *typeValidator) checkSliceJoinBuiltinCall(ex *CallExpr) error {
	cSt := v.inferExprTypeState(ex.Args[0])
	if !cSt.isUnorderedContainer() && !cSt.isGrid() {
		return nil
	}
	hint := fmt.Sprintf("Convert to an ordered sequence with 'sort <c>' before calling '%s'.", ex.Callee)
	if cSt.isMap() {
		hint = fmt.Sprintf("Maps are unordered; '%s' is only supported on sequences (or text for 'slice').", ex.Callee)
	} else if cSt.isGrid() {
		hint = fmt.Sprintf("Cannot use '%s' on a grid; use 'get <grid> <x> <y>' or 'filter <grid> where ...' instead.", ex.Callee)
	}
	return newError(
		"TypeError",
		ex.Line,
		ex.Col,
		v.source,
		fmt.Sprintf("Cannot use '%s' on %s", ex.Callee, cSt.effectiveContainerKind()),
		hint,
	)
}

func (v *typeValidator) checkRandomShuffleCall(ex *CallExpr) error {
	cSt := v.inferExprTypeState(ex.Args[0])
	if !cSt.isUnorderedContainer() {
		return nil
	}
	return newError(
		"TypeError",
		ex.Line,
		ex.Col,
		v.source,
		fmt.Sprintf("Cannot use 'random:shuffle' on unordered %s", cSt.effectiveContainerKind()),
		"Unordered containers cannot be shuffled directly; use 'sort <c>' on a set/bag first.",
	)
}

func (v *typeValidator) checkPutBuiltinCall(ex *CallExpr) error {
	inSt := v.inferExprTypeState(ex.Args[0])
	if inSt.inboxElemType == "" {
		if inSt.exactRecord != "" || inSt.exactNonRecord || inSt.unionName != "" || inSt.listElemType != "" || inSt.exactBaseType != "" {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"'put' requires an inbox as first argument",
				"Create an inbox with 'ch = inbox of <type>' and write 'put ch val'.",
			)
		}
		return nil
	}
	return v.checkInboxElementType(inSt.inboxElemType, ex.Args[1])
}

func (v *typeValidator) checkCloseBuiltinCall(ex *CallExpr) error {
	inSt := v.inferExprTypeState(ex.Args[0])
	if inSt.inboxElemType == "" {
		if inSt.exactRecord != "" || inSt.exactNonRecord || inSt.unionName != "" || inSt.listElemType != "" || inSt.exactBaseType != "" {
			return newError(
				"TypeError",
				ex.Line,
				ex.Col,
				v.source,
				"'close' requires an inbox",
				"Pass an inbox created with 'inbox of <type>' to 'close'.",
			)
		}
	}
	return nil
}

func (v *typeValidator) inferCallExprTypeState(ex *CallExpr) varTypeState {
	if ex.Module != "" {
		return v.inferModuleCallTypeState(ex)
	}
	return v.inferBuiltinCallTypeState(ex)
}

func (v *typeValidator) inferModuleCallTypeState(ex *CallExpr) varTypeState {
	mod, ok := v.modules[ex.Module]
	if !ok {
		return varTypeState{}
	}
	switch mod.origName {
	case "system":
		switch ex.Callee {
		case "run":
			return varTypeState{exactRecord: ex.Module + ".process_report"}
		case "stat":
			return varTypeState{exactRecord: ex.Module + ".file_info"}
		case "list":
			return varTypeState{containerKind: "sequence", listElemType: "text"}
		case "load", "cwd", "now":
			return varTypeState{exactNonRecord: true, exactBaseType: "text"}
		case "clock":
			return varTypeState{exactNonRecord: true, exactBaseType: "number"}
		}
	case "screen":
		if ex.Callee == "show" || ex.Callee == "present" {
			return varTypeState{exactRecord: ex.Module + ".FrameState"}
		}
	case "network":
		if ex.Callee == "request" {
			return varTypeState{exactRecord: ex.Module + ".http_response"}
		}
	case "random":
		switch ex.Callee {
		case "roll":
			return varTypeState{exactNonRecord: true, exactBaseType: "number"}
		case "pick":
			if len(ex.Args) >= 1 {
				return v.inferIterableElemState(ex.Args[0])
			}
		case "shuffle":
			if len(ex.Args) >= 1 {
				return v.inferExprTypeState(ex.Args[0])
			}
		}
	case "text":
		switch ex.Callee {
		case "detect":
			return varTypeState{unionName: ex.Module + ".encoding_kind"}
		case "decode", "recover":
			return varTypeState{exactNonRecord: true, exactBaseType: "text"}
		case "extract":
			return varTypeState{containerKind: "sequence", listElemType: "text"}
		}
	case "math":
		return varTypeState{exactNonRecord: true, exactBaseType: "number"}
	case "":
		return v.inferUserFuncCallState(ex.Module, mod.funcs[ex.Callee], ex.Args)
	}
	return varTypeState{}
}

func (v *typeValidator) inferUserFuncCallState(modName string, fn *FuncDecl, args []Expr) varTypeState {
	if fn == nil || len(args) != len(fn.Params) {
		return varTypeState{}
	}
	argStates := make([]varTypeState, len(args))
	for i, arg := range args {
		argStates[i] = v.inferExprTypeState(arg)
	}
	return v.inferFuncReturnState(modName, fn, argStates)
}

func (v *typeValidator) inferBuiltinCallTypeState(ex *CallExpr) varTypeState {
	switch ex.Callee {
	case "sys_args", "sys_list", "split", "text_extract":
		return varTypeState{listElemType: "text"}
	case "sys_env":
		return varTypeState{containerKind: "map", mapKeyType: "text", listElemType: "text"}
	case "sys_run":
		return varTypeState{exactRecord: "process_report"}
	case "sys_stat":
		return varTypeState{exactRecord: "file_info"}
	case "sys_now", "sys_cwd", "upper", "lower", "join", "trim", "replace", "sys_load", "text_decode", "text_recover":
		return varTypeState{exactNonRecord: true, exactBaseType: "text"}
	case "text_detect":
		return varTypeState{unionName: "encoding_kind"}
	case "sys_clock", "size", "count", "floor", "round", "abs", "min", "max", "sum", "avg", "rand_roll", "math_sin", "math_cos", "math_tan", "math_atan2", "math_sqrt", "math_pow", "math_exp", "math_log", "math_noise", "math_pnoise", "screen_export_glb", "screen_export_png":
		return varTypeState{exactNonRecord: true, exactBaseType: "number"}
	case "screen_show":
		return varTypeState{exactRecord: "FrameState"}
	case "screen_normals":
		return varTypeState{containerKind: "grid", listElemType: "Color"}
	case "http_call":
		return varTypeState{exactRecord: "http_response"}
	case "range":
		return varTypeState{listElemType: "number"}
	case "sys_save":
		return varTypeState{}
	case "append":
		return v.inferAppendCallTypeState(ex)
	case "concat":
		if len(ex.Args) >= 1 {
			argSt := v.inferExprTypeState(ex.Args[0])
			if argSt.listElemType != "" && argSt.listElemType != "any" {
				return varTypeState{listElemType: argSt.listElemType}
			}
			if len(ex.Args) >= 2 {
				arg2St := v.inferExprTypeState(ex.Args[1])
				if arg2St.listElemType != "" {
					return varTypeState{listElemType: arg2St.listElemType}
				}
			}
			return argSt
		}
	case "include", "exclude":
		return v.inferIncludeExcludeCallTypeState(ex)
	case "insert", "upsert", "slice", "rand_shuffle":
		if len(ex.Args) >= 1 {
			return v.inferExprTypeState(ex.Args[0])
		}
	case "keys":
		if len(ex.Args) >= 1 {
			argSt := v.inferExprTypeState(ex.Args[0])
			if argSt.isMap() {
				return varTypeState{containerKind: "set", listElemType: argSt.mapKeyType}
			}
		}
	case "merge":
		return v.inferMergeCallTypeState(ex)
	case "sort":
		if len(ex.Args) >= 1 {
			argSt := v.inferExprTypeState(ex.Args[0])
			if argSt.listElemType != "" {
				return varTypeState{containerKind: "sequence", listElemType: argSt.listElemType, listElemVariants: argSt.listElemVariants}
			}
			return argSt
		}
	case "rand_pick":
		if len(ex.Args) >= 1 {
			return v.inferIterableElemState(ex.Args[0])
		}
	default:
		return v.inferUserFuncCallState("", v.funcDecls[ex.Callee], ex.Args)
	}
	return varTypeState{}
}

func (v *typeValidator) inferAppendCallTypeState(ex *CallExpr) varTypeState {
	if len(ex.Args) < 1 {
		return varTypeState{}
	}
	argSt := v.inferExprTypeState(ex.Args[0])
	if argSt.listElemType != "" {
		return varTypeState{listElemType: argSt.listElemType}
	}
	if len(ex.Args) < 2 {
		return varTypeState{}
	}
	arg2St := v.inferExprTypeState(ex.Args[1])
	if arg2St.listElemType != "" {
		return varTypeState{listElemType: "sequence<" + arg2St.listElemType + ">"}
	}
	if arg2St.unionName != "" {
		return varTypeState{listElemType: arg2St.unionName}
	}
	if arg2St.exactRecord != "" {
		return varTypeState{listElemType: arg2St.exactRecord}
	}
	switch ex.Args[1].(type) {
	case *NumberExpr:
		return varTypeState{listElemType: "number"}
	case *StringExpr, *InterpStringExpr:
		return varTypeState{listElemType: "text"}
	}
	return varTypeState{}
}

func (v *typeValidator) inferIncludeExcludeCallTypeState(ex *CallExpr) varTypeState {
	if len(ex.Args) < 1 {
		return varTypeState{}
	}
	argSt := v.inferExprTypeState(ex.Args[0])
	if argSt.isMap() {
		return argSt
	}
	if argSt.listElemType != "" && argSt.listElemType != "any" {
		return varTypeState{containerKind: argSt.effectiveContainerKind(), listElemType: argSt.listElemType, listElemVariants: argSt.listElemVariants}
	}
	if len(ex.Args) >= 2 && argSt.isSetOrBag() {
		arg2St := v.inferExprTypeState(ex.Args[1])
		k := argSt.effectiveContainerKind()
		if arg2St.isMap() {
			return varTypeState{containerKind: k, listElemType: "map<" + arg2St.mapKeyType + "," + arg2St.listElemType + ">"}
		}
		if arg2St.listElemType != "" {
			return varTypeState{containerKind: k, listElemType: arg2St.effectiveContainerKind() + "<" + arg2St.listElemType + ">"}
		}
		if arg2St.unionName != "" {
			return varTypeState{containerKind: k, listElemType: arg2St.unionName}
		}
		if arg2St.exactRecord != "" {
			return varTypeState{containerKind: k, listElemType: arg2St.exactRecord}
		}
		if arg2St.exactBaseType != "" {
			return varTypeState{containerKind: k, listElemType: arg2St.exactBaseType}
		}
	}
	return argSt
}

func (v *typeValidator) inferMergeCallTypeState(ex *CallExpr) varTypeState {
	if len(ex.Args) < 1 {
		return varTypeState{}
	}
	argSt := v.inferExprTypeState(ex.Args[0])
	if argSt.isMap() {
		return argSt
	}
	if argSt.listElemType != "" && argSt.listElemType != "any" {
		return varTypeState{containerKind: argSt.effectiveContainerKind(), listElemType: argSt.listElemType, listElemVariants: argSt.listElemVariants}
	}
	if len(ex.Args) >= 2 {
		arg2St := v.inferExprTypeState(ex.Args[1])
		if arg2St.listElemType != "" {
			return varTypeState{containerKind: arg2St.effectiveContainerKind(), listElemType: arg2St.listElemType, listElemVariants: arg2St.listElemVariants}
		}
	}
	return argSt
}
