package vp8

// 帧内预测模式常量（VP8 规范 11 节）；末尾三个是帧边界上使用的 DC 单边
// 变体：分别只依赖顶行、左列，或两者都不依赖。
//
// Intra prediction mode constants (VP8 spec section 11); the last three are
// the one sided DC variants used on frame borders: they depend on the top
// row only, the left column only, or neither.
const (
	predDC = iota
	predTM
	predVE
	predHE
	predRD
	predVR
	predLD
	predVL
	predHD
	predHU
	predDCTop
	predDCLeft
	predDCTopLeft
)

// plane 是帧的一个分量，上方和左侧各留一像素边框，预测时读取邻居不需要
// 边界检查。亮度平面还在右侧多留四列，供 4x4 预测器的右上超出像素使用。
//
// plane is one component of the frame with a one pixel border above and to
// the left, so that predictions can read their neighbours without bounds
// checks. Luma planes also reserve four extra columns on the right for the
// top-right overhang of the 4x4 predictors.
type plane struct {
	pix    []byte
	stride int
	width  int
	height int
	right  int
}

// newPlane 分配平面缓冲：stride 含左侧一列边框，缓冲比 height 多一行。
//
// newPlane allocates a plane buffer: the stride includes the one pixel left
// border and the buffer holds one row more than height.
func newPlane(width, height, right int) *plane {
	stride := width + right + 1
	return &plane{
		pix:    make([]byte, stride*(height+1)),
		stride: stride,
		width:  width,
		height: height,
		right:  right,
	}
}

// at 返回像素 (x, y) 的下标，其中 (-1, -1) 是左上角边框像素。
//
// at returns the index of pixel (x, y), where (-1, -1) is the top left border
// pixel.
func (p *plane) at(x, y int) int {
	return (y+1)*p.stride + x + 1
}

// initBorders 把顶行填成 127、左列填成 129，即规范 12.2 节为帧外像素
// 规定的取值。
//
// initBorders fills the top row with 127 and the left column with 129, the
// values section 12.2 prescribes for pixels outside the frame.
func (p *plane) initBorders() {
	for x := -1; x < p.width+p.right; x++ {
		p.pix[p.at(x, -1)] = 127
	}
	for y := 0; y < p.height; y++ {
		p.pix[p.at(-1, y)] = 129
	}
}

// fillOverhang 把已解码行的最后一列复制到右侧附加列；最右侧的 4x4
// 预测器把这些列当作右上像素。
//
// fillOverhang duplicates the last column of a decoded row into the extra
// columns, which the rightmost 4x4 predictors use as their top-right pixels.
func (p *plane) fillOverhang(y int) {
	if p.right == 0 {
		return
	}
	last := p.pix[p.at(p.width-1, y)]
	for x := p.width; x < p.width+p.right; x++ {
		p.pix[p.at(x, y)] = last
	}
}

// clip255 把 v 截断到 [0, 255] 范围。
//
// clip255 clamps v to the [0, 255] range.
func clip255(v int) byte {
	return byte(min(max(v, 0), 255))
}

// clipInt 把 v 截断到 [lo, hi] 范围。
//
// clipInt clamps v to the [lo, hi] range.
func clipInt(v, lo, hi int) int {
	return min(max(v, lo), hi)
}

// avg2 把 (a+b)/2 向上取整。
//
// avg2 rounds (a+b)/2 up.
func avg2(a, b int) int { return (a + b + 1) >> 1 }

// avg3 是对角预测模式使用的平滑平均 (a+2*b+c+2)/4。
//
// avg3 is the smoothed average (a+2*b+c+2)/4 used by the diagonal predictors.
func avg3(a, b, c int) int { return (a + 2*b + c + 2) >> 2 }

