//go:build (!amd64 && !arm64 && !riscv64) || purego

package vp8l

// predictorBlockFast 在没有专用内核的平台上直接返回 ok=false，由调用方
// 走标量实现。
//
// predictorBlockFast returns ok=false on platforms without a dedicated kernel
// so the caller runs the scalar implementation.
func predictorBlockFast(pix []uint32, width, x0, x1, y0, y1 int) (c0, c1, c2, c7, c11, c12, c13 int, ok bool) {
	return 0, 0, 0, 0, 0, 0, 0, false
}

// predictorResidualFast 在没有专用内核的平台上返回 false，由调用方走标量
// 实现。
//
// predictorResidualFast returns false on platforms without a dedicated kernel
// so the caller runs the scalar implementation.
func predictorResidualFast(mode int, dst, src *uint32, strideBytes, rows int) bool {
	return false
}
