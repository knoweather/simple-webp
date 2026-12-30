//go:build amd64 && !purego

package vp8l

import (
	"math/rand"
	"testing"
)

// TestPredictMode11RowMatchesScalar 对拍模式 11 汇编内核与标量实现：随机像素、
// 随机长度与起点（起点至少为 1，左邻已经重建），结果逐像素一致。
//
// TestPredictMode11RowMatchesScalar compares the mode 11 assembly kernel with
// the scalar implementation over random pixels, lengths and start offsets (at
// least 1, with the left neighbour already reconstructed); the results agree
// pixel by pixel.
func TestPredictMode11RowMatchesScalar(t *testing.T) {
	if !useAVX2 {
		t.Skip("AVX2 not available")
	}
	rng := rand.New(rand.NewSource(20261230))
	for iter := 0; iter < 500; iter++ {
		width := 2 + rng.Intn(80)
		xStart := 1 + rng.Intn(width-1)
		xEnd := xStart + 1 + rng.Intn(width-xStart)
		row := make([]uint32, width)
		prev := make([]uint32, width)
		for i := range row {
			// 混合随机与重复值，让平局与较远/较近都出现。
			// Mix random values with repeats so ties, left wins and top
			// wins all occur.
			if iter%3 == 0 {
				row[i] = uint32(rng.Intn(4)) * 0x40404040
				prev[i] = uint32(rng.Intn(4)) * 0x40404040
			} else {
				row[i] = rng.Uint32()
				prev[i] = rng.Uint32()
			}
		}
		got := append([]uint32(nil), row...)
		want := append([]uint32(nil), row...)
		forceScalarMode11 = false
		predictMode11Row(got, prev, xStart, xEnd)
		forceScalarMode11 = true
		predictMode11Row(want, prev, xStart, xEnd)
		forceScalarMode11 = false
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("iter %d width %d range [%d,%d) pixel %d: got %08x want %08x", iter, width, xStart, xEnd, i, got[i], want[i])
			}
		}
		// 标量实现与 predict/selectPixel 的朴素定义一致。
		// The scalar implementation agrees with the naive predict/selectPixel
		// definition.
		naive := append([]uint32(nil), row...)
		left := naive[xStart-1]
		for x := xStart; x < xEnd; x++ {
			p := predict(11, left, prev[x], prev[x-1], 0)
			left = addPixels(naive[x], p)
			naive[x] = left
		}
		for i := range naive {
			if naive[i] != want[i] {
				t.Fatalf("iter %d pixel %d: scalar %08x naive %08x", iter, i, want[i], naive[i])
			}
		}
	}
}

// TestPredictMode11RowDispatch 确认 forceScalarMode11 能切回标量路径。
// TestPredictMode11RowDispatch checks that forceScalarMode11 switches back to
// the scalar path.
func TestPredictMode11RowDispatch(t *testing.T) {
	if !useAVX2 {
		t.Skip("AVX2 not available")
	}
	row := []uint32{0x11223344, 0x55667788, 0x99aabbcc, 0xddeeff00, 0x01020304}
	prev := []uint32{0x10203040, 0x50607080, 0x90a0b0c0, 0xd0e0f000, 0x00010203}
	got := append([]uint32(nil), row...)
	forceScalarMode11 = true
	predictMode11Row(got, prev, 1, len(row))
	forceScalarMode11 = false
	want := append([]uint32(nil), row...)
	predictMode11Row(want, prev, 1, len(row))
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("pixel %d: got %08x want %08x", i, got[i], want[i])
		}
	}
}
