//go:build amd64 && !purego

package vp8l

import (
	"math/rand"
	"testing"
)

// TestAddGreenSIMDMatchesScalar 对拍减绿逆变换的 AVX2 内核与标量公式：覆盖
// 0..满向量宽度的各种长度（含尾部）与随机、边界像素。
//
// TestAddGreenSIMDMatchesScalar compares the AVX2 inverse subtract green
// kernel with the scalar formula across lengths from zero to several vector
// widths (tails included) on random and boundary pixels.
func TestAddGreenSIMDMatchesScalar(t *testing.T) {
	if !useAVX2 {
		t.Skip("AVX2 not available")
	}
	rng := rand.New(rand.NewSource(314159))
	for _, n := range []int{0, 1, 7, 8, 9, 15, 16, 17, 31, 33, 64, 100, 257} {
		src := make([]uint32, n)
		for i := range src {
			if i%5 == 0 {
				src[i] = 0xffffffff
			} else if i%5 == 1 {
				src[i] = 0
			} else {
				src[i] = rng.Uint32()
			}
		}
		got := append([]uint32(nil), src...)
		want := append([]uint32(nil), src...)
		forceScalarAddGreen = false
		if gotSIMD := addGreenSIMD(got); gotSIMD != (n >= 8) {
			t.Fatalf("n=%d: addGreenSIMD returned %v, want %v", n, gotSIMD, n >= 8)
		}
		forceScalarAddGreen = true
		if addGreenSIMD(want) {
			t.Fatalf("n=%d: addGreenSIMD ignored forceScalarAddGreen", n)
		}
		forceScalarAddGreen = false
		if n < 8 {
			got = append([]uint32(nil), src...)
			addGreenSlice(got)
		}
		for i := range src {
			want[i] = addGreen(src[i])
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("n=%d pixel %d: got %08x want %08x (src %08x)", n, i, got[i], want[i], src[i])
			}
		}
	}
}

// TestARGBToNRGBASIMDMatchesScalar 对拍 ARGB→NRGBA 重排的 AVX2 内核与标量参考：
// 覆盖各种长度（含不足 8 像素的尾部）以及 opaque 的两种取值。
//
// TestARGBToNRGBASIMDMatchesScalar compares the AVX2 ARGB to NRGBA reorder with
// the scalar reference across lengths (tails shorter than eight pixels
// included) and both values of opaque.
func TestARGBToNRGBASIMDMatchesScalar(t *testing.T) {
	if !useAVX2 {
		t.Skip("AVX2 not available")
	}
	rng := rand.New(rand.NewSource(271828))
	for _, n := range []int{0, 1, 5, 7, 8, 9, 15, 16, 17, 31, 33, 100, 257} {
		for _, opaque := range []bool{false, true} {
			pix := make([]uint32, n)
			for i := range pix {
				pix[i] = rng.Uint32()
			}
			want := make([]byte, n*4)
			argbToNRGBAScalar(want, pix, opaque)
			got := make([]byte, n*4)
			forceScalarARGB = false
			ARGBToNRGBA(got, pix, opaque)
			for i := range got {
				if got[i] != want[i] {
					t.Fatalf("n=%d opaque=%v byte %d: AVX2 got %02x want %02x", n, opaque, i, got[i], want[i])
				}
			}
			// forceScalarARGB 切回标量路径，结果必须一致。
			// forceScalarARGB switches back to scalar; results must agree.
			gotScalar := make([]byte, n*4)
			forceScalarARGB = true
			ARGBToNRGBA(gotScalar, pix, opaque)
			forceScalarARGB = false
			for i := range gotScalar {
				if gotScalar[i] != want[i] {
					t.Fatalf("n=%d opaque=%v byte %d: scalar got %02x want %02x", n, opaque, i, gotScalar[i], want[i])
				}
			}
		}
	}
}
