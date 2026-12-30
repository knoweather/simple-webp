//go:build amd64 && !purego

#include "textflag.h"

// 普通环路滤波 filter246 的 AVX2 内核，逐像素与标量 filter246Scalar 一致。
//
// 一次处理 16 条（不足 16 条时取 8 条）互相独立的边，所有算术在 16 位有符号
// 通道里完成：像素 0..255 装进 int16，差值、钳位与乘加都不会溢出。三个模式
// （陡边只动内侧两像素 / 4 像素滤波 / 6 像素滤波）各自的修正量先算出来，再用
// 三条互斥的掩码把它们遮成 0 或原值后加到原像素上；最后统一用 packuswb 饱和
// 到 [0,255]，等价于标量的 clamp255。
//
// 边界有两种走向：
//   - 水平边（iStep=1，jStep=stride）：一条边的八个取样像素分布在八行上，16 条
//     边就是同一行里连续的 16 个字节，直接用 VPMOVZXBW 装载、pack 后写回。
//   - 垂直边（iStep=stride，jStep=1）：一条边的八个取样像素是同一行里连续的
//     八个字节，16 条边分布在 16 行上；先用 8x8 字节转置把八列像素拼成八个
//     跨行向量，算完再转置回去。
//
// AVX2 kernel of the normal loop filter filter246, matching filter246Scalar
// pixel by pixel.
//
// One call handles 16 independent edges (8 when fewer are given) and does all
// arithmetic in 16-bit signed lanes: pixels 0..255 widened to int16 never
// overflow on differences, clamps or the small multiplies. The deltas of the
// three modes (steep edge touches only the inner two pixels, four or six pixel
// smoothing) are computed separately, masked to zero or kept with three
// mutually exclusive masks and added to the original pixels; packuswb then
// saturates to [0,255], exactly like clamp255 in the scalar code.
//
// Edges come in two orientations:
//   - horizontal edge (iStep=1, jStep=stride): the eight samples of one edge
//     sit in eight rows, so 16 edges are 16 consecutive bytes of a row: load
//     with VPMOVZXBW, pack and store straight back.
//   - vertical edge (iStep=stride, jStep=1): the eight samples of one edge are
//     eight consecutive bytes of one row, spread over 16 rows for 16 edges.
//     An 8x8 byte transpose gathers the eight columns into row-crossing vectors
//     and transposes them back after the maths.

// func filter246RowAsm(base *byte, n, stride, level1, ilevel1, hlevel, fourOrSix int)
//
// level1 与 ilevel1 是 level+1、ilevel+1：判断「edge <= level」时用有符号比较
// 「level+1 > edge」一步得到掩码，省掉取反。
// level1 and ilevel1 are level+1 and ilevel+1: "edge <= level" becomes the
// signed compare "level+1 > edge", yielding the mask directly with no invert.
TEXT ·filter246RowAsm(SB), NOSPLIT, $0-56
	MOVQ base+0(FP), DI
	MOVQ n+8(FP), CX
	MOVQ stride+16(FP), AX
	MOVQ fourOrSix+48(FP), BX

	// 八行取样像素的行首地址 R8..R15 = p3..q3。
	// Row bases R8..R15 for the eight sample rows p3..q3.
	MOVQ DI, R12
	MOVQ DI, R13
	ADDQ AX, R13
	MOVQ R13, R14
	ADDQ AX, R14
	MOVQ R14, R15
	ADDQ AX, R15
	MOVQ DI, R11
	SUBQ AX, R11
	MOVQ R11, R10
	SUBQ AX, R10
	MOVQ R10, R9
	SUBQ AX, R9
	MOVQ R9, R8
	SUBQ AX, R8

	CMPQ CX, $16
	JNE rowLoad8
	VPMOVZXBW 0(R8), Y0
	VPMOVZXBW 0(R9), Y1
	VPMOVZXBW 0(R10), Y2
	VPMOVZXBW 0(R11), Y3
	VPMOVZXBW 0(R12), Y4
	VPMOVZXBW 0(R13), Y5
	VPMOVZXBW 0(R14), Y6
	VPMOVZXBW 0(R15), Y7
	JMP rowLoaded
