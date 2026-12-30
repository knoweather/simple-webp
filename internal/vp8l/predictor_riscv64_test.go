//go:build riscv64 && !purego

package vp8l

import (
	"bytes"
	"math/rand"
	"testing"
)

// TestPredictorCostsRVVMatchesScalar 校验内部块预测代价的 RVV 内核与标量
// 实现逐值一致，覆盖随机像素、全黑块（模式 0 代价为零的提前返回）、整块
// 同色（模式 1 代价为零）、极端像素与不足 16 行的底部块。
//
// TestPredictorCostsRVVMatchesScalar checks that the RVV kernel for the
// interior block predictor costs agrees value for value with the scalar
// implementation, covering random pixels, an all black block (mode 0 costs zero
// and returns early), a uniform block (mode 1 costs zero), extreme pixels and
// blocks shorter than 16 rows at the bottom edge.
func TestPredictorCostsRVVMatchesScalar(t *testing.T) {
	if !useRVV {
		t.Skip("CPU has no RVV")
	}
	rng := rand.New(rand.NewSource(11))
	// 块必须落在内部：x0>0, y0>0, x1=x0+16<width；高度可以是 1..16。
	// The block must be interior: x0>0, y0>0, x1=x0+16<width; height may be
	// 1..16.
	const width, height = 40, 40
	for iter := 0; iter < 300; iter++ {
		pix := make([]uint32, width*height)
		switch iter % 6 {
		case 0: // 全黑
			for i := range pix {
				pix[i] = 0xff000000
			}
		case 1: // 整块同色（左邻同色时模式 1 为零）
			v := 0xff000000 | rng.Uint32()&0x00ffffff
			for i := range pix {
				pix[i] = v
			}
		case 2: // 极端值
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
		x1 := x0 + 16
		rows := 1 + rng.Intn(16)
		if y0+rows > height {
			rows = height - y0
		}
		y1 := y0 + rows

		forceScalarPredictor = true
		s0, s1, s2, s7, s11, s12, s13 := predictorCostsInterior(pix, width, x0, x1, y0, y1)
		forceScalarPredictor = false
		a0, a1, a2, a7, a11, a12, a13 := predictorCostsInterior(pix, width, x0, x1, y0, y1)

		if a0 != s0 || a1 != s1 || a2 != s2 || a7 != s7 || a11 != s11 || a12 != s12 || a13 != s13 {
			t.Fatalf("iter %d block (%d,%d)-(%d,%d): neon %v scalar %v",
				iter, x0, y0, x1, y1,
				[7]int{a0, a1, a2, a7, a11, a12, a13},
				[7]int{s0, s1, s2, s7, s11, s12, s13})
		}
	}
}

// TestPredictorRVVBitstreamMatchesScalar 校验开着与关着预测代价的 RVV 内核
// 编出的码流逐字节一致。
//
// TestPredictorRVVBitstreamMatchesScalar checks that the streams encoded with
// and without the RVV predictor kernel are byte identical.
func TestPredictorRVVBitstreamMatchesScalar(t *testing.T) {
	if !useRVV {
		t.Skip("CPU has no RVV")
	}
	rng := rand.New(rand.NewSource(12))
	for _, tc := range []struct{ w, h int }{{48, 40}, {97, 65}, {128, 96}} {
		pix := make([]uint32, tc.w*tc.h)
		// 平滑渐变加噪声，让预测器真正被选中。
		// Smooth gradient plus noise so the predictor is actually chosen.
		for y := 0; y < tc.h; y++ {
			for x := 0; x < tc.w; x++ {
				v := uint32(x*3+y*5) & 0xff
				pix[y*tc.w+x] = 0xff000000 | v<<16 | (v*7&0xff)<<8 | v*13&0xff
				if rng.Intn(5) == 0 {
					pix[y*tc.w+x] ^= rng.Uint32() & 0x00030303
				}
			}
		}
		forceScalarPredictor = true
		scalar, err := EncodeARGB(pix, tc.w, tc.h, &Options{Method: 1})
		forceScalarPredictor = false
		if err != nil {
			t.Fatal(err)
		}
		fast, err := EncodeARGB(pix, tc.w, tc.h, &Options{Method: 1})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(fast, scalar) {
			t.Fatalf("%dx%d: streams differ (len %d vs %d)", tc.w, tc.h, len(fast), len(scalar))
		}
	}
}

// TestPredictorResidualRVVMatchesScalar 对七种预测模式逐一校验残差填充的
// RVV 内核与 predict + subPixels 的标量结果逐像素一致，覆盖随机像素、
// 极端值与不足 16 行的块。
//
// TestPredictorResidualRVVMatchesScalar checks every one of the seven
// prediction modes: the RVV residual fill kernel agrees pixel for pixel with
// the scalar predict + subPixels, covering random pixels, extremes and blocks
// shorter than 16 rows.
func TestPredictorResidualRVVMatchesScalar(t *testing.T) {
	if !useRVV {
		t.Skip("CPU has no RVV")
	}
	rng := rand.New(rand.NewSource(13))
	const width, height = 48, 48
	pix := make([]uint32, width*height)
	for iter := 0; iter < 40; iter++ {
		for i := range pix {
			switch iter % 3 {
			case 0:
				pix[i] = 0xff000000 | rng.Uint32()&0x00ffffff
			case 1:
				v := rng.Intn(2) * 0xffffffff
				pix[i] = uint32(v)
			default:
				pix[i] = 0xff000000 | uint32(rng.Intn(4))*0x3f3f3f
			}
		}
		x0 := 1 + rng.Intn(width-17)
		y0 := 1 + rng.Intn(height-17)
		rows := 1 + rng.Intn(16)
		if y0+rows > height {
			rows = height - y0
		}
		for _, mode := range []int{0, 1, 2, 7, 11, 12, 13} {
			want := make([]uint32, width*height)
			for y := y0; y < y0+rows; y++ {
				for x := x0; x < x0+16; x++ {
					idx := y*width + x
					pred := predict(mode, pix[idx-1], pix[idx-width], pix[idx-width-1], pix[idx-width+1])
					want[idx] = subPixels(pix[idx], pred)
				}
			}
			got := make([]uint32, width*height)
			predictorResidualBlockRVV(mode, &got[y0*width+x0], &pix[y0*width+x0], width*4, rows)
			for y := y0; y < y0+rows; y++ {
				for x := x0; x < x0+16; x++ {
					idx := y*width + x
					if got[idx] != want[idx] {
						t.Fatalf("iter %d mode %d pixel (%d,%d): got %08x want %08x", iter, mode, x, y, got[idx], want[idx])
					}
				}
			}
		}
	}
}

// TestPredictorCostsStripeEarlyReturnRVV 覆盖只有一侧前导代价为零的条纹块：
// 行同值非黑（模式 1 为零）与块内全黑但左邻列非黑（模式 0 为零），校验 RVV
// 内核与标量实现逐值一致。
//
// TestPredictorCostsStripeEarlyReturnRVV covers striped blocks where only one
// of the two leading costs is zero: non-black rows constant across the block
// (mode 1 zero) and an all black block next to a non-black left column (mode 0
// zero). The RVV kernel must agree with the scalar implementation.
func TestPredictorCostsStripeEarlyReturnRVV(t *testing.T) {
	if !useRVV {
		t.Skip("CPU has no RVV")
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
		s0, s1, s2, s7, s11, s12, s13 := predictorCostsInterior(pix, width, x0, x0+16, y0, y0+rows)
		forceScalarPredictor = false
		a0, a1, a2, a7, a11, a12, a13 := predictorCostsInterior(pix, width, x0, x0+16, y0, y0+rows)
		want := [7]int{s0, s1, s2, s7, s11, s12, s13}
		got := [7]int{a0, a1, a2, a7, a11, a12, a13}
		if got != want {
			t.Fatalf("%s: kernel %v scalar %v", name, got, want)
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

// TestPredictorResidualRVVDirtyVectorState 先用代价内核在垃圾块上污染向量
// 寄存器，再对七种预测模式填充残差，确保窄化后的字节不受 V12/V18 尾部旧值
// 影响；同一缓冲区连续跑两轮不同数据以捕捉跨调用残留。
//
// TestPredictorResidualRVVDirtyVectorState dirties the vector registers with
// the cost kernel over a garbage block, then fills residuals for all seven
// prediction modes, ensuring the narrowed bytes are not affected by stale
// tails in V12/V18; two rounds of different data on the same buffer catch
// cross-call leakage.
func TestPredictorResidualRVVDirtyVectorState(t *testing.T) {
	if !useRVV {
		t.Skip("CPU has no RVV")
	}
	rng := rand.New(rand.NewSource(29))
	const width, height = 40, 40
	pix := make([]uint32, width*height)
	costs := make([]uint32, width*height)
	var out [7]int
	for round := 0; round < 2; round++ {
		for i := range pix {
			pix[i] = 0xff000000 | rng.Uint32()&0x00ffffff
		}
		if round == 0 {
			for i := range pix {
				pix[i] = 0xffffffff
			}
		}
		// 脏化向量寄存器：对内部块跑代价内核。
		for i := range costs {
			costs[i] = 0xffffffff
		}
		predictorCostsBlockRVV(&costs[1*width+1], width*4, 16, &out)

		x0, y0, rows := 5, 5, 11
		for _, mode := range []int{0, 1, 2, 7, 11, 12, 13} {
			want := make([]uint32, width*height)
			for y := y0; y < y0+rows; y++ {
				for x := x0; x < x0+16; x++ {
					idx := y*width + x
					pred := predict(mode, pix[idx-1], pix[idx-width], pix[idx-width-1], pix[idx-width+1])
					want[idx] = subPixels(pix[idx], pred)
				}
			}
			got := make([]uint32, width*height)
			predictorResidualBlockRVV(mode, &got[y0*width+x0], &pix[y0*width+x0], width*4, rows)
			for y := y0; y < y0+rows; y++ {
				for x := x0; x < x0+16; x++ {
					idx := y*width + x
					if got[idx] != want[idx] {
						t.Fatalf("round %d mode %d pixel (%d,%d): got %08x want %08x", round, mode, x, y, got[idx], want[idx])
					}
				}
			}
		}
	}
}
