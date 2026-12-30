//go:build (!amd64 && !arm64 && !riscv64) || purego

package vp8l

// addGreenSIMD 在没有专用内核的平台上（含 purego 构建）返回 false，调用方走
// 标量循环。
//
// addGreenSIMD returns false on platforms without a dedicated kernel (including
// purego builds), so the caller runs the scalar loop.
func addGreenSIMD(pix []uint32) bool {
	return false
}