rowLoad8:
	// 8 列时只装 8 字节，高 8 个通道留零，算完只写回低 8 个。
	// With 8 columns only 8 bytes load; the upper 8 lanes stay zero and
	// only the low 8 get stored back.
	VMOVQ 0(R8), X8
	VPMOVZXBW X8, Y0
	VMOVQ 0(R9), X8
	VPMOVZXBW X8, Y1
	VMOVQ 0(R10), X8
	VPMOVZXBW X8, Y2
	VMOVQ 0(R11), X8
	VPMOVZXBW X8, Y3
	VMOVQ 0(R12), X8
	VPMOVZXBW X8, Y4
	VMOVQ 0(R13), X8
	VPMOVZXBW X8, Y5
	VMOVQ 0(R14), X8
	VPMOVZXBW X8, Y6
	VMOVQ 0(R15), X8
	VPMOVZXBW X8, Y7
rowLoaded:
	// 广播三个阈值到 Y8..Y10（Y8..Y10 此时尚未承载数据）。
	// Broadcast the three thresholds into Y8..Y10, which hold no data yet.
	MOVQ level1+24(FP), SI
	VMOVD SI, X8
	VPBROADCASTW X8, Y8
	MOVQ ilevel1+32(FP), SI
	VMOVD SI, X9
	VPBROADCASTW X9, Y9
	MOVQ hlevel+40(FP), SI
	VMOVD SI, X10
	VPBROADCASTW X10, Y10
	CALL filter246Vec<>(SB)

	CMPQ CX, $16
	JNE rowStore8
	VPACKUSWB Y1, Y1, Y11
	VMOVQ X11, 0(R9)
	VEXTRACTI128 $1, Y11, X12
	VMOVQ X12, 8(R9)
	VPACKUSWB Y2, Y2, Y11
	VMOVQ X11, 0(R10)
	VEXTRACTI128 $1, Y11, X12
	VMOVQ X12, 8(R10)
	VPACKUSWB Y3, Y3, Y11
	VMOVQ X11, 0(R11)
	VEXTRACTI128 $1, Y11, X12
	VMOVQ X12, 8(R11)
	VPACKUSWB Y4, Y4, Y11
	VMOVQ X11, 0(R12)
	VEXTRACTI128 $1, Y11, X12
	VMOVQ X12, 8(R12)
	VPACKUSWB Y5, Y5, Y11
	VMOVQ X11, 0(R13)
	VEXTRACTI128 $1, Y11, X12
	VMOVQ X12, 8(R13)
	VPACKUSWB Y6, Y6, Y11
	VMOVQ X11, 0(R14)
	VEXTRACTI128 $1, Y11, X12
	VMOVQ X12, 8(R14)
	JMP rowDone
rowStore8:
	VPACKUSWB Y1, Y1, Y11
	VMOVQ X11, 0(R9)
	VPACKUSWB Y2, Y2, Y11
	VMOVQ X11, 0(R10)
	VPACKUSWB Y3, Y3, Y11
	VMOVQ X11, 0(R11)
	VPACKUSWB Y4, Y4, Y11
	VMOVQ X11, 0(R12)
	VPACKUSWB Y5, Y5, Y11
	VMOVQ X11, 0(R13)
	VPACKUSWB Y6, Y6, Y11
	VMOVQ X11, 0(R14)
rowDone:
	VZEROUPPER
	RET

