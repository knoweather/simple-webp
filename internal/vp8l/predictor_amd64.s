//go:build amd64 && !purego

#include "textflag.h"

// 16x16 内部块预测代价搜索的 AVX2 内核：一次算出七个候选模式
// {0,1,2,7,11,12,13} 的残差代价之和，结果与 Go 标量实现逐位一致。
//
// 每个像素的代价是四个通道按模 256 相减后的字节之和；对一个 16 字节（4 像素）
// 的块，先算预测字节、VPSUBB 取差、VPSADBW 对零求字节和，再累加进 64 位通道。
// 每行 16 像素 = 64 字节 = 4 个 16 字节块，按模式逐个循环（模式 0、1 先算，
// 两者任一为零时提前返回，与标量实现的平局规则一致）。
//
// AVX2 kernel of the 16x16 interior block predictor cost search: it computes
// the summed residual cost of the seven candidate modes {0,1,2,7,11,12,13},
// bit-for-bit identical to the Go scalar implementation.
//
// The cost of one pixel is the sum of its four channel differences modulo 256;
// for a 16-byte (4 pixel) chunk the prediction bytes are formed, VPSUBB takes
// the difference, VPSADBW sums the bytes against zero and the result is
// accumulated in 64-bit lanes. Each row of 16 pixels is 64 bytes = four
// 16-byte chunks. Modes run one loop each (modes 0 and 1 first; when either
// costs zero the function returns early, matching the scalar tie rule).
//
// func predictorCostsBlockAVX2(pix *uint32, stride, rows int, out *[7]int)
TEXT ·predictorCostsBlockAVX2(SB), NOSPLIT, $0-32
	MOVQ pix+0(FP), R8
	MOVQ stride+8(FP), R9
	MOVQ rows+16(FP), R10
	MOVQ out+24(FP), DX

	VPBROADCASTD ·predBlack<>(SB), X12
	VMOVDQU      ·predMask7f<>(SB), X13
	VPBROADCASTW ·predOne16<>(SB), Y15
	VPXOR        X11, X11, X11

	// ---- 模式 0：常数 0xff000000 ----
	// ---- mode 0: the constant 0xff000000 ----
	VPXOR X8, X8, X8
	MOVQ  R8, DI
	MOVQ  R10, CX
m0row:
	MOVQ DI, R12
	MOVL $4, R11
m0chunk:
	VMOVDQU 0(R12), X0
	VPSUBB  X12, X0, X0
	VPSADBW X11, X0, X0
	VPADDQ  X0, X8, X8
	ADDQ    $16, R12
	DECL    R11
	JNZ     m0chunk
	ADDQ R9, DI
	DECL CX
	JNZ  m0row
	VPSRLDQ $8, X8, X9
	VMOVQ   X8, AX
	VMOVQ   X9, BX
	ADDQ    BX, AX
	MOVQ    AX, 0(DX)

	// ---- 模式 1：左邻像素 ----
	// ---- mode 1: the left neighbour ----
	VPXOR X8, X8, X8
	MOVQ  R8, DI
	MOVQ  R10, CX
m1row:
	MOVQ DI, R12
	MOVL $4, R11
m1chunk:
	VMOVDQU 0(R12), X0
	VMOVDQU -4(R12), X1
	VPSUBB  X1, X0, X0
	VPSADBW X11, X0, X0
	VPADDQ  X0, X8, X8
	ADDQ    $16, R12
	DECL    R11
	JNZ     m1chunk
	ADDQ R9, DI
	DECL CX
	JNZ  m1row
	VPSRLDQ $8, X8, X9
	VMOVQ   X8, AX
	VMOVQ   X9, BX
	ADDQ    BX, AX
	MOVQ    AX, 8(DX)

	// 模式 0 与 1 任一为零时其余代价与标量实现一样返回零。
	// When mode 0 or 1 costs zero the remaining costs are zero as in the
	// scalar implementation.
	MOVQ 0(DX), AX
	TESTQ AX, AX
	JZ   emptyTail
	MOVQ 8(DX), AX
	TESTQ AX, AX
	JNZ  m2start
