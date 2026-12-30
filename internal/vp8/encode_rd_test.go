package vp8

import (
	"bytes"
	"image"
	"math"
	"math/rand"
	"testing"

	xwebp "golang.org/x/image/webp"
)

// TestEncodeUses4x4Modes 确认编码器真的会走 4x4 帧内模式那条路。
//
// TestEncodeUses4x4Modes checks that the encoder really takes the 4x4 intra
// mode path.
func TestEncodeUses4x4Modes(t *testing.T) {
	for _, q := range []int{40, 60, 80, 95} {
		src := testImage(96, 72)
		e := newEncoder(96, 72, src, q)
		if _, err := e.run(); err != nil {
			t.Fatalf("q=%d: run: %v", q, err)
		}
		if e.y4Blocks == 0 {
			t.Fatalf("q=%d: no macroblock used the 4x4 mode path", q)
		}
		t.Logf("q=%d: %d macroblocks took the 4x4 mode path over both passes",
			q, e.y4Blocks)
	}
}

// flatTestImage 生成一幅缓慢渐变的近平坦图，让编码器走 16x16 那条路。
//
// flatTestImage builds a slowly varying, nearly flat image so the encoder takes
// the 16x16 path.
func flatTestImage(w, h int) *image.YCbCr {
	img := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio420)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Y[y*img.YStride+x] = uint8(60 + x*40/w + y*20/h)
		}
	}
	cw, ch := (w+1)/2, (h+1)/2
	for y := 0; y < ch; y++ {
		for x := 0; x < cw; x++ {
			img.Cb[y*img.CStride+x] = 100
			img.Cr[y*img.CStride+x] = 150
		}
	}
	return img
}

// TestEncode16x16IndependentDecoder 用 x/image/webp 解一份走 16x16 模式的码流，
// 逐像素比对本库解码器的结果。
//
// 16x16 模式有自己的 Y2 块（Walsh-Hadamard 变换）、模式位与 DC 跳过规则，
// 与 4x4 路径完全不共享。SAD 预筛只改变「选哪个模式」，这条测试确认选出来
// 的模式写出来的码流仍然被独立实现认可。
//
// TestEncode16x16IndependentDecoder decodes a stream that took the 16x16 mode
// path with x/image/webp and compares it pixel by pixel against this package's
// decoder.
//
// The 16x16 path has its own Y2 block (Walsh-Hadamard transform), mode bits and
// DC skipping rules, sharing nothing with the 4x4 path. The SAD pre-filter only
// changes which mode is picked; this test confirms the stream written for that
// choice is still accepted by an independent implementation.
func TestEncode16x16IndependentDecoder(t *testing.T) {
	for _, tc := range []struct {
		w, h    int
		quality int
	}{
		{64, 64, 40}, {96, 72, 75}, {128, 128, 90}, {160, 120, 60},
	} {
		src := flatTestImage(tc.w, tc.h)
		e := newEncoder(tc.w, tc.h, src, tc.quality)
		data, err := e.run()
		if err != nil {
			t.Fatalf("%dx%d q=%d: run: %v", tc.w, tc.h, tc.quality, err)
		}
		y16 := 0
		for i := range e.decisions {
			if e.decisions[i].useY16 {
				y16++
			}
		}
		if y16 == 0 {
			t.Fatalf("%dx%d q=%d: the stream did not use the 16x16 mode path", tc.w, tc.h, tc.quality)
		}

		ours, err := Decode(data)
		if err != nil {
			t.Fatalf("%dx%d q=%d: decode: %v", tc.w, tc.h, tc.quality, err)
		}
		img, err := xwebp.Decode(bytes.NewReader(wrapWebP(data)))
		if err != nil {
			t.Fatalf("%dx%d q=%d: x/image/webp decode: %v", tc.w, tc.h, tc.quality, err)
		}
		ref, ok := img.(*image.YCbCr)
		if !ok {
			t.Fatalf("%dx%d q=%d: x/image/webp returned %T", tc.w, tc.h, tc.quality, img)
		}
		for y := 0; y < ours.Rect.Dy(); y++ {
			for x := 0; x < ours.Rect.Dx(); x++ {
				if a, b := ours.Y[y*ours.YStride+x], ref.Y[y*ref.YStride+x]; a != b {
					t.Fatalf("%dx%d q=%d: luma mismatch at (%d,%d): %d != %d",
						tc.w, tc.h, tc.quality, x, y, a, b)
				}
			}
		}
		cw, ch := (ours.Rect.Dx()+1)/2, (ours.Rect.Dy()+1)/2
		for y := 0; y < ch; y++ {
			for x := 0; x < cw; x++ {
				if ours.Cb[y*ours.CStride+x] != ref.Cb[y*ref.CStride+x] ||
					ours.Cr[y*ours.CStride+x] != ref.Cr[y*ref.CStride+x] {
					t.Fatalf("%dx%d q=%d: chroma mismatch at (%d,%d)",
						tc.w, tc.h, tc.quality, x, y)
				}
			}
		}
	}
}

