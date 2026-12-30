//go:build riscv64 && !purego

#include "textflag.h"

// 4x4 逆 DCT 加像素的 RVV 实现，与 addIDCT4PlaneScalar 逐位一致。
//
// 系数的十六个 int16 符号扩展进一个 e32/m4 向量（lane 4r+c 为第 r 行第 c
// 列），两趟变换与正变换同一套布局：VSLIDEDOWN 取 x1..x3，结果用 VSLIDEUP
// 拼回 4x4 布局，两趟之间用 VRGATHERVV 转置。第二趟的输出是每个像素的增量，
// 先在 32 位通道里钳到 [-256, 255]（像素在 [0, 255]，超过这个范围的增量
// 无论大小都会钳到端点），窄化成 int16 后加上像素并钳到 [0, 255]，再窄化成
// 字节写回。
//
// RVV implementation of the 4x4 inverse DCT plus pixel add, bit-for-bit
// identical to addIDCT4PlaneScalar.
//
// The sixteen int16 coefficients sign-extend into one e32/m4 vector (lane 4r+c
// holds row r, column c) and both passes use the layout of the forward
// transform: VSLIDEDOWN gathers x1..x3, VSLIDEUP folds the results back, and
// VRGATHERVV transposes between the passes. The second pass yields the per
// pixel delta, which is clipped to [-256, 255] in 32 bit lanes first (pixels
// are in [0, 255], so any delta beyond that range clamps to an end point
// either way), narrowed to int16, added to the pixels and clamped to
// [0, 255], then narrowed to bytes and stored.

