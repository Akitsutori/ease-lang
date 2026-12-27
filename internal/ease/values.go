package ease

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

type Value = any

// RecordValue represents an Ease `def` prototype or instance created with `with`.
type RecordValue struct {
	TypeName    string
	Fields      map[string]Value
	Allowed     map[string][]Value
	Required    map[string]bool
	Order       []string
	IsPrototype bool
}

// RawMapValue represents a structured key-value object produced by `<text> as json` or `as csv`.
type RawMapValue struct {
	Fields  map[string]Value
	Order   []string
	FromCSV bool
}

// MapEntryValue represents a single `(key, value)` entry bound to `it` during `map` iteration.
type MapEntryValue struct {
	Key Value
	Val Value
}

// ModuleValue encapsulates an imported `.ease` module's isolated scope and functions.
type ModuleValue struct {
	Name   string
	Env    *Env
	Source string
}

// UnionValue represents a union value-space defined with `def <name> = v1 | v2 | ...`.
type UnionValue struct {
	TypeName string
	Values   []Value
}

// BaseTypeValue represents a base type member (`text` or `number`) inside a union.
type BaseTypeValue string

// NumberRangeValue represents a constrained number domain type (`number >= 0`, etc.) at runtime.
type NumberRangeValue struct {
	TypeName string
	Bounds   []resolvedBound
}

// TextPatternValue represents a structured text domain type (`"{Digit: 4}"`, etc.) at runtime.
type TextPatternValue struct {
	TypeName string
	Pattern  *resolvedTextPattern
}

