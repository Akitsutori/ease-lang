package ease

import (
	"fmt"
	"sort"
	"strings"
)

func (v *typeValidator) resolveFallbackLiteralVariant(e Expr) (resolvedUnionVariant, bool) {
	switch ex := e.(type) {
	case *IdentExpr:
		if cExpr, isConst := v.constExprs[ex.Name]; isConst {
			return v.resolveFallbackLiteralVariant(cExpr)
		}
		return resolvedUnionVariant{}, false
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok {
			if mod, isMod := v.modules[id.Name]; isMod {
				if cExpr, isConst := mod.consts[ex.Field]; isConst {
					return v.resolveFallbackLiteralVariant(cExpr)
				}
			}
		}
		return resolvedUnionVariant{}, false
	}
	variants, ok := v.exprToPatternVariants(e)
	if !ok || len(variants) != 1 || variants[0].kind == variantBaseType || variants[0].kind == variantRecord {
		return resolvedUnionVariant{}, false
	}
	return variants[0], true
}

func (v *typeValidator) unionVariantsForTypeState(st varTypeState) []resolvedUnionVariant {
	if st.inlineUnionLabel != "" && len(st.inlineUnionVariants) > 0 {
		return st.inlineUnionVariants
	}
	if st.unionName != "" {
		return v.resolvedUnions[st.unionName]
	}
	return nil
}

