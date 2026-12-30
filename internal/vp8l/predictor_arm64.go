//go:build arm64 && !purego

package vp8l

// forceScalarPredictor 让测试在同一个二进制里切换预测代价的汇编与标量实现，
// 验证两种实现产出逐字节相同的码流。
//
// forceScalarPredictor lets tests switch the predictor kernels between the
// assembly and the scalar implementation in one binary and verify both produce
// byte-identical streams.
var forceScalarPredictor bool

// predictorBlockFast 在内部块上调用 NEON 内核计算七个候选模式的代价；块不在
// 内部或测试强制标量时返回 ok=false，由调用方走标量实现。
//
// predictorBlockFast runs the NEON kernel for the seven candidate mode costs on
// an interior block; for blocks that are not interior or with the scalar
// implementation forced by tests it returns ok=false and the caller runs the
// scalar implementation.
func predictorBlockFast(pix []uint32, width, x0, x1, y0, y1 int) (c0, c1, c2, c7, c11, c12, c13 int, ok bool) {
	if forceScalarPredictor {
		return 0, 0, 0, 0, 0, 0, 0, false
	}
	if x0 <= 0 || y0 <= 0 || x1 != x0+16 || x1 >= width {
		return 0, 0, 0, 0, 0, 0, 0, false
	}
	var out [7]int
	predictorCostsBlockNEON(&pix[y0*width+x0], width*4, y1-y0, &out)
	return out[0], out[1], out[2], out[3], out[4], out[5], out[6], true
}

// predictorResidualFast 在内部块上调用 NEON 内核写残差；测试强制标量时返回
// false，由调用方走标量实现。
//
// predictorResidualFast runs the NEON kernel writing the residual of an
// interior block; with the scalar implementation forced by tests it returns
// false so the caller runs the scalar implementation.
func predictorResidualFast(mode int, dst, src *uint32, strideBytes, rows int) bool {
	if forceScalarPredictor {
		return false
	}
	predictorResidualBlockNEON(mode, dst, src, strideBytes, rows)
	return true
}

//go:noescape
func predictorCostsBlockNEON(pix *uint32, stride, rows int, out *[7]int)

//go:noescape
func predictorResidualBlockNEON(mode int, dst, src *uint32, strideBytes, rows int)