// FormatValue returns a clean, beginner-friendly display string for an Ease value.
func FormatValue(v Value) string {
	switch val := v.(type) {
	case nil:
		return "none"
	case bool:
		if val {
			return "true"
		}
		return "false"
	case float64:
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return fmt.Sprintf("%v", val)
		}
		if val == 0 {
			return "0"
		}
		if val == math.Trunc(val) {
			return strconv.FormatFloat(val, 'f', 0, 64)
		}
		return strconv.FormatFloat(val, 'f', -1, 64)
	case string:
		return val
	case *SequenceValue:
		parts := make([]string, 0, val.Len())
		val.ForEach(func(_ int, el Value) bool {
			if s, ok := el.(string); ok {
				parts = append(parts, strconv.Quote(s))
			} else {
				parts = append(parts, FormatValue(el))
			}
			return true
		})
		return "[" + strings.Join(parts, ", ") + "]"
	case *SetValue:
		sorted := val.ToSortedSlice()
		parts := make([]string, 0, len(sorted))
		for _, el := range sorted {
			if s, ok := el.(string); ok {
				parts = append(parts, strconv.Quote(s))
			} else {
				parts = append(parts, FormatValue(el))
			}
		}
		return "set(" + strings.Join(parts, ", ") + ")"
	case *BagValue:
		entries := val.ToSortedEntries()
		parts := make([]string, 0, len(entries))
		for _, ent := range entries {
			var vStr string
			if s, ok := ent.Value.(string); ok {
				vStr = strconv.Quote(s)
			} else {
				vStr = FormatValue(ent.Value)
			}
			if ent.Count > 1 {
				parts = append(parts, fmt.Sprintf("%s x%d", vStr, ent.Count))
			} else {
				parts = append(parts, vStr)
			}
		}
		return "bag(" + strings.Join(parts, ", ") + ")"
	case *InboxValue:
		return fmt.Sprintf("<inbox of %s>", val.ElemType)
	case *RecordValue:
		parts := make([]string, 0, len(val.Order))
		for _, k := range val.Order {
			fv := val.Fields[k]
			if s, ok := fv.(string); ok {
				parts = append(parts, fmt.Sprintf("%s: %s", k, strconv.Quote(s)))
			} else {
				parts = append(parts, fmt.Sprintf("%s: %s", k, FormatValue(fv)))
			}
		}
		return fmt.Sprintf("%s(%s)", val.TypeName, strings.Join(parts, ", "))
	case *RawMapValue:
		parts := make([]string, 0, len(val.Order))
		for _, k := range val.Order {
			fv := val.Fields[k]
			if s, ok := fv.(string); ok {
				parts = append(parts, fmt.Sprintf("%s: %s", k, strconv.Quote(s)))
			} else {
				parts = append(parts, fmt.Sprintf("%s: %s", k, FormatValue(fv)))
			}
		}
		return fmt.Sprintf("map(%s)", strings.Join(parts, ", "))
	case *MapValue:
		entries := val.ToSortedEntries()
		parts := make([]string, 0, len(entries))
		for _, ent := range entries {
			var kStr, vStr string
			if s, ok := ent.Key.(string); ok {
				kStr = strconv.Quote(s)
			} else {
				kStr = FormatValue(ent.Key)
			}
			if s, ok := ent.Value.(string); ok {
				vStr = strconv.Quote(s)
			} else {
				vStr = FormatValue(ent.Value)
			}
			parts = append(parts, fmt.Sprintf("%s -> %s", kStr, vStr))
		}
		return fmt.Sprintf("map(%s)", strings.Join(parts, ", "))
	case *MapEntryValue:
		return fmt.Sprintf("(%s -> %s)", FormatValue(val.Key), FormatValue(val.Val))
	case *GridValue:
		rows := make([]string, 0, val.Height)
		for y := 1; y <= val.Height; y++ {
			cells := make([]string, 0, val.Width)
			for x := 1; x <= val.Width; x++ {
				cv, _ := val.At(x, y)
				if s, ok := cv.(string); ok {
					cells = append(cells, strconv.Quote(s))
				} else {
					cells = append(cells, FormatValue(cv))
				}
			}
			rows = append(rows, strings.Join(cells, " "))
		}
		return fmt.Sprintf("grid(%dx%d: %s)", val.Width, val.Height, strings.Join(rows, " | "))
	case *GridCellValue:
		return fmt.Sprintf("cell(x: %s, y: %s, value: %s)", FormatValue(val.X), FormatValue(val.Y), FormatValue(val.Val))
	case *UnionValue:
		return fmt.Sprintf("%s(%s)", val.TypeName, strings.Join(formatUnionOptions(val.Values), " | "))
	case *ModuleValue:
		return fmt.Sprintf("<module %s>", val.Name)
	case BaseTypeValue:
		return string(val)
	case *NumberRangeValue:
		return formatNumberBounds(val.Bounds)
	case *TextPatternValue:
		if val.TypeName != "" {
			return val.TypeName
		}
		if val.Pattern != nil {
			return strconv.Quote(val.Pattern.raw)
		}
		return "text pattern"
	default:
		return fmt.Sprintf("%v", val)
	}
}

func formatUnionOption(opt Value) string {
	switch o := opt.(type) {
	case string:
		return strconv.Quote(o)
	case BaseTypeValue:
		return string(o)
	case *NumberRangeValue:
		return formatNumberBounds(o.Bounds)
	case *TextPatternValue:
		if o.TypeName != "" {
			return o.TypeName
		}
		if o.Pattern != nil {
			return strconv.Quote(o.Pattern.raw)
		}
		return "text pattern"
	case *RecordValue:
		if o.IsPrototype {
			return o.TypeName
		}
		return FormatValue(o)
	default:
		return FormatValue(o)
	}
}

func formatUnionOptions(opts []Value) []string {
	out := make([]string, len(opts))
	for i, opt := range opts {
		out[i] = formatUnionOption(opt)
	}
	return out
}

func formatUnionOptionsHint(opts []Value) string {
	const maxShown = 4
	limit := min(len(opts), maxShown)
	parts := formatUnionOptions(opts[:limit])
	if len(opts) > maxShown {
		parts = append(parts, "...")
	}
	return strings.Join(parts, " | ")
}

