//go:build riscv64 && !purego

#include "textflag.h"

// 16x16 内部块预测代价搜索与残差填充的 RVV 实现，结果与 Go 标量实现逐位一致。
//
// 每块 16 像素宽，一行 64 字节，按 16 字节（4 像素）一段处理；块必须落在内部
// （x0>0, y0>0, x1<width），左邻、上邻与左上邻的读取才都在界内。
//
// 向量类型固定为 e16/m2、vl=16（V 扩展保证 VLEN≥128，因此 VLMAX=VLEN/8≥16）：
// 每段 16 个字节先以 e8 载入（EEW=8 时 EMUL=1），再用 VZEXTVF2 零扩展成 16 个
// int16 通道，顺序为 lane 4p+c = 第 p 个像素的第 c 个字节。所有预测模式在这个
// 通道布局上逐字节运算（加减在 int16 里做不会溢出，结果再按 255 取模得到按模
// 256 的残差），代价累加在同宽度的 16 位通道里（每通道最多 64 段 * 255 =
// 16320），最后用 VWREDSUMUVS 无符号宽化归约成 32 位总和。
//
// RVV implementations of the 16x16 interior block predictor cost search and
// residual fill, bit-for-bit identical to the Go scalar implementation.
//
// Blocks are 16 pixels wide and 64 bytes per row, processed as 16 byte (four
// pixel) chunks; the block must be interior (x0>0, y0>0, x1<width) so the
// left, top and top left loads stay in bounds.
//
// The vector type is fixed at e16/m2 with vl=16 (the V extension guarantees
// VLEN >= 128, so VLMAX = VLEN/8 >= 16): each 16 byte chunk loads as e8
// elements (EMUL=1 for EEW=8) and widens to sixteen int16 lanes with
// VZEXTVF2, laid out as lane 4p+c = byte c of pixel p. Every predictor mode
// works byte-wise on this layout (adds and subtracts fit in int16, and masking
// with 255 yields the modulo 256 residual); costs accumulate in int16 lanes of
// the same width (at most 64 chunks * 255 = 16320 per lane) and a final
// unsigned widening reduction VWREDSUMUVS sums them into a 32 bit total.

// 把 (XR) 指向的 16 个字节零扩展进 e16 目的组（EMUL=2，必须偶对齐）。
// Zero-extend the sixteen bytes at (XR) into an e16 destination group
// (EMUL=2, must be even aligned).
#define LOAD16(XR, DST) \
	VLE8V (XR), V18 \
	VZEXTVF2 V18, DST

// 模式 7：average2(left, top) = floor((left + top) / 2)，逐字节。
// Mode 7: average2(left, top) = floor((left + top) / 2) per byte.
#define P7 \
	VADDVV V8, V6, V12 \
	VSRLVI $1, V12, V12

// 模式 11：pl = 每像素 sum|top - topLeft|，pt = sum|left - topLeft|，pl < pt
// 取左邻，否则取上邻。通道和用两次 VSLIDEDOWN 加 1、加 2 再相加得到（lane k
// 持有 k..k+3 四个通道之和，像素结果落在 lane 0、4、8、12），再用 VRGATHER
// 把判定掩码广播到该像素的四个通道上。
// Mode 11: pl = per pixel sum|top - topLeft|, pt = sum|left - topLeft|; left
// wins when pl < pt, top otherwise. The channel sums come from two
// VSLIDEDOWN steps by 1 and 2 with adds (lane k holds the sum of lanes
// k..k+3, so pixel sums sit at lanes 0, 4, 8 and 12); VRGATHER then broadcasts
// the decision mask to the four channels of each pixel.
#define P11 \
	VMAXVV V10, V8, V12 \
	VMINVV V10, V8, V14 \
	VSUBVV V14, V12, V12 \
	VSLIDEDOWNVI $1, V12, V14 \
	VADDVV V14, V12, V12 \
	VSLIDEDOWNVI $2, V12, V14 \
	VADDVV V14, V12, V12 \
	VMAXVV V10, V6, V14 \
	VMINVV V10, V6, V16 \
	VSUBVV V16, V14, V14 \
	VSLIDEDOWNVI $1, V14, V16 \
	VADDVV V16, V14, V14 \
	VSLIDEDOWNVI $2, V14, V16 \
	VADDVV V16, V14, V14 \
	VSUBVV V14, V12, V16 \
	VSRAVI $15, V16, V16 \
	VRGATHERVV V20, V16, V26 \
	VXORVV V6, V8, V12 \
	VANDVV V26, V12, V12 \
	VXORVV V12, V8, V12

