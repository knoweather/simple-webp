//go:build riscv64 && !purego

#include "textflag.h"

// 4x4 正向 DCT 与 16x16 SAD 的 RVV 实现，结果与标量版本逐位一致。
//
// 正向变换把整个 4x4 块放进一个 e32/m4 向量（16 个通道，lane 4r+c 为第 r 行
// 第 c 列）。第一趟列变换用 VSLIDEDOWN 把第 1..3 行移到 lane 0..3 当作
// x1..x3，算出的四行结果先按原样留在 lane 0..3，再用 VSLIDEUP 拼回 4x4 布局；
// 随后 VRGATHERVV 做转置，第二趟对转置后的块做同样的列变换（即对原块逐行做
// 变换），再拼回布局、加一右移一位写回。
//
// RVV implementations of the 4x4 forward DCT and the 16x16 SAD, bit-for-bit
// identical to the scalar versions.
//
// The forward transform keeps the whole 4x4 block in one e32/m4 vector (16
// lanes, lane 4r+c holds row r, column c). The first pass slides rows 1..3
// down to lanes 0..3 to serve as x1..x3, leaves the four results in lanes
// 0..3 and folds them back into the 4x4 layout with VSLIDEUP. VRGATHERVV then
// transposes the block, the second pass repeats the column transform on the
// transposed block (which is the per-row transform of the original), and the
// result is folded back, rounded with (v+1)>>1 and stored.

// func fdct4x4RVV(blk *[16]int32)
TEXT ·fdct4x4RVV(SB), NOSPLIT, $0-8
	MOV blk+0(FP), X10
	VSETIVLI $16, E32, M4, TA, MA, X0
	MOV $85627, X11 // C1
	MOV $35468, X12 // C2
	VLE32V (X10), V0 // 整个块 / the whole block

	// ---- 第一趟：列变换 / first pass: columns ----
	VSLIDEDOWNVI $4, V0, V4
	VSLIDEDOWNVI $8, V0, V8
	VSLIDEDOWNVI $12, V0, V12
	VADDVV V0, V12, V16
	VSUBVV V12, V0, V20
	VADDVV V4, V8, V24
	VSUBVV V8, V4, V28
	VADDVV V24, V16, V0
	VSUBVV V24, V16, V4
	VMULVX X11, V20, V8
	VMULVX X12, V28, V12
	VADDVV V12, V8, V8
	VSRAVI $16, V8, V8
	VMULVX X12, V20, V12
	VMULVX X11, V28, V20
	VSUBVV V20, V12, V12
	VSRAVI $16, V12, V12
	MOV $·laneMaskRVV(SB), X13
	VLE32V (X13), V24
	VANDVV V24, V0, V0
	VANDVV V24, V4, V4
	VANDVV V24, V8, V8
	VANDVV V24, V12, V12
	VXORVV V16, V16, V16
	VSLIDEUPVI $4, V8, V16
	VADDVV V16, V0, V0
	VXORVV V16, V16, V16
	VSLIDEUPVI $8, V4, V16
	VADDVV V16, V0, V0
	VXORVV V16, V16, V16
	VSLIDEUPVI $12, V12, V16
	VADDVV V16, V0, V0

	// ---- 转置 / transpose ----
	MOV $·idxTransposeRVV(SB), X14
	VLE32V (X14), V20
	VRGATHERVV V20, V0, V4

	// ---- 第二趟：行变换 / second pass: rows ----
	VSLIDEDOWNVI $4, V4, V0
	VSLIDEDOWNVI $8, V4, V8
	VSLIDEDOWNVI $12, V4, V12
	VADDVV V4, V12, V16
	VSUBVV V12, V4, V20
	VADDVV V0, V8, V24
	VSUBVV V8, V0, V0
	VADDVV V24, V16, V4
	VSUBVV V24, V16, V8
	VMULVX X11, V20, V12
	VMULVX X12, V0, V28
	VADDVV V28, V12, V12
	VSRAVI $16, V12, V12
	VMULVX X12, V20, V28
	VMULVX X11, V0, V20
	VSUBVV V20, V28, V28
	VSRAVI $16, V28, V28
	VLE32V (X13), V24
	VANDVV V24, V4, V4
	VANDVV V24, V8, V8
	VANDVV V24, V12, V12
	VANDVV V24, V28, V28
	VXORVV V16, V16, V16
	VSLIDEUPVI $4, V12, V16
	VADDVV V16, V4, V4
	VXORVV V16, V16, V16
	VSLIDEUPVI $8, V8, V16
	VADDVV V16, V4, V4
	VXORVV V16, V16, V16
	VSLIDEUPVI $12, V28, V16
	VADDVV V16, V4, V4

	// 第二趟的输出转置回行主序，再加一右移一位，与标量的 (v + 1) >> 1 一致。
	// Transpose the second pass output back to row-major order, then add one
	// and halve, matching the scalar (v + 1) >> 1.
	VLE32V (X14), V20
	VRGATHERVV V20, V4, V8
	MOV $1, X15
	VADDVX X15, V8, V8
	VSRAVI $1, V8, V8
	VSE32V V8, (X10)
	RET

