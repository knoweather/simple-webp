//go:build riscv64 && !purego

#include "textflag.h"

// 4x4 亮度块的三个热点内核（SAD、SSE、残差）的 RVV 实现，结果与标量版本
// 逐位一致。字节先按 8 位元素载入，再用 VZEXTVF2 / VZEXTVF4 零扩展成 16 位或
// 32 位通道运算，因此不需要行内对齐，也不会越过块边界读取。
//
// RVV implementations of the three hot kernels on a 4x4 luma block (SAD, SSE,
// residual), bit-for-bit identical to the scalar versions. Bytes are loaded as
// 8 bit elements and zero-extended to 16 or 32 bit lanes with VZEXTVF2 /
// VZEXTVF4, so no alignment is required and nothing is read past the block.

// func sad4RVV(ap, bp *byte, aStride, bStride int) int
//
// 每行 4 字节零扩展成 int16 通道，逐字节取绝对值差累加进 int16 累加通道
// （每通道最多 4*255 = 1020），最后归约求和（最大 4080）。
//
// Each row of 4 bytes widens to int16 lanes, byte-wise absolute differences
// accumulate in int16 lanes (at most 4*255 = 1020 per lane) and a reduction
// sums them (at most 4080).
TEXT ·sad4RVV(SB), NOSPLIT, $0-40
	MOV ap+0(FP), X10
	MOV bp+8(FP), X11
	MOV aStride+16(FP), X12
	MOV bStride+24(FP), X13
	VSETIVLI $4, E16, M2, TA, MA, X0
	VXORVV V10, V10, V10 // 累加器 / accumulators
	MOV $4, X14
sad4row:
	VLE8V   (X10), V4
	VLE8V   (X11), V5
	VZEXTVF2 V4, V6
	VZEXTVF2 V5, V8
	VMAXVV  V8, V6, V12
	VMINVV  V8, V6, V14
	VSUBVV  V14, V12, V12
	VADDVV  V12, V10, V10
	ADD  X12, X10, X10
	ADD  X13, X11, X11
	ADDI $-1, X14, X14
	BNEZ X14, sad4row
	VXORVV V14, V14, V14
	VREDSUMVS V14, V10, V16
	VMVXS V16, X15
	MOV X15, ret+32(FP)
	RET

// func sseRVV(ap, bp *byte, aStride, bStride, n int) int
//
// n x n 块的误差平方和（n 为 4、8、16）：每行 n 字节零扩展成 int16 通道，
// 差的绝对值再用无符号宽化乘加 VWMACCUVV 把平方累进 32 位通道（最大
// n*255*255 每通道，整体最大 16*16*65025，都在 32 位内），最后切到 e32/m4
// 归约求和。
//
// Sum of squared errors over an n x n block (n is 4, 8 or 16): each row of n
// bytes widens to int16 lanes, the absolute difference is squared and
// accumulated into 32 bit lanes by the unsigned widening multiply-add
// VWMACCUVV (at most n*255*255 per lane and 16*16*65025 overall, all inside 32
// bits), then the vtype switches to e32/m4 for the reduction.
TEXT ·sseRVV(SB), NOSPLIT, $0-48
	MOV ap+0(FP), X10
	MOV bp+8(FP), X11
	MOV aStride+16(FP), X12
	MOV bStride+24(FP), X13
	MOV n+32(FP), X14
	// 累加器覆盖 V8..V11 四个寄存器，必须在 vl=16、e32/m4 下清零，否则
	// n 小于 16 时尾部通道会残留旧值。
	// The accumulators span V8..V11, so clear them with vl=16 under e32/m4;
	// otherwise lanes past n keep stale values when n is less than 16.
	VSETIVLI $16, E32, M4, TA, MA, X0
	VXORVV V8, V8, V8 // 32 位累加器（V8..V11）/ 32 bit accumulators
	VSETVLI X14, E16, M2, TA, MA, X0
	MOV $0, X15
	MOV X14, X16
sserow:
	VLE8V   (X10), V4
	VLE8V   (X11), V5
	VZEXTVF2 V4, V6
	VZEXTVF2 V5, V12
	VSUBVV  V12, V6, V6  // d = a - b
	VRSUBVX X15, V6, V16 // -d
	VMAXVV  V16, V6, V6  // |d|
	VWMACCUVV V6, V6, V8 // acc += |d| * |d|
	ADD  X12, X10, X10
	ADD  X13, X11, X11
	ADDI $-1, X16, X16
	BNEZ X16, sserow
	VSETVLI X14, E32, M4, TA, MA, X0
	VXORVV V16, V16, V16 // 归约用的零向量 / zero for the reduction
	VREDSUMVS V16, V8, V12
	VMVXS V12, X17
	MOV X17, ret+40(FP)
	RET

// func residual4RVV(predPtr, srcPtr *byte, predStride, srcStride int, out *[16]int32)
//
// 每行 4 个字节零扩展成 4 个 int32 通道，求源减预测后写成一块 int32。
//
// Each row of 4 bytes zero-extends to four int32 lanes; source minus
// prediction is written as one int32 block.
TEXT ·residual4RVV(SB), NOSPLIT, $0-40
	MOV predPtr+0(FP), X10
	MOV srcPtr+8(FP), X11
	MOV predStride+16(FP), X12
	MOV srcStride+24(FP), X13
	MOV out+32(FP), X14
	VSETIVLI $4, E32, M4, TA, MA, X0
	MOV $4, X15
res4row:
	VLE8V   (X10), V4
	VLE8V   (X11), V5
	VZEXTVF4 V4, V8
	VZEXTVF4 V5, V12
	VSUBVV  V8, V12, V12 // src - pred
	VSE32V  V12, (X14)
	ADD  $16, X14, X14
	ADD  X12, X10, X10
	ADD  X13, X11, X11
	ADDI $-1, X15, X15
	BNEZ X15, res4row
	RET
