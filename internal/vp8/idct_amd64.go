//go:build amd64 && !purego

package vp8

// init 在支持 AVX2 的机器上把 4x4 逆变换换成汇编内核。与 fdct4x4 一样，
// 特性只在包初始化时探测一次，热路径上不重复判断。
//
// init swaps in the assembly kernel for the 4x4 inverse transform on machines
// that support AVX2. As with fdct4x4 the feature is probed once at package
// initialisation and never re-tested on the hot path.
func init() {
	if useAVX2 {
		idct4x4Kernel = addIDCT4PlaneAVX2
	}
}

// addIDCT4PlaneAVX2 把 4x4 逆变换交给汇编内核，结果与 addIDCT4PlaneScalar
// 逐位一致。
//
// addIDCT4PlaneAVX2 hands the 4x4 inverse transform to the assembly kernel,
// bit-for-bit identical to addIDCT4PlaneScalar.
func addIDCT4PlaneAVX2(coeff []int16, pix []byte, stride int) {
	addIDCT4PlaneAsm(&coeff[0], &pix[0], stride)
}

// addIDCT4PlaneAsm 是 4x4 逆变换的 AVX2 内核，实现在 idct_amd64.s。
//
// addIDCT4PlaneAsm is the AVX2 kernel of the 4x4 inverse transform, implemented
// in idct_amd64.s.
//
//go:noescape
func addIDCT4PlaneAsm(coeff *int16, pix *byte, stride int)
