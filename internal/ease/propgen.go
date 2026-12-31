package ease

import (
	"fmt"
	"hash/fnv"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
)

const (
	propDefaultMaxCases = 100
	propMaxShrinkSteps  = 200
)

type propDomainKind int

const (
	domNumber propDomainKind = iota
	domText
	domRange
	domPattern
	domUnion
	domRecord
	domSequence
	domConst
)

type propDomain struct {
	kind       propDomainKind
	fieldHint  string
	constVal   Value
	bounds     []resolvedBound
	pattern    *resolvedTextPattern
	variants   []*propDomain
	recProto   *RecordValue
	recFields  map[string]*propDomain
	elem       *propDomain
	elemType   string
	harvest    harvestedConstants
	seeds      []Value
	finiteVals []Value
	isFinite   bool
}

func newPropRNG(title string) *rand.Rand {
	h := fnv.New64a()
	_, _ = h.Write([]byte("ease-prop-v1:"))
	_, _ = h.Write([]byte(title))
	s1 := h.Sum64()
	if s1 == 0 {
		s1 = 0x5EED_EA5E
	}
	return rand.New(rand.NewPCG(s1, s1^0x9E3779B97F4A7C15))
}

func buildPropDomains(bindings []GivenBinding, ev *Evaluator, harvest harvestedConstants, rng *rand.Rand) ([]*propDomain, error) {
	domains := make([]*propDomain, len(bindings))
	for i, b := range bindings {
		d, err := buildPropDomainForExpr(b.Domain, b.Name, ev, harvest, rng)
		if err != nil {
			return nil, err
		}
		domains[i] = d
	}
	return domains, nil
}

func buildPropDomainForExpr(expr Expr, name string, ev *Evaluator, harvest harvestedConstants, rng *rand.Rand) (*propDomain, error) {
	switch ex := expr.(type) {
	case *NumberConstraintExpr:
		val, err := ev.EvalExpr(ex, ev.global)
		if err != nil {
			return nil, err
		}
		if nr, ok := val.(*NumberRangeValue); ok {
			return buildRangeDomain(nr.Bounds, "", harvest), nil
		}
	case *IdentExpr:
		if ex.Name == "number" {
			return buildNumberDomain("", nil, harvest), nil
		}
		if ex.Name == "text" {
			return buildTextDomain("", nil, harvest), nil
		}
		if tv, ok := ev.global.Lookup(ex.Name); ok {
			return buildPropDomainForValue(tv, "", harvest, rng, make(map[string]bool))
		}
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok {
			if modEv, isMod := ev.modules[id.Name]; isMod && modEv.global != nil {
				if tv, ok := modEv.global.Lookup(ex.Field); ok {
					return buildPropDomainForValue(tv, "", harvest, rng, make(map[string]bool))
				}
			}
		}
	case *TypedSequenceExpr:
		return buildSequenceDomain(ex.ElemType, ev, harvest, rng)
	}
	return nil, fmt.Errorf("cannot build property domain for %q", name)
}

func buildSequenceDomain(elemType string, ev *Evaluator, harvest harvestedConstants, rng *rand.Rand) (*propDomain, error) {
	elemExpr := Expr(&IdentExpr{Name: elemType})
	if modName, typeName, hasDot := strings.Cut(elemType, "."); hasDot {
		elemExpr = &FieldExpr{Target: &IdentExpr{Name: modName}, Field: typeName}
	}
	elemDom, err := buildPropDomainForExpr(elemExpr, elemType, ev, harvest, rng)
	if err != nil {
		return nil, err
	}
	d := &propDomain{
		kind:     domSequence,
		elem:     elemDom,
		elemType: elemType,
		harvest:  harvest,
	}
	d.seeds = append(d.seeds, NewSequence(elemType))
	for i, sv := range elemDom.seeds {
		if i >= 6 {
			break
		}
		d.seeds = append(d.seeds, NewSequence(elemType, sv))
	}
	if len(elemDom.seeds) >= 2 {
		d.seeds = append(d.seeds, NewSequence(elemType, elemDom.seeds[0], elemDom.seeds[1]))
	}
	return d, nil
}

