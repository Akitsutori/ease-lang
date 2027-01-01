package ease

import "math"

func emitMathNoiseHash(c *wasmCodeBuf) {
	// Reads ix from local 12 and iy from local 13, clobbers local 12.
	// h := uint32(ix)*374761393 + uint32(iy)*668265263
	// h = (h ^ (h >> 13)) * 1274126177
	// h = h ^ (h >> 16)
	// return float64(h&0x00ffffff) / float64(0x00ffffff)
	c.localGet(12)
	c.i32Const(374761393)
	c.op(opI32Mul)
	c.localGet(13)
	c.i32Const(668265263)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.localTee(12)
	c.localGet(12)
	c.i32Const(13)
	c.op(opI32ShrU)
	c.op(opI32Xor)
	c.i32Const(1274126177)
	c.op(opI32Mul)
	c.localTee(12)
	c.localGet(12)
	c.i32Const(16)
	c.op(opI32ShrU)
	c.op(opI32Xor)
	c.i32Const(0x00ffffff)
	c.op(opI32And)
	c.op(opF64ConvertI32U)
	c.f64Const(float64(0x00ffffff))
	c.op(opF64Div)
}

func (rt *wasmRuntime) emitMathNoise() {
	// params: 0=x(f64), 1=y(f64) -> f64
	// locals: 2=fx(f64), 3=fy(f64), 4=u(f64), 5=v(f64), 6=n00(f64), 7=n10(f64), 8=n01(f64), 9=n11(f64),
	//         10=ix(i32), 11=iy(i32), 12=hx(i32), 13=hy(i32)
	var c wasmCodeBuf
	// fx = floor(x), fy = floor(y)
	c.localGet(0)
	c.op(opF64Floor)
	c.localTee(2)
	c.op(opI32TruncF64S)
	c.localSet(10)

	c.localGet(1)
	c.op(opF64Floor)
	c.localTee(3)
	c.op(opI32TruncF64S)
	c.localSet(11)

	// tx = x - fx -> u = tx*tx*(3 - 2*tx)
	c.localGet(0)
	c.localGet(2)
	c.op(opF64Sub)
	c.localTee(2)
	c.localGet(2)
	c.op(opF64Mul)
	c.f64Const(3.0)
	c.f64Const(2.0)
	c.localGet(2)
	c.op(opF64Mul)
	c.op(opF64Sub)
	c.op(opF64Mul)
	c.localSet(4)

	// ty = y - fy -> v = ty*ty*(3 - 2*ty)
	c.localGet(1)
	c.localGet(3)
	c.op(opF64Sub)
	c.localTee(3)
	c.localGet(3)
	c.op(opF64Mul)
	c.f64Const(3.0)
	c.f64Const(2.0)
	c.localGet(3)
	c.op(opF64Mul)
	c.op(opF64Sub)
	c.op(opF64Mul)
	c.localSet(5)

	// n00 = hash(ix, iy)
	c.localGet(10)
	c.localSet(12)
	c.localGet(11)
	c.localSet(13)
	emitMathNoiseHash(&c)
	c.localSet(6)

	// n10 = hash(ix+1, iy)
	c.localGet(10)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(12)
	c.localGet(11)
	c.localSet(13)
	emitMathNoiseHash(&c)
	c.localSet(7)

	// n01 = hash(ix, iy+1)
	c.localGet(10)
	c.localSet(12)
	c.localGet(11)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(13)
	emitMathNoiseHash(&c)
	c.localSet(8)

	// n11 = hash(ix+1, iy+1)
	c.localGet(10)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(12)
	c.localGet(11)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(13)
	emitMathNoiseHash(&c)
	c.localSet(9)

	// nx0 = n00 + (n10 - n00) * u
	c.localGet(6)
	c.localGet(7)
	c.localGet(6)
	c.op(opF64Sub)
	c.localGet(4)
	c.op(opF64Mul)
	c.op(opF64Add)
	c.localSet(6)

	// nx1 = n01 + (n11 - n01) * u
	c.localGet(8)
	c.localGet(9)
	c.localGet(8)
	c.op(opF64Sub)
	c.localGet(4)
	c.op(opF64Mul)
	c.op(opF64Add)
	c.localSet(8)

	// nx0 + (nx1 - nx0) * v
	c.localGet(6)
	c.localGet(8)
	c.localGet(6)
	c.op(opF64Sub)
	c.localGet(5)
	c.op(opF64Mul)
	c.op(opF64Add)

	rt.mod.setFuncBody(rt.fnMathNoise, []byte{
		wasmF64, wasmF64, wasmF64, wasmF64, wasmF64, wasmF64, wasmF64, wasmF64,
		wasmI32, wasmI32, wasmI32, wasmI32,
	}, c.b)
}