// predict4 以 (x, y) 为左上角写出 4x4 亮度预测块。
//
// predict4 writes the 4x4 predicted block with its top left corner at (x, y).
func (d *decoder) predict4(mode uint8, x, y int) {
	p := d.y
	stride := p.stride
	base := p.at(x, y)
	top := base - stride
	b := int(p.pix[top])
	c := int(p.pix[top+1])
	dd := int(p.pix[top+2])
	e := int(p.pix[top+3])
	b1 := base + stride
	b2 := b1 + stride
	b3 := b2 + stride

	// 每个模式只读自己用到的邻居像素：主模式里的 DC/TM/HE 不需要右上四个
	// 像素，也就不必进入 x&15==12 的分支去取 d.tr。
	// Every mode loads only the neighbours it actually uses: DC/TM/HE do not
	// need the four top right pixels, so they skip the x&15==12 branch to d.tr.
	switch mode {
	case predDC:
		pp := int(p.pix[base-1])
		q := int(p.pix[base+stride-1])
		r := int(p.pix[base+2*stride-1])
		s := int(p.pix[base+3*stride-1])
		avg := (b + c + dd + e + pp + q + r + s + 4) >> 3
		fillBlock4At(p, base, byte(avg))

	case predTM:
		a := int(p.pix[top-1])
		// 顶行减 a 先算好，四行只做加法与截断；行基址一次算齐，省掉每像素
		// 一次 at 乘法与数组字面量。
		// Precompute top minus a, so each row is an add and a clamp; the row
		// bases are computed once, saving a per pixel at multiply.
		t0, t1, t2, t3 := b-a, c-a, dd-a, e-a
		for j := 0; j < 4; j++ {
			left := int(p.pix[base-1])
			row := p.pix[base : base+4]
			row[0] = clip255(left + t0)
			row[1] = clip255(left + t1)
			row[2] = clip255(left + t2)
			row[3] = clip255(left + t3)
			base += stride
		}

	case predVE:
		a := int(p.pix[top-1])
		var f int
		if x&15 == 12 {
			f = int(d.tr[0])
		} else {
			f = int(p.pix[top+4])
		}
		c0 := byte(avg3(a, b, c))
		c1 := byte(avg3(b, c, dd))
		c2 := byte(avg3(c, dd, e))
		c3 := byte(avg3(dd, e, f))
		for _, rb := range [4]int{base, b1, b2, b3} {
			row := p.pix[rb : rb+4]
			row[0], row[1], row[2], row[3] = c0, c1, c2, c3
		}

	case predHE:
		a := int(p.pix[top-1])
		pp := int(p.pix[base-1])
		q := int(p.pix[base+stride-1])
		r := int(p.pix[base+2*stride-1])
		s := int(p.pix[base+3*stride-1])
		for j, v := range [4]byte{
			byte(avg3(a, pp, q)),
			byte(avg3(pp, q, r)),
			byte(avg3(q, r, s)),
			byte(avg3(r, s, s)),
		} {
			row := p.pix[base+j*stride : base+j*stride+4]
			row[0], row[1], row[2], row[3] = v, v, v, v
		}

	case predRD:
		a := int(p.pix[top-1])
		pp := int(p.pix[base-1])
		q := int(p.pix[base+stride-1])
		r := int(p.pix[base+2*stride-1])
		s := int(p.pix[base+3*stride-1])
		srq := avg3(s, r, q)
		rqp := avg3(r, q, pp)
		qpa := avg3(q, pp, a)
		pab := avg3(pp, a, b)
		abc := avg3(a, b, c)
		bcd := avg3(b, c, dd)
		cde := avg3(c, dd, e)
		set4At(p, base, pab, abc, bcd, cde)
		set4At(p, b1, qpa, pab, abc, bcd)
		set4At(p, b2, rqp, qpa, pab, abc)
		set4At(p, b3, srq, rqp, qpa, pab)

	case predVR:
		a := int(p.pix[top-1])
		pp := int(p.pix[base-1])
		q := int(p.pix[base+stride-1])
		r := int(p.pix[base+2*stride-1])
		ab := avg2(a, b)
		bc := avg2(b, c)
		cd := avg2(c, dd)
		de := avg2(dd, e)
		rqp := avg3(r, q, pp)
		qpa := avg3(q, pp, a)
		pab := avg3(pp, a, b)
		abc := avg3(a, b, c)
		bcd := avg3(b, c, dd)
		cde := avg3(c, dd, e)
		set4At(p, base, ab, bc, cd, de)
		set4At(p, b1, pab, abc, bcd, cde)
		set4At(p, b2, qpa, ab, bc, cd)
		set4At(p, b3, rqp, pab, abc, bcd)

	case predLD:
		// LD 与 VL 只看顶行，顶行八像素 a..i 里 a 是 top-1 的左上像素、
		// b..i 是 top..top+7。
		// LD and VL only look at the top row; in a..i, a is the top left corner
		// at top-1 and b..i are top..top+7.
		var f, g, h, i8 int
		if x&15 == 12 {
			f, g, h, i8 = int(d.tr[0]), int(d.tr[1]), int(d.tr[2]), int(d.tr[3])
		} else {
			f = int(p.pix[top+4])
			g = int(p.pix[top+5])
			h = int(p.pix[top+6])
			i8 = int(p.pix[top+7])
		}
		abc := avg3(b, c, dd)
		bcd := avg3(c, dd, e)
		cde := avg3(dd, e, f)
		def := avg3(e, f, g)
		efg := avg3(f, g, h)
		fgh := avg3(g, h, i8)
		ghh := avg3(h, i8, i8)
		set4At(p, base, abc, bcd, cde, def)
		set4At(p, b1, bcd, cde, def, efg)
		set4At(p, b2, cde, def, efg, fgh)
		set4At(p, b3, def, efg, fgh, ghh)

	case predVL:
		var f, g, h, i8 int
		if x&15 == 12 {
			f, g, h, i8 = int(d.tr[0]), int(d.tr[1]), int(d.tr[2]), int(d.tr[3])
		} else {
			f = int(p.pix[top+4])
			g = int(p.pix[top+5])
			h = int(p.pix[top+6])
			i8 = int(p.pix[top+7])
		}
		ab := avg2(b, c)
		bc := avg2(c, dd)
		cd := avg2(dd, e)
		de := avg2(e, f)
		abc := avg3(b, c, dd)
		bcd := avg3(c, dd, e)
		cde := avg3(dd, e, f)
		def := avg3(e, f, g)
		efg := avg3(f, g, h)
		fgh := avg3(g, h, i8)
		set4At(p, base, ab, bc, cd, de)
		set4At(p, b1, abc, bcd, cde, def)
		set4At(p, b2, bc, cd, de, efg)
		set4At(p, b3, bcd, cde, def, fgh)

	case predHD:
		a := int(p.pix[top-1])
		pp := int(p.pix[base-1])
		q := int(p.pix[base+stride-1])
		r := int(p.pix[base+2*stride-1])
		s := int(p.pix[base+3*stride-1])
		sr := avg2(s, r)
		rq := avg2(r, q)
		qp := avg2(q, pp)
		pa := avg2(pp, a)
		srq := avg3(s, r, q)
		rqp := avg3(r, q, pp)
		qpa := avg3(q, pp, a)
		pab := avg3(pp, a, b)
		abc := avg3(a, b, c)
		bcd := avg3(b, c, dd)
		set4At(p, base, pa, pab, abc, bcd)
		set4At(p, b1, qp, qpa, pa, pab)
		set4At(p, b2, rq, rqp, qp, qpa)
		set4At(p, b3, sr, srq, rq, rqp)

	case predHU:
		pp := int(p.pix[base-1])
		q := int(p.pix[base+stride-1])
		r := int(p.pix[base+2*stride-1])
		s := int(p.pix[base+3*stride-1])
		pq := avg2(pp, q)
		qr := avg2(q, r)
		rs := avg2(r, s)
		pqr := avg3(pp, q, r)
		qrs := avg3(q, r, s)
		rss := avg3(r, s, s)
		set4At(p, base, pq, pqr, qr, qrs)
		set4At(p, b1, qr, qrs, rs, rss)
		set4At(p, b2, rs, rss, s, s)
		set4At(p, b3, s, s, s, s)
	}
}

