//go:build arm64 && !purego

#include "textflag.h"

// ARGB→NRGBA 重排的 NEON 内核：每次 4 个像素（16 字节）。ARGB 像素在内存里
// 是 [B,G,R,A]，NRGBA 要 [R,G,B,A]，按 32 位通道移位拼出：
// (p&0xff)<<16 | (p&0xff00) | ((p>>16)&0xff) | (p&0xff000000)；
// opaque 非零时再用 0xff000000 覆盖 alpha。
//
// NEON kernel of the ARGB to NRGBA reorder: four pixels (16 bytes) at a time.
// An ARGB pixel sits in memory as [B,G,R,A] and NRGBA wants [R,G,B,A], built
// in 32-bit lanes as (p&0xff)<<16 | (p&0xff00) | ((p>>16)&0xff) | (p&0xff000000);
// a non-zero opaque overwrites alpha with 0xff000000.
//
// func argbToNRGBASmNEON(pix *uint32, dst *byte, chunks, opaque int)
TEXT ·argbToNRGBASmNEON(SB), NOSPLIT, $0-32
	MOVD pix+0(FP), R0
	MOVD dst+8(FP), R1
	MOVD chunks+16(FP), R2
	MOVD opaque+24(FP), R3
	CBZ  R2, done

	MOVD $·argbMasksNEON<>(SB), R4
	VLD1 (R4), [V12.B16] // 0x000000ff
	ADD  $16, R4
	VLD1 (R4), [V13.B16] // 0x0000ff00
	ADD  $16, R4
	VLD1 (R4), [V14.B16] // 0xff000000
	ADD  $16, R4
	CBZ  R3, zeroMask
	VLD1 (R4), [V15.B16] // 0xff000000
	B    maskReady
zeroMask:
	ADD  $16, R4
	VLD1 (R4), [V15.B16] // zero
maskReady:

loop:
	VLD1  (R0), [V0.B16]
	VAND  V12.B16, V0.B16, V1.B16
	VSHL  $16, V1.S4, V1.S4      // (p&0xff)<<16
	VUSHR $16, V0.S4, V2.S4
	VAND  V12.B16, V2.B16, V2.B16 // (p>>16)&0xff
	VAND  V13.B16, V0.B16, V3.B16 // p&0xff00 (green in place)
	VORR  V1.B16, V2.B16, V1.B16
	VORR  V3.B16, V1.B16, V1.B16
	VAND  V14.B16, V0.B16, V0.B16 // p&0xff000000
	VORR  V0.B16, V1.B16, V0.B16
	VORR  V15.B16, V0.B16, V0.B16 // opaque alpha mask
	VST1  [V0.B16], (R1)
	ADD   $16, R0
	ADD   $16, R1
	SUB   $1, R2
	CBNZ  R2, loop

done:
	RET

DATA ·argbMasksNEON<>+0(SB)/8, $0x000000ff000000ff
DATA ·argbMasksNEON<>+8(SB)/8, $0x000000ff000000ff
DATA ·argbMasksNEON<>+16(SB)/8, $0x0000ff000000ff00
DATA ·argbMasksNEON<>+24(SB)/8, $0x0000ff000000ff00
DATA ·argbMasksNEON<>+32(SB)/8, $0xff000000ff000000
DATA ·argbMasksNEON<>+40(SB)/8, $0xff000000ff000000
DATA ·argbMasksNEON<>+48(SB)/8, $0xff000000ff000000
DATA ·argbMasksNEON<>+56(SB)/8, $0xff000000ff000000
DATA ·argbMasksNEON<>+64(SB)/8, $0x0000000000000000
DATA ·argbMasksNEON<>+72(SB)/8, $0x0000000000000000
GLOBL ·argbMasksNEON<>(SB), RODATA|NOPTR, $80