func (rt *wasmRuntime) emitMathPNoise() {
	// params: 0=x(f64), 1=y(f64), 2=px(f64), 3=py(f64) -> f64
	// locals: 4=fx(f64), 5=fy(f64), 6=u(f64), 7=v(f64), 8=n00(f64), 9=n10(f64), 10=n01(f64), 11=n11(f64),
	//         12=hx(i32), 13=hy(i32), 14=ix0(i32), 15=iy0(i32), 16=ix1(i32), 17=iy1(i32), 18=pxi(i32), 19=pyi(i32)
	var c wasmCodeBuf
	// pxi = int32(max(1.0, floor(px)))
	c.localGet(2)
	c.op(opF64Floor)
	c.f64Const(1.0)
	c.op(opF64Max)
	c.op(opI32TruncF64S)
	c.localSet(18)

	// pyi = int32(max(1.0, floor(py)))
	c.localGet(3)
	c.op(opF64Floor)
	c.f64Const(1.0)
	c.op(opF64Max)
	c.op(opI32TruncF64S)
	c.localSet(19)

	// fx = floor(x), ix = int32(fx) -> local 14 temporarily
	c.localGet(0)
	c.op(opF64Floor)
	c.localTee(4)
	c.op(opI32TruncF64S)
	c.localSet(14)

	// fy = floor(y), iy = int32(fy) -> local 15 temporarily
	c.localGet(1)
	c.op(opF64Floor)
	c.localTee(5)
	c.op(opI32TruncF64S)
	c.localSet(15)

	// tx = x - fx -> u = tx*tx*(3 - 2*tx)
	c.localGet(0)
	c.localGet(4)
	c.op(opF64Sub)
	c.localTee(4)
	c.localGet(4)
	c.op(opF64Mul)
	c.f64Const(3.0)
	c.f64Const(2.0)
	c.localGet(4)
	c.op(opF64Mul)
	c.op(opF64Sub)
	c.op(opF64Mul)
	c.localSet(6)

	// ty = y - fy -> v = ty*ty*(3 - 2*ty)
	c.localGet(1)
	c.localGet(5)
	c.op(opF64Sub)
	c.localTee(5)
	c.localGet(5)
	c.op(opF64Mul)
	c.f64Const(3.0)
	c.f64Const(2.0)
	c.localGet(5)
	c.op(opF64Mul)
	c.op(opF64Sub)
	c.op(opF64Mul)
	c.localSet(7)

	// ix0 = ((ix % pxi) + pxi) % pxi
	c.localGet(14)
	c.localGet(18)
	c.op(opI32RemS)
	c.localGet(18)
	c.op(opI32Add)
	c.localGet(18)
	c.op(opI32RemS)
	c.localTee(14)

	// ix1 = (ix0 + 1) % pxi
	c.i32Const(1)
	c.op(opI32Add)
	c.localGet(18)
	c.op(opI32RemS)
	c.localSet(16)

	// iy0 = ((iy % pyi) + pyi) % pyi
	c.localGet(15)
	c.localGet(19)
	c.op(opI32RemS)
	c.localGet(19)
	c.op(opI32Add)
	c.localGet(19)
	c.op(opI32RemS)
	c.localTee(15)

	// iy1 = (iy0 + 1) % pyi
	c.i32Const(1)
	c.op(opI32Add)
	c.localGet(19)
	c.op(opI32RemS)
	c.localSet(17)

	// n00 = hash(ix0, iy0)
	c.localGet(14)
	c.localSet(12)
	c.localGet(15)
	c.localSet(13)
	emitMathNoiseHash(&c)
	c.localSet(8)

	// n10 = hash(ix1, iy0)
	c.localGet(16)
	c.localSet(12)
	c.localGet(15)
	c.localSet(13)
	emitMathNoiseHash(&c)
	c.localSet(9)

	// n01 = hash(ix0, iy1)
	c.localGet(14)
	c.localSet(12)
	c.localGet(17)
	c.localSet(13)
	emitMathNoiseHash(&c)
	c.localSet(10)

	// n11 = hash(ix1, iy1)
	c.localGet(16)
	c.localSet(12)
	c.localGet(17)
	c.localSet(13)
	emitMathNoiseHash(&c)
	c.localSet(11)

	// nx0 = n00 + (n10 - n00) * u
	c.localGet(8)
	c.localGet(9)
	c.localGet(8)
	c.op(opF64Sub)
	c.localGet(6)
	c.op(opF64Mul)
	c.op(opF64Add)
	c.localSet(8)

	// nx1 = n01 + (n11 - n01) * u
	c.localGet(10)
	c.localGet(11)
	c.localGet(10)
	c.op(opF64Sub)
	c.localGet(6)
	c.op(opF64Mul)
	c.op(opF64Add)
	c.localSet(10)

	// nx0 + (nx1 - nx0) * v
	c.localGet(8)
	c.localGet(10)
	c.localGet(8)
	c.op(opF64Sub)
	c.localGet(7)
	c.op(opF64Mul)
	c.op(opF64Add)

	rt.mod.setFuncBody(rt.fnMathPNoise, []byte{
		wasmF64, wasmF64, wasmF64, wasmF64, wasmF64, wasmF64, wasmF64, wasmF64,
		wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32,
	}, c.b)
}