func buildPropDomainForValue(tv Value, fieldHint string, harvest harvestedConstants, rng *rand.Rand, seenRecs map[string]bool) (*propDomain, error) {
	switch v := tv.(type) {
	case BaseTypeValue:
		if v == "number" {
			return buildNumberDomain(fieldHint, nil, harvest), nil
		}
		return buildTextDomain(fieldHint, nil, harvest), nil
	case *NumberRangeValue:
		return buildRangeDomain(v.Bounds, fieldHint, harvest), nil
	case *TextPatternValue:
		return buildPatternDomain(v.Pattern, rng), nil
	case *UnionValue:
		return buildUnionDomain(v.Values, fieldHint, harvest, rng, seenRecs)
	case *RecordValue:
		return buildRecordDomain(v, harvest, rng, seenRecs)
	case string, float64:
		return &propDomain{
			kind:       domConst,
			constVal:   v,
			seeds:      []Value{v},
			finiteVals: []Value{v},
			isFinite:   true,
		}, nil
	}
	return nil, fmt.Errorf("unsupported domain value %T", tv)
}

func buildNumberDomain(fieldHint string, defaultFirst *float64, harvest harvestedConstants) *propDomain {
	d := &propDomain{kind: domNumber, fieldHint: fieldHint, harvest: harvest}
	var raw []float64
	if defaultFirst != nil {
		raw = append(raw, *defaultFirst)
	}
	raw = append(raw, 0, 1, -1, 2, -2, 0.5, -0.5, 10, -10, 100, -100, 1000, -1000)
	if fieldHint != "" {
		for _, k := range harvest.FieldNums[fieldHint] {
			raw = append(raw, k-1, k, k+1)
		}
	}
	for _, k := range harvest.Nums {
		raw = append(raw, k-1, k, k+1)
	}
	d.seeds = dedupeFloatValues(raw)
	return d
}

func buildTextDomain(fieldHint string, defaultFirst *string, harvest harvestedConstants) *propDomain {
	d := &propDomain{kind: domText, fieldHint: fieldHint, harvest: harvest}
	var raw []string
	if defaultFirst != nil {
		raw = append(raw, *defaultFirst)
	}
	raw = append(raw, "", "a", " ", "0", "abc", "hello world")
	if fieldHint != "" {
		raw = append(raw, harvest.FieldStrings[fieldHint]...)
	}
	raw = append(raw, harvest.Strings...)
	seen := make(map[string]bool, len(raw))
	for _, s := range raw {
		if !seen[s] {
			seen[s] = true
			d.seeds = append(d.seeds, s)
		}
	}
	return d
}

func isIntFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v == math.Trunc(v) && math.Abs(v) < 1e15
}

func buildRangeDomain(bounds []resolvedBound, fieldHint string, harvest harvestedConstants) *propDomain {
	d := &propDomain{kind: domRange, bounds: bounds, fieldHint: fieldHint, harvest: harvest}
	low, lowInc, high, highInc := boundsToInterval(bounds)
	finiteLow := !math.IsInf(low, -1)
	finiteHigh := !math.IsInf(high, 1)

	if finiteLow && finiteHigh && isIntFloat(low) && isIntFloat(high) {
		intLow := int64(low)
		if !lowInc {
			intLow++
		}
		intHigh := int64(high)
		if !highInc {
			intHigh--
		}
		if intHigh >= intLow && intHigh-intLow <= 32 && !hasFractionalHarvestInRange(bounds, fieldHint, harvest) {
			d.isFinite = true
			for n := intLow; n <= intHigh; n++ {
				fv := float64(n)
				d.finiteVals = append(d.finiteVals, fv)
				d.seeds = append(d.seeds, fv)
			}
			return d
		}
	}

	var candidates []float64
	span := math.Inf(1)
	step := 1.0
	if finiteLow && finiteHigh {
		span = high - low
		if span < 4 || !isIntFloat(low) || !isIntFloat(high) {
			step = math.Min(1.0, span/16.0)
			if step <= 0 {
				step = span / 4.0
			}
		}
		candidates = append(candidates, low, low+step, (low+high)/2.0, high-step, high)
	} else if finiteLow {
		candidates = append(candidates, low, low+0.5, low+1, low+2, low+10, low+100, low+1000)
	} else if finiteHigh {
		candidates = append(candidates, high, high-0.5, high-1, high-2, high-10, high-100, high-1000)
	}
	candidates = append(candidates, 0, -1, 1)

	candidates = appendHarvestedRangeCandidates(candidates, span, fieldHint, harvest)
	var valid []float64
	for _, c := range candidates {
		if matchNumberBounds(c, bounds) {
			valid = append(valid, c)
		}
	}
	d.seeds = dedupeFloatValues(valid)
	return d
}

