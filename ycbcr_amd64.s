//go:build amd64 && !purego

#include "textflag.h"

// 有损编码的 NRGBA→YCbCr 4:2:0 转换内核：每次处理相邻两行的 8 个像素，
// 写出两行 8 个 Y 与 4 个 Cb、4 个 Cr（2x2 平均）。定点系数与
// rgbToYCbCrLimited 相同：R,G,B 取 32 位通道值，乘加全部用
// VPMULLD/VPADDD 后算术右移 16 位，结果逐位一致。偏移（+16/+128）与偏置
// 32768 合并成一个常量，因为整数乘以 2^16 的偏移可以并进移位。
//
// The lossy encoder's NRGBA to YCbCr 4:2:0 kernel: each iteration converts
// two adjacent rows of eight pixels, writing eight Y samples per row and four
// Cb and Cr samples (2x2 average). The fixed point coefficients match
// rgbToYCbCrLimited: channels are extracted as 32 bit lanes and multiplied
// with VPMULLD, added and shifted arithmetically by 16 bits, bit for bit the
// same result. The +16/+128 offsets are merged into the 32768 rounding bias,
// since an integer multiple of 2^16 commutes with the shift.
//
// func rgbToYCbCr420StripAVX2(src *byte, srcStride int, yTop, yBot, cb, cr *byte, pairs int)
TEXT ·rgbToYCbCr420StripAVX2(SB), NOSPLIT, $0-56
	MOVQ src+0(FP), SI
	MOVQ srcStride+8(FP), R8
	MOVQ yTop+16(FP), DI
	MOVQ yBot+24(FP), R9
	MOVQ cb+32(FP), R10
	MOVQ cr+40(FP), R11
	MOVQ pairs+48(FP), CX
	MOVQ SI, R12
	ADDQ R8, R12

	// 寄存器分配：SI 源上行、R12 源下行、DI/R9 两行 Y 输出、R10/R11 为
	// Cb/Cr 输出、CX 组数；Y8..Y15 固定为九个常量，Y0..Y7 为数据与临时。
	// Register map: SI source top row, R12 source bottom row, DI/R9 the two Y
	// output rows, R10/R11 Cb/Cr outputs, CX pair count; Y8..Y15 hold the
	// constants, Y0..Y7 are data and temporaries.
	VPBROADCASTD ·kYR<>(SB), Y8
	VPBROADCASTD ·kYG<>(SB), Y9
	VPBROADCASTD ·kYB<>(SB), Y10
	VPBROADCASTD ·kCbR<>(SB), Y11
	VPBROADCASTD ·kCbG<>(SB), Y12
	VPBROADCASTD ·kCbB<>(SB), Y13
	VPBROADCASTD ·kCrG<>(SB), Y14
	VPBROADCASTD ·kCrB<>(SB), Y15

loop:
	// ---- 第一行 / row 0 ----
	VMOVDQU 0(SI), Y0
	VPBROADCASTD ·k255<>(SB), Y7
	VPAND Y7, Y0, Y1
	VPSRLD $8, Y0, Y2
	VPAND Y7, Y2, Y2
	VPSRLD $16, Y0, Y3
	VPAND Y7, Y3, Y3

	VPMULLD Y8, Y1, Y6
	VPMULLD Y9, Y2, Y7
	VPADDD Y7, Y6, Y6
	VPMULLD Y10, Y3, Y7
	VPADDD Y7, Y6, Y6
	VPBROADCASTD ·kYbias<>(SB), Y0
	VPADDD Y0, Y6, Y6
	VPSRAD $16, Y6, Y6
	VMOVDQU ·shufY<>(SB), Y0
	VPSHUFB Y0, Y6, Y6
	VMOVD X6, AX
	VEXTRACTI128 $1, Y6, X7
	VMOVD X7, BX
	MOVL AX, 0(DI)
	MOVL BX, 4(DI)
	ADDQ $8, DI

	// Cb0 -> Y4
	VPMULLD Y11, Y1, Y4
	VPMULLD Y12, Y2, Y6
	VPADDD Y6, Y4, Y4
	VPMULLD Y13, Y3, Y6
	VPADDD Y6, Y4, Y4
	VPBROADCASTD ·kCbias<>(SB), Y0
	VPADDD Y0, Y4, Y4
	VPSRAD $16, Y4, Y4

	// Cr0 -> Y5
	VPMULLD Y13, Y1, Y5
	VPMULLD Y14, Y2, Y6
	VPADDD Y6, Y5, Y5
	VPMULLD Y15, Y3, Y6
	VPADDD Y6, Y5, Y5
	VPADDD Y0, Y5, Y5
	VPSRAD $16, Y5, Y5

	// ---- 第二行 / row 1 ----
	VMOVDQU 0(R12), Y0
	VPBROADCASTD ·k255<>(SB), Y7
	VPAND Y7, Y0, Y1
	VPSRLD $8, Y0, Y2
	VPAND Y7, Y2, Y2
	VPSRLD $16, Y0, Y3
	VPAND Y7, Y3, Y3

	VPMULLD Y8, Y1, Y6
	VPMULLD Y9, Y2, Y7
	VPADDD Y7, Y6, Y6
	VPMULLD Y10, Y3, Y7
	VPADDD Y7, Y6, Y6
	VPBROADCASTD ·kYbias<>(SB), Y0
	VPADDD Y0, Y6, Y6
	VPSRAD $16, Y6, Y6
	VMOVDQU ·shufY<>(SB), Y0
	VPSHUFB Y0, Y6, Y6
	VMOVD X6, AX
	VEXTRACTI128 $1, Y6, X7
	VMOVD X7, BX
	MOVL AX, 0(R9)
	MOVL BX, 4(R9)
	ADDQ $8, R9

	// Cr1 -> Y6
	VPMULLD Y13, Y1, Y6
	VPMULLD Y14, Y2, Y7
	VPADDD Y7, Y6, Y6
	VPMULLD Y15, Y3, Y7
	VPADDD Y7, Y6, Y6
	VPBROADCASTD ·kCbias<>(SB), Y0
	VPADDD Y0, Y6, Y6
	VPSRAD $16, Y6, Y6

	// Cr 2x2 平均并写出 / Cr 2x2 average and store
	VPHADDD Y5, Y5, Y5
	VPHADDD Y6, Y6, Y6
	VPADDD Y6, Y5, Y5
	VPBROADCASTD ·kTwo<>(SB), Y0
	VPADDD Y0, Y5, Y5
	VPSRAD $2, Y5, Y5
	VMOVDQU ·shufC<>(SB), Y0
	VPSHUFB Y0, Y5, Y5
	VMOVD X5, AX
	VEXTRACTI128 $1, Y5, X6
	VMOVD X6, BX
	SHLL $16, BX
	ORL BX, AX
	MOVL AX, 0(R11)
	ADDQ $4, R11

	// Cb1 -> Y6
	VPMULLD Y11, Y1, Y6
	VPMULLD Y12, Y2, Y7
	VPADDD Y7, Y6, Y6
	VPMULLD Y13, Y3, Y7
	VPADDD Y7, Y6, Y6
	VPBROADCASTD ·kCbias<>(SB), Y0
	VPADDD Y0, Y6, Y6
	VPSRAD $16, Y6, Y6

	// Cb 2x2 平均并写出 / Cb 2x2 average and store
	VPHADDD Y4, Y4, Y4
	VPHADDD Y6, Y6, Y6
	VPADDD Y6, Y4, Y4
	VPBROADCASTD ·kTwo<>(SB), Y0
	VPADDD Y0, Y4, Y4
	VPSRAD $2, Y4, Y4
	VMOVDQU ·shufC<>(SB), Y0
	VPSHUFB Y0, Y4, Y4
	VMOVD X4, AX
	VEXTRACTI128 $1, Y4, X6
	VMOVD X6, BX
	SHLL $16, BX
	ORL BX, AX
	MOVL AX, 0(R10)
	ADDQ $4, R10

	ADDQ $32, SI
	ADDQ $32, R12
	DECQ CX
	JNZ  loop
	VZEROUPPER
	RET

