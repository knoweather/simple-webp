//go:build arm64 && !purego

package vp8

// init 把 4x4 逆变换换成 NEON 内核，结果与 addIDCT4PlaneScalar 逐位一致。
//
// init swaps in the NEON kernel for the 4x4 inverse transform, bit-for-bit
// identical to addIDCT4PlaneScalar.
func init() {
	idct4x4Kernel = addIDCT4PlaneNEON
}

// addIDCT4PlaneNEON 把 4x4 逆变换交给 NEON 内核。
//
// addIDCT4PlaneNEON hands the 4x4 inverse transform to the NEON kernel.
func addIDCT4PlaneNEON(coeff []int16, pix []byte, stride int) {
	addIDCT4PlaneAsmNEON(&coeff[0], &pix[0], stride)
}

//go:noescape
func addIDCT4PlaneAsmNEON(coeff *int16, pix *byte, stride int)
