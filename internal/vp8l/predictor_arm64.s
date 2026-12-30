//go:build arm64 && !purego

#include "textflag.h"

// 16x16 内部块预测代价搜索与残差填充的 NEON 实现，结果与 Go 标量实现逐位一致。
//
// 每块 16 像素宽，一行 64 字节，按 16 字节（4 像素）一段处理；块必须落在内部
// （x0>0, y0>0, x1<width），左邻、上邻与左上邻的读取才都在界内。
//
// 每个像素的代价是四个通道按模 256 相减后的字节之和。逐字节的残差先用
// VSUB .B16 得到 16 字节，再零扩展成两组 8 个 int16 通道累加（每组通道最多
// 累加 64 次 * 255 = 16320，不会溢出），循环结束后再宽化成 int32 求和，得到
// 与标量一致的代价值和。
//
// NEON implementations of the 16x16 interior block predictor cost search and
// residual fill, bit-for-bit identical to the Go scalar implementation.
//
// Blocks are 16 pixels wide and 64 bytes per row, processed as 16 byte (four
// pixel) chunks; the block must be interior (x0>0, y0>0, x1<width) so the
// left, top and top left loads stay in bounds.
//
// The cost of one pixel is the sum of its four channel differences modulo 256.
// The byte-wise residual comes from VSUB .B16; the sixteen bytes then widen to
// two groups of eight int16 accumulators (at most 64 * 255 = 16320 per lane,
// no overflow) and widen once more to int32 after the loops for the final sum,
// matching the scalar cost value.

// 各模式对 16 字节一段（4 像素）算出的残差放在 V19：
// V0 = 源，V1 = 左邻，V2 = 上邻，V3 = 左上邻。
// The residual of one 16 byte chunk (four pixels) lands in V19 for every
// mode: V0 = source, V1 = left, V2 = top, V3 = top left.

#define CHUNK0 \
	VLD1 (R4), [V0.B16] \
	VSUB V24.B16, V0.B16, V19.B16

#define CHUNK1 \
	VLD1 (R4), [V0.B16] \
	VLD1 (R10), [V1.B16] \
	VSUB V1.B16, V0.B16, V19.B16

#define CHUNK2 \
	VLD1 (R4), [V0.B16] \
	VLD1 (R5), [V2.B16] \
	VSUB V2.B16, V0.B16, V19.B16

#define CHUNK7 \
	VLD1 (R4), [V0.B16] \
	VLD1 (R10), [V1.B16] \
	VLD1 (R5), [V2.B16] \
	VUHADD V1.B16, V2.B16, V19.B16 \
	VSUB V19.B16, V0.B16, V19.B16

// 模式 11：pl = 每像素 sum|top - topLeft|，pt = sum|left - topLeft|，pl < pt
// 取左邻，否则取上邻。字节绝对差用 VUMAX/VUMIN/VSUB 得到，低 8 与高 8 字节
// 各宽化成 8 个 uint16 通道，两次 VADDP 成对相加得到每个像素（4 字节）的
// 通道和，再宽化成 4 个 int32 通道比较。
// Mode 11: pl = per pixel sum|top - topLeft|, pt = sum|left - topLeft|; left
// wins when pl < pt, top otherwise. Byte-wise absolute differences come from
// VUMAX/VUMIN/VSUB; the low and high eight bytes widen to eight uint16 lanes
// each, two VADDP steps sum pairwise to give the channel sum of each pixel
// (four bytes), and the sums widen to four int32 lanes for the comparison.
#define CHUNK11 \
	VLD1 (R4), [V0.B16] \
	VLD1 (R10), [V1.B16] \
	VLD1 (R5), [V2.B16] \
	VLD1 (R11), [V3.B16] \
	VUMAX V3.B16, V2.B16, V20.B16 \
	VUMIN V3.B16, V2.B16, V21.B16 \
	VSUB V21.B16, V20.B16, V20.B16 \
	VUSHLL $0, V20.B8, V21.H8 \
	VUSHLL2 $0, V20.B16, V22.H8 \
	VADDP V22.H8, V21.H8, V21.H8 \
	VADDP V21.H8, V21.H8, V21.H8 \
	VUSHLL $0, V21.H4, V20.S4 \
	VUMAX V3.B16, V1.B16, V21.B16 \
	VUMIN V3.B16, V1.B16, V22.B16 \
	VSUB V22.B16, V21.B16, V21.B16 \
	VUSHLL $0, V21.B8, V22.H8 \
	VUSHLL2 $0, V21.B16, V23.H8 \
	VADDP V23.H8, V22.H8, V22.H8 \
	VADDP V22.H8, V22.H8, V22.H8 \
	VUSHLL $0, V22.H4, V21.S4 \
	VCMGT V20.S4, V21.S4, V23.S4 \
	VAND V23.B16, V1.B16, V20.B16 \
	VBIC V23.B16, V2.B16, V21.B16 \
	VORR V21.B16, V20.B16, V19.B16 \
	VSUB V19.B16, V0.B16, V19.B16

