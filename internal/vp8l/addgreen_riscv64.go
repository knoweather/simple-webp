//go:build riscv64 && !purego

package vp8l

// addGreenSIMD 在有 RVV 的 RISC-V 机器上做减绿逆变换：每次处理 4 个像素
// （e32/m1），尾部不足 4 个像素走标量。
//
// addGreenSIMD applies the inverse subtract green transform on RISC-V machines
// with RVV, four pixels per iteration (e32/m1); the tail under four pixels stays
// scalar.
func addGreenSIMD(pix []uint32) bool {
	if !useRVV {
		return false
	}
	chunks := len(pix) >> 2
	if chunks == 0 {
		return false
	}
	addGreenSliceAsmRVV(&pix[0], chunks)
	for i := chunks << 2; i < len(pix); i++ {
		pix[i] = addGreen(pix[i])
	}
	return true
}

// addGreenSliceAsmRVV 是四像素一组的 RVV 内核，实现在 addgreen_riscv64.s。
//
// addGreenSliceAsmRVV is the four-pixel RVV kernel in addgreen_riscv64.s.
//
//go:noescape
func addGreenSliceAsmRVV(pix *uint32, chunks int)
