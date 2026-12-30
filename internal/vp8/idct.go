package vp8

// 逆变换，见 RFC 6386 第 14.3、14.4 节。
// Inverse transforms, sections 14.3 and 14.4 of RFC 6386.

const (
	idctC1 = 85627 // Q16 定标系数：65536 * cos(pi/8) * sqrt(2) / Q16 fixed-point coefficient: 65536 * cos(pi/8) * sqrt(2)
	idctC2 = 35468 // Q16 定标系数：65536 * sin(pi/8) * sqrt(2) / Q16 fixed-point coefficient: 65536 * sin(pi/8) * sqrt(2)
)

// idct4x4Kernel 是 4x4 逆变换的入口：支持 AVX2 的 amd64 机器在包初始化时把
// 它换成汇编内核（见 idct_amd64.go），其余平台保持标量实现。两个实现逐位一致。
//
// idct4x4Kernel is the entry point of the 4x4 inverse transform: machines that
// support AVX2 swap in the assembly kernel at package initialisation (see
// idct_amd64.go) while other platforms keep the scalar implementation. The two
// agree bit for bit.
var idct4x4Kernel = addIDCT4PlaneScalar

// addIDCT4Plane 对一个 4x4 块做逆 DCT，并把结果加到平面 (x, y) 处的像素上。
// addIDCT4Plane applies the inverse DCT of one 4x4 block and adds the result
// to the plane at (x, y).
func (d *decoder) addIDCT4Plane(p *plane, x, y, coeffBase int) {
	idct4x4Kernel(d.coeff[coeffBase:coeffBase+16], p.pix[p.at(x, y):], p.stride)
}

// addIDCT4PlaneScalar 是 4x4 逆变换的标量参考实现：两趟蝶形与规范 14.3 节一致，
// 结果加到像素上并钳制到 [0, 255]。coeff 是十六个系数，pix 指向块的左上像素，
// 行步长为 stride。
//
// addIDCT4PlaneScalar is the scalar reference of the 4x4 inverse transform: the
// two butterfly passes follow section 14.3 of the specification, the result is
// added to the pixels and clamped to [0, 255]. coeff holds the sixteen
// coefficients, pix points at the top left pixel of the block and stride is the
// row stride.
func addIDCT4PlaneScalar(coeff []int16, pix []byte, stride int) {
	var m [4][4]int32
	for i := 0; i < 4; i++ {
		a := int32(coeff[i]) + int32(coeff[i+8])
		b := int32(coeff[i]) - int32(coeff[i+8])
		c := (int32(coeff[i+4])*idctC2)>>16 - (int32(coeff[i+12])*idctC1)>>16
		dd := (int32(coeff[i+4])*idctC1)>>16 + (int32(coeff[i+12])*idctC2)>>16
		m[i][0] = a + dd
		m[i][1] = b + c
		m[i][2] = b - c
		m[i][3] = a - dd
	}
	base := 0
	for j := 0; j < 4; j++ {
		dc := m[0][j] + 4
		a := dc + m[2][j]
		b := dc - m[2][j]
		c := (m[1][j]*idctC2)>>16 - (m[3][j]*idctC1)>>16
		dd := (m[1][j]*idctC1)>>16 + (m[3][j]*idctC2)>>16
		pix[base+0] = clip8(int32(pix[base+0]) + (a+dd)>>3)
		pix[base+1] = clip8(int32(pix[base+1]) + (b+c)>>3)
		pix[base+2] = clip8(int32(pix[base+2]) + (b-c)>>3)
		pix[base+3] = clip8(int32(pix[base+3]) + (a-dd)>>3)
		base += stride
	}
}

// addIDCT4DCPlane 只处理仅有 DC 系数的块：把 DC 值均匀加到 4x4 像素上。
// addIDCT4DCPlane adds a block that only has a DC coefficient.
func (d *decoder) addIDCT4DCPlane(p *plane, x, y, coeffBase int) {
	dc := (int32(d.coeff[coeffBase+0]) + 4) >> 3
	base := p.at(x, y)
	for j := 0; j < 4; j++ {
		for i := 0; i < 4; i++ {
			p.pix[base+i] = clip8(int32(p.pix[base+i]) + dc)
		}
		base += p.stride
	}
}

// inverseWHT 对 Y2 块做逆 Walsh-Hamard 变换，并把得到的 DC 值分散写入 16 个亮度块。
// inverseWHT applies the inverse Walsh Hadamard transform to the Y2 block and
// scatters the resulting DC values into the 16 luma blocks.
func (d *decoder) inverseWHT() {
	const whtBase = 384
	var m [16]int32
	for i := 0; i < 4; i++ {
		a0 := int32(d.coeff[whtBase+0+i]) + int32(d.coeff[whtBase+12+i])
		a1 := int32(d.coeff[whtBase+4+i]) + int32(d.coeff[whtBase+8+i])
		a2 := int32(d.coeff[whtBase+4+i]) - int32(d.coeff[whtBase+8+i])
		a3 := int32(d.coeff[whtBase+0+i]) - int32(d.coeff[whtBase+12+i])
		m[0+i] = a0 + a1
		m[8+i] = a0 - a1
		m[4+i] = a3 + a2
		m[12+i] = a3 - a2
	}
	out := 0
	for i := 0; i < 4; i++ {
		dc := m[0+i*4] + 3
		a0 := dc + m[3+i*4]
		a1 := m[1+i*4] + m[2+i*4]
		a2 := m[1+i*4] - m[2+i*4]
		a3 := dc - m[3+i*4]
		d.coeff[out+0] = int16((a0 + a1) >> 3)
		d.coeff[out+16] = int16((a3 + a2) >> 3)
		d.coeff[out+32] = int16((a0 - a1) >> 3)
		d.coeff[out+48] = int16((a3 - a2) >> 3)
		out += 64
	}
}

// clip8 把带符号值钳制到无符号 8 位范围 [0, 255]。
// clip8 clamps a signed value to the unsigned 8 bit range [0, 255].
func clip8(v int32) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}
