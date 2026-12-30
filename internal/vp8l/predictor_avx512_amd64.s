//go:build amd64 && !purego

#include "textflag.h"

// VP8L 16x16 内部块预测的 AVX-512 内核：一行 16 像素正好 64 字节，用一个 ZMM
// 一次处理整行（AVX2 版按 16 字节分四段）。模式 0/1/2/7 是整行字节运算；
// 模式 11/12/13 需要 16 位中间值，按 32 字节分成两半各宽化成 32 个半字，
// 打包时用 VPACKUSWB 加 VPERMD 把四个 128 位通道拼回连续的 32 字节，再用
// VINSERTI64X4 合成整行。
//
// AVX-512 kernels for the VP8L 16x16 interior block predictor: one row of 16
// pixels is exactly 64 bytes and is handled by one ZMM (the AVX2 version splits
// it into four 16-byte chunks). Modes 0/1/2/7 are byte operations on the whole
// row; modes 11/12/13 need 16-bit intermediates and work on two 32-byte halves
// widened to 32 halfwords each; packing uses VPACKUSWB plus VPERMD to gather
// the four 128-bit lanes back into 32 contiguous bytes and VINSERTI64X4 to join
// the row.
//
// 结果与 Go 标量实现及 AVX2 内核逐位一致。

// func predictorCostsBlockAVX512(pix *uint32, stride, rows int, out *[7]int)
TEXT ·predictorCostsBlockAVX512(SB), NOSPLIT, $0-32
	MOVQ pix+0(FP), R8
	MOVQ stride+8(FP), R9
	MOVQ rows+16(FP), R10
	MOVQ out+24(FP), DX

	VPBROADCASTD ·pred512Black<>(SB), Z20
	VPBROADCASTD ·pred5127f<>(SB), Z21
	VPBROADCASTD ·pred512Ones16<>(SB), Z22
	VMOVDQU32    ·pred512Low8<>(SB), Z23
	VMOVDQU32    ·pred512EvenIdx<>(SB), Z24
	VMOVDQU32    ·pred512PackIdx<>(SB), Z25
	VPXORD       Z26, Z26, Z26

	// ---- 模式 0：常数 0xff000000 ----
	// ---- mode 0: the constant 0xff000000 ----
	VPXORD Z8, Z8, Z8
	MOVQ   R8, DI
	MOVQ   R10, CX
m0row512:
	VMOVDQU32 0(DI), Z0
	VPSUBB    Z20, Z0, Z0
	VPSADBW   Z26, Z0, Z0
	VPADDQ    Z0, Z8, Z8
	ADDQ      R9, DI
	DECL      CX
	JNZ       m0row512
	VEXTRACTI32X4 $0, Z8, X0
	VEXTRACTI32X4 $1, Z8, X1
	VEXTRACTI32X4 $2, Z8, X2
	VEXTRACTI32X4 $3, Z8, X3
	VPADDQ X1, X0, X0
	VPADDQ X2, X0, X0
	VPADDQ X3, X0, X0
	VPSRLDQ $8, X0, X1
	VPADDQ X1, X0, X0
	VMOVQ  X0, AX
	MOVQ   AX, 0(DX)

	// ---- 模式 1：左邻像素 ----
	// ---- mode 1: the left neighbour ----
	VPXORD Z8, Z8, Z8
	MOVQ   R8, DI
	MOVQ   R10, CX
m1row512:
	VMOVDQU32 0(DI), Z0
	VMOVDQU32 -4(DI), Z1
	VPSUBB    Z1, Z0, Z0
	VPSADBW   Z26, Z0, Z0
	VPADDQ    Z0, Z8, Z8
	ADDQ      R9, DI
	DECL      CX
	JNZ       m1row512
	VEXTRACTI32X4 $0, Z8, X0
	VEXTRACTI32X4 $1, Z8, X1
	VEXTRACTI32X4 $2, Z8, X2
	VEXTRACTI32X4 $3, Z8, X3
	VPADDQ X1, X0, X0
	VPADDQ X2, X0, X0
	VPADDQ X3, X0, X0
	VPSRLDQ $8, X0, X1
	VPADDQ X1, X0, X0
	VMOVQ  X0, AX
	MOVQ   AX, 8(DX)

	// 模式 0 与 1 任一为零时其余代价返回零（与标量实现的平局规则一致）。
	// When mode 0 or 1 costs zero the remaining costs are zero, matching the
	// scalar tie rule.
	MOVQ 0(DX), AX
	TESTQ AX, AX
	JZ   emptyTail512
	MOVQ 8(DX), AX
	TESTQ AX, AX
	JNZ  m2start512
