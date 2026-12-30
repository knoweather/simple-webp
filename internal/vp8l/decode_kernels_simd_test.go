//go:build (arm64 || riscv64) && !purego

package vp8l

import (
	"math/rand"
	"testing"
)

// kernelDispatchActive 用一小段像素探测 SIMD 分发是否启用（riscv64 没有 RVV
// 时返回 false，arm64 上 NEON 是基线始终可用）。
//
// kernelDispatchActive probes whether the SIMD dispatch is active with a few
// pixels: false on riscv64 without RVV; NEON is baseline on arm64.
func kernelDispatchActive() bool {
	p := []uint32{0xff010203, 0x8040ff20, 0xffffffff, 0x00000000}
	return addGreenSIMD(append([]uint32(nil), p...))
}

func TestAddGreenSIMDMatchesScalar(t *testing.T) {
	if !kernelDispatchActive() {
		t.Skip("no SIMD kernel active")
	}
	rng := rand.New(rand.NewSource(31))
	for _, n := range []int{4, 5, 7, 8, 9, 15, 16, 17, 31, 32, 33, 63, 100, 257} {
		pix := make([]uint32, n)
		for i := range pix {
			pix[i] = rng.Uint32()
		}
		if n >= 4 {
			pix[0] = 0xffffffff
			pix[1] = 0x00000000
			pix[2] = 0xff00ff00
			pix[3] = 0x00ff00ff
		}
		want := append([]uint32(nil), pix...)
		for i, p := range want {
			want[i] = addGreen(p)
		}
		got := append([]uint32(nil), pix...)
		if !addGreenSIMD(got) {
			t.Fatalf("n=%d: addGreenSIMD refused input", n)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("n=%d pixel %d: got %08x want %08x", n, i, got[i], want[i])
			}
		}
	}
}

func TestARGBToNRGBASIMDMatchesScalar(t *testing.T) {
	if !kernelDispatchActive() {
		t.Skip("no SIMD kernel active")
	}
	rng := rand.New(rand.NewSource(32))
	for _, opaque := range []bool{false, true} {
		for _, n := range []int{4, 5, 6, 7, 8, 9, 15, 16, 17, 31, 33, 100, 257} {
			pix := make([]uint32, n)
			for i := range pix {
				pix[i] = rng.Uint32()
			}
			if n >= 8 {
				pix[0] = 0xffffffff
				pix[1] = 0x00000000
				pix[2] = 0x80112233
				pix[3] = 0x7f445566
				pix[4] = 0xff000000
				pix[5] = 0x00ffffff
				pix[6] = 0x01020304
				pix[7] = 0xfefdfcfb
			}
			want := make([]byte, n*4)
			argbToNRGBAScalar(want, pix, opaque)
			got := make([]byte, n*4)
			if !argbToNRGBASIMD(got, pix, opaque) {
				t.Fatalf("opaque=%v n=%d: argbToNRGBASIMD refused input", opaque, n)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("opaque=%v n=%d byte %d: got %02x want %02x", opaque, n, i, got[i], want[i])
				}
			}
		}
	}
}

func TestInverseColorSIMDMatchesScalar(t *testing.T) {
	if !kernelDispatchActive() {
		t.Skip("no SIMD kernel active")
	}
	rng := rand.New(rand.NewSource(33))
	for _, bits := range []int{2, 3, 4, 5} {
		blockSize := 1 << bits
		for _, dims := range [][2]int{{blockSize, blockSize}, {blockSize*3 + 1, blockSize*2 + 3}, {37, 29}, {64, 48}, {17, 9}} {
			w, h := dims[0], dims[1]
			pix := make([]uint32, w*h)
			for i := range pix {
				pix[i] = rng.Uint32()
			}
			blockW := divRoundUp(w, blockSize)
			blockH := divRoundUp(h, blockSize)
			data := make([]uint32, blockW*blockH)
			for i := range data {
				// 低三字节是有符号色差系数，高字节保持 0 或任意值。
				data[i] = rng.Uint32() & 0x00ffffff
				if i%5 == 0 {
					data[i] = 0xffffff
				}
				if i%7 == 0 {
					data[i] = 0x0080ff7f
				}
			}
			want := append([]uint32(nil), pix...)
			inverseColor(want, w, h, bits, data)
			if w>>bits == 0 {
				// 整幅图窄于一个块，走标量回退。
				continue
			}
			got := append([]uint32(nil), pix...)
			if !inverseColorSIMD(got, w, h, bits, data) {
				t.Fatalf("bits=%d %dx%d: inverseColorSIMD refused input", bits, w, h)
			}
			for i := range want {
				if got[i] != want[i] {
					c := data[(i/w>>bits)*blockW+(i%w>>bits)]
					t.Fatalf("bits=%d %dx%d pixel %d (%d,%d): in=%08x c=%08x got %08x want %08x",
						bits, w, h, i, i%w, i/w, pix[i], c, got[i], want[i])
				}
			}
		}
	}
}

func TestPredictorRowSIMDMatchesScalar(t *testing.T) {
	if !kernelDispatchActive() {
		t.Skip("no SIMD kernel active")
	}
	rng := rand.New(rand.NewSource(34))
	for _, mode := range []int{0, 2, 3, 4, 8, 9} {
		for _, width := range []int{17, 32, 33, 64, 100} {
			pixRow := make([]uint32, width)
			prev := make([]uint32, width)
			for i := range pixRow {
				pixRow[i] = rng.Uint32()
				prev[i] = rng.Uint32()
			}
			starts := []int{1, 4, 5, width - 8}
			ends := []int{width - 4, width - 1, width, width - 1}
			_ = ends
			for _, xs := range starts {
				if xs <= 0 || xs >= width {
					continue
				}
				for _, xe := range []int{xs + 1, xs + 3, xs + 4, xs + 5, xs + 12, width - 1, width} {
					if xe <= xs || xe > width {
						continue
					}
					// 输入状态相同；want 用标量尾部辅助函数逐像素算，got 走行分发。
					wantRow := append([]uint32(nil), pixRow...)
					gotRow := append([]uint32(nil), pixRow...)
					predictorRowTailScalar(mode, wantRow, prev, xs, xe)
					if !predictorRowSIMD(mode, gotRow, prev, xs, xe) {
						t.Fatalf("mode=%d width=%d [%d,%d): predictorRowSIMD refused", mode, width, xs, xe)
					}
					for i := range wantRow {
						if gotRow[i] != wantRow[i] {
							t.Fatalf("mode=%d width=%d [%d,%d) pixel %d: got %08x want %08x",
								mode, width, xs, xe, i, gotRow[i], wantRow[i])
						}
					}
				}
			}
		}
	}
}
