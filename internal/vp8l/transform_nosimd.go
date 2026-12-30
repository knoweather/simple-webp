//go:build !(goexperiment.simd && amd64)

package vp8l

// addGreenSlice 在没有 simd 实验的构建里做减绿逆变换：支持 AVX2 的机器走
// 汇编内核，其余情况逐像素走标量公式，两者逐位一致。
//
// addGreenSlice applies the inverse subtract green transform in builds without
// the simd experiment: machines with AVX2 take the assembly kernel, everything
// else runs the scalar formula pixel by pixel; the two agree bit for bit.
func addGreenSlice(pix []uint32) {
	if addGreenSIMD(pix) {
		return
	}
	for i, p := range pix {
		pix[i] = addGreen(p)
	}
}

// inverseColorSlice 在没有 simd 实验的构建里优先走架构内核，没有内核的
// 平台退回标量颜色逆变换。
//
// inverseColorSlice prefers the architecture kernel in builds without the simd
// experiment and falls back to the scalar inverse colour transform where no
// kernel exists.
func inverseColorSlice(pix []uint32, width, height, bits int, data []uint32) {
	if inverseColorSIMD(pix, width, height, bits, data) {
		return
	}
	inverseColor(pix, width, height, bits, data)
}
