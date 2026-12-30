//go:build !amd64 || purego

package simple_webp

import "image"

// ycbcr420TryAVX2 在没有 AVX2 内核的构建里直接返回 false，由调用方整幅走
// 标量路径。
//
// ycbcr420TryAVX2 returns false in builds without the AVX2 kernel so the
// caller runs the whole image scalar.
func ycbcr420TryAVX2(src *image.NRGBA, dst *image.YCbCr, w, h int) bool {
	return false
}