emptyTail:
	MOVQ $0, 16(DX)
	MOVQ $0, 24(DX)
	MOVQ $0, 32(DX)
	MOVQ $0, 40(DX)
	MOVQ $0, 48(DX)
	VZEROUPPER
	RET

m2start:
	// ---- 模式 2：上邻像素 ----
	// ---- mode 2: the top neighbour ----
	VPXOR X8, X8, X8
	MOVQ  R8, DI
	MOVQ  R10, CX
m2row:
	MOVQ DI, R12
	MOVL $4, R11
m2chunk:
	MOVQ    R12, R13
	SUBQ    R9, R13
	VMOVDQU 0(R12), X0
	VMOVDQU 0(R13), X1
	VPSUBB  X1, X0, X0
	VPSADBW X11, X0, X0
	VPADDQ  X0, X8, X8
	ADDQ    $16, R12
	DECL    R11
	JNZ     m2chunk
	ADDQ R9, DI
	DECL CX
	JNZ  m2row
	VPSRLDQ $8, X8, X9
	VMOVQ   X8, AX
	VMOVQ   X9, BX
	ADDQ    BX, AX
	MOVQ    AX, 16(DX)

	// ---- 模式 7：average2(left, top) ----
	// ---- mode 7: average2(left, top) ----
	VPXOR X8, X8, X8
	MOVQ  R8, DI
	MOVQ  R10, CX
m7row:
	MOVQ DI, R12
	MOVL $4, R11
m7chunk:
	MOVQ    R12, R13
	SUBQ    R9, R13
	VMOVDQU 0(R12), X0
	VMOVDQU -4(R12), X1
	VMOVDQU 0(R13), X2
	VPAND   X2, X1, X3
	VPXOR   X2, X1, X4
	VPSRLW  $1, X4, X4
	VPAND   X13, X4, X4
	VPADDB  X3, X4, X1
	VPSUBB  X1, X0, X0
	VPSADBW X11, X0, X0
	VPADDQ  X0, X8, X8
	ADDQ    $16, R12
	DECL    R11
	JNZ     m7chunk
	ADDQ R9, DI
	DECL CX
	JNZ  m7row
	VPSRLDQ $8, X8, X9
	VMOVQ   X8, AX
	VMOVQ   X9, BX
	ADDQ    BX, AX
	MOVQ    AX, 24(DX)

	// ---- 模式 11：select(left, top, topLeft) ----
	// pl = sum |top - tl|，pt = sum |left - tl|（每通道）；pt > pl 时取 left，
	// 否则取 top，与 selectPixel 的判定完全一致。
	// ---- mode 11: select(left, top, topLeft) ----
	// pl = sum |top - tl| and pt = sum |left - tl| per channel; left wins when
	// pt > pl, otherwise top, exactly the selectPixel decision.
	VPXOR X8, X8, X8
	MOVQ  R8, DI
	MOVQ  R10, CX
m11row:
	MOVQ DI, R12
	MOVL $4, R11
