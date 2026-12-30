//go:build riscv64 && !purego

package vp8l

// inverseColorSIMD 在有 RVV 的 RISC-V 机器上做颜色逆变换：每块 4 个像素
// 一组，块宽和块高都是 blockSize（1<<bits），块宽不足一块的右边缘像素由
// inverseColorTail 补齐。
//
// inverseColorSIMD runs the inverse colour transform with RVV on RISC-V
// machines: four pixels per step inside a block; block width and height are
// both blockSize (1<<bits), and the right edge of a row narrower than a full
// block is finished by inverseColorTail.
func inverseColorSIMD(pix []uint32, width, height, bits int, data []uint32) bool {
	if !useRVV || width <= 0 || height <= 0 || len(pix) < width*height {
		return false
	}
	blockSize := 1 << bits
	if blockSize < 4 {
		return false
	}
	fullBlocks := width >> bits
	if fullBlocks == 0 {
		return false
	}
	blockWidth := divRoundUp(width, blockSize)
	if len(data) < ((height-1)>>bits+1)*blockWidth {
		return false
	}
	inverseColorAsmRVV(&pix[0], fullBlocks, blockWidth, height, blockSize, width*4, &data[0])
	done := fullBlocks * blockSize
	if done < width {
		for y := 0; y < height; y++ {
			c := data[(y>>bits)*blockWidth+fullBlocks]
			inverseColorTail(pix[y*width:(y+1)*width], done, width, c)
		}
	}
	return true
}

// inverseColorAsmRVV 是整幅图像的颜色逆变换 RVV 内核，实现在
// color_riscv64.s。
//
// inverseColorAsmRVV is the whole-image inverse colour transform RVV kernel in
// color_riscv64.s.
//
//go:noescape
func inverseColorAsmRVV(pix *uint32, fullBlocks, blockWidth, height, blockSize, rowBytes int, data *uint32)
