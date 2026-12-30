//go:build arm64 && !purego

#include "textflag.h"

// 4x4 正向 DCT 与 16x16 SAD 的 NEON 实现，结果与标量版本逐位一致。
//
// NEON implementations of the 4x4 forward DCT and the 16x16 SAD, bit-for-bit
// identical to the scalar versions.

// func fdct4x4NEON(blk *[16]int32)
TEXT ·fdct4x4NEON(SB), NOSPLIT, $0-8
	MOVD blk+0(FP), R0

	VLD1 (R0), [V0.S4]
	ADD  $16, R0
	VLD1 (R0), [V1.S4]
	ADD  $16, R0
	VLD1 (R0), [V2.S4]
	ADD  $16, R0
	VLD1 (R0), [V3.S4]
	SUB  $48, R0

	MOVD $85627, R5
	VDUP R5, V14.S4 // C1
	MOVD $35468, R5
	VDUP R5, V15.S4 // C2
	MOVD $1, R5
	VDUP R5, V16.S4 // 1

	// ---- 第一趟：列变换 / first pass: columns ----
	VADD V3.S4, V0.S4, V4.S4 // S
	VSUB V3.S4, V0.S4, V5.S4 // P
	VADD V2.S4, V1.S4, V6.S4 // T
	VSUB V2.S4, V1.S4, V7.S4 // Q

	VADD V6.S4, V4.S4, V8.S4  // O0
	VSUB V6.S4, V4.S4, V9.S4  // O2
	VMUL V14.S4, V5.S4, V10.S4
	VMUL V15.S4, V7.S4, V11.S4
	VADD V11.S4, V10.S4, V10.S4
	VSSHR $16, V10.S4, V10.S4 // O1
	VMUL V15.S4, V5.S4, V12.S4
	VMUL V14.S4, V7.S4, V13.S4
	VSUB V13.S4, V12.S4, V12.S4
	VSSHR $16, V12.S4, V12.S4 // O3

	// ---- 转置成行 / transpose into rows ----
	VZIP1 V10.S4, V8.S4, V17.S4  // [O0_0 O1_0 O0_1 O1_1]
	VZIP2 V10.S4, V8.S4, V18.S4  // [O0_2 O1_2 O0_3 O1_3]
	VZIP1 V12.S4, V9.S4, V19.S4  // [O2_0 O3_0 O2_1 O3_1]
	VZIP2 V12.S4, V9.S4, V20.S4  // [O2_2 O3_2 O2_3 O3_3]

	VZIP1 V19.D2, V17.D2, V0.D2 // 行 0 / row 0
	VZIP2 V19.D2, V17.D2, V1.D2 // 行 1
	VZIP1 V20.D2, V18.D2, V2.D2 // 行 2
	VZIP2 V20.D2, V18.D2, V3.D2 // 行 3

	// ---- 第二趟：行变换 / second pass: rows ----
	VADD V3.S4, V0.S4, V4.S4
	VSUB V3.S4, V0.S4, V5.S4
	VADD V2.S4, V1.S4, V6.S4
	VSUB V2.S4, V1.S4, V7.S4

	VADD V6.S4, V4.S4, V8.S4
	VSUB V6.S4, V4.S4, V9.S4
	VMUL V14.S4, V5.S4, V10.S4
	VMUL V15.S4, V7.S4, V11.S4
	VADD V11.S4, V10.S4, V10.S4
	VSSHR $16, V10.S4, V10.S4
	VMUL V15.S4, V5.S4, V12.S4
	VMUL V14.S4, V7.S4, V13.S4
	VSUB V13.S4, V12.S4, V12.S4
	VSSHR $16, V12.S4, V12.S4

	VADD V16.S4, V8.S4, V8.S4
	VSSHR $1, V8.S4, V8.S4
	VADD V16.S4, V10.S4, V10.S4
	VSSHR $1, V10.S4, V10.S4
	VADD V16.S4, V9.S4, V9.S4
	VSSHR $1, V9.S4, V9.S4
	VADD V16.S4, V12.S4, V12.S4
	VSSHR $1, V12.S4, V12.S4

	// ---- 转置回块布局 / transpose back to block layout ----
	VZIP1 V10.S4, V8.S4, V0.S4
	VZIP2 V10.S4, V8.S4, V1.S4
	VZIP1 V12.S4, V9.S4, V2.S4
	VZIP2 V12.S4, V9.S4, V3.S4

	VZIP1 V2.D2, V0.D2, V4.D2
	VZIP2 V2.D2, V0.D2, V5.D2
	VZIP1 V3.D2, V1.D2, V6.D2
	VZIP2 V3.D2, V1.D2, V7.D2

	VST1 [V4.S4], (R0)
	ADD  $16, R0
	VST1 [V5.S4], (R0)
	ADD  $16, R0
	VST1 [V6.S4], (R0)
	ADD  $16, R0
	VST1 [V7.S4], (R0)
	RET

// func sad16NEON(ap, bp *byte, aStride, bStride int) int
TEXT ·sad16NEON(SB), NOSPLIT, $0-40
	MOVD ap+0(FP), R0
	MOVD bp+8(FP), R1
	MOVD aStride+16(FP), R2
	MOVD bStride+24(FP), R3
	MOVD $16, R4

	VEOR V4.B16, V4.B16, V4.B16 // 8 个 uint16 累加通道 / eight uint16 accumulators

loop16:
	VLD1 (R0), [V0.B16]
	VLD1 (R1), [V1.B16]
	VUMAX V1.B16, V0.B16, V2.B16
	VUMIN V1.B16, V0.B16, V3.B16
	VSUB  V3.B16, V2.B16, V2.B16
	VUSHLL $0, V2.B8, V5.H8
	VADD  V5.H8, V4.H8, V4.H8
	VUSHLL2 $0, V2.B16, V5.H8
	VADD  V5.H8, V4.H8, V4.H8
	ADD  R2, R0, R0
	ADD  R3, R1, R1
	SUB  $1, R4
	CBNZ R4, loop16

	VADDV V4.H8, V4
	VMOV  V4.H[0], R4
	MOVD  R4, ret+32(FP)
	RET
