//go:build amd64 && !purego

#include "textflag.h"

// 减绿逆变换的 AVX2 内核：每次处理 8 个像素（32 字节），与 addGreen 逐位一致。
// 绿通道的字节加上红、蓝通道，用无进位写法：把绿字节复制到 32 位通道的
// 低 8 位（蓝）与 16..23 位（红），再和 p&0x00ff00ff 相加；VPADDD 的进位会
// 落进绿/alpha 字节的位置，但随后与 0x00ff00ff 相与只保留蓝和红，正好等价于
// 逐通道模 256。（与 transform_simd.go 里的 archsimd 版本是同一个公式。）
//
// AVX2 kernel of the inverse subtract green transform: eight pixels (32 bytes)
// per iteration, bit-for-bit identical to addGreen. The green byte is added to
// the red and blue bytes with the carry-free form: the green byte is copied
// into bits 0..7 (blue) and 16..23 (red) of each 32-bit lane and added to
// p&0x00ff00ff; the VPADDD carries land in the green and alpha byte positions
// and the following AND with 0x00ff00ff keeps only blue and red, exactly the
// per channel addition modulo 256. (Same formula as the archsimd version in
// transform_simd.go.)
//
// func addGreenSliceAsm(pix *uint32, chunks int)
TEXT ·addGreenSliceAsm(SB), NOSPLIT, $0-16
	MOVQ pix+0(FP), DI
	MOVQ chunks+8(FP), CX

	VPBROADCASTD ·greenFF<>(SB), Y12
	VPBROADCASTD ·greenRB<>(SB), Y13
	VPBROADCASTD ·greenAG<>(SB), Y14

greenLoop:
	VMOVDQU 0(DI), Y0
	VPSRLD  $8, Y0, Y1
	VPAND   Y12, Y1, Y1 // g
	VPSLLD  $16, Y1, Y2
	VPOR    Y2, Y1, Y2 // g | g<<16
	VPAND   Y13, Y0, Y3
	VPADDD  Y2, Y3, Y3
	VPAND   Y13, Y3, Y3 // (p&0x00ff00ff + g2) & 0x00ff00ff
	VPAND   Y14, Y0, Y0
	VPOR    Y3, Y0, Y0
	VMOVDQU Y0, 0(DI)
	ADDQ    $32, DI
	DECQ    CX
	JNZ     greenLoop
	VZEROUPPER
	RET

DATA ·greenFF<>+0(SB)/4, $0xff
GLOBL ·greenFF<>(SB), RODATA|NOPTR, $4

DATA ·greenRB<>+0(SB)/4, $0x00ff00ff
GLOBL ·greenRB<>(SB), RODATA|NOPTR, $4

DATA ·greenAG<>+0(SB)/4, $0xff00ff00
GLOBL ·greenAG<>(SB), RODATA|NOPTR, $4
