//go:build amd64 && !purego

package simple_webp

import "image"

// ycbcrAVX2Group 是内核算一次处理的像素数：两行各一组八个像素。
// ycbcrAVX2Group is the number of pixels per group the kernel handles: eight
// pixels on each of two rows.
const ycbcrAVX2Group = 8

// ycbcr420TryAVX2 在有 AVX2 且宽高满足内核条件时用 AVX2 内核完成两行一组的
// NRGBA→YCbCr 4:2:0 转换；剩余列与奇数底行仍走标量逐块路径。不适用的图像
// 返回 false，由调用方整幅走标量。
//
// ycbcr420TryAVX2 converts NRGBA to YCbCr 4:2:0 two rows at a time with the
// AVX2 kernel when AVX2 is available and the image fits; the remaining columns
// and an odd bottom row still use the scalar block path. Unsupported images
// return false so the caller runs the whole image scalar.
func ycbcr420TryAVX2(src *image.NRGBA, dst *image.YCbCr, w, h int) bool {
	if !useAVX2 || w < ycbcrAVX2Group || h < 2 {
		return false
	}
	w8 := w &^ (ycbcrAVX2Group - 1)
	pairs := w8 / ycbcrAVX2Group
	pix := src.Pix
	stride := src.Stride
	for y := 0; y+1 < h; y += 2 {
		rgbToYCbCr420StripAVX2(&pix[y*stride], stride,
			&dst.Y[y*dst.YStride], &dst.Y[(y+1)*dst.YStride],
			&dst.Cb[(y/2)*dst.CStride], &dst.Cr[(y/2)*dst.CStride], pairs)
		if w8 < w {
			ycbcr420ScalarRowPair(src, dst, w8, w, y)
		}
	}
	if h&1 != 0 {
		ycbcr420ScalarRowPair(src, dst, 0, w, h-1)
	}
	return true
}

// rgbToYCbCr420StripAVX2 是两行 8 像素一组的 AVX2 转换内核，实现见
// ycbcr_amd64.s。
//
// rgbToYCbCr420StripAVX2 is the AVX2 kernel converting eight pixels on each of
// two rows; the implementation lives in ycbcr_amd64.s.
//
//go:noescape
func rgbToYCbCr420StripAVX2(src *byte, srcStride int, yTop, yBot, cb, cr *byte, pairs int)