// func filter246ColAsm(base *byte, n, stride, level1, ilevel1, hlevel, fourOrSix int)
//
// 垂直边走向：n 是行数（8 或 16），stride 是行步长。栈上的 128 字节矩阵按
// 列优先放八列像素，每列 16 字节（前 8 字节是前 8 行，后 8 字节是后 8 行），
// 正好对齐 VPMOVZXBW 的 16 字节装载。
// Vertical edge orientation: n is the number of rows (8 or 16) and stride the
// row stride. The 128-byte stack matrix keeps the eight pixel columns column
// major, 16 bytes per column (first 8 bytes rows 0..7, next 8 rows 8..15),
// exactly what VPMOVZXBW wants to load.
TEXT ·filter246ColAsm(SB), NOSPLIT, $144-56
	MOVQ base+0(FP), DI
	MOVQ n+8(FP), CX
	MOVQ stride+16(FP), AX
	MOVQ fourOrSix+48(FP), BX

	// 清空矩阵：8 行时后 8 行保持零，高 8 个通道随之为零。
	// Clear the matrix: with 8 rows the trailing 8 row bytes stay zero, so
	// the upper 8 lanes are zero too.
	VPXOR Y11, Y11, Y11
	VMOVDQU Y11, 0(SP)
	VMOVDQU Y11, 32(SP)
	VMOVDQU Y11, 64(SP)
	VMOVDQU Y11, 96(SP)

	MOVQ DI, R8
	VMOVQ -4(R8), X0
	ADDQ AX, R8
	VMOVQ -4(R8), X1
	ADDQ AX, R8
	VMOVQ -4(R8), X2
	ADDQ AX, R8
	VMOVQ -4(R8), X3
	ADDQ AX, R8
	VMOVQ -4(R8), X4
	ADDQ AX, R8
	VMOVQ -4(R8), X5
	ADDQ AX, R8
	VMOVQ -4(R8), X6
	ADDQ AX, R8
	VMOVQ -4(R8), X7
	ADDQ AX, R8
	CALL transpose8x8Bytes<>(SB)
	VMOVQ X8, 0(SP)
	VPSRLDQ $8, X8, X12
	VMOVQ X12, 16(SP)
	VMOVQ X9, 32(SP)
	VPSRLDQ $8, X9, X12
	VMOVQ X12, 48(SP)
	VMOVQ X10, 64(SP)
	VPSRLDQ $8, X10, X12
	VMOVQ X12, 80(SP)
	VMOVQ X11, 96(SP)
	VPSRLDQ $8, X11, X12
	VMOVQ X12, 112(SP)

	CMPQ CX, $16
	JNE colLoaded
	VMOVQ -4(R8), X0
	ADDQ AX, R8
	VMOVQ -4(R8), X1
	ADDQ AX, R8
	VMOVQ -4(R8), X2
	ADDQ AX, R8
	VMOVQ -4(R8), X3
	ADDQ AX, R8
	VMOVQ -4(R8), X4
	ADDQ AX, R8
	VMOVQ -4(R8), X5
	ADDQ AX, R8
	VMOVQ -4(R8), X6
	ADDQ AX, R8
	VMOVQ -4(R8), X7
	CALL transpose8x8Bytes<>(SB)
	VMOVQ X8, 8(SP)
	VPSRLDQ $8, X8, X12
	VMOVQ X12, 24(SP)
	VMOVQ X9, 40(SP)
	VPSRLDQ $8, X9, X12
	VMOVQ X12, 56(SP)
	VMOVQ X10, 72(SP)
	VPSRLDQ $8, X10, X12
	VMOVQ X12, 88(SP)
	VMOVQ X11, 104(SP)
	VPSRLDQ $8, X11, X12
	VMOVQ X12, 120(SP)