emptyTail512:
	MOVQ $0, 16(DX)
	MOVQ $0, 24(DX)
	MOVQ $0, 32(DX)
	MOVQ $0, 40(DX)
	MOVQ $0, 48(DX)
	VZEROUPPER
	RET

m2start512:
	// ---- 模式 2：上邻像素 ----
	// ---- mode 2: the top neighbour ----
	VPXORD Z8, Z8, Z8
	MOVQ   R8, DI
	MOVQ   R10, CX
m2row512:
	MOVQ      DI, R13
	SUBQ      R9, R13
	VMOVDQU32 0(DI), Z0
	VMOVDQU32 0(R13), Z1
	VPSUBB    Z1, Z0, Z0
	VPSADBW   Z26, Z0, Z0
	VPADDQ    Z0, Z8, Z8
	ADDQ      R9, DI
	DECL      CX
	JNZ       m2row512
	VEXTRACTI32X4 $0, Z8, X0
	VEXTRACTI32X4 $1, Z8, X1
	VEXTRACTI32X4 $2, Z8, X2
	VEXTRACTI32X4 $3, Z8, X3
	VPADDQ X1, X0, X0
	VPADDQ X2, X0, X0
	VPADDQ X3, X0, X0
	VPSRLDQ $8, X0, X1
	VPADDQ X1, X0, X0
	VMOVQ  X0, AX
	MOVQ   AX, 16(DX)

	// ---- 模式 7：average2(left, top) ----
	// ---- mode 7: average2(left, top) ----
	VPXORD Z8, Z8, Z8
	MOVQ   R8, DI
	MOVQ   R10, CX
m7row512:
	MOVQ      DI, R13
	SUBQ      R9, R13
	VMOVDQU32 0(DI), Z0
	VMOVDQU32 -4(DI), Z1
	VMOVDQU32 0(R13), Z2
	VPANDD    Z2, Z1, Z3
	VPXORD    Z2, Z1, Z4
	VPSRLW    $1, Z4, Z4
	VPANDD    Z21, Z4, Z4
	VPADDB    Z3, Z4, Z1
	VPSUBB    Z1, Z0, Z0
	VPSADBW   Z26, Z0, Z0
	VPADDQ    Z0, Z8, Z8
	ADDQ      R9, DI
	DECL      CX
	JNZ       m7row512
	VEXTRACTI32X4 $0, Z8, X0
	VEXTRACTI32X4 $1, Z8, X1
	VEXTRACTI32X4 $2, Z8, X2
	VEXTRACTI32X4 $3, Z8, X3
	VPADDQ X1, X0, X0
	VPADDQ X2, X0, X0
	VPADDQ X3, X0, X0
	VPSRLDQ $8, X0, X1
	VPADDQ X1, X0, X0
	VMOVQ  X0, AX
	MOVQ   AX, 24(DX)

	// ---- 模式 11：select(left, top, topLeft) ----
	// 每个半行（8 像素）在 16 位通道里求 |top - tl| 与 |left - tl| 的每像素
	// 通道和，压成 8 个 32 位通道后合并成整行，pt > pl 时选 left 否则选 top。
	// Each half row (8 pixels) sums |top - tl| and |left - tl| per pixel in
	// 16-bit lanes, packs them into 8 dwords and joins both halves into the
	// row; left wins when pt > pl, top otherwise.
	VPXORD Z8, Z8, Z8
	MOVQ   R8, DI
	MOVQ   R10, CX
