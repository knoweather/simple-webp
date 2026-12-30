//go:build riscv64 && !purego

package simple_webp

// riscv64 的向量（RVV 1.0）内核：有 V 扩展时用向量路径，否则由
// yuvRowWithKernel 的 nil kernel 回退到标量参考实现。
//
// RISC-V vector (RVV 1.0) kernels: the vector path is used when the V
// extension is present; otherwise a nil kernel makes yuvRowWithKernel fall
// back to the scalar reference.

var useRVV = cpuHasRVV()

// yuvRowToNRGBA 在有 RVV 时走向量内核，否则整行走标量。
//
// yuvRowToNRGBA uses the vector kernel when RVV is available and keeps the
// whole row scalar otherwise.
func yuvRowToNRGBA(dst, yRow, uRow, vRow []byte) {
	var k yuvKernel
	if useRVV {
		k = yuvRowRVV
	}
	yuvRowWithKernel(dst, yRow, uRow, vRow, k)
}

// yuvRowRVV 是 RVV 内核，n 必须是 8 的倍数。
//
// yuvRowRVV is the RVV kernel; n must be a multiple of eight.
//
//go:noescape
func yuvRowRVV(dst, yRow, uRow, vRow *byte, n int)
