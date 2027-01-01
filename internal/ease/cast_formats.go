package ease

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

func mapToRecord(rawMap map[string]Value, proto *RecordValue, env *Env, path string, fromCSV bool) (*RecordValue, error) {
	fields := make(map[string]Value, len(proto.Fields))
	order := make([]string, len(proto.Order))
	copy(order, proto.Order)

	for _, fieldName := range proto.Order {
		defaultVal := proto.Fields[fieldName]
		fieldPath := path + "." + fieldName
		rawVal, exists := rawMap[fieldName]
		if !exists {
			return nil, fmt.Errorf("Missing field '%s'", fieldPath)
		}
		if opts, hasAllowed := proto.Allowed[fieldName]; hasAllowed && len(opts) > 0 {
			converted, cErr := coerceCSVOrUnionOptions(rawVal, opts, env, fieldPath, fromCSV)
			if cErr != nil {
				allowed := formatUnionOptions(opts)
				return nil, fmt.Errorf("Invalid value %s for field '%s': allowed values are %s (%s)", FormatValue(rawVal), fieldPath, strings.Join(allowed, ", "), cErr.Error())
			}
			fields[fieldName] = converted
			continue
		}
		converted, err := coerceToTemplate(rawVal, defaultVal, env, fieldPath, fromCSV)
		if err != nil {
			return nil, err
		}
		fields[fieldName] = converted
	}

	return &RecordValue{
		TypeName:    proto.TypeName,
		Fields:      fields,
		Allowed:     proto.Allowed,
		Order:       order,
		IsPrototype: false,
	}, nil
}

func coerceCSVOrUnionOptions(rawVal Value, opts []Value, env *Env, fieldPath string, fromCSV bool) (Value, error) {
	if fromCSV {
		if s, isStr := rawVal.(string); isStr {
			if n, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
				for _, opt := range opts {
					if _, isNumOpt := opt.(float64); isNumOpt && opt == n {
						return n, nil
					}
					if bt, isBT := opt.(BaseTypeValue); isBT && string(bt) == "number" {
						return n, nil
					}
					if nr, isNR := opt.(*NumberRangeValue); isNR && matchNumberBounds(n, nr.Bounds) {
						return n, nil
					}
				}
			}
		}
	}
	return coerceToUnionOptions(rawVal, opts, env, fieldPath)
}

