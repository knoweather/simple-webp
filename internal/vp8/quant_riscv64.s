//go:build riscv64 && !purego

#include "textflag.h"

// 十六个系数一次量化的 RVV 内核，结果与 quantizer.level 逐值一致；返回值为
// 十六位非零位图（bit z 为一表示第 z 个量化结果非零）。
//
// 每次处理四个 int32 通道（e32/m1，vl=4），共四组。标量版的 64 位乘法
// uint64(a+bias)*magic 先把 32 位通道零扩展成 64 位（e64/m2），再用
// VMULVX 乘标量寄存器里的 64 位 magic，随后右移 44 位，再切回 e32 窄化成
// 32 位。乘积按 64 位回绕，与标量的 uint64 乘积逐位相同。
//
// RVV kernel that quantizes sixteen coefficients at once, matching
// quantizer.level value for value; it returns a sixteen bit nonzero bitmap
// (bit z set when the z-th quantised level is non-zero).
//
// Four int32 lanes are handled per iteration (e32/m1, vl=4), four iterations
// in total. The scalar 64 bit product uint64(a+bias)*magic zero-extends the 32
// bit lanes to 64 bits (e64/m2), multiplies by the 64 bit magic in a scalar
// register with VMULVX and shifts right by 44, then switches back to e32 to
// narrow to 32 bits. The product wraps modulo 2^64, identical to the scalar
// uint64 product.
//
// func quantize16RVV(blk *[16]int32, out *[16]int32, ac *quantizer) uint32
TEXT ·quantize16RVV(SB), NOSPLIT, $0-28
	MOV  blk+0(FP), X10
	MOV  out+8(FP), X11
	MOV  ac+16(FP), X12
	MOVW 4(X12), X13          // bias
	MOV  8(X12), X14          // magic，64 位 / 64 bit magic
	MOV  $2048, X15           // maxCoeffLevel
	MOV  $0, X16
	MOV  $·quantWeightsRVV(SB), X17
	VSETIVLI $4, E32, M1, TA, MA, X0
	VLE32V (X17), V12         // 通道权重 [1,2,4,8] / lane weights
	VMVVX  X16, V13           // 全零向量 / zero vector
	MOV  $0, X18              // 非零位图 / nonzero bitmap
	MOV  $0, X19              // 当前组的位偏移 / bit offset
	MOV  $4, X20
	MOV  $44, X22             // 右移位数（VSRLVI 立即数只有 5 位）/ shift count

loop:
	VLE32V  (X10), V2
	VSRAVI  $31, V2, V3       // sign
	VXORVV  V3, V2, V4        // x ^ sign
	VSUBVV  V3, V4, V4        // a = (x^sign) - sign
	VADDVX  X13, V4, V4       // n = a + bias
	VSETIVLI $4, E64, M2, TA, MA, X0
	VZEXTVF2 V4, V6           // uint64(n)
	VMULVX  X14, V6, V6       // uint64(n) * magic
	VSRLVX  X22, V6, V6       // (n*magic) >> 44
	VSETIVLI $4, E32, M1, TA, MA, X0
	VNSRLWI $0, V6, V8        // 64 位窄化成 32 位 / narrow 64 to 32 bits
	VMINVX  X15, V8, V8       // 截断到 maxCoeffLevel / clip to maxCoeffLevel
	VXORVV  V3, V8, V8
	VSUBVV  V3, V8, V8        // 恢复符号 / restore sign
	VSE32V  V8, (X11)

	// 每通道非零指示：res | -res 的符号位，再乘权重求和，四通道挤成四位。
	// Per lane nonzero flag: sign of res | -res, times the lane weight; the
	// sum over four lanes packs them into four bits.
	VRSUBVX X16, V8, V9       // -res
	VORVV   V9, V8, V9
	VSRLVI  $31, V9, V9       // 0 或 1 / 0 or 1
	VMULVV  V12, V9, V9
	VREDSUMVS V13, V9, V10
	VMVXS   V10, X21
	SLL     X19, X21, X21
	OR      X21, X18, X18

	ADD  $16, X10, X10
	ADD  $16, X11, X11
	ADDI $4, X19, X19
	ADDI $-1, X20, X20
	BNEZ X20, loop

	MOV X18, ret+24(FP)
	RET

GLOBL ·quantWeightsRVV(SB), RODATA|NOPTR, $16
DATA ·quantWeightsRVV+0(SB)/4, $1
DATA ·quantWeightsRVV+4(SB)/4, $2
DATA ·quantWeightsRVV+8(SB)/4, $4
DATA ·quantWeightsRVV+12(SB)/4, $8
