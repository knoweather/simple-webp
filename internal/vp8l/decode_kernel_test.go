package vp8l

import (
	"math/rand"
	"testing"
)

// inversePredictorRef 是 inversePredictor 重构前的逐像素参考实现：每个像素
// 现查模式并调用 predict。
// inversePredictorRef is the pre-refactor pixel-by-pixel reference of
// inversePredictor: it looks up the mode per pixel and calls predict.
func inversePredictorRef(pix []uint32, width, height, bits int, pred []uint32) {
	if width <= 0 || height <= 0 || len(pix) < width*height {
		return
	}
	predWidth := divRoundUp(width, 1<<bits)
	pix[0] = addPixels(pix[0], 0xff000000)
	for x := 1; x < width; x++ {
		pix[x] = addPixels(pix[x], pix[x-1])
	}
	for y := 1; y < height; y++ {
		row := pix[y*width : (y+1)*width]
		prev := pix[(y-1)*width : y*width]
		predRow := pred[(y>>bits)*predWidth:]
		row[0] = addPixels(row[0], prev[0])
		for x := 1; x < width; x++ {
			mode := int(predRow[x>>bits] >> 8 & 0xf)
			var topRight uint32
			if x == width-1 {
				topRight = row[0]
			} else {
				topRight = prev[x+1]
			}
			row[x] = addPixels(row[x], predict(mode, row[x-1], prev[x], prev[x-1], topRight))
		}
	}
}

// TestInversePredictorMatchesReference 用随机尺寸、随机分块大小与覆盖全部
// 0..13 模式的随机模式图对拍特化后的 inversePredictor 与逐像素参考实现，
// 含奇数宽度（最右列的特殊右上像素）与不足一格的尾部块。
//
// TestInversePredictorMatchesReference compares the specialised
// inversePredictor with the pixel-by-pixel reference over random sizes, block
// sizes and mode maps covering all modes 0..13, including odd widths (the
// special top-right pixel of the last column) and partial trailing blocks.
func TestInversePredictorMatchesReference(t *testing.T) {
	rng := rand.New(rand.NewSource(868686))
	for iter := 0; iter < 400; iter++ {
		width := 1 + rng.Intn(90)
		height := 1 + rng.Intn(40)
		bits := 2 + rng.Intn(4)
		blockSize := 1 << bits
		predWidth := divRoundUp(width, blockSize)
		predHeight := divRoundUp(height, blockSize)
		pred := make([]uint32, predWidth*predHeight)
		// 前半用单模式铺满以稳定覆盖每个模式，后半随机混合。
		// The first half tiles one mode to cover it reliably, the second half
		// mixes modes at random.
		fixed := iter % 15
		for i := range pred {
			mode := fixed
			if fixed == 14 {
				mode = rng.Intn(16)
			}
			pred[i] = uint32(mode) << 8
		}
		src := make([]uint32, width*height)
		for i := range src {
			src[i] = rng.Uint32()
		}
		got := append([]uint32(nil), src...)
		want := append([]uint32(nil), src...)
		inversePredictor(got, width, height, bits, pred)
		inversePredictorRef(want, width, height, bits, pred)
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("iter %d %dx%d bits %d mode-set %d: pixel %d (x %d y %d) got %08x want %08x",
					iter, width, height, bits, fixed, i, i%width, i/width, got[i], want[i])
			}
		}
	}
}

// selectPixelNaive 是模式 11 的原始定义：先算估计值 p = l+t-tl，再比较 p 到
// l 与 t 的曼哈顿距离。
// selectPixelNaive is the original definition of mode 11: form the estimate
// p = l+t-tl and compare its Manhattan distance to l and t.
func selectPixelNaive(l, t, tl uint32) uint32 {
	pl, pt := 0, 0
	for shift := uint(0); shift < 32; shift += 8 {
		lv := int(l >> shift & 0xff)
		tv := int(t >> shift & 0xff)
		tlv := int(tl >> shift & 0xff)
		p := lv + tv - tlv
		d := p - lv
		if d < 0 {
			d = -d
		}
		pl += d
		d = p - tv
		if d < 0 {
			d = -d
		}
		pt += d
	}
	if pl < pt {
		return l
	}
	return t
}

// TestSelectPixelMatchesNaive 用随机像素与大量相同通道的像素（制造距离平局）
// 对拍模式 11 的判定函数与原始定义，平局必须取上边像素。
//
// TestSelectPixelMatchesNaive compares the mode 11 decision helper with the
// original definition on random pixels and many equal-channel pixels (to force
// distance ties); a tie must pick the top pixel.
func TestSelectPixelMatchesNaive(t *testing.T) {
	rng := rand.New(rand.NewSource(30303))
	for iter := 0; iter < 200000; iter++ {
		var l, top, tl uint32
		switch iter % 4 {
		case 0:
			l, top, tl = rng.Uint32(), rng.Uint32(), rng.Uint32()
		case 1:
			// 少量通道取值，容易制造平局 / few channel values to force ties
			v := []uint32{0x00000000, 0xffffffff, 0x80808080, 0x11223344}
			l, top, tl = v[rng.Intn(4)], v[rng.Intn(4)], v[rng.Intn(4)]
		case 2:
			l, top, tl = 0x12345678, 0x12345678, 0x12345678
		default:
			base := rng.Uint32() & 0xfefefefe
			l, top, tl = base, base|0x01010101, base&0xfefefefe
		}
		got := selectPixel(l, top, tl)
		want := selectPixelNaive(l, top, tl)
		if got != want {
			t.Fatalf("iter %d l=%08x t=%08x tl=%08x: got %08x want %08x", iter, l, top, tl, got, want)
		}
	}
}

