//go:build arm64 && !purego

#include "textflag.h"

// 十六个系数一次量化的 NEON 内核，结果与 quantizer.level 逐值一致；返回
// 值为十六位非零位图（bit z 为一表示第 z 个量化结果非零）。
//
// 标量版每个系数做一次 64 位乘法（magic 是 44 位定点倒数）。NEON 没有
// 32x64 位的向量乘法，这里把 magic 拆成低 32 位与高 32 位两次 UMULL：
// n*magic = n*m_lo + (n*m_hi)<<32。两次乘加都按 64 位回绕，所以与标量的
// uint64 乘积逐位相同。每次处理四个 int32 通道（一个 Q 寄存器），共四组。
//
// NEON kernel that quantizes sixteen coefficients at once, matching
// quantizer.level value for value; it returns a sixteen bit nonzero bitmap
// (bit z set when the z-th quantised level is non-zero).
//
// The scalar path multiplies a 32 bit magnitude by a 44 bit fixed point
// reciprocal. NEON has no 32x64 vector multiply, so the reciprocal is split
// into its low and high 32 bit halves and multiplied twice with UMULL:
// n*magic = n*m_lo + (n*m_hi)<<32. Both accumulate modulo 2^64, so the product
// equals the scalar uint64 product bit for bit. One Q register (four int32
// lanes) is handled per iteration, four iterations in total.
//
// func quantize16NEON(blk *[16]int32, out *[16]int32, ac *quantizer) uint32
TEXT ·quantize16NEON(SB), NOSPLIT, $0-28
	MOVD blk+0(FP), R0
	MOVD out+8(FP), R1
	MOVD ac+16(FP), R2

	MOVWU 4(R2), R3        // bias
	VDUP  R3, V0.S4
	MOVWU 8(R2), R3        // magic 低 32 位 / magic low 32 bits
	VDUP  R3, V1.S4
	MOVWU 12(R2), R3       // magic 高 32 位 / magic high 32 bits
	VDUP  R3, V2.S4
	MOVD  $2048, R3
	VDUP  R3, V3.S4        // maxCoeffLevel
	MOVD  $·quantWeightsNEON<>(SB), R3
	VLD1  (R3), [V4.S4]    // 每通道一位的权重 / one bit per lane weights

	MOVD $0, R5            // 非零位图 / nonzero bitmap
	MOVD $0, R6            // 当前组的位偏移 / bit offset of the group
	MOVD $4, R7

loop:
	VLD1  (R0), [V6.S4]
	ADD   $16, R0
	VSSHR $31, V6.S4, V7.S4        // sign
	VEOR  V7.B16, V6.B16, V8.B16   // x ^ sign
	VSUB  V7.S4, V8.S4, V8.S4      // a = (x^sign) - sign
	VADD  V0.S4, V8.S4, V8.S4      // n = a + bias
	VUMULL  V1.S2, V8.S2, V10.D2   // 通道 0,1 / lanes 0,1
	VUMULL2 V1.S4, V8.S4, V11.D2   // 通道 2,3 / lanes 2,3
	VUMULL  V2.S2, V8.S2, V12.D2
	VUMULL2 V2.S4, V8.S4, V13.D2
	VSHL  $32, V12.D2, V12.D2
	VSHL  $32, V13.D2, V13.D2
	VADD  V12.D2, V10.D2, V10.D2
	VADD  V13.D2, V11.D2, V11.D2
	VUSHR $44, V10.D2, V10.D2      // (n*magic) >> 44
	VUSHR $44, V11.D2, V11.D2
	VXTN  V10.D2, V12.S2           // 低 32 位 / low 32 bits
	VXTN2 V11.D2, V12.S4
	VSMIN V3.S4, V12.S4, V12.S4    // 截断到 maxCoeffLevel / clip to maxCoeffLevel
	VEOR  V7.B16, V12.B16, V12.B16
	VSUB  V7.S4, V12.S4, V12.S4    // 恢复符号 / restore sign
	VST1  [V12.S4], (R1)
	ADD   $16, R1

	// 非零掩码：先按通道取全 1/全 0，再与权重相与求和，四通道挤成四位。
	// Nonzero mask: all ones or zero per lane, AND with the weights and sum,
	// squeezing four lanes into four bits.
	VCMTST V12.S4, V12.S4, V9.S4
	VAND   V4.B16, V9.B16, V9.B16
	VADDV  V9.S4, V9
	VMOV   V9.S[0], R4
	LSL    R6, R4, R4
	ORR    R4, R5, R5
	ADD    $4, R6, R6
	SUB    $1, R7, R7
	CBNZ   R7, loop

	MOVW R5, ret+24(FP)
	RET

DATA ·quantWeightsNEON<>+0(SB)/4, $1
DATA ·quantWeightsNEON<>+4(SB)/4, $2
DATA ·quantWeightsNEON<>+8(SB)/4, $4
DATA ·quantWeightsNEON<>+12(SB)/4, $8
GLOBL ·quantWeightsNEON<>(SB), RODATA|NOPTR, $16
