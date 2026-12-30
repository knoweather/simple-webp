//go:build arm64 && !purego

package vp8

// filter246SIMD 在 ARM64 上用 NEON 处理普通环路滤波的两种走向（iStep=1 的
// 水平边与 jStep=1 的垂直边），每条边一次算 8 条，结果与 filter246Scalar
// 逐位一致；forceScalar 让对照测试切回标量。
//
// filter246SIMD runs the normal loop filter on ARM64 with NEON for both
// orientations (iStep=1 horizontal edges, jStep=1 vertical edges), eight edges
// per vector batch, bit-for-bit identical to filter246Scalar; forceScalar lets
// the comparison tests switch back to scalar.
func filter246SIMD(p *plane, n, level, ilevel, hlevel, index, iStep, jStep int, fourNotSix bool) bool {
	if forceScalar {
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
		filter246RowAsmNEON(&p.pix[index], n, jStep, level+1, ilevel+1, hlevel, four)
		return true
	}
	if jStep == 1 && iStep > 1 {
		filter246ColAsmNEON(&p.pix[index], n, iStep, level+1, ilevel+1, hlevel, four)
		return true
	}
	return false
}

//go:noescape
func filter246RowAsmNEON(base *byte, n, stride, level1, ilevel1, hlevel, fourOrSix int)

//go:noescape
func filter246ColAsmNEON(base *byte, n, stride, level1, ilevel1, hlevel, fourOrSix int)