func (v *typeValidator) unionContainsOnlyBaseType(variants []resolvedUnionVariant, base string) bool {
	if len(variants) == 0 {
		return false
	}
	for _, vr := range variants {
		switch base {
		case "number":
			if vr.kind != variantNumberLit && vr.kind != variantNumberRange && (vr.kind != variantBaseType || vr.baseType != "number") {
				return false
			}
		case "text":
			if vr.kind != variantStringLit && vr.kind != variantTextPattern && (vr.kind != variantBaseType || vr.baseType != "text") {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (v *typeValidator) checkCastFallback(ex *CastExpr) error {
	if err := v.checkExpr(ex.Fallback); err != nil {
		return err
	}
	if err := v.checkNotCondition(ex.Fallback); err != nil {
		return err
	}

	if info, ok := v.known[ex.TypeName]; ok && info.isRecord {
		return newError(
			"TypeError",
			ex.TypeLine,
			ex.TypeCol,
			v.source,
			fmt.Sprintf("'or' fallback cannot be used with record type %q", ex.TypeName),
			"Record contracts ('as <def>') must remain strict; use '<def> with ...' for default instances.",
		)
	}
	uVariants, isUnion := v.resolvedUnions[ex.TypeName]
	if isUnion && !unionHasScalarVariant(uVariants, false) {
		return newError(
			"TypeError",
			ex.TypeLine,
			ex.TypeCol,
			v.source,
			fmt.Sprintf("'or' fallback cannot be used with record-only union %q", ex.TypeName),
			"Unions containing only 'def' records must remain strict; 'or' fallbacks support number, text, or scalar unions.",
		)
	}

	targetSt := v.inferExprTypeState(ex.Target)
	if targetSt.exactRecord != "" || (targetSt.listElemType != "" && v.known[targetSt.listElemType].isRecord) {
		bad := targetSt.exactRecord
		if bad == "" {
			bad = "list of " + targetSt.listElemType
		}
		return newError(
			"TypeError",
			ex.OrLine,
			ex.OrCol,
			v.source,
			fmt.Sprintf("Cannot convert %s with 'as %s or ...' fallback", bad, ex.TypeName),
			"Records cannot be cast with 'or' fallbacks; access an atomic field (e.g. 'rec.field as ...') instead.",
		)
	}

	fbSt := v.inferExprTypeState(ex.Fallback)
	fbLine, fbCol := ex.Fallback.Pos()
	if fbSt.listElemType != "" {
		return newError(
			"TypeError",
			fbLine,
			fbCol,
			v.source,
			fmt.Sprintf("Fallback for 'as %s' must be %s, got list of %s", ex.TypeName, ex.TypeName, fbSt.listElemType),
			"Provide a single element value after 'or' (even when casting a list like 'lines as number or 0').",
		)
	}

	if ex.TypeName == "number" || ex.TypeName == "text" {
		if fbSt.exactRecord != "" {
			return newError(
				"TypeError",
				fbLine,
				fbCol,
				v.source,
				fmt.Sprintf("Fallback for 'as %s' must be %s, got %s", ex.TypeName, ex.TypeName, fbSt.exactRecord),
				fmt.Sprintf("Provide a %s value after 'or'.", ex.TypeName),
			)
		}
		if fbSt.exactBaseType != "" && fbSt.exactBaseType != ex.TypeName {
			return newError(
				"TypeError",
				fbLine,
				fbCol,
				v.source,
				fmt.Sprintf("Fallback for 'as %s' must be %s, got %s", ex.TypeName, ex.TypeName, fbSt.exactBaseType),
				fmt.Sprintf("Provide a %s value after 'or'.", ex.TypeName),
			)
		}
		if fbUnion := v.unionVariantsForTypeState(fbSt); len(fbUnion) > 0 && !v.unionContainsOnlyBaseType(fbUnion, ex.TypeName) {
			return newError(
				"TypeError",
				fbLine,
				fbCol,
				v.source,
				fmt.Sprintf("Fallback union for 'as %s' is not guaranteed to be %s", ex.TypeName, ex.TypeName),
				fmt.Sprintf("Provide a %s value or a pure-%s union after 'or'.", ex.TypeName, ex.TypeName),
			)
		}
		return nil
	}

	// Union target: strict AOT verification (Decision 5.4).
	if litVar, isLit := v.resolveFallbackLiteralVariant(ex.Fallback); isLit {
		if !v.variantCoveredByUnion(litVar, uVariants) {
			var allowedDisplay []string
			var strCandidates []string
			for _, uv := range uVariants {
				allowedDisplay = append(allowedDisplay, uv.display())
				if uv.kind == variantStringLit {
					strCandidates = append(strCandidates, uv.strVal)
				}
			}
			hint := fmt.Sprintf("Valid values for %s: %s.", ex.TypeName, strings.Join(allowedDisplay, " | "))
			if litVar.kind == variantStringLit {
				if suggestion := closestTypeName(litVar.strVal, strCandidates); suggestion != "" {
					hint = fmt.Sprintf("Did you mean %q? %s", suggestion, hint)
				}
			}
			return newError(
				"TypeError",
				fbLine,
				fbCol,
				v.source,
				fmt.Sprintf("Fallback %s is not a valid value of union %q (%s)", litVar.display(), ex.TypeName, strings.Join(allowedDisplay, " | ")),
				hint,
			)
		}
		return nil
	}

	if fbUnion := v.unionVariantsForTypeState(fbSt); len(fbUnion) > 0 {
		for _, vr := range fbUnion {
			if !v.variantCoveredByUnion(vr, uVariants) {
				var allowedDisplay []string
				for _, uv := range uVariants {
					allowedDisplay = append(allowedDisplay, uv.display())
				}
				return newError(
					"TypeError",
					fbLine,
					fbCol,
					v.source,
					fmt.Sprintf("Fallback variant %s is not covered by union %q (%s)", vr.display(), ex.TypeName, strings.Join(allowedDisplay, " | ")),
					fmt.Sprintf("Valid values for %s: %s.", ex.TypeName, strings.Join(allowedDisplay, " | ")),
				)
			}
		}
		return nil
	}

	if fbSt.exactRecord != "" {
		recVar := resolvedUnionVariant{kind: variantRecord, recordName: fbSt.exactRecord}
		if !v.variantCoveredByUnion(recVar, uVariants) {
			return newError(
				"TypeError",
				fbLine,
				fbCol,
				v.source,
				fmt.Sprintf("Fallback record %q is not a member of union %q", fbSt.exactRecord, ex.TypeName),
				fmt.Sprintf("Use a valid member of union %s after 'or'.", ex.TypeName),
			)
		}
		if id, isIdent := ex.Fallback.(*IdentExpr); isIdent && v.defs[id.Name] != nil {
			return newError(
				"TypeError",
				fbLine,
				fbCol,
				v.source,
				fmt.Sprintf("Cannot use 'def' blueprint %q as fallback without 'with'", id.Name),
				fmt.Sprintf("Instantiate a concrete record, e.g. '%s with ...'.", id.Name),
			)
		}
		return nil
	}

	if fbSt.exactBaseType != "" {
		baseVar := resolvedUnionVariant{kind: variantBaseType, baseType: fbSt.exactBaseType}
		if !v.variantCoveredByUnion(baseVar, uVariants) {
			if v.callSpecDepth > 0 {
				hasMatchingLit := false
				for _, uv := range uVariants {
					if (fbSt.exactBaseType == "text" && uv.kind == variantStringLit) ||
						(fbSt.exactBaseType == "number" && uv.kind == variantNumberLit) {
						hasMatchingLit = true
						break
					}
				}
				if hasMatchingLit {
					return nil
				}
			}
			var allowedDisplay []string
			for _, uv := range uVariants {
				allowedDisplay = append(allowedDisplay, uv.display())
			}
			return newError(
				"TypeError",
				fbLine,
				fbCol,
				v.source,
				fmt.Sprintf("Fallback of type %s is not statically guaranteed to belong to union %q (%s)", fbSt.exactBaseType, ex.TypeName, strings.Join(allowedDisplay, " | ")),
				fmt.Sprintf("Use an allowed literal, a 'def' constant, or a value already typed as '%s'.", ex.TypeName),
			)
		}
		return nil
	}

	return nil
}

func (v *typeValidator) validateTypeTarget(typeName string, line, col int, ctx string, requireRecord bool) error {
	if !requireRecord {
		if strings.HasPrefix(typeName, "map<") && strings.HasSuffix(typeName, ">") {
			if k, val, ok := splitMapTypeArgs(typeName[4 : len(typeName)-1]); ok {
				if err := v.validateTypeTarget(val, line, col, ctx, false); err != nil {
					return err
				}
				if err := v.validateTypeTarget(k, line, col, ctx, false); err != nil {
					return err
				}
				return v.checkHashableElemType(k, line, col, "map key", make(map[string]bool))
			}
		}
		for _, p := range []string{"sequence<", "set<", "bag<", "grid<"} {
			if strings.HasPrefix(typeName, p) && strings.HasSuffix(typeName, ">") {
				inner := typeName[len(p) : len(typeName)-1]
				if err := v.validateTypeTarget(inner, line, col, ctx, false); err != nil {
					return err
				}
				if p == "set<" || p == "bag<" {
					return v.checkHashableElemType(inner, line, col, p[:len(p)-1], make(map[string]bool))
				}
				return nil
			}
		}
	}
	switch typeName {
	case "text", "number":
		if requireRecord {
			return newError(
				"TypeError",
				line,
				col,
				v.source,
				fmt.Sprintf("Built-in type %q cannot be used with 'sequence of ... with'", typeName),
				"Only a 'def <name> ... end' record blueprint can be used with 'sequence of <name> with'.",
			)
		}
		return nil
	case "bool", "boolean":
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Boolean (%q) is not a built-in type in Ease", typeName),
			"Ease models states with explicit domain union types instead of booleans, e.g.: def status = \"active\" | \"inactive\".",
		)
	case "string":
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Unknown type 'string' after '%s'", ctx),
			"Did you mean 'text'? Ease uses 'text' instead of 'string'.",
		)
	}

	if info, ok := v.known[typeName]; ok {
		if requireRecord && !info.isRecord {
			return newError(
				"TypeError",
				line,
				col,
				v.source,
				fmt.Sprintf("Union %q is not a 'def' record blueprint for 'sequence of ... with'", typeName),
				fmt.Sprintf("Define a record with 'def %s ... end' to instantiate rows.", typeName),
			)
		}
		return nil
	}

	if constLine, isConst := v.consts[typeName]; isConst {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Constant %q (defined on line %d) is not a type or 'def' blueprint", typeName, constLine),
			fmt.Sprintf("After '%s', only built-in types (text, number) or a 'def' blueprint are allowed.", ctx),
		)
	}

	candidates := v.availableTypeNames(requireRecord)
	hint := fmt.Sprintf("After '%s', only built-in types (text, number) or a previously defined/imported 'def' blueprint are allowed.", ctx)
	if suggestion := closestTypeName(typeName, candidates); suggestion != "" {
		hint = fmt.Sprintf("Did you mean %q? %s", suggestion, hint)
	} else if len(candidates) > 0 {
		hint = fmt.Sprintf("%s Available types: %s.", hint, strings.Join(candidates, ", "))
	}

	return newError(
		"TypeError",
		line,
		col,
		v.source,
		fmt.Sprintf("Unknown type %q after '%s'", typeName, ctx),
		hint,
	)
}

func (v *typeValidator) availableTypeNames(recordsOnly bool) []string {
	var out []string
	if !recordsOnly {
		out = append(out, "text", "number")
	}
	var defs []string
	for name, info := range v.known {
		if recordsOnly && !info.isRecord {
			continue
		}
		defs = append(defs, name)
	}
	sort.Strings(defs)
	return append(out, defs...)
}

func closestTypeName(target string, candidates []string) string {
	best := ""
	bestDist := 3 // require edit distance <= 2
	tLower := strings.ToLower(target)
	for _, c := range candidates {
		d := levenshteinDistance(tLower, strings.ToLower(c))
		if d > 0 && d < bestDist {
			bestDist = d
			best = c
		}
	}
	return best
}

func levenshteinDistance(a, b string) int {
	ra := []rune(a)
	rb := []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}
	prev := make([]int, len(rb)+1)
	curr := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		curr[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 0
			if ra[i-1] != rb[j-1] {
				cost = 1
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			curr[j] = min(ins, del, sub)
		}
		prev, curr = curr, prev
	}
	return prev[len(rb)]
}

