//go:build (!amd64 && !arm64 && !riscv64) || purego

package vp8

// quantize16 在没有专用内核的平台上（含 purego 构建）直接走标量循环。
//
// quantize16 falls back to the scalar loop on platforms without a dedicated
// kernel (including purego builds).
func quantize16(blk *[16]int32, out *[16]int32, ac *quantizer) uint32 {
	return quantize16Scalar(blk, out, ac)
}
