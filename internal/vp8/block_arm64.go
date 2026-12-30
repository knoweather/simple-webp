//go:build arm64 && !purego

package vp8

// init 把 4x4 块的 SAD、SSE 与残差内核换成 NEON 实现。NEON 是 ARMv8-A 的
// 基线，不需要运行时探测。
//
// init swaps the 4x4 SAD, SSE and residual kernels for their NEON
// implementations. NEON is part of the ARMv8-A baseline, so no runtime probe is
// needed.
func init() {
	sadBlock4Kernel = sadBlock4NEON
	ssePlaneKernel = ssePlaneNEON
}

// sadBlock4NEON 把 4x4 绝对差之和交给 NEON 内核。
//
// sadBlock4NEON hands the 4x4 sum of absolute differences to the NEON kernel.
func sadBlock4NEON(pred, src *plane, x, y int) int {
	return sad4NEON(&pred.pix[pred.at(x, y)], &src.pix[src.at(x, y)], pred.stride, src.stride)
}

// ssePlaneNEON 按块边长选择 NEON 内核，结果与 ssePlaneScalar 逐位一致。
//
// ssePlaneNEON picks the NEON kernel by block edge; the result is bit-for-bit
// identical to ssePlaneScalar.
func ssePlaneNEON(a, b *plane, x, y, n int) int {
	ap, bp := &a.pix[a.at(x, y)], &b.pix[b.at(x, y)]
	switch n {
	case 4:
		return sse4NEON(ap, bp, a.stride, b.stride)
	case 8:
		return sse8NEON(ap, bp, a.stride, b.stride)
	case 16:
		return sse16NEON(ap, bp, a.stride, b.stride)
	}
	return ssePlaneScalar(a, b, x, y, n)
}

// residualBlock 在未强制标量时走 NEON 内核，否则走标量参考实现。
//
// residualBlock uses the NEON kernel unless scalar mode is forced, and the
// scalar reference otherwise.
func residualBlock(pred, src *plane, x, y int, out *[16]int32) {
	if !forceScalar {
		residual4NEON(&pred.pix[pred.at(x, y)], &src.pix[src.at(x, y)], pred.stride, src.stride, out)
		return
	}
	residualBlockScalar(pred, src, x, y, out)
}

//go:noescape
func sad4NEON(ap, bp *byte, aStride, bStride int) int

//go:noescape
func sse4NEON(ap, bp *byte, aStride, bStride int) int

//go:noescape
func sse8NEON(ap, bp *byte, aStride, bStride int) int

//go:noescape
func sse16NEON(ap, bp *byte, aStride, bStride int) int

//go:noescape
func residual4NEON(predPtr, srcPtr *byte, predStride, srcStride int, out *[16]int32)