m11row512:
	MOVQ      DI, R13
	SUBQ      R9, R13
	// 前半行 / first half
	VPMOVZXBW 0(R13), Z4
	VPMOVZXBW -4(R13), Z5
	VPMOVZXBW -4(DI), Z6
	VPSUBW    Z5, Z4, Z7
	VPABSW    Z7, Z7
	VPMADDWD  Z22, Z7, Z7
	VPSHUFD   $0xB1, Z7, Z3
	VPADDD    Z3, Z7, Z7
	VPERMD    Z7, Z24, Z7
	VPANDD    Z23, Z7, Z7
	VPSUBW    Z5, Z6, Z5
	VPABSW    Z5, Z5
	VPMADDWD  Z22, Z5, Z5
	VPSHUFD   $0xB1, Z5, Z3
	VPADDD    Z3, Z5, Z5
	VPERMD    Z5, Z24, Z5
	VPANDD    Z23, Z5, Z5
	// 后半行 / second half
	VPMOVZXBW 32(R13), Z4
	VPMOVZXBW 28(R13), Z6
	VPMOVZXBW 28(DI), Z9
	VPSUBW    Z6, Z4, Z10
	VPABSW    Z10, Z10
	VPMADDWD  Z22, Z10, Z10
	VPSHUFD   $0xB1, Z10, Z3
	VPADDD    Z3, Z10, Z10
	VPERMD    Z10, Z24, Z10
	VPANDD    Z23, Z10, Z10
	VPSUBW    Z6, Z9, Z6
	VPABSW    Z6, Z6
	VPMADDWD  Z22, Z6, Z6
	VPSHUFD   $0xB1, Z6, Z3
	VPADDD    Z3, Z6, Z6
	VPERMD    Z6, Z24, Z6
	VPANDD    Z23, Z6, Z6
	// 合并两半 / join the halves
	VINSERTI64X4 $1, Y10, Z7, Z7
	VINSERTI64X4 $1, Y6, Z5, Z5
	VPCMPGTD  Z7, Z5, K1
	VPMOVM2D  K1, Z11
	VMOVDQU32 -4(DI), Z1
	VMOVDQU32 0(R13), Z2
	VPANDD    Z11, Z1, Z3
	VPANDND   Z2, Z11, Z2
	VPORD     Z2, Z3, Z2
	VMOVDQU32 0(DI), Z0
	VPSUBB    Z2, Z0, Z0
	VPSADBW   Z26, Z0, Z0
	VPADDQ    Z0, Z8, Z8
	ADDQ      R9, DI
	DECL      CX
	JNZ       m11row512
	VEXTRACTI32X4 $0, Z8, X0
	VEXTRACTI32X4 $1, Z8, X1
	VEXTRACTI32X4 $2, Z8, X2
	VEXTRACTI32X4 $3, Z8, X3
	VPADDQ X1, X0, X0
	VPADDQ X2, X0, X0
	VPADDQ X3, X0, X0
	VPSRLDQ $8, X0, X1
	VPADDQ X1, X0, X0
	VMOVQ  X0, AX
	MOVQ   AX, 32(DX)

	// ---- 模式 12：clamp(left + top - topLeft) ----
	// ---- mode 12: clamp(left + top - topLeft) ----
	VPXORD Z8, Z8, Z8
	MOVQ   R8, DI
	MOVQ   R10, CX
m12row512:
	MOVQ      DI, R13
	SUBQ      R9, R13
	VPMOVZXBW -4(DI), Z4
	VPMOVZXBW 0(R13), Z5
	VPMOVZXBW -4(R13), Z6
	VPADDW    Z5, Z4, Z4
	VPSUBW    Z6, Z4, Z4
	VPACKUSWB Z4, Z4, Z4
	VPERMD    Z4, Z25, Z4
	VPMOVZXBW 28(DI), Z5
	VPMOVZXBW 32(R13), Z6
	VPMOVZXBW 28(R13), Z7
	VPADDW    Z6, Z5, Z5
	VPSUBW    Z7, Z5, Z5
	VPACKUSWB Z5, Z5, Z5
	VPERMD    Z5, Z25, Z5
	VINSERTI64X4 $1, Y5, Z4, Z4
	VMOVDQU32 0(DI), Z0
	VPSUBB    Z4, Z0, Z0
	VPSADBW   Z26, Z0, Z0
	VPADDQ    Z0, Z8, Z8
	ADDQ      R9, DI
	DECL      CX
	JNZ       m12row512
	VEXTRACTI32X4 $0, Z8, X0
	VEXTRACTI32X4 $1, Z8, X1
	VEXTRACTI32X4 $2, Z8, X2
	VEXTRACTI32X4 $3, Z8, X3
	VPADDQ X1, X0, X0
	VPADDQ X2, X0, X0
	VPADDQ X3, X0, X0
	VPSRLDQ $8, X0, X1
	VPADDQ X1, X0, X0
	VMOVQ  X0, AX
	MOVQ   AX, 40(DX)

	// ---- 模式 13：clamp(avg + (avg - topLeft) / 2) ----
	// 16 位里 avg = (left + top) >> 1（向下取整），差向零截断：负数奇数先加一
	// 再算术右移一位，最后 packuswb 饱和钳制。
	// ---- mode 13: clamp(avg + (avg - topLeft) / 2) ----
	// In 16 bits avg = (left + top) >> 1 (floor) and the division truncates
	// toward zero: a negative odd difference gets one added before the
	// arithmetic shift, and packuswb saturates the result.
	VPXORD Z8, Z8, Z8
	MOVQ   R8, DI
	MOVQ   R10, CX