func coerceToTemplate(val Value, template Value, env *Env, path string, fromCSV bool) (Value, error) {
	switch tmpl := template.(type) {
	case float64:
		if fromCSV {
			if s, isStr := val.(string); isStr {
				n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
				if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
					return nil, fmt.Errorf("Field '%s' expected number, got %s (%s)", path, structuredTypeName(val), FormatValue(val))
				}
				return n, nil
			}
		}
		n, ok := val.(float64)
		if !ok {
			return nil, fmt.Errorf("Field '%s' expected number, got %s (%s)", path, structuredTypeName(val), FormatValue(val))
		}
		return n, nil
	case string:
		s, ok := val.(string)
		if !ok {
			return nil, fmt.Errorf("Field '%s' expected text, got %s (%s)", path, structuredTypeName(val), FormatValue(val))
		}
		return s, nil
	case *RecordValue:
		if subRec, ok := val.(*RecordValue); ok && subRec.TypeName == tmpl.TypeName {
			return subRec, nil
		}
		subMap, ok := val.(*RawMapValue)
		if !ok || subMap == nil {
			return nil, fmt.Errorf("Field '%s' expected %s map/record, got %s", path, tmpl.TypeName, structuredTypeName(val))
		}
		return mapToRecord(subMap.Fields, tmpl, env, path, subMap.FromCSV)
	case *SequenceValue:
		lv, ok := val.(*SequenceValue)
		if !ok {
			return nil, fmt.Errorf("Field '%s' expected sequence, got %s", path, structuredTypeName(val))
		}
		if (tmpl.ElemType == "number" || tmpl.ElemType == "text") && lv.ElemType != "" && lv.ElemType != tmpl.ElemType {
			return nil, fmt.Errorf("Field '%s' expected sequence of %s, got sequence of %s", path, tmpl.ElemType, lv.ElemType)
		}
		lvElems := lv.ToSlice()
		if tmpl.ElemType != "" && len(lvElems) == 0 && lv.ElemType != "" && lv.ElemType != tmpl.ElemType {
			if _, isUnion := lookupUnion(env, tmpl.ElemType); !isUnion {
				return nil, fmt.Errorf("Field '%s' expected sequence of %s, got sequence of %s", path, tmpl.ElemType, lv.ElemType)
			}
		}
		if tmpl.ElemType != "" {
			elems, err := coerceTypedListElements(lvElems, tmpl.ElemType, env, path)
			if err != nil {
				return nil, err
			}
			return NewSequence(tmpl.ElemType, elems...), nil
		}
		elems := make([]Value, 0, len(lvElems))
		outElemType := tmpl.ElemType
		for idx, item := range lvElems {
			elemPath := fmt.Sprintf("%s.%d", path, idx+1)
			et := structuredTypeName(item)
			if idx == 0 {
				outElemType = et
			} else if et != outElemType {
				return nil, fmt.Errorf("Element '%s' expected %s, got %s", elemPath, outElemType, et)
			}
			elems = append(elems, item)
		}
		return NewSequence(outElemType, elems...), nil
	case *SetValue:
		var rawElems []Value
		switch v := val.(type) {
		case *SetValue:
			rawElems = v.ToSortedSlice()
		case *SequenceValue:
			rawElems = v.ToSlice()
		default:
			return nil, fmt.Errorf("Field '%s' expected set or JSON array, got %s", path, structuredTypeName(val))
		}
		if tmpl.ElemType != "" {
			elems, err := coerceTypedListElements(rawElems, tmpl.ElemType, env, path)
			if err != nil {
				return nil, err
			}
			return NewSet(tmpl.ElemType, elems...), nil
		}
		return NewSet(tmpl.ElemType, rawElems...), nil
	case *BagValue:
		var rawElems []Value
		switch v := val.(type) {
		case *BagValue:
			rawElems = v.ToSortedSlice()
		case *SequenceValue:
			rawElems = v.ToSlice()
		default:
			return nil, fmt.Errorf("Field '%s' expected bag or JSON array, got %s", path, structuredTypeName(val))
		}
		if tmpl.ElemType != "" {
			elems, err := coerceTypedListElements(rawElems, tmpl.ElemType, env, path)
			if err != nil {
				return nil, err
			}
			return NewBag(tmpl.ElemType, elems...), nil
		}
		return NewBag(tmpl.ElemType, rawElems...), nil
	case *MapValue:
		return coerceRawMapToTypedMap(val, tmpl.KeyType, tmpl.ValType, env, path)
	default:
		return val, nil
	}
}

func structuredTypeName(v any) string {
	if v == nil {
		return "none"
	}
	return TypeName(v)
}

func (ev *Evaluator) parseJSONValue(rawStr string, line, col int) (Value, error) {
	if strings.TrimSpace(rawStr) == "" {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			"Cannot parse empty text as json",
			"Provide non-empty JSON text before 'as json'.",
		)
	}
	if len(rawStr) > maxFileSize {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("JSON input exceeds %d MB limit", maxFileSize/(1024*1024)),
			"Keep JSON inputs within the 50 MB size limit.",
		)
	}
	var parsed any
	if err := json.Unmarshal([]byte(rawStr), &parsed); err != nil {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Invalid JSON in 'as json': %v", err),
			"Provide valid JSON text.",
		)
	}
	val, depthErr := jsonAnyToEaseWithDepth(parsed, 0)
	if depthErr != nil {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			depthErr.Error(),
			fmt.Sprintf("Keep JSON nesting within %d levels.", maxJSONDepth),
		)
	}
	return val, nil
}

func (ev *Evaluator) formatJSONValue(val Value, line, col int) (string, error) {
	switch v := val.(type) {
	case *RecordValue, *SequenceValue, *SetValue, *BagValue, *RawMapValue, *MapValue:
		if err := validateJSONEncodable(v); err != nil {
			return "", newError("TypeError", line, col, ev.source, err.Error(), "Conditions and union definitions cannot be serialized as JSON.")
		}
		b, err := json.Marshal(easeValueToJSON(v))
		if err != nil {
			return "", newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Cannot format %s as json: %v", TypeName(val), err), "")
		}
		return string(b), nil
	case float64:
		return "", newError(
			"TypeError",
			line,
			col,
			ev.source,
			"Cannot format number with 'as json'",
			fmt.Sprintf("Use '%s as text' for numbers, or pass a record, list, map, or JSON text to 'as json'.", FormatValue(v)),
		)
	default:
		return "", newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Cannot format %s as json", TypeName(val)),
			"Pass JSON text to parse, or a record, list, or map to serialize with 'as json'.",
		)
	}
}