colLoaded:
	VPMOVZXBW 0(SP), Y0
	VPMOVZXBW 16(SP), Y1
	VPMOVZXBW 32(SP), Y2
	VPMOVZXBW 48(SP), Y3
	VPMOVZXBW 64(SP), Y4
	VPMOVZXBW 80(SP), Y5
	VPMOVZXBW 96(SP), Y6
	VPMOVZXBW 112(SP), Y7

	MOVQ level1+24(FP), SI
	VMOVD SI, X8
	VPBROADCASTW X8, Y8
	MOVQ ilevel1+32(FP), SI
	VMOVD SI, X9
	VPBROADCASTW X9, Y9
	MOVQ hlevel+40(FP), SI
	VMOVD SI, X10
	VPBROADCASTW X10, Y10
	CALL filter246Vec<>(SB)

	// 八列（含未改动的 p3、q3）打包回字节矩阵，随后转置回行写回。
	// Pack all eight columns (including untouched p3 and q3) back into the
	// byte matrix, then transpose back to rows and store.
	VPACKUSWB Y0, Y0, Y11
	VMOVQ X11, 0(SP)
	VEXTRACTI128 $1, Y11, X12
	VMOVQ X12, 8(SP)
	VPACKUSWB Y1, Y1, Y11
	VMOVQ X11, 16(SP)
	VEXTRACTI128 $1, Y11, X12
	VMOVQ X12, 24(SP)
	VPACKUSWB Y2, Y2, Y11
	VMOVQ X11, 32(SP)
	VEXTRACTI128 $1, Y11, X12
	VMOVQ X12, 40(SP)
	VPACKUSWB Y3, Y3, Y11
	VMOVQ X11, 48(SP)
	VEXTRACTI128 $1, Y11, X12
	VMOVQ X12, 56(SP)
	VPACKUSWB Y4, Y4, Y11
	VMOVQ X11, 64(SP)
	VEXTRACTI128 $1, Y11, X12
	VMOVQ X12, 72(SP)
	VPACKUSWB Y5, Y5, Y11
	VMOVQ X11, 80(SP)
	VEXTRACTI128 $1, Y11, X12
	VMOVQ X12, 88(SP)
	VPACKUSWB Y6, Y6, Y11
	VMOVQ X11, 96(SP)
	VEXTRACTI128 $1, Y11, X12
	VMOVQ X12, 104(SP)
	VPACKUSWB Y7, Y7, Y11
	VMOVQ X11, 112(SP)
	VEXTRACTI128 $1, Y11, X12
	VMOVQ X12, 120(SP)

	VMOVQ 0(SP), X0
	VMOVQ 16(SP), X1
	VMOVQ 32(SP), X2
	VMOVQ 48(SP), X3
	VMOVQ 64(SP), X4
	VMOVQ 80(SP), X5
	VMOVQ 96(SP), X6
	VMOVQ 112(SP), X7
	CALL transpose8x8Bytes<>(SB)
	MOVQ DI, R8
	VMOVQ X8, -4(R8)
	ADDQ AX, R8
	VPSRLDQ $8, X8, X12
	VMOVQ X12, -4(R8)
	ADDQ AX, R8
	VMOVQ X9, -4(R8)
	ADDQ AX, R8
	VPSRLDQ $8, X9, X12
	VMOVQ X12, -4(R8)
	ADDQ AX, R8
	VMOVQ X10, -4(R8)
	ADDQ AX, R8
	VPSRLDQ $8, X10, X12
	VMOVQ X12, -4(R8)
	ADDQ AX, R8
	VMOVQ X11, -4(R8)
	ADDQ AX, R8
	VPSRLDQ $8, X11, X12
	VMOVQ X12, -4(R8)
	ADDQ AX, R8

	CMPQ CX, $16
	JNE colDone
	VMOVQ 8(SP), X0
	VMOVQ 24(SP), X1
	VMOVQ 40(SP), X2
	VMOVQ 56(SP), X3
	VMOVQ 72(SP), X4
	VMOVQ 88(SP), X5
	VMOVQ 104(SP), X6
	VMOVQ 120(SP), X7
	CALL transpose8x8Bytes<>(SB)
	VMOVQ X8, -4(R8)
	ADDQ AX, R8
	VPSRLDQ $8, X8, X12
	VMOVQ X12, -4(R8)
	ADDQ AX, R8
	VMOVQ X9, -4(R8)
	ADDQ AX, R8
	VPSRLDQ $8, X9, X12
	VMOVQ X12, -4(R8)
	ADDQ AX, R8
	VMOVQ X10, -4(R8)
	ADDQ AX, R8
	VPSRLDQ $8, X10, X12
	VMOVQ X12, -4(R8)
	ADDQ AX, R8
	VMOVQ X11, -4(R8)
	ADDQ AX, R8
	VPSRLDQ $8, X11, X12
	VMOVQ X12, -4(R8)
colDone:
	VZEROUPPER
	RET

// transpose8x8Bytes 把 X0..X7 低 64 位里的 8 行 8 字节矩阵转置，结果放回
// X8..X11：X8 = [列 0, 列 1]（各 8 字节，列内按行升序），X9 = [列 2, 列 3]，
// X10 = [列 4, 列 5]，X11 = [列 6, 列 7]。转置是对称的，把列当行传回来同样
// 得到行。
//
// transpose8x8Bytes transposes the 8x8 byte matrix held in the low 64 bits of
// X0..X7 and leaves the result in X8..X11: X8 = [col 0, col 1] (8 bytes each,
// rows in ascending order within a column), X9 = [col 2, col 3], X10 = [col 4,
// col 5], X11 = [col 6, col 7]. The transpose is symmetric, so feeding the
// columns back as rows yields the original rows.
TEXT transpose8x8Bytes<>(SB), NOSPLIT, $0-0
	VPUNPCKLBW X1, X0, X12
	VPUNPCKLBW X3, X2, X13
	VPUNPCKLBW X5, X4, X14
	VPUNPCKLBW X7, X6, X15
	VPUNPCKLWD X13, X12, X8
	VPUNPCKHWD X13, X12, X9
	VPUNPCKLWD X15, X14, X10
	VPUNPCKHWD X15, X14, X11
	VPUNPCKLDQ X10, X8, X12
	VPUNPCKHDQ X10, X8, X13
	VPUNPCKLDQ X11, X9, X14
	VPUNPCKHDQ X11, X9, X15
	VMOVDQA X12, X8
	VMOVDQA X13, X9
	VMOVDQA X14, X10
	VMOVDQA X15, X11
	RET

