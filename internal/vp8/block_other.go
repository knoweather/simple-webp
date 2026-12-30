//go:build (!amd64 && !arm64 && !riscv64) || purego

package vp8

// residualBlock 在没有专用内核的平台上（含 purego 构建）走标量实现。
//
// residualBlock falls back to the scalar implementation on platforms without a
// dedicated kernel (including purego builds).
func residualBlock(pred, src *plane, x, y int, out *[16]int32) {
	residualBlockScalar(pred, src, x, y, out)
}
