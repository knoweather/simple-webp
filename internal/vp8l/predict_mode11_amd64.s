//go:build amd64 && !purego

#include "textflag.h"

// 预测器模式 11（Select）一段像素的内核，与 predictMode11RowScalar 逐像素一致。
//
// 每像素的判断：比较上边像素 t 与左边像素 l 各自到左上像素 tl 的曼哈顿距离，
// 左边更远（|t-tl| < |l-tl|）时取左边，否则取上边（平局取上边）。两个距离
// 都用一条 VPSADBW 直接算出来：它把两个 XMM 里各 8 个字节的绝对差求和放进
// 16 位结果，像素只占低 4 个字节、其余为零，正好是四通道绝对值之和。比较后
// 把掩码摊成 32 位交给 VBLENDVPS 选像素。重建值是残差与预测值的逐字节模 256
// 相加，正好是一条 VPADDB。
//
// 汇编内核不需要 AVX2：全部是 SSE2/SSE4.1 指令的 VEX 编码（128 位，VEX 会
// 自动清掉上半寄存器）。
//
// Assembly kernel for one run of predictor mode 11 (Select) pixels, matching
// predictMode11RowScalar pixel for pixel.
//
// Per pixel: compare the Manhattan distances of the top pixel t and the left
// pixel l to the top-left pixel tl; the left pixel wins when |t-tl| < |l-tl|,
// the top pixel otherwise (a tie picks the top). Both distances come straight
// from one VPSADBW each: it sums the absolute byte differences of two XMM
// registers into a 16-bit result, and with a pixel in the low four bytes and
// zeroes above that is exactly the sum over the four channels. After the
// compare the mask spreads to 32 bits for VBLENDVPS to pick the pixel. The
// reconstructed value is the residual plus the prediction byte by byte modulo
// 256, exactly one VPADDB.
//
// The kernel does not need AVX2: everything is VEX encoded 128-bit SSE2/SSE4.1
// (VEX zeroes the upper halves for free).
//
// func predictMode11RowAsm(row, prev *uint32, n int)
TEXT ·predictMode11RowAsm(SB), NOSPLIT, $0-24
	MOVQ row+0(FP), DI
	MOVQ prev+8(FP), SI
	MOVQ n+16(FP), CX

	VMOVD -4(DI), X4 // left = row[-1]

m11loop:
	VMOVD   0(SI), X5  // t = prev[x]
	VMOVD   -4(SI), X6 // tl = prev[x-1]
	VPSADBW X6, X5, X8  // dt = dist(t, tl)
	VPSADBW X6, X4, X10 // dl = dist(l, tl)
	VPCMPGTW X8, X10, X8 // dl > dt ?
	VPSLLD  $16, X8, X8
	VPSRAD  $31, X8, X8
	VBLENDVPS X8, X4, X5, X10
	VMOVD   0(DI), X7 // residual
	VPADDB  X7, X10, X4
	VMOVD   X4, 0(DI)
	ADDQ    $4, DI
	ADDQ    $4, SI
	DECQ    CX
	JNZ     m11loop

	VZEROUPPER
	RET
