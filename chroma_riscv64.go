//go:build riscv64 && !purego

package simple_webp

// riscv64 的色度上采样向量内核，有 RVV 时启用，否则回退标量。
//
// RISC-V chroma upsampling vector kernel, used when RVV is present and
// falling back to scalar otherwise.

// upsampleChromaRow 在有 RVV 时走向量内核，否则整行走标量。
//
// upsampleChromaRow uses the vector kernel when RVV is available and keeps the
// whole row scalar otherwise.
func upsampleChromaRow(dst []byte, centerRow, vertRow []byte, cw, w int) {
	var k chromaKernel
	if useRVV {
		k = chromaRowRVV
	}
	upsampleChromaRowWithKernel(dst, centerRow, vertRow, cw, w, k)
}

//go:noescape
func chromaRowRVV(dst, centerRow, vertRow *byte, n int)