func hasFractionalHarvestInRange(bounds []resolvedBound, fieldHint string, harvest harvestedConstants) bool {
	if fieldHint != "" {
		for _, k := range harvest.FieldNums[fieldHint] {
			if !isIntFloat(k) && matchNumberBounds(k, bounds) {
				return true
			}
		}
	}
	for _, k := range harvest.Nums {
		if !isIntFloat(k) && matchNumberBounds(k, bounds) {
			return true
		}
	}
	return false
}

func appendHarvestedRangeCandidates(candidates []float64, span float64, fieldHint string, harvest harvestedConstants) []float64 {
	addK := func(k float64) {
		hStep := 1.0
		if !isIntFloat(k) || (!math.IsInf(span, 0) && span < 4) {
			if math.IsInf(span, 0) {
				hStep = 0.01
			} else {
				hStep = math.Min(0.01, span/100.0)
			}
		}
		candidates = append(candidates, k-hStep, k, k+hStep)
	}
	if fieldHint != "" {
		for _, k := range harvest.FieldNums[fieldHint] {
			addK(k)
		}
	}
	for _, k := range harvest.Nums {
		addK(k)
	}
	return candidates
}

func dedupeFloatValues(vals []float64) []Value {
	seen := make(map[float64]bool, len(vals))
	out := make([]Value, 0, len(vals))
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		if v == 0 {
			v = 0 // normalize -0
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func buildPatternDomain(pat *resolvedTextPattern, rng *rand.Rand) *propDomain {
	d := &propDomain{kind: domPattern, pattern: pat}
	if pat == nil {
		d.seeds = []Value{""}
		return d
	}
	if enum, ok := enumerateTextPattern(pat, 32); ok && len(enum) > 0 {
		d.isFinite = true
		for _, s := range enum {
			d.finiteVals = append(d.finiteVals, s)
			d.seeds = append(d.seeds, s)
		}
		return d
	}
	seen := make(map[string]bool)
	addSeed := func(s string) {
		if !seen[s] && matchTextPattern(s, pat) {
			seen[s] = true
			d.seeds = append(d.seeds, s)
		}
	}
	addSeed(synthesizePatternFixed(pat, 0))
	addSeed(synthesizePatternFixed(pat, -1))
	for i := range 8 {
		_ = i
		addSeed(sampleTextPattern(pat, rng))
	}
	return d
}

func enumerateTextPattern(pat *resolvedTextPattern, limit int) ([]string, bool) {
	cur := []string{""}
	for _, seg := range pat.segs {
		if seg.isLiteral {
			for i := range cur {
				cur[i] += seg.literal
			}
			continue
		}
		var opts []string
		for _, vr := range seg.subVariants {
			switch vr.kind {
			case variantStringLit:
				opts = append(opts, vr.strVal)
			case variantTextPattern:
				sub, ok := enumerateTextPattern(vr.textPattern, limit)
				if !ok {
					return nil, false
				}
				opts = append(opts, sub...)
			default:
				return nil, false
			}
		}
		if len(opts) == 0 {
			return nil, false
		}
		for r := 0; r < seg.repeat; r++ {
			if len(cur)*len(opts) > limit {
				return nil, false
			}
			next := make([]string, 0, len(cur)*len(opts))
			for _, prefix := range cur {
				for _, o := range opts {
					next = append(next, prefix+o)
				}
			}
			cur = next
		}
	}
	return cur, true
}

func synthesizePatternFixed(pat *resolvedTextPattern, idx int) string {
	var b strings.Builder
	for _, seg := range pat.segs {
		if seg.isLiteral {
			b.WriteString(seg.literal)
			continue
		}
		if len(seg.subVariants) == 0 {
			continue
		}
		pickIdx := idx
		if pickIdx < 0 {
			pickIdx = len(seg.subVariants) - 1
		}
		vr := seg.subVariants[pickIdx%len(seg.subVariants)]
		for r := 0; r < seg.repeat; r++ {
			b.WriteString(variantFixedText(vr, idx))
		}
	}
	return b.String()
}

func variantFixedText(vr resolvedUnionVariant, idx int) string {
	switch vr.kind {
	case variantStringLit:
		return vr.strVal
	case variantTextPattern:
		return synthesizePatternFixed(vr.textPattern, idx)
	}
	return ""
}

func sampleTextPattern(pat *resolvedTextPattern, rng *rand.Rand) string {
	var b strings.Builder
	for _, seg := range pat.segs {
		if seg.isLiteral {
			b.WriteString(seg.literal)
			continue
		}
		if len(seg.subVariants) == 0 {
			continue
		}
		for r := 0; r < seg.repeat; r++ {
			vr := seg.subVariants[rng.IntN(len(seg.subVariants))]
			switch vr.kind {
			case variantStringLit:
				b.WriteString(vr.strVal)
			case variantTextPattern:
				b.WriteString(sampleTextPattern(vr.textPattern, rng))
			}
		}
	}
	return b.String()
}

func buildUnionDomain(vals []Value, fieldHint string, harvest harvestedConstants, rng *rand.Rand, seenRecs map[string]bool) (*propDomain, error) {
	d := &propDomain{kind: domUnion, fieldHint: fieldHint, harvest: harvest}
	allFinite := len(vals) > 0
	for _, v := range vals {
		sub, err := buildPropDomainForValue(v, fieldHint, harvest, rng, seenRecs)
		if err != nil {
			return nil, err
		}
		d.variants = append(d.variants, sub)
		if !sub.isFinite {
			allFinite = false
		}
		d.seeds = append(d.seeds, sub.seeds...)
	}
	if allFinite {
		total := 0
		for _, sub := range d.variants {
			total += len(sub.finiteVals)
		}
		if total <= propDefaultMaxCases {
			d.isFinite = true
			for _, sub := range d.variants {
				d.finiteVals = append(d.finiteVals, sub.finiteVals...)
			}
		}
	}
	return d, nil
}

func buildRecordDomain(rec *RecordValue, harvest harvestedConstants, rng *rand.Rand, seenRecs map[string]bool) (*propDomain, error) {
	if seenRecs[rec.TypeName] || len(seenRecs) >= 2 {
		return &propDomain{
			kind:       domConst,
			constVal:   instantiateRecordValue(rec),
			seeds:      []Value{instantiateRecordValue(rec)},
			finiteVals: []Value{instantiateRecordValue(rec)},
			isFinite:   true,
		}, nil
	}
	nextSeen := make(map[string]bool, len(seenRecs)+1)
	maps.Copy(nextSeen, seenRecs)
	nextSeen[rec.TypeName] = true

	d := &propDomain{
		kind:      domRecord,
		recProto:  rec,
		recFields: make(map[string]*propDomain, len(rec.Order)),
		harvest:   harvest,
	}
	allFinite := true
	prod := 1
	for _, fName := range rec.Order {
		fd, err := buildRecordFieldDomain(rec, fName, harvest, rng, nextSeen)
		if err != nil {
			return nil, err
		}
		d.recFields[fName] = fd
		if !fd.isFinite || prod*len(fd.finiteVals) > 32 {
			allFinite = false
		} else {
			prod *= len(fd.finiteVals)
		}
	}
	if allFinite && prod > 0 && prod <= 32 {
		d.isFinite = true
		d.finiteVals = enumerateRecordValues(rec, d.recFields)
		d.seeds = append(d.seeds, d.finiteVals...)
		return d, nil
	}

	base := instantiateRecordWithFieldValues(rec, d.recFields, nil)
	d.seeds = append(d.seeds, base)
	for _, fName := range rec.Order {
		fd := d.recFields[fName]
		for _, sv := range fd.seeds {
			cand := instantiateRecordWithFieldValues(rec, d.recFields, map[string]Value{fName: sv})
			d.seeds = append(d.seeds, cand)
		}
	}
	return d, nil
}

func buildRecordFieldDomain(rec *RecordValue, fName string, harvest harvestedConstants, rng *rand.Rand, seenRecs map[string]bool) (*propDomain, error) {
	if opts, ok := rec.Allowed[fName]; ok && len(opts) > 0 {
		if len(opts) == 1 {
			return buildPropDomainForValue(opts[0], fName, harvest, rng, seenRecs)
		}
		return buildUnionDomain(opts, fName, harvest, rng, seenRecs)
	}
	defVal := rec.Fields[fName]
	switch dv := defVal.(type) {
	case float64:
		return buildNumberDomain(fName, &dv, harvest), nil
	case string:
		return buildTextDomain(fName, &dv, harvest), nil
	case *RecordValue:
		return buildRecordDomain(dv, harvest, rng, seenRecs)
	default:
		inst := instantiateRecordValue(defVal)
		return &propDomain{
			kind:       domConst,
			constVal:   inst,
			seeds:      []Value{inst},
			finiteVals: []Value{inst},
			isFinite:   true,
		}, nil
	}
}

func instantiateRecordWithFieldValues(rec *RecordValue, fieldDoms map[string]*propDomain, overrides map[string]Value) *RecordValue {
	fields := make(map[string]Value, len(rec.Order))
	for _, fName := range rec.Order {
		if ov, ok := overrides[fName]; ok {
			fields[fName] = ov
			continue
		}
		fd := fieldDoms[fName]
		if len(fd.seeds) > 0 {
			fields[fName] = fd.seeds[0]
		} else {
			fields[fName] = instantiateRecordValue(rec.Fields[fName])
		}
	}
	orderCopy := slices.Clone(rec.Order)
	return &RecordValue{
		TypeName:    rec.TypeName,
		Fields:      fields,
		Allowed:     rec.Allowed,
		Required:    rec.Required,
		Order:       orderCopy,
		IsPrototype: false,
	}
}

func enumerateRecordValues(rec *RecordValue, fieldDoms map[string]*propDomain) []Value {
	tuples := []map[string]Value{{}}
	for _, fName := range rec.Order {
		vals := fieldDoms[fName].finiteVals
		next := make([]map[string]Value, 0, len(tuples)*len(vals))
		for _, t := range tuples {
			for _, v := range vals {
				cp := make(map[string]Value, len(t)+1)
				maps.Copy(cp, t)
				cp[fName] = v
				next = append(next, cp)
			}
		}
		tuples = next
	}
	out := make([]Value, 0, len(tuples))
	for _, t := range tuples {
		out = append(out, instantiateRecordWithFieldValues(rec, fieldDoms, t))
	}
	return out
}

func (d *propDomain) sample(rng *rand.Rand) Value {
	switch d.kind {
	case domConst:
		return d.constVal
	case domNumber:
		if len(d.seeds) > 0 && rng.IntN(4) == 0 {
			return d.seeds[rng.IntN(len(d.seeds))]
		}
		return float64(rng.IntN(2001)-1000) + float64(rng.IntN(100))/100.0
	case domText:
		if len(d.seeds) > 0 && rng.IntN(3) == 0 {
			return d.seeds[rng.IntN(len(d.seeds))]
		}
		return sampleRandomASCII(rng)
	case domRange:
		return sampleNumberRange(d.bounds, d.seeds, rng)
	case domPattern:
		if d.isFinite && len(d.finiteVals) > 0 {
			return d.finiteVals[rng.IntN(len(d.finiteVals))]
		}
		return sampleTextPattern(d.pattern, rng)
	case domUnion:
		if len(d.variants) == 0 {
			return nil
		}
		return d.variants[rng.IntN(len(d.variants))].sample(rng)
	case domRecord:
		overrides := make(map[string]Value, len(d.recProto.Order))
		for _, fName := range d.recProto.Order {
			overrides[fName] = d.recFields[fName].sample(rng)
		}
		return instantiateRecordWithFieldValues(d.recProto, d.recFields, overrides)
	case domSequence:
		n := rng.IntN(7)
		elems := make([]Value, n)
		for i := range n {
			elems[i] = d.elem.sample(rng)
		}
		return NewSequence(d.elemType, elems...)
	}
	return nil
}

func sampleRandomASCII(rng *rand.Rand) string {
	const alpha = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 _-"
	n := rng.IntN(12)
	var b strings.Builder
	b.Grow(n)
	for range n {
		b.WriteByte(alpha[rng.IntN(len(alpha))])
	}
	return b.String()
}

func sampleNumberRange(bounds []resolvedBound, seeds []Value, rng *rand.Rand) float64 {
	low, lowInc, high, highInc := boundsToInterval(bounds)
	finiteLow := !math.IsInf(low, -1)
	finiteHigh := !math.IsInf(high, 1)

	if finiteLow && finiteHigh {
		span := high - low
		if span >= 2 && isIntFloat(low) && isIntFloat(high) && rng.IntN(2) == 0 {
			lo := int64(low)
			if !lowInc {
				lo++
			}
			hi := int64(high)
			if !highInc {
				hi--
			}
			if hi >= lo {
				v := float64(lo + rng.Int64N(hi-lo+1))
				if matchNumberBounds(v, bounds) {
					return v
				}
			}
		}
		for range 8 {
			u := rng.Float64()
			if u > 0 && u < 1 {
				v := low + u*span
				if matchNumberBounds(v, bounds) {
					return v
				}
			}
		}
	} else if finiteLow {
		for range 8 {
			v := low + float64(rng.IntN(1000)) + rng.Float64()
			if matchNumberBounds(v, bounds) {
				return v
			}
		}
	} else if finiteHigh {
		for range 8 {
			v := high - float64(rng.IntN(1000)) - rng.Float64()
			if matchNumberBounds(v, bounds) {
				return v
			}
		}
	}
	if len(seeds) > 0 {
		if fv, ok := seeds[rng.IntN(len(seeds))].(float64); ok {
			return fv
		}
	}
	return 0
}

func (d *propDomain) valid(v Value) bool {
	switch d.kind {
	case domConst:
		return valuesEqualSimple(d.constVal, v)
	case domNumber:
		_, ok := v.(float64)
		return ok
	case domText:
		_, ok := v.(string)
		return ok
	case domRange:
		n, ok := v.(float64)
		return ok && matchNumberBounds(n, d.bounds)
	case domPattern:
		s, ok := v.(string)
		return ok && matchTextPattern(s, d.pattern)
	case domUnion:
		for _, sub := range d.variants {
			if sub.valid(v) {
				return true
			}
		}
		return false
	case domRecord:
		rec, ok := v.(*RecordValue)
		if !ok || rec == nil || rec.TypeName != d.recProto.TypeName {
			return false
		}
		for _, fName := range d.recProto.Order {
			if !d.recFields[fName].valid(rec.Fields[fName]) {
				return false
			}
		}
		return true
	case domSequence:
		sv, ok := v.(*SequenceValue)
		if !ok || sv == nil {
			return false
		}
		allValid := true
		sv.ForEach(func(_ int, el Value) bool {
			if !d.elem.valid(el) {
				allValid = false
				return false
			}
			return true
		})
		return allValid
	}
	return false
}

func valuesEqualSimple(a, b Value) bool {
	switch av := a.(type) {
	case float64:
		bv, ok := b.(float64)
		return ok && av == bv
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	default:
		return FormatValue(a) == FormatValue(b)
	}
}

func generatePropCases(domains []*propDomain, maxCases int, rng *rand.Rand) [][]Value {
	if len(domains) == 0 {
		return nil
	}
	if maxCases <= 0 {
		maxCases = propDefaultMaxCases
	}

	if prod, ok := finiteProductIfSmall(domains, maxCases); ok {
		return enumerateDomainProduct(domains, prod)
	}

	seen := make(map[string]bool, maxCases)
	var cases [][]Value
	addCase := func(tuple []Value) {
		if len(cases) >= maxCases {
			return
		}
		key := tupleKey(tuple)
		if !seen[key] {
			seen[key] = true
			cases = append(cases, tuple)
		}
	}

	base := make([]Value, len(domains))
	lastCorner := make([]Value, len(domains))
	altCorner := make([]Value, len(domains))
	for i, d := range domains {
		if len(d.seeds) > 0 {
			base[i] = d.seeds[0]
			lastCorner[i] = d.seeds[len(d.seeds)-1]
		} else {
			base[i] = d.sample(rng)
			lastCorner[i] = d.sample(rng)
		}
		if i%2 == 0 {
			altCorner[i] = base[i]
		} else {
			altCorner[i] = lastCorner[i]
		}
	}
	addCase(base)
	addCase(lastCorner)
	addCase(altCorner)

	for i, d := range domains {
		for _, sv := range d.seeds {
			if len(cases) >= maxCases {
				break
			}
			tuple := slices.Clone(base)
			tuple[i] = sv
			addCase(tuple)
		}
	}

	attempts := 0
	for len(cases) < maxCases && attempts < maxCases*4 {
		attempts++
		tuple := make([]Value, len(domains))
		for i, d := range domains {
			if len(d.seeds) > 0 && rng.IntN(4) == 0 {
				tuple[i] = d.seeds[rng.IntN(len(d.seeds))]
			} else {
				tuple[i] = d.sample(rng)
			}
		}
		addCase(tuple)
	}
	return cases
}

func finiteProductIfSmall(domains []*propDomain, limit int) (int, bool) {
	prod := 1
	for _, d := range domains {
		if !d.isFinite || len(d.finiteVals) == 0 {
			return 0, false
		}
		if prod > limit/len(d.finiteVals) {
			return 0, false
		}
		prod *= len(d.finiteVals)
	}
	return prod, prod <= limit
}

func enumerateDomainProduct(domains []*propDomain, capacity int) [][]Value {
	tuples := [][]Value{{}}
	for _, d := range domains {
		next := make([][]Value, 0, min(capacity, len(tuples)*len(d.finiteVals)))
		for _, t := range tuples {
			for _, v := range d.finiteVals {
				row := make([]Value, len(t)+1)
				copy(row, t)
				row[len(t)] = v
				next = append(next, row)
			}
		}
		tuples = next
	}
	return tuples
}

func tupleKey(tuple []Value) string {
	parts := make([]string, len(tuple))
	for i, v := range tuple {
		if s, ok := v.(string); ok {
			parts[i] = fmt.Sprintf("%q", s)
		} else {
			parts[i] = FormatValue(v)
		}
	}
	return strings.Join(parts, "\x00")
}

func shrinkPropCase(domains []*propDomain, failing []Value, stillFails func([]Value) bool) ([]Value, int) {
	cur := slices.Clone(failing)
	steps := 0
	shrinkCount := 0

	for steps < propMaxShrinkSteps {
		improved := false
		for i, d := range domains {
			for _, candVal := range d.shrinkCandidates(cur[i]) {
				if steps >= propMaxShrinkSteps {
					return cur, shrinkCount
				}
				if !d.valid(candVal) {
					continue
				}
				cand := slices.Clone(cur)
				cand[i] = candVal
				steps++
				if stillFails(cand) {
					cur = cand
					shrinkCount++
					improved = true
					break
				}
			}
		}
		if !improved {
			break
		}
	}
	return cur, shrinkCount
}

func (d *propDomain) shrinkCandidates(v Value) []Value {
	switch d.kind {
	case domNumber:
		if n, ok := v.(float64); ok {
			return shrinkFloatCandidates(n, 0)
		}
	case domRange:
		if n, ok := v.(float64); ok {
			target := 0.0
			if !matchNumberBounds(0, d.bounds) {
				low, _, high, _ := boundsToInterval(d.bounds)
				if !math.IsInf(low, -1) && (math.IsInf(high, 1) || math.Abs(low) <= math.Abs(high)) {
					target = low
				} else if !math.IsInf(high, 1) {
					target = high
				}
			}
			return shrinkFloatCandidates(n, target)
		}
	case domText:
		if s, ok := v.(string); ok {
			return shrinkStringCandidates(s)
		}
	case domPattern:
		if s, ok := v.(string); ok && d.pattern != nil {
			first := synthesizePatternFixed(d.pattern, 0)
			if first != s {
				return []Value{first}
			}
		}
	case domUnion:
		return shrinkUnionCandidates(d, v)
	case domRecord:
		if rec, ok := v.(*RecordValue); ok && rec != nil {
			return shrinkRecordCandidates(d, rec)
		}
	case domSequence:
		if sv, ok := v.(*SequenceValue); ok && sv != nil {
			return shrinkSequenceCandidates(d, sv)
		}
	}
	return nil
}

func shrinkSequenceCandidates(d *propDomain, sv *SequenceValue) []Value {
	elems := sv.ToSlice()
	n := len(elems)
	if n == 0 {
		return nil
	}
	var out []Value
	out = append(out, NewSequence(d.elemType))
	if n > 1 {
		half := n / 2
		out = append(out, NewSequence(d.elemType, elems[:half]...))
		out = append(out, NewSequence(d.elemType, elems[half:]...))
		for i := range min(n, 8) {
			del := make([]Value, 0, n-1)
			del = append(del, elems[:i]...)
			del = append(del, elems[i+1:]...)
			out = append(out, NewSequence(d.elemType, del...))
		}
	}
	for i, el := range elems {
		if i >= 6 {
			break
		}
		for _, candEl := range d.elem.shrinkCandidates(el) {
			if !d.elem.valid(candEl) {
				continue
			}
			cp := slices.Clone(elems)
			cp[i] = candEl
			out = append(out, NewSequence(d.elemType, cp...))
		}
	}
	return out
}

func shrinkFloatCandidates(cur, target float64) []Value {
	if cur == target {
		return nil
	}
	var out []float64
	if cur != target {
		out = append(out, target)
	}
	if !isIntFloat(cur) {
		tr := math.Trunc(cur)
		if math.Abs(tr-target) < math.Abs(cur-target) {
			out = append(out, tr)
		}
	}
	mid := (cur + target) / 2.0
	if isIntFloat(cur) && isIntFloat(target) {
		intMid := math.Trunc(mid)
		if intMid != cur && intMid != target {
			out = append(out, intMid)
		}
	}
	if mid != cur && mid != target {
		out = append(out, mid)
	}
	step := 1.0
	if math.Abs(cur-target) < 2 {
		step = math.Abs(cur-target) / 4.0
	}
	if cur > target {
		if cur-step > target {
			out = append(out, cur-step)
		}
	} else if cur+step < target {
		out = append(out, cur+step)
	}
	return dedupeFloatValues(out)
}

func shrinkStringCandidates(s string) []Value {
	if s == "" {
		return nil
	}
	runes := []rune(s)
	var out []Value
	seen := map[string]bool{s: true}
	add := func(c string) {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	add("")
	if len(runes) > 1 {
		half := len(runes) / 2
		add(string(runes[:half]))
		add(string(runes[half:]))
		for i := range runes {
			if i >= 6 {
				break
			}
			del := make([]rune, 0, len(runes)-1)
			del = append(del, runes[:i]...)
			del = append(del, runes[i+1:]...)
			add(string(del))
		}
	}
	if runes[0] != 'a' {
		cp := slices.Clone(runes)
		cp[0] = 'a'
		add(string(cp))
	}
	return out
}

func shrinkUnionCandidates(d *propDomain, v Value) []Value {
	var out []Value
	for i, sub := range d.variants {
		if sub.valid(v) {
			for j := range i {
				if len(d.variants[j].seeds) > 0 {
					out = append(out, d.variants[j].seeds[0])
				}
			}
			out = append(out, sub.shrinkCandidates(v)...)
			return out
		}
	}
	return nil
}

func shrinkRecordCandidates(d *propDomain, rec *RecordValue) []Value {
	var out []Value
	for _, fName := range d.recProto.Order {
		fd := d.recFields[fName]
		curVal := rec.Fields[fName]
		for _, candVal := range fd.shrinkCandidates(curVal) {
			if !fd.valid(candVal) {
				continue
			}
			fieldsCopy := make(map[string]Value, len(rec.Fields))
			maps.Copy(fieldsCopy, rec.Fields)
			fieldsCopy[fName] = candVal
			out = append(out, &RecordValue{
				TypeName:    rec.TypeName,
				Fields:      fieldsCopy,
				Allowed:     rec.Allowed,
				Required:    rec.Required,
				Order:       slices.Clone(rec.Order),
				IsPrototype: false,
			})
		}
	}
	return out
}