// func addIDCT4PlaneAsmRVV(coeff *int16, pix *byte, stride int)
TEXT ·addIDCT4PlaneAsmRVV(SB), NOSPLIT, $24-24
	MOV coeff+0(FP), X10
	MOV pix+8(FP), X11
	MOV stride+16(FP), X12
	VSETIVLI $16, E32, M4, TA, MA, X0
	VLE16V  (X10), V0
	VSEXTVF2 V0, V4 // 十六个 int32 系数 / sixteen int32 coefficients
	MOV $85627, X13 // C1
	MOV $35468, X14 // C2

	// ---- 第一趟 / first pass ----
	VSLIDEDOWNVI $4, V4, V8
	VSLIDEDOWNVI $8, V4, V12
	VSLIDEDOWNVI $12, V4, V16
	VADDVV V4, V12, V20  // a = x0 + x2
	VSUBVV V12, V4, V24  // b = x0 - x2
	VMULVX X14, V8, V28  // x1 * C2
	VSRAVI $16, V28, V28
	VMULVX X13, V16, V4  // x3 * C1
	VSRAVI $16, V4, V4
	VSUBVV V4, V28, V28  // c
	VMULVX X13, V8, V4   // x1 * C1
	VSRAVI $16, V4, V4
	VMULVX X14, V16, V8  // x3 * C2
	VSRAVI $16, V8, V8
	VADDVV V8, V4, V4    // dd
	VADDVV V4, V20, V8   // o0 = a + dd
	VADDVV V28, V24, V12 // o1 = b + c
	VSUBVV V28, V24, V24 // o2 = b - c
	VSUBVV V4, V20, V20  // o3 = a - dd

	MOV $·laneMaskRVV(SB), X15
	VLE32V (X15), V16
	VANDVV V16, V8, V8
	VANDVV V16, V12, V12
	VANDVV V16, V24, V24
	VANDVV V16, V20, V20
	VXORVV V0, V0, V0
	VSLIDEUPVI $4, V12, V0
	VADDVV V0, V8, V8
	VXORVV V0, V0, V0
	VSLIDEUPVI $8, V24, V0
	VADDVV V0, V8, V8
	VXORVV V0, V0, V0
	VSLIDEUPVI $12, V20, V0
	VADDVV V0, V8, V8

	MOV $·idxTransposeRVV(SB), X16
	VLE32V (X16), V4
	VRGATHERVV V4, V8, V12

	// ---- 第二趟：加 4 后蝶形，结果右移三位 / second pass ----
	MOV $4, X17
	VSLIDEDOWNVI $4, V12, V0
	VSLIDEDOWNVI $8, V12, V4
	VSLIDEDOWNVI $12, V12, V8
	VADDVV V12, V4, V16  // x0 + x2
	VADDVX X17, V16, V16 // a = x0 + x2 + 4
	VSUBVV V4, V12, V20  // b = x0 - x2
	VADDVX X17, V20, V20 // b = x0 - x2 + 4
	VMULVX X14, V0, V24  // x1 * C2
	VSRAVI $16, V24, V24
	VMULVX X13, V8, V28  // x3 * C1
	VSRAVI $16, V28, V28
	VSUBVV V28, V24, V24 // c
	VMULVX X13, V0, V28  // x1 * C1
	VSRAVI $16, V28, V28
	VMULVX X14, V8, V0   // x3 * C2
	VSRAVI $16, V0, V0
	VADDVV V0, V28, V28  // dd
	VADDVV V28, V16, V0  // a + dd
	VSRAVI $3, V0, V0
	VADDVV V24, V20, V4  // b + c
	VSRAVI $3, V4, V4
	VSUBVV V24, V20, V20 // b - c
	VSRAVI $3, V20, V20
	VSUBVV V28, V16, V16 // a - dd
	VSRAVI $3, V16, V16
	VLE32V (X15), V8
	VANDVV V8, V0, V0
	VANDVV V8, V4, V4
	VANDVV V8, V20, V20
	VANDVV V8, V16, V16
	VXORVV V12, V12, V12
	VSLIDEUPVI $4, V4, V12
	VADDVV V12, V0, V0
	VXORVV V12, V12, V12
	VSLIDEUPVI $8, V20, V12
	VADDVV V12, V0, V0
	VXORVV V12, V12, V12
	VSLIDEUPVI $12, V16, V12
	VADDVV V12, V0, V0

	// 第二趟的输出转置回行主序，增量钳到 [-256, 255] 后窄化成 int16。
	// Transpose the second pass output back to row-major order, clip the delta
	// to [-256, 255], then narrow to int16.
	VLE32V (X16), V24
	VRGATHERVV V24, V0, V4
	MOV $-256, X18
	MOV $255, X19
	VMAXVX X18, V4, V4
	VMINVX X19, V4, V4
	VSETIVLI $16, E16, M2, TA, MA, X0
	VNSRLWI $0, V4, V8

	// 4x4 像素字节搬进栈上的 16 字节缓冲，好按行连续载入。
	// Copy the 4x4 pixel bytes into a 16 byte stack buffer so they load as one
	// contiguous vector.
	ADD  $8, SP, X20
	MOV  X11, X22
	MOVWU 0(X22), X21
	MOVW  X21, 0(X20)
	ADD  X12, X22, X22
	MOVWU 0(X22), X21
	MOVW  X21, 4(X20)
	ADD  X12, X22, X22
	MOVWU 0(X22), X21
	MOVW  X21, 8(X20)
	ADD  X12, X22, X22
	MOVWU 0(X22), X21
	MOVW  X21, 12(X20)
	VLE8V (X20), V10
	VZEXTVF2 V10, V12
	VADDVV V12, V8, V8 // 像素 + 增量 / pixel plus delta
	MOV $0, X23
	VMAXVX X23, V8, V8
	VMINVX X19, V8, V8
	VSETIVLI $16, E8, M1, TA, MA, X0
	VNSRLWI $0, V8, V14
	VSE8V V14, (X20)

	// 写回 4x4 像素。
	// Store the 4x4 pixels back.
	MOV  X11, X22
	MOVWU 0(X20), X21
	MOVW  X21, 0(X22)
	ADD  X12, X22, X22
	MOVWU 4(X20), X21
	MOVW  X21, 0(X22)
	ADD  X12, X22, X22
	MOVWU 8(X20), X21
	MOVW  X21, 0(X22)
	ADD  X12, X22, X22
	MOVWU 12(X20), X21
	MOVW  X21, 0(X22)
	RET
