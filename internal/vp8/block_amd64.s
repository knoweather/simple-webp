//go:build amd64 && !purego

#include "textflag.h"

// 4x4 亮度块的三个热点内核：绝对差之和（模式预筛）、误差平方和（率失真）
// 与残差计算。三者都把 4 行各 4 字节拼进一个 XMM 寄存器再算，结果与标量
// 实现逐位一致；行指针按 stride 逐行推进，不要求行内对齐。
//
// Three hot kernels of the 4x4 luma block: sum of absolute differences (mode
// pre-filter), sum of squared errors (rate distortion) and the residual. All
// three gather four rows of four bytes into one XMM register before computing
// and agree bit for bit with the scalar implementations; row pointers advance
// by stride, no alignment is assumed.

// func sad4AVX2(ap, bp *byte, aStride, bStride int) int
TEXT ·sad4AVX2(SB), NOSPLIT, $0-40
	MOVQ ap+0(FP), DI
	MOVQ bp+8(FP), SI
	MOVQ aStride+16(FP), AX
	MOVQ bStride+24(FP), CX

	// 四行各取四个字节拼成 16 字节：行 0..3 依次排列。
	// Gather four bytes of each row into 16 bytes, rows 0..3 in order.
	VMOVD 0(DI), X0
	ADDQ AX, DI
	VMOVD 0(DI), X1
	ADDQ AX, DI
	VMOVD 0(DI), X2
	ADDQ AX, DI
	VMOVD 0(DI), X3
	VPUNPCKLDQ X1, X0, X0
	VPUNPCKLDQ X3, X2, X2
	VPUNPCKLQDQ X2, X0, X0

	VMOVD 0(SI), X4
	ADDQ CX, SI
	VMOVD 0(SI), X5
	ADDQ CX, SI
	VMOVD 0(SI), X6
	ADDQ CX, SI
	VMOVD 0(SI), X7
	VPUNPCKLDQ X5, X4, X4
	VPUNPCKLDQ X7, X6, X6
	VPUNPCKLQDQ X6, X4, X4

	// PSADBW 给出低 8 字节与高 8 字节两个绝对差之和，各在 64 位通道里。
	// PSADBW yields two sums of absolute differences, bytes 0..7 and 8..15,
	// in the two 64-bit halves.
	VPSADBW X4, X0, X0
	VMOVQ X0, AX
	VPSRLDQ $8, X0, X0
	VMOVQ X0, DX
	ADDQ DX, AX
	MOVQ AX, ret+32(FP)
	RET

// func sse4AVX2(ap, bp *byte, aStride, bStride int) int
TEXT ·sse4AVX2(SB), NOSPLIT, $0-40
	MOVQ ap+0(FP), DI
	MOVQ bp+8(FP), SI
	MOVQ aStride+16(FP), AX
	MOVQ bStride+24(FP), CX

	VMOVD 0(DI), X0
	ADDQ AX, DI
	VMOVD 0(DI), X1
	ADDQ AX, DI
	VMOVD 0(DI), X2
	ADDQ AX, DI
	VMOVD 0(DI), X3
	VPUNPCKLDQ X1, X0, X0
	VPUNPCKLDQ X3, X2, X2
	VPUNPCKLQDQ X2, X0, X0

	VMOVD 0(SI), X4
	ADDQ CX, SI
	VMOVD 0(SI), X5
	ADDQ CX, SI
	VMOVD 0(SI), X6
	ADDQ CX, SI
	VMOVD 0(SI), X7
	VPUNPCKLDQ X5, X4, X4
	VPUNPCKLDQ X7, X6, X6
	VPUNPCKLQDQ X6, X4, X4

	// 16 个字节零扩展成 16 个 16 位有符号差，PMADDWD 自乘得两两平方和。
	// Zero-extend the 16 bytes, subtract as 16-bit signed, then PMADDWD with
	// itself squares and adds adjacent pairs.
	VPMOVZXBW X0, Y1
	VPMOVZXBW X4, Y2
	VPSUBW    Y2, Y1, Y1
	VPMADDWD  Y1, Y1, Y1
	VEXTRACTI128 $1, Y1, X2
	VPADDD    X2, X1, X1
	VPSHUFD   $0x4E, X1, X2
	VPADDD    X2, X1, X1
	VPSHUFD   $0xB1, X1, X2
	VPADDD    X2, X1, X1
	VMOVD     X1, AX
	MOVQ    AX, ret+32(FP)
	VZEROUPPER
	RET

