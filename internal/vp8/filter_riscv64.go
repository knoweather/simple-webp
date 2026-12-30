//go:build riscv64 && !purego

package vp8

// filter246SIMD 在有 RVV 的 RISC-V 机器上处理普通环路滤波的两种走向
// （iStep=1 的水平边与 jStep=1 的垂直边），一次 8 条边，结果与
// filter246Scalar 逐位一致；没有 RVV 或 forceScalar 时退回标量。
//
// filter246SIMD runs the normal loop filter on RISC-V machines with RVV for
// both orientations (iStep=1 horizontal edges, jStep=1 vertical edges), eight
// edges per batch, bit-for-bit identical to filter246Scalar; without RVV or
// with forceScalar it falls back to scalar.
func filter246SIMD(p *plane, n, level, ilevel, hlevel, index, iStep, jStep int, fourNotSix bool) bool {
	if !useRVV || forceScalar {
		return false
	}
	if n != 8 && n != 16 {
		return false
	}
	four := 0
	if fourNotSix {
		four = 1
	}
	if iStep == 1 && jStep > 1 {
		filter246RowAsmRVV(&p.pix[index], n, jStep, level+1, ilevel+1, hlevel, four)
		return true
	}
	if jStep == 1 && iStep > 1 {
		filter246ColAsmRVV(&p.pix[index], n, iStep, level+1, ilevel+1, hlevel, four)
		return true
	}
	return false
}

//go:noescape
func filter246RowAsmRVV(base *byte, n, stride, level1, ilevel1, hlevel, fourOrSix int)

//go:noescape
func filter246ColAsmRVV(base *byte, n, stride, level1, ilevel1, hlevel, fourOrSix int)
