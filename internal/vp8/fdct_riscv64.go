//go:build riscv64 && !purego

package vp8

// forceScalar 强制走标量内核，仅供测试使用。
//
// forceScalar forces the scalar kernels; tests only.
var forceScalar bool

// fdct4x4 在有 RVV 且未强制标量时走向量内核，否则走标量版本。两者逐位一致。
//
// fdct4x4 uses the vector kernel where RVV is available and scalar mode is not
// forced, and the scalar version otherwise. The two agree bit for bit.
func fdct4x4(blk *[16]int32) {
	if useRVV && !forceScalar {
		fdct4x4RVV(blk)
		return
	}
	fdct4x4Scalar(blk)
}

// init 在有 RVV 的机器上把 16x16 的 SAD 换成向量内核。
//
// init swaps in the vector kernel for the 16x16 SAD on machines with RVV.
func init() {
	if useRVV {
		sadBlock16 = sadBlock16RVV
	}
}

// sadBlock16RVV 把 16x16 块的绝对差之和交给向量内核。
//
// sadBlock16RVV hands the 16x16 sum of absolute differences to the vector
// kernel.
func sadBlock16RVV(pred, src *plane, x, y int) int {
	return sad16RVV(&pred.pix[pred.at(x, y)], &src.pix[src.at(x, y)], pred.stride, src.stride)
}

//go:noescape
func fdct4x4RVV(blk *[16]int32)

//go:noescape
func sad16RVV(ap, bp *byte, aStride, bStride int) int