// set4At 在平面的 base 位置写出一行四个像素。
//
// set4At writes one row of four pixels at base in the plane.
func set4At(p *plane, base int, v0, v1, v2, v3 int) {
	row := p.pix[base : base+4]
	row[0] = clip255(v0)
	row[1] = clip255(v1)
	row[2] = clip255(v2)
	row[3] = clip255(v3)
}

// fillBlock4At 把以 base 为左上角的 4x4 块填成常量 v。
//
// fillBlock4At fills the 4x4 block at base with the constant v.
func fillBlock4At(p *plane, base int, v byte) {
	for j := 0; j < 4; j++ {
		row := p.pix[base : base+4]
		row[0], row[1], row[2], row[3] = v, v, v, v
		base += p.stride
	}
}

// predict8 在 (x, y) 处写出 8x8 色度预测块。
//
// predict8 writes the 8x8 chroma prediction block at (x, y).
func (d *decoder) predict8(p *plane, mode uint8, x, y int) {
	a := int(p.pix[p.at(x-1, y-1)])
	switch mode {
	case predDC:
		sum := 8
		for i := 0; i < 8; i++ {
			sum += int(p.pix[p.at(x+i, y-1)])
			sum += int(p.pix[p.at(x-1, y+i)])
		}
		v := byte(sum / 16)
		fillBlock(p, x, y, 8, v)
	case predDCTop:
		sum := 4
		for j := 0; j < 8; j++ {
			sum += int(p.pix[p.at(x-1, y+j)])
		}
		fillBlock(p, x, y, 8, byte(sum/8))
	case predDCLeft:
		sum := 4
		for i := 0; i < 8; i++ {
			sum += int(p.pix[p.at(x+i, y-1)])
		}
		fillBlock(p, x, y, 8, byte(sum/8))
	case predDCTopLeft:
		fillBlock(p, x, y, 8, 128)
	case predTM:
		top := p.pix[p.at(x, y-1):]
		base := p.at(x, y)
		leftIdx := p.at(x-1, y)
		for j := 0; j < 8; j++ {
			left := int(p.pix[leftIdx+j*p.stride])
			row := p.pix[base : base+8]
			for i := range row {
				row[i] = clip255(left + int(top[i]) - a)
			}
			base += p.stride
		}
	case predVE:
		top := p.pix[p.at(x, y-1):]
		base := p.at(x, y)
		for j := 0; j < 8; j++ {
			copy(p.pix[base:base+8], top[:8])
			base += p.stride
		}
	case predHE:
		base := p.at(x, y)
		leftIdx := p.at(x-1, y)
		for j := 0; j < 8; j++ {
			left := p.pix[leftIdx+j*p.stride]
			row := p.pix[base : base+8]
			for i := range row {
				row[i] = left
			}
			base += p.stride
		}
	}
}