// filter246Vec 是滤波的公共向量段：入口 Y0..Y7 依次是 p3..q3（每条边一个
// 16 位通道），Y8..Y10 是广播后的 level+1、ilevel+1、hlevel，BX 非零表示
// 4 像素滤波（fourNotSix）；出口 Y1..Y6 是更新后的 p2..q2 的整数值（尚未
// 饱和，调用方打包时由 packuswb 完成 clamp255），Y0/Y7（p3/q3）保持不变。
//
// filter246Vec is the shared vector body of the filter: on entry Y0..Y7 hold
// p3..q3 (one 16-bit lane per edge), Y8..Y10 hold the broadcast level+1,
// ilevel+1 and hlevel, and non-zero BX selects the four pixel filter
// (fourNotSix); on exit Y1..Y6 hold the updated integer values of p2..q2
// (not yet saturated; the caller's packuswb does clamp255), and Y0/Y7 (p3/q3)
// are untouched.
TEXT filter246Vec<>(SB), NOSPLIT, $256-0
	// ---- 判定掩码 / decision masks ----
	VPSUBW Y3, Y4, Y11     // D0 = q0 - p0
	VPABSW Y11, Y14        // |D0|
	VPSUBW Y5, Y2, Y12     // P1 - Q1
	VPABSW Y12, Y13        // |P1-Q1|
	VPSLLW $1, Y14, Y14
	VPSRLW $1, Y13, Y13
	VPADDW Y13, Y14, Y14    // (|p0-q0|<<1) + (|p1-q1|>>1)
	VPCMPGTW Y14, Y8, Y14   // pass1 = level+1 > edge
	VMOVDQU Y14, 160(SP)

	VPSUBW Y1, Y0, Y13 // |p3-p2|
	VPABSW Y13, Y15
	VPSUBW Y2, Y1, Y13 // |p2-p1|
	VPABSW Y13, Y13
	VPMAXSW Y13, Y15, Y15
	VPSUBW Y3, Y2, Y13 // |p1-p0|，同时用于 HEV / also feeds HEV
	VPABSW Y13, Y13
	VPMAXSW Y13, Y15, Y15
	VPCMPGTW Y10, Y13, Y13 // a10 > hlevel
	VMOVDQU Y13, 128(SP)
	VPSUBW Y4, Y5, Y13 // |q1-q0|，同时用于 HEV / also feeds HEV
	VPABSW Y13, Y13
	VPMAXSW Y13, Y15, Y15
	VPCMPGTW Y10, Y13, Y13 // b10 > hlevel
	VMOVDQU 128(SP), Y14
	VPOR Y13, Y14, Y14
	VMOVDQU Y14, 128(SP)
	VPSUBW Y5, Y6, Y13 // |q2-q1|
	VPABSW Y13, Y13
	VPMAXSW Y13, Y15, Y15
	VPSUBW Y6, Y7, Y13 // |q3-q2|
	VPABSW Y13, Y13
	VPMAXSW Y13, Y15, Y15
	VPCMPGTW Y15, Y9, Y15   // pass2 = ilevel+1 > max diff
	VMOVDQU 160(SP), Y14
	VPAND Y15, Y14, Y14     // active = pass1 & pass2
	VMOVDQU 128(SP), Y15    // hev
	VPAND Y15, Y14, Y11     // mA = active & hev
	VMOVDQU Y11, 0(SP)
	VPANDN Y14, Y15, Y12    // inner = ~hev & active
	TESTQ BX, BX
	JZ sixMask
	VMOVDQU Y12, 32(SP) // four pixel: mB = inner
	VPXOR Y13, Y13, Y13
	VMOVDQU Y13, 64(SP) // mC = 0
	JMP maskDone