func (v *typeValidator) checkSaveCastExpr(ex *CastExpr, call *CallExpr) error {
	for _, arg := range call.Args {
		if err := v.checkExpr(arg); err != nil {
			return err
		}
		if err := v.checkNotCondition(arg); err != nil {
			return err
		}
		if err := v.checkNotVoidValue(arg); err != nil {
			return err
		}
	}
	if ex.Fallback != nil {
		if err := v.checkExpr(ex.Fallback); err != nil {
			return err
		}
		return newError(
			"TypeError",
			ex.OrLine,
			ex.OrCol,
			v.source,
			"'or' fallback cannot be used with 'save'",
			"Write: save \"./out.json\" data as json",
		)
	}
	if len(call.Args) != 2 {
		return nil
	}
	dataExpr := call.Args[1]
	dataSt := v.inferExprTypeState(dataExpr)
	switch ex.TypeName {
	case "text":
		if dataSt.exactRecord != "" || dataSt.listElemType != "" || (dataSt.exactBaseType != "" && dataSt.exactBaseType != "text") {
			return newError(
				"TypeError",
				ex.TypeLine,
				ex.TypeCol,
				v.source,
				"save ... as text requires a text value",
				"Use 'as json', 'as csv', or 'as bytes' for structured data or byte lists.",
			)
		}
		return nil
	case "json":
		if dataSt.exactBaseType == "text" {
			return newError(
				"TypeError",
				ex.TypeLine,
				ex.TypeCol,
				v.source,
				"Cannot save raw text with 'as json'; pass a record, list, or map instead",
				"To save a text string directly, omit 'as json': save \"./out.txt\" txt",
			)
		}
		if dataSt.exactBaseType == "number" {
			return newError(
				"TypeError",
				ex.TypeLine,
				ex.TypeCol,
				v.source,
				"Cannot save number with 'as json'",
				"Convert the number with 'as text' and save as text, or pass a record, list, or map with 'as json'.",
			)
		}
		if dataSt.isGrid() {
			return newError(
				"TypeError",
				ex.TypeLine,
				ex.TypeCol,
				v.source,
				"Cannot save grid with 'as json'",
				"Convert cells with 'filter <grid> where ...' or 'loop over <grid>' if you need JSON output.",
			)
		}
		return nil
	case "csv":
		return v.checkCSVFormatArg(dataExpr, ex.TypeLine, ex.TypeCol)
	case "bytes":
		if dataSt.listElemType != "" && dataSt.listElemType != "number" && dataSt.listElemType != "any" {
			return newError(
				"TypeError",
				ex.TypeLine,
				ex.TypeCol,
				v.source,
				fmt.Sprintf("save ... as bytes requires a list of byte numbers (0..255), got list of %s", dataSt.listElemType),
				"Pass a list of integer byte values (0..255) to 'save ... as bytes'.",
			)
		}
		if dataSt.exactRecord != "" || dataSt.exactBaseType != "" || dataSt.unionName != "" || dataSt.inboxElemType != "" {
			return newError(
				"TypeError",
				ex.TypeLine,
				ex.TypeCol,
				v.source,
				"save ... as bytes requires a list of byte numbers (0..255)",
				"Example: save \"./out.bin\" byte_list as bytes",
			)
		}
		return nil
	default:
		return newError(
			"TypeError",
			ex.TypeLine,
			ex.TypeCol,
			v.source,
			fmt.Sprintf("Unsupported format %q for 'save'", ex.TypeName),
			"Supported formats for 'save' are: text, json, csv, bytes.",
		)
	}
}

