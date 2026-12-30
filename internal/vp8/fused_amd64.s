//go:build amd64 && !purego

#include "textflag.h"

// 残差、4x4 正变换与量化的融合内核，与依次执行 residual4AVX2、
// fdct4x4AVX2 与 quantize16AVX2（DC 再单独用 dcQ 量化）逐值一致。
//
// 三步分开做时，正变换后的十六个系数要先写回栈上的临时块，量化再读回来，
// 每个 4x4 块多两次 ABI0 包装调用与一次 64 字节往返。模式搜索里每个候选块都
// 要经过这条链路，这里把它合成一个内核：残差直接留在四个 XMM 行寄存器里，
// 正变换后拼成两个 YMM 交给量化序列；DC 通道改在寄存器里用 dcQ 单独算一次，
// 覆盖回第 0 个结果并修正位图的最低位。
//
// Fused kernel of the residual, the 4x4 forward transform and the
// quantisation, matching residual4AVX2, fdct4x4AVX2 and quantize16AVX2 (with
// the DC then quantised by dcQ) value for value.
//
// Run as three steps, the transformed coefficients go back to a stack
// temporary and the quantiser reloads them, and every 4x4 block pays two ABI0
// wrapper calls plus a 64 byte round trip. Every candidate block of the mode
// search walks this chain, so it is fused into one kernel: the residual stays
// in four XMM row registers, the transform output is packed into two YMMs for
// the quantiser sequence, and the DC lane is quantised separately by dcQ in
// registers, overwriting the first result and fixing bit 0 of the bitmap.
//
// func residualFdctQuantize4AVX2(predPtr, srcPtr *byte, predStride, srcStride int, out *[16]int32, dcQ, acQ *quantizer) uint32
TEXT ·residualFdctQuantize4AVX2(SB), NOSPLIT, $0-60
	MOVQ predPtr+0(FP), DI
	MOVQ srcPtr+8(FP), SI
	MOVQ predStride+16(FP), AX
	MOVQ srcStride+24(FP), CX
	MOVQ out+32(FP), DX
	MOVQ dcQ+40(FP), R8
	MOVQ acQ+48(FP), R9

	// ---- 残差：每行四个字节零扩展成四个 int32 通道，源减预测 ----
	// ---- residual: four bytes per row zero-extend to four int32 lanes, source minus prediction ----
	VPMOVZXBD 0(DI), X0
	VPMOVZXBD 0(SI), X1
	VPSUBD    X0, X1, X0
	ADDQ      AX, DI
	ADDQ      CX, SI

	VPMOVZXBD 0(DI), X1
	VPMOVZXBD 0(SI), X2
	VPSUBD    X1, X2, X1
	ADDQ      AX, DI
	ADDQ      CX, SI

	VPMOVZXBD 0(DI), X2
	VPMOVZXBD 0(SI), X3
	VPSUBD    X2, X3, X2
	ADDQ      AX, DI
	ADDQ      CX, SI

	VPMOVZXBD 0(DI), X3
	VPMOVZXBD 0(SI), X4
	VPSUBD    X3, X4, X3

	VPBROADCASTD ·fusedFdctC1<>(SB), X14
	VPBROADCASTD ·fusedFdctC2<>(SB), X15

	// ---- 第一趟：列变换 / first pass: columns ----
	VPADDD X3, X0, X4  // S = x0 + x3
	VPSUBD X3, X0, X5  // P = x0 - x3
	VPADDD X2, X1, X6  // T = x1 + x2
	VPSUBD X2, X1, X7  // Q = x1 - x2

	VPADDD X6, X4, X8 // O0 = S + T
	VPSUBD X6, X4, X9 // O2 = S - T

	VPMULLD X14, X5, X10 // C1*P
	VPMULLD X15, X7, X11 // C2*Q
	VPADDD  X11, X10, X10
	VPSRAD  $16, X10, X10 // O1 = (C1*P + C2*Q) >> 16

	VPMULLD X15, X5, X12 // C2*P
	VPMULLD X14, X7, X13 // C1*Q
	VPSUBD  X13, X12, X12
	VPSRAD  $16, X12, X12 // O3 = (C2*P - C1*Q) >> 16

	// ---- 转置成行 / transpose into rows ----
	VPUNPCKLDQ X10, X8, X13 // [O0_0 O1_0 O0_1 O1_1]
	VPUNPCKHDQ X10, X8, X14 // [O0_2 O1_2 O0_3 O1_3]
	VPUNPCKLDQ X12, X9, X15 // [O2_0 O3_0 O2_1 O3_1]
	VPUNPCKHDQ X12, X9, X11 // [O2_2 O3_2 O2_3 O3_3]

	VPUNPCKLQDQ X15, X13, X0 // 行 0 / row 0
	VPUNPCKHQDQ X15, X13, X1 // 行 1
	VPUNPCKLQDQ X11, X14, X2 // 行 2
	VPUNPCKHQDQ X11, X14, X3 // 行 3

	VPBROADCASTD ·fusedFdctC1<>(SB), X14
	VPBROADCASTD ·fusedFdctC2<>(SB), X15

	// ---- 第二趟：行变换 / second pass: rows ----
	VPADDD X3, X0, X4
	VPSUBD X3, X0, X5
	VPADDD X2, X1, X6
	VPSUBD X2, X1, X7

	VPADDD X6, X4, X8 // S + T
	VPSUBD X6, X4, X9 // S - T

	VPMULLD X14, X5, X10
	VPMULLD X15, X7, X11
	VPADDD  X11, X10, X10
	VPSRAD  $16, X10, X10

	VPMULLD X15, X5, X12
	VPMULLD X14, X7, X13
	VPSUBD  X13, X12, X12
	VPSRAD  $16, X12, X12

	// 加一后右移一位，与标量的 (v + 1) >> 1 一致。
	// Add one and halve, matching the scalar (v + 1) >> 1.
	VPBROADCASTD ·fusedFdctOne<>(SB), X14
	VPADDD X14, X8, X8
	VPSRAD $1, X8, X8
	VPADDD X14, X10, X10
	VPSRAD $1, X10, X10
	VPADDD X14, X9, X9
	VPSRAD $1, X9, X9
	VPADDD X14, X12, X12
	VPSRAD $1, X12, X12

	// ---- 转置回块布局，四行留在 X4..X7 ----
	// ---- transpose back to block layout, the four rows stay in X4..X7 ----
	VPUNPCKLDQ X10, X8, X0
	VPUNPCKHDQ X10, X8, X1
	VPUNPCKLDQ X12, X9, X2
	VPUNPCKHDQ X12, X9, X3

	VPUNPCKLQDQ X2, X0, X4
	VPUNPCKHQDQ X2, X0, X5
	VPUNPCKLQDQ X3, X1, X6
	VPUNPCKHQDQ X3, X1, X7

	// DC 是 X4 的第 0 个通道，量化前先抄进 R11。
	// The DC is lane 0 of X4; copy it to R11 before quantising.
	VMOVD X4, R11

	// ---- acQ 参数广播 + 上限与零寄存器 ----
	// ---- acQ parameters broadcast, plus the clamp and the zero register ----
	VPBROADCASTD 4(R9), Y12  // bias
	VPBROADCASTD 8(R9), Y13  // magic low 32 bits
	VPBROADCASTD 12(R9), Y14 // magic high 32 bits
	VPBROADCASTD ·fusedQuantMax<>(SB), Y15
	VPXOR Y8, Y8, Y8

	// ---- 两行拼成 Y0（通道 0..7）与 Y9（通道 8..15） ----
	// ---- pack two rows into Y0 (lanes 0..7) and Y9 (lanes 8..15) ----
	VINSERTI128 $1, X5, Y4, Y0
	VINSERTI128 $1, X7, Y6, Y9

	// ---- lanes 0..7 ----
	VPSRAD   $31, Y0, Y1
	VPXOR    Y1, Y0, Y2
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
	VPXOR    Y1, Y3, Y3
	VPSUBD   Y1, Y3, Y3
	VMOVDQU  Y3, 0(DX)

	// 每通道四位的非零掩码压缩成连续八位。
	// Compress the four bits per lane mask into eight contiguous bits.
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
	MOVL       AX, R10

	// ---- lanes 8..15 ----
	VPSRAD   $31, Y9, Y1
	VPXOR    Y1, Y9, Y2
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
	VPXOR    Y1, Y3, Y3
	VPSUBD   Y1, Y3, Y3
	VMOVDQU  Y3, 32(DX)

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
	ORL        AX, R10

	// ---- DC 单独用 dcQ 量化，与 quantizer.level 同一套定点公式 ----
	// ---- quantise the DC by dcQ with the same fixed point formula as quantizer.level ----
	// R11d 是变换后的 DC 值，按符号掩码取绝对值再还原符号，和标量一样无分支。
	// R11d holds the transformed DC; take the absolute value and restore the
	// sign through a sign mask, branchless like the scalar code.
	MOVL R11, R12
	SARL $31, R12 // sign = v >> 31
	MOVL R11, AX
	XORL R12, AX
	SUBL R12, AX // |v|
	ADDL 4(R8), AX
	MOVQ 8(R8), CX
	IMULQ CX, AX
	SHRQ $44, AX
	CMPQ AX, $2048
	JLE  dcClampDone
	MOVQ $2048, AX
