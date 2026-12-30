//go:build !amd64 || purego

package vp8l

// predictMode11Row 在没有专用内核的平台上（含 purego 构建）走标量参考实现。
//
// predictMode11Row runs the scalar reference implementation on platforms
// without a dedicated kernel (including purego builds).
func predictMode11Row(row, prev []uint32, xStart, xEnd int) {
	predictMode11RowScalar(row, prev, xStart, xEnd)
}