m11chunk:
	MOVQ    R12, R13
	SUBQ    R9, R13
	VMOVDQU 0(R12), X0
	VMOVDQU -4(R12), X1
	VMOVDQU 0(R13), X2
	VMOVDQU -4(R13), X3
	// pl = sum |top - tl| 的每像素通道和（16 位求差取绝对值，再两两相加）。
	// pl = per pixel channel sum of |top - tl| (16-bit subtract and abs, then
	// pair sums).
	VPMOVZXBW X2, Y4
	VPMOVZXBW X3, Y5
	VPSUBW  Y5, Y4, Y4
	VPABSW  Y4, Y4
	VPMADDWD Y15, Y4, Y4
	VPHADDD Y4, Y4, Y4
	VEXTRACTI128 $1, Y4, X5
	VPUNPCKLQDQ X5, X4, X6
	// pt = sum |left - tl| 同理。
	// pt = per pixel channel sum of |left - tl| the same way.
	VPMOVZXBW X1, Y4
	VPMOVZXBW X3, Y5
	VPSUBW  Y5, Y4, Y4
	VPABSW  Y4, Y4
	VPMADDWD Y15, Y4, Y4
	VPHADDD Y4, Y4, Y4
	VEXTRACTI128 $1, Y4, X5
	VPUNPCKLQDQ X5, X4, X7
	// pt > pl 时取 left，否则取 top。
	// Left wins when pt > pl, top otherwise.
	VPCMPGTD X6, X7, X6
	VPAND   X6, X1, X7
	VPANDN  X2, X6, X2
	VPOR    X2, X7, X2
	VPSUBB  X2, X0, X0
	VPSADBW X11, X0, X0
	VPADDQ  X0, X8, X8
	ADDQ    $16, R12
	DECL    R11
	JNZ     m11chunk
	ADDQ R9, DI
	DECL CX
	JNZ  m11row
	VPSRLDQ $8, X8, X9
	VMOVQ   X8, AX
	VMOVQ   X9, BX
	ADDQ    BX, AX
	MOVQ    AX, 32(DX)

	// ---- 模式 12：clamp(left + top - topLeft) ----
	// ---- mode 12: clamp(left + top - topLeft) ----
	VPXOR X8, X8, X8
	MOVQ  R8, DI
	MOVQ  R10, CX
m12row:
	MOVQ DI, R12
	MOVL $4, R11
m12chunk:
	MOVQ    R12, R13
	SUBQ    R9, R13
	VMOVDQU 0(R12), X0
	VMOVDQU -4(R12), X1
	VMOVDQU 0(R13), X2
	VMOVDQU -4(R13), X3
	VPMOVZXBW X1, Y4
	VPMOVZXBW X2, Y5
	VPMOVZXBW X3, Y6
	VPADDW  Y5, Y4, Y4
	VPSUBW  Y6, Y4, Y4
	VEXTRACTI128 $1, Y4, X5
	VPACKUSWB X5, X4, X4
	VPSUBB  X4, X0, X0
	VPSADBW X11, X0, X0
	VPADDQ  X0, X8, X8
	ADDQ    $16, R12
	DECL    R11
	JNZ     m12chunk
	ADDQ R9, DI
	DECL CX
	JNZ  m12row
	VPSRLDQ $8, X8, X9
	VMOVQ   X8, AX
	VMOVQ   X9, BX
	ADDQ    BX, AX
	MOVQ    AX, 40(DX)

	// ---- 模式 13：clamp(avg + (avg - topLeft) / 2) ----
	// 除法向零截断：负数奇数先加一变成偶数，再算术右移一位。
	// ---- mode 13: clamp(avg + (avg - topLeft) / 2) ----
	// Division truncates toward zero: a negative odd difference gets one added
	// to become even, then an arithmetic shift right by one.
	VPXOR X8, X8, X8
	MOVQ  R8, DI
	MOVQ  R10, CX
m13row:
	MOVQ DI, R12
	MOVL $4, R11
m13chunk:
	MOVQ    R12, R13
	SUBQ    R9, R13
	VMOVDQU 0(R12), X0
	VMOVDQU -4(R12), X1
	VMOVDQU 0(R13), X2
	VMOVDQU -4(R13), X3
	VPAND   X2, X1, X4
	VPXOR   X2, X1, X5
	VPSRLW  $1, X5, X5
	VPAND   X13, X5, X5
	VPADDB  X4, X5, X7
	VPMOVZXBW X7, Y4
	VPMOVZXBW X3, Y5
	VPSUBW  Y5, Y4, Y5
	VPSRAW  $15, Y5, Y6
	VPAND   Y15, Y5, Y7
	VPAND   Y6, Y7, Y7
	VPADDW  Y7, Y5, Y5
	VPSRAW  $1, Y5, Y5
	VPADDW  Y4, Y5, Y4
	VEXTRACTI128 $1, Y4, X5
	VPACKUSWB X5, X4, X4
	VPSUBB  X4, X0, X0
	VPSADBW X11, X0, X0
	VPADDQ  X0, X8, X8
	ADDQ    $16, R12
	DECL    R11
	JNZ     m13chunk
	ADDQ R9, DI
	DECL CX
	JNZ  m13row
	VPSRLDQ $8, X8, X9
	VMOVQ   X8, AX
	VMOVQ   X9, BX
	ADDQ    BX, AX
	MOVQ    AX, 48(DX)

	VZEROUPPER
	RET

