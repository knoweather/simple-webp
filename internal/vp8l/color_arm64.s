//go:build arm64 && !purego

#include "textflag.h"

// 颜色逆变换的 NEON 内核：按行、按块遍历，块内每次处理 4 个像素（4 个
// int32 通道），与 inverseColor 逐像素一致。绿色通道从 8 位符号扩展成 int32，
// 三个色差系数也符号扩展后广播；乘系数右移 5 位是算术右移，红、蓝通道按
// 标量的 int32 规则相加后再截回低 8 位，保留原像素的 A/G 字节。
//
// NEON kernel of the inverse colour transform: walks rows and blocks, four
// pixels (four int32 lanes) per step inside a block, pixel-identical to
// inverseColor. The green channel is sign-extended from 8 bits to int32 and
// the three colour coefficients are sign-extended and broadcast; multiplying
// and shifting right by 5 is arithmetic, red and blue are added with the scalar
// int32 rules and then masked to their low byte while the original A/G bytes
// are kept.
//
// func inverseColorAsmNEON(pix *uint32, fullBlocks, blockWidth, height, blockSize, rowBytes int, data *uint32)
TEXT ·inverseColorAsmNEON(SB), NOSPLIT, $0-56
	MOVD pix+0(FP), R0        // 当前行像素指针 / current row pointer
	MOVD fullBlocks+8(FP), R15 // 每行完整块数 / full blocks per row
	MOVD blockWidth+16(FP), R2
	MOVD height+24(FP), R3
	MOVD blockSize+32(FP), R4
	MOVD rowBytes+40(FP), R8
	MOVD data+48(FP), R5       // 当前块行参数指针 / current block-row pointer

	ADD  R2, R2, R6
	ADD  R6, R6, R6            // blockRowBytes = blockWidth*4
	ADD  R4, R4, R14
	ADD  R14, R14, R14         // blockBytes = blockSize*4
	MOVD R4, R7                // 块内剩余行数 / rows left in current block row

	MOVD $·colorMasksNEON<>(SB), R20
	VLD1 (R20), [V12.B16]      // 0xff
	ADD  $16, R20
	VLD1 (R20), [V13.B16]      // 0xff00ff00

rowLoop:
	CBZ  R3, done
	MOVD R0, R9
	MOVD R5, R12
	MOVD R15, R10

bxLoop:
	MOVWU (R12), R11           // 当前块的颜色变换系数 / colour coeff of block
	VDUP  R11, V20.S4          // c
	VSHL  $24, V20.S4, V21.S4
	VSSHR $24, V21.S4, V21.S4  // int8(c) = greenToRed
	VUSHR $8, V20.S4, V22.S4
	VSHL  $24, V22.S4, V22.S4
	VSSHR $24, V22.S4, V22.S4  // int8(c>>8) = greenToBlue
	VUSHR $16, V20.S4, V23.S4
	VSHL  $24, V23.S4, V23.S4
	VSSHR $24, V23.S4, V23.S4  // int8(c>>16) = redToBlue

	MOVD R4, R13
	LSR  $2, R13, R13          // 块内 4 像素组数 / four-pixel groups in block
chunkLoop:
	VLD1  (R9), [V0.B16]
	VSHL  $16, V0.S4, V1.S4
	VSSHR $24, V1.S4, V1.S4    // green (int8 -> int32)
	VUSHR $16, V0.S4, V2.S4
	VAND  V12.B16, V2.B16, V2.B16 // red (0..255)
	VAND  V12.B16, V0.B16, V3.B16 // blue (0..255)

	VMUL  V21.S4, V1.S4, V4.S4
	VSSHR $5, V4.S4, V4.S4
	VADD  V2.S4, V4.S4, V2.S4  // red += delta(greenToRed, green)

	VAND  V12.B16, V2.B16, V5.B16
	VSHL  $24, V5.S4, V5.S4
	VSSHR $24, V5.S4, V5.S4    // int8(red & 0xff)

	VMUL  V22.S4, V1.S4, V6.S4
	VSSHR $5, V6.S4, V6.S4
	VADD  V3.S4, V6.S4, V3.S4  // blue += delta(greenToBlue, green)
	VMUL  V23.S4, V5.S4, V7.S4
	VSSHR $5, V7.S4, V7.S4
	VADD  V3.S4, V7.S4, V3.S4  // blue += delta(redToBlue, redByte)

	VAND  V13.B16, V0.B16, V0.B16
	VAND  V12.B16, V2.B16, V2.B16
	VSHL  $16, V2.S4, V2.S4
	VAND  V12.B16, V3.B16, V3.B16
	VORR  V2.B16, V0.B16, V0.B16
	VORR  V3.B16, V0.B16, V0.B16
	VST1  [V0.B16], (R9)
	ADD   $16, R9, R9
	SUB   $1, R13, R13
	CBNZ  R13, chunkLoop

	ADD   $4, R12, R12
	SUB   $1, R10, R10
	CBNZ  R10, bxLoop

rowNext:
	ADD  R8, R0, R0
	SUB  $1, R7, R7
	CBNZ R7, sameBlockRow
	ADD  R6, R5, R5
	MOVD R4, R7
sameBlockRow:
	SUB  $1, R3, R3
	CBNZ R3, rowLoop

done:
	RET

DATA ·colorMasksNEON<>+0(SB)/8, $0x000000ff000000ff
DATA ·colorMasksNEON<>+8(SB)/8, $0x000000ff000000ff
DATA ·colorMasksNEON<>+16(SB)/8, $0xff00ff00ff00ff00
DATA ·colorMasksNEON<>+24(SB)/8, $0xff00ff00ff00ff00
GLOBL ·colorMasksNEON<>(SB), RODATA|NOPTR, $32
