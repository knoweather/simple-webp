//go:build amd64 && !purego

package vp8

// quantize16 在支持 AVX2 且未强制标量时走汇编内核，否则走标量循环。
//
// quantize16 uses the assembly kernel when AVX2 is available and scalar mode
// is not forced, and the scalar loop otherwise.
func quantize16(blk *[16]int32, out *[16]int32, ac *quantizer) uint32 {
	if useAVX2 && !forceScalar {
		return quantize16AVX2(blk, out, ac)
	}
	return quantize16Scalar(blk, out, ac)
}

//go:noescape
func quantize16AVX2(blk *[16]int32, out *[16]int32, ac *quantizer) uint32
