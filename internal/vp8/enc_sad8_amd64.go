//go:build amd64 && !purego

package vp8

// init 在支持 AVX2 且未强制标量时把 8x8 的绝对差之和换成汇编内核（色度模式
// 预筛用）。
//
// init swaps in the assembly kernel for the 8x8 sum of absolute differences
// (used by the chroma mode pre-filter) on AVX2 machines unless scalar mode is
// forced.
func init() {
	if useAVX2 && !forceScalar {
		sadPlane8Kernel = sadPlane8AVX2
	}
}

// sadPlane8AVX2 把 8x8 绝对差之和交给汇编内核，与 sadPlane8Scalar 逐值一致。
//
// sadPlane8AVX2 hands the 8x8 sum of absolute differences to the assembly
// kernel and agrees with sadPlane8Scalar value for value.
func sadPlane8AVX2(a, b *plane, x, y int) int {
	return sad8AVX2(&a.pix[a.at(x, y)], &b.pix[b.at(x, y)], a.stride, b.stride)
}

// sad8AVX2 的实现在 enc_sad8_amd64.s。
//
// sad8AVX2 lives in enc_sad8_amd64.s.
//
//go:noescape
func sad8AVX2(ap, bp *byte, aStride, bStride int) int