m13row512:
	MOVQ      DI, R13
	SUBQ      R9, R13
	VPMOVZXBW -4(DI), Z4
	VPMOVZXBW 0(R13), Z5
	VPMOVZXBW -4(R13), Z6
	VPADDW    Z5, Z4, Z4
	VPSRLW    $1, Z4, Z4
	VPSUBW    Z6, Z4, Z5
	VPSRAW    $15, Z5, Z6
	VPANDD    Z22, Z5, Z7
	VPANDD    Z6, Z7, Z7
	VPADDW    Z7, Z5, Z5
	VPSRAW    $1, Z5, Z5
	VPADDW    Z4, Z5, Z4
	VPACKUSWB Z4, Z4, Z4
	VPERMD    Z4, Z25, Z4
	VPMOVZXBW 28(DI), Z5
	VPMOVZXBW 32(R13), Z6
	VPMOVZXBW 28(R13), Z7
	VPADDW    Z6, Z5, Z5
	VPSRLW    $1, Z5, Z5
	VPSUBW    Z7, Z5, Z6
	VPSRAW    $15, Z6, Z7
	VPANDD    Z22, Z6, Z9
	VPANDD    Z7, Z9, Z9
	VPADDW    Z9, Z6, Z6
	VPSRAW    $1, Z6, Z6
	VPADDW    Z5, Z6, Z5
	VPACKUSWB Z5, Z5, Z5
	VPERMD    Z5, Z25, Z5
	VINSERTI64X4 $1, Y5, Z4, Z4
	VMOVDQU32 0(DI), Z0
	VPSUBB    Z4, Z0, Z0
	VPSADBW   Z26, Z0, Z0
	VPADDQ    Z0, Z8, Z8
	ADDQ      R9, DI
	DECL      CX
	JNZ       m13row512
	VEXTRACTI32X4 $0, Z8, X0
	VEXTRACTI32X4 $1, Z8, X1
	VEXTRACTI32X4 $2, Z8, X2
	VEXTRACTI32X4 $3, Z8, X3
	VPADDQ X1, X0, X0
	VPADDQ X2, X0, X0
	VPADDQ X3, X0, X0
	VPSRLDQ $8, X0, X1
	VPADDQ X1, X0, X0
	VMOVQ  X0, AX
	MOVQ   AX, 48(DX)

	VZEROUPPER
	RET

// func predictorResidualBlockAVX512(mode int, dst, src *uint32, strideBytes, rows int)
TEXT ·predictorResidualBlockAVX512(SB), NOSPLIT, $0-40
	MOVQ mode+0(FP), AX
	MOVQ dst+8(FP), R9
	MOVQ src+16(FP), R8
	MOVQ strideBytes+24(FP), R10
	MOVQ rows+32(FP), R11

	VPBROADCASTD ·pred512Black<>(SB), Z20
	VPBROADCASTD ·pred5127f<>(SB), Z21
	VPBROADCASTD ·pred512Ones16<>(SB), Z22
	VMOVDQU32    ·pred512Low8<>(SB), Z23
	VMOVDQU32    ·pred512EvenIdx<>(SB), Z24
	VMOVDQU32    ·pred512PackIdx<>(SB), Z25
	VPXORD       Z26, Z26, Z26

	CMPQ AX, $0
	JE   r512mode0
	CMPQ AX, $1
	JE   r512mode1
	CMPQ AX, $2
	JE   r512mode2
	CMPQ AX, $7
	JE   r512mode7
	CMPQ AX, $11
	JE   r512mode11
	CMPQ AX, $12
	JE   r512mode12
	JMP  r512mode13

