//go:build amd64 && !purego

package vp8l

// useAVX2 在包初始化时探测一次 AVX2 是否可用（CPUID 与 XGETBV，实现在
// predictor_amd64.s）。热路径只读这个布尔值。
//
// useAVX2 is probed once at package initialisation (CPUID and XGETBV, in
// predictor_amd64.s). The hot path only reads this boolean.
var useAVX2 = cpuHasAVX2VP8L()

// useAVX512 在 AVX2 可用且 CPU 支持 AVX-512F + AVX-512BW + AVX-512DQ（并且
// 操作系统已启用 ZMM 状态）时为真；预测内核优先走 AVX-512，否则退回 AVX2。
// DQ 是模式 11 路径里 VPMOVM2D 的前提。
//
// useAVX512 is true when AVX2 is available and the CPU supports AVX-512F +
// AVX-512BW + AVX-512DQ with the OS enabling ZMM state; the predictor kernels
// prefer AVX-512 and fall back to AVX2 otherwise. DQ is required by the
// VPMOVM2D in the mode 11 path.
var useAVX512 = useAVX2 && cpuHasAVX512VP8L()

// forceAVX2Only 让测试在 AVX-512 机器上也能强制走 AVX2 内核，单独验证两档实现。
//
// forceAVX2Only lets tests force the AVX2 kernel on an AVX-512 machine so both
// tiers are verified separately.
var forceAVX2Only bool

// forceScalarPredictor 让测试在同一个二进制里切换预测代价的汇编与标量实现，
// 验证两种实现产出逐字节相同的码流。
//
// forceScalarPredictor lets tests switch the predictor cost kernel between the
// assembly and the scalar implementation in one binary and verify both produce
// byte-identical streams.
var forceScalarPredictor bool

// predictorBlockFast 在支持 AVX2 的内部块上调用汇编内核计算七个候选模式的
// 代价；块不在内部、缺少 AVX2 或测试强制标量时返回 ok=false，由调用方走
// 标量实现。
//
// predictorBlockFast runs the assembly kernel for the seven candidate mode
// costs on an interior block; for blocks that are not interior, without AVX2 or
// with the scalar implementation forced by tests it returns ok=false and the
// caller runs the scalar implementation.
func predictorBlockFast(pix []uint32, width, x0, x1, y0, y1 int) (c0, c1, c2, c7, c11, c12, c13 int, ok bool) {
	if !useAVX2 || forceScalarPredictor {
		return 0, 0, 0, 0, 0, 0, 0, false
	}
	if x0 <= 0 || y0 <= 0 || x1 != x0+16 || x1 >= width {
		return 0, 0, 0, 0, 0, 0, 0, false
	}
	var out [7]int
	if useAVX512 && !forceAVX2Only {
		predictorCostsBlockAVX512(&pix[y0*width+x0], width*4, y1-y0, &out)
	} else {
		predictorCostsBlockAVX2(&pix[y0*width+x0], width*4, y1-y0, &out)
	}
	return out[0], out[1], out[2], out[3], out[4], out[5], out[6], true
}

// predictorResidualFast 在支持 AVX2 的内部块上调用汇编内核写残差；缺少 AVX2
// 或测试强制标量时返回 false，由调用方走标量实现。
//
// predictorResidualFast runs the assembly kernel writing the residual of an
// interior block; without AVX2 or with the scalar implementation forced by
// tests it returns false so the caller runs the scalar implementation.
func predictorResidualFast(mode int, dst, src *uint32, strideBytes, rows int) bool {
	if !useAVX2 || forceScalarPredictor {
		return false
	}
	if useAVX512 && !forceAVX2Only {
		predictorResidualBlockAVX512(mode, dst, src, strideBytes, rows)
	} else {
		predictorResidualBlockAVX2(mode, dst, src, strideBytes, rows)
	}
	return true
}

//go:noescape
func predictorCostsBlockAVX2(pix *uint32, stride, rows int, out *[7]int)

//go:noescape
func predictorResidualBlockAVX2(mode int, dst, src *uint32, strideBytes, rows int)

//go:noescape
func cpuHasAVX2VP8L() bool

//go:noescape
func cpuHasAVX512VP8L() bool

//go:noescape
func predictorCostsBlockAVX512(pix *uint32, stride, rows int, out *[7]int)

//go:noescape
func predictorResidualBlockAVX512(mode int, dst, src *uint32, strideBytes, rows int)
