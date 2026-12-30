//go:build amd64 && !purego

package vp8l

// predictMode11RowAsm 是预测器模式 11（Select）一整段像素的汇编内核，实现在
// predict_mode11_amd64.s。row[xStart-1] 必须是已重建好的左邻像素。
//
// predictMode11RowAsm is the assembly kernel for one run of predictor mode 11
// (Select) pixels, implemented in predict_mode11_amd64.s. row[xStart-1] must
// already hold the reconstructed left neighbour.
//
//go:noescape
func predictMode11RowAsm(row, prev *uint32, n int)

// forceScalarMode11 让测试在同一份二进制里切回模式 11 的标量实现对照。
// forceScalarMode11 lets tests switch back to the scalar mode 11 implementation
// inside one binary for comparison.
var forceScalarMode11 bool

// predictMode11Row 重建 row[xStart:xEnd]：支持 AVX2 且未强制标量时走汇编，
// 否则走标量参考实现。两者逐像素一致。
//
// predictMode11Row reconstructs row[xStart:xEnd]: it uses the assembly kernel
// when AVX2 is available and scalar mode is not forced, and the scalar
// reference otherwise. The two agree pixel for pixel.
func predictMode11Row(row, prev []uint32, xStart, xEnd int) {
	if useAVX2 && !forceScalarMode11 {
		predictMode11RowAsm(&row[xStart], &prev[xStart], xEnd-xStart)
		return
	}
	predictMode11RowScalar(row, prev, xStart, xEnd)
}