// TypeName returns the human-readable Ease type name of `v`.
func TypeName(v Value) string {
	switch val := v.(type) {
	case nil:
		return "none"
	case bool:
		return "condition"
	case float64:
		return "number"
	case string:
		return "text"
	case *SequenceValue:
		return "sequence"
	case *SetValue:
		return "set"
	case *BagValue:
		return "bag"
	case *InboxValue:
		return "inbox"
	case *RecordValue:
		return val.TypeName
	case *RawMapValue:
		return "map"
	case *MapValue:
		return "map"
	case *MapEntryValue:
		return "map entry"
	case *GridValue:
		return "grid"
	case *GridCellValue:
		return "grid_cell"
	case *UnionValue:
		return val.TypeName
	case *ModuleValue:
		return "module"
	case BaseTypeValue:
		return string(val)
	default:
		return "unknown"
	}
}

func isAtomicEaseValue(v Value) bool {
	switch v.(type) {
	case string, float64:
		return true
	default:
		return false
	}
}

func matchesEaseType(v Value, typeName string) bool {
	switch typeName {
	case "text":
		_, ok := v.(string)
		return ok
	case "number":
		_, ok := v.(float64)
		return ok
	case "sequence":
		_, ok := v.(*SequenceValue)
		return ok
	case "set":
		_, ok := v.(*SetValue)
		return ok
	case "bag":
		_, ok := v.(*BagValue)
		return ok
	case "map":
		if _, ok := v.(*MapValue); ok {
			return true
		}
		_, ok := v.(*RawMapValue)
		return ok
	case "grid":
		_, ok := v.(*GridValue)
		return ok
	default:
		if rec, ok := v.(*RecordValue); ok {
			if rec.TypeName == typeName {
				return true
			}
			if _, short, ok := strings.CutLast(typeName, "."); ok {
				return rec.TypeName == short
			}
		}
		return false
	}
}

// ValuesEqual performs strict structural equality between concrete Ease values.
func ValuesEqual(a, b Value) bool {
	if a == nil && b == nil {
		return true
	}
	switch va := a.(type) {
	case bool:
		vb, ok := b.(bool)
		return ok && va == vb
	case float64:
		vb, ok := b.(float64)
		return ok && va == vb
	case string:
		vb, ok := b.(string)
		return ok && va == vb
	case *SequenceValue:
		vb, ok := b.(*SequenceValue)
		if !ok || va.Len() != vb.Len() {
			return false
		}
		eq := true
		va.ForEach(func(i int, el Value) bool {
			if !ValuesEqual(el, vb.At(i)) {
				eq = false
				return false
			}
			return true
		})
		return eq
	case *SetValue:
		vb, ok := b.(*SetValue)
		return ok && va.Equals(vb)
	case *BagValue:
		vb, ok := b.(*BagValue)
		return ok && va.Equals(vb)
	case *RecordValue:
		vb, ok := b.(*RecordValue)
		if !ok || va.IsPrototype || vb.IsPrototype || va.TypeName != vb.TypeName {
			return false
		}
		if len(va.Fields) != len(vb.Fields) {
			return false
		}
		for k, v := range va.Fields {
			ov, exists := vb.Fields[k]
			if !exists || !ValuesEqual(v, ov) {
				return false
			}
		}
		return true
	case *RawMapValue:
		vb, ok := b.(*RawMapValue)
		if !ok || len(va.Fields) != len(vb.Fields) {
			return false
		}
		for k, v := range va.Fields {
			ov, exists := vb.Fields[k]
			if !exists || !ValuesEqual(v, ov) {
				return false
			}
		}
		return true
	case *MapValue:
		vb, ok := b.(*MapValue)
		return ok && va.Equals(vb)
	case *GridValue:
		vb, ok := b.(*GridValue)
		return ok && va.Equals(vb)
	case *GridCellValue:
		vb, ok := b.(*GridCellValue)
		return ok && va.X == vb.X && va.Y == vb.Y && ValuesEqual(va.Val, vb.Val)
	default:
		return false
	}
}
