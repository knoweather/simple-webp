//go:build arm64 && !purego

package vp8l

// argbToNRGBASIMD 在 ARM64 上按 4 个像素一组走 NEON 重排，尾部走标量参考
// 实现；opaque 非零时同时把 alpha 写成 255。
//
// argbToNRGBASIMD reorders four pixels at a time with NEON on ARM64, finishing
// the tail with the scalar reference; a non-zero opaque forces alpha to 255.
func argbToNRGBASIMD(dst []byte, pix []uint32, opaque bool) bool {
	chunks := len(pix) >> 2
	if chunks == 0 {
		return false
	}
	o := 0
	if opaque {
		o = 1
	}
	argbToNRGBASmNEON(&pix[0], &dst[0], chunks, o)
	done := chunks << 2
	if done < len(pix) {
		argbToNRGBAScalar(dst[done*4:], pix[done:], opaque)
	}
	return true
}

// argbToNRGBASmNEON 是四像素一组的 NEON 重排内核，实现在 argb_nrgba_arm64.s。
//
// argbToNRGBASmNEON is the four-pixel NEON reorder kernel in argb_nrgba_arm64.s.
//
//go:noescape
func argbToNRGBASmNEON(pix *uint32, dst *byte, chunks, opaque int)
