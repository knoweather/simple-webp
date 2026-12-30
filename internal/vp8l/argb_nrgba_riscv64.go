//go:build riscv64 && !purego

package vp8l

// argbToNRGBASIMD 在有 RVV 的 RISC-V 机器上按 4 个像素一组走重排内核，
// 尾部走标量参考实现；opaque 非零时同时把 alpha 写成 255。
//
// argbToNRGBASIMD reorders four pixels at a time with RVV on RISC-V machines,
// finishing the tail with the scalar reference; a non-zero opaque forces
// alpha to 255.
func argbToNRGBASIMD(dst []byte, pix []uint32, opaque bool) bool {
	if !useRVV {
		return false
	}
	chunks := len(pix) >> 2
	if chunks == 0 {
		return false
	}
	o := 0
	if opaque {
		o = 1
	}
	argbToNRGBASmRVV(&pix[0], &dst[0], chunks, o)
	done := chunks << 2
	if done < len(pix) {
		argbToNRGBAScalar(dst[done*4:], pix[done:], opaque)
	}
	return true
}

// argbToNRGBASmRVV 是四像素一组的 RVV 重排内核，实现在 argb_nrgba_riscv64.s。
//
// argbToNRGBASmRVV is the four-pixel RVV reorder kernel in argb_nrgba_riscv64.s.
//
//go:noescape
func argbToNRGBASmRVV(pix *uint32, dst *byte, chunks, opaque int)