r512mode0:
	MOVQ R8, DI
	MOVQ R9, SI
	MOVQ R11, CX
r512m0row:
	VMOVDQU32 0(DI), Z0
	VPSUBB    Z20, Z0, Z0
	VMOVDQU32 Z0, 0(SI)
	ADDQ      R10, DI
	ADDQ      R10, SI
	DECL      CX
	JNZ       r512m0row
	VZEROUPPER
	RET

r512mode1:
	MOVQ R8, DI
	MOVQ R9, SI
	MOVQ R11, CX
r512m1row:
	VMOVDQU32 0(DI), Z0
	VMOVDQU32 -4(DI), Z1
	VPSUBB    Z1, Z0, Z0
	VMOVDQU32 Z0, 0(SI)
	ADDQ      R10, DI
	ADDQ      R10, SI
	DECL      CX
	JNZ       r512m1row
	VZEROUPPER
	RET

r512mode2:
	MOVQ R8, DI
	MOVQ R9, SI
	MOVQ R11, CX
r512m2row:
	MOVQ      DI, AX
	SUBQ      R10, AX
	VMOVDQU32 0(DI), Z0
	VMOVDQU32 0(AX), Z1
	VPSUBB    Z1, Z0, Z0
	VMOVDQU32 Z0, 0(SI)
	ADDQ      R10, DI
	ADDQ      R10, SI
	DECL      CX
	JNZ       r512m2row
	VZEROUPPER
	RET

r512mode7:
	MOVQ R8, DI
	MOVQ R9, SI
	MOVQ R11, CX
r512m7row:
	MOVQ      DI, AX
	SUBQ      R10, AX
	VMOVDQU32 0(DI), Z0
	VMOVDQU32 -4(DI), Z1
	VMOVDQU32 0(AX), Z2
	VPANDD    Z2, Z1, Z3
	VPXORD    Z2, Z1, Z4
	VPSRLW    $1, Z4, Z4
	VPANDD    Z21, Z4, Z4
	VPADDB    Z3, Z4, Z1
	VPSUBB    Z1, Z0, Z0
	VMOVDQU32 Z0, 0(SI)
	ADDQ      R10, DI
	ADDQ      R10, SI
	DECL      CX
	JNZ       r512m7row
	VZEROUPPER
	RET

r512mode11:
	MOVQ R8, DI
	MOVQ R9, SI
	MOVQ R11, CX
r512m11row:
	MOVQ      DI, AX
	SUBQ      R10, AX
	VPMOVZXBW 0(AX), Z4
	VPMOVZXBW -4(AX), Z5
	VPMOVZXBW -4(DI), Z6
	VPSUBW    Z5, Z4, Z7
	VPABSW    Z7, Z7
	VPMADDWD  Z22, Z7, Z7
	VPSHUFD   $0xB1, Z7, Z3
	VPADDD    Z3, Z7, Z7
	VPERMD    Z7, Z24, Z7
	VPANDD    Z23, Z7, Z7
	VPSUBW    Z5, Z6, Z5
	VPABSW    Z5, Z5
	VPMADDWD  Z22, Z5, Z5
	VPSHUFD   $0xB1, Z5, Z3
	VPADDD    Z3, Z5, Z5
	VPERMD    Z5, Z24, Z5
	VPANDD    Z23, Z5, Z5
	VPMOVZXBW 32(AX), Z4
	VPMOVZXBW 28(AX), Z6
	VPMOVZXBW 28(DI), Z9
	VPSUBW    Z6, Z4, Z10
	VPABSW    Z10, Z10
	VPMADDWD  Z22, Z10, Z10
	VPSHUFD   $0xB1, Z10, Z3
	VPADDD    Z3, Z10, Z10
	VPERMD    Z10, Z24, Z10
	VPANDD    Z23, Z10, Z10
	VPSUBW    Z6, Z9, Z6
	VPABSW    Z6, Z6
	VPMADDWD  Z22, Z6, Z6
	VPSHUFD   $0xB1, Z6, Z3
	VPADDD    Z3, Z6, Z6
	VPERMD    Z6, Z24, Z6
	VPANDD    Z23, Z6, Z6
	VINSERTI64X4 $1, Y10, Z7, Z7
	VINSERTI64X4 $1, Y6, Z5, Z5
	VPCMPGTD  Z7, Z5, K1
	VPMOVM2D  K1, Z11
	VMOVDQU32 -4(DI), Z1
	VMOVDQU32 0(AX), Z2
	VPANDD    Z11, Z1, Z3
	VPANDND   Z2, Z11, Z2
	VPORD     Z2, Z3, Z2
	VMOVDQU32 0(DI), Z0
	VPSUBB    Z2, Z0, Z0
	VMOVDQU32 Z0, 0(SI)
	ADDQ      R10, DI
	ADDQ      R10, SI
	DECL      CX
	JNZ       r512m11row
	VZEROUPPER
	RET

