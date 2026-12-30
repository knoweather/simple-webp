//go:build (!arm64 && !riscv64) || purego

package vp8l

// inverseColorSIMD 在这些平台（含 purego 构建）没有专用内核，调用方走标量
// 颜色逆变换。
//
// inverseColorSIMD has no dedicated kernel on these platforms (including purego
// builds), so the caller runs the scalar inverse colour transform.
func inverseColorSIMD(pix []uint32, width, height, bits int, data []uint32) bool {
	return false
}
