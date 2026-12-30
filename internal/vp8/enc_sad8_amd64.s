//go:build amd64 && !purego

#include "textflag.h"

// 色度模式预筛用的 8x8 绝对差之和。逐行把 8 个字节零扩展成 8 个半字，求差、
// 取绝对值、按半字累加（8 行最多 2040，不会溢出），收尾用半字乘加做横向求和。
// 与标量实现逐位一致；行指针按 stride 推进，不要求对齐。
//
// The 8x8 sum of absolute differences used by the chroma mode pre-filter. Row
// by row: zero-extend eight bytes to eight halfwords, subtract, take absolute
// value, accumulate per halfword (at most 2040 over eight rows, no overflow);
// finish with a halfword multiply-add horizontal sum. Bit-for-bit identical to
// the scalar reference; row pointers advance by stride, no alignment assumed.

// func sad8AVX2(ap, bp *byte, aStride, bStride int) int
TEXT ·sad8AVX2(SB), NOSPLIT, $0-40
	MOVQ ap+0(FP), DI
	MOVQ bp+8(FP), SI
	MOVQ aStride+16(FP), AX
	MOVQ bStride+24(FP), CX

	VPXOR X2, X2, X2
	MOVQ  $8, DX

sad8loop:
	VPMOVZXBW 0(DI), X0
	VPMOVZXBW 0(SI), X1
	VPSUBW    X1, X0, X0
	VPABSW    X0, X0
	VPADDW    X0, X2, X2
	ADDQ      AX, DI
	ADDQ      CX, SI
	DECQ      DX
	JNZ       sad8loop

	// 每个半字乘一相加，把 8 个半字收成 4 个双字，再横向求和。
	// Multiply each halfword by one and add pairs, reducing the eight
	// halfwords to four dwords, then sum horizontally.
	VPCMPEQD X3, X3, X3
	VPSRLW   $15, X3, X3
	VPMADDWD X3, X2, X2
	VPSHUFD  $0x4E, X2, X3
	VPADDD   X3, X2, X2
	VPSHUFD  $0xB1, X2, X3
	VPADDD   X3, X2, X2
	VMOVD    X2, AX
	MOVQ     AX, ret+32(FP)
	VZEROUPPER
	RET
