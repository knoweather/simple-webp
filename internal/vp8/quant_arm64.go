//go:build arm64 && !purego

package vp8

// quantize16 在 arm64 上走 NEON 内核，测试可以用 forceScalar 切回标量对照。
// NEON 是 ARMv8-A 的基线，不需要运行时探测。
//
// quantize16 uses the NEON kernel on arm64; tests can switch back to the
// scalar reference with forceScalar. NEON is part of the ARMv8-A baseline, so
// no runtime probe is needed.
func quantize16(blk *[16]int32, out *[16]int32, ac *quantizer) uint32 {
	if !forceScalar {
		return quantize16NEON(blk, out, ac)
	}
	return quantize16Scalar(blk, out, ac)
}

// quantize16NEON 是十六系数量化的 NEON 内核，与 quantize16Scalar 逐值一致，
// 返回十六位非零位图。
//
// quantize16NEON is the NEON kernel that quantizes sixteen coefficients; it
// matches quantize16Scalar value for value and returns the sixteen bit nonzero
// bitmap.
//
//go:noescape
func quantize16NEON(blk *[16]int32, out *[16]int32, ac *quantizer) uint32