func (v *typeValidator) checkCSVFormatArg(target Expr, line, col int) error {
	if isConditionExpr(target) {
		return newError("TypeError", line, col, v.source, "Conditions cannot be formatted as csv", "Pass CSV text or a list of flat records/maps to 'as csv'.")
	}
	st := v.inferExprTypeState(target)
	if st.exactBaseType == "text" {
		return nil
	}
	if st.isMap() {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			"Cannot format map as csv; 'as csv' requires CSV text or a list of flat records/maps",
			"CSV tables require a sequence of flat records.",
		)
	}
	if st.isGrid() {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			"Cannot format grid as csv; 'as csv' requires CSV text or a list of flat records/maps",
			"CSV tables require a sequence of flat records.",
		)
	}
	if st.listElemType != "" {
		if st.listElemType == "map" || st.listElemType == "any" {
			return nil
		}
		if defDecl, isDef := v.defs[st.listElemType]; isDef {
			for _, f := range defDecl.Fields {
				if fieldType, nonFlat := v.nonFlatCSVFieldType(f); nonFlat {
					return newError(
						"TypeError",
						line,
						col,
						v.source,
						fmt.Sprintf("Cannot format record %q as csv: field '%s.%s' is %s (CSV fields must be text or number)", defDecl.Name, defDecl.Name, f.Name, fieldType),
						"Flatten nested records/lists into atomic text or number fields before converting to CSV.",
					)
				}
			}
			return nil
		}
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			fmt.Sprintf("Cannot format list of %s as csv; 'as csv' requires a list of flat records or maps", st.listElemType),
			"Use a list of flat 'def' records or maps with text/number fields.",
		)
	}
	if st.exactRecord != "" || st.exactBaseType != "" || st.unionName != "" || st.inboxElemType != "" {
		return newError(
			"TypeError",
			line,
			col,
			v.source,
			"Cannot format non-table value as csv; 'as csv' requires CSV text or a list of flat records/maps",
			"Wrap records in a list (e.g. 'rows as csv') or pass CSV text ('raw as csv').",
		)
	}
	return nil
}

func (v *typeValidator) nonFlatCSVFieldType(f DefField) (string, bool) {
	if _, isMap := f.Default.(*MapExpr); isMap {
		return "map", true
	}
	if _, isGrid := f.Default.(*GridExpr); isGrid {
		return "grid", true
	}
	if ts, isList := f.Default.(*TypedSequenceExpr); isList {
		return ts.ContainerKind(), true
	}
	if s, isList := f.Default.(*SequenceExpr); isList {
		return s.ContainerKind(), true
	}
	st := v.inferExprTypeState(f.Default)
	if st.listElemType != "" {
		return st.effectiveContainerKind(), true
	}
	if st.exactRecord != "" {
		return st.exactRecord, true
	}
	for _, opt := range f.Allowed {
		optSt := v.inferExprTypeState(opt)
		if optSt.exactRecord != "" {
			return optSt.exactRecord, true
		}
		if optSt.unionName != "" {
			for _, uv := range v.resolvedUnions[optSt.unionName] {
				if uv.kind == variantRecord {
					return uv.recordName, true
				}
			}
		}
	}
	return "", false
}