// 16x16 内部块残差填充的 AVX2 内核：按给定预测模式算出预测字节并写出残差
// （源像素减预测像素，逐通道按模 256），结果与 predict + subPixels 逐位一致。
// 块宽固定 16 像素，行数由调用方给出（底部块可能不足 16 行），块必须落在内部
// （x0>0, y0>0, x1<width），因此左邻、上邻与左上邻的读取都在界内。
//
// AVX2 kernel of the 16x16 interior block residual fill: it forms the
// prediction bytes of the given mode and writes the residual (source minus
// prediction, per channel modulo 256), bit-for-bit identical to predict +
// subPixels. The block is always 16 pixels wide and the caller gives the row
// count (the bottom block may be shorter); the block must be interior
// (x0>0, y0>0, x1<width), so the left, top and top left loads stay in bounds.
//
// func predictorResidualBlockAVX2(mode int, dst, src *uint32, strideBytes, rows int)
TEXT ·predictorResidualBlockAVX2(SB), NOSPLIT, $0-40
	MOVQ mode+0(FP), AX
	MOVQ dst+8(FP), R9
	MOVQ src+16(FP), R8
	MOVQ strideBytes+24(FP), R10
	MOVQ rows+32(FP), R11

	VPBROADCASTD ·predBlack<>(SB), X12
	VMOVDQU      ·predMask7f<>(SB), X13
	VPBROADCASTW ·predOne16<>(SB), Y15

	CMPQ AX, $0
	JE   rmode0
	CMPQ AX, $1
	JE   rmode1
	CMPQ AX, $2
	JE   rmode2
	CMPQ AX, $7
	JE   rmode7
	CMPQ AX, $11
	JE   rmode11
	CMPQ AX, $12
	JE   rmode12
	JMP  rmode13

rmode0:
	MOVQ R8, DI
	MOVQ R9, SI
	MOVQ R11, CX
rm0row:
	MOVQ DI, R12
	MOVQ SI, R13
	MOVL $4, BX
rm0chunk:
	VMOVDQU 0(R12), X0
	VPSUBB  X12, X0, X0
	VMOVDQU X0, 0(R13)
	ADDQ    $16, R12
	ADDQ    $16, R13
	DECL    BX
	JNZ     rm0chunk
	ADDQ R10, DI
	ADDQ R10, SI
	DECL CX
	JNZ  rm0row
	VZEROUPPER
	RET

rmode1:
	MOVQ R8, DI
	MOVQ R9, SI
	MOVQ R11, CX
rm1row:
	MOVQ DI, R12
	MOVQ SI, R13
	MOVL $4, BX
rm1chunk:
	VMOVDQU 0(R12), X0
	VMOVDQU -4(R12), X1
	VPSUBB  X1, X0, X0
	VMOVDQU X0, 0(R13)
	ADDQ    $16, R12
	ADDQ    $16, R13
	DECL    BX
	JNZ     rm1chunk
	ADDQ R10, DI
	ADDQ R10, SI
	DECL CX
	JNZ  rm1row
	VZEROUPPER
	RET

rmode2:
	MOVQ R8, DI
	MOVQ R9, SI
	MOVQ R11, CX
rm2row:
	MOVQ DI, R12
	MOVQ SI, R13
	MOVL $4, BX
