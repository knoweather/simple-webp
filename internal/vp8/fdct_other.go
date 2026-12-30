//go:build (!amd64 && !arm64 && !riscv64) || purego

package vp8

// fdct4x4 在没有专用内核的平台上（含 purego 构建）直接走标量版本。
//
// fdct4x4 falls back to the scalar version on platforms without a dedicated
// kernel (including purego builds).
func fdct4x4(blk *[16]int32) {
	fdct4x4Scalar(blk)
}
