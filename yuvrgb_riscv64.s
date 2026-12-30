//go:build riscv64 && !purego

#include "textflag.h"

// YUV→NRGBA 的 RVV 内核：每次处理 vl 个像素（e32/m1），结果与 yuvRowScalar
// 逐位一致。字节零扩展成 32 位通道后乘系数、移位、钳制，再合成
// R | G<<8 | B<<16 | 0xff<<24 写回。
//
// RVV implementation of YUV to NRGBA: vl pixels per iteration (e32/m1),
// bit-for-bit identical to yuvRowScalar. Bytes widen to 32-bit lanes, take the
// fixed-point coefficients and shifts, clamp, then assemble
// R | G<<8 | B<<16 | 0xff<<24 and store.
//
// func yuvRowRVV(dst, yRow, uRow, vRow *byte, n int)
TEXT ·yuvRowRVV(SB), NOSPLIT, $0-40
	MOV dst+0(FP), X10
	MOV yRow+8(FP), X11
	MOV uRow+16(FP), X12
	MOV vRow+24(FP), X13
	MOV n+32(FP), X14
	BEQZ X14, done

	MOV $19077, X15 // Y
	MOV $26149, X16 // Vr
	MOV $6419, X17  // Ug
	MOV $13320, X18 // Vg
	MOV $33050, X19 // Ub
	MOV $14234, X20
	MOV $8708, X21
	MOV $17685, X22
	MOV $0, X23
	MOV $255, X24
	MOV $255, X25
	SLLI $24, X25, X25 // 0xff000000

loop:
	VSETVLI X14, E32, M1, TA, MA, X28 // vl
	VLE8V  (X11), V8
	VLE8V  (X12), V9
	VLE8V  (X13), V10
	VZEXTVF4 V8, V11
	VZEXTVF4 V9, V12
	VZEXTVF4 V10, V13

	VMULVX X15, V11, V14
	VSRLVI $8, V14, V14

	VMULVX X16, V13, V15
	VSRLVI $8, V15, V15
	VADDVV V15, V14, V15
	VSUBVX X20, V15, V15
	VSRAVI $6, V15, V15
	VMAXVX X23, V15, V15
	VMINVX X24, V15, V15

	VMULVX X17, V12, V16
	VSRLVI $8, V16, V16
	VSUBVV V16, V14, V16
	VMULVX X18, V13, V17
	VSRLVI $8, V17, V17
	VSUBVV V17, V16, V16
	VADDVX X21, V16, V16
	VSRAVI $6, V16, V16
	VMAXVX X23, V16, V16
	VMINVX X24, V16, V16

	VMULVX X19, V12, V17
	VSRLVI $8, V17, V17
	VADDVV V17, V14, V17
	VSUBVX X22, V17, V17
	VSRAVI $6, V17, V17
	VMAXVX X23, V17, V17
	VMINVX X24, V17, V17

	VSLLVI $8, V16, V16
	VSLLVI $16, V17, V17
	VORVV  V16, V15, V15
	VORVV  V17, V15, V15
	VORVX  X25, V15, V15
	VSE32V V15, (X10)

	SLLI $2, X28, X26
	ADD  X26, X10, X10
	ADD  X28, X11, X11
	ADD  X28, X12, X12
	ADD  X28, X13, X13
	SUB  X28, X14, X14
	BNEZ X14, loop

done:
	RET