rm2chunk:
	MOVQ    R12, AX
	SUBQ    R10, AX
	VMOVDQU 0(R12), X0
	VMOVDQU 0(AX), X1
	VPSUBB  X1, X0, X0
	VMOVDQU X0, 0(R13)
	ADDQ    $16, R12
	ADDQ    $16, R13
	DECL    BX
	JNZ     rm2chunk
	ADDQ R10, DI
	ADDQ R10, SI
	DECL CX
	JNZ  rm2row
	VZEROUPPER
	RET

rmode7:
	MOVQ R8, DI
	MOVQ R9, SI
	MOVQ R11, CX
rm7row:
	MOVQ DI, R12
	MOVQ SI, R13
	MOVL $4, BX
rm7chunk:
	MOVQ    R12, AX
	SUBQ    R10, AX
	VMOVDQU 0(R12), X0
	VMOVDQU -4(R12), X1
	VMOVDQU 0(AX), X2
	VPAND   X2, X1, X3
	VPXOR   X2, X1, X4
	VPSRLW  $1, X4, X4
	VPAND   X13, X4, X4
	VPADDB  X3, X4, X1
	VPSUBB  X1, X0, X0
	VMOVDQU X0, 0(R13)
	ADDQ    $16, R12
	ADDQ    $16, R13
	DECL    BX
	JNZ     rm7chunk
	ADDQ R10, DI
	ADDQ R10, SI
	DECL CX
	JNZ  rm7row
	VZEROUPPER
	RET

rmode11:
	MOVQ R8, DI
	MOVQ R9, SI
	MOVQ R11, CX
rm11row:
	MOVQ DI, R12
	MOVQ SI, R13
	MOVL $4, BX
rm11chunk:
	MOVQ    R12, AX
	SUBQ    R10, AX
	VMOVDQU 0(R12), X0
	VMOVDQU -4(R12), X1
	VMOVDQU 0(AX), X2
	VMOVDQU -4(AX), X3
	VPMOVZXBW X2, Y4
	VPMOVZXBW X3, Y5
	VPSUBW  Y5, Y4, Y4
	VPABSW  Y4, Y4
	VPMADDWD Y15, Y4, Y4
	VPHADDD Y4, Y4, Y4
	VEXTRACTI128 $1, Y4, X5
	VPUNPCKLQDQ X5, X4, X6
	VPMOVZXBW X1, Y4
	VPMOVZXBW X3, Y5
	VPSUBW  Y5, Y4, Y4
	VPABSW  Y4, Y4
	VPMADDWD Y15, Y4, Y4
	VPHADDD Y4, Y4, Y4
	VEXTRACTI128 $1, Y4, X5
	VPUNPCKLQDQ X5, X4, X7
	VPCMPGTD X6, X7, X6
	VPAND   X6, X1, X7
	VPANDN  X2, X6, X2
	VPOR    X2, X7, X2
	VPSUBB  X2, X0, X0
	VMOVDQU X0, 0(R13)
	ADDQ    $16, R12
	ADDQ    $16, R13
	DECL    BX
	JNZ     rm11chunk
	ADDQ R10, DI
	ADDQ R10, SI
	DECL CX
	JNZ  rm11row
	VZEROUPPER
	RET

rmode12:
	MOVQ R8, DI
	MOVQ R9, SI
	MOVQ R11, CX
rm12row:
	MOVQ DI, R12
	MOVQ SI, R13
	MOVL $4, BX