r512mode12:
	MOVQ R8, DI
	MOVQ R9, SI
	MOVQ R11, CX
r512m12row:
	MOVQ      DI, AX
	SUBQ      R10, AX
	VPMOVZXBW -4(DI), Z4
	VPMOVZXBW 0(AX), Z5
	VPMOVZXBW -4(AX), Z6
	VPADDW    Z5, Z4, Z4
	VPSUBW    Z6, Z4, Z4
	VPACKUSWB Z4, Z4, Z4
	VPERMD    Z4, Z25, Z4
	VPMOVZXBW 28(DI), Z5
	VPMOVZXBW 32(AX), Z6
	VPMOVZXBW 28(AX), Z7
	VPADDW    Z6, Z5, Z5
	VPSUBW    Z7, Z5, Z5
	VPACKUSWB Z5, Z5, Z5
	VPERMD    Z5, Z25, Z5
	VINSERTI64X4 $1, Y5, Z4, Z4
	VMOVDQU32 0(DI), Z0
	VPSUBB    Z4, Z0, Z0
	VMOVDQU32 Z0, 0(SI)
	ADDQ      R10, DI
	ADDQ      R10, SI
	DECL      CX
	JNZ       r512m12row
	VZEROUPPER
	RET

r512mode13:
	MOVQ R8, DI
	MOVQ R9, SI
	MOVQ R11, CX
r512m13row:
	MOVQ      DI, AX
	SUBQ      R10, AX
	VPMOVZXBW -4(DI), Z4
	VPMOVZXBW 0(AX), Z5
	VPMOVZXBW -4(AX), Z6
	VPADDW    Z5, Z4, Z4
	VPSRLW    $1, Z4, Z4
	VPSUBW    Z6, Z4, Z5
	VPSRAW    $15, Z5, Z6
	VPANDD    Z22, Z5, Z7
	VPANDD    Z6, Z7, Z7
	VPADDW    Z7, Z5, Z5
	VPSRAW    $1, Z5, Z5
	VPADDW    Z4, Z5, Z4
	VPACKUSWB Z4, Z4, Z4
	VPERMD    Z4, Z25, Z4
	VPMOVZXBW 28(DI), Z5
	VPMOVZXBW 32(AX), Z6
	VPMOVZXBW 28(AX), Z7
	VPADDW    Z6, Z5, Z5
	VPSRLW    $1, Z5, Z5
	VPSUBW    Z7, Z5, Z6
	VPSRAW    $15, Z6, Z7
	VPANDD    Z22, Z6, Z9
	VPANDD    Z7, Z9, Z9
	VPADDW    Z9, Z6, Z6
	VPSRAW    $1, Z6, Z6
	VPADDW    Z5, Z6, Z5
	VPACKUSWB Z5, Z5, Z5
	VPERMD    Z5, Z25, Z5
	VINSERTI64X4 $1, Y5, Z4, Z4
	VMOVDQU32 0(DI), Z0
	VPSUBB    Z4, Z0, Z0
	VMOVDQU32 Z0, 0(SI)
	ADDQ      R10, DI
	ADDQ      R10, SI
	DECL      CX
	JNZ       r512m13row
	VZEROUPPER
	RET

