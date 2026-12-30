//go:build amd64 && !purego

#include "textflag.h"

// 4x4 逆 DCT 加像素的 AVX2 内核，与 addIDCT4PlaneScalar 逐位一致。
//
// 标量版本两趟蝶形之间把十六个中间值放在栈上的 m[4][4]，第二趟再按列读；
// 这里把四个 int32 通道装进 XMM 寄存器，两趟之间与输出前各做一次寄存器内
// 的 4x4 转置，全程不碰内存。第二趟输出加像素后用 packssdw 与 packuswb 两级
// 饱和打包：32 位先饱和到有符号 16 位，再饱和到无符号 8 位，与 clip8 的
// 钳制结果完全相同（超出 int16 范围的值无论正负最后都落到 0 或 255）。
//
// AVX2 kernel of the 4x4 inverse DCT plus pixel add, bit-for-bit identical to
// addIDCT4PlaneScalar.
//
// The scalar version keeps sixteen intermediate values in a stack m[4][4]
// between its two butterfly passes and reads them column wise for the second.
// Here the four int32 lanes live in XMM registers, with an in-register 4x4
// transpose between the passes and another before output, so no memory is
// touched. After the second pass the deltas are added to the pixels and packed
// with two saturating steps, packssdw then packuswb: 32 bits saturate to signed
// 16 bits and then to unsigned 8 bits, which clamps exactly like clip8 (values
// outside the int16 range end up at 0 or 255 either way).
//
// func addIDCT4PlaneAsm(coeff *int16, pix *byte, stride int)
TEXT ·addIDCT4PlaneAsm(SB), NOSPLIT, $0-24
	MOVQ coeff+0(FP), DI
	MOVQ pix+8(FP), SI
	MOVQ stride+16(FP), DX

	// 四行系数（每行四个 int16）符号扩展成四个 int32 通道。
	// Four coefficient rows (four int16 each) sign-extend to four int32 lanes.
	VPMOVSXWD 0(DI), X0
	VPMOVSXWD 8(DI), X1
	VPMOVSXWD 16(DI), X2
	VPMOVSXWD 24(DI), X3

	VPBROADCASTD ·idctC1<>(SB), X14
	VPBROADCASTD ·idctC2<>(SB), X15

	// ---- 第一趟：a=r0+r2, b=r0-r2, c, dd，得 m[i][j] ----
	// ---- first pass: a, b, c, dd give m[i][j] ----
	VPADDD X2, X0, X4 // a = r0 + r2
	VPSUBD X2, X0, X5 // b = r0 - r2

	VPMULLD X15, X1, X6 // r1 * C2
	VPSRAD  $16, X6, X6
	VPMULLD X14, X3, X7 // r3 * C1
	VPSRAD  $16, X7, X7
	VPSUBD  X7, X6, X6 // c

	VPMULLD X14, X1, X8 // r1 * C1
	VPSRAD  $16, X8, X8
	VPMULLD X15, X3, X9 // r3 * C2
	VPSRAD  $16, X9, X9
	VPADDD  X9, X8, X8 // dd

	VPADDD X8, X4, X10 // v0 = a + dd
	VPADDD X6, X5, X11 // v1 = b + c
	VPSUBD X6, X5, X12 // v2 = b - c
	VPSUBD X8, X4, X13 // v3 = a - dd

	// ---- 转置：w_i = [m[i][0], m[i][1], m[i][2], m[i][3]] ----
	// ---- transpose: w_i holds m[i][0..3] ----
	VPUNPCKLDQ X11, X10, X0 // t0 = [v0_0 v1_0 v0_1 v1_1]
	VPUNPCKHDQ X11, X10, X1 // t1
	VPUNPCKLDQ X13, X12, X2 // t2
	VPUNPCKHDQ X13, X12, X3 // t3
	VPUNPCKLQDQ X2, X0, X4 // w0
	VPUNPCKHQDQ X2, X0, X5 // w1
	VPUNPCKLQDQ X3, X1, X6 // w2
	VPUNPCKHQDQ X3, X1, X7 // w3

	// ---- 第二趟：dc = w0+4, A/B/C/D，四个输出通道 ----
	// ---- second pass: dc = w0+4, A/B/C/D and the four output lanes ----
	VPBROADCASTD ·idctFour<>(SB), X3
	VPADDD X3, X4, X8  // dc
	VPADDD X6, X8, X9  // A = dc + w2
	VPSUBD X6, X8, X10 // B = dc - w2

	VPMULLD X15, X5, X11 // w1 * C2
	VPSRAD  $16, X11, X11
	VPMULLD X14, X7, X12 // w3 * C1
	VPSRAD  $16, X12, X12
	VPSUBD  X12, X11, X11 // C

	VPMULLD X14, X5, X13 // w1 * C1
	VPSRAD  $16, X13, X13
	VPMULLD X15, X7, X0 // w3 * C2
	VPSRAD  $16, X0, X0
	VPADDD  X0, X13, X13 // D

	VPADDD X13, X9, X1 // R0 = (A + D) >> 3
	VPSRAD $3, X1, X1
	VPADDD X11, X10, X2 // R1 = (B + C) >> 3
	VPSRAD $3, X2, X2
	VPSUBD X11, X10, X0 // R2 = (B - C) >> 3
	VPSRAD $3, X0, X0
	VPSUBD X13, X9, X9 // R3 = (A - D) >> 3
	VPSRAD $3, X9, X9

	// ---- 转置回行：T_j = [R0[j], R1[j], R2[j], R3[j]] ----
	// ---- transpose back to rows: T_j holds R0..R3 of row j ----
	VPUNPCKLDQ X2, X1, X4
	VPUNPCKHDQ X2, X1, X5
	VPUNPCKLDQ X9, X0, X6
	VPUNPCKHDQ X9, X0, X7
	VPUNPCKLQDQ X6, X4, X8  // T0
	VPUNPCKHQDQ X6, X4, X10 // T1
	VPUNPCKLQDQ X7, X5, X11 // T2
	VPUNPCKHQDQ X7, X5, X12 // T3

	// ---- 加像素：每行四个字节零扩展成 int32 通道 ----
	// ---- add the pixels: four bytes per row zero-extend to int32 lanes ----
	MOVQ SI, R8
	ADDQ DX, R8
	MOVQ R8, R9
	ADDQ DX, R9
	MOVQ R9, R10
	ADDQ DX, R10

	VPMOVZXBD 0(SI), X13
	VPMOVZXBD 0(R8), X14
	VPMOVZXBD 0(R9), X15
	VPMOVZXBD 0(R10), X3

	VPADDD X13, X8, X8
	VPADDD X14, X10, X10
	VPADDD X15, X11, X11
	VPADDD X3, X12, X12

	// ---- 饱和打包成 16 字节：行 0..3 依次排列 ----
	// ---- saturating pack into 16 bytes: rows 0..3 in order ----
	VPACKSSDW X10, X8, X0
	VPACKSSDW X12, X11, X1
	VPACKUSWB X1, X0, X2

	// ---- 每行四个字节写回各自的行首 ----
	// ---- store four bytes per row at its row start ----
	VMOVD X2, AX
	MOVL AX, 0(SI)
	VPSHUFD $0x55, X2, X3
	VMOVD X3, AX
	MOVL AX, 0(R8)
	VPSHUFD $0xAA, X2, X3
	VMOVD X3, AX
	MOVL AX, 0(R9)
	VPSHUFD $0xFF, X2, X3
	VMOVD X3, AX
	MOVL AX, 0(R10)

	VZEROUPPER
	RET

// 逆变换常量，与 idct.go 里的 idctC1 / idctC2 一致；4 是第二趟 DC 的取整偏置。
// Inverse transform constants matching idctC1 / idctC2 in idct.go; 4 is the
// rounding offset of the second pass DC.
DATA ·idctC1<>+0(SB)/4, $85627
GLOBL ·idctC1<>(SB), RODATA|NOPTR, $4
DATA ·idctC2<>+0(SB)/4, $35468
GLOBL ·idctC2<>(SB), RODATA|NOPTR, $4
DATA ·idctFour<>+0(SB)/4, $4
GLOBL ·idctFour<>(SB), RODATA|NOPTR, $4
