//go:build arm64 && !purego

#include "textflag.h"

// YUV→NRGBA 的 NEON 实现：每次 8 像素（两组 4×int32），结果与 yuvRowScalar
// 逐位一致。定点系数与移位照抄 yuvToRGB 的构造：乘系数后右移 8，累加后再
// 右移 6，钳制到 [0,255] 后在 32 位通道里直接合成 R | G<<8 | B<<16 | 0xff<<24。
//
// NEON implementation of YUV to NRGBA, eight pixels per iteration (two groups of
// four int32 lanes), bit-for-bit identical to yuvRowScalar. Coefficients and
// shifts mirror yuvToRGB: multiply, shift right 8, accumulate, shift right 6,
// clamp to [0,255], then assemble R | G<<8 | B<<16 | 0xff<<24 in 32-bit lanes.
//
// func yuvRowNEON(dst, yRow, uRow, vRow *byte, n int)
TEXT ·yuvRowNEON(SB), NOSPLIT, $0-40
	MOVD dst+0(FP), R0
	MOVD yRow+8(FP), R1
	MOVD uRow+16(FP), R2
	MOVD vRow+24(FP), R3
	MOVD n+32(FP), R4
	CBZ  R4, done

	MOVD $19077, R5
	VDUP R5, V16.S4 // Y 系数 / Y coefficient
	MOVD $26149, R5
	VDUP R5, V17.S4 // Vr
	MOVD $6419, R5
	VDUP R5, V18.S4 // Ug
	MOVD $13320, R5
	VDUP R5, V19.S4 // Vg
	MOVD $33050, R5
	VDUP R5, V20.S4 // Ub
	MOVD $14234, R5
	VDUP R5, V21.S4 // R 的取整偏移 / R rounding offset
	MOVD $8708, R5
	VDUP R5, V22.S4 // G 的取整偏移 / G rounding offset
	MOVD $17685, R5
	VDUP R5, V23.S4 // B 的取整偏移 / B rounding offset
	VEOR V24.B16, V24.B16, V24.B16 // 零 / zero
	MOVD $255, R5
	VDUP R5, V25.S4
	VSHL $24, V25.S4, V26.S4 // 0xff000000

loop:
	VLD1 (R1), [V0.B8]
	VLD1 (R2), [V1.B8]
	VLD1 (R3), [V2.B8]

	VUSHLL $0, V0.B8, V3.H8
	VUSHLL $0, V1.B8, V4.H8
	VUSHLL $0, V2.B8, V5.H8

	// ---- 低 4 像素 / low four pixels ----
	VUSHLL $0, V3.H4, V6.S4 // Y
	VUSHLL $0, V4.H4, V7.S4 // U
	VUSHLL $0, V5.H4, V8.S4 // V

	VMUL V16.S4, V6.S4, V12.S4
	VUSHR $8, V12.S4, V12.S4 // yTab[Y]

	VMUL V17.S4, V8.S4, V13.S4
	VUSHR $8, V13.S4, V13.S4
	VADD V12.S4, V13.S4, V13.S4
	VSUB V21.S4, V13.S4, V13.S4
	VSSHR $6, V13.S4, V13.S4
	VSMAX V24.S4, V13.S4, V13.S4
	VSMIN V25.S4, V13.S4, V13.S4 // R

	VMUL V18.S4, V7.S4, V14.S4
	VUSHR $8, V14.S4, V14.S4
	VSUB V14.S4, V12.S4, V14.S4
	VMUL V19.S4, V8.S4, V15.S4
	VUSHR $8, V15.S4, V15.S4
	VSUB V15.S4, V14.S4, V14.S4
	VADD V22.S4, V14.S4, V14.S4
	VSSHR $6, V14.S4, V14.S4
	VSMAX V24.S4, V14.S4, V14.S4
	VSMIN V25.S4, V14.S4, V14.S4 // G

	VMUL V20.S4, V7.S4, V15.S4
	VUSHR $8, V15.S4, V15.S4
	VADD V12.S4, V15.S4, V15.S4
	VSUB V23.S4, V15.S4, V15.S4
	VSSHR $6, V15.S4, V15.S4
	VSMAX V24.S4, V15.S4, V15.S4
	VSMIN V25.S4, V15.S4, V15.S4 // B

	VSHL $8, V14.S4, V14.S4
	VSHL $16, V15.S4, V15.S4
	VORR V13.B16, V14.B16, V14.B16
	VORR V14.B16, V15.B16, V15.B16
	VORR V26.B16, V15.B16, V15.B16
	VST1 [V15.S4], (R0)
	ADD  $16, R0

	// ---- 高 4 像素 / high four pixels ----
	VUSHLL2 $0, V3.H8, V6.S4
	VUSHLL2 $0, V4.H8, V7.S4
	VUSHLL2 $0, V5.H8, V8.S4

	VMUL V16.S4, V6.S4, V12.S4
	VUSHR $8, V12.S4, V12.S4

	VMUL V17.S4, V8.S4, V13.S4
	VUSHR $8, V13.S4, V13.S4
	VADD V12.S4, V13.S4, V13.S4
	VSUB V21.S4, V13.S4, V13.S4
	VSSHR $6, V13.S4, V13.S4
	VSMAX V24.S4, V13.S4, V13.S4
	VSMIN V25.S4, V13.S4, V13.S4 // R

	VMUL V18.S4, V7.S4, V14.S4
	VUSHR $8, V14.S4, V14.S4
	VSUB V14.S4, V12.S4, V14.S4
	VMUL V19.S4, V8.S4, V15.S4
	VUSHR $8, V15.S4, V15.S4
	VSUB V15.S4, V14.S4, V14.S4
	VADD V22.S4, V14.S4, V14.S4
	VSSHR $6, V14.S4, V14.S4
	VSMAX V24.S4, V14.S4, V14.S4
	VSMIN V25.S4, V14.S4, V14.S4 // G

	VMUL V20.S4, V7.S4, V15.S4
	VUSHR $8, V15.S4, V15.S4
	VADD V12.S4, V15.S4, V15.S4
	VSUB V23.S4, V15.S4, V15.S4
	VSSHR $6, V15.S4, V15.S4
	VSMAX V24.S4, V15.S4, V15.S4
	VSMIN V25.S4, V15.S4, V15.S4 // B

	VSHL $8, V14.S4, V14.S4
	VSHL $16, V15.S4, V15.S4
	VORR V13.B16, V14.B16, V14.B16
	VORR V14.B16, V15.B16, V15.B16
	VORR V26.B16, V15.B16, V15.B16
	VST1 [V15.S4], (R0)
	ADD  $16, R0

	ADD  $8, R1
	ADD  $8, R2
	ADD  $8, R3
	SUB  $8, R4
	CBNZ R4, loop

done:
	RET
