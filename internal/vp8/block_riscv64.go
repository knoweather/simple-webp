//go:build riscv64 && !purego

package vp8

// init 在有 RVV 的机器上把 4x4 块的 SAD、SSE 与残差内核换成向量实现；没有 V
// 扩展时保持标量。
//
// init swaps the 4x4 SAD, SSE and residual kernels for their vector
// implementations on machines with RVV; without the V extension the scalar
// versions stay in place.
func init() {
	if useRVV {
		sadBlock4Kernel = sadBlock4RVV
		ssePlaneKernel = ssePlaneRVV
	}
}

// sadBlock4RVV 把 4x4 绝对差之和交给向量内核。
//
// sadBlock4RVV hands the 4x4 sum of absolute differences to the vector kernel.
func sadBlock4RVV(pred, src *plane, x, y int) int {
	return sad4RVV(&pred.pix[pred.at(x, y)], &src.pix[src.at(x, y)], pred.stride, src.stride)
}

// ssePlaneRVV 把 n x n 的误差平方和交给向量内核，n 为 4、8、16 之一；结果与
// ssePlaneScalar 逐位一致。
//
// ssePlaneRVV hands the n x n sum of squared errors to the vector kernel for
// n equal to 4, 8 or 16; the result is bit-for-bit identical to
// ssePlaneScalar.
func ssePlaneRVV(a, b *plane, x, y, n int) int {
	switch n {
	case 4, 8, 16:
		return sseRVV(&a.pix[a.at(x, y)], &b.pix[b.at(x, y)], a.stride, b.stride, n)
	}
	return ssePlaneScalar(a, b, x, y, n)
}

// residualBlock 在有 RVV 且未强制标量时走向量内核，否则走标量参考实现。
//
// residualBlock uses the vector kernel when RVV is available and scalar mode
// is not forced, and the scalar reference otherwise.
func residualBlock(pred, src *plane, x, y int, out *[16]int32) {
	if useRVV && !forceScalar {
		residual4RVV(&pred.pix[pred.at(x, y)], &src.pix[src.at(x, y)], pred.stride, src.stride, out)
		return
	}
	residualBlockScalar(pred, src, x, y, out)
}

//go:noescape
func sad4RVV(ap, bp *byte, aStride, bStride int) int

//go:noescape
func sseRVV(ap, bp *byte, aStride, bStride, n int) int

//go:noescape
func residual4RVV(predPtr, srcPtr *byte, predStride, srcStride int, out *[16]int32)
