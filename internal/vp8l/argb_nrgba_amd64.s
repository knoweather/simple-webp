//go:build amd64 && !purego

#include "textflag.h"

// ARGB→NRGBA 重排的 AVX2 内核：每次处理 8 个像素（32 字节），与
// argbToNRGBAScalar 逐字节一致。内存里 ARGB 像素是 [B,G,R,A]，NRGBA 要
// [R,G,B,A]，一个 VPSHUFB 就能对每个 32 位通道完成 [2,1,0,3] 的字节重排；
// opaque 非零时再 VPOR 上 0xff000000 把 alpha 置为 255，与先 OR 再重排等价，
// 省掉单独一遍全图扫描。尾部像素由 Go 包装用标量补完。
//
// AVX2 kernel of the ARGB to NRGBA reorder: eight pixels (32 bytes) per
// iteration, byte for byte identical to argbToNRGBAScalar. An ARGB pixel sits
// in memory as [B,G,R,A] and NRGBA wants [R,G,B,A], so one VPSHUFB per lane
// applies the byte reorder [2,1,0,3]; when opaque is non-zero a VPOR with
// 0xff000000 forces alpha to 255, equivalent to OR-ing first and reordering
// afterwards, saving a separate full image pass. The Go wrapper finishes the
// tail pixels scalar.
//
// func argbToNRGBAAsm(pix *uint32, dst *byte, chunks, opaque int)
TEXT ·argbToNRGBAAsm(SB), NOSPLIT, $0-32
	MOVQ pix+0(FP), DI
	MOVQ dst+8(FP), SI
	MOVQ chunks+16(FP), CX
	MOVQ opaque+24(FP), AX

	VMOVDQU ·argbShuffle<>(SB), Y14
	// opaque 是 0/1：取负得到全 0 或全 1，再与 0xff000000 相与得到 alpha 掩码。
	// opaque is 0/1: negating yields all-zero or all-one, and AND with
	// 0xff000000 gives the alpha mask.
	NEGQ  AX
	MOVQ  $0xff000000, DX
	ANDQ  DX, AX
	VMOVD AX, X15
	VPBROADCASTD X15, Y15

	TESTQ CX, CX
	JZ    argbDone
argbLoop:
	VMOVDQU 0(DI), Y0
	VPSHUFB Y14, Y0, Y0
	VPOR    Y15, Y0, Y0
	VMOVDQU Y0, 0(SI)
	ADDQ    $32, DI
	ADDQ    $32, SI
	DECQ    CX
	JNZ     argbLoop
argbDone:
	VZEROUPPER
	RET

DATA ·argbShuffle<>+0(SB)/8, $0x0704050603000102
DATA ·argbShuffle<>+8(SB)/8, $0x0f0c0d0e0b08090a
DATA ·argbShuffle<>+16(SB)/8, $0x0704050603000102
DATA ·argbShuffle<>+24(SB)/8, $0x0f0c0d0e0b08090a
GLOBL ·argbShuffle<>(SB), RODATA|NOPTR, $32