sixMask:
	VPXOR Y13, Y13, Y13
	VMOVDQU Y13, 32(SP) // mB = 0
	VMOVDQU Y12, 64(SP) // six pixel: mC = inner
maskDone:

	// ---- 三个模式的修正量 / deltas of the three modes ----
	VPSUBW Y3, Y4, Y11     // D0 = q0 - p0
	VPSUBW Y5, Y2, Y12     // p1 - q1
	VPMAXSW ·filterNeg128<>(SB), Y12, Y12
	VPMINSW ·filter127<>(SB), Y12, Y12 // c1 = clip127(p1-q1)
	VPADDW Y11, Y11, Y13
	VPADDW Y11, Y13, Y13   // a0 = 3*(q0-p0)
	VPADDW Y12, Y13, Y14   // aA = a0 + c1
	VMOVDQA Y14, Y15
	VPMAXSW ·filterNeg128<>(SB), Y15, Y15
	VPMINSW ·filter127<>(SB), Y15, Y15
	VMOVDQU Y15, 128(SP)   // aC = clip127(aA)

	VPXOR Y8, Y8, Y8  // accP0
	VPXOR Y9, Y9, Y9  // accQ0
	VPXOR Y10, Y10, Y10 // acc1 (p1/q1)
	VMOVDQU Y10, 96(SP) // acc2 (p2/q2)

	// 陡边模式：只改 p0、q0 / steep edge mode: only p0 and q0 move.
	VPADDW ·filter4<>(SB), Y14, Y11
	VPSRAW $3, Y11, Y11
	VPMAXSW ·filterNeg16<>(SB), Y11, Y11
	VPMINSW ·filter15<>(SB), Y11, Y11 // a1A
	VPADDW ·filter3<>(SB), Y14, Y15
	VPSRAW $3, Y15, Y15
	VPMAXSW ·filterNeg16<>(SB), Y15, Y15
	VPMINSW ·filter15<>(SB), Y15, Y15 // a2A
	VMOVDQU 0(SP), Y14              // mA
	VPAND Y14, Y15, Y15
	VPADDW Y15, Y8, Y8
	VPAND Y14, Y11, Y11
	VPADDW Y11, Y9, Y9

	// 4 像素模式 / four pixel mode.
	VPADDW ·filter4<>(SB), Y13, Y11
	VPSRAW $3, Y11, Y11
	VPMAXSW ·filterNeg16<>(SB), Y11, Y11
	VPMINSW ·filter15<>(SB), Y11, Y11 // a1B
	VPADDW ·filter3<>(SB), Y13, Y12
	VPSRAW $3, Y12, Y12
	VPMAXSW ·filterNeg16<>(SB), Y12, Y12
	VPMINSW ·filter15<>(SB), Y12, Y12 // a2B
	VPADDW ·filter1<>(SB), Y11, Y13
	VPSRAW $1, Y13, Y13 // a3B
	VMOVDQU 32(SP), Y15 // mB
	VPAND Y15, Y12, Y12
	VPADDW Y12, Y8, Y8
	VPAND Y15, Y11, Y11
	VPADDW Y11, Y9, Y9
	VPAND Y15, Y13, Y13
	VPADDW Y13, Y10, Y10

	// 6 像素模式 / six pixel mode.
	VMOVDQU 128(SP), Y11
	VPMULLW ·filter9<>(SB), Y11, Y11 // T = 9*aC
	VPADDW Y11, Y11, Y12             // 2T
	VPADDW Y11, Y12, Y13             // 3T
	VPADDW ·filter63<>(SB), Y11, Y11
	VPADDW ·filter63<>(SB), Y12, Y12
	VPADDW ·filter63<>(SB), Y13, Y13
	VPSRAW $7, Y11, Y11 // a3C
	VPSRAW $7, Y12, Y12 // a2C
	VPSRAW $7, Y13, Y13 // a1C
	VMOVDQU 64(SP), Y14 // mC
	VPAND Y14, Y13, Y13
	VPADDW Y13, Y8, Y8
	VPADDW Y13, Y9, Y9
	VPAND Y14, Y12, Y12
	VPADDW Y12, Y10, Y10
	VPAND Y14, Y11, Y11
	VMOVDQU 96(SP), Y15
	VPADDW Y11, Y15, Y15

	VPADDW Y15, Y1, Y1 // p2 += a3C&mC
	VPSUBW Y15, Y6, Y6 // q2 -= a3C&mC
	VPADDW Y10, Y2, Y2 // p1 += acc1
	VPSUBW Y10, Y5, Y5 // q1 -= acc1
	VPADDW Y8, Y3, Y3  // p0 += accP0
	VPSUBW Y9, Y4, Y4  // q0 -= accQ0
	RET