// 模式 12：逐字节 clamp(left + top - topLeft, 0, 255)。低 8 字节与高 8 字节
// 各宽化成 8 个 int16 通道算加减与钳位，再用 VXTN/VXTN2 窄回 16 字节。
// Mode 12: byte-wise clamp(left + top - topLeft, 0, 255). The low and high
// eight bytes each widen to eight int16 lanes for the add, subtract and
// clamp, then VXTN/VXTN2 narrow them back to sixteen bytes.
#define CHUNK12 \
	VLD1 (R4), [V0.B16] \
	VLD1 (R10), [V1.B16] \
	VLD1 (R5), [V2.B16] \
	VLD1 (R11), [V3.B16] \
	VUSHLL $0, V1.B8, V20.H8 \
	VUSHLL $0, V2.B8, V21.H8 \
	VADD V21.H8, V20.H8, V20.H8 \
	VUSHLL $0, V3.B8, V22.H8 \
	VSUB V22.H8, V20.H8, V20.H8 \
	VSMAX V26.H8, V20.H8, V20.H8 \
	VSMIN V27.H8, V20.H8, V20.H8 \
	VUSHLL2 $0, V1.B16, V21.H8 \
	VUSHLL2 $0, V2.B16, V22.H8 \
	VADD V22.H8, V21.H8, V21.H8 \
	VUSHLL2 $0, V3.B16, V23.H8 \
	VSUB V23.H8, V21.H8, V21.H8 \
	VSMAX V26.H8, V21.H8, V21.H8 \
	VSMIN V27.H8, V21.H8, V21.H8 \
	VXTN V20.H8, V19.B8 \
	VXTN2 V21.H8, V19.B16 \
	VSUB V19.B16, V0.B16, V19.B16

