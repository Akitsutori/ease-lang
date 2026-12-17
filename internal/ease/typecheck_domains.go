package ease

import (
	"fmt"
	"math"
	"strings"
)

type resolvedBound struct {
	op  string
	val float64
	raw string
}

type resolvedTextPatternSeg struct {
	isLiteral   bool
	literal     string
	subName     string
	subVariants []resolvedUnionVariant
	repeat      int
}

type resolvedTextPattern struct {
	name string
	raw  string
	segs []resolvedTextPatternSeg
}

func matchNumberBounds(n float64, bounds []resolvedBound) bool {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return false
	}
	for _, b := range bounds {
		switch b.op {
		case "<":
			if !(n < b.val) {
				return false
			}
		case "<=":
			if !(n <= b.val) {
				return false
			}
		case ">":
			if !(n > b.val) {
				return false
			}
		case ">=":
			if !(n >= b.val) {
				return false
			}
		}
	}
	return true
}

func formatNumberBounds(bounds []resolvedBound) string {
	if len(bounds) == 0 {
		return "number"
	}
	parts := make([]string, len(bounds))
	for i, b := range bounds {
		v := b.raw
		if v == "" {
			v = FormatValue(b.val)
		}
		parts[i] = b.op + " " + v
	}
	return "number " + strings.Join(parts, " and ")
}

func boundsToInterval(bounds []resolvedBound) (low float64, lowInc bool, high float64, highInc bool) {
	low = math.Inf(-1)
	lowInc = false
	high = math.Inf(1)
	highInc = false
	for _, b := range bounds {
		switch b.op {
		case ">":
			if b.val > low || (b.val == low && lowInc) {
				low = b.val
				lowInc = false
			}
		case ">=":
			if b.val > low {
				low = b.val
				lowInc = true
			}
		case "<":
			if b.val < high || (b.val == high && highInc) {
				high = b.val
				highInc = false
			}
		case "<=":
			if b.val < high {
				high = b.val
				highInc = true
			}
		}
	}
	return low, lowInc, high, highInc
}

func intervalEmpty(low float64, lowInc bool, high float64, highInc bool) bool {
	if low > high {
		return true
	}
	if low == high && (!lowInc || !highInc) {
		return true
	}
	return false
}

func validateNumberBoundsSatisfiable(bounds []resolvedBound, line, col int, source string) error {
	low, lowInc, high, highInc := boundsToInterval(bounds)
	if intervalEmpty(low, lowInc, high, highInc) {
		return newError(
			"TypeError",
			line,
			col,
			source,
			fmt.Sprintf("Impossible number range %q: no number can satisfy all bounds", formatNumberBounds(bounds)),
			"Adjust the comparison bounds so the range is non-empty (e.g. number >= 1 and <= 65535).",
		)
	}
	return nil
}

func numberRangesOverlap(b1, b2 []resolvedBound) bool {
	combined := make([]resolvedBound, 0, len(b1)+len(b2))
	combined = append(combined, b1...)
	combined = append(combined, b2...)
	low, lowInc, high, highInc := boundsToInterval(combined)
	return !intervalEmpty(low, lowInc, high, highInc)
}

func matchTextPattern(s string, pat *resolvedTextPattern) bool {
	if pat == nil {
		return false
	}
	return matchTextPatternSegs(s, 0, pat.segs)
}

func matchTextPatternSegs(s string, pos int, segs []resolvedTextPatternSeg) bool {
	if len(segs) == 0 {
		return pos == len(s)
	}
	seg := segs[0]
	rest := segs[1:]
	if seg.isLiteral {
		if !strings.HasPrefix(s[pos:], seg.literal) {
			return false
		}
		return matchTextPatternSegs(s, pos+len(seg.literal), rest)
	}
	return matchVariantRepeat(s, pos, seg.subVariants, seg.repeat, rest)
}

func matchVariantRepeat(s string, pos int, variants []resolvedUnionVariant, repeat int, rest []resolvedTextPatternSeg) bool {
	if repeat == 0 {
		return matchTextPatternSegs(s, pos, rest)
	}
	for _, vr := range variants {
		switch vr.kind {
		case variantStringLit:
			if strings.HasPrefix(s[pos:], vr.strVal) {
				if matchVariantRepeat(s, pos+len(vr.strVal), variants, repeat-1, rest) {
					return true
				}
			}
		case variantTextPattern:
			if vr.textPattern != nil && matchPatternThenContinue(s, pos, vr.textPattern.segs, func(nextPos int) bool {
				return matchVariantRepeat(s, nextPos, variants, repeat-1, rest)
			}) {
				return true
			}
		}
	}
	return false
}