func (rt *wasmRuntime) emitMathAtan2() {
	// params: 0=y(f64), 1=x(f64) -> f64
	// locals: 2=ax, 3=ay, 4=t, 5=t2, 6=a, 7=reduced(i32)
	var c wasmCodeBuf
	// if x == 0 && y == 0 -> 0
	c.localGet(1)
	c.f64Const(0)
	c.op(opF64Eq)
	c.localGet(0)
	c.f64Const(0)
	c.op(opF64Eq)
	c.op(opI32And)
	c.ifOp(wasmF64)
	c.f64Const(0)
	c.op(opElse)

	c.localGet(1)
	c.op(opF64Abs)
	c.localSet(2)
	c.localGet(0)
	c.op(opF64Abs)
	c.localSet(3)

	// t = min(ax, ay) / max(ax, ay)
	c.localGet(2)
	c.localGet(3)
	c.op(opF64Min)
	c.localGet(2)
	c.localGet(3)
	c.op(opF64Max)
	c.op(opF64Div)
	c.localSet(4)

	// if t > tan(pi/8): reduced=1, t = (t - 1) / (t + 1)
	c.i32Const(0)
	c.localSet(7)
	c.localGet(4)
	c.f64Const(0.41421356237309503)
	c.op(opF64Gt)
	c.ifOp(wasmBlockVoid)
	c.i32Const(1)
	c.localSet(7)
	c.localGet(4)
	c.f64Const(1.0)
	c.op(opF64Sub)
	c.localGet(4)
	c.f64Const(1.0)
	c.op(opF64Add)
	c.op(opF64Div)
	c.localSet(4)
	c.op(opEnd)

	// atan(t) via 9-term odd Taylor on |t| <= 0.4142
	c.localGet(4)
	c.localGet(4)
	c.op(opF64Mul)
	c.localSet(5)

	coeffs := []float64{
		1.0 / 17.0, -1.0 / 15.0, 1.0 / 13.0, -1.0 / 11.0,
		1.0 / 9.0, -1.0 / 7.0, 1.0 / 5.0, -1.0 / 3.0, 1.0,
	}
	c.f64Const(coeffs[0])
	for _, k := range coeffs[1:] {
		c.localGet(5)
		c.op(opF64Mul)
		c.f64Const(k)
		c.op(opF64Add)
	}
	c.localGet(4)
	c.op(opF64Mul)
	c.localSet(6)

	// if reduced: a += pi/4
	c.localGet(7)
	c.ifOp(wasmBlockVoid)
	c.localGet(6)
	c.f64Const(math.Pi / 4.0)
	c.op(opF64Add)
	c.localSet(6)
	c.op(opEnd)

	// if ay > ax: a = pi/2 - a
	c.localGet(3)
	c.localGet(2)
	c.op(opF64Gt)
	c.ifOp(wasmBlockVoid)
	c.f64Const(math.Pi / 2.0)
	c.localGet(6)
	c.op(opF64Sub)
	c.localSet(6)
	c.op(opEnd)

	// if x < 0: a = pi - a
	c.localGet(1)
	c.f64Const(0)
	c.op(opF64Lt)
	c.ifOp(wasmBlockVoid)
	c.f64Const(math.Pi)
	c.localGet(6)
	c.op(opF64Sub)
	c.localSet(6)
	c.op(opEnd)

	// if y < 0: a = -a
	c.localGet(0)
	c.f64Const(0)
	c.op(opF64Lt)
	c.ifOp(wasmBlockVoid)
	c.localGet(6)
	c.op(opF64Neg)
	c.localSet(6)
	c.op(opEnd)

	c.localGet(6)
	c.op(opEnd)

	rt.mod.setFuncBody(rt.fnMathAtan2, []byte{wasmF64, wasmF64, wasmF64, wasmF64, wasmF64, wasmI32}, c.b)
}