// 模式 13：avg = average2(left, top)，逐字节 clamp(avg + (avg - topLeft)/2,
// 0, 255)，除法向零截断：负数奇数先加一变成偶数再算术右移一位。
// Mode 13: avg = average2(left, top), byte-wise clamp(avg + (avg - topLeft)/2,
// 0, 255); division truncates toward zero: a negative odd difference gets one
// added to become even, then an arithmetic shift right by one.
#define CHUNK13 \
	VLD1 (R4), [V0.B16] \
	VLD1 (R10), [V1.B16] \
	VLD1 (R5), [V2.B16] \
	VLD1 (R11), [V3.B16] \
	VUHADD V1.B16, V2.B16, V23.B16 \
	VUSHLL $0, V23.B8, V20.H8 \
	VUSHLL $0, V3.B8, V21.H8 \
	VSUB V21.H8, V20.H8, V21.H8 \
	VSSHR $15, V21.H8, V22.H8 \
	VAND V28.B16, V22.B16, V22.B16 \
	VADD V22.H8, V21.H8, V21.H8 \
	VSSHR $1, V21.H8, V21.H8 \
	VADD V21.H8, V20.H8, V20.H8 \
	VSMAX V26.H8, V20.H8, V20.H8 \
	VSMIN V27.H8, V20.H8, V20.H8 \
	VUSHLL2 $0, V23.B16, V21.H8 \
	VUSHLL2 $0, V3.B16, V22.H8 \
	VSUB V22.H8, V21.H8, V22.H8 \
	VSSHR $15, V22.H8, V10.H8 \
	VAND V28.B16, V10.B16, V10.B16 \
	VADD V10.H8, V22.H8, V22.H8 \
	VSSHR $1, V22.H8, V22.H8 \
	VADD V22.H8, V21.H8, V21.H8 \
	VSMAX V26.H8, V21.H8, V21.H8 \
	VSMIN V27.H8, V21.H8, V21.H8 \
	VXTN V20.H8, V19.B8 \
	VXTN2 V21.H8, V19.B16 \
	VSUB V19.B16, V0.B16, V19.B16

#define ACC_COST \
	VUSHLL $0, V19.B8, V20.H8 \
	VADD V20.H8, V16.H8, V16.H8 \
	VUSHLL2 $0, V19.B16, V21.H8 \
	VADD V21.H8, V17.H8, V17.H8

// 一个模式的完整代价循环：rows 行、每行四段，结果求和后写到 out 的第 off
// 个元素（int 为 64 位，32 位代价零扩展即可）。
// The full cost loop of one mode: rows rows of four chunks each, reduced and
// stored to the out element at byte offset off (int is 64 bit; the 32 bit cost
// zero-extends).
#define COST_MODE(ROW, CHUNKLABEL, BODY, OFF) \
	VEOR V16.B16, V16.B16, V16.B16 \
	VEOR V17.B16, V17.B16, V17.B16 \
	MOVD R0, R4 \
	SUB R1, R4, R5 \
	SUB $4, R4, R10 \
	SUB $4, R5, R11 \
	SUB $64, R1, R13 \
	MOVD R2, R7 \
ROW: \
	MOVD $4, R6 \
CHUNKLABEL: \
	BODY \
	ACC_COST \
	ADD $16, R4, R4 \
	ADD $16, R5, R5 \
	ADD $16, R10, R10 \
	ADD $16, R11, R11 \
	SUB $1, R6, R6 \
	CBNZ R6, CHUNKLABEL \
	ADD R13, R4, R4 \
	ADD R13, R5, R5 \
	ADD R13, R10, R10 \
	ADD R13, R11, R11 \
	SUB $1, R7, R7 \
	CBNZ R7, ROW \
	VUSHLL $0, V16.H4, V20.S4 \
	VUSHLL2 $0, V16.H8, V21.S4 \
	VUSHLL $0, V17.H4, V22.S4 \
	VUSHLL2 $0, V17.H8, V23.S4 \
	VADD V21.S4, V20.S4, V20.S4 \
	VADD V23.S4, V22.S4, V22.S4 \
	VADD V22.S4, V20.S4, V20.S4 \
	VADDV V20.S4, V20 \
	VMOV V20.S[0], R9 \
	MOVD R9, OFF(R3)

// 残差内核一个模式的完整循环：源行的残差写到 dst 行，行步长为 strideBytes。
// The full residual loop of one mode: the residual of each source row goes to
// the dst row, with strideBytes between rows.
#define RES_MODE(ROW, CHUNKLABEL, BODY) \
	MOVD R0, R6 \
	MOVD R1, R4 \
	SUB R2, R4, R5 \
	SUB $4, R4, R10 \
	SUB $4, R5, R11 \
	SUB $64, R2, R13 \
	MOVD R3, R12 \
ROW: \
	MOVD $4, R7 \