func (v *typeValidator) checkCastExpr(ex *CastExpr) error {
	if err := v.checkNotRequiredRecordPrototype(ex.Target); err != nil {
		return err
	}
	if _, isTargetCast := ex.Target.(*CastExpr); isTargetCast {
		return newError(
			"TypeError",
			ex.TypeLine,
			ex.TypeCol,
			v.source,
			"Cannot chain multiple 'as' conversions in one expression",
			"Assign the intermediate value to a named variable first (e.g. 'json_data = raw as json', then 'user = json_data as api_user').",
		)
	}
	if _, isFallbackCast := ex.Fallback.(*CastExpr); isFallbackCast {
		return newError(
			"TypeError",
			ex.OrLine,
			ex.OrCol,
			v.source,
			"Cannot chain multiple 'as' conversions in one expression",
			"Assign the intermediate value to a named variable first (e.g. 'json_data = raw as json', then 'user = json_data as api_user').",
		)
	}
	if v.isSystemIOCall(ex.Target, "save") {
		return v.checkSaveCastExpr(ex, ex.Target.(*CallExpr))
	}
	if err := v.checkExpr(ex.Target); err != nil {
		return err
	}
	if err := v.checkNotCondition(ex.Target); err != nil {
		return err
	}
	if err := v.checkNotVoidValue(ex.Target); err != nil {
		return err
	}
	if ex.MapKeyType != "" && ex.MapValType != "" {
		return v.checkCastMapTarget(ex)
	}
	if ex.TypeName == "grid" {
		return v.checkCastGridTarget(ex)
	}
	if handled, err := v.checkCastContainerTarget(ex); handled || err != nil {
		return err
	}
	isLoadCall := v.isSystemIOCall(ex.Target, "load")
	if ex.Fallback != nil && isLoadCall && (ex.TypeName == "text" || ex.TypeName == "bytes") {
		return v.checkCastLoadFallback(ex)
	}
	if ex.Fallback != nil && (ex.TypeName == "json" || ex.TypeName == "csv" || ex.TypeName == "bytes" || isLoadCall) {
		return v.checkCastDisallowedFallback(ex, isLoadCall)
	}
	if handled, err := v.checkCastFormatTarget(ex, isLoadCall); handled || err != nil {
		return err
	}
	if isLoadCall && ex.TypeName == "text" {
		return nil
	}
	if err := v.validateTypeTarget(ex.TypeName, ex.TypeLine, ex.TypeCol, "as", false); err != nil {
		return err
	}
	if ex.Fallback != nil {
		return v.checkCastFallback(ex)
	}
	return v.checkCastScalarOrUnionTarget(ex)
}

func (v *typeValidator) checkCastGridTarget(ex *CastExpr) error {
	if err := v.checkGridDimensionExpr(ex.GridXExpr, "x"); err != nil {
		return err
	}
	if err := v.checkGridDimensionExpr(ex.GridYExpr, "y"); err != nil {
		return err
	}
	targetSt := v.inferExprTypeState(ex.Target)
	if !targetSt.isSequence() {
		if !hasConcreteTypeInfo(targetSt) && v.exprDependsOnUnspecializedParam(ex.Target) {
			return nil
		}
		got := v.staticConcreteType(targetSt)
		if got == "" {
			got = "non-sequence"
		}
		return newError(
			"TypeError",
			ex.TypeLine,
			ex.TypeCol,
			v.source,
			fmt.Sprintf("Cannot convert %s to 'grid' with 'as grid'", got),
			"'as grid <x> <y>' requires a sequence.",
		)
	}
	if ex.Fallback != nil {
		if err := v.checkExpr(ex.Fallback); err != nil {
			return err
		}
		if err := v.checkNotCondition(ex.Fallback); err != nil {
			return err
		}
		fbSt := v.inferExprTypeState(ex.Fallback)
		if !fbSt.isGrid() {
			got := v.staticConcreteType(fbSt)
			if got == "" {
				got = "incompatible value"
			}
			return newError(
				"TypeError",
				ex.OrLine,
				ex.OrCol,
				v.source,
				fmt.Sprintf("Fallback for 'as grid' must be a grid, got %s", got),
				"Provide a fallback grid of matching element type (e.g. 'or (grid w h of number)').",
			)
		}
		if targetSt.listElemType != "" && targetSt.listElemType != "any" && fbSt.listElemType != "" && fbSt.listElemType != "any" && fbSt.listElemType != targetSt.listElemType {
			return newError(
				"TypeError",
				ex.OrLine,
				ex.OrCol,
				v.source,
				fmt.Sprintf("Fallback grid element type mismatch: expected grid of %s, got grid of %s", targetSt.listElemType, fbSt.listElemType),
				fmt.Sprintf("Use a fallback of type 'grid of %s'.", targetSt.listElemType),
			)
		}
	}
	return nil
}

func (v *typeValidator) checkCastMapTarget(ex *CastExpr) error {
	if ex.Fallback != nil {
		return newError(
			"TypeError",
			ex.OrLine,
			ex.OrCol,
			v.source,
			"'or' fallback cannot be used with 'as map of ...'",
			"Convert directly with '<expr> as map of <Val> by text'.",
		)
	}
	if err := v.validateTypeTarget(ex.MapValType, ex.TypeLine, ex.TypeCol, "as map of", false); err != nil {
		return err
	}
	if err := v.validateTypeTarget(ex.MapKeyType, ex.TypeLine, ex.TypeCol, "as map ... by", false); err != nil {
		return err
	}
	return v.checkJSONMapKeyType(ex.MapKeyType, ex.TypeLine, ex.TypeCol, "as map of ... by")
}