dcClampDone:
	XORL R12, AX
	SUBL R12, AX
	MOVL AX, 0(DX)
	ANDL $0xfffffffe, R10
	TESTL AX, AX
	JE   dcZero
	ORL  $1, R10
dcZero:
	MOVL R10, ret+56(FP)
	VZEROUPPER
	RET

// 变换常量与量化上限，数值与 fdct_amd64.s、quant_amd64.s 里的同名常量一致；
// Go 汇编的 <> 符号是文件局部的，所以这里各留一份。
// Transform constants and the quantiser clamp, matching the constants of the
// same names in fdct_amd64.s and quant_amd64.s; Go assembly <> symbols are
// file local, so each file keeps its own copy.
DATA ·fusedFdctC1<>+0(SB)/4, $85627
GLOBL ·fusedFdctC1<>(SB), RODATA|NOPTR, $4
DATA ·fusedFdctC2<>+0(SB)/4, $35468
GLOBL ·fusedFdctC2<>(SB), RODATA|NOPTR, $4
DATA ·fusedFdctOne<>+0(SB)/4, $1
GLOBL ·fusedFdctOne<>(SB), RODATA|NOPTR, $4
DATA ·fusedQuantMax<>+0(SB)/4, $2048
GLOBL ·fusedQuantMax<>(SB), RODATA|NOPTR, $4
