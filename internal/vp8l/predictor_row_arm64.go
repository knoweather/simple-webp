//go:build arm64 && !purego

package vp8l

// predictorRowSIMD 在 ARM64 上用 NEON 处理 VP8L 逆预测器里不依赖左邻的
// 模式（0/2/3/4/8/9）：每次 4 个像素（16 字节），不足 4 个像素和最右列的
// 回绕像素由标量补齐。
//
// predictorRowSIMD handles the VP8L inverse predictor modes that do not depend
// on the left pixel (0/2/3/4/8/9) with NEON on ARM64: four pixels (16 bytes)
// per step, with the under-four tail and the rightmost-column wrap-around pixel
// finished scalar.
func predictorRowSIMD(mode int, row, prev []uint32, xStart, xEnd int) bool {
	if xStart <= 0 || xEnd > len(row) || xStart >= xEnd || len(prev) != len(row) {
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
			predictorRow0AsmNEON(rp, pp, chunks)
		case 2:
			predictorRow2AsmNEON(rp, pp, chunks)
		case 3:
			predictorRow3AsmNEON(rp, pp, chunks)
		case 4:
			predictorRow4AsmNEON(rp, pp, chunks)
		case 8:
			predictorRow8AsmNEON(rp, pp, chunks)
		case 9:
			predictorRow9AsmNEON(rp, pp, chunks)
		}
	}
	done := xStart + chunks*4
	if done < xEnd {
		predictorRowTailScalar(mode, row, prev, done, xEnd)
	}
	return true
}

//go:noescape
func predictorRow0AsmNEON(row, prev *uint32, chunks int)

//go:noescape
func predictorRow2AsmNEON(row, prev *uint32, chunks int)

//go:noescape
func predictorRow3AsmNEON(row, prev *uint32, chunks int)

//go:noescape
func predictorRow4AsmNEON(row, prev *uint32, chunks int)

//go:noescape
func predictorRow8AsmNEON(row, prev *uint32, chunks int)

//go:noescape
func predictorRow9AsmNEON(row, prev *uint32, chunks int)