func (rt *wasmRuntime) emitMathExp() {
	// params: 0=x(f64) -> f64
	// locals: 1=k(f64), 2=r(f64), 3=p(f64)
	var c wasmCodeBuf
	c.localGet(0)
	c.f64Const(709.78)
	c.op(opF64Gt)
	c.ifOp(wasmF64)
	c.f64Const(math.Inf(1))
	c.op(opElse)
	c.localGet(0)
	c.f64Const(-745.13)
	c.op(opF64Lt)
	c.ifOp(wasmF64)
	c.f64Const(0)
	c.op(opElse)

	// k = nearest(x / ln2)
	c.localGet(0)
	c.f64Const(1.0 / math.Ln2)
	c.op(opF64Mul)
	c.op(opF64Nearest)
	c.localTee(1)

	// r = x - k * ln2
	c.f64Const(math.Ln2)
	c.op(opF64Mul)
	c.localSet(2)
	c.localGet(0)
	c.localGet(2)
	c.op(opF64Sub)
	c.localSet(2)

	// 10-term Horner exp(r)
	invFact := []float64{
		1.0 / 3628800.0, 1.0 / 362880.0, 1.0 / 40320.0, 1.0 / 5040.0,
		1.0 / 720.0, 1.0 / 120.0, 1.0 / 24.0, 1.0 / 6.0, 0.5, 1.0, 1.0,
	}
	c.f64Const(invFact[0])
	for _, f := range invFact[1:] {
		c.localGet(2)
		c.op(opF64Mul)
		c.f64Const(f)
		c.op(opF64Add)
	}
	c.localSet(3)

	// scale = 2^k via IEEE-754 exponent bits ((int64(k)+1023) << 52)
	c.localGet(3)
	c.localGet(1)
	c.op(opI64TruncF64S)
	c.i64Const(1023)
	c.op(opI64Add)
	c.i64Const(52)
	c.op(opI64Shl)
	c.op(opF64ReinterpretI64)
	c.op(opF64Mul)

	c.op(opEnd)
	c.op(opEnd)

	rt.mod.setFuncBody(rt.fnMathExp, []byte{wasmF64, wasmF64, wasmF64}, c.b)
}

