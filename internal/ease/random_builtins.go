package ease

import (
	"fmt"
	"math"
	"math/rand/v2"
)

const maxSafeEaseInt = 9007199254740992 // 2^53 (exact IEEE-754 integer range)

func parseRandomIntBound(v Value, fnName, label string, line, col int, src string) (int64, error) {
	n, ok := v.(float64)
	if !ok || math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
		return 0, newError(
			"RuntimeError",
			line,
			col,
			src,
			fmt.Sprintf("%s requires integer bounds with low <= high (%s got %s)", fnName, label, TypeName(v)),
			"Pass whole numbers for both low and high bounds, e.g. 'random:roll 1 6'.",
		)
	}
	if n < -maxSafeEaseInt || n > maxSafeEaseInt {
		return 0, newError(
			"RuntimeError",
			line,
			col,
			src,
			fmt.Sprintf("%s bound %s is outside the safe integer range", fnName, label),
			"Keep integer bounds within +/-9007199254740992.",
		)
	}
	return int64(n), nil
}

func (ev *Evaluator) execRandRoll(args []Value, line, col int) (Value, error) {
	low, err := parseRandomIntBound(args[0], "random:roll", "low", line, col, ev.source)
	if err != nil {
		return nil, err
	}
	high, err := parseRandomIntBound(args[1], "random:roll", "high", line, col, ev.source)
	if err != nil {
		return nil, err
	}
	if low > high {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("random:roll requires integer bounds with low <= high (got %d > %d)", low, high),
			"Swap the bounds so low is less than or equal to high.",
		)
	}
	if low == high {
		return float64(low), nil
	}
	span := uint64(high-low) + 1
	offset := rand.Uint64N(span)
	return float64(low + int64(offset)), nil
}

func (ev *Evaluator) execRandPick(args []Value, line, col int) (Value, error) {
	switch c := args[0].(type) {
	case *SequenceValue:
		if c.Len() == 0 {
			return nil, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				"random:pick requires a non-empty sequence",
				"Check 'count items > 0' before calling 'random:pick items'.",
			)
		}
		return c.At(rand.IntN(c.Len())), nil
	case *SetValue:
		if c.Len() == 0 {
			return nil, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				"random:pick requires a non-empty set",
				"Check 'count items > 0' before calling 'random:pick items'.",
			)
		}
		return c.Pick(rand.IntN(c.Len())), nil
	case *BagValue:
		if c.Len() == 0 {
			return nil, newError(
				"RuntimeError",
				line,
				col,
				ev.source,
				"random:pick requires a non-empty bag",
				"Check 'count items > 0' before calling 'random:pick items'.",
			)
		}
		return c.Pick(rand.IntN(c.Len())), nil
	default:
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("random:pick requires a sequence, set, or bag, got %s", TypeName(args[0])),
			"Pass a non-empty sequence, set, or bag to 'random:pick items'.",
		)
	}
}

func (ev *Evaluator) execRandShuffle(args []Value, line, col int) (Value, error) {
	lv, ok := args[0].(*SequenceValue)
	if !ok {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("random:shuffle requires a sequence, got %s", TypeName(args[0])),
			"Pass a sequence to 'random:shuffle items'.",
		)
	}
	copied := lv.ToSlice()
	rand.Shuffle(len(copied), func(i, j int) {
		copied[i], copied[j] = copied[j], copied[i]
	})
	return NewSequence(lv.ElemType, copied...), nil
}
