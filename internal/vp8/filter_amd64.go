//go:build amd64 && !purego

package vp8

// filter246SIMD 在支持 AVX2 且未强制标量时把普通环路滤波交给汇编内核，
// 返回 true 表示已经处理完；否则由调用方走标量实现。两个实现逐位一致。
// forceScalar 让同一份二进制里的对照测试能切回标量参考。
//
// filter246SIMD hands the normal loop filter to the assembly kernel when AVX2
// is available and scalar mode is not forced, returning true when it handled
// the call; otherwise the caller runs the scalar implementation. The two agree
// bit for bit. forceScalar lets the comparison tests switch back to the scalar
// reference inside one binary.
func filter246SIMD(p *plane, n, level, ilevel, hlevel, index, iStep, jStep int, fourNotSix bool) bool {
	if !useAVX2 || forceScalar {
		return false
	}
	four := 0
	if fourNotSix {
		four = 1
	}
	// 只接受 normalFilter 用到的两种走向（iStep=1 为水平边、jStep=1 为垂直边）
	// 与 8/16 条边；其它形态退回标量。
	// Only the two orientations normalFilter uses (iStep=1 for a horizontal
	// edge, jStep=1 for a vertical one) and 8/16 edges are accepted; anything
	// else falls back to scalar.
	if n != 8 && n != 16 {
		return false
	}
	if iStep == 1 && jStep > 1 {
		// 水平边：每条边的八个取样在八行上，多条边是连续列。
		// Horizontal edge: the eight samples of each edge live in eight rows,
		// the edges themselves are consecutive columns.
		filter246RowAsm(&p.pix[index], n, jStep, level+1, ilevel+1, hlevel, four)
		return true
	}
	if jStep == 1 && iStep > 1 {
		// 垂直边：多条边是连续行，每个取样是行内连续八个字节。
		// Vertical edge: the edges are consecutive rows and each sample is
		// eight consecutive bytes inside its row.
		filter246ColAsm(&p.pix[index], n, iStep, level+1, ilevel+1, hlevel, four)
		return true
	}
	return false
}

// filter246RowAsm 是水平边走向的 AVX2 内核，实现在 filter_amd64.s。
// filter246RowAsm is the horizontal edge orientation of the AVX2 kernel,
// implemented in filter_amd64.s.
//
//go:noescape
func filter246RowAsm(base *byte, n, stride, level1, ilevel1, hlevel, fourOrSix int)

// filter246ColAsm 是垂直边走向的 AVX2 内核，实现在 filter_amd64.s。
// filter246ColAsm is the vertical edge orientation of the AVX2 kernel,
// implemented in filter_amd64.s.
//
//go:noescape
func filter246ColAsm(base *byte, n, stride, level1, ilevel1, hlevel, fourOrSix int)
