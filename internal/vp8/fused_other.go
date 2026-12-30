//go:build !amd64 || purego

package vp8

// residualFdctQuantize4 在没有融合内核的平台上返回 ok=false，由调用方按残差、
// 正变换、量化三步走各自架构的内核或标量回退。
//
// residualFdctQuantize4 reports ok=false on platforms without the fused kernel
// so the caller runs the residual, the forward transform and the quantisation
// as three steps through the per-architecture kernels or the scalar fallback.
func residualFdctQuantize4(pred, src *plane, x, y int, out *[16]int32, dcQ, acQ *quantizer) (uint32, bool) {
	return 0, false
}
