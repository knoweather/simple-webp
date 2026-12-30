//go:build (!amd64 && !arm64 && !riscv64) || purego

package vp8

// filter246SIMD 在没有专用内核的平台上（含 purego 构建）恒返回 false，
// 调用方直接走标量实现。
//
// filter246SIMD always returns false on platforms without a dedicated kernel
// (including purego builds), so the caller runs the scalar implementation.
func filter246SIMD(p *plane, n, level, ilevel, hlevel, index, iStep, jStep int, fourNotSix bool) bool {
	return false
}
