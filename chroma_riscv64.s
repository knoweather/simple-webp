//go:build riscv64 && !purego

#include "textflag.h"

// 色度上采样的 RVV 内核：每次处理 vl 个色度样本（e16/m1），产出
// e0 o0 e1 o1 ... 的 16 位字，与 upsampleChromaRowScalar 逐位一致。
//
// RVV chroma upsampling: vl chroma samples per iteration (e16/m1), producing
// 16-bit words e0 o0 e1 o1 ..., bit-for-bit identical to
// upsampleChromaRowScalar.
//
// func chromaRowRVV(dst, centerRow, vertRow *byte, n int)
TEXT ·chromaRowRVV(SB), NOSPLIT, $0-32
	MOV dst+0(FP), X10
	MOV centerRow+8(FP), X11
	MOV vertRow+16(FP), X12
	MOV n+24(FP), X13

	MOV $9, X14
	MOV $3, X15
	MOV $8, X16

loop:
	VSETVLI X13, E16, M1, TA, MA, X17 // vl
	VLE8V  (X11), V8
	VZEXTVF2 V8, V12 // c[j]
	VLE8V  (X12), V9
	VZEXTVF2 V9, V13 // v[j]

	VMULVX X14, V12, V16 // 9c
	VMULVX X15, V13, V17 // 3v
	VADDVV V17, V16, V16 // t = 9c + 3v

	SUB    $1, X11, X18
	SUB    $1, X12, X19
	VLE8V  (X18), V10
	VZEXTVF2 V10, V18 // c[j-1]
	VLE8V  (X19), V11
	VZEXTVF2 V11, V19 // v[j-1]
	VMULVX X15, V18, V18
	VADDVV V18, V16, V20
	VADDVV V19, V20, V20
	VADDVX X16, V20, V20
	VSRLVI $4, V20, V20 // 偶像素 / even

	ADD    $1, X11, X18
	ADD    $1, X12, X19
	VLE8V  (X18), V10
	VZEXTVF2 V10, V21 // c[j+1]
	VLE8V  (X19), V11
	VZEXTVF2 V11, V22 // v[j+1]
	VMULVX X15, V21, V21
	VADDVV V21, V16, V23
	VADDVV V22, V23, V23
	VADDVX X16, V23, V23
	VSRLVI $4, V23, V23 // 奇像素 / odd

	VSLLVI $8, V23, V23
	VORVV  V20, V23, V23
	VSE16V V23, (X10)

	SLLI $1, X17, X18
	ADD  X18, X10, X10
	ADD  X17, X11, X11
	ADD  X17, X12, X12
	SUB  X17, X13, X13
	BNEZ X13, loop

	RET