// 模式 12：逐字节 clamp(left + top - topLeft, 0, 255)。
// Mode 12: byte-wise clamp(left + top - topLeft, 0, 255).
#define P12 \
	VADDVV V8, V6, V12 \
	VSUBVV V10, V12, V12 \
	VMAXVX X28, V12, V12 \
	VMINVX X29, V12, V12

// 模式 13：avg = average2(left, top)，逐字节 clamp(avg + (avg - topLeft)/2,
// 0, 255)，除法向零截断：负数奇数先加一变成偶数再算术右移一位。
// Mode 13: avg = average2(left, top), byte-wise clamp(avg + (avg - topLeft)/2,
// 0, 255); division truncates toward zero: a negative odd difference gets one
// added to become even, then an arithmetic shift right by one.
#define P13 \
	VADDVV V8, V6, V12 \
	VSRLVI $1, V12, V12 \
	VSUBVV V10, V12, V14 \
	VSRAVI $15, V14, V16 \
	VANDVI $1, V16, V16 \
	VADDVV V16, V14, V14 \
	VSRAVI $1, V14, V14 \
	VADDVV V14, V12, V12 \
	VMAXVX X28, V12, V12 \
	VMINVX X29, V12, V12

// 代价内核里一段的残差与累加：V4 是源，预测结果在 V12，V2 是 int16 累加器。
// Residual and accumulation of one chunk in the cost kernel: V4 is the source,
// the prediction is in V12 and V2 is the int16 accumulator.
#define CACC \
	VSUBVV V12, V4, V12 \
	VANDVX X29, V12, V12 \
	VADDVV V12, V2, V2

#define C0 \
	LOAD16(X14, V4) \
	VSUBVV V22, V4, V12 \
	VANDVX X29, V12, V12 \
	VADDVV V12, V2, V2

#define C1 \
	LOAD16(X14, V4) \
	LOAD16(X24, V6) \
	VSUBVV V6, V4, V12 \
	VANDVX X29, V12, V12 \
	VADDVV V12, V2, V2

#define C2 \
	LOAD16(X14, V4) \
	LOAD16(X15, V8) \
	VSUBVV V8, V4, V12 \
	VANDVX X29, V12, V12 \
	VADDVV V12, V2, V2

#define C7 \
	LOAD16(X14, V4) \
	LOAD16(X24, V6) \
	LOAD16(X15, V8) \
	P7 \
	CACC

#define C11 \
	LOAD16(X14, V4) \
	LOAD16(X24, V6) \
	LOAD16(X15, V8) \
	LOAD16(X25, V10) \
	P11 \
	CACC

#define C12 \
	LOAD16(X14, V4) \
	LOAD16(X24, V6) \
	LOAD16(X15, V8) \
	LOAD16(X25, V10) \
	P12 \
	CACC

#define C13 \
	LOAD16(X14, V4) \
	LOAD16(X24, V6) \
	LOAD16(X15, V8) \
	LOAD16(X25, V10) \
	P13 \
	CACC

// 残差内核只需预测结果：各模式把 0..255 的预测值放进 V12。
// The residual kernel only needs the prediction: every mode leaves the
// predicted bytes (0..255) in V12.
#define R0 \
	VMVVV V22, V12

#define R1 \
	LOAD16(X18, V6) \
	VMVVV V6, V12

#define R2 \
	LOAD16(X17, V8) \
	VMVVV V8, V12

#define R7 \
	LOAD16(X18, V6) \
	LOAD16(X17, V8) \
	P7

#define R11 \
	LOAD16(X18, V6) \
	LOAD16(X17, V8) \
	LOAD16(X19, V10) \
	P11

#define R12 \
	LOAD16(X18, V6) \
	LOAD16(X17, V8) \
	LOAD16(X19, V10) \
	P12

#define R13 \
	LOAD16(X18, V6) \
	LOAD16(X17, V8) \
	LOAD16(X19, V10) \
	P13