// func cpuHasAVX512VP8L() bool
TEXT ·cpuHasAVX512VP8L(SB), NOSPLIT, $0-1
	MOVL $0, AX
	CPUID
	CMPL AX, $7
	JB   noavx512p
	MOVL $1, AX
	XORL CX, CX
	CPUID
	MOVL CX, DX
	SHRL $27, DX
	ANDL $3, DX
	CMPL DX, $3
	JNE  noavx512p
	XORL CX, CX
	XGETBV
	ANDL $0xe6, AX
	CMPL AX, $0xe6
	JNE  noavx512p
	MOVL $7, AX
	XORL CX, CX
	CPUID
	MOVL BX, DX
	ANDL $0x40030000, DX
	CMPL DX, $0x40030000
	JNE  noavx512p
	MOVB $1, ret+0(FP)
	RET
noavx512p:
	MOVB $0, ret+0(FP)
	RET

// 常量：0xff000000 的小端字节广播、0x7f7f7f7f 与 0x00010001 的 32 位广播、
// 低 8 个 32 位通道为全 1 的掩码，以及模式 11 压缩与 16 位打包用的 VPERMD
// 索引表。
// Constants: little-endian byte broadcast of 0xff000000, dword broadcasts of
// 0x7f7f7f7f and 0x00010001, a mask whose low eight dwords are all ones, and
// the VPERMD index tables for the mode 11 compaction and the 16-bit pack.
DATA ·pred512Black<>+0(SB)/4, $0xff000000
GLOBL ·pred512Black<>(SB), RODATA|NOPTR, $4
DATA ·pred5127f<>+0(SB)/4, $0x7f7f7f7f
GLOBL ·pred5127f<>(SB), RODATA|NOPTR, $4
DATA ·pred512Ones16<>+0(SB)/4, $0x00010001
GLOBL ·pred512Ones16<>(SB), RODATA|NOPTR, $4

DATA ·pred512Low8<>+0(SB)/8, $0xffffffffffffffff
DATA ·pred512Low8<>+8(SB)/8, $0xffffffffffffffff
DATA ·pred512Low8<>+16(SB)/8, $0xffffffffffffffff
DATA ·pred512Low8<>+24(SB)/8, $0xffffffffffffffff
DATA ·pred512Low8<>+32(SB)/8, $0
DATA ·pred512Low8<>+40(SB)/8, $0
DATA ·pred512Low8<>+48(SB)/8, $0
DATA ·pred512Low8<>+56(SB)/8, $0
GLOBL ·pred512Low8<>(SB), RODATA|NOPTR, $64

DATA ·pred512EvenIdx<>+0(SB)/8, $0x0000000200000000
DATA ·pred512EvenIdx<>+8(SB)/8, $0x0000000600000004
DATA ·pred512EvenIdx<>+16(SB)/8, $0x0000000a00000008
DATA ·pred512EvenIdx<>+24(SB)/8, $0x0000000e0000000c
DATA ·pred512EvenIdx<>+32(SB)/8, $0
DATA ·pred512EvenIdx<>+40(SB)/8, $0
DATA ·pred512EvenIdx<>+48(SB)/8, $0
DATA ·pred512EvenIdx<>+56(SB)/8, $0
GLOBL ·pred512EvenIdx<>(SB), RODATA|NOPTR, $64

DATA ·pred512PackIdx<>+0(SB)/8, $0x0000000100000000
DATA ·pred512PackIdx<>+8(SB)/8, $0x0000000500000004
DATA ·pred512PackIdx<>+16(SB)/8, $0x0000000900000008
DATA ·pred512PackIdx<>+24(SB)/8, $0x0000000d0000000c
DATA ·pred512PackIdx<>+32(SB)/8, $0
DATA ·pred512PackIdx<>+40(SB)/8, $0
DATA ·pred512PackIdx<>+48(SB)/8, $0
DATA ·pred512PackIdx<>+56(SB)/8, $0
GLOBL ·pred512PackIdx<>(SB), RODATA|NOPTR, $64