// TestEncode4x4IndependentDecoder 用 x/image/webp 解一份走了 4x4 模式的码流，
// 逐像素比对本库解码器的结果。4x4 模式的二叉树、上下文与非零标记的传播都在
// 这里被独立实现验证。
//
// TestEncode4x4IndependentDecoder decodes a stream that took the 4x4 mode path
// with x/image/webp and compares it pixel by pixel against this package's
// decoder. An independent implementation confirms the mode tree, the contexts
// and the propagation of the non-zero flags.
func TestEncode4x4IndependentDecoder(t *testing.T) {
	for _, tc := range []struct {
		w, h    int
		quality int
	}{
		{96, 72, 40}, {96, 72, 75}, {96, 72, 95},
		{64, 64, 60}, {48, 33, 85}, {129, 97, 70},
	} {
		src := testImage(tc.w, tc.h)
		e := newEncoder(tc.w, tc.h, src, tc.quality)
		data, err := e.run()
		if err != nil {
			t.Fatalf("%dx%d q=%d: run: %v", tc.w, tc.h, tc.quality, err)
		}
		if e.y4Blocks == 0 {
			t.Fatalf("%dx%d q=%d: the stream did not use the 4x4 mode path", tc.w, tc.h, tc.quality)
		}
		ours, err := Decode(data)
		if err != nil {
			t.Fatalf("%dx%d q=%d: decode: %v", tc.w, tc.h, tc.quality, err)
		}
		img, err := xwebp.Decode(bytes.NewReader(wrapWebP(data)))
		if err != nil {
			t.Fatalf("%dx%d q=%d: x/image/webp decode: %v", tc.w, tc.h, tc.quality, err)
		}
		ref, ok := img.(*image.YCbCr)
		if !ok {
			t.Fatalf("%dx%d q=%d: x/image/webp returned %T", tc.w, tc.h, tc.quality, img)
		}
		for y := 0; y < ours.Rect.Dy(); y++ {
			for x := 0; x < ours.Rect.Dx(); x++ {
				if a, b := ours.Y[y*ours.YStride+x], ref.Y[y*ref.YStride+x]; a != b {
					t.Fatalf("%dx%d q=%d: luma mismatch at (%d,%d): %d != %d",
						tc.w, tc.h, tc.quality, x, y, a, b)
				}
			}
		}
		cw, ch := (ours.Rect.Dx()+1)/2, (ours.Rect.Dy()+1)/2
		for y := 0; y < ch; y++ {
			for x := 0; x < cw; x++ {
				if ours.Cb[y*ours.CStride+x] != ref.Cb[y*ref.CStride+x] ||
					ours.Cr[y*ours.CStride+x] != ref.Cr[y*ref.CStride+x] {
					t.Fatalf("%dx%d q=%d: chroma mismatch at (%d,%d)",
						tc.w, tc.h, tc.quality, x, y)
				}
			}
		}
	}
}