// 代价内核里一个模式的完整循环：rows 行、每行四段，归约后写到 out 的第 off
// 个字节偏移处（int 为 64 位，32 位代价符号扩展后仍是正数）。
// The full cost loop of one mode: rows rows of four chunks, reduced and stored
// to the out element at byte offset off (int is 64 bit; the 32 bit cost
// sign-extends to the same positive value).
#define COST_RVV(ROW, CHUNK, BODY, OFF) \
	VXORVV V2, V2, V2 \
	MOV X10, X14 \
	SUB X11, X14, X15 \
	ADDI $-4, X14, X24 \
	ADDI $-4, X15, X25 \
	MOV X12, X17 \
ROW: \
	MOV $4, X16 \
CHUNK: \
	BODY \
	ADDI $16, X14, X14 \
	ADDI $16, X15, X15 \
	ADDI $16, X24, X24 \
	ADDI $16, X25, X25 \
	ADDI $-1, X16, X16 \
	BNEZ X16, CHUNK \
	ADD X26, X14, X14 \
	ADD X26, X15, X15 \
	ADD X26, X24, X24 \
	ADD X26, X25, X25 \
	ADDI $-1, X17, X17 \
	BNEZ X17, ROW \
	VWREDSUMUVS V24, V2, V26 \
	VSETIVLI $1, E32, M1, TA, MA, X0 \
	VMVXS V26, X23 \
	MOV X23, OFF(X13) \
	VSETIVLI $16, E16, M2, TA, MA, X0

// 残差内核里一个模式的完整循环：每段先窄化预测字节，再与源字节按模 256 相减
// 写进 dst 行。
// The full residual loop of one mode: each chunk narrows the predicted bytes,
// subtracts them from the source bytes modulo 256 and stores to the dst row.
#define RES_RVV(ROW, CHUNK, BODY) \
	MOV X11, X15 \
	MOV X12, X16 \
	SUB X13, X16, X17 \
	ADDI $-4, X16, X18 \
	ADDI $-4, X17, X19 \
	ADDI $-64, X13, X22 \
	MOV X14, X21 \
ROW: \
	MOV $4, X20 \
CHUNK: \
	BODY \
	VSETIVLI $16, E8, M1, TA, MA, X0 \
	VNSRLWI $0, V12, V18 \
	VLE8V (X16), V19 \
	VSUBVV V18, V19, V19 \
	VSE8V V19, (X15) \
	VSETIVLI $16, E16, M2, TA, MA, X0 \
	ADDI $16, X15, X15 \
	ADDI $16, X16, X16 \
	ADDI $16, X17, X17 \
	ADDI $16, X18, X18 \
	ADDI $16, X19, X19 \
	ADDI $-1, X20, X20 \
	BNEZ X20, CHUNK \
	ADD X22, X15, X15 \
	ADD X22, X16, X16 \
	ADD X22, X17, X17 \
	ADD X22, X18, X18 \
	ADD X22, X19, X19 \
	ADDI $-1, X21, X21 \
	BNEZ X21, ROW \
	RET

// func predictorCostsBlockRVV(pix *uint32, stride, rows int, out *[7]int)
TEXT ·predictorCostsBlockRVV(SB), NOSPLIT, $0-32
	MOV  pix+0(FP), X10
	MOV  stride+8(FP), X11
	MOV  rows+16(FP), X12
	MOV  out+24(FP), X13
	VSETIVLI $16, E16, M2, TA, MA, X0
	VXORVV V24, V24, V24 // 归约初值 0 / reduction seed
	MOV  $0, X28
	MOV  $255, X29
	MOV  $·predBlackRVV(SB), X23
	VLE16V (X23), V22 // 模式 0 的常量预测 / constant prediction of mode 0
	MOV  $·predIdxRVV(SB), X23
	VLE16V (X23), V20 // 模式 11 的广播索引 / broadcast indices of mode 11
	ADDI $-64, X11, X26

	COST_RVV(m0row, m0chunk, C0, 0)
	COST_RVV(m1row, m1chunk, C1, 8)

	// 模式 0 与 1 任一为零时代价不可能更小，其余模式与标量实现一样返回零。
	// When mode 0 or 1 costs zero no later mode can be smaller; the remaining
	// costs are zero as in the scalar implementation.
	MOV  0(X13), X23
	BEQZ X23, emptyTail
	MOV  8(X13), X23
	BNEZ X23, costsRest
emptyTail:
	MOV  $0, X24
	MOV  X24, 16(X13)
	MOV  X24, 24(X13)
	MOV  X24, 32(X13)
	MOV  X24, 40(X13)
	MOV  X24, 48(X13)
	RET

