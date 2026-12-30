//go:build amd64 && !purego

package vp8

// init 在支持 AVX2 的机器上把 4x4 块的 SAD、SSE 与残差三个内核换成汇编。
// 探测只在包初始化时做一次，热路径上不再判断。
//
// init swaps the 4x4 SAD, SSE and residual kernels for the assembly versions on
// machines that support AVX2. The probe runs once at package initialisation.
func init() {
	if useAVX2 {
		sadBlock4Kernel = sadBlock4AVX2
		ssePlaneKernel = ssePlaneAVX2
	}
}

// sadBlock4AVX2 把 4x4 绝对差之和交给汇编内核。
//
// sadBlock4AVX2 hands the 4x4 sum of absolute differences to the assembly
// kernel.
func sadBlock4AVX2(pred, src *plane, x, y int) int {
	return sad4AVX2(&pred.pix[pred.at(x, y)], &src.pix[src.at(x, y)], pred.stride, src.stride)
}

// ssePlaneAVX2 按块边长选择汇编内核：4 与 8 走 128 位，16 走 256 位。
//
// ssePlaneAVX2 picks the assembly kernel by block edge: 4 and 8 use 128-bit
// vectors and 16 uses 256-bit vectors.
func ssePlaneAVX2(a, b *plane, x, y, n int) int {
	ap, bp := &a.pix[a.at(x, y)], &b.pix[b.at(x, y)]
	switch n {
	case 4:
		return sse4AVX2(ap, bp, a.stride, b.stride)
	case 8:
		return sse8AVX2(ap, bp, a.stride, b.stride)
	case 16:
		return sse16AVX2(ap, bp, a.stride, b.stride)
	}
	return ssePlaneScalar(a, b, x, y, n)
}

// residualBlock 在支持 AVX2 且未强制标量时走汇编内核，否则走标量。
// forceScalar 让测试能在同一份二进制里切换两种实现，验证码流逐字节一致。
//
// residualBlock uses the assembly kernel when AVX2 is available and scalar
// mode is not forced, and the scalar version otherwise. forceScalar lets tests
// switch implementations in one binary and verify the streams are identical.
func residualBlock(pred, src *plane, x, y int, out *[16]int32) {
	if useAVX2 && !forceScalar {
		residual4AVX2(&pred.pix[pred.at(x, y)], &src.pix[src.at(x, y)], pred.stride, src.stride, out)
		return
	}
	residualBlockScalar(pred, src, x, y, out)
}

//go:noescape
func sad4AVX2(ap, bp *byte, aStride, bStride int) int

//go:noescape
func sse4AVX2(ap, bp *byte, aStride, bStride int) int

//go:noescape
func sse8AVX2(ap, bp *byte, aStride, bStride int) int

//go:noescape
func sse16AVX2(ap, bp *byte, aStride, bStride int) int

//go:noescape
func residual4AVX2(predPtr, srcPtr *byte, predStride, srcStride int, out *[16]int32)