func (v *typeValidator) checkCastContainerTarget(ex *CastExpr) (bool, error) {
	typedSetBagKind, typedSetBagElem, isTypedSetBag := "", "", false
	typedSeqElem, isTypedSeq := "", false
	if strings.HasPrefix(ex.TypeName, "set<") && strings.HasSuffix(ex.TypeName, ">") {
		typedSetBagKind, typedSetBagElem, isTypedSetBag = "set", ex.TypeName[4:len(ex.TypeName)-1], true
	} else if strings.HasPrefix(ex.TypeName, "bag<") && strings.HasSuffix(ex.TypeName, ">") {
		typedSetBagKind, typedSetBagElem, isTypedSetBag = "bag", ex.TypeName[4:len(ex.TypeName)-1], true
	} else if strings.HasPrefix(ex.TypeName, "sequence<") && strings.HasSuffix(ex.TypeName, ">") {
		typedSeqElem, isTypedSeq = ex.TypeName[9:len(ex.TypeName)-1], true
	}
	if ex.TypeName != "set" && ex.TypeName != "bag" && ex.TypeName != "sequence" && !isTypedSetBag && !isTypedSeq {
		return false, nil
	}
	displayTarget := ex.TypeName
	kindName := ex.TypeName
	if isTypedSetBag {
		kindName = typedSetBagKind
		displayTarget = typedSetBagKind + " of " + typedSetBagElem
	} else if isTypedSeq {
		kindName = "sequence"
		displayTarget = "sequence of " + typedSeqElem
	}
	if ex.Fallback != nil {
		return true, newError(
			"TypeError",
			ex.OrLine,
			ex.OrCol,
			v.source,
			fmt.Sprintf("'or' fallback cannot be used with 'as %s'", displayTarget),
			fmt.Sprintf("Convert directly with '<expr> as %s'.", displayTarget),
		)
	}
	if isTypedSetBag {
		if err := v.validateTypeTarget(typedSetBagElem, ex.TypeLine, ex.TypeCol, "as "+kindName+" of", false); err != nil {
			return true, err
		}
		if err := v.checkHashableElemType(typedSetBagElem, ex.TypeLine, ex.TypeCol, "as "+kindName+" of", make(map[string]bool)); err != nil {
			return true, err
		}
	}
	if isTypedSeq {
		if err := v.validateTypeTarget(typedSeqElem, ex.TypeLine, ex.TypeCol, "as sequence of", false); err != nil {
			return true, err
		}
	}
	targetSt := v.inferExprTypeState(ex.Target)
	if ex.TypeName == "sequence" || isTypedSeq {
		if targetSt.isGrid() || targetSt.isSequence() || targetSt.isMap() && isTypedSeq && targetSt.mapKeyType == "" {
			return true, nil
		}
		if !hasConcreteTypeInfo(targetSt) {
			return true, nil
		}
		if targetSt.isMap() {
			return true, newError(
				"TypeError",
				ex.TypeLine,
				ex.TypeCol,
				v.source,
				fmt.Sprintf("Cannot convert unordered map to '%s' with 'as %s'", displayTarget, displayTarget),
				"Maps are unordered and cannot be cast with 'as sequence'. Use 'sort <map> by it.value' (or 'by it.key') directly to get an ordered sequence of .key/.value entries.",
			)
		}
		return true, newError(
			"TypeError",
			ex.TypeLine,
			ex.TypeCol,
			v.source,
			fmt.Sprintf("Cannot convert container to '%s' with 'as %s'", displayTarget, displayTarget),
			"Use 'sort <c>' to convert a set or bag into an ordered sequence.",
		)
	}
	return true, v.checkCastSetBagTargetState(ex, targetSt, displayTarget, typedSetBagElem, isTypedSetBag)
}

func (v *typeValidator) checkCastSetBagTargetState(ex *CastExpr, targetSt varTypeState, displayTarget, typedSetBagElem string, isTypedSetBag bool) error {
	if targetSt.listElemType == "" {
		if !hasConcreteTypeInfo(targetSt) && v.exprDependsOnUnspecializedParam(ex.Target) {
			return nil
		}
		got := v.staticConcreteType(targetSt)
		if got == "" {
			got = "non-container"
		}
		return newError(
			"TypeError",
			ex.TypeLine,
			ex.TypeCol,
			v.source,
			fmt.Sprintf("Cannot convert %s with 'as %s'", got, displayTarget),
			fmt.Sprintf("'as %s' requires a sequence, set, bag, or map (map values).", displayTarget),
		)
	}
	if isTypedSetBag && targetSt.listElemType != "any" && targetSt.listElemType != typedSetBagElem {
		return newError(
			"TypeError",
			ex.TypeLine,
			ex.TypeCol,
			v.source,
			fmt.Sprintf("Cannot convert %s of %s with 'as %s'", targetSt.effectiveContainerKind(), targetSt.listElemType, displayTarget),
			fmt.Sprintf("Element type mismatch: expected %s, got %s.", typedSetBagElem, targetSt.listElemType),
		)
	}
	if targetSt.listElemType != "any" {
		return v.checkHashableElemType(targetSt.listElemType, ex.TypeLine, ex.TypeCol, "as "+displayTarget, make(map[string]bool))
	}
	return nil
}