costsRest:
	COST_RVV(m2row, m2chunk, C2, 16)
	COST_RVV(m7row, m7chunk, C7, 24)
	COST_RVV(m11row, m11chunk, C11, 32)
	COST_RVV(m12row, m12chunk, C12, 40)
	COST_RVV(m13row, m13chunk, C13, 48)
	RET

// func predictorResidualBlockRVV(mode int, dst, src *uint32, strideBytes, rows int)
TEXT ·predictorResidualBlockRVV(SB), NOSPLIT, $0-40
	MOV  mode+0(FP), X10
	MOV  dst+8(FP), X11
	MOV  src+16(FP), X12
	MOV  strideBytes+24(FP), X13
	MOV  rows+32(FP), X14
	VSETIVLI $16, E16, M2, TA, MA, X0
	MOV  $0, X28
	MOV  $255, X29
	MOV  $·predBlackRVV(SB), X25
	VLE16V (X25), V22
	MOV  $·predIdxRVV(SB), X25
	VLE16V (X25), V20

	BEQZ X10, rmode0
	MOV  $1, X25
	BEQ  X10, X25, rmode1
	MOV  $2, X25
	BEQ  X10, X25, rmode2
	MOV  $7, X25
	BEQ  X10, X25, rmode7
	MOV  $11, X25
	BEQ  X10, X25, rmode11
	MOV  $12, X25
	BEQ  X10, X25, rmode12
	JMP  rmode13

rmode0:
	RES_RVV(r0row, r0chunk, R0)
rmode1:
	RES_RVV(r1row, r1chunk, R1)
rmode2:
	RES_RVV(r2row, r2chunk, R2)
rmode7:
	RES_RVV(r7row, r7chunk, R7)
rmode11:
	RES_RVV(r11row, r11chunk, R11)
rmode12:
	RES_RVV(r12row, r12chunk, R12)
rmode13:
	RES_RVV(r13row, r13chunk, R13)

// 模式常量：0xff000000 展开成 16 个通道 [0,0,0,255] 重复四次；模式 11 的
// 广播索引把 lane 4p 的判定掩码复制到该像素的四个通道。
// Mode constants: 0xff000000 expands to the sixteen lanes [0,0,0,255] repeated
// four times; the mode 11 broadcast indices copy the decision mask at lane 4p
// to the four channels of that pixel.
GLOBL ·predBlackRVV(SB), RODATA|NOPTR, $32
DATA ·predBlackRVV+0(SB)/2, $0
DATA ·predBlackRVV+2(SB)/2, $0
DATA ·predBlackRVV+4(SB)/2, $0
DATA ·predBlackRVV+6(SB)/2, $255
DATA ·predBlackRVV+8(SB)/2, $0
DATA ·predBlackRVV+10(SB)/2, $0
DATA ·predBlackRVV+12(SB)/2, $0
DATA ·predBlackRVV+14(SB)/2, $255
DATA ·predBlackRVV+16(SB)/2, $0
DATA ·predBlackRVV+18(SB)/2, $0
DATA ·predBlackRVV+20(SB)/2, $0
DATA ·predBlackRVV+22(SB)/2, $255
DATA ·predBlackRVV+24(SB)/2, $0
DATA ·predBlackRVV+26(SB)/2, $0
DATA ·predBlackRVV+28(SB)/2, $0
DATA ·predBlackRVV+30(SB)/2, $255

GLOBL ·predIdxRVV(SB), RODATA|NOPTR, $32
DATA ·predIdxRVV+0(SB)/2, $0
DATA ·predIdxRVV+2(SB)/2, $0
DATA ·predIdxRVV+4(SB)/2, $0
DATA ·predIdxRVV+6(SB)/2, $0
DATA ·predIdxRVV+8(SB)/2, $4
DATA ·predIdxRVV+10(SB)/2, $4
DATA ·predIdxRVV+12(SB)/2, $4
DATA ·predIdxRVV+14(SB)/2, $4
DATA ·predIdxRVV+16(SB)/2, $8
DATA ·predIdxRVV+18(SB)/2, $8
DATA ·predIdxRVV+20(SB)/2, $8
DATA ·predIdxRVV+22(SB)/2, $8
DATA ·predIdxRVV+24(SB)/2, $12
DATA ·predIdxRVV+26(SB)/2, $12
DATA ·predIdxRVV+28(SB)/2, $12
DATA ·predIdxRVV+30(SB)/2, $12