// 30 字节（16 个 uint16）的常量向量，给 16 位通道做广播/掩码。
// 32-byte constant vectors (sixteen uint16) for the 16-bit lanes.
DATA ·filter127<>+0(SB)/8, $0x007f007f007f007f
DATA ·filter127<>+8(SB)/8, $0x007f007f007f007f
DATA ·filter127<>+16(SB)/8, $0x007f007f007f007f
DATA ·filter127<>+24(SB)/8, $0x007f007f007f007f
GLOBL ·filter127<>(SB), RODATA|NOPTR, $32

DATA ·filterNeg128<>+0(SB)/8, $0xff80ff80ff80ff80
DATA ·filterNeg128<>+8(SB)/8, $0xff80ff80ff80ff80
DATA ·filterNeg128<>+16(SB)/8, $0xff80ff80ff80ff80
DATA ·filterNeg128<>+24(SB)/8, $0xff80ff80ff80ff80
GLOBL ·filterNeg128<>(SB), RODATA|NOPTR, $32

DATA ·filterNeg16<>+0(SB)/8, $0xfff0fff0fff0fff0
DATA ·filterNeg16<>+8(SB)/8, $0xfff0fff0fff0fff0
DATA ·filterNeg16<>+16(SB)/8, $0xfff0fff0fff0fff0
DATA ·filterNeg16<>+24(SB)/8, $0xfff0fff0fff0fff0
GLOBL ·filterNeg16<>(SB), RODATA|NOPTR, $32

DATA ·filter15<>+0(SB)/8, $0x000f000f000f000f
DATA ·filter15<>+8(SB)/8, $0x000f000f000f000f
DATA ·filter15<>+16(SB)/8, $0x000f000f000f000f
DATA ·filter15<>+24(SB)/8, $0x000f000f000f000f
GLOBL ·filter15<>(SB), RODATA|NOPTR, $32

DATA ·filter4<>+0(SB)/8, $0x0004000400040004
DATA ·filter4<>+8(SB)/8, $0x0004000400040004
DATA ·filter4<>+16(SB)/8, $0x0004000400040004
DATA ·filter4<>+24(SB)/8, $0x0004000400040004
GLOBL ·filter4<>(SB), RODATA|NOPTR, $32

DATA ·filter3<>+0(SB)/8, $0x0003000300030003
DATA ·filter3<>+8(SB)/8, $0x0003000300030003
DATA ·filter3<>+16(SB)/8, $0x0003000300030003
DATA ·filter3<>+24(SB)/8, $0x0003000300030003
GLOBL ·filter3<>(SB), RODATA|NOPTR, $32

DATA ·filter1<>+0(SB)/8, $0x0001000100010001
DATA ·filter1<>+8(SB)/8, $0x0001000100010001
DATA ·filter1<>+16(SB)/8, $0x0001000100010001
DATA ·filter1<>+24(SB)/8, $0x0001000100010001
GLOBL ·filter1<>(SB), RODATA|NOPTR, $32

DATA ·filter9<>+0(SB)/8, $0x0009000900090009
DATA ·filter9<>+8(SB)/8, $0x0009000900090009
DATA ·filter9<>+16(SB)/8, $0x0009000900090009
DATA ·filter9<>+24(SB)/8, $0x0009000900090009
GLOBL ·filter9<>(SB), RODATA|NOPTR, $32

DATA ·filter63<>+0(SB)/8, $0x003f003f003f003f
DATA ·filter63<>+8(SB)/8, $0x003f003f003f003f
DATA ·filter63<>+16(SB)/8, $0x003f003f003f003f
DATA ·filter63<>+24(SB)/8, $0x003f003f003f003f
GLOBL ·filter63<>(SB), RODATA|NOPTR, $32