func (v *typeValidator) checkCastLoadFallback(ex *CastExpr) error {
	if err := v.checkExpr(ex.Fallback); err != nil {
		return err
	}
	if err := v.checkNotCondition(ex.Fallback); err != nil {
		return err
	}
	if err := v.checkNotVoidValue(ex.Fallback); err != nil {
		return err
	}
	if ex.TypeName == "text" {
		return v.checkTypedElementValue("text", ex.Fallback, "use as fallback in", "load")
	}
	fbSt := v.inferExprTypeState(ex.Fallback)
	if fbSt.effectiveContainerKind() != "sequence" || fbSt.listElemType != "number" {
		return newError(
			"TypeError",
			ex.OrLine,
			ex.OrCol,
			v.source,
			"'load ... as bytes or' fallback must be a sequence of numbers",
			"Example: load \"./blob.bin\" as bytes or sequence of number",
		)
	}
	return nil
}

func (v *typeValidator) checkCastDisallowedFallback(ex *CastExpr, isLoadCall bool) error {
	if err := v.checkExpr(ex.Fallback); err != nil {
		return err
	}
	if err := v.checkNotCondition(ex.Fallback); err != nil {
		return err
	}
	if isLoadCall {
		return newError(
			"TypeError",
			ex.OrLine,
			ex.OrCol,
			v.source,
			fmt.Sprintf("'or' fallback cannot be used with 'load ... as %s'", ex.TypeName),
			"Handle file loading errors separately; 'or' fallbacks are for value conversions.",
		)
	}
	return newError(
		"TypeError",
		ex.OrLine,
		ex.OrCol,
		v.source,
		fmt.Sprintf("'or' fallback cannot be used with 'as %s'", ex.TypeName),
		fmt.Sprintf("'as %s' does not support 'or' fallbacks.", ex.TypeName),
	)
}

func (v *typeValidator) checkCastFormatTarget(ex *CastExpr, isLoadCall bool) (bool, error) {
	switch ex.TypeName {
	case "bytes":
		if !isLoadCall {
			return true, newError(
				"TypeError",
				ex.TypeLine,
				ex.TypeCol,
				v.source,
				"Target type \"bytes\" can only be used with 'load <path> as bytes' or 'save <path> <data> as bytes'",
				"Write: load \"./path\" as bytes",
			)
		}
		return true, nil
	case "json":
		if isLoadCall {
			return true, nil
		}
		return true, v.checkCastJSONTarget(ex)
	case "csv":
		if isLoadCall {
			return true, nil
		}
		return true, v.checkCSVFormatArg(ex.Target, ex.TypeLine, ex.TypeCol)
	}
	return false, nil
}

func (v *typeValidator) checkCastJSONTarget(ex *CastExpr) error {
	if isConditionExpr(ex.Target) {
		return newError("TypeError", ex.TypeLine, ex.TypeCol, v.source, "Conditions cannot be formatted with 'as json'", "Model states with explicit union types or records.")
	}
	targetSt := v.inferExprTypeState(ex.Target)
	if targetSt.exactBaseType == "number" {
		return newError(
			"TypeError",
			ex.TypeLine,
			ex.TypeCol,
			v.source,
			"Cannot format number with 'as json'",
			"Use '<num> as text' for numbers, or pass a record, list, map, or JSON text to 'as json'.",
		)
	}
	if targetSt.inboxElemType != "" {
		return newError(
			"TypeError",
			ex.TypeLine,
			ex.TypeCol,
			v.source,
			"Cannot format inbox with 'as json'",
			"Pass JSON text to parse, or a record, list, or map to serialize with 'as json'.",
		)
	}
	if targetSt.isGrid() {
		return newError(
			"TypeError",
			ex.TypeLine,
			ex.TypeCol,
			v.source,
			"Cannot format grid with 'as json'",
			"Convert cells with 'filter <grid> where ...' or 'loop over <grid>' if you need JSON output.",
		)
	}
	if targetSt.isMap() {
		return v.checkJSONMapKeyType(targetSt.mapKeyType, ex.TypeLine, ex.TypeCol, "as json")
	}
	return nil
}

