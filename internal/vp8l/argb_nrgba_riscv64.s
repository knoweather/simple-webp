//go:build riscv64 && !purego

#include "textflag.h"

// ARGB→NRGBA 重排的 RVV 内核：每次 4 个像素（e32/m1，vl=4）。内存中 ARGB
// 是 [B,G,R,A]，按 32 位通道移位拼成 [R,G,B,A]：
// (p&0xff)<<16 | (p&0xff00) | ((p>>16)&0xff) | (p&0xff000000)；opaque 非零
// 时把 alpha 换成 0xff。
//
// RVV kernel of the ARGB to NRGBA reorder: four pixels per iteration (e32/m1,
// vl=4). An ARGB pixel sits in memory as [B,G,R,A] and is assembled into
// [R,G,B,A] as (p&0xff)<<16 | (p&0xff00) | ((p>>16)&0xff) | (p&0xff000000);
// opaque replaces alpha with 0xff.
//
// func argbToNRGBASmRVV(pix *uint32, dst *byte, chunks, opaque int)
TEXT ·argbToNRGBASmRVV(SB), NOSPLIT, $0-32
	MOV  pix+0(FP), X10
	MOV  dst+8(FP), X11
	MOV  chunks+16(FP), X12
	MOV  opaque+24(FP), X13
	MOV  $·argbMasksRVV(SB), X14
	VSETIVLI $4, E32, M1, TA, MA, X0
	VLE32V (X14), V12
	ADDI   $16, X14, X15
	VLE32V (X15), V13
	ADDI   $32, X14, X15
	VLE32V (X15), V14
	ADDI   $64, X14, X16
	VLE32V (X16), V15 // zero
	BEQ  X13, X0, maskReady
	ADDI   $48, X14, X15
	VLE32V (X15), V15 // 0xff000000
maskReady:

loop:
	VLE32V (X10), V0
	VANDVV V12, V0, V1
	VSLLVI $16, V1, V1 // (p&0xff)<<16
	VSRLVI $16, V0, V2
	VANDVV V12, V2, V2 // (p>>16)&0xff
	VANDVV V13, V0, V3 // p&0xff00
	VORVV  V1, V2, V1
	VORVV  V3, V1, V1
	VANDVV V14, V0, V0 // p&0xff000000
	VORVV  V0, V1, V0
	VORVV  V15, V0, V0
	VSE32V V0, (X11)
	ADD    $16, X10
	ADD    $16, X11
	ADDI   $-1, X12, X12
	BNEZ   X12, loop

	RET

GLOBL ·argbMasksRVV(SB), RODATA|NOPTR, $80
DATA ·argbMasksRVV+0(SB)/4, $0x000000ff
DATA ·argbMasksRVV+4(SB)/4, $0x000000ff
DATA ·argbMasksRVV+8(SB)/4, $0x000000ff
DATA ·argbMasksRVV+12(SB)/4, $0x000000ff
DATA ·argbMasksRVV+16(SB)/4, $0x0000ff00
DATA ·argbMasksRVV+20(SB)/4, $0x0000ff00
DATA ·argbMasksRVV+24(SB)/4, $0x0000ff00
DATA ·argbMasksRVV+28(SB)/4, $0x0000ff00
DATA ·argbMasksRVV+32(SB)/4, $0xff000000
DATA ·argbMasksRVV+36(SB)/4, $0xff000000
DATA ·argbMasksRVV+40(SB)/4, $0xff000000
DATA ·argbMasksRVV+44(SB)/4, $0xff000000
DATA ·argbMasksRVV+48(SB)/4, $0xff000000
DATA ·argbMasksRVV+52(SB)/4, $0xff000000
DATA ·argbMasksRVV+56(SB)/4, $0xff000000
DATA ·argbMasksRVV+60(SB)/4, $0xff000000
DATA ·argbMasksRVV+64(SB)/4, $0
DATA ·argbMasksRVV+68(SB)/4, $0
DATA ·argbMasksRVV+72(SB)/4, $0
DATA ·argbMasksRVV+76(SB)/4, $0
