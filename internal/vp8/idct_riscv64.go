//go:build riscv64 && !purego

package vp8

// init 在有 RVV 的机器上把 4x4 逆变换换成向量内核，结果与
// addIDCT4PlaneScalar 逐位一致。
//
// init swaps in the vector kernel for the 4x4 inverse transform on machines
// with RVV, bit-for-bit identical to addIDCT4PlaneScalar.
func init() {
	if useRVV {
		idct4x4Kernel = addIDCT4PlaneRVV
	}
}

// addIDCT4PlaneRVV 把 4x4 逆变换交给向量内核。
//
// addIDCT4PlaneRVV hands the 4x4 inverse transform to the vector kernel.
func addIDCT4PlaneRVV(coeff []int16, pix []byte, stride int) {
	addIDCT4PlaneAsmRVV(&coeff[0], &pix[0], stride)
}

//go:noescape
func addIDCT4PlaneAsmRVV(coeff *int16, pix *byte, stride int)
