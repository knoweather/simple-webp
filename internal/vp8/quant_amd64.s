//go:build amd64 && !purego

#include "textflag.h"

// 十六个系数一次量化的 AVX2 内核，结果与 quantizer.level 逐值一致；返回
// 值为十六位非零位图（bit z 为一表示第 z 个量化结果非零）。
//
// 标量版每个系数做一次 64 位乘法（magic 是 44 位定点倒数），AVX2 没有
// 64x32 位乘法，这里把它拆成低 32 位与高 32 位两次 VPMULUDQ：n*magic
// = n*m_lo + (n*m_hi)<<32。反量化因子的取值范围保证 n*magic 不超过 64 位，
// n*m_hi 也不超过 32 位，所以拆分不会丢失进位。
//
// 偶数系数（dword 0,2,4,6）正好落在 VPMULUDQ 取用的 32 位半字上；奇数
// 系数先右移 32 位再同样计算，最后把两组结果一个放在低半、一个左移 32 位
// 拼回原始通道顺序。
//
// AVX2 kernel that quantizes sixteen coefficients at once, matching
// quantizer.level value for value; it returns a sixteen bit nonzero bitmap
// (bit z set when the z-th quantised level is non-zero).
//
// The scalar path multiplies a 32 bit magnitude by a 44 bit fixed point
// reciprocal. AVX2 has no 64x32 multiply, so the reciprocal is split into its
// low and high 32 bit halves and multiplied twice with VPMULUDQ:
// n*magic = n*m_lo + (n*m_hi)<<32. The quantizer range keeps n*magic within
// 64 bits and n*m_hi within 32 bits, so no carry is lost. The even
// coefficients sit in the dwords VPMULUDQ reads; the odd ones are shifted
// down 32 bits first, and the two halves are merged back into lane order.
//
// func quantize16AVX2(blk *[16]int32, out *[16]int32, ac *quantizer) uint32
TEXT ·quantize16AVX2(SB), NOSPLIT, $0-28
	MOVQ blk+0(FP), SI
	MOVQ out+8(FP), DI
	MOVQ ac+16(FP), CX

	VPBROADCASTD 4(CX), Y12  // bias
	VPBROADCASTD 8(CX), Y13  // magic low 32 bits
	VPBROADCASTD 12(CX), Y14 // magic high 32 bits
	VPBROADCASTD ·quantMaxCoeff<>(SB), Y15
	VPXOR        Y8, Y8, Y8

	// ---- lanes 0..7 ----
	VMOVDQU  0(SI), Y0
	VPSRAD   $31, Y0, Y1
	VPXOR   Y1, Y0, Y2
	VPSUBD   Y1, Y2, Y2
	VPADDD   Y12, Y2, Y2
	VPMULUDQ Y13, Y2, Y3
	VPMULUDQ Y14, Y2, Y4
	VPSLLQ   $32, Y4, Y4
	VPADDQ   Y4, Y3, Y3
	VPSRLQ   $44, Y3, Y3
	VPSRLQ   $32, Y2, Y5
	VPMULUDQ Y13, Y5, Y6
	VPMULUDQ Y14, Y5, Y7
	VPSLLQ   $32, Y7, Y7
	VPADDQ   Y7, Y6, Y6
	VPSRLQ   $44, Y6, Y6
	VPSLLQ   $32, Y6, Y6
	VPOR     Y6, Y3, Y3
	VPMINSD  Y15, Y3, Y3
	VPXOR   Y1, Y3, Y3
	VPSUBD   Y1, Y3, Y3
	VMOVDQU  Y3, 0(DI)

	// 每通道四位的非零掩码压缩成连续八位：先取每个半字的最高位，
	// 再分三步把间隔 4 位的比特挤到一起。
	// Compress the four bits per lane mask into eight contiguous bits:
	// keep one bit per halfword, then squeeze the four apart bits together
	// in three steps.
	VPCMPEQD   Y8, Y3, Y5
	VPMOVMSKB  Y5, AX
	NOTL       AX
	ANDL       $0x11111111, AX
	MOVL       AX, CX
	SHRL       $3, CX
	ORL        CX, AX
	ANDL       $0x03030303, AX
	MOVL       AX, CX
	SHRL       $6, CX
	ORL        CX, AX
	ANDL       $0x000f000f, AX
	MOVL       AX, CX
	SHRL       $12, CX
	ORL        CX, AX
	ANDL       $0xff, AX
	MOVL       AX, R8

	// ---- lanes 8..15 ----
	VMOVDQU  32(SI), Y0
	VPSRAD   $31, Y0, Y1
	VPXOR   Y1, Y0, Y2
	VPSUBD   Y1, Y2, Y2
	VPADDD   Y12, Y2, Y2
	VPMULUDQ Y13, Y2, Y3
	VPMULUDQ Y14, Y2, Y4
	VPSLLQ   $32, Y4, Y4
	VPADDQ   Y4, Y3, Y3
	VPSRLQ   $44, Y3, Y3
	VPSRLQ   $32, Y2, Y5
	VPMULUDQ Y13, Y5, Y6
	VPMULUDQ Y14, Y5, Y7
	VPSLLQ   $32, Y7, Y7
	VPADDQ   Y7, Y6, Y6
	VPSRLQ   $44, Y6, Y6
	VPSLLQ   $32, Y6, Y6
	VPOR     Y6, Y3, Y3
	VPMINSD  Y15, Y3, Y3
	VPXOR   Y1, Y3, Y3
	VPSUBD   Y1, Y3, Y3
	VMOVDQU  Y3, 32(DI)

	VPCMPEQD   Y8, Y3, Y5
	VPMOVMSKB  Y5, AX
	NOTL       AX
	ANDL       $0x11111111, AX
	MOVL       AX, CX
	SHRL       $3, CX
	ORL        CX, AX
	ANDL       $0x03030303, AX
	MOVL       AX, CX
	SHRL       $6, CX
	ORL        CX, AX
	ANDL       $0x000f000f, AX
	MOVL       AX, CX
	SHRL       $12, CX
	ORL        CX, AX
	ANDL       $0xff, AX
	SHLL       $8, AX
	ORL        AX, R8
	MOVL       R8, ret+24(FP)
	VZEROUPPER
	RET

DATA ·quantMaxCoeff<>+0(SB)/4, $2048
GLOBL ·quantMaxCoeff<>(SB), RODATA|NOPTR, $4