// TestCopyOverlapPixelsMatchesNaive 对拍按段拷贝与重叠倍增的 copyOverlapPixels
// 与逐像素向前推进的朴素拷贝，覆盖不重叠、周期 1（单像素重复）与各种重叠长度。
//
// TestCopyOverlapPixelsMatchesNaive compares copyOverlapPixels (segment copy
// with doubling for overlaps) with the naive pixel-at-a-time forward copy over
// non-overlapping copies, period one (single pixel repeat) and assorted overlap
// lengths.
func TestCopyOverlapPixelsMatchesNaive(t *testing.T) {
	rng := rand.New(rand.NewSource(515151))
	for iter := 0; iter < 2000; iter++ {
		pos := 1 + rng.Intn(40)
		dist := 1 + rng.Intn(pos)
		maxLen := 1 + rng.Intn(120)
		n := 1 + rng.Intn(maxLen)
		src := make([]uint32, pos+n)
		for i := range src {
			src[i] = rng.Uint32()
		}
		got := append([]uint32(nil), src...)
		want := append([]uint32(nil), src...)
		copyOverlapPixels(got, pos, dist, n)
		for i := 0; i < n; i++ {
			want[pos+i] = want[pos-dist+i]
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("iter %d pos %d dist %d n %d: pixel %d got %08x want %08x", iter, pos, dist, n, i, got[i], want[i])
			}
		}
	}
}

// bitReaderLegacy 是 B6 改动前的位读取器副本：fill 按 32 位块加逐字节补齐。
// bitReaderLegacy is the pre-B6 bit reader: fill tops up in 32-bit chunks and
// then byte by byte.
type bitReaderLegacy struct {
	data  []byte
	pos   int
	bits  uint64
	nbits uint
	err   error
}

func (r *bitReaderLegacy) fill() {
	for r.nbits <= 32 && r.pos+4 <= len(r.data) {
		v := uint64(r.data[r.pos]) | uint64(r.data[r.pos+1])<<8 | uint64(r.data[r.pos+2])<<16 | uint64(r.data[r.pos+3])<<24
		r.bits |= v << r.nbits
		r.pos += 4
		r.nbits += 32
	}
	for r.nbits <= 56 && r.pos < len(r.data) {
		r.bits |= uint64(r.data[r.pos]) << r.nbits
		r.pos++
		r.nbits += 8
	}
}

func (r *bitReaderLegacy) readBits(n uint) uint32 {
	if n == 0 {
		return 0
	}
	if r.nbits < n {
		r.fill()
		if r.nbits < n {
			r.err = errLatch
			return 0
		}
	}
	v := uint32(r.bits & (uint64(1)<<n - 1))
	r.bits >>= n
	r.nbits -= n
	return v
}

var errLatch = &bitLatchErr{}

type bitLatchErr struct{}

func (*bitLatchErr) Error() string { return "truncated" }

// TestBitReaderFillMatchesLegacy 用随机长度输入与随机位宽读取序列对拍新的
// fill 与逐字节 legacy 版本：读出的值、bitPos 与截断时机必须完全一致。
//
// TestBitReaderFillMatchesLegacy compares the new fill with the legacy version
// over random length inputs and random read widths: the values read, bitPos and
// the moment truncation is reported must all agree.
func TestBitReaderFillMatchesLegacy(t *testing.T) {
	rng := rand.New(rand.NewSource(626262))
	for iter := 0; iter < 600; iter++ {
		size := rng.Intn(64)
		data := make([]byte, size)
		rng.Read(data)
		nw := newBitReader(data)
		old := &bitReaderLegacy{data: data}
		for step := 0; step < 200; step++ {
			n := uint(rng.Intn(33))
			got := nw.readBits(n)
			want := old.readBits(n)
			if got != want {
				t.Fatalf("iter %d size %d step %d n=%d: got %08x want %08x", iter, size, step, n, got, want)
			}
			if (nw.err != nil) != (old.err != nil) {
				t.Fatalf("iter %d size %d step %d n=%d: err got %v want %v", iter, size, step, n, nw.err, old.err)
			}
			if nw.bitPos() != old.pos*8-int(old.nbits) {
				t.Fatalf("iter %d step %d: bitPos got %d want %d", iter, step, nw.bitPos(), old.pos*8-int(old.nbits))
			}
		}
	}
}