func matchPatternThenContinue(s string, pos int, segs []resolvedTextPatternSeg, cont func(int) bool) bool {
	if len(segs) == 0 {
		return cont(pos)
	}
	seg := segs[0]
	rest := segs[1:]
	if seg.isLiteral {
		if !strings.HasPrefix(s[pos:], seg.literal) {
			return false
		}
		return matchPatternThenContinue(s, pos+len(seg.literal), rest, cont)
	}
	return matchVariantRepeatCont(s, pos, seg.subVariants, seg.repeat, func(nextPos int) bool {
		return matchPatternThenContinue(s, nextPos, rest, cont)
	})
}

func matchVariantRepeatCont(s string, pos int, variants []resolvedUnionVariant, repeat int, cont func(int) bool) bool {
	if repeat == 0 {
		return cont(pos)
	}
	for _, vr := range variants {
		switch vr.kind {
		case variantStringLit:
			if strings.HasPrefix(s[pos:], vr.strVal) {
				if matchVariantRepeatCont(s, pos+len(vr.strVal), variants, repeat-1, cont) {
					return true
				}
			}
		case variantTextPattern:
			if vr.textPattern != nil && matchPatternThenContinue(s, pos, vr.textPattern.segs, func(nextPos int) bool {
				return matchVariantRepeatCont(s, nextPos, variants, repeat-1, cont)
			}) {
				return true
			}
		}
	}
	return false
}

// textPatternsOverlap conservatively reports whether two text patterns could share any matching string.
func textPatternsOverlap(p1, p2 *resolvedTextPattern) bool {
	if p1 == nil || p2 == nil {
		return true
	}
	if p1.raw == p2.raw && p1.raw != "" {
		return true
	}
	// If both start with fixed literal prefixes, compare them.
	if len(p1.segs) > 0 && len(p2.segs) > 0 && p1.segs[0].isLiteral && p2.segs[0].isLiteral {
		l1, l2 := p1.segs[0].literal, p2.segs[0].literal
		minLen := min(len(l2), len(l1))
		if l1[:minLen] != l2[:minLen] {
			return false
		}
	}
	// If both end with fixed literal suffixes, compare them.
	if len(p1.segs) > 0 && len(p2.segs) > 0 {
		s1, s2 := p1.segs[len(p1.segs)-1], p2.segs[len(p2.segs)-1]
		if s1.isLiteral && s2.isLiteral {
			l1, l2 := s1.literal, s2.literal
			minLen := min(len(l2), len(l1))
			if l1[len(l1)-minLen:] != l2[len(l2)-minLen:] {
				return false
			}
		}
	}
	return true
}

func (v *typeValidator) evalStaticBoundValue(e Expr, modPrefix string) (float64, string, bool) {
	return v.evalStaticBoundValueSeen(e, modPrefix, make(map[string]bool))
}

func (v *typeValidator) evalStaticBoundValueSeen(e Expr, modPrefix string, seen map[string]bool) (float64, string, bool) {
	switch ex := e.(type) {
	case *NumberExpr:
		return ex.Value, ex.Raw, true
	case *UnaryExpr:
		if ex.Op == "-" {
			if val, raw, ok := v.evalStaticBoundValueSeen(ex.Right, modPrefix, seen); ok {
				return -val, "-" + raw, true
			}
		}
	case *IdentExpr:
		if seen[ex.Name] {
			return 0, "", false
		}
		seen[ex.Name] = true
		defer delete(seen, ex.Name)
		if modPrefix != "" {
			if mod, ok := v.modules[modPrefix]; ok {
				if cExpr, ok := mod.consts[ex.Name]; ok {
					return v.evalStaticBoundValueSeen(cExpr, modPrefix, seen)
				}
			}
		}
		if cExpr, ok := v.constExprs[ex.Name]; ok {
			return v.evalStaticBoundValueSeen(cExpr, "", seen)
		}
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok {
			if mod, isMod := v.modules[id.Name]; isMod {
				if cExpr, ok := mod.consts[ex.Field]; ok {
					return v.evalStaticBoundValueSeen(cExpr, id.Name, seen)
				}
			}
		}
	case *BinaryExpr:
		l, _, lok := v.evalStaticBoundValueSeen(ex.Left, modPrefix, seen)
		r, _, rok := v.evalStaticBoundValueSeen(ex.Right, modPrefix, seen)
		if !lok || !rok {
			return 0, "", false
		}
		switch ex.Op {
		case "+":
			return l + r, "", true
		case "-":
			return l - r, "", true
		case "*":
			return l * r, "", true
		}
	}
	return 0, "", false
}