// func sse8AVX2(ap, bp *byte, aStride, bStride int) int
TEXT ·sse8AVX2(SB), NOSPLIT, $0-40
	MOVQ ap+0(FP), DI
	MOVQ bp+8(FP), SI
	MOVQ aStride+16(FP), AX
	MOVQ bStride+24(FP), CX

	VPXOR X2, X2, X2
	MOVQ  $8, DX

sse8loop:
	// 逐行：8 个字节零扩展成 8 个半字，求差、平方、累加。
	// Row by row: zero-extend eight bytes to eight halfwords, subtract,
	// square and accumulate.
	VPMOVZXBW 0(DI), X0
	VPMOVZXBW 0(SI), X1
	VPSUBW    X1, X0, X0
	VPMADDWD  X0, X0, X0
	VPADDD    X0, X2, X2
	ADDQ      AX, DI
	ADDQ      CX, SI
	DECQ      DX
	JNZ       sse8loop

	VPSHUFD $0x4E, X2, X3
	VPADDD  X3, X2, X2
	VPSHUFD $0xB1, X2, X3
	VPADDD  X3, X2, X2
	VMOVD   X2, AX
	MOVQ    AX, ret+32(FP)
	VZEROUPPER
	RET

// func sse16AVX2(ap, bp *byte, aStride, bStride int) int
TEXT ·sse16AVX2(SB), NOSPLIT, $0-40
	MOVQ ap+0(FP), DI
	MOVQ bp+8(FP), SI
	MOVQ aStride+16(FP), AX
	MOVQ bStride+24(FP), CX

	VPXOR Y2, Y2, Y2
	MOVQ  $16, DX

sse16loop:
	// 逐行：16 个字节零扩展成 16 个半字（一个 YMM），求差、平方、累加。
	// Row by row: zero-extend sixteen bytes to sixteen halfwords (one YMM),
	// subtract, square and accumulate.
	VPMOVZXBW 0(DI), Y0
	VPMOVZXBW 0(SI), Y1
	VPSUBW    Y1, Y0, Y0
	VPMADDWD  Y0, Y0, Y0
	VPADDD    Y0, Y2, Y2
	ADDQ      AX, DI
	ADDQ      CX, SI
	DECQ      DX
	JNZ       sse16loop

	VEXTRACTI128 $1, Y2, X3
	VPADDD  X3, X2, X2
	VPSHUFD $0x4E, X2, X3
	VPADDD  X3, X2, X2
	VPSHUFD $0xB1, X2, X3
	VPADDD  X3, X2, X2
	VMOVD   X2, AX
	MOVQ    AX, ret+32(FP)
	VZEROUPPER
	RET

// func residual4AVX2(predPtr, srcPtr *byte, predStride, srcStride int, out *[16]int32)
TEXT ·residual4AVX2(SB), NOSPLIT, $0-40
	MOVQ predPtr+0(FP), DI
	MOVQ srcPtr+8(FP), SI
	MOVQ predStride+16(FP), AX
	MOVQ srcStride+24(FP), CX
	MOVQ out+32(FP), DX

	// 每行四个字节零扩展成四个 int32 通道，源减预测后写进 out 的第 j 行。
	// Four bytes per row zero-extend to four int32 lanes; source minus
	// prediction is stored into row j of out.
	VPMOVZXBD 0(DI), X0
	VPMOVZXBD 0(SI), X1
	VPSUBD    X0, X1, X0
	VMOVDQU   X0, 0(DX)
	ADDQ      AX, DI
	ADDQ      CX, SI

	VPMOVZXBD 0(DI), X0
	VPMOVZXBD 0(SI), X1
	VPSUBD    X0, X1, X0
	VMOVDQU   X0, 16(DX)
	ADDQ      AX, DI
	ADDQ      CX, SI

	VPMOVZXBD 0(DI), X0
	VPMOVZXBD 0(SI), X1
	VPSUBD    X0, X1, X0
	VMOVDQU   X0, 32(DX)
	ADDQ      AX, DI
	ADDQ      CX, SI

	VPMOVZXBD 0(DI), X0
	VPMOVZXBD 0(SI), X1
	VPSUBD    X0, X1, X0
	VMOVDQU   X0, 48(DX)
	VZEROUPPER
	RET
