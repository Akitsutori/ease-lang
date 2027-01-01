package ease

import (
	"fmt"
	"math"
)

func (ev *Evaluator) builtinMath1(name string, args []Value, line, col int) (Value, error) {
	if len(args) != 1 {
		if name == "abs" {
			return nil, newError("RuntimeError", line, col, ev.source, "abs() takes 1 argument", "")
		}
		return nil, newError("RuntimeError", line, col, ev.source, name+" takes 1 argument", "")
	}
	n, ok := args[0].(float64)
	if !ok {
		switch name {
		case "abs":
			return nil, newError("RuntimeError", line, col, ev.source, "abs() requires a number", "")
		case "floor":
			return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("floor requires a number, got %s", TypeName(args[0])), "Example: floor 3.7")
		default:
			return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("round requires a number, got %s", TypeName(args[0])), "Example: round 3.5")
		}
	}
	switch name {
	case "abs":
		return math.Abs(n), nil
	case "floor":
		return math.Floor(n), nil
	default:
		return math.Round(n), nil
	}
}

func mathNoiseHash(ix, iy int32) float64 {
	h := uint32(ix)*374761393 + uint32(iy)*668265263
	h = (h ^ (h >> 13)) * 1274126177
	h = h ^ (h >> 16)
	return float64(h&0x00ffffff) / float64(0x00ffffff)
}

func mathValueNoise2D(x, y float64) float64 {
	fx := math.Floor(x)
	fy := math.Floor(y)
	ix := int32(fx)
	iy := int32(fy)
	tx := x - fx
	ty := y - fy
	u := tx * tx * (3.0 - 2.0*tx)
	v := ty * ty * (3.0 - 2.0*ty)
	n00 := mathNoiseHash(ix, iy)
	n10 := mathNoiseHash(ix+1, iy)
	n01 := mathNoiseHash(ix, iy+1)
	n11 := mathNoiseHash(ix+1, iy+1)
	nx0 := n00 + (n10-n00)*u
	nx1 := n01 + (n11-n01)*u
	return nx0 + (nx1-nx0)*v
}

func mathPeriodicNoise2D(x, y, px, py float64) float64 {
	pxf := math.Floor(px)
	if pxf < 1.0 {
		pxf = 1.0
	}
	pyf := math.Floor(py)
	if pyf < 1.0 {
		pyf = 1.0
	}
	pxi := int32(pxf)
	pyi := int32(pyf)
	fx := math.Floor(x)
	fy := math.Floor(y)
	ix := int32(fx)
	iy := int32(fy)
	tx := x - fx
	ty := y - fy
	u := tx * tx * (3.0 - 2.0*tx)
	v := ty * ty * (3.0 - 2.0*ty)
	ix0 := ((ix % pxi) + pxi) % pxi
	ix1 := (ix0 + 1) % pxi
	iy0 := ((iy % pyi) + pyi) % pyi
	iy1 := (iy0 + 1) % pyi
	n00 := mathNoiseHash(ix0, iy0)
	n10 := mathNoiseHash(ix1, iy0)
	n01 := mathNoiseHash(ix0, iy1)
	n11 := mathNoiseHash(ix1, iy1)
	nx0 := n00 + (n10-n00)*u
	nx1 := n01 + (n11-n01)*u
	return nx0 + (nx1-nx0)*v
}

func (ev *Evaluator) builtinStdMathPNoise(args []Value, line, col int) (Value, error) {
	if len(args) != 4 {
		return nil, newError("RuntimeError", line, col, ev.source, "math_pnoise takes 4 arguments", "")
	}
	x, ok1 := args[0].(float64)
	y, ok2 := args[1].(float64)
	px, ok3 := args[2].(float64)
	py, ok4 := args[3].(float64)
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return nil, newError("TypeError", line, col, ev.source, "math_pnoise requires numbers", "")
	}
	return mathPeriodicNoise2D(x, y, px, py), nil
}

func mathFbm2D(x, y, octaves, px, py float64) float64 {
	oct := int(math.Floor(octaves))
	if oct < 1 {
		oct = 1
	} else if oct > 8 {
		oct = 8
	}
	periodic := px >= 1.0 && py >= 1.0
	amp := 0.5
	freq := 1.0
	sum := 0.0
	norm := 0.0
	for i := 0; i < oct; i++ {
		ox := float64(i) * 3.1
		oy := float64(i) * 1.7
		var s float64
		if periodic {
			s = mathPeriodicNoise2D(x*freq+ox, y*freq+oy, px*freq, py*freq)
		} else {
			s = mathValueNoise2D(x*freq+ox, y*freq+oy)
		}
		sum += s * amp
		norm += amp
		amp *= 0.5
		freq *= 2.0
	}
	return sum / norm
}

func (ev *Evaluator) builtinStdMathFbm(args []Value, line, col int) (Value, error) {
	if len(args) != 5 {
		return nil, newError("RuntimeError", line, col, ev.source, "math_fbm takes 5 arguments", "")
	}
	x, ok1 := args[0].(float64)
	y, ok2 := args[1].(float64)
	oct, ok3 := args[2].(float64)
	px, ok4 := args[3].(float64)
	py, ok5 := args[4].(float64)
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
		return nil, newError("TypeError", line, col, ev.source, "math_fbm requires numbers", "")
	}
	return mathFbm2D(x, y, oct, px, py), nil
}

func (ev *Evaluator) builtinStdMath1(name string, args []Value, line, col int) (Value, error) {
	if len(args) != 1 {
		return nil, newError("RuntimeError", line, col, ev.source, name+" takes 1 argument", "")
	}
	n, ok := args[0].(float64)
	if !ok {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("%s requires a number, got %s", name, TypeName(args[0])), "")
	}
	switch name {
	case "math_sin":
		return math.Sin(n), nil
	case "math_cos":
		return math.Cos(n), nil
	case "math_tan":
		return math.Tan(n), nil
	case "math_sqrt":
		return math.Sqrt(n), nil
	case "math_exp":
		return math.Exp(n), nil
	default:
		return math.Log(n), nil
	}
}

func (ev *Evaluator) builtinStdMath2(name string, args []Value, line, col int) (Value, error) {
	if len(args) != 2 {
		return nil, newError("RuntimeError", line, col, ev.source, name+" takes 2 arguments", "")
	}
	a, ok1 := args[0].(float64)
	b, ok2 := args[1].(float64)
	if !ok1 || !ok2 {
		return nil, newError("TypeError", line, col, ev.source, fmt.Sprintf("%s requires numbers", name), "")
	}
	switch name {
	case "math_atan2":
		return math.Atan2(a, b), nil
	case "math_pow":
		return math.Pow(a, b), nil
	default:
		return mathValueNoise2D(a, b), nil
	}
}

func (ev *Evaluator) builtinMinMax(name string, args []Value, line, col int) (Value, error) {
	if len(args) != 2 {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("%s() takes 2 arguments", name), "")
	}
	a, ok1 := args[0].(float64)
	b, ok2 := args[1].(float64)
	if !ok1 || !ok2 {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("%s() requires numbers", name), "")
	}
	if name == "min" {
		return math.Min(a, b), nil
	}
	return math.Max(a, b), nil
}
