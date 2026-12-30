//go:build riscv64 && !purego

#include "textflag.h"

// 减绿逆变换的 RVV 内核：每次 4 个像素（e32/m1，vl=4），与 addGreen 逐位
// 一致。绿字节的复制与掩码写法与 amd64/NEON 内核相同。
//
// RVV kernel of the inverse subtract green transform: four pixels per
// iteration (e32/m1, vl=4), bit-for-bit identical to addGreen. The green byte
// replication and masking follow the amd64/NEON kernels.
//
// func addGreenSliceAsmRVV(pix *uint32, chunks int)
TEXT ·addGreenSliceAsmRVV(SB), NOSPLIT, $0-16
	MOV  pix+0(FP), X10
	MOV  chunks+8(FP), X11
	MOV  $·greenMasksRVV(SB), X12
	VSETIVLI $4, E32, M1, TA, MA, X0
	VLE32V (X12), V12
	ADDI   $16, X12, X13
	VLE32V (X13), V13
	ADDI   $32, X12, X14
	VLE32V (X14), V14

loop:
	VLE32V (X10), V0
	VSRLVI $8, V0, V1
	VANDVV V12, V1, V1 // g
	VSLLVI $16, V1, V2
	VORVV  V2, V1, V2 // g | g<<16
	VANDVV V13, V0, V3
	VADDVV V3, V2, V3
	VANDVV V13, V3, V3 // (p&0x00ff00ff + g2) & 0x00ff00ff
	VANDVV V14, V0, V0
	VORVV  V3, V0, V0
	VSE32V V0, (X10)
	ADD    $16, X10
	ADDI   $-1, X11, X11
	BNEZ   X11, loop

	RET

GLOBL ·greenMasksRVV(SB), RODATA|NOPTR, $48
DATA ·greenMasksRVV+0(SB)/4, $0x000000ff
DATA ·greenMasksRVV+4(SB)/4, $0x000000ff
DATA ·greenMasksRVV+8(SB)/4, $0x000000ff
DATA ·greenMasksRVV+12(SB)/4, $0x000000ff
DATA ·greenMasksRVV+16(SB)/4, $0x00ff00ff
DATA ·greenMasksRVV+20(SB)/4, $0x00ff00ff
DATA ·greenMasksRVV+24(SB)/4, $0x00ff00ff
DATA ·greenMasksRVV+28(SB)/4, $0x00ff00ff
DATA ·greenMasksRVV+32(SB)/4, $0xff00ff00
DATA ·greenMasksRVV+36(SB)/4, $0xff00ff00
DATA ·greenMasksRVV+40(SB)/4, $0xff00ff00
DATA ·greenMasksRVV+44(SB)/4, $0xff00ff00