CHUNKLABEL: \
	BODY \
	VST1 [V19.B16], (R6) \
	ADD $16, R4, R4 \
	ADD $16, R5, R5 \
	ADD $16, R10, R10 \
	ADD $16, R11, R11 \
	ADD $16, R6, R6 \
	SUB $1, R7, R7 \
	CBNZ R7, CHUNKLABEL \
	ADD R13, R4, R4 \
	ADD R13, R5, R5 \
	ADD R13, R10, R10 \
	ADD R13, R11, R11 \
	ADD R13, R6, R6 \
	SUB $1, R12, R12 \
	CBNZ R12, ROW \
	RET

// 七个模式的常量：0xff000000 广播成 S4（小端字节为 [0,0,0,255]），以及
// H8 里的 0、255 与 1。
// Constants of the seven modes: 0xff000000 broadcast to S4 (bytes [0,0,0,255]
// little-endian), and zero, 255 and one in H8.
#define PRED_CONSTS \
	MOVD $0xff000000, R4 \
	VDUP R4, V24.S4 \
	VEOR V26.B16, V26.B16, V26.B16 \
	MOVD $255, R4 \
	VDUP R4, V27.H8 \
	MOVD $1, R4 \
	VDUP R4, V28.H8

// func predictorCostsBlockNEON(pix *uint32, stride, rows int, out *[7]int)
TEXT ·predictorCostsBlockNEON(SB), NOSPLIT, $0-32
	MOVD pix+0(FP), R0
	MOVD stride+8(FP), R1
	MOVD rows+16(FP), R2
	MOVD out+24(FP), R3
	PRED_CONSTS

	COST_MODE(m0row, m0chunk, CHUNK0, 0)
	COST_MODE(m1row, m1chunk, CHUNK1, 8)

	// 模式 0 与 1 任一为零时代价不可能更小，其余模式与标量实现一样返回零。
	// When mode 0 or 1 costs zero no later mode can be smaller; the remaining
	// costs are zero as in the scalar implementation.
	MOVD 0(R3), R4
	CBZ  R4, emptyTail
	MOVD 8(R3), R4
	CBNZ R4, costsRest
emptyTail:
	MOVD $0, R4
	STP (R4, R4), 16(R3)
	STP (R4, R4), 32(R3)
	MOVD R4, 48(R3)
	RET

costsRest:
	COST_MODE(m2row, m2chunk, CHUNK2, 16)
	COST_MODE(m7row, m7chunk, CHUNK7, 24)
	COST_MODE(m11row, m11chunk, CHUNK11, 32)
	COST_MODE(m12row, m12chunk, CHUNK12, 40)
	COST_MODE(m13row, m13chunk, CHUNK13, 48)
	RET

// func predictorResidualBlockNEON(mode int, dst, src *uint32, strideBytes, rows int)
TEXT ·predictorResidualBlockNEON(SB), NOSPLIT, $0-40
	MOVD mode+0(FP), R8
	MOVD dst+8(FP), R0
	MOVD src+16(FP), R1
	MOVD strideBytes+24(FP), R2
	MOVD rows+32(FP), R3
	PRED_CONSTS

	CMP $0, R8
	BEQ rmode0
	CMP $1, R8
	BEQ rmode1
	CMP $2, R8
	BEQ rmode2
	CMP $7, R8
	BEQ rmode7
	CMP $11, R8
	BEQ rmode11
	CMP $12, R8
	BEQ rmode12
	B rmode13

rmode0:
	RES_MODE(r0row, r0chunk, CHUNK0)
rmode1:
	RES_MODE(r1row, r1chunk, CHUNK1)
rmode2:
	RES_MODE(r2row, r2chunk, CHUNK2)
rmode7:
	RES_MODE(r7row, r7chunk, CHUNK7)
rmode11:
	RES_MODE(r11row, r11chunk, CHUNK11)
rmode12:
	RES_MODE(r12row, r12chunk, CHUNK12)
rmode13:
	RES_MODE(r13row, r13chunk, CHUNK13)