func (ev *Evaluator) formatCSVValue(val Value, env *Env, line, col int) (string, error) {
	lv, ok := val.(*SequenceValue)
	if !ok {
		return "", newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Cannot format %s as csv; 'as csv' requires CSV text or a sequence of flat records/maps", TypeName(val)),
			"Wrap records in a sequence (e.g. 'rows as csv') or pass CSV text ('raw as csv').",
		)
	}
	lvElems := lv.ToSlice()

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)

	if lv.ElemType != "" {
		protoVal, ok := lookupTypeInEnv(env, lv.ElemType)
		if !ok {
			if lv.ElemType == "map" {
				goto formatMapRows
			}
			return "", newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Cannot format list of %s as csv; 'as csv' requires a list of flat records or maps", lv.ElemType),
				"Use a list of flat 'def' records or maps with text/number fields.",
			)
		}
		proto, isRec := protoVal.(*RecordValue)
		if !isRec {
			return "", newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Cannot format list of %s as csv; 'as csv' requires a list of flat records or maps", lv.ElemType),
				"Use a list of flat 'def' records or maps with text/number fields.",
			)
		}
		for _, fieldName := range proto.Order {
			if opts, hasUnion := proto.Allowed[fieldName]; hasUnion {
				for _, opt := range opts {
					if optRec, isOptRec := opt.(*RecordValue); isOptRec && optRec.IsPrototype {
						return "", newError(
							"TypeError",
							line,
							col,
							ev.source,
							fmt.Sprintf("Cannot format record %q as csv: field '%s.%s' is %s (CSV fields must be text or number)", proto.TypeName, proto.TypeName, fieldName, optRec.TypeName),
							"Flatten nested records/lists into atomic text or number fields before converting to CSV.",
						)
					}
				}
			}
			fVal := proto.Fields[fieldName]
			if _, isList := fVal.(*SequenceValue); isList {
				return "", newError(
					"TypeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Cannot format record %q as csv: field '%s.%s' is sequence (CSV fields must be text or number)", proto.TypeName, proto.TypeName, fieldName),
					"Flatten nested records/sequences into atomic text or number fields before converting to CSV.",
				)
			}
			if _, isSet := fVal.(*SetValue); isSet {
				return "", newError(
					"TypeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Cannot format record %q as csv: field '%s.%s' is set (CSV fields must be text or number)", proto.TypeName, proto.TypeName, fieldName),
					"Flatten nested records/sets into atomic text or number fields before converting to CSV.",
				)
			}
			if _, isBag := fVal.(*BagValue); isBag {
				return "", newError(
					"TypeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Cannot format record %q as csv: field '%s.%s' is bag (CSV fields must be text or number)", proto.TypeName, proto.TypeName, fieldName),
					"Flatten nested records/bags into atomic text or number fields before converting to CSV.",
				)
			}
			if _, isSubRec := fVal.(*RecordValue); isSubRec {
				return "", newError(
					"TypeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Cannot format record %q as csv: field '%s.%s' is %s (CSV fields must be text or number)", proto.TypeName, proto.TypeName, fieldName, TypeName(fVal)),
					"Flatten nested records/sequences into atomic text or number fields before converting to CSV.",
				)
			}
		}
		headers := proto.Order
		if err := w.Write(headers); err != nil {
			return "", newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to write CSV header: %v", err), "")
		}
		for idx, el := range lvElems {
			rec, ok := el.(*RecordValue)
			if !ok {
				return "", newError("TypeError", line, col, ev.source, fmt.Sprintf("CSV row at index %d must be %s, got %s", idx+1, proto.TypeName, TypeName(el)), "")
			}
			row := make([]string, len(headers))
			for i, h := range headers {
				fv := rec.Fields[h]
				if _, isList := fv.(*SequenceValue); isList {
					return "", newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot format record %q as csv: field '%s.%s' is sequence (CSV fields must be text or number)", rec.TypeName, rec.TypeName, h), "")
				}
				if _, isSet := fv.(*SetValue); isSet {
					return "", newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot format record %q as csv: field '%s.%s' is set (CSV fields must be text or number)", rec.TypeName, rec.TypeName, h), "")
				}
				if _, isBag := fv.(*BagValue); isBag {
					return "", newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot format record %q as csv: field '%s.%s' is bag (CSV fields must be text or number)", rec.TypeName, rec.TypeName, h), "")
				}
				if _, isSubRec := fv.(*RecordValue); isSubRec {
					return "", newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot format record %q as csv: field '%s.%s' is %s (CSV fields must be text or number)", rec.TypeName, rec.TypeName, h, TypeName(fv)), "")
				}
				row[i] = FormatValue(fv)
			}
			if err := w.Write(row); err != nil {
				return "", newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to write CSV row %d: %v", idx+1, err), "")
			}
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return "", newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to flush CSV output: %v", err), "")
		}
		return buf.String(), nil
	}

