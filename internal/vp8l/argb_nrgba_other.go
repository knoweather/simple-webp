//go:build (!amd64 && !arm64 && !riscv64) || purego

package vp8l

// argbToNRGBASIMD 在没有专用内核的平台上（含 purego 构建）返回 false，
// 调用方走标量重排实现。
//
// argbToNRGBASIMD returns false on platforms without a dedicated kernel
// (including purego builds) so the caller runs the scalar reorder.
func argbToNRGBASIMD(dst []byte, pix []uint32, opaque bool) bool {
	return false
}
