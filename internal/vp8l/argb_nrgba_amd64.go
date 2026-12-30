//go:build amd64 && !purego

package vp8l

// argbToNRGBAAsm 是 ARGB→NRGBA 重排（可同时把 alpha 置为 255）的 AVX2 内核，
// 实现在 argb_nrgba_amd64.s；chunks 是 8 像素一组的组数。
//
// argbToNRGBAAsm is the AVX2 kernel for the ARGB to NRGBA reorder (optionally
// forcing alpha to 255), implemented in argb_nrgba_amd64.s; chunks is the
// number of 8 pixel groups.
//
//go:noescape
func argbToNRGBAAsm(pix *uint32, dst *byte, chunks, opaque int)

// forceScalarARGB 让测试在同一份二进制里切回标量重排实现对照。
// forceScalarARGB lets tests switch back to the scalar reorder implementation
// inside one binary for comparison.
var forceScalarARGB bool

// argbToNRGBASIMD 在支持 AVX2 且未强制标量时按 8 像素一组走汇编内核，尾部像素
// 走标量参考实现，返回 true 表示已处理完毕。
//
// argbToNRGBASIMD runs the assembly kernel eight pixels at a time when AVX2 is
// available and scalar mode is not forced, finishing the tail with the scalar
// reference, and reports true when it handled the call.
func argbToNRGBASIMD(dst []byte, pix []uint32, opaque bool) bool {
	if !useAVX2 || forceScalarARGB {
		return false
	}
	chunks := len(pix) >> 3
	if chunks == 0 {
		return false
	}
	o := 0
	if opaque {
		o = 1
	}
	argbToNRGBAAsm(&pix[0], &dst[0], chunks, o)
	done := chunks << 3
	if done < len(pix) {
		argbToNRGBAScalar(dst[done*4:], pix[done:], opaque)
	}
	return true
}