rm12chunk:
	MOVQ    R12, AX
	SUBQ    R10, AX
	VMOVDQU 0(R12), X0
	VMOVDQU -4(R12), X1
	VMOVDQU 0(AX), X2
	VMOVDQU -4(AX), X3
	VPMOVZXBW X1, Y4
	VPMOVZXBW X2, Y5
	VPMOVZXBW X3, Y6
	VPADDW  Y5, Y4, Y4
	VPSUBW  Y6, Y4, Y4
	VEXTRACTI128 $1, Y4, X5
	VPACKUSWB X5, X4, X4
	VPSUBB  X4, X0, X0
	VMOVDQU X0, 0(R13)
	ADDQ    $16, R12
	ADDQ    $16, R13
	DECL    BX
	JNZ     rm12chunk
	ADDQ R10, DI
	ADDQ R10, SI
	DECL CX
	JNZ  rm12row
	VZEROUPPER
	RET

rmode13:
	MOVQ R8, DI
	MOVQ R9, SI
	MOVQ R11, CX
rm13row:
	MOVQ DI, R12
	MOVQ SI, R13
	MOVL $4, BX
rm13chunk:
	MOVQ    R12, AX
	SUBQ    R10, AX
	VMOVDQU 0(R12), X0
	VMOVDQU -4(R12), X1
	VMOVDQU 0(AX), X2
	VMOVDQU -4(AX), X3
	VPAND   X2, X1, X4
	VPXOR   X2, X1, X5
	VPSRLW  $1, X5, X5
	VPAND   X13, X5, X5
	VPADDB  X4, X5, X7
	VPMOVZXBW X7, Y4
	VPMOVZXBW X3, Y5
	VPSUBW  Y5, Y4, Y5
	VPSRAW  $15, Y5, Y6
	VPAND   Y15, Y5, Y7
	VPAND   Y6, Y7, Y7
	VPADDW  Y7, Y5, Y5
	VPSRAW  $1, Y5, Y5
	VPADDW  Y4, Y5, Y4
	VEXTRACTI128 $1, Y4, X5
	VPACKUSWB X5, X4, X4
	VPSUBB  X4, X0, X0
	VMOVDQU X0, 0(R13)
	ADDQ    $16, R12
	ADDQ    $16, R13
	DECL    BX
	JNZ     rm13chunk
	ADDQ R10, DI
	ADDQ R10, SI
	DECL CX
	JNZ  rm13row
	VZEROUPPER
	RET

// 模式常量：0xff000000 按小端存成字节 [0,0,0,255]，0x7f 的字节广播，以及
// 16 位通道里的 1（模式 11 的配对相加与模式 13 的奇数位判断用）。
// Mode constants: 0xff000000 stored little-endian as bytes [0,0,0,255], a byte
// broadcast of 0x7f, and the 16-bit lane value one (used by the pair sums of
// mode 11 and the odd test of mode 13).
DATA ·predBlack<>+0(SB)/4, $0xff000000
GLOBL ·predBlack<>(SB), RODATA|NOPTR, $4
DATA ·predMask7f<>+0(SB)/8, $0x7f7f7f7f7f7f7f7f
DATA ·predMask7f<>+8(SB)/8, $0x7f7f7f7f7f7f7f7f
GLOBL ·predMask7f<>(SB), RODATA|NOPTR, $16
DATA ·predOne16<>+0(SB)/8, $0x0001000100010001
DATA ·predOne16<>+8(SB)/8, $0x0001000100010001
GLOBL ·predOne16<>(SB), RODATA|NOPTR, $16

// func cpuHasAVX2VP8L() bool
TEXT ·cpuHasAVX2VP8L(SB), NOSPLIT, $0-1
	MOVL $0, AX
	CPUID
	CMPL AX, $7
	JB   noavx2p
	MOVL $1, AX
	XORL CX, CX
	CPUID
	MOVL CX, DX
	SHRL $27, DX
	ANDL $3, DX
	CMPL DX, $3
	JNE  noavx2p
	XORL CX, CX
	XGETBV
	ANDL $6, AX
	CMPL AX, $6
	JNE  noavx2p
	MOVL $7, AX
	XORL CX, CX
	CPUID
	MOVL BX, DX
	SHRL $5, DX
	ANDL $1, DX
	MOVB DX, ret+0(FP)
	RET
noavx2p:
	MOVB $0, ret+0(FP)
	RET