func (rt *wasmRuntime) emitMathLog() {
	// params: 0=x(f64) -> f64
	// locals: 1=bits(i64), 2=e(f64), 3=m(f64), 4=y(f64), 5=y2(f64)
	var c wasmCodeBuf
	c.localGet(0)
	c.f64Const(0)
	c.op(opF64Le)
	c.ifOp(wasmF64)
	c.localGet(0)
	c.f64Const(0)
	c.op(opF64Eq)
	c.ifOp(wasmF64)
	c.f64Const(math.Inf(-1))
	c.op(opElse)
	c.f64Const(math.NaN())
	c.op(opEnd)
	c.op(opElse)

	c.localGet(0)
	c.op(opI64ReinterpretF64)
	c.localTee(1)
	c.i64Const(52)
	c.op(opI64ShrU)
	c.i64Const(0x7ff)
	c.op(opI64And)
	c.i64Const(1023)
	c.op(opI64Sub)
	c.op(opF64ConvertI64S)
	c.localSet(2)

	c.localGet(1)
	c.i64Const(0x000fffffffffffff)
	c.op(opI64And)
	c.i64Const(1023 << 52)
	c.op(opI64Or)
	c.op(opF64ReinterpretI64)
	c.localSet(3)

	c.localGet(3)
	c.f64Const(math.Sqrt2)
	c.op(opF64Gt)
	c.ifOp(wasmBlockVoid)
	c.localGet(3)
	c.f64Const(0.5)
	c.op(opF64Mul)
	c.localSet(3)
	c.localGet(2)
	c.f64Const(1.0)
	c.op(opF64Add)
	c.localSet(2)
	c.op(opEnd)

	// y = (m - 1) / (m + 1)
	c.localGet(3)
	c.f64Const(1.0)
	c.op(opF64Sub)
	c.localGet(3)
	c.f64Const(1.0)
	c.op(opF64Add)
	c.op(opF64Div)
	c.localTee(4)
	c.localGet(4)
	c.op(opF64Mul)
	c.localSet(5)

	odd := []float64{1.0 / 11.0, 1.0 / 9.0, 1.0 / 7.0, 1.0 / 5.0, 1.0 / 3.0, 1.0}
	c.f64Const(odd[0])
	for _, k := range odd[1:] {
		c.localGet(5)
		c.op(opF64Mul)
		c.f64Const(k)
		c.op(opF64Add)
	}
	c.localGet(4)
	c.op(opF64Mul)
	c.f64Const(2.0)
	c.op(opF64Mul)
	c.localGet(2)
	c.f64Const(math.Ln2)
	c.op(opF64Mul)
	c.op(opF64Add)

	c.op(opEnd)
	rt.mod.setFuncBody(rt.fnMathLog, []byte{wasmI64, wasmF64, wasmF64, wasmF64, wasmF64}, c.b)
}

func (rt *wasmRuntime) emitMathPow() {
	// params: 0=base(f64), 1=exp(f64) -> f64
	// locals: 2=mag(f64)
	var c wasmCodeBuf
	// if exp == 0 || base == 1 -> 1
	c.localGet(1)
	c.f64Const(0)
	c.op(opF64Eq)
	c.localGet(0)
	c.f64Const(1)
	c.op(opF64Eq)
	c.op(opI32Or)
	c.ifOp(wasmF64)
	c.f64Const(1)
	c.op(opElse)

	// if base == 0
	c.localGet(0)
	c.f64Const(0)
	c.op(opF64Eq)
	c.ifOp(wasmF64)
	c.localGet(1)
	c.f64Const(0)
	c.op(opF64Gt)
	c.ifOp(wasmF64)
	c.f64Const(0)
	c.op(opElse)
	c.f64Const(math.Inf(1))
	c.op(opEnd)
	c.op(opElse)

	// if base > 0 -> exp(exp * log(base))
	c.localGet(0)
	c.f64Const(0)
	c.op(opF64Gt)
	c.ifOp(wasmF64)
	c.localGet(1)
	c.localGet(0)
	c.call(rt.fnMathLog)
	c.op(opF64Mul)
	c.call(rt.fnMathExp)
	c.op(opElse)

	// base < 0: integer exp check
	c.localGet(1)
	c.localGet(1)
	c.op(opF64Floor)
	c.op(opF64Eq)
	c.ifOp(wasmF64)
	c.localGet(1)
	c.localGet(0)
	c.op(opF64Neg)
	c.call(rt.fnMathLog)
	c.op(opF64Mul)
	c.call(rt.fnMathExp)
	c.localSet(2)
	// odd check: exp - 2*floor(exp*0.5) != 0
	c.localGet(1)
	c.f64Const(2.0)
	c.localGet(1)
	c.f64Const(0.5)
	c.op(opF64Mul)
	c.op(opF64Floor)
	c.op(opF64Mul)
	c.op(opF64Sub)
	c.f64Const(0)
	c.op(opF64Ne)
	c.ifOp(wasmF64)
	c.localGet(2)
	c.op(opF64Neg)
	c.op(opElse)
	c.localGet(2)
	c.op(opEnd)
	c.op(opElse)
	c.f64Const(math.NaN())
	c.op(opEnd)

	c.op(opEnd)
	c.op(opEnd)
	c.op(opEnd)

	rt.mod.setFuncBody(rt.fnMathPow, []byte{wasmF64}, c.b)
}

