//go:build amd64 && !purego

package vp8l

// addGreenSliceAsm 是减绿逆变换的 AVX2 内核，实现在 addgreen_amd64.s；
// chunks 是 8 像素一组的组数。
//
// addGreenSliceAsm is the AVX2 kernel of the inverse subtract green
// transform, implemented in addgreen_amd64.s; chunks is the number of 8 pixel
// groups.
//
//go:noescape
func addGreenSliceAsm(pix *uint32, chunks int)

// forceScalarAddGreen 让测试在同一份二进制里切回标量减绿逆变换对照。
// forceScalarAddGreen lets tests switch back to the scalar subtract green
// transform inside one binary for comparison.
var forceScalarAddGreen bool

// addGreenSIMD 在支持 AVX2 且未强制标量时按 8 像素一组走汇编内核，不足一组的
// 尾部像素走标量公式，返回 true 表示已处理完毕。
//
// addGreenSIMD runs the assembly kernel eight pixels at a time when AVX2 is
// available and scalar mode is not forced, finishing the tail with the scalar
// formula, and reports true when it handled the call.
func addGreenSIMD(pix []uint32) bool {
	if !useAVX2 || forceScalarAddGreen {
		return false
	}
	chunks := len(pix) >> 3
	if chunks == 0 {
		return false
	}
	addGreenSliceAsm(&pix[0], chunks)
	for i := chunks << 3; i < len(pix); i++ {
		pix[i] = addGreen(pix[i])
	}
	return true
}