DATA ·kYR<>+0(SB)/4, $0x000041BD
DATA ·kYG<>+0(SB)/4, $0x0000810F
DATA ·kYB<>+0(SB)/4, $0x00001910
DATA ·kCbR<>+0(SB)/4, $0xFFFFDA0E
DATA ·kCbG<>+0(SB)/4, $0xFFFFB581
DATA ·kCbB<>+0(SB)/4, $0x00007070
DATA ·kCrG<>+0(SB)/4, $0xFFFFA1D9
DATA ·kCrB<>+0(SB)/4, $0xFFFFEDB7
DATA ·kYbias<>+0(SB)/4, $0x00108000
DATA ·kCbias<>+0(SB)/4, $0x00808000
DATA ·kTwo<>+0(SB)/4, $0x00000002
DATA ·k255<>+0(SB)/4, $0x000000FF
DATA ·shufY<>+0(SB)/4, $0x0C080400
DATA ·shufY<>+4(SB)/4, $0x80808080
DATA ·shufY<>+8(SB)/4, $0x80808080
DATA ·shufY<>+12(SB)/4, $0x80808080
DATA ·shufY<>+16(SB)/4, $0x0C080400
DATA ·shufY<>+20(SB)/4, $0x80808080
DATA ·shufY<>+24(SB)/4, $0x80808080
DATA ·shufY<>+28(SB)/4, $0x80808080
DATA ·shufC<>+0(SB)/4, $0x80800400
DATA ·shufC<>+4(SB)/4, $0x80808080
DATA ·shufC<>+8(SB)/4, $0x80808080
DATA ·shufC<>+12(SB)/4, $0x80808080
DATA ·shufC<>+16(SB)/4, $0x80800400
DATA ·shufC<>+20(SB)/4, $0x80808080
DATA ·shufC<>+24(SB)/4, $0x80808080
DATA ·shufC<>+28(SB)/4, $0x80808080
GLOBL ·kYR<>(SB), RODATA|NOPTR, $4
GLOBL ·kYG<>(SB), RODATA|NOPTR, $4
GLOBL ·kYB<>(SB), RODATA|NOPTR, $4
GLOBL ·kCbR<>(SB), RODATA|NOPTR, $4
GLOBL ·kCbG<>(SB), RODATA|NOPTR, $4
GLOBL ·kCbB<>(SB), RODATA|NOPTR, $4
GLOBL ·kCrG<>(SB), RODATA|NOPTR, $4
GLOBL ·kCrB<>(SB), RODATA|NOPTR, $4
GLOBL ·kYbias<>(SB), RODATA|NOPTR, $4
GLOBL ·kCbias<>(SB), RODATA|NOPTR, $4
GLOBL ·kTwo<>(SB), RODATA|NOPTR, $4
GLOBL ·k255<>(SB), RODATA|NOPTR, $4
GLOBL ·shufY<>(SB), RODATA|NOPTR, $32
GLOBL ·shufC<>(SB), RODATA|NOPTR, $32
