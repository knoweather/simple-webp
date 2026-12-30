//go:build arm64 && !purego

#include "textflag.h"

// 减绿逆变换的 NEON 内核：每次处理 4 个像素（16 字节），与 addGreen 逐位一致。
// 绿字节同时加到红、蓝字节上：把绿字节复制到 32 位通道的低 8 位与 16..23 位，
// 再与 p&0x00ff00ff 做 32 位加法，进位落在绿/alpha 字节的位置，随后与
// 0x00ff00ff 相与只保留蓝和红，正好是逐通道模 256。
//
// NEON kernel of the inverse subtract green transform: four pixels (16 bytes)
// per iteration, bit-for-bit identical to addGreen. The green byte is added to
// both the red and blue bytes: the green byte is copied into bits 0..7 and
// 16..23 of the 32-bit lane and added to p&0x00ff00ff; carries land in the
// green and alpha bytes, and the following AND with 0x00ff00ff keeps only blue
// and red, exactly the per-channel addition modulo 256.
//
// func addGreenSliceAsmNEON(pix *uint32, chunks int)
TEXT ·addGreenSliceAsmNEON(SB), NOSPLIT, $0-16
	MOVD pix+0(FP), R0
	MOVD chunks+8(FP), R1
	CBZ  R1, done

	MOVD $0xff, R2
	VDUP R2, V12.S4
	MOVD $0x00ff00ff, R2
	VDUP R2, V13.S4
	MOVD $0xff00ff00, R2
	VDUP R2, V14.S4

loop:
	VLD1 (R0), [V0.B16]
	VUSHR $8, V0.S4, V1.S4  // p >> 8
	VAND  V12.B16, V1.B16, V1.B16 // g
	VSHL  $16, V1.S4, V2.S4
	VORR  V2.B16, V1.B16, V2.B16 // g | g<<16
	VAND  V13.B16, V0.B16, V3.B16
	VADD  V3.S4, V2.S4, V3.S4
	VAND  V13.B16, V3.B16, V3.B16 // (p&0x00ff00ff + g2) & 0x00ff00ff
	VAND  V14.B16, V0.B16, V0.B16
	VORR  V3.B16, V0.B16, V0.B16
	VST1  [V0.B16], (R0)
	ADD   $16, R0
	SUB   $1, R1
	CBNZ  R1, loop

done:
	RET
