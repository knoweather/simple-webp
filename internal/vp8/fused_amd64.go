//go:build amd64 && !purego

package vp8

// residualFdctQuantize4 在支持 AVX2 且未强制标量时用一次内核调用完成一个
// 4x4 块的残差、正变换与量化，结果写进 out 并返回十六位非零位图，与依次调用
// residualBlock、fdct4x4 与 quantize16（再单独量化 DC）逐值一致。其余情况返回
// ok=false，由调用方走三步回退。
//
// residualFdctQuantize4 runs the residual, the forward transform and the
// quantisation of one 4x4 block in a single kernel call when AVX2 is
// available and scalar mode is not forced. It writes the levels into out and
// returns the sixteen bit nonzero bitmap, matching residualBlock, fdct4x4 and
// quantize16 (plus the separate DC quantisation) value for value. Otherwise it
// reports ok=false and the caller falls back to the three steps.
func residualFdctQuantize4(pred, src *plane, x, y int, out *[16]int32, dcQ, acQ *quantizer) (uint32, bool) {
	if !useAVX2 || forceScalar {
		return 0, false
	}
	mask := residualFdctQuantize4AVX2(&pred.pix[pred.at(x, y)], &src.pix[src.at(x, y)],
		pred.stride, src.stride, out, dcQ, acQ)
	return mask, true
}

// residualFdctQuantize4AVX2 是融合内核，实现在 fused_amd64.s。
//
// residualFdctQuantize4AVX2 is the fused kernel; the implementation lives in
// fused_amd64.s.
//
//go:noescape
func residualFdctQuantize4AVX2(predPtr, srcPtr *byte, predStride, srcStride int, out *[16]int32, dcQ, acQ *quantizer) uint32
