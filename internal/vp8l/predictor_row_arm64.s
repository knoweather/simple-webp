//go:build arm64 && !purego

#include "textflag.h"

// VP8L 逆预测器里不依赖左邻的六个模式的 NEON 内核：每次 4 个像素（16 字节），
// 逐字节模 256 加法用 VADD .B16 完成，average2 用 VUHADD（无符号折半加）。
// 模式 3/9 使用上一行右邻/当前像素；最右列的回绕由 Go 包装的标量尾部处理。
//
// NEON kernels for the six VP8L inverse predictor modes that do not depend on
// the left pixel: four pixels (16 bytes) per iteration; byte-wise modulo 256
// addition is VADD .B16 and average2 is VUHADD (unsigned halving add). Modes
// 3/9 read the top-right pixel; the rightmost-column wrap-around is handled by
// the scalar tail in the Go wrapper.

// func predictorRow0AsmNEON(row, prev *uint32, chunks int)
TEXT ·predictorRow0AsmNEON(SB), NOSPLIT, $0-24
	MOVD row+0(FP), R0
	MOVD chunks+16(FP), R2
	CBZ  R2, done0
	MOVD $·predictOpaqueNEON<>(SB), R3
	VLD1 (R3), [V20.B16]
loop0:
	VLD1 (R0), [V0.B16]
	VADD V20.B16, V0.B16, V0.B16
	VST1 [V0.B16], (R0)
	ADD  $16, R0, R0
	SUB  $1, R2, R2
	CBNZ R2, loop0
done0:
	RET

// func predictorRow2AsmNEON(row, prev *uint32, chunks int)
TEXT ·predictorRow2AsmNEON(SB), NOSPLIT, $0-24
	MOVD row+0(FP), R0
	MOVD prev+8(FP), R1
	MOVD chunks+16(FP), R2
	CBZ  R2, done2
loop2:
	VLD1 (R0), [V0.B16]
	VLD1 (R1), [V1.B16]
	VADD V1.B16, V0.B16, V0.B16
	VST1 [V0.B16], (R0)
	ADD  $16, R0, R0
	ADD  $16, R1, R1
	SUB  $1, R2, R2
	CBNZ R2, loop2
done2:
	RET

// func predictorRow3AsmNEON(row, prev *uint32, chunks int)
TEXT ·predictorRow3AsmNEON(SB), NOSPLIT, $0-24
	MOVD row+0(FP), R0
	MOVD prev+8(FP), R1
	MOVD chunks+16(FP), R2
	CBZ  R2, done3
	ADD  $4, R1, R1 // prev[x+1]
loop3:
	VLD1 (R0), [V0.B16]
	VLD1 (R1), [V1.B16]
	VADD V1.B16, V0.B16, V0.B16
	VST1 [V0.B16], (R0)
	ADD  $16, R0, R0
	ADD  $16, R1, R1
	SUB  $1, R2, R2
	CBNZ R2, loop3
done3:
	RET

// func predictorRow4AsmNEON(row, prev *uint32, chunks int)
TEXT ·predictorRow4AsmNEON(SB), NOSPLIT, $0-24
	MOVD row+0(FP), R0
	MOVD prev+8(FP), R1
	MOVD chunks+16(FP), R2
	CBZ  R2, done4
	SUB  $4, R1, R1 // prev[x-1]
loop4:
	VLD1 (R0), [V0.B16]
	VLD1 (R1), [V1.B16]
	VADD V1.B16, V0.B16, V0.B16
	VST1 [V0.B16], (R0)
	ADD  $16, R0, R0
	ADD  $16, R1, R1
	SUB  $1, R2, R2
	CBNZ R2, loop4
done4:
	RET

// func predictorRow8AsmNEON(row, prev *uint32, chunks int)
TEXT ·predictorRow8AsmNEON(SB), NOSPLIT, $0-24
	MOVD row+0(FP), R0
	MOVD prev+8(FP), R1
	MOVD chunks+16(FP), R2
	CBZ  R2, done8
	SUB  $4, R1, R3 // prev[x-1]
loop8:
	VLD1  (R3), [V1.B16]
	VLD1  (R1), [V2.B16]
	VUHADD V1.B16, V2.B16, V3.B16
	VLD1  (R0), [V0.B16]
	VADD  V3.B16, V0.B16, V0.B16
	VST1  [V0.B16], (R0)
	ADD   $16, R0, R0
	ADD   $16, R1, R1
	ADD   $16, R3, R3
	SUB   $1, R2, R2
	CBNZ  R2, loop8
done8:
	RET

// func predictorRow9AsmNEON(row, prev *uint32, chunks int)
TEXT ·predictorRow9AsmNEON(SB), NOSPLIT, $0-24
	MOVD row+0(FP), R0
	MOVD prev+8(FP), R1
	MOVD chunks+16(FP), R2
	CBZ  R2, done9
	ADD  $4, R1, R3 // prev[x+1]
loop9:
	VLD1  (R1), [V1.B16]
	VLD1  (R3), [V2.B16]
	VUHADD V1.B16, V2.B16, V3.B16
	VLD1  (R0), [V0.B16]
	VADD  V3.B16, V0.B16, V0.B16
	VST1  [V0.B16], (R0)
	ADD   $16, R0, R0
	ADD   $16, R1, R1
	ADD   $16, R3, R3
	SUB   $1, R2, R2
	CBNZ  R2, loop9
done9:
	RET

DATA ·predictOpaqueNEON<>+0(SB)/8, $0xff000000ff000000
DATA ·predictOpaqueNEON<>+8(SB)/8, $0xff000000ff000000
GLOBL ·predictOpaqueNEON<>(SB), RODATA|NOPTR, $16
