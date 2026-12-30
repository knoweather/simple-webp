//go:build arm64 && !purego

package vp8

// forceScalar 强制走标量内核，仅供测试使用。
//
// forceScalar forces the scalar kernels; tests only.
var forceScalar bool

// fdct4x4 在 arm64 上走 NEON 内核，标量版本由测试强制切换。
//
// fdct4x4 uses the NEON kernel on arm64; tests can force the scalar version.
func fdct4x4(blk *[16]int32) {
	if !forceScalar {
		fdct4x4NEON(blk)
		return
	}
	fdct4x4Scalar(blk)
}

// init 把 16x16 的 SAD 换成 NEON 内核。
//
// init swaps the 16x16 SAD for the NEON kernel.
func init() {
	sadBlock16 = sadBlock16NEON
}

// sadBlock16NEON 把 16x16 绝对差之和交给 NEON 内核。
//
// sadBlock16NEON hands the 16x16 sum of absolute differences to the NEON
// kernel.
func sadBlock16NEON(pred, src *plane, x, y int) int {
	return sad16NEON(&pred.pix[pred.at(x, y)], &src.pix[src.at(x, y)], pred.stride, src.stride)
}

//go:noescape
func fdct4x4NEON(blk *[16]int32)

//go:noescape
func sad16NEON(ap, bp *byte, aStride, bStride int) int
