//go:build amd64 && !purego

package vp8l

import (
	"bytes"
	"math/rand"
	"testing"
)

// TestPredictorAVX512MatchesScalar 校验 AVX-512 预测代价与残差内核与标量、
// AVX2 两档逐值/逐像素一致，覆盖随机像素、全黑、整块同色、极端值与不足 16 行。
//
// TestPredictorAVX512MatchesScalar checks that the AVX-512 predictor cost and
// residual kernels agree value for value and pixel for pixel with the scalar
// and AVX2 implementations, covering random pixels, all black, uniform blocks,
// extremes and blocks shorter than 16 rows.
func TestPredictorAVX512MatchesScalar(t *testing.T) {
	if !useAVX512 {
		t.Skip("CPU has no AVX-512F + AVX-512BW + AVX-512DQ")
	}
	rng := rand.New(rand.NewSource(21))
	const width, height = 48, 48
	for iter := 0; iter < 120; iter++ {
		pix := make([]uint32, width*height)
		switch iter % 5 {
		case 0:
			for i := range pix {
				pix[i] = 0xff000000
			}
		case 1:
			v := 0xff000000 | rng.Uint32()&0x00ffffff
			for i := range pix {
				pix[i] = v
			}
		case 2:
			for i := range pix {
				switch rng.Intn(3) {
				case 0:
					pix[i] = 0
				case 1:
					pix[i] = 0xffffffff
				default:
					pix[i] = 0xff000000 | uint32(rng.Intn(256))
				}
			}
		default:
			for i := range pix {
				pix[i] = 0xff000000 | rng.Uint32()&0x00ffffff
			}
		}
		x0 := 1 + rng.Intn(width-17)
		y0 := 1 + rng.Intn(height-17)
		rows := 1 + rng.Intn(16)
		if y0+rows > height {
			rows = height - y0
		}
		x1, y1 := x0+16, y0+rows

		// 预测代价：标量 / AVX2 / AVX-512 三档一致。
		// Predictor costs: scalar, AVX2 and AVX-512 agree.
		forceScalarPredictor = true
		forceAVX2Only = false
		s0, s1, s2, s7, s11, s12, s13 := predictorCostsInterior(pix, width, x0, x1, y0, y1)
		forceScalarPredictor = false
		forceAVX2Only = true
		v0, v1, v2, v7, v11, v12, v13 := predictorCostsInterior(pix, width, x0, x1, y0, y1)
		forceAVX2Only = false
		z0, z1, z2, z7, z11, z12, z13 := predictorCostsInterior(pix, width, x0, x1, y0, y1)
		want := [7]int{s0, s1, s2, s7, s11, s12, s13}
		if got := [7]int{v0, v1, v2, v7, v11, v12, v13}; got != want {
			t.Fatalf("iter %d: avx2 costs %v want %v", iter, got, want)
		}
		if got := [7]int{z0, z1, z2, z7, z11, z12, z13}; got != want {
			t.Fatalf("iter %d: avx512 costs %v want %v", iter, got, want)
		}

		// 残差填充：七种模式逐像素比对。
		// Residual fill: every one of the seven modes compared pixel by pixel.
		for _, mode := range []int{0, 1, 2, 7, 11, 12, 13} {
			wantRes := make([]uint32, width*height)
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					idx := y*width + x
					pred := predict(mode, pix[idx-1], pix[idx-width], pix[idx-width-1], pix[idx-width+1])
					wantRes[idx] = subPixels(pix[idx], pred)
				}
			}
			for _, tier := range []string{"avx2", "avx512"} {
				gotRes := make([]uint32, width*height)
				if tier == "avx2" {
					predictorResidualBlockAVX2(mode, &gotRes[y0*width+x0], &pix[y0*width+x0], width*4, rows)
				} else {
					predictorResidualBlockAVX512(mode, &gotRes[y0*width+x0], &pix[y0*width+x0], width*4, rows)
				}
				for y := y0; y < y1; y++ {
					for x := x0; x < x1; x++ {
						idx := y*width + x
						if gotRes[idx] != wantRes[idx] {
							t.Fatalf("iter %d %s mode %d pixel (%d,%d): got %08x want %08x",
								iter, tier, mode, x, y, gotRes[idx], wantRes[idx])
						}
					}
				}
			}
		}
	}
}

