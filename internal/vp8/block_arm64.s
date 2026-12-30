//go:build arm64 && !purego

#include "textflag.h"

// 4x4 亮度块的三个热点内核（SAD、SSE、残差）的 NEON 实现，结果与标量版本
// 逐位一致。四行各 4 字节先按 32 位字装进一个向量（行 0..3 依次排列），
// 不要求行内对齐，也不越过块边界读取。
//
// NEON implementations of the three hot kernels on a 4x4 luma block (SAD, SSE,
// residual), bit-for-bit identical to the scalar versions. Four bytes per row
// are gathered as 32-bit words into one vector (rows 0..3 in order), with no
// alignment requirement and no read past the block.

// func sad4NEON(ap, bp *byte, aStride, bStride int) int
TEXT ·sad4NEON(SB), NOSPLIT, $0-40
	MOVD ap+0(FP), R0
	MOVD bp+8(FP), R1
	MOVD aStride+16(FP), R2
	MOVD bStride+24(FP), R3

	MOVWU 0(R0), R5
	VMOV  R5, V0.S[0]
	ADD   R2, R0, R0
	MOVWU 0(R0), R5
	VMOV  R5, V0.S[1]
	ADD   R2, R0, R0
	MOVWU 0(R0), R5
	VMOV  R5, V0.S[2]
	ADD   R2, R0, R0
	MOVWU 0(R0), R5
	VMOV  R5, V0.S[3]

	MOVWU 0(R1), R5
	VMOV  R5, V1.S[0]
	ADD   R3, R1, R1
	MOVWU 0(R1), R5
	VMOV  R5, V1.S[1]
	ADD   R3, R1, R1
	MOVWU 0(R1), R5
	VMOV  R5, V1.S[2]
	ADD   R3, R1, R1
	MOVWU 0(R1), R5
	VMOV  R5, V1.S[3]

	// 逐字节绝对值差，再宽化求和。
	// Byte-wise absolute difference, then a widening sum.
	VUMAX V1.B16, V0.B16, V2.B16
	VUMIN V1.B16, V0.B16, V3.B16
	VSUB  V3.B16, V2.B16, V2.B16
	VUADDLV V2.B16, V3
	VMOV  V3.H[0], R4
	MOVD  R4, ret+32(FP)
	RET

// func sse4NEON(ap, bp *byte, aStride, bStride int) int
TEXT ·sse4NEON(SB), NOSPLIT, $0-40
	MOVD ap+0(FP), R0
	MOVD bp+8(FP), R1
	MOVD aStride+16(FP), R2
	MOVD bStride+24(FP), R3

	MOVWU 0(R0), R5
	VMOV  R5, V0.S[0]
	ADD   R2, R0, R0
	MOVWU 0(R0), R5
	VMOV  R5, V0.S[1]
	ADD   R2, R0, R0
	MOVWU 0(R0), R5
	VMOV  R5, V0.S[2]
	ADD   R2, R0, R0
	MOVWU 0(R0), R5
	VMOV  R5, V0.S[3]

	MOVWU 0(R1), R5
	VMOV  R5, V1.S[0]
	ADD   R3, R1, R1
	MOVWU 0(R1), R5
	VMOV  R5, V1.S[1]
	ADD   R3, R1, R1
	MOVWU 0(R1), R5
	VMOV  R5, V1.S[2]
	ADD   R3, R1, R1
	MOVWU 0(R1), R5
	VMOV  R5, V1.S[3]

	VEOR  V10.B16, V10.B16, V10.B16
	VEOR  V11.B16, V11.B16, V11.B16

	VUSHLL  $0, V0.B8, V2.H8
	VUSHLL  $0, V1.B8, V3.H8
	VSUB    V3.H8, V2.H8, V2.H8
	VMUL    V2.H8, V2.H8, V2.H8
	VUSHLL  $0, V2.H4, V4.S4
	VUSHLL2 $0, V2.H8, V5.S4
	VADD    V4.S4, V10.S4, V10.S4
	VADD    V5.S4, V11.S4, V11.S4

	VUSHLL2 $0, V0.B16, V2.H8
	VUSHLL2 $0, V1.B16, V3.H8
	VSUB    V3.H8, V2.H8, V2.H8
	VMUL    V2.H8, V2.H8, V2.H8
	VUSHLL  $0, V2.H4, V4.S4
	VUSHLL2 $0, V2.H8, V5.S4
	VADD    V4.S4, V10.S4, V10.S4
	VADD    V5.S4, V11.S4, V11.S4

	VADD V11.S4, V10.S4, V10.S4
	VADDV V10.S4, V10
	VMOV V10.S[0], R4
	MOVD R4, ret+32(FP)
	RET

// func sse8NEON(ap, bp *byte, aStride, bStride int) int
TEXT ·sse8NEON(SB), NOSPLIT, $0-40
	MOVD ap+0(FP), R0
	MOVD bp+8(FP), R1
	MOVD aStride+16(FP), R2
	MOVD bStride+24(FP), R3
	MOVD $8, R4
	VEOR V10.B16, V10.B16, V10.B16
	VEOR V11.B16, V11.B16, V11.B16