// predict16 在 (x, y) 处写出 16x16 亮度预测块。
//
// predict16 writes the 16x16 luma prediction block at (x, y).
func (d *decoder) predict16(mode uint8, x, y int) {
	p := d.y
	a := int(p.pix[p.at(x-1, y-1)])
	switch mode {
	case predDC:
		sum := 16
		for i := 0; i < 16; i++ {
			sum += int(p.pix[p.at(x+i, y-1)])
			sum += int(p.pix[p.at(x-1, y+i)])
		}
		fillBlock(p, x, y, 16, byte(sum/32))
	case predDCTop:
		sum := 8
		for j := 0; j < 16; j++ {
			sum += int(p.pix[p.at(x-1, y+j)])
		}
		fillBlock(p, x, y, 16, byte(sum/16))
	case predDCLeft:
		sum := 8
		for i := 0; i < 16; i++ {
			sum += int(p.pix[p.at(x+i, y-1)])
		}
		fillBlock(p, x, y, 16, byte(sum/16))
	case predDCTopLeft:
		fillBlock(p, x, y, 16, 128)
	case predTM:
		top := p.pix[p.at(x, y-1):]
		base := p.at(x, y)
		leftIdx := p.at(x-1, y)
		for j := 0; j < 16; j++ {
			left := int(p.pix[leftIdx+j*p.stride])
			row := p.pix[base : base+16]
			for i := range row {
				row[i] = clip255(left + int(top[i]) - a)
			}
			base += p.stride
		}
	case predVE:
		top := p.pix[p.at(x, y-1):]
		base := p.at(x, y)
		for j := 0; j < 16; j++ {
			copy(p.pix[base:base+16], top[:16])
			base += p.stride
		}
	case predHE:
		base := p.at(x, y)
		leftIdx := p.at(x-1, y)
		for j := 0; j < 16; j++ {
			left := p.pix[leftIdx+j*p.stride]
			row := p.pix[base : base+16]
			for i := range row {
				row[i] = left
			}
			base += p.stride
		}
	}
}

// fillBlock 把 n x n 块填充为常量 v，逐行用整行写入。
//
// fillBlock fills an n x n block with the constant v, one full row at a time.
func fillBlock(p *plane, x, y, n int, v byte) {
	base := p.at(x, y)
	for j := 0; j < n; j++ {
		row := p.pix[base : base+n]
		for i := range row {
			row[i] = v
		}
		base += p.stride
	}
}