// TestPredictorAVX512BitstreamMatchesScalar 校验 AVX-512、AVX2 与标量三档编出的
// 码流逐字节一致。
//
// TestPredictorAVX512BitstreamMatchesScalar checks that the streams encoded by
// the AVX-512, AVX2 and scalar tiers are byte identical.
func TestPredictorAVX512BitstreamMatchesScalar(t *testing.T) {
	if !useAVX512 {
		t.Skip("CPU has no AVX-512F + AVX-512BW + AVX-512DQ")
	}
	rng := rand.New(rand.NewSource(22))
	for _, tc := range []struct{ w, h int }{{48, 40}, {97, 65}, {128, 96}} {
		pix := make([]uint32, tc.w*tc.h)
		for y := 0; y < tc.h; y++ {
			for x := 0; x < tc.w; x++ {
				v := uint32(x*3+y*5) & 0xff
				pix[y*tc.w+x] = 0xff000000 | v<<16 | (v*7&0xff)<<8 | v*13&0xff
				if rng.Intn(5) == 0 {
					pix[y*tc.w+x] ^= rng.Uint32() & 0x00030303
				}
			}
		}
		encode := func(scalar, avx2 bool) []byte {
			forceScalarPredictor = scalar
			forceAVX2Only = avx2
			data, err := EncodeARGB(pix, tc.w, tc.h, &Options{Method: 1})
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
		scalar := encode(true, false)
		avx2 := encode(false, true)
		avx512 := encode(false, false)
		forceScalarPredictor = false
		forceAVX2Only = false
		if !bytes.Equal(scalar, avx2) {
			t.Fatalf("%dx%d: avx2 stream differs from scalar", tc.w, tc.h)
		}
		if !bytes.Equal(scalar, avx512) {
			t.Fatalf("%dx%d: avx512 stream differs from scalar", tc.w, tc.h)
		}
	}
}

// TestPredictorCostsStripeEarlyReturnAVX512 覆盖只有一侧前导代价为零的条纹块：
// 行同值非黑（模式 1 为零）与块内全黑但左邻列非黑（模式 0 为零），校验
// AVX-512、AVX2 两档与标量实现逐值一致。
//
// TestPredictorCostsStripeEarlyReturnAVX512 covers striped blocks where only
// one of the two leading costs is zero: non-black rows constant across the
// block (mode 1 zero) and an all black block next to a non-black left column
// (mode 0 zero). Both the AVX-512 and AVX2 tiers must agree with the scalar
// implementation.
func TestPredictorCostsStripeEarlyReturnAVX512(t *testing.T) {
	if !useAVX512 {
		t.Skip("CPU has no AVX-512F + AVX-512BW + AVX-512DQ")
	}
	const width, height, x0, y0, rows = 40, 40, 8, 8, 16
	pix := make([]uint32, width*height)
	for y := 0; y < height; y++ {
		v := 0xff000000 | uint32(y+1)<<16 | uint32(0x80+y)<<8 | uint32(0x40+y)
		for x := 0; x < width; x++ {
			pix[y*width+x] = v
		}
	}
	check := func(name string, pix []uint32, wantZero, wantNonzero int) {
		t.Helper()
		forceScalarPredictor = true
		forceAVX2Only = false
		s0, s1, s2, s7, s11, s12, s13 := predictorCostsInterior(pix, width, x0, x0+16, y0, y0+rows)
		forceScalarPredictor = false
		forceAVX2Only = true
		v0, v1, v2, v7, v11, v12, v13 := predictorCostsInterior(pix, width, x0, x0+16, y0, y0+rows)
		forceAVX2Only = false
		z0, z1, z2, z7, z11, z12, z13 := predictorCostsInterior(pix, width, x0, x0+16, y0, y0+rows)
		want := [7]int{s0, s1, s2, s7, s11, s12, s13}
		if got := [7]int{v0, v1, v2, v7, v11, v12, v13}; got != want {
			t.Fatalf("%s: avx2 %v scalar %v", name, got, want)
		}
		if got := [7]int{z0, z1, z2, z7, z11, z12, z13}; got != want {
			t.Fatalf("%s: avx512 %v scalar %v", name, got, want)
		}
		if want[wantZero] != 0 || want[wantNonzero] == 0 {
			t.Fatalf("%s: expected cost[%d]==0 and cost[%d]!=0, got %v", name, wantZero, wantNonzero, want)
		}
	}
	check("rows constant", pix, 1, 0)
	for i := range pix {
		pix[i] = 0xff000000
	}
	for y := 0; y < height; y++ {
		pix[y*width+x0-1] = 0xffffffff
	}
	check("black block", pix, 0, 1)
}