// func sad16RVV(ap, bp *byte, aStride, bStride int) int
//
// 16x16 块的绝对差之和：每行 16 字节零扩展成 16 个 int16 通道，逐字节取
// 绝对值差累加进 int16 累加通道（每通道最多 16*255 = 4080，不会溢出），最后
// 用无符号宽化归约 VWREDSUMUVS 求总和（最大 65280，落在 32 位结果里）。
//
// Sum of absolute differences over a 16x16 block: each row of 16 bytes widens
// to sixteen int16 lanes, byte-wise absolute differences accumulate in int16
// lanes (at most 16*255 = 4080 per lane, no overflow) and the unsigned
// widening reduction VWREDSUMUVS sums them into a 32 bit result (at most
// 65280).
TEXT ·sad16RVV(SB), NOSPLIT, $0-40
	MOV ap+0(FP), X10
	MOV bp+8(FP), X11
	MOV aStride+16(FP), X12
	MOV bStride+24(FP), X13
	VSETIVLI $16, E16, M2, TA, MA, X0
	VXORVV V10, V10, V10 // 累加器 / accumulators
	MOV $16, X14
sad16row:
	VLE8V   (X10), V4
	VLE8V   (X11), V5
	VZEXTVF2 V4, V6
	VZEXTVF2 V5, V8
	VMAXVV  V8, V6, V12
	VMINVV  V8, V6, V14
	VSUBVV  V14, V12, V12
	VADDVV  V12, V10, V10
	ADD  X12, X10, X10
	ADD  X13, X11, X11
	ADDI $-1, X14, X14
	BNEZ X14, sad16row
	VXORVV V14, V14, V14
	VWREDSUMUVS V14, V10, V16
	VSETIVLI $1, E32, M1, TA, MA, X0
	VMVXS V16, X15
	MOV X15, ret+32(FP)
	RET

// 4x4 转置用的索引向量与行变换结果折回布局时只保留 lane 0..3 的掩码。
// Index vector of the 4x4 transpose, and the mask keeping only lanes 0..3
// when folding the pass results back into the block layout.
GLOBL ·idxTransposeRVV(SB), RODATA|NOPTR, $64
DATA ·idxTransposeRVV+0(SB)/4, $0
DATA ·idxTransposeRVV+4(SB)/4, $4
DATA ·idxTransposeRVV+8(SB)/4, $8
DATA ·idxTransposeRVV+12(SB)/4, $12
DATA ·idxTransposeRVV+16(SB)/4, $1
DATA ·idxTransposeRVV+20(SB)/4, $5
DATA ·idxTransposeRVV+24(SB)/4, $9
DATA ·idxTransposeRVV+28(SB)/4, $13
DATA ·idxTransposeRVV+32(SB)/4, $2
DATA ·idxTransposeRVV+36(SB)/4, $6
DATA ·idxTransposeRVV+40(SB)/4, $10
DATA ·idxTransposeRVV+44(SB)/4, $14
DATA ·idxTransposeRVV+48(SB)/4, $3
DATA ·idxTransposeRVV+52(SB)/4, $7
DATA ·idxTransposeRVV+56(SB)/4, $11
DATA ·idxTransposeRVV+60(SB)/4, $15

GLOBL ·laneMaskRVV(SB), RODATA|NOPTR, $64
DATA ·laneMaskRVV+0(SB)/4, $-1
DATA ·laneMaskRVV+4(SB)/4, $-1
DATA ·laneMaskRVV+8(SB)/4, $-1
DATA ·laneMaskRVV+12(SB)/4, $-1
DATA ·laneMaskRVV+16(SB)/4, $0
DATA ·laneMaskRVV+20(SB)/4, $0
DATA ·laneMaskRVV+24(SB)/4, $0
DATA ·laneMaskRVV+28(SB)/4, $0
DATA ·laneMaskRVV+32(SB)/4, $0
DATA ·laneMaskRVV+36(SB)/4, $0
DATA ·laneMaskRVV+40(SB)/4, $0
DATA ·laneMaskRVV+44(SB)/4, $0
DATA ·laneMaskRVV+48(SB)/4, $0
DATA ·laneMaskRVV+52(SB)/4, $0
DATA ·laneMaskRVV+56(SB)/4, $0
DATA ·laneMaskRVV+60(SB)/4, $0
