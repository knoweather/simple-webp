//go:build amd64 && !purego

package vp8

import (
	"math/rand"
	"testing"
)

// TestSadPlane8AVX2MatchesScalar 校验 8x8 绝对差之和的 AVX2 内核与标量参考
// 在随机数据、任意起点与多种 stride 下逐值一致。
//
// TestSadPlane8AVX2MatchesScalar checks the AVX2 8x8 SAD kernel against the
// scalar reference over random data, arbitrary origins and several strides.
func TestSadPlane8AVX2MatchesScalar(t *testing.T) {
	rng := rand.New(rand.NewSource(8))
	for _, stride := range []int{9, 10, 17, 33, 64} {
		a := &plane{pix: make([]byte, stride*20), stride: stride, width: stride - 1, height: 19}
		b := &plane{pix: make([]byte, stride*20), stride: stride, width: stride - 1, height: 19}
		for i := range a.pix {
			a.pix[i] = byte(rng.Intn(256))
			b.pix[i] = byte(rng.Intn(256))
		}
		for y := 0; y+8 <= 16; y++ {
			for x := 0; x+8 <= stride-1; x++ {
				want := sadPlane8Scalar(a, b, x, y)
				got := sadPlane8AVX2(a, b, x, y)
				if got != want {
					t.Fatalf("stride=%d x=%d y=%d: kernel %d != scalar %d", stride, x, y, got, want)
				}
			}
		}
	}
	// 极端值：全黑对全白，每字节差 255。
	stride := 16
	black := &plane{pix: make([]byte, stride*20), stride: stride, width: 15, height: 19}
	white := &plane{pix: make([]byte, stride*20), stride: stride, width: 15, height: 19}
	for i := range white.pix {
		white.pix[i] = 255
	}
	if got, want := sadPlane8AVX2(black, white, 0, 0), 64*255; got != want {
		t.Fatalf("max contrast: kernel %d != %d", got, want)
	}
}
