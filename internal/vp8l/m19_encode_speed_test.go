package vp8l

import (
	"math/rand"
	"testing"
)

// TestPredictorCostsMatchPerMode 校验融合的内部块预测代价与逐模式调用
// predict + subPixels 的结果完全一致，覆盖普通块、全同色块（提前结束路径）
// 与极端像素值。
//
// TestPredictorCostsMatchPerMode checks that the fused interior block predictor
// costs equal the per mode predict + subPixels loop exactly, covering ordinary
// blocks, flat blocks (the early exit path) and extreme pixel values.
func TestPredictorCostsMatchPerMode(t *testing.T) {
	rng := rand.New(rand.NewSource(20261230))
	const width, height = 40, 24
	patterns := []func(i int) uint32{
		func(i int) uint32 { return rng.Uint32() },
		func(i int) uint32 { return 0xff000000 },
		func(i int) uint32 { return 0xff000000 | uint32(i%7)*0x00010101 },
		func(i int) uint32 {
			if (i/width+i%width)%2 == 0 {
				return 0xffffffff
			}
			return 0
		},
	}
	for pi, gen := range patterns {
		pix := make([]uint32, width*height)
		for i := range pix {
			pix[i] = gen(i)
		}
		for trial := 0; trial < 20; trial++ {
			x0 := 1 + rng.Intn(width-2)
			y0 := 1 + rng.Intn(height-2)
			x1 := x0 + 1 + rng.Intn(width-x0-1)
			y1 := y0 + 1 + rng.Intn(height-y0-1)
			if x1 >= width || y1 >= height {
				continue
			}
			got := []int{}
			c0, c1, c2, c7, c11, c12, c13 := predictorCostsInterior(pix, width, x0, x1, y0, y1)
			got = append(got, c0, c1, c2, c7, c11, c12, c13)
			for mi, mode := range [...]int{0, 1, 2, 7, 11, 12, 13} {
				want := 0
				for y := y0; y < y1; y++ {
					for x := x0; x < x1; x++ {
						pred := predict(mode, pix[y*width+x-1], pix[(y-1)*width+x], pix[(y-1)*width+x-1], pix[(y-1)*width+x+1])
						r := subPixels(pix[y*width+x], pred)
						want += int(r>>24&0xff) + int(r>>16&0xff) + int(r>>8&0xff) + int(r&0xff)
					}
				}
				if got[mi] != want {
					t.Fatalf("pattern %d mode %d block (%d,%d)-(%d,%d): fused %d, per-mode %d", pi, mode, x0, y0, x1, y1, got[mi], want)
				}
			}
		}
	}
}

// TestChooseCacheBitsMatchesEstimateSection 校验单遍多候选的 chooseCacheBits
// 与逐候选调用 estimateSection 选出相同的 cache_bits，估算的比特数也一致。
//
// TestChooseCacheBitsMatchesEstimateSection checks that the single pass multi
// candidate chooseCacheBits picks the same cache_bits as running estimateSection
// per candidate, with the same estimated bit count.
func TestChooseCacheBitsMatchesEstimateSection(t *testing.T) {
	rng := rand.New(rand.NewSource(20261231))
	for trial := 0; trial < 30; trial++ {
		w := 24 + rng.Intn(72)
		h := 24 + rng.Intn(40)
		pix := make([]uint32, w*h)
		switch trial % 3 {
		case 0: // 少颜色、多重复
			pal := make([]uint32, 1+rng.Intn(12))
			for i := range pal {
				pal[i] = 0xff000000 | rng.Uint32()&0x00ffffff
			}
			for i := range pix {
				pix[i] = pal[rng.Intn(len(pal))]
			}
		case 1: // 噪声
			for i := range pix {
				pix[i] = 0xff000000 | rng.Uint32()&0x00ffffff
			}
		default: // 渐变加噪声
			for i := range pix {
				v := uint32((i*3 + rng.Intn(9)) & 0xff)
				pix[i] = 0xff000000 | v<<16 | (v*3&0xff)<<8 | v*7&0xff
			}
		}
		tokens := lz77(pix)
		wantBits, wantCost := 0, -1
		for _, bits := range cacheBitsChoices {
			est, ok := estimateSection(pix, tokens, w, bits)
			if !ok {
				continue
			}
			if wantCost < 0 || est.bits < wantCost {
				wantCost, wantBits = est.bits, bits
			}
		}
		gotBits, gotEst, ok := chooseCacheBits(pix, tokens, w)
		if !ok {
			t.Fatalf("trial %d: chooseCacheBits failed", trial)
		}
		if gotBits != wantBits || gotEst.bits != wantCost {
			t.Fatalf("trial %d w=%d h=%d: got bits=%d cost=%d, want bits=%d cost=%d", trial, w, h, gotBits, gotEst.bits, wantBits, wantCost)
		}
	}
}
