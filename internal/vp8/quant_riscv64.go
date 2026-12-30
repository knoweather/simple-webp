//go:build riscv64 && !purego

package vp8

// quantize16 在有 RVV 且未强制标量时走向量内核，否则走标量循环。
//
// quantize16 uses the vector kernel when RVV is available and scalar mode is
// not forced, and the scalar loop otherwise.
func quantize16(blk *[16]int32, out *[16]int32, ac *quantizer) uint32 {
	if useRVV && !forceScalar {
		return quantize16RVV(blk, out, ac)
	}
	return quantize16Scalar(blk, out, ac)
}

// quantize16RVV 是十六系数量化的 RVV 内核，与 quantize16Scalar 逐值一致。
//
// quantize16RVV is the RVV kernel that quantizes sixteen coefficients; it
// matches quantize16Scalar value for value.
//
//go:noescape
func quantize16RVV(blk *[16]int32, out *[16]int32, ac *quantizer) uint32
