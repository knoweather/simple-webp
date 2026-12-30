//go:build (!arm64 && !riscv64) || purego

package vp8l

// predictorRowSIMD 在这些平台（含 purego 构建）没有专用行内核，调用方走
// 标量循环。
//
// predictorRowSIMD has no dedicated row kernel on these platforms (including
// purego builds), so the caller runs the scalar loop.
func predictorRowSIMD(mode int, row, prev []uint32, xStart, xEnd int) bool {
	return false
}