func (rt *wasmRuntime) emitMathFbm() {
	// params: 0=x(f64), 1=y(f64), 2=octaves(f64), 3=px(f64), 4=py(f64) -> f64
	// locals: 5=sum(f64), 6=norm(f64), 7=amp(f64), 8=freq(f64), 9=s(f64),
	//         10=oct(i32), 11=i(i32), 12=periodic(i32)
	var c wasmCodeBuf

	// oct = clamp(int(floor(octaves)), 1, 8)
	c.localGet(2)
	c.op(opF64Floor)
	c.f64Const(1.0)
	c.op(opF64Max)
	c.f64Const(8.0)
	c.op(opF64Min)
	c.op(opI32TruncF64S)
	c.localSet(10)

	// periodic = (px >= 1.0 && py >= 1.0)
	c.localGet(3)
	c.f64Const(1.0)
	c.op(opF64Ge)
	c.localGet(4)
	c.f64Const(1.0)
	c.op(opF64Ge)
	c.op(opI32And)
	c.localSet(12)

	c.f64Const(0.0)
	c.localSet(5) // sum = 0
	c.f64Const(0.0)
	c.localSet(6) // norm = 0
	c.f64Const(0.5)
	c.localSet(7) // amp = 0.5
	c.f64Const(1.0)
	c.localSet(8) // freq = 1.0
	c.i32Const(0)
	c.localSet(11) // i = 0

	c.block()
	c.loop()

	// if i >= oct break
	c.localGet(11)
	c.localGet(10)
	c.op(opI32GeS)
	c.brIf()

	// s = periodic ? pnoise(x*freq + i*3.1, y*freq + i*1.7, px*freq, py*freq) : noise(x*freq + i*3.1, y*freq + i*1.7)
	c.localGet(12)
	c.ifOp(wasmF64)
	c.localGet(0)
	c.localGet(8)
	c.op(opF64Mul)
	c.localGet(11)
	c.op(opF64ConvertI32S)
	c.f64Const(3.1)
	c.op(opF64Mul)
	c.op(opF64Add)
	c.localGet(1)
	c.localGet(8)
	c.op(opF64Mul)
	c.localGet(11)
	c.op(opF64ConvertI32S)
	c.f64Const(1.7)
	c.op(opF64Mul)
	c.op(opF64Add)
	c.localGet(3)
	c.localGet(8)
	c.op(opF64Mul)
	c.localGet(4)
	c.localGet(8)
	c.op(opF64Mul)
	c.call(rt.fnMathPNoise)
	c.op(opElse)
	c.localGet(0)
	c.localGet(8)
	c.op(opF64Mul)
	c.localGet(11)
	c.op(opF64ConvertI32S)
	c.f64Const(3.1)
	c.op(opF64Mul)
	c.op(opF64Add)
	c.localGet(1)
	c.localGet(8)
	c.op(opF64Mul)
	c.localGet(11)
	c.op(opF64ConvertI32S)
	c.f64Const(1.7)
	c.op(opF64Mul)
	c.op(opF64Add)
	c.call(rt.fnMathNoise)
	c.op(opEnd)
	c.localSet(9)

	// sum += s * amp
	c.localGet(5)
	c.localGet(9)
	c.localGet(7)
	c.op(opF64Mul)
	c.op(opF64Add)
	c.localSet(5)

	// norm += amp
	c.localGet(6)
	c.localGet(7)
	c.op(opF64Add)
	c.localSet(6)

	// amp *= 0.5
	c.localGet(7)
	c.f64Const(0.5)
	c.op(opF64Mul)
	c.localSet(7)

	// freq *= 2.0
	c.localGet(8)
	c.f64Const(2.0)
	c.op(opF64Mul)
	c.localSet(8)

	// i++
	c.localGet(11)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(11)
	c.br(0)

	c.op(opEnd) // end loop
	c.op(opEnd) // end block

	// return sum / norm
	c.localGet(5)
	c.localGet(6)
	c.op(opF64Div)

	rt.mod.setFuncBody(rt.fnMathFbm, []byte{
		wasmF64, wasmF64, wasmF64, wasmF64, wasmF64,
		wasmI32, wasmI32, wasmI32,
	}, c.b)
}