func (v *typeValidator) checkCastScalarOrUnionTarget(ex *CastExpr) error {
	targetSt := v.inferExprTypeState(ex.Target)
	if ex.TypeName == "number" || ex.TypeName == "text" {
		if targetSt.exactRecord != "" {
			return newError(
				"TypeError",
				ex.TypeLine,
				ex.TypeCol,
				v.source,
				fmt.Sprintf("Cannot convert %s to %s", targetSt.exactRecord, ex.TypeName),
				fmt.Sprintf("Only atomic values (text, number) or scalar sequences can be cast with 'as %s'.", ex.TypeName),
			)
		}
		if targetSt.isMap() || targetSt.isGrid() || targetSt.containerKind == "set" || targetSt.containerKind == "bag" {
			return newError(
				"TypeError",
				ex.TypeLine,
				ex.TypeCol,
				v.source,
				fmt.Sprintf("Cannot convert %s to %s", targetSt.effectiveContainerKind(), ex.TypeName),
				fmt.Sprintf("Only atomic values (text, number) or scalar sequences can be cast with 'as %s'.", ex.TypeName),
			)
		}
		if targetSt.listElemType != "" && targetSt.listElemType != "any" && v.known[targetSt.listElemType].isRecord {
			return newError(
				"TypeError",
				ex.TypeLine,
				ex.TypeCol,
				v.source,
				fmt.Sprintf("Cannot convert sequence of %s to %s", targetSt.listElemType, ex.TypeName),
				"Sequences of records cannot be cast to scalar types.",
			)
		}
		return nil
	}
	uVariants, isUnion := v.resolvedUnions[ex.TypeName]
	if !isUnion || targetSt.listElemType == "" || targetSt.listElemType == "any" || !v.known[targetSt.listElemType].isRecord {
		return nil
	}
	for _, uv := range uVariants {
		if uv.kind == variantRecord && uv.recordName == targetSt.listElemType {
			return nil
		}
	}
	return newError(
		"TypeError",
		ex.TypeLine,
		ex.TypeCol,
		v.source,
		fmt.Sprintf("Cannot validate sequence of %s as union %q", targetSt.listElemType, ex.TypeName),
		fmt.Sprintf("Sequence element type %q does not match any variant of %s.", targetSt.listElemType, ex.TypeName),
	)
}

func (v *typeValidator) inferCastExprTypeState(ex *CastExpr) varTypeState {
	if ex.MapKeyType != "" && ex.MapValType != "" {
		return varTypeState{containerKind: "map", mapKeyType: ex.MapKeyType, listElemType: ex.MapValType}
	}
	switch ex.TypeName {
	case "bytes":
		return varTypeState{listElemType: "number"}
	case "csv":
		if v.isSystemIOCall(ex.Target, "load") {
			return varTypeState{listElemType: "map"}
		}
		targetSt := v.inferExprTypeState(ex.Target)
		if targetSt.exactBaseType == "text" {
			return varTypeState{listElemType: "map"}
		}
		if targetSt.listElemType != "" {
			return varTypeState{exactNonRecord: true, exactBaseType: "text"}
		}
		return varTypeState{}
	case "json":
		if v.isSystemIOCall(ex.Target, "load") {
			return varTypeState{}
		}
		targetSt := v.inferExprTypeState(ex.Target)
		if targetSt.exactRecord != "" || targetSt.listElemType != "" {
			return varTypeState{exactNonRecord: true, exactBaseType: "text"}
		}
		return varTypeState{}
	case "set", "bag":
		targetSt := v.inferExprTypeState(ex.Target)
		if targetSt.listElemType != "" {
			return varTypeState{
				containerKind:    ex.TypeName,
				listElemType:     targetSt.listElemType,
				listElemVariants: targetSt.listElemVariants,
				fromParam:        targetSt.fromParam,
			}
		}
		return varTypeState{
			containerKind: ex.TypeName,
			listElemType:  "any",
			fromParam:     !hasConcreteTypeInfo(targetSt) && v.exprDependsOnUnspecializedParam(ex.Target),
		}
	case "grid":
		targetSt := v.inferExprTypeState(ex.Target)
		elem := targetSt.listElemType
		if elem == "" && ex.Fallback != nil {
			elem = v.inferExprTypeState(ex.Fallback).listElemType
		}
		if elem == "" {
			elem = "any"
		}
		return varTypeState{
			containerKind:    "grid",
			listElemType:     elem,
			listElemVariants: targetSt.listElemVariants,
			fromParam:        targetSt.fromParam,
		}
	case "sequence":
		targetSt := v.inferExprTypeState(ex.Target)
		if targetSt.listElemType != "" {
			return varTypeState{
				containerKind:    "sequence",
				listElemType:     targetSt.listElemType,
				listElemVariants: targetSt.listElemVariants,
			}
		}
		return varTypeState{containerKind: "sequence", listElemType: "any"}
	default:
		if strings.HasPrefix(ex.TypeName, "set<") && strings.HasSuffix(ex.TypeName, ">") {
			return varTypeState{containerKind: "set", listElemType: ex.TypeName[4 : len(ex.TypeName)-1]}
		}
		if strings.HasPrefix(ex.TypeName, "bag<") && strings.HasSuffix(ex.TypeName, ">") {
			return varTypeState{containerKind: "bag", listElemType: ex.TypeName[4 : len(ex.TypeName)-1]}
		}
		targetSt := v.inferExprTypeState(ex.Target)
		if targetSt.listElemType != "" && !targetSt.isMap() {
			return varTypeState{containerKind: targetSt.effectiveContainerKind(), listElemType: ex.TypeName}
		}
		if !hasConcreteTypeInfo(targetSt) && v.exprDependsOnUnspecializedParam(ex.Target) {
			return varTypeState{fromParam: true}
		}
		return v.typeStateFromName(ex.TypeName)
	}
}
