//go:build riscv64 && !purego

#include "textflag.h"

// 颜色逆变换的 RVV 内核：按行、按块遍历，块内每次处理 4 个像素（e32/m1，
// vl=4），与 inverseColor 逐像素一致。算式与 NEON/amd64 实现相同。
//
// RVV kernel of the inverse colour transform: walks rows and blocks, four
// pixels per step (e32/m1, vl=4) inside a block, pixel-identical to
// inverseColor. The arithmetic follows the NEON/amd64 kernels.
//
// func inverseColorAsmRVV(pix *uint32, fullBlocks, blockWidth, height, blockSize, rowBytes int, data *uint32)
TEXT ·inverseColorAsmRVV(SB), NOSPLIT, $0-56
	MOV  pix+0(FP), X10         // 当前行像素指针 / current row pointer
	MOV  fullBlocks+8(FP), X11  // 每行完整块数 / full blocks per row
	MOV  blockWidth+16(FP), X12
	MOV  height+24(FP), X13
	MOV  blockSize+32(FP), X14
	MOV  rowBytes+40(FP), X16
	MOV  data+48(FP), X15       // 当前块行参数指针 / current block-row pointer

	ADD  X12, X12, X17
	ADD  X17, X17, X17          // blockRowBytes = blockWidth*4
	ADD  X14, X14, X19
	ADD  X19, X19, X19          // blockBytes = blockSize*4
	MOV  X14, X18               // 块内剩余行数 / rows left in current block row

	MOV  $·colorMasksRVV(SB), X30
	VSETIVLI $4, E32, M1, TA, MA, X0
	VLE32V (X30), V12           // 0xff
	ADDI   $16, X30, X31
	VLE32V (X31), V13           // 0xff00ff00

rowLoop:
	BEQZ X13, done
	MOV  X10, X20
	MOV  X15, X21
	MOV  X11, X22

bxLoop:
	BEQZ X22, rowNext
	MOVW (X21), X25             // 当前块的颜色变换系数 / colour coeff of block
	VMVVX X25, V20              // c
	VSLLVI $24, V20, V21
	VSRAVI $24, V21, V21        // int8(c) = greenToRed
	VSRLVI $8, V20, V22
	VSLLVI $24, V22, V22
	VSRAVI $24, V22, V22        // int8(c>>8) = greenToBlue
	VSRLVI $16, V20, V23
	VSLLVI $24, V23, V23
	VSRAVI $24, V23, V23        // int8(c>>16) = redToBlue

	MOV  X20, X23
	SRLI $2, X14, X24           // 块内 4 像素组数 / four-pixel groups in block
chunkLoop:
	VLE32V (X23), V0
	VSLLVI $16, V0, V1
	VSRAVI $24, V1, V1          // green (int8 -> int32)
	VSRLVI $16, V0, V2
	VANDVV V12, V2, V2          // red (0..255)
	VANDVV V12, V0, V3          // blue (0..255)

	VMULVV V21, V1, V4
	VSRAVI $5, V4, V4
	VADDVV V4, V2, V2           // red += delta(greenToRed, green)

	VANDVV V12, V2, V5
	VSLLVI $24, V5, V5
	VSRAVI $24, V5, V5          // int8(red & 0xff)

	VMULVV V22, V1, V6
	VSRAVI $5, V6, V6
	VADDVV V6, V3, V3           // blue += delta(greenToBlue, green)
	VMULVV V23, V5, V7
	VSRAVI $5, V7, V7
	VADDVV V7, V3, V3           // blue += delta(redToBlue, redByte)

	VANDVV V13, V0, V0
	VANDVV V12, V2, V2
	VSLLVI $16, V2, V2
	VANDVV V12, V3, V3
	VORVV  V2, V0, V0
	VORVV  V3, V0, V0
	VSE32V V0, (X23)
	ADD    $16, X23, X23
	ADDI   $-1, X24, X24
	BNEZ   X24, chunkLoop

	ADD  X19, X20, X20          // 下一块的像素起点 / next block pixel base
	ADD  $4, X21, X21
	ADDI $-1, X22, X22
	BNEZ X22, bxLoop

rowNext:
	ADD  X16, X10, X10
	ADDI $-1, X18, X18
	BNEZ X18, sameBlockRow
	ADD  X17, X15, X15
	MOV  X14, X18
sameBlockRow:
	ADDI $-1, X13, X13
	BNEZ X13, rowLoop

done:
	RET

DATA ·colorMasksRVV+0(SB)/4, $0x000000ff
DATA ·colorMasksRVV+4(SB)/4, $0x000000ff
DATA ·colorMasksRVV+8(SB)/4, $0x000000ff
DATA ·colorMasksRVV+12(SB)/4, $0x000000ff
DATA ·colorMasksRVV+16(SB)/4, $0xff00ff00
DATA ·colorMasksRVV+20(SB)/4, $0xff00ff00
DATA ·colorMasksRVV+24(SB)/4, $0xff00ff00
DATA ·colorMasksRVV+28(SB)/4, $0xff00ff00
GLOBL ·colorMasksRVV(SB), RODATA|NOPTR, $32