// TestRDPicksCheapestY16Mode 确认率失真决策给出的代价就是四个候选模式里最小
// 的那个：测试自己把四个模式各算一遍，再与编码器给出的代价比较。
//
// TestRDPicksCheapestY16Mode checks that the cost the rate distortion decision
// reports is the smallest of the four candidate modes: the test computes the
// four costs itself and compares them with the one the encoder returns.
func TestRDPicksCheapestY16Mode(t *testing.T) {
	src := testImage(64, 64)
	e := newEncoder(64, 64, src, 75)
	d := &e.d
	lambda := e.rdLambda()
	savedLeft, savedUp := d.leftMB, d.upMB[0]

	best := math.Inf(1)
	for _, m := range y16Modes {
		d.leftMB, d.upMB[0] = savedLeft, savedUp
		d.predict16(checkTopLeftPred(0, 0, m), 0, 0)
		e.transformLuma16(0, 0)
		e.loadAndMaskLuma16()
		e.reconstructLuma16(0, 0)
		dist := ssePlane(d.y, e.srcY, 0, 0, 16)
		rate := e.estimateLuma16Tokens(0) + e.estimateY16Mode(m)
		cost := float64(dist) + lambda*rate
		if cost < best {
			best = cost
		}
	}
	d.leftMB, d.upMB[0] = savedLeft, savedUp

	cost, mode := e.evalLuma16(0, 0, 0, 0, lambda)
	if cost != best {
		t.Fatalf("the encoder reports a cost of %.3f, the cheapest candidate costs %.3f", cost, best)
	}
	t.Logf("cheapest 16x16 mode: %d, cost %.3f", mode, cost)
}

// TestBitCostTable 确认代价表里的每个值就是对应概率下的理论比特数。
//
// TestBitCostTable checks that every entry of the cost table is the number of
// bits the matching probability implies.
func TestBitCostTable(t *testing.T) {
	for p := 1; p < 256; p++ {
		prob := float64(p) / 256
		if got, want := bitCostTable[0][p], -math.Log2(prob); math.Abs(got-want) > 1e-12 {
			t.Fatalf("zero at %d: got %v, want %v", p, got, want)
		}
		if got, want := bitCostTable[1][p], -math.Log2(1-prob); math.Abs(got-want) > 1e-12 {
			t.Fatalf("one at %d: got %v, want %v", p, got, want)
		}
	}
}

// luma4SelectionReference 是选择排序候选表的直白对照实现：平局时严格小于
// 才换位，排出顺序与历史码流一致。
//
// luma4SelectionReference is the straightforward reference for the selection
// sort candidate list: strict comparison on ties, the order the historical
// streams were built with.
func luma4SelectionReference(sad *[10]int) [luma4Candidates]int {
	vals := *sad
	idx := [10]int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
	for i := 0; i < luma4Candidates; i++ {
		min := i
		for j := i + 1; j < 10; j++ {
			if vals[j] < vals[min] {
				min = j
			}
		}
		vals[i], vals[min] = vals[min], vals[i]
		idx[i], idx[min] = idx[min], idx[i]
	}
	var out [luma4Candidates]int
	copy(out[:], idx[:luma4Candidates])
	return out
}

// TestLuma4CandidatesFor 校验候选排序及其剪枝判定与选择排序参考实现一致，
// 包括平局时的下标顺序与提前返回的候选数。
//
// TestLuma4CandidatesFor checks that the candidate ranking and its pruning
// decision match the selection sort reference, tie order and returned
// candidate count included.
func TestLuma4CandidatesFor(t *testing.T) {
	cases := [][10]int{
		{5, 5, 3, 9, 9, 9, 9, 9, 9, 9},
		{3, 5, 5, 9, 9, 9, 9, 9, 9, 9},
		{1, 1, 1, 1, 1, 1, 1, 1, 1, 1},
		{7, 7, 7, 0, 7, 7, 7, 7, 7, 7},
		{0, 1, 1, 1, 1, 1, 1, 1, 1, 1},
	}
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < 20000; i++ {
		var sad [10]int
		for j := range sad {
			if i%3 == 0 {
				sad[j] = rng.Intn(4)
			} else {
				sad[j] = rng.Intn(1000)
			}
		}
		cases = append(cases, sad)
	}
	for _, tc := range cases {
		sad := tc
		ref := luma4SelectionReference(&sad)
		wantN := luma4Candidates
		if tc[ref[0]] <= luma4PruneSAD && tc[ref[1]]*luma4DecisiveNum >= tc[ref[0]]*luma4DecisiveDen {
			wantN = 1
		}
		got, n := luma4CandidatesFor(&sad)
		if n != wantN {
			t.Fatalf("sad %v: candidates = %d, want %d", tc, n, wantN)
		}
		for k := 0; k < n; k++ {
			if got[k] != ref[k] {
				t.Fatalf("sad %v: got %v, want %v", tc, got[:n], ref[:n])
			}
		}
	}
}