loop8:
	VLD1 (R0), [V0.B8]
	VLD1 (R1), [V1.B8]
	VUSHLL $0, V0.B8, V2.H8
	VUSHLL $0, V1.B8, V3.H8
	VSUB   V3.H8, V2.H8, V2.H8
	VMUL   V2.H8, V2.H8, V2.H8
	VUSHLL $0, V2.H4, V4.S4
	VUSHLL2 $0, V2.H8, V5.S4
	VADD   V4.S4, V10.S4, V10.S4
	VADD   V5.S4, V11.S4, V11.S4
	ADD    R2, R0, R0
	ADD    R3, R1, R1
	SUB    $1, R4
	CBNZ   R4, loop8

	VADD V11.S4, V10.S4, V10.S4
	VADDV V10.S4, V10
	VMOV V10.S[0], R4
	MOVD R4, ret+32(FP)
	RET

// func sse16NEON(ap, bp *byte, aStride, bStride int) int
TEXT ·sse16NEON(SB), NOSPLIT, $0-40
	MOVD ap+0(FP), R0
	MOVD bp+8(FP), R1
	MOVD aStride+16(FP), R2
	MOVD bStride+24(FP), R3
	MOVD $16, R4
	VEOR V10.B16, V10.B16, V10.B16
	VEOR V11.B16, V11.B16, V11.B16
	VEOR V12.B16, V12.B16, V12.B16
	VEOR V13.B16, V13.B16, V13.B16

loop16:
	VLD1 (R0), [V0.B16]
	VLD1 (R1), [V1.B16]

	VUSHLL $0, V0.B8, V2.H8
	VUSHLL $0, V1.B8, V3.H8
	VSUB   V3.H8, V2.H8, V2.H8
	VMUL   V2.H8, V2.H8, V2.H8
	VUSHLL $0, V2.H4, V4.S4
	VUSHLL2 $0, V2.H8, V5.S4
	VADD   V4.S4, V10.S4, V10.S4
	VADD   V5.S4, V11.S4, V11.S4

	VUSHLL2 $0, V0.B16, V2.H8
	VUSHLL2 $0, V1.B16, V3.H8
	VSUB   V3.H8, V2.H8, V2.H8
	VMUL   V2.H8, V2.H8, V2.H8
	VUSHLL $0, V2.H4, V4.S4
	VUSHLL2 $0, V2.H8, V5.S4
	VADD   V4.S4, V12.S4, V12.S4
	VADD   V5.S4, V13.S4, V13.S4

	ADD  R2, R0, R0
	ADD  R3, R1, R1
	SUB  $1, R4
	CBNZ R4, loop16

	VADD V11.S4, V10.S4, V10.S4
	VADD V13.S4, V12.S4, V12.S4
	VADD V12.S4, V10.S4, V10.S4
	VADDV V10.S4, V10
	VMOV V10.S[0], R4
	MOVD R4, ret+32(FP)
	RET

// func residual4NEON(predPtr, srcPtr *byte, predStride, srcStride int, out *[16]int32)
TEXT ·residual4NEON(SB), NOSPLIT, $0-40
	MOVD predPtr+0(FP), R0
	MOVD srcPtr+8(FP), R1
	MOVD predStride+16(FP), R2
	MOVD srcStride+24(FP), R3
	MOVD out+32(FP), R6

	MOVWU 0(R0), R5
	VMOV  R5, V0.S[0]
	ADD   R2, R0, R0
	MOVWU 0(R0), R5
	VMOV  R5, V0.S[1]
	ADD   R2, R0, R0
	MOVWU 0(R0), R5
	VMOV  R5, V0.S[2]
	ADD   R2, R0, R0
	MOVWU 0(R0), R5
	VMOV  R5, V0.S[3]

	MOVWU 0(R1), R5
	VMOV  R5, V1.S[0]
	ADD   R3, R1, R1
	MOVWU 0(R1), R5
	VMOV  R5, V1.S[1]
	ADD   R3, R1, R1
	MOVWU 0(R1), R5
	VMOV  R5, V1.S[2]
	ADD   R3, R1, R1
	MOVWU 0(R1), R5
	VMOV  R5, V1.S[3]

	// 16 个字节零扩展成 int32 通道，按行写成 4x4 的 int32 块。
	// Zero-extend the 16 bytes to int32 lanes and write the 4x4 int32 block.
	VUSHLL $0, V0.B8, V2.H8
	VUSHLL $0, V1.B8, V3.H8

	VUSHLL  $0, V2.H4, V4.S4
	VUSHLL  $0, V3.H4, V5.S4
	VSUB    V4.S4, V5.S4, V5.S4
	VST1    [V5.S4], (R6)
	ADD     $16, R6

	VUSHLL2 $0, V2.H8, V4.S4
	VUSHLL2 $0, V3.H8, V5.S4
	VSUB    V4.S4, V5.S4, V5.S4
	VST1    [V5.S4], (R6)
	ADD     $16, R6

	VUSHLL2 $0, V0.B16, V2.H8
	VUSHLL2 $0, V1.B16, V3.H8

	VUSHLL  $0, V2.H4, V4.S4
	VUSHLL  $0, V3.H4, V5.S4
	VSUB    V4.S4, V5.S4, V5.S4
	VST1    [V5.S4], (R6)
	ADD     $16, R6

	VUSHLL2 $0, V2.H8, V4.S4
	VUSHLL2 $0, V3.H8, V5.S4
	VSUB    V4.S4, V5.S4, V5.S4
	VST1    [V5.S4], (R6)
	RET