formatMapRows:
	if len(lvElems) == 0 {
		return "", newError(
			"TypeError",
			line,
			col,
			ev.source,
			"Cannot format empty untyped sequence as csv without column headers",
			"Create a typed record sequence (e.g. 'sequence of MyRow') or provide at least one map row.",
		)
	}
	if firstRec, isRec := lvElems[0].(*RecordValue); isRec {
		headers := firstRec.Order
		if err := w.Write(headers); err != nil {
			return "", newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to write CSV header: %v", err), "")
		}
		for idx, el := range lvElems {
			rec, ok := el.(*RecordValue)
			if !ok || rec.TypeName != firstRec.TypeName {
				return "", newError("TypeError", line, col, ev.source, fmt.Sprintf("CSV row at index %d must be %s, got %s", idx+1, firstRec.TypeName, TypeName(el)), "")
			}
			row := make([]string, len(headers))
			for i, h := range headers {
				fv := rec.Fields[h]
				switch fv.(type) {
				case string, float64:
					row[i] = FormatValue(fv)
				default:
					return "", newError("TypeError", line, col, ev.source, fmt.Sprintf("Cannot format record %q as csv: field '%s.%s' is %s (CSV fields must be text or number)", rec.TypeName, rec.TypeName, h, TypeName(fv)), "")
				}
			}
			if err := w.Write(row); err != nil {
				return "", newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to write CSV row %d: %v", idx+1, err), "")
			}
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return "", newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to flush CSV output: %v", err), "")
		}
		return buf.String(), nil
	}

	firstMap, isMap := lvElems[0].(*RawMapValue)
	if !isMap {
		return "", newError(
			"TypeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("Cannot format sequence of %s as csv; 'as csv' requires a sequence of flat records or maps", TypeName(lvElems[0])),
			"Use a sequence of flat 'def' records or maps with text/number fields.",
		)
	}
	headers := firstMap.Order
	if len(headers) == 0 {
		return "", newError("TypeError", line, col, ev.source, "Cannot format empty map row as csv", "")
	}
	if err := w.Write(headers); err != nil {
		return "", newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to write CSV header: %v", err), "")
	}
	for idx, el := range lvElems {
		mv, ok := el.(*RawMapValue)
		if !ok {
			return "", newError("TypeError", line, col, ev.source, fmt.Sprintf("CSV row at index %d must be a map, got %s", idx+1, TypeName(el)), "")
		}
		if len(mv.Fields) != len(headers) {
			return "", newError("RuntimeError", line, col, ev.source, fmt.Sprintf("CSV row at index %d has %d columns, expected %d", idx+1, len(mv.Fields), len(headers)), "")
		}
		row := make([]string, len(headers))
		for i, h := range headers {
			fv, exists := mv.Fields[h]
			if !exists {
				return "", newError("RuntimeError", line, col, ev.source, fmt.Sprintf("CSV row at index %d is missing column %q", idx+1, h), "")
			}
			switch fv.(type) {
			case string, float64:
				row[i] = FormatValue(fv)
			default:
				return "", newError("TypeError", line, col, ev.source, fmt.Sprintf("CSV field %q at row %d must be text or number, got %s", h, idx+1, TypeName(fv)), "")
			}
		}
		if err := w.Write(row); err != nil {
			return "", newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to write CSV row %d: %v", idx+1, err), "")
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to flush CSV output: %v", err), "")
	}
	return buf.String(), nil
}
