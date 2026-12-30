//go:build arm64 && !purego

package vp8l

// addGreenSIMD 在 ARM64 上用 NEON 做减绿逆变换：每次处理 4 个像素（16 字节），
// 与 addGreen 逐位一致，尾部不足 4 个像素走标量。
//
// addGreenSIMD applies the inverse subtract green transform with NEON on ARM64,
// four pixels (16 bytes) per iteration, bit-for-bit identical to addGreen; the
// tail under four pixels stays scalar.
func addGreenSIMD(pix []uint32) bool {
	chunks := len(pix) >> 2
	if chunks == 0 {
		return false
	}
	addGreenSliceAsmNEON(&pix[0], chunks)
	for i := chunks << 2; i < len(pix); i++ {
		pix[i] = addGreen(pix[i])
	}
	return true
}

// addGreenSliceAsmNEON 是四像素一组的 NEON 内核，实现在 addgreen_arm64.s。
//
// addGreenSliceAsmNEON is the four-pixel NEON kernel in addgreen_arm64.s.
//
//go:noescape
func addGreenSliceAsmNEON(pix *uint32, chunks int)
