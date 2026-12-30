//go:build arm64 && !purego

package simple_webp

// arm64 的 NEON 内核。NEON 是 ARMv8-A 的基线，不需要运行时探测。
//
// NEON kernels for arm64. NEON is part of the ARMv8-A baseline, so no runtime
// probe is needed.

// yuvRowToNRGBA 在 arm64 上走 NEON 内核，8 像素一组。
//
// yuvRowToNRGBA uses the NEON kernel on arm64, eight pixels per iteration.
func yuvRowToNRGBA(dst, yRow, uRow, vRow []byte) {
	yuvRowWithKernel(dst, yRow, uRow, vRow, yuvRowNEON)
}

// yuvRowNEON 是 8 像素一组的 NEON 内核，n 必须是 8 的倍数。
//
// yuvRowNEON is the NEON kernel, eight pixels per iteration; n must be a
// multiple of eight.
//
//go:noescape
func yuvRowNEON(dst, yRow, uRow, vRow *byte, n int)
