//go:build riscv64 && !purego

#include "textflag.h"

// VP8L 逆预测器里不依赖左邻的六个模式的 RVV 内核：每次 4 个像素（e8/m1，
// vl=16），逐字节模 256 加法用 8 位 VADDVV，average2 = floor((a+b)/2) 用
// (a>>1)+(b>>1)+(a&b&1) 计算。最右列回绕由 Go 包装的标量尾部处理。
//
// RVV kernels for the six VP8L inverse predictor modes that do not depend on
// the left pixel: four pixels per iteration (e8/m1, vl=16); byte-wise modulo
// 256 addition is an 8-bit VADDVV and average2 = floor((a+b)/2) is computed as
// (a>>1)+(b>>1)+(a&b&1). The rightmost-column wrap-around is handled by the
// scalar tail in the Go wrapper.

// func predictorRow0AsmRVV(row, prev *uint32, chunks int)
TEXT ·predictorRow0AsmRVV(SB), NOSPLIT, $0-24
	MOV  row+0(FP), X10
	MOV  chunks+16(FP), X12
	VSETIVLI $16, E8, M1, TA, MA, X0
	MOV  $·predictOpaqueRVV(SB), X13
	VLE8V (X13), V20
loop0:
	VLE8V (X10), V0
	VADDVV V20, V0, V0
	VSE8V V0, (X10)
	ADD  $16, X10, X10
	ADDI $-1, X12, X12
	BNEZ X12, loop0
	RET

// func predictorRow2AsmRVV(row, prev *uint32, chunks int)
TEXT ·predictorRow2AsmRVV(SB), NOSPLIT, $0-24
	MOV  row+0(FP), X10
	MOV  prev+8(FP), X11
	MOV  chunks+16(FP), X12
	VSETIVLI $16, E8, M1, TA, MA, X0
loop2:
	VLE8V (X10), V0
	VLE8V (X11), V1
	VADDVV V1, V0, V0
	VSE8V V0, (X10)
	ADD  $16, X10, X10
	ADD  $16, X11, X11
	ADDI $-1, X12, X12
	BNEZ X12, loop2
	RET

// func predictorRow3AsmRVV(row, prev *uint32, chunks int)
TEXT ·predictorRow3AsmRVV(SB), NOSPLIT, $0-24
	MOV  row+0(FP), X10
	MOV  prev+8(FP), X11
	MOV  chunks+16(FP), X12
	VSETIVLI $16, E8, M1, TA, MA, X0
	ADDI $4, X11, X11
loop3:
	VLE8V (X10), V0
	VLE8V (X11), V1
	VADDVV V1, V0, V0
	VSE8V V0, (X10)
	ADD  $16, X10, X10
	ADD  $16, X11, X11
	ADDI $-1, X12, X12
	BNEZ X12, loop3
	RET

// func predictorRow4AsmRVV(row, prev *uint32, chunks int)
TEXT ·predictorRow4AsmRVV(SB), NOSPLIT, $0-24
	MOV  row+0(FP), X10
	MOV  prev+8(FP), X11
	MOV  chunks+16(FP), X12
	VSETIVLI $16, E8, M1, TA, MA, X0
	ADDI $-4, X11, X11
loop4:
	VLE8V (X10), V0
	VLE8V (X11), V1
	VADDVV V1, V0, V0
	VSE8V V0, (X10)
	ADD  $16, X10, X10
	ADD  $16, X11, X11
	ADDI $-1, X12, X12
	BNEZ X12, loop4
	RET

// func predictorRow8AsmRVV(row, prev *uint32, chunks int)
TEXT ·predictorRow8AsmRVV(SB), NOSPLIT, $0-24
	MOV  row+0(FP), X10
	MOV  prev+8(FP), X11
	MOV  chunks+16(FP), X12
	VSETIVLI $16, E8, M1, TA, MA, X0
	ADDI $-4, X11, X13
loop8:
	VLE8V (X13), V1 // prev[x-1]
	VLE8V (X11), V2 // prev[x]
	VSRLVI $1, V1, V3
	VSRLVI $1, V2, V4
	VADDVV V4, V3, V3
	VANDVV V1, V2, V5
	VANDVI $1, V5, V5
	VADDVV V5, V3, V3 // average2
	VLE8V (X10), V0
	VADDVV V3, V0, V0
	VSE8V V0, (X10)
	ADD  $16, X10, X10
	ADD  $16, X11, X11
	ADD  $16, X13, X13
	ADDI $-1, X12, X12
	BNEZ X12, loop8
	RET

// func predictorRow9AsmRVV(row, prev *uint32, chunks int)
TEXT ·predictorRow9AsmRVV(SB), NOSPLIT, $0-24
	MOV  row+0(FP), X10
	MOV  prev+8(FP), X11
	MOV  chunks+16(FP), X12
	VSETIVLI $16, E8, M1, TA, MA, X0
	ADDI $4, X11, X13
loop9:
	VLE8V (X11), V1 // prev[x]
	VLE8V (X13), V2 // prev[x+1]
	VSRLVI $1, V1, V3
	VSRLVI $1, V2, V4
	VADDVV V4, V3, V3
	VANDVV V1, V2, V5
	VANDVI $1, V5, V5
	VADDVV V5, V3, V3
	VLE8V (X10), V0
	VADDVV V3, V0, V0
	VSE8V V0, (X10)
	ADD  $16, X10, X10
	ADD  $16, X11, X11
	ADD  $16, X13, X13
	ADDI $-1, X12, X12
	BNEZ X12, loop9
	RET

DATA ·predictOpaqueRVV+0(SB)/8, $0xff000000ff000000
DATA ·predictOpaqueRVV+8(SB)/8, $0xff000000ff000000
GLOBL ·predictOpaqueRVV(SB), RODATA|NOPTR, $16
