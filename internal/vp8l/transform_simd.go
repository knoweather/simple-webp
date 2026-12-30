//go:build goexperiment.simd && amd64

package vp8l

import "simd/archsimd"

// 无损解码两个逐像素变换的 SIMD 内核：减绿逆变换（addGreenSlice）与颜色
// 逆变换（inverseColorSlice）。两者都按运行期 CPU 特性在 512 / 256 位之间
// 派发，结果与标量参考实现逐位一致；尾部与小块仍走标量。
//
// SIMD kernels for two per pixel inverse transforms of the lossless decoder:
// the inverse subtract green transform (addGreenSlice) and the inverse colour
// transform (inverseColorSlice). Both dispatch at run time between 512 and 256
// bit vectors according to the CPU features and are bit-for-bit identical to
// the scalar reference implementations; tails and small blocks stay scalar.

// addGreenSlice 对整幅像素做减绿逆变换。
//
// addGreenSlice applies the inverse subtract green transform to all pixels.
func addGreenSlice(pix []uint32) {
	if len(pix) >= 16 && archsimd.X86.AVX512() {
		addGreenSIMD512(pix)
		return
	}
	if len(pix) >= 8 && archsimd.X86.AVX2() {
		addGreenSIMD256(pix)
		return
	}
	for i, p := range pix {
		pix[i] = addGreen(p)
	}
}

// addGreenSIMD256 每次处理 8 个像素（256 位）。
//
// addGreenSIMD256 processes eight pixels per iteration (256-bit).
func addGreenSIMD256(pix []uint32) {
	maskFF := archsimd.BroadcastUint32x8(0xff)
	maskAG := archsimd.BroadcastUint32x8(0xff00ff00)
	n := len(pix) &^ 7
	for i := 0; i < n; i += 8 {
		p := archsimd.LoadUint32x8(pix[i:])
		g := p.ShiftAllRight(8).And(maskFF)
		r := p.ShiftAllRight(16).Add(g).And(maskFF)
		b := p.Add(g).And(maskFF)
		p.And(maskAG).Or(r.ShiftAllLeft(16)).Or(b).Store(pix[i:])
	}
	for ; n < len(pix); n++ {
		pix[n] = addGreen(pix[n])
	}
}

// addGreenSIMD512 每次处理 16 个像素（512 位）。
//
// addGreenSIMD512 processes sixteen pixels per iteration (512-bit).
func addGreenSIMD512(pix []uint32) {
	maskFF := archsimd.BroadcastUint32x16(0xff)
	maskAG := archsimd.BroadcastUint32x16(0xff00ff00)
	n := len(pix) &^ 15
	for i := 0; i < n; i += 16 {
		p := archsimd.LoadUint32x16(pix[i:])
		g := p.ShiftAllRight(8).And(maskFF)
		r := p.ShiftAllRight(16).Add(g).And(maskFF)
		b := p.Add(g).And(maskFF)
		p.And(maskAG).Or(r.ShiftAllLeft(16)).Or(b).Store(pix[i:])
	}
	for ; n < len(pix); n++ {
		pix[n] = addGreen(pix[n])
	}
}

// inverseColorSlice 做颜色逆变换：按运行期 CPU 特性选内核，小块（块宽小于
// 向量宽度）退回标量。
//
// inverseColorSlice runs the inverse colour transform: it picks the kernel by
// CPU features and falls back to scalar for small blocks (narrower than the
// vector).
func inverseColorSlice(pix []uint32, width, height, bits int, data []uint32) {
	if width <= 0 || height <= 0 || len(pix) < width*height {
		return
	}
	blockSize := 1 << bits
	if blockSize >= 16 && archsimd.X86.AVX512() {
		inverseColorSIMD512(pix, width, height, bits, data)
		return
	}
	if blockSize >= 8 && archsimd.X86.AVX2() {
		inverseColorSIMD256(pix, width, height, bits, data)
		return
	}
	inverseColor(pix, width, height, bits, data)
}

// inverseColorTail 用标量规则处理一个块内剩余的像素，与 inverseColor 的
// 循环体逐字一致。
//
// inverseColorTail handles the leftover pixels of one block with the scalar
// rule, word for word identical to the loop body of inverseColor.
func inverseColorTail(row []uint32, x0, x1 int, c uint32) {
	greenToRed := int8(c)
	greenToBlue := int8(c >> 8)
	redToBlue := int8(c >> 16)
	for x := x0; x < x1; x++ {
		p := row[x]
		green := int8(p >> 8)
		red := int32(p>>16) & 0xff
		blue := int32(p) & 0xff
		red += colorDelta(greenToRed, green)
		blue += colorDelta(greenToBlue, green)
		blue += colorDelta(redToBlue, int8(red&0xff))
		row[x] = p&0xff00ff00 | uint32(red&0xff)<<16 | uint32(blue&0xff)
	}
}

