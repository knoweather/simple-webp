//go:build riscv64 && !purego

package vp8l

// predictorRowSIMD 在有 RVV 的 RISC-V 机器上处理 VP8L 逆预测器里不依赖
// 左邻的模式（0/2/3/4/8/9）：每次 4 个像素（16 字节），不足 4 个像素和最右列
// 的回绕像素由标量补齐。
//
// predictorRowSIMD handles the VP8L inverse predictor modes that do not depend
// on the left pixel (0/2/3/4/8/9) with RVV on RISC-V machines: four pixels
// (16 bytes) per step, with the under-four tail and the rightmost-column
// wrap-around pixel finished scalar.
func predictorRowSIMD(mode int, row, prev []uint32, xStart, xEnd int) bool {
	if !useRVV || xStart <= 0 || xEnd > len(row) || xStart >= xEnd || len(prev) != len(row) {
		return false
	}
	switch mode {
	case 0, 2, 3, 4, 8, 9:
	default:
		return false
	}
	vecEnd := xEnd
	if (mode == 3 || mode == 9) && xEnd == len(row) {
		vecEnd--
	}
	n := vecEnd - xStart
	if n < 0 {
		n = 0
	}
	chunks := n >> 2
	if chunks > 0 {
		rp, pp := &row[xStart], &prev[xStart]
		switch mode {
		case 0:
			predictorRow0AsmRVV(rp, pp, chunks)
		case 2:
			predictorRow2AsmRVV(rp, pp, chunks)
		case 3:
			predictorRow3AsmRVV(rp, pp, chunks)
		case 4:
			predictorRow4AsmRVV(rp, pp, chunks)
		case 8:
			predictorRow8AsmRVV(rp, pp, chunks)
		case 9:
			predictorRow9AsmRVV(rp, pp, chunks)
		}
	}
	done := xStart + chunks*4
	if done < xEnd {
		predictorRowTailScalar(mode, row, prev, done, xEnd)
	}
	return true
}

//go:noescape
func predictorRow0AsmRVV(row, prev *uint32, chunks int)

//go:noescape
func predictorRow2AsmRVV(row, prev *uint32, chunks int)

//go:noescape
func predictorRow3AsmRVV(row, prev *uint32, chunks int)

//go:noescape
func predictorRow4AsmRVV(row, prev *uint32, chunks int)

//go:noescape
func predictorRow8AsmRVV(row, prev *uint32, chunks int)

//go:noescape
func predictorRow9AsmRVV(row, prev *uint32, chunks int)