// inverseColorSIMD256 每次处理一个块内 8 个像素（256 位）。
//
// inverseColorSIMD256 processes eight pixels per iteration inside one block
// (256-bit).
func inverseColorSIMD256(pix []uint32, width, height, bits int, data []uint32) {
	blockSize := 1 << bits
	blockWidth := divRoundUp(width, blockSize)
	maskFF := archsimd.BroadcastInt32x8(0xff)
	maskAG := archsimd.BroadcastInt32x8(int32(-0x00ff0100)) // 0xff00ff00
	for y := 0; y < height; y++ {
		row := pix[y*width : (y+1)*width]
		blocks := data[(y>>bits)*blockWidth:]
		for x0 := 0; x0 < width; x0 += blockSize {
			x1 := x0 + blockSize
			if x1 > width {
				x1 = width
			}
			c := blocks[x0>>bits]
			vgr := archsimd.BroadcastInt32x8(int32(int8(c)))
			vgb := archsimd.BroadcastInt32x8(int32(int8(c >> 8)))
			vrbb := archsimd.BroadcastInt32x8(int32(int8(c >> 16)))
			x := x0
			for ; x+8 <= x1; x += 8 {
				p := archsimd.LoadUint32x8(row[x:])
				pi := p.AsInt32x8()
				green := pi.ShiftAllLeft(16).ShiftAllRight(24)
				red := pi.ShiftAllRight(16).And(maskFF)
				red = red.Add(vgr.Mul(green).ShiftAllRight(5))
				blue := pi.And(maskFF).Add(vgb.Mul(green).ShiftAllRight(5))
				redByte := red.ShiftAllLeft(24).ShiftAllRight(24)
				blue = blue.Add(vrbb.Mul(redByte).ShiftAllRight(5))
				out := pi.And(maskAG).
					Or(red.And(maskFF).ShiftAllLeft(16)).
					Or(blue.And(maskFF)).
					AsUint32x8()
				out.Store(row[x:])
			}
			if x < x1 {
				inverseColorTail(row, x, x1, c)
			}
		}
	}
}

// inverseColorSIMD512 每次处理一个块内 16 个像素（512 位）。
//
// inverseColorSIMD512 processes sixteen pixels per iteration inside one block
// (512-bit).
func inverseColorSIMD512(pix []uint32, width, height, bits int, data []uint32) {
	blockSize := 1 << bits
	blockWidth := divRoundUp(width, blockSize)
	maskFF := archsimd.BroadcastInt32x16(0xff)
	maskAG := archsimd.BroadcastInt32x16(int32(-0x00ff0100)) // 0xff00ff00
	for y := 0; y < height; y++ {
		row := pix[y*width : (y+1)*width]
		blocks := data[(y>>bits)*blockWidth:]
		for x0 := 0; x0 < width; x0 += blockSize {
			x1 := x0 + blockSize
			if x1 > width {
				x1 = width
			}
			c := blocks[x0>>bits]
			vgr := archsimd.BroadcastInt32x16(int32(int8(c)))
			vgb := archsimd.BroadcastInt32x16(int32(int8(c >> 8)))
			vrbb := archsimd.BroadcastInt32x16(int32(int8(c >> 16)))
			x := x0
			for ; x+16 <= x1; x += 16 {
				p := archsimd.LoadUint32x16(row[x:])
				pi := p.AsInt32x16()
				green := pi.ShiftAllLeft(16).ShiftAllRight(24)
				red := pi.ShiftAllRight(16).And(maskFF)
				red = red.Add(vgr.Mul(green).ShiftAllRight(5))
				blue := pi.And(maskFF).Add(vgb.Mul(green).ShiftAllRight(5))
				redByte := red.ShiftAllLeft(24).ShiftAllRight(24)
				blue = blue.Add(vrbb.Mul(redByte).ShiftAllRight(5))
				out := pi.And(maskAG).
					Or(red.And(maskFF).ShiftAllLeft(16)).
					Or(blue.And(maskFF)).
					AsUint32x16()
				out.Store(row[x:])
			}
			if x < x1 {
				inverseColorTail(row, x, x1, c)
			}
		}
	}
}
